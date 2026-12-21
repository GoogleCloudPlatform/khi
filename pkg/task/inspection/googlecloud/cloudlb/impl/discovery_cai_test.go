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
	assets    []*assetpb.Asset
	listErr   error
	listCalls int
	lastReq   gcpcommon.CAIListAssetsRequest
}

func (f *fakeCAIFetcher) ListAssets(_ context.Context, req gcpcommon.CAIListAssetsRequest, handle func(asset *assetpb.Asset)) error {
	f.listCalls++
	f.lastReq = req
	for _, asset := range f.assets {
		handle(asset)
	}
	return f.listErr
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
	targetPoolToService     cloudlb.ResourceIdentityMap
}

func newTestCAIAsset(t *testing.T, assetType, assetName string, data map[string]any, updateTime *time.Time) *assetpb.Asset {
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
	if updateTime != nil {
		asset.UpdateTime = timestamppb.New(*updateTime)
	}
	return asset
}

func snapshotResolvedMaps(g *caiResolvedLBGraph) wantCAIResolvedMaps {
	return wantCAIResolvedMaps{
		forwardingRuleToEntry:   g.forwardingRuleToEntry,
		urlMapToEntry:           g.urlMapToEntry,
		targetProxyToEntry:      g.targetProxyToEntry,
		negToService:            g.negToService,
		negToBackendService:     g.negToBackendService,
		backendServiceToService: g.backendServiceToService,
		targetPoolToService:     g.targetPoolToService,
	}
}

func emptyResolvedMaps() wantCAIResolvedMaps {
	return wantCAIResolvedMaps{
		forwardingRuleToEntry:   cloudlb.ResourceIdentityMap{},
		urlMapToEntry:           cloudlb.ResourceIdentityMap{},
		targetProxyToEntry:      cloudlb.ResourceIdentityMap{},
		negToService:            cloudlb.ResourceIdentityMap{},
		negToBackendService:     k8scommon.NEGToBackendServiceMap{},
		backendServiceToService: cloudlb.ResourceIdentityMap{},
		targetPoolToService:     cloudlb.ResourceIdentityMap{},
	}
}

func TestCAILBGraphTask_SkipsCAI(t *testing.T) {
	startTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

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
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}
			if diff := cmp.Diff(emptyResolvedMaps(), snapshotResolvedMaps(got), cmp.AllowUnexported(wantCAIResolvedMaps{})); diff != "" {
				t.Errorf("resolved CAI maps diff (-want +got):\n%s", diff)
			}
			if ids := got.vipLeases.GetAllIdentifiers(); len(ids) != 0 {
				t.Errorf("vipLeases.GetAllIdentifiers() = %v, want empty", ids)
			}
		})
	}
}

func TestCAIProjectionTasks(t *testing.T) {
	gwID := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "my-gateway"}
	svcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "my-service"}
	leaseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	graph := newCAIResolvedLBGraph()
	graph.forwardingRuleToEntry["global/fr-1"] = gwID
	graph.urlMapToEntry["global/um-1"] = gwID
	graph.targetProxyToEntry["global/tp-1"] = gwID
	graph.negToService["neg-1"] = svcID
	graph.negToBackendService["neg-1"] = []string{"bs-1"}
	graph.backendServiceToService["us-central1/bs-1"] = svcID
	graph.targetPoolToService["us-central1/pool-1"] = svcID
	graph.vipLeases.TouchResourceLease("203.0.113.10", leaseTime, gwID)

	mapCases := []struct {
		desc     string
		task     coretask.Task[cloudlb.ResourceIdentityMap]
		taskMode inspectioncore.InspectionTaskModeType
		want     cloudlb.ResourceIdentityMap
	}{
		// DryRun mode on a CAI map projection task returns nil.
		{desc: "dry run forwarding rule", task: caiForwardingRuleDiscoveryTask, taskMode: inspectioncore.TaskModeDryRun, want: nil},
		// Projects forwardingRuleToEntry.
		{desc: "forwarding rule", task: caiForwardingRuleDiscoveryTask, taskMode: inspectioncore.TaskModeRun, want: cloudlb.ResourceIdentityMap{"global/fr-1": gwID}},
		// Projects urlMapToEntry.
		{desc: "url map", task: caiURLMapDiscoveryTask, taskMode: inspectioncore.TaskModeRun, want: cloudlb.ResourceIdentityMap{"global/um-1": gwID}},
		// Projects targetProxyToEntry.
		{desc: "target proxy", task: caiTargetProxyDiscoveryTask, taskMode: inspectioncore.TaskModeRun, want: cloudlb.ResourceIdentityMap{"global/tp-1": gwID}},
		// Projects negToService.
		{desc: "neg to service", task: caiNEGToServiceDiscoveryTask, taskMode: inspectioncore.TaskModeRun, want: cloudlb.ResourceIdentityMap{"neg-1": svcID}},
		// Projects backendServiceToService.
		{desc: "backend service to service", task: caiBackendServiceToServiceDiscoveryTask, taskMode: inspectioncore.TaskModeRun, want: cloudlb.ResourceIdentityMap{"us-central1/bs-1": svcID}},
		// Projects targetPoolToService.
		{desc: "target pool to service", task: caiTargetPoolToServiceDiscoveryTask, taskMode: inspectioncore.TaskModeRun, want: cloudlb.ResourceIdentityMap{"us-central1/pool-1": svcID}},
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

	// Projects negToBackendService from the shared CAI graph.
	t.Run("neg to backend service", func(t *testing.T) {
		ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())

		gotNEGBS, _, err := inspectiontest.Run(t, ctx, caiNEGToBackendServiceDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
			tasktest.Given(caiLBGraphTaskID.Ref(), graph),
		)
		if err != nil {
			t.Fatalf("caiNEGToBackendServiceDiscoveryTask failed: %v", err)
		}

		if diff := cmp.Diff(k8scommon.NEGToBackendServiceMap{"neg-1": {"bs-1"}}, gotNEGBS); diff != "" {
			t.Errorf("negToBackendService diff (-want +got):\n%s", diff)
		}
	})

	// Projects vipLeases from the shared CAI graph.
	t.Run("vip leases", func(t *testing.T) {
		ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())

		gotVIP, _, err := inspectiontest.Run(t, ctx, caiLBVIPDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
			tasktest.Given(caiLBGraphTaskID.Ref(), graph),
		)
		if err != nil {
			t.Fatalf("caiLBVIPDiscoveryTask failed: %v", err)
		}

		lease, err := gotVIP.GetResourceLeaseHolderAt("203.0.113.10", leaseTime)
		if err != nil {
			t.Fatalf("GetResourceLeaseHolderAt() failed: %v", err)
		}
		if diff := cmp.Diff(gwID, lease.Holder); diff != "" {
			t.Errorf("VIP lease holder diff (-want +got):\n%s", diff)
		}
	})
}

