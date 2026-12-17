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
	"strings"
	"testing"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

// TestRawLogEmbedRule verifies heuristic priorities (4 -> 3 -> 1 -> 2), excluded languages, skipped ranges, and warning severity.
func TestRawLogEmbedRule(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary:  "matched log",
				yamlBody: `insertId: "real-ins-9999"`,
			},
		},
	})
	src, err := loader.LoadLogs(context.Background(), "insp-1", roaring.BitmapOf(1))
	if err != nil {
		t.Fatalf("LoadLogs() unexpected error: %v", err)
	}

	testCases := []struct {
		name        string
		markdown    string
		skipAll     bool
		wantCount   int
		wantMsgPart string
		wantTarget  string
	}{
		// Prefers condition 4 (insertId grounded in inspection logs) over condition 3 (LQL) and emits a single warning.
		{
			name: "condition 4 wins over condition 3 LQL",
			markdown: strings.Join([]string{
				"```log title=query",
				`insertId="real-ins-9999"`,
				`timestamp="2026-01-15T10:00:00Z"`,
				"```",
			}, "\n"),
			wantCount:   1,
			wantMsgPart: `references insertId "real-ins-9999"`,
			wantTarget:  "log fenced block",
		},
		// Flags a hand-written LQL logName query under condition 3 when no insertId matches inspection logs.
		{
			name: "condition 3 LQL logName",
			markdown: strings.Join([]string{
				"```text",
				`logName="projects/p/logs/audit"`,
				"```",
			}, "\n"),
			wantCount:   1,
			wantMsgPart: "Cloud Logging query",
			wantTarget:  "text fenced block",
		},
		// Flags a 3-line jsonl block containing a JSON object line under condition 1.
		{
			name: "condition 1 log language JSON lines",
			markdown: strings.Join([]string{
				"```jsonl",
				`{"msg":"a"}`,
				`{"msg":"b"}`,
				`{"msg":"c"}`,
				"```",
			}, "\n"),
			wantCount:   1,
			wantMsgPart: "raw log lines",
			wantTarget:  "jsonl fenced block",
		},
		// Flags a 4-line untagged block with two structured log keys under condition 2.
		{
			name: "condition 2 structured YAML keys",
			markdown: strings.Join([]string{
				"```",
				"protoPayload:",
				"  methodName: patch",
				"auditID: xyz-1234",
				"severity: INFO",
				"```",
			}, "\n"),
			wantCount:   1,
			wantMsgPart: "structured log payload",
			wantTarget:  "fenced block",
		},
		// Ignores excluded non-log languages such as bash even when they contain log-like text.
		{
			name: "excludes bash fenced block",
			markdown: strings.Join([]string{
				"```bash",
				`insertId="real-ins-9999"`,
				`timestamp="2026-01-15T10:00:00Z"`,
				"```",
			}, "\n"),
			wantCount: 0,
		},
		// Ignores fenced blocks contained inside skippedRanges of verified or errored paired embeds.
		{
			name: "skips block inside skippedRanges",
			markdown: strings.Join([]string{
				"```log",
				`insertId="real-ins-9999"`,
				`timestamp="2026-01-15T10:00:00Z"`,
				"```",
			}, "\n"),
			skipAll:   true,
			wantCount: 0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			scan := md.Scan(tc.markdown)
			var skipped [][2]int
			if tc.skipAll && len(scan.FencedCodeBlocks) > 0 {
				b := scan.FencedCodeBlocks[0]
				skipped = [][2]int{
					{
						b.Start,
						b.End,
					},
				}
			}
			session := NewRawLogEmbedRule(scan.FencedCodeBlocks, skipped).NewSession(tc.markdown)

			inspectErr := session.Inspect(context.Background(), src)
			findings := session.Finalize()

			if inspectErr != nil {
				t.Fatalf("Inspect() unexpected error: %v", inspectErr)
			}
			if len(findings) != tc.wantCount {
				t.Fatalf("len(findings) = %d, want %d: %+v", len(findings), tc.wantCount, findings)
			}
			if tc.wantCount == 0 {
				return
			}
			if findings[0].Severity != workbench.ValidationSeverityWarning {
				t.Errorf("Severity = %q, want warning", findings[0].Severity)
			}
			if diff := cmp.Diff(tc.wantTarget, findings[0].Target); diff != "" {
				t.Errorf("Target mismatch (-want +got):\n%s", diff)
			}
			if !strings.Contains(findings[0].Message, tc.wantMsgPart) {
				t.Errorf("Message = %q, want substring %q", findings[0].Message, tc.wantMsgPart)
			}
		})
	}
}
