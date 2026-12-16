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
	pathIngressClass               = structured.CompileFieldPath(`metadata.annotations.kubernetes\.io/ingress\.class`)
	pathIngressClassName           = structured.CompileFieldPath("spec.ingressClassName")
	pathIngressForwardingRule      = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/forwarding-rule`)
	pathIngressHTTPSForwardingRule = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/https-forwarding-rule`)
	pathIngressURLMap              = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/url-map`)
	pathIngressTargetProxy         = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/target-proxy`)
	pathIngressHTTPSTargetProxy    = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/https-target-proxy`)
	pathIngressBackends            = structured.CompileFieldPath(`metadata.annotations.ingress\.kubernetes\.io/backends`)

	pathGatewayClassName          = structured.CompileFieldPath("spec.gatewayClassName")
	pathGatewayForwardingRules    = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/forwarding-rules`)
	pathGatewayURLMaps            = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/url-maps`)
	pathGatewayTargetHTTPProxies  = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/target-http-proxies`)
	pathGatewayTargetHTTPSProxies = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/target-https-proxies`)
	pathGatewayTargetTCPProxies   = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/target-tcp-proxies`)

	pathServiceTCPForwardingRule = structured.CompileFieldPath(`metadata.annotations.service\.kubernetes\.io/tcp-forwarding-rule`)
	pathServiceBackendService    = structured.CompileFieldPath(`metadata.annotations.service\.kubernetes\.io/backend-service`)
	pathServiceTargetPool        = structured.CompileFieldPath(`metadata.annotations.networking\.gke\.io/target-pool`)
	pathServiceNEGStatus         = structured.CompileFieldPath(`metadata.annotations.cloud\.google\.com/neg-status`)
	pathMetadataOwnerRefs        = structured.CompileFieldPath("metadata.ownerReferences")
	pathOwnerRefKind             = structured.CompileFieldPath("kind")
	pathOwnerRefName             = structured.CompileFieldPath("name")
	pathSNEGServiceNameLabel     = structured.CompileFieldPath(`metadata.labels.networking\.gke\.io/service-name`)

	// k8sAuditForwardingRuleDiscoveryTask extracts scoped forwarding rule to entry mappings from Ingress, Gateway, and L4 Service manifests.
	k8sAuditForwardingRuleDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditForwardingRuleDiscoveryTaskID,
		cloudlb.TagForwardingRuleToEntryDiscovery,
		func(resourceLogs k8saudit.ResourceManifestLogGroupMap, clusterRegion string) cloudlb.ResourceIdentityMap {
			return discoverEntryAnnotations(
				resourceLogs,
				entryAnnotationPaths{
					ingress: []structured.FieldPath{pathIngressForwardingRule, pathIngressHTTPSForwardingRule},
					gateway: []structured.FieldPath{pathGatewayForwardingRules},
					service: []structured.FieldPath{pathServiceTCPForwardingRule},
				},
				clusterRegion,
			)
		},
	)

	// k8sAuditURLMapDiscoveryTask extracts scoped URL map to entry mappings from Ingress and Gateway manifests.
	k8sAuditURLMapDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditURLMapDiscoveryTaskID,
		cloudlb.TagURLMapToEntryDiscovery,
		func(resourceLogs k8saudit.ResourceManifestLogGroupMap, clusterRegion string) cloudlb.ResourceIdentityMap {
			return discoverEntryAnnotations(
				resourceLogs,
				entryAnnotationPaths{
					ingress: []structured.FieldPath{pathIngressURLMap},
					gateway: []structured.FieldPath{pathGatewayURLMaps},
				},
				clusterRegion,
			)
		},
	)

	// k8sAuditTargetProxyDiscoveryTask extracts scoped target proxy to entry mappings from Ingress and Gateway manifests.
	k8sAuditTargetProxyDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditTargetProxyDiscoveryTaskID,
		cloudlb.TagTargetProxyToEntryDiscovery,
		func(resourceLogs k8saudit.ResourceManifestLogGroupMap, clusterRegion string) cloudlb.ResourceIdentityMap {
			return discoverEntryAnnotations(
				resourceLogs,
				entryAnnotationPaths{
					ingress: []structured.FieldPath{pathIngressTargetProxy, pathIngressHTTPSTargetProxy},
					gateway: []structured.FieldPath{pathGatewayTargetHTTPProxies, pathGatewayTargetHTTPSProxies, pathGatewayTargetTCPProxies},
				},
				clusterRegion,
			)
		},
	)

	// k8sAuditNEGToServiceDiscoveryTask extracts unscoped NEG to core/v1 Kubernetes Service mappings from Service and SNEG manifests.
	k8sAuditNEGToServiceDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditNEGToServiceDiscoveryTaskID,
		cloudlb.TagNEGToServiceDiscovery,
		func(resourceLogs k8saudit.ResourceManifestLogGroupMap, _ string) cloudlb.ResourceIdentityMap {
			return discoverK8sAuditNEGToService(resourceLogs)
		},
	)

	// k8sAuditNEGToBackendServiceDiscoveryTask discovers container-native Ingress cases where an Ingress backend matches a known NEG name.
	k8sAuditNEGToBackendServiceDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditNEGToBackendServiceDiscoveryTaskID,
		k8scommon.TagNEGToBackendServiceDiscovery,
		func(resourceLogs k8saudit.ResourceManifestLogGroupMap, _ string) k8scommon.NEGToBackendServiceMap {
			return discoverK8sAuditNEGToBackendService(resourceLogs)
		},
	)

	// k8sAuditBackendServiceToServiceDiscoveryTask extracts scoped BackendService to core/v1 Service mappings from L4 Service annotations and container-native Ingress backends.
	k8sAuditBackendServiceToServiceDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditBackendServiceToServiceDiscoveryTaskID,
		cloudlb.TagBackendServiceToServiceDiscovery,
		discoverK8sAuditBackendServiceToService,
	)

	// k8sAuditTargetPoolToServiceDiscoveryTask extracts scoped TargetPool to core/v1 Service mappings from L4 Service manifests.
	k8sAuditTargetPoolToServiceDiscoveryTask = defineK8sAuditDiscoveryTask(
		cloudlb.K8sAuditTargetPoolToServiceDiscoveryTaskID,
		cloudlb.TagTargetPoolToServiceDiscovery,
		func(resourceLogs k8saudit.ResourceManifestLogGroupMap, clusterRegion string) cloudlb.ResourceIdentityMap {
			return discoverEntryAnnotations(
				resourceLogs,
				entryAnnotationPaths{
					service: []structured.FieldPath{pathServiceTargetPool},
				},
				clusterRegion,
			)
		},
	)
)

