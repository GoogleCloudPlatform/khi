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
	"context"
	"errors"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1/apiv1connect"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
	"github.com/GoogleCloudPlatform/khi/pkg/server/streamingutil"
)

const remoteStorageSyncFastWait = 50 * time.Millisecond

var _ apiv1connect.RemoteStorageServiceHandler = (*RemoteStorageServiceServer)(nil)

var remoteStorageErrorMappings = []remoteStorageErrorMapping{
	{
		sentinel:    remotestorage.ErrDisabled,
		connectCode: connect.CodeFailedPrecondition,
		protoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_FAILED_PRECONDITION,
	},
	{
		sentinel:    remotestorage.ErrInvalidArgument,
		connectCode: connect.CodeInvalidArgument,
		protoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_INVALID_ARGUMENT,
	},
	{
		sentinel:    remotestorage.ErrInvalidKHIFile,
		connectCode: connect.CodeInvalidArgument,
		protoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_INVALID_ARGUMENT,
	},
	{
		sentinel:    remotestorage.ErrNotFound,
		connectCode: connect.CodeNotFound,
		protoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_NOT_FOUND,
	},
	{
		sentinel:    remotestorage.ErrAlreadyExists,
		connectCode: connect.CodeAlreadyExists,
		protoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_ALREADY_EXISTS,
	},
	{
		sentinel:    remotestorage.ErrOutOfScope,
		connectCode: connect.CodePermissionDenied,
		protoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_OUT_OF_SCOPE,
	},
	{
		sentinel:    remotestorage.ErrPermissionDenied,
		connectCode: connect.CodePermissionDenied,
		protoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_PERMISSION_DENIED,
	},
	{
		sentinel:    remotestorage.ErrReadOnly,
		connectCode: connect.CodePermissionDenied,
		protoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_PERMISSION_DENIED,
	},
	{
		sentinel:    remotestorage.ErrUnauthenticated,
		connectCode: connect.CodeUnauthenticated,
		protoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_UNAUTHENTICATED,
	},
	{
		sentinel:    context.Canceled,
		connectCode: connect.CodeCanceled,
		protoCode:   apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_CANCELED,
	},
}

// RemoteStorageServiceServer implements the apiv1connect.RemoteStorageServiceHandler interface.
type RemoteStorageServiceServer struct {
	manager *remotestorage.Manager
}

type remoteStorageErrorMapping struct {
	sentinel    error
	connectCode connect.Code
	protoCode   apiv1.RemoteStorageErrorCode
}

// NewRemoteStorageServiceServer creates a new RemoteStorageServiceServer backed by manager.
func NewRemoteStorageServiceServer(manager *remotestorage.Manager) *RemoteStorageServiceServer {
	if manager == nil {
		panic("manager is required")
	}
	return &RemoteStorageServiceServer{
		manager: manager,
	}
}

// GetRemoteStorageInfo returns metadata and capabilities of the active remote storage backend, or enabled=false when disabled.
func (s *RemoteStorageServiceServer) GetRemoteStorageInfo(
	ctx context.Context,
	req *connect.Request[apiv1.GetRemoteStorageInfoRequest],
) (*connect.Response[apiv1.GetRemoteStorageInfoResponse], error) {
	info, enabled := s.manager.Info()
	if !enabled {
		return connect.NewResponse(&apiv1.GetRemoteStorageInfoResponse{
			Enabled: proto.Bool(false),
		}), nil
	}

	return connect.NewResponse(&apiv1.GetRemoteStorageInfoResponse{
		Enabled:        proto.Bool(true),
		DisplayName:    proto.String(info.DisplayName),
		Description:    proto.String(info.Description),
		Icon:           proto.String(info.Icon),
		Capabilities:   toProtoRemoteStorageCapabilities(info.Capabilities),
		ParameterSpecs: toProtoRemoteStorageParameterSpecs(info.ParameterSpecs),
	}), nil
}

