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
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
)

const (
	annIngressClass              = "kubernetes.io/ingress.class"
	annIngressForwardingRule     = "ingress.kubernetes.io/forwarding-rule"
	annIngressHTTPSForwarding    = "ingress.kubernetes.io/https-forwarding-rule"
	annIngressURLMap             = "ingress.kubernetes.io/url-map"
	annIngressTargetProxy        = "ingress.kubernetes.io/target-proxy"
	annIngressHTTPSTargetProxy   = "ingress.kubernetes.io/https-target-proxy"
	annIngressBackends           = "ingress.kubernetes.io/backends"
	annGatewayForwardingRules    = "networking.gke.io/forwarding-rules"
	annGatewayURLMaps            = "networking.gke.io/url-maps"
	annGatewayTargetHTTPProxies  = "networking.gke.io/target-http-proxies"
	annGatewayTargetHTTPSProxies = "networking.gke.io/target-https-proxies"
	annGatewayTargetTCPProxies   = "networking.gke.io/target-tcp-proxies"
	annGatewayBackendServices    = "networking.gke.io/backend-services"
	annServiceTCPForwardingRule  = "service.kubernetes.io/tcp-forwarding-rule"
	annServiceBackendService     = "service.kubernetes.io/backend-service"
	annServiceTargetPool         = "networking.gke.io/target-pool"
	annServiceNEGStatus          = "cloud.google.com/neg-status"
)

type negStatusAnnotation struct {
	NetworkEndpointGroups map[string]string `json:"network_endpoint_groups"`
}

type computeResourceRef struct {
	scope        string
	scopeKind    string
	resourceType string
	name         string
	key          string
}

func (r computeResourceRef) canonicalKey() string {
	if r.scope == "" || r.resourceType == "" || r.name == "" {
		return ""
	}
	return r.scope + "/" + r.resourceType + "/" + r.name
}

func (r computeResourceRef) resourceNameSuffix() string {
	if r.resourceType == "" || r.name == "" {
		return ""
	}
	switch r.scopeKind {
	case cloudlb.GlobalResourceScope:
		return "/global/" + r.resourceType + "/" + r.name
	case "regions", "zones":
		if r.scope == "" {
			return ""
		}
		return "/" + r.scopeKind + "/" + r.scope + "/" + r.resourceType + "/" + r.name
	default:
		return ""
	}
}

func parseComputeResourceRef(rawURL string) computeResourceRef {
	trimmed := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) < 3 {
		return computeResourceRef{}
	}
	resType, name := parts[len(parts)-2], parts[len(parts)-1]
	if resType == "" {
		return computeResourceRef{}
	}
	scope := ""
	scopeKind := ""
	switch {
	case parts[len(parts)-3] == cloudlb.GlobalResourceScope:
		scope = cloudlb.GlobalResourceScope
		scopeKind = cloudlb.GlobalResourceScope
	case len(parts) >= 4 && (parts[len(parts)-4] == "regions" || parts[len(parts)-4] == "zones"):
		scopeKind = parts[len(parts)-4]
		scope = parts[len(parts)-3]
	}
	return computeResourceRef{
		scope:        scope,
		scopeKind:    scopeKind,
		resourceType: resType,
		name:         name,
		key:          cloudlb.FormatScopedResourceKey(scope, name),
	}
}

func normalizeScopedResourceKey(raw, defaultScope string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "/") {
		return parseComputeResourceRef(trimmed).key
	}
	return cloudlb.FormatScopedResourceKey(defaultScope, trimmed)
}

func clusterRegionFromLocation(location string) string {
	trimmed := strings.TrimSpace(location)
	if strings.Count(trimmed, "-") >= 2 {
		return trimmed[:strings.LastIndex(trimmed, "-")]
	}
	return trimmed
}

func ingressScopeFromClass(ingressClass, clusterRegion string) string {
	if strings.TrimSpace(ingressClass) == "gce-internal" {
		return clusterRegion
	}
	return cloudlb.GlobalResourceScope
}

func gatewayDefaultScope(gatewayClassName, clusterRegion string) string {
	lower := strings.ToLower(strings.TrimSpace(gatewayClassName))
	if strings.Contains(lower, "regional") || strings.Contains(lower, "rilb") {
		return clusterRegion
	}
	return cloudlb.GlobalResourceScope
}

func clusterK8sAssetPrefixes(cluster k8scommon.GoogleCloudClusterIdentity) []string {
	// Include the trailing "/k8s/" so a cluster name like "cluster-a" never matches "cluster-a-2".
	return []string{
		fmt.Sprintf("//container.googleapis.com/projects/%s/locations/%s/clusters/%s/k8s/", cluster.ProjectID, cluster.Location, cluster.ClusterName),
		fmt.Sprintf("//container.googleapis.com/projects/%s/zones/%s/clusters/%s/k8s/", cluster.ProjectID, cluster.Location, cluster.ClusterName),
	}
}

func parseK8sAssetNamespaceAndName(assetName string) (string, string) {
	_, suffix, _ := strings.Cut(assetName, "/k8s/namespaces/")
	ns, rest, _ := strings.Cut(strings.TrimRight(suffix, "/"), "/")
	if idx := strings.LastIndex(rest, "/"); idx > 0 {
		return ns, rest[idx+1:]
	}
	return "", ""
}

func parseNEGStatusJSON(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var status negStatusAnnotation
	if err := json.Unmarshal([]byte(trimmed), &status); err != nil {
		return nil
	}
	names := make([]string, 0, len(status.NetworkEndpointGroups))
	for _, negName := range status.NetworkEndpointGroups {
		if name := strings.TrimSpace(negName); name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func parseIngressBackendsJSON(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var backends map[string]string
	if err := json.Unmarshal([]byte(trimmed), &backends); err != nil {
		return nil
	}
	names := make([]string, 0, len(backends))
	for bsName := range backends {
		if name := strings.TrimSpace(bsName); name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func newServiceIdentity(namespace, name string) *k8saudit.ResourceIdentity {
	return &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "service",
		Namespace:  namespace,
		Name:       name,
	}
}

func newIngressIdentity(namespace, name string) *k8saudit.ResourceIdentity {
	return &k8saudit.ResourceIdentity{
		APIVersion: "networking.k8s.io/v1",
		Kind:       "ingress",
		Namespace:  namespace,
		Name:       name,
	}
}

func newGatewayIdentity(namespace, name string) *k8saudit.ResourceIdentity {
	return &k8saudit.ResourceIdentity{
		APIVersion: "gateway.networking.k8s.io/v1",
		Kind:       "gateway",
		Namespace:  namespace,
		Name:       name,
	}
}

func newNodeIdentity(name string) *k8saudit.ResourceIdentity {
	return &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "node",
		Namespace:  k8saudit.ClusterScopeNamespace,
		Name:       name,
	}
}

func newPodIdentity(namespace, name string) *k8saudit.ResourceIdentity {
	return &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "pod",
		Namespace:  namespace,
		Name:       name,
	}
}
