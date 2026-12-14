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
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/protobuf/proto"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

type stubProvider struct {
	info         ProviderInfo
	listFn       func(ctx context.Context, req ListRequest) (*ListResult, error)
	downloadFn   func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error)
	uploadFn     func(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error)
	mu           sync.Mutex
	lastListReq  ListRequest
	lastDownload DownloadRequest
	lastUpload   UploadRequest
	uploadedData []byte
}

func (p *stubProvider) Info() ProviderInfo {
	return p.info
}

func (p *stubProvider) ListEntries(ctx context.Context, req ListRequest) (*ListResult, error) {
	p.mu.Lock()
	p.lastListReq = req
	p.mu.Unlock()
	if p.listFn != nil {
		return p.listFn(ctx, req)
	}
	return &ListResult{}, nil
}

func (p *stubProvider) DownloadEntry(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
	p.mu.Lock()
	p.lastDownload = req
	p.mu.Unlock()
	if p.downloadFn != nil {
		return p.downloadFn(ctx, req, dest, onProgress)
	}
	return nil, nil
}

func (p *stubProvider) UploadEntry(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error) {
	data, readErr := io.ReadAll(src)
	p.mu.Lock()
	p.lastUpload = req
	p.uploadedData = data
	p.mu.Unlock()
	if readErr != nil {
		return nil, readErr
	}
	if p.uploadFn != nil {
		return p.uploadFn(ctx, req, bytes.NewReader(data), onProgress)
	}
	return &UploadResult{
		Entry: Entry{
			ID:        "saved-1",
			Name:      req.FileName,
			Kind:      EntryKindInspectionFile,
			SizeBytes: int64(len(data)),
		},
	}, nil
}

type fallbackReaderStore struct {
	data          []byte
	rangeErr      error
	readerErr     error
	sizeErr       error
	usedGetReader bool
}

func (s *fallbackReaderStore) GetWriter() (io.WriteCloser, error) {
	return nil, errors.New("not implemented")
}

func (s *fallbackReaderStore) GetReader() (io.ReadCloser, error) {
	s.usedGetReader = true
	if s.readerErr != nil {
		return nil, s.readerErr
	}
	return io.NopCloser(bytes.NewReader(s.data)), nil
}

func (s *fallbackReaderStore) GetRangeReader(start, maxLength int64) (io.ReadCloser, error) {
	if s.rangeErr != nil {
		return nil, s.rangeErr
	}
	return io.NopCloser(bytes.NewReader(s.data[start:maxLength])), nil
}

func (s *fallbackReaderStore) GetInspectionResultSizeInBytes() (int, error) {
	if s.sizeErr != nil {
		return 0, s.sizeErr
	}
	return len(s.data), nil
}

