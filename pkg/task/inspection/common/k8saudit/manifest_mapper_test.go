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

package k8saudit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

var pathManifestMapperValue = structured.CompileFieldPath("value")

func TestIterateMultiGroupLog(t *testing.T) {
	t1 := time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	t3 := t1.Add(2 * time.Minute)
	t4 := t1.Add(3 * time.Minute)

	logA1 := testlog.NewMockLog(t1)
	logB1 := testlog.NewMockLog(t2)
	logA2 := testlog.NewMockLog(t3)
	logC1 := testlog.NewMockLog(t4)

	groupSet := RelatedGroupSet{
		Roles: map[string]*ResourceManifestLogGroup{
			"roleA": {
				Logs: []*ResourceManifestLog{
					{Log: logA1},
					{Log: logA2},
				},
			},
			"roleB": {
				Logs: []*ResourceManifestLog{
					{Log: logB1},
				},
			},
			"roleC": {
				Logs: []*ResourceManifestLog{
					{Log: logC1},
				},
			},
		},
	}

	var gotEvents []struct {
		Role string
		Time time.Time
	}

	for event := range iterateMultiGroupLog(groupSet) {
		gotEvents = append(gotEvents, struct {
			Role string
			Time time.Time
		}{
			Role: event.GroupRole,
			Time: event.Log.Timestamp,
		})
	}

	wantEvents := []struct {
		Role string
		Time time.Time
	}{
		{Role: "roleA", Time: t1},
		{Role: "roleB", Time: t2},
		{Role: "roleA", Time: t3},
		{Role: "roleC", Time: t4},
	}

	if diff := cmp.Diff(wantEvents, gotEvents); diff != "" {
		t.Errorf("iterateMultiGroupLog() mismatch (-want +got):\n%s", diff)
	}
}

func TestGetLastBody(t *testing.T) {
	t1 := time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	t3 := t1.Add(2 * time.Minute)

	nodeA1, _ := structured.FromGoValue(map[string]any{"value": "A1"}, &structured.AlphabeticalGoMapKeyOrderProvider{})
	nodeB1, _ := structured.FromGoValue(map[string]any{"value": "B1"}, &structured.AlphabeticalGoMapKeyOrderProvider{})
	nodeA2, _ := structured.FromGoValue(map[string]any{"value": "A2"}, &structured.AlphabeticalGoMapKeyOrderProvider{})

	logA1 := testlog.NewMockLog(t1)
	logB1 := testlog.NewMockLog(t2)
	logA2 := testlog.NewMockLog(t3)

	groupSet := RelatedGroupSet{
		Roles: map[string]*ResourceManifestLogGroup{
			"roleA": {
				Logs: []*ResourceManifestLog{
					{Log: logA1, ResourceBodyReader: structured.NewNodeReader(nodeA1)},
					{Log: logA2, ResourceBodyReader: structured.NewNodeReader(nodeA2)},
				},
			},
			"roleB": {
				Logs: []*ResourceManifestLog{
					{Log: logB1, ResourceBodyReader: structured.NewNodeReader(nodeB1)},
				},
			},
		},
	}

	events := make([]MultiGroupLogEvent, 0)
	for event := range iterateMultiGroupLog(groupSet) {
		events = append(events, event)
	}

	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}

	testCases := []struct {
		name         string
		eventIndex   int
		expectedRole string
		roleToCheck  string
		wantFound    bool
		wantValue    string
	}{
		{
			name:         "event 0: check roleA body",
			eventIndex:   0,
			expectedRole: "roleA",
			roleToCheck:  "roleA",
			wantFound:    true,
			wantValue:    "A1",
		},
		{
			name:         "event 0: check roleB body (should not exist)",
			eventIndex:   0,
			expectedRole: "roleA",
			roleToCheck:  "roleB",
			wantFound:    false,
		},
		{
			name:         "event 1: check roleA body",
			eventIndex:   1,
			expectedRole: "roleB",
			roleToCheck:  "roleA",
			wantFound:    true,
			wantValue:    "A1",
		},
		{
			name:         "event 1: check roleB body",
			eventIndex:   1,
			expectedRole: "roleB",
			roleToCheck:  "roleB",
			wantFound:    true,
			wantValue:    "B1",
		},
		{
			name:         "event 2: check roleA body",
			eventIndex:   2,
			expectedRole: "roleA",
			roleToCheck:  "roleA",
			wantFound:    true,
			wantValue:    "A2",
		},
		{
			name:         "event 2: check roleB body",
			eventIndex:   2,
			expectedRole: "roleA",
			roleToCheck:  "roleB",
			wantFound:    true,
			wantValue:    "B1",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.eventIndex >= len(events) {
				t.Fatalf("eventIndex %d out of range", tc.eventIndex)
			}
			e := events[tc.eventIndex]

			if e.GroupRole != tc.expectedRole {
				t.Errorf("expected group role %q, got %q", tc.expectedRole, e.GroupRole)
			}

			if tc.wantFound {
				reader, ok := e.GetLastBodyReader(tc.roleToCheck)
				if !ok || reader == nil {
					t.Errorf("GetLastBodyReader(%q) failed, want success", tc.roleToCheck)
				} else if tc.wantValue != "" {
					val, err := reader.ReadString(pathManifestMapperValue)
					if err != nil {
						t.Errorf("failed to read string \"value\" from NodeReader: %v", err)
					} else if val != tc.wantValue {
						t.Errorf("NodeReader value = %q, want %q", val, tc.wantValue)
					}
				}
			} else {
				_, ok := e.GetLastBodyReader(tc.roleToCheck)
				if ok {
					t.Errorf("GetLastBodyReader(%q) returned true, want false", tc.roleToCheck)
				}
			}
		})
	}
}

