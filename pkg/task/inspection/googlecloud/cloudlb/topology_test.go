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

package cloudlb

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
)

func TestNewLBTopology(t *testing.T) {
	// NewLBTopology initializes all six mapping tables as non-nil empty maps.
	topo := NewLBTopology()
	want := &LBTopology{
		ForwardingRuleToEntry:   map[string]*k8saudit.ResourceIdentity{},
		URLMapToEntry:           map[string]*k8saudit.ResourceIdentity{},
		TargetProxyToEntry:      map[string]*k8saudit.ResourceIdentity{},
		BackendServiceToService: map[string]*k8saudit.ResourceIdentity{},
		NEGToService:            map[string]*k8saudit.ResourceIdentity{},
		VIPToResource:           map[string]*k8saudit.ResourceIdentity{},
	}
	if diff := cmp.Diff(want, topo); diff != "" {
		t.Errorf("NewLBTopology() diff (-want +got):\n%s", diff)
	}
}

func TestMergeLBTopologies(t *testing.T) {
	gwA := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "gw-a"}
	gwB := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "gw-b"}
	svcA := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "svc-a"}
	svcB := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app-ns", Name: "svc-b"}

	first := &LBTopology{
		ForwardingRuleToEntry:   map[string]*k8saudit.ResourceIdentity{"fr-1": gwA, "fr-shared": gwA},
		URLMapToEntry:           map[string]*k8saudit.ResourceIdentity{"um-1": gwA},
		TargetProxyToEntry:      map[string]*k8saudit.ResourceIdentity{"tp-1": gwA},
		BackendServiceToService: map[string]*k8saudit.ResourceIdentity{"bs-1": svcA},
		NEGToService:            map[string]*k8saudit.ResourceIdentity{"neg-1": svcA},
		VIPToResource:           map[string]*k8saudit.ResourceIdentity{"203.0.113.10": gwA},
	}
	second := &LBTopology{
		ForwardingRuleToEntry:   map[string]*k8saudit.ResourceIdentity{"fr-shared": gwB, "fr-nil": nil, "fr-1": nil},
		URLMapToEntry:           map[string]*k8saudit.ResourceIdentity{"um-2": gwB},
		TargetProxyToEntry:      map[string]*k8saudit.ResourceIdentity{"tp-2": gwB},
		BackendServiceToService: map[string]*k8saudit.ResourceIdentity{"bs-2": svcB},
		NEGToService:            map[string]*k8saudit.ResourceIdentity{"neg-2": svcB},
		VIPToResource:           map[string]*k8saudit.ResourceIdentity{"198.51.100.1": svcB},
	}

	testCases := []struct {
		desc   string
		inputs []*LBTopology
		want   *LBTopology
	}{
		// Merging no topologies returns an empty initialized LBTopology.
		{
			desc:   "no inputs",
			inputs: nil,
			want:   NewLBTopology(),
		},
		// Merging only nil topologies returns an empty initialized LBTopology.
		{
			desc:   "nil inputs only",
			inputs: []*LBTopology{nil, nil},
			want:   NewLBTopology(),
		},
		// Merging multiple topologies combines all maps, ignores nil values, and gives later non-nil entries precedence.
		{
			desc:   "merges multiple topologies and ignores nil values",
			inputs: []*LBTopology{nil, first, second, nil},
			want: &LBTopology{
				ForwardingRuleToEntry:   map[string]*k8saudit.ResourceIdentity{"fr-1": gwA, "fr-shared": gwB},
				URLMapToEntry:           map[string]*k8saudit.ResourceIdentity{"um-1": gwA, "um-2": gwB},
				TargetProxyToEntry:      map[string]*k8saudit.ResourceIdentity{"tp-1": gwA, "tp-2": gwB},
				BackendServiceToService: map[string]*k8saudit.ResourceIdentity{"bs-1": svcA, "bs-2": svcB},
				NEGToService:            map[string]*k8saudit.ResourceIdentity{"neg-1": svcA, "neg-2": svcB},
				VIPToResource:           map[string]*k8saudit.ResourceIdentity{"203.0.113.10": gwA, "198.51.100.1": svcB},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			got := MergeLBTopologies(tc.inputs...)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("MergeLBTopologies() diff (-want +got):\n%s", diff)
			}
		})
	}

	// Mutating the merged topology must not affect the original input topologies.
	t.Run("does not mutate input topologies", func(t *testing.T) {
		merged := MergeLBTopologies(first)
		merged.ForwardingRuleToEntry["fr-new"] = gwB
		if _, exists := first.ForwardingRuleToEntry["fr-new"]; exists {
			t.Errorf("mutating merged topology unexpectedly modified input ForwardingRuleToEntry")
		}
	})
}

