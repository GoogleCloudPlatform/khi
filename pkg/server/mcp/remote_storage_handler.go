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

package mcp

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
)

var _ DomainHandler = (*RemoteStorageHandler)(nil)

var remoteStorageMCPErrorMappings = []remoteStorageMCPErrorMapping{
	{
		sentinel: remotestorage.ErrDisabled,
		code:     "REMOTE_STORAGE_DISABLED",
		hint:     "Read `khi://remote-storage` to inspect server configuration, or use `export_inspection` for local downloads.",
	},
	{
		sentinel: remotestorage.ErrOutOfScope,
		code:     "OUT_OF_SCOPE",
		hint:     "Call `list_remote_files` without `folderId` to browse from the configured root folder.",
	},
	{
		sentinel: remotestorage.ErrNotFound,
		code:     "NOT_FOUND",
		hint:     "Verify the `folderId`, `entryId`, `inspectionId`, or `transferId` and try again.",
	},
	{
		sentinel: remotestorage.ErrPermissionDenied,
		code:     "PERMISSION_DENIED",
		hint:     "Check provider capabilities in `khi://remote-storage` and verify access permissions for the target resource.",
	},
	{
		sentinel: remotestorage.ErrUnauthenticated,
		code:     "UNAUTHENTICATED",
		hint:     "Re-authenticate or configure a valid access token for the remote storage provider, then retry.",
	},
	{
		sentinel: remotestorage.ErrReadOnly,
		code:     "READ_ONLY",
		hint:     "Remote storage is read-only and does not accept uploads. Use `export_inspection` to download the `.khi` archive locally instead.",
	},
	{
		sentinel: remotestorage.ErrAlreadyExists,
		code:     "ALREADY_EXISTS",
		hint:     "Retry with conflictPolicy='overwrite' or conflictPolicy='rename', or specify a different fileName.",
	},
	{
		sentinel: remotestorage.ErrInvalidKHIFile,
		code:     "INVALID_KHI_FILE",
		hint:     "Verify that the selected remote file is a valid `.khi` archive.",
	},
	{
		sentinel: remotestorage.ErrInvalidArgument,
		code:     "INVALID_ARGUMENT",
		hint:     "Check the tool arguments and provider parameter specifications in `khi://remote-storage`.",
	},
}

// RemoteStorageHandler exposes remote inspection storage status, browsing, import, save, and transfer control over MCP.
type RemoteStorageHandler struct {
	manager           *remotestorage.Manager
	templates         *mdtemplate.Set
	cancelWaitTimeout time.Duration
}

// ListRemoteFilesInput defines the input parameters for the list_remote_files tool.
type ListRemoteFilesInput struct {
	// FolderID selects the remote folder to list; omit to browse from the configured root folder.
	FolderID string `json:"folderId,omitempty" jsonschema:"Optional folder ID to list. Omit to list the configured root folder."`
	// Query filters returned entries using a provider-supported search expression.
	Query string `json:"query,omitempty" jsonschema:"Optional provider-supported search filter."`
	// PageToken resumes pagination from a previous list_remote_files response.
	PageToken string `json:"pageToken,omitempty" jsonschema:"The pageToken value from the last line of the previous response."`
	// PageSize requests the maximum number of entries to return in one page.
	PageSize int `json:"pageSize,omitempty" jsonschema:"Optional maximum number of entries to return in one page."`
	// Parameters carries provider-specific request parameters defined in khi://remote-storage.
	Parameters map[string]string `json:"parameters,omitempty" jsonschema:"Optional provider-specific request parameters defined in khi://remote-storage."`
}

// ImportRemoteInspectionInput defines the input parameters for the import_remote_inspection tool.
type ImportRemoteInspectionInput struct {
	// EntryID identifies the remote .khi file returned by list_remote_files; mutually exclusive with URI.
	EntryID string `json:"entryId,omitempty" jsonschema:"The remote file ID returned by list_remote_files. Specify either entryId or uri."`
	// URI identifies a remote .khi file by storage URI when supports_uri_lookup is enabled; mutually exclusive with EntryID.
	URI string `json:"uri,omitempty" jsonschema:"The remote storage URI of a .khi file (requires supports_uri_lookup). Specify either entryId or uri."`
	// Parameters carries provider-specific request parameters defined in khi://remote-storage.
	Parameters map[string]string `json:"parameters,omitempty" jsonschema:"Optional provider-specific request parameters defined in khi://remote-storage."`
	// WaitSeconds specifies how many seconds to wait inline for completion; nil defaults to 30 and values are clamped to [0, 45].
	WaitSeconds *int `json:"waitSeconds,omitempty" jsonschema:"Maximum seconds to wait inline for completion. Defaults to 30 and is capped at 45 to stay below client tool call timeouts; pass 0 to start asynchronously without waiting."`
}

