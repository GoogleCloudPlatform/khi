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
	"net"
	"strconv"
	"strings"
	"time"

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// l4LogIngesterTask ingests metadata (timestamp, log type, severity, and summary) for Cloud LB L4 Passthrough flow and Proxy connection logs.
var l4LogIngesterTask = inspectiontaskbase.DefineLogIngesterTask(
	cloudlb.L4LogIngesterTaskID,
	cloudlb.L4ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogIngesterFunc {
		return processL4FlowLog
	},
)

// l4LogGrouperTask groups Cloud LB L4 Passthrough flow and Proxy connection logs by backend service, target pool, or forwarding rule for parallel mapping.
var l4LogGrouperTask = inspectiontaskbase.DefineLogGrouperTask(
	cloudlb.L4LogGrouperTaskID,
	cloudlb.L4ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogGrouperFunc {
		return groupL4FlowLog
	},
)

// l4LogToTimelineMapperTask maps Cloud LB L4 Passthrough flow and Proxy connection logs onto Gateway, Service, and (for Passthrough) Ingress Node and Pod timelines.
var l4LogToTimelineMapperTask = inspectiontaskbase.DefineLogToTimelineMapperTask(
	cloudlb.L4LogToTimelineMapperTaskID,
	inspectiontaskbase.TimelineMapperInputs{
		LogIngester: cloudlb.L4LogIngesterTaskID.Ref(),
		GroupedLogs: cloudlb.L4LogGrouperTaskID.Ref(),
	},
	func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[struct{}] {
		return &l4FlowLogTimelineMapper{
			clusterIdentity:         coretask.Use(b, cloudlb.ClusterIdentityTaskID.Ref()),
			forwardingRuleToEntry:   coretask.Use(b, cloudlb.ForwardingRuleToEntryInventoryTaskID.Ref()),
			targetProxyToEntry:      coretask.Use(b, cloudlb.TargetProxyToEntryInventoryTaskID.Ref()),
			backendServiceToService: coretask.Use(b, cloudlb.BackendServiceToServiceInventoryTaskID.Ref()),
			targetPoolToService:     coretask.Use(b, cloudlb.TargetPoolToServiceInventoryTaskID.Ref()),
			negToService:            coretask.Use(b, cloudlb.NEGToServiceInventoryTaskID.Ref()),
			dpv2Index:               coretask.Use(b, dpv2IngressPodIndexTaskID.Ref()),
		}
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "Cloud LB L4 Logs",
		Description:    "Passthrough and Proxy L4 load balancer traffic for Gateways and Services. Passthrough load balancers also cover Ingress Nodes (all optional fields) and backend Pods (with Dataplane V2 logs).",
		Order:          3650,
		DefaultEnabled: false,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainNetworking,
			gcpcommon.SourceCloudLogging,
			inspectioncore.CostHeavy.WithTooltip("Can be very large depending on L4 traffic and sampling rate. Cannot be filtered in Step 3. Use a short time range."),
		},
		Notes: []inspectioncore.FeatureNote{
			noteAlsoUsesCAI,
			gcpcommon.NewOptInLogNote("Requires L4 load balancer logging to be enabled. Enable all optional fields for Ingress Node timelines."),
		},
	}),
)

var _ inspectiontaskbase.TimelineMapper[struct{}] = (*l4FlowLogTimelineMapper)(nil)

type l4TopologyLookup struct {
	forwardingRuleToEntry   cloudlb.ResourceIdentityMap
	targetProxyToEntry      cloudlb.ResourceIdentityMap
	backendServiceToService cloudlb.ResourceIdentityMap
	targetPoolToService     cloudlb.ResourceIdentityMap
	negToService            cloudlb.ResourceIdentityMap
	dpv2Index               *dpv2IngressPodIndex
}

type l4FlowLogTimelineMapper struct {
	inspectiontaskbase.StatelessMapperBase
	clusterIdentity         coretask.Input[k8scommon.GoogleCloudClusterIdentity]
	forwardingRuleToEntry   coretask.Input[cloudlb.ResourceIdentityMap]
	targetProxyToEntry      coretask.Input[cloudlb.ResourceIdentityMap]
	backendServiceToService coretask.Input[cloudlb.ResourceIdentityMap]
	targetPoolToService     coretask.Input[cloudlb.ResourceIdentityMap]
	negToService            coretask.Input[cloudlb.ResourceIdentityMap]
	dpv2Index               coretask.Input[*dpv2IngressPodIndex]
}

