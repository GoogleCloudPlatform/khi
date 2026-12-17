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

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/logestimator"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var (
	allL4ResourceTypes = []string{
		cloudlb.ResourceTypeExternalNetworkLoadBalancerRule,
		cloudlb.ResourceTypeInternalNetworkLoadBalancerRule,
	}

	// l4ListLogEntriesTask queries Cloud Load Balancing L4 Passthrough flow logs for regional forwarding rules discovered on the target cluster.
	l4ListLogEntriesTask = gcpcommon.DefineStructuredListLogEntriesTask(
		cloudlb.L4ListLogEntriesTaskID,
		"Cloud LB L4 Flow Logs",
		func(b *coretask.Binder) gcpcommon.StructuredLogQuerySource {
			return &l4FlowLogQuerySource{
				clusterIdentity: coretask.Use(b, cloudlb.ClusterIdentityTaskID.Ref()),
				// Depending on ForwardingRuleToEntryInventoryTaskID also activates the feature-gated CAI discovery projections.
				forwardingRules: coretask.Use(b, cloudlb.ForwardingRuleToEntryInventoryTaskID.Ref()),
			}
		},
	)
)

var _ gcpcommon.StructuredLogQuerySource = (*l4FlowLogQuerySource)(nil)

type l4FlowLogQuerySource struct {
	clusterIdentity coretask.Input[k8scommon.GoogleCloudClusterIdentity]
	forwardingRules coretask.Input[cloudlb.ResourceIdentityMap]
}

// DefaultResourceNames implements gcpcommon.StructuredLogQuerySource.
func (s *l4FlowLogQuerySource) DefaultResourceNames(ctx context.Context) ([]string, error) {
	return []string{fmt.Sprintf("projects/%s", s.clusterIdentity.Get(ctx).ProjectID)}, nil
}

// Queries implements gcpcommon.StructuredLogQuerySource.
func (s *l4FlowLogQuerySource) Queries(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) ([]*logestimator.StructuredLogQuery, error) {
	var forwardingRules cloudlb.ResourceIdentityMap
	if taskMode == inspectioncore.TaskModeRun {
		forwardingRules = s.forwardingRules.Get(ctx)
	}
	return generateL4FlowLogStructuredQueries(taskMode, s.clusterIdentity.Get(ctx), forwardingRules), nil
}

// TimePartitionCount implements gcpcommon.StructuredLogQuerySource.
func (s *l4FlowLogQuerySource) TimePartitionCount() int {
	return 10
}

// generateL4FlowLogStructuredQueries builds Cloud Logging queries for L4 Passthrough flow logs scoped to discovered regional forwarding rules.
// Global forwarding rules are excluded because Passthrough Network Load Balancers are strictly regional.
func generateL4FlowLogStructuredQueries(
	taskMode inspectioncore.InspectionTaskModeType,
	cluster k8scommon.GoogleCloudClusterIdentity,
	forwardingRules cloudlb.ResourceIdentityMap,
) []*logestimator.StructuredLogQuery {
	if taskMode != inspectioncore.TaskModeRun {
		return newDiscoveryPreviewQuery(allL4ResourceTypes)
	}
	_, regionalNamesByRegion := splitScopedForwardingRules(forwardingRules)
	if len(regionalNamesByRegion) == 0 {
		return nil
	}
	return buildRegionalLBQueries(allL4ResourceTypes, regionalNamesByRegion, nil, !cluster.IsComplete())
}
