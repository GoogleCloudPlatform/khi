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

package googledrive

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
)

const (
	defaultDisplayName       = "Google Drive"
	defaultDescription       = "Google Drive remote inspection storage"
	defaultIcon              = "assets/icons/google_drive.svg"
	defaultListPageSize      = 100
	maxListPageSize          = 1000
	maxRenameAttempts        = 100
	progressMinStepBytes     = 256 * 1024
	progressStepsPerTransfer = 100
	copyBufferSizeBytes      = 32 * 1024
	khiArchiveExtension      = ".khi"
)

var _ remotestorage.Provider = (*Provider)(nil)

// Config configures a Google Drive remote storage Provider.
type Config struct {
	// DisplayName is the human-readable backend name returned by Info; defaults to "Google Drive" when empty.
	DisplayName string
	// Description summarizes the Google Drive backend returned by Info; uses a default OSS description when empty.
	Description string
	// Icon is an optional URI or relative asset path to the provider icon; defaults to "assets/icons/google_drive.svg" when empty.
	Icon string
	// ReadOnly disables saving .khi archives and sets Capabilities.CanSave and SupportsOverwrite to false when true.
	ReadOnly bool
	// RootResolver resolves the confining Google Drive root folder for each request.
	RootResolver RootFolderResolver
	// ClientFactory creates a DriveClient for each request.
	ClientFactory DriveClientFactory
	// ParameterSpecs optionally declares provider-specific request parameters surfaced in ProviderInfo.
	ParameterSpecs []remotestorage.ParameterSpec
}

// Provider implements remotestorage.Provider backed by Google Drive API v3 with strict root folder confinement.
type Provider struct {
	displayName    string
	description    string
	icon           string
	readOnly       bool
	rootResolver   RootFolderResolver
	clientFactory  DriveClientFactory
	parameterSpecs []remotestorage.ParameterSpec
}

type uploadTarget struct {
	fileName        string
	overwriteFileID string
}

type uploadExecution struct {
	folderID       string
	target         uploadTarget
	totalSizeBytes int64
	src            io.Reader
	onProgress     remotestorage.ProgressFunc
}

type downloadExecution struct {
	file       *DriveFile
	dest       io.Writer
	onProgress remotestorage.ProgressFunc
}

type transferProgressReporter struct {
	mu                sync.Mutex
	totalBytes        int64
	stepBytes         int64
	activeMessage     string
	completeMessage   string
	onProgress        remotestorage.ProgressFunc
	hasReported       bool
	lastReportedBytes int64
	callbackErr       error
}

type contextProgressWriter struct {
	ctx         context.Context
	dest        io.Writer
	reporter    *transferProgressReporter
	transferred int64
}

type contextCountingReader struct {
	ctx      context.Context
	src      io.Reader
	readSize int64
}

// NewProvider creates a Google Drive remote storage Provider from cfg.
func NewProvider(cfg Config) *Provider {
	if cfg.RootResolver == nil {
		panic("RootResolver is required")
	}
	if cfg.ClientFactory == nil {
		panic("ClientFactory is required")
	}

	displayName := strings.TrimSpace(cfg.DisplayName)
	if displayName == "" {
		displayName = defaultDisplayName
	}
	description := strings.TrimSpace(cfg.Description)
	if description == "" {
		description = defaultDescription
	}
	icon := strings.TrimSpace(cfg.Icon)
	if icon == "" {
		icon = defaultIcon
	}
	return &Provider{
		displayName:    displayName,
		description:    description,
		icon:           icon,
		readOnly:       cfg.ReadOnly,
		rootResolver:   cfg.RootResolver,
		clientFactory:  cfg.ClientFactory,
		parameterSpecs: slices.Clone(cfg.ParameterSpecs),
	}
}

// Info returns metadata and advertised capabilities of the Google Drive provider.
func (p *Provider) Info() remotestorage.ProviderInfo {
	return remotestorage.ProviderInfo{
		DisplayName: p.displayName,
		Description: p.description,
		Icon:        p.icon,
		Capabilities: remotestorage.Capabilities{
			CanList:           true,
			CanImport:         true,
			CanSave:           !p.readOnly,
			SupportsFolders:   true,
			SupportsOverwrite: !p.readOnly,
			SupportsURILookup: false,
		},
		ParameterSpecs: slices.Clone(p.parameterSpecs),
	}
}

