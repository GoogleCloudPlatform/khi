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
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/inspectionserver"
)

func registerTestValidateArchive(
	t *testing.T,
	server *coreinspection.InspectionTaskServer,
	inspectionID string,
	summary string,
	fields map[string]string,
) {
	t.Helper()
	var buf bytes.Buffer
	writer, err := khifilev6model.NewWriter(&buf)
	if err != nil {
		t.Fatalf("NewWriter() unexpected error: %v", err)
	}
	gen := id.NewGenerator()
	builder := khifilev6model.NewBuilder(gen, writer)
	keys := make([]string, 0, len(fields))
	vals := make([]structured.Node, 0, len(fields))
	for k, v := range fields {
		keys = append(keys, k)
		vals = append(vals, structured.NewStandardScalarNode(v))
	}
	bodyNode := structured.NewStandardMap(keys, vals)
	at := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	entryLog := log.NewLogWithTimestamp(gen, structured.NewNodeReader(bodyNode), at)
	if err := builder.LogAccumulator.AddLog(&khifilev6model.StagingLog{
		Log:       entryLog,
		Summary:   summary,
		Timestamp: at,
		Severity:  inspectioncore.SeverityInfo,
		LogType:   k8saudit.LogTypeAudit,
	}); err != nil {
		t.Fatalf("AddLog() unexpected error: %v", err)
	}
	if err := builder.Build(context.Background()); err != nil {
		t.Fatalf("Build() unexpected error: %v", err)
	}

	archivePath := filepath.Join(t.TempDir(), inspectionID+".khi")
	if err := os.WriteFile(archivePath, buf.Bytes(), 0600); err != nil {
		t.Fatalf("os.WriteFile() unexpected error: %v", err)
	}
	store := inspectioncore.NewFileSystemInspectionResultRepository(archivePath)
	server.RegisterImportedInspection(inspectionID, store, typedmap.NewTypedMap().AsReadonly())
}

