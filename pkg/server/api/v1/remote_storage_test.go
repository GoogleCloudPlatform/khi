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

package apiv1

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1/apiv1connect"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

type stubRemoteStorageProvider struct {
	info        remotestorage.ProviderInfo
	listFn      func(ctx context.Context, req remotestorage.ListRequest) (*remotestorage.ListResult, error)
	downloadFn  func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error)
	uploadFn    func(ctx context.Context, req remotestorage.UploadRequest, src io.Reader, onProgress remotestorage.ProgressFunc) (*remotestorage.UploadResult, error)
	mu          sync.Mutex
	lastListReq remotestorage.ListRequest
	lastUpload  remotestorage.UploadRequest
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

func (p *stubRemoteStorageProvider) DownloadEntry(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
	if p.downloadFn != nil {
		return p.downloadFn(ctx, req, dest, onProgress)
	}
	return nil, nil
}

func (p *stubRemoteStorageProvider) UploadEntry(ctx context.Context, req remotestorage.UploadRequest, src io.Reader, onProgress remotestorage.ProgressFunc) (*remotestorage.UploadResult, error) {
	data, err := io.ReadAll(src)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.lastUpload = req
	p.mu.Unlock()
	if p.uploadFn != nil {
		return p.uploadFn(ctx, req, bytes.NewReader(data), onProgress)
	}
	return &remotestorage.UploadResult{
		Entry: remotestorage.Entry{
			ID:        "remote-saved-1",
			Name:      req.FileName,
			Kind:      remotestorage.EntryKindInspectionFile,
			SizeBytes: int64(len(data)),
		},
	}, nil
}

// TestNewRemoteStorageServiceServer_NilManagerPanics verifies the constructor panics when manager is nil.
func TestNewRemoteStorageServiceServer_NilManagerPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("NewRemoteStorageServiceServer(nil) expected panic, got none")
		}
	}()
	got := NewRemoteStorageServiceServer(nil)
	t.Fatalf("NewRemoteStorageServiceServer(nil) = %v, want panic", got)
}

