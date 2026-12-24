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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/inspectionserver"
)

type metadataObserver struct {
	mu        sync.Mutex
	snapshots []metadata.Snapshot
}

func (o *metadataObserver) middleware() mcpsdk.Middleware {
	return func(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
		return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
			ctx, rec := metadata.WithRecorder(ctx)
			res, err := next(ctx, method, req)
			if method == "tools/call" || method == "resources/read" {
				o.mu.Lock()
				o.snapshots = append(o.snapshots, rec.Snapshot())
				o.mu.Unlock()
			}
			return res, err
		}
	}
}

func (o *metadataObserver) reset() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.snapshots = nil
}

func (o *metadataObserver) single(t *testing.T) metadata.Snapshot {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.snapshots) != 1 {
		t.Fatalf("recorded %d snapshots, want 1: %+v", len(o.snapshots), o.snapshots)
	}
	return o.snapshots[0]
}

func newObservedInMemorySession(t *testing.T, middlewares []mcpsdk.Middleware, handlers ...DomainHandler) *mcpsdk.ClientSession {
	t.Helper()
	srv := mcpsdk.NewServer(&mcpsdk.Implementation{
		Name:    "test-server",
		Version: "1.0.0",
	}, nil)
	if len(middlewares) > 0 {
		srv.AddReceivingMiddleware(middlewares...)
	}
	for _, h := range handlers {
		h.Register(srv)
	}
	clientTransport, serverTransport := mcpsdk.NewInMemoryTransports()
	serverSession, err := srv.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("failed to connect in-memory server: %v", err)
	}
	t.Cleanup(func() {
		if err := serverSession.Close(); err != nil {
			t.Errorf("serverSession.Close() failed: %v", err)
		}
	})
	return connectClient(t, t.Context(), clientTransport)
}

func newDetailWorkbenchManager(t *testing.T, padding string) *workbench.WorkbenchManager {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inspection.khi")
	if err := os.WriteFile(path, detailInspection(t, padding), 0600); err != nil {
		t.Fatalf("failed to write test inspection: %v", err)
	}
	inspServer := inspectionserver.NewServer(t)
	store := inspectioncore.NewFileSystemInspectionResultRepository(path)
	inspServer.RegisterImportedInspection(detailInspectionID, store, typedmap.NewTypedMap().AsReadonly())
	indexManager := workbench.NewInspectionIndexManager(inspServer, t.TempDir())
	manager := workbench.NewWorkbenchManager(inspServer, indexManager, 64*1024*1024)
	t.Cleanup(indexManager.Wait)
	t.Cleanup(func() {
		if wb, err := manager.Get(detailInspectionID, workbench.AccessorMCP); err == nil {
			wb.Close()
		}
	})
	return manager
}

