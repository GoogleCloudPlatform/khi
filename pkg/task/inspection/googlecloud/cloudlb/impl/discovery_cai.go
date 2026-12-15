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
	"fmt"
	"log/slog"
	"strings"
	"time"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	caiAssetTypeURLMap               = "compute.googleapis.com/UrlMap"
	caiAssetTypeBackendService       = "compute.googleapis.com/BackendService"
	caiAssetTypeNetworkEndpointGroup = "compute.googleapis.com/NetworkEndpointGroup"
	caiAssetTypeForwardingRule       = "compute.googleapis.com/ForwardingRule"
	caiAssetTypeTargetPool           = "compute.googleapis.com/TargetPool"
)

const (
	clusterMatchUnknown clusterMatchStatus = iota
	clusterMatchYes
	clusterMatchOther
)

var caiLBAssetTypes = []string{
	caiAssetTypeURLMap,
	caiAssetTypeBackendService,
	caiAssetTypeNetworkEndpointGroup,
	caiAssetTypeForwardingRule,
	caiAssetTypeTargetPool,
}

// caiLBTopologyDiscoveryTask discovers Cloud Load Balancing topology from Cloud Asset Inventory temporal history.
var caiLBTopologyDiscoveryTask = inspectiontaskbase.DefineInspectionTask(
	cloudlb.CAILBTopologyDiscoveryTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[*cloudlb.LBTopology] {
		clusterInput := coretask.Use(b, cloudlb.ClusterIdentityTaskID.Ref())
		clientFactoryInput := coretask.Use(b, gcpcommon.APIClientFactoryTaskID.Ref())
		callOptionInjectorInput := coretask.Use(b, gcpcommon.APIClientCallOptionsInjectorTaskID.Ref())
		startTimeInput := coretask.Use(b, gcpcommon.InputStartTimeTaskID.Ref())
		endTimeInput := coretask.Use(b, gcpcommon.InputEndTimeTaskID.Ref())
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (*cloudlb.LBTopology, error) {
			if taskMode == inspectioncore.TaskModeDryRun {
				return cloudlb.NewLBTopology(), nil
			}
			cluster := clusterInput.Get(ctx)
			if !cluster.IsComplete() {
				return cloudlb.NewLBTopology(), nil
			}
			fetcher := gcpcommon.NewCAIFetcher(clientFactoryInput.Get(ctx), callOptionInjectorInput.Get(ctx), cluster.ProjectID)
			return discoverCAILBTopology(ctx, fetcher, cluster, startTimeInput.Get(ctx), endTimeInput.Get(ctx)), nil
		}
	},
	coretask.ProvidesTag(cloudlb.TagLBTopologyDiscovery),
)

type clusterMatchStatus int

type caiLBDescription struct {
	K8sResource        string `json:"k8sResource"`
	K8sCluster         string `json:"k8sCluster"`
	IngressName        string `json:"k8s.io/ingress-name"`
	ClusterName        string `json:"k8s.io/cluster-name"`
	ClusterLocation    string `json:"k8s.io/cluster-location"`
	ServiceName        string `json:"kubernetes.io/service-name"`
	NEGServiceName     string `json:"service-name"`
	Namespace          string `json:"namespace"`
	ClusterUID         string `json:"cluster-uid"`
	NEGClusterName     string `json:"cluster-name"`
	NEGClusterLocation string `json:"cluster-location"`
}

type computeResourceRef struct {
	resourceType string
	name         string
}

type caiURLMapRecord struct {
	name            string
	desc            caiLBDescription
	backendServices []string
}

type caiNEGRecord struct {
	name string
	desc caiLBDescription
}

type caiBackendServiceRecord struct {
	name       string
	desc       caiLBDescription
	negNames   []string
	usedByRefs []computeResourceRef
}

type caiTargetPoolRecord struct {
	name string
	desc caiLBDescription
}

type caiForwardingRuleRecord struct {
	name           string
	desc           caiLBDescription
	ipAddress      string
	backendService string
	targetRef      computeResourceRef
}

