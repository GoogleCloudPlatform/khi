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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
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

// TestBuildImportSourceKey verifies deterministic source key normalization and delimiter collision freedom.
func TestBuildImportSourceKey(t *testing.T) {
	testCases := []struct {
		name      string
		reqA      DownloadRequest
		reqB      DownloadRequest
		wantEqual bool
	}{
		// Normalizes nil and empty parameter maps to identical source keys.
		{
			name:      "nil and empty parameters match",
			reqA:      DownloadRequest{EntryID: "entry-1", Parameters: nil},
			reqB:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{}},
			wantEqual: true,
		},
		// Sorts parameter keys so map order does not affect the source key.
		{
			name:      "reordered parameters match",
			reqA:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"b": "2", "a": "1", "c": "3"}},
			reqB:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"c": "3", "a": "1", "b": "2"}},
			wantEqual: true,
		},
		// Keeps EntryID and URI keys disjoint even when their target strings match.
		{
			name:      "entry ID and URI with same value differ",
			reqA:      DownloadRequest{EntryID: "same-target"},
			reqB:      DownloadRequest{URI: "same-target"},
			wantEqual: false,
		},
		// Distinguishes requests with different parameter values.
		{
			name:      "different parameter values differ",
			reqA:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"bucket": "prod"}},
			reqB:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"bucket": "staging"}},
			wantEqual: false,
		},
		// Distinguishes requests with different parameter keys.
		{
			name:      "different parameter keys differ",
			reqA:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"k1": "v"}},
			reqB:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"k2": "v"}},
			wantEqual: false,
		},
		// Preserves exact whitespace in parameter values without trimming.
		{
			name:      "parameter value whitespace is preserved",
			reqA:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"bucket": "prod"}},
			reqB:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"bucket": " prod "}},
			wantEqual: false,
		},
		// Preserves exact whitespace in parameter keys without trimming.
		{
			name:      "parameter key whitespace is preserved",
			reqA:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"bucket": "prod"}},
			reqB:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{" bucket ": "prod"}},
			wantEqual: false,
		},
		// Prevents collisions when colon characters shift across key and value boundaries.
		{
			name:      "colon framing prevents key-value collision",
			reqA:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"a:b": "c"}},
			reqB:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"a": "b:c"}},
			wantEqual: false,
		},
		// Prevents collisions when semicolons appear inside keys and values.
		{
			name:      "semicolon framing prevents pair boundary collision",
			reqA:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"a": "b;c", "d": "e"}},
			reqB:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"a": "b", "c;d": "e"}},
			wantEqual: false,
		},
		// Prevents collisions when equals signs appear inside keys and values.
		{
			name:      "equals framing prevents collision",
			reqA:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"a=b": "c"}},
			reqB:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"a": "b=c"}},
			wantEqual: false,
		},
		// Prevents collisions between target delimiter bytes and encoded parameter counts.
		{
			name:      "target framing prevents target-parameter collision",
			reqA:      DownloadRequest{EntryID: "a;0;"},
			reqB:      DownloadRequest{EntryID: "a", Parameters: map[string]string{"0": ""}},
			wantEqual: false,
		},
		// Prevents collisions when NUL bytes appear in keys and values.
		{
			name:      "NUL framing prevents collision",
			reqA:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"a\x00b": "c"}},
			reqB:      DownloadRequest{EntryID: "entry-1", Parameters: map[string]string{"a": "b\x00c"}},
			wantEqual: false,
		},
		// Prevents collisions when newline characters appear in keys and values.
		{
			name: "newline framing prevents collision",
			reqA: DownloadRequest{
				EntryID: "entry-1",
				Parameters: map[string]string{
					`a
b`: "c",
				},
			},
			reqB: DownloadRequest{
				EntryID: "entry-1",
				Parameters: map[string]string{
					"a": `b
c`,
				},
			},
			wantEqual: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			keyA := buildImportSourceKey(tc.reqA, buildNormalizedParametersKey(tc.reqA.Parameters))
			keyB := buildImportSourceKey(tc.reqB, buildNormalizedParametersKey(tc.reqB.Parameters))

			if gotEqual := keyA == keyB; gotEqual != tc.wantEqual {
				t.Errorf("key equality = %v, want %v (keyA=%q, keyB=%q)", gotEqual, tc.wantEqual, keyA, keyB)
			}
		})
	}
}

