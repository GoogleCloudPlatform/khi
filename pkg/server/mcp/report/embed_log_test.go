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
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// TestLogEmbedder_RenderOptions verifies recursive managedFields stripping, includeManagedFields, includeHeader escaping, and JSONPath slicing.
func TestLogEmbedder_RenderOptions(t *testing.T) {
	at := time.Date(2026, 10, 1, 10, 12, 4, 0, time.UTC)
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary: `patch pod <!-- bad -->
next`,
				at:       at,
				severity: inspectioncore.SeverityError,
				yamlBody: `insertId: "abc-1"
protoPayload:
  methodName: "patch"
  request:
    metadata:
      managedFields:
        - manager: "kubectl"
      name: "web-1"
spec:
  managedFields:
    - keep: "yes"
`,
			},
		},
	})
	testCases := []struct {
		name      string
		directive string
		want      string
	}{
		// Strips nested metadata.managedFields by default while preserving spec.managedFields and omitting the header.
		{
			name: "default strips nested managedFields",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "1"
-->`,
			want: "```yaml" + "\n" + `insertId: abc-1
protoPayload:
  methodName: patch
  request:
    metadata:
      name: web-1
spec:
  managedFields:
    - keep: "yes"` + "\n" + "```",
		},
		// Keeps metadata.managedFields when includeManagedFields is true and escapes HTML comment openers in the optional header.
		{
			name: "includeManagedFields and escaped header",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "1"
  includeManagedFields: true
  includeHeader: true
  maxBytes: 256
  maxLines: 20
-->`,
			want: "Log 1 | 2026-10-01T10:12:04Z | ERROR | k8s audit | patch pod &lt;!-- bad --> next" + doubleLF + "```yaml" + "\n" + `insertId: abc-1
protoPayload:
  methodName: patch
  request:
    metadata:
      managedFields: 
      - manager: kubectl
      name: web-1
spec:
  managedFields: 
  - keep: "yes"` + "\n" + "```",
		},
		// Slices matching JSONPath selectors, emits omitted-line markers, and ignores an unmatched sibling selector when another matches.
		{
			name: "paths keeps matching selector across partial miss",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "1"
  paths:
    - "protoPayload.methodName"
    - "protoPayload.doesNotExist"
-->`,
			want: "```yaml" + "\n" + `# ... (1 line omitted)
protoPayload:
  methodName: patch
# ... (6 lines omitted)` + "\n" + "```",
		},
		// Truncates output to maxLines-1 content lines plus the trailing truncation notice at the minimum maxLines boundary of 2.
		{
			name: "maxLines minimum boundary truncates with notice",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "1"
  maxLines: 2
-->`,
			want: "```yaml" + "\n" + `insertId: abc-1
# ... (truncated: showing 1 of 9 lines)` + "\n" + "```",
		},
		// Accepts the upper maxLines and maxBytes bounds without altering a 9-line payload.
		{
			name: "upper maxLines and maxBytes accepted",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "1"
  maxLines: 2000
  maxBytes: 131072
-->`,
			want: "```yaml" + "\n" + `insertId: abc-1
protoPayload:
  methodName: patch
  request:
    metadata:
      name: web-1
spec:
  managedFields:
    - keep: "yes"` + "\n" + "```",
		},
		// Keeps all 9 lines untouched when maxLines equals the exact line count.
		{
			name: "maxLines equals line count without truncating",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "1"
  maxLines: 9
-->`,
			want: "```yaml" + "\n" + `insertId: abc-1
protoPayload:
  methodName: patch
  request:
    metadata:
      name: web-1
spec:
  managedFields:
    - keep: "yes"` + "\n" + "```",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			eng := NewEngine(NewDefaultRegistry())
			ectx := NewEmbedContext([]string{
				"insp-1",
			}, loader, scene.NewStore(time.Hour))

			res, diags, err := eng.Render(context.Background(), ectx, tc.directive)

			if err != nil {
				t.Fatalf("Render() unexpected error: %v", err)
			}
			if len(diags) != 0 {
				t.Fatalf("Render() unexpected diagnostics: %+v", diags)
			}
			if diff := cmp.Diff(wrapTestEmbed(tc.directive, tc.want), res.Markdown); diff != "" {
				t.Errorf("Render() mismatch (-want +got):\n%s", diff)
			}
			if len(res.Expanded) != 1 || res.Expanded[0].Target != "insp-1 / logId=1" {
				t.Errorf("Expanded = %+v, want single target \"insp-1 / logId=1\"", res.Expanded)
			}
		})
	}
}

