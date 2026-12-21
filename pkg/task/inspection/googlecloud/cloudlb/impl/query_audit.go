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
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// maxAuditSuffixesPerQuery bounds each Cloud Logging audit filter so long GKE resource names stay well below the 20,000-character limit.
const maxAuditSuffixesPerQuery = 40

var (
	targetProxyResourceTypes = []string{
		"targetHttpProxies",
		"targetHttpsProxies",
		"targetTcpProxies",
		"targetSslProxies",
	}

	auditTargetSetTaskID = taskid.NewDefaultImplementationID[*auditResourceTargetSet](cloudlb.TaskIDPrefix + "audit/target-set")

	// auditTargetSetTask computes the exact set of Compute Engine load balancing resources belonging to the target cluster.
	auditTargetSetTask = inspectiontaskbase.DefineInspectionTask(
		auditTargetSetTaskID,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[*auditResourceTargetSet] {
			forwardingRules := coretask.Use(b, cloudlb.ForwardingRuleToEntryInventoryTaskID.Ref())
			urlMaps := coretask.Use(b, cloudlb.URLMapToEntryInventoryTaskID.Ref())
			targetProxies := coretask.Use(b, cloudlb.TargetProxyToEntryInventoryTaskID.Ref())
			backendServices := coretask.Use(b, cloudlb.BackendServiceToServiceInventoryTaskID.Ref())
			targetPools := coretask.Use(b, cloudlb.TargetPoolToServiceInventoryTaskID.Ref())
			extendedGraph := coretask.Use(b, caiExtendedLBGraphTaskID.Ref())
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (*auditResourceTargetSet, error) {
				if taskMode != inspectioncore.TaskModeRun {
					return newAuditResourceTargetSet(), nil
				}
				return buildAuditTargetSet(auditTargetInputs{
					forwardingRules: forwardingRules.Get(ctx),
					urlMaps:         urlMaps.Get(ctx),
					targetProxies:   targetProxies.Get(ctx),
					backendServices: backendServices.Get(ctx),
					targetPools:     targetPools.Get(ctx),
					extendedRefs:    extendedGraph.Get(ctx).refs,
				}), nil
			}
		},
	)

	// auditListLogEntriesTask queries Compute Engine activity audit logs for discovered Cloud Load Balancing resources.
	auditListLogEntriesTask = gcpcommon.DefineStructuredListLogEntriesTask(
		cloudlb.AuditListLogEntriesTaskID,
		"Cloud LB Resource Audit Logs",
		func(b *coretask.Binder) gcpcommon.StructuredLogQuerySource {
			return &auditLogQuerySource{
				clusterIdentity: coretask.Use(b, cloudlb.ClusterIdentityTaskID.Ref()),
				targets:         coretask.Use(b, auditTargetSetTaskID.Ref()),
			}
		},
	)
)

var _ gcpcommon.StructuredLogQuerySource = (*auditLogQuerySource)(nil)

type auditLogQuerySource struct {
	clusterIdentity coretask.Input[k8scommon.GoogleCloudClusterIdentity]
	targets         coretask.Input[*auditResourceTargetSet]
}

type auditTargetInputs struct {
	forwardingRules cloudlb.ResourceIdentityMap
	urlMaps         cloudlb.ResourceIdentityMap
	targetProxies   cloudlb.ResourceIdentityMap
	backendServices cloudlb.ResourceIdentityMap
	targetPools     cloudlb.ResourceIdentityMap
	extendedRefs    map[string]computeResourceRef
}

type auditResourceTargetSet struct {
	canonical map[string]struct{}
	unscoped  map[string]struct{}
	suffixSet map[string]struct{}
	suffixes  []string
}

// DefaultResourceNames implements gcpcommon.StructuredLogQuerySource.
func (s *auditLogQuerySource) DefaultResourceNames(ctx context.Context) ([]string, error) {
	return []string{fmt.Sprintf("projects/%s", s.clusterIdentity.Get(ctx).ProjectID)}, nil
}

// Queries implements gcpcommon.StructuredLogQuerySource.
func (s *auditLogQuerySource) Queries(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) ([]*logestimator.StructuredLogQuery, error) {
	var targets *auditResourceTargetSet
	if taskMode == inspectioncore.TaskModeRun {
		targets = s.targets.Get(ctx)
	}
	return generateAuditLogStructuredQueries(taskMode, s.clusterIdentity.Get(ctx), targets), nil
}

// TimePartitionCount implements gcpcommon.StructuredLogQuerySource.
func (s *auditLogQuerySource) TimePartitionCount() int {
	return 2
}

func newAuditResourceTargetSet() *auditResourceTargetSet {
	return &auditResourceTargetSet{
		canonical: make(map[string]struct{}),
		unscoped:  make(map[string]struct{}),
		suffixSet: make(map[string]struct{}),
	}
}

func (s *auditResourceTargetSet) addRef(ref computeResourceRef) {
	if key := ref.canonicalKey(); key != "" {
		s.canonical[key] = struct{}{}
	}
	if suffix := ref.resourceNameSuffix(); suffix != "" {
		s.suffixSet[suffix] = struct{}{}
	}
}

func (s *auditResourceTargetSet) addUnscoped(resourceType, name string) {
	if name == "" {
		return
	}
	s.unscoped[resourceType+"/"+name] = struct{}{}
	s.suffixSet["/"+resourceType+"/"+name] = struct{}{}
}

