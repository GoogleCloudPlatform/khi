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

package caik8s_impl

import (
	"context"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/model/history/resourceinfo/resourcelease"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/caik8s"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// ipLeaseHistoryDiscoveryTask extracts initial IP leases from CAI Kubernetes resource snapshots active at the inspection start time.
var ipLeaseHistoryDiscoveryTask = inspectiontaskbase.DefineInspectionTask(
	caik8s.IPLeaseHistoryDiscoveryTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[k8saudit.IPLeaseHistory] {
		rawLogsInput := coretask.Use(b, caik8s.ClusterResourceTaskIDs.RawLog.Ref())
		startTimeInput := coretask.Use(b, gcpcommon.InputStartTimeTaskID.Ref())
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (k8saudit.IPLeaseHistory, error) {
			if taskMode == inspectioncore.TaskModeDryRun {
				return nil, nil
			}
			states := gcpcommon.ExtractCAIActiveAssetStates(
				ctx,
				rawLogsInput.Get(ctx),
				startTimeInput.Get(ctx),
				extractK8sIdentity,
				initialResourceStateKey,
				extractK8sResourceBody,
			)
			return buildCAIIPLeaseHistory(ctx, states), nil
		}
	},
	coretask.ProvidesTag(k8saudit.TagIPLeaseHistoryDiscovery),
	coretask.WithFeatureGate(caik8s.TailTaskID.Ref()),
)

func buildCAIIPLeaseHistory(ctx context.Context, states []gcpcommon.CAIActiveAssetState[*k8saudit.ResourceIdentity]) k8saudit.IPLeaseHistory {
	leaseHistory := resourcelease.NewResourceLeaseHistory[*k8saudit.ResourceIdentity]()
	for _, state := range states {
		identity := state.Identity
		if identity.Namespace == "" {
			clusterScoped := *identity
			clusterScoped.Namespace = k8saudit.ClusterScopeNamespace
			identity = &clusterScoped
		}
		k8saudit.TouchResourceIPLeases(ctx, leaseHistory, k8saudit.IPLeaseSnapshot{
			Resource:   identity,
			ObservedAt: state.ObservedTime,
			Body:       structured.NewNodeReader(state.ResourceBody),
		})
	}
	return leaseHistory
}
