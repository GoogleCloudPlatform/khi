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

	log1YAML := "insertId: abc123valid\nresource:\n  labels:\n    namespace_name: default\n    pod_name: frontend-pod-7f8b9c\nmetadata:\n  labels:\n    app: nginx\nstatus:\n  exitCode: 137\ntimestamp: \"2026-10-01T10:15:00Z\"\n"
	log2YAML := "insertId: xyz987valid\nkind: Pod\nmessage: Container crashed with OOMKilled\n"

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
		// Passes when inline code spans contain KHI synthetic scene/inspection IDs, URLs, or pointer expressions.
		{
			name: "exempts KHI synthetic identifiers, URLs, and pointer expressions",
			report: strings.Join([]string{
				"Scene `scn_aAzZ09_-` in `inspection-imported-1` (active `insp-validate`).",
				"Resource `khi://inspections/inspection-imported-1` and URLs `http://127.0.0.1:8080/api/v1/mcp-assets/abc.png` / `https://console.cloud.google.com/logs`.",
				"Pointers: `timelineId=42`, `logId=1089`, `revisionIndex=0`, `timelineId=42 / logId=1089 / revisionIndex=3`, `timelineId=42, logId=1089`.",
			}, "\n"),
			want: nil,
		},
		// Rejects hallucinated insertIds, typo'd UUIDs, malformed synthetic tokens, and non-numeric pointer values.
		{
			name: "still rejects typoed insertIds and malformed synthetic or pointer tokens",
			report: strings.Join([]string{
				"1. Typo insertId `abc123val1d` and fake UUID `550e8400-e29b-41d4-a716-446655440000`.",
				"2. Fake insertId pointer `insertId=abc123typo`, unknown pointer `unknownKey=42`, and non-numeric `timelineId=ghost-pod`.",
				"3. Malformed scene `scn_`, bare scheme `http://`, trailing separator `timelineId=42/`, and URL with spaces `http://127.0.0.1:8080/foo bar`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "550e8400-e29b-41d4-a716-446655440000",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "abc123val1d",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "insertId=abc123typo",
					Message: "Not found in inspection logs (unmatched component: `abc123typo`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "timelineId=ghost-pod",
					Message: "Not found in inspection logs (unmatched components: `timelineId`, `ghost-pod`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "unknownKey=42",
					Message: "Not found in inspection logs (unmatched components: `unknownKey`, `42`).",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "http://",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "http://127.0.0.1:8080/foo bar",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "scn_",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "timelineId=42/",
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
		// Exempts wildcard globs, standard Kubernetes kind names, manifest dotted paths, and UTC time ranges.
		{
			name: "exempts wildcard globs, standard kubernetes kinds/paths, and UTC time ranges",
			report: strings.Join([]string{
				"Wildcards `payment-AZ09z-*` and `gke-node-*-pool-*` matched affected pods.",
				"Checked `PodDisruptionBudget`, `NetworkPolicy`, `HorizontalPodAutoscaler`, `limits.cpu`, `requests.memory`, `spec.aAZ09z`, and `spec.template.spec.containers[0].resources.limits.memory`.",
				"Incident windows `07:15:00Z–07:20:00Z`, `2026-10-16T07:15:00Z–2026-10-16T07:20:00Z`, `2026-10-16T07:15:00Z-07:20:00Z`, and `07:15:00..07:20:00`.",
			}, "\n"),
			want: nil,
		},
		// Continues rejecting ungrounded concrete pod names, hostnames, bare wildcards, malformed synthetic patterns, and fake insertIds.
		{
			name: "rejects concrete ungrounded names, hostnames, bare wildcard, and fake insertIds",
			report: strings.Join([]string{
				"Fake pod `ghost-worker-7f8b` and fake host `fake-svc.default.svc.cluster.local`.",
				"Bare wildcard `*`, invalid glob `foo*(bar)`, and fake insertId `fake-insert-9999`.",
				"Malformed paths `spec..containers`, `spec.foo$bar`, invalid synthetic id `scn_abc$def`, and empty pointer `timelineId=`.",
			}, "\n"),
			want: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "fake-svc.default.svc.cluster.local",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "ghost-worker-7f8b",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "*",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "fake-insert-9999",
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
					Line:    3,
					Target:  "scn_abc$def",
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
					Target:  "spec.foo$bar",
					Message: "Not found in inspection logs.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    3,
					Target:  "timelineId=",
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
					res, err := wb.ValidateReport(context.Background(), tc.report)
					if err != nil {
						t.Fatalf("ValidateReport() unexpected error = %v", err)
					}
					if diff := cmp.Diff(tc.want, res.Findings); diff != "" {
						t.Errorf("ValidateReport() Findings mismatch (-want +got):\n%s", diff)
					}
				})
			}
		})
	}
}