// SaveInspectionToRemoteInput defines the input parameters for the save_inspection_to_remote tool.
type SaveInspectionToRemoteInput struct {
	// InspectionID identifies the completed (DONE) local inspection to upload.
	InspectionID string `json:"inspectionId" jsonschema:"The unique identifier of the completed (DONE) local inspection to save."`
	// FolderID selects the destination remote folder; omit to use the backend default folder.
	FolderID string `json:"folderId,omitempty" jsonschema:"Optional target remote folder ID. Omit to save into the backend default folder."`
	// FileName overrides the destination .khi filename; omit to derive one from inspection metadata.
	FileName string `json:"fileName,omitempty" jsonschema:"Optional destination .khi filename. Omit to derive a filename from inspection metadata."`
	// ConflictPolicy controls handling when a file with the same name exists: "fail" (default), "overwrite", or "rename".
	ConflictPolicy string `json:"conflictPolicy,omitempty" jsonschema:"Conflict policy when a file with the same name exists: fail (default), overwrite, or rename."`
	// Parameters carries provider-specific request parameters defined in khi://remote-storage.
	Parameters map[string]string `json:"parameters,omitempty" jsonschema:"Optional provider-specific request parameters defined in khi://remote-storage."`
	// WaitSeconds specifies how many seconds to wait inline for completion; nil defaults to 30 and values are clamped to [0, 45].
	WaitSeconds *int `json:"waitSeconds,omitempty" jsonschema:"Maximum seconds to wait inline for completion. Defaults to 30 and is capped at 45 to stay below client tool call timeouts; pass 0 to start asynchronously without waiting."`
}

// WaitRemoteTransferInput defines the input parameters for the wait_remote_transfer tool.
type WaitRemoteTransferInput struct {
	// TransferID identifies the asynchronous import or save transfer to wait on.
	TransferID string `json:"transferId" jsonschema:"The transfer ID returned by import_remote_inspection or save_inspection_to_remote."`
	// TimeoutSeconds specifies how many seconds to wait for completion; nil defaults to 30 and values are clamped to [0, 45].
	TimeoutSeconds *int `json:"timeoutSeconds,omitempty" jsonschema:"Maximum seconds to wait for completion. Defaults to 30 and is capped at 45 to stay below client tool call timeouts; pass 0 to return the current status without waiting."`
}

// CancelRemoteTransferInput defines the input parameters for the cancel_remote_transfer tool.
type CancelRemoteTransferInput struct {
	// TransferID identifies the asynchronous import or save transfer to cancel.
	TransferID string `json:"transferId" jsonschema:"The transfer ID returned by import_remote_inspection or save_inspection_to_remote."`
}

type remoteStorageMCPErrorMapping struct {
	sentinel error
	code     string
	hint     string
}

type remoteStorageCapabilityRow struct {
	Name      string
	Supported string
}

type remoteStorageParameterRow struct {
	Key          string
	Label        string
	Required     string
	DefaultValue string
	Description  string
}

type remoteStorageStatusData struct {
	Enabled        bool
	DisplayName    string
	Description    string
	Capabilities   []remoteStorageCapabilityRow
	ParameterSpecs []remoteStorageParameterRow
	CanList        bool
	CanImport      bool
	CanSave        bool
}

type remoteStorageMetaRow struct {
	Label string
	Value string
}

type remoteStorageEntryRow struct {
	ID           string
	Kind         string
	Name         string
	Size         string
	ModifiedTime time.Time
	WebURL       string
}

type remoteStorageListData struct {
	Meta          []remoteStorageMetaRow
	Entries       []remoteStorageEntryRow
	NextPageToken string
}

type remoteStorageImportDoneData struct {
	InspectionID      string
	InspectionName    string
	FileSizeBytes     int64
	SourceEntryID     string
	SourceEntryName   string
	SourceEntryWebURL string
}