type caiTopologyGraph struct {
	cluster                 k8scommon.GoogleCloudClusterIdentity
	topo                    *cloudlb.LBTopology
	urlMaps                 []caiURLMapRecord
	negs                    []caiNEGRecord
	backendServices         []caiBackendServiceRecord
	targetPools             []caiTargetPoolRecord
	forwardingRules         []caiForwardingRuleRecord
	backendServiceToEntry   map[string]*k8saudit.ResourceIdentity
	excludedBackendServices map[string]bool
	excludedNEGs            map[string]bool
	excludedClusterUIDs     map[string]bool
	targetPoolToService     map[string]*k8saudit.ResourceIdentity
}

func discoverCAILBTopology(
	ctx context.Context,
	fetcher gcpcommon.CAIFetcher,
	cluster k8scommon.GoogleCloudClusterIdentity,
	startTime, endTime time.Time,
) *cloudlb.LBTopology {
	scope := fmt.Sprintf("projects/%s", cluster.ProjectID)
	searchResults, err := fetcher.SearchResources(ctx, scope, "", caiLBAssetTypes, nil)
	if err != nil {
		slog.WarnContext(ctx, "failed to search Cloud Load Balancing assets from CAI; skipping CAI LB topology discovery", "scope", scope, "error", err)
		return cloudlb.NewLBTopology()
	}

	assetNames := uniqueAssetNames(searchResults)
	if len(assetNames) == 0 {
		return cloudlb.NewLBTopology()
	}

	timeWindow := &assetpb.TimeWindow{
		StartTime: timestamppb.New(startTime),
		EndTime:   timestamppb.New(endTime),
	}
	temporalAssets, err := fetcher.BatchGetAssetsHistory(ctx, scope, assetNames, assetpb.ContentType_RESOURCE, timeWindow)
	if err != nil {
		slog.WarnContext(ctx, "failed to fetch Cloud Load Balancing asset history from CAI; skipping CAI LB topology discovery", "scope", scope, "error", err)
		return cloudlb.NewLBTopology()
	}

	return buildLBTopologyFromCAIAssets(temporalAssets, cluster)
}

func uniqueAssetNames(results []*assetpb.ResourceSearchResult) []string {
	seen := make(map[string]struct{}, len(results))
	names := make([]string, 0, len(results))
	for _, res := range results {
		if res == nil || res.Name == "" {
			continue
		}
		if _, exists := seen[res.Name]; exists {
			continue
		}
		seen[res.Name] = struct{}{}
		names = append(names, res.Name)
	}
	return names
}

func buildLBTopologyFromCAIAssets(temporalAssets []*assetpb.TemporalAsset, cluster k8scommon.GoogleCloudClusterIdentity) *cloudlb.LBTopology {
	g := &caiTopologyGraph{
		cluster:                 cluster,
		topo:                    cloudlb.NewLBTopology(),
		backendServiceToEntry:   make(map[string]*k8saudit.ResourceIdentity),
		excludedBackendServices: make(map[string]bool),
		excludedNEGs:            make(map[string]bool),
		excludedClusterUIDs:     make(map[string]bool),
		targetPoolToService:     make(map[string]*k8saudit.ResourceIdentity),
	}

	for _, ta := range temporalAssets {
		asset := extractEffectiveAsset(ta)
		if asset == nil {
			continue
		}
		g.collectAsset(asset)
	}

	g.resolveURLMaps()
	g.resolveExclusions()
	g.resolveNEGs()
	g.resolveBackendServices()
	g.resolveTargetPools()
	g.resolveForwardingRules()
	return g.topo
}

func extractEffectiveAsset(ta *assetpb.TemporalAsset) *assetpb.Asset {
	if ta.GetAsset().GetResource().GetData() != nil {
		return ta.GetAsset()
	}
	if ta.GetPriorAsset().GetResource().GetData() != nil {
		return ta.GetPriorAsset()
	}
	return nil
}

