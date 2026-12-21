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

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/model/history/resourceinfo/resourcelease"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	caiAssetTypeK8sNamespace         = "k8s.io/Namespace"
	caiAssetTypeK8sService           = "k8s.io/Service"
	caiAssetTypeK8sIngress           = "networking.k8s.io/Ingress"
	caiAssetTypeK8sGateway           = "gateway.networking.k8s.io/Gateway"
	caiAssetTypeURLMap               = "compute.googleapis.com/UrlMap"
	caiAssetTypeBackendService       = "compute.googleapis.com/BackendService"
	caiAssetTypeRegionBackendService = "compute.googleapis.com/RegionBackendService"
	caiAssetTypeNetworkEndpointGroup = "compute.googleapis.com/NetworkEndpointGroup"
	caiAssetTypeForwardingRule       = "compute.googleapis.com/ForwardingRule"
	caiAssetTypeGlobalForwardingRule = "compute.googleapis.com/GlobalForwardingRule"
	caiAssetTypeTargetHTTPProxy      = "compute.googleapis.com/TargetHttpProxy"
	caiAssetTypeTargetHTTPSProxy     = "compute.googleapis.com/TargetHttpsProxy"
	caiAssetTypeTargetTCPProxy       = "compute.googleapis.com/TargetTcpProxy"
	caiAssetTypeTargetSSLProxy       = "compute.googleapis.com/TargetSslProxy"
	caiAssetTypeTargetPool           = "compute.googleapis.com/TargetPool"
)

