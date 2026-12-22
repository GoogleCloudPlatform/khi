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
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/proto"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

type stubRemoteStorageProvider struct {
	info         remotestorage.ProviderInfo
	listFn       func(ctx context.Context, req remotestorage.ListRequest) (*remotestorage.ListResult, error)
	downloadFn   func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error)
	uploadFn     func(ctx context.Context, req remotestorage.UploadRequest, src io.Reader, onProgress remotestorage.ProgressFunc) (*remotestorage.UploadResult, error)
	mu           sync.Mutex
	lastListReq  remotestorage.ListRequest
	lastDownload remotestorage.DownloadRequest
	lastUpload   remotestorage.UploadRequest
}

type remoteStorageTestEnv struct {
	server  *coreinspection.InspectionTaskServer
	manager *remotestorage.Manager
	handler *RemoteStorageHandler
	session *mcpsdk.ClientSession
	obs     *metadataObserver
	dataDir string
}

func (p *stubRemoteStorageProvider) Info() remotestorage.ProviderInfo {
	return p.info
}

func (p *stubRemoteStorageProvider) ListEntries(ctx context.Context, req remotestorage.ListRequest) (*remotestorage.ListResult, error) {
	p.mu.Lock()
	p.lastListReq = req
	p.mu.Unlock()
	if p.listFn != nil {
		return p.listFn(ctx, req)
	}
	return &remotestorage.ListResult{}, nil
}

func (p *stubRemoteStorageProvider) DownloadEntry(
	ctx context.Context,
	req remotestorage.DownloadRequest,
	dest io.Writer,
	onProgress remotestorage.ProgressFunc,
) (*remotestorage.Entry, error) {
	p.mu.Lock()
	p.lastDownload = req
	p.mu.Unlock()
	if p.downloadFn != nil {
		return p.downloadFn(ctx, req, dest, onProgress)
	}
	return nil, nil
}

func (p *stubRemoteStorageProvider) UploadEntry(
	ctx context.Context,
	req remotestorage.UploadRequest,
	src io.Reader,
	onProgress remotestorage.ProgressFunc,
) (*remotestorage.UploadResult, error) {
	data, err := io.ReadAll(src)
	p.mu.Lock()
	p.lastUpload = req
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if p.uploadFn != nil {
		return p.uploadFn(ctx, req, bytes.NewReader(data), onProgress)
	}
	return &remotestorage.UploadResult{
		Entry: remotestorage.Entry{
			ID:        "saved-1",
			Name:      req.FileName,
			Kind:      remotestorage.EntryKindInspectionFile,
			SizeBytes: int64(len(data)),
		},
	}, nil
}

func (p *stubRemoteStorageProvider) recordedListReq() remotestorage.ListRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastListReq
}

func (p *stubRemoteStorageProvider) recordedDownloadReq() remotestorage.DownloadRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastDownload
}

func (p *stubRemoteStorageProvider) recordedUploadReq() remotestorage.UploadRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastUpload
}

// TestRemoteStorageHandler_RenderTransferStatusGolden verifies renderTransferStatus output against golden markdown files for in-progress, completed import, completed save, and cancelled transfers.
func TestRemoteStorageHandler_RenderTransferStatusGolden(t *testing.T) {
	handler := NewRemoteStorageHandler(nil)

	testCases := []struct {
		name       string
		status     *remotestorage.TransferStatus
		goldenPath string
	}{
		// Renders an in-progress import transfer with byte progress, message, and wait/cancel guidance.
		{
			name: "in-progress import transfer",
			status: &remotestorage.TransferStatus{
				TransferID:  "job-1",
				Kind:        remotestorage.TransferKindImport,
				IsDone:      false,
				HasProgress: true,
				Progress: remotestorage.TransferProgress{
					ProgressPercentage: 45,
					BytesTransferred:   450,
					TotalBytes:         1000,
					Message:            "Downloading archive",
				},
			},
			goldenPath: "testdata/remote_storage_transfer_in_progress.golden.md",
		},
		// Renders a completed import transfer with inspection details, source entry info, and next-step guidance.
		{
			name: "completed import transfer",
			status: &remotestorage.TransferStatus{
				TransferID: "job-1",
				Kind:       remotestorage.TransferKindImport,
				IsDone:     true,
				ImportResult: &remotestorage.ImportResult{
					InspectionID:   "inspection-imported-1",
					InspectionName: "prod-cluster-1",
					FileSizeBytes:  2048,
					SourceEntry: remotestorage.Entry{
						ID:     "file-1",
						Name:   "prod-cluster-1.khi",
						WebURL: "https://storage.example/files/file-1",
					},
				},
			},
			goldenPath: "testdata/remote_storage_import_done.golden.md",
		},
		// Renders a completed save transfer with saved entry metadata and overwritten flag.
		{
			name: "completed save transfer",
			status: &remotestorage.TransferStatus{
				TransferID: "job-2",
				Kind:       remotestorage.TransferKindSave,
				IsDone:     true,
				SaveResult: &remotestorage.SaveResult{
					SavedEntry: remotestorage.Entry{
						ID:             "saved-1",
						Name:           "prod-cluster-1.khi",
						SizeBytes:      2048,
						ParentFolderID: "folder-1",
						WebURL:         "https://storage.example/files/saved-1",
					},
					Overwritten: true,
				},
			},
			goldenPath: "testdata/remote_storage_save_done.golden.md",
		},
		// Renders a cancelled save transfer status.
		{
			name: "cancelled save transfer",
			status: &remotestorage.TransferStatus{
				TransferID: "job-3",
				Kind:       remotestorage.TransferKindSave,
				IsDone:     true,
				Err:        context.Canceled,
			},
			goldenPath: "testdata/remote_storage_transfer_cancelled.golden.md",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res, _, err := handler.renderTransferStatus(t.Context(), tc.status)

			if err != nil {
				t.Fatalf("renderTransferStatus() unexpected error: %v", err)
			}
			gotText, gotIsError := toolResultText(t, tc.name, res)
			wantText := readGolden(t, tc.goldenPath)
			checkToolResult(t, tc.name, gotText, gotIsError, wantText, false)
		})
	}
}

