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

package cloudlb_impl

import (
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/gcpqueryutil"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

type renderedL7Query struct {
	Query      string
	Incomplete bool
}

// TestGenerateL7AccessLogStructuredQueries verifies dry-run preview, empty-discovery skip, global/regional splitting, and status filters.
func TestGenerateL7AccessLogStructuredQueries(t *testing.T) {
	cluster := k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project", ClusterName: "test-cluster", Location: "us-central1"}
	entry := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "gw"}
	anyStatus := &gcpqueryutil.SetFilterParseResult{SubtractMode: true}

	testCases := []struct {
		desc         string
		mode         inspectioncore.InspectionTaskModeType
		cluster      k8scommon.GoogleCloudClusterIdentity
		frs          cloudlb.ResourceIdentityMap
		statusFilter *gcpqueryutil.SetFilterParseResult
		want         []renderedL7Query
	}{
		// Dry-run emits a single incomplete preview query covering all three L7 resource types and the active status filter.
		{
			desc:    "dry run preview",
			mode:    inspectioncore.TaskModeDryRun,
			cluster: cluster,
			statusFilter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{"2xx"},
			},
			want: []renderedL7Query{
				{
					Query: `resource.type=("http_load_balancer" OR "http_external_regional_lb_rule" OR "internal_http_lb_rule")
-- forwarding rule filters to be determined after Cloud LB topology discovery
NOT ((httpRequest.status>=200 AND httpRequest.status<=299))`,
					Incomplete: true,
				},
			},
		},
		// Dry-run with an unconstrained @any status filter omits the extra status matcher clause.
		{
			desc:         "dry run preview without status filter",
			mode:         inspectioncore.TaskModeDryRun,
			cluster:      cluster,
			statusFilter: anyStatus,
			want: []renderedL7Query{
				{
					Query: `resource.type=("http_load_balancer" OR "http_external_regional_lb_rule" OR "internal_http_lb_rule")
-- forwarding rule filters to be determined after Cloud LB topology discovery`,
					Incomplete: true,
				},
			},
		},
		// Run mode skips querying Cloud Logging when no forwarding rules were discovered for the cluster.
		{
			desc:         "run mode with no forwarding rules returns empty",
			mode:         inspectioncore.TaskModeRun,
			cluster:      cluster,
			frs:          cloudlb.ResourceIdentityMap{},
			statusFilter: anyStatus,
		},
		// Run mode drops malformed keys lacking a scope, lacking a name, or missing the slash separator and emits no queries.
		{
			desc:    "run mode with only malformed keys returns empty",
			mode:    inspectioncore.TaskModeRun,
			cluster: cluster,
			frs: cloudlb.ResourceIdentityMap{
				"global/":        entry,
				"/missing-scope": entry,
				"unscoped":       entry,
			},
			statusFilter: anyStatus,
		},
		// Run mode separates global and per-region forwarding rules into deterministic queries and omits status clause for @any.
		{
			desc:    "run mode splits global and regional scopes",
			mode:    inspectioncore.TaskModeRun,
			cluster: cluster,
			frs: cloudlb.ResourceIdentityMap{
				"global/fr-b":       entry,
				"global/fr-a":       entry,
				"us-central1/fr-r1": entry,
				"europe-west1/fr-e": entry,
			},
			statusFilter: anyStatus,
			want: []renderedL7Query{
				{
					Query: `resource.type="http_load_balancer"
resource.labels.forwarding_rule_name=("fr-a" OR "fr-b")`,
				},
				{
					Query: `resource.type=("http_external_regional_lb_rule" OR "internal_http_lb_rule")
resource.labels.region="europe-west1"
resource.labels.forwarding_rule_name="fr-e"`,
				},
				{
					Query: `resource.type=("http_external_regional_lb_rule" OR "internal_http_lb_rule")
resource.labels.region="us-central1"
resource.labels.forwarding_rule_name="fr-r1"`,
				},
			},
		},
		// Multiple additive status filters are wrapped in an OR group, and an incomplete cluster marks the query incomplete.
		{
			desc:    "additive status filter and incomplete cluster",
			mode:    inspectioncore.TaskModeRun,
			cluster: k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project"},
			frs:     cloudlb.ResourceIdentityMap{"global/fr-a": entry},
			statusFilter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"4xx", "503"},
			},
			want: []renderedL7Query{
				{
					Query: `resource.type="http_load_balancer"
resource.labels.forwarding_rule_name="fr-a"
((httpRequest.status>=400 AND httpRequest.status<=499) OR httpRequest.status=503)`,
					Incomplete: true,
				},
			},
		},
		// Single additive exact status filter emits a bare equality predicate without outer parentheses.
		{
			desc:    "single additive exact status",
			mode:    inspectioncore.TaskModeRun,
			cluster: cluster,
			frs:     cloudlb.ResourceIdentityMap{"global/fr-a": entry},
			statusFilter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"500"},
			},
			want: []renderedL7Query{
				{
					Query: `resource.type="http_load_balancer"
resource.labels.forwarding_rule_name="fr-a"
httpRequest.status=500`,
				},
			},
		},
		// Validation error emits a comment line instead of a broken filter predicate.
		{
			desc:         "validation error emits comment",
			mode:         inspectioncore.TaskModeRun,
			cluster:      cluster,
			frs:          cloudlb.ResourceIdentityMap{"global/fr-a": entry},
			statusFilter: &gcpqueryutil.SetFilterParseResult{ValidationError: "bad token"},
			want: []renderedL7Query{
				{
					Query: `resource.type="http_load_balancer"
resource.labels.forwarding_rule_name="fr-a"
-- Failed to generate HTTP status filter due to the validation error "bad token"`,
				},
			},
		},
		// Empty additive selection emits an explanatory comment line.
		{
			desc:         "empty additive emits comment",
			mode:         inspectioncore.TaskModeRun,
			cluster:      cluster,
			frs:          cloudlb.ResourceIdentityMap{"global/fr-a": entry},
			statusFilter: &gcpqueryutil.SetFilterParseResult{},
			want: []renderedL7Query{
				{
					Query: `resource.type="http_load_balancer"
resource.labels.forwarding_rule_name="fr-a"
-- Invalid: no HTTP status codes will be selected. Ignoring status filter.`,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			queries := generateL7AccessLogStructuredQueries(tc.mode, tc.cluster, tc.frs, tc.statusFilter)
			var got []renderedL7Query
			for _, q := range queries {
				got = append(got, renderedL7Query{
					Query:      q.GenerateCloudLoggingQuery(),
					Incomplete: q.Incomplete,
				})
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("queries diff (-want +got):\n%s", diff)
			}
		})
	}
}

// TestGenerateL7AccessLogStructuredQueriesChunksLargeSets verifies forwarding rule lists exceeding maxForwardingRulesPerL7Query are split.
func TestGenerateL7AccessLogStructuredQueriesChunksLargeSets(t *testing.T) {
	cluster := k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project", ClusterName: "test-cluster", Location: "us-central1"}
	entry := &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: "default", Name: "ing"}
	frs := make(cloudlb.ResourceIdentityMap, maxForwardingRulesPerL7Query+5)
	for i := range maxForwardingRulesPerL7Query + 5 {
		frs[fmt.Sprintf("global/fr-%03d", i)] = entry
	}
	queries := generateL7AccessLogStructuredQueries(inspectioncore.TaskModeRun, cluster, frs, &gcpqueryutil.SetFilterParseResult{SubtractMode: true})
	if len(queries) != 2 {
		t.Fatalf("len(queries) = %d, want 2", len(queries))
	}
}