// ListRemoteEntries lists folders and .khi files under the requested remote storage location.
func (s *RemoteStorageServiceServer) ListRemoteEntries(
	ctx context.Context,
	req *connect.Request[apiv1.ListRemoteEntriesRequest],
) (*connect.Response[apiv1.ListRemoteEntriesResponse], error) {
	msg := req.Msg
	result, err := s.manager.ListEntries(ctx, remotestorage.ListRequest{
		FolderID:   msg.GetFolderId(),
		Query:      msg.GetQuery(),
		PageToken:  msg.GetPageToken(),
		PageSize:   int(msg.GetPageSize()),
		Parameters: msg.GetParameters(),
	})
	if err != nil {
		return nil, toRemoteStorageConnectError(err)
	}

	return connect.NewResponse(&apiv1.ListRemoteEntriesResponse{
		CurrentFolderId:     proto.String(result.CurrentFolderID),
		CurrentFolderName:   proto.String(result.CurrentFolderName),
		RootFolderId:        proto.String(result.RootFolderID),
		Breadcrumbs:         toProtoRemoteStorageBreadcrumbs(result.Breadcrumbs),
		Entries:             toProtoRemoteStorageEntries(result.Entries),
		NextPageToken:       proto.String(result.NextPageToken),
		CurrentFolderWebUrl: proto.String(result.CurrentFolderWebURL),
	}), nil
}

// ImportRemoteInspection downloads a remote .khi archive, registers it locally, and streams progress updates followed by the final metadata.
func (s *RemoteStorageServiceServer) ImportRemoteInspection(
	ctx context.Context,
	req *connect.Request[apiv1.ImportRemoteInspectionRequest],
	stream *connect.ServerStream[apiv1.ImportRemoteInspectionResponse],
) error {
	msg := req.Msg
	importReq := remotestorage.ImportRequest{
		EntryID:    msg.GetEntryId(),
		URI:        msg.GetUri(),
		Parameters: msg.GetParameters(),
	}

	err := streamingutil.StreamJob(
		ctx,
		stream,
		func(jobCtx context.Context, onProgress func(remotestorage.TransferProgress) error) (*remotestorage.ImportResult, error) {
			return s.manager.Import(jobCtx, importReq, onProgress)
		},
		func(progress remotestorage.TransferProgress) *apiv1.ImportRemoteInspectionResponse {
			return &apiv1.ImportRemoteInspectionResponse{
				Payload: &apiv1.ImportRemoteInspectionResponse_Progress{
					Progress: toProtoRemoteTransferProgress(progress),
				},
			}
		},
		func(result *remotestorage.ImportResult) *apiv1.ImportRemoteInspectionResponse {
			return &apiv1.ImportRemoteInspectionResponse{
				Payload: &apiv1.ImportRemoteInspectionResponse_Result{
					Result: toProtoImportRemoteInspectionResult(*result),
				},
			}
		},
	)
	if err != nil {
		return toRemoteStorageConnectError(err)
	}
	return nil
}

// ImportRemoteInspectionSync starts or polls an asynchronous remote inspection import job.
func (s *RemoteStorageServiceServer) ImportRemoteInspectionSync(
	ctx context.Context,
	req *connect.Request[apiv1.ImportRemoteInspectionSyncRequest],
) (*connect.Response[apiv1.ImportRemoteInspectionSyncResponse], error) {
	if !s.manager.Enabled() {
		return nil, toRemoteStorageConnectError(remotestorage.ErrDisabled)
	}
	msg := req.Msg
	importReq := remotestorage.ImportRequest{
		EntryID:    msg.GetEntryId(),
		URI:        msg.GetUri(),
		Parameters: msg.GetParameters(),
	}

	status, err := s.manager.PollImport(ctx, msg.GetJobId(), remoteStorageSyncFastWait, importReq)
	if err != nil {
		return nil, toRemoteStorageConnectError(err)
	}

	res := &apiv1.ImportRemoteInspectionSyncResponse{
		JobId:  proto.String(status.JobID),
		IsDone: proto.Bool(status.IsDone),
	}
	if status.HasProgress {
		res.Progress = toProtoRemoteTransferProgress(status.Progress)
	}
	if status.Err != nil {
		res.ErrorMessage = proto.String(status.Err.Error())
		res.ErrorCode = toProtoRemoteStorageErrorCode(status.Err).Enum()
	} else if status.Result != nil {
		res.Result = toProtoImportRemoteInspectionResult(*status.Result)
	}
	return connect.NewResponse(res), nil
}