// TestNewManager verifies constructor invariants, data directory selection, enabled/info reporting, and idempotent Close.
func TestNewManager(t *testing.T) {
	t.Run("panics when inspectionServer is nil", func(t *testing.T) {
		defer func() {
			if r := recover(); r == nil {
				t.Errorf("NewManager(nil, nil, nil) expected panic, got none")
			}
		}()
		got := NewManager(nil, nil, nil)
		t.Fatalf("NewManager(nil, nil, nil) = %v, want panic", got)
	})

	testCases := []struct {
		name        string
		ioConfig    *inspectioncore.IOConfig
		provider    Provider
		wantEnabled bool
		wantInfo    ProviderInfo
	}{
		// Configures disabled mode and falls back to os.TempDir when provider and IOConfig are nil.
		{
			name:        "disabled manager with nil IOConfig",
			ioConfig:    nil,
			provider:    nil,
			wantEnabled: false,
		},
		// Configures enabled mode and uses DataDestination when both provider and DataDestination are set.
		{
			name:     "enabled manager with explicit DataDestination",
			ioConfig: &inspectioncore.IOConfig{DataDestination: t.TempDir()},
			provider: &stubProvider{
				info: ProviderInfo{
					DisplayName: "Object Storage",
					Description: "Generic remote archive backend",
					Capabilities: Capabilities{
						CanList:           true,
						CanImport:         true,
						CanSave:           true,
						SupportsFolders:   true,
						SupportsOverwrite: true,
						SupportsURILookup: true,
					},
					ParameterSpecs: []ParameterSpec{
						{
							Key:          "bucket",
							Label:        "Bucket",
							Description:  "Target storage bucket",
							Placeholder:  "my-bucket",
							Required:     true,
							DefaultValue: "default-bucket",
						},
					},
				},
			},
			wantEnabled: true,
			wantInfo: ProviderInfo{
				DisplayName: "Object Storage",
				Description: "Generic remote archive backend",
				Capabilities: Capabilities{
					CanList:           true,
					CanImport:         true,
					CanSave:           true,
					SupportsFolders:   true,
					SupportsOverwrite: true,
					SupportsURILookup: true,
				},
				ParameterSpecs: []ParameterSpec{
					{
						Key:          "bucket",
						Label:        "Bucket",
						Description:  "Target storage bucket",
						Placeholder:  "my-bucket",
						Required:     true,
						DefaultValue: "default-bucket",
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, err := coreinspection.NewServer(tc.ioConfig)
			if err != nil {
				t.Fatalf("coreinspection.NewServer() failed: %v", err)
			}

			manager := NewManager(tc.provider, server, nil)
			manager.Close()
			manager.Close()

			if manager.Enabled() != tc.wantEnabled {
				t.Errorf("Enabled() = %v, want %v", manager.Enabled(), tc.wantEnabled)
			}
			gotInfo, gotEnabled := manager.Info()
			if gotEnabled != tc.wantEnabled {
				t.Errorf("Info() enabled = %v, want %v", gotEnabled, tc.wantEnabled)
			}
			if diff := cmp.Diff(tc.wantInfo, gotInfo); diff != "" {
				t.Errorf("Info() mismatch (-want +got):\n%s", diff)
			}
			wantDir := os.TempDir()
			if tc.ioConfig != nil && tc.ioConfig.DataDestination != "" {
				wantDir = tc.ioConfig.DataDestination
			}
			if manager.dataDir != wantDir {
				t.Errorf("dataDir = %q, want %q", manager.dataDir, wantDir)
			}
		})
	}
}

// TestManager_ListEntries verifies capability checks, request forwarding, and error propagation for ListEntries.
func TestManager_ListEntries(t *testing.T) {
	modifiedAt := time.Date(2026, 5, 1, 12, 30, 0, 0, time.UTC)
	wantResult := &ListResult{
		CurrentFolderID:     "folder-1",
		CurrentFolderName:   "prod",
		CurrentFolderWebURL: "https://storage.example/folders/folder-1",
		RootFolderID:        "root",
		Breadcrumbs: []Breadcrumb{
			{FolderID: "root", Name: "Root"},
			{FolderID: "folder-1", Name: "prod"},
		},
		Entries: []Entry{
			{
				ID:             "folder-2",
				Name:           "sub",
				Kind:           EntryKindFolder,
				ParentFolderID: "folder-1",
			},
			{
				ID:             "file-1",
				Name:           "cluster.khi",
				Kind:           EntryKindInspectionFile,
				SizeBytes:      2048,
				ModifiedTime:   modifiedAt,
				WebURL:         "https://storage.example/files/file-1",
				ParentFolderID: "folder-1",
			},
			{
				ID:   "unknown-1",
				Name: "misc",
				Kind: EntryKindUnspecified,
			},
		},
		NextPageToken: "page-2",
	}

	testCases := []struct {
		name      string
		provider  *stubProvider
		req       ListRequest
		want      *ListResult
		wantErrIs error
	}{
		// Returns ErrDisabled when no remote storage provider is configured.
		{
			name:      "disabled provider returns ErrDisabled",
			provider:  nil,
			wantErrIs: ErrDisabled,
		},
		// Returns ErrPermissionDenied when provider does not advertise CanList.
		{
			name: "provider without CanList returns ErrPermissionDenied",
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanList: false}},
			},
			wantErrIs: ErrPermissionDenied,
		},
		// Forwards ListRequest parameters and returns provider ListResult when CanList is true.
		{
			name: "lists entries successfully",
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanList: true}},
				listFn: func(ctx context.Context, req ListRequest) (*ListResult, error) {
					return wantResult, nil
				},
			},
			req: ListRequest{
				FolderID:   "folder-1",
				Query:      "cluster",
				PageToken:  "page-1",
				PageSize:   25,
				Parameters: map[string]string{"bucket": "logs"},
			},
			want: wantResult,
		},
		// Propagates provider sentinel errors such as ErrOutOfScope unchanged.
		{
			name: "propagates provider error",
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanList: true}},
				listFn: func(ctx context.Context, req ListRequest) (*ListResult, error) {
					return nil, ErrOutOfScope
				},
			},
			req:       ListRequest{FolderID: "outside"},
			wantErrIs: ErrOutOfScope,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var prov Provider
			if tc.provider != nil {
				prov = tc.provider
			}
			manager, _, _ := newTestManager(t, prov, false)

			got, err := manager.ListEntries(context.Background(), tc.req)

			if tc.wantErrIs != nil {
				if !errors.Is(err, tc.wantErrIs) {
					t.Fatalf("ListEntries() error = %v, want %v", err, tc.wantErrIs)
				}
				return
			}
			if err != nil {
				t.Fatalf("ListEntries() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ListEntries() mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.req, tc.provider.lastListReq); diff != "" {
				t.Errorf("forwarded ListRequest mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestManager_Import_Success verifies download, progress forwarding, registration, and optional post-import indexing.
func TestManager_Import_Success(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Remote-Cluster", "remote-cluster.khi")
	sourceEntry := Entry{
		ID:        "entry-1",
		Name:      "remote-cluster.khi",
		Kind:      EntryKindInspectionFile,
		SizeBytes: int64(len(validArchive)),
	}

	testCases := []struct {
		name             string
		provider         *stubProvider
		withIndexManager bool
		req              ImportRequest
		wantEntry        Entry
		wantProgressLen  int
	}{
		// Downloads by EntryID, forwards progress, registers the inspection, and starts async indexing.
		{
			name:             "valid import by entry_id with async indexing",
			withIndexManager: true,
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
				downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
					if err := onProgress(TransferProgress{ProgressPercentage: 50, BytesTransferred: 10, TotalBytes: int64(len(validArchive)), Message: "Downloading"}); err != nil {
						return nil, err
					}
					if _, err := dest.Write(validArchive); err != nil {
						return nil, err
					}
					return &sourceEntry, nil
				},
			},
			req:             ImportRequest{EntryID: " entry-1 ", Parameters: map[string]string{"bucket": "prod"}},
			wantEntry:       sourceEntry,
			wantProgressLen: 1,
		},
		// Downloads by URI when SupportsURILookup is enabled and handles nil SourceEntry cleanly.
		{
			name: "valid import by uri without indexManager",
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanImport: true, SupportsURILookup: true}},
				downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
					_, err := dest.Write(validArchive)
					return nil, err
				},
			},
			req: ImportRequest{URI: "https://storage.example/entry-1"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			manager, server, indexMgr := newTestManager(t, tc.provider, tc.withIndexManager)
			var progressUpdates []TransferProgress
			onProgress := func(p TransferProgress) error {
				progressUpdates = append(progressUpdates, p)
				return nil
			}

			got, err := manager.Import(context.Background(), tc.req, onProgress)

			if err != nil {
				t.Fatalf("Import() unexpected error: %v", err)
			}
			if indexMgr != nil {
				indexMgr.Wait()
				state, _, _, _ := indexMgr.IndexStatus(got.InspectionID)
				if state != workbench.IndexStateReady {
					t.Errorf("index state = %v, want IndexStateReady", state)
				}
			}
			want := &ImportResult{
				InspectionID:   "inspection-imported-1",
				InspectionName: "Remote-Cluster",
				FileSizeBytes:  int64(len(validArchive)),
				SourceEntry:    tc.wantEntry,
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("Import() mismatch (-want +got):\n%s", diff)
			}
			if len(progressUpdates) != tc.wantProgressLen {
				t.Errorf("progress updates count = %d, want %d", len(progressUpdates), tc.wantProgressLen)
			}
			if server.GetInspection(got.InspectionID) == nil {
				t.Errorf("expected inspection %q to be registered on server", got.InspectionID)
			}
			assertNoTempFilesRemain(t, manager.dataDir)
		})
	}
}