// TestManager_Import_ReusesCompletedImport verifies repeated normalized imports reuse the registered inspection,
// emit completed progress, return defensive copies, preserve ready search indexes, and respect canceled contexts.
func TestManager_Import_ReusesCompletedImport(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Remote-Cluster", "remote-cluster.khi")
	sourceEntry := Entry{
		ID:        "entry-1",
		Name:      "remote-cluster.khi",
		Kind:      EntryKindInspectionFile,
		SizeBytes: int64(len(validArchive)),
	}
	wantResult := &ImportResult{
		InspectionID:   "inspection-imported-1",
		InspectionName: "Remote-Cluster",
		FileSizeBytes:  int64(len(validArchive)),
		SourceEntry:    sourceEntry,
	}
	newReuseProvider := func(downloadCalls *atomic.Int32) *stubProvider {
		return &stubProvider{
			info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
			downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
				downloadCalls.Add(1)
				if _, err := dest.Write(validArchive); err != nil {
					return nil, err
				}
				if req.EntryID == "entry-unnamed" {
					return nil, nil
				}
				return &sourceEntry, nil
			},
		}
	}

	// Reuses completed import across trimmed EntryID and reordered parameters while returning defensive copies and preserving ready search indexes.
	t.Run("reuses normalized request with defensive copies and preserved index", func(t *testing.T) {
		var downloadCalls atomic.Int32
		manager, server, indexMgr := newTestManager(t, newReuseProvider(&downloadCalls), true)
		firstParams := map[string]string{"b": "2", "a": "1"}
		first, err := manager.Import(context.Background(), ImportRequest{
			EntryID:    " entry-1 ",
			Parameters: firstParams,
		}, func(TransferProgress) error { return nil })
		if err != nil {
			t.Fatalf("first Import() unexpected error: %v", err)
		}
		indexMgr.Wait()
		idxBefore, ok := indexMgr.GetCachedTrigramIndex(first.InspectionID)
		if !ok {
			t.Fatalf("expected cached TrigramIndex for %q after initial import", first.InspectionID)
		}
		// Mutate both the caller's parameter map and returned result to verify defensive cloning.
		firstParams["a"] = "mutated"
		first.InspectionName = "mutated-name"
		first.SourceEntry.Name = "mutated.khi"
		var reuseProgress []TransferProgress

		second, err := manager.Import(context.Background(), ImportRequest{
			EntryID:    "entry-1",
			Parameters: map[string]string{"a": "1", "b": "2"},
		}, func(p TransferProgress) error {
			reuseProgress = append(reuseProgress, p)
			return nil
		})
		indexMgr.Wait()

		if err != nil {
			t.Fatalf("second Import() unexpected error: %v", err)
		}
		if diff := cmp.Diff(wantResult, second); diff != "" {
			t.Errorf("reused Import() mismatch (-want +got):\n%s", diff)
		}
		wantProgress := []TransferProgress{
			{
				ProgressPercentage: 100,
				BytesTransferred:   int64(len(validArchive)),
				TotalBytes:         int64(len(validArchive)),
				Message:            "Reusing imported remote-cluster.khi",
			},
		}
		if diff := cmp.Diff(wantProgress, reuseProgress); diff != "" {
			t.Errorf("reused progress mismatch (-want +got):\n%s", diff)
		}
		if downloadCalls.Load() != 1 {
			t.Errorf("downloadCalls = %d, want 1", downloadCalls.Load())
		}
		idxAfter, ok := indexMgr.GetCachedTrigramIndex(second.InspectionID)
		if !ok || idxAfter != idxBefore {
			t.Errorf("expected cached TrigramIndex pointer to remain unchanged on cache hit (ok=%v, same=%v)", ok, idxAfter == idxBefore)
		}
		if len(server.GetAllRunners()) != 1 {
			t.Errorf("registered runners = %d, want 1", len(server.GetAllRunners()))
		}
		assertNoTempFilesRemain(t, manager.dataDir)
	})

	// Reuses completed import cleanly when onProgress is nil.
	t.Run("reuses completed import when onProgress is nil", func(t *testing.T) {
		var downloadCalls atomic.Int32
		manager, _, _ := newTestManager(t, newReuseProvider(&downloadCalls), false)
		if _, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-1"}, nil); err != nil {
			t.Fatalf("first Import() failed: %v", err)
		}

		got, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-1"}, nil)

		if err != nil {
			t.Fatalf("Import() with nil onProgress failed: %v", err)
		}
		if diff := cmp.Diff(wantResult, got); diff != "" {
			t.Errorf("reused Import() mismatch (-want +got):\n%s", diff)
		}
		if downloadCalls.Load() != 1 {
			t.Errorf("downloadCalls = %d, want 1", downloadCalls.Load())
		}
	})

	// Returns onProgress error on cache hit without evicting the cached entry for subsequent callers.
	t.Run("returns onProgress error without evicting cached import", func(t *testing.T) {
		var downloadCalls atomic.Int32
		manager, _, _ := newTestManager(t, newReuseProvider(&downloadCalls), false)
		if _, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-1"}, nil); err != nil {
			t.Fatalf("first Import() failed: %v", err)
		}
		errProgress := errors.New("progress callback failed")

		_, progressErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-1"}, func(TransferProgress) error {
			return errProgress
		})
		afterProgressErr, afterErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-1"}, nil)

		if !errors.Is(progressErr, errProgress) {
			t.Errorf("Import() error = %v, want %v", progressErr, errProgress)
		}
		if afterErr != nil {
			t.Fatalf("Import() after progress error failed: %v", afterErr)
		}
		if diff := cmp.Diff(wantResult, afterProgressErr); diff != "" {
			t.Errorf("Import() after progress error mismatch (-want +got):\n%s", diff)
		}
		if downloadCalls.Load() != 1 {
			t.Errorf("downloadCalls = %d, want 1", downloadCalls.Load())
		}
	})

	// Fails with context.Canceled before invoking onProgress when caller context is already canceled on a cache hit.
	t.Run("returns context.Canceled before invoking onProgress on cache hit", func(t *testing.T) {
		var downloadCalls atomic.Int32
		manager, _, _ := newTestManager(t, newReuseProvider(&downloadCalls), false)
		if _, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-1"}, nil); err != nil {
			t.Fatalf("first Import() failed: %v", err)
		}
		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()
		canceledProgressCalls := 0

		_, canceledErr := manager.Import(canceledCtx, ImportRequest{EntryID: "entry-1"}, func(TransferProgress) error {
			canceledProgressCalls++
			return nil
		})

		if !errors.Is(canceledErr, context.Canceled) {
			t.Errorf("Import(canceledCtx) error = %v, want context.Canceled", canceledErr)
		}
		if canceledProgressCalls != 0 {
			t.Errorf("canceledProgressCalls = %d, want 0", canceledProgressCalls)
		}
		if downloadCalls.Load() != 1 {
			t.Errorf("downloadCalls = %d, want 1", downloadCalls.Load())
		}
	})

	// Normalizes nil and empty parameters identically and uses the fallback reuse message when SourceEntry.Name is empty.
	t.Run("normalizes nil and empty parameters with fallback reuse progress message", func(t *testing.T) {
		var downloadCalls atomic.Int32
		manager, server, _ := newTestManager(t, newReuseProvider(&downloadCalls), false)
		unnamedFirst, err := manager.Import(context.Background(), ImportRequest{
			EntryID:    "entry-unnamed",
			Parameters: nil,
		}, nil)
		if err != nil {
			t.Fatalf("unnamed first Import() failed: %v", err)
		}
		var fallbackProgress []TransferProgress

		unnamedSecond, err := manager.Import(context.Background(), ImportRequest{
			EntryID:    "entry-unnamed",
			Parameters: map[string]string{},
		}, func(p TransferProgress) error {
			fallbackProgress = append(fallbackProgress, p)
			return nil
		})

		if err != nil {
			t.Fatalf("unnamed second Import() failed: %v", err)
		}
		if diff := cmp.Diff(unnamedFirst, unnamedSecond); diff != "" {
			t.Errorf("unnamed reused Import() mismatch (-want +got):\n%s", diff)
		}
		wantFallbackProgress := []TransferProgress{
			{
				ProgressPercentage: 100,
				BytesTransferred:   int64(len(validArchive)),
				TotalBytes:         int64(len(validArchive)),
				Message:            "Reusing imported archive",
			},
		}
		if diff := cmp.Diff(wantFallbackProgress, fallbackProgress); diff != "" {
			t.Errorf("fallback progress mismatch (-want +got):\n%s", diff)
		}
		if downloadCalls.Load() != 1 {
			t.Errorf("downloadCalls = %d, want 1", downloadCalls.Load())
		}
		if len(server.GetAllRunners()) != 1 {
			t.Errorf("registered runners = %d, want 1", len(server.GetAllRunners()))
		}
		assertNoTempFilesRemain(t, manager.dataDir)
	})
}

// TestManager_Import_EvictsStaleCachedImport verifies that a cached import whose inspection is no longer registered
// is evicted, re-downloaded, re-registered, and cached under the new inspection ID.
func TestManager_Import_EvictsStaleCachedImport(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Stale-Cluster", "stale-cluster.khi")
	var downloadCalls atomic.Int32
	provider := &stubProvider{
		info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
		downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
			downloadCalls.Add(1)
			_, err := dest.Write(validArchive)
			return &Entry{ID: req.EntryID, Name: "stale.khi", Kind: EntryKindInspectionFile}, err
		},
	}
	manager, _, _ := newTestManager(t, provider, false)

	first, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-stale"}, nil)
	if err != nil {
		t.Fatalf("first Import() failed: %v", err)
	}

	// Swap to an empty inspection server so GetInspection returns nil for the previously cached inspection ID.
	freshServer, err := coreinspection.NewServer(&inspectioncore.IOConfig{
		TemporaryFolder: t.TempDir(),
		DataDestination: manager.dataDir,
	})
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	manager.inspectionServer = freshServer

	second, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-stale"}, nil)
	if err != nil {
		t.Fatalf("second Import() after eviction failed: %v", err)
	}
	var thirdProgress []TransferProgress
	third, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-stale"}, func(p TransferProgress) error {
		thirdProgress = append(thirdProgress, p)
		return nil
	})
	if err != nil {
		t.Fatalf("third Import() failed: %v", err)
	}

	if downloadCalls.Load() != 2 {
		t.Errorf("downloadCalls = %d, want 2", downloadCalls.Load())
	}
	if second.InspectionID == first.InspectionID {
		t.Errorf("second.InspectionID = %q, want new ID distinct from evicted %q", second.InspectionID, first.InspectionID)
	}
	if freshServer.GetInspection(second.InspectionID) == nil {
		t.Errorf("expected re-downloaded inspection %q to be registered on freshServer", second.InspectionID)
	}
	if diff := cmp.Diff(second, third); diff != "" {
		t.Errorf("third Import() mismatch (-want +got):\n%s", diff)
	}
	wantThirdProgress := []TransferProgress{
		{
			ProgressPercentage: 100,
			BytesTransferred:   int64(len(validArchive)),
			TotalBytes:         int64(len(validArchive)),
			Message:            "Reusing imported stale.khi",
		},
	}
	if diff := cmp.Diff(wantThirdProgress, thirdProgress); diff != "" {
		t.Errorf("third progress mismatch (-want +got):\n%s", diff)
	}
	assertNoTempFilesRemain(t, manager.dataDir)
}

