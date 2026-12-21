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
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
)

// TestLogEmbedder_Render verifies verbatim YAML rendering including managedFields preservation and dynamic backtick fencing.
func TestLogEmbedder_Render(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary: "patch pod",
				yamlBody: `insertId: abc-1
protoPayload:
  methodName: patch
  request:
    metadata:
      managedFields:
        - manager: kubectl
      name: web-1
`,
			},
			{
				summary:  "with fences",
				yamlBody: "msg: \"```x```\"\n",
			},
		},
	})

	testCases := []struct {
		name      string
		directive string
		want      string
	}{
		// Renders the full log YAML body verbatim without stripping metadata.managedFields.
		{
			name: "verbatim yaml preserves managedFields",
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
      managedFields: 
      - manager: kubectl
      name: web-1` + "\n" + "```",
		},
		// Expands the outer fence to four backticks when the log body contains triple backticks.
		{
			name: "triple backticks in body widen outer fence",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "2"
-->`,
			want: "````yaml" + "\n" + `msg: "` + "```x```" + `"` + "\n" + "````",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			eng := NewEngine(NewDefaultRegistry())
			ectx := NewEmbedContext([]string{"insp-1"}, loader)
			t.Cleanup(func() {
				if closeErr := ectx.Close(); closeErr != nil {
					t.Errorf("Close() unexpected error: %v", closeErr)
				}
			})

			res, diags, err := eng.Render(context.Background(), ectx, tc.directive)

			if err != nil {
				t.Fatalf("Render() unexpected error: %v", err)
			}
			if len(diags) != 0 {
				t.Fatalf("Render() unexpected diagnostics: %+v", diags)
			}
			if diff := cmp.Diff(wrapTestEmbed(tc.directive, tc.want), res.Markdown); diff != "" {
				t.Errorf("Markdown mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestLogEmbedder_Validate verifies argument checks, inspection scope, unknown keys, missing logs, and loader errors.
func TestLogEmbedder_Validate(t *testing.T) {
	type diagKey struct {
		code   string
		target string
	}

	testCases := []struct {
		name      string
		directive string
		loadErr   error
		want      []diagKey
	}{
		// Accepts a valid inspectionId and existing logId with no diagnostics.
		{
			name: "valid directive",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "1"
-->`,
		},
		// Reports missing inspectionId and missing logId together.
		{
			name: "missing required arguments",
			directive: `<!-- khi:embed
type: log
args: {}
-->`,
			want: []diagKey{
				{code: CodeInvalidArgument, target: "args.inspectionId"},
				{code: CodeInvalidArgument, target: "args.logId"},
			},
		},
		// Rejects an inspectionId outside the request's allowed inspectionIds.
		{
			name: "disallowed inspectionId",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-other"
  logId: "1"
-->`,
			want: []diagKey{
				{code: CodeInvalidArgument, target: "args.inspectionId"},
			},
		},
		// Rejects a zero logId as INVALID_ARGUMENT.
		{
			name: "zero logId",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "0"
-->`,
			want: []diagKey{
				{code: CodeInvalidArgument, target: "args.logId"},
			},
		},
		// Rejects unknown fields in args during YAML decoding.
		{
			name: "unknown arg field rejected",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "1"
  unknownField: true
-->`,
			want: []diagKey{
				{code: CodeInvalidArgument, target: "args"},
			},
		},
		// Reports EMBED_TARGET_NOT_FOUND when the logId does not exist in the inspection.
		{
			name: "missing log",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "99"
-->`,
			want: []diagKey{
				{code: CodeTargetNotFound, target: "args.logId"},
			},
		},
		// Reports INVALID_ARGUMENT when loading log query metadata returns an error.
		{
			name: "metadata loader error",
			directive: `<!-- khi:embed
type: log
args:
  inspectionId: "insp-1"
  logId: "1"
-->`,
			loadErr: errors.New("archive unreadable"),
			want: []diagKey{
				{code: CodeInvalidArgument, target: "args.logId"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			loader := newTestLogLoader(t, map[string][]testLogSpec{
				"insp-1": {
					{
						summary:  "existing",
						yamlBody: "insertId: id-1\n",
					},
				},
			})
			if tc.loadErr != nil {
				loader.errByInspection["insp-1"] = tc.loadErr
			}
			eng := NewEngine(NewDefaultRegistry())
			ectx := NewEmbedContext([]string{"insp-1"}, loader)
			t.Cleanup(func() {
				if closeErr := ectx.Close(); closeErr != nil {
					t.Errorf("Close() unexpected error: %v", closeErr)
				}
			})

			val := eng.Validate(context.Background(), ectx, md.Scan(tc.directive))

			var got []diagKey
			for _, d := range val.Diagnostics {
				got = append(got, diagKey{
					code:   d.Code,
					target: d.Target,
				})
			}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(diagKey{})); diff != "" {
				t.Errorf("Validate() diagnostics mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestLogEmbedder_DirectRenderErrors verifies direct Render handling of decode errors, invalid logId, missing logs, and loader failures.
func TestLogEmbedder_DirectRenderErrors(t *testing.T) {
	loaderErr := errors.New("disk read failed")
	testCases := []struct {
		name         string
		rawYAML      string
		loadErr      error
		wantDiagCode string
		wantErr      error
	}{
		// Returns a DiagnosticError with INVALID_ARGUMENT when args YAML cannot be decoded.
		{
			name: "decode error",
			rawYAML: `type: log
args:
  unknownKey: 1
`,
			wantDiagCode: CodeInvalidArgument,
		},
		// Returns a DiagnosticError with INVALID_ARGUMENT when logId is not a positive uint32.
		{
			name: "invalid logId",
			rawYAML: `type: log
args:
  inspectionId: "insp-1"
  logId: "not-a-number"
`,
			wantDiagCode: CodeInvalidArgument,
		},
		// Returns a DiagnosticError with EMBED_TARGET_NOT_FOUND when the log does not exist.
		{
			name: "missing log",
			rawYAML: `type: log
args:
  inspectionId: "insp-1"
  logId: "99"
`,
			wantDiagCode: CodeTargetNotFound,
		},
		// Propagates infrastructure errors from EmbedContext.Log without wrapping as a DiagnosticError.
		{
			name: "loader error propagated",
			rawYAML: `type: log
args:
  inspectionId: "insp-1"
  logId: "1"
`,
			loadErr: loaderErr,
			wantErr: loaderErr,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			loader := newTestLogLoader(t, map[string][]testLogSpec{
				"insp-1": {
					{
						summary:  "existing",
						yamlBody: "insertId: id-1\n",
					},
				},
			})
			if tc.loadErr != nil {
				loader.errByInspection["insp-1"] = tc.loadErr
			}
			ectx := NewEmbedContext([]string{"insp-1"}, loader)
			t.Cleanup(func() {
				if closeErr := ectx.Close(); closeErr != nil {
					t.Errorf("Close() unexpected error: %v", closeErr)
				}
			})
			emb := &logEmbedder{}

			_, err := emb.Render(context.Background(), ectx, EmbedRequest{
				Line:    5,
				RawYAML: tc.rawYAML,
			})

			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Errorf("Render() err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			var diagErr *DiagnosticError
			if !errors.As(err, &diagErr) || diagErr.Diagnostic.Code != tc.wantDiagCode {
				t.Errorf("Render() err = %v, want *DiagnosticError(%s)", err, tc.wantDiagCode)
			}
		})
	}
}

func wrapTestEmbed(directive string, body string) string {
	begin := strings.Replace(directive, "<!-- khi:embed", "<!-- khi:embed:begin", 1)
	return fmt.Sprintf("%s\n\n%s\n\n<!-- khi:embed:end -->", begin, body)
}
