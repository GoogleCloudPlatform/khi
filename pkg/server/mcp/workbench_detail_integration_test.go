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
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khimodel "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/inspectionserver"
)

const detailInspectionID = "test-inspection"

type detailRevisionFixture struct {
	summary string
	message string
	value   string
	verb    *khifilev6.Verb
}

// TestWorkbenchDetailPaging verifies that both list tools accept their own continuation tokens.
func TestWorkbenchDetailPaging(t *testing.T) {
	session := newDetailToolSession(t, "")
	testCases := []struct {
		tool string
	}{
		// Timeline logs page in chronological order.
		{tool: "get_timeline_logs"},
		// Resource revisions preserve their indexes across pages.
		{tool: "get_resource_revisions"},
	}
	for _, tc := range testCases {
		t.Run(tc.tool, func(t *testing.T) {
			args := map[string]any{"timelineId": "1", "pageSize": 1}
			first := callDetailTool(t, session, tc.tool, args)
			assertDetailGolden(t, tc.tool+"_page_1", first)
			token, err := strconv.Unquote(detailFooter(first, "pageToken"))
			if err != nil || token == "" {
				t.Fatalf("expected a quoted continuation token, got %q", detailFooter(first, "pageToken"))
			}

			args["pageToken"] = token
			second := callDetailTool(t, session, tc.tool, args)
			assertDetailGolden(t, tc.tool+"_page_2", second)
		})
	}
}

// TestWorkbenchDetailBodies verifies the Markdown returned for an existing log, manifest, and diff.
func TestWorkbenchDetailBodies(t *testing.T) {
	session := newDetailToolSession(t, "")
	testCases := []struct {
		tool string
		args map[string]any
	}{
		// A known log has its body and linked timeline.
		{tool: "get_log", args: map[string]any{"logId": "2"}},
		// A manifest is selected by its revision index.
		{tool: "get_resource_manifest", args: map[string]any{"timelineId": "1", "revisionIndex": 1}},
		// A diff compares the selected revision to its predecessor.
		{tool: "get_resource_diff", args: map[string]any{"timelineId": "1", "revisionIndex": 1}},
	}
	for _, tc := range testCases {
		t.Run(tc.tool, func(t *testing.T) {
			got := callDetailTool(t, session, tc.tool, tc.args)
			assertDetailGolden(t, tc.tool, got)
		})
	}
}

// TestWorkbenchDetailBodyContinuation verifies that all three body tools can resume truncated output.
func TestWorkbenchDetailBodyContinuation(t *testing.T) {
	padding := strings.Repeat("abc", 24000)
	session := newDetailToolSession(t, padding)
	testCases := []struct {
		tool     string
		args     map[string]any
		language string
		suffix   string
	}{
		// A raw log continues into the end of its message.
		{tool: "get_log", args: map[string]any{"logId": "2"}, language: "yaml", suffix: "updated"},
		// A resource manifest continues into the selected revision's value.
		{tool: "get_resource_manifest", args: map[string]any{"timelineId": "1", "revisionIndex": 1}, language: "yaml", suffix: "after"},
		// A resource diff continues into the added value after the diff headers.
		{tool: "get_resource_diff", args: map[string]any{"timelineId": "1", "revisionIndex": 1}, language: "diff", suffix: "after"},
	}
	for _, tc := range testCases {
		t.Run(tc.tool, func(t *testing.T) {
			golden := readGolden(t, filepath.Join("testdata", tc.tool+".golden.md"))
			wantBody := strings.Replace(detailBody(t, golden, tc.language), tc.suffix, padding+tc.suffix, 1)

			gotBody := readDetailBodyPages(t, session, tc.tool, tc.args, tc.language)

			if diff := cmp.Diff(wantBody, gotBody); diff != "" {
				t.Errorf("reassembled %s body mismatch (-want +got):\n%s", tc.tool, diff)
			}
		})
	}
}