// TestManager_Import_DeduplicatesConcurrentInFlight verifies in-flight coalescing across direct Import calls,
// asynchronous transfer APIs, waiter progress notifications, and concurrency for distinct keys.
func TestManager_Import_DeduplicatesConcurrentInFlight(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Concurrent-Cluster", "concurrent-cluster.khi")

	t.Run("concurrent Import calls share one download and emit waiter progress", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var downloadCalls atomic.Int32
			leaderStarted := make(chan struct{})
			releaseLeader := make(chan struct{})
			sourceEntry := Entry{
				ID:        "entry-shared",
				Name:      "shared.khi",
				Kind:      EntryKindInspectionFile,
				SizeBytes: int64(len(validArchive)),
			}
			provider := &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
				downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
					downloadCalls.Add(1)
					if onProgress != nil {
						if err := onProgress(TransferProgress{ProgressPercentage: 50, Message: "Downloading"}); err != nil {
							return nil, err
						}
					}
					close(leaderStarted)
					<-releaseLeader
					_, err := dest.Write(validArchive)
					return &sourceEntry, err
				},
			}
			manager, _, _ := newTestManager(t, provider, false)

			type importOutcome struct {
				res *ImportResult
				err error
			}
			leaderCh := make(chan importOutcome, 1)
			go func() {
				res, err := manager.Import(context.Background(), ImportRequest{
					EntryID:    "entry-shared",
					Parameters: map[string]string{"b": "2", "a": "1"},
				}, func(TransferProgress) error { return nil })
				leaderCh <- importOutcome{res: res, err: err}
			}()
			<-leaderStarted

			var waiterProgressMu sync.Mutex
			var waiterProgress []TransferProgress
			waiterCh := make(chan importOutcome, 1)
			go func() {
				res, err := manager.Import(context.Background(), ImportRequest{
					EntryID:    " entry-shared ",
					Parameters: map[string]string{"a": "1", "b": "2"},
				}, func(p TransferProgress) error {
					waiterProgressMu.Lock()
					waiterProgress = append(waiterProgress, p)
					waiterProgressMu.Unlock()
					return nil
				})
				waiterCh <- importOutcome{res: res, err: err}
			}()
			synctest.Wait()

			if downloadCalls.Load() != 1 {
				t.Errorf("downloadCalls while waiting = %d, want 1", downloadCalls.Load())
			}
			close(releaseLeader)
			leaderOut := <-leaderCh
			waiterOut := <-waiterCh

			if leaderOut.err != nil {
				t.Fatalf("leader Import() failed: %v", leaderOut.err)
			}
			if waiterOut.err != nil {
				t.Fatalf("waiter Import() failed: %v", waiterOut.err)
			}
			if downloadCalls.Load() != 1 {
				t.Errorf("final downloadCalls = %d, want 1", downloadCalls.Load())
			}
			wantResult := &ImportResult{
				InspectionID:   "inspection-imported-1",
				InspectionName: "Concurrent-Cluster",
				FileSizeBytes:  int64(len(validArchive)),
				SourceEntry:    sourceEntry,
			}
			if diff := cmp.Diff(wantResult, leaderOut.res); diff != "" {
				t.Errorf("leader result mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(wantResult, waiterOut.res); diff != "" {
				t.Errorf("waiter result mismatch (-want +got):\n%s", diff)
			}

			// Mutating the leader's returned struct must not mutate the waiter's copy.
			leaderOut.res.InspectionName = "mutated-leader"
			if waiterOut.res.InspectionName != "Concurrent-Cluster" {
				t.Errorf("waiterOut.res.InspectionName = %q, want %q", waiterOut.res.InspectionName, "Concurrent-Cluster")
			}

			wantWaiterProgress := []TransferProgress{
				{
					ProgressPercentage: 0,
					Message:            "Waiting for in-progress import",
				},
				{
					ProgressPercentage: 100,
					BytesTransferred:   int64(len(validArchive)),
					TotalBytes:         int64(len(validArchive)),
					Message:            "Reusing imported shared.khi",
				},
			}
			waiterProgressMu.Lock()
			gotWaiterProgress := append([]TransferProgress(nil), waiterProgress...)
			waiterProgressMu.Unlock()
			if diff := cmp.Diff(wantWaiterProgress, gotWaiterProgress); diff != "" {
				t.Errorf("waiter progress mismatch (-want +got):\n%s", diff)
			}
			assertNoTempFilesRemain(t, manager.dataDir)
		})
	})

	t.Run("mixed Import, StartImportTransfer, and PollImport share one download", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var downloadCalls atomic.Int32
			leaderStarted := make(chan struct{})
			releaseLeader := make(chan struct{})
			sourceEntry := Entry{
				ID:        "entry-mixed",
				Name:      "mixed.khi",
				Kind:      EntryKindInspectionFile,
				SizeBytes: int64(len(validArchive)),
			}
			provider := &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
				downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
					downloadCalls.Add(1)
					close(leaderStarted)
					<-releaseLeader
					_, err := dest.Write(validArchive)
					return &sourceEntry, err
				},
			}
			manager, _, _ := newTestManager(t, provider, false)

			type importOutcome struct {
				res *ImportResult
				err error
			}
			leaderCh := make(chan importOutcome, 1)
			go func() {
				res, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-mixed"}, nil)
				leaderCh <- importOutcome{res: res, err: err}
			}()
			<-leaderStarted

			transferStart, err := manager.StartImportTransfer(context.Background(), ImportRequest{EntryID: "entry-mixed"}, 0)
			if err != nil {
				t.Fatalf("StartImportTransfer() failed: %v", err)
			}
			pollStart, err := manager.PollImport(context.Background(), "", 0, ImportRequest{EntryID: " entry-mixed "})
			if err != nil {
				t.Fatalf("PollImport(start) failed: %v", err)
			}
			synctest.Wait()

			waitingSnap, err := manager.WaitTransfer(context.Background(), transferStart.TransferID, 0)
			if err != nil {
				t.Fatalf("WaitTransfer(snapshot) failed: %v", err)
			}
			if waitingSnap.IsDone || !waitingSnap.HasProgress || waitingSnap.Progress.Message != "Waiting for in-progress import" {
				t.Errorf("waitingSnap = %+v, want in-progress with waiting message", waitingSnap)
			}

			close(releaseLeader)
			leaderOut := <-leaderCh
			synctest.Wait()
			transferDone, err := manager.WaitTransfer(context.Background(), transferStart.TransferID, 5*time.Second)
			if err != nil {
				t.Fatalf("WaitTransfer(done) failed: %v", err)
			}
			pollDone, err := manager.PollImport(context.Background(), pollStart.JobID, 0, ImportRequest{})
			if err != nil {
				t.Fatalf("PollImport(done) failed: %v", err)
			}

			if leaderOut.err != nil {
				t.Fatalf("leader Import() failed: %v", leaderOut.err)
			}
			if downloadCalls.Load() != 1 {
				t.Errorf("downloadCalls = %d, want 1", downloadCalls.Load())
			}
			wantResult := &ImportResult{
				InspectionID:   "inspection-imported-1",
				InspectionName: "Concurrent-Cluster",
				FileSizeBytes:  int64(len(validArchive)),
				SourceEntry:    sourceEntry,
			}
			if diff := cmp.Diff(wantResult, leaderOut.res); diff != "" {
				t.Errorf("leader result mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(wantResult, transferDone.ImportResult); diff != "" {
				t.Errorf("transfer result mismatch (-want +got):\n%s", diff)
			}
			if !pollDone.IsDone || pollDone.Err != nil {
				t.Fatalf("pollDone = %+v, want completed without error", pollDone)
			}
			if diff := cmp.Diff(wantResult, pollDone.Result); diff != "" {
				t.Errorf("poll result mismatch (-want +got):\n%s", diff)
			}
		})
	})

	t.Run("distinct keys download concurrently", func(t *testing.T) {
		var downloadCalls atomic.Int32
		startedA := make(chan struct{})
		startedB := make(chan struct{})
		releaseBoth := make(chan struct{})
		provider := &stubProvider{
			info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
			downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
				downloadCalls.Add(1)
				switch req.EntryID {
				case "entry-a":
					close(startedA)
				case "entry-b":
					close(startedB)
				}
				<-releaseBoth
				_, err := dest.Write(validArchive)
				return &Entry{ID: req.EntryID, Name: req.EntryID + ".khi", Kind: EntryKindInspectionFile}, err
			},
		}
		manager, _, _ := newTestManager(t, provider, false)

		type importOutcome struct {
			res *ImportResult
			err error
		}
		chA := make(chan importOutcome, 1)
		chB := make(chan importOutcome, 1)
		go func() {
			res, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-a"}, nil)
			chA <- importOutcome{res: res, err: err}
		}()
		go func() {
			res, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-b"}, nil)
			chB <- importOutcome{res: res, err: err}
		}()

		// Both downloads must start before either is released, proving distinct keys do not serialize.
		<-startedA
		<-startedB
		close(releaseBoth)
		outA := <-chA
		outB := <-chB

		if outA.err != nil {
			t.Fatalf("entry-a Import() failed: %v", outA.err)
		}
		if outB.err != nil {
			t.Fatalf("entry-b Import() failed: %v", outB.err)
		}
		if downloadCalls.Load() != 2 {
			t.Errorf("downloadCalls = %d, want 2", downloadCalls.Load())
		}
		if outA.res.InspectionID == outB.res.InspectionID {
			t.Errorf("distinct keys returned duplicate InspectionID %q", outA.res.InspectionID)
		}
	})
}

