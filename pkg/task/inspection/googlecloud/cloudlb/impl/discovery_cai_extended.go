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
	"fmt"
	"log/slog"
	"strings"
	"time"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"
	"google.golang.org/protobuf/types/known/structpb"

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	// HealthCheck covers both global and regional Compute Engine health checks in CAI ListAssets; there is no separate RegionHealthCheck asset type.
	caiAssetTypeHealthCheck     = "compute.googleapis.com/HealthCheck"
	caiAssetTypeHTTPHealthCheck = "compute.googleapis.com/HttpHealthCheck"
	caiAssetTypeAddress         = "compute.googleapis.com/Address"
	caiAssetTypeGlobalAddress   = "compute.googleapis.com/GlobalAddress"
	caiAssetTypeFirewall        = "compute.googleapis.com/Firewall"
	caiAssetTypeInstanceGroup   = "compute.googleapis.com/InstanceGroup"
	caiAssetTypeSSLCertificate  = "compute.googleapis.com/SslCertificate"
	caiAssetTypeSecurityPolicy  = "compute.googleapis.com/SecurityPolicy"
)

var (
	caiExtendedLBAssetTypes = []string{
		caiAssetTypeHealthCheck,
		caiAssetTypeHTTPHealthCheck,
		caiAssetTypeAddress,
		caiAssetTypeGlobalAddress,
		caiAssetTypeFirewall,
		caiAssetTypeInstanceGroup,
		caiAssetTypeSSLCertificate,
		caiAssetTypeSecurityPolicy,
	}

	caiExtendedLBGraphTaskID = taskid.NewDefaultImplementationID[*caiExtendedLBGraph](cloudlb.TaskIDPrefix + "discovery/cai-lb-extended-graph")

	// caiExtendedLBGraphTask fetches auxiliary Compute Engine load balancing assets (health checks, addresses, firewalls, instance groups,
	// SSL certificates, and security policies) at inspection start time and restricts them to resources linked to the resolved core LB graph.
	// It is only depended on by the audit log and CAI snapshot pipelines so L7/L4 traffic-only inspections incur no extra CAI queries.
	caiExtendedLBGraphTask = inspectiontaskbase.DefineInspectionTask(
		caiExtendedLBGraphTaskID,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[*caiExtendedLBGraph] {
			clusterInput := coretask.Use(b, cloudlb.ClusterIdentityTaskID.Ref())
			clientFactoryInput := coretask.Use(b, gcpcommon.APIClientFactoryTaskID.Ref())
			callOptionInjectorInput := coretask.Use(b, gcpcommon.APIClientCallOptionsInjectorTaskID.Ref())
			startTimeInput := coretask.Use(b, gcpcommon.InputStartTimeTaskID.Ref())
			coreGraphInput := coretask.Use(b, caiLBCoreGraphInventoryID.Ref())
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (*caiExtendedLBGraph, error) {
				if taskMode != inspectioncore.TaskModeRun {
					return newCAIExtendedLBGraph(), nil
				}
				cluster := clusterInput.Get(ctx)
				if !cluster.IsComplete() {
					return newCAIExtendedLBGraph(), nil
				}
				fetcher := gcpcommon.NewCAIFetcher(clientFactoryInput.Get(ctx), callOptionInjectorInput.Get(ctx), cluster.ProjectID)
				return discoverCAIExtendedLBGraph(ctx, fetcher, cluster, startTimeInput.Get(ctx), coreGraphInput.Get(ctx)), nil
			}
		},
	)
)

type caiExtendedLBGraph struct {
	refs      map[string]computeResourceRef
	snapshots map[string]*gcpcommon.CAIAssetSnapshot
}

type extendedLBSeed struct {
	cluster        k8scommon.GoogleCloudClusterIdentity
	kubeSystemUID  string
	allowedFRs     map[string]bool
	allowedFRIPs   map[string]bool
	referencedRefs map[string]computeResourceRef
}

