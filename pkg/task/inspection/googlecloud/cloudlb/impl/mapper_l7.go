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
	"strconv"
	"strings"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const backendTypeNEG = "NETWORK_ENDPOINT_GROUP"

// l7LogIngesterTask ingests metadata (timestamp, log type, severity, and summary) for Cloud LB L7 access logs.
var l7LogIngesterTask = inspectiontaskbase.DefineLogIngesterTask(
	cloudlb.L7LogIngesterTaskID,
	cloudlb.L7ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogIngesterFunc {
		return processL7AccessLog
	},
)

// l7LogGrouperTask groups Cloud LB L7 access logs by backend service or forwarding rule for parallel mapping.
var l7LogGrouperTask = inspectiontaskbase.DefineLogGrouperTask(
	cloudlb.L7LogGrouperTaskID,
	cloudlb.L7ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogGrouperFunc {
		return groupL7AccessLog
	},
)

// l7LogToTimelineMapperTask maps Cloud LB L7 access logs onto Gateway, Ingress, Service, Pod, and Node timelines.
var l7LogToTimelineMapperTask = inspectiontaskbase.DefineLogToTimelineMapperTask(
	cloudlb.L7LogToTimelineMapperTaskID,
	inspectiontaskbase.TimelineMapperInputs{
		LogIngester: cloudlb.L7LogIngesterTaskID.Ref(),
		GroupedLogs: cloudlb.L7LogGrouperTaskID.Ref(),
	},
	func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[struct{}] {
		return &l7AccessLogTimelineMapper{
			clusterIdentity:         coretask.Use(b, cloudlb.ClusterIdentityTaskID.Ref()),
			forwardingRuleToEntry:   coretask.Use(b, cloudlb.ForwardingRuleToEntryInventoryTaskID.Ref()),
			urlMapToEntry:           coretask.Use(b, cloudlb.URLMapToEntryInventoryTaskID.Ref()),
			targetProxyToEntry:      coretask.Use(b, cloudlb.TargetProxyToEntryInventoryTaskID.Ref()),
			negToService:            coretask.Use(b, cloudlb.NEGToServiceInventoryTaskID.Ref()),
			backendServiceToService: coretask.Use(b, cloudlb.BackendServiceToServiceInventoryTaskID.Ref()),
			ipLeaseHistory:          coretask.Use(b, k8saudit.IPLeaseHistoryInventoryTaskID.Ref()),
		}
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "Cloud LB L7 Access Logs",
		Description:    "HTTP and HTTPS request logs from Application Load Balancers (L7) across Gateways, Ingresses, Services, Pods, and Nodes.",
		Order:          3600,
		DefaultEnabled: false,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainNetworking,
			gcpcommon.SourceCloudLogging,
			inspectioncore.CostHeavy.WithTooltip(`Can be very large if 2xx traffic is included. Excludes 2xx by default. Filter by "Cloud LB L7 HTTP status" in Step 3.`),
		},
		Notes: []inspectioncore.FeatureNote{
			noteAlsoUsesCAI,
			gcpcommon.NewOptInLogNote("Requires logging to be enabled on the target BackendService."),
		},
	}),
)

var _ inspectiontaskbase.TimelineMapper[struct{}] = (*l7AccessLogTimelineMapper)(nil)

type l7TopologyLookup struct {
	forwardingRuleToEntry   cloudlb.ResourceIdentityMap
	urlMapToEntry           cloudlb.ResourceIdentityMap
	targetProxyToEntry      cloudlb.ResourceIdentityMap
	negToService            cloudlb.ResourceIdentityMap
	backendServiceToService cloudlb.ResourceIdentityMap
	ipLeaseHistory          k8saudit.IPLeaseHistory
}

type l7AccessLogTimelineMapper struct {
	inspectiontaskbase.StatelessMapperBase
	clusterIdentity         coretask.Input[k8scommon.GoogleCloudClusterIdentity]
	forwardingRuleToEntry   coretask.Input[cloudlb.ResourceIdentityMap]
	urlMapToEntry           coretask.Input[cloudlb.ResourceIdentityMap]
	targetProxyToEntry      coretask.Input[cloudlb.ResourceIdentityMap]
	negToService            coretask.Input[cloudlb.ResourceIdentityMap]
	backendServiceToService coretask.Input[cloudlb.ResourceIdentityMap]
	ipLeaseHistory          coretask.Input[k8saudit.IPLeaseHistory]
}

