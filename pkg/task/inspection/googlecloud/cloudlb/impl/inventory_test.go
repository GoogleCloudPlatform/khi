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
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestResourceMapInventoryTasks(t *testing.T) {
	gwID := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "my-gateway"}
	ingID := &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: "default", Name: "my-ingress"}
	svcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "my-service"}
	svcBID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "other-service"}

	testCases := []struct {
		desc    string
		task    coretask.Task[cloudlb.ResourceIdentityMap]
		tag     coretask.Tag[cloudlb.ResourceIdentityMap]
		results []cloudlb.ResourceIdentityMap
		want    cloudlb.ResourceIdentityMap
	}{
		// Empty discovery inputs produce a non-nil empty ResourceIdentityMap.
		{
			desc:    "forwarding rule inventory with no results",
			task:    forwardingRuleToEntryInventoryTask,
			tag:     cloudlb.TagForwardingRuleToEntryDiscovery,
			results: nil,
			want:    cloudlb.ResourceIdentityMap{},
		},
		// ForwardingRule inventory merges maps from multiple discovery sources with later entries taking precedence.
		{
			desc: "forwarding rule inventory merges multiple results",
			task: forwardingRuleToEntryInventoryTask,
			tag:  cloudlb.TagForwardingRuleToEntryDiscovery,
			results: []cloudlb.ResourceIdentityMap{
				{"fr-1": gwID, "fr-shared": gwID},
				{"fr-shared": ingID, "fr-2": ingID},
			},
			want: cloudlb.ResourceIdentityMap{
				"fr-1":      gwID,
				"fr-shared": ingID,
				"fr-2":      ingID,
			},
		},
		// URLMap inventory merges maps produced under TagURLMapToEntryDiscovery.
		{
			desc: "url map inventory merges results",
			task: urlMapToEntryInventoryTask,
			tag:  cloudlb.TagURLMapToEntryDiscovery,
			results: []cloudlb.ResourceIdentityMap{
				{"um-1": gwID},
				{"um-2": ingID},
			},
			want: cloudlb.ResourceIdentityMap{
				"um-1": gwID,
				"um-2": ingID,
			},
		},
		// TargetProxy inventory merges maps produced under TagTargetProxyToEntryDiscovery.
		{
			desc: "target proxy inventory merges results",
			task: targetProxyToEntryInventoryTask,
			tag:  cloudlb.TagTargetProxyToEntryDiscovery,
			results: []cloudlb.ResourceIdentityMap{
				{"tp-1": gwID},
				{"tp-2": ingID},
			},
			want: cloudlb.ResourceIdentityMap{
				"tp-1": gwID,
				"tp-2": ingID,
			},
		},
		// NEGToService inventory merges maps produced under TagNEGToServiceDiscovery.
		{
			desc: "neg to service inventory merges results",
			task: negToServiceInventoryTask,
			tag:  cloudlb.TagNEGToServiceDiscovery,
			results: []cloudlb.ResourceIdentityMap{
				{"neg-1": svcID},
				{"neg-2": svcBID},
			},
			want: cloudlb.ResourceIdentityMap{
				"neg-1": svcID,
				"neg-2": svcBID,
			},
		},
		// BackendServiceToService inventory merges maps produced under TagBackendServiceToServiceDiscovery.
		{
			desc: "backend service to service inventory merges results",
			task: backendServiceToServiceInventoryTask,
			tag:  cloudlb.TagBackendServiceToServiceDiscovery,
			results: []cloudlb.ResourceIdentityMap{
				{"us-central1/bs-1": svcID},
				{"global/bs-2": svcBID},
			},
			want: cloudlb.ResourceIdentityMap{
				"us-central1/bs-1": svcID,
				"global/bs-2":      svcBID,
			},
		},
		// TargetPoolToService inventory merges maps produced under TagTargetPoolToServiceDiscovery.
		{
			desc: "target pool to service inventory merges results",
			task: targetPoolToServiceInventoryTask,
			tag:  cloudlb.TagTargetPoolToServiceDiscovery,
			results: []cloudlb.ResourceIdentityMap{
				{"us-central1/tp-1": svcID},
				{"us-central1/tp-2": svcBID},
			},
			want: cloudlb.ResourceIdentityMap{
				"us-central1/tp-1": svcID,
				"us-central1/tp-2": svcBID,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, tc.task, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.GivenTag(tc.tag.Ref(), tc.results...),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("inventory task diff (-want +got):\n%s", diff)
			}
		})
	}
}