type remoteStorageSaveDoneData struct {
	EntryID        string
	FileName       string
	SizeBytes      int64
	Overwritten    string
	ParentFolderID string
	WebURL         string
}

type remoteStorageTransferData struct {
	TransferID      string
	KindTitle       string
	Status          string
	ProgressText    string
	ProgressMessage string
	Import          *remoteStorageImportDoneData
	Save            *remoteStorageSaveDoneData
}

// NewRemoteStorageHandler creates a RemoteStorageHandler backed by manager.
// A nil manager is treated as disabled so khi://remote-storage always reports server capability status.
func NewRemoteStorageHandler(manager *remotestorage.Manager) *RemoteStorageHandler {
	return &RemoteStorageHandler{
		manager:           manager,
		templates:         mdtemplate.MustParse(templateFS, "templates/*.md.tmpl"),
		cancelWaitTimeout: cancelWaitTimeout,
	}
}

// Register registers the khi://remote-storage resource and remote storage tools on srv.
func (h *RemoteStorageHandler) Register(srv *mcpsdk.Server) {
	AddResource(srv, &mcpsdk.Resource{
		URI:         "khi://remote-storage",
		Name:        "remote-storage",
		Description: "Remote inspection storage status, capabilities, and provider parameter specifications.",
		MIMEType:    "text/markdown",
	}, h.handleRemoteStorageResource)

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "list_remote_files",
		Description: "List folders and .khi inspection archives in configured remote storage. Read khi://remote-storage first to check status, capabilities, and required provider parameters. Results may be paginated; pass the pageToken from the last line to read the next page.",
	}, h.handleListRemoteFiles)

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "import_remote_inspection",
		Description: "Import a remote .khi inspection archive into KHI by entryId or uri. Waits up to waitSeconds (default 30, max 45) for fast completion; if still running, returns IN_PROGRESS with a transferId for wait_remote_transfer or cancel_remote_transfer.",
	}, h.handleImportRemoteInspection)

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "save_inspection_to_remote",
		Description: "Upload a completed (DONE) local inspection's .khi archive to configured remote storage. Waits up to waitSeconds (default 30, max 45) for fast completion; if still running, returns IN_PROGRESS with a transferId for wait_remote_transfer or cancel_remote_transfer. Use export_inspection instead for a local HTTP download URL.",
	}, h.handleSaveInspectionToRemote)

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "wait_remote_transfer",
		Description: "Wait until an asynchronous remote import or save transfer finishes or timeoutSeconds (default 30, max 45) elapses. A timeout is not a failure; call again with the same transferId to keep waiting.",
	}, h.handleWaitRemoteTransfer)

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "cancel_remote_transfer",
		Description: "Cancel an asynchronous remote import or save transfer and return its resulting status.",
	}, h.handleCancelRemoteTransfer)
}

func (h *RemoteStorageHandler) enabled() bool {
	return h.manager != nil && h.manager.Enabled()
}

func (h *RemoteStorageHandler) handleRemoteStorageResource(_ context.Context, _ *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
	if !h.enabled() {
		return h.templates.ResourceResult("khi://remote-storage", "remote_storage.md.tmpl", remoteStorageStatusData{
			Enabled: false,
		})
	}
	info, _ := h.manager.Info()
	return h.templates.ResourceResult("khi://remote-storage", "remote_storage.md.tmpl", buildRemoteStorageStatusData(info))
}

func (h *RemoteStorageHandler) handleListRemoteFiles(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListRemoteFilesInput) (*mcpsdk.CallToolResult, any, error) {
	if !h.enabled() {
		return remoteStorageErrorResult(ctx, remotestorage.ErrDisabled, "REMOTE_STORAGE_ERROR")
	}
	if in.PageSize < 0 {
		return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "Field `pageSize` must be non-negative.")
	}

	result, err := h.manager.ListEntries(ctx, remotestorage.ListRequest{
		FolderID:   in.FolderID,
		Query:      in.Query,
		PageToken:  in.PageToken,
		PageSize:   in.PageSize,
		Parameters: in.Parameters,
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return remoteStorageErrorResult(ctx, err, "REMOTE_STORAGE_ERROR")
	}

	metadata.SetHasMore(ctx, result.NextPageToken != "")
	return h.templates.ToolResult("remote_storage_list.md.tmpl", buildRemoteStorageListData(result))
}