type stubManifestMapper struct {
	passCount      int
	resolveErr     error
	preProcessErr  error
	processErr     error
	preProcessSeen int
	processFn      func(ctx context.Context, event MultiGroupLogEvent, state int) (*khifilev6.TimelineChangeSet, int, error)
}

func (s *stubManifestMapper) PassCount() int {
	return s.passCount
}

func (s *stubManifestMapper) ResolveRelatedGroupSets(_ context.Context, groupedLogs ResourceManifestLogGroupMap) ([]RelatedGroupSet, error) {
	if s.resolveErr != nil {
		return nil, s.resolveErr
	}
	var result []RelatedGroupSet
	for _, group := range groupedLogs {
		result = append(result, RelatedGroupSet{
			Roles: map[string]*ResourceManifestLogGroup{
				"target": group,
			},
		})
	}
	return result, nil
}

func (s *stubManifestMapper) PreProcessLog(_ context.Context, _ int, _ MultiGroupLogEvent, prevGroupData int) (int, error) {
	if s.preProcessErr != nil {
		return prevGroupData, s.preProcessErr
	}
	s.preProcessSeen++
	return prevGroupData + 1, nil
}

func (s *stubManifestMapper) ProcessLog(ctx context.Context, event MultiGroupLogEvent, prevGroupData int) (*khifilev6.TimelineChangeSet, int, error) {
	if s.processErr != nil {
		return nil, prevGroupData, s.processErr
	}
	if s.processFn != nil {
		return s.processFn(ctx, event, prevGroupData)
	}
	return nil, prevGroupData, nil
}

func addTestLogToAccumulator(t *testing.T, builder *khifilev6.Builder, l *log.Log) {
	t.Helper()
	severityID := uint32(1)
	logTypeID := uint32(2)
	err := builder.LogAccumulator.AddLog(&khifilev6.StagingLog{
		Log:       l,
		Summary:   "test log",
		Timestamp: l.Timestamp,
		Severity:  &pb.Severity{Id: &severityID},
		LogType:   &pb.LogType{Id: &logTypeID},
	})
	if err != nil {
		t.Fatalf("AddLog() failed: %v", err)
	}
}

