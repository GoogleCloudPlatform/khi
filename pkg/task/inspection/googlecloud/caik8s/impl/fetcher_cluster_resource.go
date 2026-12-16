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

package caik8s_impl

import (
	"context"
	"fmt"
	"slices"
	"strings"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"

	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/gcpqueryutil"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
)

const clusterResourceProgressLabel = "Listing cluster resources in Cloud Asset Inventory"

var defaultSupportedKindsToAssetTypes = map[string]string{
	"pod":                            "k8s.io/Pod",
	"node":                           "k8s.io/Node",
	"namespace":                      "k8s.io/Namespace",
	"service":                        "k8s.io/Service",
	"serviceaccount":                 "k8s.io/ServiceAccount",
	"endpoints":                      "k8s.io/Endpoints",
	"persistentvolume":               "k8s.io/PersistentVolume",
	"persistentvolumeclaim":          "k8s.io/PersistentVolumeClaim",
	"podtemplate":                    "k8s.io/PodTemplate",
	"resourcequota":                  "k8s.io/ResourceQuota",
	"deployment":                     "apps.k8s.io/Deployment",
	"statefulset":                    "apps.k8s.io/StatefulSet",
	"daemonset":                      "apps.k8s.io/DaemonSet",
	"replicaset":                     "apps.k8s.io/ReplicaSet",
	"job":                            "batch.k8s.io/Job",
	"cronjob":                        "batch.k8s.io/CronJob",
	"ingress":                        "networking.k8s.io/Ingress",
	"networkpolicy":                  "networking.k8s.io/NetworkPolicy",
	"poddisruptionbudget":            "policy.k8s.io/PodDisruptionBudget",
	"horizontalpodautoscaler":        "autoscaling.k8s.io/HorizontalPodAutoscaler",
	"role":                           "rbac.authorization.k8s.io/Role",
	"rolebinding":                    "rbac.authorization.k8s.io/RoleBinding",
	"clusterrole":                    "rbac.authorization.k8s.io/ClusterRole",
	"clusterrolebinding":             "rbac.authorization.k8s.io/ClusterRoleBinding",
	"storageclass":                   "storage.k8s.io/StorageClass",
	"mutatingwebhookconfiguration":   "admissionregistration.k8s.io/MutatingWebhookConfiguration",
	"validatingwebhookconfiguration": "admissionregistration.k8s.io/ValidatingWebhookConfiguration",
}

// clusterScopedAssetTypes identifies the subset of defaultSupportedKindsToAssetTypes that are not scoped to a namespace.
var clusterScopedAssetTypes = map[string]struct{}{
	"k8s.io/Node":                                                 {},
	"k8s.io/Namespace":                                            {},
	"k8s.io/PersistentVolume":                                     {},
	"rbac.authorization.k8s.io/ClusterRole":                       {},
	"rbac.authorization.k8s.io/ClusterRoleBinding":                {},
	"storage.k8s.io/StorageClass":                                 {},
	"admissionregistration.k8s.io/MutatingWebhookConfiguration":   {},
	"admissionregistration.k8s.io/ValidatingWebhookConfiguration": {},
}

func bindClusterResourceListTargetResolver(b *coretask.Binder) gcpcommon.CAIListTargetResolver {
	cluster := coretask.Use(b, k8scommon.ClusterIdentityTaskID.Ref())
	kindFilter := coretask.Use(b, k8scommon.InputKindFilterTaskID.Ref())
	namespaceFilter := coretask.Use(b, k8scommon.InputNamespaceFilterTaskID.Ref())
	return func(ctx context.Context) (gcpcommon.CAIAssetListTarget, bool, error) {
		return resolveClusterResourceListTarget(cluster.Get(ctx), kindFilter.Get(ctx), namespaceFilter.Get(ctx))
	}
}

func resolveClusterResourceListTarget(
	cluster k8scommon.GoogleCloudClusterIdentity,
	kindFilter *gcpqueryutil.SetFilterParseResult,
	namespaceFilter *gcpqueryutil.SetFilterParseResult,
) (gcpcommon.CAIAssetListTarget, bool, error) {
	if !cluster.IsComplete() || kindFilter.ValidationError != "" || namespaceFilter.ValidationError != "" {
		return gcpcommon.CAIAssetListTarget{}, true, nil
	}

	assetTypes := filterAssetTypesByNamespaceFilter(resolveAssetTypes(kindFilter), namespaceFilter)
	if len(assetTypes) == 0 {
		return gcpcommon.CAIAssetListTarget{}, true, nil
	}

	// Append "/k8s/" so a cluster name like "cluster-a" never matches "cluster-a-2".
	candidates := clusterAssetNameCandidates(cluster)
	clusterK8sPrefixes := make([]string, len(candidates))
	for i, candidate := range candidates {
		clusterK8sPrefixes[i] = candidate + "/k8s/"
	}

	return gcpcommon.CAIAssetListTarget{
		ProjectID:     cluster.ProjectID,
		Parent:        fmt.Sprintf("projects/%s", cluster.ProjectID),
		AssetTypes:    assetTypes,
		ProgressLabel: clusterResourceProgressLabel,
		Match: func(asset *assetpb.Asset) bool {
			return matchesClusterResourceAsset(asset, clusterK8sPrefixes, namespaceFilter)
		},
	}, false, nil
}