// TestRemoteStorageHandler_Resource verifies khi://remote-storage output and metadata recording across nil, disabled, enabled, and read-only configurations.
func TestRemoteStorageHandler_Resource(t *testing.T) {
	disabledWant := readGolden(t, "testdata/remote_storage_disabled.golden.md")
	enabledWant := readGolden(t, "testdata/remote_storage_enabled.golden.md")
	readOnlyWant := strings.Join([]string{
		"# Remote Storage",
		"",
		"- Status: ENABLED",
		"- Provider: Read-Only Archive",
		"",
		"## Capabilities",
		"",
		"| Capability | Supported |",
		"| --- | --- |",
		"| `can_list` | no |",
		"| `can_import` | yes |",
		"| `can_save` | no |",
		"| `supports_folders` | no |",
		"| `supports_overwrite` | no |",
		"| `supports_uri_lookup` | yes |",
		"",
		"## Next Steps",
		"",
		"- Import a remote `.khi` archive into KHI with `import_remote_inspection`.",
	}, "\n")

	testCases := []struct {
		name       string
		nilManager bool
		provider   remotestorage.Provider
		want       string
	}{
		// Reports DISABLED when RemoteStorageHandler is constructed with a nil manager.
		{
			name:       "nil manager reports disabled",
			nilManager: true,
			want:       disabledWant,
		},
		// Reports DISABLED when the configured manager has no provider.
		{
			name:     "manager without provider reports disabled",
			provider: nil,
			want:     disabledWant,
		},
		// Reports ENABLED with capabilities, parameter specs, and all next-step actions.
		{
			name: "enabled provider with parameter specs",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					DisplayName: "Object Storage",
					Description: "Shared remote archive storage",
					Capabilities: remotestorage.Capabilities{
						CanList:           true,
						CanImport:         true,
						CanSave:           true,
						SupportsFolders:   true,
						SupportsOverwrite: false,
						SupportsURILookup: true,
					},
					ParameterSpecs: []remotestorage.ParameterSpec{
						{
							Key:          "bucket",
							Label:        "Bucket",
							Description:  "Target storage bucket",
							Required:     true,
							DefaultValue: "default-bucket",
						},
						{
							Key:         "prefix",
							Label:       "Prefix",
							Description: "Optional key prefix",
							Required:    false,
						},
					},
				},
			},
			want: enabledWant,
		},
		// Reports ENABLED and omits parameter table and unsupported actions for a read-only URI-only provider.
		{
			name: "read-only import-only provider omits parameter table and save guidance",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					DisplayName: "Read-Only Archive",
					Capabilities: remotestorage.Capabilities{
						CanImport:         true,
						SupportsURILookup: true,
					},
				},
			},
			want: readOnlyWant,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			env := newRemoteStorageTestEnv(t, tc.nilManager, tc.provider)
			env.obs.reset()

			got := readResourceText(t, t.Context(), env.session, "khi://remote-storage")

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ReadResource(khi://remote-storage) mismatch (-want +got):\n%s", diff)
			}
			wantMeta := metadata.Snapshot{
				ResourceTemplate: "khi://remote-storage",
			}
			if diff := cmp.Diff(wantMeta, env.obs.single(t)); diff != "" {
				t.Errorf("resource metadata mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRemoteStorageHandler_DisabledTools verifies all five tools return REMOTE_STORAGE_DISABLED when manager is nil or disabled.
func TestRemoteStorageHandler_DisabledTools(t *testing.T) {
	wantText := strings.Join([]string{
		"Error: REMOTE_STORAGE_DISABLED",
		"",
		"- remote storage is disabled",
		"- Read `khi://remote-storage` to inspect server configuration, or use `export_inspection` for local downloads.",
	}, "\n")

	toolCalls := []struct {
		name string
		tool string
		args map[string]any
	}{
		// Rejects list_remote_files with REMOTE_STORAGE_DISABLED.
		{
			name: "list_remote_files",
			tool: "list_remote_files",
			args: map[string]any{},
		},
		// Rejects import_remote_inspection with REMOTE_STORAGE_DISABLED.
		{
			name: "import_remote_inspection",
			tool: "import_remote_inspection",
			args: map[string]any{
				"entryId": "file-1",
			},
		},
		// Rejects save_inspection_to_remote with REMOTE_STORAGE_DISABLED.
		{
			name: "save_inspection_to_remote",
			tool: "save_inspection_to_remote",
			args: map[string]any{
				"inspectionId": "insp-1",
			},
		},
		// Rejects wait_remote_transfer with REMOTE_STORAGE_DISABLED.
		{
			name: "wait_remote_transfer",
			tool: "wait_remote_transfer",
			args: map[string]any{
				"transferId": "job-1",
			},
		},
		// Rejects cancel_remote_transfer with REMOTE_STORAGE_DISABLED.
		{
			name: "cancel_remote_transfer",
			tool: "cancel_remote_transfer",
			args: map[string]any{
				"transferId": "job-1",
			},
		},
	}

	modes := []struct {
		name       string
		nilManager bool
	}{
		// Exercises nil manager handling across all remote storage tools.
		{
			name:       "nil manager",
			nilManager: true,
		},
		// Exercises disabled non-nil manager handling across all remote storage tools.
		{
			name:       "disabled manager",
			nilManager: false,
		},
	}

	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			env := newRemoteStorageTestEnv(t, mode.nilManager, nil)
			for _, tc := range toolCalls {
				t.Run(tc.name, func(t *testing.T) {
					env.obs.reset()

					text, isError := callTool(t, t.Context(), env.session, tc.tool, tc.args)

					checkToolResult(t, tc.tool, text, isError, wantText, true)
					wantMeta := metadata.Snapshot{
						ErrorCode: "REMOTE_STORAGE_DISABLED",
					}
					if diff := cmp.Diff(wantMeta, env.obs.single(t)); diff != "" {
						t.Errorf("%s metadata mismatch (-want +got):\n%s", tc.tool, diff)
					}
				})
			}
		})
	}
}

// TestRemoteStorageHandler_ListRemoteFiles verifies list_remote_files forwarding, pagination metadata, formatting, and error mapping.
func TestRemoteStorageHandler_ListRemoteFiles(t *testing.T) {
	modifiedAt := time.Date(2026, 5, 1, 12, 30, 0, 0, time.UTC)

	testCases := []struct {
		name        string
		provider    *stubRemoteStorageProvider
		args        map[string]any
		wantText    string
		wantIsError bool
		wantMeta    metadata.Snapshot
		wantReq     *remotestorage.ListRequest
	}{
		// Lists entries with breadcrumbs, pagination token, and HasMore metadata while forwarding all request fields.
		{
			name: "populated page with nextPageToken",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanList: true,
					},
				},
				listFn: func(ctx context.Context, req remotestorage.ListRequest) (*remotestorage.ListResult, error) {
					return &remotestorage.ListResult{
						CurrentFolderID:     "folder-1",
						CurrentFolderName:   "prod",
						CurrentFolderWebURL: "https://storage.example/folders/folder-1",
						RootFolderID:        "root",
						Breadcrumbs: []remotestorage.Breadcrumb{
							{
								FolderID: "root",
								Name:     "Root",
							},
							{
								FolderID: "folder-1",
								Name:     "prod",
							},
						},
						Entries: []remotestorage.Entry{
							{
								ID:   "folder-2",
								Name: "sub",
								Kind: remotestorage.EntryKindFolder,
							},
							{
								ID:           "file-1",
								Name:         "cluster.khi",
								Kind:         remotestorage.EntryKindInspectionFile,
								SizeBytes:    2048,
								ModifiedTime: modifiedAt,
								WebURL:       "https://storage.example/files/file-1",
							},
						},
						NextPageToken: "page-2",
					}, nil
				},
			},
			args: map[string]any{
				"folderId":  "folder-1",
				"query":     "cluster",
				"pageToken": "page-1",
				"pageSize":  20,
				"parameters": map[string]any{
					"bucket": "archive",
				},
			},
			wantText: readGolden(t, "testdata/remote_storage_list.golden.md"),
			wantMeta: metadata.Snapshot{
				HasMore: true,
			},
			wantReq: &remotestorage.ListRequest{
				FolderID:  "folder-1",
				Query:     "cluster",
				PageToken: "page-1",
				PageSize:  20,
				Parameters: map[string]string{
					"bucket": "archive",
				},
			},
		},
		// Lists an empty directory and records HasMore false when no nextPageToken is returned.
		{
			name: "empty directory without pagination",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanList: true,
					},
				},
			},
			args:     map[string]any{},
			wantText: readGolden(t, "testdata/remote_storage_list_empty.golden.md"),
			wantMeta: metadata.Snapshot{
				HasMore: false,
			},
			wantReq: &remotestorage.ListRequest{},
		},
		// Rejects negative pageSize with INVALID_ARGUMENT before contacting the provider.
		{
			name: "negative pageSize returns INVALID_ARGUMENT",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanList: true,
					},
				},
			},
			args: map[string]any{
				"pageSize": -1,
			},
			wantText: strings.Join([]string{
				"Error: INVALID_ARGUMENT",
				"",
				"- Field `pageSize` must be non-negative.",
			}, "\n"),
			wantIsError: true,
			wantMeta: metadata.Snapshot{
				ErrorCode: "INVALID_ARGUMENT",
			},
		},
		// Maps provider ErrOutOfScope to OUT_OF_SCOPE with root browsing guidance.
		{
			name: "out of scope folder returns OUT_OF_SCOPE",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanList: true,
					},
				},
				listFn: func(ctx context.Context, req remotestorage.ListRequest) (*remotestorage.ListResult, error) {
					return nil, fmt.Errorf("%w: folder outside root", remotestorage.ErrOutOfScope)
				},
			},
			args: map[string]any{
				"folderId": "outside",
			},
			wantText: strings.Join([]string{
				"Error: OUT_OF_SCOPE",
				"",
				"- remote storage target is out of scope: folder outside root",
				"- Call `list_remote_files` without `folderId` to browse from the configured root folder.",
			}, "\n"),
			wantIsError: true,
			wantMeta: metadata.Snapshot{
				ErrorCode: "OUT_OF_SCOPE",
			},
		},
		// Maps missing CanList capability to PERMISSION_DENIED.
		{
			name: "provider without CanList returns PERMISSION_DENIED",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanList: false,
					},
				},
			},
			args: map[string]any{},
			wantText: strings.Join([]string{
				"Error: PERMISSION_DENIED",
				"",
				"- remote storage permission denied: remote storage provider does not support listing",
				"- Check provider capabilities in `khi://remote-storage` and verify access permissions for the target resource.",
			}, "\n"),
			wantIsError: true,
			wantMeta: metadata.Snapshot{
				ErrorCode: "PERMISSION_DENIED",
			},
		},
		// Maps unexpected provider listing errors to REMOTE_STORAGE_ERROR.
		{
			name: "unexpected listing failure returns REMOTE_STORAGE_ERROR",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanList: true,
					},
				},
				listFn: func(ctx context.Context, req remotestorage.ListRequest) (*remotestorage.ListResult, error) {
					return nil, errors.New("backend temporarily unreachable")
				},
			},
			args: map[string]any{},
			wantText: strings.Join([]string{
				"Error: REMOTE_STORAGE_ERROR",
				"",
				"- backend temporarily unreachable",
				"- Retry the operation if the failure is transient.",
			}, "\n"),
			wantIsError: true,
			wantMeta: metadata.Snapshot{
				ErrorCode: "REMOTE_STORAGE_ERROR",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			env := newRemoteStorageTestEnv(t, false, tc.provider)
			env.obs.reset()

			text, isError := callTool(t, t.Context(), env.session, "list_remote_files", tc.args)

			checkToolResult(t, "list_remote_files", text, isError, tc.wantText, tc.wantIsError)
			if diff := cmp.Diff(tc.wantMeta, env.obs.single(t)); diff != "" {
				t.Errorf("list_remote_files metadata mismatch (-want +got):\n%s", diff)
			}
			if tc.wantReq != nil {
				if diff := cmp.Diff(*tc.wantReq, tc.provider.recordedListReq()); diff != "" {
					t.Errorf("forwarded ListRequest mismatch (-want +got):\n%s", diff)
				}
			}
		})
	}
}