var (
	// ListAssets separates regional BackendService and global ForwardingRule into distinct asset types,
	// so both global and regional names must be listed alongside the four Kubernetes seed types.
	caiLBAssetTypes = []string{
		caiAssetTypeK8sNamespace,
		caiAssetTypeK8sService,
		caiAssetTypeK8sIngress,
		caiAssetTypeK8sGateway,
		caiAssetTypeURLMap,
		caiAssetTypeBackendService,
		caiAssetTypeRegionBackendService,
		caiAssetTypeNetworkEndpointGroup,
		caiAssetTypeForwardingRule,
		caiAssetTypeGlobalForwardingRule,
		caiAssetTypeTargetHTTPProxy,
		caiAssetTypeTargetHTTPSProxy,
		caiAssetTypeTargetTCPProxy,
		caiAssetTypeTargetSSLProxy,
		caiAssetTypeTargetPool,
	}

	// caiLBGraphTaskID is the internal task ID for the shared CAI fetch and graph resolution task.
	caiLBGraphTaskID = taskid.NewDefaultImplementationID[*caiResolvedLBGraph](cloudlb.TaskIDPrefix + "discovery/cai-lb-graph")

	// caiLBGraphTask fetches a point-in-time Cloud Load Balancing snapshot from CAI at inspection start time and resolves the cluster-scoped LB graph.
	caiLBGraphTask = inspectiontaskbase.DefineInspectionTask(
		caiLBGraphTaskID,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[*caiResolvedLBGraph] {
			clusterInput := coretask.Use(b, cloudlb.ClusterIdentityTaskID.Ref())
			clientFactoryInput := coretask.Use(b, gcpcommon.APIClientFactoryTaskID.Ref())
			callOptionInjectorInput := coretask.Use(b, gcpcommon.APIClientCallOptionsInjectorTaskID.Ref())
			startTimeInput := coretask.Use(b, gcpcommon.InputStartTimeTaskID.Ref())
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (*caiResolvedLBGraph, error) {
				if taskMode == inspectioncore.TaskModeDryRun {
					return newCAIResolvedLBGraph(), nil
				}
				cluster := clusterInput.Get(ctx)
				if !cluster.IsComplete() {
					return newCAIResolvedLBGraph(), nil
				}
				fetcher := gcpcommon.NewCAIFetcher(clientFactoryInput.Get(ctx), callOptionInjectorInput.Get(ctx), cluster.ProjectID)
				return discoverCAILBGraph(ctx, fetcher, cluster, startTimeInput.Get(ctx)), nil
			}
		},
	)

	// caiForwardingRuleDiscoveryTask projects forwarding rule to Kubernetes entry mappings from the resolved CAI LB graph.
	caiForwardingRuleDiscoveryTask = defineCAIProjectionTask(
		cloudlb.CAIForwardingRuleDiscoveryTaskID,
		cloudlb.TagForwardingRuleToEntryDiscovery,
		func(g *caiResolvedLBGraph) cloudlb.ResourceIdentityMap {
			return g.forwardingRuleToEntry
		},
	)

	// caiURLMapDiscoveryTask projects URL map to Kubernetes entry mappings from the resolved CAI LB graph.
	caiURLMapDiscoveryTask = defineCAIProjectionTask(
		cloudlb.CAIURLMapDiscoveryTaskID,
		cloudlb.TagURLMapToEntryDiscovery,
		func(g *caiResolvedLBGraph) cloudlb.ResourceIdentityMap {
			return g.urlMapToEntry
		},
	)

	// caiTargetProxyDiscoveryTask projects target proxy to Kubernetes entry mappings from the resolved CAI LB graph.
	caiTargetProxyDiscoveryTask = defineCAIProjectionTask(
		cloudlb.CAITargetProxyDiscoveryTaskID,
		cloudlb.TagTargetProxyToEntryDiscovery,
		func(g *caiResolvedLBGraph) cloudlb.ResourceIdentityMap {
			return g.targetProxyToEntry
		},
	)

	// caiNEGToServiceDiscoveryTask projects NEG to core/v1 Kubernetes Service mappings from the resolved CAI LB graph.
	caiNEGToServiceDiscoveryTask = defineCAIProjectionTask(
		cloudlb.CAINEGToServiceDiscoveryTaskID,
		cloudlb.TagNEGToServiceDiscovery,
		func(g *caiResolvedLBGraph) cloudlb.ResourceIdentityMap {
			return g.negToService
		},
	)

	// caiNEGToBackendServiceDiscoveryTask projects NEG to BackendService mappings from the resolved CAI LB graph into the shared k8scommon inventory when Cloud LB discovery is active.
	caiNEGToBackendServiceDiscoveryTask = defineCAIProjectionTask(
		cloudlb.CAINEGToBackendServiceDiscoveryTaskID,
		k8scommon.TagNEGToBackendServiceDiscovery,
		func(g *caiResolvedLBGraph) k8scommon.NEGToBackendServiceMap {
			return g.negToBackendService
		},
		coretask.WithFeatureGate(cloudlb.ForwardingRuleToEntryInventoryTaskID.Ref()),
	)

	// caiBackendServiceToServiceDiscoveryTask projects scoped BackendService to Kubernetes Service mappings from the resolved CAI LB graph.
	caiBackendServiceToServiceDiscoveryTask = defineCAIProjectionTask(
		cloudlb.CAIBackendServiceToServiceDiscoveryTaskID,
		cloudlb.TagBackendServiceToServiceDiscovery,
		func(g *caiResolvedLBGraph) cloudlb.ResourceIdentityMap {
			return g.backendServiceToService
		},
	)

	// caiTargetPoolToServiceDiscoveryTask projects scoped TargetPool to Kubernetes Service mappings from the resolved CAI LB graph.
	caiTargetPoolToServiceDiscoveryTask = defineCAIProjectionTask(
		cloudlb.CAITargetPoolToServiceDiscoveryTaskID,
		cloudlb.TagTargetPoolToServiceDiscovery,
		func(g *caiResolvedLBGraph) cloudlb.ResourceIdentityMap {
			return g.targetPoolToService
		},
	)

	// caiLBVIPDiscoveryTask projects load balancer VIP lease histories from the resolved CAI LB graph into the shared k8saudit IP lease inventory when Cloud LB discovery is active.
	caiLBVIPDiscoveryTask = defineCAIProjectionTask(
		cloudlb.CAILBVIPDiscoveryTaskID,
		k8saudit.TagIPLeaseHistoryDiscovery,
		func(g *caiResolvedLBGraph) k8saudit.IPLeaseHistory {
			return g.vipLeases
		},
		coretask.WithFeatureGate(cloudlb.ForwardingRuleToEntryInventoryTaskID.Ref()),
	)
)

