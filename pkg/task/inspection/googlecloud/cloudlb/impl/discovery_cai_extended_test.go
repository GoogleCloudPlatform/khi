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
	"testing"
	"time"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"
	"google.golang.org/protobuf/types/known/structpb"

	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
)

type stubCAIFetcher struct {
	assets []*assetpb.Asset
}

func (f stubCAIFetcher) ListAssets(_ context.Context, _ gcpcommon.CAIListAssetsRequest, handle func(asset *assetpb.Asset)) error {
	for _, a := range f.assets {
		handle(a)
	}
	return nil
}

func mustStructAsset(t *testing.T, assetType, name string, fields map[string]any) *assetpb.Asset {
	t.Helper()
	st, err := structpb.NewStruct(fields)
	if err != nil {
		t.Fatalf("NewStruct(%s) error = %v", name, err)
	}
	return &assetpb.Asset{
		AssetType: assetType,
		Name:      name,
		Resource:  &assetpb.Resource{Data: st},
	}
}

func TestDiscoverCAIExtendedLBGraph(t *testing.T) {
	now := time.Date(2026, 12, 15, 2, 10, 0, 0, time.UTC)
	cluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "my-project",
		ClusterName: "cluster-a",
		Location:    "us-central1",
	}

	core := newCAIResolvedLBGraph()
	core.kubeSystemUID = "12345678-abcd-ef00-1111-222233334444"
	core.snapshots["global/backendServices/bs-1"] = gcpcommon.AssetToCAISnapshot(mustStructAsset(t,
		caiAssetTypeBackendService,
		"//compute.googleapis.com/projects/my-project/global/backendServices/bs-1",
		map[string]any{
			"healthChecks":   []any{"https://www.googleapis.com/compute/v1/projects/my-project/global/healthChecks/hc-1"},
			"securityPolicy": "https://www.googleapis.com/compute/v1/projects/my-project/global/securityPolicies/sp-1",
			"backends": []any{
				map[string]any{"group": "https://www.googleapis.com/compute/v1/projects/my-project/zones/us-central1-a/instanceGroups/ig-1"},
			},
		},
	), now)
	core.snapshots["us-central1/targetPools/pool-1"] = gcpcommon.AssetToCAISnapshot(mustStructAsset(t,
		caiAssetTypeTargetPool,
		"//compute.googleapis.com/projects/my-project/regions/us-central1/targetPools/pool-1",
		map[string]any{
			"healthChecks": []any{"https://www.googleapis.com/compute/v1/projects/my-project/global/httpHealthChecks/legacy-hc"},
		},
	), now)
	core.snapshots["global/targetHttpsProxies/tp-1"] = gcpcommon.AssetToCAISnapshot(mustStructAsset(t,
		caiAssetTypeTargetHTTPSProxy,
		"//compute.googleapis.com/projects/my-project/global/targetHttpsProxies/tp-1",
		map[string]any{
			"sslCertificates": []any{"https://www.googleapis.com/compute/v1/projects/my-project/global/sslCertificates/cert-1"},
		},
	), now)
	core.snapshots["us-central1/forwardingRules/fr-1"] = gcpcommon.AssetToCAISnapshot(mustStructAsset(t,
		caiAssetTypeForwardingRule,
		"//compute.googleapis.com/projects/my-project/regions/us-central1/forwardingRules/fr-1",
		map[string]any{
			"IPAddress": "203.0.113.10",
		},
	), now)
	core.snapshots["us-central1/forwardingRules/fr-int"] = gcpcommon.AssetToCAISnapshot(mustStructAsset(t,
		caiAssetTypeForwardingRule,
		"//compute.googleapis.com/projects/my-project/regions/us-central1/forwardingRules/fr-int",
		map[string]any{
			"IPAddress":  "10.10.0.5",
			"subnetwork": "https://www.googleapis.com/compute/v1/projects/my-project/regions/us-central1/subnetworks/subnet-a",
		},
	), now)

	fetcher := stubCAIFetcher{
		assets: []*assetpb.Asset{
			mustStructAsset(t, caiAssetTypeHealthCheck, "//compute.googleapis.com/projects/my-project/global/healthChecks/hc-1", map[string]any{"name": "hc-1"}),
			mustStructAsset(t, caiAssetTypeHealthCheck, "//compute.googleapis.com/projects/my-project/regions/us-central1/healthChecks/hc-other", map[string]any{"name": "hc-other"}),
			mustStructAsset(t, caiAssetTypeHTTPHealthCheck, "//compute.googleapis.com/projects/my-project/global/httpHealthChecks/legacy-hc", map[string]any{"name": "legacy-hc"}),
			mustStructAsset(t, caiAssetTypeInstanceGroup, "//compute.googleapis.com/projects/my-project/zones/us-central1-a/instanceGroups/ig-1", map[string]any{"name": "ig-1"}),
			mustStructAsset(t, caiAssetTypeInstanceGroup, "//compute.googleapis.com/projects/my-project/zones/us-central1-b/instanceGroups/ig-other", map[string]any{"name": "ig-other"}),
			mustStructAsset(t, caiAssetTypeSecurityPolicy, "//compute.googleapis.com/projects/my-project/global/securityPolicies/sp-1", map[string]any{"name": "sp-1"}),
			mustStructAsset(t, caiAssetTypeSSLCertificate, "//compute.googleapis.com/projects/my-project/global/sslCertificates/cert-1", map[string]any{"name": "cert-1"}),
			mustStructAsset(t, caiAssetTypeAddress, "//compute.googleapis.com/projects/my-project/regions/us-central1/addresses/addr-by-ip", map[string]any{"address": "203.0.113.10"}),
			mustStructAsset(t, caiAssetTypeAddress, "//compute.googleapis.com/projects/my-project/regions/us-central1/addresses/addr-by-user", map[string]any{
				"address":    "10.10.0.5",
				"subnetwork": "https://www.googleapis.com/compute/v1/projects/my-project/regions/us-central1/subnetworks/subnet-a",
				"users":      []any{"https://www.googleapis.com/compute/v1/projects/my-project/regions/us-central1/forwardingRules/fr-int"},
			}),
			mustStructAsset(t, caiAssetTypeAddress, "//compute.googleapis.com/projects/my-project/regions/us-central1/addresses/addr-int-same-subnet", map[string]any{
				"address":    "10.10.0.5",
				"subnetwork": "https://www.googleapis.com/compute/v1/projects/123456789/regions/us-central1/subnetworks/subnet-a",
			}),
			mustStructAsset(t, caiAssetTypeAddress, "//compute.googleapis.com/projects/my-project/regions/us-central1/addresses/addr-int-other-user", map[string]any{
				"address":    "10.10.0.5",
				"subnetwork": "https://www.googleapis.com/compute/v1/projects/my-project/regions/us-central1/subnetworks/subnet-a",
				"users":      []any{"https://www.googleapis.com/compute/v1/projects/my-project/regions/us-central1/forwardingRules/fr-other"},
			}),
			mustStructAsset(t, caiAssetTypeAddress, "//compute.googleapis.com/projects/my-project/regions/us-central1/addresses/addr-int-other-subnet", map[string]any{
				"address":    "10.10.0.5",
				"subnetwork": "https://www.googleapis.com/compute/v1/projects/my-project/regions/us-central1/subnetworks/subnet-b",
			}),
			mustStructAsset(t, caiAssetTypeAddress, "//compute.googleapis.com/projects/my-project/regions/us-west1/addresses/addr-wrong-scope", map[string]any{"address": "203.0.113.10"}),
			mustStructAsset(t, caiAssetTypeGlobalAddress, "//compute.googleapis.com/projects/my-project/global/addresses/addr-by-desc", map[string]any{"description": `{"k8sCluster":"/projects/my-project/locations/us-central1/clusters/cluster-a"}`}),
			mustStructAsset(t, caiAssetTypeFirewall, "//compute.googleapis.com/projects/my-project/global/firewalls/k8s-fw-1", map[string]any{"targetTags": []any{"gke-cluster-a-0123abcd-node"}}),
			mustStructAsset(t, caiAssetTypeFirewall, "//compute.googleapis.com/projects/my-project/global/firewalls/k8s-cluster-id-hc", map[string]any{"description": `{"kubernetes.io/cluster-id":"12345678abcdef00"}`}),
			mustStructAsset(t, caiAssetTypeFirewall, "//compute.googleapis.com/projects/my-project/global/firewalls/gke-cluster-a-vms", map[string]any{"targetTags": []any{"gke-cluster-a-0123abcd-node"}}),
			mustStructAsset(t, caiAssetTypeFirewall, "//compute.googleapis.com/projects/my-project/global/firewalls/k8s-fw-sibling", map[string]any{"targetTags": []any{"gke-cluster-a-2-0123abcd-node"}}),
			mustStructAsset(t, caiAssetTypeFirewall, "//compute.googleapis.com/projects/my-project/global/firewalls/default-allow-ssh", map[string]any{"name": "default-allow-ssh"}),
		},
	}

	got := discoverCAIExtendedLBGraph(t.Context(), fetcher, cluster, now, core)

	// Every resource referenced by the resolved core graph or matching the cluster's strict address/firewall predicates is retained.
	wantIncluded := []string{
		"global/healthChecks/hc-1",
		"global/httpHealthChecks/legacy-hc",
		"us-central1-a/instanceGroups/ig-1",
		"global/securityPolicies/sp-1",
		"global/sslCertificates/cert-1",
		"us-central1/addresses/addr-by-ip",
		"us-central1/addresses/addr-by-user",
		"us-central1/addresses/addr-int-same-subnet",
		"global/addresses/addr-by-desc",
		"global/firewalls/k8s-fw-1",
		"global/firewalls/k8s-cluster-id-hc",
	}
	for _, key := range wantIncluded {
		if _, ok := got.refs[key]; !ok {
			t.Errorf("expected ref %q to be included", key)
		}
		if _, ok := got.snapshots[key]; !ok {
			t.Errorf("expected snapshot %q to be included", key)
		}
	}

	// Unrelated health checks, wrong-scope or cross-VPC/other-user IP addresses, default firewalls, non-LB cluster firewalls, and sibling-cluster firewalls are excluded.
	wantExcluded := []string{
		"us-central1/healthChecks/hc-other",
		"us-central1-b/instanceGroups/ig-other",
		"us-central1/addresses/addr-int-other-user",
		"us-central1/addresses/addr-int-other-subnet",
		"us-west1/addresses/addr-wrong-scope",
		"global/firewalls/gke-cluster-a-vms",
		"global/firewalls/k8s-fw-sibling",
		"global/firewalls/default-allow-ssh",
	}
	for _, key := range wantExcluded {
		if _, ok := got.refs[key]; ok {
			t.Errorf("expected ref %q to be excluded", key)
		}
	}

	// BuildAuditTargetSet incorporates zonal instance group suffixes using /zones/<zone>/instanceGroups/<name>.
	targets := buildAuditTargetSet(auditTargetInputs{extendedRefs: got.refs})
	if !targets.matches(parseComputeResourceRef("projects/my-project/zones/us-central1-a/instanceGroups/ig-1")) {
		t.Errorf("expected zonal instance group ref to match audit target set")
	}
	if _, ok := targets.suffixSet["/zones/us-central1-a/instanceGroups/ig-1"]; !ok {
		t.Errorf("expected /zones/us-central1-a/instanceGroups/ig-1 suffix in target set")
	}
}

