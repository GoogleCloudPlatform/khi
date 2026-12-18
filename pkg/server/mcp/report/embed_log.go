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

package report

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const (
	embedTypeLog = "log"

	defaultLogMaxLines = 200
	minLogMaxLines     = 2
	maxLogMaxLines     = 2000
	defaultLogMaxBytes = 65536
	minLogMaxBytes     = 256
	maxLogMaxBytes     = MaxEmbedOutputBytes
)

type logEmbedder struct{}

type logArgs struct {
	InspectionID         string   `yaml:"inspectionId"`
	LogID                string   `yaml:"logId"`
	IncludeManagedFields *bool    `yaml:"includeManagedFields"`
	IncludeHeader        *bool    `yaml:"includeHeader"`
	Paths                []string `yaml:"paths"`
	MaxLines             *int     `yaml:"maxLines"`
	MaxBytes             *int     `yaml:"maxBytes"`
}

func (e *logEmbedder) Type() string {
	return embedTypeLog
}

func (e *logEmbedder) Describe() EmbedderSpec {
	return EmbedderSpec{
		Type:    embedTypeLog,
		Summary: "Render a log entry body as a YAML fenced code block.",
		Params: []ParamSpec{
			{
				Name:        "inspectionId",
				Type:        "string",
				Required:    true,
				Description: "Target inspection ID within the request inspectionIds.",
			},
			{
				Name:        "logId",
				Type:        "string",
				Required:    true,
				Description: "Positive uint32 log ID.",
			},
			{
				Name:        "includeManagedFields",
				Type:        "bool",
				Default:     "false",
				Description: "When false, strips metadata.managedFields recursively across all YAML mappings.",
			},
			{
				Name:        "includeHeader",
				Type:        "bool",
				Default:     "false",
				Description: "Prepend a single-line UTC timestamp, severity, log type, and summary header.",
			},
			{
				Name:        "paths",
				Type:        "[]string",
				Description: "Optional JSONPath selectors; fails if none match.",
			},
			{
				Name:        "maxLines",
				Type:        "int",
				Default:     "200",
				Description: "Maximum output lines (2..2000), including the trailing truncation notice.",
			},
			{
				Name:        "maxBytes",
				Type:        "int",
				Default:     "65536",
				Description: "Maximum fenced YAML body bytes (256..131072), capped by remaining request budget.",
			},
		},
		Example: `<!-- khi:embed
type: log
args:
  inspectionId: "inspection-1"
  logId: "1089"
-->`,
	}
}

func (e *logEmbedder) CollectRefs(req EmbedRequest) ([]EmbedRef, error) {
	args, err := DecodeArgs[logArgs](req.RawYAML)
	if err != nil {
		return nil, err
	}
	return collectSingleLogRef(RefLog, args.InspectionID, args.LogID), nil
}

func (e *logEmbedder) Validate(ctx context.Context, ectx *EmbedContext, req EmbedRequest) []DirectiveDiagnostic {
	args, decodeDiag := decodeArgsWithLine[logArgs](req)
	if decodeDiag != nil {
		return []DirectiveDiagnostic{*decodeDiag}
	}
	logID, diags := validateLogTargetArgs(req.Line, args.InspectionID, args.LogID, ectx)
	if args.MaxLines != nil && (*args.MaxLines < minLogMaxLines || *args.MaxLines > maxLogMaxLines) {
		diags = append(diags, *newDiag(req.Line, CodeInvalidArgument, "args.maxLines", fmt.Sprintf("maxLines must be between %d and %d", minLogMaxLines, maxLogMaxLines)))
	}
	if args.MaxBytes != nil && (*args.MaxBytes < minLogMaxBytes || *args.MaxBytes > maxLogMaxBytes) {
		diags = append(diags, *newDiag(req.Line, CodeInvalidArgument, "args.maxBytes", fmt.Sprintf("maxBytes must be between %d and %d", minLogMaxBytes, maxLogMaxBytes)))
	}
	for _, p := range args.Paths {
		if err := scene.ValidateJSONPath(p); err != nil {
			diags = append(diags, *newDiag(req.Line, CodeInvalidArgument, "args.paths", fmt.Sprintf("invalid JSONPath %q: %v", p, err)))
		}
	}
	if len(diags) > 0 {
		return diags
	}
	if _, diag := lookupValidatedLogMeta(ctx, ectx, req.Line, args.InspectionID, logID); diag != nil {
		return []DirectiveDiagnostic{*diag}
	}
	return nil
}

