// Copyright 2024 Google LLC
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

package k8saudit_impl

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/logestimator"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/gcpqueryutil"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// gcpK8sAuditLogListLogEntriesTask queries the Kubernetes audit logs of the cluster from Cloud Logging.
var gcpK8sAuditLogListLogEntriesTask = gcpcommon.DefineStructuredListLogEntriesTask(
	k8saudit.GCPK8sAuditLogListLogEntriesTaskID,
	"K8s audit logs",
	func(b *coretask.Binder) gcpcommon.StructuredLogQuerySource {
		return &k8sAuditQuerySource{
			clusterIdentity: coretask.Use(b, k8scommon.ClusterIdentityTaskID.Ref()),
			kindFilter:      coretask.Use(b, k8scommon.InputKindFilterTaskID.Ref()),
			namespaceFilter: coretask.Use(b, k8scommon.InputNamespaceFilterTaskID.Ref()),
		}
	},
)

var _ gcpcommon.StructuredLogQuerySource = (*k8sAuditQuerySource)(nil)

// k8sAuditQuerySource builds the Cloud Logging query for the Kubernetes audit logs of the cluster.
type k8sAuditQuerySource struct {
	clusterIdentity coretask.Input[k8scommon.GoogleCloudClusterIdentity]
	kindFilter      coretask.Input[*gcpqueryutil.SetFilterParseResult]
	namespaceFilter coretask.Input[*gcpqueryutil.SetFilterParseResult]
}

// DefaultResourceNames implements gcpcommon.StructuredLogQuerySource.
func (s *k8sAuditQuerySource) DefaultResourceNames(ctx context.Context) ([]string, error) {
	cluster := s.clusterIdentity.Get(ctx)
	return []string{fmt.Sprintf("projects/%s", cluster.ProjectID)}, nil
}

// Queries implements gcpcommon.StructuredLogQuerySource.
func (s *k8sAuditQuerySource) Queries(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) ([]*logestimator.StructuredLogQuery, error) {
	cluster := s.clusterIdentity.Get(ctx)
	kindFilter := s.kindFilter.Get(ctx)
	namespaceFilter := s.namespaceFilter.Get(ctx)

	return []*logestimator.StructuredLogQuery{generateK8sAuditStructuredQuery(cluster, kindFilter, namespaceFilter)}, nil
}

// TimePartitionCount implements gcpcommon.StructuredLogQuerySource.
func (s *k8sAuditQuerySource) TimePartitionCount() int {
	return 10
}

// generateK8sAuditStructuredQuery constructs a StructuredLogQuery for fetching
// Kubernetes audit logs based on cluster identity, kind filters, and namespace filters.
func generateK8sAuditStructuredQuery(cluster k8scommon.GoogleCloudClusterIdentity, auditKindFilter *gcpqueryutil.SetFilterParseResult, namespaceFilter *gcpqueryutil.SetFilterParseResult) *logestimator.StructuredLogQuery {
	filters := []logestimator.LoggingMonitoringMatcher{
		logestimator.ResourceLabel("project_id", logestimator.Exact(cluster.ProjectID)),
		logestimator.ResourceLabel("location", logestimator.Exact(cluster.Location)),
		logestimator.ResourceLabel("cluster_name", logestimator.Exact(cluster.NameFor(k8scommon.ClusterNameUsageK8sCluster))),
		// Include both activity and data_access because core Kubernetes status writes land in data_access when DATA_WRITE is enabled.
		logestimator.LogID(logestimator.OneOf("cloudaudit.googleapis.com/activity", "cloudaudit.googleapis.com/data_access")),
		logestimator.CustomFilter(`protoPayload.serviceName="k8s.io"`),
		// Anchor mutation verbs and WebSocket interactive pod subresource GET methods to the end of methodName to avoid substring matches on resource names and general reads.
		logestimator.CustomFilter(`protoPayload.methodName=~"\.(create|update|patch|delete|deletecollection|pods\.(exec|attach|portforward)\.get)$"`),
	}

	if kindFilterMatcher := generateAuditKindFilter(auditKindFilter); kindFilterMatcher != nil {
		filters = append(filters, kindFilterMatcher)
	}

	if namespaceFilterMatcher := generateK8sAuditNamespaceFilter(namespaceFilter); namespaceFilterMatcher != nil {
		filters = append(filters, namespaceFilterMatcher)
	}

	return &logestimator.StructuredLogQuery{
		Incomplete:    !cluster.IsComplete(),
		ResourceTypes: []string{"k8s_cluster"},
		Filters:       filters,
	}
}

