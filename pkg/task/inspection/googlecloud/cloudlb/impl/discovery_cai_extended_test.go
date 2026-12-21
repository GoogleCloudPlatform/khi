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
	"slices"
	"testing"
	"time"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"
	"github.com/google/go-cmp/cmp"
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

// TestDiscoverCAIExtendedLBGraph verifies cluster-scoped discovery of auxiliary Compute Engine LB resources, cross-VPC address isolation, selfLink fallbacks, and audit target integration.
func TestDiscoverCAIExtendedLBGraph(t *testing.T) {
	now := time.Date(2026, 12, 15, 2, 10, 0, 0, time.UTC)
	cluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "my-project",
		ClusterName: "cluster-a",
		Location:    "us-central1",
	}

	core := newCAIResolvedLBGraph()
	core.kubeSystemUID = "12345678-abcd-ef00-1111-222233334444"
	core.forwardingRuleToEntry["us-central1/fr-entry-only"] = newServiceIdentity("app", "svc")
	core.snapshots["nil-resource"] = gcpcommon.AssetToCAISnapshot(&assetpb.Asset{AssetType: caiAssetTypeBackendService}, now)
	core.snapshots["global/backendServices/bs-1"] = gcpcommon.AssetToCAISnapshot(mustStructAsset(t,
		caiAssetTypeBackendService,
		"//compute.googleapis.com/projects/my-project/global/backendServices/bs-1",
		map[string]any{
			"healthChecks": []any{
				"https://www.googleapis.com/compute/v1/projects/my-project/global/healthChecks/hc-1",
				// Referenced healthCheck omitted from CAI listing verifies seed refs are still preserved for audit queries.
				"https://www.googleapis.com/compute/v1/projects/my-project/global/healthChecks/hc-deleted",
			},
			"securityPolicy": "https://www.googleapis.com/compute/v1/projects/my-project/global/securityPolicies/sp-1",
			"backends": []any{
				map[string]any{"group": "https://www.googleapis.com/compute/v1/projects/my-project/zones/us-central1-a/instanceGroups/ig-1"},
			},
		},
	), now)
	// Core snapshot with empty asset.Name falls back to selfLink.
	core.snapshots["us-central1/targetPools/pool-1"] = gcpcommon.AssetToCAISnapshot(mustStructAsset(t,
		caiAssetTypeTargetPool,
		"",
		map[string]any{
			"selfLink":     "https://www.googleapis.com/compute/v1/projects/my-project/regions/us-central1/targetPools/pool-1",
			"healthChecks": []any{"https://www.googleapis.com/compute/v1/projects/my-project/global/httpHealthChecks/legacy-hc"},
		},
	), now)
	// Non-proxy core asset (urlMap) with an unexpected sslCertificates field must not seed certificates.
	core.snapshots["global/urlMaps/um-1"] = gcpcommon.AssetToCAISnapshot(mustStructAsset(t,
		caiAssetTypeURLMap,
		"//compute.googleapis.com/projects/my-project/global/urlMaps/um-1",
		map[string]any{
			"sslCertificates": []any{"https://www.googleapis.com/compute/v1/projects/my-project/global/sslCertificates/cert-from-non-proxy"},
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
			// Nil resource data, unparseable names, and unknown asset types are ignored safely.
			{AssetType: caiAssetTypeHealthCheck, Name: "//compute.googleapis.com/projects/my-project/global/healthChecks/hc-nil"},
			mustStructAsset(t, caiAssetTypeHealthCheck, "invalid-name", map[string]any{"name": "bad"}),
			mustStructAsset(t, "compute.googleapis.com/UnknownType", "//compute.googleapis.com/projects/my-project/global/unknown/u1", map[string]any{"name": "u1"}),
			mustStructAsset(t, caiAssetTypeHealthCheck, "//compute.googleapis.com/projects/my-project/global/healthChecks/hc-1", map[string]any{"name": "hc-1"}),
			mustStructAsset(t, caiAssetTypeHealthCheck, "//compute.googleapis.com/projects/my-project/regions/us-central1/healthChecks/hc-other", map[string]any{"name": "hc-other"}),
			// Extended asset with empty Name resolves via selfLink.
			mustStructAsset(t, caiAssetTypeHTTPHealthCheck, "", map[string]any{
				"selfLink": "https://www.googleapis.com/compute/v1/projects/my-project/global/httpHealthChecks/legacy-hc",
			}),
			mustStructAsset(t, caiAssetTypeInstanceGroup, "//compute.googleapis.com/projects/my-project/zones/us-central1-a/instanceGroups/ig-1", map[string]any{"name": "ig-1"}),
			mustStructAsset(t, caiAssetTypeInstanceGroup, "//compute.googleapis.com/projects/my-project/zones/us-central1-b/instanceGroups/ig-other", map[string]any{"name": "ig-other"}),
			mustStructAsset(t, caiAssetTypeSecurityPolicy, "//compute.googleapis.com/projects/my-project/global/securityPolicies/sp-1", map[string]any{"name": "sp-1"}),
			mustStructAsset(t, caiAssetTypeSSLCertificate, "//compute.googleapis.com/projects/my-project/global/sslCertificates/cert-1", map[string]any{"name": "cert-1"}),
			mustStructAsset(t, caiAssetTypeSSLCertificate, "//compute.googleapis.com/projects/my-project/global/sslCertificates/cert-from-non-proxy", map[string]any{"name": "cert-from-non-proxy"}),
			mustStructAsset(t, caiAssetTypeAddress, "//compute.googleapis.com/projects/my-project/regions/us-central1/addresses/addr-by-ip", map[string]any{"address": "203.0.113.10"}),
			mustStructAsset(t, caiAssetTypeAddress, "//compute.googleapis.com/projects/my-project/regions/us-central1/addresses/addr-empty-ip", map[string]any{}),
			mustStructAsset(t, caiAssetTypeAddress, "//compute.googleapis.com/projects/my-project/regions/us-central1/addresses/addr-by-entry-user", map[string]any{
				"address": "10.10.0.99",
				"users":   []any{"https://www.googleapis.com/compute/v1/projects/my-project/regions/us-central1/forwardingRules/fr-entry-only"},
			}),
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
			mustStructAsset(t, caiAssetTypeFirewall, "//compute.googleapis.com/projects/my-project/global/firewalls/k8s-fw-1", map[string]any{"targetTags": []any{"unrelated-tag", "gke-cluster-a-019af-node"}}),
			mustStructAsset(t, caiAssetTypeFirewall, "//compute.googleapis.com/projects/my-project/global/firewalls/k8s-cluster-id-hc", map[string]any{"description": `{"kubernetes.io/cluster-id":"12345678"}`}),
			mustStructAsset(t, caiAssetTypeFirewall, "//compute.googleapis.com/projects/my-project/global/firewalls/k8s-fw-bad-tags", map[string]any{"targetTags": []any{"gke-cluster-a--node", "gke-cluster-a-abcd", "other-abcd-node"}}),
			mustStructAsset(t, caiAssetTypeFirewall, "//compute.googleapis.com/projects/my-project/global/firewalls/gke-cluster-a-vms", map[string]any{"targetTags": []any{"gke-cluster-a-0123abcd-node"}}),
			mustStructAsset(t, caiAssetTypeFirewall, "//compute.googleapis.com/projects/my-project/global/firewalls/k8s-fw-sibling", map[string]any{"targetTags": []any{"gke-cluster-a-2-0123abcd-node"}}),
			mustStructAsset(t, caiAssetTypeFirewall, "//compute.googleapis.com/projects/my-project/global/firewalls/default-allow-ssh", map[string]any{"name": "default-allow-ssh"}),
		},
	}

	got := discoverCAIExtendedLBGraph(t.Context(), fetcher, cluster, now, core)

	wantSnapKeys := []string{
		"global/addresses/addr-by-desc",
		"global/firewalls/k8s-cluster-id-hc",
		"global/firewalls/k8s-fw-1",
		"global/healthChecks/hc-1",
		"global/httpHealthChecks/legacy-hc",
		"global/securityPolicies/sp-1",
		"global/sslCertificates/cert-1",
		"us-central1-a/instanceGroups/ig-1",
		"us-central1/addresses/addr-by-entry-user",
		"us-central1/addresses/addr-by-ip",
		"us-central1/addresses/addr-by-user",
		"us-central1/addresses/addr-int-same-subnet",
	}
	wantRefKeys := append(append([]string(nil), wantSnapKeys...), "global/healthChecks/hc-deleted")
	slices.Sort(wantRefKeys)

	gotRefKeys := make([]string, 0, len(got.refs))
	for k := range got.refs {
		gotRefKeys = append(gotRefKeys, k)
	}
	slices.Sort(gotRefKeys)
	if diff := cmp.Diff(wantRefKeys, gotRefKeys); diff != "" {
		t.Errorf("discoverCAIExtendedLBGraph().refs keys mismatch (-want +got):\n%s", diff)
	}

	gotSnapKeys := make([]string, 0, len(got.snapshots))
	for k := range got.snapshots {
		gotSnapKeys = append(gotSnapKeys, k)
	}
	slices.Sort(gotSnapKeys)
	if diff := cmp.Diff(wantSnapKeys, gotSnapKeys); diff != "" {
		t.Errorf("discoverCAIExtendedLBGraph().snapshots keys mismatch (-want +got):\n%s", diff)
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

// TestFormatScopedAddressKey verifies scoped IP/subnetwork key formatting and empty-input boundaries.
func TestFormatScopedAddressKey(t *testing.T) {
	addrData, err := structpb.NewStruct(map[string]any{
		"address":    "10.10.0.5",
		"subnetwork": "https://www.googleapis.com/compute/v1/projects/p/regions/us-central1/subnetworks/sub-a",
	})
	if err != nil {
		t.Fatalf("NewStruct() error = %v", err)
	}

	testCases := []struct {
		desc  string
		scope string
		field string
		want  string
	}{
		// Valid scope, subnetwork, and IP produce a normalized scoped address key.
		{
			desc:  "scoped address with subnetwork",
			scope: "us-central1",
			field: "address",
			want:  "us-central1/us-central1/subnetworks/sub-a/10.10.0.5",
		},
		// Empty scope returns empty string instead of an unscoped key.
		{
			desc:  "empty scope returns empty",
			scope: "",
			field: "address",
			want:  "",
		},
		// Missing IP field returns empty string.
		{
			desc:  "missing IP field returns empty",
			scope: "us-central1",
			field: "missing",
			want:  "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := formatScopedAddressKey(tc.scope, addrData, tc.field); got != tc.want {
				t.Errorf("formatScopedAddressKey(%q, _, %q) = %q, want %q", tc.scope, tc.field, got, tc.want)
			}
		})
	}
}