func (h *RemoteStorageHandler) handleImportRemoteInspection(ctx context.Context, _ *mcpsdk.CallToolRequest, in ImportRemoteInspectionInput) (*mcpsdk.CallToolResult, any, error) {
	if !h.enabled() {
		return remoteStorageErrorResult(ctx, remotestorage.ErrDisabled, "TRANSFER_FAILED")
	}

	wait := time.Duration(defaultWaitTimeoutSeconds) * time.Second
	if in.WaitSeconds != nil {
		wait = clampWaitSeconds(*in.WaitSeconds)
	}
	status, err := h.manager.StartImportTransfer(ctx, remotestorage.ImportRequest{
		EntryID:    in.EntryID,
		URI:        in.URI,
		Parameters: in.Parameters,
	}, wait)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return remoteStorageErrorResult(ctx, err, "TRANSFER_FAILED")
	}
	return h.renderTransferStatus(ctx, status)
}

func (h *RemoteStorageHandler) handleSaveInspectionToRemote(ctx context.Context, _ *mcpsdk.CallToolRequest, in SaveInspectionToRemoteInput) (*mcpsdk.CallToolResult, any, error) {
	if !h.enabled() {
		return remoteStorageErrorResult(ctx, remotestorage.ErrDisabled, "TRANSFER_FAILED")
	}

	conflictPolicy, err := parseConflictPolicy(in.ConflictPolicy)
	if err != nil {
		return remoteStorageErrorResult(ctx, err, "TRANSFER_FAILED")
	}

	wait := time.Duration(defaultWaitTimeoutSeconds) * time.Second
	if in.WaitSeconds != nil {
		wait = clampWaitSeconds(*in.WaitSeconds)
	}
	status, err := h.manager.StartSaveTransfer(ctx, remotestorage.SaveRequest{
		InspectionID:   in.InspectionID,
		FolderID:       in.FolderID,
		FileName:       in.FileName,
		ConflictPolicy: conflictPolicy,
		Parameters:     in.Parameters,
	}, wait)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return remoteStorageErrorResult(ctx, err, "TRANSFER_FAILED")
	}
	return h.renderTransferStatus(ctx, status)
}

func (h *RemoteStorageHandler) handleWaitRemoteTransfer(ctx context.Context, _ *mcpsdk.CallToolRequest, in WaitRemoteTransferInput) (*mcpsdk.CallToolResult, any, error) {
	if !h.enabled() {
		return remoteStorageErrorResult(ctx, remotestorage.ErrDisabled, "TRANSFER_FAILED")
	}
	transferID := strings.TrimSpace(in.TransferID)
	if transferID == "" {
		return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "Field `transferId` is required.")
	}

	wait := time.Duration(defaultWaitTimeoutSeconds) * time.Second
	if in.TimeoutSeconds != nil {
		wait = clampWaitSeconds(*in.TimeoutSeconds)
	}
	status, err := h.manager.WaitTransfer(ctx, transferID, wait)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return remoteStorageErrorResult(ctx, err, "TRANSFER_FAILED")
	}
	return h.renderTransferStatus(ctx, status)
}

func (h *RemoteStorageHandler) handleCancelRemoteTransfer(ctx context.Context, _ *mcpsdk.CallToolRequest, in CancelRemoteTransferInput) (*mcpsdk.CallToolResult, any, error) {
	if !h.enabled() {
		return remoteStorageErrorResult(ctx, remotestorage.ErrDisabled, "TRANSFER_FAILED")
	}
	transferID := strings.TrimSpace(in.TransferID)
	if transferID == "" {
		return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "Field `transferId` is required.")
	}

	cancelCtx, cancel := context.WithTimeout(ctx, h.cancelWaitTimeout)
	defer cancel()

	status, err := h.manager.CancelTransfer(cancelCtx, transferID)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			status, err = h.manager.WaitTransfer(ctx, transferID, 0)
			if err != nil {
				return remoteStorageErrorResult(ctx, err, "TRANSFER_FAILED")
			}
			return h.renderTransferStatus(ctx, status)
		}
		return remoteStorageErrorResult(ctx, err, "TRANSFER_FAILED")
	}
	return h.renderTransferStatus(ctx, status)
}