// ListEntries lists non-trashed folders and .khi files directly under the requested confined folder.
func (p *Provider) ListEntries(ctx context.Context, req remotestorage.ListRequest) (*remotestorage.ListResult, error) {
	client, err := p.clientFactory.NewClient(ctx)
	if err != nil {
		return nil, err
	}
	root, err := resolveConfinedRoot(ctx, client, p.rootResolver, req.Parameters)
	if err != nil {
		return nil, err
	}
	folder, breadcrumbs, err := resolveConfinedFolder(ctx, client, root, req.FolderID)
	if err != nil {
		return nil, err
	}

	trimmedQuery := strings.TrimSpace(req.Query)
	listRes, err := client.ListFiles(ctx, DriveListParams{
		Query:     buildListChildrenQuery(folder.ID, trimmedQuery),
		OrderBy:   "folder,name",
		PageSize:  clampListPageSize(req.PageSize),
		PageToken: req.PageToken,
	})
	if err != nil {
		return nil, err
	}

	entries := filterAndSortListedEntries(listRes.Files, folder.ID, trimmedQuery)
	folderName, folderWebURL := resolveCurrentFolderDisplay(root, folder)
	return &remotestorage.ListResult{
		CurrentFolderID:     folder.ID,
		CurrentFolderName:   folderName,
		CurrentFolderWebURL: folderWebURL,
		RootFolderID:        root.folderID,
		Breadcrumbs:         breadcrumbs,
		Entries:             entries,
		NextPageToken:       listRes.NextPageToken,
	}, nil
}

// DownloadEntry resolves, confines, and streams a Google Drive .khi file into dest while reporting optional progress.
// A nil onProgress disables progress notifications.
func (p *Provider) DownloadEntry(
	ctx context.Context,
	req remotestorage.DownloadRequest,
	dest io.Writer,
	onProgress remotestorage.ProgressFunc,
) (*remotestorage.Entry, error) {
	entryID, err := resolveDownloadTargetID(req)
	if err != nil {
		return nil, err
	}
	client, err := p.clientFactory.NewClient(ctx)
	if err != nil {
		return nil, err
	}
	root, err := resolveConfinedRoot(ctx, client, p.rootResolver, req.Parameters)
	if err != nil {
		return nil, err
	}

	file, err := client.GetFile(ctx, entryID)
	if err != nil {
		return nil, err
	}
	if file.Trashed {
		return nil, fmt.Errorf("%w: Google Drive file %q is trashed", remotestorage.ErrNotFound, file.ID)
	}
	if file.MimeType == driveFolderMimeType {
		return nil, fmt.Errorf("%w: Google Drive entry %q is a folder, not a file", remotestorage.ErrInvalidArgument, file.ID)
	}
	if err := verifyEntryConfinement(ctx, client, root, file); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	written, err := streamDriveDownload(ctx, client, downloadExecution{
		file:       file,
		dest:       dest,
		onProgress: onProgress,
	})
	if err != nil {
		return nil, err
	}
	entry := driveFileToEntry(file, firstNonEmptyParent(file.Parents))
	if entry.SizeBytes <= 0 {
		entry.SizeBytes = written
	}
	return &entry, nil
}

// UploadEntry validates write permissions and folder confinement, resolves filename conflicts, and uploads src to Google Drive.
// A nil onProgress disables progress notifications.
func (p *Provider) UploadEntry(
	ctx context.Context,
	req remotestorage.UploadRequest,
	src io.Reader,
	onProgress remotestorage.ProgressFunc,
) (*remotestorage.UploadResult, error) {
	if p.readOnly {
		return nil, fmt.Errorf("%w: Google Drive provider is configured in read-only mode", remotestorage.ErrReadOnly)
	}
	fileName, err := validateUploadRequest(req)
	if err != nil {
		return nil, err
	}

	client, err := p.clientFactory.NewClient(ctx)
	if err != nil {
		return nil, err
	}
	root, err := resolveConfinedRoot(ctx, client, p.rootResolver, req.Parameters)
	if err != nil {
		return nil, err
	}
	folder, _, err := resolveConfinedFolder(ctx, client, root, req.FolderID)
	if err != nil {
		return nil, err
	}

	target, err := resolveUploadTarget(ctx, client, folder.ID, fileName, req.ConflictPolicy)
	if err != nil {
		return nil, err
	}
	return executeDriveUpload(ctx, client, uploadExecution{
		folderID:       folder.ID,
		target:         target,
		totalSizeBytes: req.TotalSizeBytes,
		src:            src,
		onProgress:     onProgress,
	})
}

