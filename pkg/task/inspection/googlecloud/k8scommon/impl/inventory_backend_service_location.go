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

package k8scommon_impl

import (
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
)

// backendServiceLocationInventoryTask aggregates BackendService short name to GCP location mappings across discovery tasks.
var backendServiceLocationInventoryTask = inspectiontaskbase.DefineInventoryTask(
	k8scommon.BackendServiceLocationInventoryTaskID,
	k8scommon.TagBackendServiceLocationDiscovery,
	mergeBackendServiceLocations,
)

func mergeBackendServiceLocations(maps []k8scommon.BackendServiceLocationMap) (k8scommon.BackendServiceLocationMap, error) {
	return k8scommon.MergeBackendServiceLocationMaps(maps...), nil
}