func TestWorkbenchHandler_HandleValidateReport(t *testing.T) {
	server, inspectionID := inspectionserver.NewServerWithInspection(t, inspectionserver.FeatureTask())
	unstartedID, err := server.CreateInspection(inspectionserver.TypeID)
	if err != nil {
		t.Fatalf("CreateInspection() unexpected error = %v", err)
	}
	indexMgr := workbench.NewInspectionIndexManager(server, t.TempDir())
	mgr := workbench.NewWorkbenchManager(server, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)
	handler := NewWorkbenchHandler(WorkbenchHandlerConfig{Manager: mgr})

	testCases := []struct {
		name  string
		input ValidateReportInput
		want  *mcpsdk.CallToolResult
	}{
		// Flags an ungrounded inline code span against a single inspection ID and lists the checked inspection.
		{
			name: "flags ungrounded inline code spans in report",
			input: ValidateReportInput{
				InspectionIDs: []string{inspectionID},
				Report:        "Pod `hallucinated-pod-xyz` failed.",
			},
			want: wantTextResult(strings.Join([]string{
				"# Report validation",
				"",
				fmt.Sprintf("Inspections checked: `%s`", inspectionID),
				"",
				"Found 1 potential grounding issues.",
				"",
				"## Rules checked",
				"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (1 findings)",
				"",
				"## Findings",
				"Verify each flagged item with `search_timelines`, `search_logs`, or `get_log`, and remove or correct values that do not exist in the checked inspections.",
				"",
				"| Line | Rule | Target | Message |",
				"| --- | --- | --- | --- |",
				"| 1 | `log-existence` | `hallucinated-pod-xyz` | Not found in inspection logs. |",
			}, "\n")),
		},
		// Trims whitespace and deduplicates repeated inspection IDs while preserving first-seen order in the rendered report.
		{
			name: "trims and deduplicates repeated inspectionIds",
			input: ValidateReportInput{
				InspectionIDs: []string{" " + inspectionID + " ", inspectionID},
				Report:        "No inline code spans here.",
			},
			want: wantTextResult(strings.Join([]string{
				"# Report validation",
				"",
				fmt.Sprintf("Inspections checked: `%s`", inspectionID),
				"",
				"Found 0 issues.",
				"",
				"## Rules checked",
				"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (0 findings)",
			}, "\n")),
		},
		// Rejects an empty inspectionIds slice with INVALID_ARGUMENT.
		{
			name: "empty inspectionIds returns INVALID_ARGUMENT",
			input: ValidateReportInput{
				InspectionIDs: nil,
				Report:        "Report text",
			},
			want: wantErrorResult("INVALID_ARGUMENT", "inspectionIds must contain at least one inspection ID."),
		},
		// Rejects inspectionIds containing blank or whitespace-only entries with INVALID_ARGUMENT.
		{
			name: "blank element in inspectionIds returns INVALID_ARGUMENT",
			input: ValidateReportInput{
				InspectionIDs: []string{inspectionID, "   "},
				Report:        "Report text",
			},
			want: wantErrorResult("INVALID_ARGUMENT", "inspectionIds must not contain empty inspection IDs."),
		},
		// Rejects an empty or whitespace-only report when reportUploadId is also absent with INVALID_ARGUMENT.
		{
			name: "empty report returns INVALID_ARGUMENT",
			input: ValidateReportInput{
				InspectionIDs: []string{inspectionID},
				Report:        "   ",
			},
			want: wantErrorResult(
				"INVALID_ARGUMENT",
				"Either `report` or `reportUploadId` is required.",
				"Pass `report` for short inline writeups, or call `request_report_upload` and pass `reportUploadId` after uploading the report file.",
			),
		},
		// Rejects providing both report and reportUploadId with INVALID_ARGUMENT.
		{
			name: "both report and reportUploadId returns INVALID_ARGUMENT",
			input: ValidateReportInput{
				InspectionIDs:  []string{inspectionID},
				Report:         "Report text",
				ReportUploadID: "upload-123",
			},
			want: wantErrorResult(
				"INVALID_ARGUMENT",
				"Provide either `report` or `reportUploadId`, not both.",
				"Pass `report` for short inline writeups, or call `request_report_upload` and pass `reportUploadId` after uploading the report file.",
			),
		},
		// Rejects reportUploadId when report upload storage is not configured on the handler.
		{
			name: "reportUploadId without upload store returns INVALID_ARGUMENT",
			input: ValidateReportInput{
				InspectionIDs:  []string{inspectionID},
				ReportUploadID: "upload-123",
			},
			want: wantErrorResult(
				"INVALID_ARGUMENT",
				"Report uploads are not enabled on this server.",
				"Pass the Markdown report inline via `report` instead.",
			),
		},
		// Returns INSPECTION_NOT_FOUND identifying the missing inspection ID when any ID is unknown.
		{
			name: "unknown inspectionId returns INSPECTION_NOT_FOUND",
			input: ValidateReportInput{
				InspectionIDs: []string{inspectionID, "unknown-id"},
				Report:        "Report text",
			},
			want: wantErrorResult(
				"INSPECTION_NOT_FOUND",
				"Inspection `unknown-id` not found.",
				"Read `khi://inspections` to see existing inspections.",
			),
		},
		// Returns INSPECTION_NOT_READY when a target inspection has not finished running yet.
		{
			name: "not ready inspection returns INSPECTION_NOT_READY",
			input: ValidateReportInput{
				InspectionIDs: []string{inspectionID, unstartedID},
				Report:        "Report text",
			},
			want: wantErrorResult(
				"INSPECTION_NOT_READY",
				fmt.Sprintf("Inspection `%s` is not ready for report validation yet.", unstartedID),
				fmt.Sprintf("Read `khi://inspections/%s` or call `wait_inspection` until it completes.", unstartedID),
			),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res, _, err := handler.handleValidateReport(context.Background(), nil, tc.input)
			if err != nil {
				t.Fatalf("handleValidateReport() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.want, res, ignoreMCPUnexported); diff != "" {
				t.Errorf("handleValidateReport() result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestWorkbenchHandler_HandleValidateReport_MultipleInspections verifies multi-inspection grounding across distinct archives under a minimal workbench memory budget.
func TestWorkbenchHandler_HandleValidateReport_MultipleInspections(t *testing.T) {
	server := inspectionserver.NewServer(t)
	registerTestValidateArchive(t, server, "insp-1", "Pod pod-alpha crashed in ns-alpha", map[string]string{
		"insertId": "alpha111",
		"pod":      "pod-alpha",
	})
	registerTestValidateArchive(t, server, "insp-2", "Pod pod-beta started in ns-beta", map[string]string{
		"insertId": "beta222",
		"pod":      "pod-beta",
	})
	indexMgr := workbench.NewInspectionIndexManager(server, t.TempDir())
	// Use a 1-byte budget to confirm multi-inspection validation succeeds without eviction errors.
	mgr := workbench.NewWorkbenchManager(server, indexMgr, 1)
	t.Cleanup(indexMgr.Wait)
	handler := NewWorkbenchHandler(WorkbenchHandlerConfig{Manager: mgr})

	testCases := []struct {
		name  string
		input ValidateReportInput
		want  *mcpsdk.CallToolResult
	}{
		// Passes with zero issues when spans come from both inspections and composite parts span both archives.
		{
			name: "grounds tokens and composite spans across two inspections",
			input: ValidateReportInput{
				InspectionIDs: []string{"insp-1", "insp-2"},
				Report:        "Correlated `pod-alpha` (`alpha111`) with `pod-beta` (`beta222`) and `ns-alpha/pod-beta`.",
			},
			want: wantTextResult(strings.Join([]string{
				"# Report validation",
				"",
				"Inspections checked: `insp-1`, `insp-2`",
				"",
				"Found 0 issues.",
				"",
				"## Rules checked",
				"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (0 findings)",
			}, "\n")),
		},
		// Flags tokens exclusive to insp-2 when only insp-1 is passed.
		{
			name: "flags tokens from omitted second inspection",
			input: ValidateReportInput{
				InspectionIDs: []string{"insp-1"},
				Report:        "Saw `pod-alpha` and `pod-beta`.",
			},
			want: wantTextResult(strings.Join([]string{
				"# Report validation",
				"",
				"Inspections checked: `insp-1`",
				"",
				"Found 1 potential grounding issues.",
				"",
				"## Rules checked",
				"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (1 findings)",
				"",
				"## Findings",
				"Verify each flagged item with `search_timelines`, `search_logs`, or `get_log`, and remove or correct values that do not exist in the checked inspections.",
				"",
				"| Line | Rule | Target | Message |",
				"| --- | --- | --- | --- |",
				"| 1 | `log-existence` | `pod-beta` | Not found in inspection logs. |",
			}, "\n")),
		},
		// Flags only tokens missing from both inspections when both IDs are provided.
		{
			name: "flags only tokens absent from all checked inspections",
			input: ValidateReportInput{
				InspectionIDs: []string{"insp-1", "insp-2"},
				Report:        "Valid `pod-alpha` and `pod-beta`, invalid `ghost-pod`.",
			},
			want: wantTextResult(strings.Join([]string{
				"# Report validation",
				"",
				"Inspections checked: `insp-1`, `insp-2`",
				"",
				"Found 1 potential grounding issues.",
				"",
				"## Rules checked",
				"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (1 findings)",
				"",
				"## Findings",
				"Verify each flagged item with `search_timelines`, `search_logs`, or `get_log`, and remove or correct values that do not exist in the checked inspections.",
				"",
				"| Line | Rule | Target | Message |",
				"| --- | --- | --- | --- |",
				"| 1 | `log-existence` | `ghost-pod` | Not found in inspection logs. |",
			}, "\n")),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res, _, err := handler.handleValidateReport(context.Background(), nil, tc.input)
			if err != nil {
				t.Fatalf("handleValidateReport() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.want, res, ignoreMCPUnexported); diff != "" {
				t.Errorf("handleValidateReport() result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestWorkbenchHandler_ValidateReportToolSchema verifies that MCP ListTools advertises inspectionIds as a required array without legacy inspectionId and accepts end-to-end CallTool requests.
func TestWorkbenchHandler_ValidateReportToolSchema(t *testing.T) {
	server := inspectionserver.NewServer(t)
	registerTestValidateArchive(t, server, "insp-a", "Pod pod-a failed", map[string]string{"pod": "pod-a"})
	registerTestValidateArchive(t, server, "insp-b", "Pod pod-b recovered", map[string]string{"pod": "pod-b"})
	indexMgr := workbench.NewInspectionIndexManager(server, t.TempDir())
	mgr := workbench.NewWorkbenchManager(server, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)

	mcpServer := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "test-server", Version: "1.0.0"}, nil)
	NewWorkbenchHandler(WorkbenchHandlerConfig{Manager: mgr}).Register(mcpServer)
	clientTransport, serverTransport := mcpsdk.NewInMemoryTransports()
	serverSession, err := mcpServer.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("mcpServer.Connect() failed: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := serverSession.Close(); closeErr != nil {
			t.Errorf("serverSession.Close() failed: %v", closeErr)
		}
	})
	clientSession := connectClient(t, t.Context(), clientTransport)

	toolsRes, err := clientSession.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools() failed: %v", err)
	}
	var validateTool *mcpsdk.Tool
	for _, tl := range toolsRes.Tools {
		if tl.Name == "validate_report" {
			validateTool = tl
			break
		}
	}
	if validateTool == nil {
		t.Fatalf("validate_report tool not registered")
	}

	if _, hasUploadTool := findToolByName(toolsRes.Tools, "request_report_upload"); hasUploadTool {
		t.Errorf("request_report_upload registered when ReportUploadStore is nil, want omitted")
	}

	assertValidateReportSchema(t, validateTool)

	callRes, err := clientSession.CallTool(t.Context(), &mcpsdk.CallToolParams{
		Name: "validate_report",
		Arguments: map[string]any{
			"inspectionIds": []string{"insp-a", "insp-b"},
			"report":        "Observed `pod-a` and `pod-b`.",
		},
	})
	if err != nil {
		t.Fatalf("CallTool(validate_report) failed: %v", err)
	}
	gotText, isErr := toolResultText(t, "validate_report", callRes)
	if isErr {
		t.Fatalf("CallTool(validate_report) returned IsError=true: %s", gotText)
	}
	wantText := strings.Join([]string{
		"# Report validation",
		"",
		"Inspections checked: `insp-a`, `insp-b`",
		"",
		"Found 0 issues.",
		"",
		"## Rules checked",
		"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (0 findings)",
	}, "\n")
	if diff := cmp.Diff(wantText, gotText); diff != "" {
		t.Errorf("CallTool(validate_report) output mismatch (-want +got):\n%s", diff)
	}
}

func assertValidateReportSchema(t *testing.T, validateTool *mcpsdk.Tool) {
	t.Helper()
	schema, ok := validateTool.InputSchema.(map[string]any)
	if !ok {
		t.Fatalf("InputSchema type = %T, want map[string]any", validateTool.InputSchema)
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("InputSchema.properties type = %T, want map[string]any", schema["properties"])
	}
	if _, hasLegacy := props["inspectionId"]; hasLegacy {
		t.Errorf("validate_report InputSchema still exposes legacy inspectionId property")
	}
	inspIDsProp, ok := props["inspectionIds"].(map[string]any)
	if !ok {
		t.Fatalf("validate_report InputSchema missing inspectionIds property")
	}
	if !schemaTypeAllowsArray(inspIDsProp["type"]) {
		t.Errorf("inspectionIds schema type = %v, want array type", inspIDsProp["type"])
	}
	items, ok := inspIDsProp["items"].(map[string]any)
	if !ok || items["type"] != "string" {
		t.Errorf("inspectionIds schema items = %v, want string items", inspIDsProp["items"])
	}
	reportProp, ok := props["report"].(map[string]any)
	if !ok || reportProp["type"] != "string" {
		t.Errorf("report schema = %v, want string property", props["report"])
	}
	reportUploadIDProp, ok := props["reportUploadId"].(map[string]any)
	if !ok || reportUploadIDProp["type"] != "string" {
		t.Errorf("reportUploadId schema = %v, want string property", props["reportUploadId"])
	}
	rawReq, ok := schema["required"].([]any)
	if !ok {
		t.Fatalf("InputSchema.required type = %T, want []any", schema["required"])
	}
	var reqNames []string
	for _, r := range rawReq {
		if s, isStr := r.(string); isStr {
			reqNames = append(reqNames, s)
		}
	}
	slices.Sort(reqNames)
	if diff := cmp.Diff([]string{"inspectionIds"}, reqNames); diff != "" {
		t.Errorf("validate_report required fields mismatch (-want +got):\n%s", diff)
	}
}

func findToolByName(tools []*mcpsdk.Tool, name string) (*mcpsdk.Tool, bool) {
	for _, tl := range tools {
		if tl.Name == name {
			return tl, true
		}
	}
	return nil, false
}

func schemaTypeAllowsArray(schemaType any) bool {
	if s, ok := schemaType.(string); ok {
		return s == "array"
	}
	list, ok := schemaType.([]any)
	if !ok {
		return false
	}
	return slices.Contains(list, any("array"))
}

func TestWorkbenchValidate_Template(t *testing.T) {
	templates := mdtemplate.MustParse(templateFS, "templates/*.md.tmpl")

	testCases := []struct {
		name string
		data *workbench.ReportValidationResult
		want string
	}{
		{
			name: "zero findings",
			data: &workbench.ReportValidationResult{
				Rules: []workbench.ValidationRuleSummary{
					{
						ID:           workbench.RuleIDLogExistence,
						Description:  "Inline code spans (`...`) must exist in the inspection logs.",
						FindingCount: 0,
					},
				},
			},
			want: strings.Join([]string{
				"# Report validation",
				"",
				"Found 0 issues.",
				"",
				"## Rules checked",
				"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (0 findings)",
			}, "\n"),
		},
		// Renders multiple checked inspection IDs in order above the validation summary.
		{
			name: "multiple inspections checked",
			data: &workbench.ReportValidationResult{
				InspectionIDs: []string{"insp-1", "insp-2"},
				Rules: []workbench.ValidationRuleSummary{
					{
						ID:           workbench.RuleIDLogExistence,
						Description:  "Inline code spans (`...`) must exist in the inspection logs.",
						FindingCount: 0,
					},
				},
			},
			want: strings.Join([]string{
				"# Report validation",
				"",
				"Inspections checked: `insp-1`, `insp-2`",
				"",
				"Found 0 issues.",
				"",
				"## Rules checked",
				"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (0 findings)",
			}, "\n"),
		},
		{
			name: "with findings",
			data: &workbench.ReportValidationResult{
				Rules: []workbench.ValidationRuleSummary{
					{
						ID:           workbench.RuleIDLogExistence,
						Description:  "Inline code spans (`...`) must exist in the inspection logs.",
						FindingCount: 2,
					},
				},
				Findings: []workbench.ValidationFinding{
					{
						RuleID:  workbench.RuleIDLogExistence,
						Line:    5,
						Target:  "ghost-insert-id",
						Message: "Not found in inspection logs.",
					},
					{
						RuleID:  workbench.RuleIDLogExistence,
						Line:    12,
						Target:  "default/ghost-pod",
						Message: "Not found in inspection logs (unmatched component: `ghost-pod`).",
					},
				},
			},
			want: strings.Join([]string{
				"# Report validation",
				"",
				"Found 2 potential grounding issues.",
				"",
				"## Rules checked",
				"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (2 findings)",
				"",
				"## Findings",
				"Verify each flagged item with `search_timelines`, `search_logs`, or `get_log`, and remove or correct values that do not exist in the checked inspections.",
				"",
				"| Line | Rule | Target | Message |",
				"| --- | --- | --- | --- |",
				"| 5 | `log-existence` | `ghost-insert-id` | Not found in inspection logs. |",
				"| 12 | `log-existence` | `default/ghost-pod` | Not found in inspection logs (unmatched component: `ghost-pod`). |",
			}, "\n"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := templates.Render("validate_report.md.tmpl", tc.data)
			if err != nil {
				t.Fatalf("templates.Render() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("templates.Render() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestCountLogExistenceFindings verifies log-existence rule count extraction and fallback when the rule is absent.
func TestCountLogExistenceFindings(t *testing.T) {
	testCases := []struct {
		name string
		res  *workbench.ReportValidationResult
		want int
	}{
		// Extracts FindingCount from the matching log-existence rule when multiple rules are present.
		{
			name: "extracts count from log-existence rule among multiple rules",
			res: &workbench.ReportValidationResult{
				Rules: []workbench.ValidationRuleSummary{
					{
						ID:           "other-rule",
						FindingCount: 3,
					},
					{
						ID:           workbench.RuleIDLogExistence,
						FindingCount: 1,
					},
				},
				Findings: make([]workbench.ValidationFinding, 4),
			},
			want: 1,
		},
		// Returns zero when log-existence reports zero findings even if other rules reported findings.
		{
			name: "returns zero when log-existence has zero findings",
			res: &workbench.ReportValidationResult{
				Rules: []workbench.ValidationRuleSummary{
					{
						ID:           workbench.RuleIDLogExistence,
						FindingCount: 0,
					},
					{
						ID:           "other-rule",
						FindingCount: 2,
					},
				},
				Findings: make([]workbench.ValidationFinding, 2),
			},
			want: 0,
		},
		// Falls back to total findings count when the log-existence rule is absent from Rules.
		{
			name: "falls back to total findings when log-existence rule is absent",
			res: &workbench.ReportValidationResult{
				Rules: []workbench.ValidationRuleSummary{
					{
						ID:           "other-rule",
						FindingCount: 2,
					},
				},
				Findings: make([]workbench.ValidationFinding, 2),
			},
			want: 2,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := countLogExistenceFindings(tc.res)

			if got != tc.want {
				t.Errorf("countLogExistenceFindings() = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestRequestReportUpload_Golden verifies that request_report_upload.md.tmpl renders the expected Markdown output and curl command.
func TestRequestReportUpload_Golden(t *testing.T) {
	verifyTemplateGolden(t, "request_report_upload.md.tmpl", ReportUploadGrant{
		ReportUploadID: "REPORT123",
		URL:            "http://127.0.0.1:8080/api/v1/mcp-report-uploads/TOKEN456",
		MaxSizeBytes:   DefaultMaxReportUploadBytes,
		ExpiresAt:      time.Date(2026, 9, 24, 2, 0, 0, 0, time.UTC),
	}, "testdata/request_report_upload.golden.md")
}

// TestWorkbenchHandler_HandleValidateReport_Uploaded verifies reportUploadId resolution across valid, trimmed, pending, unknown, and expired upload states.
func TestWorkbenchHandler_HandleValidateReport_Uploaded(t *testing.T) {
	server := inspectionserver.NewServer(t)
	registerTestValidateArchive(t, server, "insp-1", "Pod pod-alpha crashed", map[string]string{
		"pod": "pod-alpha",
	})
	registerTestValidateArchive(t, server, "insp-2", "Pod pod-beta recovered", map[string]string{
		"pod": "pod-beta",
	})
	indexMgr := workbench.NewInspectionIndexManager(server, t.TempDir())
	mgr := workbench.NewWorkbenchManager(server, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)

	testCases := []struct {
		name          string
		inspectionIDs []string
		prepare       func(t *testing.T, store *ReportUploadStore, clock *time.Time) string
		want          *mcpsdk.CallToolResult
	}{
		// Validates an uploaded Markdown report with trimmed reportUploadId and flags ungrounded spans.
		{
			name:          "validates uploaded report and flags ungrounded span",
			inspectionIDs: []string{"insp-1"},
			prepare: func(t *testing.T, store *ReportUploadStore, _ *time.Time) string {
				t.Helper()
				grant := store.Issue()
				token := strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
				rec := httptest.NewRecorder()
				store.ServeUpload(rec, httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("Observed `pod-alpha` and `ghost-pod`.")), token)
				if rec.Code != http.StatusOK {
					t.Fatalf("ServeUpload() status = %d, want 200", rec.Code)
				}
				return " " + grant.ReportUploadID + " "
			},
			want: wantTextResult(strings.Join([]string{
				"# Report validation",
				"",
				"Inspections checked: `insp-1`",
				"",
				"Found 1 potential grounding issues.",
				"",
				"## Rules checked",
				"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (1 findings)",
				"",
				"## Findings",
				"Verify each flagged item with `search_timelines`, `search_logs`, or `get_log`, and remove or correct values that do not exist in the checked inspections.",
				"",
				"| Line | Rule | Target | Message |",
				"| --- | --- | --- | --- |",
				"| 1 | `log-existence` | `ghost-pod` | Not found in inspection logs. |",
			}, "\n")),
		},
		// Returns REPORT_UPLOAD_PENDING when a grant was issued but no report body has been uploaded yet.
		{
			name:          "pending upload returns REPORT_UPLOAD_PENDING",
			inspectionIDs: []string{"insp-1"},
			prepare: func(t *testing.T, store *ReportUploadStore, _ *time.Time) string {
				t.Helper()
				return store.Issue().ReportUploadID
			},
			want: wantErrorResult(
				"REPORT_UPLOAD_PENDING",
				"No report has been uploaded for `<ID>` yet.",
				"Upload the Markdown report file to the PUT URL returned by `request_report_upload`, then call `validate_report` again.",
			),
		},
		// Returns REPORT_UPLOAD_NOT_FOUND when reportUploadId does not exist in the store.
		{
			name:          "unknown upload ID returns REPORT_UPLOAD_NOT_FOUND",
			inspectionIDs: []string{"insp-1"},
			prepare: func(_ *testing.T, _ *ReportUploadStore, _ *time.Time) string {
				return "missing-upload-id"
			},
			want: wantErrorResult(
				"REPORT_UPLOAD_NOT_FOUND",
				"Report upload `missing-upload-id` not found.",
				"Call `request_report_upload` to get a new upload URL and `reportUploadId`.",
			),
		},
		// Returns REPORT_UPLOAD_EXPIRED when reportUploadId has passed its expiration time.
		{
			name:          "expired upload ID returns REPORT_UPLOAD_EXPIRED",
			inspectionIDs: []string{"insp-1"},
			prepare: func(t *testing.T, store *ReportUploadStore, clock *time.Time) string {
				t.Helper()
				grant := store.Issue()
				*clock = clock.Add(30 * time.Minute)
				return grant.ReportUploadID
			},
			want: wantErrorResult(
				"REPORT_UPLOAD_EXPIRED",
				"Report upload `<ID>` has expired.",
				"Call `request_report_upload` to get a new upload URL and `reportUploadId`.",
			),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
			store := NewReportUploadStore(testReportUploadBaseURL, DefaultMaxReportUploadBytes, DefaultReportUploadTTL)
			store.now = func() time.Time { return now }
			handler := NewWorkbenchHandler(WorkbenchHandlerConfig{
				Manager:           mgr,
				ReportUploadStore: store,
			})
			reportUploadID := tc.prepare(t, store, &now)

			res, _, err := handler.handleValidateReport(context.Background(), nil, ValidateReportInput{
				InspectionIDs:  tc.inspectionIDs,
				ReportUploadID: reportUploadID,
			})

			if err != nil {
				t.Fatalf("handleValidateReport() unexpected error = %v", err)
			}
			want := tc.want
			if textContent, ok := want.Content[0].(*mcpsdk.TextContent); ok && strings.Contains(textContent.Text, "<ID>") {
				want = &mcpsdk.CallToolResult{
					IsError: want.IsError,
					Content: []mcpsdk.Content{
						&mcpsdk.TextContent{
							Text: strings.ReplaceAll(textContent.Text, "<ID>", strings.TrimSpace(reportUploadID)),
						},
					},
				}
			}
			if diff := cmp.Diff(want, res, ignoreMCPUnexported); diff != "" {
				t.Errorf("handleValidateReport() result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestWorkbenchHandler_ReportUploadRoundTrip verifies end-to-end request_report_upload, HTTP PUT upload, and repeated validate_report calls across different inspection sets.
func TestWorkbenchHandler_ReportUploadRoundTrip(t *testing.T) {
	server := inspectionserver.NewServer(t)
	registerTestValidateArchive(t, server, "insp-a", "Pod pod-a failed", map[string]string{"pod": "pod-a"})
	registerTestValidateArchive(t, server, "insp-b", "Pod pod-b recovered", map[string]string{"pod": "pod-b"})
	indexMgr := workbench.NewInspectionIndexManager(server, t.TempDir())
	mgr := workbench.NewWorkbenchManager(server, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)

	mux := http.NewServeMux()
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	uploadBaseURL := ts.URL + "/api/v1/mcp-report-uploads/"
	reportUploadStore := NewReportUploadStore(uploadBaseURL, DefaultMaxReportUploadBytes, DefaultReportUploadTTL)
	mux.HandleFunc("PUT /api/v1/mcp-report-uploads/{uploadToken}", func(w http.ResponseWriter, r *http.Request) {
		reportUploadStore.ServeUpload(w, r, r.PathValue("uploadToken"))
	})

	mcpServer := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "test-server", Version: "1.0.0"}, nil)
	NewWorkbenchHandler(WorkbenchHandlerConfig{
		Manager:           mgr,
		ReportUploadStore: reportUploadStore,
	}).Register(mcpServer)
	clientTransport, serverTransport := mcpsdk.NewInMemoryTransports()
	serverSession, err := mcpServer.Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatalf("mcpServer.Connect() failed: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := serverSession.Close(); closeErr != nil {
			t.Errorf("serverSession.Close() failed: %v", closeErr)
		}
	})
	clientSession := connectClient(t, t.Context(), clientTransport)

	toolsRes, err := clientSession.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools() failed: %v", err)
	}
	if _, found := findToolByName(toolsRes.Tools, "request_report_upload"); !found {
		t.Fatalf("request_report_upload tool not registered")
	}

	grantText, isErr := callTool(t, t.Context(), clientSession, "request_report_upload", map[string]any{})
	if isErr {
		t.Fatalf("request_report_upload returned error: %s", grantText)
	}
	reportUploadID, uploadURL := parseReportUploadGrantMarkdown(t, grantText, uploadBaseURL)

	status, body := putFile(t, uploadURL, "Correlated `pod-a` and `pod-b`.")
	if status != http.StatusOK {
		t.Fatalf("PUT %s status = %d, want 200: %s", uploadURL, status, body)
	}

	firstText, firstIsErr := callTool(t, t.Context(), clientSession, "validate_report", map[string]any{
		"inspectionIds":  []string{"insp-a"},
		"reportUploadId": reportUploadID,
	})
	wantFirst := strings.Join([]string{
		"# Report validation",
		"",
		"Inspections checked: `insp-a`",
		"",
		"Found 1 potential grounding issues.",
		"",
		"## Rules checked",
		"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (1 findings)",
		"",
		"## Findings",
		"Verify each flagged item with `search_timelines`, `search_logs`, or `get_log`, and remove or correct values that do not exist in the checked inspections.",
		"",
		"| Line | Rule | Target | Message |",
		"| --- | --- | --- | --- |",
		"| 1 | `log-existence` | `pod-b` | Not found in inspection logs. |",
	}, "\n")
	checkToolResult(t, "validate_report", firstText, firstIsErr, wantFirst, false)

	secondText, secondIsErr := callTool(t, t.Context(), clientSession, "validate_report", map[string]any{
		"inspectionIds":  []string{"insp-a", "insp-b"},
		"reportUploadId": reportUploadID,
	})
	wantSecond := strings.Join([]string{
		"# Report validation",
		"",
		"Inspections checked: `insp-a`, `insp-b`",
		"",
		"Found 0 issues.",
		"",
		"## Rules checked",
		"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (0 findings)",
	}, "\n")
	checkToolResult(t, "validate_report", secondText, secondIsErr, wantSecond, false)
}

func parseReportUploadGrantMarkdown(t *testing.T, markdown string, wantBaseURL string) (string, string) {
	t.Helper()
	_, afterID, foundID := strings.Cut(markdown, "- Report upload ID: `")
	if !foundID {
		t.Fatalf("request_report_upload output missing Report upload ID line:\n%s", markdown)
	}
	reportUploadID, _, closedID := strings.Cut(afterID, "`")
	if !closedID {
		t.Fatalf("request_report_upload output missing closing backtick for Report upload ID:\n%s", markdown)
	}
	_, afterURL, foundURL := strings.Cut(markdown, "- URL: `")
	if !foundURL {
		t.Fatalf("request_report_upload output missing URL line:\n%s", markdown)
	}
	uploadURL, _, closedURL := strings.Cut(afterURL, "`")
	if !closedURL {
		t.Fatalf("request_report_upload output missing closing backtick for URL:\n%s", markdown)
	}
	if !strings.HasPrefix(uploadURL, wantBaseURL) {
		t.Fatalf("issued upload URL = %q, want prefix %q", uploadURL, wantBaseURL)
	}
	return reportUploadID, uploadURL
}

// TestWorkbenchHandler_HandleValidateReport_MetadataAndVocabulary verifies end-to-end MCP validate_report grounding for inspection metadata, KHI vocabulary, timestamps, and YAML snippets while flagging fabricated values.
func TestWorkbenchHandler_HandleValidateReport_MetadataAndVocabulary(t *testing.T) {
	server := inspectionserver.NewServer(t)
	var buf bytes.Buffer
	writer, err := khifilev6model.NewWriter(&buf)
	if err != nil {
		t.Fatalf("NewWriter() unexpected error: %v", err)
	}
	gen := id.NewGenerator()
	builder := khifilev6model.NewBuilder(gen, writer)
	bodyNode, err := structured.FromYAML(`pod: pod-api
exitCode: 137
generation: 2
`)
	if err != nil {
		t.Fatalf("FromYAML() unexpected error: %v", err)
	}
	at := time.Date(2026, 10, 1, 10, 15, 0, 0, time.UTC)
	entryLog := log.NewLogWithTimestamp(gen, structured.NewNodeReader(bodyNode), at)
	if err := builder.LogAccumulator.AddLog(&khifilev6model.StagingLog{
		Log:       entryLog,
		Summary:   "Pod pod-api exited",
		Timestamp: at,
		Severity:  inspectioncore.SeverityError,
		LogType:   k8saudit.LogTypeAudit,
	}); err != nil {
		t.Fatalf("AddLog() unexpected error: %v", err)
	}
	if err := builder.Build(context.Background()); err != nil {
		t.Fatalf("Build() unexpected error: %v", err)
	}
	archivePath := filepath.Join(t.TempDir(), "inspection-1.khi")
	if err := os.WriteFile(archivePath, buf.Bytes(), 0600); err != nil {
		t.Fatalf("os.WriteFile() unexpected error: %v", err)
	}
	metaMap := typedmap.NewTypedMap()
	header := &inspectionmetadata.HeaderMetadata{
		InspectionName:       "cluster-outage",
		InspectionType:       "Google Kubernetes Engine",
		StartTimeUnixSeconds: time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC).Unix(),
		EndTimeUnixSeconds:   time.Date(2026, 10, 1, 10, 30, 0, 0, time.UTC).Unix(),
	}
	typedmap.Set(metaMap, inspectionmetadata.HeaderMetadataKey, header)
	store := inspectioncore.NewFileSystemInspectionResultRepository(archivePath)
	server.RegisterImportedInspection("inspection-1", store, metaMap.AsReadonly())

	indexMgr := workbench.NewInspectionIndexManager(server, t.TempDir())
	mgr := workbench.NewWorkbenchManager(server, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)
	handler := NewWorkbenchHandler(WorkbenchHandlerConfig{Manager: mgr})

	testCases := []struct {
		name  string
		input ValidateReportInput
		want  *mcpsdk.CallToolResult
	}{
		// Passes with zero issues when report references checked inspection ID, header name, KHI session URL, in-window time range, and YAML snippets.
		{
			name: "grounds metadata vocabulary time range and YAML snippets",
			input: ValidateReportInput{
				InspectionIDs: []string{"inspection-1"},
				Report:        "Checked `inspection-1` (`cluster-outage`) during `10:00Z–10:30Z` via `/session/0?inspectionId=inspection-1` with `timelineQuery`, `generation: 2`, and `exitCode: 137` on `pod-api`.",
			},
			want: wantTextResult(strings.Join([]string{
				"# Report validation",
				"",
				"Inspections checked: `inspection-1`",
				"",
				"Found 0 issues.",
				"",
				"## Rules checked",
				"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (0 findings)",
			}, "\n")),
		},
		// Flags unknown inspection ID and out-of-window timestamp while keeping grounded values clean.
		{
			name: "flags unknown inspection ID and out-of-window timestamp",
			input: ValidateReportInput{
				InspectionIDs: []string{"inspection-1"},
				Report:        "Saw `pod-api` at `12:00Z` in `inspection-999`.",
			},
			want: wantTextResult(strings.Join([]string{
				"# Report validation",
				"",
				"Inspections checked: `inspection-1`",
				"",
				"Found 2 potential grounding issues.",
				"",
				"## Rules checked",
				"- `log-existence`: Inline code spans (`...`) must exist in the inspection logs. (2 findings)",
				"",
				"## Findings",
				"Verify each flagged item with `search_timelines`, `search_logs`, or `get_log`, and remove or correct values that do not exist in the checked inspections.",
				"",
				"| Line | Rule | Target | Message |",
				"| --- | --- | --- | --- |",
				"| 1 | `log-existence` | `12:00Z` | Not found in inspection logs and outside the checked inspection time range. |",
				"| 1 | `log-existence` | `inspection-999` | Not found in inspection logs. |",
			}, "\n")),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res, _, err := handler.handleValidateReport(context.Background(), nil, tc.input)
			if err != nil {
				t.Fatalf("handleValidateReport() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.want, res, ignoreMCPUnexported); diff != "" {
				t.Errorf("handleValidateReport() result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
