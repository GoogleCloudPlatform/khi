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

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
)

// TestLogQueryEmbedder_Render verifies GCP LQL exact/padded queries, escaping, comments, and non-GCP jq queries.
func TestLogQueryEmbedder_Render(t *testing.T) {
	at := time.Date(2026, 1, 15, 10, 12, 4, 123456000, time.UTC)
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary: `patch "pod"
line2`,
				at: at,
				yamlBody: `insertId: "abc-123"
timestamp: "2026-01-15T10:12:04.123456Z"
logName: "projects/p/logs/cloudaudit.googleapis.com%2Factivity"
`,
			},
			{
				summary:  "",
				at:       at,
				yamlBody: `insertId: "fallback-ts"`,
			},
			{
				summary: "patch pod api-7d9f",
				at:      at,
				yamlBody: `auditID: "9f8e7d6c"
stageTimestamp: "2026-01-15T10:12:04.123456Z"
`,
			},
			{
				summary:  "no stage ts",
				at:       at,
				yamlBody: `auditID: "only-audit"`,
			},
			{
				summary: "differs from raw timestamp",
				at:      at,
				yamlBody: `insertId: "raw-ts-diff"
timestamp: "2026-01-15T10:12:09Z"
`,
			},
		},
	})
	testCases := []struct {
		name      string
		directive string
		want      string
	}{
		// Renders an exact GCP LQL query preserving raw timestamp.
		{
			name: "GCP exact timestamp",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "1"
-->`,
			want: "```log\ninsertId=\"abc-123\"\ntimestamp=\"2026-01-15T10:12:04.123456Z\"\n```",
		},
		// Renders a padded GCP LQL query keeping insertId, adding logName, and escaping the summary comment.
		{
			name: "GCP padded with logName and comment",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "1"
  paddingSeconds: 60
  includeLogName: true
  includeComment: true
-->`,
			want: "```log\n-- Log query for \"patch \\\"pod\\\" line2\"\ninsertId=\"abc-123\"\nlogName=\"projects/p/logs/cloudaudit.googleapis.com%2Factivity\"\ntimestamp >= \"2026-01-15T10:11:04.123456Z\"\ntimestamp <= \"2026-01-15T10:13:04.123456Z\"\n```",
		},
		// Falls back to the indexed UTC timestamp and omits comment when summary is empty.
		{
			name: "GCP fallback timestamp and empty summary",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "2"
  includeComment: true
-->`,
			want: "```log\ninsertId=\"fallback-ts\"\ntimestamp=\"2026-01-15T10:12:04.123456Z\"\n```",
		},
		// Renders a jq query with auditID, stageTimestamp, and summary comment for non-GCP audit logs.
		{
			name: "non-GCP jq with stageTimestamp",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "3"
  includeComment: true
-->`,
			want: "```jq\n# Log query for \"patch pod api-7d9f\"\nselect(.auditID == \"9f8e7d6c\" and .stageTimestamp == \"2026-01-15T10:12:04.123456Z\")\n```",
		},
		// Omits stageTimestamp from the jq selector when absent.
		{
			name: "non-GCP jq without stageTimestamp",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "4"
-->`,
			want: "```jq\nselect(.auditID == \"only-audit\")\n```",
		},
		// Uses RawTimestamp rather than indexed Time when computing padded GCP windows at the maximum paddingSeconds bound of 3600.
		{
			name: "GCP padded prefers raw timestamp",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "5"
  paddingSeconds: 3600
-->`,
			want: strings.Join([]string{
				"```log",
				`insertId="raw-ts-diff"`,
				`timestamp >= "2026-01-15T09:12:09Z"`,
				`timestamp <= "2026-01-15T11:12:09Z"`,
				"```",
			}, "\n"),
		},
		// Omits the summary comment on a jq query when includeComment is false.
		{
			name: "non-GCP jq with includeComment false",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "3"
  includeComment: false
-->`,
			want: strings.Join([]string{
				"```jq",
				`select(.auditID == "9f8e7d6c" and .stageTimestamp == "2026-01-15T10:12:04.123456Z")`,
				"```",
			}, "\n"),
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
		})
	}
}