type caiResolvedLBGraph struct {
	forwardingRuleToEntry   cloudlb.ResourceIdentityMap
	urlMapToEntry           cloudlb.ResourceIdentityMap
	targetProxyToEntry      cloudlb.ResourceIdentityMap
	negToService            cloudlb.ResourceIdentityMap
	negToBackendService     k8scommon.NEGToBackendServiceMap
	backendServiceToService cloudlb.ResourceIdentityMap
	targetPoolToService     cloudlb.ResourceIdentityMap
	vipLeases               k8saudit.IPLeaseHistory
	kubeSystemUID           string
	snapshots               map[string]*gcpcommon.CAIAssetSnapshot
}

type caiLBDescription struct {
	K8sResource              string `json:"k8sResource"`
	K8sCluster               string `json:"k8sCluster"`
	IngressName              string `json:"kubernetes.io/ingress-name"`
	ServiceName              string `json:"kubernetes.io/service-name"`
	GKENetworkingServiceName string `json:"networking.gke.io/service-name"`
	NEGServiceName           string `json:"service-name"`
	Namespace                string `json:"namespace"`
	ClusterUID               string `json:"cluster-uid"`
	ClusterID                string `json:"kubernetes.io/cluster-id"`
}

type caiURLMapRecord struct {
	key                string
	desc               caiLBDescription
	backendServiceKeys []string
}

type caiNEGRecord struct {
	name string
	desc caiLBDescription
}

type caiBackendServiceRecord struct {
	key        string
	shortName  string
	desc       caiLBDescription
	negNames   []string
	usedByRefs []computeResourceRef
}

type caiTargetPoolRecord struct {
	key  string
	desc caiLBDescription
}

type caiTargetProxyRecord struct {
	key               string
	desc              caiLBDescription
	urlMapKey         string
	backendServiceKey string
}

type caiForwardingRuleRecord struct {
	key               string
	desc              caiLBDescription
	ipAddress         string
	observedAt        time.Time
	backendServiceKey string
	targetRef         computeResourceRef
}

type caiTopologyGraph struct {
	cluster               k8scommon.GoogleCloudClusterIdentity
	clusterRegion         string
	clusterK8sPrefixes    []string
	kubeSystemUID         string
	resolved              *caiResolvedLBGraph
	urlMaps               []caiURLMapRecord
	negs                  []caiNEGRecord
	backendServices       []caiBackendServiceRecord
	targetPools           []caiTargetPoolRecord
	targetProxies         []caiTargetProxyRecord
	forwardingRules       []caiForwardingRuleRecord
	backendServiceToEntry cloudlb.ResourceIdentityMap
	allowedFRs            map[string]bool
	allowedUMs            map[string]bool
	allowedTProxies       map[string]bool
	allowedBSs            map[string]bool
	allowedTPools         map[string]bool
	allowedNEGs           map[string]bool
	rawSnapshots          map[string]*gcpcommon.CAIAssetSnapshot
	rawRefs               map[string]computeResourceRef
}

func newCAIResolvedLBGraph() *caiResolvedLBGraph {
	return &caiResolvedLBGraph{
		forwardingRuleToEntry:   make(cloudlb.ResourceIdentityMap),
		urlMapToEntry:           make(cloudlb.ResourceIdentityMap),
		targetProxyToEntry:      make(cloudlb.ResourceIdentityMap),
		negToService:            make(cloudlb.ResourceIdentityMap),
		negToBackendService:     make(k8scommon.NEGToBackendServiceMap),
		backendServiceToService: make(cloudlb.ResourceIdentityMap),
		targetPoolToService:     make(cloudlb.ResourceIdentityMap),
		vipLeases:               resourcelease.NewResourceLeaseHistory[*k8saudit.ResourceIdentity](),
		snapshots:               make(map[string]*gcpcommon.CAIAssetSnapshot),
	}
}

