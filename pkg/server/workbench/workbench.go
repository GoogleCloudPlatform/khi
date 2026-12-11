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
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/streamingutil"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

const (
	// IndexStateNotStarted indicates that index construction has not started.
	IndexStateNotStarted IndexState = iota
	// IndexStateBuilding indicates that the search index is actively being generated.
	IndexStateBuilding
	// IndexStateReady indicates that the search index is fully built and queryable.
	IndexStateReady
	// IndexStateFailed indicates that search index construction failed.
	IndexStateFailed
)

// IndexState represents the lifecycle phase of the search index construction.
type IndexState int

// IndexProgressEvent encapsulates an index progress notification broadcast to subscribers.
type IndexProgressEvent struct {
	// InspectionID is the identifier of the inspection being indexed.
	InspectionID string
	// State is the current lifecycle phase of index construction.
	State IndexState
	// ProgressPercentage is the completion percentage from 0 to 100.
	ProgressPercentage float64
	// Message is a human-readable status message.
	Message string
	// Err holds any terminal error encountered during indexing.
	Err error
}

// Workbench represents an active in-memory analysis workspace for an inspection dataset.
type Workbench struct {
	id           string
	inspectionID string
	mu           sync.RWMutex
	closed       bool

	metadataChunks       []*khifilev6.MetadataChunk
	internPool           *khifilev6model.ReadonlyInternPool
	styleChunk           *khifilev6.TimelineStyleChunk
	styles               *styleMaps
	indexedLogBatches    [][]cel.LogData
	maxLogID             uint32
	logChunks            []*khifilev6.LogChunk
	timelineChunks       []*khifilev6.TimelineChunk
	rawTimelines         []rawTimeline
	rawTimelineItems     map[uint32]*rawTimelineItems
	seenTimelineIDs      map[uint32]bool
	searchIndex          *SearchIndex
	estimatedMemoryBytes int64

	indexMu          sync.RWMutex
	indexState       IndexState
	indexPercentage  float64
	indexMessage     string
	indexErr         error
	indexSubscribers []chan IndexProgressEvent
	cancelIndex      context.CancelFunc
	indexManager     *InspectionIndexManager
	filterJobs       *streamingutil.AsyncJobManager[*apiv1.FilterProgress, *apiv1.FilterResult]
	maskedExportJobs *streamingutil.AsyncJobManager[*apiv1.MaskedInspectionProgress, *apiv1.MaskedInspectionResult]

	stringPoolMu     sync.Mutex
	stringPoolIndex  *StringPoolIndex
	cancelStringPool context.CancelFunc
}

// rawTimeline stores intermediate flat timeline attributes to avoid holding protobuf messages in memory.
type rawTimeline struct {
	id              uint32
	parentID        uint32
	nameStringID    uint32
	timelineType    uint32
	timelineItemsID uint32
}

// rawEvent stores an intermediate timeline event referencing a log ID.
type rawEvent struct {
	logID uint32
}

// rawRevision stores an intermediate timeline revision before CEL evaluation.
type rawRevision struct {
	logID                uint32
	verbType             uint32
	stateType            uint32
	changedTime          int64
	principalStringID    uint32
	resourceBodyStructID uint32
}

// rawTimelineItems groups intermediate events and revisions for a timeline items ID.
type rawTimelineItems struct {
	id        uint32
	events    []rawEvent
	revisions []rawRevision
}

// NewWorkbench creates a new Workbench instance.
func NewWorkbench(id string, inspectionID string) *Workbench {
	return &Workbench{
		id:               id,
		inspectionID:     inspectionID,
		internPool:       khifilev6model.NewReadonlyInternPool(),
		filterJobs:       streamingutil.NewAsyncJobManager[*apiv1.FilterProgress, *apiv1.FilterResult](15*time.Second, 1*time.Minute, streamingutil.JobConcurrencySupersede),
		maskedExportJobs: streamingutil.NewAsyncJobManager[*apiv1.MaskedInspectionProgress, *apiv1.MaskedInspectionResult](15*time.Second, 1*time.Minute, streamingutil.JobConcurrencySupersede),
		rawTimelineItems: make(map[uint32]*rawTimelineItems),
		seenTimelineIDs:  make(map[uint32]bool),
	}
}

// FilterJobManager returns the AsyncJobManager tracking timeline filter jobs for this workbench.
func (w *Workbench) FilterJobManager() *streamingutil.AsyncJobManager[*apiv1.FilterProgress, *apiv1.FilterResult] {
	return w.filterJobs
}

// MaskedExportJobManager returns the AsyncJobManager tracking asynchronous masked .khi export jobs for this workbench.
func (w *Workbench) MaskedExportJobManager() *streamingutil.AsyncJobManager[*apiv1.MaskedInspectionProgress, *apiv1.MaskedInspectionResult] {
	return w.maskedExportJobs
}

// SetIndexManager sets the InspectionIndexManager used to retrieve or wait for background TrigramIndex instances.
func (w *Workbench) SetIndexManager(im *InspectionIndexManager) {
	w.indexManager = im
}