// TestWorkbenchDetailLookupErrors verifies error responses after lookup of existing data.
func TestWorkbenchDetailLookupErrors(t *testing.T) {
	session := newDetailToolSession(t, "")
	testCases := []struct {
		tool string
		args map[string]any
		code string
	}{
		// The log exists, but the requested offset is past its body.
		{tool: "get_log", args: map[string]any{"logId": "2", "byteOffset": 18}, code: "INVALID_ARGUMENT"},
		// The revision exists, but the requested offset is past its manifest.
		{tool: "get_resource_manifest", args: map[string]any{"timelineId": "1", "revisionIndex": 1, "byteOffset": 14}, code: "INVALID_ARGUMENT"},
		// The diff exists, but the requested offset is past its last byte.
		{tool: "get_resource_diff", args: map[string]any{"timelineId": "1", "revisionIndex": 1, "byteOffset": 72}, code: "INVALID_ARGUMENT"},
		// The timeline exists, but has no third revision.
		{tool: "get_resource_manifest", args: map[string]any{"timelineId": "1", "revisionIndex": 2}, code: "REVISION_NOT_FOUND"},
	}
	for _, tc := range testCases {
		t.Run(tc.tool+"/"+tc.code, func(t *testing.T) {
			markdown, isError := detailToolResult(t, session, tc.tool, tc.args)

			if !isError || !strings.HasPrefix(markdown, "Error: "+tc.code+"\n") {
				t.Errorf("%s returned IsError=%v, Markdown=%q; want error %s", tc.tool, isError, markdown, tc.code)
			}
		})
	}
}

// newDetailToolSession starts the real MCP tool handlers over an in-memory transport.
func newDetailToolSession(t *testing.T, padding string) *mcpsdk.ClientSession {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inspection.khi")
	if err := os.WriteFile(path, detailInspection(t, padding), 0600); err != nil {
		t.Fatalf("failed to write test inspection: %v", err)
	}
	inspectionServer := inspectionserver.NewServer(t)
	store := inspectioncore.NewFileSystemInspectionResultRepository(path)
	inspectionServer.RegisterImportedInspection(detailInspectionID, store, typedmap.NewTypedMap().AsReadonly())
	indexManager := workbench.NewInspectionIndexManager(inspectionServer, t.TempDir())
	manager := workbench.NewWorkbenchManager(inspectionServer, indexManager, 64*1024*1024)
	t.Cleanup(indexManager.Wait)
	t.Cleanup(func() {
		if wb, err := manager.Get(detailInspectionID, workbench.AccessorMCP); err == nil {
			wb.Close()
		}
	})

	server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "test-server", Version: "1.0.0"}, nil)
	NewWorkbenchHandler(WorkbenchHandlerConfig{Manager: manager}).Register(server)
	clientTransport, serverTransport := mcpsdk.NewInMemoryTransports()
	serverSession, err := server.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("failed to connect test server: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	return connectClient(t, t.Context(), clientTransport)
}

func detailInspection(t *testing.T, padding string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer, err := khimodel.NewWriter(&buffer)
	if err != nil {
		t.Fatalf("failed to create inspection writer: %v", err)
	}
	generator := id.NewGenerator()
	builder := khimodel.NewBuilder(generator, writer)
	timeline := builder.TimelineAccumulator.GetPath(nil, khimodel.PathSegment{
		Name: "test-deployment",
		Type: inspectioncore.TimelineTypeResource,
	})
	revisions := []detailRevisionFixture{
		{summary: "deployment created", message: "created", value: "before", verb: k8saudit.VerbCreate},
		{summary: "deployment updated", message: padding + "updated", value: padding + "after", verb: k8saudit.VerbUpdate},
	}
	for i, revision := range revisions {
		at := time.Date(2026, 10, 1, 10, i, 0, 0, time.UTC)
		addDetailRevision(t, builder, generator, timeline, at, revision)
	}
	if err := builder.Build(t.Context()); err != nil {
		t.Fatalf("failed to build test inspection: %v", err)
	}
	return buffer.Bytes()
}

