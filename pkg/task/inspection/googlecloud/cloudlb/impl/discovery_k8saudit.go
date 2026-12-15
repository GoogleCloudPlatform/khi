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
	"encoding/json"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var (
	pathIngressForwardingRule      = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/forwarding-rule`)
	pathIngressHTTPSForwardingRule = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/https-forwarding-rule`)
	pathIngressURLMap              = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/url-map`)
	pathIngressTargetProxy         = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/target-proxy`)
	pathIngressHTTPSTargetProxy    = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/https-target-proxy`)
	pathIngressBackends            = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/backends`)

	pathGatewayForwardingRules = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/forwarding-rules`)
	pathGatewayURLMap          = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/url-map`)
	pathGatewayTargetProxies   = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/target-proxies`)
	pathStatusAddresses        = structured.CompileFieldPath("status.addresses")
	pathAddressType            = structured.CompileFieldPath("type")
	pathAddressValue           = structured.CompileFieldPath("value")

	pathServiceNEGStatus     = structured.CompileFieldPath(`metadata.annotations.cloud\.google\.com/neg-status`)
	pathStatusLBIngress      = structured.CompileFieldPath("status.loadBalancer.ingress")
	pathStatusLBIngressIP    = structured.CompileFieldPath("ip")
	pathMetadataOwnerRefs    = structured.CompileFieldPath("metadata.ownerReferences")
	pathOwnerRefKind         = structured.CompileFieldPath("kind")
	pathOwnerRefName         = structured.CompileFieldPath("name")
	pathSNEGServiceNameLabel = structured.CompileFieldPath(`metadata.labels.networking\.gke\.io/service-name`)
)

// k8sAuditLBTopologyDiscoveryTask extracts Cloud Load Balancing topology from Kubernetes audit manifests and NEG inventories.
var k8sAuditLBTopologyDiscoveryTask = inspectiontaskbase.DefineInspectionTask(
	cloudlb.K8sAuditLBTopologyDiscoveryTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[*cloudlb.LBTopology] {
		manifestGeneratorInput := coretask.Use(b, k8saudit.ManifestGeneratorTaskID.Ref())
		negNamesInput := coretask.Use(b, k8scommon.NEGNamesInventoryTaskID.Ref())
		negToBackendServiceInput := coretask.Use(b, k8scommon.NEGToBackendServiceInventoryTaskID.Ref())
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (*cloudlb.LBTopology, error) {
			if taskMode == inspectioncore.TaskModeDryRun {
				return cloudlb.NewLBTopology(), nil
			}
			return discoverK8sAuditLBTopology(
				manifestGeneratorInput.Get(ctx),
				negNamesInput.Get(ctx),
				negToBackendServiceInput.Get(ctx),
			), nil
		}
	},
	coretask.ProvidesTag(cloudlb.TagLBTopologyDiscovery),
	coretask.WithFeatureGate(k8saudit.K8sAuditLogParserTailRef),
)

type negStatusAnnotation struct {
	NetworkEndpointGroups map[string]string `json:"network_endpoint_groups"`
}

func discoverK8sAuditLBTopology(
	resourceLogs k8saudit.ResourceManifestLogGroupMap,
	negNames k8scommon.NEGNameToResourceIdentityMap,
	negToBackendService k8scommon.NEGToBackendServiceMap,
) *cloudlb.LBTopology {
	topo := cloudlb.NewLBTopology()
	ingressBackends := make(map[string]struct{})

	for _, group := range resourceLogs {
		if group.Resource.Type() != k8saudit.Resource {
			continue
		}
		switch {
		case group.Resource.Kind == "ingress":
			processIngressGroup(group, topo, ingressBackends)
		case group.Resource.Kind == "gateway":
			processGatewayGroup(group, topo)
		case group.Resource.APIVersion == "core/v1" && group.Resource.Kind == "service":
			processServiceGroup(group, topo)
		case group.Resource.Kind == "servicenetworkendpointgroup":
			processSNEGGroup(group, topo)
		}
	}

	mergeFallbackNEGNames(topo, negNames)
	crossJoinNEGToBackendService(topo, negToBackendService, ingressBackends)
	return topo
}

func processIngressGroup(group *k8saudit.ResourceManifestLogGroup, topo *cloudlb.LBTopology, ingressBackends map[string]struct{}) {
	for _, l := range group.Logs {
		reader := l.ResourceBodyReader
		if reader == nil {
			continue
		}
		recordAnnotationValue(reader, pathIngressForwardingRule, topo.ForwardingRuleToEntry, group.Resource)
		recordAnnotationValue(reader, pathIngressHTTPSForwardingRule, topo.ForwardingRuleToEntry, group.Resource)
		recordAnnotationValue(reader, pathIngressURLMap, topo.URLMapToEntry, group.Resource)
		recordAnnotationValue(reader, pathIngressTargetProxy, topo.TargetProxyToEntry, group.Resource)
		recordAnnotationValue(reader, pathIngressHTTPSTargetProxy, topo.TargetProxyToEntry, group.Resource)
		collectIngressBackends(reader, ingressBackends)
		recordLoadBalancerIngressIPs(reader, topo.VIPToResource, group.Resource)
	}
}

func processGatewayGroup(group *k8saudit.ResourceManifestLogGroup, topo *cloudlb.LBTopology) {
	for _, l := range group.Logs {
		reader := l.ResourceBodyReader
		if reader == nil {
			continue
		}
		recordMultiAnnotationValues(reader, pathGatewayForwardingRules, topo.ForwardingRuleToEntry, group.Resource)
		recordMultiAnnotationValues(reader, pathGatewayURLMap, topo.URLMapToEntry, group.Resource)
		recordMultiAnnotationValues(reader, pathGatewayTargetProxies, topo.TargetProxyToEntry, group.Resource)
		recordGatewayStatusAddresses(reader, topo.VIPToResource, group.Resource)
	}
}

func processServiceGroup(group *k8saudit.ResourceManifestLogGroup, topo *cloudlb.LBTopology) {
	for _, l := range group.Logs {
		reader := l.ResourceBodyReader
		if reader == nil {
			continue
		}
		recordServiceNEGStatus(reader, topo.NEGToService, group.Resource)
		recordLoadBalancerIngressIPs(reader, topo.VIPToResource, group.Resource)
	}
}

func processSNEGGroup(group *k8saudit.ResourceManifestLogGroup, topo *cloudlb.LBTopology) {
	for _, l := range group.Logs {
		reader := l.ResourceBodyReader
		if reader == nil {
			continue
		}
		svcName := extractSNEGServiceName(reader)
		if svcName == "" {
			continue
		}
		topo.NEGToService[group.Resource.Name] = &k8saudit.ResourceIdentity{
			APIVersion: "core/v1",
			Kind:       "service",
			Namespace:  group.Resource.Namespace,
			Name:       svcName,
		}
	}
}

func recordAnnotationValue(
	reader *structured.NodeReader,
	fieldPath structured.FieldPath,
	dst map[string]*k8saudit.ResourceIdentity,
	resource *k8saudit.ResourceIdentity,
) {
	if val := strings.TrimSpace(reader.ReadStringOrDefault(fieldPath, "")); val != "" {
		dst[val] = resource
	}
}

func recordMultiAnnotationValues(
	reader *structured.NodeReader,
	fieldPath structured.FieldPath,
	dst map[string]*k8saudit.ResourceIdentity,
	resource *k8saudit.ResourceIdentity,
) {
	raw := reader.ReadStringOrDefault(fieldPath, "")
	for _, val := range parseAnnotationValues(raw) {
		dst[val] = resource
	}
}

func parseAnnotationValues(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []string
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil
		}
		return compactTrimmedStrings(list)
	}
	return compactTrimmedStrings(strings.Split(trimmed, ","))
}

func compactTrimmedStrings(items []string) []string {
	result := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func collectIngressBackends(reader *structured.NodeReader, dst map[string]struct{}) {
	raw := strings.TrimSpace(reader.ReadStringOrDefault(pathIngressBackends, ""))
	if raw == "" {
		return
	}
	var backends map[string]string
	if err := json.Unmarshal([]byte(raw), &backends); err != nil {
		return
	}
	for bsName := range backends {
		if trimmed := strings.TrimSpace(bsName); trimmed != "" {
			dst[trimmed] = struct{}{}
		}
	}
}

func recordServiceNEGStatus(reader *structured.NodeReader, dst map[string]*k8saudit.ResourceIdentity, service *k8saudit.ResourceIdentity) {
	raw := strings.TrimSpace(reader.ReadStringOrDefault(pathServiceNEGStatus, ""))
	if raw == "" {
		return
	}
	var status negStatusAnnotation
	if err := json.Unmarshal([]byte(raw), &status); err != nil {
		return
	}
	for _, negName := range status.NetworkEndpointGroups {
		if trimmed := strings.TrimSpace(negName); trimmed != "" {
			dst[trimmed] = service
		}
	}
}

func recordLoadBalancerIngressIPs(reader *structured.NodeReader, dst map[string]*k8saudit.ResourceIdentity, resource *k8saudit.ResourceIdentity) {
	ingressReader, err := reader.GetReader(pathStatusLBIngress)
	if err != nil {
		return
	}
	for _, entry := range ingressReader.Children() {
		if ip := strings.TrimSpace(entry.ReadStringOrDefault(pathStatusLBIngressIP, "")); ip != "" {
			dst[ip] = resource
		}
	}
}

func recordGatewayStatusAddresses(reader *structured.NodeReader, dst map[string]*k8saudit.ResourceIdentity, resource *k8saudit.ResourceIdentity) {
	addressesReader, err := reader.GetReader(pathStatusAddresses)
	if err != nil {
		return
	}
	for _, addr := range addressesReader.Children() {
		addrType := addr.ReadStringOrDefault(pathAddressType, "")
		if addrType != "" && addrType != "IPAddress" {
			continue
		}
		if ip := strings.TrimSpace(addr.ReadStringOrDefault(pathAddressValue, "")); ip != "" {
			dst[ip] = resource
		}
	}
}

func extractSNEGServiceName(reader *structured.NodeReader) string {
	if ownerRefsReader, err := reader.GetReader(pathMetadataOwnerRefs); err == nil {
		for _, owner := range ownerRefsReader.Children() {
			if owner.ReadStringOrDefault(pathOwnerRefKind, "") != "Service" {
				continue
			}
			if name := strings.TrimSpace(owner.ReadStringOrDefault(pathOwnerRefName, "")); name != "" {
				return name
			}
		}
	}
	return strings.TrimSpace(reader.ReadStringOrDefault(pathSNEGServiceNameLabel, ""))
}

func mergeFallbackNEGNames(topo *cloudlb.LBTopology, negNames k8scommon.NEGNameToResourceIdentityMap) {
	for negName, snegID := range negNames {
		if _, exists := topo.NEGToService[negName]; exists {
			continue
		}
		idCopy := snegID
		topo.NEGToService[negName] = &idCopy
	}
}

func crossJoinNEGToBackendService(
	topo *cloudlb.LBTopology,
	negToBackendService k8scommon.NEGToBackendServiceMap,
	ingressBackends map[string]struct{},
) {
	for negName, svc := range topo.NEGToService {
		if bsName := negToBackendService[negName]; bsName != "" {
			topo.BackendServiceToService[bsName] = svc
		}
	}
	// On GKE Ingress with container-native load balancing, the BackendService name often matches the NEG name directly.
	for bsName := range ingressBackends {
		if _, exists := topo.BackendServiceToService[bsName]; exists {
			continue
		}
		if svc, ok := topo.NEGToService[bsName]; ok {
			topo.BackendServiceToService[bsName] = svc
		}
	}
}
