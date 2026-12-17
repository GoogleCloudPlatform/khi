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
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/report"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const (
	validateModeDraft = "draft"
	validateModeFinal = "final"
)

// RequestReportUploadInput defines the input parameters for the request_report_upload MCP tool.
type RequestReportUploadInput struct{}

// ValidateReportInput defines the input parameters for the validate_report MCP tool.
type ValidateReportInput struct {
	// InspectionIDs lists one or more unique identifiers of the target inspections to validate against.
	InspectionIDs []string `json:"inspectionIds" jsonschema:"One or more target inspection IDs to validate the report against."`
	// Report is an inline Markdown troubleshooting report or writeup to validate. Supply either report or reportUploadId, not both.
	Report string `json:"report,omitempty" jsonschema:"Inline Markdown report or writeup to validate (up to 4 MiB, for short writeups). Supply either report or reportUploadId, not both."`
	// ReportUploadID references a Markdown report uploaded to the one-time PUT URL returned by request_report_upload. Supply either report or reportUploadId, not both.
	ReportUploadID string `json:"reportUploadId,omitempty" jsonschema:"Upload ID returned by request_report_upload after uploading the Markdown report via HTTP PUT. Preferred for full report files; supply either report or reportUploadId, not both."`
	// Mode selects "draft" (default, allows unexpanded directives) or "final" (rejects unexpanded directives and verifies paired block bodies).
	Mode string `json:"mode,omitempty" jsonschema:"Validation mode: 'draft' (default) or 'final'."`
}

func (h *WorkbenchHandler) handleRequestReportUpload(_ context.Context, _ *mcpsdk.CallToolRequest, _ RequestReportUploadInput) (*mcpsdk.CallToolResult, any, error) {
	return h.templates.ToolResult("request_report_upload.md.tmpl", h.reportUploadStore.Issue())
}

func (h *WorkbenchHandler) handleValidateReport(ctx context.Context, _ *mcpsdk.CallToolRequest, input ValidateReportInput) (*mcpsdk.CallToolResult, any, error) {
	inspectionIDs, errRes, err := normalizeInspectionIDs(ctx, input.InspectionIDs)
	if err != nil || errRes != nil {
		return errRes, nil, err
	}
	mode, errRes := normalizeValidateMode(ctx, input.Mode)
	if errRes != nil {
		return errRes, nil, nil
	}
	reportText, errRes := h.resolveReportContent(ctx, input.Report, input.ReportUploadID)
	if errRes != nil {
		return errRes, nil, nil
	}
	if errRes, err := h.verifyInspectionsReady(ctx, inspectionIDs); err != nil || errRes != nil {
		return errRes, nil, err
	}

	scan := md.Scan(reportText)
	ectx := report.NewEmbedContext(inspectionIDs, h.manager, h.sceneStore)
	defer func() {
		_ = ectx.Close()
	}()
	embedRes, err := report.NewEngine(h.reportRegistry).Validate(ctx, ectx, reportText, scan, mode)
	if err != nil {
		return nil, nil, err
	}

	filteredSpans := filterInlineSpansOutsideRanges(scan.InlineCodeSpans, embedRes.SkippedRanges)
	res, err := h.manager.ValidateReport(
		ctx,
		inspectionIDs,
		reportText,
		workbench.NewLogExistenceRuleForSpans(filteredSpans),
		report.NewRawLogEmbedRule(scan.FencedCodeBlocks, embedRes.SkippedRanges),
	)
	if err != nil {
		return mapInspectionValidationError(ctx, err)
	}

	mergeEmbedValidationResults(res, scan.Errors, embedRes.Diagnostics)
	metadata.SetValidationSummary(ctx, metadata.ValidationSummary{
		InspectionCount:      len(inspectionIDs),
		CheckedSpanCount:     len(filteredSpans),
		TotalFindings:        len(res.Findings),
		LogExistenceFindings: countLogExistenceFindings(res),
		ErrorFindings:        res.ErrorCount(),
		WarningFindings:      res.WarningCount(),
	})
	return h.templates.ToolResult("validate_report.md.tmpl", res)
}

