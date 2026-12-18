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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/formtask"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/logger"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/progress"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/server/chunkedupload"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/upload"
	"github.com/GoogleCloudPlatform/khi/pkg/server/uploadurl"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var inspectionTemplates = mdtemplate.MustParse(templateFS, "templates/*.md.tmpl")

func TestMain(m *testing.M) {
	// The inspection runner registers per-task loggers on the global KHI logger.
	logger.InitGlobalKHILogger()
	os.Exit(m.Run())
}

// verifyTemplateGolden renders templateName with data and compares it against goldenFile.
func verifyTemplateGolden(t *testing.T, templateName string, data any, goldenFile string) {
	t.Helper()
	got, err := inspectionTemplates.Render(templateName, data)
	if err != nil {
		t.Fatalf("failed to render %s: %v", templateName, err)
	}
	want := readGolden(t, goldenFile)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("%s mismatch (-want +got):\n%s", templateName, diff)
	}
}

// readGolden reads a golden file and trims trailing newlines to match rendered template output.
func readGolden(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read golden file %s: %v", path, err)
	}
	return strings.TrimRight(string(b), "\r\n")
}

// connectClient connects an MCP test client over transport and registers session cleanup.
func connectClient(t *testing.T, ctx context.Context, transport mcpsdk.Transport) *mcpsdk.ClientSession {
	t.Helper()
	client := mcpsdk.NewClient(&mcpsdk.Implementation{
		Name:    "test-client",
		Version: "1.0.0",
	}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("client.Connect() failed: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// readResourceText reads uri from session and returns its single text content.
func readResourceText(t *testing.T, ctx context.Context, session *mcpsdk.ClientSession, uri string) string {
	t.Helper()
	res, err := session.ReadResource(ctx, &mcpsdk.ReadResourceParams{URI: uri})
	if err != nil {
		t.Fatalf("ReadResource(%q) failed: %v", uri, err)
	}
	if len(res.Contents) != 1 {
		t.Fatalf("ReadResource(%q) returned %d contents, want 1", uri, len(res.Contents))
	}
	return res.Contents[0].Text
}

// waitDoneText returns the expected wait_inspection text for a completed inspection.
func waitDoneText(id string) string {
	return fmt.Sprintf("# Inspection `%s`\n\nStatus: DONE. Read `khi://inspections/%s` for the summary.", id, id)
}

// extractInspectionID returns the inspection ID from the heading of a create_inspection result.
func extractInspectionID(t *testing.T, text string) string {
	t.Helper()
	const prefix = "# Inspection `"
	start := strings.Index(text, prefix)
	if start == -1 {
		t.Fatalf("could not find inspection ID start in %q", text)
	}
	rem := text[start+len(prefix):]
	end := strings.Index(rem, "`")
	if end == -1 {
		t.Fatalf("could not find inspection ID end in %q", text)
	}
	return rem[:end]
}

// toolResultText returns the single text content and the error flag of a tool result.
func toolResultText(t *testing.T, name string, res *mcpsdk.CallToolResult) (string, bool) {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("%s returned %d contents, want 1", name, len(res.Content))
	}
	content, ok := res.Content[0].(*mcpsdk.TextContent)
	if !ok {
		t.Fatalf("%s content type = %T, want *mcpsdk.TextContent", name, res.Content[0])
	}
	return content.Text, res.IsError
}

// callTool calls the named tool and returns its text content and error flag.
func callTool(t *testing.T, ctx context.Context, session *mcpsdk.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil {
		t.Fatalf("session.CallTool(%s) failed: %v", name, err)
	}
	return toolResultText(t, name, res)
}

// checkToolResult compares the full text and error flag of a tool result.
func checkToolResult(t *testing.T, name string, gotText string, gotIsError bool, wantText string, wantIsError bool) {
	t.Helper()
	if gotIsError != wantIsError {
		t.Errorf("%s isError = %v, want %v", name, gotIsError, wantIsError)
	}
	if diff := cmp.Diff(wantText, gotText); diff != "" {
		t.Errorf("%s mismatch (-want +got):\n%s", name, diff)
	}
}

// requireInspectionID stops a dependent subtest when an earlier subtest failed to create the inspection.
func requireInspectionID(t *testing.T, id string) {
	t.Helper()
	if id == "" {
		t.Fatal("inspection ID is empty because an earlier subtest failed")
	}
}

// featuresText builds the expected create_inspection and update_inspection_features output with enabledIDs marked as "yes".
func featuresText(id, name string, enabledIDs ...string) string {
	enabled := make(map[string]bool, len(enabledIDs))
	for _, eid := range enabledIDs {
		enabled[eid] = true
	}
	specs := []struct {
		id, name, desc string
	}{
		{blockingFeatureID, "Kubernetes Audit Logs", "Audit logs"},
		{authFailFeatureID, "Auth Fail Feature", "Fails with auth error"},
		{doneFeatureID, "Done Feature", "Succeeds immediately"},
		{failFeatureID, "Fail Feature", "Fails in run mode"},
		{untitledFailFeatureID, "Untitled Fail Feature", "Fails in run mode without a title"},
		{fileFeatureID, "File Feature", "Reads an uploaded JSONL file"},
	}
	rows := make([]string, len(specs))
	for i, s := range specs {
		flag := "no"
		if enabled[s.id] {
			flag = "yes"
		}
		rows[i] = fmt.Sprintf("| `%s` | %s | %s |  |  | %s |", s.id, s.name, s.desc, flag)
	}
	return fmt.Sprintf("# Inspection `%s`\n\n- Name: %s\n- Type: Google Kubernetes Engine (`gcp-gke`)\n\n"+
		"To change the enabled features, call `update_inspection_features` with the IDs of all features to enable. Then call `dry_run_inspection`.\n\n"+
		"## Features\n\n| ID | Name | Description | Cost | Notes | Enabled |\n| --- | --- | --- | --- | --- | --- |\n%s", id, name, strings.Join(rows, "\n"))
}

// toolsTestEnv is an MCP client session connected to an inspection server with test feature tasks.
type toolsTestEnv struct {
	server  *coreinspection.InspectionTaskServer
	session *mcpsdk.ClientSession
	ctx     context.Context
	// serverURL is the base URL of the test HTTP server that serves MCP and upload URLs.
	serverURL string
	// blockingTaskStarted receives a value each time the blocking feature task starts in run mode.
	blockingTaskStarted chan struct{}
	// releaseBlockingTask lets every running and future blocking feature task finish successfully.
	releaseBlockingTask func()
}

const (
	blockingFeatureID = "k8s-audit-log#default"
	authFailFeatureID = "auth-fail-feature#default"
	doneFeatureID     = "done-feature#default"
	failFeatureID     = "fail-feature#default"
	// untitledFailFeatureID fails in run mode and has no progress title.
	untitledFailFeatureID = "untitled-fail-feature#default"
	// fileFeatureID depends on the JSONL file form logFileFieldID.
	fileFeatureID  = "file-feature#default"
	logFileFieldID = "log-file"
	// testMaxUploadSizeBytes is the largest file that the upload URLs of the test env accept.
	testMaxUploadSizeBytes = 1024
)

// newToolsTestEnv starts an MCP server backed by an inspection server with these feature tasks:
// a default-enabled task that blocks until released and depends on a required cluster-name form,
// a task failing with a Google auth error, a task succeeding immediately, a task failing in run mode,
// a task without a title failing in run mode, and a task depending on a JSONL file form.
// The test HTTP server also serves the upload URLs that request_file_upload issues.
func newToolsTestEnv(t *testing.T) *toolsTestEnv {
	t.Helper()
	server, err := coreinspection.NewServer(&inspectioncore.IOConfig{
		TemporaryFolder: t.TempDir(),
		DataDestination: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("failed to create server: %v", err)
	}

	if err := server.AddInspectionType(coreinspection.InspectionType{
		Id:          "gcp-gke",
		Name:        "Google Kubernetes Engine",
		Description: "Gather and parse Google Kubernetes Engine (GKE) cluster logs",
		Priority:    100,
	}); err != nil {
		t.Fatalf("failed to add inspection type: %v", err)
	}

	clusterNameTask := formtask.DefineTextForm(
		taskid.NewDefaultImplementationID[string]("cluster-name"),
		1,
		"Cluster Name",
		"",
		func(_ *coretask.Binder) formtask.TextFormSpec[string] {
			return formtask.TextFormSpec[string]{
				Validator: func(ctx context.Context, value string) (string, error) {
					if value == "" {
						return "cluster name is required", nil
					}
					return "", nil
				},
			}
		},
	)

	blockingTaskStarted := make(chan struct{}, 1)
	releaseCh := make(chan struct{})
	var releaseOnce sync.Once
	releaseBlockingTask := func() {
		releaseOnce.Do(func() { close(releaseCh) })
	}

	blockingFeatureTask := coretask.Define(
		taskid.NewDefaultImplementationID[any]("k8s-audit-log"),
		func(b *coretask.Binder) func(ctx context.Context) (any, error) {
			coretask.After(b, clusterNameTask.UntypedID().GetUntypedReference())
			return func(ctx context.Context) (any, error) {
				mode, _ := khictx.GetValue(ctx, inspectioncore.InspectionTaskMode)
				if mode == inspectioncore.TaskModeDryRun {
					return nil, nil
				}
				progress.Report(ctx, 0.6, "91200 logs fetched")
				select {
				case blockingTaskStarted <- struct{}{}:
				default:
				}
				select {
				case <-releaseCh:
					return nil, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:          "Kubernetes Audit Logs",
			Description:    "Audit logs",
			Order:          1,
			DefaultEnabled: true,
		}),
		coretask.WithTitle("Query K8s audit logs"),
	)

	authFailTask := coretask.Define(
		taskid.NewDefaultImplementationID[any]("auth-fail-feature"),
		func(_ *coretask.Binder) func(ctx context.Context) (any, error) {
			return func(ctx context.Context) (any, error) {
				// gRPC clients report a token fetch failure of expired credentials in this form.
				return nil, status.Error(codes.Unauthenticated, "transport: per-RPC creds failed due to error: auth: cannot fetch token: 400\nResponse: {\"error\":\"invalid_grant\"}")
			}
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:       "Auth Fail Feature",
			Description: "Fails with auth error",
			Order:       3,
		}),
	)

	doneFeatureTask := coretask.DefineConstant[any](
		taskid.NewDefaultImplementationID[any]("done-feature"),
		"done",
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:       "Done Feature",
			Description: "Succeeds immediately",
			Order:       4,
		}),
	)

	failFeatureTask := coretask.Define(
		taskid.NewDefaultImplementationID[any]("fail-feature"),
		func(_ *coretask.Binder) func(ctx context.Context) (any, error) {
			return func(ctx context.Context) (any, error) {
				mode, _ := khictx.GetValue(ctx, inspectioncore.InspectionTaskMode)
				if mode == inspectioncore.TaskModeDryRun {
					return nil, nil
				}
				return nil, errors.New("network connection lost")
			}
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:       "Fail Feature",
			Description: "Fails in run mode",
			Order:       5,
		}),
		coretask.WithTitle("Fail task"),
	)

	untitledFailFeatureTask := coretask.Define(
		taskid.NewDefaultImplementationID[any]("untitled-fail-feature"),
		func(_ *coretask.Binder) func(ctx context.Context) (any, error) {
			return func(ctx context.Context) (any, error) {
				mode, _ := khictx.GetValue(ctx, inspectioncore.InspectionTaskMode)
				if mode == inspectioncore.TaskModeDryRun {
					return nil, nil
				}
				return nil, errors.New("disk quota exceeded")
			}
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:       "Untitled Fail Feature",
			Description: "Fails in run mode without a title",
			Order:       6,
		}),
		coretask.WithTitle(""),
	)

	logFileTask := formtask.DefineFileForm(
		taskid.NewDefaultImplementationID[upload.UploadResult](logFileFieldID),
		2,
		"Log File",
		"",
		&upload.JSONLineUploadFileVerifier{MaxLineSizeInBytes: testMaxUploadSizeBytes},
	)

	fileFeatureTask := coretask.Define(
		taskid.NewDefaultImplementationID[any]("file-feature"),
		func(b *coretask.Binder) func(ctx context.Context) (any, error) {
			coretask.After(b, logFileTask.UntypedID().GetUntypedReference())
			return func(ctx context.Context) (any, error) {
				return nil, nil
			}
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:       "File Feature",
			Description: "Reads an uploaded JSONL file",
			Order:       7,
		}),
	)

	for _, task := range []coretask.UntypedTask{clusterNameTask, blockingFeatureTask, authFailTask, doneFeatureTask, failFeatureTask, untitledFailFeatureTask, logFileTask, fileFeatureTask} {
		if err := server.AddTask(task); err != nil {
			t.Fatalf("failed to add task %s: %v", task.UntypedID(), err)
		}
	}

	// File forms register their upload tokens on the global store, as in the KHI server.
	uploadDir := t.TempDir()
	uploadStore := upload.NewUploadFileStore(upload.NewLocalUploadFileStoreProvider(filepath.Join(uploadDir, "store")))
	previousStore := upload.DefaultUploadFileStore
	upload.DefaultUploadFileStore = uploadStore
	t.Cleanup(func() { upload.DefaultUploadFileStore = previousStore })
	chunkManager := chunkedupload.NewChunkSessionManager(filepath.Join(uploadDir, "chunks"))
	t.Cleanup(chunkManager.Close)

	mux := http.NewServeMux()
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	issuer := uploadurl.NewIssuer(ts.URL+"/api/v1/file-upload/", testMaxUploadSizeBytes, uploadurl.DefaultTTL)
	uploadHandler := uploadurl.NewHandler(issuer, upload.NewFileParameterUploadManager(uploadStore, chunkManager))
	mux.HandleFunc("PUT /api/v1/file-upload/{urlToken}", func(w http.ResponseWriter, r *http.Request) {
		uploadHandler.ServeUpload(w, r, r.PathValue("urlToken"))
	})
	assetStore := NewAssetStore(ts.URL+"/api/v1/mcp-assets/", DefaultAssetTTL)
	serveAsset := func(w http.ResponseWriter, r *http.Request) {
		assetStore.ServeAsset(w, r, r.PathValue("fileName"))
	}
	mux.HandleFunc("GET /api/v1/mcp-assets/{fileName}", serveAsset)
	mux.HandleFunc("HEAD /api/v1/mcp-assets/{fileName}", serveAsset)
	mux.Handle("/mcp", NewServer(NewInspectionHandler(server, issuer, assetStore, "")).HTTPHandler())

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)

	session := connectClient(t, ctx, &mcpsdk.StreamableClientTransport{Endpoint: ts.URL + "/mcp"})
	// Registered last so that it runs first and no task stays blocked after the test.
	t.Cleanup(releaseBlockingTask)

	return &toolsTestEnv{
		server:              server,
		session:             session,
		ctx:                 ctx,
		serverURL:           ts.URL,
		blockingTaskStarted: blockingTaskStarted,
		releaseBlockingTask: releaseBlockingTask,
	}
}