type entryAnnotationPaths struct {
	ingress []structured.FieldPath
	gateway []structured.FieldPath
	service []structured.FieldPath
}

type scopedAnnotationRecorder struct {
	resource *k8saudit.ResourceIdentity
	scope    string
	dst      cloudlb.ResourceIdentityMap
}

func (r scopedAnnotationRecorder) recordSingle(reader *structured.NodeReader, fieldPath structured.FieldPath) {
	if key := normalizeScopedResourceKey(reader.ReadStringOrDefault(fieldPath, ""), r.scope); key != "" {
		r.dst[key] = r.resource
	}
}

func (r scopedAnnotationRecorder) recordCSV(reader *structured.NodeReader, fieldPath structured.FieldPath) {
	for item := range strings.SplitSeq(reader.ReadStringOrDefault(fieldPath, ""), ",") {
		if key := normalizeScopedResourceKey(item, r.scope); key != "" {
			r.dst[key] = r.resource
		}
	}
}

func defineK8sAuditDiscoveryTask[T any](
	id taskid.TaskImplementationID[T],
	tag coretask.Tag[T],
	discover func(resourceLogs k8saudit.ResourceManifestLogGroupMap, clusterRegion string) T,
) coretask.Task[T] {
	return inspectiontaskbase.DefineInspectionTask(
		id,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[T] {
			manifestGeneratorInput := coretask.Use(b, k8saudit.ManifestGeneratorTaskID.Ref())
			clusterInput := coretask.Use(b, cloudlb.ClusterIdentityTaskID.Ref())
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (T, error) {
				if taskMode == inspectioncore.TaskModeDryRun {
					var zero T
					return zero, nil
				}
				clusterRegion := clusterRegionFromLocation(clusterInput.Get(ctx).Location)
				return discover(manifestGeneratorInput.Get(ctx), clusterRegion), nil
			}
		},
		coretask.ProvidesTag(tag),
		coretask.WithFeatureGate(k8saudit.K8sAuditLogParserTailRef),
	)
}

