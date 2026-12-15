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
	"slices"

	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
)

// LBTopology stores mappings from Google Cloud Load Balancing resources to Kubernetes resource identities.
type LBTopology struct {
	// ForwardingRuleToEntry maps a Compute Engine forwarding rule name to its Kubernetes entry resource (Gateway, Ingress, or Service).
	ForwardingRuleToEntry map[string]*k8saudit.ResourceIdentity
	// URLMapToEntry maps a Compute Engine URL map name to its Kubernetes entry resource (Gateway or Ingress).
	URLMapToEntry map[string]*k8saudit.ResourceIdentity
	// TargetProxyToEntry maps a Compute Engine target proxy name to its Kubernetes entry resource (Gateway or Ingress).
	TargetProxyToEntry map[string]*k8saudit.ResourceIdentity
	// BackendServiceToService maps a Compute Engine backend service name to its backing Kubernetes Service identity.
	BackendServiceToService map[string]*k8saudit.ResourceIdentity
	// NEGToService maps a Compute Engine Network Endpoint Group name to its backing Kubernetes Service identity.
	NEGToService map[string]*k8saudit.ResourceIdentity
	// VIPToResource maps a load balancer virtual IP address to its Kubernetes resource identity.
	VIPToResource map[string]*k8saudit.ResourceIdentity
}

// NewLBTopology creates an initialized empty LBTopology with all maps allocated.
func NewLBTopology() *LBTopology {
	return &LBTopology{
		ForwardingRuleToEntry:   make(map[string]*k8saudit.ResourceIdentity),
		URLMapToEntry:           make(map[string]*k8saudit.ResourceIdentity),
		TargetProxyToEntry:      make(map[string]*k8saudit.ResourceIdentity),
		BackendServiceToService: make(map[string]*k8saudit.ResourceIdentity),
		NEGToService:            make(map[string]*k8saudit.ResourceIdentity),
		VIPToResource:           make(map[string]*k8saudit.ResourceIdentity),
	}
}

// MergeLBTopologies merges multiple LBTopology instances into a new LBTopology without mutating inputs.
// Nil topologies and nil map values are ignored; later topologies take precedence on key conflicts.
func MergeLBTopologies(topologies ...*LBTopology) *LBTopology {
	merged := NewLBTopology()
	for _, topo := range topologies {
		if topo == nil {
			continue
		}
		mergeResourceMap(merged.ForwardingRuleToEntry, topo.ForwardingRuleToEntry)
		mergeResourceMap(merged.URLMapToEntry, topo.URLMapToEntry)
		mergeResourceMap(merged.TargetProxyToEntry, topo.TargetProxyToEntry)
		mergeResourceMap(merged.BackendServiceToService, topo.BackendServiceToService)
		mergeResourceMap(merged.NEGToService, topo.NEGToService)
		mergeResourceMap(merged.VIPToResource, topo.VIPToResource)
	}
	return merged
}

// AllForwardingRuleNames returns all known forwarding rule names in sorted order, or nil if t is nil.
func (t *LBTopology) AllForwardingRuleNames() []string {
	if t == nil {
		return nil
	}
	return sortedMapKeys(t.ForwardingRuleToEntry)
}

// AllURLMapNames returns all known URL map names in sorted order, or nil if t is nil.
func (t *LBTopology) AllURLMapNames() []string {
	if t == nil {
		return nil
	}
	return sortedMapKeys(t.URLMapToEntry)
}

// AllBackendServiceNames returns all known backend service names in sorted order, or nil if t is nil.
func (t *LBTopology) AllBackendServiceNames() []string {
	if t == nil {
		return nil
	}
	return sortedMapKeys(t.BackendServiceToService)
}

// AllNEGNames returns all known NEG names in sorted order, or nil if t is nil.
func (t *LBTopology) AllNEGNames() []string {
	if t == nil {
		return nil
	}
	return sortedMapKeys(t.NEGToService)
}

// ResolveEntry resolves the Kubernetes entry resource (Gateway, Ingress, or Service) for a load balancer request.
// Checks ForwardingRuleToEntry, then URLMapToEntry, then TargetProxyToEntry, returning (nil, false) if t is nil or unmatched.
func (t *LBTopology) ResolveEntry(forwardingRule, urlMap, targetProxy string) (*k8saudit.ResourceIdentity, bool) {
	if t == nil {
		return nil, false
	}
	if id := lookupResource(t.ForwardingRuleToEntry, forwardingRule); id != nil {
		return id, true
	}
	if id := lookupResource(t.URLMapToEntry, urlMap); id != nil {
		return id, true
	}
	if id := lookupResource(t.TargetProxyToEntry, targetProxy); id != nil {
		return id, true
	}
	return nil, false
}

// ResolveService resolves the backing Kubernetes Service identity for a load balancer request.
// Checks NEGToService, then BackendServiceToService, then VIPToResource, returning (nil, false) if t is nil or unmatched.
func (t *LBTopology) ResolveService(negName, backendServiceName, vip string) (*k8saudit.ResourceIdentity, bool) {
	if t == nil {
		return nil, false
	}
	if id := lookupResource(t.NEGToService, negName); id != nil {
		return id, true
	}
	if id := lookupResource(t.BackendServiceToService, backendServiceName); id != nil {
		return id, true
	}
	if id := lookupResource(t.VIPToResource, vip); id != nil {
		return id, true
	}
	return nil, false
}

func mergeResourceMap(dst, src map[string]*k8saudit.ResourceIdentity) {
	for k, v := range src {
		if v != nil {
			dst[k] = v
		}
	}
}

func sortedMapKeys(m map[string]*k8saudit.ResourceIdentity) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func lookupResource(m map[string]*k8saudit.ResourceIdentity, key string) *k8saudit.ResourceIdentity {
	if key == "" {
		return nil
	}
	return m[key]
}
