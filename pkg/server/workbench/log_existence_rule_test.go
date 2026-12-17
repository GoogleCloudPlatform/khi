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

package workbench

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

func setupValidateReportTestWorkbench(t *testing.T) *Workbench {
	t.Helper()
	wb := NewWorkbench("wb-validate", "insp-validate")
	pool := khifilev6model.NewTestInternPool(id.NewGenerator())

	log1YAML := `insertId: abc123valid
resource:
  labels:
    namespace_name: default
    pod_name: frontend-pod-7f8b9c
metadata:
  id: 9
  labels:
    app: nginx
    az_key: Az09z
    app.kubernetes.io/name: store-web
spec:
  containers:
    - name: web
      resources:
        limits:
          memory: 512Mi
status:
  exitCode: 137
  Az09z: ok
  zA90: ok
timestamp: "2026-10-01T10:15:00Z"
`
	log2YAML := `insertId: xyz987valid
kind: Pod
message: Container crashed with OOMKilled
`

	logs := []cel.LogData{
		{
			ID:              1,
			Timestamp:       1000,
			SummaryStringID: pool.InternString("Pod frontend-pod-7f8b9c started on node-pool-1").ID(),
			BodyStructID:    internTestYAML(t, pool, log1YAML),
		},
		{
			ID:              2,
			Timestamp:       2000,
			SummaryStringID: pool.InternString("Container OOMKilled in namespace kube-system").ID(),
			BodyStructID:    internTestYAML(t, pool, log2YAML),
		},
	}

	ingestTestPool(wb, pool)
	trigramIdx := cel.NewTrigramIndex()
	err := trigramIdx.BuildFromLogPool(wb.internPool, []cel.LogTrigramItem{
		{ID: 1, SummaryStringID: logs[0].SummaryStringID, BodyStructID: logs[0].BodyStructID},
		{ID: 2, SummaryStringID: logs[1].SummaryStringID, BodyStructID: logs[1].BodyStructID},
	}, nil)
	if err != nil {
		t.Fatalf("BuildFromLogPool() failed: %v", err)
	}

	wb.searchIndex = &SearchIndex{
		Logs:         logs,
		InternPool:   wb.internPool,
		TrigramIndex: trigramIdx,
	}
	return wb
}

