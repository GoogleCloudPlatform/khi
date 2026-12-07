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
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

type sessionStepInput struct {
	fieldSet  k8saudit.K8sAuditLogFieldSet
	timestamp time.Time
}

type sessionTrackerOutcome struct {
	subresourceEventCount int
	revisionsByPath       map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision
	startedOperations     map[string]struct{}
}

// TestInteractiveSessionTracker_RecordLog verifies session span revisions, inferred starts, and point-event fallbacks.
func TestInteractiveSessionTracker_RecordLog(t *testing.T) {
	t1 := time.Date(2026, 1, 2, 10, 0, 1, 0, time.UTC)
	t2 := time.Date(2026, 1, 2, 10, 0, 2, 0, time.UTC)
	t3 := time.Date(2026, 1, 2, 10, 0, 3, 0, time.UTC)
	t4 := time.Date(2026, 1, 2, 10, 0, 4, 0, time.UTC)
	epoch := time.Unix(0, 0)

	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	cluster := builder.TimelineAccumulator.GetPath(nil, khifilev6.PathSegment{Name: "test-cluster", Type: inspectioncore.TimelineTypeK8sCluster})
	api := builder.TimelineAccumulator.GetPath(cluster, khifilev6.PathSegment{Name: "core/v1", Type: inspectioncore.TimelineTypeAPIVersion})
	kind := builder.TimelineAccumulator.GetPath(api, khifilev6.PathSegment{Name: "pod", Type: inspectioncore.TimelineTypeKind})
	ns := builder.TimelineAccumulator.GetPath(kind, khifilev6.PathSegment{Name: "default", Type: inspectioncore.TimelineTypeNamespace})
	podPath := builder.TimelineAccumulator.GetPath(ns, khifilev6.PathSegment{Name: "test-pod", Type: inspectioncore.TimelineTypeResource})
	subresourcePath := builder.TimelineAccumulator.GetPath(podPath, khifilev6.PathSegment{Name: "exec", Type: inspectioncore.TimelineTypeSubresource})
	op1Path := builder.TimelineAccumulator.GetPath(subresourcePath, khifilev6.PathSegment{Name: "session-op-1", Type: k8saudit.TimelineTypeSession})
	op2Path := builder.TimelineAccumulator.GetPath(subresourcePath, khifilev6.PathSegment{Name: "session-op-2", Type: k8saudit.TimelineTypeSession})

	requestNode, err := structured.FromYAML(`command: ["sh"]`)
	if err != nil {
		t.Fatalf("failed to parse request YAML: %v", err)
	}
	requestReader := structured.NewNodeReader(requestNode)

	testCases := []struct {
		name  string
		steps []sessionStepInput
		want  sessionTrackerOutcome
	}{
		// Records a paired WebSocket VerbGet session as active then finished on its child session lane.
		{
			name: "paired VerbGet span",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsFirst: true, Verb: k8saudit.VerbGet, Principal: "test-user@example.com"},
				},
				{
					timestamp: t2,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsLast: true, Verb: k8saudit.VerbGet, Principal: "test-user@example.com"},
				},
			},
			want: sessionTrackerOutcome{
				revisionsByPath: map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{
					op1Path: {
						{ChangedTime: t1, Principal: "test-user@example.com", VerbType: k8saudit.VerbGet, StateType: k8saudit.RevisionStateK8sSessionStarted},
						{ChangedTime: t2, Principal: "test-user@example.com", VerbType: k8saudit.VerbSessionFinish, StateType: k8saudit.RevisionStateK8sSessionFinished},
					},
				},
				startedOperations: map[string]struct{}{"session-op-1": {}},
			},
		},
		// Records a paired SPDY VerbCreate session preserving VerbCreate on the starting revision.
		{
			name: "paired VerbCreate span",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsFirst: true, Verb: k8saudit.VerbCreate, Principal: "alice"},
				},
				{
					timestamp: t2,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsLast: true, Verb: k8saudit.VerbCreate, Principal: "alice"},
				},
			},
			want: sessionTrackerOutcome{
				revisionsByPath: map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{
					op1Path: {
						{ChangedTime: t1, Principal: "alice", VerbType: k8saudit.VerbCreate, StateType: k8saudit.RevisionStateK8sSessionStarted},
						{ChangedTime: t2, Principal: "alice", VerbType: k8saudit.VerbSessionFinish, StateType: k8saudit.RevisionStateK8sSessionFinished},
					},
				},
				startedOperations: map[string]struct{}{"session-op-1": {}},
			},
		},
		// Tracks overlapping sessions with distinct operation IDs independently on separate child lanes.
		{
			name: "concurrent overlapping operation IDs",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsFirst: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
				{
					timestamp: t2,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-2", IsFirst: true, Verb: k8saudit.VerbCreate, Principal: "bob"},
				},
				{
					timestamp: t3,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsLast: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
				{
					timestamp: t4,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-2", IsLast: true, Verb: k8saudit.VerbCreate, Principal: "bob"},
				},
			},
			want: sessionTrackerOutcome{
				revisionsByPath: map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{
					op1Path: {
						{ChangedTime: t1, Principal: "alice", VerbType: k8saudit.VerbGet, StateType: k8saudit.RevisionStateK8sSessionStarted},
						{ChangedTime: t3, Principal: "alice", VerbType: k8saudit.VerbSessionFinish, StateType: k8saudit.RevisionStateK8sSessionFinished},
					},
					op2Path: {
						{ChangedTime: t2, Principal: "bob", VerbType: k8saudit.VerbCreate, StateType: k8saudit.RevisionStateK8sSessionStarted},
						{ChangedTime: t4, Principal: "bob", VerbType: k8saudit.VerbSessionFinish, StateType: k8saudit.RevisionStateK8sSessionFinished},
					},
				},
				startedOperations: map[string]struct{}{"session-op-1": {}, "session-op-2": {}},
			},
		},
		// Leaves an unmatched starting entry as a single open-ended active session revision.
		{
			name: "first-only open-ended span",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsFirst: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
			},
			want: sessionTrackerOutcome{
				revisionsByPath: map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{
					op1Path: {
						{ChangedTime: t1, Principal: "alice", VerbType: k8saudit.VerbGet, StateType: k8saudit.RevisionStateK8sSessionStarted},
					},
				},
				startedOperations: map[string]struct{}{"session-op-1": {}},
			},
		},
		// Prepends a synthetic epoch-zero start-not-found revision with nil body before an unseen ending entry.
		{
			name: "last-only prepends epoch-zero revision",
			steps: []sessionStepInput{
				{
					timestamp: t2,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsLast: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
			},
			want: sessionTrackerOutcome{
				revisionsByPath: map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{
					op1Path: {
						{ChangedTime: epoch, ResourceBody: nil, Principal: "alice", VerbType: k8saudit.VerbGet, StateType: k8saudit.RevisionStateK8sSessionStartedLogNotFound},
						{ChangedTime: t2, Principal: "alice", VerbType: k8saudit.VerbSessionFinish, StateType: k8saudit.RevisionStateK8sSessionFinished},
					},
				},
				startedOperations: map[string]struct{}{"session-op-1": {}},
			},
		},
		// Emits only one inferred epoch-zero revision when multiple closing logs share an unseen operation ID.
		{
			name: "duplicate last without start emits single epoch-zero revision",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsLast: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
				{
					timestamp: t2,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsLast: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
			},
			want: sessionTrackerOutcome{
				revisionsByPath: map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{
					op1Path: {
						{ChangedTime: epoch, ResourceBody: nil, Principal: "alice", VerbType: k8saudit.VerbGet, StateType: k8saudit.RevisionStateK8sSessionStartedLogNotFound},
						{ChangedTime: t1, Principal: "alice", VerbType: k8saudit.VerbSessionFinish, StateType: k8saudit.RevisionStateK8sSessionFinished},
						{ChangedTime: t2, Principal: "alice", VerbType: k8saudit.VerbSessionFinish, StateType: k8saudit.RevisionStateK8sSessionFinished},
					},
				},
				startedOperations: map[string]struct{}{"session-op-1": {}},
			},
		},
		// Keeps completed operation IDs tracked so a duplicate closing log after a start emits no epoch-zero revision.
		{
			name: "duplicate last after start emits no epoch-zero revision",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsFirst: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
				{
					timestamp: t2,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsLast: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
				{
					timestamp: t3,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsLast: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
			},
			want: sessionTrackerOutcome{
				revisionsByPath: map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{
					op1Path: {
						{ChangedTime: t1, Principal: "alice", VerbType: k8saudit.VerbGet, StateType: k8saudit.RevisionStateK8sSessionStarted},
						{ChangedTime: t2, Principal: "alice", VerbType: k8saudit.VerbSessionFinish, StateType: k8saudit.RevisionStateK8sSessionFinished},
						{ChangedTime: t3, Principal: "alice", VerbType: k8saudit.VerbSessionFinish, StateType: k8saudit.RevisionStateK8sSessionFinished},
					},
				},
				startedOperations: map[string]struct{}{"session-op-1": {}},
			},
		},
		// Stages a point event on the subresource lane when both IsFirst and IsLast are true.
		{
			name: "immediate first and last emits point event",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsFirst: true, IsLast: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
			},
			want: sessionTrackerOutcome{
				subresourceEventCount: 1,
				revisionsByPath:       map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{},
				startedOperations:     map[string]struct{}{},
			},
		},
		// Stages a point event on the subresource lane when neither IsFirst nor IsLast is set.
		{
			name: "immediate neither first nor last emits point event",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", Verb: k8saudit.VerbGet, Principal: "alice"},
				},
			},
			want: sessionTrackerOutcome{
				subresourceEventCount: 1,
				revisionsByPath:       map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{},
				startedOperations:     map[string]struct{}{},
			},
		},
		// Stages a point event on the subresource lane without mutating tracker state when OperationID is empty.
		{
			name: "empty operation ID emits point event",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "", IsFirst: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
			},
			want: sessionTrackerOutcome{
				subresourceEventCount: 1,
				revisionsByPath:       map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{},
				startedOperations:     map[string]struct{}{},
			},
		},
		// Stages a point event on the subresource lane without mutating tracker state for dry-run entries.
		{
			name: "dry run emits point event",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsFirst: true, IsDryRun: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
			},
			want: sessionTrackerOutcome{
				subresourceEventCount: 1,
				revisionsByPath:       map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{},
				startedOperations:     map[string]struct{}{},
			},
		},
		// Preserves normal start and finish session revisions even when audit entries are marked truncated.
		{
			name: "truncated streaming pair emits session revisions",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsFirst: true, IsTruncated: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
				{
					timestamp: t2,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsLast: true, IsTruncated: true, Verb: k8saudit.VerbGet, Principal: "alice"},
				},
			},
			want: sessionTrackerOutcome{
				revisionsByPath: map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{
					op1Path: {
						{ChangedTime: t1, Principal: "alice", VerbType: k8saudit.VerbGet, StateType: k8saudit.RevisionStateK8sSessionStarted},
						{ChangedTime: t2, Principal: "alice", VerbType: k8saudit.VerbSessionFinish, StateType: k8saudit.RevisionStateK8sSessionFinished},
					},
				},
				startedOperations: map[string]struct{}{"session-op-1": {}},
			},
		},
		// Attaches non-nil request bodies to observed start and end revisions while leaving inferred epoch-zero bodies nil.
		{
			name: "non-nil request body attached only to observed revisions",
			steps: []sessionStepInput{
				{
					timestamp: t1,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-1", IsFirst: true, Verb: k8saudit.VerbCreate, Principal: "alice", Request: requestReader},
				},
				{
					timestamp: t2,
					fieldSet:  k8saudit.K8sAuditLogFieldSet{OperationID: "session-op-2", IsLast: true, Verb: k8saudit.VerbGet, Principal: "bob", Request: requestReader},
				},
			},
			want: sessionTrackerOutcome{
				revisionsByPath: map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision{
					op1Path: {
						{ChangedTime: t1, ResourceBody: requestNode, Principal: "alice", VerbType: k8saudit.VerbCreate, StateType: k8saudit.RevisionStateK8sSessionStarted},
					},
					op2Path: {
						{ChangedTime: epoch, ResourceBody: nil, Principal: "bob", VerbType: k8saudit.VerbGet, StateType: k8saudit.RevisionStateK8sSessionStartedLogNotFound},
						{ChangedTime: t2, ResourceBody: requestNode, Principal: "bob", VerbType: k8saudit.VerbSessionFinish, StateType: k8saudit.RevisionStateK8sSessionFinished},
					},
				},
				startedOperations: map[string]struct{}{"session-op-1": {}, "session-op-2": {}},
			},
		},
	}

	opts := []cmp.Option{
		cmp.AllowUnexported(sessionTrackerOutcome{}),
		protocmp.Transform(),
		testutil.CompareStructuredNode(),
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := runSessionTrackerSteps(t, ctx, subresourcePath, tc.steps)

			if diff := cmp.Diff(tc.want, got, opts...); diff != "" {
				t.Errorf("interactiveSessionTracker.recordLog() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func runSessionTrackerSteps(t *testing.T, ctx context.Context, subresourcePath *khifilev6.TimelinePath, steps []sessionStepInput) sessionTrackerOutcome {
	t.Helper()
	tracker := newInteractiveSessionTracker()
	outcome := sessionTrackerOutcome{
		revisionsByPath: make(map[*khifilev6.TimelinePath][]*khifilev6.StagingRevision),
	}
	for _, step := range steps {
		fieldSet := step.fieldSet
		cs := khifilev6.NewTimelineChangeSet(testlog.NewMockLog(step.timestamp, fieldSet))
		tracker.recordLog(ctx, cs, subresourcePath, &fieldSet, step.timestamp)
		outcome.subresourceEventCount += len(cs.Events)
		for _, eventPath := range cs.Events {
			if eventPath != subresourcePath {
				t.Errorf("event path = %v, want %v", eventPath, subresourcePath)
			}
		}
		for revPath, revs := range cs.Revisions {
			outcome.revisionsByPath[revPath] = append(outcome.revisionsByPath[revPath], revs...)
		}
	}
	outcome.startedOperations = tracker.startedOperations
	return outcome
}
