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

package onpremapiaudit_impl

import (
	"context"
	"fmt"
	"strings"

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/onpremapiaudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// logIngesterTask serializes On-Prem API audit logs for storage in the history builder.
var logIngesterTask = gcpcommon.DefineGCPOperationLogIngesterTask(
	onpremapiaudit.LogIngesterTaskID,
	onpremapiaudit.ListLogEntriesTaskID.Ref(),
	onpremapiaudit.LogTypeOnPremAPI,
)

// logGrouperTask groups On-Prem API audit logs by their resource path.
// This grouping allows for parallel processing of logs related to the same resource.
var logGrouperTask = inspectiontaskbase.DefineLogGrouperTask(
	onpremapiaudit.LogGrouperTaskID,
	onpremapiaudit.ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogGrouperFunc {
		return func(ctx context.Context, l *log.Log) string {
			resourceFieldSet, err := onpremapiaudit.ExtractOnPremAPIAuditResource(l.NodeReader)
			if err != nil {
				return ""
			}
			return fmt.Sprintf("%s/%s/%s", resourceFieldSet.Project, resourceFieldSet.ClusterName, resourceFieldSet.NodepoolName)
		}
	},
)

// logToTimelineMapperTask adds revisions/events regarding logs.
var logToTimelineMapperTask = inspectiontaskbase.DefineLogToTimelineMapperTask(
	onpremapiaudit.LogToTimelineMapperTaskID,
	inspectiontaskbase.TimelineMapperInputs{
		LogIngester: onpremapiaudit.LogIngesterTaskID.Ref(),
		GroupedLogs: onpremapiaudit.LogGrouperTaskID.Ref(),
	},
	func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[*gcpcommon.GCPOperationTracker] {
		return &onPremAuditTimelineMapper{}
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "GDCV Audit Logs",
		Description:    "Cluster creation, enrollment, upgrade, unenrollment, and deletion events for GDCV.",
		Order:          9500,
		DefaultEnabled: true,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainControlPlaneAndLifecycle,
			gcpcommon.SourceCloudLogging,
			inspectioncore.CostLight,
		},
	}),
)

var _ inspectiontaskbase.TimelineMapper[*gcpcommon.GCPOperationTracker] = (*onPremAuditTimelineMapper)(nil)

// onPremAuditTimelineMapper maps On-Prem API audit logs to timeline elements.
type onPremAuditTimelineMapper struct {
	inspectiontaskbase.SinglePassMapperBase[*gcpcommon.GCPOperationTracker]
}

// ProcessLogByGroup maps log entries to timeline elements.
func (m *onPremAuditTimelineMapper) ProcessLogByGroup(ctx context.Context, l *log.Log, tracker *gcpcommon.GCPOperationTracker) (*khifilev6.TimelineChangeSet, *gcpcommon.GCPOperationTracker, error) {
	if tracker == nil {
		tracker = gcpcommon.NewGCPOperationTracker()
	}
	auditFieldSet, err := gcpcommon.ExtractGCPAuditLog(l.NodeReader)
	if err != nil {
		return nil, tracker, err
	}
	resourceFieldSet, err := onpremapiaudit.ExtractOnPremAPIAuditResource(l.NodeReader)
	if err != nil {
		return nil, tracker, err
	}

	cs := khifilev6.NewTimelineChangeSet(l)

	projectPath := gcpcommon.MustGCPProjectTimeline(ctx, resourceFieldSet.Project)
	clusterPath := onpremapiaudit.MustOnPremClusterTimeline(ctx, projectPath, resourceFieldSet.ClusterName)

	var targetPath *khifilev6.TimelinePath
	if resourceFieldSet.IsCluster() {
		targetPath = clusterPath
	} else {
		targetPath = onpremapiaudit.MustOnPremNodePoolTimeline(ctx, clusterPath, resourceFieldSet.NodepoolName)
	}

	clusterTypeToFragmentInMethodNameMapping := map[onpremapiaudit.OnPremClusterType]string{
		onpremapiaudit.ClusterTypeBaremetalAdmin:      "BaremetalAdmin",
		onpremapiaudit.ClusterTypeBaremetalStandalone: "BaremetalStandalone",
		onpremapiaudit.ClusterTypeBaremetalUser:       "Baremetal",
		onpremapiaudit.ClusterTypeVMWareAdmin:         "VmwareAdmin",
		onpremapiaudit.ClusterTypeVMWareUser:          "Vmware",
	}

	methodNameParts := strings.Split(auditFieldSet.MethodName, ".")
	shortMethodName := methodNameParts[len(methodNameParts)-1]
	normalizedShortMethodName := strings.ReplaceAll(shortMethodName, clusterTypeToFragmentInMethodNameMapping[resourceFieldSet.ClusterType], "")

	operationPath := gcpcommon.MustGCPOperationTimeline(ctx, targetPath, shortMethodName, auditFieldSet.OperationID)
	gcpcommon.ProcessGCPClusterNodepoolOperationLog(ctx, cs, tracker, targetPath, operationPath, &auditFieldSet, l.Timestamp, normalizedShortMethodName, resourceFieldSet.IsCluster())

	return cs, tracker, nil
}
