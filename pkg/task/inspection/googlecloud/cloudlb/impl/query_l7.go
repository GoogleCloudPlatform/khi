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
	"slices"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/logestimator"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/gcpqueryutil"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// maxForwardingRulesPerL7Query bounds each Cloud Logging filter so long GKE forwarding rule names stay well below the 20,000-character limit.
const maxForwardingRulesPerL7Query = 50

var (
	allL7ResourceTypes = []string{
		cloudlb.ResourceTypeHTTPLoadBalancer,
		cloudlb.ResourceTypeHTTPExternalRegionalLBRule,
		cloudlb.ResourceTypeInternalHTTPLBRule,
	}
	regionalL7ResourceTypes = []string{
		cloudlb.ResourceTypeHTTPExternalRegionalLBRule,
		cloudlb.ResourceTypeInternalHTTPLBRule,
	}
)

// l7ListLogEntriesTask queries Cloud Load Balancing L7 access logs for forwarding rules discovered on the target cluster.
var l7ListLogEntriesTask = gcpcommon.DefineStructuredListLogEntriesTask(
	cloudlb.L7ListLogEntriesTaskID,
	"Cloud LB L7 Access Logs",
	func(b *coretask.Binder) gcpcommon.StructuredLogQuerySource {
		return &l7AccessLogQuerySource{
			clusterIdentity: coretask.Use(b, cloudlb.ClusterIdentityTaskID.Ref()),
			// Depending on ForwardingRuleToEntryInventoryTaskID also activates the feature-gated CAI discovery projections.
			forwardingRules: coretask.Use(b, cloudlb.ForwardingRuleToEntryInventoryTaskID.Ref()),
			statusFilter:    coretask.Use(b, cloudlb.InputL7StatusFilterTaskID.Ref()),
		}
	},
)

var _ gcpcommon.StructuredLogQuerySource = (*l7AccessLogQuerySource)(nil)

type l7AccessLogQuerySource struct {
	clusterIdentity coretask.Input[k8scommon.GoogleCloudClusterIdentity]
	forwardingRules coretask.Input[cloudlb.ResourceIdentityMap]
	statusFilter    coretask.Input[*gcpqueryutil.SetFilterParseResult]
}

type scopedLBQueryTemplate struct {
	resourceTypes []string
	region        string
	extraMatcher  logestimator.LoggingMonitoringMatcher
	incomplete    bool
}

// DefaultResourceNames implements gcpcommon.StructuredLogQuerySource.
func (s *l7AccessLogQuerySource) DefaultResourceNames(ctx context.Context) ([]string, error) {
	return []string{fmt.Sprintf("projects/%s", s.clusterIdentity.Get(ctx).ProjectID)}, nil
}

// Queries implements gcpcommon.StructuredLogQuerySource.
func (s *l7AccessLogQuerySource) Queries(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) ([]*logestimator.StructuredLogQuery, error) {
	var forwardingRules cloudlb.ResourceIdentityMap
	if taskMode == inspectioncore.TaskModeRun {
		forwardingRules = s.forwardingRules.Get(ctx)
	}
	return generateL7AccessLogStructuredQueries(taskMode, s.clusterIdentity.Get(ctx), forwardingRules, s.statusFilter.Get(ctx)), nil
}

// TimePartitionCount implements gcpcommon.StructuredLogQuerySource.
func (s *l7AccessLogQuerySource) TimePartitionCount() int {
	return 10
}

// generateL7AccessLogStructuredQueries builds Cloud Logging queries for L7 access logs scoped to discovered forwarding rules.
func generateL7AccessLogStructuredQueries(
	taskMode inspectioncore.InspectionTaskModeType,
	cluster k8scommon.GoogleCloudClusterIdentity,
	forwardingRules cloudlb.ResourceIdentityMap,
	statusFilter *gcpqueryutil.SetFilterParseResult,
) []*logestimator.StructuredLogQuery {
	statusMatcher := l7StatusStructuredMatcher(statusFilter)
	if taskMode != inspectioncore.TaskModeRun {
		if statusMatcher != nil {
			return newDiscoveryPreviewQuery(allL7ResourceTypes, statusMatcher)
		}
		return newDiscoveryPreviewQuery(allL7ResourceTypes)
	}

	globalNames, regionalNamesByRegion := splitScopedForwardingRules(forwardingRules)
	incomplete := !cluster.IsComplete()
	queries := buildScopedLBQueries(scopedLBQueryTemplate{
		resourceTypes: []string{cloudlb.ResourceTypeHTTPLoadBalancer},
		extraMatcher:  statusMatcher,
		incomplete:    incomplete,
	}, globalNames)
	return append(queries, buildRegionalLBQueries(regionalL7ResourceTypes, regionalNamesByRegion, statusMatcher, incomplete)...)
}

