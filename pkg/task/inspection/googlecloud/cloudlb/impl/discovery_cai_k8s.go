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
	"strings"
	"time"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
)

type scopedSeedTarget struct {
	allowed map[string]bool
	dst     cloudlb.ResourceIdentityMap
}

func (g *caiTopologyGraph) collectK8sAsset(asset *assetpb.Asset, observedAt time.Time) {
	assetName := asset.GetName()
	if !g.matchesClusterK8sAsset(assetName) {
		return
	}
	data := asset.GetResource().GetData()
	switch asset.GetAssetType() {
	case caiAssetTypeK8sNamespace:
		g.collectK8sNamespace(assetName, data)
	case caiAssetTypeK8sService:
		g.collectK8sService(assetName, data, observedAt)
	case caiAssetTypeK8sIngress:
		g.collectK8sIngress(assetName, data, observedAt)
	case caiAssetTypeK8sGateway:
		g.collectK8sGateway(assetName, data, observedAt)
	}
}

func (g *caiTopologyGraph) matchesClusterK8sAsset(assetName string) bool {
	for _, prefix := range g.clusterK8sPrefixes {
		if strings.HasPrefix(assetName, prefix) {
			return true
		}
	}
	return false
}

func (g *caiTopologyGraph) collectK8sNamespace(assetName string, data *structpb.Struct) {
	ns, name := parseK8sAssetNamespaceAndName(assetName)
	if ns != "" || name != "kube-system" {
		return
	}
	if uid := strings.TrimSpace(structStringField(structStructField(data, "metadata"), "uid")); uid != "" {
		g.kubeSystemUID = uid
	}
}

func (g *caiTopologyGraph) collectK8sService(assetName string, data *structpb.Struct, observedAt time.Time) {
	meta := structStructField(data, "metadata")
	ns, name := k8sObjectNamespaceAndName(assetName, meta)
	if ns == "" || name == "" {
		return
	}
	svcID := newServiceIdentity(ns, name)
	ann := structStructField(meta, "annotations")
	seedScopedValue(structStringField(ann, annServiceTCPForwardingRule), g.clusterRegion, svcID, scopedSeedTarget{
		allowed: g.allowedFRs,
		dst:     g.resolved.forwardingRuleToEntry,
	})
	seedScopedValue(structStringField(ann, annServiceBackendService), g.clusterRegion, svcID, scopedSeedTarget{
		allowed: g.allowedBSs,
		dst:     g.resolved.backendServiceToService,
	})
	seedScopedValue(structStringField(ann, annServiceTargetPool), g.clusterRegion, svcID, scopedSeedTarget{
		allowed: g.allowedTPools,
		dst:     g.resolved.targetPoolToService,
	})
	for _, negName := range parseNEGStatusJSON(structStringField(ann, annServiceNEGStatus)) {
		g.allowedNEGs[negName] = true
		g.resolved.negToService[negName] = svcID
	}
	g.recordLoadBalancerIngressVIPs(data, observedAt, svcID)
}

func (g *caiTopologyGraph) collectK8sIngress(assetName string, data *structpb.Struct, observedAt time.Time) {
	meta := structStructField(data, "metadata")
	ns, name := k8sObjectNamespaceAndName(assetName, meta)
	if ns == "" || name == "" {
		return
	}
	ingID := newIngressIdentity(ns, name)
	ann := structStructField(meta, "annotations")
	ingressClass := strings.TrimSpace(structStringField(ann, annIngressClass))
	if ingressClass == "" {
		ingressClass = strings.TrimSpace(structStringField(structStructField(data, "spec"), "ingressClassName"))
	}
	scope := ingressScopeFromClass(ingressClass, g.clusterRegion)
	frTarget := scopedSeedTarget{allowed: g.allowedFRs, dst: g.resolved.forwardingRuleToEntry}
	seedScopedValue(structStringField(ann, annIngressForwardingRule), scope, ingID, frTarget)
	seedScopedValue(structStringField(ann, annIngressHTTPSForwarding), scope, ingID, frTarget)
	seedScopedValue(structStringField(ann, annIngressURLMap), scope, ingID, scopedSeedTarget{
		allowed: g.allowedUMs,
		dst:     g.resolved.urlMapToEntry,
	})
	tpTarget := scopedSeedTarget{allowed: g.allowedTProxies, dst: g.resolved.targetProxyToEntry}
	seedScopedValue(structStringField(ann, annIngressTargetProxy), scope, ingID, tpTarget)
	seedScopedValue(structStringField(ann, annIngressHTTPSTargetProxy), scope, ingID, tpTarget)
	bsTarget := scopedSeedTarget{allowed: g.allowedBSs, dst: g.backendServiceToEntry}
	for _, bsName := range parseIngressBackendsJSON(structStringField(ann, annIngressBackends)) {
		seedScopedValue(bsName, scope, ingID, bsTarget)
	}
	g.recordLoadBalancerIngressVIPs(data, observedAt, ingID)
}

