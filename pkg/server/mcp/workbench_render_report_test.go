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

// TestWorkbenchHandler_RenderReportRoundTrip verifies upload -> render_report(artifact) -> HTTP download headers and curl/expiry fields -> validate_report(final).
func TestWorkbenchHandler_RenderReportRoundTrip(t *testing.T) {
	ctx, session, uploadStore := newRenderReportTestSession(t)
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
	_, afterURL, hasURL := strings.Cut(renderText, "- Download URL: `")
	downloadURL, _, _ := strings.Cut(afterURL, "`")
	var gotCT string
	var gotCSP string
	var renderedMD string
	var getErr error
	var readErr error
	if hasURL {
		resp, err := http.Get(downloadURL)
		getErr = err
		if err == nil {
			defer resp.Body.Close()
			gotCT = resp.Header.Get("Content-Type")
			gotCSP = resp.Header.Get("Content-Security-Policy")
			var b []byte
			b, readErr = io.ReadAll(resp.Body)
			renderedMD = string(b)
		}
	}

	if draftValErr || !strings.Contains(draftValText, "Found 0 issues.") {
		t.Fatalf("draft validate_report failed (isErr=%v):\n%s", draftValErr, draftValText)
	}
	if renderErr {
		t.Fatalf("render_report returned error:\n%s", renderText)
	}
	if !strings.Contains(renderText, "- Suggested filename: `incident report.txt.md`") {
		t.Errorf("render_report missing sanitized .md filename:\n%s", renderText)
	}
	if !strings.Contains(renderText, "- Expires at: 20") {
		t.Errorf("render_report missing formatted ExpiresAt:\n%s", renderText)
	}
	if !strings.Contains(renderText, "curl --fail-with-body -o 'incident report.txt.md'") {
		t.Errorf("render_report missing curl command:\n%s", renderText)
	}
	if !hasURL || getErr != nil || readErr != nil {
		t.Fatalf("artifact GET failed (hasURL=%v getErr=%v readErr=%v)", hasURL, getErr, readErr)
	}
	if gotCT != "text/markdown; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/markdown; charset=utf-8", gotCT)
	}
	if gotCSP != "sandbox" {
		t.Errorf("CSP = %q, want sandbox", gotCSP)
	}
	if !strings.Contains(renderedMD, `insertId="ins-alpha-1"`) {
		t.Errorf("rendered Markdown missing expanded insertId:\n%s", renderedMD)
	}
}

// TestWorkbenchHandler_ValidateReportFinal verifies mode=final accepts matching rendered markers and flags tampered bodies with EMBED_BODY_MISMATCH.
func TestWorkbenchHandler_ValidateReportFinal(t *testing.T) {
	ctx, session, _ := newRenderReportTestSession(t)
	renderedMD := strings.Join([]string{
		"# Incident",
		"",
		"<!-- khi:embed:begin",
		"type: log_query",
		"args:",
		`  inspectionId: "insp-1"`,
		`  logId: "1"`,
		"-->",
		"",
		"```log",
		`insertId="ins-alpha-1"`,
		`timestamp="2026-10-01T10:00:00Z"`,
		"```",
		"",
		"<!-- khi:embed:end -->",
	}, "\n")
	tampered := strings.Replace(renderedMD, "ins-alpha-1", "ins-tampered", 1)
	testCases := []struct {
		name     string
		report   string
		wantPart string
	}{
		// Accepts an unmodified rendered paired block with zero findings.
		{
			name:     "matching paired block",
			report:   renderedMD,
			wantPart: "Found 0 issues.",
		},
		// Reports EMBED_BODY_MISMATCH when a rendered paired block body was modified.
		{
			name:     "tampered paired block",
			report:   tampered,
			wantPart: "[EMBED_BODY_MISMATCH]",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			text, _ := callTool(t, ctx, session, "validate_report", map[string]any{
				"inspectionIds": []string{"insp-1"},
				"report":        tc.report,
				"mode":          "final",
			})

			if !strings.Contains(text, tc.wantPart) {
				t.Errorf("validate_report(final) missing %q:\n%s", tc.wantPart, text)
			}
		})
	}
}

