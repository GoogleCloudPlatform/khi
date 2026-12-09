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
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/idgenerator"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/importinspection"
	"github.com/GoogleCloudPlatform/khi/pkg/server/streamingutil"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	// AccessorBrowser is the KHI frontend running in a browser.
	AccessorBrowser Accessor = iota
	// AccessorMCP is an MCP client calling KHI tools.
	AccessorMCP
)

const (
	// browserSeenWindow is how long a browser heartbeat or request keeps a workbench in use.
	// It spans three frontend heartbeat intervals, so a hidden tab, which stops heartbeating, becomes an eviction candidate soon after.
	browserSeenWindow = 45 * time.Second
	// mcpUseWindow is how long an MCP request keeps a workbench in use.
	// MCP clients call tools intermittently, so the window is longer than the browser one to avoid reloading between calls.
	mcpUseWindow = 5 * time.Minute
	// defaultArchiveMemoryExpansionFactor approximates the uncompressed in-memory Workbench footprint relative to the gzip-compressed .khi archive size for pre-load eviction.
	defaultArchiveMemoryExpansionFactor = 4
)

var (
	// ErrWorkbenchNotFound indicates that the requested inspection is not loaded, either because it was never opened or because it was evicted.
	ErrWorkbenchNotFound = errors.New("workbench not found or evicted")
	// ErrWorkbenchClosed indicates that the requested workbench has been closed.
	ErrWorkbenchClosed = errors.New("workbench has been closed")
	// ErrInspectionNotFound indicates that no inspection exists for the requested inspection ID.
	ErrInspectionNotFound = errors.New("inspection not found")
)

// Accessor identifies the kind of client that accesses a workbench, so the manager can tell whether the workbench is still in use.
type Accessor int

// LoadProgress is a snapshot of the progress of loading an inspection into a workbench.
type LoadProgress struct {
	// Stage is the current loading stage.
	Stage apiv1.OpenWorkbenchResponse_Stage
	// Percentage is the completion percentage from 0 to 100.
	Percentage float64
	// Message is a human-readable progress description.
	Message string
}

// LoadHandle tracks one shared load of an inspection into a workbench.
// Every caller that requests the same inspection while it loads receives the same handle.
type LoadHandle struct {
	done chan struct{}
	wb   *Workbench
	err  error

	mu          sync.Mutex
	progress    LoadProgress
	subscribers []chan LoadProgress
}

// WorkbenchManager keeps one shared Workbench per inspection ID for the browser and MCP.
// Workbenches stay loaded without any time limit and are evicted only when total estimated memory exceeds the configured memory budget, while always retaining at least one loaded workbench.
type WorkbenchManager struct {
	mu                   sync.Mutex
	entries              map[string]*entry
	inspectionServer     *coreinspection.InspectionTaskServer
	indexManager         *InspectionIndexManager
	maxLoadedMemoryBytes int64
	now                  func() time.Time
	openJobs             *streamingutil.AsyncJobManager[*apiv1.OpenWorkbenchSyncResponse, string]
	maskedIDGen          idgenerator.IDGenerator
}

// MaskedInspectionResult holds metadata for a newly created and registered masked inspection dataset.
type MaskedInspectionResult struct {
	// InspectionID is the unique identifier of the masked inspection.
	InspectionID string
	// InspectionName is the display name extracted from the masked archive.
	InspectionName string
	// SuggestedFilename is the suggested download filename from the masked archive.
	SuggestedFilename string
	// FileSizeBytes is the size of the masked .khi archive in bytes.
	FileSizeBytes int64
}

// MaskedExportProgressCallback receives progress updates from 0 to 100 while creating and registering a masked inspection.
type MaskedExportProgressCallback func(progressPercentage float64, message string) error

// entry is the manager's bookkeeping for one inspection.
type entry struct {
	load *LoadHandle
	// memoryBytes is the estimated in-memory footprint of this workbench in bytes.
	// While loading, it holds a pre-load estimate; once loaded, it stores wb.EstimatedMemoryBytes().
	memoryBytes int64
	// lastAccess is the last time a request used the workbench. It orders eviction candidates.
	lastAccess time.Time
	// browserSeenAt is the last time a browser opened the workbench, sent a heartbeat or made a request.
	browserSeenAt time.Time
	// mcpUsedAt is the last time an MCP request used the workbench.
	mcpUsedAt time.Time
}

func newLoadHandle() *LoadHandle {
	return &LoadHandle{
		done: make(chan struct{}),
		progress: LoadProgress{
			Stage:   apiv1.OpenWorkbenchResponse_STAGE_INITIALIZING,
			Message: "Initializing workbench...",
		},
	}
}