// TestManager_Import_Errors verifies import validation errors, provider failures, corrupt archive handling, and temp file cleanup.
func TestManager_Import_Errors(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Remote-Cluster", "remote-cluster.khi")
	sourceEntry := Entry{
		ID:        "entry-1",
		Name:      "remote-cluster.khi",
		Kind:      EntryKindInspectionFile,
		SizeBytes: int64(len(validArchive)),
	}

	testCases := []struct {
		name      string
		provider  *stubProvider
		req       ImportRequest
		wantErrIs error
	}{
		// Returns ErrDisabled when no provider is configured.
		{
			name:      "disabled provider",
			req:       ImportRequest{EntryID: "entry-1"},
			wantErrIs: ErrDisabled,
		},
		// Returns ErrPermissionDenied when provider disables CanImport.
		{
			name:      "CanImport false",
			provider:  &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanImport: false}}},
			req:       ImportRequest{EntryID: "entry-1"},
			wantErrIs: ErrPermissionDenied,
		},
		// Rejects requests specifying neither EntryID nor URI.
		{
			name:      "missing entry_id and uri",
			provider:  &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanImport: true}}},
			req:       ImportRequest{EntryID: "   ", URI: ""},
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects requests specifying both EntryID and URI simultaneously.
		{
			name:      "both entry_id and uri set",
			provider:  &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanImport: true, SupportsURILookup: true}}},
			req:       ImportRequest{EntryID: "entry-1", URI: "https://storage.example/entry-1"},
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects URI lookup when provider disables SupportsURILookup.
		{
			name:      "uri lookup unsupported",
			provider:  &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanImport: true, SupportsURILookup: false}}},
			req:       ImportRequest{URI: "https://storage.example/entry-1"},
			wantErrIs: ErrInvalidArgument,
		},
		// Propagates provider download errors and cleans up temporary download files.
		{
			name: "provider download failure cleans up temp file",
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
				downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
					_, _ = dest.Write([]byte("partial"))
					return nil, ErrNotFound
				},
			},
			req:       ImportRequest{EntryID: "missing"},
			wantErrIs: ErrNotFound,
		},
		// Wraps invalid archive payloads with ErrInvalidKHIFile and removes the temporary file.
		{
			name: "corrupt KHI payload returns ErrInvalidKHIFile",
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
				downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
					_, err := dest.Write([]byte("corrupt-data"))
					return &sourceEntry, err
				},
			},
			req:       ImportRequest{EntryID: "entry-corrupt"},
			wantErrIs: ErrInvalidKHIFile,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var prov Provider
			if tc.provider != nil {
				prov = tc.provider
			}
			manager, _, _ := newTestManager(t, prov, false)

			_, err := manager.Import(context.Background(), tc.req, func(TransferProgress) error { return nil })

			if !errors.Is(err, tc.wantErrIs) {
				t.Fatalf("Import() error = %v, want %v", err, tc.wantErrIs)
			}
			assertNoTempFilesRemain(t, manager.dataDir)
		})
	}
}

// TestManager_Import_CanceledContextSkipsRegistration verifies a canceled caller context prevents registering a downloaded archive and removes the temp file.
func TestManager_Import_CanceledContextSkipsRegistration(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Remote-Cluster", "remote-cluster.khi")
	provider := &stubProvider{
		info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
		downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
			_, err := dest.Write(validArchive)
			return &Entry{ID: req.EntryID, Name: "canceled.khi", Kind: EntryKindInspectionFile}, err
		},
	}
	manager, server, _ := newTestManager(t, provider, false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := manager.Import(ctx, ImportRequest{EntryID: "entry-canceled"}, func(TransferProgress) error { return nil })

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Import() error = %v, want context.Canceled", err)
	}
	if len(server.GetAllRunners()) != 0 {
		t.Errorf("registered runners = %d, want 0 after cancellation", len(server.GetAllRunners()))
	}
	assertNoTempFilesRemain(t, manager.dataDir)
}

