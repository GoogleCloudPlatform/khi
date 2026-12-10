// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package workbench

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/RoaringBitmap/roaring/v2"
	"golang.org/x/sync/errgroup"

	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

var _ TimelineFilter = (*LogCELFilter)(nil)

// LogCELFilter evaluates a CEL query against candidate logs associated with retained timelines.
type LogCELFilter struct {
	query string
}

// LogQueryMatcher evaluates a compiled log CEL expression against individual logs in a SearchIndex.
type LogQueryMatcher struct {
	eval  *cel.LogEvaluator
	index *SearchIndex
}

// NewLogCELFilter creates a new LogCELFilter with the specified CEL expression.
func NewLogCELFilter(query string) *LogCELFilter {
	return &LogCELFilter{query: query}
}

// Name returns the display name of this filter stage.
func (f *LogCELFilter) Name() string {
	return "Log CEL filter"
}

// Process gathers candidate logs from all currently matching timelines and evaluates the log CEL expression concurrently across workers.
func (f *LogCELFilter) Process(
	ctx context.Context,
	filterCtx *FilterContext,
	index *SearchIndex,
	report ProgressReporter,
) error {
	if filterCtx.TimelineIDs.IsEmpty() || len(index.Logs) == 0 {
		return nil
	}

	timelineIDs := filterCtx.TimelineIDs.ToArray()
	totalTimelines := len(timelineIDs)

	numTimelineWorkers := runtime.GOMAXPROCS(0)
	if numTimelineWorkers > totalTimelines {
		numTimelineWorkers = totalTimelines
	}
	if numTimelineWorkers < 1 {
		numTimelineWorkers = 1
	}

	workerBitmaps := make([]*roaring.Bitmap, numTimelineWorkers)
	timelineChunkSize := (totalTimelines + numTimelineWorkers - 1) / numTimelineWorkers

	candG, candCtx := errgroup.WithContext(ctx)
	for w := 0; w < numTimelineWorkers; w++ {
		workerIdx := w
		start := workerIdx * timelineChunkSize
		end := start + timelineChunkSize
		if end > totalTimelines {
			end = totalTimelines
		}
		if start >= end {
			continue
		}

		candG.Go(func() error {
			localBM := roaring.NewBitmap()
			for i := start; i < end; i++ {
				select {
				case <-candCtx.Done():
					return candCtx.Err()
				default:
				}
				tlID := timelineIDs[i]
				if tl, ok := index.TimelineMap[tlID]; ok {
					if filterCtx.HasTimeRange {
						tl.ForEachLogIDInRange(filterCtx.StartTimeNs, filterCtx.EndTimeNs, func(logID uint32) bool {
							if logID > 0 && int(logID) <= len(index.Logs) {
								localBM.Add(logID)
							}
							return true
						})
					} else {
						tl.ForEachLogID(func(logID uint32) bool {
							if logID > 0 && int(logID) <= len(index.Logs) {
								localBM.Add(logID)
							}
							return true
						})
					}
				}
			}
			workerBitmaps[workerIdx] = localBM
			return nil
		})
	}

	if err := candG.Wait(); err != nil {
		return err
	}

	var activeBitmaps []*roaring.Bitmap
	for _, bm := range workerBitmaps {
		if bm != nil {
			activeBitmaps = append(activeBitmaps, bm)
		}
	}
	candLogBitmap := roaring.FastOr(activeBitmaps...)
	candidateLogIDs := candLogBitmap.ToArray()

	totalCandidateLogs := uint32(len(candidateLogIDs))
	if totalCandidateLogs == 0 {
		return nil
	}

	if f.query == "" {
		filterCtx.LogIDs = candLogBitmap
		if report != nil {
			if err := report(f.Name(), totalCandidateLogs, totalCandidateLogs); err != nil {
				return err
			}
		}
		return nil
	}

	numWorkers := runtime.GOMAXPROCS(0)
	if numWorkers > int(totalCandidateLogs) {
		numWorkers = int(totalCandidateLogs)
	}
	if numWorkers < 1 {
		numWorkers = 1
	}

	g, groupCtx := errgroup.WithContext(ctx)
	results := make([][]uint32, numWorkers)
	chunkSize := (int(totalCandidateLogs) + numWorkers - 1) / numWorkers

	var processedCount uint32
	var reportMu sync.Mutex

	for w := 0; w < numWorkers; w++ {
		workerIdx := w
		start := workerIdx * chunkSize
		end := start + chunkSize
		if end > int(totalCandidateLogs) {
			end = int(totalCandidateLogs)
		}
		if start >= end {
			continue
		}

		g.Go(func() error {
			matcher, err := NewLogQueryMatcher(index, f.query)
			if err != nil {
				return fmt.Errorf("invalid log query: %w", err)
			}

			localMatched := make([]uint32, 0, (end-start)/4)
			for i := start; i < end; i++ {
				select {
				case <-groupCtx.Done():
					return groupCtx.Err()
				default:
				}

				logID := candidateLogIDs[i]
				matched, err := matcher.Matches(groupCtx, logID)
				if err != nil {
					return fmt.Errorf("error evaluating log query: %w", err)
				}
				if matched {
					localMatched = append(localMatched, logID)
				}

				currentProcessed := atomic.AddUint32(&processedCount, 1)
				if currentProcessed%1000 == 0 || currentProcessed == totalCandidateLogs {
					if report != nil {
						reportMu.Lock()
						_ = report(f.Name(), currentProcessed, totalCandidateLogs)
						reportMu.Unlock()
					}
				}
			}
			results[workerIdx] = localMatched
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return err
	}

	matchedLogs := roaring.NewBitmap()
	for _, localMatched := range results {
		matchedLogs.AddMany(localMatched)
	}
	filterCtx.LogIDs = matchedLogs

	return nil
}

// NewLogQueryMatcher compiles query against index using the same evaluator bindings as LogCELFilter.
func NewLogQueryMatcher(index *SearchIndex, query string) (*LogQueryMatcher, error) {
	eval, err := cel.NewLogEvaluator()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize log evaluator: %w", err)
	}
	eval.SetInternPool(index.InternPool)
	eval.SetTrigramIndex(index.TrigramIndex)
	eval.SetStyleResolver(index.StyleResolver)
	if err := eval.Compile(query); err != nil {
		return nil, err
	}
	return &LogQueryMatcher{
		eval:  eval,
		index: index,
	}, nil
}

// Matches reports whether the indexed log identified by logID satisfies the compiled log CEL query.
func (m *LogQueryMatcher) Matches(ctx context.Context, logID uint32) (bool, error) {
	logObj := m.index.GetLog(logID)
	if logObj == nil || logObj.ID == 0 {
		return false, nil
	}
	return m.eval.Evaluate(ctx, logObj)
}
