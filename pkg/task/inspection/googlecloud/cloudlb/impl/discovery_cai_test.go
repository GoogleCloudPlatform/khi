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
	"errors"
	"testing"
	"time"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"
	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

type fakeCAIFetcher struct {
	searchResults    []*assetpb.ResourceSearchResult
	searchErr        error
	historyAssets    []*assetpb.TemporalAsset
	historyErr       error
	searchCalls      int
	historyCalls     int
	lastSearchScope  string
	lastAssetTypes   []string
	lastHistoryNames []string
	lastTimeWindow   *assetpb.TimeWindow
}

func (f *fakeCAIFetcher) SearchResources(_ context.Context, scope, _ string, assetTypes []string, _ gcpcommon.CAISearchProgressCallback) ([]*assetpb.ResourceSearchResult, error) {
	f.searchCalls++
	f.lastSearchScope = scope
	f.lastAssetTypes = assetTypes
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	return f.searchResults, nil
}

func (f *fakeCAIFetcher) BatchGetAssetsHistory(_ context.Context, _ string, assetNames []string, _ assetpb.ContentType, timeWindow *assetpb.TimeWindow) ([]*assetpb.TemporalAsset, error) {
	f.historyCalls++
	f.lastHistoryNames = assetNames
	f.lastTimeWindow = timeWindow
	if f.historyErr != nil {
		return nil, f.historyErr
	}
	return f.historyAssets, nil
}

var _ gcpcommon.CAIFetcher = (*fakeCAIFetcher)(nil)

type wantVIPLease struct {
	ip        string
	at        time.Time
	wantStart time.Time
	holder    *k8saudit.ResourceIdentity
}

type wantCAIResolvedMaps struct {
	forwardingRuleToEntry   cloudlb.ResourceIdentityMap
	urlMapToEntry           cloudlb.ResourceIdentityMap
	targetProxyToEntry      cloudlb.ResourceIdentityMap
	negToService            cloudlb.ResourceIdentityMap
	negToBackendService     k8scommon.NEGToBackendServiceMap
	backendServiceToService cloudlb.ResourceIdentityMap
}

func newTestTemporalAsset(t *testing.T, assetType, assetName string, data map[string]any, deleted bool) *assetpb.TemporalAsset {
	t.Helper()
	return newTestTemporalAssetWithWindow(t, assetType, assetName, data, deleted, nil)
}

func newTestTemporalAssetWithWindow(t *testing.T, assetType, assetName string, data map[string]any, deleted bool, windowStart *time.Time) *assetpb.TemporalAsset {
	t.Helper()
	st, err := structpb.NewStruct(data)
	if err != nil {
		t.Fatalf("structpb.NewStruct() failed: %v", err)
	}
	asset := &assetpb.Asset{
		Name:      assetName,
		AssetType: assetType,
		Resource:  &assetpb.Resource{Data: st},
	}
	var window *assetpb.TimeWindow
	if windowStart != nil {
		window = &assetpb.TimeWindow{
			StartTime: timestamppb.New(*windowStart),
		}
	}
	if deleted {
		return &assetpb.TemporalAsset{
			Window:  window,
			Deleted: true,
			Asset: &assetpb.Asset{
				Name:      assetName,
				AssetType: assetType,
			},
			PriorAsset: asset,
		}
	}
	return &assetpb.TemporalAsset{
		Window:  window,
		Deleted: false,
		Asset:   asset,
	}
}

func assertEmptyCAIResolvedGraph(t *testing.T, got *caiResolvedLBGraph) {
	t.Helper()
	gotMaps := wantCAIResolvedMaps{
		forwardingRuleToEntry:   got.forwardingRuleToEntry,
		urlMapToEntry:           got.urlMapToEntry,
		targetProxyToEntry:      got.targetProxyToEntry,
		negToService:            got.negToService,
		negToBackendService:     got.negToBackendService,
		backendServiceToService: got.backendServiceToService,
	}
	wantMaps := wantCAIResolvedMaps{
		forwardingRuleToEntry:   cloudlb.ResourceIdentityMap{},
		urlMapToEntry:           cloudlb.ResourceIdentityMap{},
		targetProxyToEntry:      cloudlb.ResourceIdentityMap{},
		negToService:            cloudlb.ResourceIdentityMap{},
		negToBackendService:     k8scommon.NEGToBackendServiceMap{},
		backendServiceToService: cloudlb.ResourceIdentityMap{},
	}
	if diff := cmp.Diff(wantMaps, gotMaps, cmp.AllowUnexported(wantCAIResolvedMaps{})); diff != "" {
		t.Errorf("resolved CAI maps diff (-want +got):\n%s", diff)
	}
	if ids := got.vipLeases.GetAllIdentifiers(); len(ids) != 0 {
		t.Errorf("vipLeases.GetAllIdentifiers() = %v, want empty", ids)
	}
}