// TestManager_Save_Success verifies archive streaming via FileSystemStore and GetReader fallback, filename derivation, and conflict policies.
func TestManager_Save_Success(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Prod Cluster", "prod-cluster.khi")

	testCases := []struct {
		name            string
		provider        *stubProvider
		setupInspection func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string
		req             func(inspectionID string) SaveRequest
		want            *SaveResult
		wantUploadReq   UploadRequest
	}{
		// Falls back to GetReader when GetRangeReader fails and uploads the complete archive bytes.
		{
			name: "falls back to GetReader and overwrites remote entry",
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanSave: true, SupportsOverwrite: true}},
				uploadFn: func(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error) {
					if err := onProgress(TransferProgress{ProgressPercentage: 100, BytesTransferred: req.TotalSizeBytes, TotalBytes: req.TotalSizeBytes, Message: "Uploaded"}); err != nil {
						return nil, err
					}
					return &UploadResult{
						Entry: Entry{
							ID:        "remote-overwritten",
							Name:      req.FileName,
							Kind:      EntryKindInspectionFile,
							SizeBytes: req.TotalSizeBytes,
						},
						Overwritten: true,
					}, nil
				},
			},
			setupInspection: func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string {
				store := &fallbackReaderStore{
					data:     validArchive,
					rangeErr: errors.New("range not supported"),
				}
				md := typedmap.NewTypedMap()
				typedmap.Set(md, inspectionmetadata.HeaderMetadataKey, &inspectionmetadata.HeaderMetadata{
					InspectionName: "Prod Cluster",
				})
				server.RegisterImportedInspection("fallback-insp", store, md.AsReadonly())
				return "fallback-insp"
			},
			req: func(id string) SaveRequest {
				return SaveRequest{
					InspectionID:   id,
					FolderID:       "folder-prod",
					FileName:       "custom-export",
					ConflictPolicy: ConflictPolicyOverwrite,
					Parameters:     map[string]string{"bucket": "archive"},
				}
			},
			want: &SaveResult{
				SavedEntry: Entry{
					ID:        "remote-overwritten",
					Name:      "custom-export.khi",
					Kind:      EntryKindInspectionFile,
					SizeBytes: int64(len(validArchive)),
				},
				Overwritten: true,
			},
			wantUploadReq: UploadRequest{
				FolderID:       "folder-prod",
				FileName:       "custom-export.khi",
				TotalSizeBytes: int64(len(validArchive)),
				ConflictPolicy: ConflictPolicyOverwrite,
				Parameters:     map[string]string{"bucket": "archive"},
			},
		},
		// Derives a safe .khi filename from HeaderMetadata.SuggestedFileName when it differs from InspectionName.
		{
			name: "derives filename from SuggestedFileName via FileSystemStore",
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanSave: true}},
			},
			setupInspection: func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string {
				id := registerTestFileInspection(t, server, destDir, "fs-suggested", "IgnoredInspectionName", validArchive)
				md, err := server.GetInspection(id).GetCurrentMetadata()
				if err != nil {
					t.Fatalf("GetCurrentMetadata() failed: %v", err)
				}
				header, _ := typedmap.Get(md, inspectionmetadata.HeaderMetadataKey)
				header.SuggestedFileName = "Suggested/Export:2026.khi"
				return id
			},
			req: func(id string) SaveRequest {
				return SaveRequest{
					InspectionID:   id,
					FolderID:       "folder-a",
					ConflictPolicy: ConflictPolicyRename,
				}
			},
			want: &SaveResult{
				SavedEntry: Entry{
					ID:        "saved-1",
					Name:      "Suggested_Export_2026.khi",
					Kind:      EntryKindInspectionFile,
					SizeBytes: int64(len(validArchive)),
				},
			},
			wantUploadReq: UploadRequest{
				FolderID:       "folder-a",
				FileName:       "Suggested_Export_2026.khi",
				TotalSizeBytes: int64(len(validArchive)),
				ConflictPolicy: ConflictPolicyRename,
			},
		},
		// Falls back to HeaderMetadata.InspectionName when SuggestedFileName is empty.
		{
			name: "derives filename from InspectionName when SuggestedFileName is empty",
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanSave: true}},
			},
			setupInspection: func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string {
				id := registerTestFileInspection(t, server, destDir, "fs-insp", "Prod/Cluster:1", validArchive)
				md, err := server.GetInspection(id).GetCurrentMetadata()
				if err != nil {
					t.Fatalf("GetCurrentMetadata() failed: %v", err)
				}
				header, _ := typedmap.Get(md, inspectionmetadata.HeaderMetadataKey)
				header.SuggestedFileName = ""
				return id
			},
			req: func(id string) SaveRequest {
				return SaveRequest{
					InspectionID:   id,
					FolderID:       "folder-a",
					ConflictPolicy: ConflictPolicyRename,
				}
			},
			want: &SaveResult{
				SavedEntry: Entry{
					ID:        "saved-1",
					Name:      "Prod_Cluster_1.khi",
					Kind:      EntryKindInspectionFile,
					SizeBytes: int64(len(validArchive)),
				},
			},
			wantUploadReq: UploadRequest{
				FolderID:       "folder-a",
				FileName:       "Prod_Cluster_1.khi",
				TotalSizeBytes: int64(len(validArchive)),
				ConflictPolicy: ConflictPolicyRename,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			manager, server, _ := newTestManager(t, tc.provider, false)
			inspID := tc.setupInspection(t, server, manager.dataDir)

			got, err := manager.Save(context.Background(), tc.req(inspID), func(TransferProgress) error { return nil })

			if err != nil {
				t.Fatalf("Save() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Save() result mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantUploadReq, tc.provider.lastUpload); diff != "" {
				t.Errorf("UploadRequest mismatch (-want +got):\n%s", diff)
			}
			if !bytes.Equal(tc.provider.uploadedData, validArchive) {
				t.Errorf("uploaded bytes len = %d, want %d matching archive", len(tc.provider.uploadedData), len(validArchive))
			}
		})
	}
}