// CancelImportRemoteInspectionSync cancels an in-progress asynchronous remote inspection import job.
func (s *RemoteStorageServiceServer) CancelImportRemoteInspectionSync(
	ctx context.Context,
	req *connect.Request[apiv1.CancelImportRemoteInspectionSyncRequest],
) (*connect.Response[apiv1.CancelImportRemoteInspectionSyncResponse], error) {
	if !s.manager.Enabled() {
		return nil, toRemoteStorageConnectError(remotestorage.ErrDisabled)
	}
	if req.Msg.GetJobId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("job_id is required"))
	}

	canceled := s.manager.CancelImport(req.Msg.GetJobId())
	return connect.NewResponse(&apiv1.CancelImportRemoteInspectionSyncResponse{
		Canceled: proto.Bool(canceled),
	}), nil
}

// SaveInspectionToRemote uploads a completed local .khi inspection archive to remote storage, streaming progress updates followed by the saved entry metadata.
func (s *RemoteStorageServiceServer) SaveInspectionToRemote(
	ctx context.Context,
	req *connect.Request[apiv1.SaveInspectionToRemoteRequest],
	stream *connect.ServerStream[apiv1.SaveInspectionToRemoteResponse],
) error {
	msg := req.Msg
	conflictPolicy, err := fromProtoConflictPolicy(msg.GetConflictPolicy())
	if err != nil {
		return toRemoteStorageConnectError(err)
	}
	saveReq := remotestorage.SaveRequest{
		InspectionID:   msg.GetInspectionId(),
		FolderID:       msg.GetFolderId(),
		FileName:       msg.GetFileName(),
		ConflictPolicy: conflictPolicy,
		Parameters:     msg.GetParameters(),
	}

	err = streamingutil.StreamJob(
		ctx,
		stream,
		func(jobCtx context.Context, onProgress func(remotestorage.TransferProgress) error) (*remotestorage.SaveResult, error) {
			return s.manager.Save(jobCtx, saveReq, onProgress)
		},
		func(progress remotestorage.TransferProgress) *apiv1.SaveInspectionToRemoteResponse {
			return &apiv1.SaveInspectionToRemoteResponse{
				Payload: &apiv1.SaveInspectionToRemoteResponse_Progress{
					Progress: toProtoRemoteTransferProgress(progress),
				},
			}
		},
		func(result *remotestorage.SaveResult) *apiv1.SaveInspectionToRemoteResponse {
			return &apiv1.SaveInspectionToRemoteResponse{
				Payload: &apiv1.SaveInspectionToRemoteResponse_Result{
					Result: toProtoSaveInspectionToRemoteResult(*result),
				},
			}
		},
	)
	if err != nil {
		return toRemoteStorageConnectError(err)
	}
	return nil
}

// SaveInspectionToRemoteSync starts or polls an asynchronous inspection save job.
func (s *RemoteStorageServiceServer) SaveInspectionToRemoteSync(
	ctx context.Context,
	req *connect.Request[apiv1.SaveInspectionToRemoteSyncRequest],
) (*connect.Response[apiv1.SaveInspectionToRemoteSyncResponse], error) {
	if !s.manager.Enabled() {
		return nil, toRemoteStorageConnectError(remotestorage.ErrDisabled)
	}
	msg := req.Msg
	var saveReq remotestorage.SaveRequest
	if msg.GetJobId() == "" {
		conflictPolicy, err := fromProtoConflictPolicy(msg.GetConflictPolicy())
		if err != nil {
			return nil, toRemoteStorageConnectError(err)
		}
		saveReq = remotestorage.SaveRequest{
			InspectionID:   msg.GetInspectionId(),
			FolderID:       msg.GetFolderId(),
			FileName:       msg.GetFileName(),
			ConflictPolicy: conflictPolicy,
			Parameters:     msg.GetParameters(),
		}
	}

	status, err := s.manager.PollSave(ctx, msg.GetJobId(), remoteStorageSyncFastWait, saveReq)
	if err != nil {
		return nil, toRemoteStorageConnectError(err)
	}

	res := &apiv1.SaveInspectionToRemoteSyncResponse{
		JobId:  proto.String(status.JobID),
		IsDone: proto.Bool(status.IsDone),
	}
	if status.HasProgress {
		res.Progress = toProtoRemoteTransferProgress(status.Progress)
	}
	if status.Err != nil {
		res.ErrorMessage = proto.String(status.Err.Error())
		res.ErrorCode = toProtoRemoteStorageErrorCode(status.Err).Enum()
	} else if status.Result != nil {
		res.Result = toProtoSaveInspectionToRemoteResult(*status.Result)
	}
	return connect.NewResponse(res), nil
}