// TestRemoteStorageHandler_ImportInlineAndErrors verifies inline import completion by entryId or URI and structured error responses.
func TestRemoteStorageHandler_ImportInlineAndErrors(t *testing.T) {
	validArchive := createRemoteTestKHIBytes(t, "prod-cluster-1", "prod-cluster-1.khi")

	testCases := []struct {
		name          string
		provider      *stubRemoteStorageProvider
		args          map[string]any
		wantIsError   bool
		wantErrorCode string
		wantContains  []string
		wantDownload  *remotestorage.DownloadRequest
	}{
		// Completes inline when downloading a valid .khi archive by entryId with source metadata.
		{
			name: "inline import by entryId succeeds",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanImport: true,
					},
				},
				downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
					_, err := dest.Write(validArchive)
					return &remotestorage.Entry{
						ID:     req.EntryID,
						Name:   "prod-cluster-1.khi",
						Kind:   remotestorage.EntryKindInspectionFile,
						WebURL: "https://storage.example/files/file-1",
					}, err
				},
			},
			args: map[string]any{
				"entryId": "file-1",
				"parameters": map[string]any{
					"bucket": "archive",
				},
				"waitSeconds": 10,
			},
			wantContains: []string{
				"# Remote Import Complete",
				"- Status: DONE",
				"- Inspection ID: `inspection-imported-1`",
				"- Inspection name: prod-cluster-1",
				fmt.Sprintf("- File size: %d bytes", len(validArchive)),
				"- Source entry ID: `file-1`",
				"- Source file name: `prod-cluster-1.khi`",
				"- Source URL: `https://storage.example/files/file-1`",
				"Read `khi://inspections/inspection-imported-1`",
			},
			wantDownload: &remotestorage.DownloadRequest{
				EntryID: "file-1",
				Parameters: map[string]string{
					"bucket": "archive",
				},
			},
		},
		// Completes inline when downloading by URI with nil SourceEntry.
		{
			name: "inline import by uri succeeds without source entry",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanImport:         true,
						SupportsURILookup: true,
					},
				},
				downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
					_, err := dest.Write(validArchive)
					return nil, err
				},
			},
			args: map[string]any{
				"uri": "https://storage.example/files/file-1",
			},
			wantContains: []string{
				"# Remote Import Complete",
				"- Status: DONE",
				"- Inspection ID: `inspection-imported-1`",
			},
			wantDownload: &remotestorage.DownloadRequest{
				URI: "https://storage.example/files/file-1",
			},
		},
		// Returns INVALID_ARGUMENT when neither entryId nor uri is provided.
		{
			name: "missing entryId and uri returns INVALID_ARGUMENT",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanImport: true,
					},
				},
			},
			args:          map[string]any{},
			wantIsError:   true,
			wantErrorCode: "INVALID_ARGUMENT",
			wantContains: []string{
				"Error: INVALID_ARGUMENT",
			},
		},
		// Returns INVALID_KHI_FILE when downloaded content is corrupt.
		{
			name: "corrupt archive returns INVALID_KHI_FILE",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanImport: true,
					},
				},
				downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
					_, err := dest.Write([]byte("not-a-valid-khi-file"))
					return nil, err
				},
			},
			args: map[string]any{
				"entryId": "corrupt-1",
			},
			wantIsError:   true,
			wantErrorCode: "INVALID_KHI_FILE",
			wantContains: []string{
				"Error: INVALID_KHI_FILE",
			},
		},
		// Returns TRANSFER_FAILED when download fails with an unclassified provider error.
		{
			name: "unclassified download error returns TRANSFER_FAILED",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanImport: true,
					},
				},
				downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
					return nil, errors.New("connection reset by peer")
				},
			},
			args: map[string]any{
				"entryId": "flaky-1",
			},
			wantIsError:   true,
			wantErrorCode: "TRANSFER_FAILED",
			wantContains: []string{
				"Error: TRANSFER_FAILED",
				"connection reset by peer",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			env := newRemoteStorageTestEnv(t, false, tc.provider)
			env.obs.reset()

			text, isError := callTool(t, t.Context(), env.session, "import_remote_inspection", tc.args)

			if isError != tc.wantIsError {
				t.Fatalf("import_remote_inspection isError = %v, want %v (text=%q)", isError, tc.wantIsError, text)
			}
			for _, sub := range tc.wantContains {
				if !strings.Contains(text, sub) {
					t.Errorf("import_remote_inspection output missing %q:\n%s", sub, text)
				}
			}
			wantMeta := metadata.Snapshot{
				ErrorCode: tc.wantErrorCode,
			}
			if diff := cmp.Diff(wantMeta, env.obs.single(t)); diff != "" {
				t.Errorf("import_remote_inspection metadata mismatch (-want +got):\n%s", diff)
			}
			if tc.wantDownload != nil {
				if diff := cmp.Diff(*tc.wantDownload, tc.provider.recordedDownloadReq()); diff != "" {
					t.Errorf("forwarded DownloadRequest mismatch (-want +got):\n%s", diff)
				}
			}
		})
	}
}