// TestManager_Save_Errors verifies save precondition failures, store read failures, and provider error propagation.
func TestManager_Save_Errors(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Prod Cluster", "prod-cluster.khi")

	testCases := []struct {
		name            string
		provider        *stubProvider
		setupInspection func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string
		req             func(inspectionID string) SaveRequest
		wantErrIs       error
	}{
		// Returns ErrDisabled when no remote storage provider is configured.
		{
			name: "disabled provider",
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: "insp-1"}
			},
			wantErrIs: ErrDisabled,
		},
		// Returns ErrReadOnly when provider disables CanSave.
		{
			name:     "read-only provider returns ErrReadOnly",
			provider: &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanSave: false}}},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: "insp-1"}
			},
			wantErrIs: ErrReadOnly,
		},
		// Rejects ConflictPolicyOverwrite when provider disables SupportsOverwrite.
		{
			name:     "overwrite unsupported returns ErrInvalidArgument",
			provider: &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanSave: true, SupportsOverwrite: false}}},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: "insp-1", ConflictPolicy: ConflictPolicyOverwrite}
			},
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects unknown ConflictPolicy enum values.
		{
			name:     "unsupported conflict policy returns ErrInvalidArgument",
			provider: &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanSave: true}}},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: "insp-1", ConflictPolicy: ConflictPolicy(99)}
			},
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects empty InspectionID with ErrInvalidArgument.
		{
			name:     "empty inspection_id returns ErrInvalidArgument",
			provider: &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanSave: true}}},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: "   "}
			},
			wantErrIs: ErrInvalidArgument,
		},
		// Returns ErrNotFound when the requested inspection does not exist on the server.
		{
			name:     "unknown inspection_id returns ErrNotFound",
			provider: &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanSave: true}}},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: "missing-insp"}
			},
			wantErrIs: ErrNotFound,
		},
		// Rejects inspections that have not been started yet.
		{
			name:     "unstarted inspection returns ErrInvalidArgument",
			provider: &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanSave: true}}},
			setupInspection: func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string {
				if err := server.AddInspectionType(coreinspection.InspectionType{Id: "test-type", Name: "Test"}); err != nil {
					t.Fatalf("AddInspectionType() failed: %v", err)
				}
				id, err := server.CreateInspection("test-type")
				if err != nil {
					t.Fatalf("CreateInspection() failed: %v", err)
				}
				return id
			},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: id}
			},
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects inspections whose progress phase is not DONE.
		{
			name:     "running phase inspection returns ErrInvalidArgument",
			provider: &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanSave: true}}},
			setupInspection: func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string {
				store := &fallbackReaderStore{data: validArchive}
				md := typedmap.NewTypedMap()
				progress := inspectionmetadata.NewProgress()
				typedmap.Set(md, inspectionmetadata.ProgressMetadataKey, progress)
				server.RegisterImportedInspection("running-insp", store, md.AsReadonly())
				return "running-insp"
			},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: id}
			},
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects completed inspections that have no backing ResultStore.
		{
			name:     "nil ResultStore returns ErrInvalidArgument",
			provider: &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanSave: true}}},
			setupInspection: func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string {
				md := typedmap.NewTypedMap()
				server.RegisterImportedInspection("nil-store", nil, md.AsReadonly())
				return "nil-store"
			},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: id}
			},
			wantErrIs: ErrInvalidArgument,
		},
		// Fails when the ResultStore cannot determine archive size.
		{
			name:     "size lookup error fails save",
			provider: &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanSave: true}}},
			setupInspection: func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string {
				store := &fallbackReaderStore{sizeErr: errors.New("stat failed")}
				server.RegisterImportedInspection("size-err", store, typedmap.NewTypedMap().AsReadonly())
				return "size-err"
			},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: id}
			},
		},
		// Fails when both GetRangeReader and GetReader fail.
		{
			name:     "both range reader and fallback reader fail",
			provider: &stubProvider{info: ProviderInfo{Capabilities: Capabilities{CanSave: true}}},
			setupInspection: func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string {
				store := &fallbackReaderStore{
					data:      validArchive,
					rangeErr:  errors.New("range unsupported"),
					readerErr: errors.New("open failed"),
				}
				server.RegisterImportedInspection("reader-err", store, typedmap.NewTypedMap().AsReadonly())
				return "reader-err"
			},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: id}
			},
		},
		// Propagates ErrAlreadyExists returned by provider during upload.
		{
			name: "propagates provider ErrAlreadyExists",
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanSave: true}},
				uploadFn: func(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error) {
					return nil, ErrAlreadyExists
				},
			},
			setupInspection: func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string {
				return registerTestFileInspection(t, server, destDir, "dup-insp", "DupCluster", validArchive)
			},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: id, ConflictPolicy: ConflictPolicyFail}
			},
			wantErrIs: ErrAlreadyExists,
		},
		// Fails cleanly when provider returns a nil UploadResult without error.
		{
			name: "provider returning nil UploadResult returns error",
			provider: &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanSave: true}},
				uploadFn: func(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error) {
					return nil, nil
				},
			},
			setupInspection: func(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string) string {
				return registerTestFileInspection(t, server, destDir, "nil-res-insp", "NilResult", validArchive)
			},
			req: func(id string) SaveRequest {
				return SaveRequest{InspectionID: id}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var prov Provider
			if tc.provider != nil {
				prov = tc.provider
			}
			manager, server, _ := newTestManager(t, prov, false)
			var inspID string
			if tc.setupInspection != nil {
				inspID = tc.setupInspection(t, server, manager.dataDir)
			}

			_, err := manager.Save(context.Background(), tc.req(inspID), func(TransferProgress) error { return nil })

			if err == nil {
				t.Fatalf("Save() expected error, got nil")
			}
			if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
				t.Errorf("Save() error = %v, want %v", err, tc.wantErrIs)
			}
		})
	}
}

