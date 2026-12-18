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
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/RoaringBitmap/roaring/v2"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/report"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const (
	reportEmbeddersResourceURI    = "khi://report-embedders"
	outputModeArtifact            = "artifact"
	outputModeInline              = "inline"
	maxInlineRenderedBytes        = 64 * 1024
	defaultRenderedReportStem     = "report"
	markdownAssetExtension        = ".md"
	markdownAssetContentType      = "text/markdown; charset=utf-8"
	codeEmbedValidationFailed     = "EMBED_VALIDATION_FAILED"
	codeEmbedLimitExceeded        = "EMBED_LIMIT_EXCEEDED"
	codeRenderedTooLargeForInline = "RENDERED_REPORT_TOO_LARGE_FOR_INLINE"
)

// RenderReportInput defines the input parameters for the render_report MCP tool.
type RenderReportInput struct {
	// InspectionIDs lists one or more target inspection IDs allowed for embed directives in the report.
	InspectionIDs []string `json:"inspectionIds" jsonschema:"One or more target inspection IDs allowed for embed directives in the report."`
	// Report is an inline Markdown report containing khi:embed directives. Supply either report or reportUploadId, not both.
	Report string `json:"report,omitempty" jsonschema:"Inline Markdown report containing khi:embed directives (up to 4 MiB). Supply either report or reportUploadId, not both."`
	// ReportUploadID references a Markdown report uploaded via request_report_upload. Supply either report or reportUploadId, not both.
	ReportUploadID string `json:"reportUploadId,omitempty" jsonschema:"Upload ID returned by request_report_upload. Supply either report or reportUploadId, not both."`
	// OutputMode selects "artifact" (default download URL) or "inline" (fenced Markdown up to 64 KiB).
	OutputMode string `json:"outputMode,omitempty" jsonschema:"Output mode: 'artifact' (default download URL) or 'inline' (up to 64 KiB)."`
	// FileName suggests the download filename for artifact mode (defaults to "report.md"; extension forced to .md).
	FileName string `json:"fileName,omitempty" jsonschema:"Suggested download filename for artifact mode (defaults to 'report.md'; forced to .md extension)."`
}

type renderReportTemplateData struct {
	InspectionIDs []string
	Expanded      []report.ExpandedDirective
	OutputBytes   int
	IsInline      bool
	FileName      string
	DownloadURL   string
	ExpiresAt     time.Time
	CurlCommand   string
	InlineBody    string
}

type reportEmbedderTemplateData struct {
	Type           string
	Summary        string
	ArgsSchemaJSON string
	Example        string
}

func (h *WorkbenchHandler) handleRenderReport(ctx context.Context, _ *mcpsdk.CallToolRequest, input RenderReportInput) (*mcpsdk.CallToolResult, any, error) {
	inspectionIDs, errRes, err := normalizeInspectionIDs(ctx, input.InspectionIDs)
	if err != nil || errRes != nil {
		return errRes, nil, err
	}
	outputMode, errRes := normalizeOutputMode(ctx, input.OutputMode)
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

	ectx := report.NewEmbedContext(inspectionIDs, h.manager, h.sceneStore)
	defer func() {
		_ = ectx.Close()
	}()
	rendered, diags, err := report.NewEngine(h.reportRegistry).Render(ctx, ectx, reportText)
	if err != nil {
		return nil, nil, err
	}
	if len(diags) > 0 {
		return h.templates.ErrorToolResult(ctx, codeEmbedValidationFailed, "render_report_error.md.tmpl", diags)
	}
	return h.formatRenderedReportResult(ctx, inspectionIDs, input, outputMode, rendered)
}

