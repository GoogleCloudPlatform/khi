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

// Package cloudlb defines the contract of the tasks that discover Cloud Load Balancing topology and visualize Cloud Load Balancing access and flow logs.
package cloudlb

import (
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/gcpqueryutil"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
)

// TaskIDPrefix is the prefix for all task IDs in this package.
const TaskIDPrefix = "cloud.google.com/log/cloudlb/"

var (
	// ClusterIdentityTaskID is the task ID for aliasing the cluster identity.
	ClusterIdentityTaskID = taskid.NewDefaultImplementationID[k8scommon.GoogleCloudClusterIdentity](TaskIDPrefix + "cluster-identity")

	// K8sAuditForwardingRuleDiscoveryTaskID is the task ID for discovering forwarding rule to Kubernetes entry mappings from Kubernetes audit manifests.
	K8sAuditForwardingRuleDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/k8s-audit-forwarding-rule")

	// K8sAuditURLMapDiscoveryTaskID is the task ID for discovering URL map to Kubernetes entry mappings from Kubernetes audit manifests.
	K8sAuditURLMapDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/k8s-audit-url-map")

	// K8sAuditTargetProxyDiscoveryTaskID is the task ID for discovering target proxy to Kubernetes entry mappings from Kubernetes audit manifests.
	K8sAuditTargetProxyDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/k8s-audit-target-proxy")

	// K8sAuditNEGToServiceDiscoveryTaskID is the task ID for discovering NEG to core/v1 Kubernetes Service mappings from Kubernetes audit manifests.
	K8sAuditNEGToServiceDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/k8s-audit-neg-to-service")

	// K8sAuditNEGToBackendServiceDiscoveryTaskID is the task ID for discovering container-native Ingress NEG to BackendService mappings from Kubernetes audit manifests.
	K8sAuditNEGToBackendServiceDiscoveryTaskID = taskid.NewDefaultImplementationID[k8scommon.NEGToBackendServiceMap](TaskIDPrefix + "discovery/k8s-audit-neg-to-backend-service")

	// K8sAuditBackendServiceToServiceDiscoveryTaskID is the task ID for discovering scoped BackendService to Kubernetes Service mappings from Kubernetes audit manifests.
	K8sAuditBackendServiceToServiceDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/k8s-audit-backend-service-to-service")

	// K8sAuditTargetPoolToServiceDiscoveryTaskID is the task ID for discovering scoped TargetPool to Kubernetes Service mappings from Kubernetes audit manifests.
	K8sAuditTargetPoolToServiceDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/k8s-audit-target-pool-to-service")

	// CAIForwardingRuleDiscoveryTaskID is the task ID for discovering forwarding rule to Kubernetes entry mappings from Cloud Asset Inventory.
	CAIForwardingRuleDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/cai-forwarding-rule")

	// CAIURLMapDiscoveryTaskID is the task ID for discovering URL map to Kubernetes entry mappings from Cloud Asset Inventory.
	CAIURLMapDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/cai-url-map")

	// CAITargetProxyDiscoveryTaskID is the task ID for discovering target proxy to Kubernetes entry mappings from Cloud Asset Inventory.
	CAITargetProxyDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/cai-target-proxy")

	// CAINEGToServiceDiscoveryTaskID is the task ID for discovering NEG to core/v1 Kubernetes Service mappings from Cloud Asset Inventory.
	CAINEGToServiceDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/cai-neg-to-service")

	// CAINEGToBackendServiceDiscoveryTaskID is the task ID for discovering NEG to BackendService mappings from Cloud Asset Inventory.
	CAINEGToBackendServiceDiscoveryTaskID = taskid.NewDefaultImplementationID[k8scommon.NEGToBackendServiceMap](TaskIDPrefix + "discovery/cai-neg-to-backend-service")

	// CAIBackendServiceToServiceDiscoveryTaskID is the task ID for discovering scoped BackendService to Kubernetes Service mappings from Cloud Asset Inventory.
	CAIBackendServiceToServiceDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/cai-backend-service-to-service")

	// CAITargetPoolToServiceDiscoveryTaskID is the task ID for discovering scoped TargetPool to Kubernetes Service mappings from Cloud Asset Inventory.
	CAITargetPoolToServiceDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/cai-target-pool-to-service")

	// CAILBVIPDiscoveryTaskID is the task ID for discovering load balancer VIP lease histories from Cloud Asset Inventory forwarding rules.
	CAILBVIPDiscoveryTaskID = taskid.NewDefaultImplementationID[k8saudit.IPLeaseHistory](TaskIDPrefix + "discovery/cai-lb-vip")

	// NEGJoinedBackendServiceToServiceDiscoveryTaskID is the task ID for synthesizing BackendService to Kubernetes Service mappings by joining NEG inventories.
	NEGJoinedBackendServiceToServiceDiscoveryTaskID = taskid.NewDefaultImplementationID[ResourceIdentityMap](TaskIDPrefix + "discovery/neg-joined-backend-service-to-service")

	// InputL7StatusFilterTaskID is the task ID for the form input specifying HTTP status classes or codes to filter L7 access logs.
	InputL7StatusFilterTaskID = taskid.NewDefaultImplementationID[*gcpqueryutil.SetFilterParseResult](TaskIDPrefix + "input/l7-status-filter")

	// L7ListLogEntriesTaskID is the task ID for querying Cloud Load Balancing L7 access logs from Cloud Logging.
	L7ListLogEntriesTaskID = taskid.NewDefaultImplementationID[[]*log.Log](TaskIDPrefix + "l7/list-log-entries")

	// L7LogIngesterTaskID is the task ID for finalizing Cloud Load Balancing L7 access log metadata.
	L7LogIngesterTaskID = taskid.NewDefaultImplementationID[struct{}](TaskIDPrefix + "l7/log-ingester")

	// L7LogGrouperTaskID is the task ID for grouping Cloud Load Balancing L7 access logs for parallel mapping.
	L7LogGrouperTaskID = taskid.NewDefaultImplementationID[inspectiontaskbase.LogGroupMap](TaskIDPrefix + "l7/grouper")

	// L7LogToTimelineMapperTaskID is the task ID for mapping Cloud Load Balancing L7 access logs onto Kubernetes resource timelines.
	L7LogToTimelineMapperTaskID = taskid.NewDefaultImplementationID[struct{}](TaskIDPrefix + "l7/timeline-mapper")

	// L4ListLogEntriesTaskID is the task ID for querying Cloud Load Balancing L4 flow logs from Cloud Logging.
	L4ListLogEntriesTaskID = taskid.NewDefaultImplementationID[[]*log.Log](TaskIDPrefix + "l4/list-log-entries")

	// L4LogIngesterTaskID is the task ID for finalizing Cloud Load Balancing L4 flow log metadata.
	L4LogIngesterTaskID = taskid.NewDefaultImplementationID[struct{}](TaskIDPrefix + "l4/log-ingester")

	// L4LogGrouperTaskID is the task ID for grouping Cloud Load Balancing L4 flow logs for parallel mapping.
	L4LogGrouperTaskID = taskid.NewDefaultImplementationID[inspectiontaskbase.LogGroupMap](TaskIDPrefix + "l4/grouper")

	// L4LogToTimelineMapperTaskID is the task ID for mapping Cloud Load Balancing L4 flow logs onto Kubernetes resource timelines.
	L4LogToTimelineMapperTaskID = taskid.NewDefaultImplementationID[struct{}](TaskIDPrefix + "l4/timeline-mapper")

	// AuditListLogEntriesTaskID is the task ID for querying Compute Engine Cloud Load Balancing resource audit logs from Cloud Logging.
	AuditListLogEntriesTaskID = taskid.NewDefaultImplementationID[[]*log.Log](TaskIDPrefix + "audit/list-log-entries")

	// AuditLogIngesterTaskID is the task ID for finalizing Cloud Load Balancing resource audit log metadata.
	AuditLogIngesterTaskID = taskid.NewDefaultImplementationID[struct{}](TaskIDPrefix + "audit/log-ingester")

	// AuditLogGrouperTaskID is the task ID for grouping Cloud Load Balancing resource audit logs by canonical resource identity.
	AuditLogGrouperTaskID = taskid.NewDefaultImplementationID[inspectiontaskbase.LogGroupMap](TaskIDPrefix + "audit/grouper")

	// AuditLogToTimelineMapperTaskID is the task ID for mapping Cloud Load Balancing resource audit logs onto GCP resource timelines.
	AuditLogToTimelineMapperTaskID = taskid.NewDefaultImplementationID[struct{}](TaskIDPrefix + "audit/timeline-mapper")

	// CAILBSnapshotRawLogsTaskID is the task ID for converting resolved Cloud Load Balancing CAI snapshots into raw log entries.
	CAILBSnapshotRawLogsTaskID = taskid.NewDefaultImplementationID[[]*log.Log](TaskIDPrefix + "audit/cai-snapshot-raw-logs")

	// CAILBSnapshotIngesterTaskID is the task ID for ingesting Cloud Load Balancing CAI snapshot log metadata.
	CAILBSnapshotIngesterTaskID = taskid.NewDefaultImplementationID[struct{}](TaskIDPrefix + "audit/cai-snapshot-ingester")

	// CAILBSnapshotGrouperTaskID is the task ID for grouping Cloud Load Balancing CAI snapshot logs by canonical resource identity.
	CAILBSnapshotGrouperTaskID = taskid.NewDefaultImplementationID[inspectiontaskbase.LogGroupMap](TaskIDPrefix + "audit/cai-snapshot-grouper")

	// CAILBSnapshotMapperTaskID is the task ID for staging initial Cloud Load Balancing CAI snapshot revisions onto GCP resource timelines.
	CAILBSnapshotMapperTaskID = taskid.NewDefaultImplementationID[struct{}](TaskIDPrefix + "audit/cai-snapshot-mapper")

	// AuditTailTaskID is the feature tail task that pulls in both Cloud Load Balancing resource audit log mapping and initial CAI snapshot staging.
	AuditTailTaskID = taskid.NewDefaultImplementationID[struct{}](TaskIDPrefix + "audit/tail")

	// BackendServiceLocationDiscoveryTaskID is the task ID for projecting BackendService short name to GCP location mappings into the shared k8scommon inventory.
	BackendServiceLocationDiscoveryTaskID = taskid.NewDefaultImplementationID[k8scommon.BackendServiceLocationMap](TaskIDPrefix + "discovery/backend-service-location")
)
