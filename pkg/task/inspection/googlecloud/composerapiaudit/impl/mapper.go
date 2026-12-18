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

package composerapiaudit_impl

import (
	"context"
	"strings"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	composercluster "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cluster/composer"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/composerapiaudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// logIngesterTask ingests Cloud Composer audit logs into KHI v6 format.
var logIngesterTask = gcpcommon.DefineGCPOperationLogIngesterTask(
	composerapiaudit.LogIngesterTaskID,
	composerapiaudit.ListLogEntriesTaskID.Ref(),
	composerapiaudit.LogTypeManagedAirflowAPI,
)

// logGrouperTask groups Cloud Composer audit logs by environment name.
var logGrouperTask = inspectiontaskbase.DefineLogGrouperTask(
	composerapiaudit.LogGrouperTaskID,
	composerapiaudit.ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogGrouperFunc {
		return func(ctx context.Context, l *log.Log) string {
			resourceFieldSet, err := composerapiaudit.ExtractComposerAuditLogResource(l.NodeReader)
			if err != nil {
				return "unknown"
			}
			return resourceFieldSet.EnvironmentName
		}
	},
)

// logToTimelineMapperTask maps Cloud Composer audit logs to timeline events and operation revisions.
var logToTimelineMapperTask = inspectiontaskbase.DefineLogToTimelineMapperTask(
	composerapiaudit.LogToTimelineMapperTaskID,
	inspectiontaskbase.TimelineMapperInputs{
		LogIngester: composerapiaudit.LogIngesterTaskID.Ref(),
		GroupedLogs: composerapiaudit.LogGrouperTaskID.Ref(),
	},
	func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[*gcpcommon.GCPOperationTracker] {
		return &composerAuditTimelineMapper{}
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "Managed Airflow Audit Logs",
		Description:    "Environment creation, update, and deletion events from the Managed Airflow API.",
		Order:          5500,
		DefaultEnabled: true,
		Labels: []inspectioncore.FeatureLabel{
			gcpcommon.DomainManagedAirflow,
			gcpcommon.SourceCloudLogging,
			inspectioncore.CostLight,
		},
	}),
)

var pathEnvironment = structured.CompileFieldPath("environment")

var _ inspectiontaskbase.TimelineMapper[*gcpcommon.GCPOperationTracker] = (*composerAuditTimelineMapper)(nil)

// composerAuditTimelineMapper maps Cloud Composer audit logs to timeline events and operation revisions.
type composerAuditTimelineMapper struct {
	inspectiontaskbase.SinglePassMapperBase[*gcpcommon.GCPOperationTracker]
}

// ProcessLogByGroup maps a single Composer audit log entry to timeline events and revisions.
func (s *composerAuditTimelineMapper) ProcessLogByGroup(
	ctx context.Context,
	l *log.Log,
	tracker *gcpcommon.GCPOperationTracker,
) (*khifilev6.TimelineChangeSet, *gcpcommon.GCPOperationTracker, error) {
	if tracker == nil {
		tracker = gcpcommon.NewGCPOperationTracker()
	}
	auditFieldSet, err := gcpcommon.ExtractGCPAuditLog(l.NodeReader)
	if err != nil {
		return nil, tracker, err
	}
	resourceFieldSet, err := composerapiaudit.ExtractComposerAuditLogResource(l.NodeReader)
	if err != nil {
		return nil, tracker, err
	}

	projectID := auditFieldSet.ProjectID
	if projectID == "" || projectID == "unknown" {
		projectID = resourceFieldSet.ProjectID
	}

	projectTimeline := gcpcommon.MustGCPProjectTimeline(ctx, projectID)
	envTimeline := gcpcommon.MustManagedAirflowEnvironmentTimeline(ctx, projectTimeline, resourceFieldSet.EnvironmentName)

	cs := khifilev6.NewTimelineChangeSet(l)

	methodNameParts := strings.Split(auditFieldSet.MethodName, ".")
	shortMethodName := methodNameParts[len(methodNameParts)-1]

	if auditFieldSet.ImmediateOperation() {
		cs.AddEvent(envTimeline)
		return cs, tracker, nil
	}

	operationTimeline := gcpcommon.MustGCPOperationTimeline(ctx, envTimeline, shortMethodName, auditFieldSet.OperationID)

	switch shortMethodName {
	case "CreateEnvironment":
		var bodyNode structured.Node
		if auditFieldSet.Request != nil {
			if subReader, err := auditFieldSet.Request.GetReader(pathEnvironment); err == nil {
				bodyNode = subReader.Node
			} else {
				bodyNode = auditFieldSet.Request.Node
			}
		}

		if auditFieldSet.Ending() && !tracker.HasStarted(auditFieldSet.OperationID) {
			cs.AddRevision(envTimeline, &khifilev6.StagingRevision{
				VerbType:     k8saudit.VerbCreate,
				StateType:    composercluster.RevisionStateManagedAirflowEnvironmentProvisioningLogNotFound,
				Principal:    auditFieldSet.PrincipalEmail,
				ChangedTime:  time.Unix(0, 0),
				ResourceBody: nil,
			})
			tracker.MarkResourceRevision(envTimeline)
		}

		var state *pb.RevisionState
		if auditFieldSet.Ending() {
			state = composercluster.RevisionStateManagedAirflowEnvironmentExisting
		} else {
			state = composercluster.RevisionStateManagedAirflowEnvironmentProvisioning
		}

		cs.AddRevision(envTimeline, &khifilev6.StagingRevision{
			VerbType:     k8saudit.VerbCreate,
			StateType:    state,
			Principal:    auditFieldSet.PrincipalEmail,
			ChangedTime:  l.Timestamp,
			ResourceBody: bodyNode,
		})
		tracker.MarkResourceRevision(envTimeline)

	case "DeleteEnvironment":
		if !auditFieldSet.Ending() && !tracker.HasResourceRevision(envTimeline) {
			cs.AddRevision(envTimeline, &khifilev6.StagingRevision{
				VerbType:     k8saudit.VerbCreate,
				StateType:    composercluster.RevisionStateManagedAirflowEnvironmentExistingLogNotFound,
				Principal:    auditFieldSet.PrincipalEmail,
				ChangedTime:  time.Unix(0, 0),
				ResourceBody: nil,
			})
			tracker.MarkResourceRevision(envTimeline)
		}

		if auditFieldSet.Ending() && !tracker.HasStarted(auditFieldSet.OperationID) {
			cs.AddRevision(envTimeline, &khifilev6.StagingRevision{
				VerbType:     k8saudit.VerbDelete,
				StateType:    composercluster.RevisionManagedAirflowEnvironmentDeletingLogNotFound,
				Principal:    auditFieldSet.PrincipalEmail,
				ChangedTime:  time.Unix(0, 0),
				ResourceBody: nil,
			})
			tracker.MarkResourceRevision(envTimeline)
		}

		var state *pb.RevisionState
		if auditFieldSet.Ending() {
			state = composercluster.RevisionStateManagedAirflowEnvironmentDeleted
		} else {
			state = composercluster.RevisionStateManagedAirflowEnvironmentDeleting
		}

		cs.AddRevision(envTimeline, &khifilev6.StagingRevision{
			VerbType:     k8saudit.VerbDelete,
			StateType:    state,
			Principal:    auditFieldSet.PrincipalEmail,
			ChangedTime:  l.Timestamp,
			ResourceBody: nil,
		})
		tracker.MarkResourceRevision(envTimeline)
	}

	tracker.ProcessOperationLog(ctx, cs, operationTimeline, &auditFieldSet, l.Timestamp)

	return cs, tracker, nil
}
