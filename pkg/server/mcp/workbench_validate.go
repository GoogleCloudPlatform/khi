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
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

// ValidateReportInput defines the input parameters for the validate_report MCP tool.
type ValidateReportInput struct {
	// InspectionIDs lists one or more unique identifiers of the target inspections to validate against.
	InspectionIDs []string `json:"inspectionIds" jsonschema:"One or more target inspection IDs to validate the report against."`
	// Report is the Markdown troubleshooting report or writeup to validate against the inspection data.
	Report string `json:"report" jsonschema:"The Markdown report or writeup to validate against the inspection data."`
}

func (h *WorkbenchHandler) handleValidateReport(ctx context.Context, _ *mcpsdk.CallToolRequest, input ValidateReportInput) (*mcpsdk.CallToolResult, any, error) {
	inspectionIDs, errRes, err := normalizeInspectionIDs(ctx, input.InspectionIDs)
	if err != nil || errRes != nil {
		return errRes, nil, err
	}
	if strings.TrimSpace(input.Report) == "" {
		return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "report is required.")
	}

	res, err := h.manager.ValidateReport(ctx, inspectionIDs, input.Report)
	if err != nil {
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

	metadata.SetValidationSummary(ctx, metadata.ValidationSummary{
		InspectionCount:      len(inspectionIDs),
		CheckedSpanCount:     len(md.ExtractInlineCodeSpans(input.Report)),
		TotalFindings:        len(res.Findings),
		LogExistenceFindings: countLogExistenceFindings(res),
	})

	return h.templates.ToolResult("validate_report.md.tmpl", res)
}

func normalizeInspectionIDs(ctx context.Context, rawIDs []string) ([]string, *mcpsdk.CallToolResult, error) {
	if len(rawIDs) == 0 {
		res, _, err := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "inspectionIds must contain at least one inspection ID.")
		return nil, res, err
	}
	seen := make(map[string]struct{}, len(rawIDs))
	ids := make([]string, 0, len(rawIDs))
	for _, id := range rawIDs {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			res, _, err := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "inspectionIds must not contain empty inspection IDs.")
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
	return len(res.Findings)
}