// TestManager_Import_WaiterAndLeaderCancellation verifies independent waiter cancellation, waiter progress errors,
// leader cancellation handover, leader progress error handover, and post-download cancellation handling.
func TestManager_Import_WaiterAndLeaderCancellation(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Cancel-Cluster", "cancel-cluster.khi")

	t.Run("waiter cancellation leaves leader unaffected", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var downloadCalls atomic.Int32
			leaderStarted := make(chan struct{})
			releaseLeader := make(chan struct{})
			provider := &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
				downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
					downloadCalls.Add(1)
					close(leaderStarted)
					<-releaseLeader
					_, err := dest.Write(validArchive)
					return &Entry{ID: req.EntryID, Name: "leader.khi", Kind: EntryKindInspectionFile}, err
				},
			}
			manager, _, _ := newTestManager(t, provider, false)

			type importOutcome struct {
				res *ImportResult
				err error
			}
			leaderCh := make(chan importOutcome, 1)
			go func() {
				res, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-1"}, nil)
				leaderCh <- importOutcome{res: res, err: err}
			}()
			<-leaderStarted

			waiterCtx, cancelWaiter := context.WithCancel(context.Background())
			waiterCh := make(chan error, 1)
			go func() {
				_, err := manager.Import(waiterCtx, ImportRequest{EntryID: "entry-1"}, nil)
				waiterCh <- err
			}()
			synctest.Wait()

			cancelWaiter()
			waiterErr := <-waiterCh
			close(releaseLeader)
			leaderOut := <-leaderCh
			cachedRes, cachedErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-1"}, nil)

			if !errors.Is(waiterErr, context.Canceled) {
				t.Errorf("waiter Import() error = %v, want context.Canceled", waiterErr)
			}
			if leaderOut.err != nil {
				t.Fatalf("leader Import() failed: %v", leaderOut.err)
			}
			if cachedErr != nil {
				t.Fatalf("cached Import() failed: %v", cachedErr)
			}
			if diff := cmp.Diff(leaderOut.res, cachedRes); diff != "" {
				t.Errorf("cached result mismatch (-want +got):\n%s", diff)
			}
			if downloadCalls.Load() != 1 {
				t.Errorf("downloadCalls = %d, want 1", downloadCalls.Load())
			}
		})
	})

	t.Run("waiter onProgress error leaves leader unaffected", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			errWaiterProgress := errors.New("waiter stream broken")
			var downloadCalls atomic.Int32
			leaderStarted := make(chan struct{})
			releaseLeader := make(chan struct{})
			provider := &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
				downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
					downloadCalls.Add(1)
					close(leaderStarted)
					<-releaseLeader
					_, err := dest.Write(validArchive)
					return &Entry{ID: req.EntryID, Name: "leader.khi", Kind: EntryKindInspectionFile}, err
				},
			}
			manager, _, _ := newTestManager(t, provider, false)

			type importOutcome struct {
				res *ImportResult
				err error
			}
			leaderCh := make(chan importOutcome, 1)
			go func() {
				res, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-1"}, nil)
				leaderCh <- importOutcome{res: res, err: err}
			}()
			<-leaderStarted

			_, waiterErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-1"}, func(TransferProgress) error {
				return errWaiterProgress
			})
			close(releaseLeader)
			leaderOut := <-leaderCh
			cachedRes, cachedErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-1"}, nil)

			if !errors.Is(waiterErr, errWaiterProgress) {
				t.Errorf("waiter Import() error = %v, want %v", waiterErr, errWaiterProgress)
			}
			if leaderOut.err != nil {
				t.Fatalf("leader Import() failed: %v", leaderOut.err)
			}
			if cachedErr != nil {
				t.Fatalf("cached Import() failed: %v", cachedErr)
			}
			if diff := cmp.Diff(leaderOut.res, cachedRes); diff != "" {
				t.Errorf("cached result mismatch (-want +got):\n%s", diff)
			}
			if downloadCalls.Load() != 1 {
				t.Errorf("downloadCalls = %d, want 1", downloadCalls.Load())
			}
		})
	})

	t.Run("leader cancellation promotes waiter to new leader", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var downloadCalls atomic.Int32
			firstStarted := make(chan struct{})
			secondStarted := make(chan struct{})
			releaseSecond := make(chan struct{})
			provider := &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
				downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
					switch downloadCalls.Add(1) {
					case 1:
						close(firstStarted)
						<-ctx.Done()
						return nil, ctx.Err()
					case 2:
						close(secondStarted)
						<-releaseSecond
					}
					_, err := dest.Write(validArchive)
					return &Entry{ID: req.EntryID, Name: "promoted.khi", Kind: EntryKindInspectionFile}, err
				},
			}
			manager, server, _ := newTestManager(t, provider, false)

			leaderCtx, cancelLeader := context.WithCancel(context.Background())
			leaderCh := make(chan error, 1)
			go func() {
				_, err := manager.Import(leaderCtx, ImportRequest{EntryID: "entry-handover"}, nil)
				leaderCh <- err
			}()
			<-firstStarted

			type importOutcome struct {
				res      *ImportResult
				err      error
				progress []TransferProgress
			}
			launchWaiter := func() <-chan importOutcome {
				ch := make(chan importOutcome, 1)
				go func() {
					var progress []TransferProgress
					res, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-handover"}, func(p TransferProgress) error {
						progress = append(progress, p)
						return nil
					})
					ch <- importOutcome{res: res, err: err, progress: progress}
				}()
				return ch
			}
			waiter1Ch := launchWaiter()
			waiter2Ch := launchWaiter()
			synctest.Wait()

			cancelLeader()
			leaderErr := <-leaderCh
			<-secondStarted
			// Wait until the non-promoted waiter re-joins the promoted leader's in-flight download.
			synctest.Wait()
			close(releaseSecond)
			waiter1Out := <-waiter1Ch
			waiter2Out := <-waiter2Ch
			cachedRes, cachedErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-handover"}, nil)

			if !errors.Is(leaderErr, context.Canceled) {
				t.Errorf("leader Import() error = %v, want context.Canceled", leaderErr)
			}
			if waiter1Out.err != nil {
				t.Fatalf("waiter1 Import() failed: %v", waiter1Out.err)
			}
			if waiter2Out.err != nil {
				t.Fatalf("waiter2 Import() failed: %v", waiter2Out.err)
			}
			if cachedErr != nil {
				t.Fatalf("cached Import() failed: %v", cachedErr)
			}
			if diff := cmp.Diff(waiter1Out.res, waiter2Out.res); diff != "" {
				t.Errorf("waiter results mismatch (-waiter1 +waiter2):\n%s", diff)
			}
			if diff := cmp.Diff(waiter1Out.res, cachedRes); diff != "" {
				t.Errorf("cached result mismatch (-want +got):\n%s", diff)
			}
			// One waiter becomes the promoted leader (1 waiting update) and the other re-waits once then hits cache (2 updates).
			promotedProgress, reusedProgress := waiter1Out.progress, waiter2Out.progress
			if len(promotedProgress) > len(reusedProgress) {
				promotedProgress, reusedProgress = reusedProgress, promotedProgress
			}
			wantPromotedProgress := []TransferProgress{
				{
					ProgressPercentage: 0,
					Message:            "Waiting for in-progress import",
				},
			}
			wantReusedProgress := []TransferProgress{
				{
					ProgressPercentage: 0,
					Message:            "Waiting for in-progress import",
				},
				{
					ProgressPercentage: 100,
					BytesTransferred:   int64(len(validArchive)),
					TotalBytes:         int64(len(validArchive)),
					Message:            "Reusing imported promoted.khi",
				},
			}
			if diff := cmp.Diff(wantPromotedProgress, promotedProgress); diff != "" {
				t.Errorf("promoted waiter progress mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(wantReusedProgress, reusedProgress); diff != "" {
				t.Errorf("re-waiting waiter progress mismatch (-want +got):\n%s", diff)
			}
			if downloadCalls.Load() != 2 {
				t.Errorf("downloadCalls = %d, want 2", downloadCalls.Load())
			}
			if len(server.GetAllRunners()) != 1 {
				t.Errorf("registered runners = %d, want 1", len(server.GetAllRunners()))
			}
			assertNoTempFilesRemain(t, manager.dataDir)
		})
	})

	t.Run("leader onProgress error promotes waiter to new leader", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			errLeaderProgress := errors.New("leader stream broken")
			var downloadCalls atomic.Int32
			firstStarted := make(chan struct{})
			releaseFirstProgress := make(chan struct{})
			provider := &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
				downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
					if downloadCalls.Add(1) == 1 {
						close(firstStarted)
						<-releaseFirstProgress
						if err := onProgress(TransferProgress{ProgressPercentage: 20, Message: "Downloading"}); err != nil {
							return nil, err
						}
					}
					_, err := dest.Write(validArchive)
					return &Entry{ID: req.EntryID, Name: "promoted.khi", Kind: EntryKindInspectionFile}, err
				},
			}
			manager, server, _ := newTestManager(t, provider, false)

			leaderCh := make(chan error, 1)
			go func() {
				_, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-cb-fail"}, func(TransferProgress) error {
					return errLeaderProgress
				})
				leaderCh <- err
			}()
			<-firstStarted

			type importOutcome struct {
				res *ImportResult
				err error
			}
			waiterCh := make(chan importOutcome, 1)
			go func() {
				res, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-cb-fail"}, func(TransferProgress) error { return nil })
				waiterCh <- importOutcome{res: res, err: err}
			}()
			synctest.Wait()

			close(releaseFirstProgress)
			leaderErr := <-leaderCh
			waiterOut := <-waiterCh
			cachedRes, cachedErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-cb-fail"}, nil)

			if !errors.Is(leaderErr, errLeaderProgress) {
				t.Errorf("leader Import() error = %v, want %v", leaderErr, errLeaderProgress)
			}
			if waiterOut.err != nil {
				t.Fatalf("promoted waiter Import() failed: %v", waiterOut.err)
			}
			if cachedErr != nil {
				t.Fatalf("cached Import() failed: %v", cachedErr)
			}
			if diff := cmp.Diff(waiterOut.res, cachedRes); diff != "" {
				t.Errorf("cached result mismatch (-want +got):\n%s", diff)
			}
			if downloadCalls.Load() != 2 {
				t.Errorf("downloadCalls = %d, want 2", downloadCalls.Load())
			}
			if len(server.GetAllRunners()) != 1 {
				t.Errorf("registered runners = %d, want 1", len(server.GetAllRunners()))
			}
			assertNoTempFilesRemain(t, manager.dataDir)
		})
	})

	t.Run("mid-download cancellation with context-ignoring provider skips registration and caching", func(t *testing.T) {
		var downloadCalls atomic.Int32
		ctx, cancel := context.WithCancel(context.Background())
		provider := &stubProvider{
			info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
			downloadFn: func(dlCtx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
				if downloadCalls.Add(1) == 1 {
					// Cancel caller context mid-download while simulating a provider that ignores ctx.
					cancel()
				}
				_, err := dest.Write(validArchive)
				return &Entry{ID: req.EntryID, Name: "ignored-ctx.khi", Kind: EntryKindInspectionFile}, err
			},
		}
		manager, server, _ := newTestManager(t, provider, false)

		_, firstErr := manager.Import(ctx, ImportRequest{EntryID: "entry-ignore-ctx"}, nil)
		if !errors.Is(firstErr, context.Canceled) {
			t.Fatalf("first Import() error = %v, want context.Canceled", firstErr)
		}
		if len(server.GetAllRunners()) != 0 {
			t.Errorf("registered runners after canceled download = %d, want 0", len(server.GetAllRunners()))
		}
		assertNoTempFilesRemain(t, manager.dataDir)

		retryRes, retryErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-ignore-ctx"}, nil)
		if retryErr != nil {
			t.Fatalf("retry Import() failed: %v", retryErr)
		}
		if downloadCalls.Load() != 2 {
			t.Errorf("downloadCalls = %d, want 2", downloadCalls.Load())
		}
		if server.GetInspection(retryRes.InspectionID) == nil {
			t.Errorf("expected retry inspection %q to be registered", retryRes.InspectionID)
		}
		assertNoTempFilesRemain(t, manager.dataDir)
	})
}