// TestResolveSaveFileName verifies explicit filename validation and metadata-derived filename sanitization.
func TestResolveSaveFileName(t *testing.T) {
	testCases := []struct {
		name         string
		requested    string
		suggested    string
		inspection   string
		inspectionID string
		want         string
		wantErrIs    error
	}{
		// Uses SuggestedFileName first when requested filename is empty while preserving printable spaces.
		{
			name:         "derives from suggested filename",
			suggested:    "cluster suggested.khi",
			inspection:   "Cluster Inspection",
			inspectionID: "insp-1",
			want:         "cluster suggested.khi",
		},
		// Falls back to InspectionName when SuggestedFileName is blank.
		{
			name:         "falls back to sanitized inspection name",
			suggested:    "   ",
			inspection:   `prod/us:east*1..2<test>"a"|b?c\d` + "\x01",
			inspectionID: "insp-1",
			want:         "prod_us_east_1_2_test__a__b_c_d_.khi",
		},
		// Falls back to inspectionID when header names sanitize to empty.
		{
			name:         "falls back to inspection ID",
			suggested:    "...",
			inspection:   "",
			inspectionID: "insp-42",
			want:         "insp-42.khi",
		},
		// Uses default fallback stem when all metadata candidates are empty or dots.
		{
			name:         "uses default fallback stem when all candidates are empty",
			suggested:    "",
			inspection:   "   ",
			inspectionID: "...",
			want:         "inspection.khi",
		},
		// Appends .khi when explicit filename omits the extension.
		{
			name:      "explicit filename without extension appends .khi",
			requested: "  outage-report  ",
			want:      "outage-report.khi",
		},
		// Normalizes uppercase .KHI suffix on explicit filename.
		{
			name:      "explicit filename normalizes uppercase .KHI",
			requested: "outage-report.KHI",
			want:      "outage-report.khi",
		},
		// Preserves printable ASCII spaces (0x20) in explicit filenames.
		{
			name:      "explicit filename permits printable space character",
			requested: "my cluster report.khi",
			want:      "my cluster report.khi",
		},
		// Rejects blank whitespace-only explicit filename.
		{
			name:      "blank explicit filename rejected",
			requested: "   ",
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects explicit filename containing forward slash path separator.
		{
			name:      "forward slash rejected",
			requested: "dir/report.khi",
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects explicit filename containing backslash path separator.
		{
			name:      "backslash rejected",
			requested: `dir\report.khi`,
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects explicit filename containing parent directory traversal without path separators.
		{
			name:      "parent traversal without slash rejected",
			requested: "a..b.khi",
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects explicit filename containing ASCII control characters.
		{
			name: "control character rejected",
			requested: `report
.khi`,
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects explicit filename containing DEL character.
		{
			name:      "DEL control character rejected",
			requested: "report\x7f.khi",
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects explicit filename with empty stem before .khi.
		{
			name:      "empty stem .khi rejected",
			requested: ".khi",
			wantErrIs: ErrInvalidArgument,
		},
		// Rejects explicit filename that is a single dot.
		{
			name:      "single dot stem rejected",
			requested: ".",
			wantErrIs: ErrInvalidArgument,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveSaveFileName(tc.requested, tc.suggested, tc.inspection, tc.inspectionID)

			if tc.wantErrIs != nil {
				if !errors.Is(err, tc.wantErrIs) {
					t.Fatalf("resolveSaveFileName() error = %v, want %v", err, tc.wantErrIs)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveSaveFileName() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("resolveSaveFileName() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestManager_AsyncTransfers_ConcurrentImportAndSave verifies import and save transfers execute concurrently and complete via WaitTransfer.
func TestManager_AsyncTransfers_ConcurrentImportAndSave(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Async-Cluster", "async-cluster.khi")
	importStarted := make(chan struct{})
	releaseImport := make(chan struct{})
	saveStarted := make(chan struct{})
	releaseSave := make(chan struct{})
	provider := &stubProvider{
		info: ProviderInfo{Capabilities: Capabilities{CanImport: true, CanSave: true}},
		downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
			if err := onProgress(TransferProgress{ProgressPercentage: 25, BytesTransferred: 10, TotalBytes: 40, Message: "Downloading"}); err != nil {
				return nil, err
			}
			close(importStarted)
			<-releaseImport
			_, err := dest.Write(validArchive)
			return &Entry{ID: req.EntryID, Name: "async.khi", Kind: EntryKindInspectionFile}, err
		},
		uploadFn: func(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error) {
			if err := onProgress(TransferProgress{ProgressPercentage: 40, BytesTransferred: 16, TotalBytes: 40, Message: "Uploading"}); err != nil {
				return nil, err
			}
			close(saveStarted)
			<-releaseSave
			return &UploadResult{
				Entry: Entry{ID: "saved-async", Name: req.FileName, Kind: EntryKindInspectionFile},
			}, nil
		},
	}
	manager, server, _ := newTestManager(t, provider, false)
	inspID := registerTestFileInspection(t, server, manager.dataDir, "local-async", "LocalAsync", validArchive)

	importStart, err1 := manager.StartImportTransfer(context.Background(), ImportRequest{EntryID: "imp-1"}, 0)
	saveStart, err2 := manager.StartSaveTransfer(context.Background(), SaveRequest{InspectionID: inspID}, 0)
	if err := errors.Join(err1, err2); err != nil {
		t.Fatalf("Start*Transfer() failed: %v", err)
	}
	<-importStarted
	<-saveStarted
	importSnap, snapErr1 := manager.WaitTransfer(context.Background(), importStart.TransferID, 0)
	saveSnap, snapErr2 := manager.WaitTransfer(context.Background(), saveStart.TransferID, 0)
	close(releaseImport)
	close(releaseSave)
	importDone, doneErr1 := manager.WaitTransfer(context.Background(), importStart.TransferID, 5*time.Second)
	saveDone, doneErr2 := manager.WaitTransfer(context.Background(), saveStart.TransferID, 5*time.Second)

	if err := errors.Join(snapErr1, snapErr2, doneErr1, doneErr2); err != nil {
		t.Fatalf("WaitTransfer() failed: %v", err)
	}
	wantImportSnap := &TransferStatus{
		TransferID:  importStart.TransferID,
		Kind:        TransferKindImport,
		IsDone:      false,
		HasProgress: true,
		Progress:    TransferProgress{ProgressPercentage: 25, BytesTransferred: 10, TotalBytes: 40, Message: "Downloading"},
	}
	if diff := cmp.Diff(wantImportSnap, importSnap); diff != "" {
		t.Errorf("importSnap mismatch (-want +got):\n%s", diff)
	}
	wantSaveSnap := &TransferStatus{
		TransferID:  saveStart.TransferID,
		Kind:        TransferKindSave,
		IsDone:      false,
		HasProgress: true,
		Progress:    TransferProgress{ProgressPercentage: 40, BytesTransferred: 16, TotalBytes: 40, Message: "Uploading"},
	}
	if diff := cmp.Diff(wantSaveSnap, saveSnap); diff != "" {
		t.Errorf("saveSnap mismatch (-want +got):\n%s", diff)
	}
	wantImportDone := &TransferStatus{
		TransferID:  importStart.TransferID,
		Kind:        TransferKindImport,
		IsDone:      true,
		HasProgress: true,
		Progress:    wantImportSnap.Progress,
		ImportResult: &ImportResult{
			InspectionID:   "inspection-imported-1",
			InspectionName: "Async-Cluster",
			FileSizeBytes:  int64(len(validArchive)),
			SourceEntry:    Entry{ID: "imp-1", Name: "async.khi", Kind: EntryKindInspectionFile},
		},
	}
	if diff := cmp.Diff(wantImportDone, importDone); diff != "" {
		t.Errorf("importDone mismatch (-want +got):\n%s", diff)
	}
	wantSaveDone := &TransferStatus{
		TransferID:  saveStart.TransferID,
		Kind:        TransferKindSave,
		IsDone:      true,
		HasProgress: true,
		Progress:    wantSaveSnap.Progress,
		SaveResult: &SaveResult{
			SavedEntry: Entry{ID: "saved-async", Name: "LocalAsync.khi", Kind: EntryKindInspectionFile},
		},
	}
	if diff := cmp.Diff(wantSaveDone, saveDone); diff != "" {
		t.Errorf("saveDone mismatch (-want +got):\n%s", diff)
	}
}

// TestManager_AsyncTransfers_Cancel verifies CancelTransfer, CancelImport, and CancelSave for running and unknown transfers.
func TestManager_AsyncTransfers_Cancel(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Async-Cluster", "async-cluster.khi")
	provider := &stubProvider{
		info: ProviderInfo{Capabilities: Capabilities{CanImport: true, CanSave: true}},
		downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		uploadFn: func(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	manager, server, _ := newTestManager(t, provider, false)
	inspID := registerTestFileInspection(t, server, manager.dataDir, "cancel-insp", "CancelInsp", validArchive)

	impStatus, err := manager.StartImportTransfer(context.Background(), ImportRequest{EntryID: "cancel-imp"}, 0)
	if err != nil {
		t.Fatalf("StartImportTransfer() failed: %v", err)
	}
	saveStatus, err := manager.StartSaveTransfer(context.Background(), SaveRequest{InspectionID: inspID}, 0)
	if err != nil {
		t.Fatalf("StartSaveTransfer() failed: %v", err)
	}

	canceledImport, err := manager.CancelTransfer(context.Background(), impStatus.TransferID)
	if err != nil {
		t.Fatalf("CancelTransfer(import) failed: %v", err)
	}
	canceledSave, err := manager.CancelTransfer(context.Background(), saveStatus.TransferID)
	if err != nil {
		t.Fatalf("CancelTransfer(save) failed: %v", err)
	}

	wantImport := &TransferStatus{TransferID: impStatus.TransferID, Kind: TransferKindImport, IsDone: true, Err: context.Canceled}
	if diff := cmp.Diff(wantImport, canceledImport, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("CancelTransfer(import) mismatch (-want +got):\n%s", diff)
	}
	wantSave := &TransferStatus{TransferID: saveStatus.TransferID, Kind: TransferKindSave, IsDone: true, Err: context.Canceled}
	if diff := cmp.Diff(wantSave, canceledSave, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("CancelTransfer(save) mismatch (-want +got):\n%s", diff)
	}
	if !manager.CancelImport(impStatus.TransferID) {
		t.Errorf("CancelImport(existing) = false, want true")
	}
	if !manager.CancelSave(saveStatus.TransferID) {
		t.Errorf("CancelSave(existing) = false, want true")
	}
	if manager.CancelImport("unknown-id") {
		t.Errorf("CancelImport(unknown) = true, want false")
	}
	if manager.CancelSave("unknown-id") {
		t.Errorf("CancelSave(unknown) = true, want false")
	}
}

// TestManager_AsyncTransfers_Errors verifies ErrNotFound, request validation errors, and caller ctx cancellation on WaitTransfer and CancelTransfer.
func TestManager_AsyncTransfers_Errors(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Async-Cluster", "async-cluster.khi")
	unblockImport := make(chan struct{})
	unblockSave := make(chan struct{})
	t.Cleanup(func() {
		close(unblockImport)
		close(unblockSave)
	})
	provider := &stubProvider{
		info: ProviderInfo{Capabilities: Capabilities{CanImport: true, CanSave: true}},
		downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
			<-unblockImport
			return nil, context.Canceled
		},
		uploadFn: func(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error) {
			<-unblockSave
			return nil, context.Canceled
		},
	}
	manager, server, _ := newTestManager(t, provider, false)
	inspID := registerTestFileInspection(t, server, manager.dataDir, "err-insp", "ErrInsp", validArchive)

	_, waitMissingErr := manager.WaitTransfer(context.Background(), "no-such-transfer", time.Second)
	_, cancelMissingErr := manager.CancelTransfer(context.Background(), "no-such-transfer")
	_, badImportErr := manager.StartImportTransfer(context.Background(), ImportRequest{}, 0)
	_, badSaveErr := manager.StartSaveTransfer(context.Background(), SaveRequest{}, 0)

	impStart, err := manager.StartImportTransfer(context.Background(), ImportRequest{EntryID: "slow-imp"}, 0)
	if err != nil {
		t.Fatalf("StartImportTransfer() failed: %v", err)
	}
	saveStart, err := manager.StartSaveTransfer(context.Background(), SaveRequest{InspectionID: inspID}, 0)
	if err != nil {
		t.Fatalf("StartSaveTransfer() failed: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, waitImportCtxErr := manager.WaitTransfer(canceledCtx, impStart.TransferID, time.Second)
	_, waitSaveCtxErr := manager.WaitTransfer(canceledCtx, saveStart.TransferID, time.Second)
	_, cancelImportCtxErr := manager.CancelTransfer(canceledCtx, impStart.TransferID)
	_, cancelSaveCtxErr := manager.CancelTransfer(canceledCtx, saveStart.TransferID)

	if !errors.Is(waitMissingErr, ErrNotFound) {
		t.Errorf("WaitTransfer(missing) error = %v, want ErrNotFound", waitMissingErr)
	}
	if !errors.Is(cancelMissingErr, ErrNotFound) {
		t.Errorf("CancelTransfer(missing) error = %v, want ErrNotFound", cancelMissingErr)
	}
	if !errors.Is(badImportErr, ErrInvalidArgument) {
		t.Errorf("StartImportTransfer(invalid) error = %v, want ErrInvalidArgument", badImportErr)
	}
	if !errors.Is(badSaveErr, ErrInvalidArgument) {
		t.Errorf("StartSaveTransfer(invalid) error = %v, want ErrInvalidArgument", badSaveErr)
	}
	if !errors.Is(waitImportCtxErr, context.Canceled) {
		t.Errorf("WaitTransfer(import, canceled ctx) error = %v, want context.Canceled", waitImportCtxErr)
	}
	if !errors.Is(waitSaveCtxErr, context.Canceled) {
		t.Errorf("WaitTransfer(save, canceled ctx) error = %v, want context.Canceled", waitSaveCtxErr)
	}
	if !errors.Is(cancelImportCtxErr, context.Canceled) {
		t.Errorf("CancelTransfer(import, canceled ctx) error = %v, want context.Canceled", cancelImportCtxErr)
	}
	if !errors.Is(cancelSaveCtxErr, context.Canceled) {
		t.Errorf("CancelTransfer(save, canceled ctx) error = %v, want context.Canceled", cancelSaveCtxErr)
	}
}

func newTestManager(t *testing.T, provider Provider, withIndexManager bool) (*Manager, *coreinspection.InspectionTaskServer, *workbench.InspectionIndexManager) {
	t.Helper()
	destDir := t.TempDir()
	server, err := coreinspection.NewServer(&inspectioncore.IOConfig{
		TemporaryFolder: t.TempDir(),
		DataDestination: destDir,
	})
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	var indexMgr *workbench.InspectionIndexManager
	if withIndexManager {
		indexMgr = workbench.NewInspectionIndexManager(server, destDir)
		t.Cleanup(indexMgr.Wait)
	}
	manager := NewManager(provider, server, indexMgr)
	t.Cleanup(manager.Close)
	return manager, server, indexMgr
}

func createTestKHIBytes(t *testing.T, inspectionName string, suggestedFilename string) []byte {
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
						SuggestedFilename: proto.String(suggestedFilename),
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

func registerTestFileInspection(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string, id string, name string, data []byte) string {
	t.Helper()
	filePath := filepath.Join(destDir, id+".khi")
	if err := os.WriteFile(filePath, data, 0600); err != nil {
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
	return id
}

func assertNoTempFilesRemain(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("os.ReadDir() failed: %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".khi.tmp") {
			t.Errorf("unexpected leftover temp file %q in %q", entry.Name(), dir)
		}
	}
}