func (h *WorkbenchHandler) resolveReportContent(ctx context.Context, rawReport string, rawUploadID string) (string, *mcpsdk.CallToolResult) {
	hasInlineReport := strings.TrimSpace(rawReport) != ""
	reportUploadID := strings.TrimSpace(rawUploadID)
	hasUploadID := reportUploadID != ""

	if hasInlineReport && hasUploadID {
		res, _, _ := mdtemplate.ErrorResult(ctx, report.CodeInvalidArgument,
			"Provide either `report` or `reportUploadId`, not both.",
			"Pass `report` for short inline writeups, or call `request_report_upload` and pass `reportUploadId` after uploading the report file.")
		return "", res
	}
	if !hasInlineReport && !hasUploadID {
		res, _, _ := mdtemplate.ErrorResult(ctx, report.CodeInvalidArgument,
			"Either `report` or `reportUploadId` is required.",
			"Pass `report` for short inline writeups, or call `request_report_upload` and pass `reportUploadId` after uploading the report file.")
		return "", res
	}
	if hasInlineReport {
		if int64(len(rawReport)) > DefaultMaxReportUploadBytes {
			res, _, _ := mdtemplate.ErrorResult(ctx, report.CodeInvalidArgument,
				fmt.Sprintf("Inline report is %d bytes, exceeding the %d-byte limit.", len(rawReport), DefaultMaxReportUploadBytes),
				"Use `request_report_upload` for large reports.")
			return "", res
		}
		return rawReport, nil
	}
	if h.reportUploadStore == nil {
		res, _, _ := mdtemplate.ErrorResult(ctx, report.CodeInvalidArgument,
			"Report uploads are not enabled on this server.",
			"Pass the Markdown report inline via `report` instead.")
		return "", res
	}

	reportText, err := h.reportUploadStore.Lookup(reportUploadID)
	if err != nil {
		return "", reportUploadLookupErrorResult(ctx, reportUploadID, err)
	}
	return reportText, nil
}

func normalizeValidateMode(ctx context.Context, raw string) (report.ValidationMode, *mcpsdk.CallToolResult) {
	switch strings.TrimSpace(raw) {
	case "", validateModeDraft:
		return report.ValidationModeDraft, nil
	case validateModeFinal:
		return report.ValidationModeFinal, nil
	default:
		res, _, _ := mdtemplate.ErrorResult(ctx, report.CodeInvalidArgument, fmt.Sprintf("Unsupported mode %q.", raw), `Pass "draft" (default) or "final".`)
		return 0, res
	}
}

func normalizeInspectionIDs(ctx context.Context, rawIDs []string) ([]string, *mcpsdk.CallToolResult, error) {
	if len(rawIDs) == 0 {
		res, _, err := mdtemplate.ErrorResult(ctx, report.CodeInvalidArgument, "inspectionIds must contain at least one inspection ID.")
		return nil, res, err
	}
	seen := make(map[string]struct{}, len(rawIDs))
	ids := make([]string, 0, len(rawIDs))
	for _, id := range rawIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			res, _, err := mdtemplate.ErrorResult(ctx, report.CodeInvalidArgument, "inspectionIds must not contain empty inspection IDs.")
			return nil, res, err
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		ids = append(ids, trimmed)
	}
	return ids, nil, nil
}

func filterInlineSpansOutsideRanges(spans []md.InlineCodeSpan, skipped [][2]int) []md.InlineCodeSpan {
	if len(skipped) == 0 {
		return spans
	}
	out := make([]md.InlineCodeSpan, 0, len(spans))
	for _, span := range spans {
		if !report.IsInsideAnyRange(span.Start, span.End, skipped) {
			out = append(out, span)
		}
	}
	return out
}