func TestExtendedCAIGraph_NotPulledByCoreInventories(t *testing.T) {
	// Resolving the forwarding rule inventory (used by L7/L4 traffic features) must not pull in caiExtendedLBGraphTask.
	available := append([]coretask.UntypedTask(nil), Module.Tasks...)
	available = append(available, newTestSharedInventoryTasks()...)
	available = append(available,
		coretask.DefineConstant(k8scommon.ClusterIdentityTaskID, k8scommon.GoogleCloudClusterIdentity{}),
		coretask.DefineConstant(gcpcommon.APIClientFactoryTaskID, nil),
		coretask.DefineConstant(gcpcommon.APIClientCallOptionsInjectorTaskID, nil),
		coretask.DefineConstant(gcpcommon.InputStartTimeTaskID, time.Time{}),
		coretask.DefineConstant(k8saudit.ManifestGeneratorTaskID, k8saudit.ResourceManifestLogGroupMap{}),
		coretask.DefineConstant(taskid.NewImplementationID(k8saudit.K8sAuditLogParserTailRef, "test"), struct{}{}),
	)
	resolved, err := coretask.ResolveGraph([]coretask.UntypedTask{forwardingRuleToEntryInventoryTask}, available, nil)
	if err != nil {
		t.Fatalf("ResolveGraph() error = %v", err)
	}
	for _, rt := range resolved.GetAll() {
		if rt.UntypedID().String() == caiExtendedLBGraphTaskID.String() {
			t.Fatalf("caiExtendedLBGraphTask was unexpectedly pulled into core LB inventory graph")
		}
	}
}
