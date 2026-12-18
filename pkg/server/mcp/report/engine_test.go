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
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
)

type stubRefEmbedder struct {
	stubEmbedder
	refs []EmbedRef
}

// TestEngine_RenderIdempotent verifies paired marker rendering is idempotent, supports empty bodies, and ignores validation warnings.
func TestEngine_RenderIdempotent(t *testing.T) {
	reg := NewRegistry()
	if err := reg.Register(&stubEmbedder{
		embedType: "echo",
		validateFn: func(_ context.Context, _ *EmbedContext, req EmbedRequest) []DirectiveDiagnostic {
			return []DirectiveDiagnostic{
				{
					Line:     req.Line,
					Code:     "INFO_WARN",
					Severity: SeverityWarning,
					Message:  "ignored by render",
				},
			}
		},
		renderFn: func(_ context.Context, _ *EmbedContext, req EmbedRequest) (string, error) {
			args, err := DecodeArgs[struct {
				Text string `yaml:"text"`
			}](req.RawYAML)
			if err != nil {
				return "", err
			}
			return "\n" + args.Text + "\n", nil
		},
	}); err != nil {
		t.Fatalf("Register() unexpected error: %v", err)
	}
	eng := NewEngine(reg)
	ectx := NewEmbedContext([]string{
		"insp-1",
	}, newTestLogLoader(t, nil), scene.NewStore(time.Hour))
	input := `Before

<!-- khi:embed
type: echo
args:
  text: "hello"
-->

<!-- khi:embed
type: echo
args:
  text: ""
-->

After
`

	first, firstDiags, firstErr := eng.Render(context.Background(), ectx, input)
	second, secondDiags, secondErr := eng.Render(context.Background(), ectx, first.Markdown)

	if firstErr != nil || secondErr != nil {
		t.Fatalf("Render() unexpected errors: first=%v second=%v", firstErr, secondErr)
	}
	if len(firstDiags) != 0 || len(secondDiags) != 0 {
		t.Fatalf("Render() unexpected diagnostics: first=%+v second=%+v", firstDiags, secondDiags)
	}
	wantFirst := `Before

<!-- khi:embed:begin
type: echo
args:
  text: "hello"
-->

hello

<!-- khi:embed:end -->

<!-- khi:embed:begin
type: echo
args:
  text: ""
-->



<!-- khi:embed:end -->

After
`
	if diff := cmp.Diff(wantFirst, first.Markdown); diff != "" {
		t.Errorf("first Render() mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(first.Markdown, second.Markdown); diff != "" {
		t.Errorf("second Render() is not idempotent (-first +second):\n%s", diff)
	}
	wantExpanded := []ExpandedDirective{
		{
			Line:        3,
			Type:        "echo",
			Target:      "echo",
			OutputBytes: 5,
		},
		{
			Line:        9,
			Type:        "echo",
			Target:      "echo",
			OutputBytes: 0,
		},
	}
	if diff := cmp.Diff(wantExpanded, first.Expanded); diff != "" {
		t.Errorf("Expanded mismatch (-want +got):\n%s", diff)
	}
}

// TestEngine_RenderPreservesCRLF verifies CRLF input stays CRLF without producing double carriage returns.
func TestEngine_RenderPreservesCRLF(t *testing.T) {
	reg := NewRegistry()
	if err := reg.Register(&stubEmbedder{
		embedType: "echo",
		renderFn: func(_ context.Context, _ *EmbedContext, _ EmbedRequest) (string, error) {
			return `line1
line2`, nil
		},
	}); err != nil {
		t.Fatalf("Register() unexpected error: %v", err)
	}
	eng := NewEngine(reg)
	ectx := NewEmbedContext(nil, newTestLogLoader(t, nil), scene.NewStore(time.Hour))
	input := "<!-- khi:embed\r\ntype: echo\r\n-->\r\n"

	res, diags, err := eng.Render(context.Background(), ectx, input)

	if err != nil || len(diags) != 0 {
		t.Fatalf("Render() err=%v diags=%+v", err, diags)
	}
	want := "<!-- khi:embed:begin\r\ntype: echo\r\n-->\r\n\r\nline1\r\nline2\r\n\r\n<!-- khi:embed:end -->\r\n"
	if diff := cmp.Diff(want, res.Markdown); diff != "" {
		t.Errorf("CRLF Render() mismatch (-want +got):\n%s", diff)
	}
}

// TestEngine_RenderMiddlewareOrderAndSizeLimit verifies middleware executes outermost-first and output byte limits are enforced after middleware expansion.
func TestEngine_RenderMiddlewareOrderAndSizeLimit(t *testing.T) {
	testCases := []struct {
		name      string
		payload   string
		extraByte int
		wantBody  string
		wantCode  string
	}{
		// Wraps rendered output with the first registered middleware outermost.
		{
			name:     "outermost middleware runs first",
			payload:  "core",
			wantBody: "[outer:[inner:core]]",
		},
		// Rejects output pushed past MaxEmbedOutputBytes by middleware expansion.
		{
			name:      "middleware expansion exceeding limit fails",
			payload:   strings.Repeat("x", MaxEmbedOutputBytes),
			extraByte: 1,
			wantCode:  CodeLimitExceeded,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reg := NewRegistry()
			if err := reg.Register(&stubEmbedder{
				embedType: "echo",
				renderFn: func(_ context.Context, _ *EmbedContext, _ EmbedRequest) (string, error) {
					return tc.payload, nil
				},
			}); err != nil {
				t.Fatalf("Register() unexpected error: %v", err)
			}
			if tc.extraByte > 0 {
				reg.Use(func(next EmbedFunc) EmbedFunc {
					return func(ctx context.Context, ectx *EmbedContext, req EmbedRequest) (string, error) {
						body, err := next(ctx, ectx, req)
						return body + strings.Repeat("y", tc.extraByte), err
					}
				})
			} else {
				reg.Use(
					func(next EmbedFunc) EmbedFunc {
						return func(ctx context.Context, ectx *EmbedContext, req EmbedRequest) (string, error) {
							body, err := next(ctx, ectx, req)
							return "[outer:" + body + "]", err
						}
					},
					func(next EmbedFunc) EmbedFunc {
						return func(ctx context.Context, ectx *EmbedContext, req EmbedRequest) (string, error) {
							body, err := next(ctx, ectx, req)
							return "[inner:" + body + "]", err
						}
					},
				)
			}
			eng := NewEngine(reg)
			ectx := NewEmbedContext(nil, newTestLogLoader(t, nil), scene.NewStore(time.Hour))
			input := `<!-- khi:embed
type: echo
-->
`

			res, diags, err := eng.Render(context.Background(), ectx, input)

			if err != nil {
				t.Fatalf("Render() unexpected error: %v", err)
			}
			if tc.wantCode != "" {
				if len(diags) != 1 || diags[0].Code != tc.wantCode {
					t.Fatalf("Render() diags = %+v, want single %s", diags, tc.wantCode)
				}
				return
			}
			if len(diags) != 0 {
				t.Fatalf("Render() unexpected diagnostics: %+v", diags)
			}
			wantMarkdown := wrapTestEmbed(strings.TrimSuffix(input, "\n"), tc.wantBody) + "\n"
			if diff := cmp.Diff(wantMarkdown, res.Markdown); diff != "" {
				t.Errorf("Markdown mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestEngine_RenderPostConditionAndErrorPropagation verifies unsafe rendered Markdown and infrastructure errors abort immediately while DiagnosticError values are collected fail-all.
func TestEngine_RenderPostConditionAndErrorPropagation(t *testing.T) {
	testCases := []struct {
		name      string
		output    string
		renderErr error
		wantErr   bool
		wantCode  string
	}{
		// Aborts with an internal error when output leaves a fenced code block unclosed.
		{
			name:    "unclosed fence fails post-condition",
			output:  "```yaml" + "\n" + "key: val",
			wantErr: true,
		},
		// Aborts with an internal error when output leaves an HTML comment unclosed.
		{
			name:    "unclosed HTML comment fails post-condition",
			output:  "<!-- unclosed",
			wantErr: true,
		},
		// Aborts with an internal error when output injects a new directive.
		{
			name: "injected directive fails post-condition",
			output: `<!-- khi:embed
type: echo
-->`,
			wantErr: true,
		},
		// Propagates a context.Canceled error returned by an embedder as a Go error.
		{
			name:      "context canceled propagates",
			renderErr: context.Canceled,
			wantErr:   true,
		},
		// Collects a domain DiagnosticError without returning a Go error.
		{
			name:      "diagnostic error collected fail-all",
			renderErr: newDiagError(0, CodeTargetNotFound, "args.paths", "no match"),
			wantCode:  CodeTargetNotFound,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reg := NewRegistry()
			if err := reg.Register(&stubEmbedder{
				embedType: "echo",
				renderFn: func(_ context.Context, _ *EmbedContext, _ EmbedRequest) (string, error) {
					return tc.output, tc.renderErr
				},
			}); err != nil {
				t.Fatalf("Register() unexpected error: %v", err)
			}
			eng := NewEngine(reg)
			ectx := NewEmbedContext(nil, newTestLogLoader(t, nil), scene.NewStore(time.Hour))

			res, diags, err := eng.Render(context.Background(), ectx, `<!-- khi:embed
type: echo
-->
`)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("Render() err = nil, want non-nil error")
				}
				if tc.renderErr != nil && !errors.Is(err, tc.renderErr) {
					t.Errorf("Render() err = %v, want %v", err, tc.renderErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Render() unexpected error: %v", err)
			}
			if res.Markdown != "" {
				t.Errorf("Render() returned non-empty markdown on fail-all: %q", res.Markdown)
			}
			if len(diags) != 1 || diags[0].Code != tc.wantCode || diags[0].Line != 1 {
				t.Errorf("Render() diags = %+v, want single %s at line 1", diags, tc.wantCode)
			}
		})
	}
}

// TestEngine_RenderFailAllAndDirectiveLimit verifies scanner errors, unknown types, and the MaxDirectives cap are reported.
func TestEngine_RenderFailAllAndDirectiveLimit(t *testing.T) {
	eng := NewEngine(NewRegistry())
	ectx := NewEmbedContext(nil, newTestLogLoader(t, nil), scene.NewStore(time.Hour))
	input := `  <!-- khi:embed
type: nope
-->

<!-- khi:embed
type: missing_type
-->
`
	many := strings.Repeat(`<!-- khi:embed
type: missing_type
-->
`, MaxDirectives+1)

	_, diags, err := eng.Render(context.Background(), ectx, input)
	_, limitDiags, limitErr := eng.Render(context.Background(), ectx, many)

	if err != nil || limitErr != nil {
		t.Fatalf("Render() unexpected errors: %v / %v", err, limitErr)
	}
	gotCodes := make([]string, len(diags))
	for i, d := range diags {
		gotCodes[i] = d.Code
	}
	wantCodes := []string{
		CodeInvalidArgument,
		CodeInvalidArgument,
	}
	if diff := cmp.Diff(wantCodes, gotCodes); diff != "" {
		t.Errorf("fail-all codes mismatch (-want +got):\n%s", diff)
	}
	if len(limitDiags) != 1 || limitDiags[0].Code != CodeLimitExceeded {
		t.Errorf("limit diagnostics = %+v, want single %s", limitDiags, CodeLimitExceeded)
	}
}

// TestEngine_RenderBatchesLogEmbeddersOnce verifies Engine.Render invokes LoadLogs once per inspection for multiple log directives.
func TestEngine_RenderBatchesLogEmbeddersOnce(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary:  "one",
				yamlBody: `insertId: "a"`,
			},
			{
				summary:  "two",
				yamlBody: `insertId: "b"`,
			},
		},
	})
	reg := NewRegistry()
	for _, emb := range []Embedder{
		&stubRefEmbedder{
			stubEmbedder: stubEmbedder{
				embedType: "stub_log",
			},
			refs: []EmbedRef{
				{
					Kind:         RefLog,
					InspectionID: "insp-1",
					LogID:        1,
				},
			},
		},
		&stubRefEmbedder{
			stubEmbedder: stubEmbedder{
				embedType: "stub_query",
			},
			refs: []EmbedRef{
				{
					Kind:         RefLogMeta,
					InspectionID: "insp-1",
					LogID:        2,
				},
			},
		},
	} {
		if err := reg.Register(emb); err != nil {
			t.Fatalf("Register(%q) unexpected error: %v", emb.Type(), err)
		}
	}
	eng := NewEngine(reg)
	ectx := NewEmbedContext([]string{
		"insp-1",
	}, loader, scene.NewStore(time.Hour))
	input := `<!-- khi:embed
type: stub_log
-->

<!-- khi:embed
type: stub_query
-->
`

	_, diags, err := eng.Render(context.Background(), ectx, input)

	if err != nil {
		t.Fatalf("Render() unexpected error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("Render() unexpected diagnostics: %+v", diags)
	}
	wantCalls := []loadCall{
		{
			inspectionID: "insp-1",
			logIDs: []uint32{
				1,
				2,
			},
		},
	}
	if diff := cmp.Diff(wantCalls, loader.calls, cmp.AllowUnexported(loadCall{})); diff != "" {
		t.Errorf("LoadLogs calls mismatch (-want +got):\n%s", diff)
	}
	if msg := newDiagError(1, CodeTargetNotFound, "args.paths", "none").Error(); msg != "[EMBED_TARGET_NOT_FOUND] none" {
		t.Errorf("DiagnosticError.Error() = %q, want \"[EMBED_TARGET_NOT_FOUND] none\"", msg)
	}
}

type validateOutcome struct {
	codes        []string
	severities   []Severity
	skippedCount int
}

// TestEngine_Validate verifies single and paired directive validation, SkippedRanges tracking, parse errors, severity normalization, and the directive cap.
func TestEngine_Validate(t *testing.T) {
	testCases := []struct {
		name        string
		valDiagCode string
		valSeverity Severity
		markdown    string
		want        validateOutcome
	}{
		// Skips the body of a valid paired block without emitting diagnostics.
		{
			name: "valid paired block skips body without findings",
			markdown: `<!-- khi:embed:begin
type: echo
-->

rendered body

<!-- khi:embed:end -->
`,
			want: validateOutcome{
				codes:        []string{},
				severities:   []Severity{},
				skippedCount: 1,
			},
		},
		// Reports directive validation errors on a paired block and still skips its body.
		{
			name:        "paired block with validation error skips body",
			valDiagCode: CodeInvalidArgument,
			markdown: `<!-- khi:embed:begin
type: echo
-->

rendered body

<!-- khi:embed:end -->
`,
			want: validateOutcome{
				codes: []string{
					CodeInvalidArgument,
				},
				severities: []Severity{
					SeverityError,
				},
				skippedCount: 1,
			},
		},
		// Reports a parse error on a paired block and still skips its body.
		{
			name: "paired block with unknown type skips body",
			markdown: `<!-- khi:embed:begin
type: unknown_type
-->

rendered body

<!-- khi:embed:end -->
`,
			want: validateOutcome{
				codes: []string{
					CodeInvalidArgument,
				},
				severities: []Severity{
					SeverityError,
				},
				skippedCount: 1,
			},
		},
		// Reports validation errors on an unpaired directive without skipping a body.
		{
			name:        "unpaired directive reports error",
			valDiagCode: CodeInvalidArgument,
			markdown: `<!-- khi:embed
type: echo
-->
`,
			want: validateOutcome{
				codes: []string{
					CodeInvalidArgument,
				},
				severities: []Severity{
					SeverityError,
				},
			},
		},
		// Preserves explicit warning severity returned by an embedder.
		{
			name:        "preserves warning severity",
			valDiagCode: "CUSTOM_WARN",
			valSeverity: SeverityWarning,
			markdown: `<!-- khi:embed
type: echo
-->
`,
			want: validateOutcome{
				codes: []string{
					"CUSTOM_WARN",
				},
				severities: []Severity{
					SeverityWarning,
				},
			},
		},
		// Reports EMBED_LIMIT_EXCEEDED when Validate receives more than MaxDirectives.
		{
			name: "validate enforces MaxDirectives limit",
			markdown: strings.Repeat(`<!-- khi:embed
type: echo
-->
`, MaxDirectives+1),
			want: validateOutcome{
				codes: []string{
					CodeLimitExceeded,
				},
				severities: []Severity{
					SeverityError,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reg := NewRegistry()
			if err := reg.Register(&stubEmbedder{
				embedType: "echo",
				validateFn: func(_ context.Context, _ *EmbedContext, req EmbedRequest) []DirectiveDiagnostic {
					if tc.valDiagCode != "" {
						return []DirectiveDiagnostic{
							{
								Line:     req.Line,
								Code:     tc.valDiagCode,
								Target:   "args.sceneId",
								Message:  "validation failure",
								Severity: tc.valSeverity,
							},
						}
					}
					return nil
				},
			}); err != nil {
				t.Fatalf("Register() unexpected error: %v", err)
			}
			eng := NewEngine(reg)
			ectx := NewEmbedContext(nil, newTestLogLoader(t, nil), scene.NewStore(time.Hour))
			scan := md.Scan(tc.markdown)

			res, err := eng.Validate(context.Background(), ectx, scan)

			if err != nil {
				t.Fatalf("Validate() unexpected error: %v", err)
			}
			gotCodes := make([]string, len(res.Diagnostics))
			gotSevs := make([]Severity, len(res.Diagnostics))
			for i, d := range res.Diagnostics {
				gotCodes[i] = d.Code
				gotSevs[i] = d.Severity
			}
			got := validateOutcome{
				codes:        gotCodes,
				severities:   gotSevs,
				skippedCount: len(res.SkippedRanges),
			}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(validateOutcome{})); diff != "" {
				t.Errorf("Validate() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestEngine_MalformedEnvelopeAndTargetFormatting verifies malformed directive envelopes are reported and formatDirectiveTarget handles partial or non-mapping args.
func TestEngine_MalformedEnvelopeAndTargetFormatting(t *testing.T) {
	eng := NewEngine(NewRegistry())
	ectx := NewEmbedContext(nil, newTestLogLoader(t, nil), scene.NewStore(time.Hour))

	_, diags, err := eng.Render(context.Background(), ectx, `<!-- khi:embed
args: {}
-->`)
	onlyInsp := formatDirectiveTarget(EmbedRequest{
		Type: "log",
		RawYAML: `type: log
args:
  inspectionId: "insp-1"
`,
	})
	nonMap := formatDirectiveTarget(EmbedRequest{
		Type:    "echo",
		RawYAML: "type: echo\n",
	})

	if err != nil {
		t.Fatalf("Render() unexpected error: %v", err)
	}
	if len(diags) != 1 || diags[0].Code != CodeInvalidArgument {
		t.Errorf("Render() diags = %+v, want single %s", diags, CodeInvalidArgument)
	}
	if onlyInsp != "log" {
		t.Errorf("formatDirectiveTarget(only inspectionId) = %q, want \"log\"", onlyInsp)
	}
	if nonMap != "echo" {
		t.Errorf("formatDirectiveTarget(non-mapping) = %q, want \"echo\"", nonMap)
	}
}

func (s *stubRefEmbedder) CollectRefs(_ EmbedRequest) ([]EmbedRef, error) {
	return s.refs, nil
}

func wrapTestEmbed(directive string, body string) string {
	begin := strings.Replace(directive, "<!-- khi:embed", "<!-- khi:embed:begin", 1)
	return strings.Join([]string{
		begin,
		body,
		"<!-- khi:embed:end -->",
	}, doubleLF)
}