// ProcessLogByGroup implements inspectiontaskbase.TimelineMapper.
func (m *l4FlowLogTimelineMapper) ProcessLogByGroup(ctx context.Context, l *log.Log, _ struct{}) (*khifilev6.TimelineChangeSet, struct{}, error) {
	clusterIdentity := m.clusterIdentity.Get(ctx)
	lookup := l4TopologyLookup{
		forwardingRuleToEntry:   m.forwardingRuleToEntry.Get(ctx),
		targetProxyToEntry:      m.targetProxyToEntry.Get(ctx),
		backendServiceToService: m.backendServiceToService.Get(ctx),
		targetPoolToService:     m.targetPoolToService.Get(ctx),
		negToService:            m.negToService.Get(ctx),
		dpv2Index:               m.dpv2Index.Get(ctx),
	}
	cs, err := mapL4FlowLog(ctx, l, clusterIdentity, lookup)
	return cs, struct{}{}, err
}

func processL4FlowLog(ctx context.Context, l *log.Log) (*khifilev6.LogChangeSet, error) {
	cs, err := khifilev6.NewLogChangeSet(l)
	if err != nil {
		return nil, err
	}
	cs.SetTimestamp(l.Timestamp)
	cs.SetLogType(cloudlb.LogTypeCloudLBL4Access)

	entry, err := cloudlb.ExtractL4FlowLog(l.NodeReader)
	if err != nil {
		return nil, err
	}
	cs.SetSeverity(extractGCPSeverityOrInfo(l.NodeReader))
	cs.SetSummary(formatL4Summary(entry))
	return cs, nil
}

func formatL4Summary(entry cloudlb.L4FlowLogFieldSet) string {
	var parts []string
	if proto := entry.ProtocolName(); proto != "" {
		parts = append(parts, strings.ToUpper(proto))
	}
	parts = append(parts, formatL4Endpoint(entry.ClientIP, entry.ClientPort), "->", formatL4Endpoint(entry.ServerIP, entry.ServerPort))

	var metrics []string
	if tx := formatL4Transfer("tx", entry.PacketsSent, entry.BytesSent); tx != "" {
		metrics = append(metrics, tx)
	}
	if rx := formatL4Transfer("rx", entry.PacketsReceived, entry.BytesReceived); rx != "" {
		metrics = append(metrics, rx)
	}
	if rtt := formatDurationString(entry.RTT); rtt != "" {
		metrics = append(metrics, "rtt="+rtt)
	}
	if len(metrics) > 0 {
		parts = append(parts, fmt.Sprintf("(%s)", strings.Join(metrics, ", ")))
	}
	if entry.ServerVM != "" {
		parts = append(parts, "via", entry.ServerVM)
	} else if entry.IsProxy() && entry.BackendZone != "" {
		parts = append(parts, "in", entry.BackendZone)
	}
	return strings.Join(parts, " ")
}

func formatL4Endpoint(ip string, port int) string {
	if ip == "" {
		ip = "unknown"
	}
	if port <= 0 {
		return ip
	}
	return net.JoinHostPort(ip, strconv.Itoa(port))
}

func formatL4Transfer(label, packets, bytes string) string {
	switch {
	case packets != "" && bytes != "":
		return fmt.Sprintf("%s=%sp/%sB", label, packets, bytes)
	case packets != "":
		return fmt.Sprintf("%s=%sp", label, packets)
	case bytes != "":
		return fmt.Sprintf("%s=%sB", label, bytes)
	default:
		return ""
	}
}

func groupL4FlowLog(_ context.Context, l *log.Log) string {
	entry, err := cloudlb.ExtractL4FlowLog(l.NodeReader)
	if err != nil {
		return "unknown"
	}
	for _, candidate := range []string{entry.BackendServiceName, entry.TargetPool, entry.PrimaryTargetPool, entry.ForwardingRuleName} {
		if candidate != "" {
			return candidate
		}
	}
	return "unknown"
}

