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
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"unsafe"

	"github.com/GoogleCloudPlatform/khi/pkg/common/worker"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	pbv6 "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6/style"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

// defaultTimelineTypeDescriptions maps the labels of the built-in timeline types to their descriptions.
// Descriptions in the style chunk of a loaded file take precedence, and these fill in the ones it lacks.
var defaultTimelineTypeDescriptions = sync.OnceValue(func() map[string]string {
	descMap := make(map[string]string)
	for _, tt := range style.GenerateChunkWithoutIconAtlas().GetTimelineTypes() {
		if tt.GetLabel() != "" && tt.GetDescription() != "" {
			descMap[tt.GetLabel()] = tt.GetDescription()
		}
	}
	return descMap
})

var _ cel.StyleResolver = (*styleMaps)(nil)

// SearchIndex encapsulates the indexed timelines and logs of a Workbench session.
type SearchIndex struct {
	// Timelines holds all indexed timelines in the workbench.
	Timelines []*cel.TimelineData
	// TimelineMap maps timeline IDs to their indexed TimelineData.
	TimelineMap map[uint32]*cel.TimelineData
	// Logs holds all indexed log entries indexed by ID - 1.
	Logs []cel.LogData
	// InternPool provides string and struct resolution for indexed entries.
	InternPool *khifilev6model.ReadonlyInternPool
	// TrigramIndex accelerates substring and regular expression log searches.
	TrigramIndex *cel.TrigramIndex
	// StyleResolver resolves log type and severity labels from style IDs.
	StyleResolver cel.StyleResolver
	// LogTimelineIndex maps log IDs to their associated timeline IDs.
	LogTimelineIndex *LogTimelineCSRIndex
	// FilterVocabulary lists the timeline types and log types in the index for filter CEL.
	FilterVocabulary FilterVocabulary
	maxTimelineID    uint32
}

// styleMaps holds lookup maps derived from the style chunk.
// The style chunk does not change while the workbench is open, so BuildBaseSearchIndex builds them once when the workbench loads.
type styleMaps struct {
	severityOrderMap     map[uint32]uint32
	logTypeLabelMap      map[uint32]string
	timelineTypeLabelMap map[uint32]string
	verbLabelMap         map[uint32]string
	stateLabelMap        map[uint32]string
	// severityMap maps severity IDs to their definitions in the style chunk.
	severityMap map[uint32]*pbv6.Severity
	// timelineTypeDescriptionMap maps timeline type labels to their descriptions.
	timelineTypeDescriptionMap map[string]string
}

// GetLog retrieves a log entry by its 1-based log ID in O(1) time.
func (s *SearchIndex) GetLog(id uint32) *cel.LogData {
	if s == nil {
		return nil
	}
	return lookupLogByID(s.Logs, id)
}

// GetTimelineIDsForLog returns the timeline IDs associated with the specified log ID in O(1) time.
func (s *SearchIndex) GetTimelineIDsForLog(logID uint32) []uint32 {
	if s == nil || s.LogTimelineIndex == nil {
		return nil
	}
	return s.LogTimelineIndex.GetTimelineIDs(logID)
}

// MaxTimelineID returns the maximum timeline ID in the index, or 0 if there are no timelines.
func (s *SearchIndex) MaxTimelineID() uint32 {
	if s == nil {
		return 0
	}
	return s.maxTimelineID
}

// EstimatedMemoryBytes returns the estimated in-memory footprint of indexed logs, timelines, and lookup maps in bytes, excluding the shared TrigramIndex.
func (s *SearchIndex) EstimatedMemoryBytes() int64 {
	const (
		pointerBytes     = 8
		uint32Bytes      = 4
		mapEntryEstimate = 32
	)
	total := int64(cap(s.Logs)) * int64(unsafe.Sizeof(cel.LogData{}))
	total += int64(cap(s.Timelines)) * pointerBytes
	total += int64(len(s.TimelineMap)) * mapEntryEstimate
	for _, tl := range s.Timelines {
		if tl == nil {
			continue
		}
		total += int64(unsafe.Sizeof(cel.TimelineData{})) +
			int64(len(tl.Name)) +
			int64(len(tl.TimelineType)) +
			int64(cap(tl.Events))*int64(unsafe.Sizeof(cel.EventInfo{})) +
			int64(cap(tl.Revisions))*int64(unsafe.Sizeof(cel.RevisionInfo{})) +
			int64(cap(tl.ChildrenIDs))*uint32Bytes
	}
	if s.LogTimelineIndex != nil {
		total += s.LogTimelineIndex.EstimatedMemoryBytes()
	}
	return total
}