// ID returns the unique workbench identifier.
func (w *Workbench) ID() string {
	return w.id
}

// InspectionID returns the associated inspection identifier.
func (w *Workbench) InspectionID() string {
	return w.inspectionID
}

// IsClosed checks whether the workbench has been closed.
func (w *Workbench) IsClosed() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.closed
}

// SearchIndex returns the built SearchIndex for this workbench.
func (w *Workbench) SearchIndex() *SearchIndex {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.searchIndex
}

// EstimatedMemoryBytes returns the estimated in-memory footprint of this workbench in bytes, or 0 when closed.
func (w *Workbench) EstimatedMemoryBytes() int64 {
	w.mu.RLock()
	if w.closed {
		w.mu.RUnlock()
		return 0
	}
	if w.estimatedMemoryBytes > 0 {
		cached := w.estimatedMemoryBytes
		w.mu.RUnlock()
		return cached
	}
	w.mu.RUnlock()

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0
	}
	if w.estimatedMemoryBytes == 0 {
		w.estimatedMemoryBytes = w.computeEstimatedMemoryBytesLocked()
	}
	return w.estimatedMemoryBytes
}

// ReadStructYAMLs decodes the interned structs matching the given structIDs and returns a map of struct ID to YAML string representation.
// Missing or invalid struct IDs are skipped (best-effort resolution).
func (w *Workbench) ReadStructYAMLs(structIDs []uint32) (map[uint32]string, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.closed {
		return nil, ErrWorkbenchClosed
	}

	result := make(map[uint32]string)
	if len(structIDs) == 0 || w.internPool == nil {
		return result, nil
	}

	var serializer *khifilev6model.DirectYAMLSerializer
	for _, structID := range structIDs {
		if structID == 0 {
			continue
		}
		if _, exists := result[structID]; exists {
			continue
		}

		if serializer == nil {
			serializer = khifilev6model.NewDirectYAMLSerializer()
		}
		yamlStr, err := serializer.SerializeFlatStruct(structID, w.internPool)
		if err != nil {
			continue
		}

		result[structID] = yamlStr
	}

	return result, nil
}

// GetTimelineIDsForLogs retrieves the timeline IDs associated with each requested log ID.
// Missing or unreferenced log IDs return an empty slice.
func (w *Workbench) GetTimelineIDsForLogs(logIDs []uint32) (map[uint32][]uint32, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.closed {
		return nil, ErrWorkbenchClosed
	}

	result := make(map[uint32][]uint32, len(logIDs))
	for _, logID := range logIDs {
		if logID == 0 {
			continue
		}
		if _, exists := result[logID]; exists {
			continue
		}
		tls := w.searchIndex.GetTimelineIDsForLog(logID)
		if len(tls) > 0 {
			result[logID] = tls
		} else {
			result[logID] = []uint32{}
		}
	}

	return result, nil
}

// IndexStatus returns the current index construction status snapshot.
func (w *Workbench) IndexStatus() (IndexState, float64, string, error) {
	w.indexMu.RLock()
	defer w.indexMu.RUnlock()
	return w.indexState, w.indexPercentage, w.indexMessage, w.indexErr
}

// SubscribeIndexProgress creates a subscription channel for index progress updates.
// The initial state event is immediately sent to the channel.
func (w *Workbench) SubscribeIndexProgress(ctx context.Context) (<-chan IndexProgressEvent, func()) {
	ch := make(chan IndexProgressEvent, 16)

	w.indexMu.Lock()
	currentState := w.indexState
	currentPct := w.indexPercentage
	currentMsg := w.indexMessage
	currentErr := w.indexErr

	ch <- IndexProgressEvent{
		State:              currentState,
		ProgressPercentage: currentPct,
		Message:            currentMsg,
		Err:                currentErr,
	}

	if currentState != IndexStateReady && currentState != IndexStateFailed {
		w.indexSubscribers = append(w.indexSubscribers, ch)
	}
	w.indexMu.Unlock()

	unsubscribe := func() {
		w.indexMu.Lock()
		defer w.indexMu.Unlock()
		for i, sub := range w.indexSubscribers {
			if sub == ch {
				w.indexSubscribers = append(w.indexSubscribers[:i], w.indexSubscribers[i+1:]...)
				break
			}
		}
	}

	return ch, unsubscribe
}

// AwaitIndex blocks until the search index construction reaches a terminal state (Ready or Failed), or the context is canceled.
func (w *Workbench) AwaitIndex(ctx context.Context) error {
	ch, unsubscribe := w.SubscribeIndexProgress(ctx)
	defer unsubscribe()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-ch:
			if !ok {
				state, _, _, err := w.IndexStatus()
				if state == IndexStateReady {
					return nil
				}
				if state == IndexStateFailed {
					return err
				}
				return fmt.Errorf("index progress subscription closed unexpectedly")
			}
			if ev.State == IndexStateReady {
				return nil
			}
			if ev.State == IndexStateFailed {
				return ev.Err
			}
		}
	}
}