func (s *auditResourceTargetSet) addNonZonalMap(m cloudlb.ResourceIdentityMap, resourceTypes ...string) {
	scopedNames := make(map[string]bool)
	keys := cloudlb.SortedResourceIdentityKeys(m)
	for _, key := range keys {
		scope, name, ok := strings.Cut(key, "/")
		if !ok || scope == "" || name == "" {
			continue
		}
		scopedNames[name] = true
		scopeKind := "regions"
		if scope == cloudlb.GlobalResourceScope {
			scopeKind = cloudlb.GlobalResourceScope
		}
		for _, resType := range resourceTypes {
			s.addRef(computeResourceRef{
				scope:        scope,
				scopeKind:    scopeKind,
				resourceType: resType,
				name:         name,
				key:          key,
			})
		}
	}
	for _, key := range keys {
		if strings.Contains(key, "/") || scopedNames[key] {
			continue
		}
		for _, resType := range resourceTypes {
			s.addUnscoped(resType, key)
		}
	}
}

func (s *auditResourceTargetSet) finalize() *auditResourceTargetSet {
	s.suffixes = make([]string, 0, len(s.suffixSet))
	for suffix := range s.suffixSet {
		s.suffixes = append(s.suffixes, suffix)
	}
	slices.Sort(s.suffixes)
	return s
}

func (s *auditResourceTargetSet) matches(ref computeResourceRef) bool {
	if key := ref.canonicalKey(); key != "" {
		if _, ok := s.canonical[key]; ok {
			return true
		}
	}
	if ref.resourceType != "" && ref.name != "" {
		_, ok := s.unscoped[ref.resourceType+"/"+ref.name]
		return ok
	}
	return false
}

func buildAuditTargetSet(inputs auditTargetInputs) *auditResourceTargetSet {
	set := newAuditResourceTargetSet()
	set.addNonZonalMap(inputs.forwardingRules, "forwardingRules")
	set.addNonZonalMap(inputs.urlMaps, "urlMaps")
	set.addNonZonalMap(inputs.targetProxies, targetProxyResourceTypes...)
	set.addNonZonalMap(inputs.backendServices, "backendServices")
	set.addNonZonalMap(inputs.targetPools, "targetPools")
	for _, ref := range inputs.extendedRefs {
		set.addRef(ref)
	}
	return set.finalize()
}

func buildCoreAuditTargetSet(
	forwardingRules cloudlb.ResourceIdentityMap,
	urlMaps cloudlb.ResourceIdentityMap,
	targetProxies cloudlb.ResourceIdentityMap,
	backendServices cloudlb.ResourceIdentityMap,
	targetPools cloudlb.ResourceIdentityMap,
) *auditResourceTargetSet {
	return buildAuditTargetSet(auditTargetInputs{
		forwardingRules: forwardingRules,
		urlMaps:         urlMaps,
		targetProxies:   targetProxies,
		backendServices: backendServices,
		targetPools:     targetPools,
	})
}

// generateAuditLogStructuredQueries builds Cloud Logging queries for Compute Engine LB activity audit logs.
// It deliberately omits a resource.type constraint because regional URL maps, regional target HTTP(S) proxies,
// regional health checks, and target TCP proxies emit audit logs under resource.type="api",
// and it matches resourceName without the project prefix because Gateway API logs emit project numbers instead of project IDs.
func generateAuditLogStructuredQueries(
	taskMode inspectioncore.InspectionTaskModeType,
	cluster k8scommon.GoogleCloudClusterIdentity,
	targets *auditResourceTargetSet,
) []*logestimator.StructuredLogQuery {
	if taskMode != inspectioncore.TaskModeRun {
		return []*logestimator.StructuredLogQuery{
			{
				Filters: []logestimator.LoggingMonitoringMatcher{
					logestimator.LogID(logestimator.Exact("cloudaudit.googleapis.com/activity")),
					logestimator.CustomFilter(`protoPayload.serviceName="compute.googleapis.com"`),
					logestimator.Comment("load balancer resource filters to be determined after Cloud LB topology discovery"),
				},
				Incomplete: true,
			},
		}
	}
	if len(targets.suffixes) == 0 {
		return nil
	}

	incomplete := cluster.ProjectID == ""
	groups := gcpqueryutil.SplitToChildGroups(targets.suffixes, maxAuditSuffixesPerQuery)
	queries := make([]*logestimator.StructuredLogQuery, 0, len(groups))
	for _, group := range groups {
		queries = append(queries, &logestimator.StructuredLogQuery{
			Filters: []logestimator.LoggingMonitoringMatcher{
				logestimator.LogID(logestimator.Exact("cloudaudit.googleapis.com/activity")),
				logestimator.CustomFilter(`protoPayload.serviceName="compute.googleapis.com"`),
				logestimator.CustomFilter(formatResourceNameFilter(group)),
			},
			Incomplete: incomplete,
		})
	}
	return queries
}

func formatResourceNameFilter(suffixes []string) string {
	if len(suffixes) == 1 {
		return fmt.Sprintf("protoPayload.resourceName:%q", suffixes[0])
	}
	quoted := make([]string, len(suffixes))
	for i, suffix := range suffixes {
		quoted[i] = fmt.Sprintf("%q", suffix)
	}
	return fmt.Sprintf("protoPayload.resourceName:(%s)", strings.Join(quoted, " OR "))
}