// ProcessLogByGroup implements inspectiontaskbase.TimelineMapper.
func (m *l7AccessLogTimelineMapper) ProcessLogByGroup(ctx context.Context, l *log.Log, _ struct{}) (*khifilev6.TimelineChangeSet, struct{}, error) {
	clusterIdentity := m.clusterIdentity.Get(ctx)
	lookup := l7TopologyLookup{
		forwardingRuleToEntry:   m.forwardingRuleToEntry.Get(ctx),
		urlMapToEntry:           m.urlMapToEntry.Get(ctx),
		targetProxyToEntry:      m.targetProxyToEntry.Get(ctx),
		negToService:            m.negToService.Get(ctx),
		backendServiceToService: m.backendServiceToService.Get(ctx),
		ipLeaseHistory:          m.ipLeaseHistory.Get(ctx),
	}
	cs, err := mapL7AccessLog(ctx, l, clusterIdentity.NameFor(k8scommon.ClusterNameUsageK8sCluster), lookup)
	return cs, struct{}{}, err
}

func processL7AccessLog(ctx context.Context, l *log.Log) (*khifilev6.LogChangeSet, error) {
	cs, err := khifilev6.NewLogChangeSet(l)
	if err != nil {
		return nil, err
	}
	cs.SetTimestamp(l.Timestamp)
	cs.SetLogType(cloudlb.LogTypeCloudLBL7Access)

	entry, err := cloudlb.ExtractL7AccessLog(l.NodeReader)
	if err != nil {
		return nil, err
	}
	cs.SetSeverity(resolveL7Severity(entry.Status, l.NodeReader))
	cs.SetSummary(formatL7Summary(entry))
	return cs, nil
}

// resolveL7Severity elevates 5xx responses to Error and 4xx to Warning because Cloud Logging emits HTTP 5xx L7 load balancer logs with WARNING severity.
func resolveL7Severity(status int, reader *structured.NodeReader) *pb.Severity {
	if status >= 500 {
		return inspectioncore.SeverityError
	}
	if status >= 400 {
		return inspectioncore.SeverityWarning
	}
	return extractGCPSeverityOrInfo(reader)
}

func extractGCPSeverityOrInfo(reader *structured.NodeReader) *pb.Severity {
	if severity, err := gcpcommon.ExtractGCPSeverity(reader); err == nil && severity != inspectioncore.SeverityUnknown {
		return severity
	}
	return inspectioncore.SeverityInfo
}

func formatL7Summary(entry cloudlb.L7AccessLogFieldSet) string {
	var parts []string
	if entry.Status > 0 {
		parts = append(parts, strconv.Itoa(entry.Status))
	}
	if entry.Method != "" {
		parts = append(parts, entry.Method)
	}
	if entry.RequestURL != "" {
		parts = append(parts, entry.RequestURL)
	}
	if latency := formatDurationString(entry.Latency); latency != "" {
		parts = append(parts, fmt.Sprintf("(%s)", latency))
	}
	switch {
	case entry.StatusDetails != "":
		parts = append(parts, fmt.Sprintf("[%s]", entry.StatusDetails))
	case entry.ProxyStatus != "":
		parts = append(parts, fmt.Sprintf("[%s]", entry.ProxyStatus))
	}
	return strings.Join(parts, " ")
}

func formatDurationString(raw string) string {
	if raw == "" {
		return ""
	}
	duration, err := time.ParseDuration(raw)
	if err != nil {
		return raw
	}
	if duration >= time.Second {
		return fmt.Sprintf("%.2fs", duration.Seconds())
	}
	return fmt.Sprintf("%.1fms", float64(duration)/float64(time.Millisecond))
}

func groupL7AccessLog(ctx context.Context, l *log.Log) string {
	entry, err := cloudlb.ExtractL7AccessLog(l.NodeReader)
	if err != nil {
		return "unknown"
	}
	for _, candidate := range []string{entry.BackendServiceName, entry.BackendTargetName, entry.ForwardingRuleName} {
		if candidate != "" {
			return candidate
		}
	}
	return "unknown"
}

// mapL7AccessLog emits an ext-l7 or int-l7 event named after the source load balancer on each unique resolved Gateway/Ingress, Service, and backend Pod or Node timeline.
func mapL7AccessLog(ctx context.Context, l *log.Log, clusterName string, lookup l7TopologyLookup) (*khifilev6.TimelineChangeSet, error) {
	entry, err := cloudlb.ExtractL7AccessLog(l.NodeReader)
	if err != nil {
		return nil, err
	}

	entryResource := resolveL7EntryResource(entry, lookup)
	timelineName := formatL7TimelineName(entry, entryResource)

	cs := khifilev6.NewTimelineChangeSet(l)
	addTarget := func(target *k8saudit.ResourceIdentity) {
		if target == nil || target.APIVersion == "" || target.Kind == "" || target.Name == "" {
			return
		}
		resourceTarget := &k8saudit.ResourceIdentity{
			APIVersion: target.APIVersion,
			Kind:       target.Kind,
			Namespace:  target.Namespace,
			Name:       target.Name,
		}
		// TimelineChangeSet.AddEvent deduplicates interned TimelinePath pointers, so repeated targets emit a single event.
		cs.AddEvent(cloudlb.MustLBTimeline(ctx, k8saudit.MustResourceTimeline(ctx, clusterName, resourceTarget), entry.TimelineType(), timelineName))
	}

	addTarget(entryResource)
	addTarget(resolveL7ServiceResource(entry, lookup))
	addTarget(resolveL7BackendResource(entry.ServerIP, l.Timestamp, lookup.ipLeaseHistory))

	return cs, nil
}