// TestRemoteStorageServiceServer_GetRemoteStorageInfo verifies disabled and enabled provider metadata responses.
func TestRemoteStorageServiceServer_GetRemoteStorageInfo(t *testing.T) {
	testCases := []struct {
		name     string
		provider remotestorage.Provider
		want     *apiv1.GetRemoteStorageInfoResponse
	}{
		// Returns enabled=false with empty metadata when no provider is configured.
		{
			name:     "disabled provider",
			provider: nil,
			want: &apiv1.GetRemoteStorageInfoResponse{
				Enabled: proto.Bool(false),
			},
		},
		// Returns full display metadata, capabilities, and parameter specifications when a provider is active.
		{
			name: "enabled provider",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					DisplayName: "Object Storage",
					Description: "Shared .khi archive repository",
					Icon:        "assets/icons/object_storage.svg",
					Capabilities: remotestorage.Capabilities{
						CanList:           true,
						CanImport:         true,
						CanSave:           true,
						SupportsFolders:   true,
						SupportsOverwrite: true,
						SupportsURILookup: true,
					},
					ParameterSpecs: []remotestorage.ParameterSpec{
						{
							Key:          "bucket",
							Label:        "Bucket",
							Description:  "Archive bucket name",
							Placeholder:  "archives-prod",
							Required:     true,
							DefaultValue: "archives-default",
						},
					},
				},
			},
			want: &apiv1.GetRemoteStorageInfoResponse{
				Enabled:     proto.Bool(true),
				DisplayName: proto.String("Object Storage"),
				Description: proto.String("Shared .khi archive repository"),
				Icon:        proto.String("assets/icons/object_storage.svg"),
				Capabilities: &apiv1.RemoteStorageCapabilities{
					CanList:           proto.Bool(true),
					CanImport:         proto.Bool(true),
					CanSave:           proto.Bool(true),
					SupportsFolders:   proto.Bool(true),
					SupportsOverwrite: proto.Bool(true),
					SupportsUriLookup: proto.Bool(true),
				},
				ParameterSpecs: []*apiv1.RemoteStorageParameterSpec{
					{
						Key:          proto.String("bucket"),
						Label:        proto.String("Bucket"),
						Description:  proto.String("Archive bucket name"),
						Placeholder:  proto.String("archives-prod"),
						Required:     proto.Bool(true),
						DefaultValue: proto.String("archives-default"),
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client, _, _ := setupTestRemoteStorageServer(t, tc.provider)

			resp, err := client.GetRemoteStorageInfo(context.Background(), connect.NewRequest(&apiv1.GetRemoteStorageInfoRequest{}))

			if err != nil {
				t.Fatalf("GetRemoteStorageInfo() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, resp.Msg, protocmp.Transform()); diff != "" {
				t.Errorf("GetRemoteStorageInfo() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRemoteStorageServiceServer_DisabledMode verifies all operational RPCs fail with CodeFailedPrecondition when disabled.
func TestRemoteStorageServiceServer_DisabledMode(t *testing.T) {
	testCases := []struct {
		name string
		call func(ctx context.Context, client apiv1connect.RemoteStorageServiceClient) error
	}{
		// Rejects ListRemoteEntries when remote storage is disabled.
		{
			name: "ListRemoteEntries",
			call: func(ctx context.Context, client apiv1connect.RemoteStorageServiceClient) error {
				_, err := client.ListRemoteEntries(ctx, connect.NewRequest(&apiv1.ListRemoteEntriesRequest{}))
				return err
			},
		},
		// Rejects streaming ImportRemoteInspection when remote storage is disabled.
		{
			name: "ImportRemoteInspection",
			call: func(ctx context.Context, client apiv1connect.RemoteStorageServiceClient) error {
				stream, err := client.ImportRemoteInspection(ctx, connect.NewRequest(&apiv1.ImportRemoteInspectionRequest{EntryId: proto.String("e1")}))
				if err != nil {
					return err
				}
				for stream.Receive() {
				}
				return stream.Err()
			},
		},
		// Rejects ImportRemoteInspectionSync when remote storage is disabled.
		{
			name: "ImportRemoteInspectionSync",
			call: func(ctx context.Context, client apiv1connect.RemoteStorageServiceClient) error {
				_, err := client.ImportRemoteInspectionSync(ctx, connect.NewRequest(&apiv1.ImportRemoteInspectionSyncRequest{EntryId: proto.String("e1")}))
				return err
			},
		},
		// Rejects CancelImportRemoteInspectionSync when remote storage is disabled.
		{
			name: "CancelImportRemoteInspectionSync",
			call: func(ctx context.Context, client apiv1connect.RemoteStorageServiceClient) error {
				_, err := client.CancelImportRemoteInspectionSync(ctx, connect.NewRequest(&apiv1.CancelImportRemoteInspectionSyncRequest{JobId: proto.String("j1")}))
				return err
			},
		},
		// Rejects streaming SaveInspectionToRemote when remote storage is disabled.
		{
			name: "SaveInspectionToRemote",
			call: func(ctx context.Context, client apiv1connect.RemoteStorageServiceClient) error {
				stream, err := client.SaveInspectionToRemote(ctx, connect.NewRequest(&apiv1.SaveInspectionToRemoteRequest{InspectionId: proto.String("i1")}))
				if err != nil {
					return err
				}
				for stream.Receive() {
				}
				return stream.Err()
			},
		},
		// Rejects SaveInspectionToRemoteSync when remote storage is disabled.
		{
			name: "SaveInspectionToRemoteSync",
			call: func(ctx context.Context, client apiv1connect.RemoteStorageServiceClient) error {
				_, err := client.SaveInspectionToRemoteSync(ctx, connect.NewRequest(&apiv1.SaveInspectionToRemoteSyncRequest{InspectionId: proto.String("i1")}))
				return err
			},
		},
		// Rejects CancelSaveInspectionToRemoteSync when remote storage is disabled.
		{
			name: "CancelSaveInspectionToRemoteSync",
			call: func(ctx context.Context, client apiv1connect.RemoteStorageServiceClient) error {
				_, err := client.CancelSaveInspectionToRemoteSync(ctx, connect.NewRequest(&apiv1.CancelSaveInspectionToRemoteSyncRequest{JobId: proto.String("j1")}))
				return err
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client, _, _ := setupTestRemoteStorageServer(t, nil)

			err := tc.call(context.Background(), client)

			if connect.CodeOf(err) != connect.CodeFailedPrecondition {
				t.Errorf("%s code = %v, want CodeFailedPrecondition (err=%v)", tc.name, connect.CodeOf(err), err)
			}
		})
	}
}

// TestRemoteStorageServiceServer_ListRemoteEntries verifies field mapping, timestamp conversion, and error translation.
func TestRemoteStorageServiceServer_ListRemoteEntries(t *testing.T) {
	modifiedAt := time.Date(2026, 7, 15, 9, 45, 0, 0, time.UTC)
	var gotListReqs []remotestorage.ListRequest
	provider := &stubRemoteStorageProvider{
		info: remotestorage.ProviderInfo{Capabilities: remotestorage.Capabilities{CanList: true}},
		listFn: func(ctx context.Context, req remotestorage.ListRequest) (*remotestorage.ListResult, error) {
			gotListReqs = append(gotListReqs, req)
			if req.FolderID == "denied" {
				return nil, remotestorage.ErrOutOfScope
			}
			return &remotestorage.ListResult{
				CurrentFolderID:     "folder-1",
				CurrentFolderName:   "prod",
				CurrentFolderWebURL: "https://storage.example/folders/folder-1",
				RootFolderID:        "root",
				Breadcrumbs: []remotestorage.Breadcrumb{
					{FolderID: "root", Name: "Root"},
					{FolderID: "folder-1", Name: "prod"},
				},
				Entries: []remotestorage.Entry{
					{
						ID:             "sub-1",
						Name:           "daily",
						Kind:           remotestorage.EntryKindFolder,
						ParentFolderID: "folder-1",
					},
					{
						ID:             "file-1",
						Name:           "incident.khi",
						Kind:           remotestorage.EntryKindInspectionFile,
						SizeBytes:      4096,
						ModifiedTime:   modifiedAt,
						WebURL:         "https://storage.example/files/file-1",
						ParentFolderID: "folder-1",
					},
					{
						ID:   "misc-1",
						Name: "misc",
						Kind: remotestorage.EntryKindUnspecified,
					},
				},
				NextPageToken: "next-cursor",
			}, nil
		},
	}

	client, _, _ := setupTestRemoteStorageServer(t, provider)

	resp, err := client.ListRemoteEntries(context.Background(), connect.NewRequest(&apiv1.ListRemoteEntriesRequest{
		FolderId:   proto.String("folder-1"),
		Query:      proto.String("incident"),
		PageToken:  proto.String("cursor-1"),
		PageSize:   proto.Int32(20),
		Parameters: map[string]string{"bucket": "logs"},
	}))
	_, outOfScopeErr := client.ListRemoteEntries(context.Background(), connect.NewRequest(&apiv1.ListRemoteEntriesRequest{
		FolderId: proto.String("denied"),
	}))

	if err != nil {
		t.Fatalf("ListRemoteEntries() unexpected error: %v", err)
	}
	wantResp := &apiv1.ListRemoteEntriesResponse{
		CurrentFolderId:     proto.String("folder-1"),
		CurrentFolderName:   proto.String("prod"),
		RootFolderId:        proto.String("root"),
		CurrentFolderWebUrl: proto.String("https://storage.example/folders/folder-1"),
		NextPageToken:       proto.String("next-cursor"),
		Breadcrumbs: []*apiv1.RemoteStorageBreadcrumb{
			{FolderId: proto.String("root"), Name: proto.String("Root")},
			{FolderId: proto.String("folder-1"), Name: proto.String("prod")},
		},
		Entries: []*apiv1.RemoteStorageEntry{
			{
				Id:             proto.String("sub-1"),
				Name:           proto.String("daily"),
				Kind:           apiv1.RemoteStorageEntryKind_REMOTE_STORAGE_ENTRY_KIND_FOLDER.Enum(),
				SizeBytes:      proto.Int64(0),
				WebUrl:         proto.String(""),
				ParentFolderId: proto.String("folder-1"),
			},
			{
				Id:             proto.String("file-1"),
				Name:           proto.String("incident.khi"),
				Kind:           apiv1.RemoteStorageEntryKind_REMOTE_STORAGE_ENTRY_KIND_INSPECTION_FILE.Enum(),
				SizeBytes:      proto.Int64(4096),
				ModifiedTime:   timestamppb.New(modifiedAt),
				WebUrl:         proto.String("https://storage.example/files/file-1"),
				ParentFolderId: proto.String("folder-1"),
			},
			{
				Id:             proto.String("misc-1"),
				Name:           proto.String("misc"),
				Kind:           apiv1.RemoteStorageEntryKind_REMOTE_STORAGE_ENTRY_KIND_UNSPECIFIED.Enum(),
				SizeBytes:      proto.Int64(0),
				WebUrl:         proto.String(""),
				ParentFolderId: proto.String(""),
			},
		},
	}
	if diff := cmp.Diff(wantResp, resp.Msg, protocmp.Transform()); diff != "" {
		t.Errorf("ListRemoteEntries() response mismatch (-want +got):\n%s", diff)
	}
	wantListReqs := []remotestorage.ListRequest{
		{
			FolderID:   "folder-1",
			Query:      "incident",
			PageToken:  "cursor-1",
			PageSize:   20,
			Parameters: map[string]string{"bucket": "logs"},
		},
		{
			FolderID: "denied",
		},
	}
	if diff := cmp.Diff(wantListReqs, gotListReqs); diff != "" {
		t.Errorf("forwarded ListRequests mismatch (-want +got):\n%s", diff)
	}
	if connect.CodeOf(outOfScopeErr) != connect.CodePermissionDenied {
		t.Errorf("ListRemoteEntries(out of scope) code = %v, want CodePermissionDenied", connect.CodeOf(outOfScopeErr))
	}
}

// TestRemoteStorageServiceServer_ImportRemoteInspection verifies streaming import progress frames, final result, and error mapping.
func TestRemoteStorageServiceServer_ImportRemoteInspection(t *testing.T) {
	validArchive := createTestBinaryKHIBytes(t, "Stream-Cluster")
	sourceEntry := remotestorage.Entry{
		ID:        "entry-stream",
		Name:      "stream-cluster.khi",
		Kind:      remotestorage.EntryKindInspectionFile,
		SizeBytes: int64(len(validArchive)),
	}

	t.Run("streams progress frames and final import result", func(t *testing.T) {
		provider := &stubRemoteStorageProvider{
			info: remotestorage.ProviderInfo{Capabilities: remotestorage.Capabilities{CanImport: true}},
			downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
				if err := onProgress(remotestorage.TransferProgress{
					ProgressPercentage: 50,
					BytesTransferred:   12,
					TotalBytes:         int64(len(validArchive)),
					Message:            "Downloading archive",
				}); err != nil {
					return nil, err
				}
				_, err := dest.Write(validArchive)
				return &sourceEntry, err
			},
		}
		client, _, _ := setupTestRemoteStorageServer(t, provider)

		stream, err := client.ImportRemoteInspection(context.Background(), connect.NewRequest(&apiv1.ImportRemoteInspectionRequest{
			EntryId: proto.String("entry-stream"),
		}))
		if err != nil {
			t.Fatalf("ImportRemoteInspection() failed: %v", err)
		}
		progressFrames, finalResult, streamErr := collectImportStream(stream)

		if streamErr != nil {
			t.Fatalf("ImportRemoteInspection() stream error: %v", streamErr)
		}
		if len(progressFrames) != 1 || progressFrames[0].GetProgressPercentage() != 50 {
			t.Errorf("progressFrames = %v, want 1 frame at 50%%", progressFrames)
		}
		wantResult := &apiv1.ImportRemoteInspectionResult{
			InspectionId:   proto.String("inspection-imported-1"),
			InspectionName: proto.String("Stream-Cluster"),
			FileSizeBytes:  proto.Int64(int64(len(validArchive))),
			SourceEntry: &apiv1.RemoteStorageEntry{
				Id:             proto.String("entry-stream"),
				Name:           proto.String("stream-cluster.khi"),
				Kind:           apiv1.RemoteStorageEntryKind_REMOTE_STORAGE_ENTRY_KIND_INSPECTION_FILE.Enum(),
				SizeBytes:      proto.Int64(int64(len(validArchive))),
				WebUrl:         proto.String(""),
				ParentFolderId: proto.String(""),
			},
		}
		if diff := cmp.Diff(wantResult, finalResult, protocmp.Transform()); diff != "" {
			t.Errorf("ImportRemoteInspection() result mismatch (-want +got):\n%s", diff)
		}
	})

	// Omits SourceEntry in the protobuf response when the provider returns no source entry metadata.
	t.Run("streaming import omits empty source entry metadata", func(t *testing.T) {
		provider := &stubRemoteStorageProvider{
			info: remotestorage.ProviderInfo{Capabilities: remotestorage.Capabilities{CanImport: true}},
			downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
				_, err := dest.Write(validArchive)
				return nil, err
			},
		}
		client, _, _ := setupTestRemoteStorageServer(t, provider)

		stream, err := client.ImportRemoteInspection(context.Background(), connect.NewRequest(&apiv1.ImportRemoteInspectionRequest{
			EntryId: proto.String("entry-no-meta"),
		}))
		if err != nil {
			t.Fatalf("ImportRemoteInspection() failed: %v", err)
		}
		_, finalResult, streamErr := collectImportStream(stream)

		if streamErr != nil {
			t.Fatalf("ImportRemoteInspection() stream error: %v", streamErr)
		}
		wantResult := &apiv1.ImportRemoteInspectionResult{
			InspectionId:   proto.String("inspection-imported-1"),
			InspectionName: proto.String("Stream-Cluster"),
			FileSizeBytes:  proto.Int64(int64(len(validArchive))),
		}
		if diff := cmp.Diff(wantResult, finalResult, protocmp.Transform()); diff != "" {
			t.Errorf("ImportRemoteInspection() result mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("streaming import maps provider error to Connect code", func(t *testing.T) {
		provider := &stubRemoteStorageProvider{
			info: remotestorage.ProviderInfo{Capabilities: remotestorage.Capabilities{CanImport: true}},
			downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
				return nil, remotestorage.ErrUnauthenticated
			},
		}
		client, _, _ := setupTestRemoteStorageServer(t, provider)

		stream, err := client.ImportRemoteInspection(context.Background(), connect.NewRequest(&apiv1.ImportRemoteInspectionRequest{
			EntryId: proto.String("entry-auth"),
		}))
		if err != nil {
			t.Fatalf("ImportRemoteInspection() failed: %v", err)
		}
		_, _, streamErr := collectImportStream(stream)

		if connect.CodeOf(streamErr) != connect.CodeUnauthenticated {
			t.Errorf("stream error code = %v, want CodeUnauthenticated (err=%v)", connect.CodeOf(streamErr), streamErr)
		}
	})
}

// TestRemoteStorageServiceServer_ImportRemoteInspectionSync verifies multi-turn import sync polling, structured error codes, and missing job handling.
func TestRemoteStorageServiceServer_ImportRemoteInspectionSync(t *testing.T) {
	validArchive := createTestBinaryKHIBytes(t, "Stream-Cluster")
	sourceEntry := remotestorage.Entry{
		ID:        "entry-stream",
		Name:      "stream-cluster.khi",
		Kind:      remotestorage.EntryKindInspectionFile,
		SizeBytes: int64(len(validArchive)),
	}
	progressSent := make(chan struct{})
	releaseImport := make(chan struct{})
	provider := &stubRemoteStorageProvider{
		info: remotestorage.ProviderInfo{Capabilities: remotestorage.Capabilities{CanImport: true}},
		downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
			if req.EntryID == "fail-not-found" {
				return nil, remotestorage.ErrNotFound
			}
			if err := onProgress(remotestorage.TransferProgress{ProgressPercentage: 30, Message: "Halfway"}); err != nil {
				return nil, err
			}
			close(progressSent)
			<-releaseImport
			_, err := dest.Write(validArchive)
			return &sourceEntry, err
		},
	}
	client, _, _ := setupTestRemoteStorageServer(t, provider)

	startResp, err := client.ImportRemoteInspectionSync(context.Background(), connect.NewRequest(&apiv1.ImportRemoteInspectionSyncRequest{
		EntryId: proto.String("slow-ok"),
	}))
	if err != nil {
		t.Fatalf("ImportRemoteInspectionSync(start) failed: %v", err)
	}
	<-progressSent
	close(releaseImport)
	doneResp := pollImportSyncUntilDone(t, client, startResp.Msg.GetJobId())
	errResp, err := client.ImportRemoteInspectionSync(context.Background(), connect.NewRequest(&apiv1.ImportRemoteInspectionSyncRequest{
		EntryId: proto.String("fail-not-found"),
	}))
	if err != nil {
		t.Fatalf("ImportRemoteInspectionSync(fail) failed: %v", err)
	}
	_, missingJobErr := client.ImportRemoteInspectionSync(context.Background(), connect.NewRequest(&apiv1.ImportRemoteInspectionSyncRequest{
		JobId: proto.String("missing-job"),
	}))

	if startResp.Msg.GetIsDone() {
		t.Errorf("initial sync response IsDone = true, want false")
	}
	if startResp.Msg.GetProgress().GetProgressPercentage() != 30 {
		t.Errorf("initial sync progress = %v, want 30", startResp.Msg.GetProgress().GetProgressPercentage())
	}
	if !doneResp.GetIsDone() || doneResp.GetResult().GetInspectionName() != "Stream-Cluster" {
		t.Errorf("done sync response = %v, want completed Stream-Cluster", doneResp)
	}
	if !errResp.Msg.GetIsDone() || errResp.Msg.GetErrorCode() != apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_NOT_FOUND || errResp.Msg.GetErrorMessage() == "" {
		t.Errorf("failed sync response = %v, want IsDone=true and NOT_FOUND error", errResp.Msg)
	}
	if errResp.Msg.GetProgress() != nil {
		t.Errorf("failed sync response Progress = %v, want nil when no progress reported", errResp.Msg.GetProgress())
	}
	if connect.CodeOf(missingJobErr) != connect.CodeNotFound {
		t.Errorf("missing job poll code = %v, want CodeNotFound", connect.CodeOf(missingJobErr))
	}
}

// TestRemoteStorageServiceServer_CancelImportRemoteInspectionSync verifies canceling running, unknown, and empty import jobs.
func TestRemoteStorageServiceServer_CancelImportRemoteInspectionSync(t *testing.T) {
	provider := &stubRemoteStorageProvider{
		info: remotestorage.ProviderInfo{Capabilities: remotestorage.Capabilities{CanImport: true}},
		downloadFn: func(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	client, _, _ := setupTestRemoteStorageServer(t, provider)
	cancelStart, err := client.ImportRemoteInspectionSync(context.Background(), connect.NewRequest(&apiv1.ImportRemoteInspectionSyncRequest{
		EntryId: proto.String("cancel-me"),
	}))
	if err != nil {
		t.Fatalf("ImportRemoteInspectionSync(cancel-me) failed: %v", err)
	}

	cancelResp, err := client.CancelImportRemoteInspectionSync(context.Background(), connect.NewRequest(&apiv1.CancelImportRemoteInspectionSyncRequest{
		JobId: proto.String(cancelStart.Msg.GetJobId()),
	}))
	unknownResp, unknownErr := client.CancelImportRemoteInspectionSync(context.Background(), connect.NewRequest(&apiv1.CancelImportRemoteInspectionSyncRequest{
		JobId: proto.String("unknown-job"),
	}))
	_, emptyCancelErr := client.CancelImportRemoteInspectionSync(context.Background(), connect.NewRequest(&apiv1.CancelImportRemoteInspectionSyncRequest{}))

	if err != nil {
		t.Fatalf("CancelImportRemoteInspectionSync() failed: %v", err)
	}
	if unknownErr != nil {
		t.Fatalf("CancelImportRemoteInspectionSync(unknown) failed: %v", unknownErr)
	}
	if !cancelResp.Msg.GetCanceled() {
		t.Errorf("CancelImportRemoteInspectionSync() canceled = false, want true")
	}
	if unknownResp.Msg.GetCanceled() {
		t.Errorf("CancelImportRemoteInspectionSync(unknown) canceled = true, want false")
	}
	if connect.CodeOf(emptyCancelErr) != connect.CodeInvalidArgument {
		t.Errorf("CancelImportRemoteInspectionSync(empty) code = %v, want CodeInvalidArgument", connect.CodeOf(emptyCancelErr))
	}
}

// TestRemoteStorageServiceServer_SaveInspectionToRemote verifies streaming save across conflict policies and invalid policy rejection.
func TestRemoteStorageServiceServer_SaveInspectionToRemote(t *testing.T) {
	validArchive := createTestBinaryKHIBytes(t, "Save-Cluster")

	testCases := []struct {
		name       string
		policy     apiv1.RemoteSaveConflictPolicy
		wantPolicy remotestorage.ConflictPolicy
		wantCode   connect.Code
	}{
		// Maps UNSPECIFIED conflict policy to ConflictPolicyFail.
		{
			name:       "unspecified maps to fail",
			policy:     apiv1.RemoteSaveConflictPolicy_REMOTE_SAVE_CONFLICT_POLICY_UNSPECIFIED,
			wantPolicy: remotestorage.ConflictPolicyFail,
		},
		// Maps OVERWRITE conflict policy to ConflictPolicyOverwrite.
		{
			name:       "overwrite maps to overwrite",
			policy:     apiv1.RemoteSaveConflictPolicy_REMOTE_SAVE_CONFLICT_POLICY_OVERWRITE,
			wantPolicy: remotestorage.ConflictPolicyOverwrite,
		},
		// Maps RENAME conflict policy to ConflictPolicyRename.
		{
			name:       "rename maps to rename",
			policy:     apiv1.RemoteSaveConflictPolicy_REMOTE_SAVE_CONFLICT_POLICY_RENAME,
			wantPolicy: remotestorage.ConflictPolicyRename,
		},
		// Rejects unknown ConflictPolicy enum values with CodeInvalidArgument.
		{
			name:     "unknown conflict policy fails",
			policy:   apiv1.RemoteSaveConflictPolicy(99),
			wantCode: connect.CodeInvalidArgument,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			provider := newStreamingSaveStubProvider()
			client, server, destDir := setupTestRemoteStorageServer(t, provider)
			inspID := registerRemoteStorageTestInspection(t, server, destDir, "save-insp", "Save-Cluster", validArchive)

			stream, err := client.SaveInspectionToRemote(context.Background(), connect.NewRequest(&apiv1.SaveInspectionToRemoteRequest{
				InspectionId:   proto.String(inspID),
				FolderId:       proto.String("folder-save"),
				FileName:       proto.String("exported.khi"),
				ConflictPolicy: tc.policy.Enum(),
			}))
			if err != nil {
				t.Fatalf("SaveInspectionToRemote() failed: %v", err)
			}
			progressCount, finalResult, streamErr := collectSaveStream(stream)

			if tc.wantCode != 0 {
				if connect.CodeOf(streamErr) != tc.wantCode {
					t.Fatalf("SaveInspectionToRemote() code = %v, want %v (err=%v)", connect.CodeOf(streamErr), tc.wantCode, streamErr)
				}
				return
			}
			if streamErr != nil {
				t.Fatalf("SaveInspectionToRemote() stream error: %v", streamErr)
			}
			if progressCount != 1 {
				t.Errorf("progressCount = %d, want 1", progressCount)
			}
			if provider.lastUpload.ConflictPolicy != tc.wantPolicy {
				t.Errorf("forwarded ConflictPolicy = %v, want %v", provider.lastUpload.ConflictPolicy, tc.wantPolicy)
			}
			wantResult := &apiv1.SaveInspectionToRemoteResult{
				SavedEntry: &apiv1.RemoteStorageEntry{
					Id:             proto.String("saved-entry-1"),
					Name:           proto.String("exported.khi"),
					Kind:           apiv1.RemoteStorageEntryKind_REMOTE_STORAGE_ENTRY_KIND_INSPECTION_FILE.Enum(),
					SizeBytes:      proto.Int64(int64(len(validArchive))),
					WebUrl:         proto.String(""),
					ParentFolderId: proto.String(""),
				},
				Overwritten: proto.Bool(tc.wantPolicy == remotestorage.ConflictPolicyOverwrite),
			}
			if diff := cmp.Diff(wantResult, finalResult, protocmp.Transform()); diff != "" {
				t.Errorf("SaveInspectionToRemote() result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRemoteStorageServiceServer_SaveInspectionToRemoteSync verifies multi-turn save sync polling, structured error codes, and validation errors.
func TestRemoteStorageServiceServer_SaveInspectionToRemoteSync(t *testing.T) {
	validArchive := createTestBinaryKHIBytes(t, "Save-Cluster")
	progressSent := make(chan struct{})
	releaseSave := make(chan struct{})
	provider := &stubRemoteStorageProvider{
		info: remotestorage.ProviderInfo{Capabilities: remotestorage.Capabilities{CanSave: true}},
		uploadFn: func(ctx context.Context, req remotestorage.UploadRequest, src io.Reader, onProgress remotestorage.ProgressFunc) (*remotestorage.UploadResult, error) {
			if req.FolderID == "exists" {
				return nil, remotestorage.ErrAlreadyExists
			}
			if err := onProgress(remotestorage.TransferProgress{ProgressPercentage: 40, Message: "Uploading"}); err != nil {
				return nil, err
			}
			close(progressSent)
			<-releaseSave
			return &remotestorage.UploadResult{
				Entry: remotestorage.Entry{ID: "saved-sync", Name: req.FileName, Kind: remotestorage.EntryKindInspectionFile},
			}, nil
		},
	}
	client, server, destDir := setupTestRemoteStorageServer(t, provider)
	inspID := registerRemoteStorageTestInspection(t, server, destDir, "sync-save-insp", "SyncSave", validArchive)

	startResp, err := client.SaveInspectionToRemoteSync(context.Background(), connect.NewRequest(&apiv1.SaveInspectionToRemoteSyncRequest{
		InspectionId: proto.String(inspID),
		FolderId:     proto.String("slow-save"),
	}))
	if err != nil {
		t.Fatalf("SaveInspectionToRemoteSync(start) failed: %v", err)
	}
	<-progressSent
	close(releaseSave)
	doneResp := pollSaveSyncUntilDone(t, client, startResp.Msg.GetJobId())
	existsResp, err := client.SaveInspectionToRemoteSync(context.Background(), connect.NewRequest(&apiv1.SaveInspectionToRemoteSyncRequest{
		InspectionId: proto.String(inspID),
		FolderId:     proto.String("exists"),
	}))
	if err != nil {
		t.Fatalf("SaveInspectionToRemoteSync(exists) failed: %v", err)
	}
	_, badPolicyErr := client.SaveInspectionToRemoteSync(context.Background(), connect.NewRequest(&apiv1.SaveInspectionToRemoteSyncRequest{
		InspectionId:   proto.String(inspID),
		ConflictPolicy: apiv1.RemoteSaveConflictPolicy(99).Enum(),
	}))
	_, missingJobErr := client.SaveInspectionToRemoteSync(context.Background(), connect.NewRequest(&apiv1.SaveInspectionToRemoteSyncRequest{
		JobId: proto.String("missing-save-job"),
	}))

	if startResp.Msg.GetIsDone() {
		t.Errorf("initial save sync IsDone = true, want false")
	}
	if startResp.Msg.GetProgress().GetProgressPercentage() != 40 {
		t.Errorf("initial save sync progress = %v, want 40", startResp.Msg.GetProgress().GetProgressPercentage())
	}
	if !doneResp.GetIsDone() || doneResp.GetResult().GetSavedEntry().GetId() != "saved-sync" {
		t.Errorf("done save sync response = %v, want saved-sync entry", doneResp)
	}
	if !existsResp.Msg.GetIsDone() || existsResp.Msg.GetErrorCode() != apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_ALREADY_EXISTS || existsResp.Msg.GetErrorMessage() == "" {
		t.Errorf("exists save sync response = %v, want ALREADY_EXISTS error code and message", existsResp.Msg)
	}
	if existsResp.Msg.GetProgress() != nil {
		t.Errorf("exists save sync response Progress = %v, want nil when no progress reported", existsResp.Msg.GetProgress())
	}
	if connect.CodeOf(badPolicyErr) != connect.CodeInvalidArgument {
		t.Errorf("bad conflict policy code = %v, want CodeInvalidArgument", connect.CodeOf(badPolicyErr))
	}
	if connect.CodeOf(missingJobErr) != connect.CodeNotFound {
		t.Errorf("missing save job poll code = %v, want CodeNotFound", connect.CodeOf(missingJobErr))
	}
}

// TestRemoteStorageServiceServer_CancelSaveInspectionToRemoteSync verifies canceling running, unknown, and empty save jobs.
func TestRemoteStorageServiceServer_CancelSaveInspectionToRemoteSync(t *testing.T) {
	validArchive := createTestBinaryKHIBytes(t, "Save-Cluster")
	provider := &stubRemoteStorageProvider{
		info: remotestorage.ProviderInfo{Capabilities: remotestorage.Capabilities{CanSave: true}},
		uploadFn: func(ctx context.Context, req remotestorage.UploadRequest, src io.Reader, onProgress remotestorage.ProgressFunc) (*remotestorage.UploadResult, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	client, server, destDir := setupTestRemoteStorageServer(t, provider)
	inspID := registerRemoteStorageTestInspection(t, server, destDir, "cancel-save-insp", "CancelSave", validArchive)
	cancelStart, err := client.SaveInspectionToRemoteSync(context.Background(), connect.NewRequest(&apiv1.SaveInspectionToRemoteSyncRequest{
		InspectionId: proto.String(inspID),
		FolderId:     proto.String("cancel-save"),
	}))
	if err != nil {
		t.Fatalf("SaveInspectionToRemoteSync(cancel-save) failed: %v", err)
	}

	cancelResp, err := client.CancelSaveInspectionToRemoteSync(context.Background(), connect.NewRequest(&apiv1.CancelSaveInspectionToRemoteSyncRequest{
		JobId: proto.String(cancelStart.Msg.GetJobId()),
	}))
	unknownResp, unknownErr := client.CancelSaveInspectionToRemoteSync(context.Background(), connect.NewRequest(&apiv1.CancelSaveInspectionToRemoteSyncRequest{
		JobId: proto.String("unknown-save-job"),
	}))
	_, emptyCancelErr := client.CancelSaveInspectionToRemoteSync(context.Background(), connect.NewRequest(&apiv1.CancelSaveInspectionToRemoteSyncRequest{}))

	if err != nil {
		t.Fatalf("CancelSaveInspectionToRemoteSync() failed: %v", err)
	}
	if unknownErr != nil {
		t.Fatalf("CancelSaveInspectionToRemoteSync(unknown) failed: %v", unknownErr)
	}
	if !cancelResp.Msg.GetCanceled() {
		t.Errorf("CancelSaveInspectionToRemoteSync() canceled = false, want true")
	}
	if unknownResp.Msg.GetCanceled() {
		t.Errorf("CancelSaveInspectionToRemoteSync(unknown) canceled = true, want false")
	}
	if connect.CodeOf(emptyCancelErr) != connect.CodeInvalidArgument {
		t.Errorf("CancelSaveInspectionToRemoteSync(empty) code = %v, want CodeInvalidArgument", connect.CodeOf(emptyCancelErr))
	}
}

// TestRemoteStorageErrorMappings verifies every sentinel error maps to the expected Connect code and RemoteStorageErrorCode.
func TestRemoteStorageErrorMappings(t *testing.T) {
	testCases := []struct {
		name            string
		err             error
		wantConnectCode connect.Code
		wantProtoCode   apiv1.RemoteStorageErrorCode
	}{
		// Maps ErrDisabled to CodeFailedPrecondition and FAILED_PRECONDITION.
		{
			name:            "ErrDisabled",
			err:             remotestorage.ErrDisabled,
			wantConnectCode: connect.CodeFailedPrecondition,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_FAILED_PRECONDITION,
		},
		// Maps ErrInvalidArgument to CodeInvalidArgument and INVALID_ARGUMENT.
		{
			name:            "ErrInvalidArgument",
			err:             remotestorage.ErrInvalidArgument,
			wantConnectCode: connect.CodeInvalidArgument,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_INVALID_ARGUMENT,
		},
		// Maps ErrInvalidKHIFile to CodeInvalidArgument and INVALID_ARGUMENT.
		{
			name:            "ErrInvalidKHIFile",
			err:             remotestorage.ErrInvalidKHIFile,
			wantConnectCode: connect.CodeInvalidArgument,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_INVALID_ARGUMENT,
		},
		// Maps ErrNotFound to CodeNotFound and NOT_FOUND.
		{
			name:            "ErrNotFound",
			err:             remotestorage.ErrNotFound,
			wantConnectCode: connect.CodeNotFound,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_NOT_FOUND,
		},
		// Maps ErrAlreadyExists to CodeAlreadyExists and ALREADY_EXISTS.
		{
			name:            "ErrAlreadyExists",
			err:             remotestorage.ErrAlreadyExists,
			wantConnectCode: connect.CodeAlreadyExists,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_ALREADY_EXISTS,
		},
		// Maps ErrOutOfScope to CodePermissionDenied and OUT_OF_SCOPE.
		{
			name:            "ErrOutOfScope",
			err:             remotestorage.ErrOutOfScope,
			wantConnectCode: connect.CodePermissionDenied,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_OUT_OF_SCOPE,
		},
		// Maps ErrPermissionDenied to CodePermissionDenied and PERMISSION_DENIED.
		{
			name:            "ErrPermissionDenied",
			err:             remotestorage.ErrPermissionDenied,
			wantConnectCode: connect.CodePermissionDenied,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_PERMISSION_DENIED,
		},
		// Maps ErrReadOnly to CodePermissionDenied and PERMISSION_DENIED.
		{
			name:            "ErrReadOnly",
			err:             remotestorage.ErrReadOnly,
			wantConnectCode: connect.CodePermissionDenied,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_PERMISSION_DENIED,
		},
		// Maps ErrUnauthenticated to CodeUnauthenticated and UNAUTHENTICATED.
		{
			name:            "ErrUnauthenticated",
			err:             remotestorage.ErrUnauthenticated,
			wantConnectCode: connect.CodeUnauthenticated,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_UNAUTHENTICATED,
		},
		// Maps context.Canceled to CodeCanceled and CANCELED.
		{
			name:            "context.Canceled",
			err:             context.Canceled,
			wantConnectCode: connect.CodeCanceled,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_CANCELED,
		},
		// Preserves existing Connect error codes while mapping unknown errors to INTERNAL proto code.
		{
			name:            "existing connect error preserved",
			err:             connect.NewError(connect.CodeResourceExhausted, errors.New("too large")),
			wantConnectCode: connect.CodeResourceExhausted,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_INTERNAL,
		},
		// Maps unclassified errors to CodeInternal and INTERNAL.
		{
			name:            "fallback internal error",
			err:             errors.New("boom"),
			wantConnectCode: connect.CodeInternal,
			wantProtoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_INTERNAL,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gotConnectErr := toRemoteStorageConnectError(tc.err)
			gotProtoCode := toProtoRemoteStorageErrorCode(tc.err)

			if connect.CodeOf(gotConnectErr) != tc.wantConnectCode {
				t.Errorf("toRemoteStorageConnectError() code = %v, want %v", connect.CodeOf(gotConnectErr), tc.wantConnectCode)
			}
			if gotProtoCode != tc.wantProtoCode {
				t.Errorf("toProtoRemoteStorageErrorCode() = %v, want %v", gotProtoCode, tc.wantProtoCode)
			}
		})
	}
}

func setupTestRemoteStorageServer(t *testing.T, provider remotestorage.Provider) (apiv1connect.RemoteStorageServiceClient, *coreinspection.InspectionTaskServer, string) {
	t.Helper()
	destDir := t.TempDir()
	server, err := coreinspection.NewServer(&inspectioncore.IOConfig{
		TemporaryFolder: t.TempDir(),
		DataDestination: destDir,
	})
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	manager := remotestorage.NewManager(provider, server, nil)
	t.Cleanup(manager.Close)

	mux := http.NewServeMux()
	path, handler := apiv1connect.NewRemoteStorageServiceHandler(NewRemoteStorageServiceServer(manager))
	mux.Handle(path, handler)

	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)

	client := apiv1connect.NewRemoteStorageServiceClient(httpServer.Client(), httpServer.URL)
	return client, server, destDir
}

func registerRemoteStorageTestInspection(t *testing.T, server *coreinspection.InspectionTaskServer, destDir string, id string, name string, data []byte) string {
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

func pollImportSyncUntilDone(t *testing.T, client apiv1connect.RemoteStorageServiceClient, jobID string) *apiv1.ImportRemoteInspectionSyncResponse {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.ImportRemoteInspectionSync(context.Background(), connect.NewRequest(&apiv1.ImportRemoteInspectionSyncRequest{
			JobId: proto.String(jobID),
		}))
		if err != nil {
			t.Fatalf("ImportRemoteInspectionSync(poll) failed: %v", err)
		}
		if resp.Msg.GetIsDone() {
			return resp.Msg
		}
	}
	t.Fatalf("ImportRemoteInspectionSync(%q) did not complete before deadline", jobID)
	return nil
}

func newStreamingSaveStubProvider() *stubRemoteStorageProvider {
	return &stubRemoteStorageProvider{
		info: remotestorage.ProviderInfo{
			Capabilities: remotestorage.Capabilities{
				CanSave:           true,
				SupportsOverwrite: true,
			},
		},
		uploadFn: func(ctx context.Context, req remotestorage.UploadRequest, src io.Reader, onProgress remotestorage.ProgressFunc) (*remotestorage.UploadResult, error) {
			if err := onProgress(remotestorage.TransferProgress{
				ProgressPercentage: 75,
				BytesTransferred:   15,
				TotalBytes:         req.TotalSizeBytes,
				Message:            "Uploading",
			}); err != nil {
				return nil, err
			}
			return &remotestorage.UploadResult{
				Entry: remotestorage.Entry{
					ID:        "saved-entry-1",
					Name:      req.FileName,
					Kind:      remotestorage.EntryKindInspectionFile,
					SizeBytes: req.TotalSizeBytes,
				},
				Overwritten: req.ConflictPolicy == remotestorage.ConflictPolicyOverwrite,
			}, nil
		},
	}
}

func collectImportStream(stream *connect.ServerStreamForClient[apiv1.ImportRemoteInspectionResponse]) ([]*apiv1.RemoteTransferProgress, *apiv1.ImportRemoteInspectionResult, error) {
	var progressFrames []*apiv1.RemoteTransferProgress
	var finalResult *apiv1.ImportRemoteInspectionResult
	for stream.Receive() {
		if p := stream.Msg().GetProgress(); p != nil {
			progressFrames = append(progressFrames, p)
		}
		if r := stream.Msg().GetResult(); r != nil {
			finalResult = r
		}
	}
	return progressFrames, finalResult, stream.Err()
}

func collectSaveStream(stream *connect.ServerStreamForClient[apiv1.SaveInspectionToRemoteResponse]) (int, *apiv1.SaveInspectionToRemoteResult, error) {
	var progressCount int
	var finalResult *apiv1.SaveInspectionToRemoteResult
	for stream.Receive() {
		if stream.Msg().GetProgress() != nil {
			progressCount++
		}
		if r := stream.Msg().GetResult(); r != nil {
			finalResult = r
		}
	}
	return progressCount, finalResult, stream.Err()
}

func pollSaveSyncUntilDone(t *testing.T, client apiv1connect.RemoteStorageServiceClient, jobID string) *apiv1.SaveInspectionToRemoteSyncResponse {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.SaveInspectionToRemoteSync(context.Background(), connect.NewRequest(&apiv1.SaveInspectionToRemoteSyncRequest{
			JobId: proto.String(jobID),
		}))
		if err != nil {
			t.Fatalf("SaveInspectionToRemoteSync(poll) failed: %v", err)
		}
		if resp.Msg.GetIsDone() {
			return resp.Msg
		}
	}
	t.Fatalf("SaveInspectionToRemoteSync(%q) did not complete before deadline", jobID)
	return nil
}