// StartAsyncIndexing initiates background trigram search index construction if not already started.
func (w *Workbench) StartAsyncIndexing(parentCtx context.Context) {
	w.indexMu.Lock()
	if w.indexState != IndexStateNotStarted {
		w.indexMu.Unlock()
		return
	}
	w.indexState = IndexStateBuilding
	w.indexPercentage = 0.0
	w.indexMessage = "Starting search index construction..."
	ctx, cancel := context.WithCancel(parentCtx)
	w.cancelIndex = cancel
	w.notifyIndexSubscribersLocked(IndexProgressEvent{
		State:              IndexStateBuilding,
		ProgressPercentage: 0.0,
		Message:            "Starting search index construction...",
	})
	w.indexMu.Unlock()

	go func() {
		w.mu.RLock()
		targetIndex := w.searchIndex
		w.mu.RUnlock()

		if targetIndex == nil {
			w.indexMu.Lock()
			w.indexState = IndexStateFailed
			w.indexErr = fmt.Errorf("search index is not initialized")
			w.indexMessage = "Search index is not initialized"
			w.notifyIndexSubscribersLocked(IndexProgressEvent{
				State:              IndexStateFailed,
				ProgressPercentage: 0.0,
				Message:            w.indexMessage,
				Err:                w.indexErr,
			})
			for _, ch := range w.indexSubscribers {
				close(ch)
			}
			w.indexSubscribers = nil
			w.indexMu.Unlock()
			return
		}

		err := w.BuildAsyncIndexesWithProgress(ctx, targetIndex, func(stage apiv1.OpenWorkbenchResponse_Stage, progressPercentage float64, message string) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}
			w.indexMu.Lock()
			w.indexPercentage = progressPercentage
			w.indexMessage = message
			w.notifyIndexSubscribersLocked(IndexProgressEvent{
				State:              IndexStateBuilding,
				ProgressPercentage: progressPercentage,
				Message:            message,
			})
			w.indexMu.Unlock()
			return nil
		})

		if err != nil {
			w.indexMu.Lock()
			w.indexState = IndexStateFailed
			w.indexErr = err
			w.indexMessage = fmt.Sprintf("Index build failed: %v", err)
			w.notifyIndexSubscribersLocked(IndexProgressEvent{
				State:              IndexStateFailed,
				ProgressPercentage: w.indexPercentage,
				Message:            w.indexMessage,
				Err:                err,
			})
			for _, ch := range w.indexSubscribers {
				close(ch)
			}
			w.indexSubscribers = nil
			w.indexMu.Unlock()
			return
		}

		w.indexMu.Lock()
		w.indexState = IndexStateReady
		w.indexPercentage = 100.0
		w.indexMessage = "Search index ready."

		w.notifyIndexSubscribersLocked(IndexProgressEvent{
			State:              IndexStateReady,
			ProgressPercentage: 100.0,
			Message:            "Search index ready.",
		})
		for _, ch := range w.indexSubscribers {
			close(ch)
		}
		w.indexSubscribers = nil
		w.indexMu.Unlock()
	}()
}

// Close marks the workbench as closed and releases in-memory chunk references.
func (w *Workbench) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	w.metadataChunks = nil
	w.internPool = nil
	w.styleChunk = nil
	w.logChunks = nil
	w.timelineChunks = nil
	w.searchIndex = nil
	w.estimatedMemoryBytes = 0
	w.mu.Unlock()

	w.indexMu.Lock()
	if w.cancelIndex != nil {
		w.cancelIndex()
		w.cancelIndex = nil
	}
	for _, ch := range w.indexSubscribers {
		close(ch)
	}
	w.indexSubscribers = nil
	w.indexMu.Unlock()

	w.stringPoolMu.Lock()
	if w.cancelStringPool != nil {
		w.cancelStringPool()
		w.cancelStringPool = nil
	}
	if w.stringPoolIndex != nil {
		w.stringPoolIndex.Close()
		w.stringPoolIndex = nil
	}
	w.stringPoolMu.Unlock()

	if w.filterJobs != nil {
		w.filterJobs.Close()
	}
	if w.maskedExportJobs != nil {
		w.maskedExportJobs.Close()
	}
}

// notifyIndexSubscribersLocked broadcasts an index progress event to all active subscribers.
// Caller must hold w.indexMu (either read or write lock).
func (w *Workbench) notifyIndexSubscribersLocked(event IndexProgressEvent) {
	for _, ch := range w.indexSubscribers {
		select {
		case ch <- event:
		default:
		}
	}
}

// computeEstimatedMemoryBytesLocked estimates the in-memory footprint of this workbench in bytes.
// Caller must hold w.mu (either read or write lock).
func (w *Workbench) computeEstimatedMemoryBytesLocked() int64 {
	var total int64
	if w.internPool != nil {
		total += w.internPool.EstimatedMemoryBytes()
	}
	if w.searchIndex != nil {
		total += w.searchIndex.EstimatedMemoryBytes()
	}
	if w.styleChunk != nil {
		total += int64(proto.Size(w.styleChunk))
	}
	for _, chunk := range w.metadataChunks {
		if chunk != nil {
			total += int64(proto.Size(chunk))
		}
	}
	return total
}