// TestDiscoverCAILBGraph_ListAssetsError verifies that a ListAssets error discards partial streamed assets and returns an empty resolved graph.
func TestDiscoverCAILBGraph_ListAssetsError(t *testing.T) {
	startTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cluster := k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project", ClusterName: "test-cluster", Location: "us-central1"}
	fetcher := &fakeCAIFetcher{
		assets: []*assetpb.Asset{
			newTestCAIAsset(t, caiAssetTypeK8sService,
				"//container.googleapis.com/projects/test-project/locations/us-central1/clusters/test-cluster/k8s/namespaces/default/services/svc-a",
				map[string]any{
					"metadata": map[string]any{
						"namespace":   "default",
						"name":        "svc-a",
						"annotations": map[string]any{annServiceTCPForwardingRule: "fr-partial"},
					},
				}, &startTime),
		},
		listErr: errors.New("permission denied"),
	}

	got := discoverCAILBGraph(t.Context(), fetcher, cluster, startTime)
	if diff := cmp.Diff(emptyResolvedMaps(), snapshotResolvedMaps(got), cmp.AllowUnexported(wantCAIResolvedMaps{})); diff != "" {
		t.Errorf("resolved maps diff (-want +got):\n%s", diff)
	}
	if fetcher.listCalls != 1 {
		t.Errorf("listCalls = %d, want 1", fetcher.listCalls)
	}
}