// generateAuditKindFilter creates a log filter snippet for Kubernetes resource kinds
// based on the parsed filter result.
func generateAuditKindFilter(filter *gcpqueryutil.SetFilterParseResult) logestimator.LoggingMonitoringMatcher {
	if filter == nil {
		return nil
	}
	if filter.ValidationError != "" {
		return logestimator.Comment(fmt.Sprintf(`Failed to generate kind filter due to the validation error "%s"`, filter.ValidationError))
	}
	if filter.SubtractMode {
		if len(filter.Subtractives) == 0 {
			return nil
		}
		return logestimator.CustomFilter(fmt.Sprintf(`-protoPayload.methodName=~"\.(%s)\."`, strings.Join(filter.Subtractives, "|")))
	}
	if len(filter.Additives) == 0 {
		return logestimator.Comment("Invalid: none of the resources will be selected. Ignoring kind filter.")
	}
	return logestimator.CustomFilter(fmt.Sprintf(`protoPayload.methodName=~"\.(%s)\."`, strings.Join(filter.Additives, "|")))
}

// generateK8sAuditNamespaceFilter creates a log filter snippet for Kubernetes namespaces
// based on the parsed filter result.
func generateK8sAuditNamespaceFilter(filter *gcpqueryutil.SetFilterParseResult) logestimator.LoggingMonitoringMatcher {
	if filter == nil {
		return nil
	}
	if filter.ValidationError != "" {
		return logestimator.Comment(fmt.Sprintf(`Failed to generate namespace filter due to the validation error "%s"`, filter.ValidationError))
	}
	if filter.SubtractMode {
		return logestimator.Comment("Unsupported operation")
	}
	hasClusterScope := slices.Contains(filter.Additives, "#cluster-scoped")
	hasNamespacedScope := slices.Contains(filter.Additives, "#namespaced")
	if hasClusterScope && hasNamespacedScope {
		return nil
	}
	if !hasClusterScope && hasNamespacedScope {
		return logestimator.CustomFilter(`protoPayload.resourceName:"namespaces/"`)
	}
	if hasClusterScope && !hasNamespacedScope {
		if len(filter.Additives) == 1 { // 1 is used for #cluster-scope
			return logestimator.CustomFilter(`-protoPayload.resourceName:"/namespaces/"`)
		}
		resourceNameContains := []string{}
		for _, additive := range filter.Additives {
			if strings.HasPrefix(additive, "#") {
				continue
			}
			resourceNameContains = append(resourceNameContains, fmt.Sprintf(`"/namespaces/%s"`, additive))
		}
		return logestimator.CustomFilter(fmt.Sprintf(`(protoPayload.resourceName:(%s) OR NOT (protoPayload.resourceName:"/namespaces/"))`, strings.Join(resourceNameContains, " OR ")))
	}
	if len(filter.Additives) == 0 {
		return logestimator.Comment("Invalid: none of the resources will be selected. Ignoring namespace filter.")
	}
	resourceNameContains := []string{}
	for _, additive := range filter.Additives {
		resourceNameContains = append(resourceNameContains, fmt.Sprintf(`"/namespaces/%s"`, additive))
	}
	return logestimator.CustomFilter(fmt.Sprintf(`protoPayload.resourceName:(%s)`, strings.Join(resourceNameContains, " OR ")))
}