// TestRunManifestLogToTimelineMapper verifies pre-processing state propagation, event flushing, graceful alias-conflict skipping, and fatal error propagation.
func TestRunManifestLogToTimelineMapper(t *testing.T) {
	errResolve := errors.New("resolve failed")
	errPreProcess := errors.New("preprocess failed")
	errProcess := errors.New("process failed")

	testCases := []struct {
		name              string
		passCount         int
		registerLog       bool
		resolveErr        error
		preProcessErr     error
		processErr        error
		preAttachConflict bool
		wantErr           error
		wantAnyErr        bool
		wantPreProcess    int
		wantProcessStates []int
		wantHasHealthy    bool
	}{
		// Runs pre-processing passes, propagates state across both passes and multiple logs, and flushes staged events onto the target timeline.
		{
			name:              "pre-process and flush event succeed",
			passCount:         1,
			registerLog:       true,
			wantPreProcess:    2,
			wantProcessStates: []int{2, 3},
			wantHasHealthy:    true,
		},
		// Logs a warning and skips conflicting timeline aliases without failing the run while still flushing other groups.
		{
			name:              "conflicting alias is skipped without failing inspection",
			registerLog:       true,
			preAttachConflict: true,
			wantHasHealthy:    true,
		},
		// Propagates non-alias Flush errors such as logs missing from LogAccumulator.
		{
			name:        "non-alias flush error fails the run",
			registerLog: false,
			wantAnyErr:  true,
		},
		// Propagates ResolveRelatedGroupSets errors immediately.
		{
			name:        "resolve error fails the run",
			registerLog: true,
			resolveErr:  errResolve,
			wantErr:     errResolve,
		},
		// Propagates PreProcessLog errors from worker goroutines.
		{
			name:          "pre-process error fails the run",
			passCount:     1,
			registerLog:   true,
			preProcessErr: errPreProcess,
			wantErr:       errPreProcess,
		},
		// Propagates ProcessLog errors from worker goroutines.
		{
			name:        "process error fails the run",
			registerLog: true,
			processErr:  errProcess,
			wantErr:     errProcess,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			builder := khictx.MustGetValue(ctx, inspectioncore.Builder)

			t1 := time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC)
			healthyLog1 := testlog.NewMockLog(t1)
			healthyLog2 := testlog.NewMockLog(t1.Add(time.Second))
			conflictLog := testlog.NewMockLog(t1.Add(2 * time.Second))
			if tc.registerLog {
				addTestLogToAccumulator(t, builder, healthyLog1)
				addTestLogToAccumulator(t, builder, healthyLog2)
				addTestLogToAccumulator(t, builder, conflictLog)
			}

			healthyRes := &ResourceIdentity{
				APIVersion: "core/v1",
				Kind:       "pod",
				Namespace:  "default",
				Name:       "healthy",
			}
			healthyPath := MustResourceTimeline(ctx, "k8s", healthyRes)

			groupedLogs := ResourceManifestLogGroupMap{
				healthyRes.String(): {
					Resource: healthyRes,
					Logs: []*ResourceManifestLog{
						{Log: healthyLog1},
						{Log: healthyLog2},
					},
				},
			}

			var conflictAliasPath, conflictTargetPath *khifilev6.TimelinePath
			if tc.preAttachConflict {
				conflictRes := &ResourceIdentity{
					APIVersion: "core/v1",
					Kind:       "pod",
					Namespace:  "default",
					Name:       "conflict",
				}
				ownerPath := MustResourceTimeline(ctx, "k8s", &ResourceIdentity{
					APIVersion: "apps/v1",
					Kind:       "replicaset",
					Namespace:  "default",
					Name:       "owner-rs",
				})
				conflictAliasPath = MustOwnedResourceTimeline(ctx, ownerPath, "conflict[kind:pod]")
				conflictTargetPath = MustResourceTimeline(ctx, "k8s", conflictRes)
				if got := builder.TimelineAccumulator.GetBuilder(conflictAliasPath); got.Path != conflictAliasPath {
					t.Fatalf("setup GetBuilder(conflictAliasPath).Path = %q, want %q", got.Path, conflictAliasPath)
				}

				groupedLogs[conflictRes.String()] = &ResourceManifestLogGroup{
					Resource: conflictRes,
					Logs:     []*ResourceManifestLog{{Log: conflictLog}},
				}
			}

			var gotProcessStates []int
			mapper := &stubManifestMapper{
				passCount:     tc.passCount,
				resolveErr:    tc.resolveErr,
				preProcessErr: tc.preProcessErr,
				processErr:    tc.processErr,
				processFn: func(_ context.Context, event MultiGroupLogEvent, state int) (*khifilev6.TimelineChangeSet, int, error) {
					cs := khifilev6.NewTimelineChangeSet(event.Log)
					if event.ResourceIdentity.Name == "conflict" {
						cs.AddAlias(conflictAliasPath, conflictTargetPath)
						return cs, state, nil
					}
					gotProcessStates = append(gotProcessStates, state)
					cs.AddEvent(healthyPath)
					return cs, state + 1, nil
				},
			}

			err := RunManifestLogToTimelineMapper(ctx, groupedLogs, mapper)

			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("RunManifestLogToTimelineMapper() error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if tc.wantAnyErr {
				if err == nil {
					t.Fatal("RunManifestLogToTimelineMapper() error = nil, want non-nil error")
				}
				return
			}
			if err != nil {
				t.Fatalf("RunManifestLogToTimelineMapper() returned unexpected error: %v", err)
			}
			if mapper.preProcessSeen != tc.wantPreProcess {
				t.Errorf("preProcessSeen = %d, want %d", mapper.preProcessSeen, tc.wantPreProcess)
			}
			if tc.wantProcessStates != nil {
				if diff := cmp.Diff(tc.wantProcessStates, gotProcessStates); diff != "" {
					t.Errorf("process state sequence mismatch (-want +got):\n%s", diff)
				}
			}
			gotHealthy := builder.TimelineAccumulator.GetBuilder(healthyPath).HasItems()
			if gotHealthy != tc.wantHasHealthy {
				t.Errorf("healthy timeline HasItems() = %v, want %v", gotHealthy, tc.wantHasHealthy)
			}
		})
	}
}