func TestCAILBGraphTask_SkipsCAI(t *testing.T) {
	startTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	endTime := startTime.Add(time.Hour)

	testCases := []struct {
		desc     string
		taskMode inspectioncore.InspectionTaskModeType
		cluster  k8scommon.GoogleCloudClusterIdentity
	}{
		// DryRun mode returns an empty resolved graph without constructing a CAI client or issuing RPCs.
		{
			desc:     "dry run skips CAI",
			taskMode: inspectioncore.TaskModeDryRun,
			cluster: k8scommon.GoogleCloudClusterIdentity{
				ProjectID:   "test-project",
				ClusterName: "test-cluster",
				Location:    "us-central1",
			},
		},
		// Incomplete cluster identity skips CAI in Run mode and returns an empty resolved graph.
		{
			desc:     "incomplete cluster identity skips CAI",
			taskMode: inspectioncore.TaskModeRun,
			cluster: k8scommon.GoogleCloudClusterIdentity{
				ProjectID: "test-project",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, caiLBGraphTask, tc.taskMode, map[string]any{},
				tasktest.Given(cloudlb.ClusterIdentityTaskID.Ref(), tc.cluster),
				tasktest.Given(gcpcommon.APIClientFactoryTaskID.Ref(), (*googlecloud.ClientFactory)(nil)),
				tasktest.Given(gcpcommon.APIClientCallOptionsInjectorTaskID.Ref(), (*googlecloud.CallOptionInjector)(nil)),
				tasktest.Given(gcpcommon.InputStartTimeTaskID.Ref(), startTime),
				tasktest.Given(gcpcommon.InputEndTimeTaskID.Ref(), endTime),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			assertEmptyCAIResolvedGraph(t, got)
		})
	}
}

func TestCAIProjectionTasks(t *testing.T) {
	gwID := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "my-gateway"}
	svcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "my-service"}
	leaseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	graph := newCAIResolvedLBGraph()
	graph.forwardingRuleToEntry["fr-1"] = gwID
	graph.urlMapToEntry["um-1"] = gwID
	graph.targetProxyToEntry["tp-1"] = gwID
	graph.negToService["neg-1"] = svcID
	graph.negToBackendService["neg-1"] = "bs-1"
	graph.backendServiceToService["bs-1"] = svcID
	graph.vipLeases.TouchResourceLease("203.0.113.10", leaseTime, gwID)

	mapCases := []struct {
		desc     string
		task     coretask.Task[cloudlb.ResourceIdentityMap]
		taskMode inspectioncore.InspectionTaskModeType
		want     cloudlb.ResourceIdentityMap
	}{
		// DryRun mode on a CAI map projection task returns nil without returning graph contents.
		{
			desc:     "dry run forwarding rule projection",
			task:     caiForwardingRuleDiscoveryTask,
			taskMode: inspectioncore.TaskModeDryRun,
			want:     nil,
		},
		// Run mode projects forwardingRuleToEntry from the shared CAI graph.
		{
			desc:     "forwarding rule projection",
			task:     caiForwardingRuleDiscoveryTask,
			taskMode: inspectioncore.TaskModeRun,
			want:     cloudlb.ResourceIdentityMap{"fr-1": gwID},
		},
		// Run mode projects urlMapToEntry from the shared CAI graph.
		{
			desc:     "url map projection",
			task:     caiURLMapDiscoveryTask,
			taskMode: inspectioncore.TaskModeRun,
			want:     cloudlb.ResourceIdentityMap{"um-1": gwID},
		},
		// Run mode projects targetProxyToEntry from the shared CAI graph.
		{
			desc:     "target proxy projection",
			task:     caiTargetProxyDiscoveryTask,
			taskMode: inspectioncore.TaskModeRun,
			want:     cloudlb.ResourceIdentityMap{"tp-1": gwID},
		},
		// Run mode projects negToService from the shared CAI graph.
		{
			desc:     "neg to service projection",
			task:     caiNEGToServiceDiscoveryTask,
			taskMode: inspectioncore.TaskModeRun,
			want:     cloudlb.ResourceIdentityMap{"neg-1": svcID},
		},
		// Run mode projects backendServiceToService from the shared CAI graph.
		{
			desc:     "backend service to service projection",
			task:     caiBackendServiceToServiceDiscoveryTask,
			taskMode: inspectioncore.TaskModeRun,
			want:     cloudlb.ResourceIdentityMap{"bs-1": svcID},
		},
	}

	for _, tc := range mapCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, tc.task, tc.taskMode, map[string]any{},
				tasktest.Given(caiLBGraphTaskID.Ref(), graph),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("%s diff (-want +got):\n%s", tc.desc, diff)
			}
		})
	}

	// NEGToBackendService projection returns negToBackendService in Run mode and nil in DryRun mode.
	t.Run("neg to backend service projection", func(t *testing.T) {
		ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
		got, _, err := inspectiontest.Run(t, ctx, caiNEGToBackendServiceDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
			tasktest.Given(caiLBGraphTaskID.Ref(), graph),
		)
		if err != nil {
			t.Fatalf("inspectiontest.Run() failed: %v", err)
		}
		want := k8scommon.NEGToBackendServiceMap{"neg-1": "bs-1"}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("caiNEGToBackendServiceDiscoveryTask diff (-want +got):\n%s", diff)
		}
	})

	// VIP lease projection returns the graph's IPLeaseHistory in Run mode.
	t.Run("vip lease projection", func(t *testing.T) {
		ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
		got, _, err := inspectiontest.Run(t, ctx, caiLBVIPDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
			tasktest.Given(caiLBGraphTaskID.Ref(), graph),
		)
		if err != nil {
			t.Fatalf("inspectiontest.Run() failed: %v", err)
		}
		lease, err := got.GetResourceLeaseHolderAt("203.0.113.10", leaseTime)
		if err != nil {
			t.Fatalf("GetResourceLeaseHolderAt() failed: %v", err)
		}
		if diff := cmp.Diff(gwID, lease.Holder); diff != "" {
			t.Errorf("vip lease holder diff (-want +got):\n%s", diff)
		}
	})
}