// TestRemoteStorageHandler_ImportAsyncAndWait verifies hybrid inline timeout returning IN_PROGRESS followed by wait_remote_transfer until DONE.
func TestRemoteStorageHandler_ImportAsyncAndWait(t *testing.T) {
	validArchive := createRemoteTestKHIBytes(t, "async-cluster", "async-cluster.khi")
	progressReported := make(chan struct{})
	releaseDownload := make(chan struct{})
	provider := &stubRemoteStorageProvider{
		info: remotestorage.ProviderInfo{
			Capabilities: remotestorage.Capabilities{
				CanImport: true,
			},
		},
		downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
			if err := onProgress(remotestorage.TransferProgress{
				ProgressPercentage: 45,
				BytesTransferred:   450,
				TotalBytes:         1000,
				Message:            "Downloading archive",
			}); err != nil {
				return nil, err
			}
			close(progressReported)
			<-releaseDownload
			_, err := dest.Write(validArchive)
			return &remotestorage.Entry{
				ID:   req.EntryID,
				Name: "async-cluster.khi",
				Kind: remotestorage.EntryKindInspectionFile,
			}, err
		},
	}
	env := newRemoteStorageTestEnv(t, false, provider)

	// Use a short deadline (< defaultWaitTimeoutSeconds) so waitSeconds=0 and timeoutSeconds=0 must return immediately without falling back to the 30s default wait.
	startCtx, cancelStart := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelStart()
	startText, startErr := callTool(t, startCtx, env.session, "import_remote_inspection", map[string]any{
		"entryId":     "file-async",
		"waitSeconds": 0,
	})
	if startErr {
		t.Fatalf("import_remote_inspection returned unexpected error: %s", startText)
	}
	transferID := extractBacktickValueAfter(t, startText, "Transfer `")
	<-progressReported

	pollCtx, cancelPoll := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelPoll()
	pollText, pollErr := callTool(t, pollCtx, env.session, "wait_remote_transfer", map[string]any{
		"transferId":     transferID,
		"timeoutSeconds": 0,
	})
	close(releaseDownload)

	doneText, doneErr := callTool(t, t.Context(), env.session, "wait_remote_transfer", map[string]any{
		"transferId": transferID,
	})

	if pollErr {
		t.Fatalf("wait_remote_transfer(0) returned unexpected error: %s", pollText)
	}
	wantPoll := strings.Join([]string{
		fmt.Sprintf("# Remote Import Transfer `%s`", transferID),
		"",
		"- Status: IN_PROGRESS",
		"- Progress: 45% (450 / 1000 bytes)",
		"- Message: Downloading archive",
		"",
		fmt.Sprintf("Call `wait_remote_transfer` with `transferId` `%s` to continue waiting, or `cancel_remote_transfer` to cancel.", transferID),
	}, "\n")
	checkToolResult(t, "wait_remote_transfer(0)", pollText, pollErr, wantPoll, false)
	if doneErr {
		t.Fatalf("wait_remote_transfer(default) returned unexpected error: %s", doneText)
	}
	wantDone := strings.Join([]string{
		"# Remote Import Complete",
		"",
		"- Status: DONE",
		fmt.Sprintf("- Transfer ID: `%s`", transferID),
		"- Inspection ID: `inspection-imported-1`",
		"- Inspection name: async-cluster",
		fmt.Sprintf("- File size: %d bytes", len(validArchive)),
		"- Source entry ID: `file-async`",
		"- Source file name: `async-cluster.khi`",
		"",
		"Read `khi://inspections/inspection-imported-1` for the summary and filter vocabulary, then investigate with `search_timelines`, `search_logs`, `render_timelines`, `get_timeline_logs`, `get_log`, and `get_resource_revisions`.",
	}, "\n")
	checkToolResult(t, "wait_remote_transfer(default)", doneText, doneErr, wantDone, false)
}

// TestRemoteStorageHandler_SaveInspectionToRemote verifies inline save, conflict policies, conflict error hints, read-only errors, and async save polling.
func TestRemoteStorageHandler_SaveInspectionToRemote(t *testing.T) {
	validArchive := createRemoteTestKHIBytes(t, "save-cluster", "save-cluster.khi")

	testCases := []struct {
		name          string
		provider      *stubRemoteStorageProvider
		args          map[string]any
		wantIsError   bool
		wantErrorCode string
		wantContains  []string
		wantPolicy    *remotestorage.ConflictPolicy
	}{
		// Saves inline with overwrite policy and renders saved entry metadata and overwritten=yes.
		{
			name: "inline save with overwrite policy",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanSave:           true,
						SupportsOverwrite: true,
					},
				},
				uploadFn: func(ctx context.Context, req remotestorage.UploadRequest, src io.Reader, onProgress remotestorage.ProgressFunc) (*remotestorage.UploadResult, error) {
					return &remotestorage.UploadResult{
						Entry: remotestorage.Entry{
							ID:             "saved-overwrite",
							Name:           req.FileName,
							Kind:           remotestorage.EntryKindInspectionFile,
							SizeBytes:      req.TotalSizeBytes,
							ParentFolderID: req.FolderID,
							WebURL:         "https://storage.example/files/saved-overwrite",
						},
						Overwritten: true,
					}, nil
				},
			},
			args: map[string]any{
				"inspectionId":   "insp-save",
				"folderId":       "folder-prod",
				"fileName":       "custom-export.khi",
				"conflictPolicy": "overwrite",
				"parameters": map[string]any{
					"bucket": "archive",
				},
				"waitSeconds": 10,
			},
			wantContains: []string{
				"# Remote Save Complete",
				"- Status: DONE",
				"- Entry ID: `saved-overwrite`",
				"- File name: `custom-export.khi`",
				fmt.Sprintf("- File size: %d bytes", len(validArchive)),
				"- Overwritten: yes",
				"- Parent folder ID: `folder-prod`",
				"- Web URL: `https://storage.example/files/saved-overwrite`",
			},
			wantPolicy: ptrConflictPolicy(remotestorage.ConflictPolicyOverwrite),
		},
		// Saves inline with rename policy and reports overwritten=no.
		{
			name: "inline save with rename policy",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanSave: true,
					},
				},
			},
			args: map[string]any{
				"inspectionId":   "insp-save",
				"conflictPolicy": "rename",
			},
			wantContains: []string{
				"# Remote Save Complete",
				"- Status: DONE",
				"- Entry ID: `saved-1`",
				"- Overwritten: no",
			},
			wantPolicy: ptrConflictPolicy(remotestorage.ConflictPolicyRename),
		},
		// Defaults omitted conflictPolicy to fail and returns ALREADY_EXISTS with conflict remediation guidance on collision.
		{
			name: "conflict returns ALREADY_EXISTS with actionable hint",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanSave: true,
					},
				},
				uploadFn: func(ctx context.Context, req remotestorage.UploadRequest, src io.Reader, onProgress remotestorage.ProgressFunc) (*remotestorage.UploadResult, error) {
					return nil, fmt.Errorf("%w: file already exists", remotestorage.ErrAlreadyExists)
				},
			},
			args: map[string]any{
				"inspectionId": "insp-save",
			},
			wantIsError:   true,
			wantErrorCode: "ALREADY_EXISTS",
			wantContains: []string{
				"Error: ALREADY_EXISTS",
				"Retry with conflictPolicy='overwrite' or conflictPolicy='rename', or specify a different fileName.",
			},
			wantPolicy: ptrConflictPolicy(remotestorage.ConflictPolicyFail),
		},
		// Rejects invalid conflictPolicy strings with INVALID_ARGUMENT.
		{
			name: "invalid conflictPolicy returns INVALID_ARGUMENT",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanSave: true,
					},
				},
			},
			args: map[string]any{
				"inspectionId":   "insp-save",
				"conflictPolicy": "replace",
			},
			wantIsError:   true,
			wantErrorCode: "INVALID_ARGUMENT",
			wantContains: []string{
				"Error: INVALID_ARGUMENT",
				`invalid conflictPolicy "replace"`,
			},
		},
		// Returns READ_ONLY when provider does not support saving.
		{
			name: "read-only provider returns READ_ONLY",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					Capabilities: remotestorage.Capabilities{
						CanSave: false,
					},
				},
			},
			args: map[string]any{
				"inspectionId": "insp-save",
			},
			wantIsError:   true,
			wantErrorCode: "READ_ONLY",
			wantContains: []string{
				"Error: READ_ONLY",
				"Remote storage is read-only",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			env := newRemoteStorageTestEnv(t, false, tc.provider)
			registerRemoteTestInspection(t, env.server, env.dataDir, "insp-save", "save-cluster", validArchive)
			env.obs.reset()

			text, isError := callTool(t, t.Context(), env.session, "save_inspection_to_remote", tc.args)

			if isError != tc.wantIsError {
				t.Fatalf("save_inspection_to_remote isError = %v, want %v (text=%q)", isError, tc.wantIsError, text)
			}
			for _, sub := range tc.wantContains {
				if !strings.Contains(text, sub) {
					t.Errorf("save_inspection_to_remote output missing %q:\n%s", sub, text)
				}
			}
			wantMeta := metadata.Snapshot{
				ErrorCode: tc.wantErrorCode,
			}
			if diff := cmp.Diff(wantMeta, env.obs.single(t)); diff != "" {
				t.Errorf("save_inspection_to_remote metadata mismatch (-want +got):\n%s", diff)
			}
			if tc.wantPolicy != nil {
				if gotPolicy := tc.provider.recordedUploadReq().ConflictPolicy; gotPolicy != *tc.wantPolicy {
					t.Errorf("UploadRequest.ConflictPolicy = %v, want %v", gotPolicy, *tc.wantPolicy)
				}
			}
		})
	}
}

