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

// Package cloudlb_impl provides inspection tasks for Cloud Load Balancing topology discovery and access log visualization.
package cloudlb_impl

import (
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// Module declares the tasks that discover Cloud Load Balancing inventories and visualize access logs for GKE clusters.
var Module = coreinspection.Module{
	Name: "googlecloud/cloudlb",
	Scope: coreinspection.Scope{
		inspectioncore.InspectionTypeLabelKeyEnvironment:  "googlecloud",
		inspectioncore.InspectionTypeLabelKeyBasePlatform: "kubernetes",
		gcpcommon.InspectionTypeLabelKeyClusterType:       "gke",
	},
	Tasks: []coretask.UntypedTask{
		clusterIdentityAliasTask,
		k8sAuditForwardingRuleDiscoveryTask,
		k8sAuditURLMapDiscoveryTask,
		k8sAuditTargetProxyDiscoveryTask,
		k8sAuditNEGToServiceDiscoveryTask,
		k8sAuditNEGToBackendServiceDiscoveryTask,
		k8sAuditBackendServiceToServiceDiscoveryTask,
		k8sAuditTargetPoolToServiceDiscoveryTask,
		caiLBGraphTask,
		caiExtendedLBGraphTask,
		caiForwardingRuleDiscoveryTask,
		caiURLMapDiscoveryTask,
		caiTargetProxyDiscoveryTask,
		caiNEGToServiceDiscoveryTask,
		caiNEGToBackendServiceDiscoveryTask,
		caiBackendServiceToServiceDiscoveryTask,
		caiTargetPoolToServiceDiscoveryTask,
		caiLBVIPDiscoveryTask,
		negJoinedBackendServiceToServiceDiscoveryTask,
		forwardingRuleToEntryInventoryTask,
		urlMapToEntryInventoryTask,
		targetProxyToEntryInventoryTask,
		negToServiceInventoryTask,
		backendServiceToServiceInventoryTask,
		targetPoolToServiceInventoryTask,
		backendServiceLocationDiscoveryTask,
		inputL7StatusFilterTask,
		l7LogIngesterTask,
		l7LogGrouperTask,
		l7LogToTimelineMapperTask,
		dpv2IngressPodIndexTask,
		l4LogIngesterTask,
		l4LogGrouperTask,
		l4LogToTimelineMapperTask,
		auditTargetSetTask,
		caiLBCoreGraphProjectionTask,
		caiLBCoreGraphInventoryTask,
		caiLBSnapshotRawLogsTask,
		caiLBSnapshotIngesterTask,
		caiLBSnapshotGrouperTask,
		caiLBSnapshotMapperTask,
		caiLBInitialManifestsTask,
		auditLogIngesterTask,
		auditLogGrouperTask,
		auditLogToTimelineMapperTask,
		auditTailTask,
	},
	SubModules: []coreinspection.Module{
		{
			Name:  "cloud-logging",
			Scope: coreinspection.Scope{inspectioncore.InspectionTypeLabelKeyLogSource: "cloud_logging"},
			Tasks: []coretask.UntypedTask{
				l7ListLogEntriesTask,
				l4ListLogEntriesTask,
				auditListLogEntriesTask,
			},
		},
	},
}

var noteAlsoUsesCAI = inspectioncore.FeatureNote{
	Icon:    "layers",
	Label:   "Also uses CAI",
	Tooltip: "Queries Cloud Asset Inventory to resolve load balancer topology. Requires Cloud Asset Inventory read permission.",
}
