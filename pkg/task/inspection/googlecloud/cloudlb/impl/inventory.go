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
	"context"
	"strings"

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var (
	// forwardingRuleToEntryInventoryTask aggregates forwarding rule to Kubernetes entry resource mappings across discovery tasks.
	forwardingRuleToEntryInventoryTask = defineResourceMapInventoryTask(
		cloudlb.ForwardingRuleToEntryInventoryTaskID,
		cloudlb.TagForwardingRuleToEntryDiscovery,
	)

	// urlMapToEntryInventoryTask aggregates URL map to Kubernetes entry resource mappings across discovery tasks.
	urlMapToEntryInventoryTask = defineResourceMapInventoryTask(
		cloudlb.URLMapToEntryInventoryTaskID,
		cloudlb.TagURLMapToEntryDiscovery,
	)

	// targetProxyToEntryInventoryTask aggregates target proxy to Kubernetes entry resource mappings across discovery tasks.
	targetProxyToEntryInventoryTask = defineResourceMapInventoryTask(
		cloudlb.TargetProxyToEntryInventoryTaskID,
		cloudlb.TagTargetProxyToEntryDiscovery,
	)

	// negToServiceInventoryTask aggregates NEG name to core/v1 Kubernetes Service mappings across discovery tasks.
	negToServiceInventoryTask = defineResourceMapInventoryTask(
		cloudlb.NEGToServiceInventoryTaskID,
		cloudlb.TagNEGToServiceDiscovery,
	)

	// backendServiceToServiceInventoryTask aggregates BackendService to Kubernetes Service mappings across discovery tasks.
	backendServiceToServiceInventoryTask = defineResourceMapInventoryTask(
		cloudlb.BackendServiceToServiceInventoryTaskID,
		cloudlb.TagBackendServiceToServiceDiscovery,
	)

	// targetPoolToServiceInventoryTask aggregates scoped TargetPool to Kubernetes Service mappings across discovery tasks.
	targetPoolToServiceInventoryTask = defineResourceMapInventoryTask(
		cloudlb.TargetPoolToServiceInventoryTaskID,
		cloudlb.TagTargetPoolToServiceDiscovery,
	)

	// backendServiceLocationDiscoveryTask projects scoped BackendService keys into the shared k8scommon location inventory when Cloud LB discovery is active.
	backendServiceLocationDiscoveryTask = inspectiontaskbase.DefineInspectionTask(
		cloudlb.BackendServiceLocationDiscoveryTaskID,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[k8scommon.BackendServiceLocationMap] {
			bsInput := coretask.Use(b, cloudlb.BackendServiceToServiceInventoryTaskID.Ref())
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (k8scommon.BackendServiceLocationMap, error) {
				if taskMode != inspectioncore.TaskModeRun {
					return k8scommon.BackendServiceLocationMap{}, nil
				}
				result := make(k8scommon.BackendServiceLocationMap)
				for _, key := range cloudlb.SortedResourceIdentityKeys(bsInput.Get(ctx)) {
					scope, name, ok := strings.Cut(key, "/")
					if !ok || scope == "" || name == "" {
						continue
					}
					k8scommon.AddBackendServiceLocation(result, name, scope)
				}
				return result, nil
			}
		},
		coretask.ProvidesTag(k8scommon.TagBackendServiceLocationDiscovery),
		coretask.WithFeatureGate(cloudlb.ForwardingRuleToEntryInventoryTaskID.Ref()),
	)
)

func defineResourceMapInventoryTask(
	id taskid.TaskImplementationID[cloudlb.ResourceIdentityMap],
	tag coretask.Tag[cloudlb.ResourceIdentityMap],
) coretask.Task[cloudlb.ResourceIdentityMap] {
	return inspectiontaskbase.DefineInventoryTask(
		id,
		tag,
		func(results []cloudlb.ResourceIdentityMap) (cloudlb.ResourceIdentityMap, error) {
			return cloudlb.MergeResourceIdentityMaps(results...), nil
		},
	)
}