func (g *caiTopologyGraph) collectAsset(asset *assetpb.Asset) {
	data := asset.GetResource().GetData()
	name := structStringField(data, "name")
	if name == "" {
		_, name = extractComputeResourceRef(asset.GetName())
	}
	if name == "" {
		return
	}
	desc := parseCAIDescription(structStringField(data, "description"))

	switch asset.GetAssetType() {
	case caiAssetTypeURLMap:
		g.urlMaps = append(g.urlMaps, caiURLMapRecord{
			name:            name,
			desc:            desc,
			backendServices: extractURLMapBackendServices(data),
		})
	case caiAssetTypeNetworkEndpointGroup:
		g.negs = append(g.negs, caiNEGRecord{
			name: name,
			desc: desc,
		})
	case caiAssetTypeBackendService:
		g.backendServices = append(g.backendServices, caiBackendServiceRecord{
			name:       name,
			desc:       desc,
			negNames:   extractBackendServiceNEGs(data),
			usedByRefs: extractBackendServiceUsedBy(data),
		})
	case caiAssetTypeTargetPool:
		g.targetPools = append(g.targetPools, caiTargetPoolRecord{
			name: name,
			desc: desc,
		})
	case caiAssetTypeForwardingRule:
		_, bsName := extractComputeResourceRef(structStringField(data, "backendService"))
		targetType, targetName := extractComputeResourceRef(structStringField(data, "target"))
		g.forwardingRules = append(g.forwardingRules, caiForwardingRuleRecord{
			name:           name,
			desc:           desc,
			ipAddress:      structStringField(data, "IPAddress"),
			backendService: bsName,
			targetRef:      computeResourceRef{resourceType: targetType, name: targetName},
		})
	}
}

func (g *caiTopologyGraph) resolveURLMaps() {
	for _, um := range g.urlMaps {
		match := matchCAICluster(um.desc, g.cluster)
		if match == clusterMatchOther {
			for _, bsName := range um.backendServices {
				g.excludedBackendServices[bsName] = true
			}
			continue
		}
		entryID := parseEntryFromDescription(um.desc)
		if entryID == nil {
			continue
		}
		g.topo.URLMapToEntry[um.name] = entryID
		for _, bsName := range um.backendServices {
			g.backendServiceToEntry[bsName] = entryID
		}
	}
}

func (g *caiTopologyGraph) resolveExclusions() {
	for _, bs := range g.backendServices {
		if g.excludedBackendServices[bs.name] || matchCAICluster(bs.desc, g.cluster) == clusterMatchOther {
			g.excludedBackendServices[bs.name] = true
			for _, negName := range bs.negNames {
				g.excludedNEGs[negName] = true
			}
		}
	}
	for _, neg := range g.negs {
		if g.excludedNEGs[neg.name] || matchCAICluster(neg.desc, g.cluster) == clusterMatchOther {
			g.excludedNEGs[neg.name] = true
			if neg.desc.ClusterUID != "" {
				g.excludedClusterUIDs[neg.desc.ClusterUID] = true
			}
		}
	}
}

func (g *caiTopologyGraph) resolveNEGs() {
	for _, neg := range g.negs {
		if g.excludedNEGs[neg.name] {
			continue
		}
		if neg.desc.ClusterUID != "" && g.excludedClusterUIDs[neg.desc.ClusterUID] {
			continue
		}
		if neg.desc.Namespace == "" || neg.desc.NEGServiceName == "" {
			continue
		}
		g.topo.NEGToService[neg.name] = newServiceIdentity(neg.desc.Namespace, neg.desc.NEGServiceName)
	}
}

func (g *caiTopologyGraph) resolveBackendServices() {
	for _, bs := range g.backendServices {
		if g.excludedBackendServices[bs.name] {
			continue
		}
		svcID := g.resolveBackendServiceTarget(bs)
		if svcID != nil {
			g.topo.BackendServiceToService[bs.name] = svcID
		}
		g.linkBackendServiceUsedBy(bs, svcID)
	}
}

func (g *caiTopologyGraph) resolveBackendServiceTarget(bs caiBackendServiceRecord) *k8saudit.ResourceIdentity {
	for _, negName := range bs.negNames {
		if svcID, ok := g.topo.NEGToService[negName]; ok {
			return svcID
		}
	}
	return parseServiceFromDescription(bs.desc)
}

