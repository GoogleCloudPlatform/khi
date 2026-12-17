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
	"strings"
	"testing"

	"github.com/RoaringBitmap/roaring/v2"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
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
		// Ignores a short plain YAML block with neither log keys nor insertId candidates.
		{
			name: "ignores plain YAML config snippet",
			markdown: strings.Join([]string{
				"```yaml",
				"name: web",
				"replicas: 2",
				"```",
			}, "\n"),
			wantCount: 0,
		},
		// Flags a 3-line log block containing an indicator token even when lines are not JSON objects.
		{
			name: "condition 1 log language with indicator token",
			markdown: strings.Join([]string{
				"```log",
				"line one",
				"line two with auditID=abc",
				"line three",
				"```",
			}, "\n"),
			wantCount:   1,
			wantMsgPart: "raw log lines",
			wantTarget:  "log fenced block",
		},
		// Ignores a 3-line log block containing neither JSON lines nor log indicator tokens.
		{
			name: "ignores log block without indicators",
			markdown: strings.Join([]string{
				"```log",
				"{incomplete",
				"plain line two",
				"plain line three",
				"```",
			}, "\n"),
			wantCount: 0,
		},
		// Ignores an unmatched insertId line when timestamp is absent and no inspection log matches.
		{
			name: "ignores unmatched insertId without timestamp",
			markdown: strings.Join([]string{
				"```text",
				`insertId="unmatched-id-1234"`,
				"```",
			}, "\n"),
			wantCount: 0,
		},
		// Ignores a 4-line untagged block with fewer than two structured log keys.
		{
			name: "ignores 4-line block with single structured key",
			markdown: strings.Join([]string{
				"```",
				"protoPayload: only-one",
				"a: 1",
				"b: 2",
				"c: 3",
				"```",
			}, "\n"),
			wantCount: 0,
		},
		// Ignores a 4-line text block that contains two structured log keys because text is not a structured fence language.
		{
			name: "ignores text block with structured keys",
			markdown: strings.Join([]string{
				"```text",
				"protoPayload: a",
				"managedFields: b",
				"c: 3",
				"d: 4",
				"```",
			}, "\n"),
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
			if findings[0].Target != tc.wantTarget {
				t.Errorf("Target = %q, want %q", findings[0].Target, tc.wantTarget)
			}
			if !strings.Contains(findings[0].Message, tc.wantMsgPart) {
				t.Errorf("Message = %q, want substring %q", findings[0].Message, tc.wantMsgPart)
			}
		})
	}
}

// TestRawLogEmbedRule_TrigramAndHelpers verifies rule metadata, trigram candidate lookup and inspection, nil-pool tolerance, candidate capping, and range boundaries.
func TestRawLogEmbedRule_TrigramAndHelpers(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary:  "matched log",
				yamlBody: `insertId: "real-ins-9999"`,
			},
			{
				summary:  "second log",
				yamlBody: `insertId: "other-ins-2222"`,
			},
		},
	})
	src, err := loader.LoadLogs(context.Background(), "insp-1", roaring.BitmapOf(1, 2))
	if err != nil {
		t.Fatalf("LoadLogs() unexpected error: %v", err)
	}
	trigramIdx := cel.NewTrigramIndex()
	items := make([]cel.LogTrigramItem, len(src.Logs))
	for i, entry := range src.Logs {
		items[i] = cel.LogTrigramItem{
			ID:              entry.ID,
			SummaryStringID: entry.SummaryStringID,
			BodyStructID:    entry.BodyStructID,
		}
	}
	if err := trigramIdx.BuildFromLogPool(src.InternPool, items, nil); err != nil {
		t.Fatalf("BuildFromLogPool() unexpected error: %v", err)
	}
	src.TrigramIndex = trigramIdx
	markdown := strings.Join([]string{
		"```text",
		`insertId="real-ins-9999"`,
		"```",
		"",
		"```text",
		`insertId="other-ins-2222"`,
		"```",
	}, "\n")
	scan := md.Scan(markdown)
	rule := NewRawLogEmbedRule(scan.FencedCodeBlocks, nil)
	session := rule.NewSession(markdown)
	manyIDs := make([]string, 0, maxInsertIDCandidatesPerBlock+4)
	manyIDs = append(manyIDs, `insertId="dup-0001"`, `insertId="dup-0001"`)
	for i := range maxInsertIDCandidatesPerBlock + 2 {
		manyIDs = append(manyIDs, fmt.Sprintf(`insertId="cand-%04d"`, i))
	}

	unresolvedBefore := session.HasUnresolved()
	candidatesBefore, scanAllBefore := session.CandidateLogs(trigramIdx, 10, nil)
	nilPoolErr := session.Inspect(context.Background(), &workbench.LogSource{})
	trigramErr := session.Inspect(context.Background(), src)
	unresolvedAfter := session.HasUnresolved()
	candidatesAfter, scanAllAfter := session.CandidateLogs(trigramIdx, 10, nil)
	extracted := extractInsertIDCandidates(strings.Join(manyIDs, "\n"))
	ranges := [][2]int{
		{
			10,
			20,
		},
	}

	if rule.ID() != RuleIDRawLogEmbed {
		t.Errorf("ID() = %q, want %q", rule.ID(), RuleIDRawLogEmbed)
	}
	if rule.Description() == "" {
		t.Errorf("Description() is empty")
	}
	if !unresolvedBefore {
		t.Errorf("HasUnresolved() before Inspect = false, want true")
	}
	if scanAllBefore || candidatesBefore == nil || !candidatesBefore.Contains(1) {
		t.Errorf("CandidateLogs() before Inspect = (%v, %v), want bitmap containing 1", candidatesBefore, scanAllBefore)
	}
	if nilPoolErr != nil {
		t.Fatalf("Inspect(nil pool) unexpected error: %v", nilPoolErr)
	}
	if trigramErr != nil {
		t.Fatalf("Inspect(trigram) unexpected error: %v", trigramErr)
	}
	if unresolvedAfter {
		t.Errorf("HasUnresolved() after Inspect = true, want false")
	}
	if scanAllAfter || candidatesAfter != nil {
		t.Errorf("CandidateLogs() after Inspect = (%v, %v), want (nil, false)", candidatesAfter, scanAllAfter)
	}
	if len(extracted) != maxInsertIDCandidatesPerBlock {
		t.Errorf("len(extractInsertIDCandidates) = %d, want %d", len(extracted), maxInsertIDCandidatesPerBlock)
	}
	if IsInsideAnyRange(10, 21, ranges) || IsInsideAnyRange(9, 20, ranges) || !IsInsideAnyRange(10, 20, ranges) {
		t.Errorf("IsInsideAnyRange() boundary mismatch for %v", ranges)
	}
}