// mapL4FlowLog emits an L4 Passthrough or Proxy event named after the source load balancer on each unique resolved target timeline.
// Proxy NLB entries skip Node and DPv2 Pod correlation because TCP termination hides the backend-facing 5-tuple.
func mapL4FlowLog(ctx context.Context, l *log.Log, cluster k8scommon.GoogleCloudClusterIdentity, lookup l4TopologyLookup) (*khifilev6.TimelineChangeSet, error) {
	entry, err := cloudlb.ExtractL4FlowLog(l.NodeReader)
	if err != nil {
		return nil, err
	}

	entryResource := resolveL4EntryResource(entry, lookup)
	service := resolveL4ServiceResource(entry, cluster.ClusterName, lookup)
	primary := entryResource
	if primary == nil {
		primary = service
	}
	timelineName := formatL4TimelineName(entry, primary)
	clusterTimelineName := cluster.NameFor(k8scommon.ClusterNameUsageK8sCluster)

	cs := khifilev6.NewTimelineChangeSet(l)
	addTarget := func(target *k8saudit.ResourceIdentity) {
		if target == nil || target.APIVersion == "" || target.Kind == "" || target.Name == "" {
			return
		}
		cs.AddEvent(cloudlb.MustLBTimeline(ctx, k8saudit.MustResourceTimeline(ctx, clusterTimelineName, target), entry.TimelineType(), timelineName))
	}

	addTarget(entryResource)
	addTarget(service)
	if entry.IsProxy() {
		return cs, nil
	}
	if entry.ServerVM != "" {
		addTarget(newNodeIdentity(entry.ServerVM))
	}
	serviceNamespace := ""
	if primary != nil {
		serviceNamespace = primary.Namespace
	}
	addTarget(resolveL4PodResource(entry, l.Timestamp, serviceNamespace, lookup.dpv2Index))
	return cs, nil
}

// formatL4TimelineName formats the L4 sub-timeline label with its source load balancer type and identifier.
// Returns "<kind>:<namespace>/<name>" when primary is resolved, falling back to Cloud Logging labels or "" (which MustLBTimeline defaults to "unknown").
func formatL4TimelineName(entry cloudlb.L4FlowLogFieldSet, primary *k8saudit.ResourceIdentity) string {
	if name := formatResourceTimelineName(primary); name != "" {
		return name
	}
	switch {
	case entry.ForwardingRuleName != "":
		return "forwarding-rule:" + entry.ForwardingRuleName
	case entry.TargetProxyName != "":
		return "target-proxy:" + entry.TargetProxyName
	case entry.BackendServiceName != "":
		return "backend-service:" + entry.BackendServiceName
	case entry.TargetPool != "":
		return "target-pool:" + entry.TargetPool
	case entry.PrimaryTargetPool != "":
		return "target-pool:" + entry.PrimaryTargetPool
	default:
		return ""
	}
}

func resolveL4EntryResource(entry cloudlb.L4FlowLogFieldSet, lookup l4TopologyLookup) *k8saudit.ResourceIdentity {
	if target := lookupScopedResource(lookup.forwardingRuleToEntry, entry.Region, entry.ForwardingRuleName); target != nil {
		return target
	}
	return lookupScopedResource(lookup.targetProxyToEntry, entry.Region, entry.TargetProxyName)
}

func resolveL4ServiceResource(entry cloudlb.L4FlowLogFieldSet, gkeClusterName string, lookup l4TopologyLookup) *k8saudit.ResourceIdentity {
	if target := lookupBackendService(lookup.backendServiceToService, entry.Region, entry.BackendServiceName); target != nil {
		return target
	}
	if target := lookupScopedResource(lookup.targetPoolToService, entry.Region, entry.TargetPool); target != nil {
		return target
	}
	if target := lookupScopedResource(lookup.targetPoolToService, entry.Region, entry.PrimaryTargetPool); target != nil {
		return target
	}
	if entry.BackendGroupType == backendTypeNEG && entry.BackendGroupName != "" {
		if target := lookup.negToService[entry.BackendGroupName]; target != nil {
			return target
		}
	}
	if entry.ServerGKEServiceNamespace != "" && entry.ServerGKEServiceName != "" &&
		(entry.ServerGKEClusterName == "" || entry.ServerGKEClusterName == gkeClusterName) {
		return newServiceIdentity(entry.ServerGKEServiceNamespace, entry.ServerGKEServiceName)
	}
	return nil
}

func resolveL4PodResource(entry cloudlb.L4FlowLogFieldSet, logTimestamp time.Time, serviceNamespace string, dpv2Index *dpv2IngressPodIndex) *k8saudit.ResourceIdentity {
	start := entry.StartTime
	if start.IsZero() {
		start = logTimestamp
	}
	end := entry.EndTime
	if end.IsZero() || end.Before(start) {
		end = start
	}
	return dpv2Index.lookupPod(dpv2PodLookupQuery{
		clientIP:         entry.ClientIP,
		serverVMIP:       entry.ServerVMIP,
		clientPort:       entry.ClientPort,
		protocol:         entry.ProtocolName(),
		windowStart:      start,
		windowEnd:        end,
		serviceNamespace: serviceNamespace,
	})
}