// Progress returns the latest loading progress.
func (h *LoadHandle) Progress() LoadProgress {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.progress
}

// Wait blocks until loading finishes or ctx is done, forwarding progress updates to onProgress.
// Cancelling ctx stops only this wait; loading continues for the other callers.
func (h *LoadHandle) Wait(ctx context.Context, onProgress ProgressCallback) (*Workbench, error) {
	ch, unsubscribe := h.subscribe()
	defer unsubscribe()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-h.done:
			if h.err != nil {
				return nil, h.err
			}
			if err := onProgress(apiv1.OpenWorkbenchResponse_STAGE_READY, 100, "Workbench ready."); err != nil {
				return nil, err
			}
			return h.wb, nil
		case p := <-ch:
			if p.Stage != apiv1.OpenWorkbenchResponse_STAGE_READY {
				if err := onProgress(p.Stage, p.Percentage, p.Message); err != nil {
					return nil, err
				}
			}
		}
	}
}

// subscribe registers a channel that receives the current progress immediately and every later update.
// Updates are dropped when the subscriber falls behind, because only the latest progress matters.
func (h *LoadHandle) subscribe() (<-chan LoadProgress, func()) {
	ch := make(chan LoadProgress, 16)
	h.mu.Lock()
	ch <- h.progress
	h.subscribers = append(h.subscribers, ch)
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		for i, sub := range h.subscribers {
			if sub == ch {
				copy(h.subscribers[i:], h.subscribers[i+1:])
				h.subscribers[len(h.subscribers)-1] = nil
				h.subscribers = h.subscribers[:len(h.subscribers)-1]
				break
			}
		}
	}
}

// report records a progress update and broadcasts it to subscribers. It implements ProgressCallback.
func (h *LoadHandle) report(stage apiv1.OpenWorkbenchResponse_Stage, progressPercentage float64, message string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.progress = LoadProgress{Stage: stage, Percentage: progressPercentage, Message: message}
	for _, ch := range h.subscribers {
		select {
		case ch <- h.progress:
		default:
		}
	}
	return nil
}

// finish stores the load result and wakes every waiter.
func (h *LoadHandle) finish(wb *Workbench, err error) {
	if err == nil {
		h.mu.Lock()
		h.progress = LoadProgress{Stage: apiv1.OpenWorkbenchResponse_STAGE_READY, Percentage: 100, Message: "Workbench ready."}
		h.mu.Unlock()
	}
	h.wb = wb
	h.err = err
	close(h.done)
}

// isLoaded reports whether loading finished successfully.
func (h *LoadHandle) isLoaded() bool {
	select {
	case <-h.done:
		return h.err == nil
	default:
		return false
	}
}

// NewWorkbenchManager creates a WorkbenchManager that keeps loaded workbenches within maxLoadedMemoryBytes, while always retaining at least one loaded workbench and never evicting loads in progress.
func NewWorkbenchManager(inspectionServer *coreinspection.InspectionTaskServer, indexManager *InspectionIndexManager, maxLoadedMemoryBytes int64) *WorkbenchManager {
	if indexManager == nil {
		panic("indexManager is required")
	}
	if maxLoadedMemoryBytes <= 0 {
		panic("maxLoadedMemoryBytes must be positive")
	}
	return &WorkbenchManager{
		entries:              make(map[string]*entry),
		inspectionServer:     inspectionServer,
		indexManager:         indexManager,
		maxLoadedMemoryBytes: maxLoadedMemoryBytes,
		now:                  time.Now,
		openJobs:             streamingutil.NewAsyncJobManager[*apiv1.OpenWorkbenchSyncResponse, string](15*time.Second, 1*time.Minute),
		maskedIDGen:          idgenerator.NewPrefixIDGenerator("inspection-masked-"),
	}
}

// IndexManager returns the InspectionIndexManager associated with this manager.
func (m *WorkbenchManager) IndexManager() *InspectionIndexManager {
	return m.indexManager
}

// OpenJobManager returns the AsyncJobManager tracking asynchronous workbench open tasks.
func (m *WorkbenchManager) OpenJobManager() *streamingutil.AsyncJobManager[*apiv1.OpenWorkbenchSyncResponse, string] {
	return m.openJobs
}