func TestDiscoverCAILBGraph(t *testing.T) {
	startTime := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	pastTime := startTime.Add(-10 * time.Minute)
	earlierPast := startTime.Add(-20 * time.Minute)
	futureTime := startTime.Add(10 * time.Minute)

	cluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "test-project",
		ClusterName: "test-cluster",
		Location:    "us-central1-a",
	}
	k8sBase := "//container.googleapis.com/projects/test-project/zones/us-central1-a/clusters/test-cluster/k8s"
	siblingBase := "//container.googleapis.com/projects/test-project/zones/us-central1-a/clusters/test-cluster-2/k8s"
	otherBase := "//container.googleapis.com/projects/test-project/locations/us-central1/clusters/other-cluster/k8s"

	gwID := newGatewayIdentity("app-ns", "gw-global")
	gwRegID := newGatewayIdentity("app-ns", "gw-reg")
	ingIntID := newIngressIdentity("app-ns", "ing-int")
	svcL4ID := newServiceIdentity("app-ns", "svc-l4")
	svcPoolID := newServiceIdentity("app-ns", "svc-pool")
	svcBackendID := newServiceIdentity("app-ns", "svc-backend")
	svcSNEGID := newServiceIdentity("app-ns", "svc-sneg")
	svcGlobalID := newServiceIdentity("app-ns", "svc-global")
	svcRegionalID := newServiceIdentity("app-ns", "svc-regional")

	testCases := []struct {
		desc          string
		buildAssets   func(t *testing.T) []*assetpb.Asset
		wantMaps      wantCAIResolvedMaps
		wantVIPLeases []wantVIPLease
		wantNoVIPs    []string
	}{
		// Gateway CRD (resource.data.json + top-level metadata), internal Ingress missing FR.IPAddress, L4 RBS/TargetPool Services, and zonal cluster paths resolve with scoped keys and clamped lease times.
		{
			desc: "gateway CRD, internal ingress fallback VIP, L4 RBS/TargetPool, and updateTime clamping",
			buildAssets: func(t *testing.T) []*assetpb.Asset {
				return []*assetpb.Asset{
					nil,
					{Name: "//compute.googleapis.com/projects/test-project/global/forwardingRules/no-data", AssetType: caiAssetTypeGlobalForwardingRule},
					// Compute Ingress FR yielded before Ingress to verify arrival-order independence when FR.IPAddress is missing.
					newTestCAIAsset(t, caiAssetTypeForwardingRule,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/k8s-fr-int",
						map[string]any{
							// IPAddress intentionally omitted; must come from Ingress.status.loadBalancer.ingress[].ip.
							"target": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetHttpProxies/k8s-tp-int",
						}, nil),
					// Gateway (later updateTime) yielded before its FR (earlier updateTime) to verify out-of-order lease coalescing.
					newTestCAIAsset(t, caiAssetTypeK8sGateway,
						k8sBase+"/namespaces/app-ns/apis/gateway.networking.k8s.io/gateways/gw-global",
						map[string]any{
							"metadata": map[string]any{
								"name":      "gw-global",
								"namespace": "app-ns",
							},
							"json": map[string]any{
								"metadata": map[string]any{
									"annotations": map[string]any{
										annGatewayForwardingRules:   "/projects/123456/global/forwardingRules/gkegw1-fr",
										annGatewayURLMaps:           "/projects/123456/global/urlMaps/gkegw1-um",
										annGatewayTargetHTTPProxies: "/projects/123456/global/targetHttpProxies/gkegw1-tp",
										annGatewayBackendServices:   "/projects/123456/global/backendServices/gkegw1-bs",
									},
								},
								"spec": map[string]any{"gatewayClassName": "gke-l7-global-external-managed"},
								"status": map[string]any{
									"addresses": []any{
										map[string]any{"type": "IPAddress", "value": "198.51.100.10"},
										map[string]any{"type": "Hostname", "value": "gw.example.com"},
									},
								},
							},
						}, &pastTime),
					newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule,
						"//compute.googleapis.com/projects/test-project/global/forwardingRules/gkegw1-fr",
						map[string]any{
							"IPAddress": "198.51.100.10",
							"target":    "https://www.googleapis.com/compute/v1/projects/test-project/global/targetHttpProxies/gkegw1-tp",
						}, &earlierPast),
					newTestCAIAsset(t, caiAssetTypeK8sGateway,
						k8sBase+"/namespaces/app-ns/apis/gateway.networking.k8s.io/gateways/gw-reg",
						map[string]any{
							// Top-level metadata fallback when json omits metadata, plus regional bare-name default and future updateTime clamping.
							"metadata": map[string]any{
								"annotations": map[string]any{annGatewayForwardingRules: "gkegw1-reg-fr"},
							},
							"json": map[string]any{
								"spec": map[string]any{"gatewayClassName": "gke-l7-regional-external-managed"},
								"status": map[string]any{
									"addresses": []any{map[string]any{"value": "203.0.113.20"}},
								},
							},
						}, &futureTime),
					newTestCAIAsset(t, caiAssetTypeK8sIngress,
						k8sBase+"/namespaces/app-ns/ingresses/ing-int",
						map[string]any{
							"metadata": map[string]any{
								"annotations": map[string]any{
									annIngressForwardingRule: "k8s-fr-int",
									annIngressURLMap:         "k8s-um-int",
									annIngressTargetProxy:    "k8s-tp-int",
									annIngressBackends:       `{"k8s1-neg-backend":"HEALTHY"}`,
								},
							},
							"spec": map[string]any{"ingressClassName": "gce-internal"},
							"status": map[string]any{
								"loadBalancer": map[string]any{
									"ingress": []any{map[string]any{"ip": "10.100.0.9"}},
								},
							},
						}, &pastTime),
					newTestCAIAsset(t, caiAssetTypeK8sService,
						k8sBase+"/namespaces/app-ns/services/svc-l4",
						map[string]any{
							"metadata": map[string]any{
								"annotations": map[string]any{
									annServiceTCPForwardingRule: "fr-l4",
									annServiceBackendService:    "rbs-l4",
								},
							},
							"status": map[string]any{
								"loadBalancer": map[string]any{
									"ingress": []any{map[string]any{"ip": "10.100.0.11"}},
								},
							},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeK8sService,
						k8sBase+"/namespaces/app-ns/services/svc-pool",
						map[string]any{
							"metadata": map[string]any{
								"annotations": map[string]any{annServiceTargetPool: "pool-legacy"},
							},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeK8sService,
						k8sBase+"/namespaces/app-ns/services/svc-backend",
						map[string]any{
							"metadata": map[string]any{
								"annotations": map[string]any{annServiceNEGStatus: `{"network_endpoint_groups":{"80":"k8s1-neg-backend"}}`},
							},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeBackendService,
						"//compute.googleapis.com/projects/test-project/global/backendServices/gkegw1-bs",
						map[string]any{
							"backends": []any{
								map[string]any{"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/networkEndpointGroups/k8s1-neg-backend"},
								map[string]any{"group": "https://www.googleapis.com/compute/v1/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-unallowed"},
							},
						}, nil),
					// Existing Service neg-status mapping must not be overwritten by a conflicting NEG description.
					newTestCAIAsset(t, caiAssetTypeNetworkEndpointGroup,
						"//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/k8s1-neg-backend",
						map[string]any{"description": `{"namespace":"app-ns","service-name":"svc-should-not-overwrite"}`}, nil),
					newTestCAIAsset(t, caiAssetTypeRegionBackendService,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/k8s1-neg-backend",
						map[string]any{
							"description": `{"kubernetes.io/service-name":"app-ns/svc-backend"}`,
						}, nil),
					newTestCAIAsset(t, caiAssetTypeForwardingRule,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-pool",
						map[string]any{
							"target":    "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetPools/pool-legacy",
							"IPAddress": "192.0.2.30",
						}, &pastTime),
				}
			},
			wantMaps: wantCAIResolvedMaps{
				forwardingRuleToEntry: cloudlb.ResourceIdentityMap{
					"global/gkegw1-fr":          gwID,
					"us-central1/gkegw1-reg-fr": gwRegID,
					"us-central1/k8s-fr-int":    ingIntID,
					"us-central1/fr-l4":         svcL4ID,
					"us-central1/fr-pool":       svcPoolID,
				},
				urlMapToEntry: cloudlb.ResourceIdentityMap{
					"global/gkegw1-um":       gwID,
					"us-central1/k8s-um-int": ingIntID,
				},
				targetProxyToEntry: cloudlb.ResourceIdentityMap{
					"global/gkegw1-tp":       gwID,
					"us-central1/k8s-tp-int": ingIntID,
				},
				negToService: cloudlb.ResourceIdentityMap{
					"k8s1-neg-backend": svcBackendID,
				},
				negToBackendService: k8scommon.NEGToBackendServiceMap{
					"k8s1-neg-backend": {"gkegw1-bs"},
				},
				backendServiceToService: cloudlb.ResourceIdentityMap{
					"global/gkegw1-bs":             svcBackendID,
					"us-central1/k8s1-neg-backend": svcBackendID,
					"us-central1/rbs-l4":           svcL4ID,
				},
				targetPoolToService: cloudlb.ResourceIdentityMap{
					"us-central1/pool-legacy": svcPoolID,
				},
			},
			wantVIPLeases: []wantVIPLease{
				{ip: "198.51.100.10", at: startTime, wantStart: earlierPast, holder: gwID},
				{ip: "203.0.113.20", at: startTime, wantStart: startTime, holder: gwRegID},
				{ip: "10.100.0.9", at: startTime, wantStart: pastTime, holder: ingIntID},
				{ip: "10.100.0.11", at: startTime, wantStart: startTime, holder: svcL4ID},
				{ip: "192.0.2.30", at: startTime, wantStart: pastTime, holder: svcPoolID},
			},
			wantNoVIPs: []string{"gw.example.com"},
		},
		// Standalone NEG resolved via kube-system UID links through global and regional BackendServices (via usedBy to TargetTcpProxy and FR.target without usedBy on TargetTcpProxy), while same-short-name BackendServices coexist across scopes.
		{
			desc: "standalone NEG reverse lookup and same-short-name global/regional BackendService coexistence",
			buildAssets: func(t *testing.T) []*assetpb.Asset {
				return []*assetpb.Asset{
					// Yield FR first so arrival order exercises full multi-phase resolution.
					newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule,
						"//compute.googleapis.com/projects/test-project/global/forwardingRules/gpx-fr",
						map[string]any{
							"target":    "https://www.googleapis.com/compute/v1/projects/test-project/global/targetTcpProxies/gpx-tp",
							"IPAddress": "198.51.100.40",
						}, &pastTime),
					newTestCAIAsset(t, caiAssetTypeForwardingRule,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/ipx-fr",
						map[string]any{
							"target":    "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/targetTcpProxies/ipx-tp",
							"IPAddress": "10.100.0.41",
						}, &pastTime),
					newTestCAIAsset(t, caiAssetTypeTargetTCPProxy,
						"//compute.googleapis.com/projects/test-project/global/targetTcpProxies/gpx-tp",
						map[string]any{"service": "https://www.googleapis.com/compute/v1/projects/test-project/global/backendServices/gpx-bs"}, nil),
					newTestCAIAsset(t, caiAssetTypeTargetTCPProxy,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/targetTcpProxies/ipx-tp",
						map[string]any{"service": "https://www.googleapis.com/compute/v1/projects/test-project/regions/us-central1/backendServices/ipx-bs"}, nil),
					newTestCAIAsset(t, caiAssetTypeBackendService,
						"//compute.googleapis.com/projects/test-project/global/backendServices/gpx-bs",
						map[string]any{
							"backends": []any{map[string]any{"group": "/projects/test-project/zones/us-central1-a/networkEndpointGroups/sneg-proxy"}},
							"usedBy":   []any{map[string]any{"reference": "/projects/test-project/global/targetTcpProxies/gpx-tp"}},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeRegionBackendService,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/ipx-bs",
						map[string]any{
							"backends": []any{map[string]any{"group": "/projects/test-project/zones/us-central1-a/networkEndpointGroups/sneg-proxy"}},
							"usedBy":   []any{map[string]any{"reference": "/projects/test-project/regions/us-central1/targetTcpProxies/ipx-tp"}},
						}, nil),
					// Same short name "shared-name-bs" in global and us-central1 backed by distinct NEGs.
					newTestCAIAsset(t, caiAssetTypeBackendService,
						"//compute.googleapis.com/projects/test-project/global/backendServices/shared-name-bs",
						map[string]any{
							"backends": []any{map[string]any{"group": "/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-global"}},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeRegionBackendService,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/shared-name-bs",
						map[string]any{
							"backends": []any{map[string]any{"group": "/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-regional"}},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeNetworkEndpointGroup,
						"//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/sneg-proxy",
						map[string]any{"description": `{"cluster-uid":"uid-target","namespace":"app-ns","service-name":"svc-sneg"}`}, nil),
					newTestCAIAsset(t, caiAssetTypeNetworkEndpointGroup,
						"//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-global",
						map[string]any{"description": `{"cluster-uid":"uid-target","namespace":"app-ns","service-name":"svc-global"}`}, nil),
					newTestCAIAsset(t, caiAssetTypeNetworkEndpointGroup,
						"//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-regional",
						map[string]any{"description": `{"cluster-uid":"uid-target","namespace":"app-ns","service-name":"svc-regional"}`}, nil),
					newTestCAIAsset(t, caiAssetTypeK8sNamespace,
						k8sBase+"/namespaces/default",
						map[string]any{"metadata": map[string]any{"uid": "uid-wrong-ns"}}, nil),
					newTestCAIAsset(t, caiAssetTypeK8sNamespace,
						k8sBase+"/namespaces/kube-system",
						map[string]any{"metadata": map[string]any{"uid": "uid-target"}}, nil),
				}
			},
			wantMaps: wantCAIResolvedMaps{
				forwardingRuleToEntry: cloudlb.ResourceIdentityMap{
					"global/gpx-fr":      svcSNEGID,
					"us-central1/ipx-fr": svcSNEGID,
				},
				urlMapToEntry: cloudlb.ResourceIdentityMap{},
				targetProxyToEntry: cloudlb.ResourceIdentityMap{
					"global/gpx-tp":      svcSNEGID,
					"us-central1/ipx-tp": svcSNEGID,
				},
				negToService: cloudlb.ResourceIdentityMap{
					"sneg-proxy":   svcSNEGID,
					"neg-global":   svcGlobalID,
					"neg-regional": svcRegionalID,
				},
				negToBackendService: k8scommon.NEGToBackendServiceMap{
					"sneg-proxy":   {"gpx-bs", "ipx-bs"},
					"neg-global":   {"shared-name-bs"},
					"neg-regional": {"shared-name-bs"},
				},
				backendServiceToService: cloudlb.ResourceIdentityMap{
					"global/gpx-bs":              svcSNEGID,
					"us-central1/ipx-bs":         svcSNEGID,
					"global/shared-name-bs":      svcGlobalID,
					"us-central1/shared-name-bs": svcRegionalID,
				},
				targetPoolToService: cloudlb.ResourceIdentityMap{},
			},
			wantVIPLeases: []wantVIPLease{
				{ip: "198.51.100.40", at: startTime, wantStart: pastTime, holder: svcSNEGID},
				{ip: "10.100.0.41", at: startTime, wantStart: pastTime, holder: svcSNEGID},
			},
		},
		// Strict whitelist excludes sibling-prefix clusters, other clusters' K8s/NEG assets, and unowned Compute LBs sharing the exact same internal VIP.
		{
			desc: "whitelist isolates sibling-prefix cluster, other cluster NEGs, and shared VIPs",
			buildAssets: func(t *testing.T) []*assetpb.Asset {
				return []*assetpb.Asset{
					newTestCAIAsset(t, caiAssetTypeK8sNamespace,
						k8sBase+"/namespaces/kube-system",
						map[string]any{"metadata": map[string]any{"uid": "uid-target"}}, nil),
					newTestCAIAsset(t, caiAssetTypeK8sNamespace,
						siblingBase+"/namespaces/kube-system",
						map[string]any{"metadata": map[string]any{"uid": "uid-sibling"}}, nil),
					newTestCAIAsset(t, caiAssetTypeK8sIngress,
						siblingBase+"/namespaces/app-ns/ingresses/ing-sibling",
						map[string]any{
							"metadata": map[string]any{
								"annotations": map[string]any{annIngressForwardingRule: "fr-sibling"},
							},
							"status": map[string]any{
								"loadBalancer": map[string]any{"ingress": []any{map[string]any{"ip": "10.100.0.9"}}},
							},
						}, &pastTime),
					newTestCAIAsset(t, caiAssetTypeK8sService,
						otherBase+"/namespaces/app-ns/services/svc-other",
						map[string]any{
							"metadata": map[string]any{
								"annotations": map[string]any{
									annServiceTCPForwardingRule: "fr-other",
									annServiceBackendService:    "rbs-other",
									annServiceTargetPool:        "pool-other",
								},
							},
							"status": map[string]any{
								"loadBalancer": map[string]any{"ingress": []any{map[string]any{"ip": "10.100.0.8"}}},
							},
						}, &pastTime),
					newTestCAIAsset(t, caiAssetTypeNetworkEndpointGroup,
						"//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-other",
						map[string]any{"description": `{"cluster-uid":"uid-sibling","namespace":"app-ns","service-name":"svc-other"}`}, nil),
					newTestCAIAsset(t, caiAssetTypeNetworkEndpointGroup,
						"//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-missing-svc",
						map[string]any{"description": `{"cluster-uid":"uid-target","namespace":"app-ns"}`}, nil),
					newTestCAIAsset(t, caiAssetTypeNetworkEndpointGroup,
						"//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-missing-ns",
						map[string]any{"description": `{"cluster-uid":"uid-target","service-name":"svc-orphan"}`}, nil),
					// Unowned Compute FRs referencing unowned BackendService, TargetPool, or TargetProxy with descriptions and same VIP 10.100.0.9 must be ignored.
					newTestCAIAsset(t, caiAssetTypeForwardingRule,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-unowned",
						map[string]any{
							"description":    `{"kubernetes.io/ingress-name":"app-ns/ing-sibling"}`,
							"backendService": "/projects/test-project/regions/us-central1/backendServices/bs-unowned",
							"IPAddress":      "10.100.0.9",
						}, &pastTime),
					newTestCAIAsset(t, caiAssetTypeForwardingRule,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-unowned-pool",
						map[string]any{
							"description": `{"kubernetes.io/ingress-name":"app-ns/ing-sibling"}`,
							"target":      "/projects/test-project/regions/us-central1/targetPools/pool-unowned",
						}, &pastTime),
					newTestCAIAsset(t, caiAssetTypeForwardingRule,
						"//compute.googleapis.com/projects/test-project/global/forwardingRules/fr-unowned-tp",
						map[string]any{
							"description": `{"kubernetes.io/ingress-name":"app-ns/ing-sibling"}`,
							"target":      "/projects/test-project/global/targetHttpProxies/tp-unowned",
						}, &pastTime),
					// Unowned Compute TargetPool, URLMap, BackendServices (with unallowed NEG and empty backends), and TargetProxy must be ignored.
					newTestCAIAsset(t, caiAssetTypeTargetPool,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/targetPools/pool-unowned",
						map[string]any{"description": `{"kubernetes.io/service-name":"app-ns/svc-other"}`}, nil),
					newTestCAIAsset(t, caiAssetTypeURLMap,
						"//compute.googleapis.com/projects/test-project/global/urlMaps/um-unowned",
						map[string]any{
							"description":    `{"k8sResource":"/namespaces/app-ns/gateways/gw-other","k8sCluster":"/projects/999/locations/us-central1/clusters/other-cluster"}`,
							"defaultService": "/projects/test-project/global/backendServices/bs-unowned",
						}, nil),
					newTestCAIAsset(t, caiAssetTypeRegionBackendService,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/bs-unowned",
						map[string]any{
							"description": `{"kubernetes.io/service-name":"app-ns/svc-other"}`,
							"backends":    []any{map[string]any{"group": "/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-other"}},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeBackendService,
						"//compute.googleapis.com/projects/test-project/global/backendServices/bs-unowned-empty",
						map[string]any{
							"description": `{"kubernetes.io/service-name":"app-ns/svc-other"}`,
						}, nil),
					newTestCAIAsset(t, caiAssetTypeTargetHTTPProxy,
						"//compute.googleapis.com/projects/test-project/global/targetHttpProxies/tp-unowned",
						map[string]any{"urlMap": "/projects/test-project/global/urlMaps/um-unowned"}, nil),
					// Malformed Compute asset names (empty, empty resource type segment, and zonal non-NEG) and incomplete K8s assets are skipped safely even when annotations are present.
					newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule, "", map[string]any{"IPAddress": "10.100.0.12"}, nil),
					newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule, "//compute.googleapis.com/projects/test-project/global//fr-empty-type", map[string]any{"IPAddress": "10.100.0.13"}, nil),
					newTestCAIAsset(t, caiAssetTypeForwardingRule, "//compute.googleapis.com/projects/test-project/zones/us-central1-a/forwardingRules/fr-zonal-invalid", map[string]any{}, nil),
					newTestCAIAsset(t, caiAssetTypeK8sService, k8sBase+"/namespaces/app-ns/services", map[string]any{
						"metadata": map[string]any{"annotations": map[string]any{annServiceTCPForwardingRule: "fr-no-svc-name"}},
					}, nil),
					newTestCAIAsset(t, caiAssetTypeK8sService, k8sBase+"/namespaces//services/svc-empty-ns", map[string]any{
						"metadata": map[string]any{"annotations": map[string]any{annServiceTCPForwardingRule: "fr-empty-ns-path"}},
					}, nil),
					newTestCAIAsset(t, caiAssetTypeK8sService, k8sBase+"/namespaces/app-ns//svc-empty-kind", map[string]any{
						"metadata": map[string]any{"annotations": map[string]any{annServiceTCPForwardingRule: "fr-empty-kind-path"}},
					}, nil),
					newTestCAIAsset(t, caiAssetTypeK8sIngress, k8sBase+"/", map[string]any{
						"metadata": map[string]any{
							"namespace":   "app-ns",
							"annotations": map[string]any{annIngressForwardingRule: "fr-no-ing-name"},
						},
					}, nil),
					newTestCAIAsset(t, caiAssetTypeK8sGateway, k8sBase+"/", map[string]any{
						"metadata": map[string]any{
							"name":        "gw-no-ns",
							"annotations": map[string]any{annGatewayForwardingRules: "fr-no-gw-ns"},
						},
					}, nil),
				}
			},
			wantMaps:   emptyResolvedMaps(),
			wantNoVIPs: []string{"10.100.0.8", "10.100.0.9", "10.100.0.12", "10.100.0.13"},
		},
		// Compute description k8sCluster fallback seeds TargetProxy -> URLMap -> BackendService (weighted route rules) when K8s Gateway asset is absent.
		{
			desc: "k8sCluster description fallback seeds target proxy and URL map",
			buildAssets: func(t *testing.T) []*assetpb.Asset {
				return []*assetpb.Asset{
					newTestCAIAsset(t, caiAssetTypeTargetHTTPSProxy,
						"",
						map[string]any{
							"selfLink":    "https://www.googleapis.com/compute/v1/projects/test-project/global/targetHttpsProxies/gw-tps",
							"description": `{"k8sResource":"/namespaces/app-ns/gateways/gw-global","k8sCluster":"/projects/123456/zones/us-central1-a/clusters/test-cluster"}`,
							"urlMap":      "/projects/test-project/global/urlMaps/gw-um",
						}, nil),
					newTestCAIAsset(t, caiAssetTypeURLMap,
						"//compute.googleapis.com/projects/test-project/global/urlMaps/gw-um",
						map[string]any{
							"pathMatchers": []any{
								map[string]any{
									"defaultService": "/projects/test-project/global/backendServices/gw-bs-default",
									"routeRules": []any{
										map[string]any{
											"routeAction": map[string]any{
												"weightedBackendServices": []any{
													map[string]any{"backendService": "/projects/test-project/global/backendServices/gw-bs-weighted"},
												},
											},
										},
									},
								},
							},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeBackendService,
						"//compute.googleapis.com/projects/test-project/global/backendServices/gw-bs-weighted",
						map[string]any{
							"description": `{"networking.gke.io/service-name":"app-ns/svc-backend"}`,
							"usedBy":      []any{map[string]any{"reference": "/projects/test-project/global/urlMaps/gw-um"}},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule,
						"//compute.googleapis.com/projects/test-project/global/forwardingRules/gw-frs",
						map[string]any{
							"target":    "global/targetHttpsProxies/gw-tps",
							"IPAddress": "198.51.100.77",
						}, &pastTime),
					// Cluster-matched TargetHttpProxy with neither urlMap nor service still allows its referencing FR.
					newTestCAIAsset(t, caiAssetTypeTargetHTTPProxy,
						"//compute.googleapis.com/projects/test-project/global/targetHttpProxies/gw-tp-cluster-only",
						map[string]any{
							"description": `{"k8sResource":"/namespaces/app-ns/gateways/gw-global","k8sCluster":"/projects/123456/zones/us-central1-a/clusters/test-cluster"}`,
						}, nil),
					newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule,
						"//compute.googleapis.com/projects/test-project/global/forwardingRules/gw-fr-cluster-only",
						map[string]any{
							"target": "/projects/test-project/global/targetHttpProxies/gw-tp-cluster-only",
						}, nil),
				}
			},
			wantMaps: wantCAIResolvedMaps{
				forwardingRuleToEntry:   cloudlb.ResourceIdentityMap{"global/gw-frs": gwID, "global/gw-fr-cluster-only": gwID},
				urlMapToEntry:           cloudlb.ResourceIdentityMap{"global/gw-um": gwID},
				targetProxyToEntry:      cloudlb.ResourceIdentityMap{"global/gw-tps": gwID, "global/gw-tp-cluster-only": gwID},
				negToService:            cloudlb.ResourceIdentityMap{},
				negToBackendService:     k8scommon.NEGToBackendServiceMap{},
				backendServiceToService: cloudlb.ResourceIdentityMap{"global/gw-bs-weighted": svcBackendID},
				targetPoolToService:     cloudlb.ResourceIdentityMap{},
			},
			wantVIPLeases: []wantVIPLease{
				{ip: "198.51.100.77", at: startTime, wantStart: pastTime, holder: gwID},
			},
		},
		// Direct BackendService ForwardingRules, TargetPool k8sCluster descriptions, TargetProxies without usedBy, and URLMap-only Gateway/Ingress links resolve accurately.
		{
			desc: "direct BackendService FR, description-seeded TargetPool/URLMap, and TargetProxy fallback",
			buildAssets: func(t *testing.T) []*assetpb.Asset {
				return []*assetpb.Asset{
					newTestCAIAsset(t, caiAssetTypeK8sNamespace,
						k8sBase+"/namespaces/kube-system",
						map[string]any{"metadata": map[string]any{"uid": "uid-target"}}, nil),
					newTestCAIAsset(t, caiAssetTypeNetworkEndpointGroup,
						"//compute.googleapis.com/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-direct",
						map[string]any{"description": `{"cluster-uid":"uid-target","namespace":"app-ns","service-name":"svc-l4"}`}, nil),
					// Regional BackendService with one usedBy-only proxy (no TargetTcpProxy asset) feeds a direct FR, a usedBy-only FR, and a TargetTcpProxy resolved via backendServiceKey.
					newTestCAIAsset(t, caiAssetTypeRegionBackendService,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/backendServices/rbs-direct",
						map[string]any{
							"backends": []any{map[string]any{"group": "/projects/test-project/zones/us-central1-a/networkEndpointGroups/neg-direct"}},
							"usedBy":   []any{map[string]any{"reference": "/projects/test-project/regions/us-central1/targetTcpProxies/tp-only-in-usedby"}},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeForwardingRule,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-direct-svc",
						map[string]any{
							"backendService": "/projects/test-project/regions/us-central1/backendServices/rbs-direct",
							"IPAddress":      "10.100.0.50",
						}, &pastTime),
					newTestCAIAsset(t, caiAssetTypeForwardingRule,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-usedby-only-tp",
						map[string]any{
							"target": "/projects/test-project/regions/us-central1/targetTcpProxies/tp-only-in-usedby",
						}, nil),
					newTestCAIAsset(t, caiAssetTypeTargetTCPProxy,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/targetTcpProxies/tp-no-usedby-svc",
						map[string]any{
							"service": "/projects/test-project/regions/us-central1/backendServices/rbs-direct",
						}, nil),
					newTestCAIAsset(t, caiAssetTypeForwardingRule,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-no-usedby-tp",
						map[string]any{
							"target": "/projects/test-project/regions/us-central1/targetTcpProxies/tp-no-usedby-svc",
						}, nil),
					// URLMap seeded via k8sCluster ingresses path ignores non-backendServices pathRule targets and propagates to proxies.
					newTestCAIAsset(t, caiAssetTypeURLMap,
						"//compute.googleapis.com/projects/test-project/global/urlMaps/um-ing-desc",
						map[string]any{
							"description":    `{"k8sResource":"/namespaces/app-ns/ingresses/ing-int","k8sCluster":"/projects/123456/locations/us-central1-a/clusters/test-cluster"}`,
							"defaultService": "/projects/test-project/global/backendServices/bs-entry-only",
							"pathMatchers": []any{
								map[string]any{
									"pathRules": []any{
										map[string]any{"service": "/projects/test-project/global/backendBuckets/bs-bucket-collision"},
									},
								},
							},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeBackendService,
						"//compute.googleapis.com/projects/test-project/global/backendServices/bs-bucket-collision",
						map[string]any{
							"description": `{"kubernetes.io/service-name":"app-ns/svc-should-stay-unallowed"}`,
						}, nil),
					newTestCAIAsset(t, caiAssetTypeBackendService,
						"//compute.googleapis.com/projects/test-project/global/backendServices/bs-entry-only",
						map[string]any{
							"description": `{"k8sResource":"/namespaces/app-ns/unknownkind/ignored","kubernetes.io/service-name":"/svc-empty-ns"}`,
							"usedBy": []any{
								map[string]any{"reference": "/projects/test-project/global/urlMaps/um-ing-desc"},
							},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeBackendService,
						"//compute.googleapis.com/projects/test-project/global/backendServices/bs-via-um-usedby",
						map[string]any{
							"description": `{"k8sCluster":"/projects/123456/locations/us-central1-a/clusters/test-cluster","k8sResource":"/cluster/app-ns/services/svc-wrong-prefix"}`,
							"usedBy": []any{
								map[string]any{"reference": "/projects/test-project/global/urlMaps/um-ing-desc"},
								map[string]any{"reference": "/projects/test-project/global/targetHttpProxies/tp-from-um-usedby"},
							},
						}, nil),
					// Allowed BackendService with no resolved owner exits linkBackendServiceUsedBy without adding usedBy proxies.
					newTestCAIAsset(t, caiAssetTypeBackendService,
						"//compute.googleapis.com/projects/test-project/global/backendServices/bs-truly-ownerless",
						map[string]any{
							"description": `{"k8sCluster":"/projects/123456/locations/us-central1-a/clusters/test-cluster"}`,
							"usedBy": []any{
								map[string]any{"reference": "/projects/test-project/global/targetHttpProxies/tp-should-stay-ownerless"},
							},
						}, nil),
					newTestCAIAsset(t, caiAssetTypeTargetHTTPProxy,
						"//compute.googleapis.com/projects/test-project/global/targetHttpProxies/tp-from-um",
						map[string]any{"urlMap": "/projects/test-project/global/urlMaps/um-ing-desc", "description": `{invalid-json`}, nil),
					newTestCAIAsset(t, caiAssetTypeTargetTCPProxy,
						"//compute.googleapis.com/projects/test-project/global/targetTcpProxies/tp-from-bs-entry",
						map[string]any{"service": "/projects/test-project/global/backendServices/bs-entry-only"}, nil),
					newTestCAIAsset(t, caiAssetTypeTargetTCPProxy,
						"//compute.googleapis.com/projects/test-project/global/targetTcpProxies/tp-from-ing-desc",
						map[string]any{
							"service":     "/projects/test-project/global/backendServices/bs-entry-only",
							"description": `{"kubernetes.io/ingress-name":"app-ns/ing-from-desc"}`,
						}, nil),
					newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule,
						"//compute.googleapis.com/projects/test-project/global/forwardingRules/fr-entry-bs",
						map[string]any{"backendService": "/projects/test-project/global/backendServices/bs-entry-only"}, nil),
					newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule,
						"//compute.googleapis.com/projects/test-project/global/forwardingRules/fr-desc-direct",
						map[string]any{
							"description": `{"k8sResource":"/namespaces/app-ns/gateways/gw-global","k8sCluster":"/projects/123456/locations/us-central1-a/clusters/test-cluster"}`,
						}, nil),
					// Allowed FR pointing to a non-proxy resource sharing a name with a known TargetProxy must not match targetProxyToEntry.
					newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule,
						"//compute.googleapis.com/projects/test-project/global/forwardingRules/fr-non-proxy-target",
						map[string]any{
							"description": `{"k8sCluster":"/projects/123456/locations/us-central1-a/clusters/test-cluster"}`,
							"target":      "/projects/test-project/global/urlMaps/tp-from-um",
						}, nil),
					newTestCAIAsset(t, caiAssetTypeTargetPool,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/targetPools/pool-desc",
						map[string]any{
							"description": `{"k8sResource":"/namespaces/app-ns/services/svc-pool","k8sCluster":"/projects/123456/locations/us-central1-a/clusters/test-cluster"}`,
						}, nil),
					newTestCAIAsset(t, caiAssetTypeForwardingRule,
						"//compute.googleapis.com/projects/test-project/regions/us-central1/forwardingRules/fr-pool-desc",
						map[string]any{
							"target": "/projects/test-project/regions/us-central1/targetPools/pool-desc",
						}, nil),
					// Gateway without resource.data.json wrapper uses top-level fields directly.
					newTestCAIAsset(t, caiAssetTypeK8sGateway,
						k8sBase+"/namespaces/app-ns/apis/gateway.networking.k8s.io/gateways/gw-reg",
						map[string]any{
							"metadata": map[string]any{
								"name":        "gw-reg",
								"namespace":   "app-ns",
								"annotations": map[string]any{annGatewayURLMaps: "um-flat-gw"},
							},
							"spec": map[string]any{"gatewayClassName": "gke-l7-rilb"},
						}, nil),
				}
			},
			wantMaps: wantCAIResolvedMaps{
				forwardingRuleToEntry: cloudlb.ResourceIdentityMap{
					"us-central1/fr-direct-svc":     svcL4ID,
					"us-central1/fr-usedby-only-tp": svcL4ID,
					"us-central1/fr-no-usedby-tp":   svcL4ID,
					"us-central1/fr-pool-desc":      svcPoolID,
					"global/fr-entry-bs":            ingIntID,
					"global/fr-desc-direct":         gwID,
				},
				urlMapToEntry: cloudlb.ResourceIdentityMap{
					"global/um-ing-desc":     ingIntID,
					"us-central1/um-flat-gw": gwRegID,
				},
				targetProxyToEntry: cloudlb.ResourceIdentityMap{
					"us-central1/tp-only-in-usedby": svcL4ID,
					"us-central1/tp-no-usedby-svc":  svcL4ID,
					"global/tp-from-um-usedby":      ingIntID,
					"global/tp-from-um":             ingIntID,
					"global/tp-from-bs-entry":       ingIntID,
					"global/tp-from-ing-desc":       newIngressIdentity("app-ns", "ing-from-desc"),
				},
				negToService: cloudlb.ResourceIdentityMap{
					"neg-direct": svcL4ID,
				},
				negToBackendService: k8scommon.NEGToBackendServiceMap{
					"neg-direct": {"rbs-direct"},
				},
				backendServiceToService: cloudlb.ResourceIdentityMap{
					"us-central1/rbs-direct": svcL4ID,
				},
				targetPoolToService: cloudlb.ResourceIdentityMap{
					"us-central1/pool-desc": svcPoolID,
				},
			},
			wantVIPLeases: []wantVIPLease{
				{ip: "10.100.0.50", at: startTime, wantStart: pastTime, holder: svcL4ID},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			fetcher := &fakeCAIFetcher{assets: tc.buildAssets(t)}
			got := discoverCAILBGraph(t.Context(), fetcher, cluster, startTime)
			if diff := cmp.Diff(tc.wantMaps, snapshotResolvedMaps(got), cmp.AllowUnexported(wantCAIResolvedMaps{})); diff != "" {
				t.Errorf("discoverCAILBGraph() maps diff (-want +got):\n%s", diff)
			}
			for _, want := range tc.wantVIPLeases {
				lease, err := got.vipLeases.GetResourceLeaseHolderAt(want.ip, want.at)
				if err != nil {
					t.Fatalf("GetResourceLeaseHolderAt(%q, %v) failed: %v", want.ip, want.at, err)
				}
				if !lease.StartAt.Equal(want.wantStart) {
					t.Errorf("GetResourceLeaseHolderAt(%q).StartAt = %v, want %v", want.ip, lease.StartAt, want.wantStart)
				}
				if diff := cmp.Diff(want.holder, lease.Holder); diff != "" {
					t.Errorf("GetResourceLeaseHolderAt(%q).Holder diff (-want +got):\n%s", want.ip, diff)
				}
			}
			for _, ip := range tc.wantNoVIPs {
				if lease, err := got.vipLeases.GetResourceLeaseHolderAt(ip, startTime); err == nil {
					t.Errorf("GetResourceLeaseHolderAt(%q) = %+v, want error", ip, lease)
				}
			}
			wantReq := gcpcommon.CAIListAssetsRequest{
				Parent:      "projects/test-project",
				ReadTime:    startTime,
				AssetTypes:  caiLBAssetTypes,
				ContentType: assetpb.ContentType_RESOURCE,
			}
			if diff := cmp.Diff(wantReq, fetcher.lastReq); diff != "" {
				t.Errorf("CAIListAssetsRequest diff (-want +got):\n%s", diff)
			}
		})
	}
}

// TestDiscoverCAILBGraph_RetainsOnlyClusterScopedSnapshots verifies that CAI snapshots are retained strictly for resolved cluster-owned core LB assets and exclude unowned resources.
func TestDiscoverCAILBGraph_RetainsOnlyClusterScopedSnapshots(t *testing.T) {
	startTime := time.Date(2026, 12, 15, 2, 10, 0, 0, time.UTC)
	cluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "test-project",
		ClusterName: "test-cluster",
		Location:    "us-central1",
	}
	k8sBase := "//container.googleapis.com/projects/test-project/locations/us-central1/clusters/test-cluster/k8s"
	assets := []*assetpb.Asset{
		newTestCAIAsset(t, caiAssetTypeK8sNamespace,
			k8sBase+"/namespaces/kube-system",
			map[string]any{
				"metadata": map[string]any{"name": "kube-system", "uid": "abcd1234-5678-90ef-1111-222233334444"},
			}, nil),
		newTestCAIAsset(t, caiAssetTypeK8sIngress,
			k8sBase+"/namespaces/app/apis/networking.k8s.io/v1/ingresses/ing-1",
			map[string]any{
				"metadata": map[string]any{
					"name":      "ing-1",
					"namespace": "app",
					"annotations": map[string]any{
						annIngressForwardingRule: "fr-owned",
						annIngressTargetProxy:    "tp-owned",
						annIngressURLMap:         "um-owned",
					},
				},
			}, nil),
		newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule,
			"//compute.googleapis.com/projects/test-project/global/forwardingRules/fr-owned",
			map[string]any{"target": "/projects/test-project/global/targetHttpProxies/tp-owned"}, nil),
		// ForwardingRule discovered via an owned TargetProxy rather than Ingress annotations exercises resolveForwardingRules marking allowedFRs.
		newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule,
			"//compute.googleapis.com/projects/test-project/global/forwardingRules/fr-via-tp",
			map[string]any{"target": "/projects/test-project/global/targetHttpProxies/tp-owned"}, nil),
		newTestCAIAsset(t, caiAssetTypeGlobalForwardingRule,
			"//compute.googleapis.com/projects/test-project/global/forwardingRules/fr-other",
			map[string]any{"target": "/projects/test-project/global/targetHttpProxies/tp-other"}, nil),
		newTestCAIAsset(t, caiAssetTypeTargetHTTPProxy,
			"//compute.googleapis.com/projects/test-project/global/targetHttpProxies/tp-owned",
			map[string]any{"urlMap": "/projects/test-project/global/urlMaps/um-owned"}, nil),
		newTestCAIAsset(t, caiAssetTypeTargetHTTPProxy,
			"//compute.googleapis.com/projects/test-project/global/targetHttpProxies/tp-other",
			map[string]any{"urlMap": "/projects/test-project/global/urlMaps/um-other"}, nil),
		newTestCAIAsset(t, caiAssetTypeURLMap,
			"//compute.googleapis.com/projects/test-project/global/urlMaps/um-owned",
			map[string]any{"defaultService": "/projects/test-project/global/backendServices/bs-owned"}, nil),
		newTestCAIAsset(t, caiAssetTypeBackendService,
			"//compute.googleapis.com/projects/test-project/global/backendServices/bs-owned",
			map[string]any{"name": "bs-owned"}, nil),
		newTestCAIAsset(t, caiAssetTypeBackendService,
			"//compute.googleapis.com/projects/test-project/global/backendServices/bs-other",
			map[string]any{"name": "bs-other"}, nil),
		// Malformed asset name without a scope is ignored by snapshot collection.
		newTestCAIAsset(t, caiAssetTypeBackendService, "invalid-name", map[string]any{"name": "bad"}, nil),
	}

	got := discoverCAILBGraph(t.Context(), &fakeCAIFetcher{assets: assets}, cluster, startTime)

	gotAssetNames := make(map[string]string, len(got.snapshots))
	for k, snap := range got.snapshots {
		if snap == nil {
			t.Errorf("got.snapshots[%q] = nil, want non-nil snapshot", k)
			continue
		}
		gotAssetNames[k] = snap.TemporalAsset.GetAsset().GetName()
	}
	wantAssetNames := map[string]string{
		"global/backendServices/bs-owned":   "//compute.googleapis.com/projects/test-project/global/backendServices/bs-owned",
		"global/forwardingRules/fr-owned":   "//compute.googleapis.com/projects/test-project/global/forwardingRules/fr-owned",
		"global/forwardingRules/fr-via-tp":  "//compute.googleapis.com/projects/test-project/global/forwardingRules/fr-via-tp",
		"global/targetHttpProxies/tp-owned": "//compute.googleapis.com/projects/test-project/global/targetHttpProxies/tp-owned",
		"global/urlMaps/um-owned":           "//compute.googleapis.com/projects/test-project/global/urlMaps/um-owned",
	}
	if diff := cmp.Diff(wantAssetNames, gotAssetNames); diff != "" {
		t.Errorf("retained snapshots mismatch (-want +got):\n%s", diff)
	}
	if got.kubeSystemUID != "abcd1234-5678-90ef-1111-222233334444" {
		t.Errorf("kubeSystemUID = %q, want %q", got.kubeSystemUID, "abcd1234-5678-90ef-1111-222233334444")
	}
}
