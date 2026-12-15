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
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
)

// TaskIDPrefix is the prefix for all task IDs in this package.
const TaskIDPrefix = "cloud.google.com/log/cloudlb/"

// ClusterIdentityTaskID is the task ID for aliasing the cluster identity.
var ClusterIdentityTaskID = taskid.NewDefaultImplementationID[k8scommon.GoogleCloudClusterIdentity](TaskIDPrefix + "cluster-identity")

// TagLBTopologyDiscovery is the tag for discovery tasks producing Cloud Load Balancing topology mappings.
var TagLBTopologyDiscovery = coretask.NewTag[*LBTopology]("googlecloud-cloudlb-topology-discovery")

// K8sAuditLBTopologyDiscoveryTaskID is the task ID for discovering Cloud Load Balancing topology from Kubernetes audit manifests.
var K8sAuditLBTopologyDiscoveryTaskID = taskid.NewDefaultImplementationID[*LBTopology](TaskIDPrefix + "discovery/k8s-audit-lb-topology")

// CAILBTopologyDiscoveryTaskID is the task ID for discovering Cloud Load Balancing topology from Cloud Asset Inventory.
var CAILBTopologyDiscoveryTaskID = taskid.NewDefaultImplementationID[*LBTopology](TaskIDPrefix + "discovery/cai-lb-topology")

// LBTopologyInventoryTaskID is the task ID for the inventory task that aggregates discovered Cloud Load Balancing topologies.
var LBTopologyInventoryTaskID = taskid.NewDefaultImplementationID[*LBTopology](TaskIDPrefix + "lb-topology-inventory")
