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
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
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
		// Passes when wildcard globs actually match log summary or YAML body tokens, and rejects unmatched/reversed/invalid globs.
		{
			name: "verifies wildcard globs against inspection logs",
			report: strings.Join([]string{
				"1. Grounded globs `frontend-pod-*`, `frontend-*-7f8b9c`, `*-pool-1`, `node-**`, `Az*z`, `abc123*`, `app.kubernetes.io/*`, `2026-10-01T10:15:*`, and `ok*` matched logs.",
				"2. Ungrounded globs `hallucinated-pod-*`, `7f8b9c*frontend`, `Container *OOMKilled`, `frontend-pod-*-ghost`, bare `*`, short `a*`, and invalid `foo*(bar)`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "*",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "7f8b9c*frontend",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "Container *OOMKilled",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "a*",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "foo*(bar)",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "frontend-pod-*-ghost",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "hallucinated-pod-*",
					Message: "Not found in inspection logs.",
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
					Message: "Not found in inspection logs (unmatched components: `fake-svc`, `default`, `svc`, `cluster`, `local`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "metadata.nginx",
					Message: "Not found in inspection logs (unmatched component: `nginx`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "spec.containers[0].hallucinatedField",
					Message: "Not found in inspection logs (unmatched component: `hallucinatedField`).",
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
					Message: "Not found in inspection logs (unmatched components: `http:`, `127.0.0.1:8080`, `api`, `v1`, `mcp-assets`, `abc.png`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "insp-validate",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "scn_abc123",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "timelineId=42",
					Message: "Not found in inspection logs (unmatched components: `timelineId`, `42`).",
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
					Message: "Not found in inspection logs (unmatched component: `ghost-pod-999`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "ghost-ns/ghost-pod",
					Message: "Not found in inspection logs (unmatched components: `ghost-ns`, `ghost-pod`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  "app=ghost-app",
					Message: "Not found in inspection logs (unmatched component: `ghost-app`).",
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

// TestLogExistenceRule_MultiWorkbench verifies union-of-logs grounding for verbatim tokens, globs, and composite spans across multiple workbenches with and without trigram indexes.
func TestLogExistenceRule_MultiWorkbench(t *testing.T) {
	testCases := []struct {
		name           string
		report         string
		wantFindings   []ValidationFinding
		wantUnresolved bool
	}{
		// Grounds disjoint verbatim tokens, summary and body wildcard globs, and composite spans split across both workbenches.
		{
			name: "grounds disjoint tokens globs and cross-workbench composites",
			report: strings.Join([]string{
				"1. Pods `frontend-pod-7f8b9c` (`abc123valid`) and `worker-pod-2` (`second999valid`).",
				"2. Globs `frontend-pod-*`, `worker-pod-*`, and body glob `second999*` match across inspections.",
				"3. Cross-inspection composites `default/worker-pod-2`, `app=staging`, and `status.image` pass.",
			}, "\n"),
			wantFindings:   nil,
			wantUnresolved: false,
		},
		// Grounds a short (<3 rune) verbatim token via streaming fallback while flagging an absent short token.
		{
			name:   "grounds short verbatim token via streaming fallback",
			report: "Short `v2` and absent `zz`.",
			wantFindings: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "zz",
					Message: "Not found in inspection logs.",
				},
			},
			wantUnresolved: true,
		},
		// Grounds an unconstrained wildcard glob (no 3-rune literal run) via streaming fallback.
		{
			name:           "grounds unconstrained wildcard glob via streaming fallback",
			report:         "Worker glob `wo*er`.",
			wantFindings:   nil,
			wantUnresolved: false,
		},
		// Grounds a cross-workbench composite whose remaining component is shorter than 3 runes via streaming fallback.
		{
			name:           "grounds composite with short unconstrained part via streaming fallback",
			report:         "Composite `default/v2`.",
			wantFindings:   nil,
			wantUnresolved: false,
		},
		// Flags only tokens and composite components absent from all workbenches, preserving every line occurrence.
		{
			name: "flags tokens and composite components absent from all workbenches",
			report: strings.Join([]string{
				"1. Missing token `ghost-token-xyz` and partial composite `default/ghost-pod`.",
				"2. Reverse partial composite `ghost-ns/worker-pod-2` and field path `spec.containers[0].ghostField`.",
				"3. Repeated missing token `ghost-token-xyz`.",
			}, "\n"),
			wantFindings: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "default/ghost-pod",
					Message: "Not found in inspection logs (unmatched component: `ghost-pod`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "ghost-token-xyz",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "ghost-ns/worker-pod-2",
					Message: "Not found in inspection logs (unmatched component: `ghost-ns`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "spec.containers[0].ghostField",
					Message: "Not found in inspection logs (unmatched component: `ghostField`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "ghost-token-xyz",
					Message: "Not found in inspection logs.",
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

// TestLogExistenceRule_CandidateLogs verifies that CandidateLogs prunes absent tokens, narrows matching log IDs, and requests full scan for short unconstrained terms.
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
		// Requests a full scan when an unresolved token is shorter than 3 runes and unconstrained by trigrams.
		{
			name:   "short token requests full scan",
			report: "Status `ok`.",
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: true,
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
		// Requests a full scan for a wildcard glob without any 3-rune literal run.
		{
			name:   "unconstrained wildcard glob requests full scan",
			report: "Worker `wo*er`.",
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: true,
			},
		},
		// Narrows a partially grounded composite span to candidate log IDs matching the remaining unresolved part.
		{
			name:           "composite with matching unresolved part returns candidate log ID",
			report:         "Pod `staging/frontend-pod-7f8b9c`.",
			preInspectSrc2: true,
			want: candidateExpectation{
				CandidateIDs:  []uint32{1},
				NeedsFullScan: false,
			},
		},
		// Requests a full scan when the remaining unresolved component of a composite span is shorter than 3 runes.
		{
			name:           "composite with short unresolved part requests full scan",
			report:         "Pod `staging/zz`.",
			preInspectSrc2: true,
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: true,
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

			bm, needsFullScan := validator.CandidateLogs(trigram)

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
}
