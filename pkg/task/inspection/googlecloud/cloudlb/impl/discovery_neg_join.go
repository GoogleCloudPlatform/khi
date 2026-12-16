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

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// negJoinedBackendServiceToServiceDiscoveryTask derives BackendService to Kubernetes Service mappings by joining NEGToService and NEGToBackendService inventories.
// Because k8scommon.NEGToBackendServiceInventoryTaskID stores unscoped short names, these entries act as unscoped "<name>" fallbacks alongside scoped "<scope>/<name>" entries.
var negJoinedBackendServiceToServiceDiscoveryTask = inspectiontaskbase.DefineInspectionTask(
	cloudlb.NEGJoinedBackendServiceToServiceDiscoveryTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[cloudlb.ResourceIdentityMap] {
		negToServiceInput := coretask.Use(b, cloudlb.NEGToServiceInventoryTaskID.Ref())
		negToBackendServiceInput := coretask.Use(b, k8scommon.NEGToBackendServiceInventoryTaskID.Ref())
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (cloudlb.ResourceIdentityMap, error) {
			if taskMode == inspectioncore.TaskModeDryRun {
				return nil, nil
			}
			return joinNEGToBackendService(negToServiceInput.Get(ctx), negToBackendServiceInput.Get(ctx)), nil
		}
	},
	coretask.ProvidesTag(cloudlb.TagBackendServiceToServiceDiscovery),
)

func joinNEGToBackendService(
	negToService cloudlb.ResourceIdentityMap,
	negToBackendService k8scommon.NEGToBackendServiceMap,
) cloudlb.ResourceIdentityMap {
	result := make(cloudlb.ResourceIdentityMap)
	for negName, svc := range negToService {
		if svc == nil {
			continue
		}
		for _, bsName := range negToBackendService[negName] {
			if bsName != "" {
				result[bsName] = svc
			}
		}
	}
	return result
}