// TestMetadataMiddleware_ResourceTemplates verifies AddResource and AddResourceTemplate record matched URIs and URI templates while leaving unmatched URIs empty.
func TestMetadataMiddleware_ResourceTemplates(t *testing.T) {
	inspServer, err := coreinspection.NewServer(nil)
	if err != nil {
		t.Fatalf("failed to create inspection task server: %v", err)
	}
	mdMap := typedmap.NewTypedMap()
	typedmap.Set(mdMap, inspectionmetadata.HeaderMetadataKey, &inspectionmetadata.HeaderMetadata{
		InspectionName: "prod-cluster-1",
		InspectionType: "Google Kubernetes Engine",
	})
	prog := inspectionmetadata.NewProgress()
	if err := prog.MarkDone(); err != nil {
		t.Fatalf("prog.MarkDone() failed: %v", err)
	}
	typedmap.Set(mdMap, inspectionmetadata.ProgressMetadataKey, prog)
	inspServer.RegisterImportedInspection("insp-1", nil, mdMap.AsReadonly())

	obs := &metadataObserver{}
	session := newObservedInMemorySession(t, []mcpsdk.Middleware{obs.middleware()}, NewInspectionHandler(inspServer, nil, nil, ""))

	testCases := []struct {
		name    string
		uri     string
		wantErr bool
		want    metadata.Snapshot
	}{
		// Records static URI for inspection types listing.
		{
			name:    "static inspection-types URI",
			uri:     "khi://inspection-types",
			wantErr: false,
			want: metadata.Snapshot{
				ResourceTemplate: "khi://inspection-types",
			},
		},
		// Records static URI for inspections listing.
		{
			name:    "static inspections URI",
			uri:     "khi://inspections",
			wantErr: false,
			want: metadata.Snapshot{
				ResourceTemplate: "khi://inspections",
			},
		},
		// Records RFC 6570 template URI when the inspection exists.
		{
			name:    "matched template URI for existing inspection",
			uri:     "khi://inspections/insp-1",
			wantErr: false,
			want: metadata.Snapshot{
				ResourceTemplate: "khi://inspections/{id}",
			},
		},
		// Records RFC 6570 template URI even when the handler returns ResourceNotFoundError.
		{
			name:    "matched template URI for missing inspection",
			uri:     "khi://inspections/missing-id",
			wantErr: true,
			want: metadata.Snapshot{
				ResourceTemplate: "khi://inspections/{id}",
			},
		},
		// Leaves ResourceTemplate empty when no resource or template matches the requested URI.
		{
			name:    "completely unmatched URI leaves ResourceTemplate empty",
			uri:     "khi://unknown/resource",
			wantErr: true,
			want:    metadata.Snapshot{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			obs.reset()

			_, err := session.ReadResource(t.Context(), &mcpsdk.ReadResourceParams{
				URI: tc.uri,
			})

			if (err != nil) != tc.wantErr {
				t.Fatalf("ReadResource(%q) error = %v, wantErr %v", tc.uri, err, tc.wantErr)
			}
			got := obs.single(t)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("metadata snapshot mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestMetadataMiddleware_HasMorePagination verifies HasMore is true when pageToken is emitted and false on the final page.
func TestMetadataMiddleware_HasMorePagination(t *testing.T) {
	mgr := newDetailWorkbenchManager(t, "")
	obs := &metadataObserver{}
	session := newObservedInMemorySession(t, []mcpsdk.Middleware{obs.middleware()}, NewWorkbenchHandler(WorkbenchHandlerConfig{Manager: mgr}))

	testCases := []struct {
		name string
		tool string
	}{
		// Records HasMore true on page 1 and false on the final page for get_timeline_logs.
		{
			name: "get_timeline_logs",
			tool: "get_timeline_logs",
		},
		// Records HasMore true on page 1 and false on the final page for get_resource_revisions.
		{
			name: "get_resource_revisions",
			tool: "get_resource_revisions",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			args := map[string]any{
				"timelineId": "1",
				"pageSize":   1,
			}
			obs.reset()

			first := callDetailTool(t, session, tc.tool, args)
			gotFirst := obs.single(t)

			wantFirst := metadata.Snapshot{
				HasMore: true,
			}
			if diff := cmp.Diff(wantFirst, gotFirst); diff != "" {
				t.Errorf("%s page 1 metadata mismatch (-want +got):\n%s", tc.tool, diff)
			}
			token, err := strconv.Unquote(detailFooter(first, "pageToken"))
			if err != nil || token == "" {
				t.Fatalf("%s page 1 missing pageToken footer, got %q", tc.tool, detailFooter(first, "pageToken"))
			}

			args["pageToken"] = token
			obs.reset()

			second := callDetailTool(t, session, tc.tool, args)
			gotSecond := obs.single(t)

			if tail := detailFooter(second, "pageToken"); tail != "" {
				t.Errorf("%s page 2 unexpected pageToken footer %q", tc.tool, tail)
			}
			wantSecond := metadata.Snapshot{
				HasMore: false,
			}
			if diff := cmp.Diff(wantSecond, gotSecond); diff != "" {
				t.Errorf("%s page 2 metadata mismatch (-want +got):\n%s", tc.tool, diff)
			}
		})
	}
}

// TestMetadataMiddleware_HasMoreByteChunks verifies HasMore is true when byteOffset is emitted and false on the final chunk.
func TestMetadataMiddleware_HasMoreByteChunks(t *testing.T) {
	padding := strings.Repeat("abc", 24000)
	mgr := newDetailWorkbenchManager(t, padding)
	obs := &metadataObserver{}
	session := newObservedInMemorySession(t, []mcpsdk.Middleware{obs.middleware()}, NewWorkbenchHandler(WorkbenchHandlerConfig{Manager: mgr}))

	testCases := []struct {
		name string
		tool string
		args map[string]any
	}{
		// Records HasMore true on truncated chunks and false on the final chunk for get_log.
		{
			name: "get_log",
			tool: "get_log",
			args: map[string]any{
				"logId": "2",
			},
		},
		// Records HasMore true on truncated chunks and false on the final chunk for get_resource_manifest.
		{
			name: "get_resource_manifest",
			tool: "get_resource_manifest",
			args: map[string]any{
				"timelineId":    "1",
				"revisionIndex": 1,
			},
		},
		// Records HasMore true on truncated chunks and false on the final chunk for get_resource_diff.
		{
			name: "get_resource_diff",
			tool: "get_resource_diff",
			args: map[string]any{
				"timelineId":    "1",
				"revisionIndex": 1,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			args := make(map[string]any, len(tc.args)+1)
			for k, v := range tc.args {
				args[k] = v
			}

			var sawTruncated, sawFinal bool
			for range 4 {
				obs.reset()

				markdown := callDetailTool(t, session, tc.tool, args)
				gotSnap := obs.single(t)
				tail := detailFooter(markdown, "byteOffset")

				wantSnap := metadata.Snapshot{
					HasMore: tail != "",
				}
				if diff := cmp.Diff(wantSnap, gotSnap); diff != "" {
					t.Errorf("%s chunk metadata mismatch (-want +got):\n%s", tc.tool, diff)
				}
				if tail == "" {
					sawFinal = true
					break
				}
				sawTruncated = true
				offset, err := strconv.Atoi(tail)
				if err != nil {
					t.Fatalf("%s returned invalid byteOffset %q: %v", tc.tool, tail, err)
				}
				args["byteOffset"] = offset
			}
			if !sawTruncated || !sawFinal {
				t.Errorf("%s pagination coverage sawTruncated=%v, sawFinal=%v; want both true", tc.tool, sawTruncated, sawFinal)
			}
		})
	}
}

// TestMetadataMiddleware_RenderTimelinesDoesNotSetHasMore verifies render_timelines maxNodes omission never sets HasMore.
func TestMetadataMiddleware_RenderTimelinesDoesNotSetHasMore(t *testing.T) {
	mgr := newDetailWorkbenchManager(t, "")
	renderer := &fakeTimelineImageRenderer{
		result: &TimelineRenderResult{
			PNGBytes:        []byte{0x89, 0x50, 0x4E, 0x47},
			RenderedCount:   50,
			TotalMatched:    120,
			HasMore:         true,
			ViewStartTimeMs: time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC).UnixMilli(),
			ViewEndTimeMs:   time.Date(2026, 10, 1, 10, 5, 0, 0, time.UTC).UnixMilli(),
		},
	}
	assetStore := NewAssetStore(testAssetBaseURL, time.Minute)
	obs := &metadataObserver{}
	wbHandler := NewWorkbenchHandler(WorkbenchHandlerConfig{
		Manager:    mgr,
		Renderer:   renderer,
		AssetStore: assetStore,
		BaseURL:    testServerBaseURL,
	})
	session := newObservedInMemorySession(t, []mcpsdk.Middleware{obs.middleware()}, wbHandler)

	res, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "render_timelines",
		Arguments: map[string]any{
			"inspectionId": detailInspectionID,
		},
	})

	if err != nil {
		t.Fatalf("CallTool(render_timelines) unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatalf("CallTool(render_timelines) returned tool error: %+v", res)
	}
	got := obs.single(t)
	if diff := cmp.Diff(metadata.Snapshot{}, got); diff != "" {
		t.Errorf("render_timelines metadata mismatch (-want +got):\n%s", diff)
	}
}

// TestMetadataMiddleware_ErrorCodes verifies observing middleware receives machine-readable ErrorCode values across standard, CEL, auth, loading, and scene errors.
func TestMetadataMiddleware_ErrorCodes(t *testing.T) {
	inspServer, err := coreinspection.NewServer(&inspectioncore.IOConfig{
		TemporaryFolder: t.TempDir(),
		DataDestination: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("failed to create inspection task server: %v", err)
	}
	if err := inspServer.AddInspectionType(coreinspection.InspectionType{
		Id:       "gcp-gke",
		Name:     "Google Kubernetes Engine",
		Priority: 100,
	}); err != nil {
		t.Fatalf("failed to add inspection type: %v", err)
	}
	authFailTask := coretask.Define(
		taskid.NewDefaultImplementationID[any]("auth-fail-feature"),
		func(_ *coretask.Binder) func(ctx context.Context) (any, error) {
			return func(ctx context.Context) (any, error) {
				return nil, status.Error(codes.Unauthenticated, "expired credentials")
			}
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:          "Auth Fail Feature",
			Description:    "Fails with auth error",
			Order:          1,
			DefaultEnabled: true,
		}),
	)
	if err := inspServer.AddTask(authFailTask); err != nil {
		t.Fatalf("failed to add auth fail task: %v", err)
	}
	approvalFailTask := coretask.Define(
		taskid.NewDefaultImplementationID[any]("approval-fail-feature"),
		func(_ *coretask.Binder) func(ctx context.Context) (any, error) {
			return func(_ context.Context) (any, error) {
				return nil, &popup.ErrApprovalRequired{
					Request: popup.ConfirmRequest{Key: "step/meta", Title: "Meta Approval"},
				}
			}
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:       "Approval Fail Feature",
			Description: "Fails with approval required error",
			Order:       2,
		}),
	)
	if err := inspServer.AddTask(approvalFailTask); err != nil {
		t.Fatalf("failed to add approval fail task: %v", err)
	}
	authInspectionID, err := inspServer.CreateInspection("gcp-gke")
	if err != nil {
		t.Fatalf("CreateInspection() failed: %v", err)
	}
	approvalInspectionID, err := inspServer.CreateInspection("gcp-gke")
	if err != nil {
		t.Fatalf("CreateInspection() failed: %v", err)
	}
	if err := inspServer.GetInspection(approvalInspectionID).SetFeatureList([]string{"approval-fail-feature#default"}); err != nil {
		t.Fatalf("SetFeatureList() failed: %v", err)
	}

	mgr := newDetailWorkbenchManager(t, "")
	renderer := &fakeTimelineImageRenderer{
		result: &TimelineRenderResult{
			PNGBytes:      []byte{0x89, 0x50, 0x4E, 0x47},
			RenderedCount: 1,
		},
	}
	assetStore := NewAssetStore(testAssetBaseURL, time.Minute)
	obs := &metadataObserver{}
	session := newObservedInMemorySession(
		t,
		[]mcpsdk.Middleware{obs.middleware()},
		NewInspectionHandler(inspServer, nil, assetStore, ""),
		NewConfirmationHandler(popup.NewApprovalStore()),
		NewWorkbenchHandler(WorkbenchHandlerConfig{
			Manager:    mgr,
			Renderer:   renderer,
			AssetStore: assetStore,
			BaseURL:    testServerBaseURL,
		}),
	)

	testCases := []struct {
		name     string
		tool     string
		args     map[string]any
		wantCode string
	}{
		// Records INVALID_ARGUMENT for standard mdtemplate.ErrorResult validation errors.
		{
			name: "standard ErrorResult INVALID_ARGUMENT",
			tool: "search_timelines",
			args: map[string]any{
				"inspectionId": "",
			},
			wantCode: "INVALID_ARGUMENT",
		},
		// Records INSPECTION_NOT_FOUND when updating features on an unknown inspection.
		{
			name: "standard ErrorResult INSPECTION_NOT_FOUND",
			tool: "update_inspection_features",
			args: map[string]any{
				"inspectionId":      "unknown-insp",
				"enabledFeatureIds": []string{"auth-fail-feature#default"},
			},
			wantCode: "INSPECTION_NOT_FOUND",
		},
		// Records INVALID_CEL for malformed CEL filter expressions.
		{
			name: "CELErrorResult INVALID_CEL",
			tool: "search_timelines",
			args: map[string]any{
				"inspectionId": detailInspectionID,
				"filter": map[string]any{
					"timelineQuery": "invalid &&& syntax",
				},
			},
			wantCode: "INVALID_CEL",
		},
		// Records GOOGLE_CLOUD_AUTH from ErrorToolResult when dry_run_inspection encounters unauthenticated error.
		{
			name: "ErrorToolResult GOOGLE_CLOUD_AUTH",
			tool: "dry_run_inspection",
			args: map[string]any{
				"inspectionId": authInspectionID,
			},
			wantCode: "GOOGLE_CLOUD_AUTH",
		},
		// Records SCENE_NOT_FOUND from scene.Store.MergePatch when patching a missing scene.
		{
			name: "scene store SCENE_NOT_FOUND",
			tool: "render_timelines",
			args: map[string]any{
				"parentSceneId": "scn_missing",
			},
			wantCode: "SCENE_NOT_FOUND",
		},
		// Records INVALID_ARGUMENT from scene palette validation inside scene.Resolve.
		{
			name: "scene palette INVALID_ARGUMENT",
			tool: "render_timelines",
			args: map[string]any{
				"inspectionId": detailInspectionID,
				"annotations": map[string]any{
					"palette": []map[string]any{
						{
							"id":    "bad",
							"color": "not-a-color",
						},
					},
				},
			},
			wantCode: "INVALID_ARGUMENT",
		},
		// Records UNKNOWN_PALETTE_ID when a scene marker references an unregistered palette ID.
		{
			name: "scene resolver UNKNOWN_PALETTE_ID",
			tool: "render_timelines",
			args: map[string]any{
				"inspectionId": detailInspectionID,
				"annotations": map[string]any{
					"markers": []map[string]any{
						{
							"label":     "Incident",
							"paletteId": "unregistered",
							"anchor": map[string]any{
								"time": "2026-10-01T10:00:00Z",
							},
						},
					},
				},
			},
			wantCode: "UNKNOWN_PALETTE_ID",
		},
		// Records INSPECTION_NOT_STARTED when export_inspection targets an unstarted inspection.
		{
			name: "export_inspection INSPECTION_NOT_STARTED",
			tool: "export_inspection",
			args: map[string]any{
				"inspectionId": authInspectionID,
			},
			wantCode: "INSPECTION_NOT_STARTED",
		},
		// Records INSPECTION_NOT_FOUND when export_inspection targets an unknown inspection.
		{
			name: "export_inspection INSPECTION_NOT_FOUND",
			tool: "export_inspection",
			args: map[string]any{
				"inspectionId": "unknown-export-insp",
			},
			wantCode: "INSPECTION_NOT_FOUND",
		},
		// Records APPROVAL_REQUIRED when dry_run_inspection encounters ErrApprovalRequired.
		{
			name: "dry_run_inspection APPROVAL_REQUIRED",
			tool: "dry_run_inspection",
			args: map[string]any{
				"inspectionId": approvalInspectionID,
			},
			wantCode: "APPROVAL_REQUIRED",
		},
		// Records APPROVAL_REQUIRED when run_inspection encounters ErrApprovalRequired.
		{
			name: "run_inspection APPROVAL_REQUIRED",
			tool: "run_inspection",
			args: map[string]any{
				"inspectionId": approvalInspectionID,
			},
			wantCode: "APPROVAL_REQUIRED",
		},
		// Records APPROVAL_REQUIRED when request_file_upload encounters ErrApprovalRequired.
		{
			name: "request_file_upload APPROVAL_REQUIRED",
			tool: "request_file_upload",
			args: map[string]any{
				"inspectionId": approvalInspectionID,
				"fieldId":      "log-file",
			},
			wantCode: "APPROVAL_REQUIRED",
		},
		// Records CONFIRMATION_NOT_FOUND when approve_confirmation targets an unknown key.
		{
			name: "approve_confirmation CONFIRMATION_NOT_FOUND",
			tool: "approve_confirmation",
			args: map[string]any{
				"key": "unknown-key",
			},
			wantCode: "CONFIRMATION_NOT_FOUND",
		},
		// Records TIMELINE_NOT_FOUND when render_timelines specifies an unknown timelineId.
		{
			name: "render_timelines TIMELINE_NOT_FOUND",
			tool: "render_timelines",
			args: map[string]any{
				"inspectionId": detailInspectionID,
				"timelineIds":  []string{"999999"},
			},
			wantCode: "TIMELINE_NOT_FOUND",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			obs.reset()

			res, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{
				Name:      tc.tool,
				Arguments: tc.args,
			})

			if err != nil {
				t.Fatalf("CallTool(%s) unexpected error: %v", tc.tool, err)
			}
			if !res.IsError {
				t.Fatalf("CallTool(%s) IsError = false, want true", tc.tool)
			}
			want := metadata.Snapshot{
				ErrorCode: tc.wantCode,
			}
			if diff := cmp.Diff(want, obs.single(t)); diff != "" {
				t.Errorf("CallTool(%s) metadata mismatch (-want +got):\n%s", tc.tool, diff)
			}
		})
	}
}