func mergeEmbedValidationResults(res *workbench.ReportValidationResult, syntaxErrors []md.DirectiveError, embedDiags []report.DirectiveDiagnostic) {
	for i := range res.Findings {
		if res.Findings[i].Severity == "" {
			res.Findings[i].Severity = workbench.ValidationSeverityError
		}
	}
	for _, se := range syntaxErrors {
		res.Findings = append(res.Findings, workbench.ValidationFinding{
			RuleID:   report.RuleIDEmbedSyntax,
			Line:     se.Line,
			Message:  fmt.Sprintf("[%s] %s", report.CodeMalformedDirective, se.Message),
			Severity: workbench.ValidationSeverityError,
		})
	}
	for _, d := range embedDiags {
		sev := workbench.ValidationSeverityError
		if d.Severity == report.SeverityWarning {
			sev = workbench.ValidationSeverityWarning
		}
		res.Findings = append(res.Findings, workbench.ValidationFinding{
			RuleID:   report.RuleIDEmbedDirective,
			Line:     d.Line,
			Target:   d.Target,
			Message:  fmt.Sprintf("[%s] %s", d.Code, d.Message),
			Severity: sev,
		})
	}
	prefixRules := []workbench.ValidationRuleSummary{
		{
			ID:           report.RuleIDEmbedSyntax,
			Description:  "khi:embed HTML comment directives must be syntactically valid and properly paired.",
			FindingCount: len(syntaxErrors),
		},
		{
			ID:           report.RuleIDEmbedDirective,
			Description:  "khi:embed directive arguments, targets, and expanded bodies must be valid.",
			FindingCount: len(embedDiags),
		},
	}
	res.Rules = append(prefixRules, res.Rules...)
	slices.SortStableFunc(res.Findings, func(a, b workbench.ValidationFinding) int {
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		if c := cmp.Compare(a.RuleID, b.RuleID); c != 0 {
			return c
		}
		return cmp.Compare(a.Target, b.Target)
	})
}

func reportUploadLookupErrorResult(ctx context.Context, reportUploadID string, err error) *mcpsdk.CallToolResult {
	var res *mcpsdk.CallToolResult
	switch {
	case errors.Is(err, ErrExpiredReportUpload):
		res, _, _ = mdtemplate.ErrorResult(ctx, "REPORT_UPLOAD_EXPIRED",
			fmt.Sprintf("Report upload %s has expired.", md.Code(reportUploadID)),
			"Call `request_report_upload` to get a new upload URL and `reportUploadId`.")
	case errors.Is(err, ErrPendingReportUpload):
		res, _, _ = mdtemplate.ErrorResult(ctx, "REPORT_UPLOAD_PENDING",
			fmt.Sprintf("No report has been uploaded for %s yet.", md.Code(reportUploadID)),
			"Upload the Markdown report file to the PUT URL returned by `request_report_upload`, then call `validate_report` again.")
	default:
		res, _, _ = mdtemplate.ErrorResult(ctx, "REPORT_UPLOAD_NOT_FOUND",
			fmt.Sprintf("Report upload %s not found.", md.Code(reportUploadID)),
			"Call `request_report_upload` to get a new upload URL and `reportUploadId`.")
	}
	return res
}

func inspectionNotReadyResult(ctx context.Context, id string) (*mcpsdk.CallToolResult, any, error) {
	return mdtemplate.ErrorResult(ctx, "INSPECTION_NOT_READY",
		fmt.Sprintf("Inspection %s is not ready for report validation yet.", md.Code(id)),
		fmt.Sprintf("Read `khi://inspections/%s` or call `wait_inspection` until it completes.", id))
}

func countLogExistenceFindings(res *workbench.ReportValidationResult) int {
	for _, rule := range res.Rules {
		if rule.ID == workbench.RuleIDLogExistence {
			return rule.FindingCount
		}
	}
	return 0
}