func TestLogExistenceRule(t *testing.T) {
	testCases := []struct {
		name   string
		report string
		want   []ValidationFinding
	}{
		{
			name: "passes when all inline code spans match log summaries, YAML bodies, or composite notations",
			report: strings.Join([]string{
				"Pod `frontend-pod-7f8b9c` on `node-pool-1` exited with `137` (`OOMKilled`) at `2026-10-01T10:15:00Z`.",
				"Evidence log insertId is `abc123valid` for `default/frontend-pod-7f8b9c` (`Pod/frontend-pod-7f8b9c`, label `app=nginx`).",
				"```yaml",
				"insertId: `hallucinated-inside-fenced-block-is-ignored`",
				"```",
			}, "\n"),
			want: nil,
		},
		// Passes when trigram-constrained wildcard globs match log text, skips <3-rune standalone spans, and flags unconstrained/unmatched/invalid globs.
		{
			name: "verifies wildcard globs against inspection logs",
			report: strings.Join([]string{
				"1. Grounded globs `frontend-pod-*`, `frontend-*-7f8b9c`, `*-pool-1`, `node-**`, `abc123*`, `app.kubernetes.io/*`, `2026-10-01T10:15:*`, and skipped short `*`, `a*` matched logs.",
				"2. Ungrounded or unconstrained globs `hallucinated-pod-*`, `7f8b9c*frontend`, `Container *OOMKilled`, `frontend-pod-*-ghost`, `Az*z`, `ok*`, `***`, `a**`, and invalid `foo*(bar)`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "***",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "7f8b9c*frontend",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "Az*z",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "Container *OOMKilled",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "a**",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "foo*(bar)",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "frontend-pod-*-ghost",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "hallucinated-pod-*",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "ok*",
					Message: notFoundFindingMessage,
				},
			},
		},
		// Verifies dotted YAML field paths by checking each key against actual serialized YAML keys in inspection logs.
		{
			name: "verifies dotted YAML field paths against inspection log keys",
			report: strings.Join([]string{
				"1. Grounded paths `status.exitCode`, `metadata.id`, `$.metadata.labels.app`, `resource.labels.pod_name`, `spec.containers[9].resources.limits.memory`, `spec.containers[*].resources.limits.memory`, `status.Az09z`, and `status.zA90`.",
				"2. Unmatched field `spec.containers[0].hallucinatedField`, value-as-key `metadata.nginx`, fake IP `10.23.45.67`, and fake host `fake-svc.default.svc.cluster.local`.",
				"3. Malformed paths `spec..containers`, `spec.foo$bar`, `spec.containers[abc].name`, `spec.containers[0]x.name`, `spec.containers[].name`, `spec.[0].name`, `[0].exitCode`, `$.status`, `a.exitCode`, `a/b`, and spaced `Pod / frontend-pod-7f8b9c`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "10.23.45.67",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "fake-svc.default.svc.cluster.local",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "metadata.nginx",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "spec.containers[0].hallucinatedField",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "$.status",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "Pod / frontend-pod-7f8b9c",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "[0].exitCode",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "a.exitCode",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "a/b",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "spec..containers",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "spec.[0].name",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "spec.containers[0]x.name",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "spec.containers[].name",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "spec.containers[abc].name",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "spec.foo$bar",
					Message: "Not found in inspection logs.",
				},
			},
		},
		// Does not blindly exempt KHI internal IDs, URLs, pointer expressions, time ranges, or Kubernetes kinds absent from logs.
		{
			name: "does not blindly exempt synthetic IDs, URLs, pointers, time ranges, or absent kinds",
			report: strings.Join([]string{
				"1. Internal IDs `insp-validate`, `scn_abc123`, `timelineId=42`, URL `http://127.0.0.1:8080/api/v1/mcp-assets/abc.png`.",
				"2. Absent kind `VerticalPodAutoscaler` and time range `07:15:00Z–07:20:00Z`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "http://127.0.0.1:8080/api/v1/mcp-assets/abc.png",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "insp-validate",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "scn_abc123",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "timelineId=42",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "07:15:00Z–07:20:00Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "VerticalPodAutoscaler",
					Message: "Not found in inspection logs.",
				},
			},
		},
		{
			name: "flags hallucinated insertId, pod name, and unmatched composite components",
			report: strings.Join([]string{
				"1. Valid pod `frontend-pod-7f8b9c` and hallucinated insertId `hallucinated-insert-id`.",
				"2. Partially hallucinated namespace/pod `default/ghost-pod-999`.",
				"3. Completely hallucinated composite `ghost-ns/ghost-pod`.",
				"4. Partially hallucinated label `app=ghost-app`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "hallucinated-insert-id",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "default/ghost-pod-999",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "ghost-ns/ghost-pod",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  "app=ghost-app",
					Message: notFoundFindingMessage,
				},
			},
		},
		// Verifies regex-rewritten notations containing short segments within the same log text, while flagging cross-field summary/body splits, case mismatches, missing segments, and unconstrained pairs.
		{
			name: "verifies rewritten patterns with short segments",
			report: strings.Join([]string{
				"1. Grounded notations `default/ok`, `ok/default`, `frontend-pod-7f8b9c/id`, `default/frontend-pod-7f8b9c/ok`, `Az09z=ok`, `app.kubernetes.io/name=store-web`, and `metadata.id`.",
				"2. Missing or split `default/zz`, `ghost-ns/ok`, `Default/ok`, `node-pool-1/ok`, `v1/v2`, and `id=9`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "Default/ok",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "default/zz",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "ghost-ns/ok",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "id=9",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "node-pool-1/ok",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "v1/v2",
					Message: notFoundFindingMessage,
				},
			},
		},
		// Skips standalone spans shorter than 3 runes (including multi-byte UTF-8) while strictly validating 3+ rune spans.
		{
			name:   "skips standalone spans shorter than 3 runes while validating 3+ rune spans",
			report: "Short `0`, `2`, `v1`, `OK`, `日本` are skipped; present `Pod`, `137` pass; missing `qzx`, `pod-1`, `日本語` fail.",
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "pod-1",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "qzx",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "日本語",
					Message: "Not found in inspection logs.",
				},
			},
		},
	}

	for _, withTrigram := range []bool{true, false} {
		mode := "with trigram index"
		if !withTrigram {
			mode = "without trigram index"
		}
		t.Run(mode, func(t *testing.T) {
			wb := setupValidateReportTestWorkbench(t)
			if !withTrigram {
				wb.searchIndex.TrigramIndex = nil
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					src, err := wb.LogSource()
					if err != nil {
						t.Fatalf("LogSource() unexpected error = %v", err)
					}
					validator := NewReportValidator(tc.report)
					if err := validator.InspectLogSource(context.Background(), src); err != nil {
						t.Fatalf("InspectLogSource() unexpected error = %v", err)
					}
					res := validator.Finalize([]string{wb.InspectionID()})
					if diff := cmp.Diff(tc.want, res.Findings); diff != "" {
						t.Errorf("ValidateReport() Findings mismatch (-want +got):\n%s", diff)
					}
				})
			}
		})
	}
}

