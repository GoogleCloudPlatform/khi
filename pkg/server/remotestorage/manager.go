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

package remotestorage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"

	"github.com/GoogleCloudPlatform/khi/pkg/common/idgenerator"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/server/importinspection"
	"github.com/GoogleCloudPlatform/khi/pkg/server/streamingutil"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	// TransferKindImport identifies an asynchronous remote-to-local import transfer.
	TransferKindImport TransferKind = iota
	// TransferKindSave identifies an asynchronous local-to-remote save transfer.
	TransferKindSave
)

const (
	defaultTransferAbandonTimeout = 2 * time.Minute
	defaultTransferRetentionTTL   = 5 * time.Minute
	khiArchiveExtension           = ".khi"
	fallbackSaveStem              = "inspection"
)

// TransferKind distinguishes asynchronous import transfers from save transfers.
type TransferKind int

// ImportRequest specifies the remote target and provider parameters for importing a .khi archive.
type ImportRequest struct {
	// EntryID is the backend-specific identifier of the remote file; mutually exclusive with URI.
	EntryID string
	// URI is the remote storage URI of the file when SupportsURILookup is enabled; mutually exclusive with EntryID.
	URI string
	// Parameters carries provider-specific request parameters keyed by ParameterSpec.Key.
	Parameters map[string]string
}

// ImportResult describes the locally registered inspection created from a remote .khi archive.
type ImportResult struct {
	// InspectionID is the unique identifier assigned to the imported inspection.
	InspectionID string
	// InspectionName is the unique display name assigned after registration.
	InspectionName string
	// FileSizeBytes is the validated size of the persisted .khi archive in bytes.
	FileSizeBytes int64
	// SourceEntry holds metadata describing the remote file that was imported.
	SourceEntry Entry
}

// SaveRequest specifies the local inspection and remote destination options for uploading a .khi archive.
type SaveRequest struct {
	// InspectionID identifies the completed local inspection to upload.
	InspectionID string
	// FolderID identifies the target remote folder, or empty for the backend default folder.
	FolderID string
	// FileName is the optional target filename; empty derives a sanitized .khi filename from metadata.
	FileName string
	// ConflictPolicy controls how existing files with the same name are handled.
	ConflictPolicy ConflictPolicy
	// Parameters carries provider-specific request parameters keyed by ParameterSpec.Key.
	Parameters map[string]string
}

// SaveResult describes the remote entry created or overwritten by a save operation.
type SaveResult struct {
	// SavedEntry holds the metadata of the saved remote entry.
	SavedEntry Entry
	// Overwritten reports whether the save replaced an existing remote file.
	Overwritten bool
}

// TransferStatus captures the live or terminal state of an asynchronous remote storage transfer.
type TransferStatus struct {
	// TransferID is the unique identifier used to wait on or cancel the transfer.
	TransferID string
	// Kind indicates whether the transfer is an import or a save operation.
	Kind TransferKind
	// IsDone reports whether the transfer has finished execution.
	IsDone bool
	// Progress holds the latest transfer progress reported by the provider.
	Progress TransferProgress
	// HasProgress reports whether at least one progress update has been recorded.
	HasProgress bool
	// ImportResult holds the completed import metadata when Kind is TransferKindImport, IsDone is true, and Err is nil.
	ImportResult *ImportResult
	// SaveResult holds the completed save metadata when Kind is TransferKindSave, IsDone is true, and Err is nil.
	SaveResult *SaveResult
	// Err holds the terminal error if the transfer failed or was canceled.
	Err error
}

// Manager coordinates a single optional remote storage Provider with local inspection storage, indexing, and async transfer tracking.
type Manager struct {
	provider         Provider
	inspectionServer *coreinspection.InspectionTaskServer
	indexManager     *workbench.InspectionIndexManager
	dataDir          string
	idGenerator      idgenerator.IDGenerator
	closeCtx         context.Context
	closeCancel      context.CancelFunc
	importMu         sync.Mutex
	closed           bool
	completedImports map[string]cachedImport
	inFlightImports  map[string]*inFlightImport
	importJobs       *streamingutil.AsyncJobManager[TransferProgress, *ImportResult]
	saveJobs         *streamingutil.AsyncJobManager[TransferProgress, *SaveResult]
}