func newCAITopologyGraph(cluster k8scommon.GoogleCloudClusterIdentity) *caiTopologyGraph {
	return &caiTopologyGraph{
		cluster:               cluster,
		clusterRegion:         clusterRegionFromLocation(cluster.Location),
		clusterK8sPrefixes:    clusterK8sAssetPrefixes(cluster),
		resolved:              newCAIResolvedLBGraph(),
		backendServiceToEntry: make(cloudlb.ResourceIdentityMap),
		allowedFRs:            make(map[string]bool),
		allowedUMs:            make(map[string]bool),
		allowedTProxies:       make(map[string]bool),
		allowedBSs:            make(map[string]bool),
		allowedTPools:         make(map[string]bool),
		allowedNEGs:           make(map[string]bool),
		rawSnapshots:          make(map[string]*gcpcommon.CAIAssetSnapshot),
		rawRefs:               make(map[string]computeResourceRef),
	}
}

func defineCAIProjectionTask[T any](
	id taskid.TaskImplementationID[T],
	tag coretask.Tag[T],
	project func(*caiResolvedLBGraph) T,
	extraOpts ...coretask.LabelOpt,
) coretask.Task[T] {
	opts := append([]coretask.LabelOpt{coretask.ProvidesTag(tag)}, extraOpts...)
	return inspectiontaskbase.DefineInspectionTask(
		id,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[T] {
			graphInput := coretask.Use(b, caiLBGraphTaskID.Ref())
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (T, error) {
				if taskMode == inspectioncore.TaskModeDryRun {
					var zero T
					return zero, nil
				}
				return project(graphInput.Get(ctx)), nil
			}
		},
		opts...,
	)
}

func discoverCAILBGraph(
	ctx context.Context,
	fetcher gcpcommon.CAIFetcher,
	cluster k8scommon.GoogleCloudClusterIdentity,
	startTime time.Time,
) *caiResolvedLBGraph {
	parent := fmt.Sprintf("projects/%s", cluster.ProjectID)
	g := newCAITopologyGraph(cluster)
	req := gcpcommon.CAIListAssetsRequest{
		Parent:      parent,
		ReadTime:    startTime,
		AssetTypes:  caiLBAssetTypes,
		ContentType: assetpb.ContentType_RESOURCE,
	}
	err := fetcher.ListAssets(ctx, req, func(asset *assetpb.Asset) {
		if asset.GetResource().GetData() == nil {
			return
		}
		snapshot := gcpcommon.AssetToCAISnapshot(asset, startTime)
		g.collectAsset(asset, snapshot)
	})
	if err != nil {
		slog.WarnContext(ctx, "failed to list Cloud Load Balancing assets from CAI; skipping CAI LB topology discovery", "parent", parent, "error", err)
		return newCAIResolvedLBGraph()
	}

	g.resolve()
	return g.resolved
}

func (g *caiTopologyGraph) resolve() {
	g.resolved.kubeSystemUID = g.kubeSystemUID
	g.resolveNEGs()
	g.seedFromTargetProxies()
	g.resolveURLMaps()
	g.resolveBackendServices()
	g.resolveTargetPools()
	g.resolveTargetProxies()
	g.resolveForwardingRules()
	g.retainAllowedSnapshots()
}