func (g *caiTopologyGraph) collectK8sGateway(assetName string, data *structpb.Struct, observedAt time.Time) {
	// CAI stores the full Gateway CRD object (including spec and status) under resource.data.json while keeping a top-level metadata copy.
	obj := unwrapK8sCRDData(data)
	meta := structStructField(obj, "metadata")
	if meta == nil {
		meta = structStructField(data, "metadata")
	}
	ns, name := k8sObjectNamespaceAndName(assetName, meta)
	if ns == "" || name == "" {
		return
	}
	gwID := newGatewayIdentity(ns, name)
	ann := structStructField(meta, "annotations")
	scope := gatewayDefaultScope(structStringField(structStructField(obj, "spec"), "gatewayClassName"), g.clusterRegion)
	seedScopedCSV(structStringField(ann, annGatewayForwardingRules), scope, gwID, scopedSeedTarget{
		allowed: g.allowedFRs,
		dst:     g.resolved.forwardingRuleToEntry,
	})
	seedScopedCSV(structStringField(ann, annGatewayURLMaps), scope, gwID, scopedSeedTarget{
		allowed: g.allowedUMs,
		dst:     g.resolved.urlMapToEntry,
	})
	tpTarget := scopedSeedTarget{allowed: g.allowedTProxies, dst: g.resolved.targetProxyToEntry}
	seedScopedCSV(structStringField(ann, annGatewayTargetHTTPProxies), scope, gwID, tpTarget)
	seedScopedCSV(structStringField(ann, annGatewayTargetHTTPSProxies), scope, gwID, tpTarget)
	seedScopedCSV(structStringField(ann, annGatewayTargetTCPProxies), scope, gwID, tpTarget)
	seedScopedCSV(structStringField(ann, annGatewayBackendServices), scope, gwID, scopedSeedTarget{
		allowed: g.allowedBSs,
		dst:     g.backendServiceToEntry,
	})
	g.recordGatewayAddressVIPs(obj, observedAt, gwID)
}

func (g *caiTopologyGraph) recordLoadBalancerIngressVIPs(data *structpb.Struct, observedAt time.Time, holder *k8saudit.ResourceIdentity) {
	lbStatus := structStructField(structStructField(data, "status"), "loadBalancer")
	for _, entry := range structListStructs(lbStatus, "ingress") {
		g.recordVIPLease(structStringField(entry, "ip"), observedAt, holder)
	}
}

func (g *caiTopologyGraph) recordGatewayAddressVIPs(obj *structpb.Struct, observedAt time.Time, holder *k8saudit.ResourceIdentity) {
	for _, addr := range structListStructs(structStructField(obj, "status"), "addresses") {
		addrType := strings.TrimSpace(structStringField(addr, "type"))
		if addrType != "" && addrType != "IPAddress" {
			continue
		}
		g.recordVIPLease(structStringField(addr, "value"), observedAt, holder)
	}
}

func unwrapK8sCRDData(data *structpb.Struct) *structpb.Struct {
	if inner := structStructField(data, "json"); inner != nil {
		return inner
	}
	return data
}

func k8sObjectNamespaceAndName(assetName string, metadata *structpb.Struct) (string, string) {
	ns := strings.TrimSpace(structStringField(metadata, "namespace"))
	name := strings.TrimSpace(structStringField(metadata, "name"))
	if ns != "" && name != "" {
		return ns, name
	}
	parsedNS, parsedName := parseK8sAssetNamespaceAndName(assetName)
	if ns == "" {
		ns = parsedNS
	}
	if name == "" {
		name = parsedName
	}
	return ns, name
}

func seedScopedValue(raw, defaultScope string, id *k8saudit.ResourceIdentity, target scopedSeedTarget) {
	key := normalizeScopedResourceKey(raw, defaultScope)
	if key == "" {
		return
	}
	target.allowed[key] = true
	target.dst[key] = id
}

func seedScopedCSV(raw, defaultScope string, id *k8saudit.ResourceIdentity, target scopedSeedTarget) {
	for item := range strings.SplitSeq(raw, ",") {
		seedScopedValue(item, defaultScope, id, target)
	}
}