func (h *RemoteStorageHandler) renderTransferStatus(ctx context.Context, status *remotestorage.TransferStatus) (*mcpsdk.CallToolResult, any, error) {
	kindTitle := transferKindTitle(status.Kind)
	if !status.IsDone {
		data := remoteStorageTransferData{
			TransferID: status.TransferID,
			KindTitle:  kindTitle,
			Status:     "IN_PROGRESS",
		}
		if status.HasProgress {
			data.ProgressText = formatTransferProgress(status.Progress)
			data.ProgressMessage = status.Progress.Message
		}
		return h.templates.ToolResult("remote_storage_transfer.md.tmpl", data)
	}
	if status.Err != nil {
		if errors.Is(status.Err, context.Canceled) {
			return h.templates.ToolResult("remote_storage_transfer.md.tmpl", remoteStorageTransferData{
				TransferID: status.TransferID,
				KindTitle:  kindTitle,
				Status:     "CANCELLED",
			})
		}
		return remoteStorageErrorResult(ctx, status.Err, "TRANSFER_FAILED")
	}
	return h.templates.ToolResult("remote_storage_transfer.md.tmpl", buildCompletedTransferData(status, kindTitle))
}

func buildRemoteStorageStatusData(info remotestorage.ProviderInfo) remoteStorageStatusData {
	caps := info.Capabilities
	paramRows := make([]remoteStorageParameterRow, 0, len(info.ParameterSpecs))
	for _, spec := range info.ParameterSpecs {
		paramRows = append(paramRows, remoteStorageParameterRow{
			Key:          spec.Key,
			Label:        spec.Label,
			Required:     formatYesNo(spec.Required),
			DefaultValue: spec.DefaultValue,
			Description:  spec.Description,
		})
	}
	return remoteStorageStatusData{
		Enabled:     true,
		DisplayName: info.DisplayName,
		Description: info.Description,
		Capabilities: []remoteStorageCapabilityRow{
			{
				Name:      "can_list",
				Supported: formatYesNo(caps.CanList),
			},
			{
				Name:      "can_import",
				Supported: formatYesNo(caps.CanImport),
			},
			{
				Name:      "can_save",
				Supported: formatYesNo(caps.CanSave),
			},
			{
				Name:      "supports_folders",
				Supported: formatYesNo(caps.SupportsFolders),
			},
			{
				Name:      "supports_overwrite",
				Supported: formatYesNo(caps.SupportsOverwrite),
			},
			{
				Name:      "supports_uri_lookup",
				Supported: formatYesNo(caps.SupportsURILookup),
			},
		},
		ParameterSpecs: paramRows,
		CanList:        caps.CanList,
		CanImport:      caps.CanImport,
		CanSave:        caps.CanSave,
	}
}

func buildRemoteStorageListData(result *remotestorage.ListResult) remoteStorageListData {
	meta := make([]remoteStorageMetaRow, 0, 5)
	if breadcrumbs := formatBreadcrumbs(result.Breadcrumbs); breadcrumbs != "" {
		meta = append(meta, remoteStorageMetaRow{
			Label: "Path",
			Value: breadcrumbs,
		})
	}
	if result.CurrentFolderID != "" {
		meta = append(meta, remoteStorageMetaRow{
			Label: "Folder ID",
			Value: md.Code(result.CurrentFolderID),
		})
	}
	if result.CurrentFolderName != "" {
		meta = append(meta, remoteStorageMetaRow{
			Label: "Folder name",
			Value: result.CurrentFolderName,
		})
	}
	if result.CurrentFolderWebURL != "" {
		meta = append(meta, remoteStorageMetaRow{
			Label: "Folder URL",
			Value: md.Code(result.CurrentFolderWebURL),
		})
	}
	if result.RootFolderID != "" {
		meta = append(meta, remoteStorageMetaRow{
			Label: "Root folder ID",
			Value: md.Code(result.RootFolderID),
		})
	}

	entries := make([]remoteStorageEntryRow, 0, len(result.Entries))
	for _, entry := range result.Entries {
		entries = append(entries, remoteStorageEntryRow{
			ID:           entry.ID,
			Kind:         entryKindLabel(entry.Kind),
			Name:         entry.Name,
			Size:         formatEntrySize(entry),
			ModifiedTime: entry.ModifiedTime,
			WebURL:       entry.WebURL,
		})
	}

	return remoteStorageListData{
		Meta:          meta,
		Entries:       entries,
		NextPageToken: result.NextPageToken,
	}
}