func (g *caiTopologyGraph) collectAsset(asset *assetpb.Asset, snapshot *gcpcommon.CAIAssetSnapshot) {
	observedAt := snapshot.StartTime()
	assetType := asset.GetAssetType()
	switch assetType {
	case caiAssetTypeK8sNamespace, caiAssetTypeK8sService, caiAssetTypeK8sIngress, caiAssetTypeK8sGateway:
		assetName := asset.GetName()
		if !g.matchesClusterK8sAsset(assetName) {
			return
		}
		data := asset.GetResource().GetData()
		switch assetType {
		case caiAssetTypeK8sNamespace:
			g.collectK8sNamespace(assetName, data)
		case caiAssetTypeK8sService:
			g.collectK8sService(assetName, data, observedAt)
		case caiAssetTypeK8sIngress:
			g.collectK8sIngress(assetName, data, observedAt)
		case caiAssetTypeK8sGateway:
			g.collectK8sGateway(assetName, data, observedAt)
		}
	default:
		g.collectComputeAsset(asset, snapshot)
	}
}

func (g *caiTopologyGraph) collectComputeAsset(asset *assetpb.Asset, snapshot *gcpcommon.CAIAssetSnapshot) {
	observedAt := snapshot.StartTime()
	data := asset.GetResource().GetData()
	ref := parseComputeResourceRef(asset.GetName())
	if ref.name == "" {
		ref = parseComputeResourceRef(structStringField(data, "selfLink"))
	}
	if ref.name == "" {
		return
	}
	assetType := asset.GetAssetType()
	if assetType == caiAssetTypeNetworkEndpointGroup {
		desc := parseCAIDescription(structStringField(data, "description"))
		g.negs = append(g.negs, caiNEGRecord{name: ref.name, desc: desc})
		return
	}
	if ref.key == "" {
		return
	}
	if canonical := ref.canonicalKey(); canonical != "" {
		g.rawSnapshots[canonical] = snapshot
		g.rawRefs[canonical] = ref
	}
	g.collectScopedComputeAsset(asset, ref, observedAt)
}

func (g *caiTopologyGraph) collectScopedComputeAsset(asset *assetpb.Asset, ref computeResourceRef, observedAt time.Time) {
	data := asset.GetResource().GetData()
	desc := parseCAIDescription(structStringField(data, "description"))
	switch asset.GetAssetType() {
	case caiAssetTypeURLMap:
		g.urlMaps = append(g.urlMaps, caiURLMapRecord{
			key:                ref.key,
			desc:               desc,
			backendServiceKeys: extractURLMapBackendServices(data),
		})
	case caiAssetTypeBackendService, caiAssetTypeRegionBackendService:
		g.backendServices = append(g.backendServices, caiBackendServiceRecord{
			key:        ref.key,
			shortName:  ref.name,
			desc:       desc,
			negNames:   extractBackendServiceNEGs(data),
			usedByRefs: extractBackendServiceUsedBy(data),
		})
	case caiAssetTypeTargetPool:
		g.targetPools = append(g.targetPools, caiTargetPoolRecord{
			key:  ref.key,
			desc: desc,
		})
	case caiAssetTypeTargetHTTPProxy, caiAssetTypeTargetHTTPSProxy, caiAssetTypeTargetTCPProxy, caiAssetTypeTargetSSLProxy:
		g.targetProxies = append(g.targetProxies, caiTargetProxyRecord{
			key:               ref.key,
			desc:              desc,
			urlMapKey:         parseComputeResourceRef(structStringField(data, "urlMap")).key,
			backendServiceKey: parseComputeResourceRef(structStringField(data, "service")).key,
		})
	case caiAssetTypeForwardingRule, caiAssetTypeGlobalForwardingRule:
		g.forwardingRules = append(g.forwardingRules, caiForwardingRuleRecord{
			key:               ref.key,
			desc:              desc,
			ipAddress:         strings.TrimSpace(structStringField(data, "IPAddress")),
			observedAt:        observedAt,
			backendServiceKey: parseComputeResourceRef(structStringField(data, "backendService")).key,
			targetRef:         parseComputeResourceRef(structStringField(data, "target")),
		})
	}
}