func TestInspectionTools_InspectionNotFound(t *testing.T) {
	env := newToolsTestEnv(t)
	want := "Error: INSPECTION_NOT_FOUND\n\n- Inspection `nonexistent-id` not found.\n- Read `khi://inspections` to see existing inspections."

	testCases := []struct {
		tool string
		args map[string]any
	}{
		{tool: "update_inspection_features", args: map[string]any{"inspectionId": "nonexistent-id", "enabledFeatureIds": []string{doneFeatureID}}},
		{tool: "dry_run_inspection", args: map[string]any{"inspectionId": "nonexistent-id"}},
		{tool: "request_file_upload", args: map[string]any{"inspectionId": "nonexistent-id", "fieldId": logFileFieldID}},
		{tool: "run_inspection", args: map[string]any{"inspectionId": "nonexistent-id"}},
		{tool: "wait_inspection", args: map[string]any{"inspectionId": "nonexistent-id"}},
		{tool: "cancel_inspection", args: map[string]any{"inspectionId": "nonexistent-id"}},
		{tool: "export_inspection", args: map[string]any{"inspectionId": "nonexistent-id"}},
	}

	for _, tc := range testCases {
		t.Run(tc.tool, func(t *testing.T) {
			text, isError := callTool(t, env.ctx, env.session, tc.tool, tc.args)
			checkToolResult(t, tc.tool, text, isError, want, true)
		})
	}
}

