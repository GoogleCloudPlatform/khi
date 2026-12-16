// Copyright 2025 Google LLC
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

package k8saudit_impl

import (
	"context"

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/model/history/resourceinfo/resourcelease"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// ipLeaseHistoryInventoryTask merges IP lease histories discovered across tasks.
var ipLeaseHistoryInventoryTask = inspectiontaskbase.DefineInventoryTask(
	k8saudit.IPLeaseHistoryInventoryTaskID,
	k8saudit.TagIPLeaseHistoryDiscovery,
	func(results []k8saudit.IPLeaseHistory) (k8saudit.IPLeaseHistory, error) {
		return resourcelease.MergeResourceLeaseHistories(results...), nil
	},
)

// ipLeaseHistoryDiscoveryTask extracts IP lease history from pod, endpointslice, node, service, ingress, and gateway manifests in audit logs.
var ipLeaseHistoryDiscoveryTask = inspectiontaskbase.DefineInspectionTask(
	k8saudit.IPLeaseHistoryDiscoveryTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[k8saudit.IPLeaseHistory] {
		resourceLogsInput := coretask.Use(b, k8saudit.ManifestGeneratorTaskID.Ref())
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (k8saudit.IPLeaseHistory, error) {
			if taskMode == inspectioncore.TaskModeDryRun {
				return nil, nil
			}
			resourceLogs := resourceLogsInput.Get(ctx)
			leaseHistory := resourcelease.NewResourceLeaseHistory[*k8saudit.ResourceIdentity]()
			for _, group := range resourceLogs {
				for _, entry := range group.Logs {
					k8saudit.TouchResourceIPLeases(ctx, leaseHistory, k8saudit.IPLeaseSnapshot{
						Resource:   group.Resource,
						ObservedAt: entry.Log.Timestamp,
						Body:       entry.ResourceBodyReader,
					})
				}
			}
			return leaseHistory, nil
		}
	},
	coretask.ProvidesTag(k8saudit.TagIPLeaseHistoryDiscovery),
	coretask.WithFeatureGate(k8saudit.K8sAuditLogParserTailRef),
)