// TestManager_Import_DoesNotCacheErrors verifies provider and archive errors are shared with concurrent waiters,
// never cached, and immediately recoverable on retry.
func TestManager_Import_DoesNotCacheErrors(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Retry-Cluster", "retry-cluster.khi")
	errTransient := errors.New("temporary network failure")

	testCases := []struct {
		name        string
		firstErr    error
		writeBadKHI bool
		wantErrIs   error
	}{
		// Shares ErrUnauthenticated with concurrent waiter without caching and succeeds on retry.
		{
			name:      "ErrUnauthenticated",
			firstErr:  ErrUnauthenticated,
			wantErrIs: ErrUnauthenticated,
		},
		// Shares ErrNotFound with concurrent waiter without caching and succeeds on retry.
		{
			name:      "ErrNotFound",
			firstErr:  ErrNotFound,
			wantErrIs: ErrNotFound,
		},
		// Shares ErrPermissionDenied with concurrent waiter without caching and succeeds on retry.
		{
			name:      "ErrPermissionDenied",
			firstErr:  ErrPermissionDenied,
			wantErrIs: ErrPermissionDenied,
		},
		// Shares ErrInvalidKHIFile on corrupt archive without caching and succeeds on retry.
		{
			name:        "ErrInvalidKHIFile",
			writeBadKHI: true,
			wantErrIs:   ErrInvalidKHIFile,
		},
		// Shares transient provider error with concurrent waiter without caching and succeeds on retry.
		{
			name:      "transient download error",
			firstErr:  errTransient,
			wantErrIs: errTransient,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var downloadCalls atomic.Int32
				firstStarted := make(chan struct{})
				releaseFirst := make(chan struct{})
				provider := &stubProvider{
					info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
					downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
						if downloadCalls.Add(1) == 1 {
							close(firstStarted)
							<-releaseFirst
							if tc.writeBadKHI {
								_, err := dest.Write([]byte("corrupt-archive"))
								return &Entry{ID: req.EntryID, Name: "bad.khi", Kind: EntryKindInspectionFile}, err
							}
							return nil, tc.firstErr
						}
						_, err := dest.Write(validArchive)
						return &Entry{ID: req.EntryID, Name: "retry.khi", Kind: EntryKindInspectionFile}, err
					},
				}
				manager, _, _ := newTestManager(t, provider, false)

				leaderCh := make(chan error, 1)
				go func() {
					_, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-err"}, nil)
					leaderCh <- err
				}()
				<-firstStarted

				waiterCh := make(chan error, 1)
				go func() {
					_, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-err"}, nil)
					waiterCh <- err
				}()
				synctest.Wait()

				close(releaseFirst)
				leaderErr := <-leaderCh
				waiterErr := <-waiterCh
				retryRes, retryErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-err"}, nil)
				cachedRes, cachedErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-err"}, nil)

				if !errors.Is(leaderErr, tc.wantErrIs) {
					t.Errorf("leader error = %v, want %v", leaderErr, tc.wantErrIs)
				}
				if !errors.Is(waiterErr, tc.wantErrIs) {
					t.Errorf("waiter error = %v, want %v", waiterErr, tc.wantErrIs)
				}
				if retryErr != nil {
					t.Fatalf("retry Import() failed: %v", retryErr)
				}
				if cachedErr != nil {
					t.Fatalf("cached Import() after retry failed: %v", cachedErr)
				}
				if diff := cmp.Diff(retryRes, cachedRes); diff != "" {
					t.Errorf("cached retry result mismatch (-want +got):\n%s", diff)
				}
				if downloadCalls.Load() != 2 {
					t.Errorf("downloadCalls = %d, want 2", downloadCalls.Load())
				}
				assertNoTempFilesRemain(t, manager.dataDir)
			})
		})
	}
}