func discoverEntryAnnotations(
	resourceLogs k8saudit.ResourceManifestLogGroupMap,
	paths entryAnnotationPaths,
	clusterRegion string,
) cloudlb.ResourceIdentityMap {
	result := make(cloudlb.ResourceIdentityMap)
	for _, group := range resourceLogs {
		if group.Resource.Type() != k8saudit.Resource {
			continue
		}
		switch {
		case isIngressResource(group.Resource):
			recordIngressAnnotations(group, paths.ingress, clusterRegion, result)
		case isGatewayResource(group.Resource):
			recordGatewayAnnotations(group, paths.gateway, clusterRegion, result)
		case isServiceResource(group.Resource):
			recordServiceAnnotations(group, paths.service, clusterRegion, result)
		}
	}
	return result
}

func recordIngressAnnotations(
	group *k8saudit.ResourceManifestLogGroup,
	paths []structured.FieldPath,
	clusterRegion string,
	dst cloudlb.ResourceIdentityMap,
) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		rec := scopedAnnotationRecorder{
			resource: group.Resource,
			scope:    resolveIngressReaderScope(l.ResourceBodyReader, clusterRegion),
			dst:      dst,
		}
		for _, fieldPath := range paths {
			rec.recordSingle(l.ResourceBodyReader, fieldPath)
		}
	}
}

func recordGatewayAnnotations(
	group *k8saudit.ResourceManifestLogGroup,
	paths []structured.FieldPath,
	clusterRegion string,
	dst cloudlb.ResourceIdentityMap,
) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		rec := scopedAnnotationRecorder{
			resource: group.Resource,
			scope:    gatewayDefaultScope(l.ResourceBodyReader.ReadStringOrDefault(pathGatewayClassName, ""), clusterRegion),
			dst:      dst,
		}
		for _, fieldPath := range paths {
			rec.recordCSV(l.ResourceBodyReader, fieldPath)
		}
	}
}

func recordServiceAnnotations(
	group *k8saudit.ResourceManifestLogGroup,
	paths []structured.FieldPath,
	clusterRegion string,
	dst cloudlb.ResourceIdentityMap,
) {
	rec := scopedAnnotationRecorder{
		resource: group.Resource,
		scope:    clusterRegion,
		dst:      dst,
	}
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		for _, fieldPath := range paths {
			rec.recordSingle(l.ResourceBodyReader, fieldPath)
		}
	}
}

func resolveIngressReaderScope(reader *structured.NodeReader, clusterRegion string) string {
	ingressClass := strings.TrimSpace(reader.ReadStringOrDefault(pathIngressClass, ""))
	if ingressClass == "" {
		ingressClass = strings.TrimSpace(reader.ReadStringOrDefault(pathIngressClassName, ""))
	}
	return ingressScopeFromClass(ingressClass, clusterRegion)
}