func newDiscoveryPreviewQuery(resourceTypes []string, extraMatchers ...logestimator.LoggingMonitoringMatcher) []*logestimator.StructuredLogQuery {
	filters := append([]logestimator.LoggingMonitoringMatcher{
		logestimator.Comment("forwarding rule filters to be determined after Cloud LB topology discovery"),
	}, extraMatchers...)
	return []*logestimator.StructuredLogQuery{
		{
			ResourceTypes: slices.Clone(resourceTypes),
			Filters:       filters,
			// Mark preview incomplete so dry-run does not estimate project-wide load balancer traffic before forwarding rules are discovered.
			Incomplete: true,
		},
	}
}

func buildRegionalLBQueries(
	resourceTypes []string,
	regionalNamesByRegion map[string][]string,
	extraMatcher logestimator.LoggingMonitoringMatcher,
	incomplete bool,
) []*logestimator.StructuredLogQuery {
	regions := make([]string, 0, len(regionalNamesByRegion))
	for region := range regionalNamesByRegion {
		regions = append(regions, region)
	}
	slices.Sort(regions)
	var queries []*logestimator.StructuredLogQuery
	for _, region := range regions {
		queries = append(queries, buildScopedLBQueries(scopedLBQueryTemplate{
			resourceTypes: resourceTypes,
			region:        region,
			extraMatcher:  extraMatcher,
			incomplete:    incomplete,
		}, regionalNamesByRegion[region])...)
	}
	return queries
}

func buildScopedLBQueries(tmpl scopedLBQueryTemplate, forwardingRuleNames []string) []*logestimator.StructuredLogQuery {
	groups := gcpqueryutil.SplitToChildGroups(forwardingRuleNames, maxForwardingRulesPerL7Query)
	queries := make([]*logestimator.StructuredLogQuery, 0, len(groups))
	for _, group := range groups {
		var filters []logestimator.LoggingMonitoringMatcher
		if tmpl.region != "" {
			filters = append(filters, logestimator.ResourceLabel("region", logestimator.Exact(tmpl.region)))
		}
		filters = append(filters, logestimator.ResourceLabel("forwarding_rule_name", logestimator.OneOf(group...)))
		if tmpl.extraMatcher != nil {
			filters = append(filters, tmpl.extraMatcher)
		}
		queries = append(queries, &logestimator.StructuredLogQuery{
			ResourceTypes: slices.Clone(tmpl.resourceTypes),
			Filters:       filters,
			Incomplete:    tmpl.incomplete,
		})
	}
	return queries
}

func splitScopedForwardingRules(forwardingRules cloudlb.ResourceIdentityMap) ([]string, map[string][]string) {
	var globalNames []string
	regionalNames := make(map[string][]string)
	for _, key := range cloudlb.SortedResourceIdentityKeys(forwardingRules) {
		scope, name, ok := strings.Cut(key, "/")
		if !ok || scope == "" || name == "" {
			continue
		}
		if scope == cloudlb.GlobalResourceScope {
			globalNames = append(globalNames, name)
			continue
		}
		regionalNames[scope] = append(regionalNames[scope], name)
	}
	return globalNames, regionalNames
}

func l7StatusStructuredMatcher(filter *gcpqueryutil.SetFilterParseResult) logestimator.LoggingMonitoringMatcher {
	if filter.ValidationError != "" {
		return logestimator.Comment(fmt.Sprintf(`Failed to generate HTTP status filter due to the validation error "%s"`, filter.ValidationError))
	}
	if filter.SubtractMode {
		clauses := buildHTTPStatusClauses(filter.Subtractives)
		if len(clauses) == 0 {
			return nil
		}
		return logestimator.CustomFilter(fmt.Sprintf("NOT (%s)", strings.Join(clauses, " OR ")))
	}
	clauses := buildHTTPStatusClauses(filter.Additives)
	if len(clauses) == 0 {
		return logestimator.Comment("Invalid: no HTTP status codes will be selected. Ignoring status filter.")
	}
	if len(clauses) == 1 {
		return logestimator.CustomFilter(clauses[0])
	}
	return logestimator.CustomFilter(fmt.Sprintf("(%s)", strings.Join(clauses, " OR ")))
}

func buildHTTPStatusClauses(tokens []string) []string {
	clauses := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if clause, ok := formatHTTPStatusClause(strings.ToLower(strings.TrimSpace(token))); ok {
			clauses = append(clauses, clause)
		}
	}
	return clauses
}