func (g *caiTopologyGraph) linkBackendServiceUsedBy(bs caiBackendServiceRecord, svcID *k8saudit.ResourceIdentity) {
	proxyOwner := g.backendServiceToEntry[bs.name]
	if proxyOwner == nil {
		proxyOwner = g.findURLMapEntryInUsedBy(bs.usedByRefs)
	}
	if proxyOwner == nil {
		proxyOwner = svcID
	}
	if proxyOwner == nil {
		return
	}
	for _, ref := range bs.usedByRefs {
		if isTargetProxyType(ref.resourceType) {
			g.topo.TargetProxyToEntry[ref.name] = proxyOwner
		}
	}
}

func (g *caiTopologyGraph) findURLMapEntryInUsedBy(refs []computeResourceRef) *k8saudit.ResourceIdentity {
	for _, ref := range refs {
		if ref.resourceType != "urlMaps" {
			continue
		}
		if umEntry, ok := g.topo.URLMapToEntry[ref.name]; ok {
			return umEntry
		}
	}
	return nil
}

func (g *caiTopologyGraph) resolveTargetPools() {
	for _, tp := range g.targetPools {
		if matchCAICluster(tp.desc, g.cluster) == clusterMatchOther {
			continue
		}
		if svcID := parseServiceFromDescription(tp.desc); svcID != nil {
			g.targetPoolToService[tp.name] = svcID
		}
	}
}

func (g *caiTopologyGraph) resolveForwardingRules() {
	for _, fr := range g.forwardingRules {
		if matchCAICluster(fr.desc, g.cluster) == clusterMatchOther {
			continue
		}
		entryID := g.resolveForwardingRuleTarget(fr)
		if entryID == nil {
			continue
		}
		g.topo.ForwardingRuleToEntry[fr.name] = entryID
		if fr.ipAddress != "" {
			g.topo.VIPToResource[fr.ipAddress] = entryID
		}
	}
}

func (g *caiTopologyGraph) resolveForwardingRuleTarget(fr caiForwardingRuleRecord) *k8saudit.ResourceIdentity {
	if entryID := parseEntryFromDescription(fr.desc); entryID != nil {
		return entryID
	}
	if fr.backendService != "" {
		if svcID := g.topo.BackendServiceToService[fr.backendService]; svcID != nil {
			return svcID
		}
		return g.backendServiceToEntry[fr.backendService]
	}
	if fr.targetRef.resourceType == "targetPools" {
		return g.targetPoolToService[fr.targetRef.name]
	}
	if isTargetProxyType(fr.targetRef.resourceType) {
		return g.topo.TargetProxyToEntry[fr.targetRef.name]
	}
	return nil
}

func parseCAIDescription(raw string) caiLBDescription {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") {
		return caiLBDescription{}
	}
	var desc caiLBDescription
	if err := json.Unmarshal([]byte(trimmed), &desc); err != nil {
		return caiLBDescription{}
	}
	return desc
}

func matchCAICluster(desc caiLBDescription, cluster k8scommon.GoogleCloudClusterIdentity) clusterMatchStatus {
	if desc.K8sCluster != "" {
		locSuffix := "/locations/" + cluster.Location + "/clusters/" + cluster.ClusterName
		zoneSuffix := "/zones/" + cluster.Location + "/clusters/" + cluster.ClusterName
		if strings.HasSuffix(desc.K8sCluster, locSuffix) || strings.HasSuffix(desc.K8sCluster, zoneSuffix) {
			return clusterMatchYes
		}
		return clusterMatchOther
	}

	name, loc := desc.ClusterName, desc.ClusterLocation
	if name == "" {
		name, loc = desc.NEGClusterName, desc.NEGClusterLocation
	}
	if name == "" {
		return clusterMatchUnknown
	}
	if name == cluster.ClusterName && (loc == "" || loc == cluster.Location) {
		return clusterMatchYes
	}
	return clusterMatchOther
}

func parseEntryFromDescription(desc caiLBDescription) *k8saudit.ResourceIdentity {
	if id := parseK8sResourcePath(desc.K8sResource); id != nil {
		return id
	}
	if id := parseNamespacedName(desc.IngressName, "networking.k8s.io/v1", "ingress"); id != nil {
		return id
	}
	return parseServiceFromDescription(desc)
}