func TestInspectionTools_CreateInspectionErrors(t *testing.T) {
	env := newToolsTestEnv(t)

	testCases := []struct {
		name           string
		existingName   string
		typeID         string
		inspectionName string
		want           string
	}{
		{
			name:   "unknown type",
			typeID: "unknown-type",
			want:   "Error: UNKNOWN_INSPECTION_TYPE\n\n- Unknown inspection type ID: `unknown-type`\n- Read `khi://inspection-types` to see available types.",
		},
		{
			name:           "duplicate name",
			existingName:   "custom-name-test",
			typeID:         "gcp-gke",
			inspectionName: "custom-name-test",
			want:           "Error: INVALID_INSPECTION_NAME\n\n- Inspection name \"custom-name-test\" is already in use. Choose another name.",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.existingName != "" {
				text, isError := callTool(t, env.ctx, env.session, "create_inspection", map[string]any{
					"inspectionTypeId": "gcp-gke",
					"name":             tc.existingName,
				})
				if isError {
					t.Fatalf("setup create_inspection returned error: %s", text)
				}
			}

			runnersBefore := len(env.server.GetAllRunners())
			args := map[string]any{"inspectionTypeId": tc.typeID}
			if tc.inspectionName != "" {
				args["name"] = tc.inspectionName
			}
			text, isError := callTool(t, env.ctx, env.session, "create_inspection", args)
			checkToolResult(t, "create_inspection", text, isError, tc.want, true)
			if got := len(env.server.GetAllRunners()); got != runnersBefore {
				t.Errorf("runner count = %d, want %d", got, runnersBefore)
			}
		})
	}
}