func resolveDownloadTargetID(req remotestorage.DownloadRequest) (string, error) {
	if strings.TrimSpace(req.URI) != "" {
		return "", fmt.Errorf("%w: Google Drive provider does not support URI lookup; specify entry ID", remotestorage.ErrInvalidArgument)
	}
	entryID := strings.TrimSpace(req.EntryID)
	if entryID == "" {
		return "", fmt.Errorf("%w: entry ID is required", remotestorage.ErrInvalidArgument)
	}
	return entryID, nil
}

func validateUploadRequest(req remotestorage.UploadRequest) (string, error) {
	fileName := strings.TrimSpace(req.FileName)
	if fileName == "" {
		return "", fmt.Errorf("%w: file name is required", remotestorage.ErrInvalidArgument)
	}
	switch req.ConflictPolicy {
	case remotestorage.ConflictPolicyFail, remotestorage.ConflictPolicyOverwrite, remotestorage.ConflictPolicyRename:
		return fileName, nil
	default:
		return "", fmt.Errorf("%w: unsupported conflict policy %d", remotestorage.ErrInvalidArgument, req.ConflictPolicy)
	}
}

func buildListChildrenQuery(folderID string, searchQuery string) string {
	escapedFolderID := escapeDriveQueryLiteral(folderID)
	q := fmt.Sprintf(
		"'%s' in parents and trashed = false and (mimeType = '%s' or name contains '%s')",
		escapedFolderID,
		driveFolderMimeType,
		khiArchiveExtension,
	)
	if searchQuery != "" {
		q += fmt.Sprintf(" and name contains '%s'", escapeDriveQueryLiteral(searchQuery))
	}
	return q
}

// escapeDriveQueryLiteral escapes backslashes and single quotes for safe interpolation inside Drive v3 single-quoted query literals.
func escapeDriveQueryLiteral(value string) string {
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	return strings.ReplaceAll(escaped, `'`, `\'`)
}

func clampListPageSize(requested int) int64 {
	if requested <= 0 {
		return defaultListPageSize
	}
	return min(int64(requested), maxListPageSize)
}

func filterAndSortListedEntries(files []*DriveFile, parentFolderID string, searchQuery string) []remotestorage.Entry {
	lowerQuery := strings.ToLower(searchQuery)
	entries := make([]remotestorage.Entry, 0, len(files))
	for _, f := range files {
		if f.Trashed || !isBrowsableDriveFile(f) {
			continue
		}
		if lowerQuery != "" && !strings.Contains(strings.ToLower(f.Name), lowerQuery) {
			continue
		}
		entries = append(entries, driveFileToEntry(f, parentFolderID))
	}
	slices.SortFunc(entries, compareListedEntries)
	return entries
}

func isBrowsableDriveFile(f *DriveFile) bool {
	if f.MimeType == driveFolderMimeType {
		return true
	}
	return strings.HasSuffix(strings.ToLower(f.Name), khiArchiveExtension)
}

func compareListedEntries(a remotestorage.Entry, b remotestorage.Entry) int {
	aIsFolder := a.Kind == remotestorage.EntryKindFolder
	bIsFolder := b.Kind == remotestorage.EntryKindFolder
	if aIsFolder != bIsFolder {
		if aIsFolder {
			return -1
		}
		return 1
	}
	if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Name, b.Name); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

func resolveCurrentFolderDisplay(root *confinedRoot, folder *DriveFile) (string, string) {
	if folder.ID == root.folderID {
		return root.name, root.webURL
	}
	name := folder.Name
	if name == "" {
		name = folder.ID
	}
	return name, folder.WebViewLink
}

func driveFileToEntry(file *DriveFile, fallbackParentID string) remotestorage.Entry {
	kind := remotestorage.EntryKindInspectionFile
	sizeBytes := file.SizeBytes
	if file.MimeType == driveFolderMimeType {
		kind = remotestorage.EntryKindFolder
		sizeBytes = 0
	}
	parentID := firstNonEmptyParent(file.Parents)
	if parentID == "" {
		parentID = fallbackParentID
	}
	return remotestorage.Entry{
		ID:             file.ID,
		Name:           file.Name,
		Kind:           kind,
		SizeBytes:      sizeBytes,
		ModifiedTime:   file.ModifiedTime,
		WebURL:         file.WebViewLink,
		ParentFolderID: parentID,
	}
}