func (e *logEmbedder) Render(ctx context.Context, ectx *EmbedContext, req EmbedRequest) (string, error) {
	args, err := DecodeArgs[logArgs](req.RawYAML)
	if err != nil {
		return "", err
	}
	logID, parseErr := parsePositiveUint32(args.LogID)
	if parseErr != nil {
		return "", newDiagError(req.Line, CodeInvalidArgument, "args.logId", parseErr.Error())
	}
	detail, found, err := ectx.Log(ctx, args.InspectionID, logID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", newDiagError(req.Line, CodeTargetNotFound, "args.logId", fmt.Sprintf("log %q not found in %s", args.LogID, args.InspectionID))
	}

	body := detail.YAMLBody
	if !ptrOrDefault(args.IncludeManagedFields, false) {
		body = workbench.StripManagedFields(body)
	}
	lines, err := extractLogLines(body, detail.Summary, args.Paths, req.Line)
	if err != nil {
		return "", err
	}

	totalLines := len(lines)
	maxLines := ptrOrDefault(args.MaxLines, defaultLogMaxLines)
	truncatedByLines := false
	if totalLines > maxLines {
		lines = append(slices.Clone(lines[:maxLines-1]), formatTruncatedLine(maxLines-1, totalLines))
		truncatedByLines = true
	}

	header := ""
	if ptrOrDefault(args.IncludeHeader, false) {
		header = formatLogHeader(detail)
	}
	limit := req.MaxBytes
	if limit <= 0 {
		limit = MaxEmbedOutputBytes
	}
	joined := strings.Join(lines, "\n")
	overhead := logFenceOverhead(joined, header)
	budget := min(ptrOrDefault(args.MaxBytes, defaultLogMaxBytes), limit-overhead)
	if budget < len("...") {
		return "", newDiagError(req.Line, CodeLimitExceeded, embedTypeLog, "log header and fence exceed remaining byte budget")
	}

	finalBody := fitLogLinesToBudget(lines, totalLines, truncatedByLines, budget)
	fenced := md.Fence("yaml", finalBody)
	if header == "" {
		return fenced, nil
	}
	return header + doubleLF + fenced, nil
}

func extractLogLines(yamlBody string, summary string, paths []string, line int) ([]string, error) {
	if len(paths) == 0 {
		normalized := strings.TrimSuffix(normalizeEOL(yamlBody), "\n")
		if normalized == "" {
			return nil, nil
		}
		return strings.Split(normalized, "\n"), nil
	}
	sliced, err := sliceLogBodyAnyPath(yamlBody, summary, paths)
	if err != nil {
		var notFound *scene.SliceQueryNotFoundError
		if errors.As(err, &notFound) {
			return nil, newDiagError(line, CodeTargetNotFound, "args.paths", err.Error())
		}
		return nil, newDiagError(line, CodeInvalidArgument, "args.paths", err.Error())
	}
	if len(sliced.Lines) == 0 {
		return nil, newDiagError(line, CodeTargetNotFound, "args.paths", "no YAML lines matched the requested paths")
	}
	out := make([]string, len(sliced.Lines))
	for i, l := range sliced.Lines {
		if l.Kind == scene.ExcerptLineKindOmitted {
			out[i] = fmt.Sprintf("# ... (%s)", l.Text)
			continue
		}
		out[i] = l.Text
	}
	return out, nil
}

// sliceLogBodyAnyPath slices yamlBody across all matching JSONPath selectors, failing with
// SliceQueryNotFoundError only when every selector matches zero nodes.
func sliceLogBodyAnyPath(yamlBody string, summary string, paths []string) (*scene.LogSliceResult, error) {
	windows := make([]scene.SliceWindow, len(paths))
	for i, p := range paths {
		windows[i] = scene.SliceWindow{
			Path: p,
		}
	}
	includeSummary := false
	var lastNotFound error
	for len(windows) > 0 {
		res, err := scene.SliceLogBody(yamlBody, summary, scene.LogSliceOptions{
			Windows:        windows,
			IncludeSummary: &includeSummary,
		})
		if err == nil {
			return res, nil
		}
		var notFound *scene.SliceQueryNotFoundError
		if !errors.As(err, &notFound) || notFound.WindowIndex < 0 || notFound.WindowIndex >= len(windows) {
			return nil, err
		}
		lastNotFound = err
		windows = slices.Delete(windows, notFound.WindowIndex, notFound.WindowIndex+1)
	}
	return nil, lastNotFound
}