// TestDefineManifestLogToTimelineMapper verifies dry-run skipping and normal run execution through the task wrapper.
func TestDefineManifestLogToTimelineMapper(t *testing.T) {
	testCases := []struct {
		name           string
		taskMode       inspectioncore.InspectionTaskModeType
		resolveErr     error
		wantEventAdded bool
	}{
		// Skips mapper execution completely in dry-run mode without invoking ResolveRelatedGroupSets.
		{
			name:           "dry run skips mapper execution",
			taskMode:       inspectioncore.TaskModeDryRun,
			resolveErr:     errors.New("must not run in dry-run mode"),
			wantEventAdded: false,
		},
		// Runs the bound mapper in normal run mode and flushes staged events onto the timeline builder.
		{
			name:           "run mode executes bound mapper",
			taskMode:       inspectioncore.TaskModeRun,
			wantEventAdded: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			builder := khictx.MustGetValue(ctx, inspectioncore.Builder)

			logObj := testlog.NewMockLog(time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC))
			addTestLogToAccumulator(t, builder, logObj)

			podRes := &ResourceIdentity{
				APIVersion: "core/v1",
				Kind:       "pod",
				Namespace:  "default",
				Name:       "pod-1",
			}
			podPath := MustResourceTimeline(ctx, "k8s", podRes)
			groupedLogs := ResourceManifestLogGroupMap{
				podRes.String(): {
					Resource: podRes,
					Logs:     []*ResourceManifestLog{{Log: logObj}},
				},
			}

			mapper := &stubManifestMapper{
				resolveErr: tc.resolveErr,
				processFn: func(_ context.Context, event MultiGroupLogEvent, state int) (*khifilev6.TimelineChangeSet, int, error) {
					cs := khifilev6.NewTimelineChangeSet(event.Log)
					cs.AddEvent(podPath)
					return cs, state, nil
				},
			}
			taskID := taskid.NewDefaultImplementationID[struct{}]("test-manifest-mapper-mode")
			task := DefineManifestLogToTimelineMapper[int](taskID, func(_ *coretask.Binder) ManifestLogToTimelineMapper[int] {
				return mapper
			})

			_, _, err := inspectiontest.Run(
				t,
				ctx,
				task,
				tc.taskMode,
				map[string]any{},
				tasktest.Given(ResourceLifetimeTrackerTaskID.Ref(), groupedLogs),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() returned unexpected error: %v", err)
			}

			if got := builder.TimelineAccumulator.GetBuilder(podPath).HasItems(); got != tc.wantEventAdded {
				t.Errorf("pod timeline HasItems() = %v, want %v", got, tc.wantEventAdded)
			}
		})
	}
}