func streamDriveDownload(ctx context.Context, client DriveClient, exec downloadExecution) (int64, error) {
	body, err := client.DownloadFile(ctx, exec.file.ID)
	if err != nil {
		return 0, err
	}
	defer body.Close()

	reporter := newTransferProgressReporter(
		exec.file.SizeBytes,
		fmt.Sprintf("Downloading %s", exec.file.Name),
		fmt.Sprintf("Downloaded %s", exec.file.Name),
		exec.onProgress,
	)
	pw := &contextProgressWriter{
		ctx:      ctx,
		dest:     exec.dest,
		reporter: reporter,
	}
	buf := make([]byte, copyBufferSizeBytes)
	// Hide optional io.WriterTo implementations so io.CopyBuffer streams in copyBufferSizeBytes chunks for incremental progress and cancellation checks.
	written, err := io.CopyBuffer(pw, struct{ io.Reader }{body}, buf)
	if err != nil {
		return written, err
	}
	if err := ctx.Err(); err != nil {
		return written, err
	}
	if err := reporter.finish(written); err != nil {
		return written, err
	}
	return written, nil
}

func resolveUploadTarget(
	ctx context.Context,
	client DriveClient,
	folderID string,
	fileName string,
	policy remotestorage.ConflictPolicy,
) (uploadTarget, error) {
	existing, err := findExistingFileByName(ctx, client, folderID, fileName)
	if err != nil {
		return uploadTarget{}, err
	}
	if existing == nil {
		return uploadTarget{
			fileName: fileName,
		}, nil
	}

	if policy == remotestorage.ConflictPolicyOverwrite {
		return uploadTarget{
			fileName:        fileName,
			overwriteFileID: existing.ID,
		}, nil
	}
	if policy == remotestorage.ConflictPolicyRename {
		uniqueName, err := findUniqueFileName(ctx, client, folderID, fileName)
		if err != nil {
			return uploadTarget{}, err
		}
		return uploadTarget{
			fileName: uniqueName,
		}, nil
	}
	return uploadTarget{}, fmt.Errorf("%w: file %q already exists in folder %q", remotestorage.ErrAlreadyExists, fileName, folderID)
}

func findExistingFileByName(ctx context.Context, client DriveClient, folderID string, fileName string) (*DriveFile, error) {
	q := fmt.Sprintf(
		"'%s' in parents and name = '%s' and trashed = false and mimeType != '%s'",
		escapeDriveQueryLiteral(folderID),
		escapeDriveQueryLiteral(fileName),
		driveFolderMimeType,
	)
	res, err := client.ListFiles(ctx, DriveListParams{
		Query:    q,
		PageSize: 10,
	})
	if err != nil {
		return nil, err
	}
	for _, f := range res.Files {
		if !f.Trashed && f.MimeType != driveFolderMimeType && f.Name == fileName {
			return f, nil
		}
	}
	return nil, nil
}