// clusterAssetNameCandidates returns the CAI full resource names the cluster may be named by.
func clusterAssetNameCandidates(cluster k8scommon.GoogleCloudClusterIdentity) []string {
	return []string{
		fmt.Sprintf("//container.googleapis.com/projects/%s/locations/%s/clusters/%s", cluster.ProjectID, cluster.Location, cluster.ClusterName),
		fmt.Sprintf("//container.googleapis.com/projects/%s/zones/%s/clusters/%s", cluster.ProjectID, cluster.Location, cluster.ClusterName),
	}
}

// matchesClusterResourceAsset reports whether asset belongs to one of clusterK8sPrefixes and passes namespaceFilter.
func matchesClusterResourceAsset(asset *assetpb.Asset, clusterK8sPrefixes []string, namespaceFilter *gcpqueryutil.SetFilterParseResult) bool {
	name := asset.GetName()
	inCluster := false
	for _, prefix := range clusterK8sPrefixes {
		if strings.HasPrefix(name, prefix) {
			inCluster = true
			break
		}
	}
	if !inCluster {
		return false
	}
	namespace, _ := parseK8sAssetName(name)
	return matchesNamespaceFilter(namespaceFilter, namespace)
}

// filterAssetTypesByNamespaceFilter drops cluster-scoped or namespaced asset types server-side when filter excludes that entire scope.
func filterAssetTypesByNamespaceFilter(assetTypes []string, filter *gcpqueryutil.SetFilterParseResult) []string {
	includeClusterScoped := matchesNamespaceFilter(filter, "")
	includeNamespaced := namespaceFilterAllowsNamespaced(filter)
	if includeClusterScoped && includeNamespaced {
		return assetTypes
	}
	var filtered []string
	for _, assetType := range assetTypes {
		_, isClusterScoped := clusterScopedAssetTypes[assetType]
		if (isClusterScoped && includeClusterScoped) || (!isClusterScoped && includeNamespaced) {
			filtered = append(filtered, assetType)
		}
	}
	return filtered
}

// namespaceFilterAllowsNamespaced reports whether filter can match at least one namespaced resource.
func namespaceFilterAllowsNamespaced(filter *gcpqueryutil.SetFilterParseResult) bool {
	if filter.SubtractMode {
		return !slices.Contains(filter.Subtractives, "#namespaced")
	}
	for _, additive := range filter.Additives {
		if additive != "#cluster-scoped" {
			return true
		}
	}
	return false
}

// resolveAssetTypes computes the list of CAI asset types to query based on the kind filter.
func resolveAssetTypes(filter *gcpqueryutil.SetFilterParseResult) []string {
	if filter.ValidationError != "" {
		return nil
	}
	if filter.SubtractMode {
		return resolveSubtractiveAssetTypes(filter.Subtractives)
	}
	return resolveAdditiveAssetTypes(filter.Additives)
}

// resolveSubtractiveAssetTypes returns the default asset types minus the ones mapped from the excluded kinds.
func resolveSubtractiveAssetTypes(subtractives []string) []string {
	allTypes := defaultAssetTypes()
	subtractSet := make(map[string]struct{})
	for _, subtractive := range subtractives {
		if mapped, found := defaultSupportedKindsToAssetTypes[strings.ToLower(subtractive)]; found {
			subtractSet[mapped] = struct{}{}
		}
	}
	var result []string
	for _, assetType := range allTypes {
		if _, excluded := subtractSet[assetType]; !excluded {
			result = append(result, assetType)
		}
	}
	return result
}

// resolveAdditiveAssetTypes returns the sorted, deduplicated asset types mapped from the requested kinds.
func resolveAdditiveAssetTypes(additives []string) []string {
	if len(additives) == 0 {
		return nil
	}
	addSet := make(map[string]struct{})
	for _, additive := range additives {
		lowerAdditive := strings.ToLower(additive)
		if mapped, found := defaultSupportedKindsToAssetTypes[lowerAdditive]; found {
			addSet[mapped] = struct{}{}
		}
	}
	var result []string
	for t := range addSet {
		result = append(result, t)
	}
	slices.Sort(result)
	return result
}

// defaultAssetTypes returns a sorted slice of all default supported CAI asset types.
func defaultAssetTypes() []string {
	seen := make(map[string]struct{})
	var result []string
	for _, assetType := range defaultSupportedKindsToAssetTypes {
		if _, ok := seen[assetType]; !ok {
			seen[assetType] = struct{}{}
			result = append(result, assetType)
		}
	}
	slices.Sort(result)
	return result
}

// matchesNamespaceFilter returns true if the namespace matches the parsed namespace filter.
func matchesNamespaceFilter(filter *gcpqueryutil.SetFilterParseResult, namespace string) bool {
	if filter.SubtractMode {
		if namespace == "" {
			return !slices.Contains(filter.Subtractives, "#cluster-scoped")
		}
		if slices.Contains(filter.Subtractives, "#namespaced") {
			return false
		}
		return !slices.Contains(filter.Subtractives, strings.ToLower(namespace))
	}
	if namespace == "" {
		return slices.Contains(filter.Additives, "#cluster-scoped")
	}
	if slices.Contains(filter.Additives, "#namespaced") {
		return true
	}
	return slices.Contains(filter.Additives, strings.ToLower(namespace))
}
