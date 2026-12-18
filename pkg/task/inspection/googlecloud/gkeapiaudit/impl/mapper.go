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

package gkeapiaudit_impl

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gkeapiaudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var (
	pathUpdate   = structured.CompileFieldPath("update")
	pathCluster  = structured.CompileFieldPath("cluster")
	pathNodePool = structured.CompileFieldPath("nodePool")

	clusterUpdateCandidatePaths  = []structured.FieldPath{pathUpdate, pathCluster}
	nodePoolUpdateCandidatePaths = []structured.FieldPath{pathUpdate, pathNodePool}
)

// logIngesterTask is a task that serializes GKE audit logs for storage in the history builder.
var logIngesterTask = gcpcommon.DefineGCPOperationLogIngesterTask(
	gkeapiaudit.LogIngesterTaskID,
	gkeapiaudit.ListLogEntriesTaskID.Ref(),
	gkeapiaudit.LogTypeGkeAudit,
)

// logGrouperTask is a task that groups GKE audit logs by GKE cluster or nodepool name.
var logGrouperTask = inspectiontaskbase.DefineLogGrouperTask(gkeapiaudit.LogGrouperTaskID, gkeapiaudit.ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogGrouperFunc {
		return func(ctx context.Context, l *log.Log) string {
			resourceFieldSet, err := gkeapiaudit.ExtractGKEAuditLogResource(l.NodeReader)
			if err != nil {
				return ""
			}
			if resourceFieldSet.IsCluster() {
				return fmt.Sprintf("cluster/%s", resourceFieldSet.ClusterName)
			}
			return fmt.Sprintf("nodepool/%s/%s", resourceFieldSet.ClusterName, resourceFieldSet.NodepoolName)
		}
	},
)

// logToTimelineMapperTask is a task that maps GKE audit logs to timeline elements.
var logToTimelineMapperTask = inspectiontaskbase.DefineLogToTimelineMapperTask(gkeapiaudit.LogToTimelineMapperTaskID,
	inspectiontaskbase.TimelineMapperInputs{
		LogIngester: gkeapiaudit.LogIngesterTaskID.Ref(),
		GroupedLogs: gkeapiaudit.LogGrouperTaskID.Ref(),
	},
	func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[*gcpcommon.GCPOperationTracker] {
		return &gkeAuditTimelineMapper{initialStateProvider: coretask.Use(b, gkeapiaudit.InitialResourceStateProviderRef)}
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "GKE Audit Logs",
		Description:    "Cluster and node pool creation, upgrade, and deletion events from the GKE API.",
		Order:          5000,
		DefaultEnabled: true,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainControlPlaneAndLifecycle,
			gcpcommon.SourceCloudLogging,
			inspectioncore.CostLight,
		},
	}),
)

var _ inspectiontaskbase.TimelineMapper[*gcpcommon.GCPOperationTracker] = (*gkeAuditTimelineMapper)(nil)

// gkeAuditTimelineMapper maps GKE audit logs to the timelines of clusters and node pools.
type gkeAuditTimelineMapper struct {
	inspectiontaskbase.SinglePassMapperBase[*gcpcommon.GCPOperationTracker]
	initialStateProvider coretask.Input[gkeapiaudit.InitialResourceStateProvider]
}

// ProcessLogByGroup implements inspectiontaskbase.TimelineMapper.
func (m *gkeAuditTimelineMapper) ProcessLogByGroup(ctx context.Context, l *log.Log, tracker *gcpcommon.GCPOperationTracker) (*khifilev6.TimelineChangeSet, *gcpcommon.GCPOperationTracker, error) {
	return mapGKEAuditLog(ctx, l, tracker, m.initialStateProvider.Get(ctx))
}