type cachedImport struct {
	result    ImportResult
	paramsKey string
}

type inFlightImport struct {
	done      chan struct{}
	paramsKey string
	isURI     bool
	skipCache bool
	canceled  bool
	err       error
}

type importSlot struct {
	cached         *ImportResult
	ownFlight      *inFlightImport
	existingFlight *inFlightImport
}

type resolvedInspectionArchive struct {
	store     inspectioncore.Store
	sizeBytes int64
	header    *inspectionmetadata.HeaderMetadata
}

// NewManager creates a Manager backed by provider, inspectionServer, and optional indexManager.
// A nil provider disables remote storage operations, and a nil indexManager disables post-import async indexing.
func NewManager(
	provider Provider,
	inspectionServer *coreinspection.InspectionTaskServer,
	indexManager *workbench.InspectionIndexManager,
) *Manager {
	if inspectionServer == nil {
		panic("inspectionServer is required")
	}

	dataDir := os.TempDir()
	if ioConfig := inspectionServer.IOConfig(); ioConfig != nil && ioConfig.DataDestination != "" {
		dataDir = ioConfig.DataDestination
	}

	closeCtx, closeCancel := context.WithCancel(context.Background())

	return &Manager{
		provider:         provider,
		inspectionServer: inspectionServer,
		indexManager:     indexManager,
		dataDir:          dataDir,
		idGenerator:      idgenerator.NewPrefixIDGenerator("inspection-imported-"),
		closeCtx:         closeCtx,
		closeCancel:      closeCancel,
		completedImports: make(map[string]cachedImport),
		inFlightImports:  make(map[string]*inFlightImport),
		importJobs: streamingutil.NewAsyncJobManager[TransferProgress, *ImportResult](
			defaultTransferAbandonTimeout,
			defaultTransferRetentionTTL,
			streamingutil.JobConcurrencyConcurrent,
		),
		saveJobs: streamingutil.NewAsyncJobManager[TransferProgress, *SaveResult](
			defaultTransferAbandonTimeout,
			defaultTransferRetentionTTL,
			streamingutil.JobConcurrencyConcurrent,
		),
	}
}

// Close stops background transfer cleaners and cancels any in-flight imports and asynchronous transfers.
func (m *Manager) Close() {
	m.importMu.Lock()
	m.closed = true
	m.importMu.Unlock()

	m.closeCancel()
	m.importJobs.Close()
	m.saveJobs.Close()
}

// Enabled reports whether a remote storage provider is configured.
func (m *Manager) Enabled() bool {
	return m.provider != nil
}

// Info returns the configured provider metadata and true, or zero value and false when disabled.
func (m *Manager) Info() (ProviderInfo, bool) {
	if m.provider == nil {
		return ProviderInfo{}, false
	}
	return m.provider.Info(), true
}

// ListEntries delegates listing to the active provider after verifying the listing capability.
func (m *Manager) ListEntries(ctx context.Context, req ListRequest) (*ListResult, error) {
	if m.provider == nil {
		return nil, ErrDisabled
	}
	if !m.provider.Info().Capabilities.CanList {
		return nil, fmt.Errorf("%w: remote storage provider does not support listing", ErrPermissionDenied)
	}
	return m.provider.ListEntries(ctx, req)
}

