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
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestNEGJoinedBackendServiceToServiceDiscoveryTask(t *testing.T) {
	svcA := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "svc-a"}
	svcB := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "svc-b"}

	testCases := []struct {
		desc                string
		taskMode            inspectioncore.InspectionTaskModeType
		negToService        cloudlb.ResourceIdentityMap
		negToBackendService k8scommon.NEGToBackendServiceMap
		want                cloudlb.ResourceIdentityMap
	}{
		// DryRun mode returns nil without performing the inventory join.
		{
			desc:     "dry run returns nil",
			taskMode: inspectioncore.TaskModeDryRun,
			negToService: cloudlb.ResourceIdentityMap{
				"neg-a": svcA,
			},
			negToBackendService: k8scommon.NEGToBackendServiceMap{
				"neg-a": {"bs-a"},
			},
			want: nil,
		},
		// Matching NEG names across both inventories produce BackendService to Service entries while ignoring unmatched, empty, or nil entries.
		{
			desc:     "joins matching NEGs and skips unmatched or nil entries",
			taskMode: inspectioncore.TaskModeRun,
			negToService: cloudlb.ResourceIdentityMap{
				"neg-a":         svcA,
				"neg-b":         svcB,
				"neg-unmatched": svcA,
				"neg-nil-svc":   nil,
				"neg-empty-bs":  svcA,
			},
			negToBackendService: k8scommon.NEGToBackendServiceMap{
				"neg-a":        {"bs-a-1", "bs-a-2"},
				"neg-b":        {"bs-b"},
				"neg-nil-svc":  {"bs-nil-svc"},
				"neg-empty-bs": {""},
				"neg-only-bs":  {"bs-orphan"},
			},
			want: cloudlb.ResourceIdentityMap{
				"bs-a-1": svcA,
				"bs-a-2": svcA,
				"bs-b":   svcB,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, negJoinedBackendServiceToServiceDiscoveryTask, tc.taskMode, map[string]any{},
				tasktest.Given(cloudlb.NEGToServiceInventoryTaskID.Ref(), tc.negToService),
				tasktest.Given(k8scommon.NEGToBackendServiceInventoryTaskID.Ref(), tc.negToBackendService),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("negJoinedBackendServiceToServiceDiscoveryTask diff (-want +got):\n%s", diff)
			}
		})
	}
}