// BuildBaseSearchIndex constructs the base in-memory SearchIndex containing timelines, logs, and hierarchy mappings.
func (w *Workbench) BuildBaseSearchIndex() (*SearchIndex, error) {
	styles := w.styles
	if styles == nil {
		styles = w.buildStyleMaps()
		w.styles = styles
	}

	// If there are raw logChunks (e.g. populated directly in test setups), process them
	if len(w.logChunks) > 0 {
		legacyLogs, err := w.indexLogsParallel()
		if err != nil {
			return nil, fmt.Errorf("failed to index logs: %w", err)
		}
		if uint32(len(legacyLogs)) > w.maxLogID {
			w.maxLogID = uint32(len(legacyLogs))
		}
		w.indexedLogBatches = append(w.indexedLogBatches, legacyLogs)
		w.logChunks = nil
	}

	// Consolidate indexed log batches into the final logs slice, releasing batches incrementally
	logs := make([]cel.LogData, w.maxLogID)
	for i := range w.indexedLogBatches {
		batch := w.indexedLogBatches[i]
		for _, item := range batch {
			if item.ID > 0 && item.ID <= w.maxLogID {
				logs[item.ID-1] = item
			}
		}
		w.indexedLogBatches[i] = nil
	}
	// Ingest any directly appended timelineChunks (for backward compatibility in tests)
	if len(w.timelineChunks) > 0 {
		for _, chunk := range w.timelineChunks {
			w.ingestTimelineChunk(chunk)
		}
		w.timelineChunks = nil
	}

	timelines, timelineMap, err := w.indexTimelinesParallel(styles, w.rawTimelineItems, logs)
	if err != nil {
		return nil, fmt.Errorf("failed to index timelines: %w", err)
	}
	w.rawTimelines = nil
	w.rawTimelineItems = nil
	w.seenTimelineIDs = nil

	w.linkTimelineHierarchy(timelines, timelineMap)

	logTimelineIndex := NewLogTimelineCSRIndex(w.maxLogID, timelines)

	var maxTimelineID uint32
	for _, tl := range timelines {
		if tl.ID > maxTimelineID {
			maxTimelineID = tl.ID
		}
	}

	return &SearchIndex{
		Timelines:        timelines,
		TimelineMap:      timelineMap,
		Logs:             logs,
		InternPool:       w.internPool,
		TrigramIndex:     nil,
		StyleResolver:    styles,
		LogTimelineIndex: logTimelineIndex,
		FilterVocabulary: buildFilterVocabulary(timelines, logs, styles),
		maxTimelineID:    maxTimelineID,
	}, nil
}

