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

	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestLBTopologyInventoryTask(t *testing.T) {
	gwID := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "my-gateway"}
	svcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "my-service"}

	k8sAuditTopo := cloudlb.NewLBTopology()
	k8sAuditTopo.ForwardingRuleToEntry["fr-1"] = gwID
	k8sAuditTopo.NEGToService["neg-1"] = svcID

	caiTopo := cloudlb.NewLBTopology()
	caiTopo.URLMapToEntry["um-1"] = gwID
	caiTopo.BackendServiceToService["bs-1"] = svcID
	caiTopo.VIPToResource["203.0.113.10"] = gwID

	testCases := []struct {
		desc    string
		results []*cloudlb.LBTopology
		want    *cloudlb.LBTopology
	}{
		// No discovery results yields an empty initialized LBTopology.
		{
			desc:    "no discovery results",
			results: nil,
			want:    cloudlb.NewLBTopology(),
		},
		// Multiple discovery results from K8s audit and CAI merge into a unified LBTopology.
		{
			desc:    "merges multiple discovery results",
			results: []*cloudlb.LBTopology{k8sAuditTopo, caiTopo},
			want: &cloudlb.LBTopology{
				ForwardingRuleToEntry:   map[string]*k8saudit.ResourceIdentity{"fr-1": gwID},
				URLMapToEntry:           map[string]*k8saudit.ResourceIdentity{"um-1": gwID},
				TargetProxyToEntry:      map[string]*k8saudit.ResourceIdentity{},
				BackendServiceToService: map[string]*k8saudit.ResourceIdentity{"bs-1": svcID},
				NEGToService:            map[string]*k8saudit.ResourceIdentity{"neg-1": svcID},
				VIPToResource:           map[string]*k8saudit.ResourceIdentity{"203.0.113.10": gwID},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, lbTopologyInventoryTask, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.GivenTag(cloudlb.TagLBTopologyDiscovery.Ref(), tc.results...),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("lbTopologyInventoryTask diff (-want +got):\n%s", diff)
			}
		})
	}
}
