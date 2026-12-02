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

package worker

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"
)

// ProgressCallback receives a progress value (in [0.0, 1.0] or a mapped range) and a status message.
//
// ParallelChunkMap invokes ProgressCallback sequentially and ignores any error it returns.
type ProgressCallback func(progressPercentage float64, message string) error

// ProgressOptions defines configuration for progress reporting in parallel operations.
type ProgressOptions struct {
	// Interval is the interval between periodic progress updates. Defaults to 1s if <= 0.
	Interval time.Duration
	// MessageFmt is the template for progress messages, formatted with (processed, total) when it contains exactly two unescaped %d verbs and no other format verbs, and emitted verbatim otherwise.
	MessageFmt string
	// MinProgress is the starting progress value for this step (for example, 0.0).
	MinProgress float64
	// MaxProgress is the ending progress value for this step (for example, 1.0); defaults to max(1.0, MinProgress) if <= MinProgress.
	MaxProgress float64
	// NumWorkers overrides the number of parallel workers; defaults to GOMAXPROCS if <= 0 and clamps to the item count.
	NumWorkers int
}

type progressFormatter struct {
	totalItems     int64
	minProgress    float64
	maxProgress    float64
	messageFmt     string
	hasTwoIntVerbs bool
}

// ParallelChunkMap partitions items into contiguous chunks and executes workerFunc concurrently across workers.
//
// It returns ctx.Err() immediately if ctx is already canceled, or (nil, nil) if items is empty.
// Results preserve worker chunk order, and when onProgress is non-nil a final update is emitted sequentially after all workers finish or fail.
func ParallelChunkMap[T any, R any](
	ctx context.Context,
	items []T,
	workerFunc func(ctx context.Context, workerIdx int, chunk []T, onProcessed func(int)) (R, error),
	onProgress ProgressCallback,
	opts ProgressOptions,
) ([]R, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}

	numWorkers, chunkSize := resolveChunkLayout(len(items), opts.NumWorkers)
	var processedCount atomic.Int64
	stopReporter := startProgressReporter(ctx, int64(len(items)), &processedCount, onProgress, opts)
	results := make([]R, numWorkers)

	group, groupCtx := errgroup.WithContext(ctx)
	for workerIdx := range numWorkers {
		start := workerIdx * chunkSize
		end := start + min(chunkSize, len(items)-start)
		if start >= end {
			continue
		}

		chunk := items[start:end]
		group.Go(func() error {
			chunkResult, err := workerFunc(groupCtx, workerIdx, chunk, func(delta int) {
				processedCount.Add(int64(delta))
			})
			if err != nil {
				return err
			}
			results[workerIdx] = chunkResult
			return nil
		})
	}

	if err := group.Wait(); err != nil {
		stopReporter()
		return nil, err
	}
	stopReporter()

	return results, nil
}

func newProgressFormatter(totalItems int64, opts ProgressOptions) progressFormatter {
	minProgress := opts.MinProgress
	maxProgress := opts.MaxProgress
	if maxProgress <= minProgress {
		maxProgress = max(1.0, minProgress)
	}
	stripped := strings.ReplaceAll(opts.MessageFmt, "%%", "")
	hasTwoIntVerbs := strings.Count(stripped, "%") == 2 && strings.Count(stripped, "%d") == 2
	return progressFormatter{
		totalItems:     totalItems,
		minProgress:    minProgress,
		maxProgress:    maxProgress,
		messageFmt:     opts.MessageFmt,
		hasTwoIntVerbs: hasTwoIntVerbs,
	}
}

func (f progressFormatter) format(processed int64) (float64, string) {
	fraction := min(max(float64(processed)/float64(f.totalItems), 0.0), 1.0)
	progress := f.minProgress + fraction*(f.maxProgress-f.minProgress)
	if f.hasTwoIntVerbs {
		return progress, fmt.Sprintf(f.messageFmt, processed, f.totalItems)
	}
	return progress, f.messageFmt
}

func resolveChunkLayout(itemCount, requestedWorkers int) (numWorkers, chunkSize int) {
	numWorkers = requestedWorkers
	if numWorkers <= 0 {
		numWorkers = runtime.GOMAXPROCS(0)
	}
	numWorkers = max(1, min(numWorkers, itemCount))
	chunkSize = 1 + (itemCount-1)/numWorkers
	actualWorkers := 1 + (itemCount-1)/chunkSize
	return min(numWorkers, actualWorkers), chunkSize
}

func startProgressReporter(
	ctx context.Context,
	totalItems int64,
	processedCount *atomic.Int64,
	onProgress ProgressCallback,
	opts ProgressOptions,
) func() {
	if onProgress == nil {
		return func() {}
	}

	interval := opts.Interval
	if interval <= 0 {
		interval = time.Second
	}
	formatter := newProgressFormatter(totalItems, opts)
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})

	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-stopCh:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				progress, message := formatter.format(processedCount.Load())
				_ = onProgress(progress, message)
			}
		}
	}()

	return func() {
		close(stopCh)
		// Wait for the ticker goroutine to exit before the final call so onProgress is never invoked concurrently.
		<-doneCh
		progress, message := formatter.format(processedCount.Load())
		_ = onProgress(progress, message)
	}
}