func TestDiscoverCAILBGraph_GracefulDegradation(t *testing.T) {
	cluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "test-project",
		ClusterName: "test-cluster",
		Location:    "us-central1",
	}
	startTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	endTime := startTime.Add(time.Hour)

	testCases := []struct {
		desc             string
		fetcher          *fakeCAIFetcher
		wantSearchCalls  int
		wantHistoryCalls int
	}{
		// SearchResources permission error degrades gracefully to an empty graph without calling history.
		{
			desc: "SearchResources error returns empty graph",
			fetcher: &fakeCAIFetcher{
				searchErr: errors.New("permission denied"),
			},
			wantSearchCalls:  1,
			wantHistoryCalls: 0,
		},
		// Empty SearchResources result returns an empty graph without calling BatchGetAssetsHistory.
		{
			desc: "no matching assets skips BatchGetAssetsHistory",
			fetcher: &fakeCAIFetcher{
				searchResults: []*assetpb.ResourceSearchResult{nil, {Name: ""}},
			},
			wantSearchCalls:  1,
			wantHistoryCalls: 0,
		},
		// BatchGetAssetsHistory error degrades gracefully to an empty graph.
		{
			desc: "BatchGetAssetsHistory error returns empty graph",
			fetcher: &fakeCAIFetcher{
				searchResults: []*assetpb.ResourceSearchResult{
					{Name: "//compute.googleapis.com/projects/test-project/global/urlMaps/um-1"},
				},
				historyErr: errors.New("history export denied"),
			},
			wantSearchCalls:  1,
			wantHistoryCalls: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			got := discoverCAILBGraph(t.Context(), tc.fetcher, cluster, startTime, endTime)
			assertEmptyCAIResolvedGraph(t, got)
			if tc.fetcher.searchCalls != tc.wantSearchCalls {
				t.Errorf("searchCalls = %d, want %d", tc.fetcher.searchCalls, tc.wantSearchCalls)
			}
			if tc.fetcher.historyCalls != tc.wantHistoryCalls {
				t.Errorf("historyCalls = %d, want %d", tc.fetcher.historyCalls, tc.wantHistoryCalls)
			}
		})
	}
}