// TestManager_Close_CancelsInFlightImport verifies Close cancels active leaders and waiters with context.Canceled,
// caches nothing, and rejects subsequent Import calls (including previously cached entries) without invoking DownloadEntry.
func TestManager_Close_CancelsInFlightImport(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Close-Cluster", "close-cluster.khi")
	synctest.Test(t, func(t *testing.T) {
		var downloadCalls atomic.Int32
		downloadStarted := make(chan struct{})
		provider := &stubProvider{
			info: ProviderInfo{Capabilities: Capabilities{CanImport: true}},
			downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
				downloadCalls.Add(1)
				if req.EntryID == "entry-cached" {
					_, err := dest.Write(validArchive)
					return &Entry{ID: req.EntryID, Name: "cached.khi", Kind: EntryKindInspectionFile}, err
				}
				close(downloadStarted)
				<-ctx.Done()
				return nil, ctx.Err()
			},
		}
		manager, server, _ := newTestManager(t, provider, false)

		if _, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-cached"}, nil); err != nil {
			t.Fatalf("pre-Close cached Import() failed: %v", err)
		}

		leaderCh := make(chan error, 1)
		go func() {
			_, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-close"}, nil)
			leaderCh <- err
		}()
		<-downloadStarted

		waiterCh := make(chan error, 1)
		go func() {
			_, err := manager.Import(context.Background(), ImportRequest{EntryID: "entry-close"}, nil)
			waiterCh <- err
		}()
		synctest.Wait()

		manager.Close()
		leaderErr := <-leaderCh
		waiterErr := <-waiterCh
		_, postCloseNewErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-close"}, nil)
		_, postCloseCachedErr := manager.Import(context.Background(), ImportRequest{EntryID: "entry-cached"}, nil)

		if !errors.Is(leaderErr, context.Canceled) {
			t.Errorf("leader error = %v, want context.Canceled", leaderErr)
		}
		if !errors.Is(waiterErr, context.Canceled) {
			t.Errorf("waiter error = %v, want context.Canceled", waiterErr)
		}
		if !errors.Is(postCloseNewErr, context.Canceled) {
			t.Errorf("post-Close new Import() error = %v, want context.Canceled", postCloseNewErr)
		}
		if !errors.Is(postCloseCachedErr, context.Canceled) {
			t.Errorf("post-Close cached Import() error = %v, want context.Canceled", postCloseCachedErr)
		}
		if downloadCalls.Load() != 2 {
			t.Errorf("downloadCalls = %d, want 2", downloadCalls.Load())
		}
		if len(server.GetAllRunners()) != 1 {
			t.Errorf("registered runners = %d, want 1", len(server.GetAllRunners()))
		}
		assertNoTempFilesRemain(t, manager.dataDir)
	})
}