func TestInspectionTools_NamedInspectionLifecycle(t *testing.T) {
	env := newToolsTestEnv(t)
	const inspectionName = "prod-cluster-1 restart investigation"
	var id string

	t.Run("create returns default features", func(t *testing.T) {
		text, isError := callTool(t, env.ctx, env.session, "create_inspection", map[string]any{
			"inspectionTypeId": "gcp-gke",
			"name":             inspectionName,
		})
		if isError {
			t.Fatalf("create_inspection returned error: %s", text)
		}
		id = extractInspectionID(t, text)
		want := featuresText(id, inspectionName, blockingFeatureID)
		checkToolResult(t, "create_inspection", text, isError, want, false)
	})

	t.Run("not started", func(t *testing.T) {
		requireInspectionID(t, id)
		want := "Error: INSPECTION_NOT_STARTED\n\n- Call `run_inspection` to start the inspection."
		for _, tool := range []string{"wait_inspection", "cancel_inspection", "export_inspection"} {
			t.Run(tool, func(t *testing.T) {
				text, isError := callTool(t, env.ctx, env.session, tool, map[string]any{"inspectionId": id})
				checkToolResult(t, tool, text, isError, want, true)
			})
		}
	})

	t.Run("update rejects invalid feature lists", func(t *testing.T) {
		requireInspectionID(t, id)
		testCases := []struct {
			name       string
			featureIDs []string
			want       string
		}{
			{
				name:       "unknown feature",
				featureIDs: []string{"k8s-audit"},
				want:       "Error: UNKNOWN_FEATURE\n\n- Unknown feature IDs: `k8s-audit`\n- Use the IDs returned by `create_inspection`.",
			},
			{
				name:       "no features",
				featureIDs: []string{},
				want:       "Error: NO_FEATURES\n\n- Specify at least one feature ID to enable.\n- Use the IDs returned by `create_inspection`.",
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				text, isError := callTool(t, env.ctx, env.session, "update_inspection_features", map[string]any{
					"inspectionId":      id,
					"enabledFeatureIds": tc.featureIDs,
				})
				checkToolResult(t, "update_inspection_features", text, isError, tc.want, true)
			})
		}
	})

	t.Run("update accepts duplicate IDs", func(t *testing.T) {
		requireInspectionID(t, id)
		text, isError := callTool(t, env.ctx, env.session, "update_inspection_features", map[string]any{
			"inspectionId":      id,
			"enabledFeatureIds": []string{doneFeatureID, doneFeatureID},
		})
		want := featuresText(id, inspectionName, doneFeatureID)
		checkToolResult(t, "update_inspection_features", text, isError, want, false)
	})

	t.Run("run and wait until done", func(t *testing.T) {
		requireInspectionID(t, id)
		env.runInspection(t, id, map[string]any{})
		text, isError := callTool(t, env.ctx, env.session, "wait_inspection", map[string]any{
			"inspectionId":   id,
			"timeoutSeconds": 30,
		})
		checkToolResult(t, "wait_inspection", text, isError, waitDoneText(id), false)
	})

	t.Run("list shows the name", func(t *testing.T) {
		requireInspectionID(t, id)
		listText := readResourceText(t, env.ctx, env.session, "khi://inspections")
		rowPrefix := fmt.Sprintf("| `%s` |", id)
		var row string
		for line := range strings.SplitSeq(listText, "\n") {
			if strings.HasPrefix(line, rowPrefix) {
				row = line
				break
			}
		}
		// Only the prefix is checked because the time range and label columns depend on the run time and
		// on metadata written by framework tasks, which this test does not control.
		wantPrefix := fmt.Sprintf("| `%s` | %s | Google Kubernetes Engine | DONE |", id, inspectionName)
		if !strings.HasPrefix(row, wantPrefix) {
			t.Errorf("inspection row = %q, want prefix %q\nfull list:\n%s", row, wantPrefix, listText)
		}
	})

	t.Run("already started", func(t *testing.T) {
		requireInspectionID(t, id)
		want := fmt.Sprintf("Error: INSPECTION_ALREADY_STARTED\n\n- Inspection `%s` has already been started.\n- Create a new inspection with `create_inspection`.", id)
		testCases := []struct {
			tool string
			args map[string]any
		}{
			{tool: "update_inspection_features", args: map[string]any{"inspectionId": id, "enabledFeatureIds": []string{doneFeatureID}}},
			{tool: "dry_run_inspection", args: map[string]any{"inspectionId": id}},
			{tool: "request_file_upload", args: map[string]any{"inspectionId": id, "fieldId": logFileFieldID}},
			{tool: "run_inspection", args: map[string]any{"inspectionId": id}},
		}
		for _, tc := range testCases {
			t.Run(tc.tool, func(t *testing.T) {
				text, isError := callTool(t, env.ctx, env.session, tc.tool, tc.args)
				checkToolResult(t, tc.tool, text, isError, want, true)
			})
		}
	})
}

