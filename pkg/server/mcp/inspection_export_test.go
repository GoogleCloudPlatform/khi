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
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

type exportHTTPResult struct {
	StatusCode         int
	ContentType        string
	ContentLength      string
	ContentDisposition string
	Body               []byte
}

// TestExportInspection_Golden verifies that export_inspection.md.tmpl renders the expected markdown layout.
func TestExportInspection_Golden(t *testing.T) {
	verifyTemplateGolden(t, "export_inspection.md.tmpl", exportInspectionData{
		ID:            "2026-09-24-0130-a1b2",
		URL:           "http://127.0.0.1:8080/api/v1/mcp-assets/ABCDEF.khi",
		FileName:      "prod-cluster-1.khi",
		ShellFileName: "'prod-cluster-1.khi'",
		SizeBytes:     2048,
		ExpiresAt:     time.Date(2026, 9, 24, 2, 30, 0, 0, time.UTC),
	}, "testdata/export_inspection.golden.md")
}

// TestSanitizeExportFileName verifies filename sanitization, extension normalization, and fallbacks.
func TestSanitizeExportFileName(t *testing.T) {
	testCases := []struct {
		name              string
		suggestedFileName string
		inspectionID      string
		want              string
	}{
		// Keeps a clean filename ending with .khi unchanged.
		{
			name:              "clean filename",
			suggestedFileName: "prod-cluster-1.khi",
			inspectionID:      "insp-1",
			want:              "prod-cluster-1.khi",
		},
		// Preserves readable spaces in human-assigned inspection names.
		{
			name:              "filename with spaces",
			suggestedFileName: "prod-cluster-1 restart investigation.khi",
			inspectionID:      "insp-1",
			want:              "prod-cluster-1 restart investigation.khi",
		},
		// Normalizes uppercase .KHI suffix to lowercase .khi.
		{
			name:              "uppercase extension normalized",
			suggestedFileName: "cluster.KHI",
			inspectionID:      "insp-1",
			want:              "cluster.khi",
		},
		// Appends .khi when suggestedFileName omits the extension.
		{
			name:              "missing extension appended",
			suggestedFileName: "prod-cluster-1",
			inspectionID:      "insp-1",
			want:              "prod-cluster-1.khi",
		},
		// Replaces path separators, unsafe punctuation, and control characters with underscores.
		{
			name:              "unsafe characters and CRLF sanitized",
			suggestedFileName: "cluster/a:b*c?d\"e<f>g|h\r\n.khi",
			inspectionID:      "insp-1",
			want:              "cluster_a_b_c_d_e_f_g_h__.khi",
		},
		// Neutralizes directory traversal sequences and leading dots into a single filename segment.
		{
			name:              "path traversal neutralized",
			suggestedFileName: "../../etc/passwd",
			inspectionID:      "insp-1",
			want:              "_.._etc_passwd.khi",
		},
		// Falls back to inspectionID when suggestedFileName is empty or dot-only.
		{
			name:              "empty suggested name falls back to inspection ID",
			suggestedFileName: "   ",
			inspectionID:      "2026-09-24-0130-a1b2",
			want:              "2026-09-24-0130-a1b2.khi",
		},
		// Falls back to inspectionID when suggestedFileName contains only dots before .khi.
		{
			name:              "dot-only stem falls back to inspection ID",
			suggestedFileName: "...khi",
			inspectionID:      "2026-09-24-0130-a1b2",
			want:              "2026-09-24-0130-a1b2.khi",
		},
		// Falls back to default stem when both suggestedFileName and inspectionID yield empty stems.
		{
			name:              "both empty fall back to default",
			suggestedFileName: ".khi",
			inspectionID:      "...",
			want:              "inspection.khi",
		},
		// Preserves non-ASCII Unicode characters in inspection names.
		{
			name:              "Unicode characters preserved",
			suggestedFileName: "障害調査.khi",
			inspectionID:      "insp-1",
			want:              "障害調査.khi",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeExportFileName(tc.suggestedFileName, tc.inspectionID)

			if got != tc.want {
				t.Errorf("sanitizeExportFileName(%q, %q) = %q, want %q", tc.suggestedFileName, tc.inspectionID, got, tc.want)
			}
		})
	}
}

