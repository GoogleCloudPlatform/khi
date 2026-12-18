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
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
)

const doubleLF = "\n" + "\n"

// Engine validates and deterministically expands khi:embed directives using a Registry.
type Engine struct {
	registry *Registry
}

// ExpandedDirective records summary metadata for one expanded directive in RenderResult.
type ExpandedDirective struct {
	// Line is the 1-based starting line number of the directive in the input Markdown.
	Line int
	// Type is the embedder type identifier.
	Type string
	// Target is a compact human-readable identifier of the embedded target.
	Target string
	// OutputBytes is the byte length of the rendered body (excluding begin/end markers) in LF form.
	OutputBytes int
}

// RenderResult contains the rendered Markdown document and per-directive expansion metadata.
type RenderResult struct {
	// Markdown is the expanded Markdown output preserving the input's dominant line ending.
	Markdown string
	// Expanded lists each expanded directive in source document order.
	Expanded []ExpandedDirective
}

// ValidationResult holds directive validation diagnostics and byte ranges of paired embed bodies.
type ValidationResult struct {
	// Diagnostics lists sorted directive errors and warnings produced by Engine.Validate.
	Diagnostics []DirectiveDiagnostic
	// SkippedRanges holds [BodyStart, BodyEnd] byte spans that downstream rules should skip to avoid duplicate findings.
	SkippedRanges [][2]int
}

type preparedDirective struct {
	region   md.EmbedRegion
	req      EmbedRequest
	embedder Embedder
	parseErr *DirectiveDiagnostic
}

// NewEngine creates an Engine backed by registry. registry must be non-nil.
func NewEngine(registry *Registry) *Engine {
	if registry == nil {
		panic("report: NewEngine requires a non-nil Registry")
	}
	return &Engine{
		registry: registry,
	}
}

// Render scans, validates, and deterministically expands all embed directives in markdown,
// preserving khi:embed:begin and khi:embed:end wrapper comments so repeated renders are idempotent.
// If any error-severity diagnostic is encountered, Render returns an empty RenderResult, all collected diagnostics, and a nil error (fail-all).
// Infrastructure failures such as context cancellation or unsafe post-condition output are returned as a non-nil error.
func (e *Engine) Render(ctx context.Context, ectx *EmbedContext, markdown string) (RenderResult, []DirectiveDiagnostic, error) {
	scan := md.Scan(markdown)
	diags := make([]DirectiveDiagnostic, 0, len(scan.Errors))
	for _, scanErr := range scan.Errors {
		diags = append(diags, *newDiag(scanErr.Line, CodeInvalidArgument, "", scanErr.Message))
	}
	if len(scan.Embeds) > MaxDirectives {
		diags = append(diags, *newDiag(scan.Embeds[MaxDirectives].StartLine, CodeLimitExceeded, "", fmt.Sprintf("report contains %d directives, exceeding limit of %d", len(scan.Embeds), MaxDirectives)))
		return RenderResult{}, sortDiagnostics(diags), nil
	}

	prepared, err := e.prepareAndPrefetch(ctx, ectx, scan.Embeds)
	if err != nil {
		return RenderResult{}, nil, err
	}
	diags = append(diags, collectRenderValidationErrors(ctx, ectx, prepared)...)
	if len(diags) > 0 {
		return RenderResult{}, sortDiagnostics(diags), nil
	}

	bodies, renderDiags, err := e.renderPrepared(ctx, ectx, prepared)
	if err != nil {
		return RenderResult{}, nil, err
	}
	if len(renderDiags) > 0 {
		return RenderResult{}, sortDiagnostics(renderDiags), nil
	}
	return spliceRenderedReport(markdown, scan.DominantEOL, prepared, bodies)
}