func (g *caiTopologyGraph) resolveNEGs() {
	for _, neg := range g.negs {
		if !g.allowedNEGs[neg.name] && (g.kubeSystemUID == "" || neg.desc.ClusterUID != g.kubeSystemUID) {
			continue
		}
		g.allowedNEGs[neg.name] = true
		if g.resolved.negToService[neg.name] == nil && neg.desc.Namespace != "" && neg.desc.NEGServiceName != "" {
			g.resolved.negToService[neg.name] = newServiceIdentity(neg.desc.Namespace, neg.desc.NEGServiceName)
		}
	}
}

func (g *caiTopologyGraph) seedFromTargetProxies() {
	for _, tp := range g.targetProxies {
		if !g.allowedTProxies[tp.key] && !matchesCAICluster(tp.desc, g.cluster) {
			continue
		}
		allowNonEmpty(g.allowedUMs, tp.urlMapKey)
		allowNonEmpty(g.allowedBSs, tp.backendServiceKey)
		entryID := g.resolved.targetProxyToEntry[tp.key]
		if entryID == nil {
			entryID = parseEntryFromDescription(tp.desc)
			setIfAbsent(g.resolved.targetProxyToEntry, tp.key, entryID)
		}
		setIfAbsent(g.resolved.urlMapToEntry, tp.urlMapKey, entryID)
	}
}

func (g *caiTopologyGraph) resolveURLMaps() {
	for _, um := range g.urlMaps {
		if !g.allowedUMs[um.key] && !matchesCAICluster(um.desc, g.cluster) {
			continue
		}
		g.allowedUMs[um.key] = true
		entryID := g.resolved.urlMapToEntry[um.key]
		if entryID == nil {
			entryID = parseEntryFromDescription(um.desc)
			setIfAbsent(g.resolved.urlMapToEntry, um.key, entryID)
		}
		for _, bsKey := range um.backendServiceKeys {
			g.allowedBSs[bsKey] = true
			setIfAbsent(g.backendServiceToEntry, bsKey, entryID)
		}
	}
}

func (g *caiTopologyGraph) resolveBackendServices() {
	for _, bs := range g.backendServices {
		if !g.allowedBSs[bs.key] && !matchesCAICluster(bs.desc, g.cluster) && !g.hasAllowedNEG(bs.negNames) {
			continue
		}
		g.allowedBSs[bs.key] = true
		for _, negName := range bs.negNames {
			if g.allowedNEGs[negName] {
				k8scommon.AddNEGToBackendService(g.resolved.negToBackendService, negName, bs.shortName)
			}
		}
		svcID := g.resolved.backendServiceToService[bs.key]
		if svcID == nil {
			svcID = g.resolveBackendServiceTarget(bs)
			setIfAbsent(g.resolved.backendServiceToService, bs.key, svcID)
		}
		g.linkBackendServiceUsedBy(bs, svcID)
	}
}

func (g *caiTopologyGraph) hasAllowedNEG(negNames []string) bool {
	for _, negName := range negNames {
		if g.allowedNEGs[negName] {
			return true
		}
	}
	return false
}

func (g *caiTopologyGraph) resolveBackendServiceTarget(bs caiBackendServiceRecord) *k8saudit.ResourceIdentity {
	for _, negName := range bs.negNames {
		if svcID := g.resolved.negToService[negName]; svcID != nil {
			return svcID
		}
	}
	return parseServiceFromDescription(bs.desc)
}

func (g *caiTopologyGraph) linkBackendServiceUsedBy(bs caiBackendServiceRecord, svcID *k8saudit.ResourceIdentity) {
	proxyOwner := g.backendServiceToEntry[bs.key]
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
		if isTargetProxyType(ref.resourceType) && ref.key != "" {
			g.allowedTProxies[ref.key] = true
			setIfAbsent(g.resolved.targetProxyToEntry, ref.key, proxyOwner)
		}
	}
}

func (g *caiTopologyGraph) findURLMapEntryInUsedBy(refs []computeResourceRef) *k8saudit.ResourceIdentity {
	for _, ref := range refs {
		if ref.resourceType != "urlMaps" {
			continue
		}
		if umEntry := g.resolved.urlMapToEntry[ref.key]; umEntry != nil {
			return umEntry
		}
	}
	return nil
}