// TestRemoteStorageHandler_SaveAsyncAndCancel verifies async save transfers can be polled with wait_remote_transfer and cancelled with cancel_remote_transfer.
func TestRemoteStorageHandler_SaveAsyncAndCancel(t *testing.T) {
	validArchive := createRemoteTestKHIBytes(t, "save-async", "save-async.khi")

	t.Run("cancels in-progress save transfer", func(t *testing.T) {
		uploadStarted := make(chan struct{})
		provider := &stubRemoteStorageProvider{
			info: remotestorage.ProviderInfo{
				Capabilities: remotestorage.Capabilities{
					CanSave: true,
				},
			},
			uploadFn: func(ctx context.Context, req remotestorage.UploadRequest, src io.Reader, onProgress remotestorage.ProgressFunc) (*remotestorage.UploadResult, error) {
				close(uploadStarted)
				<-ctx.Done()
				return nil, ctx.Err()
			},
		}
		env := newRemoteStorageTestEnv(t, false, provider)
		registerRemoteTestInspection(t, env.server, env.dataDir, "insp-cancel", "save-async", validArchive)

		// Use a short deadline (< defaultWaitTimeoutSeconds) so waitSeconds=0 must return immediately without waiting for the 30s default.
		startCtx, cancelStart := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancelStart()
		startText, startErr := callTool(t, startCtx, env.session, "save_inspection_to_remote", map[string]any{
			"inspectionId": "insp-cancel",
			"waitSeconds":  0,
		})
		if startErr {
			t.Fatalf("save_inspection_to_remote returned unexpected error: %s", startText)
		}
		transferID := extractBacktickValueAfter(t, startText, "Transfer `")
		<-uploadStarted

		cancelText, cancelErr := callTool(t, t.Context(), env.session, "cancel_remote_transfer", map[string]any{
			"transferId": transferID,
		})
		waitText, waitErr := callTool(t, t.Context(), env.session, "wait_remote_transfer", map[string]any{
			"transferId":     transferID,
			"timeoutSeconds": 0,
		})

		wantCancelled := strings.Join([]string{
			fmt.Sprintf("# Remote Save Transfer `%s`", transferID),
			"",
			"- Status: CANCELLED",
		}, "\n")
		checkToolResult(t, "cancel_remote_transfer", cancelText, cancelErr, wantCancelled, false)
		checkToolResult(t, "wait_remote_transfer", waitText, waitErr, wantCancelled, false)
	})

	t.Run("cancel on already-completed transfer returns final DONE status", func(t *testing.T) {
		provider := &stubRemoteStorageProvider{
			info: remotestorage.ProviderInfo{
				Capabilities: remotestorage.Capabilities{
					CanSave: true,
				},
			},
		}
		env := newRemoteStorageTestEnv(t, false, provider)
		registerRemoteTestInspection(t, env.server, env.dataDir, "insp-done", "save-async", validArchive)

		startText, startErr := callTool(t, t.Context(), env.session, "save_inspection_to_remote", map[string]any{
			"inspectionId": "insp-done",
			"waitSeconds":  10,
		})
		if startErr {
			t.Fatalf("save_inspection_to_remote returned unexpected error: %s", startText)
		}
		transferID := extractBacktickValueAfter(t, startText, "- Transfer ID: `")

		cancelText, cancelErr := callTool(t, t.Context(), env.session, "cancel_remote_transfer", map[string]any{
			"transferId": transferID,
		})

		checkToolResult(t, "cancel_remote_transfer(completed)", cancelText, cancelErr, startText, false)
	})

	t.Run("cancel returns IN_PROGRESS snapshot when provider does not exit within cancelWaitTimeout", func(t *testing.T) {
		downloadStarted := make(chan struct{})
		unblockDownload := make(chan struct{})
		t.Cleanup(func() {
			close(unblockDownload)
		})
		provider := &stubRemoteStorageProvider{
			info: remotestorage.ProviderInfo{
				Capabilities: remotestorage.Capabilities{
					CanImport: true,
				},
			},
			downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
				close(downloadStarted)
				<-unblockDownload
				return nil, context.Canceled
			},
		}
		env := newRemoteStorageTestEnv(t, false, provider)
		env.handler.cancelWaitTimeout = 20 * time.Millisecond

		startText, startErr := callTool(t, t.Context(), env.session, "import_remote_inspection", map[string]any{
			"entryId":     "stuck-file",
			"waitSeconds": 0,
		})
		if startErr {
			t.Fatalf("import_remote_inspection returned unexpected error: %s", startText)
		}
		transferID := extractBacktickValueAfter(t, startText, "Transfer `")
		<-downloadStarted

		cancelText, cancelErr := callTool(t, t.Context(), env.session, "cancel_remote_transfer", map[string]any{
			"transferId": transferID,
		})

		wantInProgress := strings.Join([]string{
			fmt.Sprintf("# Remote Import Transfer `%s`", transferID),
			"",
			"- Status: IN_PROGRESS",
			"",
			fmt.Sprintf("Call `wait_remote_transfer` with `transferId` `%s` to continue waiting, or `cancel_remote_transfer` to cancel.", transferID),
		}, "\n")
		checkToolResult(t, "cancel_remote_transfer(timeout)", cancelText, cancelErr, wantInProgress, false)
	})
}