func parseServiceFromDescription(desc caiLBDescription) *k8saudit.ResourceIdentity {
	if id := parseNamespacedName(desc.ServiceName, "core/v1", "service"); id != nil {
		return id
	}
	if id := parseK8sResourcePath(desc.K8sResource); id != nil && id.Kind == "service" {
		return id
	}
	return nil
}

func parseK8sResourcePath(rawPath string) *k8saudit.ResourceIdentity {
	parts := strings.Split(strings.Trim(rawPath, "/"), "/")
	if len(parts) != 4 || parts[0] != "namespaces" || parts[1] == "" || parts[3] == "" {
		return nil
	}
	ns, kindPlural, name := parts[1], parts[2], parts[3]
	switch kindPlural {
	case "gateways":
		return &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: ns, Name: name}
	case "ingresses":
		return &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: ns, Name: name}
	case "services":
		return newServiceIdentity(ns, name)
	default:
		return nil
	}
}

func parseNamespacedName(raw, apiVersion, kind string) *k8saudit.ResourceIdentity {
	ns, name, ok := strings.Cut(raw, "/")
	if !ok || ns == "" || name == "" || strings.Contains(name, "/") {
		return nil
	}
	return &k8saudit.ResourceIdentity{
		APIVersion: apiVersion,
		Kind:       kind,
		Namespace:  ns,
		Name:       name,
	}
}

func newServiceIdentity(namespace, name string) *k8saudit.ResourceIdentity {
	return &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "service",
		Namespace:  namespace,
		Name:       name,
	}
}

func extractURLMapBackendServices(data *structpb.Struct) []string {
	var result []string
	addURL := func(rawURL string) {
		resType, bsName := extractComputeResourceRef(rawURL)
		if resType == "backendServices" {
			result = append(result, bsName)
		}
	}

	addURL(structStringField(data, "defaultService"))
	for _, pm := range structListStructs(data, "pathMatchers") {
		addURL(structStringField(pm, "defaultService"))
		collectRuleBackendServices(pm, "routeRules", addURL)
		collectRuleBackendServices(pm, "pathRules", addURL)
	}
	return result
}

func collectRuleBackendServices(pm *structpb.Struct, field string, addURL func(string)) {
	for _, rule := range structListStructs(pm, field) {
		addURL(structStringField(rule, "service"))
		routeAction := structStructField(rule, "routeAction")
		for _, wbs := range structListStructs(routeAction, "weightedBackendServices") {
			addURL(structStringField(wbs, "backendService"))
		}
	}
}

func extractBackendServiceNEGs(data *structpb.Struct) []string {
	var negs []string
	for _, backend := range structListStructs(data, "backends") {
		resType, negName := extractComputeResourceRef(structStringField(backend, "group"))
		if resType == "networkEndpointGroups" {
			negs = append(negs, negName)
		}
	}
	return negs
}

func extractBackendServiceUsedBy(data *structpb.Struct) []computeResourceRef {
	var refs []computeResourceRef
	for _, entry := range structListStructs(data, "usedBy") {
		resType, name := extractComputeResourceRef(structStringField(entry, "reference"))
		if resType != "" {
			refs = append(refs, computeResourceRef{resourceType: resType, name: name})
		}
	}
	return refs
}

func extractComputeResourceRef(rawURL string) (string, string) {
	trimmed := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) < 2 {
		return "", ""
	}
	resType, name := parts[len(parts)-2], parts[len(parts)-1]
	if resType == "" {
		return "", ""
	}
	return resType, name
}

func isTargetProxyType(resType string) bool {
	switch resType {
	case "targetHttpProxies", "targetHttpsProxies", "targetTcpProxies", "targetSslProxies":
		return true
	default:
		return false
	}
}

func structStringField(s *structpb.Struct, key string) string {
	return s.GetFields()[key].GetStringValue()
}

func structStructField(s *structpb.Struct, key string) *structpb.Struct {
	return s.GetFields()[key].GetStructValue()
}

func structListStructs(s *structpb.Struct, key string) []*structpb.Struct {
	items := s.GetFields()[key].GetListValue().GetValues()
	result := make([]*structpb.Struct, 0, len(items))
	for _, item := range items {
		if st := item.GetStructValue(); st != nil {
			result = append(result, st)
		}
	}
	return result
}
