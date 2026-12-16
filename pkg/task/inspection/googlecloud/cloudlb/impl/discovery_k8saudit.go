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
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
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

	pathGatewayForwardingRules    = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/forwarding-rules`)
	pathGatewayURLMaps            = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/url-maps`)
	pathGatewayTargetHTTPProxies  = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/target-http-proxies`)
	pathGatewayTargetHTTPSProxies = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/target-https-proxies`)
	pathGatewayTargetTCPProxies   = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/target-tcp-proxies`)

	pathServiceTCPForwardingRule = structured.CompileFieldPath(`metadata.annotations.service\.kubernetes\.io/tcp-forwarding-rule`)
	pathServiceNEGStatus         = structured.CompileFieldPath(`metadata.annotations.cloud\.google\.com/neg-status`)
	pathMetadataOwnerRefs        = structured.CompileFieldPath("metadata.ownerReferences")
	pathOwnerRefKind             = structured.CompileFieldPath("kind")
	pathOwnerRefName             = structured.CompileFieldPath("name")
	pathSNEGServiceNameLabel     = structured.CompileFieldPath(`metadata.labels.networking\.gke\.io/service-name`)

	// k8sAuditForwardingRuleDiscoveryTask extracts forwarding rule to entry mappings from Ingress, Gateway, and L4 Service manifests.
	k8sAuditForwardingRuleDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditForwardingRuleDiscoveryTaskID,
		cloudlb.TagForwardingRuleToEntryDiscovery,
		func(resourceLogs k8saudit.ResourceManifestLogGroupMap) cloudlb.ResourceIdentityMap {
			return discoverEntryAnnotations(
				resourceLogs,
				[]structured.FieldPath{pathIngressForwardingRule, pathIngressHTTPSForwardingRule},
				[]structured.FieldPath{pathGatewayForwardingRules},
				[]structured.FieldPath{pathServiceTCPForwardingRule},
			)
		},
	)

	// k8sAuditURLMapDiscoveryTask extracts URL map to entry mappings from Ingress and Gateway manifests.
	k8sAuditURLMapDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditURLMapDiscoveryTaskID,
		cloudlb.TagURLMapToEntryDiscovery,
		func(resourceLogs k8saudit.ResourceManifestLogGroupMap) cloudlb.ResourceIdentityMap {
			return discoverEntryAnnotations(
				resourceLogs,
				[]structured.FieldPath{pathIngressURLMap},
				[]structured.FieldPath{pathGatewayURLMaps},
				nil,
			)
		},
	)

	// k8sAuditTargetProxyDiscoveryTask extracts target proxy to entry mappings from Ingress and Gateway manifests.
	k8sAuditTargetProxyDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditTargetProxyDiscoveryTaskID,
		cloudlb.TagTargetProxyToEntryDiscovery,
		func(resourceLogs k8saudit.ResourceManifestLogGroupMap) cloudlb.ResourceIdentityMap {
			return discoverEntryAnnotations(
				resourceLogs,
				[]structured.FieldPath{pathIngressTargetProxy, pathIngressHTTPSTargetProxy},
				[]structured.FieldPath{pathGatewayTargetHTTPProxies, pathGatewayTargetHTTPSProxies, pathGatewayTargetTCPProxies},
				nil,
			)
		},
	)

	// k8sAuditNEGToServiceDiscoveryTask extracts NEG to core/v1 Service mappings from Service and SNEG manifests.
	k8sAuditNEGToServiceDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditNEGToServiceDiscoveryTaskID,
		cloudlb.TagNEGToServiceDiscovery,
		discoverK8sAuditNEGToService,
	)

	// k8sAuditNEGToBackendServiceDiscoveryTask discovers container-native Ingress cases where an Ingress backend matches a known NEG name.
	k8sAuditNEGToBackendServiceDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditNEGToBackendServiceDiscoveryTaskID,
		k8scommon.TagNEGToBackendServiceDiscovery,
		discoverK8sAuditNEGToBackendService,
	)
)

type negStatusAnnotation struct {
	NetworkEndpointGroups map[string]string `json:"network_endpoint_groups"`
}

func defineK8sAuditDiscoveryTask[T any](
	id taskid.TaskImplementationID[T],
	tag coretask.Tag[T],
	discover func(resourceLogs k8saudit.ResourceManifestLogGroupMap) T,
) coretask.Task[T] {
	return inspectiontaskbase.DefineInspectionTask(
		id,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[T] {
			manifestGeneratorInput := coretask.Use(b, k8saudit.ManifestGeneratorTaskID.Ref())
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (T, error) {
				if taskMode == inspectioncore.TaskModeDryRun {
					var zero T
					return zero, nil
				}
				return discover(manifestGeneratorInput.Get(ctx)), nil
			}
		},
		coretask.ProvidesTag(tag),
		coretask.WithFeatureGate(k8saudit.K8sAuditLogParserTailRef),
	)
}

func discoverEntryAnnotations(
	resourceLogs k8saudit.ResourceManifestLogGroupMap,
	ingressPaths []structured.FieldPath,
	gatewayPaths []structured.FieldPath,
	servicePaths []structured.FieldPath,
) cloudlb.ResourceIdentityMap {
	result := make(cloudlb.ResourceIdentityMap)
	for _, group := range resourceLogs {
		if group.Resource.Type() != k8saudit.Resource {
			continue
		}
		switch {
		case group.Resource.APIVersion == "networking.k8s.io/v1" && group.Resource.Kind == "ingress":
			recordGroupAnnotations(group, ingressPaths, result, recordAnnotationValue)
		case group.Resource.APIVersion == "gateway.networking.k8s.io/v1" && group.Resource.Kind == "gateway":
			recordGroupAnnotations(group, gatewayPaths, result, recordCommaSeparatedResourceNames)
		case group.Resource.APIVersion == "gateway.networking.k8s.io/v1beta1" && group.Resource.Kind == "gateway":
			recordGroupAnnotations(group, gatewayPaths, result, recordCommaSeparatedResourceNames)
		case group.Resource.APIVersion == "core/v1" && group.Resource.Kind == "service":
			recordGroupAnnotations(group, servicePaths, result, recordAnnotationValue)
		}
	}
	return result
}

func recordGroupAnnotations(
	group *k8saudit.ResourceManifestLogGroup,
	paths []structured.FieldPath,
	dst cloudlb.ResourceIdentityMap,
	record func(*structured.NodeReader, structured.FieldPath, cloudlb.ResourceIdentityMap, *k8saudit.ResourceIdentity),
) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		for _, fieldPath := range paths {
			record(l.ResourceBodyReader, fieldPath, dst, group.Resource)
		}
	}
}

func discoverK8sAuditNEGToService(resourceLogs k8saudit.ResourceManifestLogGroupMap) cloudlb.ResourceIdentityMap {
	result := make(cloudlb.ResourceIdentityMap)
	for _, group := range resourceLogs {
		if group.Resource.Type() != k8saudit.Resource {
			continue
		}
		switch {
		case group.Resource.APIVersion == "core/v1" && group.Resource.Kind == "service":
			processServiceNEGStatus(group, result)
		case group.Resource.APIVersion == "networking.gke.io/v1beta1" && group.Resource.Kind == "servicenetworkendpointgroup":
			processSNEGToService(group, result)
		}
	}
	return result
}

func discoverK8sAuditNEGToBackendService(resourceLogs k8saudit.ResourceManifestLogGroupMap) k8scommon.NEGToBackendServiceMap {
	ingressBackends := make(map[string]struct{})
	knownNEGs := make(map[string]struct{})
	for _, group := range resourceLogs {
		if group.Resource.Type() != k8saudit.Resource {
			continue
		}
		switch {
		case group.Resource.APIVersion == "networking.k8s.io/v1" && group.Resource.Kind == "ingress":
			collectGroupIngressBackends(group, ingressBackends)
		case group.Resource.APIVersion == "core/v1" && group.Resource.Kind == "service":
			collectGroupServiceNEGs(group, knownNEGs)
		case group.Resource.APIVersion == "networking.gke.io/v1beta1" && group.Resource.Kind == "servicenetworkendpointgroup":
			if group.Resource.Name != "" {
				knownNEGs[group.Resource.Name] = struct{}{}
			}
		}
	}

	// On GKE Ingress with container-native load balancing, the BackendService name matches the NEG name directly.
	result := make(k8scommon.NEGToBackendServiceMap)
	for bsName := range ingressBackends {
		if _, ok := knownNEGs[bsName]; ok {
			k8scommon.AddNEGToBackendService(result, bsName, bsName)
		}
	}
	return result
}

func processServiceNEGStatus(group *k8saudit.ResourceManifestLogGroup, dst cloudlb.ResourceIdentityMap) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		for _, negName := range parseServiceNEGNames(l.ResourceBodyReader) {
			dst[negName] = group.Resource
		}
	}
}

func processSNEGToService(group *k8saudit.ResourceManifestLogGroup, dst cloudlb.ResourceIdentityMap) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		svcName := extractSNEGServiceName(l.ResourceBodyReader)
		if svcName == "" {
			continue
		}
		dst[group.Resource.Name] = &k8saudit.ResourceIdentity{
			APIVersion: "core/v1",
			Kind:       "service",
			Namespace:  group.Resource.Namespace,
			Name:       svcName,
		}
	}
}

func collectGroupIngressBackends(group *k8saudit.ResourceManifestLogGroup, dst map[string]struct{}) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		collectIngressBackends(l.ResourceBodyReader, dst)
	}
}

func collectGroupServiceNEGs(group *k8saudit.ResourceManifestLogGroup, dst map[string]struct{}) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		for _, negName := range parseServiceNEGNames(l.ResourceBodyReader) {
			dst[negName] = struct{}{}
		}
	}
}

func recordAnnotationValue(
	reader *structured.NodeReader,
	fieldPath structured.FieldPath,
	dst cloudlb.ResourceIdentityMap,
	resource *k8saudit.ResourceIdentity,
) {
	if val := strings.TrimSpace(reader.ReadStringOrDefault(fieldPath, "")); val != "" {
		dst[val] = resource
	}
}

func recordCommaSeparatedResourceNames(
	reader *structured.NodeReader,
	fieldPath structured.FieldPath,
	dst cloudlb.ResourceIdentityMap,
	resource *k8saudit.ResourceIdentity,
) {
	raw := reader.ReadStringOrDefault(fieldPath, "")
	for _, item := range strings.Split(raw, ",") {
		if name := normalizeComputeResourceName(item); name != "" {
			dst[name] = resource
		}
	}
}

func normalizeComputeResourceName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "/") {
		_, name := extractComputeResourceRef(trimmed)
		return name
	}
	return trimmed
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

func parseServiceNEGNames(reader *structured.NodeReader) []string {
	raw := strings.TrimSpace(reader.ReadStringOrDefault(pathServiceNEGStatus, ""))
	if raw == "" {
		return nil
	}
	var status negStatusAnnotation
	if err := json.Unmarshal([]byte(raw), &status); err != nil {
		return nil
	}
	names := make([]string, 0, len(status.NetworkEndpointGroups))
	for _, negName := range status.NetworkEndpointGroups {
		if trimmed := strings.TrimSpace(negName); trimmed != "" {
			names = append(names, trimmed)
		}
	}
	return names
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