func (g *caiTopologyGraph) resolveTargetPools() {
	for _, tp := range g.targetPools {
		if !g.allowedTPools[tp.key] && !matchesCAICluster(tp.desc, g.cluster) {
			continue
		}
		g.allowedTPools[tp.key] = true
		if g.resolved.targetPoolToService[tp.key] == nil {
			setIfAbsent(g.resolved.targetPoolToService, tp.key, parseServiceFromDescription(tp.desc))
		}
	}
}

func (g *caiTopologyGraph) resolveTargetProxies() {
	for _, tp := range g.targetProxies {
		if !g.isTargetProxyAllowed(tp) {
			continue
		}
		g.allowedTProxies[tp.key] = true
		if g.resolved.targetProxyToEntry[tp.key] != nil {
			continue
		}
		setIfAbsent(g.resolved.targetProxyToEntry, tp.key, g.resolveTargetProxyTarget(tp))
	}
}

func (g *caiTopologyGraph) isTargetProxyAllowed(tp caiTargetProxyRecord) bool {
	return g.allowedTProxies[tp.key] ||
		matchesCAICluster(tp.desc, g.cluster) ||
		g.allowedUMs[tp.urlMapKey] ||
		g.allowedBSs[tp.backendServiceKey]
}

func (g *caiTopologyGraph) resolveTargetProxyTarget(tp caiTargetProxyRecord) *k8saudit.ResourceIdentity {
	if entryID := parseEntryFromDescription(tp.desc); entryID != nil {
		return entryID
	}
	if entryID := g.resolved.urlMapToEntry[tp.urlMapKey]; entryID != nil {
		return entryID
	}
	if svcID := g.resolved.backendServiceToService[tp.backendServiceKey]; svcID != nil {
		return svcID
	}
	return g.backendServiceToEntry[tp.backendServiceKey]
}

func (g *caiTopologyGraph) resolveForwardingRules() {
	for _, fr := range g.forwardingRules {
		if !g.isForwardingRuleAllowed(fr) {
			continue
		}
		g.allowedFRs[fr.key] = true
		entryID := g.resolved.forwardingRuleToEntry[fr.key]
		if entryID == nil {
			entryID = g.resolveForwardingRuleTarget(fr)
			setIfAbsent(g.resolved.forwardingRuleToEntry, fr.key, entryID)
		}
		if entryID != nil {
			g.recordVIPLease(fr.ipAddress, fr.observedAt, entryID)
		}
	}
}

func (g *caiTopologyGraph) isForwardingRuleAllowed(fr caiForwardingRuleRecord) bool {
	if g.allowedFRs[fr.key] || matchesCAICluster(fr.desc, g.cluster) || g.allowedBSs[fr.backendServiceKey] {
		return true
	}
	if fr.targetRef.resourceType == "targetPools" && g.allowedTPools[fr.targetRef.key] {
		return true
	}
	return isTargetProxyType(fr.targetRef.resourceType) && g.allowedTProxies[fr.targetRef.key]
}

func (g *caiTopologyGraph) resolveForwardingRuleTarget(fr caiForwardingRuleRecord) *k8saudit.ResourceIdentity {
	if entryID := parseEntryFromDescription(fr.desc); entryID != nil {
		return entryID
	}
	if fr.backendServiceKey != "" {
		if svcID := g.resolved.backendServiceToService[fr.backendServiceKey]; svcID != nil {
			return svcID
		}
		return g.backendServiceToEntry[fr.backendServiceKey]
	}
	if fr.targetRef.resourceType == "targetPools" {
		return g.resolved.targetPoolToService[fr.targetRef.key]
	}
	if isTargetProxyType(fr.targetRef.resourceType) {
		return g.resolved.targetProxyToEntry[fr.targetRef.key]
	}
	return nil
}