func addDetailRevision(t *testing.T, builder *khimodel.Builder, generator *id.Generator, timeline *khimodel.TimelinePath, at time.Time, revision detailRevisionFixture) {
	t.Helper()
	logBody := structured.NewStandardMap([]string{"message"}, []structured.Node{structured.NewStandardScalarNode(revision.message)})
	entry := log.NewLogWithTimestamp(generator, structured.NewNodeReader(logBody), at)
	if err := builder.LogAccumulator.AddLog(&khimodel.StagingLog{
		Log: entry, Summary: revision.summary, Timestamp: at,
		Severity: inspectioncore.SeverityInfo, LogType: k8saudit.LogTypeAudit,
	}); err != nil {
		t.Fatalf("failed to add fixture log: %v", err)
	}
	changes := khimodel.NewTimelineChangeSet(entry)
	defer changes.Release()
	changes.AddRevision(timeline, &khimodel.StagingRevision{
		ChangedTime:  at,
		ResourceBody: structured.NewStandardMap([]string{"value"}, []structured.Node{structured.NewStandardScalarNode(revision.value)}),
		Principal:    "test-user",
		VerbType:     revision.verb,
		StateType:    k8saudit.RevisionStateK8sResourceExisting,
	})
	if err := changes.Flush(builder.TimelineAccumulator, builder.LogAccumulator); err != nil {
		t.Fatalf("failed to add fixture revision: %v", err)
	}
}

func callDetailTool(t *testing.T, session *mcpsdk.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	markdown, isError := detailToolResult(t, session, tool, args)
	if isError {
		t.Fatalf("%s returned an MCP error: %s", tool, markdown)
	}
	return markdown
}

func detailToolResult(t *testing.T, session *mcpsdk.ClientSession, tool string, args map[string]any) (string, bool) {
	t.Helper()
	args["inspectionId"] = detailInspectionID
	result, err := session.CallTool(t.Context(), &mcpsdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s failed: %v", tool, err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("%s returned %d content blocks, want one", tool, len(result.Content))
	}
	content, ok := result.Content[0].(*mcpsdk.TextContent)
	if !ok {
		t.Fatalf("%s returned %T, want text", tool, result.Content[0])
	}
	return content.Text, result.IsError
}

// assertDetailGolden compares tool output to its fixture. To refresh all detail fixtures,
// run KHI_UPDATE_DETAIL_GOLDENS=1 go test ./pkg/server/mcp -run 'TestWorkbenchDetail(Paging|Bodies)$' -count=1.
func assertDetailGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden.md")
	if os.Getenv("KHI_UPDATE_DETAIL_GOLDENS") == "1" {
		if err := os.WriteFile(path, []byte(got+"\n"), 0644); err != nil {
			t.Fatalf("failed to update golden file %s: %v", path, err)
		}
		return
	}
	want := readGolden(t, path)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("%s mismatch (-want +got):\n%s", name, diff)
	}
}

// readDetailBodyPages follows reported offsets and reassembles the fenced body without Markdown delimiters.
func readDetailBodyPages(t *testing.T, session *mcpsdk.ClientSession, tool string, args map[string]any, language string) string {
	t.Helper()
	var body strings.Builder
	for page := range 4 {
		markdown := callDetailTool(t, session, tool, args)
		body.WriteString(detailBody(t, markdown, language))
		tail := detailFooter(markdown, "byteOffset")
		if tail == "" {
			if page == 0 {
				t.Fatalf("%s did not truncate the first page", tool)
			}
			return body.String()
		}
		offset, err := strconv.Atoi(tail)
		if err != nil || offset <= 0 {
			t.Fatalf("%s returned invalid byteOffset %q", tool, tail)
		}
		// The Markdown fence removes a trailing newline from each chunk.
		if body.Len()+1 == offset {
			body.WriteByte('\n')
		}
		if body.Len() != offset {
			t.Fatalf("%s returned byteOffset %d after %d bytes", tool, offset, body.Len())
		}
		args["byteOffset"] = offset
	}
	t.Fatalf("%s body did not finish within four responses", tool)
	return ""
}

func detailBody(t *testing.T, markdown, language string) string {
	t.Helper()
	fence := "```"
	_, afterFence, opened := strings.Cut(markdown, "\n"+fence+language+"\n")
	body, _, closed := strings.Cut(afterFence, "\n"+fence)
	if !opened || !closed {
		t.Fatalf("expected a fenced %s body", language)
	}
	return body
}

func detailFooter(markdown, key string) string {
	lastLine := markdown[strings.LastIndexByte(markdown, '\n')+1:]
	value, found := strings.CutPrefix(lastLine, key+": ")
	if !found {
		return ""
	}
	return value
}
