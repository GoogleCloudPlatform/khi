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

func newTestTemporalAsset(t *testing.T, assetType, assetName string, data map[string]any, deleted bool) *assetpb.TemporalAsset {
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
	if deleted {
		return &assetpb.TemporalAsset{
			Deleted: true,
			Asset: &assetpb.Asset{
				Name:      assetName,
				AssetType: assetType,
			},
			PriorAsset: asset,
		}
	}
	return &assetpb.TemporalAsset{
		Deleted: false,
		Asset:   asset,
	}
}

func TestCAILBTopologyDiscoveryTask_SkipsCAI(t *testing.T) {
	startTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	endTime := startTime.Add(time.Hour)

	testCases := []struct {
		desc     string
		taskMode inspectioncore.InspectionTaskModeType
		cluster  k8scommon.GoogleCloudClusterIdentity
	}{
		// DryRun mode returns an empty LBTopology without constructing a CAI client or issuing RPCs.
		{
			desc:     "dry run skips CAI",
			taskMode: inspectioncore.TaskModeDryRun,
			cluster: k8scommon.GoogleCloudClusterIdentity{
				ProjectID:   "test-project",
				ClusterName: "test-cluster",
				Location:    "us-central1",
			},
		},
		// Incomplete cluster identity skips CAI in Run mode and returns an empty LBTopology.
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
			got, _, err := inspectiontest.Run(t, ctx, caiLBTopologyDiscoveryTask, tc.taskMode, map[string]any{},
				tasktest.Given(cloudlb.ClusterIdentityTaskID.Ref(), tc.cluster),
				tasktest.Given(gcpcommon.APIClientFactoryTaskID.Ref(), (*googlecloud.ClientFactory)(nil)),
				tasktest.Given(gcpcommon.APIClientCallOptionsInjectorTaskID.Ref(), (*googlecloud.CallOptionInjector)(nil)),
				tasktest.Given(gcpcommon.InputStartTimeTaskID.Ref(), startTime),
				tasktest.Given(gcpcommon.InputEndTimeTaskID.Ref(), endTime),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(cloudlb.NewLBTopology(), got); diff != "" {
				t.Errorf("caiLBTopologyDiscoveryTask diff (-want +got):\n%s", diff)
			}
		})
	}
}

func TestDiscoverCAILBTopology_GracefulDegradation(t *testing.T) {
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
		// SearchResources permission error degrades gracefully to an empty topology without calling history.
		{
			desc: "SearchResources error returns empty topology",
			fetcher: &fakeCAIFetcher{
				searchErr: errors.New("permission denied"),
			},
			wantSearchCalls:  1,
			wantHistoryCalls: 0,
		},
		// Empty SearchResources result returns an empty topology without calling BatchGetAssetsHistory.
		{
			desc: "no matching assets skips BatchGetAssetsHistory",
			fetcher: &fakeCAIFetcher{
				searchResults: []*assetpb.ResourceSearchResult{nil, {Name: ""}},
			},
			wantSearchCalls:  1,
			wantHistoryCalls: 0,
		},
		// BatchGetAssetsHistory error degrades gracefully to an empty topology.
		{
			desc: "BatchGetAssetsHistory error returns empty topology",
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
			got := discoverCAILBTopology(t.Context(), tc.fetcher, cluster, startTime, endTime)
			if diff := cmp.Diff(cloudlb.NewLBTopology(), got); diff != "" {
				t.Errorf("discoverCAILBTopology() diff (-want +got):\n%s", diff)
			}
			if tc.fetcher.searchCalls != tc.wantSearchCalls {
				t.Errorf("searchCalls = %d, want %d", tc.fetcher.searchCalls, tc.wantSearchCalls)
			}
			if tc.fetcher.historyCalls != tc.wantHistoryCalls {
				t.Errorf("historyCalls = %d, want %d", tc.fetcher.historyCalls, tc.wantHistoryCalls)
			}
		})
	}
}