func setupSecondaryValidateReportTestWorkbench(t *testing.T) *Workbench {
	t.Helper()
	wb := NewWorkbench("wb-validate-2", "insp-validate-2")
	pool := khifilev6model.NewTestInternPool(id.NewGenerator())

	log1YAML := `insertId: second999valid
resource:
  labels:
    namespace_name: staging
    pod_name: worker-pod-2
metadata:
  labels:
    env: staging
spec:
  containers:
    - name: worker
      image: gcr.io/example/worker:v2
`

	logs := []cel.LogData{
		{
			ID:              1,
			Timestamp:       3000,
			SummaryStringID: pool.InternString("Pod worker-pod-2 started on node-pool-2").ID(),
			BodyStructID:    internTestYAML(t, pool, log1YAML),
		},
	}

	ingestTestPool(wb, pool)
	trigramIdx := cel.NewTrigramIndex()
	err := trigramIdx.BuildFromLogPool(wb.internPool, []cel.LogTrigramItem{
		{
			ID:              1,
			SummaryStringID: logs[0].SummaryStringID,
			BodyStructID:    logs[0].BodyStructID,
		},
	}, nil)
	if err != nil {
		t.Fatalf("BuildFromLogPool() failed: %v", err)
	}

	wb.searchIndex = &SearchIndex{
		Logs:         logs,
		InternPool:   wb.internPool,
		TrigramIndex: trigramIdx,
	}
	return wb
}

// TestLogExistenceRule_MultiWorkbench verifies union-of-logs grounding for verbatim tokens and same-text rewritten spans across multiple workbenches with and without trigram indexes.
func TestLogExistenceRule_MultiWorkbench(t *testing.T) {
	testCases := []struct {
		name           string
		report         string
		wantFindings   []ValidationFinding
		wantUnresolved bool
	}{
		// Grounds disjoint verbatim tokens, wildcard globs, and same-log rewritten spans across inspections.
		{
			name: "grounds disjoint tokens globs and same-log rewritten spans",
			report: strings.Join([]string{
				"1. Pods `frontend-pod-7f8b9c` (`abc123valid`) and `worker-pod-2` (`second999valid`).",
				"2. Globs `frontend-pod-*`, `worker-pod-*`, and body glob `second999*` match across inspections.",
				"3. Same-log rewritten spans `default/frontend-pod-7f8b9c`, `staging/worker-pod-2`, `env=staging`, and `spec.containers[0].image` pass.",
			}, "\n"),
			wantFindings:   nil,
			wantUnresolved: false,
		},
		// Flags rewritten notations whose operands only exist in separate logs or separate inspections.
		{
			name:   "flags rewritten spans split across different inspections",
			report: "Split spans `default/worker-pod-2`, `app=staging`, and `status.image` fail.",
			wantFindings: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "app=staging",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "default/worker-pod-2",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "status.image",
					Message: notFoundFindingMessage,
				},
			},
			wantUnresolved: true,
		},
		// Skips standalone spans shorter than 3 runes without full scans while strictly flagging absent 3+ rune spans.
		{
			name:   "skips short standalone spans while flagging absent 3+ rune spans",
			report: "Short `0`, `2`, `v2`, `OK`, `zz` skipped; present `Pod` passes; absent `qzx` fails.",
			wantFindings: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "qzx",
					Message: notFoundFindingMessage,
				},
			},
			wantUnresolved: true,
		},
		// Rejects an unconstrained wildcard glob (no 3-rune literal run) as a verbatim-only span without triggering a full scan.
		{
			name:   "flags unconstrained wildcard glob when absent verbatim",
			report: "Worker glob `wo*er`.",
			wantFindings: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "wo*er",
					Message: notFoundFindingMessage,
				},
			},
			wantUnresolved: true,
		},
		// Grounds a slash-pair span whose 2-rune segment appears in the same YAML body as its 3+ rune segment in the second workbench.
		{
			name:           "grounds slash-pair with short segment in second workbench",
			report:         "Composite `staging/v2`.",
			wantFindings:   nil,
			wantUnresolved: false,
		},
		// Flags only tokens and rewritten spans absent from all workbenches, preserving every line occurrence.
		{
			name: "flags tokens and rewritten spans absent from all workbenches",
			report: strings.Join([]string{
				"1. Missing token `ghost-token-xyz` and partial pair `default/ghost-pod`.",
				"2. Reverse partial pair `ghost-ns/worker-pod-2` and field path `spec.containers[0].ghostField`.",
				"3. Repeated missing token `ghost-token-xyz`.",
			}, "\n"),
			wantFindings: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "default/ghost-pod",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "ghost-token-xyz",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "ghost-ns/worker-pod-2",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "spec.containers[0].ghostField",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "ghost-token-xyz",
					Message: notFoundFindingMessage,
				},
			},
			wantUnresolved: true,
		},
	}

	for _, withTrigram := range []bool{true, false} {
		mode := "with trigram index"
		if !withTrigram {
			mode = "without trigram index"
		}
		t.Run(mode, func(t *testing.T) {
			wb1 := setupValidateReportTestWorkbench(t)
			wb2 := setupSecondaryValidateReportTestWorkbench(t)
			if !withTrigram {
				wb1.searchIndex.TrigramIndex = nil
				wb2.searchIndex.TrigramIndex = nil
			}
			src1, err := wb1.LogSource()
			if err != nil {
				t.Fatalf("wb1.LogSource() unexpected error = %v", err)
			}
			src2, err := wb2.LogSource()
			if err != nil {
				t.Fatalf("wb2.LogSource() unexpected error = %v", err)
			}

			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					validator := NewReportValidator(tc.report)

					if err := validator.InspectLogSource(context.Background(), src1); err != nil {
						t.Fatalf("InspectLogSource(src1) unexpected error = %v", err)
					}
					if err := validator.InspectLogSource(context.Background(), src2); err != nil {
						t.Fatalf("InspectLogSource(src2) unexpected error = %v", err)
					}
					gotUnresolved := validator.HasUnresolved()
					res := validator.Finalize([]string{wb1.InspectionID(), wb2.InspectionID()})

					if gotUnresolved != tc.wantUnresolved {
						t.Errorf("HasUnresolved() = %v, want %v", gotUnresolved, tc.wantUnresolved)
					}
					if diff := cmp.Diff(tc.wantFindings, res.Findings); diff != "" {
						t.Errorf("Findings mismatch (-want +got):\n%s", diff)
					}
				})
			}
		})
	}
}