// TestRemoteStorageHandler_WaitAndCancelErrors verifies validation and NOT_FOUND errors for wait_remote_transfer and cancel_remote_transfer.
func TestRemoteStorageHandler_WaitAndCancelErrors(t *testing.T) {
	provider := &stubRemoteStorageProvider{
		info: remotestorage.ProviderInfo{
			Capabilities: remotestorage.Capabilities{
				CanImport: true,
				CanSave:   true,
			},
		},
	}

	testCases := []struct {
		name          string
		tool          string
		args          map[string]any
		wantErrorCode string
		wantContains  string
	}{
		// Rejects blank transferId on wait_remote_transfer.
		{
			name: "wait blank transferId returns INVALID_ARGUMENT",
			tool: "wait_remote_transfer",
			args: map[string]any{
				"transferId": "   ",
			},
			wantErrorCode: "INVALID_ARGUMENT",
			wantContains:  "Field `transferId` is required.",
		},
		// Returns NOT_FOUND for an unknown transferId on wait_remote_transfer.
		{
			name: "wait unknown transferId returns NOT_FOUND",
			tool: "wait_remote_transfer",
			args: map[string]any{
				"transferId": "missing-transfer",
			},
			wantErrorCode: "NOT_FOUND",
			wantContains:  "Error: NOT_FOUND",
		},
		// Rejects blank transferId on cancel_remote_transfer.
		{
			name: "cancel blank transferId returns INVALID_ARGUMENT",
			tool: "cancel_remote_transfer",
			args: map[string]any{
				"transferId": "",
			},
			wantErrorCode: "INVALID_ARGUMENT",
			wantContains:  "Field `transferId` is required.",
		},
		// Returns NOT_FOUND for an unknown transferId on cancel_remote_transfer.
		{
			name: "cancel unknown transferId returns NOT_FOUND",
			tool: "cancel_remote_transfer",
			args: map[string]any{
				"transferId": "missing-transfer",
			},
			wantErrorCode: "NOT_FOUND",
			wantContains:  "Error: NOT_FOUND",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			env := newRemoteStorageTestEnv(t, false, provider)
			env.obs.reset()

			text, isError := callTool(t, t.Context(), env.session, tc.tool, tc.args)

			if !isError {
				t.Fatalf("%s isError = false, want true (text=%q)", tc.tool, text)
			}
			if !strings.Contains(text, tc.wantContains) {
				t.Errorf("%s output missing %q:\n%s", tc.tool, tc.wantContains, text)
			}
			wantMeta := metadata.Snapshot{
				ErrorCode: tc.wantErrorCode,
			}
			if diff := cmp.Diff(wantMeta, env.obs.single(t)); diff != "" {
				t.Errorf("%s metadata mismatch (-want +got):\n%s", tc.tool, diff)
			}
		})
	}
}

// TestRemoteStorageHandler_CallerContextCanceled verifies handler methods return protocol context errors when the caller context is canceled.
func TestRemoteStorageHandler_CallerContextCanceled(t *testing.T) {
	validArchive := createRemoteTestKHIBytes(t, "ctx-cluster", "ctx-cluster.khi")
	downloadStarted := make(chan struct{}, 2)
	uploadStarted := make(chan struct{}, 1)
	unblock := make(chan struct{})
	provider := &stubRemoteStorageProvider{
		info: remotestorage.ProviderInfo{
			Capabilities: remotestorage.Capabilities{
				CanList:   true,
				CanImport: true,
				CanSave:   true,
			},
		},
		listFn: func(ctx context.Context, req remotestorage.ListRequest) (*remotestorage.ListResult, error) {
			return nil, ctx.Err()
		},
		downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
			downloadStarted <- struct{}{}
			<-unblock
			return nil, context.Canceled
		},
		uploadFn: func(ctx context.Context, req remotestorage.UploadRequest, src io.Reader, onProgress remotestorage.ProgressFunc) (*remotestorage.UploadResult, error) {
			uploadStarted <- struct{}{}
			<-unblock
			return nil, context.Canceled
		},
	}
	env := newRemoteStorageTestEnv(t, false, provider)
	registerRemoteTestInspection(t, env.server, env.dataDir, "insp-ctx", "ctx-cluster", validArchive)
	status, err := env.manager.StartImportTransfer(context.Background(), remotestorage.ImportRequest{
		EntryID: "slow-entry",
	}, 0)
	if err != nil {
		t.Fatalf("StartImportTransfer() failed: %v", err)
	}
	// Register cleanup after newRemoteStorageTestEnv so LIFO unblocks and drains the transfer before t.TempDir removal.
	t.Cleanup(func() {
		close(unblock)
		_, _ = env.manager.CancelTransfer(context.Background(), status.TransferID)
	})
	// Wait until the import goroutine passes os.CreateTemp so t.TempDir removal cannot race with temp file creation.
	<-downloadStarted

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	waitTen := 10

	testCases := []struct {
		name string
		tool string
	}{
		// Propagates context.Canceled from list_remote_files.
		{
			name: "list_remote_files",
			tool: "list_remote_files",
		},
		// Propagates context.Canceled from import_remote_inspection.
		{
			name: "import_remote_inspection",
			tool: "import_remote_inspection",
		},
		// Propagates context.Canceled from save_inspection_to_remote.
		{
			name: "save_inspection_to_remote",
			tool: "save_inspection_to_remote",
		},
		// Propagates context.Canceled from wait_remote_transfer.
		{
			name: "wait_remote_transfer",
			tool: "wait_remote_transfer",
		},
		// Propagates context.Canceled from cancel_remote_transfer.
		{
			name: "cancel_remote_transfer",
			tool: "cancel_remote_transfer",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var gotErr error
			switch tc.tool {
			case "list_remote_files":
				_, _, gotErr = env.handler.handleListRemoteFiles(canceledCtx, nil, ListRemoteFilesInput{})
			case "import_remote_inspection":
				// Drain downloadStarted before parent cleanup so the detached import goroutine finishes os.CreateTemp first.
				t.Cleanup(func() {
					<-downloadStarted
				})
				_, _, gotErr = env.handler.handleImportRemoteInspection(canceledCtx, nil, ImportRemoteInspectionInput{
					EntryID:     "slow-entry-canceled",
					WaitSeconds: &waitTen,
				})
			case "save_inspection_to_remote":
				// Drain uploadStarted before parent cleanup so the detached save goroutine stops reading dataDir first.
				t.Cleanup(func() {
					<-uploadStarted
				})
				_, _, gotErr = env.handler.handleSaveInspectionToRemote(canceledCtx, nil, SaveInspectionToRemoteInput{
					InspectionID: "insp-ctx",
					WaitSeconds:  &waitTen,
				})
			case "wait_remote_transfer":
				_, _, gotErr = env.handler.handleWaitRemoteTransfer(canceledCtx, nil, WaitRemoteTransferInput{
					TransferID:     status.TransferID,
					TimeoutSeconds: &waitTen,
				})
			case "cancel_remote_transfer":
				_, _, gotErr = env.handler.handleCancelRemoteTransfer(canceledCtx, nil, CancelRemoteTransferInput{
					TransferID: status.TransferID,
				})
			}

			if !errors.Is(gotErr, context.Canceled) {
				t.Errorf("%s error = %v, want context.Canceled", tc.name, gotErr)
			}
		})
	}
}

