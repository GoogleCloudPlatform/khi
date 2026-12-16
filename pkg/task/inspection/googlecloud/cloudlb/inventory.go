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
	"strings"

	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
)

// GlobalResourceScope is the scope prefix used for global Compute Engine load balancing resource keys.
const GlobalResourceScope = "global"

var (
	// TagForwardingRuleToEntryDiscovery is the task tag for discovery tasks mapping scoped forwarding rule keys ("global/<name>" or "<region>/<name>") to Kubernetes entry resources.
	TagForwardingRuleToEntryDiscovery = coretask.NewTag[ResourceIdentityMap]("googlecloud-cloudlb-forwarding-rule-to-entry-discovery")

	// ForwardingRuleToEntryInventoryTaskID is the task ID for the inventory task aggregating scoped forwarding rule keys ("global/<name>" or "<region>/<name>") to Kubernetes entry resource mappings.
	ForwardingRuleToEntryInventoryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "forwarding-rule-to-entry-inventory")

	// TagURLMapToEntryDiscovery is the task tag for discovery tasks mapping scoped URL map keys ("global/<name>" or "<region>/<name>") to Kubernetes entry resources.
	TagURLMapToEntryDiscovery = coretask.NewTag[ResourceIdentityMap]("googlecloud-cloudlb-url-map-to-entry-discovery")

	// URLMapToEntryInventoryTaskID is the task ID for the inventory task aggregating scoped URL map keys ("global/<name>" or "<region>/<name>") to Kubernetes entry resource mappings.
	URLMapToEntryInventoryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "url-map-to-entry-inventory")

	// TagTargetProxyToEntryDiscovery is the task tag for discovery tasks mapping scoped target proxy keys ("global/<name>" or "<region>/<name>") to Kubernetes entry resources.
	TagTargetProxyToEntryDiscovery = coretask.NewTag[ResourceIdentityMap]("googlecloud-cloudlb-target-proxy-to-entry-discovery")

	// TargetProxyToEntryInventoryTaskID is the task ID for the inventory task aggregating scoped target proxy keys ("global/<name>" or "<region>/<name>") to Kubernetes entry resource mappings.
	TargetProxyToEntryInventoryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "target-proxy-to-entry-inventory")

	// TagNEGToServiceDiscovery is the task tag for discovery tasks mapping unscoped Compute Engine NEG short names to backing core/v1 Kubernetes Services.
	// NEGs are zonal and share the same short name across zones.
	TagNEGToServiceDiscovery = coretask.NewTag[ResourceIdentityMap]("googlecloud-cloudlb-neg-to-service-discovery")

	// NEGToServiceInventoryTaskID is the task ID for the inventory task aggregating unscoped NEG short name to core/v1 Kubernetes Service mappings.
	NEGToServiceInventoryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "neg-to-service-inventory")

	// TagBackendServiceToServiceDiscovery is the task tag for discovery tasks mapping Compute Engine BackendServices to backing Kubernetes Services.
	// Keys prefer scoped "global/<name>" or "<region>/<name>" form, with unscoped "<name>" fallback entries synthesized from k8scommon.NEGToBackendServiceMap joins.
	TagBackendServiceToServiceDiscovery = coretask.NewTag[ResourceIdentityMap]("googlecloud-cloudlb-backend-service-to-service-discovery")

	// BackendServiceToServiceInventoryTaskID is the task ID for the inventory task aggregating BackendService to Kubernetes Service mappings.
	// Callers should look up scoped "global/<name>" or "<region>/<name>" keys first and fall back to the unscoped "<name>".
	BackendServiceToServiceInventoryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "backend-service-to-service-inventory")

	// TagTargetPoolToServiceDiscovery is the task tag for discovery tasks mapping scoped regional target pool keys ("<region>/<name>") to backing Kubernetes Services.
	TagTargetPoolToServiceDiscovery = coretask.NewTag[ResourceIdentityMap]("googlecloud-cloudlb-target-pool-to-service-discovery")

	// TargetPoolToServiceInventoryTaskID is the task ID for the inventory task aggregating scoped regional target pool keys ("<region>/<name>") to Kubernetes Service mappings.
	TargetPoolToServiceInventoryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "target-pool-to-service-inventory")
)

// ResourceIdentityMap maps a Cloud Load Balancing resource key to its associated Kubernetes resource identity.
type ResourceIdentityMap = map[string]*k8saudit.ResourceIdentity

// FormatScopedResourceKey returns a scope-qualified Cloud Load Balancing resource key ("<scope>/<name>").
// Returns an empty string if either scope or name is empty after trimming whitespace.
func FormatScopedResourceKey(scope, name string) string {
	s := strings.TrimSpace(scope)
	n := strings.TrimSpace(name)
	if s == "" || n == "" {
		return ""
	}
	return s + "/" + n
}

// MergeResourceIdentityMaps merges multiple ResourceIdentityMap instances into a newly allocated map without mutating inputs.
// Ignores nil maps, empty keys, and nil values; later maps take precedence on key conflicts.
func MergeResourceIdentityMaps(maps ...ResourceIdentityMap) ResourceIdentityMap {
	merged := make(ResourceIdentityMap)
	for _, m := range maps {
		for k, v := range m {
			if k == "" || v == nil {
				continue
			}
			merged[k] = v
		}
	}
	return merged
}

// SortedResourceIdentityKeys returns the keys of m in lexicographical order, or nil if m is empty.
func SortedResourceIdentityKeys(m ResourceIdentityMap) []string {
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