// Import downloads a remote .khi archive to a temporary file, validates and registers it locally,
// and starts background indexing when an indexManager is configured.
// Repeated imports of the same normalized source reuse the registered inspection while it remains
// available, and concurrent imports of the same source wait for the active download.
// Passing a nil onProgress disables progress notifications.
func (m *Manager) Import(ctx context.Context, req ImportRequest, onProgress ProgressFunc) (*ImportResult, error) {
	downloadReq, err := m.validateImportRequest(req)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	paramsKey := buildNormalizedParametersKey(downloadReq.Parameters)
	sourceKey := buildImportSourceKey(downloadReq, paramsKey)
	notifiedWaiting := false

	for {
		slot, err := m.acquireImportSlot(sourceKey, paramsKey, downloadReq.URI != "")
		if err != nil {
			return nil, err
		}
		if slot.cached != nil {
			return emitCachedImportResult(slot.cached, onProgress)
		}
		if slot.ownFlight != nil {
			return m.runLeadingImport(ctx, sourceKey, downloadReq, slot.ownFlight, onProgress)
		}
		if err := m.waitForInFlightImport(ctx, slot.existingFlight, onProgress, &notifiedWaiting); err != nil {
			return nil, err
		}
	}
}

// Save validates that the local inspection archive is ready and streams it to the active remote storage provider.
func (m *Manager) Save(ctx context.Context, req SaveRequest, onProgress ProgressFunc) (*SaveResult, error) {
	if err := m.validateSaveRequest(req); err != nil {
		return nil, err
	}

	inspectionID := strings.TrimSpace(req.InspectionID)
	archive, err := m.resolveInspectionArchive(inspectionID)
	if err != nil {
		return nil, err
	}

	var suggestedFileName, inspectionName string
	if archive.header != nil {
		suggestedFileName = archive.header.SuggestedFileName
		inspectionName = archive.header.InspectionName
	}
	fileName, err := resolveSaveFileName(req.FileName, suggestedFileName, inspectionName, inspectionID)
	if err != nil {
		return nil, err
	}

	reader, err := openArchiveReader(archive.store, archive.sizeBytes)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	uploadRes, err := m.provider.UploadEntry(ctx, UploadRequest{
		FolderID:       req.FolderID,
		FileName:       fileName,
		TotalSizeBytes: archive.sizeBytes,
		ConflictPolicy: req.ConflictPolicy,
		Parameters:     req.Parameters,
	}, reader, onProgress)
	if err != nil {
		return nil, err
	}
	if uploadRes == nil {
		return nil, errors.New("remote storage provider returned nil upload result")
	}
	if uploadRes.Overwritten {
		m.invalidateCachedImportsForOverwrite(uploadRes.Entry.ID, req.Parameters)
	}

	return &SaveResult{
		SavedEntry:  uploadRes.Entry,
		Overwritten: uploadRes.Overwritten,
	}, nil
}

// PollImport starts a new asynchronous import job when jobID is empty or polls an existing import job.
func (m *Manager) PollImport(
	ctx context.Context,
	jobID string,
	fastWait time.Duration,
	req ImportRequest,
) (*streamingutil.PollStatus[TransferProgress, *ImportResult], error) {
	if jobID == "" {
		if _, err := m.validateImportRequest(req); err != nil {
			return nil, err
		}
	}
	return m.importJobs.Poll(ctx, jobID, fastWait, func(jobCtx context.Context, onProgress func(TransferProgress) error) (*ImportResult, error) {
		return m.Import(jobCtx, req, onProgress)
	})
}

// CancelImport cancels a tracked asynchronous import job and reports whether it was found.
func (m *Manager) CancelImport(jobID string) bool {
	return m.importJobs.Cancel(jobID)
}

// PollSave starts a new asynchronous save job when jobID is empty or polls an existing save job.
func (m *Manager) PollSave(
	ctx context.Context,
	jobID string,
	fastWait time.Duration,
	req SaveRequest,
) (*streamingutil.PollStatus[TransferProgress, *SaveResult], error) {
	if jobID == "" {
		if err := m.validateSaveRequest(req); err != nil {
			return nil, err
		}
	}
	return m.saveJobs.Poll(ctx, jobID, fastWait, func(jobCtx context.Context, onProgress func(TransferProgress) error) (*SaveResult, error) {
		return m.Save(jobCtx, req, onProgress)
	})
}