func fitLogLinesToBudget(lines []string, totalLines int, truncatedByLines bool, budget int) string {
	joined := strings.Join(lines, "\n")
	if len(joined) <= budget {
		return joined
	}
	baseLines := lines
	if truncatedByLines && len(baseLines) > 0 {
		baseLines = baseLines[:len(baseLines)-1]
	}
	prefixBytes := 0
	bestCount := 0
	for i, line := range baseLines {
		nextBytes := prefixBytes + len(line)
		if i > 0 {
			nextBytes++
		}
		notice := formatTruncatedLine(i+1, totalLines)
		if nextBytes+1+len(notice) > budget {
			break
		}
		prefixBytes = nextBytes
		bestCount = i + 1
	}
	if bestCount > 0 {
		return strings.Join(baseLines[:bestCount], "\n") + "\n" + formatTruncatedLine(bestCount, totalLines)
	}
	notice := formatTruncatedLine(1, totalLines)
	if len(notice)+1+len("...") <= budget {
		return truncateUTF8WithEllipsis(baseLines[0], budget-len(notice)-1) + "\n" + notice
	}
	return truncateUTF8WithEllipsis(baseLines[0], budget)
}

func truncateUTF8WithEllipsis(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	keep := maxBytes - len("...")
	for keep > 0 && !utf8.RuneStart(s[keep]) {
		keep--
	}
	return s[:keep] + "..."
}

func formatTruncatedLine(shown int, total int) string {
	return fmt.Sprintf("# ... (truncated: showing %d of %d lines)", shown, total)
}

func formatLogHeader(detail *workbench.RawLogDetail) string {
	return fmt.Sprintf(
		"Log %d | %s | %s | %s | %s",
		detail.LogID,
		detail.Time.UTC().Format(time.RFC3339Nano),
		cleanInline(detail.Severity.GetLabel()),
		cleanInline(detail.LogType),
		cleanInline(detail.Summary),
	)
}

func logFenceOverhead(body string, header string) int {
	fenceLen := 3
	run := 0
	for i := range len(body) {
		if body[i] == '`' {
			run++
			fenceLen = max(fenceLen, run+1)
			continue
		}
		run = 0
	}
	overhead := fenceLen*2 + len("yaml") + 2
	if header != "" {
		overhead += len(header) + 2
	}
	return overhead
}

func collectSingleLogRef(kind RefKind, inspectionID string, logIDStr string) []EmbedRef {
	logID, err := parsePositiveUint32(logIDStr)
	if inspectionID == "" || err != nil {
		return nil
	}
	return []EmbedRef{
		{
			Kind:         kind,
			InspectionID: inspectionID,
			LogID:        logID,
		},
	}
}

func lookupValidatedLogMeta(ctx context.Context, ectx *EmbedContext, line int, inspectionID string, logID uint32) (workbench.LogQueryMetadata, *DirectiveDiagnostic) {
	meta, found, err := ectx.LogQueryMetadata(ctx, inspectionID, logID)
	if err != nil {
		return workbench.LogQueryMetadata{}, newDiag(line, CodeInvalidArgument, "args.logId", err.Error())
	}
	if !found {
		return workbench.LogQueryMetadata{}, newDiag(line, CodeTargetNotFound, "args.logId", fmt.Sprintf("log \"%d\" not found in %s", logID, inspectionID))
	}
	return meta, nil
}

func validateLogTargetArgs(line int, inspectionID string, logIDStr string, ectx *EmbedContext) (uint32, []DirectiveDiagnostic) {
	var diags []DirectiveDiagnostic
	if inspectionID == "" {
		diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.inspectionId", "missing required argument \"inspectionId\""))
	} else if !ectx.HasInspection(inspectionID) {
		diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.inspectionId", fmt.Sprintf("inspection %q is not in inspectionIds", inspectionID)))
	}
	var logID uint32
	if logIDStr == "" {
		diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.logId", "missing required argument \"logId\""))
	} else {
		parsed, err := parsePositiveUint32(logIDStr)
		if err != nil {
			diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.logId", err.Error()))
		} else {
			logID = parsed
		}
	}
	return logID, diags
}

func parsePositiveUint32(raw string) (uint32, error) {
	v, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || v == 0 {
		return 0, fmt.Errorf("logId %q must be a positive uint32 string", raw)
	}
	return uint32(v), nil
}

func cleanInline(s string) string {
	return md.EscapeHTMLCommentOpen(md.InlineText(s))
}

// ptrOrDefault returns *ptr when non-nil, or fallback when an optional YAML field pointer is omitted (nil).
func ptrOrDefault[T any](ptr *T, fallback T) T {
	if ptr == nil {
		return fallback
	}
	return *ptr
}