func TestDiscoverCAILBGraph_GraphResolution(t *testing.T) {
	cluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "test-project",
		ClusterName: "test-cluster",
		Location:    "us-central1",
	}
	startTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	endTime := startTime.Add(time.Hour)
	earlierWindow := startTime.Add(-15 * time.Minute)
	laterWindow := startTime.Add(20 * time.Minute)

	gwID := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "my-gateway"}
	ingID := &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: "app-ns", Name: "my-ingress"}
	gwSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "my-service"}
	l4SvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "l4-service"}
	rbsDescSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "rbs-desc-svc"}
	rbsGKENetSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "rbs-gkenet-svc"}
	rbsPathSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "rbs-path-svc"}
	standaloneSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "standalone-svc"}
	legacySvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "legacy-svc"}

	testCases := []struct {
		desc             string
		searchResults    []*assetpb.ResourceSearchResult
		wantHistoryNames []string
		buildAssets      func(t *testing.T) []*assetpb.TemporalAsset
		wantMaps         wantCAIResolvedMaps
		wantVIPLeases    []wantVIPLease
		wantNoVIPs       []string
	}{
		// Gateway UrlMap, BackendService, Zonal NEG, TargetProxy, and ForwardingRule resolve while another cluster's resources and malformed entries are excluded.
		{
			desc: "gateway graph resolution filters out other cluster resources",
			searchResults: []*assetpb.ResourceSearchResult{
				{Name: "//compute.googleapis.com/projects/test-project/regions/us-central1/urlMaps/gkegw1-xxxx-default-my-gateway-abcd1234"},
				{Name: "//compute.googleapis.com/projects/test-project/regions/us-central1/urlMaps/gkegw1-xxxx-default-my-gateway-abcd1234"},
				{Name: "//compute.googleapis.com/projects/test-project/regions/us-central1/urlMaps/gkegw1-yyyy-default-other-gw"},
			},
			wantHistoryNames: []string{
				"//compute.googleapis.com/projects/test-project/regions/us-central1/urlMaps/gkegw1-xxxx-default-my-gateway-abcd1234",
				"//compute.googleapis.com/projects/test-project/regions/us-central1/urlMaps/gkegw1-yyyy-default-other-gw",
			},
			buildAssets: func(t *testing.T) []*assetpb.TemporalAsset {
				return []*assetpb.TemporalAsset{
					nil,
					{Asset: &assetpb.Asset{Name: "//compute.googleapis.com/projects/test-project/global/urlMaps/empty-no-data", AssetType: caiAssetTypeURLMap}},
					newTestTemporalAsset(t, caiAssetTypeURLMap, "invalid-single-segment", map[string]any{
						"description": `{"k8sResource":"/namespaces/default/gateways/no-name"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "/empty-resource-type", map[string]any{
						"description": `{"k8sResource":"/namespaces/default/gateways/no-type"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/regions/us-central1/urlMaps/gkegw1-xxxx-default-my-gateway-abcd1234", map[string]any{
						"name":           "gkegw1-xxxx-default-my-gateway-abcd1234",
						"description":    `{"k8sResource":"/namespaces/default/gateways/my-gateway","k8sCluster":"/projects/123456/locations/us-central1/clusters/test-cluster"}`,
						"defaultService": "backendServices/bs-default",
						"pathMatchers": []any{
							map[string]any{
								"routeRules": []any{
									map[string]any{
										"routeAction": map[string]any{
											"weightedBackendServices": []any{
												map[string]any{
													"backendService": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/backendServices/bs-gw-app",
												},
											},
										},
									},
								},
							},
						},
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/regions/us-central1/urlMaps/gkegw1-yyyy-default-other-gw", map[string]any{
						"name":           "gkegw1-yyyy-default-other-gw",
						"description":    `{"k8sResource":"/namespaces/default/gateways/other-gw","k8sCluster":"/projects/123456/locations/us-central1/clusters/other-cluster"}`,
						"defaultService": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/backendServices/bs-other-cluster",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/global/urlMaps/manual-non-k8s-um", map[string]any{
						"name":        "manual-non-k8s-um",
						"description": "manual production url map",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/global/urlMaps/bad-paths-um", map[string]any{
						"name":        "bad-paths-um",
						"description": `{"k8sResource":"/other/default/gateways/wrong-prefix"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/global/urlMaps/unsupported-kind-um", map[string]any{
						"name":        "unsupported-kind-um",
						"description": `{"k8sResource":"/namespaces/default/deployments/unsupported"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/global/urlMaps/bad-ingress-ns-um", map[string]any{
						"name":        "bad-ingress-ns-um",
						"description": `{"kubernetes.io/ingress-name":"/missing-ns"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/global/urlMaps/bad-ingress-name-um", map[string]any{
						"name":        "bad-ingress-name-um",
						"description": `{"kubernetes.io/ingress-name":"missing-name/"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/global/urlMaps/k8s2-um-ing", map[string]any{
						"name": "k8s2-um-ing",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeTargetHTTPProxy, "//compute.googleapis.com/projects/test-project/global/targetHttpProxies/k8s2-tp-ing", map[string]any{
						"name":        "k8s2-tp-ing",
						"description": `{"kubernetes.io/ingress-name": "app-ns/my-ingress"}`,
						"urlMap":      "https://www.googleapis.com/compute/v1/projects/test-project/global/urlMaps/k8s2-um-ing",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeTargetHTTPProxy, "//compute.googleapis.com/projects/test-project/regions/us-central1/targetHttpProxies/gkegw1-tp-from-um", map[string]any{
						"name":   "gkegw1-tp-from-um",
						"urlMap": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/urlMaps/gkegw1-xxxx-default-my-gateway-abcd1234",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeTargetTCPProxy, "//compute.googleapis.com/projects/test-project/regions/us-central1/targetTcpProxies/gkegw1-tp-tcp-desc", map[string]any{
						"name":        "gkegw1-tp-tcp-desc",
						"description": `{"k8sResource":"/namespaces/default/gateways/my-gateway","k8sCluster":"/projects/123456/locations/us-central1/clusters/test-cluster"}`,
						"service":     "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/backendServices/bs-gw-app",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/global/urlMaps/um-other-via-tp", map[string]any{
						"name":           "um-other-via-tp",
						"defaultService": "https://www.googleapis.com/compute/v1/projects/test-project/global/backendServices/bs-other-via-tp",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/global/backendServices/bs-other-via-tp", map[string]any{
						"name":        "bs-other-via-tp",
						"description": `{"kubernetes.io/service-name":"default/other-svc"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeTargetHTTPProxy, "//compute.googleapis.com/projects/test-project/global/targetHttpProxies/tp-other-cluster", map[string]any{
						"name":        "tp-other-cluster",
						"description": `{"k8sResource":"/namespaces/default/gateways/other-gw","k8sCluster":"/projects/123456/locations/us-central1/clusters/other-cluster"}`,
						"urlMap":      "https://www.googleapis.com/compute/v1/projects/test-project/global/urlMaps/um-other-via-tp",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeTargetHTTPProxy, "//compute.googleapis.com/projects/test-project/regions/us-central1/targetHttpProxies/tp-linked-to-excluded-um", map[string]any{
						"name":        "tp-linked-to-excluded-um",
						"description": `{"kubernetes.io/ingress-name":"app-ns/should-exclude"}`,
						"urlMap":      "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/urlMaps/gkegw1-yyyy-default-other-gw",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeTargetTCPProxy, "//compute.googleapis.com/projects/test-project/global/targetTcpProxies/tp-tcp-other-cluster", map[string]any{
						"name":        "tp-tcp-other-cluster",
						"description": `{"k8sResource":"/namespaces/default/gateways/other-gw","k8sCluster":"/projects/123456/locations/us-central1/clusters/other-cluster"}`,
						"service":     "https://www.googleapis.com/compute/v1/projects/test-project/global/backendServices/bs-tcp-other-cluster",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/global/backendServices/bs-tcp-other-cluster", map[string]any{
						"name":        "bs-tcp-other-cluster",
						"description": `{"kubernetes.io/service-name":"default/other-tcp-svc"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/k8s1-abcd1234-default-my-service-80-12345678", map[string]any{
						"name":        "k8s1-abcd1234-default-my-service-80-12345678",
						"description": `{"cluster-uid":"uid-cluster-a","namespace":"default","service-name":"my-service","port":"80"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-missing-svc", map[string]any{
						"name":        "neg-missing-svc",
						"description": `{"namespace":"default"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-missing-ns", map[string]any{
						"name":        "neg-missing-ns",
						"description": `{"service-name":"orphan-svc"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/k8s1-other-sibling-neg", map[string]any{
						"name":        "k8s1-other-sibling-neg",
						"description": `{"cluster-uid":"uid-cluster-b","namespace":"default","service-name":"other-sibling","port":"80"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/k8s1-other-neg", map[string]any{
						"name":        "k8s1-other-neg",
						"description": `{"cluster-uid":"uid-cluster-b","namespace":"default","service-name":"other-svc","port":"80"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-gw-app", map[string]any{
						"name": "bs-gw-app",
						"backends": []any{
							map[string]any{
								"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/instanceGroups/ig-ignored",
							},
							map[string]any{
								"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/networkEndpointGroups/k8s1-other-sibling-neg",
							},
							map[string]any{
								"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/networkEndpointGroups/k8s1-abcd1234-default-my-service-80-12345678",
							},
						},
						"usedBy": []any{
							map[string]any{
								"reference": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetHttpsProxies/gkegw1-tp-https",
							},
							map[string]any{
								"reference": "https://www.googleapis.com/compute/v1/projects/test-project/global/targetHttpProxies/tp-other-cluster",
							},
							map[string]any{
								"reference": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetHttpProxies/tp-linked-to-excluded-um",
							},
						},
					}, false),
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-via-usedby", map[string]any{
						"name": "bs-via-usedby",
						"usedBy": []any{
							map[string]any{
								"reference": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/urlMaps/um-unmatched",
							},
							map[string]any{
								"reference": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetHttpProxies/gkegw1-tp-http",
							},
							map[string]any{
								"reference": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/urlMaps/gkegw1-xxxx-default-my-gateway-abcd1234",
							},
						},
					}, false),
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-orphan", map[string]any{
						"name": "bs-orphan",
						"usedBy": []any{
							map[string]any{
								"reference": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetHttpProxies/tp-orphan",
							},
						},
					}, false),
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-other-cluster", map[string]any{
						"name":        "bs-other-cluster",
						"description": `{"kubernetes.io/service-name":"default/other-svc"}`,
						"backends": []any{
							map[string]any{
								"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/networkEndpointGroups/k8s1-other-neg",
							},
						},
					}, false),
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-direct-other-cluster", map[string]any{
						"name":        "bs-direct-other-cluster",
						"description": `{"kubernetes.io/service-name":"default/other-svc","k8sCluster":"/projects/123456/locations/us-central1/clusters/other-cluster"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeGlobalForwardingRule, "//compute.googleapis.com/projects/test-project/global/forwardingRules/k8s2-gfr-ing", map[string]any{
						"name":      "k8s2-gfr-ing",
						"IPAddress": "203.0.113.15",
						"target":    "https://www.googleapis.com/compute/v1/projects/test-project/global/targetHttpProxies/k8s2-tp-ing",
					}, false),
					newTestTemporalAssetWithWindow(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/gkegw1-fr-https", map[string]any{
						"name":      "gkegw1-fr-https",
						"IPAddress": "203.0.113.10",
						"target":    "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetHttpsProxies/gkegw1-tp-https",
					}, false, &earlierWindow),
					newTestTemporalAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/gkegw1-fr-default-bs", map[string]any{
						"name":           "gkegw1-fr-default-bs",
						"IPAddress":      "203.0.113.11",
						"backendService": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/backendServices/bs-default",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-other-cluster", map[string]any{
						"name":        "fr-other-cluster",
						"description": `{"k8sResource":"/namespaces/default/gateways/other-gw","k8sCluster":"/projects/123456/locations/us-central1/clusters/other-cluster"}`,
						"IPAddress":   "203.0.113.12",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-unknown-proxy", map[string]any{
						"name":      "fr-unknown-proxy",
						"IPAddress": "203.0.113.13",
						"target":    "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetHttpsProxies/tp-unknown",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-target-instance", map[string]any{
						"name":      "fr-target-instance",
						"IPAddress": "203.0.113.14",
						"target":    "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/targetInstances/gkegw1-tp-https",
					}, false),
				}
			},
			wantMaps: wantCAIResolvedMaps{
				forwardingRuleToEntry: cloudlb.ResourceIdentityMap{
					"gkegw1-fr-https":      gwID,
					"gkegw1-fr-default-bs": gwID,
					"k8s2-gfr-ing":         ingID,
				},
				urlMapToEntry: cloudlb.ResourceIdentityMap{
					"gkegw1-xxxx-default-my-gateway-abcd1234": gwID,
					"k8s2-um-ing": ingID,
				},
				targetProxyToEntry: cloudlb.ResourceIdentityMap{
					"gkegw1-tp-https":    gwID,
					"gkegw1-tp-http":     gwID,
					"gkegw1-tp-from-um":  gwID,
					"gkegw1-tp-tcp-desc": gwID,
					"k8s2-tp-ing":        ingID,
				},
				negToService: cloudlb.ResourceIdentityMap{
					"k8s1-abcd1234-default-my-service-80-12345678": gwSvcID,
				},
				negToBackendService: k8scommon.NEGToBackendServiceMap{
					"k8s1-abcd1234-default-my-service-80-12345678": "bs-gw-app",
				},
				backendServiceToService: cloudlb.ResourceIdentityMap{
					"bs-gw-app": gwSvcID,
				},
			},
			wantVIPLeases: []wantVIPLease{
				{ip: "203.0.113.10", at: earlierWindow, wantStart: earlierWindow, holder: gwID},
				{ip: "203.0.113.11", at: startTime, wantStart: startTime, holder: gwID},
				{ip: "203.0.113.15", at: startTime, wantStart: startTime, holder: ingID},
			},
			wantNoVIPs: []string{"203.0.113.12", "203.0.113.13", "203.0.113.14"},
		},
		// L4 RBS ForwardingRule -> BackendService -> NEG and description-based BackendServices resolve Service, NEG->BackendService, and VIP leases.
		{
			desc: "L4 RBS ForwardingRule to BackendService to NEG and VIP",
			searchResults: []*assetpb.ResourceSearchResult{
				{Name: "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-l4-rbs"},
			},
			wantHistoryNames: []string{
				"//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-l4-rbs",
			},
			buildAssets: func(t *testing.T) []*assetpb.TemporalAsset {
				return []*assetpb.TemporalAsset{
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-l4-rbs", map[string]any{
						"name":        "neg-l4-rbs",
						"description": `{"cluster-uid":"uid-cluster-a","namespace":"app-ns","service-name":"l4-service","port":"80"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeRegionBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-l4-rbs", map[string]any{
						"name": "bs-l4-rbs",
						"backends": []any{
							map[string]any{
								"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-unknown",
							},
							map[string]any{
								"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-l4-rbs",
							},
						},
					}, false),
					newTestTemporalAsset(t, caiAssetTypeRegionBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-l4-desc", map[string]any{
						"name":        "bs-l4-desc",
						"description": `{"kubernetes.io/service-name":"app-ns/rbs-desc-svc"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeRegionBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-l4-gkenet", map[string]any{
						"name":        "bs-l4-gkenet",
						"description": `{"networking.gke.io/service-name":"app-ns/rbs-gkenet-svc","networking.gke.io/api-version":"ga"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-l4-k8spath", map[string]any{
						"name":        "bs-l4-k8spath",
						"description": `{"k8sResource":"/namespaces/app-ns/services/rbs-path-svc"}`,
					}, false),
					newTestTemporalAssetWithWindow(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-l4-rbs", map[string]any{
						"name":           "fr-l4-rbs",
						"IPAddress":      "198.51.100.1",
						"backendService": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/backendServices/bs-l4-rbs",
					}, false, &laterWindow),
					newTestTemporalAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-l4-gkenet", map[string]any{
						"name":        "fr-l4-gkenet",
						"description": `{"networking.gke.io/service-name":"app-ns/rbs-gkenet-svc","networking.gke.io/api-version":"ga"}`,
						"IPAddress":   "198.51.100.2",
					}, false),
				}
			},
			wantMaps: wantCAIResolvedMaps{
				forwardingRuleToEntry: cloudlb.ResourceIdentityMap{
					"fr-l4-rbs":    l4SvcID,
					"fr-l4-gkenet": rbsGKENetSvcID,
				},
				urlMapToEntry:      cloudlb.ResourceIdentityMap{},
				targetProxyToEntry: cloudlb.ResourceIdentityMap{},
				negToService: cloudlb.ResourceIdentityMap{
					"neg-l4-rbs": l4SvcID,
				},
				negToBackendService: k8scommon.NEGToBackendServiceMap{
					"neg-unknown": "bs-l4-rbs",
					"neg-l4-rbs":  "bs-l4-rbs",
				},
				backendServiceToService: cloudlb.ResourceIdentityMap{
					"bs-l4-rbs":     l4SvcID,
					"bs-l4-desc":    rbsDescSvcID,
					"bs-l4-gkenet":  rbsGKENetSvcID,
					"bs-l4-k8spath": rbsPathSvcID,
				},
			},
			wantVIPLeases: []wantVIPLease{
				{ip: "198.51.100.1", at: laterWindow, wantStart: laterWindow, holder: l4SvcID},
				{ip: "198.51.100.2", at: startTime, wantStart: startTime, holder: rbsGKENetSvcID},
			},
		},
		// Standalone NEG attached to a BackendService resolves NEGToService, NEGToBackendService, and BackendServiceToService without a UrlMap.
		{
			desc: "standalone NEG BackendService resolution",
			searchResults: []*assetpb.ResourceSearchResult{
				{Name: "//compute.googleapis.com/projects/test-project/global/backendServices/bs-standalone"},
			},
			wantHistoryNames: []string{
				"//compute.googleapis.com/projects/test-project/global/backendServices/bs-standalone",
			},
			buildAssets: func(t *testing.T) []*assetpb.TemporalAsset {
				return []*assetpb.TemporalAsset{
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-standalone", map[string]any{
						"name":        "neg-standalone",
						"description": `{"cluster-uid":"uid-cluster-a","namespace":"default","service-name":"standalone-svc","port":"8080"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-standalone-regional", map[string]any{
						"name":        "neg-standalone-regional",
						"description": `{"cluster-uid":"uid-cluster-a","namespace":"default","service-name":"standalone-svc","port":"8080"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-other-standalone", map[string]any{
						"name":        "neg-other-standalone",
						"description": `{"k8sCluster":"/projects/123456/locations/us-central1/clusters/different-cluster","namespace":"default","service-name":"other-svc","port":"8080"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/global/backendServices/bs-standalone", map[string]any{
						"name": "bs-standalone",
						"backends": []any{
							map[string]any{
								"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-standalone",
							},
						},
						"usedBy": []any{
							map[string]any{
								"reference": "https://www.googleapis.com/compute/v1/projects/test-project/global/targetTcpProxies/tp-tcp-standalone",
							},
						},
					}, false),
					newTestTemporalAsset(t, caiAssetTypeRegionBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-standalone-regional", map[string]any{
						"name": "bs-standalone-regional",
						"backends": []any{
							map[string]any{
								"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-standalone-regional",
							},
						},
					}, false),
					newTestTemporalAsset(t, caiAssetTypeTargetTCPProxy, "//compute.googleapis.com/projects/test-project/regions/us-central1/targetTcpProxies/tp-tcp-standalone-regional", map[string]any{
						"name":    "tp-tcp-standalone-regional",
						"service": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/backendServices/bs-standalone-regional",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeTargetTCPProxy, "//compute.googleapis.com/projects/test-project/regions/us-central1/targetTcpProxies/tp-tcp-orphan", map[string]any{
						"name":    "tp-tcp-orphan",
						"service": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/backendServices/bs-unknown",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-standalone-regional", map[string]any{
						"name":      "fr-standalone-regional",
						"IPAddress": "198.51.100.40",
						"target":    "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetTcpProxies/tp-tcp-standalone-regional",
					}, false),
				}
			},
			wantMaps: wantCAIResolvedMaps{
				forwardingRuleToEntry: cloudlb.ResourceIdentityMap{
					"fr-standalone-regional": standaloneSvcID,
				},
				urlMapToEntry: cloudlb.ResourceIdentityMap{},
				targetProxyToEntry: cloudlb.ResourceIdentityMap{
					"tp-tcp-standalone":          standaloneSvcID,
					"tp-tcp-standalone-regional": standaloneSvcID,
				},
				negToService: cloudlb.ResourceIdentityMap{
					"neg-standalone":          standaloneSvcID,
					"neg-standalone-regional": standaloneSvcID,
				},
				negToBackendService: k8scommon.NEGToBackendServiceMap{
					"neg-standalone":          "bs-standalone",
					"neg-standalone-regional": "bs-standalone-regional",
				},
				backendServiceToService: cloudlb.ResourceIdentityMap{
					"bs-standalone":          standaloneSvcID,
					"bs-standalone-regional": standaloneSvcID,
				},
			},
			wantVIPLeases: []wantVIPLease{
				{ip: "198.51.100.40", at: startTime, wantStart: startTime, holder: standaloneSvcID},
			},
		},
		// Legacy TargetPool with kubernetes.io/service-name links its ForwardingRule and VIP lease to the Service.
		{
			desc: "legacy TargetPool and ForwardingRule resolution",
			searchResults: []*assetpb.ResourceSearchResult{
				{Name: "//compute.googleapis.com/projects/test-project/regions/us-central1/targetPools/tp-legacy"},
			},
			wantHistoryNames: []string{
				"//compute.googleapis.com/projects/test-project/regions/us-central1/targetPools/tp-legacy",
			},
			buildAssets: func(t *testing.T) []*assetpb.TemporalAsset {
				return []*assetpb.TemporalAsset{
					newTestTemporalAsset(t, caiAssetTypeTargetPool, "//compute.googleapis.com/projects/test-project/regions/us-central1/targetPools/tp-legacy", map[string]any{
						"name":        "tp-legacy",
						"description": `{"kubernetes.io/service-name":"default/legacy-svc"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeTargetPool, "//compute.googleapis.com/projects/test-project/regions/us-central1/targetPools/tp-other", map[string]any{
						"name":        "tp-other",
						"description": `{"kubernetes.io/service-name":"default/other-svc","k8sCluster":"/projects/123456/locations/us-central1/clusters/other-cluster"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-legacy", map[string]any{
						"name":      "fr-legacy",
						"IPAddress": "203.0.113.30",
						"target":    "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetPools/tp-legacy",
					}, false),
					newTestTemporalAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-other", map[string]any{
						"name":      "fr-other",
						"IPAddress": "203.0.113.31",
						"target":    "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetPools/tp-other",
					}, false),
				}
			},
			wantMaps: wantCAIResolvedMaps{
				forwardingRuleToEntry: cloudlb.ResourceIdentityMap{
					"fr-legacy": legacySvcID,
				},
				urlMapToEntry:           cloudlb.ResourceIdentityMap{},
				targetProxyToEntry:      cloudlb.ResourceIdentityMap{},
				negToService:            cloudlb.ResourceIdentityMap{},
				negToBackendService:     k8scommon.NEGToBackendServiceMap{},
				backendServiceToService: cloudlb.ResourceIdentityMap{},
			},
			wantVIPLeases: []wantVIPLease{
				{ip: "203.0.113.30", at: startTime, wantStart: startTime, holder: legacySvcID},
			},
			wantNoVIPs: []string{"203.0.113.31"},
		},
		// Deleted historical snapshots carrying PriorAsset within [startTime, endTime] resolve Ingress UrlMap, ForwardingRule, and VIP lease cleanly.
		{
			desc: "deleted historical snapshots still resolve via PriorAsset",
			searchResults: []*assetpb.ResourceSearchResult{
				{Name: "//compute.googleapis.com/projects/test-project/global/urlMaps/k8s-um-deleted"},
			},
			wantHistoryNames: []string{
				"//compute.googleapis.com/projects/test-project/global/urlMaps/k8s-um-deleted",
			},
			buildAssets: func(t *testing.T) []*assetpb.TemporalAsset {
				return []*assetpb.TemporalAsset{
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/global/urlMaps/k8s-um-deleted", map[string]any{
						"description": `{"kubernetes.io/ingress-name":"app-ns/my-ingress"}`,
					}, true),
					newTestTemporalAsset(t, caiAssetTypeGlobalForwardingRule, "//compute.googleapis.com/projects/test-project/global/forwardingRules/k8s-fr-deleted", map[string]any{
						"description": `{"k8sResource":"/namespaces/app-ns/ingresses/my-ingress","k8sCluster":"/projects/123456/zones/us-central1/clusters/test-cluster"}`,
						"IPAddress":   "198.51.100.99",
					}, true),
				}
			},
			wantMaps: wantCAIResolvedMaps{
				forwardingRuleToEntry: cloudlb.ResourceIdentityMap{
					"k8s-fr-deleted": ingID,
				},
				urlMapToEntry: cloudlb.ResourceIdentityMap{
					"k8s-um-deleted": ingID,
				},
				targetProxyToEntry:      cloudlb.ResourceIdentityMap{},
				negToService:            cloudlb.ResourceIdentityMap{},
				negToBackendService:     k8scommon.NEGToBackendServiceMap{},
				backendServiceToService: cloudlb.ResourceIdentityMap{},
			},
			wantVIPLeases: []wantVIPLease{
				{ip: "198.51.100.99", at: startTime, wantStart: startTime, holder: ingID},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			fetcher := &fakeCAIFetcher{
				searchResults: tc.searchResults,
				historyAssets: tc.buildAssets(t),
			}
			got := discoverCAILBGraph(t.Context(), fetcher, cluster, startTime, endTime)
			gotMaps := wantCAIResolvedMaps{
				forwardingRuleToEntry:   got.forwardingRuleToEntry,
				urlMapToEntry:           got.urlMapToEntry,
				targetProxyToEntry:      got.targetProxyToEntry,
				negToService:            got.negToService,
				negToBackendService:     got.negToBackendService,
				backendServiceToService: got.backendServiceToService,
			}
			if diff := cmp.Diff(tc.wantMaps, gotMaps, cmp.AllowUnexported(wantCAIResolvedMaps{})); diff != "" {
				t.Errorf("discoverCAILBGraph() maps diff (-want +got):\n%s", diff)
			}
			assertCAIVIPLeases(t, got.vipLeases, tc.wantVIPLeases, tc.wantNoVIPs, startTime)
			assertCAIFetcherRequests(t, fetcher, tc.wantHistoryNames, startTime, endTime)
		})
	}
}

func assertCAIVIPLeases(t *testing.T, leases k8saudit.IPLeaseHistory, wantLeases []wantVIPLease, wantNoVIPs []string, fallbackTime time.Time) {
	t.Helper()
	for _, want := range wantLeases {
		lease, err := leases.GetResourceLeaseHolderAt(want.ip, want.at)
		if err != nil {
			t.Fatalf("GetResourceLeaseHolderAt(%q, %v) unexpected error: %v", want.ip, want.at, err)
		}
		if !lease.StartAt.Equal(want.wantStart) {
			t.Errorf("GetResourceLeaseHolderAt(%q).StartAt = %v, want %v", want.ip, lease.StartAt, want.wantStart)
		}
		if diff := cmp.Diff(want.holder, lease.Holder); diff != "" {
			t.Errorf("GetResourceLeaseHolderAt(%q).Holder diff (-want +got):\n%s", want.ip, diff)
		}
	}
	for _, ip := range wantNoVIPs {
		if lease, err := leases.GetResourceLeaseHolderAt(ip, fallbackTime); err == nil {
			t.Errorf("GetResourceLeaseHolderAt(%q) = %+v, want error (not leased)", ip, lease)
		}
	}
}

func assertCAIFetcherRequests(t *testing.T, fetcher *fakeCAIFetcher, wantHistoryNames []string, startTime, endTime time.Time) {
	t.Helper()
	if fetcher.lastSearchScope != "projects/test-project" {
		t.Errorf("lastSearchScope = %q, want %q", fetcher.lastSearchScope, "projects/test-project")
	}
	if diff := cmp.Diff(caiLBAssetTypes, fetcher.lastAssetTypes); diff != "" {
		t.Errorf("lastAssetTypes diff (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantHistoryNames, fetcher.lastHistoryNames); diff != "" {
		t.Errorf("lastHistoryNames diff (-want +got):\n%s", diff)
	}
	wantWindow := &assetpb.TimeWindow{
		StartTime: timestamppb.New(startTime),
		EndTime:   timestamppb.New(endTime),
	}
	if !fetcher.lastTimeWindow.GetStartTime().AsTime().Equal(wantWindow.GetStartTime().AsTime()) {
		t.Errorf("TimeWindow.StartTime = %v, want %v", fetcher.lastTimeWindow.GetStartTime().AsTime(), wantWindow.GetStartTime().AsTime())
	}
	if !fetcher.lastTimeWindow.GetEndTime().AsTime().Equal(wantWindow.GetEndTime().AsTime()) {
		t.Errorf("TimeWindow.EndTime = %v, want %v", fetcher.lastTimeWindow.GetEndTime().AsTime(), wantWindow.GetEndTime().AsTime())
	}
}
