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
	"errors"
	"testing"
	"time"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/caik8s"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestResolveGKEResourceListTarget(t *testing.T) {
	testCases := []struct {
		name     string
		cluster  k8scommon.GoogleCloudClusterIdentity
		wantSkip bool
	}{
		// Skips listing when cluster identity is incomplete.
		{
			name:     "skips incomplete cluster",
			cluster:  k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project", Location: "us-central1-a"},
			wantSkip: true,
		},
		// Resolves the project parent and both GKE Cluster and NodePool asset types for a complete cluster.
		{
			name: "resolves complete cluster target",
			cluster: k8scommon.GoogleCloudClusterIdentity{
				ProjectID:   "test-project",
				ClusterName: "test-cluster",
				Location:    "us-central1-a",
			},
			wantSkip: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			target, skip, err := resolveGKEResourceListTarget(tc.cluster)
			if err != nil {
				t.Fatalf("resolveGKEResourceListTarget() unexpected error: %v", err)
			}
			if skip != tc.wantSkip {
				t.Fatalf("skip = %v, want %v", skip, tc.wantSkip)
			}
			if tc.wantSkip {
				return
			}
			if target.ProjectID != "test-project" {
				t.Errorf("ProjectID = %q, want test-project", target.ProjectID)
			}
			if target.Parent != "projects/test-project" {
				t.Errorf("Parent = %q, want projects/test-project", target.Parent)
			}
			if target.ProgressLabel == "" {
				t.Errorf("ProgressLabel is empty")
			}
			wantTypes := []string{caik8s.GKEClusterAssetType, caik8s.GKENodePoolAssetType}
			if diff := cmp.Diff(wantTypes, target.AssetTypes); diff != "" {
				t.Errorf("AssetTypes mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestGKEResourceListTarget_Match(t *testing.T) {
	target, skip, err := resolveGKEResourceListTarget(k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "test-project",
		ClusterName: "test-cluster",
		Location:    "us-central1-a",
	})
	if err != nil || skip {
		t.Fatalf("unexpected resolver result: skip=%v, err=%v", skip, err)
	}

	testCases := []struct {
		name  string
		asset *assetpb.Asset
		want  bool
	}{
		// Accepts the regional cluster asset name.
		{name: "regional cluster accepted", asset: &assetpb.Asset{Name: regionalClusterAssetName}, want: true},
		// Accepts the zonal cluster asset name.
		{name: "zonal cluster accepted", asset: &assetpb.Asset{Name: zonalClusterAssetName}, want: true},
		// Accepts a standard node pool under the zonal cluster.
		{name: "zonal node pool accepted", asset: &assetpb.Asset{Name: zonalClusterAssetName + "/nodePools/default-pool"}, want: true},
		// Accepts an Autopilot node pool under the regional cluster.
		{name: "autopilot node pool accepted", asset: &assetpb.Asset{Name: regionalClusterAssetName + "/nodePools/nap-azfbjix6"}, want: true},
		// Rejects a sibling cluster whose name starts with the target cluster name.
		{name: "sibling cluster prefix rejected", asset: &assetpb.Asset{Name: siblingClusterAssetName}, want: false},
		// Rejects a node pool belonging to a sibling cluster sharing the same prefix.
		{name: "sibling cluster node pool rejected", asset: &assetpb.Asset{Name: siblingClusterAssetName + "/nodePools/default-pool"}, want: false},
		// Rejects unrelated child paths such as /k8s/ resources.
		{name: "k8s child path rejected", asset: &assetpb.Asset{Name: nodeAssetName}, want: false},
		// Rejects clusters in another location.
		{name: "different location rejected", asset: &assetpb.Asset{Name: "//container.googleapis.com/projects/test-project/locations/us-east1/clusters/test-cluster"}, want: false},
		// Safely rejects nil assets.
		{name: "nil asset rejected", asset: nil, want: false},
		// Safely rejects assets with an empty name.
		{name: "empty asset name rejected", asset: &assetpb.Asset{}, want: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := target.Match(tc.asset); got != tc.want {
				t.Errorf("Match(%v) = %v, want %v", tc.asset, got, tc.want)
			}
		})
	}
}

func TestGKEResourceSuite_FetcherTask(t *testing.T) {
	startTime := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	updateTime := startTime.Add(-5 * time.Minute)

	completeCluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "test-project",
		ClusterName: "test-cluster",
		Location:    "us-central1-a",
	}

	clusterData, err := structpb.NewStruct(map[string]any{"name": "test-cluster"})
	if err != nil {
		t.Fatalf("failed to create cluster structpb: %v", err)
	}
	nodePoolData, err := structpb.NewStruct(map[string]any{"name": "default-pool"})
	if err != nil {
		t.Fatalf("failed to create nodepool structpb: %v", err)
	}

	nodePoolAssetName := regionalClusterAssetName + "/nodePools/default-pool"
	autopilotPoolAssetName := regionalClusterAssetName + "/nodePools/nap-azfbjix6"

	testCases := []struct {
		name             string
		taskMode         inspectioncore.InspectionTaskModeType
		cluster          k8scommon.GoogleCloudClusterIdentity
		listErr          error
		wantNames        []string
		wantRequestCount int
	}{
		// Returns empty without querying CAI in DryRun mode.
		{
			name:     "returns empty on DryRun mode",
			taskMode: inspectioncore.TaskModeDryRun,
			cluster:  completeCluster,
		},
		// Returns empty without querying CAI when cluster identity is incomplete.
		{
			name:     "returns empty when cluster identity is incomplete",
			taskMode: inspectioncore.TaskModeRun,
			cluster:  k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project", Location: "us-central1-a"},
		},
		// Lists cluster and node pools in one RPC at startTime while excluding sibling clusters.
		{
			name:             "fetches cluster and nodepool snapshots successfully",
			taskMode:         inspectioncore.TaskModeRun,
			cluster:          completeCluster,
			wantNames:        []string{regionalClusterAssetName, nodePoolAssetName, autopilotPoolAssetName},
			wantRequestCount: 1,
		},
		// Returns empty without error when CAI ListAssets fails.
		{
			name:             "returns empty without error when ListAssets fails",
			taskMode:         inspectioncore.TaskModeRun,
			cluster:          completeCluster,
			listErr:          errors.New("permission denied"),
			wantRequestCount: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mockServer := &mockAssetServer{
				listErr: tc.listErr,
				listAssets: []*assetpb.Asset{
					{
						Name:       regionalClusterAssetName,
						AssetType:  caik8s.GKEClusterAssetType,
						UpdateTime: timestamppb.New(updateTime),
						Resource:   &assetpb.Resource{Data: clusterData},
					},
					{
						Name:       nodePoolAssetName,
						AssetType:  caik8s.GKENodePoolAssetType,
						UpdateTime: timestamppb.New(updateTime),
						Resource:   &assetpb.Resource{Data: nodePoolData},
					},
					{
						Name:       autopilotPoolAssetName,
						AssetType:  caik8s.GKENodePoolAssetType,
						UpdateTime: timestamppb.New(updateTime),
						Resource:   &assetpb.Resource{Data: nodePoolData},
					},
					{
						Name:       siblingClusterAssetName,
						AssetType:  caik8s.GKEClusterAssetType,
						UpdateTime: timestamppb.New(updateTime),
					},
				},
			}
			factory := setupMockServer(t, mockServer)

			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, gkeResourceSuite.FetcherTask, tc.taskMode, map[string]any{},
				tasktest.Given(gcpcommon.InputStartTimeTaskID.Ref(), startTime),
				tasktest.Given(gcpcommon.APIClientFactoryTaskID.Ref(), factory),
				tasktest.Given(gcpcommon.APIClientCallOptionsInjectorTaskID.Ref(), googlecloud.NewCallOptionInjector()),
				tasktest.Given(k8scommon.ClusterIdentityTaskID.Ref(), tc.cluster),
			)
			if err != nil {
				t.Fatalf("GKEResourceFetcherTask unexpected error: %v", err)
			}

			var gotNames []string
			for _, s := range got {
				gotNames = append(gotNames, s.TemporalAsset.GetAsset().GetName())
			}
			if diff := cmp.Diff(tc.wantNames, gotNames, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("snapshot names mismatch (-want +got):\n%s", diff)
			}

			reqs := mockServer.recordedListRequests()
			if len(reqs) != tc.wantRequestCount {
				t.Fatalf("ListAssets request count = %d, want %d", len(reqs), tc.wantRequestCount)
			}
			if len(reqs) > 0 {
				wantTypes := []string{caik8s.GKEClusterAssetType, caik8s.GKENodePoolAssetType}
				if diff := cmp.Diff(wantTypes, reqs[0].AssetTypes); diff != "" {
					t.Errorf("AssetTypes mismatch (-want +got):\n%s", diff)
				}
				if reqs[0].ReadTime == nil || !reqs[0].ReadTime.AsTime().Equal(startTime) {
					t.Errorf("ReadTime = %v, want %v", reqs[0].ReadTime, startTime)
				}
			}
		})
	}
}