// CancelSave cancels a tracked asynchronous save job and reports whether it was found.
func (m *Manager) CancelSave(jobID string) bool {
	return m.saveJobs.Cancel(jobID)
}

// StartImportTransfer starts an asynchronous import transfer and waits up to inlineWait for fast completion.
func (m *Manager) StartImportTransfer(ctx context.Context, req ImportRequest, inlineWait time.Duration) (*TransferStatus, error) {
	status, err := m.PollImport(ctx, "", inlineWait, req)
	if err != nil {
		return nil, err
	}
	return importPollStatusToTransferStatus(status), nil
}

// StartSaveTransfer starts an asynchronous save transfer and waits up to inlineWait for fast completion.
func (m *Manager) StartSaveTransfer(ctx context.Context, req SaveRequest, inlineWait time.Duration) (*TransferStatus, error) {
	status, err := m.PollSave(ctx, "", inlineWait, req)
	if err != nil {
		return nil, err
	}
	return savePollStatusToTransferStatus(status), nil
}

// WaitTransfer waits up to waitTimeout for the tracked import or save transfer to complete or returns an immediate snapshot when waitTimeout <= 0.
func (m *Manager) WaitTransfer(ctx context.Context, transferID string, waitTimeout time.Duration) (*TransferStatus, error) {
	importStatus, err := m.importJobs.Wait(ctx, transferID, waitTimeout)
	if err == nil {
		return importPollStatusToTransferStatus(importStatus), nil
	}
	if connect.CodeOf(err) != connect.CodeNotFound {
		return nil, err
	}

	saveStatus, err := m.saveJobs.Wait(ctx, transferID, waitTimeout)
	if err == nil {
		return savePollStatusToTransferStatus(saveStatus), nil
	}
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil, fmt.Errorf("%w: transfer %q not found or expired", ErrNotFound, transferID)
	}
	return nil, err
}

// CancelTransfer cancels the tracked import or save transfer and waits for its runner to terminate.
func (m *Manager) CancelTransfer(ctx context.Context, transferID string) (*TransferStatus, error) {
	importStatus, err := m.importJobs.CancelAndWait(ctx, transferID)
	if err == nil {
		return importPollStatusToTransferStatus(importStatus), nil
	}
	if connect.CodeOf(err) != connect.CodeNotFound {
		return nil, err
	}

	saveStatus, err := m.saveJobs.CancelAndWait(ctx, transferID)
	if err == nil {
		return savePollStatusToTransferStatus(saveStatus), nil
	}
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil, fmt.Errorf("%w: transfer %q not found or expired", ErrNotFound, transferID)
	}
	return nil, err
}

// acquireImportSlot resolves whether the caller hits a live cached import, waits on an active flight,
// or becomes the leader for sourceKey.
func (m *Manager) acquireImportSlot(sourceKey string, paramsKey string, isURI bool) (importSlot, error) {
	m.importMu.Lock()
	defer m.importMu.Unlock()

	if m.closed {
		return importSlot{}, context.Canceled
	}
	if cached, ok := m.completedImports[sourceKey]; ok {
		if m.inspectionServer.GetInspection(cached.result.InspectionID) != nil {
			return importSlot{cached: cloneImportResult(cached.result)}, nil
		}
		delete(m.completedImports, sourceKey)
	}
	if existing, ok := m.inFlightImports[sourceKey]; ok {
		return importSlot{existingFlight: existing}, nil
	}

	ownFlight := &inFlightImport{
		done:      make(chan struct{}),
		paramsKey: paramsKey,
		isURI:     isURI,
	}
	m.inFlightImports[sourceKey] = ownFlight
	return importSlot{ownFlight: ownFlight}, nil
}