func TestDiscoverCAILBTopology_GraphResolution(t *testing.T) {
	cluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "test-project",
		ClusterName: "test-cluster",
		Location:    "us-central1",
	}
	startTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	endTime := startTime.Add(time.Hour)

	gwID := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "my-gateway"}
	ingID := &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: "app-ns", Name: "my-ingress"}
	ingNoLocID := &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: "default", Name: "ing-noloc"}
	gwSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "my-service"}
	l4SvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "l4-service"}
	rbsDescSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "rbs-desc-svc"}
	rbsPathSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "rbs-path-svc"}
	standaloneSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "standalone-svc"}
	legacySvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "legacy-svc"}

	testCases := []struct {
		desc             string
		searchResults    []*assetpb.ResourceSearchResult
		wantHistoryNames []string
		buildAssets      func(t *testing.T) []*assetpb.TemporalAsset
		want             *cloudlb.LBTopology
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
						"description": `{"k8s.io/ingress-name":"/missing-ns"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/global/urlMaps/bad-ingress-name-um", map[string]any{
						"name":        "bad-ingress-name-um",
						"description": `{"k8s.io/ingress-name":"missing-name/"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/global/urlMaps/ing-noloc-um", map[string]any{
						"name":        "ing-noloc-um",
						"description": `{"k8s.io/ingress-name":"default/ing-noloc","k8s.io/cluster-name":"test-cluster"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeURLMap, "//compute.googleapis.com/projects/test-project/global/urlMaps/ing-wrongloc-um", map[string]any{
						"name":        "ing-wrongloc-um",
						"description": `{"k8s.io/ingress-name":"default/ing-wrongloc","k8s.io/cluster-name":"test-cluster","k8s.io/cluster-location":"europe-west1"}`,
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
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/k8s1-other-neg", map[string]any{
						"name":        "k8s1-other-neg",
						"description": `{"cluster-uid":"uid-cluster-b","namespace":"default","service-name":"other-svc","port":"80"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/k8s1-other-sibling-neg", map[string]any{
						"name":        "k8s1-other-sibling-neg",
						"description": `{"cluster-uid":"uid-cluster-b","namespace":"default","service-name":"other-sibling","port":"80"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-gw-app", map[string]any{
						"name": "bs-gw-app",
						"backends": []any{
							map[string]any{
								"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/instanceGroups/ig-ignored",
							},
							map[string]any{
								"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/networkEndpointGroups/k8s1-abcd1234-default-my-service-80-12345678",
							},
						},
						"usedBy": []any{
							map[string]any{
								"reference": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetHttpsProxies/gkegw1-tp-https",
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
						"description": `{"kubernetes.io/service-name":"default/other-svc","k8s.io/cluster-name":"other-cluster"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/gkegw1-fr-https", map[string]any{
						"name":      "gkegw1-fr-https",
						"IPAddress": "203.0.113.10",
						"target":    "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetHttpsProxies/gkegw1-tp-https",
					}, false),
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
			want: &cloudlb.LBTopology{
				ForwardingRuleToEntry: map[string]*k8saudit.ResourceIdentity{
					"gkegw1-fr-https":      gwID,
					"gkegw1-fr-default-bs": gwID,
				},
				URLMapToEntry: map[string]*k8saudit.ResourceIdentity{
					"gkegw1-xxxx-default-my-gateway-abcd1234": gwID,
					"ing-noloc-um": ingNoLocID,
				},
				TargetProxyToEntry: map[string]*k8saudit.ResourceIdentity{
					"gkegw1-tp-https": gwID,
					"gkegw1-tp-http":  gwID,
				},
				BackendServiceToService: map[string]*k8saudit.ResourceIdentity{
					"bs-gw-app": gwSvcID,
				},
				NEGToService: map[string]*k8saudit.ResourceIdentity{
					"k8s1-abcd1234-default-my-service-80-12345678": gwSvcID,
				},
				VIPToResource: map[string]*k8saudit.ResourceIdentity{
					"203.0.113.10": gwID,
					"203.0.113.11": gwID,
				},
			},
		},
		// L4 RBS ForwardingRule -> BackendService -> NEG and description-based BackendServices resolve Service and VIP.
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
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-l4-rbs", map[string]any{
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
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-l4-desc", map[string]any{
						"name":        "bs-l4-desc",
						"description": `{"kubernetes.io/service-name":"app-ns/rbs-desc-svc"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeBackendService, "//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-l4-k8spath", map[string]any{
						"name":        "bs-l4-k8spath",
						"description": `{"k8sResource":"/namespaces/app-ns/services/rbs-path-svc"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-l4-rbs", map[string]any{
						"name":           "fr-l4-rbs",
						"IPAddress":      "198.51.100.1",
						"backendService": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/backendServices/bs-l4-rbs",
					}, false),
				}
			},
			want: &cloudlb.LBTopology{
				ForwardingRuleToEntry: map[string]*k8saudit.ResourceIdentity{
					"fr-l4-rbs": l4SvcID,
				},
				URLMapToEntry:      map[string]*k8saudit.ResourceIdentity{},
				TargetProxyToEntry: map[string]*k8saudit.ResourceIdentity{},
				BackendServiceToService: map[string]*k8saudit.ResourceIdentity{
					"bs-l4-rbs":     l4SvcID,
					"bs-l4-desc":    rbsDescSvcID,
					"bs-l4-k8spath": rbsPathSvcID,
				},
				NEGToService: map[string]*k8saudit.ResourceIdentity{
					"neg-l4-rbs": l4SvcID,
				},
				VIPToResource: map[string]*k8saudit.ResourceIdentity{
					"198.51.100.1": l4SvcID,
				},
			},
		},
		// Standalone NEG attached to a BackendService resolves NEGToService and BackendServiceToService without a UrlMap.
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
						"description": `{"cluster-name":"test-cluster","cluster-location":"us-central1","namespace":"default","service-name":"standalone-svc","port":"8080"}`,
					}, false),
					newTestTemporalAsset(t, caiAssetTypeNetworkEndpointGroup, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-other-standalone", map[string]any{
						"name":        "neg-other-standalone",
						"description": `{"cluster-name":"different-cluster","cluster-location":"us-central1","namespace":"default","service-name":"other-svc","port":"8080"}`,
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
				}
			},
			want: &cloudlb.LBTopology{
				ForwardingRuleToEntry: map[string]*k8saudit.ResourceIdentity{},
				URLMapToEntry:         map[string]*k8saudit.ResourceIdentity{},
				TargetProxyToEntry: map[string]*k8saudit.ResourceIdentity{
					"tp-tcp-standalone": standaloneSvcID,
				},
				BackendServiceToService: map[string]*k8saudit.ResourceIdentity{
					"bs-standalone": standaloneSvcID,
				},
				NEGToService: map[string]*k8saudit.ResourceIdentity{
					"neg-standalone": standaloneSvcID,
				},
				VIPToResource: map[string]*k8saudit.ResourceIdentity{},
			},
		},
		// Legacy TargetPool with kubernetes.io/service-name links its ForwardingRule and VIP to the Service.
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
						"description": `{"kubernetes.io/service-name":"default/other-svc","k8s.io/cluster-name":"other-cluster"}`,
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
			want: &cloudlb.LBTopology{
				ForwardingRuleToEntry: map[string]*k8saudit.ResourceIdentity{
					"fr-legacy": legacySvcID,
				},
				URLMapToEntry:           map[string]*k8saudit.ResourceIdentity{},
				TargetProxyToEntry:      map[string]*k8saudit.ResourceIdentity{},
				BackendServiceToService: map[string]*k8saudit.ResourceIdentity{},
				NEGToService:            map[string]*k8saudit.ResourceIdentity{},
				VIPToResource: map[string]*k8saudit.ResourceIdentity{
					"203.0.113.30": legacySvcID,
				},
			},
		},
		// Deleted historical snapshots carrying PriorAsset within [startTime, endTime] resolve Ingress UrlMap and ForwardingRule cleanly.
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
						"description": `{"k8s.io/ingress-name":"app-ns/my-ingress","k8s.io/cluster-name":"test-cluster","k8s.io/cluster-location":"us-central1"}`,
					}, true),
					newTestTemporalAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/global/forwardingRules/k8s-fr-deleted", map[string]any{
						"description": `{"k8sResource":"/namespaces/app-ns/ingresses/my-ingress","k8sCluster":"/projects/123456/zones/us-central1/clusters/test-cluster"}`,
						"IPAddress":   "198.51.100.99",
					}, true),
				}
			},
			want: &cloudlb.LBTopology{
				ForwardingRuleToEntry: map[string]*k8saudit.ResourceIdentity{
					"k8s-fr-deleted": ingID,
				},
				URLMapToEntry: map[string]*k8saudit.ResourceIdentity{
					"k8s-um-deleted": ingID,
				},
				TargetProxyToEntry:      map[string]*k8saudit.ResourceIdentity{},
				BackendServiceToService: map[string]*k8saudit.ResourceIdentity{},
				NEGToService:            map[string]*k8saudit.ResourceIdentity{},
				VIPToResource: map[string]*k8saudit.ResourceIdentity{
					"198.51.100.99": ingID,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			fetcher := &fakeCAIFetcher{
				searchResults: tc.searchResults,
				historyAssets: tc.buildAssets(t),
			}
			got := discoverCAILBTopology(t.Context(), fetcher, cluster, startTime, endTime)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("discoverCAILBTopology() diff (-want +got):\n%s", diff)
			}
			if fetcher.lastSearchScope != "projects/test-project" {
				t.Errorf("lastSearchScope = %q, want %q", fetcher.lastSearchScope, "projects/test-project")
			}
			if diff := cmp.Diff(caiLBAssetTypes, fetcher.lastAssetTypes); diff != "" {
				t.Errorf("lastAssetTypes diff (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantHistoryNames, fetcher.lastHistoryNames); diff != "" {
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
		})
	}
}