// TestManager_Save_OverwriteInvalidatesCachedImport verifies overwritten saves invalidate matching EntryID caches,
// matching SourceEntry.ID URI caches, and concurrent in-flight imports, while leaving unrelated caches intact.
func TestManager_Save_OverwriteInvalidatesCachedImport(t *testing.T) {
	validArchive := createTestKHIBytes(t, "Save-Cluster", "save-cluster.khi")

	t.Run("overwritten save invalidates EntryID and matching URI caches only", func(t *testing.T) {
		var downloadCalls atomic.Int32
		provider := &stubProvider{
			info: ProviderInfo{Capabilities: Capabilities{
				CanImport:         true,
				CanSave:           true,
				SupportsOverwrite: true,
				SupportsURILookup: true,
			}},
			downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
				downloadCalls.Add(1)
				_, err := dest.Write(validArchive)
				switch req.URI {
				case "https://storage.example/target":
					return &Entry{ID: " target-id ", Name: "target.khi", Kind: EntryKindInspectionFile}, err
				case "https://storage.example/other":
					return &Entry{ID: "other-id", Name: "other.khi", Kind: EntryKindInspectionFile}, err
				default:
					return &Entry{ID: req.EntryID, Name: req.EntryID + ".khi", Kind: EntryKindInspectionFile}, err
				}
			},
			uploadFn: func(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error) {
				return &UploadResult{
					Entry:       Entry{ID: " target-id ", Name: req.FileName, Kind: EntryKindInspectionFile},
					Overwritten: true,
				}, nil
			},
		}
		manager, server, _ := newTestManager(t, provider, false)
		localInspID := registerTestFileInspection(t, server, manager.dataDir, "local-save", "LocalSave", validArchive)

		prodParams := map[string]string{"bucket": "prod"}
		stagingParams := map[string]string{"bucket": "staging"}

		entryProdBefore, err := manager.Import(context.Background(), ImportRequest{EntryID: "target-id", Parameters: prodParams}, nil)
		if err != nil {
			t.Fatalf("Import(entry prod) failed: %v", err)
		}
		uriTargetBefore, err := manager.Import(context.Background(), ImportRequest{URI: "https://storage.example/target", Parameters: prodParams}, nil)
		if err != nil {
			t.Fatalf("Import(uri target) failed: %v", err)
		}
		uriOtherBefore, err := manager.Import(context.Background(), ImportRequest{URI: "https://storage.example/other", Parameters: prodParams}, nil)
		if err != nil {
			t.Fatalf("Import(uri other) failed: %v", err)
		}
		entryStagingBefore, err := manager.Import(context.Background(), ImportRequest{EntryID: "target-id", Parameters: stagingParams}, nil)
		if err != nil {
			t.Fatalf("Import(entry staging) failed: %v", err)
		}

		_, err = manager.Save(context.Background(), SaveRequest{
			InspectionID:   localInspID,
			ConflictPolicy: ConflictPolicyOverwrite,
			Parameters:     prodParams,
		}, nil)
		if err != nil {
			t.Fatalf("Save(overwrite) failed: %v", err)
		}

		entryProdAfter, err := manager.Import(context.Background(), ImportRequest{EntryID: "target-id", Parameters: prodParams}, nil)
		if err != nil {
			t.Fatalf("re-Import(entry prod) failed: %v", err)
		}
		uriTargetAfter, err := manager.Import(context.Background(), ImportRequest{URI: "https://storage.example/target", Parameters: prodParams}, nil)
		if err != nil {
			t.Fatalf("re-Import(uri target) failed: %v", err)
		}
		uriOtherAfter, err := manager.Import(context.Background(), ImportRequest{URI: "https://storage.example/other", Parameters: prodParams}, nil)
		if err != nil {
			t.Fatalf("re-Import(uri other) failed: %v", err)
		}
		entryStagingAfter, err := manager.Import(context.Background(), ImportRequest{EntryID: "target-id", Parameters: stagingParams}, nil)
		if err != nil {
			t.Fatalf("re-Import(entry staging) failed: %v", err)
		}

		if downloadCalls.Load() != 6 {
			t.Errorf("downloadCalls = %d, want 6", downloadCalls.Load())
		}
		if entryProdAfter.InspectionID == entryProdBefore.InspectionID {
			t.Errorf("expected EntryID cache for overwritten entry to be invalidated, got same ID %q", entryProdAfter.InspectionID)
		}
		if uriTargetAfter.InspectionID == uriTargetBefore.InspectionID {
			t.Errorf("expected URI cache matching overwritten SourceEntry.ID to be invalidated, got same ID %q", uriTargetAfter.InspectionID)
		}
		if uriOtherAfter.InspectionID != uriOtherBefore.InspectionID {
			t.Errorf("unrelated URI cache invalidated: got %q, want %q", uriOtherAfter.InspectionID, uriOtherBefore.InspectionID)
		}
		if entryStagingAfter.InspectionID != entryStagingBefore.InspectionID {
			t.Errorf("different-parameters cache invalidated: got %q, want %q", entryStagingAfter.InspectionID, entryStagingBefore.InspectionID)
		}
	})

	t.Run("non-overwritten and blank-ID overwritten saves keep cached import intact", func(t *testing.T) {
		var downloadCalls atomic.Int32
		var uploadCalls atomic.Int32
		provider := &stubProvider{
			info: ProviderInfo{Capabilities: Capabilities{CanImport: true, CanSave: true, SupportsOverwrite: true}},
			downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
				downloadCalls.Add(1)
				_, err := dest.Write(validArchive)
				return &Entry{ID: req.EntryID, Name: "keep.khi", Kind: EntryKindInspectionFile}, err
			},
			uploadFn: func(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error) {
				if uploadCalls.Add(1) == 1 {
					return &UploadResult{
						Entry:       Entry{ID: "keep-id", Name: req.FileName, Kind: EntryKindInspectionFile},
						Overwritten: false,
					}, nil
				}
				return &UploadResult{
					Entry:       Entry{ID: "   ", Name: req.FileName, Kind: EntryKindInspectionFile},
					Overwritten: true,
				}, nil
			},
		}
		manager, server, _ := newTestManager(t, provider, false)
		localInspID := registerTestFileInspection(t, server, manager.dataDir, "local-keep", "LocalKeep", validArchive)

		before, err := manager.Import(context.Background(), ImportRequest{EntryID: "keep-id"}, nil)
		if err != nil {
			t.Fatalf("first Import() failed: %v", err)
		}
		_, err = manager.Save(context.Background(), SaveRequest{
			InspectionID:   localInspID,
			ConflictPolicy: ConflictPolicyRename,
		}, nil)
		if err != nil {
			t.Fatalf("Save(rename) failed: %v", err)
		}
		_, err = manager.Save(context.Background(), SaveRequest{
			InspectionID:   localInspID,
			ConflictPolicy: ConflictPolicyOverwrite,
		}, nil)
		if err != nil {
			t.Fatalf("Save(overwrite with blank ID) failed: %v", err)
		}
		after, err := manager.Import(context.Background(), ImportRequest{EntryID: "keep-id"}, nil)
		if err != nil {
			t.Fatalf("second Import() failed: %v", err)
		}

		if downloadCalls.Load() != 1 {
			t.Errorf("downloadCalls = %d, want 1", downloadCalls.Load())
		}
		if diff := cmp.Diff(before, after); diff != "" {
			t.Errorf("cached Import() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("overwritten save skips caching matching in-flight imports without affecting unrelated flights", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var downloadsByTag sync.Map
			startedAll := make(chan string, 4)
			releaseFirst := make(chan struct{})
			provider := &stubProvider{
				info: ProviderInfo{Capabilities: Capabilities{
					CanImport:         true,
					CanSave:           true,
					SupportsOverwrite: true,
					SupportsURILookup: true,
				}},
				downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
					tag := req.EntryID + req.URI + "|" + req.Parameters["bucket"]
					counterVal, _ := downloadsByTag.LoadOrStore(tag, &atomic.Int32{})
					if counterVal.(*atomic.Int32).Add(1) == 1 {
						startedAll <- tag
						<-releaseFirst
					}
					_, err := dest.Write(validArchive)
					entryID := req.EntryID
					if req.URI != "" {
						entryID = "inflight-id"
					}
					return &Entry{ID: entryID, Name: "inflight.khi", Kind: EntryKindInspectionFile}, err
				},
				uploadFn: func(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error) {
					return &UploadResult{
						Entry:       Entry{ID: "inflight-id", Name: req.FileName, Kind: EntryKindInspectionFile},
						Overwritten: true,
					}, nil
				},
			}
			manager, server, _ := newTestManager(t, provider, false)
			localInspID := registerTestFileInspection(t, server, manager.dataDir, "local-inflight", "LocalInFlight", validArchive)
			prodParams := map[string]string{"bucket": "prod"}
			stagingParams := map[string]string{"bucket": "staging"}

			type importOutcome struct {
				res *ImportResult
				err error
			}
			startAsync := func(req ImportRequest) <-chan importOutcome {
				ch := make(chan importOutcome, 1)
				go func() {
					res, err := manager.Import(context.Background(), req, nil)
					ch <- importOutcome{res: res, err: err}
				}()
				return ch
			}

			entryLeaderCh := startAsync(ImportRequest{EntryID: "inflight-id", Parameters: prodParams})
			uriProdLeaderCh := startAsync(ImportRequest{URI: "https://storage.example/inflight", Parameters: prodParams})
			uriStagingLeaderCh := startAsync(ImportRequest{URI: "https://storage.example/inflight", Parameters: stagingParams})
			otherEntryProdLeaderCh := startAsync(ImportRequest{EntryID: "other-inflight-id", Parameters: prodParams})
			for range 4 {
				<-startedAll
			}

			entryWaiterCh := startAsync(ImportRequest{EntryID: "inflight-id", Parameters: prodParams})
			synctest.Wait()

			_, err := manager.Save(context.Background(), SaveRequest{
				InspectionID:   localInspID,
				ConflictPolicy: ConflictPolicyOverwrite,
				Parameters:     prodParams,
			}, nil)
			if err != nil {
				t.Fatalf("Save(overwrite) failed: %v", err)
			}

			close(releaseFirst)
			entryLeaderOut := <-entryLeaderCh
			uriProdLeaderOut := <-uriProdLeaderCh
			uriStagingLeaderOut := <-uriStagingLeaderCh
			otherEntryProdLeaderOut := <-otherEntryProdLeaderCh
			entryWaiterOut := <-entryWaiterCh

			uriProdAfter, uriProdAfterErr := manager.Import(context.Background(), ImportRequest{
				URI:        "https://storage.example/inflight",
				Parameters: prodParams,
			}, nil)
			uriStagingAfter, uriStagingAfterErr := manager.Import(context.Background(), ImportRequest{
				URI:        "https://storage.example/inflight",
				Parameters: stagingParams,
			}, nil)
			otherEntryProdAfter, otherEntryProdAfterErr := manager.Import(context.Background(), ImportRequest{
				EntryID:    "other-inflight-id",
				Parameters: prodParams,
			}, nil)

			if err := errors.Join(
				entryLeaderOut.err,
				uriProdLeaderOut.err,
				uriStagingLeaderOut.err,
				otherEntryProdLeaderOut.err,
				entryWaiterOut.err,
				uriProdAfterErr,
				uriStagingAfterErr,
				otherEntryProdAfterErr,
			); err != nil {
				t.Fatalf("unexpected Import() error: %v", err)
			}
			if entryWaiterOut.res.InspectionID == entryLeaderOut.res.InspectionID {
				t.Errorf("expected waiter after skipCache to re-download fresh inspection, got same ID %q", entryWaiterOut.res.InspectionID)
			}
			if uriProdAfter.InspectionID == uriProdLeaderOut.res.InspectionID {
				t.Errorf("expected matching-params URI import after skipCache to re-download, got same ID %q", uriProdAfter.InspectionID)
			}
			if diff := cmp.Diff(uriStagingLeaderOut.res, uriStagingAfter); diff != "" {
				t.Errorf("different-params URI flight should remain cached (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(otherEntryProdLeaderOut.res, otherEntryProdAfter); diff != "" {
				t.Errorf("different-entry same-params flight should remain cached (-want +got):\n%s", diff)
			}
			wantCounts := map[string]int32{
				"inflight-id|prod":                         2,
				"https://storage.example/inflight|prod":    2,
				"https://storage.example/inflight|staging": 1,
				"other-inflight-id|prod":                   1,
			}
			for tag, wantCount := range wantCounts {
				rawCount, ok := downloadsByTag.Load(tag)
				if !ok {
					t.Fatalf("missing download count for %q", tag)
				}
				if gotCount := rawCount.(*atomic.Int32).Load(); gotCount != wantCount {
					t.Errorf("download count for %q = %d, want %d", tag, gotCount, wantCount)
				}
			}
		})
	})
}