// BuildTrigramIndexWithProgress constructs the trigram search index from logs while streaming progress updates.
func (w *Workbench) BuildTrigramIndexWithProgress(ctx context.Context, targetIndex *SearchIndex, onProgress ProgressCallback) (*cel.TrigramIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	logItems := make([]cel.LogTrigramItem, 0, len(targetIndex.Logs))
	for _, l := range targetIndex.Logs {
		logItems = append(logItems, cel.LogTrigramItem{
			ID:              l.ID,
			SummaryStringID: l.SummaryStringID,
			BodyStructID:    l.BodyStructID,
		})
	}
	trigramIndex := cel.NewTrigramIndex()
	err := trigramIndex.BuildFromLogPool(targetIndex.InternPool, logItems, func(subPct float64, msg string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return onProgress(apiv1.OpenWorkbenchResponse_STAGE_INDEXING_DATA, subPct*100.0, msg)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to build trigram index: %w", err)
	}

	if err := onProgress(apiv1.OpenWorkbenchResponse_STAGE_INDEXING_DATA, 100.0, "Text search index complete."); err != nil {
		return nil, err
	}

	return trigramIndex, nil
}

// BuildAsyncIndexesWithProgress populates asynchronous search indexes (such as the trigram index) on the target SearchIndex while streaming progress updates.
func (w *Workbench) BuildAsyncIndexesWithProgress(ctx context.Context, targetIndex *SearchIndex, onProgress ProgressCallback) error {
	if targetIndex == nil {
		return fmt.Errorf("target search index is nil")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	if w.indexManager != nil {
		if idx, ok := w.indexManager.GetTrigramIndex(w.inspectionID); ok && idx != nil {
			targetIndex.TrigramIndex = idx
		} else {
			subCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			ch, unsubscribe := w.indexManager.SubscribeIndexProgress(subCtx, w.inspectionID)
			defer unsubscribe()

			// Trigger background indexing if it has not been initiated yet (e.g., pre-existing inspection on server start).
			// If already running, we simply await the existing task via progress channel subscribers.
			state, _, _, _ := w.indexManager.IndexStatus(w.inspectionID)
			if state == IndexStateNotStarted {
				w.indexManager.StartAsyncIndexing(context.Background(), w.inspectionID)
			}

			for ev := range ch {
				if err := onProgress(apiv1.OpenWorkbenchResponse_STAGE_INDEXING_DATA, float64(ev.ProgressPercentage), ev.Message); err != nil {
					return err
				}
				if ev.State == IndexStateReady {
					break
				}
				if ev.State == IndexStateFailed {
					return fmt.Errorf("trigram index build failed: %w", ev.Err)
				}
			}
			if idx, ok := w.indexManager.GetTrigramIndex(w.inspectionID); ok && idx != nil {
				targetIndex.TrigramIndex = idx
			}
		}
	} else {
		// Fallback: build in-memory when InspectionIndexManager is not provided.
		idx, err := w.BuildTrigramIndexWithProgress(ctx, targetIndex, onProgress)
		if err != nil {
			return err
		}
		targetIndex.TrigramIndex = idx
	}

	return nil
}

func (w *Workbench) buildStyleMaps() *styleMaps {
	return buildStyleMaps(w.styleChunk)
}

func (w *Workbench) indexLogsParallel() ([]cel.LogData, error) {
	if len(w.logChunks) == 0 {
		return nil, nil
	}

	workerResults, err := worker.ParallelChunkMap(
		context.Background(),
		w.logChunks,
		func(ctx context.Context, workerIdx int, chunk []*pbv6.LogChunk, onProcessed func(int)) ([]cel.LogData, error) {
			var localLogs []cel.LogData
			for _, logChunk := range chunk {
				for _, log := range logChunk.Logs {
					var ts int64
					if log.GetTs() != nil {
						ts = log.GetTs().AsTime().UnixNano()
					}
					localLogs = append(localLogs, cel.LogData{
						ID:              log.GetId(),
						Timestamp:       ts,
						LogTypeID:       log.GetLogTypeId(),
						SeverityTypeID:  log.GetSeverityTypeId(),
						SummaryStringID: log.GetSummaryStringId(),
						BodyStructID:    log.GetBodyStructId(),
					})
				}
				onProcessed(1)
			}
			return localLogs, nil
		},
		nil,
		worker.ProgressOptions{},
	)
	if err != nil {
		return nil, err
	}

	maxLogID := uint32(0)
	for _, res := range workerResults {
		for _, item := range res {
			if item.ID > maxLogID {
				maxLogID = item.ID
			}
		}
	}

	logs := make([]cel.LogData, maxLogID)
	for _, res := range workerResults {
		for _, item := range res {
			if item.ID > 0 {
				logs[item.ID-1] = item
			}
		}
	}

	return logs, nil
}

func (w *Workbench) indexTimelinesParallel(
	styles *styleMaps,
	itemsMap map[uint32]*rawTimelineItems,
	logs []cel.LogData,
) ([]*cel.TimelineData, map[uint32]*cel.TimelineData, error) {
	if len(w.rawTimelines) == 0 {
		return nil, make(map[uint32]*cel.TimelineData), nil
	}

	getLogSeverity := func(logID uint32) uint32 {
		if logID > 0 && int(logID) <= len(logs) {
			return styles.ResolveSeverity(logs[logID-1].SeverityTypeID)
		}
		return 0
	}
	getLogTimestamp := func(logID uint32) int64 {
		if logID > 0 && int(logID) <= len(logs) {
			return logs[logID-1].Timestamp
		}
		return 0
	}

	workerResults, err := worker.ParallelChunkMap(
		context.Background(),
		w.rawTimelines,
		func(ctx context.Context, workerIdx int, chunk []rawTimeline, onProcessed func(int)) ([]*cel.TimelineData, error) {
			localTimelines := make([]*cel.TimelineData, 0, len(chunk))
			for _, tl := range chunk {
				tlName := ""
				if w.internPool != nil {
					tlName = w.internPool.ResolveStringFromID(tl.nameStringID)
				}
				tlType := styles.timelineTypeLabelMap[tl.timelineType]

				var events []cel.EventInfo
				var revisions []cel.RevisionInfo
				var maxSeverity uint32
				var severityMask uint8

				if item, ok := itemsMap[tl.timelineItemsID]; ok {
					if len(item.events) > 0 {
						events = make([]cel.EventInfo, 0, len(item.events))
						for _, evt := range item.events {
							logID := evt.logID
							sev := getLogSeverity(logID)
							if sev > maxSeverity {
								maxSeverity = sev
							}
							if sev < 8 {
								severityMask |= (1 << sev)
							}
							events = append(events, cel.EventInfo{
								LogID:     logID,
								Timestamp: getLogTimestamp(logID),
							})
						}
						slices.SortFunc(events, func(a, b cel.EventInfo) int {
							if c := cmp.Compare(a.Timestamp, b.Timestamp); c != 0 {
								return c
							}
							return cmp.Compare(a.LogID, b.LogID)
						})
					}

					if len(item.revisions) > 0 {
						revisions = make([]cel.RevisionInfo, 0, len(item.revisions))
						for _, rev := range item.revisions {
							logID := rev.logID
							verb := styles.verbLabelMap[rev.verbType]
							state := styles.stateLabelMap[rev.stateType]
							sev := getLogSeverity(logID)
							if sev > maxSeverity {
								maxSeverity = sev
							}
							if sev < 8 {
								severityMask |= (1 << sev)
							}

							revisions = append(revisions, cel.RevisionInfo{
								LogID:                logID,
								ChangedTime:          rev.changedTime,
								PrincipalStringID:    rev.principalStringID,
								Verb:                 verb,
								State:                state,
								ResourceBodyStructID: rev.resourceBodyStructID,
							})
						}
						slices.SortFunc(revisions, func(a, b cel.RevisionInfo) int {
							if c := cmp.Compare(a.ChangedTime, b.ChangedTime); c != 0 {
								return c
							}
							return cmp.Compare(a.LogID, b.LogID)
						})
					}
				}

				tData := &cel.TimelineData{
					ID:           tl.id,
					ParentID:     tl.parentID,
					Name:         tlName,
					TimelineType: tlType,
					Events:       events,
					Revisions:    revisions,
					MaxSeverity:  maxSeverity,
					SeverityMask: severityMask,
				}

				localTimelines = append(localTimelines, tData)
				onProcessed(1)
			}
			return localTimelines, nil
		},
		nil,
		worker.ProgressOptions{},
	)
	if err != nil {
		return nil, nil, err
	}

	totalTimelines := 0
	for _, res := range workerResults {
		totalTimelines += len(res)
	}

	timelines := make([]*cel.TimelineData, 0, totalTimelines)
	timelineMap := make(map[uint32]*cel.TimelineData, totalTimelines)

	for _, res := range workerResults {
		for _, item := range res {
			timelines = append(timelines, item)
			timelineMap[item.ID] = item
		}
	}

	return timelines, timelineMap, nil
}

func (w *Workbench) linkTimelineHierarchy(timelines []*cel.TimelineData, timelineMap map[uint32]*cel.TimelineData) {
	for _, tl := range timelines {
		if tl.ParentID != 0 {
			if parent, exists := timelineMap[tl.ParentID]; exists {
				parent.ChildrenIDs = append(parent.ChildrenIDs, tl.ID)
			}
		}
	}
}

// ResolveLogType returns the log type label corresponding to the given ID.
func (s *styleMaps) ResolveLogType(id uint32) string {
	if s == nil || s.logTypeLabelMap == nil {
		return ""
	}
	return s.logTypeLabelMap[id]
}

// ResolveSeverity returns the severity order value corresponding to the given ID.
func (s *styleMaps) ResolveSeverity(id uint32) uint32 {
	if s == nil || s.severityOrderMap == nil {
		return 0
	}
	return s.severityOrderMap[id]
}

// lookupLogByID retrieves a log by its 1-based ID from a densely indexed logs slice (where Logs[id-1] holds log ID id).
func lookupLogByID(logs []cel.LogData, id uint32) *cel.LogData {
	if id == 0 || uint64(id) > uint64(len(logs)) {
		return nil
	}
	return &logs[id-1]
}

// buildStyleMaps builds lookup maps from styleChunk; a nil styleChunk yields empty maps with default timeline type descriptions.
func buildStyleMaps(styleChunk *pbv6.TimelineStyleChunk) *styleMaps {
	s := &styleMaps{
		severityOrderMap:           make(map[uint32]uint32),
		logTypeLabelMap:            make(map[uint32]string),
		timelineTypeLabelMap:       make(map[uint32]string),
		verbLabelMap:               make(map[uint32]string),
		stateLabelMap:              make(map[uint32]string),
		severityMap:                make(map[uint32]*pbv6.Severity),
		timelineTypeDescriptionMap: maps.Clone(defaultTimelineTypeDescriptions()),
	}
	if styleChunk != nil {
		for _, sev := range styleChunk.Severities {
			s.severityOrderMap[sev.GetId()] = uint32(sev.GetOrder())
			s.severityMap[sev.GetId()] = sev
		}
		for _, lt := range styleChunk.LogTypes {
			s.logTypeLabelMap[lt.GetId()] = lt.GetLabel()
		}
		for _, tt := range styleChunk.TimelineTypes {
			s.timelineTypeLabelMap[tt.GetId()] = tt.GetLabel()
			if tt.GetLabel() != "" && tt.GetDescription() != "" {
				s.timelineTypeDescriptionMap[tt.GetLabel()] = tt.GetDescription()
			}
		}
		for _, v := range styleChunk.Verbs {
			s.verbLabelMap[v.GetId()] = v.GetLabel()
		}
		for _, rs := range styleChunk.RevisionStates {
			s.stateLabelMap[rs.GetId()] = rs.GetLabel()
		}
	}

	return s
}