// runLeadingImport executes a deduplicated import as the active leader and notifies waiters on completion.
// Passing a nil onProgress disables progress notifications.
func (m *Manager) runLeadingImport(
	ctx context.Context,
	sourceKey string,
	downloadReq DownloadRequest,
	ownFlight *inFlightImport,
	onProgress ProgressFunc,
) (*ImportResult, error) {
	runCtx, cancelRun := context.WithCancel(ctx)
	stopCloseWatch := context.AfterFunc(m.closeCtx, cancelRun)

	var callbackFailed atomic.Bool
	var result ImportResult
	var runErr error

	defer func() {
		stopCloseWatch()
		cancelRun()
		canceled := ctx.Err() != nil || callbackFailed.Load() || m.closeCtx.Err() != nil
		m.finishLeadingImport(sourceKey, ownFlight, result, runErr, canceled)
	}()

	var trackedProgress ProgressFunc
	if onProgress != nil {
		trackedProgress = func(progress TransferProgress) error {
			if err := onProgress(progress); err != nil {
				callbackFailed.Store(true)
				return err
			}
			return nil
		}
	}

	result, runErr = m.executeImport(runCtx, downloadReq, trackedProgress)
	if runErr != nil {
		return nil, runErr
	}
	return cloneImportResult(result), nil
}

// executeImport downloads, validates, registers, and schedules indexing for a single remote .khi archive.
func (m *Manager) executeImport(
	ctx context.Context,
	downloadReq DownloadRequest,
	onProgress ProgressFunc,
) (ImportResult, error) {
	tempFile, err := os.CreateTemp(m.dataDir, "remote-import-*.khi.tmp")
	if err != nil {
		return ImportResult{}, fmt.Errorf("failed to create temporary import file: %w", err)
	}
	tempFilePath := tempFile.Name()
	defer os.Remove(tempFilePath)

	sourceEntry, downloadErr := m.provider.DownloadEntry(ctx, downloadReq, tempFile, onProgress)
	closeErr := tempFile.Close()
	if downloadErr != nil {
		return ImportResult{}, downloadErr
	}
	if closeErr != nil {
		return ImportResult{}, fmt.Errorf("failed to close temporary import file: %w", closeErr)
	}
	if err := ctx.Err(); err != nil {
		return ImportResult{}, err
	}

	finalized, err := importinspection.RegisterKHIFile(m.inspectionServer, tempFilePath, m.dataDir, m.idGenerator)
	if err != nil {
		if errors.Is(err, importinspection.ErrInvalidKHIFile) {
			return ImportResult{}, fmt.Errorf("%w: %w", ErrInvalidKHIFile, err)
		}
		return ImportResult{}, fmt.Errorf("failed to register imported inspection: %w", err)
	}

	if m.indexManager != nil {
		m.indexManager.InvalidateInspectionIndex(finalized.InspectionID)
		m.indexManager.StartAsyncIndexing(context.WithoutCancel(ctx), finalized.InspectionID)
	}

	var entry Entry
	if sourceEntry != nil {
		entry = *sourceEntry
	}
	return ImportResult{
		InspectionID:   finalized.InspectionID,
		InspectionName: finalized.InspectionName,
		FileSizeBytes:  finalized.FileSize,
		SourceEntry:    entry,
	}, nil
}

// finishLeadingImport publishes the terminal state of ownFlight, caches eligible successes, and wakes waiters.
func (m *Manager) finishLeadingImport(
	sourceKey string,
	ownFlight *inFlightImport,
	result ImportResult,
	err error,
	canceled bool,
) {
	m.importMu.Lock()
	if m.inFlightImports[sourceKey] == ownFlight {
		delete(m.inFlightImports, sourceKey)
	}
	ownFlight.err = err
	ownFlight.canceled = canceled
	if err == nil && !ownFlight.canceled && !m.closed && !ownFlight.skipCache {
		m.completedImports[sourceKey] = cachedImport{
			result:    result,
			paramsKey: ownFlight.paramsKey,
		}
	}
	m.importMu.Unlock()

	close(ownFlight.done)
}

