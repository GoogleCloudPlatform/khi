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
	"time"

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
					validator := NewReportValidator(tc.report, ValidationContext{})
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
					validator := NewReportValidator(tc.report, ValidationContext{})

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
			validator := NewReportValidator(tc.report, ValidationContext{})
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

func setupStructuredValidationTestWorkbench(t *testing.T) *Workbench {
	t.Helper()
	wb := NewWorkbench("wb-structured", "insp-structured")
	pool := khifilev6model.NewTestInternPool(id.NewGenerator())

	log1YAML := `insertId: struct111
metadata:
  generation: 2
  labels:
    app: nginx
spec:
  containers:
    - name: web
      resources:
        limits:
          memory: "512Mi"
status:
  phase: Running
  state: ok
  exitCode: 137
  bytes_sent: "0"
  code: "40"
  latency_min: "0.000"
  latency_max: "0.004"
timestamp: "2026-10-01T10:15:00Z"
`
	log2YAML := `insertId: struct222
metadata:
  name: frontend-pod-7f8b9c
  generation: "4"
status:
  retries: 3
timestamp: "2026-10-01T10:20:00Z"
`

	logs := []cel.LogData{
		{
			ID:              1,
			Timestamp:       1000,
			SummaryStringID: pool.InternString("Pod frontend-pod-7f8b9c latency 0.000 to 0.004 retries=3").ID(),
			BodyStructID:    internTestYAML(t, pool, log1YAML),
		},
		{
			ID:              2,
			Timestamp:       2000,
			SummaryStringID: pool.InternString("Updated pod generation=5 note: 'x' tag: 'xy'").ID(),
			BodyStructID:    internTestYAML(t, pool, log2YAML),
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
		{
			ID:              2,
			SummaryStringID: logs[1].SummaryStringID,
			BodyStructID:    logs[1].BodyStructID,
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

// TestLogExistenceRule_ValidationContextAndVocabulary verifies Layer 1 allowlisting of checked inspection IDs, metadata terms, KHI vocabulary, URLs, and CEL doc tokens while preserving strict hallucination detection.
func TestLogExistenceRule_ValidationContextAndVocabulary(t *testing.T) {
	vctx := ValidationContext{
		InspectionIDs: []string{" inspection-1 ", "", "inspection-2"},
		MetadataTerms: []string{" prod-gke-cluster ", "Google Kubernetes Engine", "prod-gke.khi", "k8s audit", ""},
	}

	testCases := []struct {
		name   string
		report string
		vctx   ValidationContext
		want   []ValidationFinding
	}{
		// Grounds checked inspection IDs, HeaderMetadata terms, and KHI MCP/UI/CEL vocabulary identifiers without requiring log matches.
		{
			name: "grounds checked inspection metadata and KHI vocabulary",
			vctx: vctx,
			report: strings.Join([]string{
				"Inspections `inspection-1`, `inspection-2`, name `prod-gke-cluster`, type `Google Kubernetes Engine`, file `prod-gke.khi`, logType `k8s audit`.",
				"Params `inspectionId`, `inspectionIds`, `timelineId`, `timelineIds`, `logId`, `revisionIndex`, `sceneId`, `parentSceneId`, `timelineQuery`, `timelineExclusionQuery`, `logQuery`, `startTime`, `endTime`, `maxNodes`, `excludeTimelinesWithoutLogs`, `includeManagedFields`, `logType`, `timelineType`, `severity`, `pageToken`, `byteOffset`, `filter`, `annotations`, `paletteId`, `report`, `reportUploadId`.",
				"Tools `search_timelines`, `validate_report` and CEL names `revision_body`, `minSeverity`, `hasSeverity`.",
			}, "\n"),
			want: nil,
		},
		// Grounds KHI Web UI /session/ paths and valid khi:// resource URIs including checked inspection IDs and template placeholders.
		{
			name: "grounds KHI session URLs and resource URIs",
			vctx: vctx,
			report: strings.Join([]string{
				"UI `/session/0`, `/session/0?inspectionId=inspection-1&timelineId=3`, `/session/{id}?inspectionId=...`.",
				"Resources `khi://inspections`, `khi://inspection-types`, `khi://remote-storage`, `khi://inspections/{id}`, `khi://inspections/<id>`, `khi://inspections/{x}`, `khi://inspections/inspection-1`.",
			}, "\n"),
			want: nil,
		},
		// Grounds KHI CEL helper documentation tokens across path[], match(), body(), revision_body(), minSeverity(), and hasSeverity().
		{
			name: "grounds KHI CEL helper documentation tokens",
			vctx: vctx,
			report: strings.Join([]string{
				"Path tokens `path[...]`, `path[<key>]`, `path[\"<key>\"]`, `path[\"<k>\"]`, `path[\"pod\"]`, `path['namespace']`.",
				"Function doc tokens `match()`, `match(...)`, `match(\"<field>\", \"<regex>\")`, `M(...)`, `body()`, `body(...)`, `body(\"...\")`, `B(...)`, `revision_body()`, `revision_body(...)`, `RB(...)`.",
				"Severity tokens `minSeverity()`, `minSeverity(...)`, `minSeverity(WARNING)`, `hasSeverity()`, `hasSeverity(...)`, `hasSeverity(ERROR)`, `hasSeverity([UNKNOWN, INFO, WARNING, ERROR, FATAL])`.",
			}, "\n"),
			want: nil,
		},
		// Flags unknown inspection IDs, invalid khi:// or /session/ URLs, non-KHI tools, and CEL calls containing concrete ungrounded arguments.
		{
			name: "flags unknown inspection IDs and fabricated non-KHI tokens",
			vctx: vctx,
			report: strings.Join([]string{
				"1. Unknown IDs `inspection-999`, `khi://inspections/inspection-999`, `khi://inspections/`, `khi://inspections/a/b`, `khi://inspections/{a/b}`, `khi://unknown/x`, `khi://inspections extra`.",
				"2. Bad session URLs `/session/`, `/session/0 extra` and external tool `kubectl`.",
				"3. Fabricated CEL calls `body(\"hallucinated-pod-xyz\")`, `match(\"pod\", \"fake-pod\")`, `body(\"...\", \"...\", \"...\")`, `body(`, `minSeverity(BOGUS)`, `minSeverity([ERROR])`, `hasSeverity(BOGUS)`, `hasSeverity([ERROR, BOGUS])`, `unknownFn(...)`, `(foo)`.",
				"4. Malformed path expressions `path[]`, `path[123]`, `path[\"bad key\"]`, `path[\"<>\"]`, `path[\"<a b>\"]`, `path[\"<a><b>\"]`, `path[\"<key}\"]`, `path[\"{key>\"]`, `path[\"pod]`, `path[pod\"]`, `path['pod]`, `path[pod']`, `path[\"pod\"`, `path[pod]`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "inspection-999",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "khi://inspections extra",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "khi://inspections/",
					Message: "Not found in inspection logs (unmatched components: `khi:`, `inspections`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "khi://inspections/a/b",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "khi://inspections/inspection-999",
					Message: "Not found in inspection logs (unmatched components: `khi:`, `inspections`, `inspection-999`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "khi://inspections/{a/b}",
					Message: "Not found in inspection logs (unmatched components: `khi:`, `inspections`, `{a`, `b}`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "khi://unknown/x",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "/session/",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "/session/0 extra",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "kubectl",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "(foo)",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "body(",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  `body("...", "...", "...")`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  `body("hallucinated-pod-xyz")`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "hasSeverity(BOGUS)",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "hasSeverity([ERROR, BOGUS])",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  `match("pod", "fake-pod")`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "minSeverity(BOGUS)",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "minSeverity([ERROR])",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "unknownFn(...)",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  `path["<>"]`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  `path["<a b>"]`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  `path["<a><b>"]`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  `path["<key}"]`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  `path["bad key"]`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  `path["pod"`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  `path["pod]`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  `path["{key>"]`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  "path['pod]",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  "path[123]",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  "path[]",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  `path[pod"]`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  "path[pod']",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    4,
					Target:  "path[pod]",
					Message: "Not found in inspection logs.",
				},
			},
		},
	}

	wb := setupStructuredValidationTestWorkbench(t)
	src, err := wb.LogSource()
	if err != nil {
		t.Fatalf("LogSource() unexpected error = %v", err)
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			validator := NewReportValidator(tc.report, tc.vctx)
			if err := validator.InspectLogSource(context.Background(), src); err != nil {
				t.Fatalf("InspectLogSource() unexpected error = %v", err)
			}
			res := validator.Finalize(tc.vctx.InspectionIDs)
			if diff := cmp.Diff(tc.want, res.Findings); diff != "" {
				t.Errorf("Findings mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestLogExistenceRule_TimestampsAndRanges verifies RFC3339 timestamps, UTC time-of-day spans, midnight-crossing windows, time ranges, and value ranges.
func TestLogExistenceRule_TimestampsAndRanges(t *testing.T) {
	mainWindow := TimeRange{
		Start: time.Date(2026, 10, 1, 1, 30, 0, 0, time.UTC),
		End:   time.Date(2026, 10, 1, 3, 15, 0, 0, time.UTC),
	}
	midnightWindow := TimeRange{
		Start: time.Date(2026, 10, 1, 23, 30, 0, 0, time.UTC),
		End:   time.Date(2026, 10, 2, 0, 30, 0, 0, time.UTC),
	}

	testCases := []struct {
		name   string
		vctx   ValidationContext
		report string
		want   []ValidationFinding
	}{
		// Grounds exact start/end boundaries, timezone-offset RFC3339, fractional UTC time-of-day, and valid time ranges inside the window.
		{
			name: "grounds valid timestamps and time ranges inside inspection window",
			vctx: ValidationContext{
				TimeRanges: []TimeRange{mainWindow},
			},
			report: strings.Join([]string{
				"Boundaries `2026-10-01T01:30:00Z`, `2026-10-01T03:15:00Z`, offset `2026-10-01T11:00:00+09:00`, nano `2026-10-01T02:15:30.244Z`.",
				"UTC clocks `01:30Z`, `01:59Z`, `03:15Z`, `01:41:56.244Z`, `01:41:56.123456789Z`, `01:36 UTC`, `01:41:56 UTC`, `01:41:56.5 UTC`.",
				"Time ranges `01:36Z–03:12Z`, `01:36Z—03:12Z`, `01:36Z〜03:12Z`, `01:36Z – 03:12Z`, `01:36 UTC – 03:12 UTC`, `2026-10-01T01:30:00Z–2026-10-01T03:15:00Z`, `2026-10-01T02:00:00Z–02:30Z`.",
			}, "\n"),
			want: nil,
		},
		// Verifies fractional nanosecond precision and half-zero TimeRange guards at sub-second window boundaries.
		{
			name: "verifies sub-second fractional precision and half-zero time ranges",
			vctx: ValidationContext{
				TimeRanges: []TimeRange{
					{Start: mainWindow.Start},
					{End: mainWindow.End},
					{
						Start: time.Date(2026, 10, 1, 1, 30, 0, 250_000_000, time.UTC),
						End:   time.Date(2026, 10, 1, 1, 30, 0, 750_000_000, time.UTC),
					},
				},
			},
			report: strings.Join([]string{
				"1. In-window sub-second `01:30:00.250Z`, `01:30:00.25Z`, `01:30:00.5Z`, `01:30:00.750Z`.",
				"2. Outside sub-second `01:30:00Z`, `01:30:00.249Z`, `01:30:00.751Z`, `02:00:00Z`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "01:30:00.249Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "01:30:00.751Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "01:30:00Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "02:00:00Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
			},
		},
		// Grounds UTC time-of-day spans and time ranges that cross UTC midnight inside a midnight-crossing inspection window and flags outside values.
		{
			name: "handles UTC midnight-crossing window accurately",
			vctx: ValidationContext{
				TimeRanges: []TimeRange{midnightWindow},
			},
			report: strings.Join([]string{
				"1. In-window `23:30Z`, `23:45:12.500Z`, `23:59Z`, `00:00Z`, `00:15Z`, `00:30Z`, `23:50Z–00:10Z`.",
				"2. Out-of-window `23:29:59Z`, `00:30:01Z`, `12:00Z`, `23:50Z–01:00Z`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "00:30:01Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "12:00Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "23:29:59Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "23:50Z–01:00Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
			},
		},
		// Flags fabricated timestamps and time ranges outside all checked windows, while still grounding an out-of-window timestamp that literally exists in logs.
		{
			name: "flags out-of-window timestamps and reversed ranges while keeping log-backed timestamps grounded",
			vctx: ValidationContext{
				TimeRanges: []TimeRange{
					{},
					{
						Start: time.Date(2026, 10, 1, 5, 0, 0, 0, time.UTC),
						End:   time.Date(2026, 10, 1, 4, 0, 0, 0, time.UTC),
					},
					mainWindow,
				},
			},
			report: strings.Join([]string{
				"1. Present in logs despite outside window: `2026-10-01T10:15:00Z`.",
				"2. Outside RFC3339 `2026-10-01T01:29:59Z`, `2026-10-01T03:15:00.000000001Z`, outside clock `01:29Z`, `03:16Z`, `04:00 UTC`.",
				"3. Bad ranges `01:00Z–03:12Z`, `01:36Z–04:00Z`, reversed `2026-10-01T03:12:00Z–2026-10-01T01:36:00Z`, log-endpoint range `2026-10-01T10:15:00Z–2026-10-01T10:20:00Z`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "01:29Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "03:16Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "04:00 UTC",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "2026-10-01T01:29:59Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "2026-10-01T03:15:00.000000001Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "01:00Z–03:12Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "01:36Z–04:00Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "2026-10-01T03:12:00Z–2026-10-01T01:36:00Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "2026-10-01T10:15:00Z–2026-10-01T10:20:00Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
			},
		},
		// Flags a reversed full RFC3339 time range even when both endpoints fall inside the inspection window and exist separately in logs.
		{
			name: "flags reversed RFC3339 range even when both endpoints exist in logs",
			vctx: ValidationContext{
				TimeRanges: []TimeRange{
					{
						Start: time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC),
						End:   time.Date(2026, 10, 1, 10, 30, 0, 0, time.UTC),
					},
				},
			},
			report: "Reversed `2026-10-01T10:20:00Z–2026-10-01T10:15:00Z`.",
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "2026-10-01T10:20:00Z–2026-10-01T10:15:00Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
			},
		},
		// Falls back cleanly to log-text matching when vctx.TimeRanges is empty so ungrounded timestamps are not blindly accepted.
		{
			name: "falls back to log verification when TimeRanges is empty",
			vctx: ValidationContext{},
			report: strings.Join([]string{
				"1. Present in logs `2026-10-01T10:15:00Z`.",
				"2. Absent timestamp `2026-10-01T10:25:00Z`, clock `10:15Z`, and time range `10:00Z–10:30Z`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "10:00Z–10:30Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "10:15Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "2026-10-01T10:25:00Z",
					Message: "Not found in inspection logs.",
				},
			},
		},
		// Rejects malformed clock strings and range separators so they do not match timestamp or range logic.
		{
			name: "rejects malformed timestamps and invalid range separators",
			vctx: ValidationContext{
				TimeRanges: []TimeRange{mainWindow},
			},
			report: strings.Join([]string{
				"1. Invalid clocks `24:00Z`, `02:60Z`, `02:15:60Z`, `02:15:00.Z`, `02:15:00.1234567890Z`, `02:15:00.12aZ`, `02:15xZ`, `02:15:00xZ`, `02:15`, `ab:15Z`, `02:abZ`, `02:15:abZ`, `/5:10Z`, `0/:10Z`, `0a:10Z`, `12345Z`, `2:15Z`, `02:15:0Z`.",
				"2. Invalid ranges `01:36Z–02:00Z–03:12Z`, `–0.000–0.004`, `–03:12Z`, `01:36Z–`, `01:36Z  –  03:12Z`, `01:36Z–invalid`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "/5:10Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "0/:10Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "02:15",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "02:15:00.1234567890Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "02:15:00.12aZ",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "02:15:00.Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "02:15:00xZ",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "02:15:0Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "02:15:60Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "02:15:abZ",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "02:15xZ",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "02:60Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "02:abZ",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "0a:10Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "12345Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "24:00Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "2:15Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "ab:15Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "01:36Z  –  03:12Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "01:36Z–",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "01:36Z–02:00Z–03:12Z",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "01:36Z–invalid",
					Message: "Not found in inspection logs (unmatched components: `01:36Z`, `invalid`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "–0.000–0.004",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "–03:12Z",
					Message: "Not found in inspection logs.",
				},
			},
		},
		// Grounds value/numeric ranges when both endpoints exist in logs and flags ranges with any missing endpoint.
		{
			name: "verifies value and numeric ranges against inspection logs",
			vctx: ValidationContext{},
			report: strings.Join([]string{
				"1. Grounded ranges `0.000–0.004`, `0.000—0.004`, `0.000〜0.004`.",
				"2. Missing endpoints `0.000–9.999` and `fake-pod-a–fake-pod-b`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "0.000–9.999",
					Message: "Not found in inspection logs (unmatched component: `9.999`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "fake-pod-a–fake-pod-b",
					Message: "Not found in inspection logs (unmatched components: `fake-pod-a`, `fake-pod-b`).",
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
			wb := setupStructuredValidationTestWorkbench(t)
			if !withTrigram {
				wb.searchIndex.TrigramIndex = nil
			}
			src, err := wb.LogSource()
			if err != nil {
				t.Fatalf("LogSource() unexpected error = %v", err)
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					validator := NewReportValidator(tc.report, tc.vctx)
					if err := validator.InspectLogSource(context.Background(), src); err != nil {
						t.Fatalf("InspectLogSource() unexpected error = %v", err)
					}
					res := validator.Finalize([]string{wb.InspectionID()})
					if diff := cmp.Diff(tc.want, res.Findings); diff != "" {
						t.Errorf("Findings mismatch (-want +got):\n%s", diff)
					}
				})
			}
		})
	}
}

// TestLogExistenceRule_YAMLKeyValue verifies YAML key: value snippets (multi-character composites and 1-character scalars) with and without trigram indexing.
func TestLogExistenceRule_YAMLKeyValue(t *testing.T) {
	testCases := []struct {
		name   string
		report string
		want   []ValidationFinding
	}{
		// Grounds multi-char YAML key: value snippets via exact or composite key+value matching.
		{
			name:   "grounds valid multi-char YAML key value snippets",
			report: "Multi-char YAML: `exitCode: 137`, `phase: Running`, `state: ok`, `state: \"ok\"`, `memory: 512Mi`, `app: \"nginx\"`, `app: 'nginx'`, `timestamp: 2026-10-01T10:15:00Z`.",
			want:   nil,
		},
		// Grounds 1-char YAML key: value scalars via trigram-indexed alternate forms without triggering streaming fallback.
		{
			name:   "grounds valid single-char YAML key value snippets",
			report: "Single-char scalars: `generation: 2`, `generation: \"2\"`, `generation: 4`, `bytes_sent: 0`, `generation: 5`, `note: x`.",
			want:   nil,
		},
		// Flags fabricated YAML keys, fabricated multi-char values (including 2-char composite boundary), fabricated 1-char scalar values, and malformed YAML key: value snippets.
		{
			name: "flags fabricated and malformed YAML key value snippets",
			report: strings.Join([]string{
				"1. Fabricated multi-char: `generation: 999`, `fakeKey: 137`, `fakeKey: fakeVal`, `nginx: 137`, `state: zz`.",
				"2. Fabricated single-char: `generation: 7`, `fakeKey: 2`, `code: 4`, `tag: x`.",
				"3. Malformed YAML: `a: 2`, `123: 456`, `app: \"\"`, `app: \"a b\"`, `app: nginx: extra`, `app: \tnginx`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "fakeKey: 137",
					Message: "Not found in inspection logs (unmatched component: `fakeKey`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "fakeKey: fakeVal",
					Message: "Not found in inspection logs (unmatched components: `fakeKey`, `fakeVal`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "generation: 999",
					Message: "Not found in inspection logs (unmatched component: `999`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "nginx: 137",
					Message: "Not found in inspection logs (unmatched component: `nginx`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "state: zz",
					Message: "Not found in inspection logs (unmatched component: `zz`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "code: 4",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "fakeKey: 2",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "generation: 7",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "tag: x",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "123: 456",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "a: 2",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "app: \tnginx",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  `app: ""`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  `app: "a b"`,
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "app: nginx: extra",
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
			wb := setupStructuredValidationTestWorkbench(t)
			if !withTrigram {
				wb.searchIndex.TrigramIndex = nil
			}
			src, err := wb.LogSource()
			if err != nil {
				t.Fatalf("LogSource() unexpected error = %v", err)
			}
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					validator := NewReportValidator(tc.report, ValidationContext{})
					if err := validator.InspectLogSource(context.Background(), src); err != nil {
						t.Fatalf("InspectLogSource() unexpected error = %v", err)
					}
					res := validator.Finalize([]string{wb.InspectionID()})
					if diff := cmp.Diff(tc.want, res.Findings); diff != "" {
						t.Errorf("Findings mismatch (-want +got):\n%s", diff)
					}
				})
			}
		})
	}
}

// TestLogExistenceRule_CandidateLogs_Structured verifies cold-archive trigram pruning for upfront-grounded metadata/timestamps and YAML key: value snippets.
func TestLogExistenceRule_CandidateLogs_Structured(t *testing.T) {
	wb := setupStructuredValidationTestWorkbench(t)
	trigram := wb.searchIndex.TrigramIndex

	type candidateExpectation struct {
		CandidateIDs  []uint32
		NeedsFullScan bool
	}

	testCases := []struct {
		name   string
		vctx   ValidationContext
		report string
		want   candidateExpectation
	}{
		// Skips cold archive completely when all spans are grounded upfront by ValidationContext metadata, KHI vocabulary, or in-window timestamps.
		{
			name: "upfront grounded spans require no candidate logs",
			vctx: ValidationContext{
				InspectionIDs: []string{"insp-structured"},
				TimeRanges: []TimeRange{
					{
						Start: time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC),
						End:   time.Date(2026, 10, 1, 10, 30, 0, 0, time.UTC),
					},
				},
			},
			report: "Inspection `insp-structured` window `10:05Z–10:25Z` param `timelineQuery`.",
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: false,
			},
		},
		// Narrows a 1-char YAML key: value snippet via trigram-indexed alternate forms without triggering a full scan.
		{
			name:   "matching short YAML scalar narrows candidates via altTerms",
			vctx:   ValidationContext{},
			report: "Observed `bytes_sent: 0`.",
			want: candidateExpectation{
				CandidateIDs:  []uint32{1},
				NeedsFullScan: false,
			},
		},
		// Prunes an absent 1-char YAML key: value snippet to zero candidates without requesting a full scan.
		{
			name:   "absent short YAML scalar returns empty candidates",
			vctx:   ValidationContext{},
			report: "Fabricated `generation: 9`.",
			want: candidateExpectation{
				CandidateIDs:  nil,
				NeedsFullScan: false,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			validator := NewReportValidator(tc.report, tc.vctx)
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
