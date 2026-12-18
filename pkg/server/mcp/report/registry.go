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
	"fmt"
	"slices"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
)

const (
	// MaxDirectives caps the number of embed directives allowed in a single Markdown report.
	MaxDirectives = 200
	// MaxEmbedOutputBytes caps the UTF-8 byte length of a single rendered embed body after middleware execution.
	MaxEmbedOutputBytes = 128 * 1024
	// MaxRenderedReportBytes caps the total UTF-8 byte length of a rendered Markdown report.
	MaxRenderedReportBytes = 16 * 1024 * 1024

	// CodeInvalidArgument indicates malformed directive syntax/YAML, invalid or missing arguments, an unknown embed type, or an unsupported target.
	CodeInvalidArgument = "INVALID_ARGUMENT"
	// CodeTargetNotFound indicates the referenced log ID, badge, or JSONPath selection did not match any item.
	CodeTargetNotFound = "EMBED_TARGET_NOT_FOUND"
	// CodeLimitExceeded indicates the directive count, single embed output, or rendered report exceeded its configured byte/count limit.
	CodeLimitExceeded = "EMBED_LIMIT_EXCEEDED"

	// SeverityError identifies a blocking directive validation finding.
	SeverityError Severity = "error"
	// SeverityWarning identifies a non-blocking directive validation finding.
	SeverityWarning Severity = "warning"
)

const (
	// RefLog requests prefetching a log entry for body and metadata rendering.
	RefLog RefKind = iota
	// RefLogMeta requests prefetching a log entry for zero-YAML query metadata lookup.
	RefLogMeta
	// RefScene requests prefetching a timeline scene without loading its referenced logs.
	RefScene
	// RefSceneWithLogs requests prefetching a timeline scene and all non-zero log IDs referenced by its evidence rows.
	RefSceneWithLogs
)

// RefKind identifies the category of inspection or scene reference returned by RefCollector.
type RefKind int

// Severity classifies a DirectiveDiagnostic as an error or a warning.
type Severity string

// EmbedRequest carries the parsed directive type, raw YAML body, source line, and byte budget for one embed.
type EmbedRequest struct {
	// Type is the directive envelope "type" value (for example, "log").
	Type string
	// RawYAML is the directive's raw YAML body extracted between the comment delimiters.
	RawYAML string
	// Line is the 1-based starting line number of the directive in the source Markdown.
	Line int
	// MaxBytes is the maximum allowed rendered byte size for this directive.
	MaxBytes int
}

// ParamSpec documents a single parameter accepted by an Embedder for discovery resources.
type ParamSpec struct {
	// Name is the camelCase YAML key inside args.
	Name string
	// Type is the human-readable YAML type name (for example, "string", "int", "bool", "[]string").
	Type string
	// Required reports whether callers must supply this parameter.
	Required bool
	// Default is the formatted default value, or empty when no default applies.
	Default string
	// Description explains the parameter contract, bounds, and behavior.
	Description string
}

// EmbedderSpec describes a registered Embedder for sorted discovery output.
type EmbedderSpec struct {
	// Type is the unique directive type identifier.
	Type string
	// Summary is a concise single-sentence summary of what the embedder renders.
	Summary string
	// Params lists all accepted parameters and their metadata.
	Params []ParamSpec
	// Example holds a Markdown snippet illustrating how to invoke this embedder.
	Example string
}

// DirectiveDiagnostic describes a single validation or rendering problem attributed to a directive.
type DirectiveDiagnostic struct {
	// Line is the 1-based line number of the offending directive, or 0 for whole-report limits.
	Line int
	// Code is the UPPER_SNAKE_CASE error or warning code.
	Code string
	// Target identifies the offending argument path or directive target when applicable.
	Target string
	// Message is a human-readable explanation of the finding.
	Message string
	// Severity classifies the finding as SeverityError or SeverityWarning; empty defaults to SeverityError.
	Severity Severity
}

// DiagnosticError wraps a domain-level DirectiveDiagnostic returned from DecodeArgs or Embedder.Render
// so the engine can collect it for fail-all reporting instead of aborting as an internal error.
type DiagnosticError struct {
	// Diagnostic is the structured directive finding to report to the caller.
	Diagnostic DirectiveDiagnostic
}

// EmbedRef identifies a log or scene reference to batch-prefetch before running Validate and Render.
type EmbedRef struct {
	// Kind selects whether this reference targets a log, log metadata, or a timeline scene.
	Kind RefKind
	// InspectionID is the target inspection ID for log references.
	InspectionID string
	// LogID is the 1-based log ID for log references.
	LogID uint32
	// SceneID is the timeline scene ID for scene references.
	SceneID string
}