// Load returns the handle of the workbench for the inspection without blocking.
// It starts loading when the inspection is neither loaded nor loading, evicting other workbenches first if total estimated memory would exceed the memory budget.
// Loading runs detached from any caller, so it continues after the caller returns.
func (m *WorkbenchManager) Load(inspectionID string, accessor Accessor) *LoadHandle {
	m.mu.Lock()
	now := m.now()
	if e, ok := m.entries[inspectionID]; ok {
		e.touch(accessor, now)
		m.mu.Unlock()
		return e.load
	}
	m.mu.Unlock()

	incomingEstimate := m.estimateIncomingMemoryBytes(inspectionID)

	m.mu.Lock()
	now = m.now()
	if e, ok := m.entries[inspectionID]; ok {
		e.touch(accessor, now)
		m.mu.Unlock()
		return e.load
	}
	evicted := m.evictForNewLoadLocked(now, incomingEstimate)
	e := &entry{
		load:        newLoadHandle(),
		memoryBytes: incomingEstimate,
	}
	e.touch(accessor, now)
	m.entries[inspectionID] = e
	m.mu.Unlock()

	for _, wb := range evicted {
		wb.Close()
	}
	go m.runLoad(inspectionID, e)
	return e.load
}

// Open returns the workbench for the inspection, loading it if needed, and blocks until loading finishes or ctx is done.
func (m *WorkbenchManager) Open(ctx context.Context, inspectionID string, accessor Accessor, onProgress ProgressCallback) (*Workbench, error) {
	return m.Load(inspectionID, accessor).Wait(ctx, onProgress)
}

// Get returns the loaded workbench for the inspection and records the access.
// It returns ErrWorkbenchNotFound when the inspection is not loaded yet or was evicted.
func (m *WorkbenchManager) Get(inspectionID string, accessor Accessor) (*Workbench, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[inspectionID]
	if !ok || !e.load.isLoaded() {
		return nil, ErrWorkbenchNotFound
	}
	e.touch(accessor, m.now())
	return e.load.wb, nil
}

// Heartbeat records that a browser is still showing the inspection and reports whether its workbench is loaded.
// It does not update the last access time, so a tab left open does not keep its workbench ahead of recently used ones.
func (m *WorkbenchManager) Heartbeat(inspectionID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[inspectionID]
	if !ok || !e.load.isLoaded() {
		return false
	}
	e.browserSeenAt = m.now()
	return true
}

// MarkBrowserClosed records that a browser stopped showing the inspection, which makes its workbench an eviction candidate.
// The workbench stays loaded because other browsers or MCP may share it. Unknown inspection IDs are ignored.
func (m *WorkbenchManager) MarkBrowserClosed(inspectionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.entries[inspectionID]; ok {
		e.browserSeenAt = time.Time{}
	}
}