func findUniqueFileName(ctx context.Context, client DriveClient, folderID string, baseFileName string) (string, error) {
	ext := path.Ext(baseFileName)
	stem := strings.TrimSuffix(baseFileName, ext)
	q := fmt.Sprintf(
		"'%s' in parents and trashed = false and mimeType != '%s'",
		escapeDriveQueryLiteral(folderID),
		driveFolderMimeType,
	)
	if stem != "" {
		q += fmt.Sprintf(" and name contains '%s'", escapeDriveQueryLiteral(stem))
	}

	existingNames := make(map[string]struct{})
	pageToken := ""
	for {
		res, err := client.ListFiles(ctx, DriveListParams{
			Query:     q,
			PageSize:  maxListPageSize,
			PageToken: pageToken,
		})
		if err != nil {
			return "", err
		}
		for _, f := range res.Files {
			if !f.Trashed && f.MimeType != driveFolderMimeType {
				existingNames[f.Name] = struct{}{}
			}
		}
		if res.NextPageToken == "" {
			break
		}
		pageToken = res.NextPageToken
	}

	for i := 1; i <= maxRenameAttempts; i++ {
		candidate := formatDisambiguatedFileName(baseFileName, i)
		if _, exists := existingNames[candidate]; !exists {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: could not allocate unique filename for %q after %d attempts", remotestorage.ErrAlreadyExists, baseFileName, maxRenameAttempts)
}

func formatDisambiguatedFileName(fileName string, index int) string {
	ext := path.Ext(fileName)
	stem := strings.TrimSuffix(fileName, ext)
	return fmt.Sprintf("%s (%d)%s", stem, index, ext)
}

func executeDriveUpload(ctx context.Context, client DriveClient, exec uploadExecution) (*remotestorage.UploadResult, error) {
	uploadCtx, cancelUpload := context.WithCancel(ctx)
	defer cancelUpload()

	reporter := newTransferProgressReporter(
		exec.totalSizeBytes,
		fmt.Sprintf("Uploading %s", exec.target.fileName),
		fmt.Sprintf("Uploaded %s", exec.target.fileName),
		exec.onProgress,
	)
	// Track streamed bytes and honor cancellation without emitting progress from Read,
	// because googleapi buffers source reads ahead of actual network upload progress.
	pr := &contextCountingReader{
		ctx: uploadCtx,
		src: exec.src,
	}
	uploadParams := DriveUploadParams{
		Name:           exec.target.fileName,
		ParentFolderID: exec.folderID,
		FileID:         exec.target.overwriteFileID,
		MimeType:       defaultArchiveMimeType,
		Body:           pr,
		OnProgress: func(currentBytes int64, _ int64) {
			if err := reporter.report(currentBytes); err != nil {
				cancelUpload()
			}
		},
	}

	saved, overwritten, err := sendDriveUpload(uploadCtx, client, uploadParams)
	if err != nil {
		if cbErr := reporter.err(); cbErr != nil {
			return nil, cbErr
		}
		return nil, err
	}

	finalBytes := max(exec.totalSizeBytes, pr.readSize, saved.SizeBytes)
	if err := reporter.finish(finalBytes); err != nil {
		return nil, err
	}

	entry := driveFileToEntry(saved, exec.folderID)
	if entry.SizeBytes <= 0 {
		entry.SizeBytes = finalBytes
	}
	return &remotestorage.UploadResult{
		Entry:       entry,
		Overwritten: overwritten,
	}, nil
}

func sendDriveUpload(ctx context.Context, client DriveClient, params DriveUploadParams) (*DriveFile, bool, error) {
	if params.FileID != "" {
		saved, err := client.UpdateFile(ctx, params)
		return saved, true, err
	}
	saved, err := client.CreateFile(ctx, params)
	return saved, false, err
}

func newTransferProgressReporter(
	totalBytes int64,
	activeMessage string,
	completeMessage string,
	onProgress remotestorage.ProgressFunc,
) *transferProgressReporter {
	stepBytes := max(int64(progressMinStepBytes), totalBytes/progressStepsPerTransfer)
	return &transferProgressReporter{
		totalBytes:      totalBytes,
		stepBytes:       stepBytes,
		activeMessage:   activeMessage,
		completeMessage: completeMessage,
		onProgress:      onProgress,
	}
}

func (r *transferProgressReporter) report(bytesTransferred int64) error {
	if r.onProgress == nil {
		return nil
	}
	r.mu.Lock()
	if r.callbackErr != nil {
		err := r.callbackErr
		r.mu.Unlock()
		return err
	}
	if bytesTransferred <= r.lastReportedBytes {
		r.mu.Unlock()
		return nil
	}
	if r.hasReported && bytesTransferred-r.lastReportedBytes < r.stepBytes {
		r.mu.Unlock()
		return nil
	}
	r.hasReported = true
	r.lastReportedBytes = bytesTransferred
	progress := remotestorage.TransferProgress{
		ProgressPercentage: computeProgressPercentage(bytesTransferred, r.totalBytes, false),
		BytesTransferred:   bytesTransferred,
		TotalBytes:         r.totalBytes,
		Message:            r.activeMessage,
	}
	r.mu.Unlock()

	if err := r.onProgress(progress); err != nil {
		r.mu.Lock()
		r.callbackErr = err
		r.mu.Unlock()
		return err
	}
	return nil
}

func (r *transferProgressReporter) finish(finalBytes int64) error {
	if r.onProgress == nil {
		return nil
	}
	r.mu.Lock()
	totalBytes := r.totalBytes
	if totalBytes <= 0 {
		totalBytes = finalBytes
	}
	progress := remotestorage.TransferProgress{
		ProgressPercentage: computeProgressPercentage(finalBytes, totalBytes, true),
		BytesTransferred:   finalBytes,
		TotalBytes:         totalBytes,
		Message:            r.completeMessage,
	}
	r.mu.Unlock()

	return r.onProgress(progress)
}

func (r *transferProgressReporter) err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.callbackErr
}

func (w *contextProgressWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := w.dest.Write(p)
	w.transferred += int64(n)
	if err != nil {
		return n, err
	}
	if progErr := w.reporter.report(w.transferred); progErr != nil {
		return n, progErr
	}
	return n, nil
}

func (r *contextCountingReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.src.Read(p)
	r.readSize += int64(n)
	return n, err
}

func computeProgressPercentage(transferred int64, total int64, finished bool) float64 {
	if total <= 0 {
		if finished {
			return 100
		}
		return 0
	}
	return min(100, (float64(transferred)/float64(total))*100)
}