func TestLBTopology_SortedNames(t *testing.T) {
	gw := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "my-gateway"}
	svc := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "my-service"}

	populated := &LBTopology{
		ForwardingRuleToEntry:   map[string]*k8saudit.ResourceIdentity{"fr-z": gw, "fr-a": gw, "fr-m": gw},
		URLMapToEntry:           map[string]*k8saudit.ResourceIdentity{"um-b": gw, "um-a": gw},
		BackendServiceToService: map[string]*k8saudit.ResourceIdentity{"bs-2": svc, "bs-1": svc},
		NEGToService:            map[string]*k8saudit.ResourceIdentity{"neg-c": svc, "neg-a": svc, "neg-b": svc},
	}

	testCases := []struct {
		desc    string
		topo    *LBTopology
		wantFR  []string
		wantUM  []string
		wantBS  []string
		wantNEG []string
	}{
		// Nil topology returns nil slices for all name list helpers.
		{
			desc: "nil topology",
			topo: nil,
		},
		// Empty topology returns nil slices for all name list helpers.
		{
			desc: "empty topology",
			topo: NewLBTopology(),
		},
		// Populated topology returns lexicographically sorted names for each map.
		{
			desc:    "populated topology returns sorted names",
			topo:    populated,
			wantFR:  []string{"fr-a", "fr-m", "fr-z"},
			wantUM:  []string{"um-a", "um-b"},
			wantBS:  []string{"bs-1", "bs-2"},
			wantNEG: []string{"neg-a", "neg-b", "neg-c"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if diff := cmp.Diff(tc.wantFR, tc.topo.AllForwardingRuleNames()); diff != "" {
				t.Errorf("AllForwardingRuleNames() diff (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantUM, tc.topo.AllURLMapNames()); diff != "" {
				t.Errorf("AllURLMapNames() diff (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantBS, tc.topo.AllBackendServiceNames()); diff != "" {
				t.Errorf("AllBackendServiceNames() diff (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantNEG, tc.topo.AllNEGNames()); diff != "" {
				t.Errorf("AllNEGNames() diff (-want +got):\n%s", diff)
			}
		})
	}
}

func TestLBTopology_ResolveEntry(t *testing.T) {
	frEntry := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "gw-fr"}
	umEntry := &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: "default", Name: "ing-um"}
	tpEntry := &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: "default", Name: "ing-tp"}

	topo := &LBTopology{
		ForwardingRuleToEntry: map[string]*k8saudit.ResourceIdentity{"": frEntry, "fr-1": frEntry},
		URLMapToEntry:         map[string]*k8saudit.ResourceIdentity{"": umEntry, "um-1": umEntry},
		TargetProxyToEntry:    map[string]*k8saudit.ResourceIdentity{"": tpEntry, "tp-1": tpEntry},
	}

	testCases := []struct {
		desc           string
		topo           *LBTopology
		forwardingRule string
		urlMap         string
		targetProxy    string
		want           *k8saudit.ResourceIdentity
		wantOK         bool
	}{
		// Nil topology returns (nil, false) even when keys are provided.
		{
			desc:           "nil topology",
			topo:           nil,
			forwardingRule: "fr-1",
			wantOK:         false,
		},
		// ForwardingRule takes highest precedence when all three keys match.
		{
			desc:           "forwarding rule takes precedence over url map and target proxy",
			topo:           topo,
			forwardingRule: "fr-1",
			urlMap:         "um-1",
			targetProxy:    "tp-1",
			want:           frEntry,
			wantOK:         true,
		},
		// URLMap is used when forwardingRule does not match or is empty.
		{
			desc:           "falls back to url map when forwarding rule misses",
			topo:           topo,
			forwardingRule: "unknown-fr",
			urlMap:         "um-1",
			targetProxy:    "tp-1",
			want:           umEntry,
			wantOK:         true,
		},
		// TargetProxy is used when both forwardingRule and urlMap are empty or miss.
		{
			desc:        "falls back to target proxy when forwarding rule and url map are empty",
			topo:        topo,
			targetProxy: "tp-1",
			want:        tpEntry,
			wantOK:      true,
		},
		// Empty lookup keys do not match even if an empty key exists in maps.
		{
			desc:   "empty keys do not match",
			topo:   topo,
			wantOK: false,
		},
		// Unknown keys across all maps return (nil, false).
		{
			desc:           "all keys unmatched",
			topo:           topo,
			forwardingRule: "missing-fr",
			urlMap:         "missing-um",
			targetProxy:    "missing-tp",
			wantOK:         false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			got, ok := tc.topo.ResolveEntry(tc.forwardingRule, tc.urlMap, tc.targetProxy)
			if ok != tc.wantOK {
				t.Fatalf("ResolveEntry() ok = %t, want %t", ok, tc.wantOK)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ResolveEntry() diff (-want +got):\n%s", diff)
			}
		})
	}
}