// waitForInFlightImport notifies waiting progress once (when onProgress is non-nil) and blocks until flight completes, ctx is canceled, or the Manager closes.
func (m *Manager) waitForInFlightImport(
	ctx context.Context,
	flight *inFlightImport,
	onProgress ProgressFunc,
	notifiedWaiting *bool,
) error {
	if onProgress != nil && !*notifiedWaiting {
		*notifiedWaiting = true
		if err := onProgress(TransferProgress{
			ProgressPercentage: 0,
			Message:            "Waiting for in-progress import",
		}); err != nil {
			return err
		}
	}
	select {
	case <-flight.done:
		if flight.err != nil && !flight.canceled {
			return flight.err
		}
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	case <-m.closeCtx.Done():
		return context.Canceled
	}
}

// invalidateCachedImportsForOverwrite removes completed imports and prevents caching in-flight imports
// that may reference an overwritten remote entry under the same parameters.
func (m *Manager) invalidateCachedImportsForOverwrite(entryID string, params map[string]string) {
	trimmedID := strings.TrimSpace(entryID)
	if trimmedID == "" {
		return
	}

	paramsKey := buildNormalizedParametersKey(params)
	entryKey := buildImportSourceKey(DownloadRequest{EntryID: trimmedID}, paramsKey)

	m.importMu.Lock()
	defer m.importMu.Unlock()

	delete(m.completedImports, entryKey)
	for k, cached := range m.completedImports {
		if cached.paramsKey == paramsKey && strings.TrimSpace(cached.result.SourceEntry.ID) == trimmedID {
			delete(m.completedImports, k)
		}
	}
	for k, flight := range m.inFlightImports {
		if k == entryKey || (flight.isURI && flight.paramsKey == paramsKey) {
			flight.skipCache = true
		}
	}
}

func (m *Manager) validateImportRequest(req ImportRequest) (DownloadRequest, error) {
	if m.provider == nil {
		return DownloadRequest{}, ErrDisabled
	}
	caps := m.provider.Info().Capabilities
	if !caps.CanImport {
		return DownloadRequest{}, fmt.Errorf("%w: remote storage provider does not support importing", ErrPermissionDenied)
	}

	entryID := strings.TrimSpace(req.EntryID)
	uri := strings.TrimSpace(req.URI)
	if entryID == "" && uri == "" {
		return DownloadRequest{}, fmt.Errorf("%w: either entry_id or uri is required", ErrInvalidArgument)
	}
	if entryID != "" && uri != "" {
		return DownloadRequest{}, fmt.Errorf("%w: entry_id and uri are mutually exclusive", ErrInvalidArgument)
	}
	if uri != "" && !caps.SupportsURILookup {
		return DownloadRequest{}, fmt.Errorf("%w: remote storage provider does not support URI lookup", ErrInvalidArgument)
	}

	return DownloadRequest{
		EntryID:    entryID,
		URI:        uri,
		Parameters: maps.Clone(req.Parameters),
	}, nil
}