// TestLogEmbedder_ValidateAndNoMatch verifies argument validation, bounds checks, JSONPath syntax checks, missing logs, and EMBED_NO_MATCH.
func TestLogEmbedder_ValidateAndNoMatch(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary:  "ok",
				yamlBody: `insertId: "abc-1"`,
			},
		},
	})
	testCases := []struct {
		name      string
		directive string
		wantCodes []string
	}{
		// Reports INVALID_ARGUMENT when inspectionId and logId are omitted.
		{
			name: "missing required args",
			directive: `<!-- khi:embed
type: log
-->`,
			wantCodes: []string{
				CodeInvalidArgument,
				CodeInvalidArgument,
			},
		},
		// Reports INVALID_ARGUMENT when inspectionId is not in scope.
		{
			name: "out of scope inspection",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-other"
  logId: "1"
-->`,
			wantCodes: []string{
				CodeInvalidArgument,
			},
		},
		// Reports INVALID_ARGUMENT for zero logId, out-of-range maxLines/maxBytes, and malformed JSONPath.
		{
			name: "invalid bounds and JSONPath",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "0"
  maxLines: 1
  maxBytes: 100
  paths:
    - "$.bad["
-->`,
			wantCodes: []string{
				CodeInvalidArgument,
				CodeInvalidArgument,
				CodeInvalidArgument,
				CodeInvalidArgument,
			},
		},
		// Reports EMBED_TARGET_NOT_FOUND when the log ID does not exist.
		{
			name: "missing log",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "99"
-->`,
			wantCodes: []string{
				CodeTargetNotFound,
			},
		},
		// Reports EMBED_TARGET_NOT_FOUND when every JSONPath selector misses.
		{
			name: "all paths miss",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "1"
  paths:
    - "missing.a"
    - "missing.b"
-->`,
			wantCodes: []string{
				CodeTargetNotFound,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			eng := NewEngine(NewDefaultRegistry())
			ectx := NewEmbedContext([]string{
				"insp-1",
			}, loader, scene.NewStore(time.Hour))

			_, diags, err := eng.Render(context.Background(), ectx, tc.directive)

			if err != nil {
				t.Fatalf("Render() unexpected error: %v", err)
			}
			gotCodes := make([]string, len(diags))
			for i, d := range diags {
				gotCodes[i] = d.Code
			}
			if diff := cmp.Diff(tc.wantCodes, gotCodes); diff != "" {
				t.Errorf("codes mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestLogEmbedder_Truncation verifies maxLines, maxBytes, and UTF-8 rune-safe single-line truncation.
func TestLogEmbedder_Truncation(t *testing.T) {
	testCases := []struct {
		name             string
		lines            []string
		totalLines       int
		truncatedByLines bool
		budget           int
		want             string
	}{
		// Keeps all lines untouched when their joined size equals budget.
		{
			name: "fits within budget",
			lines: []string{
				"a: 1",
				"b: 2",
			},
			totalLines: 2,
			budget:     9,
			want: `a: 1
b: 2`,
		},
		// Truncates to the largest 2-line prefix fitting exactly alongside the truncation notice and replaces an earlier maxLines notice.
		{
			name: "truncates lines with exact 2-line budget",
			lines: []string{
				"a: 1",
				"b: 2",
				"c: 3",
				"# ... (truncated: showing 3 of 10 lines)",
			},
			totalLines:       10,
			truncatedByLines: true,
			budget:           50,
			want: `a: 1
b: 2
# ... (truncated: showing 2 of 10 lines)`,
		},
		// Drops the trailing notice when budget only fits the truncated first line and ellipsis.
		{
			name: "tiny budget keeps truncated first line without notice",
			lines: []string{
				"abcdefghij",
			},
			totalLines: 1,
			budget:     6,
			want:       "abc...",
		},
		// Truncates a single multibyte UTF-8 line at a rune boundary when even one line plus notice exceeds budget.
		{
			name: "single long UTF-8 line",
			lines: []string{
				"msg: " + strings.Repeat("あ", 20),
			},
			totalLines: 1,
			budget:     52,
			want: `msg: あ...
# ... (truncated: showing 1 of 1 lines)`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := fitLogLinesToBudget(tc.lines, tc.totalLines, tc.truncatedByLines, tc.budget)

			if !utf8.ValidString(got) {
				t.Fatalf("fitLogLinesToBudget() produced invalid UTF-8: %q", got)
			}
			if len(got) > tc.budget {
				t.Errorf("len(got) = %d, exceeds budget %d: %q", len(got), tc.budget, got)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("fitLogLinesToBudget() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestLogEmbedder_DirectEdgeCases verifies direct Validate decode errors, direct Render missing/empty/budget paths, backtick fence overhead, and exact-fit UTF-8 truncation.
func TestLogEmbedder_DirectEdgeCases(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary:  "with fences",
				yamlBody: "msg: \"```x```\"\n",
			},
		},
	})
	emb := &logEmbedder{}
	ectx := NewEmbedContext([]string{
		"insp-1",
	}, loader, scene.NewStore(time.Hour))
	ctx := context.Background()

	valDiags := emb.Validate(ctx, ectx, EmbedRequest{
		Line: 4,
		RawYAML: `type: log
args:
  inspectionId: "insp-1"
  maxLines: "bad"
`,
	})
	_, missingErr := emb.Render(ctx, ectx, EmbedRequest{
		Line: 5,
		RawYAML: `type: log
args:
  inspectionId: "insp-1"
  logId: "99"
`,
	})
	fencedOut, fencedErr := emb.Render(ctx, ectx, EmbedRequest{
		Line: 6,
		RawYAML: `type: log
args:
  inspectionId: "insp-1"
  logId: "1"
`,
	})
	emptyLines, emptyErr := extractLogLines("", "", nil, 1)
	_, tinyErr := emb.Render(ctx, ectx, EmbedRequest{
		Line:     7,
		MaxBytes: 8,
		RawYAML: `type: log
args:
  inspectionId: "insp-1"
  logId: "1"
`,
	})
	overheadNoHeader := logFenceOverhead("a```b", "")
	overheadWithHeader := logFenceOverhead("plain", "hdr")
	exactTrunc := truncateUTF8WithEllipsis("abcd", 4)

	if len(valDiags) != 1 || valDiags[0].Code != CodeInvalidArgument {
		t.Errorf("Validate() diags = %+v, want single %s", valDiags, CodeInvalidArgument)
	}
	var missingDiag *DiagnosticError
	if !errors.As(missingErr, &missingDiag) || missingDiag.Diagnostic.Code != CodeTargetNotFound {
		t.Errorf("Render(missing) err = %v, want %s", missingErr, CodeTargetNotFound)
	}
	if fencedErr != nil {
		t.Fatalf("Render(MaxBytes=0) unexpected error: %v", fencedErr)
	}
	if !strings.HasPrefix(fencedOut, "````yaml") {
		t.Errorf("Render(backticks) = %q, want 4-backtick yaml fence", fencedOut)
	}
	if emptyErr != nil || len(emptyLines) != 0 {
		t.Errorf("extractLogLines(empty) = (%v, %v), want (nil, nil)", emptyLines, emptyErr)
	}
	var tinyDiag *DiagnosticError
	if !errors.As(tinyErr, &tinyDiag) || tinyDiag.Diagnostic.Code != CodeLimitExceeded {
		t.Errorf("Render(tiny budget) err = %v, want %s", tinyErr, CodeLimitExceeded)
	}
	if overheadNoHeader != 14 {
		t.Errorf("logFenceOverhead(backticks, empty) = %d, want 14", overheadNoHeader)
	}
	if overheadWithHeader != 17 {
		t.Errorf("logFenceOverhead(plain, hdr) = %d, want 17", overheadWithHeader)
	}
	if exactTrunc != "abcd" {
		t.Errorf("truncateUTF8WithEllipsis(\"abcd\", 4) = %q, want \"abcd\"", exactTrunc)
	}
}
