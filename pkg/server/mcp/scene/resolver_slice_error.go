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

package scene

import (
	"context"
	"errors"
	"fmt"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

type sliceErrorTarget struct {
	inspectionID string
	timelineID   uint32
	logID        uint32
	fieldPath    string
}

func sliceErrorResult(ctx context.Context, err error, target sliceErrorTarget) (*mcpsdk.CallToolResult, bool) {
	if res, ok := revisionLookupErrorResult(ctx, err, target.inspectionID, target.timelineID); ok {
		return res, true
	}
	if errors.Is(err, workbench.ErrLogNotFound) {
		res, _, _ := mdtemplate.ErrorResult(
			ctx,
			"LOG_NOT_FOUND",
			fmt.Sprintf("No log with ID %d exists in inspection %s.", target.logID, md.Code(target.inspectionID)),
			"Use a log ID from `search_logs` or `get_timeline_logs`.",
		)
		return res, true
	}
	var pathErr *InvalidJSONPathError
	if errors.As(err, &pathErr) {
		return invalidJSONPathErrorResult(ctx, pathErr, target.fieldPath), true
	}
	var winErr *InvalidSliceWindowError
	if errors.As(err, &winErr) {
		return invalidSliceWindowErrorResult(ctx, winErr, target.fieldPath), true
	}
	var notFoundErr *SliceQueryNotFoundError
	if errors.As(err, &notFoundErr) {
		return sliceQueryNotFoundErrorResult(ctx, notFoundErr, target.fieldPath), true
	}
	var calloutErr *InvalidExcerptCalloutError
	if errors.As(err, &calloutErr) {
		return invalidExcerptCalloutErrorResult(ctx, calloutErr, target.fieldPath), true
	}
	var calloutNotFoundErr *ExcerptCalloutNotFoundError
	if errors.As(err, &calloutNotFoundErr) {
		return excerptCalloutNotFoundErrorResult(ctx, calloutNotFoundErr, target.fieldPath), true
	}
	var ambiguousErr *AmbiguousExcerptCalloutError
	if errors.As(err, &ambiguousErr) {
		return ambiguousExcerptCalloutErrorResult(ctx, ambiguousErr, target.fieldPath), true
	}
	return nil, false
}

func invalidJSONPathErrorResult(ctx context.Context, pathErr *InvalidJSONPathError, fieldPath string) *mcpsdk.CallToolResult {
	msg := fmt.Sprintf("`%s.paths` is required and must contain at least one JSONPath selector.", fieldPath)
	if pathErr.PathIndex >= 0 {
		msg = fmt.Sprintf("Invalid JSONPath %s in `%s.paths[%d]`: %s.", md.Code(pathErr.Path), fieldPath, pathErr.PathIndex, pathErr.Reason)
	}
	res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", msg)
	return res
}

func invalidSliceWindowErrorResult(ctx context.Context, winErr *InvalidSliceWindowError, fieldPath string) *mcpsdk.CallToolResult {
	msg := fmt.Sprintf("Invalid `%s.windows`: %s.", fieldPath, winErr.Reason)
	if winErr.WindowIndex >= 0 {
		msg = fmt.Sprintf("Invalid `%s.windows[%d]`: %s.", fieldPath, winErr.WindowIndex, winErr.Reason)
	}
	res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", msg)
	return res
}

func sliceQueryNotFoundErrorResult(ctx context.Context, notFoundErr *SliceQueryNotFoundError, fieldPath string) *mcpsdk.CallToolResult {
	bullets := []string{formatSliceNotFoundLead(notFoundErr, fieldPath)}
	if notFoundErr.MatchedPrefix != "" && len(notFoundErr.AvailableKeys) > 0 {
		bullets = append(bullets, fmt.Sprintf("Available keys under %s: `%s`.",
			md.Code(notFoundErr.MatchedPrefix), strings.Join(notFoundErr.AvailableKeys, "`, `")))
	} else if len(notFoundErr.TopLevelKeys) > 0 {
		bullets = append(bullets, fmt.Sprintf("Available top-level keys: `%s`.", strings.Join(notFoundErr.TopLevelKeys, "`, `")))
	}
	if notFoundErr.Summary != "" {
		bullets = append(bullets, fmt.Sprintf("Log summary: %s.", md.Code(notFoundErr.Summary)))
	}
	if notFoundErr.Preview != "" {
		if strings.HasPrefix(fieldPath, "annotations.manifestExcerpts") {
			bullets = append(bullets, fmt.Sprintf("Manifest preview:\n%s", md.Fence("yaml", notFoundErr.Preview)))
		} else {
			bullets = append(bullets, fmt.Sprintf("Changed hunk preview:\n%s", md.Fence("diff", notFoundErr.Preview)))
		}
	}
	bullets = append(bullets, "Inspect the full content with `get_resource_diff` / `get_resource_manifest` / `get_log` to verify available fields.")
	res, _, _ := mdtemplate.ErrorResult(ctx, "SLICE_QUERY_NOT_FOUND", bullets...)
	return res
}

func formatSliceNotFoundLead(notFoundErr *SliceQueryNotFoundError, fieldPath string) string {
	switch {
	case notFoundErr.Path != "" && notFoundErr.Query != "":
		return fmt.Sprintf("Query %s within JSONPath %s in `%s.windows[%d]` matched 0 lines.",
			md.Code(notFoundErr.Query), md.Code(notFoundErr.Path), fieldPath, notFoundErr.WindowIndex)
	case notFoundErr.Path != "":
		selectorRef := fmt.Sprintf("%s.paths[%d]", fieldPath, notFoundErr.WindowIndex)
		if strings.HasPrefix(fieldPath, "annotations.logExcerpts") {
			selectorRef = fmt.Sprintf("%s.windows[%d].path", fieldPath, notFoundErr.WindowIndex)
		}
		return fmt.Sprintf("JSONPath %s in `%s` matched 0 YAML nodes.", md.Code(notFoundErr.Path), selectorRef)
	default:
		return fmt.Sprintf("Query %s in `%s.windows[%d]` matched 0 lines.", md.Code(notFoundErr.Query), fieldPath, notFoundErr.WindowIndex)
	}
}

func invalidExcerptCalloutErrorResult(ctx context.Context, calloutErr *InvalidExcerptCalloutError, fieldPath string) *mcpsdk.CallToolResult {
	msg := fmt.Sprintf("Invalid `%s.callouts[%d]`: %s.", fieldPath, calloutErr.CalloutIndex, calloutErr.Reason)
	res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", msg)
	return res
}

func excerptCalloutNotFoundErrorResult(ctx context.Context, notFoundErr *ExcerptCalloutNotFoundError, fieldPath string) *mcpsdk.CallToolResult {
	calloutRef := fmt.Sprintf("%s.callouts[%d]", fieldPath, notFoundErr.CalloutIndex)
	isDiff := strings.HasPrefix(fieldPath, "annotations.diffExcerpts")
	if notFoundErr.Occurrence > 0 && notFoundErr.MatchCount > 0 {
		bullets := []string{
			fmt.Sprintf("`%s` requested `occurrence` %d, but only %d match(es) were found inside the rendered excerpt.", calloutRef, notFoundErr.Occurrence, notFoundErr.MatchCount),
			formatCalloutCandidateBullet(notFoundErr.Candidates, notFoundErr.MatchCount, isDiff),
			fmt.Sprintf("Choose an `occurrence` in `1..%d` or adjust the selector.", notFoundErr.MatchCount),
		}
		res, _, _ := mdtemplate.ErrorResult(ctx, "EXCERPT_CALLOUT_NOT_FOUND", bullets...)
		return res
	}

	selectorDesc := formatCalloutSelectorDesc(notFoundErr.Path, notFoundErr.Text, notFoundErr.Side)
	bullets := []string{
		fmt.Sprintf("Callout `%s` (%s) matched 0 spans inside the rendered excerpt. Only lines included by `paths`/`windows` (or log `SUMMARY` for `text`-only callouts) are eligible.", calloutRef, selectorDesc),
	}
	if notFoundErr.Preview != "" {
		fenceLang := "yaml"
		if isDiff {
			fenceLang = "diff"
		}
		bullets = append(bullets, fmt.Sprintf("Rendered excerpt preview:\n%s", md.Fence(fenceLang, notFoundErr.Preview)))
	}
	res, _, _ := mdtemplate.ErrorResult(ctx, "EXCERPT_CALLOUT_NOT_FOUND", bullets...)
	return res
}

func ambiguousExcerptCalloutErrorResult(ctx context.Context, ambiguousErr *AmbiguousExcerptCalloutError, fieldPath string) *mcpsdk.CallToolResult {
	calloutRef := fmt.Sprintf("%s.callouts[%d]", fieldPath, ambiguousErr.CalloutIndex)
	selectorDesc := formatCalloutSelectorDesc(ambiguousErr.Path, ambiguousErr.Text, ambiguousErr.Side)
	bullets := []string{
		fmt.Sprintf("Callout `%s` (%s) matched %d spans inside the rendered excerpt.", calloutRef, selectorDesc, ambiguousErr.MatchCount),
		formatCalloutCandidateBullet(ambiguousErr.Candidates, ambiguousErr.MatchCount, ambiguousErr.IsDiff),
	}
	if ambiguousErr.IsDiff {
		bullets = append(bullets, fmt.Sprintf("Disambiguate with `path`, `side` (`added`/`deleted`/`context`), longer `text`, or 1-based `occurrence` (`1..%d`).", ambiguousErr.MatchCount))
	} else {
		bullets = append(bullets, fmt.Sprintf("Disambiguate with `path`, longer `text`, or 1-based `occurrence` (`1..%d`).", ambiguousErr.MatchCount))
	}
	res, _, _ := mdtemplate.ErrorResult(ctx, "AMBIGUOUS_EXCERPT_CALLOUT", bullets...)
	return res
}

func formatCalloutSelectorDesc(path, text string, side ExcerptCalloutSide) string {
	var parts []string
	if path != "" {
		parts = append(parts, fmt.Sprintf("path %s", md.Code(path)))
	}
	if text != "" {
		parts = append(parts, fmt.Sprintf("text %s", md.Code(text)))
	}
	if side != "" {
		parts = append(parts, fmt.Sprintf("side %s", md.Code(string(side))))
	}
	return strings.Join(parts, ", ")
}

func formatCalloutCandidateBullet(candidates []ExcerptCalloutCandidate, totalMatches int, isDiff bool) string {
	lines := make([]string, 0, len(candidates)+1)
	for i, cand := range candidates {
		ref := formatCalloutLineRef(ExcerptLine{
			Kind:       cand.Kind,
			OldLineNum: cand.OldLineNum,
			NewLineNum: cand.NewLineNum,
		}, isDiff)
		lines = append(lines, fmt.Sprintf("%d. %s: %s", i+1, ref, strings.TrimSpace(cand.Text)))
	}
	if totalMatches > len(candidates) {
		lines = append(lines, fmt.Sprintf("... and %d more match(es)", totalMatches-len(candidates)))
	}
	return fmt.Sprintf("Candidate matches:\n%s", md.Fence("text", strings.Join(lines, "\n")))
}