// CancelSaveInspectionToRemoteSync cancels an in-progress asynchronous inspection save job.
func (s *RemoteStorageServiceServer) CancelSaveInspectionToRemoteSync(
	ctx context.Context,
	req *connect.Request[apiv1.CancelSaveInspectionToRemoteSyncRequest],
) (*connect.Response[apiv1.CancelSaveInspectionToRemoteSyncResponse], error) {
	if !s.manager.Enabled() {
		return nil, toRemoteStorageConnectError(remotestorage.ErrDisabled)
	}
	if req.Msg.GetJobId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("job_id is required"))
	}

	canceled := s.manager.CancelSave(req.Msg.GetJobId())
	return connect.NewResponse(&apiv1.CancelSaveInspectionToRemoteSyncResponse{
		Canceled: proto.Bool(canceled),
	}), nil
}

func toRemoteStorageConnectError(err error) error {
	for _, mapping := range remoteStorageErrorMappings {
		if errors.Is(err, mapping.sentinel) {
			return connect.NewError(mapping.connectCode, err)
		}
	}
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return connectErr
	}
	return connect.NewError(connect.CodeInternal, err)
}

func toProtoRemoteStorageErrorCode(err error) apiv1.RemoteStorageErrorCode {
	for _, mapping := range remoteStorageErrorMappings {
		if errors.Is(err, mapping.sentinel) {
			return mapping.protoCode
		}
	}
	return apiv1.RemoteStorageErrorCode_REMOTE_STORAGE_ERROR_CODE_INTERNAL
}

func toProtoRemoteStorageCapabilities(caps remotestorage.Capabilities) *apiv1.RemoteStorageCapabilities {
	return &apiv1.RemoteStorageCapabilities{
		CanList:           proto.Bool(caps.CanList),
		CanImport:         proto.Bool(caps.CanImport),
		CanSave:           proto.Bool(caps.CanSave),
		SupportsFolders:   proto.Bool(caps.SupportsFolders),
		SupportsOverwrite: proto.Bool(caps.SupportsOverwrite),
		SupportsUriLookup: proto.Bool(caps.SupportsURILookup),
	}
}

func toProtoRemoteStorageParameterSpecs(specs []remotestorage.ParameterSpec) []*apiv1.RemoteStorageParameterSpec {
	out := make([]*apiv1.RemoteStorageParameterSpec, len(specs))
	for i, spec := range specs {
		out[i] = &apiv1.RemoteStorageParameterSpec{
			Key:          proto.String(spec.Key),
			Label:        proto.String(spec.Label),
			Description:  proto.String(spec.Description),
			Placeholder:  proto.String(spec.Placeholder),
			Required:     proto.Bool(spec.Required),
			DefaultValue: proto.String(spec.DefaultValue),
		}
	}
	return out
}

func toProtoRemoteStorageBreadcrumbs(breadcrumbs []remotestorage.Breadcrumb) []*apiv1.RemoteStorageBreadcrumb {
	out := make([]*apiv1.RemoteStorageBreadcrumb, len(breadcrumbs))
	for i, crumb := range breadcrumbs {
		out[i] = &apiv1.RemoteStorageBreadcrumb{
			FolderId: proto.String(crumb.FolderID),
			Name:     proto.String(crumb.Name),
		}
	}
	return out
}