// TestSanitizeFileName verifies extension-parameterized filename sanitization and fallback handling.
func TestSanitizeFileName(t *testing.T) {
	testCases := []struct {
		name              string
		suggestedFileName string
		fallbackID        string
		fallbackStem      string
		ext               string
		want              string
	}{
		// Normalizes uppercase .MD extension to lowercase .md.
		{
			name:              "normalizes uppercase markdown extension",
			suggestedFileName: "incident-summary.MD",
			fallbackID:        "",
			fallbackStem:      "report",
			ext:               ".md",
			want:              "incident-summary.md",
		},
		// Appends .md when the suggested name omits the extension.
		{
			name:              "appends markdown extension",
			suggestedFileName: "incident-summary",
			fallbackID:        "",
			fallbackStem:      "report",
			ext:               ".md",
			want:              "incident-summary.md",
		},
		// Falls back to fallbackStem when both suggested name and fallbackID are empty.
		{
			name:              "falls back to report stem",
			suggestedFileName: "   ",
			fallbackID:        "",
			fallbackStem:      "report",
			ext:               ".md",
			want:              "report.md",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeFileName(tc.suggestedFileName, tc.fallbackID, tc.fallbackStem, tc.ext)

			if got != tc.want {
				t.Errorf("sanitizeFileName(%q, %q, %q, %q) = %q, want %q", tc.suggestedFileName, tc.fallbackID, tc.fallbackStem, tc.ext, got, tc.want)
			}
		})
	}
}

// TestShellSingleQuote verifies POSIX single-quote escaping for shell command snippets.
func TestShellSingleQuote(t *testing.T) {
	testCases := []struct {
		name  string
		value string
		want  string
	}{
		// Wraps a plain filename in single quotes.
		{
			name:  "plain filename",
			value: "prod-cluster-1.khi",
			want:  "'prod-cluster-1.khi'",
		},
		// Preserves spaces and shell metacharacters literally inside single quotes.
		{
			name:  "spaces and metacharacters",
			value: "$(id) `uname` cluster.khi",
			want:  "'$(id) `uname` cluster.khi'",
		},
		// Escapes embedded single quotes using POSIX close-escape-reopen sequence.
		{
			name:  "embedded single quotes",
			value: "team's cluster.khi",
			want:  `'team'\''s cluster.khi'`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := shellSingleQuote(tc.value)

			if got != tc.want {
				t.Errorf("shellSingleQuote(%q) = %q, want %q", tc.value, got, tc.want)
			}
		})
	}
}

// TestInspectionTools_ExportCompletedInspection verifies that a completed executed inspection exports its exact .khi archive over HEAD, repeated GET, and Range requests.
func TestInspectionTools_ExportCompletedInspection(t *testing.T) {
	env := newToolsTestEnv(t)
	id := createAndCompleteExportInspection(t, env, "prod-cluster-1 export test")

	exportText, exportErr := callTool(t, env.ctx, env.session, "export_inspection", map[string]any{
		"inspectionId": id,
	})

	if exportErr {
		t.Fatalf("export_inspection returned error: %s", exportText)
	}
	exportURL := extractExportURL(t, env.serverURL, id, exportText)
	expectedFilePath := filepath.Join(env.server.IOConfig().DataDestination, id+".khi")
	wantBytes, err := os.ReadFile(expectedFilePath)
	if err != nil {
		t.Fatalf("failed to read serialized .khi archive %s: %v", expectedFilePath, err)
	}
	if !strings.Contains(exportText, "- Suggested filename: `prod-cluster-1 export test.khi`") {
		t.Errorf("export_inspection output missing suggested filename:\n%s", exportText)
	}
	if !strings.Contains(exportText, fmt.Sprintf("- Size: %d bytes", len(wantBytes))) {
		t.Errorf("export_inspection output missing expected size %d:\n%s", len(wantBytes), exportText)
	}

	wantDisposition := `attachment; filename="prod-cluster-1 export test.khi"`
	wantSizeStr := strconv.Itoa(len(wantBytes))
	httpCases := []struct {
		name        string
		method      string
		rangeHeader string
		want        exportHTTPResult
	}{
		// Serves archive metadata headers on HEAD with an empty body.
		{
			name:   "HEAD returns archive metadata",
			method: http.MethodHead,
			want: exportHTTPResult{
				StatusCode:         http.StatusOK,
				ContentType:        "application/octet-stream",
				ContentLength:      wantSizeStr,
				ContentDisposition: wantDisposition,
				Body:               []byte{},
			},
		},
		// Serves the exact serialized .khi bytes on the first GET request.
		{
			name:   "first GET returns full archive bytes",
			method: http.MethodGet,
			want: exportHTTPResult{
				StatusCode:         http.StatusOK,
				ContentType:        "application/octet-stream",
				ContentLength:      wantSizeStr,
				ContentDisposition: wantDisposition,
				Body:               wantBytes,
			},
		},
		// Serves identical bytes on repeated GET requests while the token is unexpired.
		{
			name:   "second GET repeats full archive bytes",
			method: http.MethodGet,
			want: exportHTTPResult{
				StatusCode:         http.StatusOK,
				ContentType:        "application/octet-stream",
				ContentLength:      wantSizeStr,
				ContentDisposition: wantDisposition,
				Body:               wantBytes,
			},
		},
		// Serves a byte range slice with 206 Partial Content.
		{
			name:        "Range GET returns leading four bytes",
			method:      http.MethodGet,
			rangeHeader: "bytes=0-3",
			want: exportHTTPResult{
				StatusCode:         http.StatusPartialContent,
				ContentType:        "application/octet-stream",
				ContentLength:      "4",
				ContentDisposition: wantDisposition,
				Body:               wantBytes[:4],
			},
		},
	}

	for _, tc := range httpCases {
		t.Run(tc.name, func(t *testing.T) {
			got := doExportHTTPRequest(t, tc.method, exportURL, tc.rangeHeader)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("%s %s mismatch (-want +got):\n%s", tc.method, exportURL, diff)
			}
		})
	}
}