// TestLogExistenceRule_CandidateLogs verifies that CandidateLogs prunes absent tokens, narrows matching log IDs, and avoids full scans for short or unconstrained patterns.
func TestLogExistenceRule_CandidateLogs(t *testing.T) {
	wb := setupValidateReportTestWorkbench(t)
	trigram := wb.searchIndex.TrigramIndex
	wb2 := setupSecondaryValidateReportTestWorkbench(t)
	src2, err := wb2.LogSource()
	if err != nil {
		t.Fatalf("wb2.LogSource() unexpected error = %v", err)
	}

	type candidateExpectation struct {
		CandidateIDs  []uint32
		NeedsFullScan bool
	}

	testCases := []struct {
		name           string
		report         string
		preInspectSrc2 bool
		maxPerPattern  int
		excludeIDs     []uint32
		want           candidateExpectation
	}{
		// Prunes an ungrounded long token to zero candidate log IDs without requesting a full scan.
		{
			name:   "absent token returns empty candidates",
			report: "Missing `hallucinated-pod-xyz`.",
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: false,
			},
		},
		// Narrows a matching token to the specific candidate log IDs containing its trigrams.
		{
			name:   "matching token returns candidate log ID",
			report: "Found `frontend-pod-7f8b9c`.",
			want: candidateExpectation{
				CandidateIDs:  []uint32{1},
				NeedsFullScan: false,
			},
		},
		// Skips standalone spans shorter than 3 runes without requesting a full scan.
		{
			name:   "short standalone spans skip validation without full scan",
			report: "Status `0`, `2`, `v1`, `OK`, `ok`.",
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: false,
			},
		},
		// Skips already-grounded composite parts (even when the grounded part also exists in wb1) so only remaining missing parts are queried.
		{
			name:           "composite with already grounded part prunes missing part",
			report:         "Pod `metadata/hallucinated-pod-xyz`.",
			preInspectSrc2: true,
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: false,
			},
		},
		// Returns nil candidates without full scan when all spans were already grounded by a prior inspection.
		{
			name:           "fully grounded session returns nil candidates",
			report:         "Found `worker-pod-2`.",
			preInspectSrc2: true,
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: false,
			},
		},
		// Skips already-grounded spans (even when the grounded token also exists in wb1) when collecting candidates for remaining unresolved spans.
		{
			name:           "already grounded span does not add candidates for second inspection",
			report:         "Grounded `metadata` and absent `hallucinated-pod-xyz`.",
			preInspectSrc2: true,
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: false,
			},
		},
		// Narrows a wildcard glob with a 3+ rune literal run to matching candidate log IDs.
		{
			name:   "wildcard glob returns matching candidate log ID",
			report: "Pod `frontend-pod-*`.",
			want: candidateExpectation{
				CandidateIDs:  []uint32{1},
				NeedsFullScan: false,
			},
		},
		// Treats a wildcard glob without any 3-rune literal run as a verbatim span without requesting a full scan.
		{
			name:   "unconstrained wildcard glob does not request full scan",
			report: "Worker `wo*er`.",
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: false,
			},
		},
		// Prunes a slash-pair whose first operand is absent from the trigram index without returning candidates for the second operand alone.
		{
			name:           "slash-pair with absent operand prunes candidates",
			report:         "Pod `staging/frontend-pod-7f8b9c`.",
			preInspectSrc2: true,
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: false,
			},
		},
		// Narrows a slash-pair whose operands both match in wb1 to the intersecting candidate log ID.
		{
			name:   "slash-pair with both operands present returns candidate log ID",
			report: "Pod `default/frontend-pod-7f8b9c`.",
			want: candidateExpectation{
				CandidateIDs:  []uint32{1},
				NeedsFullScan: false,
			},
		},
		// Constrains a composite with a short unresolved part by its anchor rather than requesting a full scan when the anchor is absent.
		{
			name:           "composite with short unresolved part prunes when anchor is absent",
			report:         "Pod `staging/zz`.",
			preInspectSrc2: true,
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: false,
			},
		},
		// Uses the >=3-rune anchor's trigram candidates for an anchored composite with a 2-rune part without requesting a full scan.
		{
			name:   "anchored composite with short part uses anchor candidate logs",
			report: "Pod `default/v1`.",
			want: candidateExpectation{
				CandidateIDs:  []uint32{1},
				NeedsFullScan: false,
			},
		},
		// Treats a composite with no >=3-rune anchor part as a verbatim span without requesting a full scan.
		{
			name:   "composite without 3-rune anchor does not request full scan",
			report: "Version `v1/v2` and pair `id=42`.",
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: false,
			},
		},
		// Caps returned candidate IDs per pattern when maxPerPattern is positive and excludes already-checked log IDs.
		{
			name:          "samples up to maxPerPattern while skipping excluded log IDs",
			report:        "Kind `Pod`.",
			maxPerPattern: 1,
			excludeIDs:    []uint32{1},
			want: candidateExpectation{
				CandidateIDs:  []uint32{2},
				NeedsFullScan: false,
			},
		},
		// Returns all residual candidate IDs not present in exclude when maxPerPattern is zero.
		{
			name:          "residual query excludes previously sampled log IDs",
			report:        "Kind `Pod`.",
			maxPerPattern: 0,
			excludeIDs:    []uint32{1},
			want: candidateExpectation{
				CandidateIDs:  []uint32{2},
				NeedsFullScan: false,
			},
		},
		// Deduplicates identical derived regex patterns produced by distinct spans such as different array indices.
		{
			name:   "deduplicates identical derived patterns across spans",
			report: "Paths `spec.containers[0].name` and `spec.containers[1].name`.",
			want: candidateExpectation{
				CandidateIDs:  []uint32{1},
				NeedsFullScan: false,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			validator := NewReportValidator(tc.report)
			if tc.preInspectSrc2 {
				if err := validator.InspectLogSource(context.Background(), src2); err != nil {
					t.Fatalf("pre-inspect failed: %v", err)
				}
			}

			var exclude *roaring.Bitmap
			if len(tc.excludeIDs) > 0 {
				exclude = roaring.BitmapOf(tc.excludeIDs...)
			}
			bm, needsFullScan := validator.CandidateLogs(trigram, tc.maxPerPattern, exclude)

			var gotIDs []uint32
			if bm != nil && !bm.IsEmpty() {
				gotIDs = bm.ToArray()
			}
			got := candidateExpectation{
				CandidateIDs:  gotIDs,
				NeedsFullScan: needsFullScan,
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("CandidateLogs() mismatch (-want +got):\n%s", diff)
			}
		})
	}

	// Returns a nil bitmap directly from the session when no candidate log IDs match.
	t.Run("session returns nil bitmap when empty", func(t *testing.T) {
		session := NewLogExistenceRule().NewSession("Missing `hallucinated-pod-xyz`.")
		bm, needsFullScan := session.CandidateLogs(trigram, 0, nil)
		if bm != nil {
			t.Errorf("CandidateLogs() bitmap = %v, want nil", bm)
		}
		if needsFullScan {
			t.Errorf("CandidateLogs() needsFullScan = true, want false")
		}
	})
}