// mapGKEAuditLog maps a GKE audit log resource update to timeline events and revisions. It takes the initial state provider as a value so that tests can call it without running the task.
func mapGKEAuditLog(ctx context.Context, l *log.Log, tracker *gcpcommon.GCPOperationTracker, initialStateProvider gkeapiaudit.InitialResourceStateProvider) (*khifilev6.TimelineChangeSet, *gcpcommon.GCPOperationTracker, error) {
	if tracker == nil {
		tracker = gcpcommon.NewGCPOperationTracker()
	}
	auditFieldSet, err := gcpcommon.ExtractGCPAuditLog(l.NodeReader)
	if err != nil {
		return nil, tracker, err
	}
	resourceFieldSet, err := gkeapiaudit.ExtractGKEAuditLogResource(l.NodeReader)
	if err != nil {
		return nil, tracker, err
	}

	projectTimeline := gcpcommon.MustGCPProjectTimeline(ctx, auditFieldSet.ProjectID)
	clusterTimeline := gcpcommon.MustGKEClusterTimeline(ctx, projectTimeline, resourceFieldSet.ClusterName)

	var targetTimeline *khifilev6.TimelinePath
	if resourceFieldSet.IsCluster() {
		targetTimeline = clusterTimeline
	} else {
		targetTimeline = gcpcommon.MustGKENodePoolTimeline(ctx, clusterTimeline, resourceFieldSet.NodepoolName)
	}

	var initialState *gkeapiaudit.InitialResourceState
	var hasInitialState bool
	if resourceFieldSet.IsCluster() {
		initialState, hasInitialState = initialStateProvider.ClusterInitialState(resourceFieldSet.ClusterName)
	} else {
		initialState, hasInitialState = initialStateProvider.NodePoolInitialState(resourceFieldSet.ClusterName, resourceFieldSet.NodepoolName)
	}

	cs := khifilev6.NewTimelineChangeSet(l)

	methodNameParts := strings.Split(auditFieldSet.MethodName, ".")
	shortMethodName := methodNameParts[len(methodNameParts)-1]

	operationTimeline := gcpcommon.MustGCPOperationTimeline(ctx, targetTimeline, shortMethodName, auditFieldSet.OperationID)

	isCreate := strings.HasPrefix(shortMethodName, "Create") || strings.HasPrefix(shortMethodName, "Enroll")
	isDelete := strings.HasPrefix(shortMethodName, "Delete") || strings.HasPrefix(shortMethodName, "Unenroll")

	if hasInitialState && !tracker.HasResourceRevision(targetTimeline) {
		tracker.MarkResourceRevision(targetTimeline)
	}

	if !isCreate && !isDelete && !auditFieldSet.ImmediateOperation() {
		processUpdateOperationLog(ctx, cs, tracker, targetTimeline, operationTimeline, &auditFieldSet, l.Timestamp, resourceFieldSet.IsCluster(), initialState)
	} else {
		gcpcommon.ProcessGCPClusterNodepoolOperationLog(ctx, cs, tracker, targetTimeline, operationTimeline, &auditFieldSet, l.Timestamp, shortMethodName, resourceFieldSet.IsCluster())
		if isCreate && auditFieldSet.Request != nil {
			resourceBodyField := pathNodePool
			if resourceFieldSet.IsCluster() {
				resourceBodyField = pathCluster
			}
			if subReader, err := auditFieldSet.Request.GetReader(resourceBodyField); err == nil {
				tracker.SetCurrentManifest(subReader.Node)
			}
		} else if isDelete && auditFieldSet.Ending() {
			tracker.SetCurrentManifest(nil)
		}
	}

	return cs, tracker, nil
}

// processUpdateOperationLog handles non-create, non-delete asynchronous operations on clusters and node pools.
// It stages a dummy LogNotFound revision at Unix time 0 if the resource was not observed beforehand and has no CAI snapshot,
// and stages a VerbUpdate revision with merged manifests upon operation completion.
func processUpdateOperationLog(
	ctx context.Context,
	cs *khifilev6.TimelineChangeSet,
	tracker *gcpcommon.GCPOperationTracker,
	targetTimeline *khifilev6.TimelinePath,
	operationTimeline *khifilev6.TimelinePath,
	audit *gcpcommon.GCPAuditLogFieldSet,
	logTimestamp time.Time,
	isCluster bool,
	initialState *gkeapiaudit.InitialResourceState,
) {
	hasInitialState := initialState != nil && initialState.ResourceBody != nil
	if tracker.CurrentManifest() == nil && hasInitialState {
		tracker.SetCurrentManifest(initialState.ResourceBody)
	}

	if !tracker.HasResourceRevision(targetTimeline) {
		var stateNotFound *pb.RevisionState
		if isCluster {
			stateNotFound = k8saudit.RevisionStateK8sClusterExistingLogNotFound
		} else {
			stateNotFound = k8saudit.RevisionStateK8sNodepoolExistingLogNotFound
		}
		cs.AddRevision(targetTimeline, &khifilev6.StagingRevision{
			VerbType:     k8saudit.VerbCreate,
			StateType:    stateNotFound,
			Principal:    audit.PrincipalEmail,
			ChangedTime:  time.Unix(0, 0),
			ResourceBody: nil,
		})
		tracker.MarkResourceRevision(targetTimeline)
	}

	if audit.Ending() && audit.Status <= 0 {
		var state *pb.RevisionState
		if isCluster {
			state = k8saudit.RevisionStateK8sClusterExisting
		} else {
			state = k8saudit.RevisionStateK8sNodepoolExisting
		}

		var patchNode structured.Node
		if audit.Request != nil {
			candidatePaths := nodePoolUpdateCandidatePaths
			if isCluster {
				candidatePaths = clusterUpdateCandidatePaths
			}
			for _, fieldPath := range candidatePaths {
				if reader, err := audit.Request.GetReader(fieldPath); err == nil && reader.Node != nil {
					patchNode = reader.Node
					break
				}
			}
			if patchNode == nil {
				patchNode = audit.Request.Node
			}
		}

		var bodyNode structured.Node
		if base := tracker.CurrentManifest(); base != nil && patchNode != nil {
			merged, err := structured.MergeNode(base, patchNode, structured.MergeConfiguration{
				MergeMapOrderStrategy: &structured.DefaultMergeMapOrderStrategy{},
			})
			if err == nil && merged != nil {
				bodyNode = merged
			} else {
				bodyNode = patchNode
			}
		} else if patchNode != nil {
			bodyNode = patchNode
		} else {
			bodyNode = tracker.CurrentManifest()
		}
		tracker.SetCurrentManifest(bodyNode)

		cs.AddRevision(targetTimeline, &khifilev6.StagingRevision{
			VerbType:     k8saudit.VerbUpdate,
			StateType:    state,
			Principal:    audit.PrincipalEmail,
			ChangedTime:  logTimestamp,
			ResourceBody: bodyNode,
		})
		tracker.MarkResourceRevision(targetTimeline)
	}

	tracker.ProcessOperationLog(ctx, cs, operationTimeline, audit, logTimestamp)
}