// TestInspectionTools_ExportImportedInspection verifies that imported inspections export with SuggestedFileName when distinct from InspectionName and fall back to InspectionName when SuggestedFileName is empty.
func TestInspectionTools_ExportImportedInspection(t *testing.T) {
	env := newToolsTestEnv(t)
	archivePayload := []byte("imported-khi-archive-content")
	archivePath := filepath.Join(t.TempDir(), "imported.khi")
	if err := os.WriteFile(archivePath, archivePayload, 0o600); err != nil {
		t.Fatalf("failed to write imported archive: %v", err)
	}
	store := inspectioncore.NewFileSystemInspectionResultRepository(archivePath)

	testCases := []struct {
		name              string
		id                string
		inspectionName    string
		suggestedOverride string
		clearSuggested    bool
		wantDisposition   string
	}{
		// Uses HeaderMetadata.SuggestedFileName when it differs from InspectionName.
		{
			name:              "prefers explicit SuggestedFileName over InspectionName",
			id:                "imported-custom-suggested",
			inspectionName:    "display-only-name",
			suggestedOverride: "custom-archive-name.khi",
			wantDisposition:   "attachment; filename=custom-archive-name.khi",
		},
		// Falls back to HeaderMetadata.InspectionName when SuggestedFileName is blank.
		{
			name:            "falls back to InspectionName when SuggestedFileName is blank",
			id:              "imported-blank-suggested",
			inspectionName:  "fallback-display-name",
			clearSuggested:  true,
			wantDisposition: "attachment; filename=fallback-display-name.khi",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			header := &inspectionmetadata.HeaderMetadata{
				InspectionName: tc.inspectionName,
				InspectionType: "Google Kubernetes Engine",
			}
			md := typedmap.NewTypedMap()
			typedmap.Set(md, inspectionmetadata.HeaderMetadataKey, header)
			env.server.RegisterImportedInspection(tc.id, store, md.AsReadonly())
			// RegisterImportedInspection overwrites SuggestedFileName, so mutate after registration to test distinct header states.
			if tc.suggestedOverride != "" {
				header.SuggestedFileName = tc.suggestedOverride
			}
			if tc.clearSuggested {
				header.SuggestedFileName = "   "
			}

			exportText, exportErr := callTool(t, env.ctx, env.session, "export_inspection", map[string]any{
				"inspectionId": tc.id,
			})

			if exportErr {
				t.Fatalf("export_inspection returned error: %s", exportText)
			}
			exportURL := extractExportURL(t, env.serverURL, tc.id, exportText)
			got := doExportHTTPRequest(t, http.MethodGet, exportURL, "")
			want := exportHTTPResult{
				StatusCode:         http.StatusOK,
				ContentType:        "application/octet-stream",
				ContentLength:      strconv.Itoa(len(archivePayload)),
				ContentDisposition: tc.wantDisposition,
				Body:               archivePayload,
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("GET %s mismatch (-want +got):\n%s", exportURL, diff)
			}
		})
	}
}