// TestRemoteStorageErrorResult verifies every remotestorage sentinel error and fallback maps to its expected MCP error code, hint, and metadata.
func TestRemoteStorageErrorResult(t *testing.T) {
	testCases := []struct {
		name         string
		err          error
		fallbackCode string
		wantCode     string
		wantHint     string
	}{
		// Maps ErrDisabled to REMOTE_STORAGE_DISABLED.
		{
			name:         "ErrDisabled",
			err:          remotestorage.ErrDisabled,
			fallbackCode: "TRANSFER_FAILED",
			wantCode:     "REMOTE_STORAGE_DISABLED",
			wantHint:     "Read `khi://remote-storage` to inspect server configuration, or use `export_inspection` for local downloads.",
		},
		// Maps ErrOutOfScope to OUT_OF_SCOPE.
		{
			name:         "ErrOutOfScope",
			err:          fmt.Errorf("%w: outside root", remotestorage.ErrOutOfScope),
			fallbackCode: "TRANSFER_FAILED",
			wantCode:     "OUT_OF_SCOPE",
			wantHint:     "Call `list_remote_files` without `folderId` to browse from the configured root folder.",
		},
		// Maps ErrNotFound to NOT_FOUND.
		{
			name:         "ErrNotFound",
			err:          fmt.Errorf("%w: entry-99", remotestorage.ErrNotFound),
			fallbackCode: "TRANSFER_FAILED",
			wantCode:     "NOT_FOUND",
			wantHint:     "Verify the `folderId`, `entryId`, `inspectionId`, or `transferId` and try again.",
		},
		// Maps ErrPermissionDenied to PERMISSION_DENIED.
		{
			name:         "ErrPermissionDenied",
			err:          fmt.Errorf("%w: forbidden", remotestorage.ErrPermissionDenied),
			fallbackCode: "TRANSFER_FAILED",
			wantCode:     "PERMISSION_DENIED",
			wantHint:     "Check provider capabilities in `khi://remote-storage` and verify access permissions for the target resource.",
		},
		// Maps ErrUnauthenticated to UNAUTHENTICATED.
		{
			name:         "ErrUnauthenticated",
			err:          fmt.Errorf("%w: token expired", remotestorage.ErrUnauthenticated),
			fallbackCode: "TRANSFER_FAILED",
			wantCode:     "UNAUTHENTICATED",
			wantHint:     "Re-authenticate or configure a valid access token for the remote storage provider, then retry.",
		},
		// Maps ErrReadOnly to READ_ONLY.
		{
			name:         "ErrReadOnly",
			err:          fmt.Errorf("%w: writes disabled", remotestorage.ErrReadOnly),
			fallbackCode: "TRANSFER_FAILED",
			wantCode:     "READ_ONLY",
			wantHint:     "Remote storage is read-only and does not accept uploads. Use `export_inspection` to download the `.khi` archive locally instead.",
		},
		// Maps ErrAlreadyExists to ALREADY_EXISTS with conflict policy hint.
		{
			name:         "ErrAlreadyExists",
			err:          fmt.Errorf("%w: cluster.khi", remotestorage.ErrAlreadyExists),
			fallbackCode: "TRANSFER_FAILED",
			wantCode:     "ALREADY_EXISTS",
			wantHint:     "Retry with conflictPolicy='overwrite' or conflictPolicy='rename', or specify a different fileName.",
		},
		// Maps ErrInvalidKHIFile to INVALID_KHI_FILE.
		{
			name:         "ErrInvalidKHIFile",
			err:          fmt.Errorf("%w: bad magic header", remotestorage.ErrInvalidKHIFile),
			fallbackCode: "TRANSFER_FAILED",
			wantCode:     "INVALID_KHI_FILE",
			wantHint:     "Verify that the selected remote file is a valid `.khi` archive.",
		},
		// Maps ErrInvalidArgument to INVALID_ARGUMENT.
		{
			name:         "ErrInvalidArgument",
			err:          fmt.Errorf("%w: missing field", remotestorage.ErrInvalidArgument),
			fallbackCode: "TRANSFER_FAILED",
			wantCode:     "INVALID_ARGUMENT",
			wantHint:     "Check the tool arguments and provider parameter specifications in `khi://remote-storage`.",
		},
		// Maps unclassified errors to the caller-provided fallback error code.
		{
			name:         "unclassified error uses fallback code",
			err:          errors.New("i/o timeout"),
			fallbackCode: "TRANSFER_FAILED",
			wantCode:     "TRANSFER_FAILED",
			wantHint:     "Retry the operation if the failure is transient.",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, rec := metadata.WithRecorder(context.Background())

			res, _, err := remoteStorageErrorResult(ctx, tc.err, tc.fallbackCode)

			if err != nil {
				t.Fatalf("remoteStorageErrorResult() unexpected error: %v", err)
			}
			gotText, gotIsError := toolResultText(t, tc.name, res)
			wantText := strings.Join([]string{
				"Error: " + tc.wantCode,
				"",
				"- " + tc.err.Error(),
				"- " + tc.wantHint,
			}, "\n")
			checkToolResult(t, tc.name, gotText, gotIsError, wantText, true)
			wantMeta := metadata.Snapshot{
				ErrorCode: tc.wantCode,
			}
			if diff := cmp.Diff(wantMeta, rec.Snapshot()); diff != "" {
				t.Errorf("metadata mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRemoteStorageFormattingHelpers verifies wait clamping, progress formatting, breadcrumbs, entry formatting, and conflict policy parsing.
func TestRemoteStorageFormattingHelpers(t *testing.T) {
	t.Run("clampWaitSeconds", func(t *testing.T) {
		testCases := []struct {
			name string
			in   int
			want time.Duration
		}{
			// Clamps negative values to zero.
			{
				name: "negative clamped to 0s",
				in:   -5,
				want: 0,
			},
			// Preserves explicit zero for non-blocking start or poll.
			{
				name: "zero stays 0s",
				in:   0,
				want: 0,
			},
			// Preserves values inside [0, 45].
			{
				name: "in-range value preserved",
				in:   15,
				want: 15 * time.Second,
			},
			// Caps values above 45 seconds to stay below MCP client timeouts.
			{
				name: "above max clamped to 45s",
				in:   120,
				want: 45 * time.Second,
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				got := clampWaitSeconds(tc.in)

				if got != tc.want {
					t.Errorf("clampWaitSeconds(%d) = %v, want %v", tc.in, got, tc.want)
				}
			})
		}
	})

	t.Run("formatTransferProgress", func(t *testing.T) {
		testCases := []struct {
			name     string
			progress remotestorage.TransferProgress
			want     string
		}{
			// Formats percentage and byte fraction when TotalBytes is positive.
			{
				name: "with known total bytes",
				progress: remotestorage.TransferProgress{
					ProgressPercentage: 50,
					BytesTransferred:   512,
					TotalBytes:         1024,
				},
				want: "50% (512 / 1024 bytes)",
			},
			// Formats percentage and transferred bytes when TotalBytes is unknown.
			{
				name: "with transferred bytes only",
				progress: remotestorage.TransferProgress{
					ProgressPercentage: 25,
					BytesTransferred:   256,
				},
				want: "25% (256 bytes)",
			},
			// Clamps negative percentages to 0% and omits byte counters when zero.
			{
				name: "negative percentage clamped to zero",
				progress: remotestorage.TransferProgress{
					ProgressPercentage: -10,
				},
				want: "0%",
			},
			// Clamps percentages above 100 to 100%.
			{
				name: "percentage above 100 clamped",
				progress: remotestorage.TransferProgress{
					ProgressPercentage: 150,
				},
				want: "100%",
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				got := formatTransferProgress(tc.progress)

				if got != tc.want {
					t.Errorf("formatTransferProgress() = %q, want %q", got, tc.want)
				}
			})
		}
	})

	t.Run("formatBreadcrumbs", func(t *testing.T) {
		testCases := []struct {
			name   string
			crumbs []remotestorage.Breadcrumb
			want   string
		}{
			// Returns empty string for empty breadcrumbs.
			{
				name:   "empty breadcrumbs",
				crumbs: nil,
				want:   "",
			},
			// Formats name+ID, name-only, ID-only, and skips blank segments.
			{
				name: "mixed breadcrumb segments",
				crumbs: []remotestorage.Breadcrumb{
					{
						FolderID: "root",
						Name:     "Root",
					},
					{
						Name: "UnnamedID",
					},
					{
						FolderID: "id-only",
					},
					{},
				},
				want: "Root (`root`) / UnnamedID / `id-only`",
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				got := formatBreadcrumbs(tc.crumbs)

				if got != tc.want {
					t.Errorf("formatBreadcrumbs() = %q, want %q", got, tc.want)
				}
			})
		}
	})

	t.Run("entry formatting", func(t *testing.T) {
		testCases := []struct {
			name     string
			entry    remotestorage.Entry
			wantKind string
			wantSize string
		}{
			// Formats folder entries as "folder" with "-" size.
			{
				name: "folder entry",
				entry: remotestorage.Entry{
					Kind:      remotestorage.EntryKindFolder,
					SizeBytes: 100,
				},
				wantKind: "folder",
				wantSize: "-",
			},
			// Formats inspection file entries with positive size as decimal byte count.
			{
				name: "file with size",
				entry: remotestorage.Entry{
					Kind:      remotestorage.EntryKindInspectionFile,
					SizeBytes: 4096,
				},
				wantKind: "file",
				wantSize: "4096",
			},
			// Formats inspection file entries with zero size as "-".
			{
				name: "file with unknown size",
				entry: remotestorage.Entry{
					Kind:      remotestorage.EntryKindInspectionFile,
					SizeBytes: 0,
				},
				wantKind: "file",
				wantSize: "-",
			},
			// Formats unspecified entry kind as "unknown".
			{
				name: "unspecified kind",
				entry: remotestorage.Entry{
					Kind: remotestorage.EntryKindUnspecified,
				},
				wantKind: "unknown",
				wantSize: "-",
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				gotKind := entryKindLabel(tc.entry.Kind)
				gotSize := formatEntrySize(tc.entry)

				if gotKind != tc.wantKind {
					t.Errorf("entryKindLabel() = %q, want %q", gotKind, tc.wantKind)
				}
				if gotSize != tc.wantSize {
					t.Errorf("formatEntrySize() = %q, want %q", gotSize, tc.wantSize)
				}
			})
		}
	})

	t.Run("parseConflictPolicy", func(t *testing.T) {
		testCases := []struct {
			name      string
			raw       string
			want      remotestorage.ConflictPolicy
			wantErrIs error
		}{
			// Defaults blank policy string to ConflictPolicyFail.
			{
				name: "blank defaults to fail",
				raw:  "  ",
				want: remotestorage.ConflictPolicyFail,
			},
			// Parses case-insensitive "FAIL" to ConflictPolicyFail.
			{
				name: "explicit fail",
				raw:  "FAIL",
				want: remotestorage.ConflictPolicyFail,
			},
			// Parses "overwrite" to ConflictPolicyOverwrite.
			{
				name: "overwrite",
				raw:  "overwrite",
				want: remotestorage.ConflictPolicyOverwrite,
			},
			// Parses "rename" to ConflictPolicyRename.
			{
				name: "rename",
				raw:  "rename",
				want: remotestorage.ConflictPolicyRename,
			},
			// Rejects unknown policy values with ErrInvalidArgument.
			{
				name:      "unknown policy rejected",
				raw:       "merge",
				wantErrIs: remotestorage.ErrInvalidArgument,
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				got, err := parseConflictPolicy(tc.raw)

				if tc.wantErrIs != nil {
					if !errors.Is(err, tc.wantErrIs) {
						t.Fatalf("parseConflictPolicy(%q) error = %v, want %v", tc.raw, err, tc.wantErrIs)
					}
					return
				}
				if err != nil {
					t.Fatalf("parseConflictPolicy(%q) unexpected error: %v", tc.raw, err)
				}
				if got != tc.want {
					t.Errorf("parseConflictPolicy(%q) = %v, want %v", tc.raw, got, tc.want)
				}
			})
		}
	})
}