func discoverK8sAuditNEGToService(resourceLogs k8saudit.ResourceManifestLogGroupMap) cloudlb.ResourceIdentityMap {
	result := make(cloudlb.ResourceIdentityMap)
	for _, group := range resourceLogs {
		if group.Resource.Type() != k8saudit.Resource {
			continue
		}
		switch {
		case isServiceResource(group.Resource):
			processServiceNEGStatus(group, result)
		case isSNEGResource(group.Resource):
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
		case isIngressResource(group.Resource):
			collectGroupIngressBackends(group, ingressBackends)
		case isServiceResource(group.Resource):
			collectGroupServiceNEGs(group, knownNEGs)
		case isSNEGResource(group.Resource):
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

func discoverK8sAuditBackendServiceToService(
	resourceLogs k8saudit.ResourceManifestLogGroupMap,
	clusterRegion string,
) cloudlb.ResourceIdentityMap {
	result := discoverEntryAnnotations(
		resourceLogs,
		entryAnnotationPaths{service: []structured.FieldPath{pathServiceBackendService}},
		clusterRegion,
	)
	negToService := discoverK8sAuditNEGToService(resourceLogs)
	if len(negToService) == 0 {
		return result
	}
	for _, group := range resourceLogs {
		if group.Resource.Type() != k8saudit.Resource || !isIngressResource(group.Resource) {
			continue
		}
		recordIngressBackendServices(group, negToService, clusterRegion, result)
	}
	return result
}

func recordIngressBackendServices(
	group *k8saudit.ResourceManifestLogGroup,
	negToService cloudlb.ResourceIdentityMap,
	clusterRegion string,
	dst cloudlb.ResourceIdentityMap,
) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		scope := resolveIngressReaderScope(l.ResourceBodyReader, clusterRegion)
		for _, bsName := range parseIngressBackendsJSON(l.ResourceBodyReader.ReadStringOrDefault(pathIngressBackends, "")) {
			svcID := negToService[bsName]
			if svcID == nil {
				continue
			}
			if key := normalizeScopedResourceKey(bsName, scope); key != "" {
				dst[key] = svcID
			}
		}
	}
}

func processServiceNEGStatus(group *k8saudit.ResourceManifestLogGroup, dst cloudlb.ResourceIdentityMap) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		for _, negName := range parseNEGStatusJSON(l.ResourceBodyReader.ReadStringOrDefault(pathServiceNEGStatus, "")) {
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
		dst[group.Resource.Name] = newServiceIdentity(group.Resource.Namespace, svcName)
	}
}

func collectGroupIngressBackends(group *k8saudit.ResourceManifestLogGroup, dst map[string]struct{}) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		for _, bsName := range parseIngressBackendsJSON(l.ResourceBodyReader.ReadStringOrDefault(pathIngressBackends, "")) {
			dst[bsName] = struct{}{}
		}
	}
}

func collectGroupServiceNEGs(group *k8saudit.ResourceManifestLogGroup, dst map[string]struct{}) {
	for _, l := range group.Logs {
		if l.ResourceBodyReader == nil {
			continue
		}
		for _, negName := range parseNEGStatusJSON(l.ResourceBodyReader.ReadStringOrDefault(pathServiceNEGStatus, "")) {
			dst[negName] = struct{}{}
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

func isIngressResource(id *k8saudit.ResourceIdentity) bool {
	return id.APIVersion == "networking.k8s.io/v1" && id.Kind == "ingress"
}

func isGatewayResource(id *k8saudit.ResourceIdentity) bool {
	return id.Kind == "gateway" && (id.APIVersion == "gateway.networking.k8s.io/v1" || id.APIVersion == "gateway.networking.k8s.io/v1beta1")
}

func isServiceResource(id *k8saudit.ResourceIdentity) bool {
	return id.APIVersion == "core/v1" && id.Kind == "service"
}

func isSNEGResource(id *k8saudit.ResourceIdentity) bool {
	return id.APIVersion == "networking.gke.io/v1beta1" && id.Kind == "servicenetworkendpointgroup"
}