// TestInspectionExportNotReadyResult_UnknownPhase verifies the fallback error formatting for unrecognized task progress phases.
func TestInspectionExportNotReadyResult_UnknownPhase(t *testing.T) {
	ctx, rec := metadata.WithRecorder(context.Background())

	res, _, err := inspectionExportNotReadyResult(ctx, "insp-unknown", inspectionmetadata.TaskProgressPhase("PENDING"))

	if err != nil {
		t.Fatalf("inspectionExportNotReadyResult() unexpected error: %v", err)
	}
	gotText, gotIsError := toolResultText(t, "export_inspection", res)
	want := "Error: INSPECTION_NOT_READY\n\n- Inspection `insp-unknown` is in status PENDING and cannot be exported."
	checkToolResult(t, "export_inspection", gotText, gotIsError, want, true)
	if gotCode := rec.Snapshot().ErrorCode; gotCode != "INSPECTION_NOT_READY" {
		t.Errorf("metadata ErrorCode = %q, want %q", gotCode, "INSPECTION_NOT_READY")
	}
}

// TestInspectionTools_ExportNonDonePhases verifies that RUNNING, ERROR, and CANCELLED inspections return INSPECTION_NOT_READY.
func TestInspectionTools_ExportNonDonePhases(t *testing.T) {
	env := newToolsTestEnv(t)

	runningID := env.createInspection(t)
	env.runInspection(t, runningID, map[string]any{"cluster-name": "prod-cluster-1"})
	env.waitBlockingTaskStarted(t)

	errorID := env.createInspection(t, failFeatureID)
	env.runInspection(t, errorID, map[string]any{})
	if _, isErr := callTool(t, env.ctx, env.session, "wait_inspection", map[string]any{
		"inspectionId":   errorID,
		"timeoutSeconds": 30,
	}); isErr {
		t.Fatalf("wait_inspection for error inspection returned unexpected tool error")
	}

	cancelledID := env.createInspection(t)
	env.runInspection(t, cancelledID, map[string]any{"cluster-name": "prod-cluster-1"})
	env.waitBlockingTaskStarted(t)
	if _, isErr := callTool(t, env.ctx, env.session, "cancel_inspection", map[string]any{
		"inspectionId": cancelledID,
	}); isErr {
		t.Fatalf("cancel_inspection returned unexpected tool error")
	}

	testCases := []struct {
		name string
		id   string
		want string
	}{
		// Rejects a running inspection and instructs caller to wait until DONE.
		{
			name: "running",
			id:   runningID,
			want: fmt.Sprintf("Error: INSPECTION_NOT_READY\n\n- Inspection `%s` is still running (status: RUNNING).\n- Call `wait_inspection` until it reaches DONE, then call `export_inspection`.", runningID),
		},
		// Rejects a failed inspection and points to wait_inspection for failed tasks.
		{
			name: "error",
			id:   errorID,
			want: fmt.Sprintf("Error: INSPECTION_NOT_READY\n\n- Inspection `%s` finished with status ERROR and produced no `.khi` archive.\n- Call `wait_inspection` to see which task failed.", errorID),
		},
		// Rejects a cancelled inspection with no archive produced.
		{
			name: "cancelled",
			id:   cancelledID,
			want: fmt.Sprintf("Error: INSPECTION_NOT_READY\n\n- Inspection `%s` was cancelled and produced no `.khi` archive.", cancelledID),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			text, isError := callTool(t, env.ctx, env.session, "export_inspection", map[string]any{
				"inspectionId": tc.id,
			})

			checkToolResult(t, "export_inspection", text, isError, tc.want, true)
		})
	}
}