// TestLogExistenceRule_NoStreamingFallback verifies that inspectWithTrigram never falls back to scanning unindexed logs for unconstrained globs, short pairs, or absent tokens.
func TestLogExistenceRule_NoStreamingFallback(t *testing.T) {
	wb := NewWorkbench("wb-localized", "insp-localized")
	pool := khifilev6model.NewTestInternPool(id.NewGenerator())

	// Index only log 1 in TrigramIndex so log 2 tokens are mathematically absent according to the trigram index.
	logs := []cel.LogData{
		{
			ID:              1,
			SummaryStringID: pool.InternString("worker-pod-1 started").ID(),
			BodyStructID:    internTestYAML(t, pool, "pod: worker-pod-1\n"),
		},
		{
			ID:              2,
			SummaryStringID: pool.InternString("unindexed-summary-token").ID(),
			BodyStructID: internTestYAML(t, pool, `detail: unindexed-body-token
ab: cd
`),
		},
	}
	ingestTestPool(wb, pool)
	trigramIdx := cel.NewTrigramIndex()
	err := trigramIdx.BuildFromLogPool(wb.internPool, []cel.LogTrigramItem{
		{ID: 1, SummaryStringID: logs[0].SummaryStringID, BodyStructID: logs[0].BodyStructID},
	}, nil)
	if err != nil {
		t.Fatalf("BuildFromLogPool() failed: %v", err)
	}
	src := &LogSource{
		InspectionID: "insp-localized",
		Logs:         logs,
		InternPool:   wb.internPool,
		TrigramIndex: trigramIdx,
	}

	report := "Glob `wo*er`, pair `ab=cd`, slash `v1/v2`, and absent `unindexed-summary-token`, `unindexed-body-token`."
	validator := NewReportValidator(report)
	if err := validator.InspectLogSource(context.Background(), src); err != nil {
		t.Fatalf("InspectLogSource() unexpected error = %v", err)
	}
	want := []ValidationFinding{
		{RuleID: RuleIDLogExistence, Line: 1, Target: "ab=cd", Message: notFoundFindingMessage},
		{RuleID: RuleIDLogExistence, Line: 1, Target: "unindexed-body-token", Message: notFoundFindingMessage},
		{RuleID: RuleIDLogExistence, Line: 1, Target: "unindexed-summary-token", Message: notFoundFindingMessage},
		{RuleID: RuleIDLogExistence, Line: 1, Target: "v1/v2", Message: notFoundFindingMessage},
		{RuleID: RuleIDLogExistence, Line: 1, Target: "wo*er", Message: notFoundFindingMessage},
	}
	if diff := cmp.Diff(want, validator.Finalize([]string{src.InspectionID}).Findings); diff != "" {
		t.Errorf("Findings mismatch (-want +got):\n%s", diff)
	}
}

