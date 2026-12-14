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
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
)

type fakeDriveClient struct {
	mu               sync.Mutex
	files            map[string]*DriveFile
	contents         map[string][]byte
	listResults      []*DriveListResult
	listResultByName map[string][]*DriveFile
	listErr          error
	listErrAfter     int
	downloadErr      error
	createErr        error
	updateErr        error
	recordedLists    []DriveListParams
	recordedCreate   *DriveUploadParams
	recordedUpdate   *DriveUploadParams
	uploadedBytes    []byte
	reportUploadProg bool
	uploadProgBytes  int64
}

func (c *fakeDriveClient) GetFile(_ context.Context, fileID string) (*DriveFile, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if file, ok := c.files[fileID]; ok {
		return file, nil
	}
	return nil, remotestorage.ErrNotFound
}

func (c *fakeDriveClient) ListFiles(_ context.Context, params DriveListParams) (*DriveListResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.recordedLists = append(c.recordedLists, params)
	if c.listErr != nil && len(c.recordedLists) > c.listErrAfter {
		return nil, c.listErr
	}
	if len(c.listResults) > 0 {
		res := c.listResults[0]
		c.listResults = c.listResults[1:]
		return res, nil
	}
	if len(c.listResultByName) > 0 {
		if strings.Contains(params.Query, "name = '") {
			for fileName, matched := range c.listResultByName {
				if strings.Contains(params.Query, "name = '"+escapeDriveQueryLiteral(fileName)+"'") {
					return &DriveListResult{
						Files: matched,
					}, nil
				}
			}
			return &DriveListResult{}, nil
		}
		var all []*DriveFile
		for _, matched := range c.listResultByName {
			all = append(all, matched...)
		}
		return &DriveListResult{
			Files: all,
		}, nil
	}
	return &DriveListResult{}, nil
}