// TestWorkbenchHandler_ReadReportEmbeddersResource verifies khi://report-embedders lists registered built-in embedders.
func TestWorkbenchHandler_ReadReportEmbeddersResource(t *testing.T) {
	ctx, session, _ := newRenderReportTestSession(t)

	embeddersRes, resErr := session.ReadResource(ctx, &mcpsdk.ReadResourceParams{
		URI: reportEmbeddersResourceURI,
	})

	if resErr != nil {
		t.Fatalf("ReadResource() unexpected error: %v", resErr)
	}
	if len(embeddersRes.Contents) != 1 || !strings.Contains(embeddersRes.Contents[0].Text, "## `log_query`") {
		t.Errorf("ReadResource(khi://report-embedders) = %+v, want log_query section", embeddersRes)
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
		name          string
		input         RenderReportInput
		maxAssetBytes int64
		wantIsError   bool
		wantPart      string
	}{
		// Rejects empty inspectionIds with INVALID_ARGUMENT.
		{
			name: "empty inspectionIds",
			input: RenderReportInput{
				Report: "# ok",
			},
			wantIsError: true,
			wantPart:    "Error: INVALID_ARGUMENT",
		},
		// Rejects missing report and reportUploadId with INVALID_ARGUMENT.
		{
			name: "missing report content",
			input: RenderReportInput{
				InspectionIDs: []string{"insp-1"},
			},
			wantIsError: true,
			wantPart:    "Error: INVALID_ARGUMENT",
		},
		// Rejects an unknown inspection ID before rendering.
		{
			name: "unknown inspectionId",
			input: RenderReportInput{
				InspectionIDs: []string{"insp-missing"},
				Report:        "# ok",
			},
			wantIsError: true,
			wantPart:    "insp-missing",
		},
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
		// Returns inline Markdown when outputMode is inline and size equals exactly 64 KiB.
		{
			name: "inline at exact 64 KiB boundary",
			input: RenderReportInput{
				InspectionIDs: []string{"insp-1"},
				Report:        strings.Repeat("a", maxInlineRenderedBytes),
				OutputMode:    "inline",
			},
			wantIsError: false,
			wantPart:    "aaaa",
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
		// Returns RENDERED_REPORT_TOO_LARGE when artifact payload exceeds the AssetStore byte cap.
		{
			name: "artifact exceeds asset store limit",
			input: RenderReportInput{
				InspectionIDs: []string{"insp-1"},
				Report:        "# hello world",
			},
			maxAssetBytes: 4,
			wantIsError:   true,
			wantPart:      "Error: " + report.CodeReportTooLarge,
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
			if tc.maxAssetBytes > 0 {
				assetStore.maxTotalBytes = tc.maxAssetBytes
			}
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

// TestRenderReport_Template verifies render_report.md.tmpl output against its golden file.
func TestRenderReport_Template(t *testing.T) {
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

// TestWorkbenchHandler_ValidateReportEmbedEdgeCases verifies invalid mode, 4 MiB inline limit, embed-syntax errors, warning severity, skipped inline spans, and non-validation error passthrough.
func TestWorkbenchHandler_ValidateReportEmbedEdgeCases(t *testing.T) {
	server := inspectionserver.NewServer(t)
	registerTestValidateArchive(t, server, "insp-1", "ok", map[string]string{
		"insertId":  "ins-1",
		"timestamp": "2026-10-01T10:00:00Z",
	})
	indexMgr := workbench.NewInspectionIndexManager(server, t.TempDir())
	mgr := workbench.NewWorkbenchManager(server, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)
	handler := NewWorkbenchHandler(WorkbenchHandlerConfig{
		Manager:    mgr,
		AssetStore: NewAssetStore("http://127.0.0.1:8080/api/v1/mcp-assets/", time.Hour),
	})
	testCases := []struct {
		name        string
		input       ValidateReportInput
		wantIsError bool
		wantParts   []string
		absentPart  string
	}{
		// Rejects an unsupported mode with INVALID_ARGUMENT.
		{
			name: "invalid mode",
			input: ValidateReportInput{
				InspectionIDs: []string{"insp-1"},
				Report:        "# ok",
				Mode:          "strict",
			},
			wantIsError: true,
			wantParts: []string{
				"Error: INVALID_ARGUMENT",
			},
		},
		// Rejects an inline report exceeding DefaultMaxReportUploadBytes.
		{
			name: "inline report exceeds 4 MiB limit",
			input: ValidateReportInput{
				InspectionIDs: []string{"insp-1"},
				Report:        strings.Repeat("x", int(DefaultMaxReportUploadBytes)+1),
			},
			wantIsError: true,
			wantParts: []string{
				"Error: INVALID_ARGUMENT",
				"exceeding",
			},
		},
		// Reports embed-syntax errors, paired-block draft warnings, and skips inline spans inside paired blocks.
		{
			name: "syntax error, draft warning, and skipped inline span",
			input: ValidateReportInput{
				InspectionIDs: []string{"insp-1"},
				Mode:          "draft",
				Report: strings.Join([]string{
					"<!-- khi:embed:begin",
					"type: log_query",
					"args:",
					`  inspectionId: "insp-1"`,
					`  logId: "1"`,
					"-->",
					"Inside paired `ghost-skipped-pod`.",
					"<!-- khi:embed:end -->",
					"",
					"  <!-- khi:embed",
					"type: log_query",
					"-->",
					"Outside `ghost-outside-pod`.",
				}, "\n"),
			},
			wantParts: []string{
				"`embed-syntax`",
				"warning",
				"`embed-directive`",
				"`ghost-outside-pod`",
			},
			absentPart: "ghost-skipped-pod",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res, _, err := handler.handleValidateReport(context.Background(), nil, tc.input)

			if err != nil {
				t.Fatalf("handleValidateReport() unexpected error: %v", err)
			}
			text, isErr := toolResultText(t, "validate_report", res)
			if isErr != tc.wantIsError {
				t.Fatalf("isErr = %v, want %v:\n%s", isErr, tc.wantIsError, text)
			}
			for _, part := range tc.wantParts {
				if !strings.Contains(text, part) {
					t.Errorf("output missing %q:\n%s", part, text)
				}
			}
			if tc.absentPart != "" && strings.Contains(text, tc.absentPart) {
				t.Errorf("output unexpectedly contained %q:\n%s", tc.absentPart, text)
			}
		})
	}
}

// TestMapInspectionValidationError_Passthrough verifies unrelated errors are returned unchanged.
func TestMapInspectionValidationError_Passthrough(t *testing.T) {
	sentinel := errors.New("boom")

	res, _, err := mapInspectionValidationError(context.Background(), sentinel)

	if res != nil {
		t.Errorf("res = %+v, want nil", res)
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("err = %v, want %v", err, sentinel)
	}
}

func newRenderReportTestSession(t *testing.T) (context.Context, *mcpsdk.ClientSession, *ReportUploadStore) {
	t.Helper()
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
	mux.HandleFunc("/api/v1/mcp-assets/", func(w http.ResponseWriter, r *http.Request) {
		assetStore.ServeAsset(w, r, strings.TrimPrefix(r.URL.Path, "/api/v1/mcp-assets/"))
	})
	mux.HandleFunc("/api/v1/mcp-report-uploads/", func(w http.ResponseWriter, r *http.Request) {
		uploadStore.ServeUpload(w, r, strings.TrimPrefix(r.URL.Path, "/api/v1/mcp-report-uploads/"))
	})

	handler := NewWorkbenchHandler(WorkbenchHandlerConfig{
		Manager:           mgr,
		AssetStore:        assetStore,
		SceneStore:        scene.NewStore(time.Hour),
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
	return ctx, session, uploadStore
}