func newCAIExtendedLBGraph() *caiExtendedLBGraph {
	return &caiExtendedLBGraph{
		refs:      make(map[string]computeResourceRef),
		snapshots: make(map[string]*gcpcommon.CAIAssetSnapshot),
	}
}

func newExtendedLBSeed(cluster k8scommon.GoogleCloudClusterIdentity, core *caiResolvedLBGraph) *extendedLBSeed {
	seed := &extendedLBSeed{
		cluster:        cluster,
		kubeSystemUID:  core.kubeSystemUID,
		allowedFRs:     make(map[string]bool),
		allowedFRIPs:   make(map[string]bool),
		referencedRefs: make(map[string]computeResourceRef),
	}
	for frKey := range core.forwardingRuleToEntry {
		seed.allowedFRs[frKey] = true
	}
	for _, snap := range core.snapshots {
		asset := snap.TemporalAsset.GetAsset()
		data := asset.GetResource().GetData()
		if data == nil {
			continue
		}
		ref := parseComputeResourceRef(asset.GetName())
		if ref.canonicalKey() == "" {
			ref = parseComputeResourceRef(structStringField(data, "selfLink"))
		}
		seed.absorbCoreAsset(ref, data)
	}
	return seed
}

func (s *extendedLBSeed) absorbCoreAsset(ref computeResourceRef, data *structpb.Struct) {
	switch ref.resourceType {
	case "forwardingRules":
		allowNonEmpty(s.allowedFRs, ref.key)
		allowNonEmpty(s.allowedFRIPs, formatScopedAddressKey(ref.scope, data, "IPAddress"))
	case "backendServices":
		s.addReferencedURLs(structStringList(data, "healthChecks"))
		s.addReferencedURL(structStringField(data, "securityPolicy"))
		for _, backend := range structListStructs(data, "backends") {
			groupRef := parseComputeResourceRef(structStringField(backend, "group"))
			if groupRef.resourceType == "instanceGroups" {
				s.addReferencedRef(groupRef)
			}
		}
	case "targetPools":
		s.addReferencedURLs(structStringList(data, "healthChecks"))
	default:
		if isTargetProxyType(ref.resourceType) {
			s.addReferencedURLs(structStringList(data, "sslCertificates"))
		}
	}
}

func (s *extendedLBSeed) addReferencedURLs(urls []string) {
	for _, raw := range urls {
		s.addReferencedURL(raw)
	}
}

func (s *extendedLBSeed) addReferencedURL(raw string) {
	s.addReferencedRef(parseComputeResourceRef(raw))
}

func (s *extendedLBSeed) addReferencedRef(ref computeResourceRef) {
	if canonical := ref.canonicalKey(); canonical != "" {
		s.referencedRefs[canonical] = ref
	}
}

func discoverCAIExtendedLBGraph(
	ctx context.Context,
	fetcher gcpcommon.CAIFetcher,
	cluster k8scommon.GoogleCloudClusterIdentity,
	startTime time.Time,
	core *caiResolvedLBGraph,
) *caiExtendedLBGraph {
	seed := newExtendedLBSeed(cluster, core)
	result := newCAIExtendedLBGraph()
	for canonical, ref := range seed.referencedRefs {
		result.refs[canonical] = ref
	}

	parent := fmt.Sprintf("projects/%s", cluster.ProjectID)
	req := gcpcommon.CAIListAssetsRequest{
		Parent:      parent,
		ReadTime:    startTime,
		AssetTypes:  caiExtendedLBAssetTypes,
		ContentType: assetpb.ContentType_RESOURCE,
	}
	err := fetcher.ListAssets(ctx, req, func(asset *assetpb.Asset) {
		data := asset.GetResource().GetData()
		if data == nil {
			return
		}
		ref := parseComputeResourceRef(asset.GetName())
		if ref.canonicalKey() == "" {
			ref = parseComputeResourceRef(structStringField(data, "selfLink"))
		}
		canonical := ref.canonicalKey()
		if canonical == "" {
			return
		}
		if !seed.matchesAsset(asset.GetAssetType(), ref, data) {
			return
		}
		result.refs[canonical] = ref
		result.snapshots[canonical] = gcpcommon.AssetToCAISnapshot(asset, startTime)
	})
	if err != nil {
		slog.WarnContext(ctx, "failed to list extended Cloud Load Balancing assets from CAI; keeping directly referenced resources only", "parent", parent, "error", err)
	}
	return result
}