// formatL7TimelineName formats the L7 sub-timeline label with its source load balancer type and identifier.
// When entryResource is non-nil with kind and name populated, it returns "<kind>:<namespace>/<name>" (or "<kind>:<name>" when cluster-scoped).
// When entryResource is nil or incomplete, it falls back to the first populated Cloud Logging label as "<gcp-type>:<name>", or "" if none is set.
func formatL7TimelineName(entry cloudlb.L7AccessLogFieldSet, entryResource *k8saudit.ResourceIdentity) string {
	if name := formatResourceTimelineName(entryResource); name != "" {
		return name
	}
	switch {
	case entry.ForwardingRuleName != "":
		return "forwarding-rule:" + entry.ForwardingRuleName
	case entry.URLMapName != "":
		return "url-map:" + entry.URLMapName
	case entry.TargetProxyName != "":
		return "target-proxy:" + entry.TargetProxyName
	default:
		return ""
	}
}

// formatResourceTimelineName formats a Kubernetes resource identity as "<kind>:<namespace>/<name>" (or "<kind>:<name>" when cluster-scoped), or "" when nil or incomplete.
func formatResourceTimelineName(resource *k8saudit.ResourceIdentity) string {
	if resource == nil || resource.Kind == "" || resource.Name == "" {
		return ""
	}
	if resource.Namespace != "" && resource.Namespace != k8saudit.ClusterScopeNamespace {
		return fmt.Sprintf("%s:%s/%s", resource.Kind, resource.Namespace, resource.Name)
	}
	return fmt.Sprintf("%s:%s", resource.Kind, resource.Name)
}

func resolveL7EntryResource(entry cloudlb.L7AccessLogFieldSet, lookup l7TopologyLookup) *k8saudit.ResourceIdentity {
	candidates := []struct {
		index cloudlb.ResourceIdentityMap
		name  string
	}{
		{index: lookup.forwardingRuleToEntry, name: entry.ForwardingRuleName},
		{index: lookup.urlMapToEntry, name: entry.URLMapName},
		{index: lookup.targetProxyToEntry, name: entry.TargetProxyName},
	}
	for _, candidate := range candidates {
		if key := cloudlb.FormatScopedResourceKey(entry.Scope, candidate.name); key != "" {
			if target, ok := candidate.index[key]; ok {
				return target
			}
		}
	}
	return nil
}

func resolveL7ServiceResource(entry cloudlb.L7AccessLogFieldSet, lookup l7TopologyLookup) *k8saudit.ResourceIdentity {
	if entry.IsRegional() {
		if entry.BackendName != "" && (entry.BackendType == "" || entry.BackendType == backendTypeNEG) {
			if target, ok := lookup.negToService[entry.BackendName]; ok {
				return target
			}
		}
		return lookupBackendService(lookup.backendServiceToService, entry.Scope, entry.BackendTargetName)
	}
	return lookupBackendService(lookup.backendServiceToService, entry.Scope, entry.BackendServiceName)
}

func lookupBackendService(index cloudlb.ResourceIdentityMap, scope, name string) *k8saudit.ResourceIdentity {
	if name == "" {
		return nil
	}
	if target := lookupScopedResource(index, scope, name); target != nil {
		return target
	}
	return index[name]
}

func lookupScopedResource(index cloudlb.ResourceIdentityMap, scope, name string) *k8saudit.ResourceIdentity {
	key := cloudlb.FormatScopedResourceKey(scope, name)
	if key == "" {
		return nil
	}
	return index[key]
}

func resolveL7BackendResource(serverIP string, at time.Time, ipLeaseHistory k8saudit.IPLeaseHistory) *k8saudit.ResourceIdentity {
	if serverIP == "" {
		return nil
	}
	lease, err := ipLeaseHistory.GetResourceLeaseHolderAt(serverIP, at)
	if err != nil {
		return nil
	}
	return lease.Holder
}
