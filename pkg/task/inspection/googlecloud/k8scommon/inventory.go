// Copyright 2025 Google LLC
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

package k8scommon

import (
	"regexp"
	"slices"

	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
)

var (
	// NEGNamesInventoryTaskID is the task ID for the inventory task that aggregates discovered NEG names.
	NEGNamesInventoryTaskID = taskid.NewDefaultImplementationID[NEGNameToResourceIdentityMap](GoogleCloudCommonK8STaskIDPrefix + "neg-names-inventory")
	// TagNEGNamesDiscovery is the task tag for tasks that discover NEG name to resource identity mappings.
	TagNEGNamesDiscovery = coretask.NewTag[NEGNameToResourceIdentityMap]("googlecloud-neg-names-discovery")
	// NEGToBackendServiceInventoryTaskID is the task ID for the inventory task that provides NEG to BackendService mappings.
	NEGToBackendServiceInventoryTaskID = taskid.NewDefaultImplementationID[NEGToBackendServiceMap](GoogleCloudCommonK8STaskIDPrefix + "neg-to-backend-service-inventory")
	// TagNEGToBackendServiceDiscovery is the task tag for tasks that discover NEG to BackendService mappings.
	TagNEGToBackendServiceDiscovery = coretask.NewTag[NEGToBackendServiceMap]("googlecloud-neg-to-backend-service-discovery")
	// BackendServiceLocationInventoryTaskID is the task ID for the inventory task that maps BackendService short names to their discovered GCP locations.
	BackendServiceLocationInventoryTaskID = taskid.NewDefaultImplementationID[BackendServiceLocationMap](GoogleCloudCommonK8STaskIDPrefix + "backend-service-location-inventory")
	// TagBackendServiceLocationDiscovery is the task tag for tasks that discover BackendService short name to GCP location mappings.
	TagBackendServiceLocationDiscovery = coretask.NewTag[BackendServiceLocationMap]("googlecloud-backend-service-location-discovery")
)

var negToBackendServiceRegex = regexp.MustCompile(`NEG "Key\{\\"([^"]+)\\"[^}]*\}" attached to BackendService "Key\{\\"([^"]+)\\"\}"`)

// NEGNameToResourceIdentityMap maps NEG names to their Kubernetes ServiceNetworkEndpointGroup resource identities.
type NEGNameToResourceIdentityMap = map[string]k8saudit.ResourceIdentity

// NEGToBackendServiceMap maps a NEG name to the deduplicated, lexicographically sorted list of BackendService names attached to it.
type NEGToBackendServiceMap = map[string][]string

// BackendServiceLocationMap maps a BackendService short name to the deduplicated, lexicographically sorted list of GCP locations (such as "global" or "us-central1").
type BackendServiceLocationMap = map[string][]string

// AddNEGToBackendService records a NEG to BackendService association in m while keeping each NEG's slice deduplicated and sorted.
func AddNEGToBackendService(m NEGToBackendServiceMap, negName, backendServiceName string) {
	addSortedUnique(m, negName, backendServiceName)
}

// MergeNEGToBackendServiceMaps merges multiple NEGToBackendServiceMap instances into a newly allocated map with deduplicated, sorted BackendService slices.
func MergeNEGToBackendServiceMaps(maps ...NEGToBackendServiceMap) NEGToBackendServiceMap {
	return mergeSortedUniqueMaps(maps...)
}

// AddBackendServiceLocation records a BackendService short name to GCP location mapping in m while keeping each slice deduplicated and sorted.
func AddBackendServiceLocation(m BackendServiceLocationMap, backendServiceName, location string) {
	addSortedUnique(m, backendServiceName, location)
}

// MergeBackendServiceLocationMaps merges multiple BackendServiceLocationMap instances into a newly allocated map with deduplicated, sorted location slices.
func MergeBackendServiceLocationMaps(maps ...BackendServiceLocationMap) BackendServiceLocationMap {
	return mergeSortedUniqueMaps(maps...)
}

// ExtractNEGToBackendService extracts the NEG name and BackendService name from a given message.
func ExtractNEGToBackendService(message string) (negName string, backendServiceName string) {
	matches := negToBackendServiceRegex.FindStringSubmatch(message)
	if len(matches) == 3 {
		return matches[1], matches[2]
	}
	return "", ""
}

func addSortedUnique(m map[string][]string, key, value string) {
	if key == "" || value == "" {
		return
	}
	existing := m[key]
	idx, found := slices.BinarySearch(existing, value)
	if found {
		return
	}
	m[key] = slices.Insert(existing, idx, value)
}

func mergeSortedUniqueMaps(maps ...map[string][]string) map[string][]string {
	merged := make(map[string][]string)
	for _, m := range maps {
		for key, values := range m {
			for _, value := range values {
				addSortedUnique(merged, key, value)
			}
		}
	}
	return merged
}