func (s *extendedLBSeed) matchesAsset(assetType string, ref computeResourceRef, data *structpb.Struct) bool {
	desc := parseCAIDescription(structStringField(data, "description"))
	switch assetType {
	case caiAssetTypeHealthCheck, caiAssetTypeHTTPHealthCheck, caiAssetTypeInstanceGroup, caiAssetTypeSSLCertificate, caiAssetTypeSecurityPolicy:
		if _, ok := s.referencedRefs[ref.canonicalKey()]; ok {
			return true
		}
		return matchesCAICluster(desc, s.cluster)
	case caiAssetTypeAddress, caiAssetTypeGlobalAddress:
		return s.matchesAddressAsset(desc, ref, data)
	case caiAssetTypeFirewall:
		if matchesCAICluster(desc, s.cluster) || matchesClusterID(desc.ClusterID, s.kubeSystemUID) {
			return true
		}
		return isLBFirewallName(ref.name) && matchesClusterNodeTag(structStringList(data, "targetTags"), s.cluster.ClusterName)
	default:
		return false
	}
}

func (s *extendedLBSeed) matchesAddressAsset(desc caiLBDescription, ref computeResourceRef, data *structpb.Struct) bool {
	if matchesCAICluster(desc, s.cluster) {
		return true
	}
	// When users is populated, trust the explicit ownership list instead of falling back to raw IP matching,
	// because sibling clusters in separate VPCs can share the same RFC1918 IP in the same region.
	if users := structStringList(data, "users"); len(users) > 0 {
		for _, user := range users {
			userRef := parseComputeResourceRef(user)
			if userRef.resourceType == "forwardingRules" && s.allowedFRs[userRef.key] {
				return true
			}
		}
		return false
	}
	return s.allowedFRIPs[formatScopedAddressKey(ref.scope, data, "address")]
}

func formatScopedAddressKey(scope string, data *structpb.Struct, ipField string) string {
	ip := strings.TrimSpace(structStringField(data, ipField))
	if ip == "" || scope == "" {
		return ""
	}
	subnetworkKey := parseComputeResourceRef(structStringField(data, "subnetwork")).canonicalKey()
	return scope + "/" + subnetworkKey + "/" + ip
}

func isLBFirewallName(name string) bool {
	return strings.HasPrefix(name, "k8s-") || strings.HasPrefix(name, "k8s2-") || strings.HasPrefix(name, "gkegw1-")
}

// matchesClusterID matches a firewall description's untrusted kubernetes.io/cluster-id against the cluster's kube-system UID (empty when absent from CAI).
func matchesClusterID(clusterID, kubeSystemUID string) bool {
	compactCID := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(clusterID)), "-", "")
	compactUID := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(kubeSystemUID)), "-", "")
	if len(compactCID) < 8 || compactUID == "" {
		return false
	}
	return strings.HasPrefix(compactUID, compactCID)
}

func matchesClusterNodeTag(tags []string, clusterName string) bool {
	prefix := "gke-" + clusterName + "-"
	for _, tag := range tags {
		if !strings.HasPrefix(tag, prefix) || !strings.HasSuffix(tag, "-node") {
			continue
		}
		hash := strings.TrimSuffix(strings.TrimPrefix(tag, prefix), "-node")
		if isLowerHex(hash) {
			return true
		}
	}
	return false
}

func isLowerHex(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func structStringList(s *structpb.Struct, key string) []string {
	values := s.GetFields()[key].GetListValue().GetValues()
	if len(values) == 0 {
		return nil
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if str := strings.TrimSpace(v.GetStringValue()); str != "" {
			out = append(out, str)
		}
	}
	return out
}