// Validate validates the pre-scanned embed directives in scan and collects paired body spans for downstream rules to skip.
// Caller-supplied scan.Errors are not duplicated here so callers can report scanner syntax errors under their own rule ID.
func (e *Engine) Validate(ctx context.Context, ectx *EmbedContext, scan md.ScanResult) (ValidationResult, error) {
	if len(scan.Embeds) > MaxDirectives {
		return ValidationResult{
			Diagnostics: []DirectiveDiagnostic{
				*newDiag(scan.Embeds[MaxDirectives].StartLine, CodeLimitExceeded, "", fmt.Sprintf("report contains %d directives, exceeding limit of %d", len(scan.Embeds), MaxDirectives)),
			},
		}, nil
	}
	prepared, err := e.prepareAndPrefetch(ctx, ectx, scan.Embeds)
	if err != nil {
		return ValidationResult{}, err
	}

	var res ValidationResult
	for _, item := range prepared {
		if item.region.Kind == md.DirectivePaired {
			res.SkippedRanges = append(res.SkippedRanges, [2]int{
				item.region.BodyStart,
				item.region.BodyEnd,
			})
		}
		if item.parseErr != nil {
			res.Diagnostics = append(res.Diagnostics, *item.parseErr)
			continue
		}
		for _, d := range item.embedder.Validate(ctx, ectx, item.req) {
			d.Severity = normalizeSeverity(d.Severity)
			res.Diagnostics = append(res.Diagnostics, d)
		}
	}
	res.Diagnostics = sortDiagnostics(res.Diagnostics)
	return res, nil
}

func (e *Engine) prepareAndPrefetch(ctx context.Context, ectx *EmbedContext, regions []md.EmbedRegion) ([]preparedDirective, error) {
	prepared := make([]preparedDirective, len(regions))
	var refs []EmbedRef
	for i, region := range regions {
		item := preparedDirective{
			region: region,
		}
		embedType, diag := parseDirectiveType(region.RawYAML, region.StartLine)
		if diag != nil {
			item.parseErr = diag
			prepared[i] = item
			continue
		}
		emb, ok := e.registry.Lookup(embedType)
		if !ok {
			item.parseErr = newDiag(region.StartLine, CodeInvalidArgument, "type", fmt.Sprintf("unknown embed type %q", embedType))
			prepared[i] = item
			continue
		}
		req := EmbedRequest{
			Type:     embedType,
			RawYAML:  region.RawYAML,
			Line:     region.StartLine,
			MaxBytes: MaxEmbedOutputBytes,
		}
		item.req = req
		item.embedder = emb
		prepared[i] = item
		if collector, implements := emb.(RefCollector); implements {
			if collected, err := collector.CollectRefs(req); err == nil {
				refs = append(refs, collected...)
			}
		}
	}
	if err := ectx.prefetch(ctx, refs); err != nil {
		return nil, err
	}
	return prepared, nil
}

func (e *Engine) renderOne(ctx context.Context, ectx *EmbedContext, item preparedDirective) (string, *DirectiveDiagnostic, error) {
	body, err := e.registry.renderChecked(ctx, ectx, item.embedder, item.req)
	if err != nil {
		var diagErr *DiagnosticError
		if errors.As(err, &diagErr) {
			d := diagErr.Diagnostic
			if d.Line == 0 {
				d.Line = item.region.StartLine
			}
			d.Severity = normalizeSeverity(d.Severity)
			return "", &d, nil
		}
		return "", nil, err
	}
	if len(body) > MaxEmbedOutputBytes {
		return "", newDiag(item.region.StartLine, CodeLimitExceeded, item.req.Type, fmt.Sprintf("rendered output is %d bytes, exceeding limit of %d", len(body), MaxEmbedOutputBytes)), nil
	}
	return body, nil, nil
}

func (e *Engine) renderPrepared(ctx context.Context, ectx *EmbedContext, prepared []preparedDirective) ([]string, []DirectiveDiagnostic, error) {
	bodies := make([]string, len(prepared))
	var diags []DirectiveDiagnostic
	for i, item := range prepared {
		body, diag, err := e.renderOne(ctx, ectx, item)
		if err != nil {
			return nil, nil, err
		}
		if diag != nil {
			diags = append(diags, *diag)
			continue
		}
		bodies[i] = body
	}
	return bodies, diags, nil
}