func TestLBTopology_ResolveService(t *testing.T) {
	negSvc := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "svc-neg"}
	bsSvc := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "svc-bs"}
	vipSvc := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "svc-vip"}

	topo := &LBTopology{
		NEGToService:            map[string]*k8saudit.ResourceIdentity{"": negSvc, "neg-1": negSvc},
		BackendServiceToService: map[string]*k8saudit.ResourceIdentity{"": bsSvc, "bs-1": bsSvc},
		VIPToResource:           map[string]*k8saudit.ResourceIdentity{"": vipSvc, "203.0.113.10": vipSvc},
	}

	testCases := []struct {
		desc           string
		topo           *LBTopology
		negName        string
		backendService string
		vip            string
		want           *k8saudit.ResourceIdentity
		wantOK         bool
	}{
		// Nil topology returns (nil, false).
		{
			desc:    "nil topology",
			topo:    nil,
			negName: "neg-1",
			wantOK:  false,
		},
		// NEG takes highest precedence when NEG, backend service, and VIP all match.
		{
			desc:           "NEG takes precedence over backend service and VIP",
			topo:           topo,
			negName:        "neg-1",
			backendService: "bs-1",
			vip:            "203.0.113.10",
			want:           negSvc,
			wantOK:         true,
		},
		// BackendService fallback resolves when NEG is empty (Regional ALB zero-backend case).
		{
			desc:           "falls back to backend service when NEG is empty",
			topo:           topo,
			negName:        "",
			backendService: "bs-1",
			vip:            "203.0.113.10",
			want:           bsSvc,
			wantOK:         true,
		},
		// VIP fallback resolves when NEG and backend service do not match.
		{
			desc:           "falls back to VIP when NEG and backend service miss",
			topo:           topo,
			negName:        "missing-neg",
			backendService: "missing-bs",
			vip:            "203.0.113.10",
			want:           vipSvc,
			wantOK:         true,
		},
		// Empty keys do not match even if empty keys exist in maps.
		{
			desc:   "empty keys do not match",
			topo:   topo,
			wantOK: false,
		},
		// Unmatched keys across all maps return (nil, false).
		{
			desc:           "all keys unmatched",
			topo:           topo,
			negName:        "missing-neg",
			backendService: "missing-bs",
			vip:            "198.51.100.1",
			wantOK:         false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			got, ok := tc.topo.ResolveService(tc.negName, tc.backendService, tc.vip)
			if ok != tc.wantOK {
				t.Fatalf("ResolveService() ok = %t, want %t", ok, tc.wantOK)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ResolveService() diff (-want +got):\n%s", diff)
			}
		})
	}
}
