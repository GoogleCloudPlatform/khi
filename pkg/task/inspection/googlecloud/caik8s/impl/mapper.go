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
	"time"

	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/caik8s"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// tailTask is the feature task that pulls in the CAI Kubernetes and GKE resource snapshot suites when enabled.
var tailTask = coretask.DefineTailTask(
	caik8s.TailTaskID,
	[]coretask.Dependency{
		caik8s.ClusterResourceTaskIDs.TimelineMapper.Ref(),
		caik8s.GKEResourceTaskIDs.TimelineMapper.Ref(),
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "Cluster Resource Snapshots",
		Description:    "Snapshot of existing Kubernetes and GKE resources at the inspection start time, so unchanged resources still appear.",
		Order:          8500,
		DefaultEnabled: true,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainCoreKubernetes,
			gcpcommon.SourceCloudAssetInventory,
			inspectioncore.CostMedium.WithTooltip(`Fetch time grows with the number of resources in the project (uses ListAssets). Filter Kubernetes resources by "Kind" and "Namespaces" in Step 3.`),
		},
	}),
)

func bindClusterResourceInitialRevisionMapper(b *coretask.Binder) gcpcommon.CAIInitialRevisionMapper[*k8saudit.ResourceIdentity] {
	cluster := coretask.Use(b, k8scommon.ClusterIdentityTaskID.Ref())
	return func(ctx context.Context, l *log.Log, identity *k8saudit.ResourceIdentity, observedTime time.Time) (gcpcommon.CAIInitialSnapshotRevisionSpec, bool, error) {
		return mapClusterResourceInitialRevision(ctx, l, cluster.Get(ctx), identity, observedTime)
	}
}

func mapClusterResourceInitialRevision(
	ctx context.Context,
	l *log.Log,
	cluster k8scommon.GoogleCloudClusterIdentity,
	identity *k8saudit.ResourceIdentity,
	observedTime time.Time,
) (gcpcommon.CAIInitialSnapshotRevisionSpec, bool, error) {
	targetPath := k8saudit.MustResourceTimeline(ctx, cluster.ClusterName, identity)
	creationTime := extractCreationTimestamp(l.NodeReader)

	return gcpcommon.CAIInitialSnapshotRevisionSpec{
		TargetTimeline:    targetPath,
		CreationTime:      creationTime,
		ObservedTime:      observedTime,
		ResourceBody:      extractK8sResourceBody(l.NodeReader),
		CreationStateType: k8saudit.RevisionStateK8sResourceExistingLogNotFound,
		SnapshotStateType: caik8s.RevisionStateK8sResourceExistingFromCAI,
	}, false, nil
}