// TestLogQueryEmbedder_Validate verifies padding bounds, LOG_QUERY_UNSUPPORTED, and GCP-only option enforcement on non-GCP logs.
func TestLogQueryEmbedder_Validate(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary:  "no id",
				yamlBody: `message: "plain"`,
			},
			{
				summary:  "audit only",
				yamlBody: `auditID: "a-1"`,
			},
		},
	})
	testCases := []struct {
		name      string
		directive string
		wantCodes []string
	}{
		// Reports INVALID_ARGUMENT when a log has neither insertId nor auditID.
		{
			name: "unsupported log without insertId or auditID",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "1"
-->`,
			wantCodes: []string{
				CodeInvalidArgument,
			},
		},
		// Rejects paddingSeconds and includeLogName on non-GCP auditID-only logs.
		{
			name: "GCP-only flags rejected on auditID log",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "2"
  paddingSeconds: 10
  includeLogName: true
-->`,
			wantCodes: []string{
				CodeInvalidArgument,
				CodeInvalidArgument,
			},
		},
		// Rejects paddingSeconds above 3600.
		{
			name: "paddingSeconds above maximum",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "2"
  paddingSeconds: 3601
-->`,
			wantCodes: []string{
				CodeInvalidArgument,
			},
		},
		// Rejects negative paddingSeconds.
		{
			name: "negative paddingSeconds",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "2"
  paddingSeconds: -1
-->`,
			wantCodes: []string{
				CodeInvalidArgument,
			},
		},
		// Reports INVALID_ARGUMENT when paddingSeconds is not an integer.
		{
			name: "non-integer paddingSeconds",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "2"
  paddingSeconds: "ten"
-->`,
			wantCodes: []string{
				CodeInvalidArgument,
			},
		},
		// Reports EMBED_TARGET_NOT_FOUND for an absent log ID.
		{
			name: "missing log",
			directive: `<!-- khi:embed
type: log_query
args:
  inspectionId: "insp-1"
  logId: "77"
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
				if d.Line != 1 {
					t.Errorf("diags[%d].Line = %d, want 1", i, d.Line)
				}
			}
			if diff := cmp.Diff(tc.wantCodes, gotCodes); diff != "" {
				t.Errorf("codes mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestLogQueryEmbedder_DirectRenderErrors verifies direct Render returns EMBED_TARGET_NOT_FOUND and INVALID_ARGUMENT.
func TestLogQueryEmbedder_DirectRenderErrors(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary:  "plain",
				yamlBody: `message: "no ids"`,
			},
		},
	})
	emb := &logQueryEmbedder{}
	ectx := NewEmbedContext([]string{
		"insp-1",
	}, loader, scene.NewStore(time.Hour))
	ctx := context.Background()

	_, missingErr := emb.Render(ctx, ectx, EmbedRequest{
		Line: 3,
		RawYAML: `type: log_query
args:
  inspectionId: "insp-1"
  logId: "99"
`,
	})
	_, unsupportedErr := emb.Render(ctx, ectx, EmbedRequest{
		Line: 4,
		RawYAML: `type: log_query
args:
  inspectionId: "insp-1"
  logId: "1"
`,
	})

	var missingDiag *DiagnosticError
	if !errors.As(missingErr, &missingDiag) || missingDiag.Diagnostic.Code != CodeTargetNotFound {
		t.Errorf("Render(missing) err = %v, want %s", missingErr, CodeTargetNotFound)
	}
	var unsupportedDiag *DiagnosticError
	if !errors.As(unsupportedErr, &unsupportedDiag) || unsupportedDiag.Diagnostic.Code != CodeInvalidArgument {
		t.Errorf("Render(unsupported) err = %v, want %s", unsupportedErr, CodeInvalidArgument)
	}
}