func (c *fakeDriveClient) DownloadFile(_ context.Context, fileID string) (io.ReadCloser, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.downloadErr != nil {
		return nil, c.downloadErr
	}
	data, ok := c.contents[fileID]
	if !ok {
		return nil, remotestorage.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (c *fakeDriveClient) CreateFile(ctx context.Context, params DriveUploadParams) (*DriveFile, error) {
	return c.handleUpload(ctx, params, false)
}

func (c *fakeDriveClient) UpdateFile(ctx context.Context, params DriveUploadParams) (*DriveFile, error) {
	return c.handleUpload(ctx, params, true)
}

func (c *fakeDriveClient) handleUpload(ctx context.Context, params DriveUploadParams, isUpdate bool) (*DriveFile, error) {
	data, readErr := io.ReadAll(params.Body)
	if readErr != nil {
		return nil, readErr
	}
	if c.reportUploadProg && params.OnProgress != nil {
		reported := c.uploadProgBytes
		if reported <= 0 {
			reported = int64(len(data))
		}
		params.OnProgress(reported, int64(len(data)))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.uploadedBytes = data
	copyParams := params
	copyParams.Body = nil
	copyParams.OnProgress = nil
	if isUpdate {
		c.recordedUpdate = &copyParams
		if c.updateErr != nil {
			return nil, c.updateErr
		}
		return &DriveFile{
			ID:          params.FileID,
			Name:        params.Name,
			MimeType:    defaultArchiveMimeType,
			SizeBytes:   int64(len(data)),
			WebViewLink: "https://drive.google.com/file/d/" + params.FileID + "/view",
			Parents:     []string{params.ParentFolderID},
		}, nil
	}

	c.recordedCreate = &copyParams
	if c.createErr != nil {
		return nil, c.createErr
	}
	return &DriveFile{
		ID:          "created-file-id",
		Name:        params.Name,
		MimeType:    defaultArchiveMimeType,
		SizeBytes:   0,
		WebViewLink: "https://drive.google.com/file/d/created-file-id/view",
	}, nil
}

type fakeClientFactory struct {
	client DriveClient
	err    error
}

func (f *fakeClientFactory) NewClient(_ context.Context) (DriveClient, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.client, nil
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write(_ []byte) (int, error) {
	return 0, w.err
}

// TestNewProvider_PanicsOnMissingDependencies verifies fail-fast panics when RootResolver or ClientFactory is nil.
func TestNewProvider_PanicsOnMissingDependencies(t *testing.T) {
	testCases := []struct {
		name string
		cfg  Config
	}{
		// Panics when RootResolver is nil.
		{
			name: "missing RootResolver",
			cfg: Config{
				ClientFactory: &fakeClientFactory{},
			},
		},
		// Panics when ClientFactory is nil.
		{
			name: "missing ClientFactory",
			cfg: Config{
				RootResolver: NewStaticRootFolderResolver("root-1"),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Fatalf("NewProvider() did not panic for %s", tc.name)
				}
			}()

			got := NewProvider(tc.cfg)
			t.Fatalf("NewProvider() unexpectedly returned %+v", got)
		})
	}
}

// TestProvider_Info verifies metadata defaults, read-write vs read-only capabilities, and defensive ParameterSpecs copies.
func TestProvider_Info(t *testing.T) {
	testCases := []struct {
		name string
		cfg  Config
		want remotestorage.ProviderInfo
	}{
		// Advertises read-write capabilities and default display metadata when optional config fields are omitted.
		{
			name: "read-write defaults",
			cfg: Config{
				RootResolver:  NewStaticRootFolderResolver("root-1"),
				ClientFactory: &fakeClientFactory{},
			},
			want: remotestorage.ProviderInfo{
				DisplayName: defaultDisplayName,
				Description: defaultDescription,
				Icon:        defaultIcon,
				Capabilities: remotestorage.Capabilities{
					CanList:           true,
					CanImport:         true,
					CanSave:           true,
					SupportsFolders:   true,
					SupportsOverwrite: true,
					SupportsURILookup: false,
				},
			},
		},
		// Disables CanSave and SupportsOverwrite in read-only mode while preserving custom metadata, icon, and ParameterSpecs.
		{
			name: "read-only custom metadata and parameter specs",
			cfg: Config{
				DisplayName:   "  Team Archives  ",
				Description:   "  Read-only Google Drive mirror  ",
				Icon:          "  assets/icons/custom_drive.svg  ",
				ReadOnly:      true,
				RootResolver:  NewStaticRootFolderResolver("root-1"),
				ClientFactory: &fakeClientFactory{},
				ParameterSpecs: []remotestorage.ParameterSpec{
					{
						Key:      "folder_alias",
						Label:    "Folder Alias",
						Required: true,
					},
				},
			},
			want: remotestorage.ProviderInfo{
				DisplayName: "Team Archives",
				Description: "Read-only Google Drive mirror",
				Icon:        "assets/icons/custom_drive.svg",
				Capabilities: remotestorage.Capabilities{
					CanList:           true,
					CanImport:         true,
					CanSave:           false,
					SupportsFolders:   true,
					SupportsOverwrite: false,
					SupportsURILookup: false,
				},
				ParameterSpecs: []remotestorage.ParameterSpec{
					{
						Key:      "folder_alias",
						Label:    "Folder Alias",
						Required: true,
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			provider := NewProvider(tc.cfg)

			got := provider.Info()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Info() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestProvider_ListEntries verifies Drive query escaping, pagination clamping, filtering, deterministic folder-first sorting, and breadcrumbs.
func TestProvider_ListEntries(t *testing.T) {
	modified := time.Date(2026, 4, 20, 8, 0, 0, 0, time.UTC)

	testCases := []struct {
		name          string
		req           remotestorage.ListRequest
		files         map[string]*DriveFile
		listResult    *DriveListResult
		want          *remotestorage.ListResult
		wantDriveQ    string
		wantPageSize  int64
		wantPageToken string
	}{
		// Lists root folder with default page size, filters out non-.khi and trashed items, and sorts folders before files.
		{
			name: "lists root filtering non-khi and sorting folders first",
			req: remotestorage.ListRequest{
				PageSize: 0,
			},
			files: map[string]*DriveFile{
				"root-1": {
					ID:          "root-1",
					Name:        "Archives Root",
					MimeType:    driveFolderMimeType,
					WebViewLink: "https://drive.google.com/drive/folders/root-1",
				},
			},
			listResult: &DriveListResult{
				NextPageToken: "next-tok",
				Files: []*DriveFile{
					{
						ID:           "f-upper",
						Name:         "beta.KHI",
						MimeType:     defaultArchiveMimeType,
						SizeBytes:    200,
						ModifiedTime: modified,
						WebViewLink:  "https://drive.google.com/file/d/f-upper/view",
						Parents:      []string{"root-1"},
					},
					{
						ID:       "f-ignored",
						Name:     "notes.txt",
						MimeType: "text/plain",
						Parents:  []string{"root-1"},
					},
					{
						ID:       "f-false-positive",
						Name:     "backup.khi.bak",
						MimeType: defaultArchiveMimeType,
						Parents:  []string{"root-1"},
					},
					{
						ID:       "f-trashed",
						Name:     "old.khi",
						MimeType: defaultArchiveMimeType,
						Trashed:  true,
						Parents:  []string{"root-1"},
					},
					{
						ID:        "d-zeta",
						Name:      "zeta",
						MimeType:  driveFolderMimeType,
						SizeBytes: 99,
						Parents:   []string{"root-1"},
					},
					{
						ID:       "d-alpha",
						Name:     "Alpha",
						MimeType: driveFolderMimeType,
					},
					{
						ID:        "f-alpha-2",
						Name:      "alpha.khi",
						MimeType:  defaultArchiveMimeType,
						SizeBytes: 100,
					},
					{
						ID:        "f-alpha-1",
						Name:      "Alpha.khi",
						MimeType:  defaultArchiveMimeType,
						SizeBytes: 100,
					},
					{
						ID:        "f-alpha-0",
						Name:      "Alpha.khi",
						MimeType:  defaultArchiveMimeType,
						SizeBytes: 100,
					},
				},
			},
			want: &remotestorage.ListResult{
				CurrentFolderID:     "root-1",
				CurrentFolderName:   "Archives Root",
				CurrentFolderWebURL: "https://drive.google.com/drive/folders/root-1",
				RootFolderID:        "root-1",
				Breadcrumbs: []remotestorage.Breadcrumb{
					{FolderID: "root-1", Name: "Archives Root"},
				},
				Entries: []remotestorage.Entry{
					{
						ID:             "d-alpha",
						Name:           "Alpha",
						Kind:           remotestorage.EntryKindFolder,
						SizeBytes:      0,
						ParentFolderID: "root-1",
					},
					{
						ID:             "d-zeta",
						Name:           "zeta",
						Kind:           remotestorage.EntryKindFolder,
						SizeBytes:      0,
						ParentFolderID: "root-1",
					},
					{
						ID:             "f-alpha-0",
						Name:           "Alpha.khi",
						Kind:           remotestorage.EntryKindInspectionFile,
						SizeBytes:      100,
						ParentFolderID: "root-1",
					},
					{
						ID:             "f-alpha-1",
						Name:           "Alpha.khi",
						Kind:           remotestorage.EntryKindInspectionFile,
						SizeBytes:      100,
						ParentFolderID: "root-1",
					},
					{
						ID:             "f-alpha-2",
						Name:           "alpha.khi",
						Kind:           remotestorage.EntryKindInspectionFile,
						SizeBytes:      100,
						ParentFolderID: "root-1",
					},
					{
						ID:             "f-upper",
						Name:           "beta.KHI",
						Kind:           remotestorage.EntryKindInspectionFile,
						SizeBytes:      200,
						ModifiedTime:   modified,
						WebURL:         "https://drive.google.com/file/d/f-upper/view",
						ParentFolderID: "root-1",
					},
				},
				NextPageToken: "next-tok",
			},
			wantDriveQ:   `'root-1' in parents and trashed = false and (mimeType = 'application/vnd.google-apps.folder' or name contains '.khi')`,
			wantPageSize: defaultListPageSize,
		},
		// Escapes single quotes and backslashes in search query, clamps PageSize above 1000, and populates subfolder breadcrumbs.
		{
			name: "lists nested folder with escaped search query and clamped page size",
			req: remotestorage.ListRequest{
				FolderID:  "sub-1",
				Query:     `  team's\prod  `,
				PageSize:  5000,
				PageToken: "cursor-1",
			},
			files: map[string]*DriveFile{
				"root-1": {
					ID:       "root-1",
					Name:     "Root",
					MimeType: driveFolderMimeType,
				},
				"sub-1": {
					ID:          "sub-1",
					Name:        "",
					MimeType:    driveFolderMimeType,
					WebViewLink: "https://drive.google.com/drive/folders/sub-1",
					Parents:     []string{"root-1"},
				},
			},
			listResult: &DriveListResult{
				Files: []*DriveFile{
					{
						ID:       "match-1",
						Name:     `Team's\Prod-Cluster.khi`,
						MimeType: defaultArchiveMimeType,
						Parents:  []string{"sub-1"},
					},
					{
						ID:       "non-match",
						Name:     "unrelated.khi",
						MimeType: defaultArchiveMimeType,
						Parents:  []string{"sub-1"},
					},
				},
			},
			want: &remotestorage.ListResult{
				CurrentFolderID:     "sub-1",
				CurrentFolderName:   "sub-1",
				CurrentFolderWebURL: "https://drive.google.com/drive/folders/sub-1",
				RootFolderID:        "root-1",
				Breadcrumbs: []remotestorage.Breadcrumb{
					{FolderID: "root-1", Name: "Root"},
					{FolderID: "sub-1", Name: "sub-1"},
				},
				Entries: []remotestorage.Entry{
					{
						ID:             "match-1",
						Name:           `Team's\Prod-Cluster.khi`,
						Kind:           remotestorage.EntryKindInspectionFile,
						ParentFolderID: "sub-1",
					},
				},
			},
			wantDriveQ:    `'sub-1' in parents and trashed = false and (mimeType = 'application/vnd.google-apps.folder' or name contains '.khi') and name contains 'team\'s\\prod'`,
			wantPageSize:  maxListPageSize,
			wantPageToken: "cursor-1",
		},
		// Preserves explicit positive PageSize within the Drive API maximum.
		{
			name: "honors explicit page size within range",
			req: remotestorage.ListRequest{
				PageSize: 42,
			},
			files: map[string]*DriveFile{
				"root-1": {
					ID:       "root-1",
					Name:     "Root",
					MimeType: driveFolderMimeType,
				},
			},
			listResult: &DriveListResult{},
			want: &remotestorage.ListResult{
				CurrentFolderID:   "root-1",
				CurrentFolderName: "Root",
				RootFolderID:      "root-1",
				Breadcrumbs: []remotestorage.Breadcrumb{
					{FolderID: "root-1", Name: "Root"},
				},
				Entries: []remotestorage.Entry{},
			},
			wantDriveQ:   `'root-1' in parents and trashed = false and (mimeType = 'application/vnd.google-apps.folder' or name contains '.khi')`,
			wantPageSize: 42,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeDriveClient{
				files:       tc.files,
				listResults: []*DriveListResult{tc.listResult},
			}
			provider := NewProvider(Config{
				RootResolver:  NewStaticRootFolderResolver("root-1"),
				ClientFactory: &fakeClientFactory{client: client},
			})

			got, err := provider.ListEntries(context.Background(), tc.req)

			if err != nil {
				t.Fatalf("ListEntries() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ListEntries() mismatch (-want +got):\n%s", diff)
			}
			if len(client.recordedLists) != 1 {
				t.Fatalf("recordedLists len = %d, want 1", len(client.recordedLists))
			}
			gotParams := client.recordedLists[0]
			if gotParams.Query != tc.wantDriveQ {
				t.Errorf("Drive query = %q, want %q", gotParams.Query, tc.wantDriveQ)
			}
			if gotParams.OrderBy != "folder,name" {
				t.Errorf("OrderBy = %q, want %q", gotParams.OrderBy, "folder,name")
			}
			if gotParams.PageSize != tc.wantPageSize {
				t.Errorf("PageSize = %d, want %d", gotParams.PageSize, tc.wantPageSize)
			}
			if gotParams.PageToken != tc.wantPageToken {
				t.Errorf("PageToken = %q, want %q", gotParams.PageToken, tc.wantPageToken)
			}
		})
	}
}

// TestProvider_ListEntries_Errors verifies error propagation from client creation, root resolution, confinement, and listing.
func TestProvider_ListEntries_Errors(t *testing.T) {
	testCases := []struct {
		name       string
		factoryErr error
		files      map[string]*DriveFile
		listErr    error
		folderID   string
		wantErr    error
	}{
		// Propagates DriveClientFactory errors.
		{
			name:       "client factory error",
			factoryErr: remotestorage.ErrUnauthenticated,
			wantErr:    remotestorage.ErrUnauthenticated,
		},
		// Propagates root lookup failure.
		{
			name:    "missing root folder",
			files:   map[string]*DriveFile{},
			wantErr: remotestorage.ErrNotFound,
		},
		// Rejects out-of-scope target folder with ErrOutOfScope.
		{
			name: "out-of-scope folder rejected",
			files: map[string]*DriveFile{
				"root-1": {
					ID:       "root-1",
					Name:     "Root",
					MimeType: driveFolderMimeType,
				},
				"other-folder": {
					ID:       "other-folder",
					Name:     "Other",
					MimeType: driveFolderMimeType,
				},
			},
			folderID: "other-folder",
			wantErr:  remotestorage.ErrOutOfScope,
		},
		// Propagates Drive ListFiles errors.
		{
			name: "ListFiles error propagated",
			files: map[string]*DriveFile{
				"root-1": {
					ID:       "root-1",
					Name:     "Root",
					MimeType: driveFolderMimeType,
				},
			},
			listErr: remotestorage.ErrPermissionDenied,
			wantErr: remotestorage.ErrPermissionDenied,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeDriveClient{
				files:   tc.files,
				listErr: tc.listErr,
			}
			provider := NewProvider(Config{
				RootResolver: NewStaticRootFolderResolver("root-1"),
				ClientFactory: &fakeClientFactory{
					client: client,
					err:    tc.factoryErr,
				},
			})

			_, err := provider.ListEntries(context.Background(), remotestorage.ListRequest{
				FolderID: tc.folderID,
			})

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ListEntries() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

// TestProvider_DownloadEntry verifies downloading by EntryID, throttled progress reporting, and zero-size fallback.
func TestProvider_DownloadEntry(t *testing.T) {
	largePayload := bytes.Repeat([]byte("K"), 600*1024)
	testCases := []struct {
		name             string
		req              remotestorage.DownloadRequest
		fileSizeMeta     int64
		payload          []byte
		withProgress     bool
		wantEntry        *remotestorage.Entry
		wantMinCallbacks int
		wantMaxCallbacks int
	}{
		// Downloads by EntryID with throttled progress updates on a multi-chunk stream.
		{
			name: "downloads by EntryID with throttled progress",
			req: remotestorage.DownloadRequest{
				EntryID: "file-1",
			},
			fileSizeMeta: int64(len(largePayload)),
			payload:      largePayload,
			withProgress: true,
			wantEntry: &remotestorage.Entry{
				ID:             "file-1",
				Name:           "cluster.khi",
				Kind:           remotestorage.EntryKindInspectionFile,
				SizeBytes:      int64(len(largePayload)),
				WebURL:         "https://drive.google.com/file/d/file-1/view",
				ParentFolderID: "root-1",
			},
			wantMinCallbacks: 3,
			wantMaxCallbacks: 5,
		},
		// Tolerates nil onProgress and fills SizeBytes from transferred byte count when metadata size is zero.
		{
			name: "downloads by EntryID with nil progress and unknown metadata size",
			req: remotestorage.DownloadRequest{
				EntryID: "  file-1  ",
			},
			fileSizeMeta: 0,
			payload:      []byte("small-khi"),
			withProgress: false,
			wantEntry: &remotestorage.Entry{
				ID:             "file-1",
				Name:           "cluster.khi",
				Kind:           remotestorage.EntryKindInspectionFile,
				SizeBytes:      9,
				WebURL:         "https://drive.google.com/file/d/file-1/view",
				ParentFolderID: "root-1",
			},
		},
		// Reports 0% during unknown-size download and 100% with inferred TotalBytes upon completion.
		{
			name: "downloads with unknown metadata size and progress callback",
			req: remotestorage.DownloadRequest{
				EntryID: "file-1",
			},
			fileSizeMeta: 0,
			payload:      []byte("unknown-size-khi"),
			withProgress: true,
			wantEntry: &remotestorage.Entry{
				ID:             "file-1",
				Name:           "cluster.khi",
				Kind:           remotestorage.EntryKindInspectionFile,
				SizeBytes:      16,
				WebURL:         "https://drive.google.com/file/d/file-1/view",
				ParentFolderID: "root-1",
			},
			wantMinCallbacks: 2,
			wantMaxCallbacks: 2,
		},
		// Reports 100% completion even for a zero-byte file with unknown metadata size.
		{
			name: "downloads zero-byte file and reports completion",
			req: remotestorage.DownloadRequest{
				EntryID: "file-1",
			},
			fileSizeMeta: 0,
			payload:      []byte{},
			withProgress: true,
			wantEntry: &remotestorage.Entry{
				ID:             "file-1",
				Name:           "cluster.khi",
				Kind:           remotestorage.EntryKindInspectionFile,
				SizeBytes:      0,
				WebURL:         "https://drive.google.com/file/d/file-1/view",
				ParentFolderID: "root-1",
			},
			wantMinCallbacks: 1,
			wantMaxCallbacks: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeDriveClient{
				files: map[string]*DriveFile{
					"root-1": {
						ID:       "root-1",
						Name:     "Root",
						MimeType: driveFolderMimeType,
					},
					"file-1": {
						ID:          "file-1",
						Name:        "cluster.khi",
						MimeType:    defaultArchiveMimeType,
						SizeBytes:   tc.fileSizeMeta,
						WebViewLink: "https://drive.google.com/file/d/file-1/view",
						Parents:     []string{"root-1"},
					},
				},
				contents: map[string][]byte{
					"file-1": tc.payload,
				},
			}
			provider := NewProvider(Config{
				RootResolver:  NewStaticRootFolderResolver("root-1"),
				ClientFactory: &fakeClientFactory{client: client},
			})

			var (
				dest       bytes.Buffer
				updates    []remotestorage.TransferProgress
				onProgress remotestorage.ProgressFunc
			)
			if tc.withProgress {
				onProgress = func(progress remotestorage.TransferProgress) error {
					updates = append(updates, progress)
					return nil
				}
			}

			gotEntry, err := provider.DownloadEntry(context.Background(), tc.req, &dest, onProgress)

			if err != nil {
				t.Fatalf("DownloadEntry() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.wantEntry, gotEntry); diff != "" {
				t.Errorf("DownloadEntry() entry mismatch (-want +got):\n%s", diff)
			}
			if !bytes.Equal(dest.Bytes(), tc.payload) {
				t.Errorf("downloaded payload length = %d, want %d", dest.Len(), len(tc.payload))
			}
			if tc.withProgress {
				if len(updates) < tc.wantMinCallbacks || len(updates) > tc.wantMaxCallbacks {
					t.Fatalf("progress updates count = %d, want in [%d, %d]", len(updates), tc.wantMinCallbacks, tc.wantMaxCallbacks)
				}
				if len(updates) > 1 {
					first := updates[0]
					wantFirstPct := 0.0
					if tc.fileSizeMeta > 0 {
						wantFirstPct = (float64(first.BytesTransferred) / float64(tc.fileSizeMeta)) * 100
					}
					if first.ProgressPercentage != wantFirstPct {
						t.Errorf("first ProgressPercentage = %v, want %v", first.ProgressPercentage, wantFirstPct)
					}
				}
				last := updates[len(updates)-1]
				if last.ProgressPercentage != 100 {
					t.Errorf("final ProgressPercentage = %v, want 100", last.ProgressPercentage)
				}
				if last.BytesTransferred != int64(len(tc.payload)) {
					t.Errorf("final BytesTransferred = %d, want %d", last.BytesTransferred, len(tc.payload))
				}
				if last.TotalBytes != int64(len(tc.payload)) {
					t.Errorf("final TotalBytes = %d, want %d", last.TotalBytes, len(tc.payload))
				}
				if last.Message != "Downloaded cluster.khi" {
					t.Errorf("final Message = %q, want %q", last.Message, "Downloaded cluster.khi")
				}
			}
		})
	}
}

// TestProvider_DownloadEntry_Errors verifies request validation, confinement, cancellation, and progress/writer error handling.
func TestProvider_DownloadEntry_Errors(t *testing.T) {
	abortErr := errors.New("progress aborted")
	writeErr := errors.New("disk full")

	testCases := []struct {
		name        string
		req         remotestorage.DownloadRequest
		factoryErr  error
		downloadErr error
		files       map[string]*DriveFile
		cancelCtx   bool
		dest        io.Writer
		onProgress  remotestorage.ProgressFunc
		wantErr     error
	}{
		// Rejects download request when EntryID is empty.
		{
			name:    "missing entry ID",
			req:     remotestorage.DownloadRequest{},
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects download request specifying URI because Google Drive provider does not support URI lookup.
		{
			name: "URI lookup unsupported",
			req: remotestorage.DownloadRequest{
				URI: "https://drive.google.com/file/d/file-1/view",
			},
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Propagates client factory error.
		{
			name:       "client factory error",
			req:        remotestorage.DownloadRequest{EntryID: "file-1"},
			factoryErr: remotestorage.ErrUnauthenticated,
			wantErr:    remotestorage.ErrUnauthenticated,
		},
		// Propagates root lookup error.
		{
			name:    "missing root folder",
			req:     remotestorage.DownloadRequest{EntryID: "file-1"},
			files:   map[string]*DriveFile{},
			wantErr: remotestorage.ErrNotFound,
		},
		// Propagates missing file lookup error.
		{
			name: "missing target file",
			req:  remotestorage.DownloadRequest{EntryID: "missing"},
			files: map[string]*DriveFile{
				"root-1": {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
			},
			wantErr: remotestorage.ErrNotFound,
		},
		// Rejects trashed files with ErrNotFound.
		{
			name: "trashed file rejected",
			req:  remotestorage.DownloadRequest{EntryID: "trashed-1"},
			files: map[string]*DriveFile{
				"root-1":    {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
				"trashed-1": {ID: "trashed-1", Name: "old.khi", MimeType: defaultArchiveMimeType, Parents: []string{"root-1"}, Trashed: true},
			},
			wantErr: remotestorage.ErrNotFound,
		},
		// Rejects folders targeted for download with ErrInvalidArgument.
		{
			name: "folder target rejected",
			req:  remotestorage.DownloadRequest{EntryID: "sub-1"},
			files: map[string]*DriveFile{
				"root-1": {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
				"sub-1":  {ID: "sub-1", Name: "Sub", MimeType: driveFolderMimeType, Parents: []string{"root-1"}},
			},
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects files outside the configured root folder with ErrOutOfScope.
		{
			name: "out-of-scope file rejected",
			req:  remotestorage.DownloadRequest{EntryID: "outside-file"},
			files: map[string]*DriveFile{
				"root-1":       {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
				"outside-file": {ID: "outside-file", Name: "secret.khi", MimeType: defaultArchiveMimeType, Parents: []string{"other-root"}},
				"other-root":   {ID: "other-root", Name: "Other", MimeType: driveFolderMimeType},
			},
			wantErr: remotestorage.ErrOutOfScope,
		},
		// Honors already-canceled context before initiating download stream.
		{
			name: "canceled context stops download",
			req:  remotestorage.DownloadRequest{EntryID: "file-1"},
			files: map[string]*DriveFile{
				"root-1": {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
				"file-1": {ID: "file-1", Name: "a.khi", MimeType: defaultArchiveMimeType, SizeBytes: 4, Parents: []string{"root-1"}},
			},
			cancelCtx: true,
			wantErr:   context.Canceled,
		},
		// Propagates DownloadFile errors.
		{
			name: "DownloadFile error propagated",
			req:  remotestorage.DownloadRequest{EntryID: "file-1"},
			files: map[string]*DriveFile{
				"root-1": {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
				"file-1": {ID: "file-1", Name: "a.khi", MimeType: defaultArchiveMimeType, SizeBytes: 4, Parents: []string{"root-1"}},
			},
			downloadErr: remotestorage.ErrPermissionDenied,
			wantErr:     remotestorage.ErrPermissionDenied,
		},
		// Propagates destination io.Writer write errors.
		{
			name: "destination write error propagated",
			req:  remotestorage.DownloadRequest{EntryID: "file-1"},
			files: map[string]*DriveFile{
				"root-1": {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
				"file-1": {ID: "file-1", Name: "a.khi", MimeType: defaultArchiveMimeType, SizeBytes: 4, Parents: []string{"root-1"}},
			},
			dest:    failingWriter{err: writeErr},
			wantErr: writeErr,
		},
		// Aborts streaming when onProgress returns an error during write.
		{
			name: "onProgress error aborts download",
			req:  remotestorage.DownloadRequest{EntryID: "file-1"},
			files: map[string]*DriveFile{
				"root-1": {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
				"file-1": {ID: "file-1", Name: "a.khi", MimeType: defaultArchiveMimeType, SizeBytes: 4, Parents: []string{"root-1"}},
			},
			onProgress: func(_ remotestorage.TransferProgress) error {
				return abortErr
			},
			wantErr: abortErr,
		},
		// Propagates onProgress error returned on the final completion callback.
		{
			name: "onProgress error on finish propagated",
			req:  remotestorage.DownloadRequest{EntryID: "file-1"},
			files: map[string]*DriveFile{
				"root-1": {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
				"file-1": {ID: "file-1", Name: "a.khi", MimeType: defaultArchiveMimeType, SizeBytes: 4, Parents: []string{"root-1"}},
			},
			onProgress: func(progress remotestorage.TransferProgress) error {
				if progress.Message == "Downloaded a.khi" {
					return abortErr
				}
				return nil
			},
			wantErr: abortErr,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeDriveClient{
				files: tc.files,
				contents: map[string][]byte{
					"file-1":    []byte("data"),
					"trashed-1": []byte("trashed-data"),
				},
				downloadErr: tc.downloadErr,
			}
			provider := NewProvider(Config{
				RootResolver: NewStaticRootFolderResolver("root-1"),
				ClientFactory: &fakeClientFactory{
					client: client,
					err:    tc.factoryErr,
				},
			})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancelCtx {
				cancel()
			}
			dest := tc.dest
			if dest == nil {
				dest = &bytes.Buffer{}
			}

			_, err := provider.DownloadEntry(ctx, tc.req, dest, tc.onProgress)

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("DownloadEntry() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

// TestProvider_DownloadEntry_MidStreamCancel verifies context cancellation mid-download aborts writing promptly.
func TestProvider_DownloadEntry_MidStreamCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &fakeDriveClient{
		files: map[string]*DriveFile{
			"root-1": {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
			"file-1": {ID: "file-1", Name: "big.khi", MimeType: defaultArchiveMimeType, SizeBytes: 128 * 1024, Parents: []string{"root-1"}},
		},
		contents: map[string][]byte{
			"file-1": bytes.Repeat([]byte("Z"), 128*1024),
		},
	}
	provider := NewProvider(Config{
		RootResolver:  NewStaticRootFolderResolver("root-1"),
		ClientFactory: &fakeClientFactory{client: client},
	})
	var dest bytes.Buffer

	_, err := provider.DownloadEntry(ctx, remotestorage.DownloadRequest{EntryID: "file-1"}, &dest, func(_ remotestorage.TransferProgress) error {
		cancel()
		return nil
	})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("DownloadEntry() error = %v, want context.Canceled", err)
	}
}

// TestProvider_UploadEntry verifies creating new files, overwriting in place, and network progress reporting without Read shadowing.
func TestProvider_UploadEntry(t *testing.T) {
	testCases := []struct {
		name               string
		req                remotestorage.UploadRequest
		existingByName     map[string][]*DriveFile
		payload            []byte
		reportUploadProg   bool
		uploadProgBytes    int64
		want               *remotestorage.UploadResult
		wantCreatedName    string
		wantUpdatedID      string
		wantProgressBytes  []int64
		wantProgressStatus []float64
	}{
		// Creates a new file when only trashed, folder, or differently named distractors are returned, inferring SizeBytes from streamed bytes when TotalSizeBytes is zero.
		{
			name: "creates new file ignoring trashed folder and name distractors",
			req: remotestorage.UploadRequest{
				FileName:       "cluster.khi",
				TotalSizeBytes: 0,
				ConflictPolicy: remotestorage.ConflictPolicyFail,
			},
			existingByName: map[string][]*DriveFile{
				"cluster.khi": {
					{ID: "trashed-dup", Name: "cluster.khi", MimeType: defaultArchiveMimeType, Trashed: true},
					{ID: "folder-dup", Name: "cluster.khi", MimeType: driveFolderMimeType},
					{ID: "other-name", Name: "other.khi", MimeType: defaultArchiveMimeType},
				},
			},
			payload: []byte("khi-contents"),
			want: &remotestorage.UploadResult{
				Entry: remotestorage.Entry{
					ID:             "created-file-id",
					Name:           "cluster.khi",
					Kind:           remotestorage.EntryKindInspectionFile,
					SizeBytes:      12,
					WebURL:         "https://drive.google.com/file/d/created-file-id/view",
					ParentFolderID: "root-1",
				},
				Overwritten: false,
			},
			wantCreatedName:    "cluster.khi",
			wantProgressBytes:  []int64{12},
			wantProgressStatus: []float64{100},
		},
		// Overwrites an existing file in place and surfaces intermediate Drive OnProgress bytes below total payload size without Read shadowing.
		{
			name: "overwrites existing file in place",
			req: remotestorage.UploadRequest{
				FolderID:       "sub-1",
				FileName:       "cluster.khi",
				TotalSizeBytes: 10,
				ConflictPolicy: remotestorage.ConflictPolicyOverwrite,
			},
			existingByName: map[string][]*DriveFile{
				"cluster.khi": {
					{
						ID:       "existing-id",
						Name:     "cluster.khi",
						MimeType: defaultArchiveMimeType,
						Parents:  []string{"sub-1"},
					},
				},
			},
			payload:          []byte("new-binary"),
			reportUploadProg: true,
			uploadProgBytes:  4,
			want: &remotestorage.UploadResult{
				Entry: remotestorage.Entry{
					ID:             "existing-id",
					Name:           "cluster.khi",
					Kind:           remotestorage.EntryKindInspectionFile,
					SizeBytes:      10,
					WebURL:         "https://drive.google.com/file/d/existing-id/view",
					ParentFolderID: "sub-1",
				},
				Overwritten: true,
			},
			wantUpdatedID:      "existing-id",
			wantProgressBytes:  []int64{4, 10},
			wantProgressStatus: []float64{40, 100},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeDriveClient{
				files: map[string]*DriveFile{
					"root-1": {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
					"sub-1":  {ID: "sub-1", Name: "Sub", MimeType: driveFolderMimeType, Parents: []string{"root-1"}},
				},
				listResultByName: tc.existingByName,
				reportUploadProg: tc.reportUploadProg,
				uploadProgBytes:  tc.uploadProgBytes,
			}
			provider := NewProvider(Config{
				RootResolver:  NewStaticRootFolderResolver("root-1"),
				ClientFactory: &fakeClientFactory{client: client},
			})

			var gotBytes []int64
			var gotPercentages []float64
			onProgress := func(p remotestorage.TransferProgress) error {
				gotBytes = append(gotBytes, p.BytesTransferred)
				gotPercentages = append(gotPercentages, p.ProgressPercentage)
				return nil
			}

			got, err := provider.UploadEntry(context.Background(), tc.req, bytes.NewReader(tc.payload), onProgress)

			if err != nil {
				t.Fatalf("UploadEntry() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("UploadEntry() mismatch (-want +got):\n%s", diff)
			}
			if !bytes.Equal(client.uploadedBytes, tc.payload) {
				t.Errorf("uploaded payload = %q, want %q", string(client.uploadedBytes), string(tc.payload))
			}
			if diff := cmp.Diff(tc.wantProgressBytes, gotBytes); diff != "" {
				t.Errorf("progress bytes mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantProgressStatus, gotPercentages); diff != "" {
				t.Errorf("progress percentages mismatch (-want +got):\n%s", diff)
			}
			if tc.wantCreatedName != "" && (client.recordedCreate == nil || client.recordedCreate.Name != tc.wantCreatedName) {
				t.Errorf("recordedCreate = %+v, want Name %q", client.recordedCreate, tc.wantCreatedName)
			}
			if tc.wantUpdatedID != "" && (client.recordedUpdate == nil || client.recordedUpdate.FileID != tc.wantUpdatedID) {
				t.Errorf("recordedUpdate = %+v, want FileID %q", client.recordedUpdate, tc.wantUpdatedID)
			}
		})
	}
}

// TestProvider_UploadEntry_RenameDisambiguation verifies single-query bulk listing, pagination, distractor filtering, and empty-stem handling under ConflictPolicyRename.
func TestProvider_UploadEntry_RenameDisambiguation(t *testing.T) {
	occupiedUpTo99 := map[string][]*DriveFile{
		"cluster.khi": {{ID: "e0", Name: "cluster.khi", MimeType: defaultArchiveMimeType}},
	}
	for i := 1; i < maxRenameAttempts; i++ {
		name := formatDisambiguatedFileName("cluster.khi", i)
		occupiedUpTo99[name] = []*DriveFile{{ID: name, Name: name, MimeType: defaultArchiveMimeType}}
	}

	testCases := []struct {
		name            string
		fileName        string
		existingByName  map[string][]*DriveFile
		listResults     []*DriveListResult
		wantCreatedName string
		wantLists       []DriveListParams
	}{
		// Allocates the final allowed disambiguated filename at maxRenameAttempts using one bulk ListFiles query instead of per-attempt lookups.
		{
			name:            "maxRenameAttempts boundary in one bulk query",
			fileName:        "cluster.khi",
			existingByName:  occupiedUpTo99,
			wantCreatedName: "cluster (100).khi",
			wantLists: []DriveListParams{
				{
					Query:    "'sub-1' in parents and name = 'cluster.khi' and trashed = false and mimeType != 'application/vnd.google-apps.folder'",
					PageSize: 10,
				},
				{
					Query:    "'sub-1' in parents and trashed = false and mimeType != 'application/vnd.google-apps.folder' and name contains 'cluster'",
					PageSize: maxListPageSize,
				},
			},
		},
		// Follows NextPageToken across paginated bulk listings and ignores trashed or folder distractors when choosing the first free suffix.
		{
			name:     "paginated bulk listing ignores trashed and folder distractors",
			fileName: "cluster.khi",
			listResults: []*DriveListResult{
				{
					Files: []*DriveFile{{ID: "e0", Name: "cluster.khi", MimeType: defaultArchiveMimeType}},
				},
				{
					Files: []*DriveFile{
						{ID: "e1", Name: "cluster (1).khi", MimeType: defaultArchiveMimeType},
						{ID: "trashed-2", Name: "cluster (2).khi", MimeType: defaultArchiveMimeType, Trashed: true},
						{ID: "folder-2", Name: "cluster (2).khi", MimeType: driveFolderMimeType},
					},
					NextPageToken: "rename-page-2",
				},
				{
					Files: []*DriveFile{
						{ID: "e3", Name: "cluster (3).khi", MimeType: defaultArchiveMimeType},
					},
				},
			},
			wantCreatedName: "cluster (2).khi",
			wantLists: []DriveListParams{
				{
					Query:    "'sub-1' in parents and name = 'cluster.khi' and trashed = false and mimeType != 'application/vnd.google-apps.folder'",
					PageSize: 10,
				},
				{
					Query:    "'sub-1' in parents and trashed = false and mimeType != 'application/vnd.google-apps.folder' and name contains 'cluster'",
					PageSize: maxListPageSize,
				},
				{
					Query:     "'sub-1' in parents and trashed = false and mimeType != 'application/vnd.google-apps.folder' and name contains 'cluster'",
					PageSize:  maxListPageSize,
					PageToken: "rename-page-2",
				},
			},
		},
		// Omits the name contains clause when disambiguating an extension-only filename with an empty stem.
		{
			name:     "extension-only filename omits stem filter",
			fileName: ".khi",
			listResults: []*DriveListResult{
				{Files: []*DriveFile{{ID: "dot-0", Name: ".khi", MimeType: defaultArchiveMimeType}}},
				{Files: []*DriveFile{{ID: "dot-1", Name: " (1).khi", MimeType: defaultArchiveMimeType}}},
			},
			wantCreatedName: " (2).khi",
			wantLists: []DriveListParams{
				{
					Query:    "'sub-1' in parents and name = '.khi' and trashed = false and mimeType != 'application/vnd.google-apps.folder'",
					PageSize: 10,
				},
				{
					Query:    "'sub-1' in parents and trashed = false and mimeType != 'application/vnd.google-apps.folder'",
					PageSize: maxListPageSize,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeDriveClient{
				files: map[string]*DriveFile{
					"root-1": {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
					"sub-1":  {ID: "sub-1", Name: "Sub", MimeType: driveFolderMimeType, Parents: []string{"root-1"}},
				},
				listResults:      tc.listResults,
				listResultByName: tc.existingByName,
			}
			provider := NewProvider(Config{
				RootResolver:  NewStaticRootFolderResolver("root-1"),
				ClientFactory: &fakeClientFactory{client: client},
			})

			got, err := provider.UploadEntry(context.Background(), remotestorage.UploadRequest{
				FolderID:       "sub-1",
				FileName:       tc.fileName,
				TotalSizeBytes: 7,
				ConflictPolicy: remotestorage.ConflictPolicyRename,
			}, strings.NewReader("renamed"), nil)

			if err != nil {
				t.Fatalf("UploadEntry() unexpected error: %v", err)
			}
			if got.Entry.Name != tc.wantCreatedName {
				t.Errorf("UploadEntry().Entry.Name = %q, want %q", got.Entry.Name, tc.wantCreatedName)
			}
			if client.recordedCreate == nil || client.recordedCreate.Name != tc.wantCreatedName {
				t.Errorf("recordedCreate = %+v, want Name %q", client.recordedCreate, tc.wantCreatedName)
			}
			if diff := cmp.Diff(tc.wantLists, client.recordedLists); diff != "" {
				t.Errorf("ListFiles calls mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestProvider_UploadEntry_Errors verifies read-only rejection, conflict failures, confinement, rename exhaustion, and callback cancellation.
func TestProvider_UploadEntry_Errors(t *testing.T) {
	abortErr := errors.New("upload aborted by callback")
	allRenamedOccupied := map[string][]*DriveFile{
		"cluster.khi": {{ID: "e0", Name: "cluster.khi", MimeType: defaultArchiveMimeType}},
	}
	for i := 1; i <= maxRenameAttempts; i++ {
		name := formatDisambiguatedFileName("cluster.khi", i)
		allRenamedOccupied[name] = []*DriveFile{{ID: name, Name: name, MimeType: defaultArchiveMimeType}}
	}

	testCases := []struct {
		name             string
		readOnly         bool
		req              remotestorage.UploadRequest
		factoryErr       error
		listErr          error
		listErrAfter     int
		createErr        error
		existingByName   map[string][]*DriveFile
		files            map[string]*DriveFile
		cancelCtx        bool
		onProgress       remotestorage.ProgressFunc
		reportUploadProg bool
		uploadProgBytes  int64
		wantErr          error
	}{
		// Rejects uploads immediately when provider is configured in read-only mode.
		{
			name:     "read-only provider rejects upload",
			readOnly: true,
			req: remotestorage.UploadRequest{
				FileName: "cluster.khi",
			},
			wantErr: remotestorage.ErrReadOnly,
		},
		// Rejects blank filename with ErrInvalidArgument.
		{
			name: "blank filename rejected",
			req: remotestorage.UploadRequest{
				FileName: "   ",
			},
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects unknown conflict policy with ErrInvalidArgument.
		{
			name: "unsupported conflict policy rejected",
			req: remotestorage.UploadRequest{
				FileName:       "cluster.khi",
				ConflictPolicy: remotestorage.ConflictPolicy(99),
			},
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Propagates client factory errors.
		{
			name:       "client factory error",
			req:        remotestorage.UploadRequest{FileName: "cluster.khi"},
			factoryErr: remotestorage.ErrUnauthenticated,
			wantErr:    remotestorage.ErrUnauthenticated,
		},
		// Rejects upload into a folder outside the configured root with ErrOutOfScope.
		{
			name: "out-of-scope target folder rejected",
			req: remotestorage.UploadRequest{
				FolderID: "outside",
				FileName: "cluster.khi",
			},
			files: map[string]*DriveFile{
				"root-1":  {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
				"outside": {ID: "outside", Name: "Outside", MimeType: driveFolderMimeType},
			},
			wantErr: remotestorage.ErrOutOfScope,
		},
		// Rejects upload with ErrAlreadyExists when file exists under ConflictPolicyFail.
		{
			name: "existing file fails under ConflictPolicyFail",
			req: remotestorage.UploadRequest{
				FileName:       "cluster.khi",
				ConflictPolicy: remotestorage.ConflictPolicyFail,
			},
			existingByName: map[string][]*DriveFile{
				"cluster.khi": {{ID: "existing-1", Name: "cluster.khi", MimeType: defaultArchiveMimeType}},
			},
			wantErr: remotestorage.ErrAlreadyExists,
		},
		// Fails with ErrAlreadyExists when all ConflictPolicyRename disambiguation attempts are occupied.
		{
			name: "rename exhausts maximum attempts",
			req: remotestorage.UploadRequest{
				FileName:       "cluster.khi",
				ConflictPolicy: remotestorage.ConflictPolicyRename,
			},
			existingByName: allRenamedOccupied,
			wantErr:        remotestorage.ErrAlreadyExists,
		},
		// Propagates Drive ListFiles errors during conflict check.
		{
			name:    "conflict check ListFiles error propagated",
			req:     remotestorage.UploadRequest{FileName: "cluster.khi"},
			listErr: remotestorage.ErrPermissionDenied,
			wantErr: remotestorage.ErrPermissionDenied,
		},
		// Propagates Drive ListFiles errors during bulk rename candidate listing.
		{
			name: "rename candidate ListFiles error propagated",
			req: remotestorage.UploadRequest{
				FileName:       "cluster.khi",
				ConflictPolicy: remotestorage.ConflictPolicyRename,
			},
			existingByName: map[string][]*DriveFile{
				"cluster.khi": {{ID: "existing-1", Name: "cluster.khi", MimeType: defaultArchiveMimeType}},
			},
			listErr:      remotestorage.ErrPermissionDenied,
			listErrAfter: 1,
			wantErr:      remotestorage.ErrPermissionDenied,
		},
		// Propagates Drive CreateFile errors.
		{
			name:      "CreateFile error propagated",
			req:       remotestorage.UploadRequest{FileName: "cluster.khi"},
			createErr: remotestorage.ErrPermissionDenied,
			wantErr:   remotestorage.ErrPermissionDenied,
		},
		// Honors canceled context during upload streaming.
		{
			name:      "canceled context aborts upload",
			req:       remotestorage.UploadRequest{FileName: "cluster.khi", TotalSizeBytes: 8},
			cancelCtx: true,
			wantErr:   context.Canceled,
		},
		// Aborts upload via upload context cancellation when the first Drive OnProgress callback returns an error for bytes below total size.
		{
			name: "onProgress error on initial Drive OnProgress aborts upload",
			req:  remotestorage.UploadRequest{FileName: "cluster.khi", TotalSizeBytes: 8},
			onProgress: func(progress remotestorage.TransferProgress) error {
				if progress.BytesTransferred == 4 {
					return abortErr
				}
				return nil
			},
			reportUploadProg: true,
			uploadProgBytes:  4,
			wantErr:          abortErr,
		},
		// Aborts upload via upload context cancellation when Drive client OnProgress callback returns an error on a later chunk.
		{
			name: "onProgress error from Drive OnProgress cancels upload",
			req:  remotestorage.UploadRequest{FileName: "cluster.khi", TotalSizeBytes: progressMinStepBytes + 8},
			onProgress: func(progress remotestorage.TransferProgress) error {
				if progress.BytesTransferred > progressMinStepBytes {
					return abortErr
				}
				return nil
			},
			reportUploadProg: true,
			uploadProgBytes:  progressMinStepBytes + 8,
			wantErr:          abortErr,
		},
		// Propagates onProgress error returned during the final completion notification.
		{
			name: "onProgress error on finish propagated",
			req:  remotestorage.UploadRequest{FileName: "cluster.khi", TotalSizeBytes: 8},
			onProgress: func(progress remotestorage.TransferProgress) error {
				if progress.Message == "Uploaded cluster.khi" {
					return abortErr
				}
				return nil
			},
			wantErr: abortErr,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			files := tc.files
			if files == nil {
				files = map[string]*DriveFile{
					"root-1": {ID: "root-1", Name: "Root", MimeType: driveFolderMimeType},
				}
			}
			client := &fakeDriveClient{
				files:            files,
				listErr:          tc.listErr,
				listErrAfter:     tc.listErrAfter,
				createErr:        tc.createErr,
				listResultByName: tc.existingByName,
				reportUploadProg: tc.reportUploadProg,
				uploadProgBytes:  tc.uploadProgBytes,
			}
			provider := NewProvider(Config{
				ReadOnly:     tc.readOnly,
				RootResolver: NewStaticRootFolderResolver("root-1"),
				ClientFactory: &fakeClientFactory{
					client: client,
					err:    tc.factoryErr,
				},
			})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancelCtx {
				cancel()
			}

			_, err := provider.UploadEntry(ctx, tc.req, strings.NewReader("payload!"), tc.onProgress)

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("UploadEntry() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

// TestTransferProgressReporter_ProportionalStepAndDeduplication verifies large-file step scaling, exact-boundary reporting, and zero/duplicate suppression.
func TestTransferProgressReporter_ProportionalStepAndDeduplication(t *testing.T) {
	var reported []remotestorage.TransferProgress
	totalBytes := int64(50 * 1024 * 1024)
	stepBytes := totalBytes / progressStepsPerTransfer
	reporter := newTransferProgressReporter(totalBytes, "Uploading", "Uploaded", func(p remotestorage.TransferProgress) error {
		reported = append(reported, p)
		return nil
	})

	calls := []int64{0, 1024, 1024, 1024 + stepBytes - 1, 1024 + stepBytes}
	for _, transferred := range calls {
		if err := reporter.report(transferred); err != nil {
			t.Fatalf("report(%d) unexpected error: %v", transferred, err)
		}
	}
	if err := reporter.finish(totalBytes); err != nil {
		t.Fatalf("finish() unexpected error: %v", err)
	}

	want := []remotestorage.TransferProgress{
		{
			ProgressPercentage: (1024.0 / float64(totalBytes)) * 100,
			BytesTransferred:   1024,
			TotalBytes:         totalBytes,
			Message:            "Uploading",
		},
		{
			ProgressPercentage: (float64(1024+stepBytes) / float64(totalBytes)) * 100,
			BytesTransferred:   1024 + stepBytes,
			TotalBytes:         totalBytes,
			Message:            "Uploading",
		},
		{
			ProgressPercentage: 100,
			BytesTransferred:   totalBytes,
			TotalBytes:         totalBytes,
			Message:            "Uploaded",
		},
	}
	if diff := cmp.Diff(want, reported); diff != "" {
		t.Errorf("reported progress mismatch (-want +got):\n%s", diff)
	}
}

// TestEscapeDriveQueryLiteral verifies escaping of backslashes and single quotes for Google Drive v3 query strings.
func TestEscapeDriveQueryLiteral(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		// Leaves plain alphanumeric filenames unchanged.
		{
			name:  "plain string",
			input: "cluster-prod_01.khi",
			want:  "cluster-prod_01.khi",
		},
		// Escapes single quotes inside query literals.
		{
			name:  "single quotes",
			input: "team's archive's.khi",
			want:  `team\'s archive\'s.khi`,
		},
		// Escapes backslashes before single quotes so literal backslash-quote sequences stay escaped.
		{
			name:  "backslashes and single quotes combined",
			input: `a\'b\c`,
			want:  `a\\\'b\\c`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := escapeDriveQueryLiteral(tc.input)

			if got != tc.want {
				t.Errorf("escapeDriveQueryLiteral(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}
