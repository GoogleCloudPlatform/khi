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
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// TestGenerateL4FlowLogStructuredQueries verifies dry-run preview, global proxy querying, multi-region sorting, and incomplete-cluster propagation.
func TestGenerateL4FlowLogStructuredQueries(t *testing.T) {
	cluster := k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project", ClusterName: "test-cluster", Location: "us-central1"}
	svc := newServiceIdentity("default", "svc-l4")

	testCases := []struct {
		desc    string
		mode    inspectioncore.InspectionTaskModeType
		cluster k8scommon.GoogleCloudClusterIdentity
		frs     cloudlb.ResourceIdentityMap
		want    []renderedL7Query
	}{
		// Dry-run emits a single incomplete preview query covering Passthrough and Proxy NLB resource types.
		{
			desc:    "dry run preview",
			mode:    inspectioncore.TaskModeDryRun,
			cluster: cluster,
			want: []renderedL7Query{
				{
					Query: `resource.type=("loadbalancing.googleapis.com/ExternalNetworkLoadBalancerRule" OR "loadbalancing.googleapis.com/InternalNetworkLoadBalancerRule" OR "l4_proxy_rule")
-- forwarding rule filters to be determined after Cloud LB topology discovery`,
					Incomplete: true,
				},
			},
		},
		// Unscoped forwarding rules are ignored, yielding no queries when neither global nor regional rules exist.
		{
			desc:    "run mode skips when no scoped rules exist",
			mode:    inspectioncore.TaskModeRun,
			cluster: cluster,
			frs:     cloudlb.ResourceIdentityMap{"unscoped": svc},
			want:    nil,
		},
		// Global forwarding rules query only l4_proxy_rule with region="global" while regional rules emit one sorted query per region covering all L4 types.
		{
			desc:    "run mode queries global proxy and sorted regional L4 rules",
			mode:    inspectioncore.TaskModeRun,
			cluster: cluster,
			frs: cloudlb.ResourceIdentityMap{
				"global/fr-gpx":    svc,
				"us-west1/fr-west": svc,
				"us-central1/fr-b": svc,
				"us-central1/fr-a": svc,
			},
			want: []renderedL7Query{
				{
					Query: `resource.type="l4_proxy_rule"
resource.labels.region="global"
resource.labels.forwarding_rule_name="fr-gpx"`,
					Incomplete: false,
				},
				{
					Query: `resource.type=("loadbalancing.googleapis.com/ExternalNetworkLoadBalancerRule" OR "loadbalancing.googleapis.com/InternalNetworkLoadBalancerRule" OR "l4_proxy_rule")
resource.labels.region="us-central1"
resource.labels.forwarding_rule_name=("fr-a" OR "fr-b")`,
					Incomplete: false,
				},
				{
					Query: `resource.type=("loadbalancing.googleapis.com/ExternalNetworkLoadBalancerRule" OR "loadbalancing.googleapis.com/InternalNetworkLoadBalancerRule" OR "l4_proxy_rule")
resource.labels.region="us-west1"
resource.labels.forwarding_rule_name="fr-west"`,
					Incomplete: false,
				},
			},
		},
		// Global-only forwarding rules emit only the global l4_proxy_rule query.
		{
			desc:    "run mode queries global proxy rule when no regional rules exist",
			mode:    inspectioncore.TaskModeRun,
			cluster: cluster,
			frs:     cloudlb.ResourceIdentityMap{"global/fr-gpx": svc},
			want: []renderedL7Query{
				{
					Query: `resource.type="l4_proxy_rule"
resource.labels.region="global"
resource.labels.forwarding_rule_name="fr-gpx"`,
					Incomplete: false,
				},
			},
		},
		// Incomplete cluster identity marks emitted run-mode queries incomplete.
		{
			desc:    "incomplete cluster marks query incomplete",
			mode:    inspectioncore.TaskModeRun,
			cluster: k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project"},
			frs:     cloudlb.ResourceIdentityMap{"us-central1/fr-a": svc},
			want: []renderedL7Query{
				{
					Query: `resource.type=("loadbalancing.googleapis.com/ExternalNetworkLoadBalancerRule" OR "loadbalancing.googleapis.com/InternalNetworkLoadBalancerRule" OR "l4_proxy_rule")
resource.labels.region="us-central1"
resource.labels.forwarding_rule_name="fr-a"`,
					Incomplete: true,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			queries := generateL4FlowLogStructuredQueries(tc.mode, tc.cluster, tc.frs)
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