// TestMatchesClusterID verifies dash-insensitive prefix matching and minimum length guards against kube-system UID.
func TestMatchesClusterID(t *testing.T) {
	const uid = "12345678-abcd-ef00-1111-222233334444"
	testCases := []struct {
		desc      string
		clusterID string
		uid       string
		want      bool
	}{
		// 8-character prefix matches the kube-system UID.
		{desc: "8-char prefix", clusterID: "12345678", uid: uid, want: true},
		// Dashed cluster-id matches after dash normalization.
		{desc: "dashed prefix", clusterID: "12345678-abcd", uid: uid, want: true},
		// Shorter than 8 normalized characters is rejected to avoid accidental prefix collisions.
		{desc: "7-char prefix rejected", clusterID: "1234567", uid: uid, want: false},
		// Empty kube-system UID never matches.
		{desc: "empty uid rejected", clusterID: "12345678", uid: "", want: false},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := matchesClusterID(tc.clusterID, tc.uid); got != tc.want {
				t.Errorf("matchesClusterID(%q, %q) = %v, want %v", tc.clusterID, tc.uid, got, tc.want)
			}
		})
	}
}

// TestExtendedCAIGraph_NotPulledByCoreInventories verifies that resolving core LB traffic inventories does not pull in caiExtendedLBGraphTask.
func TestExtendedCAIGraph_NotPulledByCoreInventories(t *testing.T) {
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