// TestManager_Import_ConcurrentRace exercises concurrent imports, cancellations, and overwrite invalidations under -race.
func TestManager_Import_ConcurrentRace(t *testing.T) {
	rounds, workers := 8, 16
	if testing.Short() {
		rounds, workers = 2, 6
	}

	validArchive := createTestKHIBytes(t, "Race-Cluster", "race-cluster.khi")
	var downloadsByTarget sync.Map
	provider := &stubProvider{
		info: ProviderInfo{Capabilities: Capabilities{
			CanImport:         true,
			CanSave:           true,
			SupportsOverwrite: true,
			SupportsURILookup: true,
		}},
		downloadFn: func(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error) {
			if err := onProgress(TransferProgress{ProgressPercentage: 50, Message: "Downloading"}); err != nil {
				return nil, err
			}
			// EntryID and URI are mutually exclusive so their concatenation uniquely identifies the target.
			target := req.EntryID + req.URI
			val, _ := downloadsByTarget.LoadOrStore(target, &atomic.Int32{})
			val.(*atomic.Int32).Add(1)
			_, err := dest.Write(validArchive)
			return &Entry{ID: target, Name: target + ".khi", Kind: EntryKindInspectionFile}, err
		},
		uploadFn: func(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error) {
			return &UploadResult{
				Entry:       Entry{ID: req.FolderID, Name: req.FileName, Kind: EntryKindInspectionFile},
				Overwritten: true,
			}, nil
		},
	}
	manager, server, _ := newTestManager(t, provider, false)
	localInspID := registerTestFileInspection(t, server, manager.dataDir, "local-race", "LocalRace", validArchive)

	for round := range rounds {
		runImportConcurrentRaceRound(t, manager, server, localInspID, round, workers, &downloadsByTarget)
	}
	assertNoTempFilesRemain(t, manager.dataDir)
}

func runImportConcurrentRaceRound(
	t *testing.T,
	manager *Manager,
	server *coreinspection.InspectionTaskServer,
	localInspID string,
	round int,
	workers int,
	downloadsByTarget *sync.Map,
) {
	t.Helper()
	sharedID := fmt.Sprintf("shared-%d", round)
	cancelID := fmt.Sprintf("cancel-%d", round)
	overwriteID := fmt.Sprintf("overwrite-%d", round)
	uriTarget := fmt.Sprintf("https://storage.example/race-%d", round)

	startGate := make(chan struct{})
	sharedResults := make([]*ImportResult, workers)
	sharedErrs := make([]error, workers)
	cancelSteadyResults := make([]*ImportResult, workers)
	cancelSteadyErrs := make([]error, workers)
	cancelAbortedErrs := make([]error, workers)
	overwriteResults := make([]*ImportResult, workers)
	overwriteErrs := make([]error, workers)
	overwriteReqs := [2]ImportRequest{
		{EntryID: overwriteID},
		{URI: uriTarget},
	}
	noopProgress := func(TransferProgress) error { return nil }
	var wg sync.WaitGroup

	for w := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startGate
			sharedResults[idx], sharedErrs[idx] = manager.Import(context.Background(), ImportRequest{
				EntryID:    sharedID,
				Parameters: map[string]string{"round": fmt.Sprintf("%d", round)},
			}, noopProgress)
		}(w)

		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startGate
			cancelSteadyResults[idx], cancelSteadyErrs[idx] = manager.Import(context.Background(), ImportRequest{
				EntryID: cancelID,
			}, noopProgress)
		}(w)

		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cancelCtx, cancel := context.WithCancel(context.Background())
			defer cancel()
			<-startGate
			go cancel()
			_, cancelAbortedErrs[idx] = manager.Import(cancelCtx, ImportRequest{
				EntryID: cancelID,
			}, noopProgress)
		}(w)

		wg.Add(1)
		go func(idx int, req ImportRequest) {
			defer wg.Done()
			<-startGate
			overwriteResults[idx], overwriteErrs[idx] = manager.Import(context.Background(), req, noopProgress)
		}(w, overwriteReqs[w%2])
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		<-startGate
		_, _ = manager.Save(context.Background(), SaveRequest{
			InspectionID:   localInspID,
			FolderID:       overwriteID,
			ConflictPolicy: ConflictPolicyOverwrite,
		}, nil)
	}()

	close(startGate)
	wg.Wait()

	for w := range workers {
		if sharedErrs[w] != nil {
			t.Fatalf("round %d worker %d shared Import() error: %v", round, w, sharedErrs[w])
		}
		if sharedResults[w].InspectionID != sharedResults[0].InspectionID {
			t.Errorf("round %d worker %d InspectionID = %q, want %q", round, w, sharedResults[w].InspectionID, sharedResults[0].InspectionID)
		}
		if cancelSteadyErrs[w] != nil {
			t.Fatalf("round %d worker %d cancel-race steady Import() error: %v", round, w, cancelSteadyErrs[w])
		}
		if server.GetInspection(cancelSteadyResults[w].InspectionID) == nil {
			t.Errorf("round %d worker %d missing registered cancel-race inspection %q", round, w, cancelSteadyResults[w].InspectionID)
		}
		if cancelAbortedErrs[w] != nil && !errors.Is(cancelAbortedErrs[w], context.Canceled) {
			t.Errorf("round %d worker %d canceling Import() error = %v, want nil or context.Canceled", round, w, cancelAbortedErrs[w])
		}
		if overwriteErrs[w] != nil {
			t.Fatalf("round %d worker %d overwrite Import() error: %v", round, w, overwriteErrs[w])
		}
		if server.GetInspection(overwriteResults[w].InspectionID) == nil {
			t.Errorf("round %d worker %d missing registered inspection %q", round, w, overwriteResults[w].InspectionID)
		}
	}
	rawCount, ok := downloadsByTarget.Load(sharedID)
	if !ok {
		t.Fatalf("round %d missing download counter for %q", round, sharedID)
	}
	if got := rawCount.(*atomic.Int32).Load(); got != 1 {
		t.Errorf("round %d shared download count = %d, want 1", round, got)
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