// TestMetadataMiddleware_WorkbenchLoadingErrorCode verifies WORKBENCH_LOADING is recorded when workbench loading exceeds waitTimeout.
func TestMetadataMiddleware_WorkbenchLoadingErrorCode(t *testing.T) {
	mgr, blockedInspectionID, _ := newBlockingTestWorkbenchManager(t)
	wbHandler := NewWorkbenchHandler(WorkbenchHandlerConfig{Manager: mgr})
	wbHandler.waitTimeout = 0
	obs := &metadataObserver{}
	session := newObservedInMemorySession(t, []mcpsdk.Middleware{obs.middleware()}, wbHandler)

	res, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "search_timelines",
		Arguments: map[string]any{
			"inspectionId": blockedInspectionID,
		},
	})

	if err != nil {
		t.Fatalf("CallTool(search_timelines) unexpected error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("CallTool(search_timelines) IsError = false, want true")
	}
	want := metadata.Snapshot{
		ErrorCode: "WORKBENCH_LOADING",
	}
	if diff := cmp.Diff(want, obs.single(t)); diff != "" {
		t.Errorf("WORKBENCH_LOADING metadata mismatch (-want +got):\n%s", diff)
	}
}

// TestMetadataMiddleware_ValidationSummary verifies validate_report records ValidationSummary counts for single and deduplicated multi-inspection grounding, reports with findings, and skips summary on validation input errors.
func TestMetadataMiddleware_ValidationSummary(t *testing.T) {
	server := inspectionserver.NewServer(t)
	registerTestValidateArchive(t, server, "insp-1", "deployment created", map[string]string{
		"pod": "pod-alpha",
	})
	registerTestValidateArchive(t, server, "insp-2", "deployment updated", map[string]string{
		"pod": "pod-beta",
	})
	indexMgr := workbench.NewInspectionIndexManager(server, t.TempDir())
	mgr := workbench.NewWorkbenchManager(server, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)
	obs := &metadataObserver{}
	reportUploadStore := NewReportUploadStore(testReportUploadBaseURL, DefaultMaxReportUploadBytes, DefaultReportUploadTTL)
	uploadedGrant := reportUploadStore.Issue()
	uploadRec := httptest.NewRecorder()
	uploadToken := strings.TrimPrefix(uploadedGrant.URL, testReportUploadBaseURL)
	reportUploadStore.ServeUpload(uploadRec, httptest.NewRequest(http.MethodPut, uploadedGrant.URL, strings.NewReader("Uploaded `pod-alpha` and `hallucinated-upload-pod`.")), uploadToken)
	if uploadRec.Code != http.StatusOK {
		t.Fatalf("ServeUpload() status = %d, want 200", uploadRec.Code)
	}
	pendingGrant := reportUploadStore.Issue()
	session := newObservedInMemorySession(t, []mcpsdk.Middleware{obs.middleware()}, NewWorkbenchHandler(WorkbenchHandlerConfig{
		Manager:           mgr,
		ReportUploadStore: reportUploadStore,
	}))

	testCases := []struct {
		name        string
		args        map[string]any
		wantIsError bool
		want        metadata.Snapshot
	}{
		// Records zero findings when every inline code span exists across a single inspection.
		{
			name: "grounded single-inspection report with zero findings",
			args: map[string]any{
				"inspectionIds": []string{"insp-1"},
				"report":        "Observed `deployment created` on `pod-alpha`.",
			},
			wantIsError: false,
			want: metadata.Snapshot{
				ValidationSummary: &metadata.ValidationSummary{
					InspectionCount:      1,
					CheckedSpanCount:     2,
					TotalFindings:        0,
					LogExistenceFindings: 0,
				},
			},
		},
		// Records deduplicated InspectionCount across multiple inspections when repeated IDs are provided.
		{
			name: "multi-inspection report records deduplicated inspection count",
			args: map[string]any{
				"inspectionIds": []string{" insp-1 ", "insp-2", "insp-1"},
				"report":        "Correlated `pod-alpha` with `pod-beta`.",
			},
			wantIsError: false,
			want: metadata.Snapshot{
				ValidationSummary: &metadata.ValidationSummary{
					InspectionCount:      2,
					CheckedSpanCount:     2,
					TotalFindings:        0,
					LogExistenceFindings: 0,
				},
			},
		},
		// Records total and log-existence findings when ungrounded spans appear in the report.
		{
			name: "report with ungrounded findings",
			args: map[string]any{
				"inspectionIds": []string{"insp-1"},
				"report":        "Saw `deployment created` on `hallucinated-pod-1` and `hallucinated-pod-2`.",
			},
			wantIsError: false,
			want: metadata.Snapshot{
				ValidationSummary: &metadata.ValidationSummary{
					InspectionCount:      1,
					CheckedSpanCount:     3,
					TotalFindings:        2,
					LogExistenceFindings: 2,
					ErrorFindings:        2,
				},
			},
		},
		// Records zero checked spans for prose-only reports without inline code spans.
		{
			name: "prose report with zero inline code spans",
			args: map[string]any{
				"inspectionIds": []string{"insp-1"},
				"report":        "The deployment completed without errors.",
			},
			wantIsError: false,
			want: metadata.Snapshot{
				ValidationSummary: &metadata.ValidationSummary{
					InspectionCount:      1,
					CheckedSpanCount:     0,
					TotalFindings:        0,
					LogExistenceFindings: 0,
				},
			},
		},
		// Records INVALID_ARGUMENT and leaves ValidationSummary nil when inspectionIds is empty.
		{
			name: "empty inspectionIds records ErrorCode without ValidationSummary",
			args: map[string]any{
				"inspectionIds": []string{},
				"report":        "Pod `hallucinated-pod-1` failed.",
			},
			wantIsError: true,
			want: metadata.Snapshot{
				ErrorCode: "INVALID_ARGUMENT",
			},
		},
		// Records ValidationSummary counts computed from an uploaded Markdown report referenced by reportUploadId.
		{
			name: "uploaded report records ValidationSummary from uploaded spans",
			args: map[string]any{
				"inspectionIds":  []string{"insp-1"},
				"reportUploadId": uploadedGrant.ReportUploadID,
			},
			wantIsError: false,
			want: metadata.Snapshot{
				ValidationSummary: &metadata.ValidationSummary{
					InspectionCount:      1,
					CheckedSpanCount:     2,
					TotalFindings:        1,
					LogExistenceFindings: 1,
					ErrorFindings:        1,
				},
			},
		},
		// Records REPORT_UPLOAD_PENDING and leaves ValidationSummary nil when the report has not been uploaded yet.
		{
			name: "pending reportUploadId records ErrorCode without ValidationSummary",
			args: map[string]any{
				"inspectionIds":  []string{"insp-1"},
				"reportUploadId": pendingGrant.ReportUploadID,
			},
			wantIsError: true,
			want: metadata.Snapshot{
				ErrorCode: "REPORT_UPLOAD_PENDING",
			},
		},
		// Records INSPECTION_NOT_FOUND and leaves ValidationSummary nil when an inspection ID is unknown.
		{
			name: "unknown inspectionId records ErrorCode without ValidationSummary",
			args: map[string]any{
				"inspectionIds": []string{"insp-1", "missing-insp"},
				"report":        "Pod `pod-alpha` failed.",
			},
			wantIsError: true,
			want: metadata.Snapshot{
				ErrorCode: "INSPECTION_NOT_FOUND",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			obs.reset()

			res, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{
				Name:      "validate_report",
				Arguments: tc.args,
			})

			if err != nil {
				t.Fatalf("CallTool(validate_report) unexpected error: %v", err)
			}
			if res.IsError != tc.wantIsError {
				t.Fatalf("CallTool(validate_report) IsError = %v, want %v", res.IsError, tc.wantIsError)
			}
			if diff := cmp.Diff(tc.want, obs.single(t)); diff != "" {
				t.Errorf("validate_report metadata mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestMetadataMiddleware_NestedMiddlewaresShareRecorder verifies multiple receiving middlewares calling WithRecorder observe the same recorded metadata.
func TestMetadataMiddleware_NestedMiddlewaresShareRecorder(t *testing.T) {
	mgr := newDetailWorkbenchManager(t, "")
	outerObs := &metadataObserver{}
	innerObs := &metadataObserver{}
	session := newObservedInMemorySession(
		t,
		[]mcpsdk.Middleware{outerObs.middleware(), innerObs.middleware()},
		NewWorkbenchHandler(WorkbenchHandlerConfig{Manager: mgr}),
	)

	res, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "search_timelines",
		Arguments: map[string]any{
			"inspectionId": "",
		},
	})

	if err != nil {
		t.Fatalf("CallTool(search_timelines) unexpected error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("CallTool(search_timelines) IsError = false, want true")
	}
	want := metadata.Snapshot{
		ErrorCode: "INVALID_ARGUMENT",
	}
	if diff := cmp.Diff(want, outerObs.single(t)); diff != "" {
		t.Errorf("outer middleware metadata mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(want, innerObs.single(t)); diff != "" {
		t.Errorf("inner middleware metadata mismatch (-want +got):\n%s", diff)
	}
}
