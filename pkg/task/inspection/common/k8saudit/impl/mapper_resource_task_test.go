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

package k8saudit_impl

import (
	"context"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

type revisionSummary struct {
	changedTime time.Time
	verbID      uint32
	stateID     uint32
}

type timelineSummary struct {
	eventCount int
	revisions  []revisionSummary
}

type interactiveSessionTaskOutcome struct {
	subresource timelineSummary
	sessionOne  timelineSummary
	sessionTwo  timelineSummary
	binding     timelineSummary
}

func TestResourceRevisionLogToTimelineMapperTask(t *testing.T) {
	ctx := inspectiontest.WithDefaultTestInspectionTaskContext(context.Background())
	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)

	testTime := time.Date(2023, 10, 26, 10, 0, 0, 0, time.UTC)
	logObj := testlog.NewMockLog(
		testTime,
		k8saudit.K8sAuditLogFieldSet{
			Principal:    "admin",
			APIVersion:   "core/v1",
			PluralKind:   "pods",
			ResourceName: "pod-1",
			Namespace:    "default",
			ClusterName:  "k8s",
			Verb:         k8saudit.VerbCreate,
		},
	)

	severityID := uint32(1)
	logTypeID := uint32(2)
	_ = builder.LogAccumulator.AddLog(&khifilev6.StagingLog{
		Log:       logObj,
		Summary:   "create pod-1",
		Timestamp: testTime,
		Severity:  &pb.Severity{Id: &severityID},
		LogType:   &pb.LogType{Id: &logTypeID},
	})

	bodyNode, err := structured.FromYAML("metadata:\n  uid: \"uid-1\"\n")
	if err != nil {
		t.Fatalf("failed to parse YAML: %v", err)
	}
	resIdentity := &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "pod",
		Namespace:  "default",
		Name:       "pod-1",
	}
	groupedLogs := k8saudit.ResourceManifestLogGroupMap{
		resIdentity.String(): &k8saudit.ResourceManifestLogGroup{
			Resource: resIdentity,
			Logs: []*k8saudit.ResourceManifestLog{
				{
					Log:                logObj,
					ResourceBodyReader: structured.NewNodeReader(bodyNode),
				},
			},
		},
	}

	_, _, err = inspectiontest.Run(
		t,
		ctx,
		resourceRevisionLogToTimelineMapperTask,
		inspectioncore.TaskModeRun,
		map[string]any{},
		tasktest.Given(k8saudit.ResourceLifetimeTrackerTaskID.Ref(), groupedLogs),
		tasktest.Given(k8saudit.InitialResourceStateProviderRef, newTestInitialResourceStateProvider(t, "")),
	)
	if err != nil {
		t.Fatalf("Run() failed: %v", err)
	}

	cluster := builder.TimelineAccumulator.GetPath(nil, khifilev6.PathSegment{Name: "k8s", Type: inspectioncore.TimelineTypeK8sCluster})
	api := builder.TimelineAccumulator.GetPath(cluster, khifilev6.PathSegment{Name: "core/v1", Type: inspectioncore.TimelineTypeAPIVersion})
	kind := builder.TimelineAccumulator.GetPath(api, khifilev6.PathSegment{Name: "pod", Type: inspectioncore.TimelineTypeKind})
	ns := builder.TimelineAccumulator.GetPath(kind, khifilev6.PathSegment{Name: "default", Type: inspectioncore.TimelineTypeNamespace})
	wantPath := builder.TimelineAccumulator.GetPath(ns, khifilev6.PathSegment{Name: "pod-1", Type: inspectioncore.TimelineTypeResource})

	protoItems := builder.TimelineAccumulator.GetBuilder(wantPath).ToProto()
	if protoItems == nil || len(protoItems.GetRevisions()) != 1 {
		t.Fatalf("got revisions = %v, want 1 revision on %v", protoItems.GetRevisions(), wantPath)
	}
}