// CreateMaskedInspection exports a masked copy of the active workbench's inspection dataset and registers it in InspectionTaskServer.
func (m *WorkbenchManager) CreateMaskedInspection(
	ctx context.Context,
	workbenchID string,
	rules []khifilev6model.MaskRule,
	onProgress MaskedExportProgressCallback,
) (*MaskedInspectionResult, error) {
	if m.inspectionServer == nil {
		return nil, errors.New("inspection server is not available")
	}

	report := func(pct float64, message string) error {
		if onProgress == nil {
			return nil
		}
		return onProgress(pct, message)
	}

	wb, err := m.Get(workbenchID, AccessorBrowser)
	if err != nil {
		return nil, err
	}

	if err := report(0, "Opening source inspection dataset..."); err != nil {
		return nil, err
	}

	reader, totalSize, err := m.loadInspectionData(wb.InspectionID())
	if err != nil {
		return nil, fmt.Errorf("failed to load source inspection data: %w", err)
	}
	defer reader.Close()

	destDir := os.TempDir()
	if m.indexManager != nil && m.indexManager.DataDir() != "" {
		destDir = m.indexManager.DataDir()
	}
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create destination directory: %w", err)
	}

	newInspectionID := m.maskedIDGen.Generate()
	tmpPath := filepath.Join(destDir, newInspectionID+".khi.tmp")
	finalPath := filepath.Join(destDir, newInspectionID+".khi")

	tmpFile, err := os.Create(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("failed to create temporary masked inspection file: %w", err)
	}
	cleanupTmp := true
	defer func() {
		_ = tmpFile.Close()
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	replacer := khifilev6model.NewMaskReplacer(rules)
	if err := khifilev6model.ExportMaskedKHIFile(
		ctx,
		reader,
		totalSize,
		tmpFile,
		replacer,
		func(progress float64, message string) error {
			return report(5.0+progress*83.0, message)
		},
	); err != nil {
		return nil, fmt.Errorf("failed to write masked KHI archive: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return nil, fmt.Errorf("failed to flush masked KHI archive: %w", err)
	}

	if err := report(90, "Validating masked .khi archive..."); err != nil {
		return nil, err
	}

	header, metadataMap, err := importinspection.ValidateAndExtractMetadata(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("failed to validate masked KHI archive: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := report(96, "Registering masked inspection dataset..."); err != nil {
		return nil, err
	}

	if err := os.Rename(tmpPath, finalPath); err != nil {
		return nil, fmt.Errorf("failed to persist masked KHI archive: %w", err)
	}
	cleanupTmp = false

	store := inspectioncore.NewFileSystemInspectionResultRepository(finalPath)
	fileSize, err := store.GetInspectionResultSizeInBytes()
	if err != nil {
		return nil, fmt.Errorf("failed to inspect masked KHI archive size: %w", err)
	}
	header.FileSize = fileSize

	m.inspectionServer.RegisterImportedInspection(newInspectionID, store, metadataMap)

	if m.indexManager != nil {
		m.indexManager.InvalidateInspectionIndex(newInspectionID)
		m.indexManager.StartAsyncIndexing(context.Background(), newInspectionID)
	}

	if err := report(100, "Masked inspection ready for download."); err != nil {
		return nil, err
	}

	return &MaskedInspectionResult{
		InspectionID:      newInspectionID,
		InspectionName:    header.InspectionName,
		SuggestedFilename: header.SuggestedFileName,
		FileSizeBytes:     int64(fileSize),
	}, nil
}

// evictForNewLoadLocked removes loaded workbenches until total estimated memory plus incomingEstimate fits in the memory budget, and returns them for closing.
// Workbenches still loading are never evicted, so the budget can be exceeded temporarily when many loads run at once.
func (m *WorkbenchManager) evictForNewLoadLocked(now time.Time, incomingEstimate int64) []*Workbench {
	var evicted []*Workbench
	for m.needsPreLoadEvictionLocked(incomingEstimate) {
		victimID, inUse := m.pickEvictionVictimLocked(now, "")
		if victimID == "" {
			break
		}
		evicted = append(evicted, m.removeVictimLocked(victimID, inUse))
	}
	return evicted
}

// evictOverBudgetLocked removes loaded workbenches other than protectID until total estimated memory fits in the memory budget.
// Excluding protectID guarantees at least one loaded workbench remains resident even if it alone exceeds the budget.
func (m *WorkbenchManager) evictOverBudgetLocked(now time.Time, protectID string) []*Workbench {
	var evicted []*Workbench
	for m.totalMemoryBytesLocked() > m.maxLoadedMemoryBytes {
		victimID, inUse := m.pickEvictionVictimLocked(now, protectID)
		if victimID == "" {
			break
		}
		evicted = append(evicted, m.removeVictimLocked(victimID, inUse))
	}
	return evicted
}

func (m *WorkbenchManager) needsPreLoadEvictionLocked(incomingEstimate int64) bool {
	total := m.totalMemoryBytesLocked()
	if incomingEstimate > 0 {
		return total+incomingEstimate > m.maxLoadedMemoryBytes
	}
	return total >= m.maxLoadedMemoryBytes
}

func (m *WorkbenchManager) totalMemoryBytesLocked() int64 {
	var total int64
	for _, e := range m.entries {
		total += e.memoryBytes
	}
	return total
}

func (m *WorkbenchManager) removeVictimLocked(victimID string, inUse bool) *Workbench {
	victim := m.entries[victimID]
	delete(m.entries, victimID)
	slog.Info("evicted a workbench to load another inspection",
		"inspectionID", victimID,
		"reason", evictionReason(inUse),
		"lastAccess", victim.lastAccess,
		"memoryBytes", victim.memoryBytes,
		"maxLoadedMemoryBytes", m.maxLoadedMemoryBytes)
	return victim.load.wb
}

// pickEvictionVictimLocked returns the loaded entry other than excludeID with the oldest last access, preferring entries that are not in use.
// It falls back to an entry in use because refusing the load would stop users from opening another inspection.
// It returns an empty ID when no eligible entry is loaded.
func (m *WorkbenchManager) pickEvictionVictimLocked(now time.Time, excludeID string) (victimID string, inUse bool) {
	var idleID, busyID string
	var idleAccess, busyAccess time.Time
	for id, e := range m.entries {
		if id == excludeID || !e.load.isLoaded() {
			continue
		}
		if e.inUse(now) {
			if busyID == "" || e.lastAccess.Before(busyAccess) {
				busyID, busyAccess = id, e.lastAccess
			}
			continue
		}
		if idleID == "" || e.lastAccess.Before(idleAccess) {
			idleID, idleAccess = id, e.lastAccess
		}
	}
	if idleID != "" {
		return idleID, false
	}
	return busyID, busyID != ""
}

// estimateIncomingMemoryBytes approximates the memory footprint of an inspection before loading from its compressed archive size.
func (m *WorkbenchManager) estimateIncomingMemoryBytes(inspectionID string) int64 {
	if m.inspectionServer == nil {
		return 0
	}
	task := m.inspectionServer.GetInspection(inspectionID)
	if task == nil {
		return 0
	}
	result, err := task.Result()
	if err != nil || result == nil || result.ResultStore == nil {
		return 0
	}
	size, err := result.ResultStore.GetInspectionResultSizeInBytes()
	if err != nil || size <= 0 {
		return 0
	}
	return int64(size) * defaultArchiveMemoryExpansionFactor
}

// runLoad loads the inspection for the entry, trims entries over the memory budget using its measured footprint, and publishes the result to its handle.
// A failed load removes the entry so that the next request starts a fresh load.
func (m *WorkbenchManager) runLoad(inspectionID string, e *entry) {
	wb, err := m.loadWorkbench(inspectionID, e.load.report)
	if err != nil {
		m.mu.Lock()
		if m.entries[inspectionID] == e {
			delete(m.entries, inspectionID)
		}
		m.mu.Unlock()
		e.load.finish(wb, err)
		return
	}

	m.mu.Lock()
	if m.entries[inspectionID] == e {
		e.memoryBytes = wb.EstimatedMemoryBytes()
	}
	evicted := m.evictOverBudgetLocked(m.now(), inspectionID)
	m.mu.Unlock()

	for _, victim := range evicted {
		victim.Close()
	}
	e.load.finish(wb, nil)
}

// loadWorkbench reads the inspection result into a new Workbench and starts building its search index.
func (m *WorkbenchManager) loadWorkbench(inspectionID string, onProgress ProgressCallback) (*Workbench, error) {
	reader, totalSize, err := m.loadInspectionData(inspectionID)
	if err != nil {
		return nil, fmt.Errorf("failed to load inspection data: %w", err)
	}
	defer reader.Close()

	if err := onProgress(apiv1.OpenWorkbenchResponse_STAGE_READING_FILE, 10, "Opening inspection dataset..."); err != nil {
		return nil, err
	}

	// The load is shared by every caller, so no single caller's context may cancel it.
	wb, err := NewFromReader(context.Background(), inspectionID, inspectionID, reader, totalSize, onProgress)
	if err != nil {
		return nil, err
	}
	wb.SetIndexManager(m.indexManager)
	wb.StartAsyncIndexing(context.Background())
	return wb, nil
}

// loadInspectionData loads the KHI result reader and byte size for the given inspection ID.
func (m *WorkbenchManager) loadInspectionData(inspectionID string) (io.ReadCloser, int64, error) {
	currentTask := m.inspectionServer.GetInspection(inspectionID)
	if currentTask == nil {
		return nil, 0, fmt.Errorf("%w: %s", ErrInspectionNotFound, inspectionID)
	}
	result, err := currentTask.Result()
	if err != nil {
		return nil, 0, err
	}
	size, err := result.ResultStore.GetInspectionResultSizeInBytes()
	if err != nil {
		return nil, 0, err
	}
	reader, err := result.ResultStore.GetRangeReader(0, int64(size))
	if err != nil {
		return nil, 0, err
	}
	return reader, int64(size), nil
}

// inUse reports whether a browser is still showing the workbench or MCP used it recently.
func (e *entry) inUse(now time.Time) bool {
	return now.Sub(e.browserSeenAt) < browserSeenWindow || now.Sub(e.mcpUsedAt) < mcpUseWindow
}

// touch records an access by the given accessor at now.
func (e *entry) touch(accessor Accessor, now time.Time) {
	e.lastAccess = now
	switch accessor {
	case AccessorBrowser:
		e.browserSeenAt = now
	case AccessorMCP:
		e.mcpUsedAt = now
	}
}

func evictionReason(inUse bool) string {
	if inUse {
		return "memory budget exceeded and every loaded workbench is in use; evicted the least recently accessed one"
	}
	return "memory budget exceeded; evicted the least recently accessed workbench not in use"
}
