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