// TestLogExistenceRule_ParallelStreamingBodies verifies race-free parallel body serialization, rewritten-pattern matching, and early exit without a trigram index.
func TestLogExistenceRule_ParallelStreamingBodies(t *testing.T) {
	wb := NewWorkbench("wb-parallel", "insp-parallel")
	pool := khifilev6model.NewTestInternPool(id.NewGenerator())

	const totalLogs = 128
	logs := make([]cel.LogData, totalLogs)
	for i := range totalLogs {
		summary := fmt.Sprintf("Event number %d", i+1)
		bodyYAML := fmt.Sprintf(`seq: %d
pod: worker-%03d
`, i+1, i+1)
		switch i {
		case 10:
			summary = "Anchor summary-anchor-only triggered"
			bodyYAML = `seq: 11
apiVersion: v7
`
		case 42:
			bodyYAML = `seq: 43
namespace: parallel-ns
apiVersion: v9
`
		case 99:
			bodyYAML = `seq: 100
marker: tail-token-99
globTarget: alpha99omega
`
		}
		logs[i] = cel.LogData{
			ID:              uint32(i + 1),
			SummaryStringID: pool.InternString(summary).ID(),
			BodyStructID:    internTestYAML(t, pool, bodyYAML),
		}
	}
	ingestTestPool(wb, pool)
	src := &LogSource{
		InspectionID: "insp-parallel",
		Logs:         logs,
		InternPool:   wb.internPool,
	}

	testCases := []struct {
		name   string
		report string
		want   []ValidationFinding
	}{
		// Grounds verbatim tokens, globs, key-value pairs, and forward/reversed slash pairs across parallel workers with early exit.
		{
			name:   "grounds multi-worker body matches and exits early",
			report: "Tokens `worker-005`, `tail-token-99`, glob `alpha*omega`, slash pairs `parallel-ns/v9`, `v9/parallel-ns`, and key-value `seq=100`.",
			want:   nil,
		},
		// Scans all parallel chunks without data races and flags missing tokens, missing short segments, fabricated pairs, and summary/body splits.
		{
			name:   "flags missing tokens and unmatched rewritten spans across all workers",
			report: "Found `worker-010`, missing `ghost-parallel-token`, missing short `parallel-ns/zz`, fabricated `ghost-anchor/v9`, and split `summary-anchor-only/v7`.",
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "ghost-anchor/v9",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "ghost-parallel-token",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "parallel-ns/zz",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "summary-anchor-only/v7",
					Message: notFoundFindingMessage,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			validator := NewReportValidator(tc.report)
			if err := validator.InspectLogSource(context.Background(), src); err != nil {
				t.Fatalf("InspectLogSource() unexpected error = %v", err)
			}
			res := validator.Finalize([]string{src.InspectionID})
			if diff := cmp.Diff(tc.want, res.Findings); diff != "" {
				t.Errorf("Findings mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestLogExistenceRule_AnchoredShortEdgeCases verifies same-text slash-pair grounding, summary-only logs, body-only logs, duplicate/invalid struct IDs, and canceled context propagation.
func TestLogExistenceRule_AnchoredShortEdgeCases(t *testing.T) {
	wb := NewWorkbench("wb-edge", "insp-edge")
	pool := khifilev6model.NewTestInternPool(id.NewGenerator())

	sharedBodyID := internTestYAML(t, pool, `kind: Event
marker: body-anchor
`)
	zeroSlotOnlyBodyID := internTestYAML(t, pool, `secret: zero-id-only-token
`)
	logs := []cel.LogData{
		{
			// Log 1: zero-ID gap slot placed before valid logs so trigram ID 1 hits lookupLog nil/zero before log 2, and its body must never be scanned.
			ID:           0,
			BodyStructID: zeroSlotOnlyBodyID,
		},
		{
			// Log 2: lowercase trigram false positive for CaseAnchor, plus standalone summary-only anchor+short and unanchored short token "zz".
			ID:              2,
			SummaryStringID: pool.InternString("caseanchor ok sum-anchor only-first zz").ID(),
			BodyStructID:    sharedBodyID,
		},
		{
			// Log 3: body-only (SummaryStringID == 0) true CaseAnchor + short "ok", plus second log with body-anchor + short "v8".
			ID:              3,
			SummaryStringID: 0,
			BodyStructID: internTestYAML(t, pool, `name: CaseAnchor
status: ok
marker: body-anchor
ver: v8
`),
		},
		{
			// Log 4: summary-only (BodyStructID == 0) with already-grounded sum-anchor + short "v5", plus CaseAnchor + short "v6".
			ID:              4,
			SummaryStringID: pool.InternString("sum-anchor v5 CaseAnchor v6").ID(),
			BodyStructID:    0,
		},
		{
			// Log 5: shares sharedBodyID with log 2 to exercise duplicate BodyStructID deduplication.
			ID:              5,
			SummaryStringID: 0,
			BodyStructID:    sharedBodyID,
		},
		{
			// Log 6: invalid BodyStructID (not in pool) to exercise SerializeFlatStruct error skip.
			ID:              6,
			SummaryStringID: 0,
			BodyStructID:    999999,
		},
	}
	ingestTestPool(wb, pool)

	trigramIdx := cel.NewTrigramIndex()
	err := trigramIdx.BuildFromLogPool(wb.internPool, []cel.LogTrigramItem{
		// Include ID 1 (which points to the zero-ID slot) before IDs 2..4 so matchAnchoredShortPartsInLog skips it and continues to valid logs.
		{ID: 1, SummaryStringID: logs[1].SummaryStringID, BodyStructID: logs[2].BodyStructID},
		{ID: 2, SummaryStringID: logs[1].SummaryStringID, BodyStructID: logs[1].BodyStructID},
		{ID: 3, SummaryStringID: logs[2].SummaryStringID, BodyStructID: logs[2].BodyStructID},
		{ID: 4, SummaryStringID: logs[3].SummaryStringID, BodyStructID: logs[3].BodyStructID},
	}, nil)
	if err != nil {
		t.Fatalf("BuildFromLogPool() failed: %v", err)
	}

	testCases := []struct {
		name   string
		report string
		want   []ValidationFinding
	}{
		// Grounds same-text slash pairs across zero-ID slot 1, false-positive log 2, body-only log 3, and summary-only log 4, while rejecting a 3-part path split across logs.
		{
			name:   "grounds same-log slash pairs across summary and body logs",
			report: "Checks `CaseAnchor/ok`, `CaseAnchor/v6`, `sum-anchor/v5`, `body-anchor/v8`, and split `CaseAnchor/ok/v6`.",
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "CaseAnchor/ok/v6",
					Message: notFoundFindingMessage,
				},
			},
		},
		// Rejects an unanchored short segment present in summaries without its paired term and ignores body structs attached to zero-ID gap slots.
		{
			name:   "rejects unpaired short segment in summary and skips zero-ID body slot",
			report: "Missing `ghost-sum-anchor/zz` and `zero-id-only-token`.",
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "ghost-sum-anchor/zz",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "zero-id-only-token",
					Message: notFoundFindingMessage,
				},
			},
		},
		// Flags a missing slash pair even when a stale trigram ID points to a zero-ID slot.
		{
			name:   "flags missing token with stale trigram ID on slash pair",
			report: "Missing `caseanchor/qq`.",
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "caseanchor/qq",
					Message: notFoundFindingMessage,
				},
			},
		},
	}

	for _, withTrigram := range []bool{true, false} {
		mode := "with trigram"
		if !withTrigram {
			mode = "without trigram"
		}
		t.Run(mode, func(t *testing.T) {
			src := &LogSource{
				InspectionID: "insp-edge",
				Logs:         logs,
				InternPool:   wb.internPool,
			}
			if withTrigram {
				src.TrigramIndex = trigramIdx
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					validator := NewReportValidator(tc.report)
					if err := validator.InspectLogSource(context.Background(), src); err != nil {
						t.Fatalf("InspectLogSource() unexpected error = %v", err)
					}
					res := validator.Finalize([]string{src.InspectionID})
					if diff := cmp.Diff(tc.want, res.Findings); diff != "" {
						t.Errorf("Findings mismatch (-want +got):\n%s", diff)
					}
				})
			}
		})
	}

	// Returns cleanly without body workers when streaming logs have no BodyStructID entries.
	t.Run("streaming summary-only log source returns missing finding", func(t *testing.T) {
		summaryOnlySrc := &LogSource{
			InspectionID: "insp-summary-only",
			Logs: []cel.LogData{
				{ID: 1, SummaryStringID: logs[3].SummaryStringID, BodyStructID: 0},
			},
			InternPool: wb.internPool,
		}
		validator := NewReportValidator("Missing `absent-summary-token`.")
		if err := validator.InspectLogSource(context.Background(), summaryOnlySrc); err != nil {
			t.Fatalf("InspectLogSource() unexpected error = %v", err)
		}
		want := []ValidationFinding{
			{
				RuleID:  RuleIDLogExistence,
				Line:    1,
				Target:  "absent-summary-token",
				Message: "Not found in inspection logs.",
			},
		}
		if diff := cmp.Diff(want, validator.Finalize([]string{"insp-summary-only"}).Findings); diff != "" {
			t.Errorf("Findings mismatch (-want +got):\n%s", diff)
		}
	})

	// Propagates context.Canceled from streaming inspection directly through the rule session.
	t.Run("streaming inspection propagates canceled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		src := &LogSource{
			InspectionID: "insp-cancel",
			Logs:         logs,
			InternPool:   wb.internPool,
		}
		session := NewLogExistenceRule().NewSession("Token `body-anchor`.")
		err := session.Inspect(ctx, src)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Inspect() error = %v, want context.Canceled", err)
		}
	})
}

// TestNewLogExistenceRuleForSpans verifies NewLogExistenceRuleForSpans checks only the caller-supplied inline code spans.
func TestNewLogExistenceRuleForSpans(t *testing.T) {
	wb := setupValidateReportTestWorkbench(t)
	src, err := wb.LogSource()
	if err != nil {
		t.Fatalf("LogSource() unexpected error: %v", err)
	}
	rule := NewLogExistenceRuleForSpans([]md.InlineCodeSpan{
		{
			Text: "frontend-pod-7f8b9c",
			Line: 1,
		},
	})
	validator := NewReportValidator("Text referencing `hallucinated-ignored-pod`.", rule)

	inspectErr := validator.InspectLogSource(context.Background(), src)
	res := validator.Finalize([]string{wb.InspectionID()})

	if inspectErr != nil {
		t.Fatalf("InspectLogSource() unexpected error: %v", inspectErr)
	}
	if len(res.Findings) != 0 {
		t.Errorf("Findings = %+v, want empty", res.Findings)
	}
}