func (g *caiTopologyGraph) recordVIPLease(ip string, observedAt time.Time, holder *k8saudit.ResourceIdentity) {
	trimmed := strings.TrimSpace(ip)
	if trimmed == "" {
		return
	}
	g.resolved.vipLeases.TouchResourceLease(trimmed, observedAt, holder)
}

func (g *caiTopologyGraph) retainAllowedSnapshots() {
	for canonical, ref := range g.rawRefs {
		if g.isResolvedCoreRef(ref) {
			g.resolved.snapshots[canonical] = g.rawSnapshots[canonical]
		}
	}
}

func (g *caiTopologyGraph) isResolvedCoreRef(ref computeResourceRef) bool {
	switch ref.resourceType {
	case "urlMaps":
		return g.allowedUMs[ref.key]
	case "backendServices":
		return g.allowedBSs[ref.key]
	case "targetPools":
		return g.allowedTPools[ref.key]
	case "forwardingRules":
		return g.allowedFRs[ref.key]
	default:
		return isTargetProxyType(ref.resourceType) && g.allowedTProxies[ref.key]
	}
}

func allowNonEmpty(set map[string]bool, key string) {
	if key != "" {
		set[key] = true
	}
}

func setIfAbsent(dst cloudlb.ResourceIdentityMap, key string, val *k8saudit.ResourceIdentity) {
	if key != "" && val != nil && dst[key] == nil {
		dst[key] = val
	}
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

func matchesCAICluster(desc caiLBDescription, cluster k8scommon.GoogleCloudClusterIdentity) bool {
	if desc.K8sCluster == "" {
		return false
	}
	locSuffix := "/locations/" + cluster.Location + "/clusters/" + cluster.ClusterName
	zoneSuffix := "/zones/" + cluster.Location + "/clusters/" + cluster.ClusterName
	return strings.HasSuffix(desc.K8sCluster, locSuffix) || strings.HasSuffix(desc.K8sCluster, zoneSuffix)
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
	if id := parseNamespacedName(desc.GKENetworkingServiceName, "core/v1", "service"); id != nil {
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
		return newGatewayIdentity(ns, name)
	case "ingresses":
		return newIngressIdentity(ns, name)
	case "services":
		return newServiceIdentity(ns, name)
	default:
		return nil
	}
}

func parseNamespacedName(raw, apiVersion, kind string) *k8saudit.ResourceIdentity {
	ns, name, _ := strings.Cut(raw, "/")
	if ns == "" || name == "" || strings.Contains(name, "/") {
		return nil
	}
	return &k8saudit.ResourceIdentity{
		APIVersion: apiVersion,
		Kind:       kind,
		Namespace:  ns,
		Name:       name,
	}
}

func extractURLMapBackendServices(data *structpb.Struct) []string {
	var result []string
	addURL := func(rawURL string) {
		ref := parseComputeResourceRef(rawURL)
		if ref.resourceType == "backendServices" && ref.key != "" {
			result = append(result, ref.key)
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

func collectRuleBackendServices(pathMatcher *structpb.Struct, field string, addURL func(string)) {
	for _, rule := range structListStructs(pathMatcher, field) {
		addURL(structStringField(rule, "service"))
		routeAction := structStructField(rule, "routeAction")
		for _, weightedBackend := range structListStructs(routeAction, "weightedBackendServices") {
			addURL(structStringField(weightedBackend, "backendService"))
		}
	}
}

func extractBackendServiceNEGs(data *structpb.Struct) []string {
	var negs []string
	for _, backend := range structListStructs(data, "backends") {
		ref := parseComputeResourceRef(structStringField(backend, "group"))
		if ref.resourceType == "networkEndpointGroups" {
			negs = append(negs, ref.name)
		}
	}
	return negs
}

func extractBackendServiceUsedBy(data *structpb.Struct) []computeResourceRef {
	var refs []computeResourceRef
	for _, entry := range structListStructs(data, "usedBy") {
		ref := parseComputeResourceRef(structStringField(entry, "reference"))
		if ref.key != "" {
			refs = append(refs, ref)
		}
	}
	return refs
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
