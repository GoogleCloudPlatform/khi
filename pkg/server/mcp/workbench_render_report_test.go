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
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/report"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/inspectionserver"
)

// TestWorkbenchHandler_RenderReportRoundTrip verifies upload -> validate_report(draft) -> render_report(artifact) -> GET -> validate_report(final), tampering detection, and inline mode limits.
func TestWorkbenchHandler_RenderReportRoundTrip(t *testing.T) {
	server := inspectionserver.NewServer(t)
	registerTestValidateArchive(t, server, "insp-1", "Pod pod-alpha failed", map[string]string{
		"insertId":  "ins-alpha-1",
		"timestamp": "2026-10-01T10:00:00Z",
		"pod":       "pod-alpha",
	})
	indexMgr := workbench.NewInspectionIndexManager(server, t.TempDir())
	mgr := workbench.NewWorkbenchManager(server, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)

	mux := http.NewServeMux()
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	assetStore := NewAssetStore(ts.URL+"/api/v1/mcp-assets/", time.Hour)
	uploadStore := NewReportUploadStore(ts.URL+"/api/v1/mcp-report-uploads/", DefaultMaxReportUploadBytes, time.Hour)
	sceneStore := scene.NewStore(time.Hour)
	mux.HandleFunc("/api/v1/mcp-assets/", func(w http.ResponseWriter, r *http.Request) {
		assetStore.ServeAsset(w, r, strings.TrimPrefix(r.URL.Path, "/api/v1/mcp-assets/"))
	})
	mux.HandleFunc("/api/v1/mcp-report-uploads/", func(w http.ResponseWriter, r *http.Request) {
		uploadStore.ServeUpload(w, r, strings.TrimPrefix(r.URL.Path, "/api/v1/mcp-report-uploads/"))
	})

	handler := NewWorkbenchHandler(WorkbenchHandlerConfig{
		Manager:           mgr,
		AssetStore:        assetStore,
		SceneStore:        sceneStore,
		ReportUploadStore: uploadStore,
		ReportRegistry:    report.NewDefaultRegistry(),
		BaseURL:           ts.URL,
	})
	mcpSrv := NewServer(handler)
	cTrans, sTrans := mcpsdk.NewInMemoryTransports()
	ctx := t.Context()
	if _, err := mcpSrv.mcpServer.Connect(ctx, sTrans, nil); err != nil {
		t.Fatalf("server Connect() failed: %v", err)
	}
	client := mcpsdk.NewClient(&mcpsdk.Implementation{
		Name:    "test",
		Version: "1.0.0",
	}, nil)
	session, err := client.Connect(ctx, cTrans, nil)
	if err != nil {
		t.Fatalf("client Connect() failed: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := session.Close(); closeErr != nil {
			t.Errorf("session.Close() unexpected error: %v", closeErr)
		}
	})

	draft := strings.Join([]string{
		"# Incident",
		"",
		"<!-- khi:embed",
		"type: log_query",
		"args:",
		`  inspectionId: "insp-1"`,
		`  logId: "1"`,
		"-->",
	}, "\n")
	grant := uploadStore.Issue()
	if status, body := putFile(t, grant.URL, draft); status != http.StatusOK {
		t.Fatalf("PUT draft status = %d: %s", status, body)
	}

	draftValText, draftValErr := callTool(t, ctx, session, "validate_report", map[string]any{
		"inspectionIds":  []string{"insp-1"},
		"reportUploadId": grant.ReportUploadID,
		"mode":           "draft",
	})
	renderText, renderErr := callTool(t, ctx, session, "render_report", map[string]any{
		"inspectionIds":  []string{"insp-1"},
		"reportUploadId": grant.ReportUploadID,
		"fileName":       "incident report.txt",
	})

	if draftValErr || !strings.Contains(draftValText, "Found 0 issues.") {
		t.Fatalf("draft validate_report failed (isErr=%v):\n%s", draftValErr, draftValText)
	}
	if renderErr {
		t.Fatalf("render_report returned error:\n%s", renderText)
	}
	if !strings.Contains(renderText, "- Suggested filename: `incident report.txt.md`") {
		t.Errorf("render_report missing sanitized .md filename:\n%s", renderText)
	}
	_, afterURL, ok := strings.Cut(renderText, "- Download URL: `")
	if !ok {
		t.Fatalf("render_report missing Download URL:\n%s", renderText)
	}
	downloadURL, _, _ := strings.Cut(afterURL, "`")
	resp, getErr := http.Get(downloadURL)
	if getErr != nil {
		t.Fatalf("GET %s failed: %v", downloadURL, getErr)
	}
	defer resp.Body.Close()
	if gotCT := resp.Header.Get("Content-Type"); gotCT != "text/markdown; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/markdown; charset=utf-8", gotCT)
	}
	if gotCSP := resp.Header.Get("Content-Security-Policy"); gotCSP != "sandbox" {
		t.Errorf("CSP = %q, want sandbox", gotCSP)
	}

	renderedBytes, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		t.Fatalf("io.ReadAll() failed: %v", readErr)
	}
	renderedMD := string(renderedBytes)
	finalText, finalErr := callTool(t, ctx, session, "validate_report", map[string]any{
		"inspectionIds": []string{"insp-1"},
		"report":        renderedMD,
		"mode":          "final",
	})
	if finalErr || !strings.Contains(finalText, "Found 0 issues.") {
		t.Errorf("final validate_report failed (isErr=%v):\n%s", finalErr, finalText)
	}

	tampered := strings.Replace(renderedMD, "ins-alpha-1", "ins-tampered", 1)
	tamperedText, _ := callTool(t, ctx, session, "validate_report", map[string]any{
		"inspectionIds": []string{"insp-1"},
		"report":        tampered,
		"mode":          "final",
	})
	if !strings.Contains(tamperedText, "[EMBED_BODY_MISMATCH]") {
		t.Errorf("tampered final validate_report missing EMBED_BODY_MISMATCH:\n%s", tamperedText)
	}

	embeddersRes, resErr := session.ReadResource(ctx, &mcpsdk.ReadResourceParams{
		URI: reportEmbeddersResourceURI,
	})
	if resErr != nil || len(embeddersRes.Contents) != 1 || !strings.Contains(embeddersRes.Contents[0].Text, "## `log_query`") {
		t.Errorf("ReadResource(khi://report-embedders) = (%+v, %v)", embeddersRes, resErr)
	}
}