func (m *Manager) validateSaveRequest(req SaveRequest) error {
	if m.provider == nil {
		return ErrDisabled
	}
	caps := m.provider.Info().Capabilities
	if !caps.CanSave {
		return fmt.Errorf("%w: remote storage provider does not support saving", ErrReadOnly)
	}
	switch req.ConflictPolicy {
	case ConflictPolicyFail, ConflictPolicyRename:
	case ConflictPolicyOverwrite:
		if !caps.SupportsOverwrite {
			return fmt.Errorf("%w: remote storage provider does not support overwrite", ErrInvalidArgument)
		}
	default:
		return fmt.Errorf("%w: unsupported conflict policy %d", ErrInvalidArgument, req.ConflictPolicy)
	}
	if strings.TrimSpace(req.InspectionID) == "" {
		return fmt.Errorf("%w: inspection_id is required", ErrInvalidArgument)
	}
	if req.FileName != "" {
		if _, err := validateExplicitSaveFileName(req.FileName); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) resolveInspectionArchive(inspectionID string) (resolvedInspectionArchive, error) {
	runner := m.inspectionServer.GetInspection(inspectionID)
	if runner == nil {
		return resolvedInspectionArchive{}, fmt.Errorf("%w: inspection %q not found", ErrNotFound, inspectionID)
	}
	if !runner.Started() {
		return resolvedInspectionArchive{}, fmt.Errorf("%w: inspection %q has not started", ErrInvalidArgument, inspectionID)
	}

	metadata, err := runner.GetCurrentMetadata()
	if err != nil {
		return resolvedInspectionArchive{}, fmt.Errorf("failed to read inspection metadata: %w", err)
	}

	// Imported inspections may omit progress metadata and are always complete.
	phase := inspectionmetadata.TaskProgressPhase(inspectionmetadata.TaskPhaseDone)
	if progress, _ := typedmap.Get(metadata, inspectionmetadata.ProgressMetadataKey); progress != nil {
		phase = progress.Snapshot().Phase
	}
	if phase != inspectionmetadata.TaskPhaseDone {
		return resolvedInspectionArchive{}, fmt.Errorf("%w: inspection %q is in phase %s and cannot be saved", ErrInvalidArgument, inspectionID, phase)
	}

	result, err := runner.Result()
	if err != nil {
		return resolvedInspectionArchive{}, fmt.Errorf("failed to get inspection result: %w", err)
	}
	if result == nil || result.ResultStore == nil {
		return resolvedInspectionArchive{}, fmt.Errorf("%w: inspection %q has no stored KHI archive", ErrInvalidArgument, inspectionID)
	}

	sizeBytes, err := result.ResultStore.GetInspectionResultSizeInBytes()
	if err != nil {
		return resolvedInspectionArchive{}, fmt.Errorf("failed to read inspection archive size: %w", err)
	}

	header, _ := typedmap.Get(metadata, inspectionmetadata.HeaderMetadataKey)
	return resolvedInspectionArchive{
		store:     result.ResultStore,
		sizeBytes: int64(sizeBytes),
		header:    header,
	}, nil
}

// buildNormalizedParametersKey encodes params into a collision-free length-prefixed canonical key.
func buildNormalizedParametersKey(params map[string]string) string {
	if len(params) == 0 {
		return "0;"
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var b strings.Builder
	b.WriteString(strconv.Itoa(len(keys)))
	b.WriteByte(';')
	for _, k := range keys {
		writeLengthPrefixed(&b, k)
		writeLengthPrefixed(&b, params[k])
	}
	return b.String()
}

// buildImportSourceKey builds a collision-free deduplication key distinguishing entry IDs from URIs.
func buildImportSourceKey(req DownloadRequest, paramsKey string) string {
	var b strings.Builder
	if req.URI != "" {
		b.WriteString("uri:")
		writeLengthPrefixed(&b, req.URI)
	} else {
		b.WriteString("entry:")
		writeLengthPrefixed(&b, req.EntryID)
	}
	b.WriteString(paramsKey)
	return b.String()
}

func writeLengthPrefixed(b *strings.Builder, value string) {
	b.WriteString(strconv.Itoa(len(value)))
	b.WriteByte(':')
	b.WriteString(value)
	b.WriteByte(';')
}

func cloneImportResult(res ImportResult) *ImportResult {
	cloned := res
	return &cloned
}

// emitCachedImportResult emits a 100% completion progress update when onProgress is non-nil and returns cached.
func emitCachedImportResult(cached *ImportResult, onProgress ProgressFunc) (*ImportResult, error) {
	if onProgress != nil {
		if err := onProgress(completedImportProgress(*cached)); err != nil {
			return nil, err
		}
	}
	return cached, nil
}

func completedImportProgress(res ImportResult) TransferProgress {
	message := "Reusing imported archive"
	if res.SourceEntry.Name != "" {
		message = fmt.Sprintf("Reusing imported %s", res.SourceEntry.Name)
	}
	return TransferProgress{
		ProgressPercentage: 100,
		BytesTransferred:   res.FileSizeBytes,
		TotalBytes:         res.FileSizeBytes,
		Message:            message,
	}
}

func resolveSaveFileName(requested string, suggestedFileName string, inspectionName string, inspectionID string) (string, error) {
	if requested == "" {
		return deriveSaveFileName(suggestedFileName, inspectionName, inspectionID), nil
	}
	return validateExplicitSaveFileName(requested)
}

func validateExplicitSaveFileName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: file_name must not be blank", ErrInvalidArgument)
	}
	if strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("%w: file_name must not contain parent path traversal", ErrInvalidArgument)
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			return "", fmt.Errorf("%w: file_name contains forbidden characters", ErrInvalidArgument)
		}
	}

	stem := trimmed
	if strings.HasSuffix(strings.ToLower(stem), khiArchiveExtension) {
		stem = stem[:len(stem)-len(khiArchiveExtension)]
	}
	if strings.TrimSpace(stem) == "" || stem == "." {
		return "", fmt.Errorf("%w: file_name must have a non-empty stem", ErrInvalidArgument)
	}
	return stem + khiArchiveExtension, nil
}