func toProtoRemoteStorageEntries(entries []remotestorage.Entry) []*apiv1.RemoteStorageEntry {
	out := make([]*apiv1.RemoteStorageEntry, len(entries))
	for i, entry := range entries {
		out[i] = toProtoRemoteStorageEntry(entry)
	}
	return out
}

func toProtoRemoteStorageEntry(entry remotestorage.Entry) *apiv1.RemoteStorageEntry {
	kind := toProtoRemoteStorageEntryKind(entry.Kind)
	pbEntry := &apiv1.RemoteStorageEntry{
		Id:             proto.String(entry.ID),
		Name:           proto.String(entry.Name),
		Kind:           kind.Enum(),
		SizeBytes:      proto.Int64(entry.SizeBytes),
		WebUrl:         proto.String(entry.WebURL),
		ParentFolderId: proto.String(entry.ParentFolderID),
	}
	if !entry.ModifiedTime.IsZero() {
		pbEntry.ModifiedTime = timestamppb.New(entry.ModifiedTime)
	}
	return pbEntry
}

func toProtoRemoteStorageEntryKind(kind remotestorage.EntryKind) apiv1.RemoteStorageEntryKind {
	switch kind {
	case remotestorage.EntryKindFolder:
		return apiv1.RemoteStorageEntryKind_REMOTE_STORAGE_ENTRY_KIND_FOLDER
	case remotestorage.EntryKindInspectionFile:
		return apiv1.RemoteStorageEntryKind_REMOTE_STORAGE_ENTRY_KIND_INSPECTION_FILE
	default:
		return apiv1.RemoteStorageEntryKind_REMOTE_STORAGE_ENTRY_KIND_UNSPECIFIED
	}
}

func toProtoRemoteTransferProgress(progress remotestorage.TransferProgress) *apiv1.RemoteTransferProgress {
	return &apiv1.RemoteTransferProgress{
		ProgressPercentage: proto.Float64(progress.ProgressPercentage),
		BytesTransferred:   proto.Int64(progress.BytesTransferred),
		TotalBytes:         proto.Int64(progress.TotalBytes),
		Message:            proto.String(progress.Message),
	}
}

func toProtoImportRemoteInspectionResult(result remotestorage.ImportResult) *apiv1.ImportRemoteInspectionResult {
	res := &apiv1.ImportRemoteInspectionResult{
		InspectionId:   proto.String(result.InspectionID),
		InspectionName: proto.String(result.InspectionName),
		FileSizeBytes:  proto.Int64(result.FileSizeBytes),
	}
	if result.SourceEntry.ID != "" {
		res.SourceEntry = toProtoRemoteStorageEntry(result.SourceEntry)
	}
	return res
}

func toProtoSaveInspectionToRemoteResult(result remotestorage.SaveResult) *apiv1.SaveInspectionToRemoteResult {
	return &apiv1.SaveInspectionToRemoteResult{
		SavedEntry:  toProtoRemoteStorageEntry(result.SavedEntry),
		Overwritten: proto.Bool(result.Overwritten),
	}
}

func fromProtoConflictPolicy(policy apiv1.RemoteSaveConflictPolicy) (remotestorage.ConflictPolicy, error) {
	switch policy {
	case apiv1.RemoteSaveConflictPolicy_REMOTE_SAVE_CONFLICT_POLICY_UNSPECIFIED,
		apiv1.RemoteSaveConflictPolicy_REMOTE_SAVE_CONFLICT_POLICY_FAIL:
		return remotestorage.ConflictPolicyFail, nil
	case apiv1.RemoteSaveConflictPolicy_REMOTE_SAVE_CONFLICT_POLICY_OVERWRITE:
		return remotestorage.ConflictPolicyOverwrite, nil
	case apiv1.RemoteSaveConflictPolicy_REMOTE_SAVE_CONFLICT_POLICY_RENAME:
		return remotestorage.ConflictPolicyRename, nil
	default:
		return remotestorage.ConflictPolicyFail, fmt.Errorf("%w: unknown conflict policy %v", remotestorage.ErrInvalidArgument, policy)
	}
}