// TestInspectionTools_ExportUnavailableData verifies that missing ResultStore or unreadable backing files return INSPECTION_DATA_UNAVAILABLE.
func TestInspectionTools_ExportUnavailableData(t *testing.T) {
	env := newToolsTestEnv(t)

	const nilStoreID = "imported-nil-store"
	nilStoreMD := typedmap.NewTypedMap()
	typedmap.Set(nilStoreMD, inspectionmetadata.HeaderMetadataKey, &inspectionmetadata.HeaderMetadata{
		InspectionName: "nil store",
		InspectionType: "Google Kubernetes Engine",
	})
	env.server.RegisterImportedInspection(nilStoreID, nil, nilStoreMD.AsReadonly())

	const missingFileID = "imported-missing-file"
	missingMD := typedmap.NewTypedMap()
	typedmap.Set(missingMD, inspectionmetadata.HeaderMetadataKey, &inspectionmetadata.HeaderMetadata{
		InspectionName: "missing file",
		InspectionType: "Google Kubernetes Engine",
	})
	missingStore := inspectioncore.NewFileSystemInspectionResultRepository(filepath.Join(t.TempDir(), "does-not-exist.khi"))
	env.server.RegisterImportedInspection(missingFileID, missingStore, missingMD.AsReadonly())

	testCases := []struct {
		name       string
		id         string
		wantPrefix string
	}{
		// Rejects a completed inspection registered with a nil ResultStore.
		{
			name:       "nil result store",
			id:         nilStoreID,
			wantPrefix: fmt.Sprintf("Error: INSPECTION_DATA_UNAVAILABLE\n\n- Inspection `%s` has no stored `.khi` archive.", nilStoreID),
		},
		// Rejects a completed inspection whose backing .khi file is missing on disk.
		{
			name:       "missing backing file",
			id:         missingFileID,
			wantPrefix: fmt.Sprintf("Error: INSPECTION_DATA_UNAVAILABLE\n\n- Failed to access `.khi` archive for inspection `%s`:", missingFileID),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			text, isError := callTool(t, env.ctx, env.session, "export_inspection", map[string]any{
				"inspectionId": tc.id,
			})

			if !isError {
				t.Errorf("export_inspection(%s) isError = false, want true", tc.id)
			}
			if !strings.HasPrefix(text, tc.wantPrefix) {
				t.Errorf("export_inspection(%s) = %q, want prefix %q", tc.id, text, tc.wantPrefix)
			}
		})
	}
}

func createAndCompleteExportInspection(t *testing.T, env *toolsTestEnv, name string) string {
	t.Helper()
	text, isError := callTool(t, env.ctx, env.session, "create_inspection", map[string]any{
		"inspectionTypeId": "gcp-gke",
		"name":             name,
	})
	if isError {
		t.Fatalf("create_inspection returned error: %s", text)
	}
	id := extractInspectionID(t, text)
	if errText, errFlag := callTool(t, env.ctx, env.session, "update_inspection_features", map[string]any{
		"inspectionId":      id,
		"enabledFeatureIds": []string{doneFeatureID},
	}); errFlag {
		t.Fatalf("update_inspection_features returned error: %s", errText)
	}
	env.runInspection(t, id, map[string]any{})
	waitText, waitErr := callTool(t, env.ctx, env.session, "wait_inspection", map[string]any{
		"inspectionId":   id,
		"timeoutSeconds": 30,
	})
	if waitErr {
		t.Fatalf("wait_inspection returned error: %s", waitText)
	}
	if waitText != waitDoneText(id) {
		t.Fatalf("wait_inspection = %q, want %q", waitText, waitDoneText(id))
	}
	return id
}

func extractExportURL(t *testing.T, serverURL string, inspectionID string, text string) string {
	t.Helper()
	urlPrefix := fmt.Sprintf("# Export URL for `%s`\n\n- URL: `%s/api/v1/mcp-assets/", inspectionID, serverURL)
	if !strings.HasPrefix(text, urlPrefix) {
		t.Fatalf("export_inspection result does not start with %q:\n%s", urlPrefix, text)
	}
	fileName, _, found := strings.Cut(strings.TrimPrefix(text, urlPrefix), "`")
	if !found || !strings.HasSuffix(fileName, ".khi") {
		t.Fatalf("export_inspection result missing closing backtick or .khi suffix:\n%s", text)
	}
	return serverURL + "/api/v1/mcp-assets/" + fileName
}

func doExportHTTPRequest(t *testing.T, method string, targetURL string, rangeHeader string) exportHTTPResult {
	t.Helper()
	req, err := http.NewRequest(method, targetURL, nil)
	if err != nil {
		t.Fatalf("http.NewRequest() failed: %v", err)
	}
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, targetURL, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("failed to read response body for %s %s: %v", method, targetURL, err)
	}
	return exportHTTPResult{
		StatusCode:         res.StatusCode,
		ContentType:        res.Header.Get("Content-Type"),
		ContentLength:      res.Header.Get("Content-Length"),
		ContentDisposition: res.Header.Get("Content-Disposition"),
		Body:               body,
	}
}