func buildCompletedTransferData(status *remotestorage.TransferStatus, kindTitle string) remoteStorageTransferData {
	data := remoteStorageTransferData{
		TransferID: status.TransferID,
		KindTitle:  kindTitle,
		Status:     "DONE",
	}
	switch status.Kind {
	case remotestorage.TransferKindImport:
		res := status.ImportResult
		data.Import = &remoteStorageImportDoneData{
			InspectionID:      res.InspectionID,
			InspectionName:    res.InspectionName,
			FileSizeBytes:     res.FileSizeBytes,
			SourceEntryID:     res.SourceEntry.ID,
			SourceEntryName:   res.SourceEntry.Name,
			SourceEntryWebURL: res.SourceEntry.WebURL,
		}
	case remotestorage.TransferKindSave:
		res := status.SaveResult
		data.Save = &remoteStorageSaveDoneData{
			EntryID:        res.SavedEntry.ID,
			FileName:       res.SavedEntry.Name,
			SizeBytes:      res.SavedEntry.SizeBytes,
			Overwritten:    formatYesNo(res.Overwritten),
			ParentFolderID: res.SavedEntry.ParentFolderID,
			WebURL:         res.SavedEntry.WebURL,
		}
	}
	return data
}

func remoteStorageErrorResult(ctx context.Context, err error, fallbackCode string) (*mcpsdk.CallToolResult, any, error) {
	for _, mapping := range remoteStorageMCPErrorMappings {
		if errors.Is(err, mapping.sentinel) {
			return mdtemplate.ErrorResult(ctx, mapping.code, err.Error(), mapping.hint)
		}
	}
	return mdtemplate.ErrorResult(ctx, fallbackCode, err.Error(), "Retry the operation if the failure is transient.")
}

func parseConflictPolicy(raw string) (remotestorage.ConflictPolicy, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "fail":
		return remotestorage.ConflictPolicyFail, nil
	case "overwrite":
		return remotestorage.ConflictPolicyOverwrite, nil
	case "rename":
		return remotestorage.ConflictPolicyRename, nil
	default:
		return remotestorage.ConflictPolicyFail, fmt.Errorf(
			"%w: invalid conflictPolicy %q; must be one of \"fail\", \"overwrite\", or \"rename\"",
			remotestorage.ErrInvalidArgument,
			raw,
		)
	}
}

func clampWaitSeconds(seconds int) time.Duration {
	return time.Duration(min(max(seconds, 0), maxWaitTimeoutSeconds)) * time.Second
}

func formatTransferProgress(progress remotestorage.TransferProgress) string {
	ratio := min(max(progress.ProgressPercentage, 0), 100) / 100.0
	pct := mdtemplate.Percent(ratio)
	if progress.TotalBytes > 0 {
		return fmt.Sprintf("%s (%d / %d bytes)", pct, progress.BytesTransferred, progress.TotalBytes)
	}
	if progress.BytesTransferred > 0 {
		return fmt.Sprintf("%s (%d bytes)", pct, progress.BytesTransferred)
	}
	return pct
}

func formatBreadcrumbs(crumbs []remotestorage.Breadcrumb) string {
	if len(crumbs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(crumbs))
	for _, crumb := range crumbs {
		switch {
		case crumb.Name != "" && crumb.FolderID != "":
			parts = append(parts, fmt.Sprintf("%s (%s)", crumb.Name, md.Code(crumb.FolderID)))
		case crumb.Name != "":
			parts = append(parts, crumb.Name)
		case crumb.FolderID != "":
			parts = append(parts, md.Code(crumb.FolderID))
		}
	}
	return strings.Join(parts, " / ")
}

func entryKindLabel(kind remotestorage.EntryKind) string {
	switch kind {
	case remotestorage.EntryKindFolder:
		return "folder"
	case remotestorage.EntryKindInspectionFile:
		return "file"
	default:
		return "unknown"
	}
}

func formatEntrySize(entry remotestorage.Entry) string {
	if entry.Kind == remotestorage.EntryKindFolder || entry.SizeBytes <= 0 {
		return "-"
	}
	return strconv.FormatInt(entry.SizeBytes, 10)
}

func transferKindTitle(kind remotestorage.TransferKind) string {
	if kind == remotestorage.TransferKindSave {
		return "Save"
	}
	return "Import"
}

func formatYesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}