// TestWorkbenchHandler_RenderReportErrorsAndInline verifies invalid outputMode, fail-all directive errors, inline output, and the 64 KiB inline limit.
func TestWorkbenchHandler_RenderReportErrorsAndInline(t *testing.T) {
	server := inspectionserver.NewServer(t)
	registerTestValidateArchive(t, server, "insp-1", "ok", map[string]string{
		"insertId":  "ins-1",
		"timestamp": "2026-10-01T10:00:00Z",
	})
	indexMgr := workbench.NewInspectionIndexManager(server, t.TempDir())
	mgr := workbench.NewWorkbenchManager(server, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)

	testCases := []struct {
		name        string
		input       RenderReportInput
		wantIsError bool
		wantPart    string
	}{
		// Rejects an unsupported outputMode with INVALID_ARGUMENT.
		{
			name: "invalid outputMode",
			input: RenderReportInput{
				InspectionIDs: []string{"insp-1"},
				Report:        "# ok",
				OutputMode:    "stream",
			},
			wantIsError: true,
			wantPart:    "Error: INVALID_ARGUMENT",
		},
		// Returns inline Markdown when outputMode is inline and size is within 64 KiB.
		{
			name: "inline within 64 KiB",
			input: RenderReportInput{
				InspectionIDs: []string{"insp-1"},
				Report:        "# ok",
				OutputMode:    "inline",
			},
			wantIsError: false,
			wantPart:    "# ok",
		},
		// Rejects inline output exceeding 64 KiB without issuing an artifact.
		{
			name: "inline exceeds 64 KiB",
			input: RenderReportInput{
				InspectionIDs: []string{"insp-1"},
				Report:        strings.Repeat("a", maxInlineRenderedBytes+1),
				OutputMode:    "inline",
			},
			wantIsError: true,
			wantPart:    "Error: RENDERED_REPORT_TOO_LARGE_FOR_INLINE",
		},
		// Returns EMBED_VALIDATION_FAILED without issuing an artifact when any directive fails validation.
		{
			name: "fail-all directive error issues no artifact",
			input: RenderReportInput{
				InspectionIDs: []string{"insp-1"},
				Report: strings.Join([]string{
					"<!-- khi:embed",
					"type: log_query",
					"args:",
					`  inspectionId: "insp-1"`,
					`  logId: "999"`,
					"-->",
				}, "\n"),
			},
			wantIsError: true,
			wantPart:    "Error: EMBED_VALIDATION_FAILED",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assetStore := NewAssetStore("http://127.0.0.1:8080/api/v1/mcp-assets/", time.Hour)
			handler := NewWorkbenchHandler(WorkbenchHandlerConfig{
				Manager:    mgr,
				AssetStore: assetStore,
			})

			res, _, err := handler.handleRenderReport(context.Background(), nil, tc.input)

			if err != nil {
				t.Fatalf("handleRenderReport() unexpected error: %v", err)
			}
			text, isErr := toolResultText(t, "render_report", res)
			if isErr != tc.wantIsError {
				t.Fatalf("isErr = %v, want %v:\n%s", isErr, tc.wantIsError, text)
			}
			if !strings.Contains(text, tc.wantPart) {
				t.Errorf("output missing %q:\n%s", tc.wantPart, text)
			}
			if tc.wantIsError && len(assetStore.entriesByToken) != 0 {
				t.Errorf("AssetStore issued %d artifact(s) on error, want 0", len(assetStore.entriesByToken))
			}
		})
	}
}

// TestRenderReport_Template verifies render_report.md.tmpl output and shell single-quoting.
func TestRenderReport_Template(t *testing.T) {
	if got := shellSingleQuote("a'b.md"); got != `'a'\''b.md'` {
		t.Errorf("shellSingleQuote() = %q, want %q", got, `'a'\''b.md'`)
	}
	verifyTemplateGolden(t, "render_report.md.tmpl", renderReportTemplateData{
		InspectionIDs: []string{"inspection-1"},
		Expanded: []report.ExpandedDirective{
			{
				Line:        12,
				Type:        "log",
				Target:      "inspection-1 / logId=1089",
				OutputBytes: 2101,
			},
		},
		OutputBytes: 4096,
		FileName:    "report.md",
		DownloadURL: "http://127.0.0.1:8080/api/v1/mcp-assets/TOKEN.md",
		ExpiresAt:   time.Date(2026, 12, 16, 7, 30, 0, 0, time.UTC),
		CurlCommand: "curl --fail-with-body -o 'report.md' 'http://127.0.0.1:8080/api/v1/mcp-assets/TOKEN.md'",
	}, "testdata/render_report.golden.md")
}