// TestInspectionTools_CreateInspectionIncludesCostAndNotes verifies that create_inspection renders cost values (with and without tooltips, skipping non-cost labels) and advisory notes in the Markdown table.
func TestInspectionTools_CreateInspectionIncludesCostAndNotes(t *testing.T) {
	env := newToolsTestEnv(t)
	lightTask := coretask.DefineConstant[any](
		taskid.NewDefaultImplementationID[any]("k8s-event-logs"),
		"ok",
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:       "Kubernetes Event Logs",
			Description: "Kubernetes Events for each affected resource.",
			Order:       8,
			Labels: []inspectioncore.FeatureLabel{
				inspectioncore.DomainCoreKubernetes,
				inspectioncore.CostLight,
			},
		}),
	)
	heavyTask := coretask.DefineConstant[any](
		taskid.NewDefaultImplementationID[any]("lb-l7-logs"),
		"ok",
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:       "Cloud LB L7 Access Logs",
			Description: "HTTP and HTTPS request logs from Application Load Balancers (L7).",
			Order:       9,
			Labels: []inspectioncore.FeatureLabel{
				inspectioncore.CostHeavy.WithTooltip(`Can be very large if 2xx traffic is included.`),
			},
			Notes: []inspectioncore.FeatureNote{
				{Icon: "layers", Label: "Also uses CAI", Tooltip: "Queries Cloud Asset Inventory."},
				{Icon: "tune", Label: "Opt-in log", Tooltip: "Requires logging to be enabled."},
			},
		}),
	)
	for _, task := range []coretask.UntypedTask{lightTask, heavyTask} {
		if err := env.server.AddTask(task); err != nil {
			t.Fatalf("failed to add labeled task %s: %v", task.UntypedID(), err)
		}
	}

	text, isError := callTool(t, env.ctx, env.session, "create_inspection", map[string]any{
		"inspectionTypeId": "gcp-gke",
	})
	if isError {
		t.Fatalf("create_inspection returned error: %s", text)
	}

	wantRows := []string{
		"| `k8s-event-logs#default` | Kubernetes Event Logs | Kubernetes Events for each affected resource. | Light |  | no |",
		"| `lb-l7-logs#default` | Cloud LB L7 Access Logs | HTTP and HTTPS request logs from Application Load Balancers (L7). | Heavy: Can be very large if 2xx traffic is included. | Also uses CAI: Queries Cloud Asset Inventory.; Opt-in log: Requires logging to be enabled. | no |",
	}
	for _, wantRow := range wantRows {
		if !strings.Contains(text, wantRow) {
			t.Errorf("create_inspection output missing expected row:\nwant substring: %s\ngot:\n%s", wantRow, text)
		}
	}
}