func deriveSaveFileName(suggestedFileName string, inspectionName string, inspectionID string) string {
	candidates := []string{suggestedFileName, inspectionName, inspectionID}
	for _, candidate := range candidates {
		if stem := sanitizeSaveStem(candidate); stem != "" {
			return stem + khiArchiveExtension
		}
	}
	return fallbackSaveStem + khiArchiveExtension
}

func sanitizeSaveStem(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(trimmed), khiArchiveExtension) {
		trimmed = trimmed[:len(trimmed)-len(khiArchiveExtension)]
	}
	sanitized := strings.Map(func(r rune) rune {
		if isUnsafeDerivedFileNameRune(r) {
			return '_'
		}
		return r
	}, trimmed)
	sanitized = strings.TrimLeft(sanitized, ". \t")
	for strings.Contains(sanitized, "..") {
		sanitized = strings.ReplaceAll(sanitized, "..", "_")
	}
	return strings.TrimSpace(sanitized)
}

func isUnsafeDerivedFileNameRune(r rune) bool {
	if r < 0x20 || r == 0x7f {
		return true
	}
	switch r {
	case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
		return true
	default:
		return false
	}
}

func openArchiveReader(store inspectioncore.Store, sizeBytes int64) (io.ReadCloser, error) {
	reader, err := store.GetRangeReader(0, sizeBytes)
	if err == nil {
		return reader, nil
	}
	reader, fallbackErr := store.GetReader()
	if fallbackErr != nil {
		return nil, fmt.Errorf("failed to open inspection archive reader: %w", errors.Join(err, fallbackErr))
	}
	return reader, nil
}

func importPollStatusToTransferStatus(status *streamingutil.PollStatus[TransferProgress, *ImportResult]) *TransferStatus {
	return &TransferStatus{
		TransferID:   status.JobID,
		Kind:         TransferKindImport,
		IsDone:       status.IsDone,
		Progress:     status.Progress,
		HasProgress:  status.HasProgress,
		ImportResult: status.Result,
		Err:          status.Err,
	}
}

func savePollStatusToTransferStatus(status *streamingutil.PollStatus[TransferProgress, *SaveResult]) *TransferStatus {
	return &TransferStatus{
		TransferID:  status.JobID,
		Kind:        TransferKindSave,
		IsDone:      status.IsDone,
		Progress:    status.Progress,
		HasProgress: status.HasProgress,
		SaveResult:  status.Result,
		Err:         status.Err,
	}
}