func (h *WorkbenchHandler) formatRenderedReportResult(
	ctx context.Context,
	inspectionIDs []string,
	input RenderReportInput,
	outputMode string,
	rendered report.RenderResult,
) (*mcpsdk.CallToolResult, any, error) {
	data := renderReportTemplateData{
		InspectionIDs: inspectionIDs,
		Expanded:      rendered.Expanded,
		OutputBytes:   len(rendered.Markdown),
	}
	if outputMode == outputModeInline {
		if len(rendered.Markdown) > maxInlineRenderedBytes {
			return mdtemplate.ErrorResult(
				ctx,
				codeRenderedTooLargeForInline,
				fmt.Sprintf("Rendered report is %d bytes, exceeding the %d-byte inline limit; no artifact was issued.", len(rendered.Markdown), maxInlineRenderedBytes),
				`Retry render_report with outputMode="artifact" (the default) to download the rendered file.`,
			)
		}
		data.IsInline = true
		data.InlineBody = rendered.Markdown
		return h.templates.ToolResult("render_report.md.tmpl", data)
	}

	fileName := sanitizeFileName(input.FileName, "", defaultRenderedReportStem, markdownAssetExtension)
	grant, err := h.assetStore.Issue([]byte(rendered.Markdown), markdownAssetContentType, markdownAssetExtension, fileName)
	if errors.Is(err, ErrAssetTooLarge) {
		return mdtemplate.ErrorResult(ctx, codeEmbedLimitExceeded, "Rendered report exceeds the asset store byte limit; no artifact was issued.")
	}
	if err != nil {
		return nil, nil, err
	}
	data.FileName = fileName
	data.DownloadURL = grant.URL
	data.ExpiresAt = grant.ExpiresAt
	data.CurlCommand = fmt.Sprintf("curl --fail-with-body -o %s %s", shellSingleQuote(fileName), shellSingleQuote(grant.URL))
	return h.templates.ToolResult("render_report.md.tmpl", data)
}

func (h *WorkbenchHandler) handleReportEmbeddersResource(_ context.Context, _ *mcpsdk.ReadResourceRequest) (*mcpsdk.ReadResourceResult, error) {
	specs := h.reportRegistry.List()
	entries := make([]reportEmbedderTemplateData, len(specs))
	for i, spec := range specs {
		var schemaJSON string
		if spec.ArgsSchema != nil {
			raw, err := json.MarshalIndent(spec.ArgsSchema, "", "  ")
			if err != nil {
				return nil, fmt.Errorf("marshal args schema for %q: %w", spec.Type, err)
			}
			schemaJSON = string(raw)
		}
		entries[i] = reportEmbedderTemplateData{
			Type:           spec.Type,
			Summary:        spec.Summary,
			ArgsSchemaJSON: schemaJSON,
			Example:        spec.Example,
		}
	}
	return h.templates.ResourceResult(reportEmbeddersResourceURI, "report_embedders.md.tmpl", entries)
}

func (h *WorkbenchHandler) verifyInspectionsReady(ctx context.Context, inspectionIDs []string) (*mcpsdk.CallToolResult, error) {
	empty := roaring.New()
	for _, id := range inspectionIDs {
		if _, err := h.manager.LoadLogs(ctx, id, empty); err != nil {
			res, _, mappedErr := mapInspectionValidationError(ctx, err)
			return res, mappedErr
		}
	}
	return nil, nil
}

func mapInspectionValidationError(ctx context.Context, err error) (*mcpsdk.CallToolResult, any, error) {
	var valErr *workbench.InspectionValidationError
	if errors.As(err, &valErr) {
		if errors.Is(err, workbench.ErrInspectionNotFound) {
			return inspectionNotFoundResult(ctx, valErr.InspectionID)
		}
		if errors.Is(err, workbench.ErrInspectionNotReady) {
			return inspectionNotReadyResult(ctx, valErr.InspectionID)
		}
	}
	return nil, nil, err
}

func normalizeOutputMode(ctx context.Context, raw string) (string, *mcpsdk.CallToolResult) {
	switch strings.TrimSpace(raw) {
	case "", outputModeArtifact:
		return outputModeArtifact, nil
	case outputModeInline:
		return outputModeInline, nil
	default:
		res, _, _ := mdtemplate.ErrorResult(ctx, report.CodeInvalidArgument, fmt.Sprintf("Unsupported outputMode %q.", raw), `Pass "artifact" (default) or "inline".`)
		return "", res
	}
}