func collectRenderValidationErrors(ctx context.Context, ectx *EmbedContext, prepared []preparedDirective) []DirectiveDiagnostic {
	var diags []DirectiveDiagnostic
	for _, item := range prepared {
		if item.parseErr != nil {
			diags = append(diags, *item.parseErr)
			continue
		}
		for _, d := range item.embedder.Validate(ctx, ectx, item.req) {
			if normalizeSeverity(d.Severity) == SeverityError {
				d.Severity = SeverityError
				diags = append(diags, d)
			}
		}
	}
	return diags
}

func spliceRenderedReport(markdown string, dominantEOL string, prepared []preparedDirective, bodies []string) (RenderResult, []DirectiveDiagnostic, error) {
	var out strings.Builder
	expanded := make([]ExpandedDirective, len(prepared))
	cursor := 0
	for i, item := range prepared {
		out.WriteString(markdown[cursor:item.region.Start])
		bodyEOL := applyEOL(bodies[i], dominantEOL)
		yamlEOL := applyEOL(normalizeEOL(item.region.RawYAML), dominantEOL)
		out.WriteString("<!-- khi:embed:begin")
		out.WriteString(dominantEOL)
		out.WriteString(yamlEOL)
		out.WriteString("-->")
		out.WriteString(dominantEOL)
		out.WriteString(dominantEOL)
		out.WriteString(bodyEOL)
		out.WriteString(dominantEOL)
		out.WriteString(dominantEOL)
		out.WriteString("<!-- khi:embed:end -->")
		cursor = item.region.End
		expanded[i] = ExpandedDirective{
			Line:        item.region.StartLine,
			Type:        item.req.Type,
			Target:      formatDirectiveTarget(item.req),
			OutputBytes: len(bodies[i]),
		}
	}
	out.WriteString(markdown[cursor:])
	rendered := out.String()
	if len(rendered) > MaxRenderedReportBytes {
		return RenderResult{}, []DirectiveDiagnostic{
			*newDiag(0, CodeLimitExceeded, "", fmt.Sprintf("rendered report is %d bytes, exceeding limit of %d", len(rendered), MaxRenderedReportBytes)),
		}, nil
	}
	return RenderResult{
		Markdown: rendered,
		Expanded: expanded,
	}, nil, nil
}

func normalizeSeverity(s Severity) Severity {
	if s == "" {
		return SeverityError
	}
	return s
}

func sortDiagnostics(diags []DirectiveDiagnostic) []DirectiveDiagnostic {
	slices.SortStableFunc(diags, func(a, b DirectiveDiagnostic) int {
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Code, b.Code); c != 0 {
			return c
		}
		return cmp.Compare(a.Target, b.Target)
	})
	return diags
}

func formatDirectiveTarget(req EmbedRequest) string {
	var env directiveEnvelope[struct {
		InspectionID string `yaml:"inspectionId"`
		LogID        string `yaml:"logId"`
		SceneID      string `yaml:"sceneId"`
	}]
	if err := yaml.Unmarshal([]byte(req.RawYAML), &env); err == nil {
		if env.Args.InspectionID != "" && env.Args.LogID != "" {
			return fmt.Sprintf("%s / logId=%s", env.Args.InspectionID, env.Args.LogID)
		}
		if env.Args.SceneID != "" {
			return env.Args.SceneID
		}
	}
	return req.Type
}

func normalizeEOL(s string) string {
	if !strings.ContainsRune(s, '\r') {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func applyEOL(lfText string, dominantEOL string) string {
	if dominantEOL == "\n" {
		return lfText
	}
	return strings.ReplaceAll(lfText, "\n", dominantEOL)
}
