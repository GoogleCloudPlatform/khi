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

	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
)

var (
	// TagForwardingRuleToEntryDiscovery is the task tag for discovery tasks mapping Compute Engine forwarding rule names to Kubernetes entry resources.
	TagForwardingRuleToEntryDiscovery = coretask.NewTag[ResourceIdentityMap]("googlecloud-cloudlb-forwarding-rule-to-entry-discovery")

	// ForwardingRuleToEntryInventoryTaskID is the task ID for the inventory task aggregating forwarding rule to Kubernetes entry resource mappings.
	ForwardingRuleToEntryInventoryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "forwarding-rule-to-entry-inventory")

	// TagURLMapToEntryDiscovery is the task tag for discovery tasks mapping Compute Engine URL map names to Kubernetes entry resources.
	TagURLMapToEntryDiscovery = coretask.NewTag[ResourceIdentityMap]("googlecloud-cloudlb-url-map-to-entry-discovery")

	// URLMapToEntryInventoryTaskID is the task ID for the inventory task aggregating URL map to Kubernetes entry resource mappings.
	URLMapToEntryInventoryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "url-map-to-entry-inventory")

	// TagTargetProxyToEntryDiscovery is the task tag for discovery tasks mapping Compute Engine target proxy names to Kubernetes entry resources.
	TagTargetProxyToEntryDiscovery = coretask.NewTag[ResourceIdentityMap]("googlecloud-cloudlb-target-proxy-to-entry-discovery")

	// TargetProxyToEntryInventoryTaskID is the task ID for the inventory task aggregating target proxy to Kubernetes entry resource mappings.
	TargetProxyToEntryInventoryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "target-proxy-to-entry-inventory")

	// TagNEGToServiceDiscovery is the task tag for discovery tasks mapping Compute Engine NEG names to backing core/v1 Kubernetes Services.
	TagNEGToServiceDiscovery = coretask.NewTag[ResourceIdentityMap]("googlecloud-cloudlb-neg-to-service-discovery")

	// NEGToServiceInventoryTaskID is the task ID for the inventory task aggregating NEG name to core/v1 Kubernetes Service mappings.
	NEGToServiceInventoryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "neg-to-service-inventory")

	// TagBackendServiceToServiceDiscovery is the task tag for discovery tasks mapping Compute Engine backend service names to backing Kubernetes Services.
	TagBackendServiceToServiceDiscovery = coretask.NewTag[ResourceIdentityMap]("googlecloud-cloudlb-backend-service-to-service-discovery")

	// BackendServiceToServiceInventoryTaskID is the task ID for the inventory task aggregating backend service to Kubernetes Service mappings.
	BackendServiceToServiceInventoryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "backend-service-to-service-inventory")
)

// ResourceIdentityMap maps a Cloud Load Balancing resource name to its associated Kubernetes resource identity.
type ResourceIdentityMap = map[string]*k8saudit.ResourceIdentity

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