func newRemoteStorageTestEnv(t *testing.T, nilManager bool, provider remotestorage.Provider) *remoteStorageTestEnv {
	t.Helper()
	dataDir := t.TempDir()
	inspServer, err := coreinspection.NewServer(&inspectioncore.IOConfig{
		TemporaryFolder: t.TempDir(),
		DataDestination: dataDir,
	})
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	var manager *remotestorage.Manager
	if !nilManager {
		manager = remotestorage.NewManager(provider, inspServer, nil)
		t.Cleanup(manager.Close)
	}
	handler := NewRemoteStorageHandler(manager)
	obs := &metadataObserver{}
	session := newObservedInMemorySession(t, []mcpsdk.Middleware{obs.middleware()}, handler)
	return &remoteStorageTestEnv{
		server:  inspServer,
		manager: manager,
		handler: handler,
		session: session,
		obs:     obs,
		dataDir: dataDir,
	}
}

func createRemoteTestKHIBytes(t *testing.T, inspectionName string, suggestedFileName string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer, err := khifilev6.NewWriter(&buf)
	if err != nil {
		t.Fatalf("khifilev6.NewWriter() failed: %v", err)
	}
	metadataChunk := &pb.MetadataChunk{
		Metadata: []*pb.MetadataItem{
			{
				Payload: &pb.MetadataItem_Header{
					Header: &pb.HeaderMetadata{
						InspectionName:    proto.String(inspectionName),
						InspectionType:    proto.String("gcp-gke"),
						SuggestedFilename: proto.String(suggestedFileName),
					},
				},
			},
		},
	}
	if err := writer.WriteChunk(khifilev6.ChunkTypeMetadata, metadataChunk); err != nil {
		t.Fatalf("writer.WriteChunk() failed: %v", err)
	}
	return buf.Bytes()
}

func registerRemoteTestInspection(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string, id string, name string, data []byte) {
	t.Helper()
	filePath := filepath.Join(destDir, id+".khi")
	if err := os.WriteFile(filePath, data, 0o600); err != nil {
		t.Fatalf("os.WriteFile() failed: %v", err)
	}
	store := inspectioncore.NewFileSystemInspectionResultRepository(filePath)
	md := typedmap.NewTypedMap()
	typedmap.Set(md, inspectionmetadata.HeaderMetadataKey, &inspectionmetadata.HeaderMetadata{
		InspectionName: name,
	})
	progress := inspectionmetadata.NewProgress()
	if err := progress.MarkDone(); err != nil {
		t.Fatalf("progress.MarkDone() failed: %v", err)
	}
	typedmap.Set(md, inspectionmetadata.ProgressMetadataKey, progress)
	server.RegisterImportedInspection(id, store, md.AsReadonly())
}

func extractBacktickValueAfter(t *testing.T, text string, marker string) string {
	t.Helper()
	_, rest, found := strings.Cut(text, marker)
	if !found {
		t.Fatalf("marker %q not found in:\n%s", marker, text)
	}
	id, _, found := strings.Cut(rest, "`")
	if !found {
		t.Fatalf("closing backtick after %q not found in:\n%s", marker, text)
	}
	if id == "" {
		t.Fatalf("empty value after %q in:\n%s", marker, text)
	}
	return id
}

func ptrConflictPolicy(p remotestorage.ConflictPolicy) *remotestorage.ConflictPolicy {
	return &p
}