// EmbedFunc renders a single embed directive into deterministic Markdown.
type EmbedFunc func(ctx context.Context, ectx *EmbedContext, req EmbedRequest) (string, error)

// Middleware wraps an EmbedFunc to transform or inspect rendered Markdown deterministically.
type Middleware func(next EmbedFunc) EmbedFunc

// Embedder defines a pluggable, deterministic renderer for one khi:embed directive type.
type Embedder interface {
	// Type returns the unique directive type identifier.
	Type() string
	// Describe returns static metadata documenting this embedder's parameters and example usage.
	Describe() EmbedderSpec
	// Validate checks directive arguments and target availability without performing full rendering.
	Validate(ctx context.Context, ectx *EmbedContext, req EmbedRequest) []DirectiveDiagnostic
	// Render produces deterministic LF-normalized Markdown for a validated directive request.
	Render(ctx context.Context, ectx *EmbedContext, req EmbedRequest) (string, error)
}

// RefCollector is an optional hook implemented by Embedders so the engine can batch-load cold logs once per inspection.
type RefCollector interface {
	// CollectRefs extracts best-effort log and scene references from req before Validate runs.
	// Returning an error causes the engine to skip prefetching for that directive and surface diagnostics during Validate.
	CollectRefs(req EmbedRequest) ([]EmbedRef, error)
}

// Registry stores registered Embedders and deterministic Middleware wrappers applied during rendering.
type Registry struct {
	embedders   map[string]Embedder
	middlewares []Middleware
}

// NewRegistry returns an empty Registry with no embedders or middleware registered.
func NewRegistry() *Registry {
	return &Registry{
		embedders: make(map[string]Embedder),
	}
}

// NewDefaultRegistry returns a Registry populated with built-in report embedders.
func NewDefaultRegistry() *Registry {
	return NewRegistry()
}

// Register adds embedder to the registry. It panics if embedder is nil and returns an error if its type name is invalid or already registered.
func (r *Registry) Register(embedder Embedder) error {
	if embedder == nil {
		panic("report: Register requires a non-nil Embedder")
	}
	embedType := embedder.Type()
	if strings.TrimSpace(embedType) == "" {
		return fmt.Errorf("invalid embedder type %q: must be non-empty", embedType)
	}
	if _, exists := r.embedders[embedType]; exists {
		return fmt.Errorf("duplicate embedder type %q", embedType)
	}
	r.embedders[embedType] = embedder
	return nil
}

// Use appends deterministic middleware wrappers executed in registration order (first registered runs outermost).
func (r *Registry) Use(middlewares ...Middleware) {
	for _, mw := range middlewares {
		if mw == nil {
			panic("report: Use requires non-nil Middleware")
		}
		r.middlewares = append(r.middlewares, mw)
	}
}

// Lookup returns the Embedder registered under embedType, if any.
func (r *Registry) Lookup(embedType string) (Embedder, bool) {
	emb, ok := r.embedders[embedType]
	return emb, ok
}

// List returns EmbedderSpec entries for all registered embedders sorted ascending by Type.
func (r *Registry) List() []EmbedderSpec {
	specs := make([]EmbedderSpec, 0, len(r.embedders))
	for _, emb := range r.embedders {
		specs = append(specs, emb.Describe())
	}
	slices.SortFunc(specs, func(a, b EmbedderSpec) int {
		return strings.Compare(a.Type, b.Type)
	})
	return specs
}

// renderChecked executes embedder.Render through the middleware chain, normalizes line endings to LF,
// trims leading and trailing EOLs, and verifies the post-condition scan prevents fence/comment breakout.
func (r *Registry) renderChecked(ctx context.Context, ectx *EmbedContext, embedder Embedder, req EmbedRequest) (string, error) {
	fn := embedder.Render
	for i := len(r.middlewares) - 1; i >= 0; i-- {
		fn = r.middlewares[i](fn)
	}
	raw, err := fn(ctx, ectx, req)
	if err != nil {
		return "", err
	}
	normalized := strings.Trim(normalizeEOL(raw), "\n")
	check := md.Scan(normalized)
	if check.HasUnclosedFence || check.HasUnclosedHTMLComment || len(check.Errors) > 0 || len(check.Embeds) > 0 {
		return "", fmt.Errorf("embedder %q produced unsafe markdown that failed post-condition scan", embedder.Type())
	}
	return normalized, nil
}

// Error formats the underlying diagnostic code and message.
func (e *DiagnosticError) Error() string {
	return fmt.Sprintf("[%s] %s", e.Diagnostic.Code, e.Diagnostic.Message)
}