// TestResourceRevisionLogToTimelineMapperTask_InteractivePodSessions verifies child session lanes, overlapping sessions, and parent-pod deletion isolation.
func TestResourceRevisionLogToTimelineMapperTask_InteractivePodSessions(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	t1 := time.Date(2026, 1, 2, 10, 0, 1, 0, time.UTC)
	t2 := time.Date(2026, 1, 2, 10, 0, 2, 0, time.UTC)
	t3 := time.Date(2026, 1, 2, 10, 0, 3, 0, time.UTC)
	t4 := time.Date(2026, 1, 2, 10, 0, 4, 0, time.UTC)
	t5 := time.Date(2026, 1, 2, 10, 0, 5, 0, time.UTC)

	podCreateNode, err := structured.FromYAML(`metadata:
  uid: "uid-1"`)
	if err != nil {
		t.Fatalf("failed to parse pod create YAML: %v", err)
	}
	podDeleteNode, err := structured.FromYAML(`metadata:
  uid: "uid-1"
  deletionGracePeriodSeconds: 0`)
	if err != nil {
		t.Fatalf("failed to parse pod delete YAML: %v", err)
	}
	bindingNode, err := structured.FromYAML(`target:
  name: "test-node"`)
	if err != nil {
		t.Fatalf("failed to parse binding YAML: %v", err)
	}

	want := interactiveSessionTaskOutcome{
		subresource: timelineSummary{},
		sessionOne: timelineSummary{
			revisions: []revisionSummary{
				{changedTime: t1, verbID: k8saudit.VerbGet.GetId(), stateID: k8saudit.RevisionStateK8sSessionStarted.GetId()},
				{changedTime: t3, verbID: k8saudit.VerbSessionFinish.GetId(), stateID: k8saudit.RevisionStateK8sSessionFinished.GetId()},
			},
		},
		sessionTwo: timelineSummary{
			revisions: []revisionSummary{
				{changedTime: t2, verbID: k8saudit.VerbCreate.GetId(), stateID: k8saudit.RevisionStateK8sSessionStarted.GetId()},
				{changedTime: t4, verbID: k8saudit.VerbSessionFinish.GetId(), stateID: k8saudit.RevisionStateK8sSessionFinished.GetId()},
			},
		},
		binding: timelineSummary{
			revisions: []revisionSummary{
				{changedTime: t0, verbID: k8saudit.VerbCreate.GetId(), stateID: k8saudit.RevisionStateK8sResourceExisting.GetId()},
				{changedTime: t5, verbID: k8saudit.VerbDelete.GetId(), stateID: k8saudit.RevisionStateK8sResourceDeleted.GetId()},
			},
		},
	}

	testCases := []struct {
		name        string
		subresource string
	}{
		// Routes overlapping exec sessions to child lanes and ignores parent pod deletion while deleting binding.
		{name: "exec", subresource: "exec"},
		// Routes overlapping attach sessions to child lanes and ignores parent pod deletion while deleting binding.
		{name: "attach", subresource: "attach"},
		// Routes overlapping portforward sessions to child lanes and ignores parent pod deletion while deleting binding.
		{name: "portforward", subresource: "portforward"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			builder := khictx.MustGetValue(ctx, inspectioncore.Builder)

			podID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "pod", Namespace: "default", Name: "test-pod"}
			interactiveID := podID.SubresourceIdentity(tc.subresource)
			bindingID := podID.SubresourceIdentity("binding")

			podCreateLog := addMockAuditLog(t, builder, t0, "create pod", k8saudit.K8sAuditLogFieldSet{
				Principal: "test-user@example.com", APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "test-pod", ClusterName: "test-cluster", Verb: k8saudit.VerbCreate,
			})
			podDeleteLog := addMockAuditLog(t, builder, t5, "delete pod", k8saudit.K8sAuditLogFieldSet{
				Principal: "test-user@example.com", APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "test-pod", ClusterName: "test-cluster", Verb: k8saudit.VerbDelete,
			})
			bindingCreateLog := addMockAuditLog(t, builder, t0, "create binding", k8saudit.K8sAuditLogFieldSet{
				Principal: "test-user@example.com", APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "test-pod", SubresourceName: "binding", ClusterName: "test-cluster", Verb: k8saudit.VerbCreate,
			})
			op1StartLog := addMockAuditLog(t, builder, t1, "start op-1", k8saudit.K8sAuditLogFieldSet{
				OperationID: "session-op-1", IsFirst: true, Principal: "test-user@example.com", APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "test-pod", SubresourceName: tc.subresource, ClusterName: "test-cluster", Verb: k8saudit.VerbGet,
			})
			op2StartLog := addMockAuditLog(t, builder, t2, "start op-2", k8saudit.K8sAuditLogFieldSet{
				OperationID: "session-op-2", IsFirst: true, Principal: "test-user@example.com", APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "test-pod", SubresourceName: tc.subresource, ClusterName: "test-cluster", Verb: k8saudit.VerbCreate,
			})
			op1EndLog := addMockAuditLog(t, builder, t3, "end op-1", k8saudit.K8sAuditLogFieldSet{
				OperationID: "session-op-1", IsLast: true, Principal: "test-user@example.com", APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "test-pod", SubresourceName: tc.subresource, ClusterName: "test-cluster", Verb: k8saudit.VerbGet,
			})
			op2EndLog := addMockAuditLog(t, builder, t4, "end op-2", k8saudit.K8sAuditLogFieldSet{
				OperationID: "session-op-2", IsLast: true, Principal: "test-user@example.com", APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "test-pod", SubresourceName: tc.subresource, ClusterName: "test-cluster", Verb: k8saudit.VerbCreate,
			})

			groupedLogs := k8saudit.ResourceManifestLogGroupMap{
				podID.String(): {
					Resource: podID,
					Logs: []*k8saudit.ResourceManifestLog{
						{Log: podCreateLog, ResourceBodyReader: structured.NewNodeReader(podCreateNode), ResourceCreated: true},
						{Log: podDeleteLog, ResourceBodyReader: structured.NewNodeReader(podDeleteNode), ResourceDeleted: true},
					},
				},
				bindingID.String(): {
					Resource: bindingID,
					Logs: []*k8saudit.ResourceManifestLog{
						{Log: bindingCreateLog, ResourceBodyReader: structured.NewNodeReader(bindingNode), ResourceCreated: true},
					},
				},
				interactiveID.String(): {
					Resource: interactiveID,
					Logs: []*k8saudit.ResourceManifestLog{
						{Log: op1StartLog, ResourceCreated: true},
						{Log: op2StartLog},
						{Log: op1EndLog},
						{Log: op2EndLog},
					},
				},
			}

			_, _, err := inspectiontest.Run(
				t,
				ctx,
				resourceRevisionLogToTimelineMapperTask,
				inspectioncore.TaskModeRun,
				map[string]any{},
				tasktest.Given(k8saudit.ResourceLifetimeTrackerTaskID.Ref(), groupedLogs),
				tasktest.Given(k8saudit.InitialResourceStateProviderRef, newTestInitialResourceStateProvider(t, "")),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() failed: %v", err)
			}

			subresourcePath := MustResolveTimelinePath(ctx, "test-cluster", interactiveID)
			bindingPath := MustResolveTimelinePath(ctx, "test-cluster", bindingID)
			got := interactiveSessionTaskOutcome{
				subresource: readTimelineSummary(builder, subresourcePath),
				sessionOne:  readTimelineSummary(builder, builder.TimelineAccumulator.GetPath(subresourcePath, khifilev6.PathSegment{Name: "session-op-1", Type: k8saudit.TimelineTypeSession})),
				sessionTwo:  readTimelineSummary(builder, builder.TimelineAccumulator.GetPath(subresourcePath, khifilev6.PathSegment{Name: "session-op-2", Type: k8saudit.TimelineTypeSession})),
				binding:     readTimelineSummary(builder, bindingPath),
			}
			opts := cmp.AllowUnexported(interactiveSessionTaskOutcome{}, timelineSummary{}, revisionSummary{})
			if diff := cmp.Diff(want, got, opts); diff != "" {
				t.Errorf("interactive session timelines mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestResourceRevisionLogToTimelineMapperTask_DirectParentDeleteIgnoredForInteractiveSubresource verifies that direct parent-deletion source events do not emit revisions on interactive pod subresources.
func TestResourceRevisionLogToTimelineMapperTask_DirectParentDeleteIgnoredForInteractiveSubresource(t *testing.T) {
	ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	deleteTime := time.Date(2026, 1, 2, 10, 0, 5, 0, time.UTC)
	podID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "pod", Namespace: "default", Name: "test-pod"}
	execID := podID.SubresourceIdentity("exec")
	deleteLog := testlog.NewMockLog(deleteTime, k8saudit.K8sAuditLogFieldSet{
		Principal: "test-user@example.com", APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "test-pod", ClusterName: "test-cluster", Verb: k8saudit.VerbDelete,
	})
	setting := &resourceRevisionLogToTimelineMapperTaskSetting{}
	event := k8saudit.MultiGroupLogEvent{
		Log:              deleteLog,
		GroupRole:        "source",
		ResourceIdentity: podID,
		EventType:        k8saudit.ChangeEventTypeDeletion,
		GroupSet: k8saudit.RelatedGroupSet{
			Roles: map[string]*k8saudit.ResourceManifestLogGroup{
				"source": {Resource: podID, Logs: []*k8saudit.ResourceManifestLog{{Log: deleteLog}}},
				"target": {Resource: execID},
			},
		},
	}

	cs, _ := setting.processLog(ctx, event, nil, newTestInitialResourceStateProvider(t, ""))

	if !cs.IsEmpty() {
		t.Errorf("processLog() emitted events=%d revisions=%d for interactive subresource parent delete, want empty changeset", len(cs.Events), len(cs.Revisions))
	}
}

// TestResourceRevisionLogToTimelineMapperTask_NonInteractiveGetEmitsEvent verifies that VerbGet on a non-interactive resource records a single point event with zero revisions.
func TestResourceRevisionLogToTimelineMapperTask_NonInteractiveGetEmitsEvent(t *testing.T) {
	ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	eventTime := time.Date(2026, 1, 2, 10, 0, 1, 0, time.UTC)
	podID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "pod", Namespace: "default", Name: "test-pod"}
	getLog := addMockAuditLog(t, builder, eventTime, "get pod", k8saudit.K8sAuditLogFieldSet{
		Principal: "test-user@example.com", APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "test-pod", ClusterName: "test-cluster", Verb: k8saudit.VerbGet,
	})
	groupedLogs := k8saudit.ResourceManifestLogGroupMap{
		podID.String(): {
			Resource: podID,
			Logs:     []*k8saudit.ResourceManifestLog{{Log: getLog, ResourceCreated: true}},
		},
	}

	_, _, err := inspectiontest.Run(
		t,
		ctx,
		resourceRevisionLogToTimelineMapperTask,
		inspectioncore.TaskModeRun,
		map[string]any{},
		tasktest.Given(k8saudit.ResourceLifetimeTrackerTaskID.Ref(), groupedLogs),
		tasktest.Given(k8saudit.InitialResourceStateProviderRef, newTestInitialResourceStateProvider(t, "")),
	)
	if err != nil {
		t.Fatalf("inspectiontest.Run() failed: %v", err)
	}

	got := readTimelineSummary(builder, MustResolveTimelinePath(ctx, "test-cluster", podID))
	want := timelineSummary{eventCount: 1}
	if diff := cmp.Diff(want, got, cmp.AllowUnexported(timelineSummary{}, revisionSummary{})); diff != "" {
		t.Errorf("non-interactive VerbGet timeline mismatch (-want +got):\n%s", diff)
	}
}

func addMockAuditLog(t *testing.T, builder *khifilev6.Builder, timestamp time.Time, summary string, fieldSet k8saudit.K8sAuditLogFieldSet) *log.Log {
	t.Helper()
	logObj := testlog.NewMockLog(timestamp, fieldSet)
	severityID := uint32(1)
	logTypeID := uint32(2)
	if err := builder.LogAccumulator.AddLog(&khifilev6.StagingLog{
		Log:       logObj,
		Summary:   summary,
		Timestamp: timestamp,
		Severity:  &pb.Severity{Id: &severityID},
		LogType:   &pb.LogType{Id: &logTypeID},
	}); err != nil {
		t.Fatalf("failed to add mock log %q: %v", summary, err)
	}
	return logObj
}

func readTimelineSummary(builder *khifilev6.Builder, path *khifilev6.TimelinePath) timelineSummary {
	protoItems := builder.TimelineAccumulator.GetBuilder(path).ToProto()
	if protoItems == nil {
		return timelineSummary{}
	}
	var revisions []revisionSummary
	for _, rev := range protoItems.GetRevisions() {
		revisions = append(revisions, revisionSummary{
			changedTime: rev.GetChangedTime().AsTime(),
			verbID:      rev.GetVerbType(),
			stateID:     rev.GetStateType(),
		})
	}
	return timelineSummary{
		eventCount: len(protoItems.GetEvents()),
		revisions:  revisions,
	}
}
