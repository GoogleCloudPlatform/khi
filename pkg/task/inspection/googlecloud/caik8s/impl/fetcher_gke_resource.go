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
	"fmt"
	"strings"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"

	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/caik8s"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
)

const gkeResourceProgressLabel = "Listing GKE cluster and nodepool resources in Cloud Asset Inventory"

func bindGKEResourceListTargetResolver(b *coretask.Binder) gcpcommon.CAIListTargetResolver {
	cluster := coretask.Use(b, k8scommon.ClusterIdentityTaskID.Ref())
	return func(ctx context.Context) (gcpcommon.CAIAssetListTarget, bool, error) {
		return resolveGKEResourceListTarget(cluster.Get(ctx))
	}
}

func resolveGKEResourceListTarget(cluster k8scommon.GoogleCloudClusterIdentity) (gcpcommon.CAIAssetListTarget, bool, error) {
	if !cluster.IsComplete() {
		return gcpcommon.CAIAssetListTarget{}, true, nil
	}

	candidates := clusterAssetNameCandidates(cluster)
	return gcpcommon.CAIAssetListTarget{
		ProjectID:     cluster.ProjectID,
		Parent:        fmt.Sprintf("projects/%s", cluster.ProjectID),
		AssetTypes:    []string{caik8s.GKEClusterAssetType, caik8s.GKENodePoolAssetType},
		ProgressLabel: gkeResourceProgressLabel,
		Match: func(asset *assetpb.Asset) bool {
			return matchesGKEResourceAsset(asset, candidates)
		},
	}, false, nil
}

// matchesGKEResourceAsset reports whether asset is one of the target cluster candidates or a node pool under it.
func matchesGKEResourceAsset(asset *assetpb.Asset, clusterCandidates []string) bool {
	name := asset.GetName()
	for _, candidate := range clusterCandidates {
		// Require exact equality or the "/nodePools/" delimiter so "cluster-a" never matches "cluster-a-2".
		if name == candidate || strings.HasPrefix(name, candidate+"/nodePools/") {
			return true
		}
	}
	return false
}
