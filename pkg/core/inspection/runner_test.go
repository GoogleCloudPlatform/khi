// Copyright 2025 Google LLC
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

package coreinspection

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/logger"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/progress"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestInspectionTaskRunner_Interceptor(t *testing.T) {
	logger.InitGlobalKHILogger()

	testCases := []struct {
		name             string
		taskFunc         func(ctx context.Context, runner *InspectionTaskRunner) (any, error)
		wantPhase        inspectionmetadata.TaskProgressPhase
		wantPositiveSize bool
		wantErr          bool
	}{
		{
			name: "successful run finalizes progress to done and populates file size before interceptor exits",
			taskFunc: func(ctx context.Context, runner *InspectionTaskRunner) (any, error) {
				return "success", nil
			},
			wantPhase:        inspectionmetadata.TaskPhaseDone,
			wantPositiveSize: true,
			wantErr:          false,
		},
		{
			name: "failed task finalizes progress to error before interceptor exits",
			taskFunc: func(ctx context.Context, runner *InspectionTaskRunner) (any, error) {
				return nil, errors.New("simulated task failure")
			},
			wantPhase:        inspectionmetadata.TaskPhaseError,
			wantPositiveSize: false,
			wantErr:          true,
		},
		{
			name: "cancelled run finalizes progress to cancelled before interceptor exits",
			taskFunc: func(ctx context.Context, runner *InspectionTaskRunner) (any, error) {
				_ = runner.Cancel()
				<-ctx.Done()
				return nil, ctx.Err()
			},
			wantPhase:        inspectionmetadata.TaskPhaseCancelled,
			wantPositiveSize: false,
			wantErr:          true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ioConfig := &inspectioncore.IOConfig{
				DataDestination: t.TempDir(),
				TemporaryFolder: t.TempDir(),
			}
			server, err := NewServer(ioConfig)
			if err != nil {
				t.Fatalf("NewServer failed: %v", err)
			}

			inspectionType := InspectionType{
				Id:   "test-inspection",
				Name: "Test Inspection",
			}
			if err := server.AddInspectionType(inspectionType); err != nil {
				t.Fatalf("AddInspectionType failed: %v", err)
			}

			var runner *InspectionTaskRunner
			dummyTaskID := taskid.NewDefaultImplementationID[any]("dummy-task")
			dummyTask := coretask.Define(
				dummyTaskID,
				func(b *coretask.Binder) func(ctx context.Context) (any, error) {
					return func(ctx context.Context) (any, error) {
						return tc.taskFunc(ctx, runner)
					}
				},
				coretask.WithLabelValue(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, true),
				coretask.WithLabelValue(inspectioncore.LabelKeyInspectionFeatureFlag, true),
			)
			if err := server.AddTask(dummyTask); err != nil {
				t.Fatalf("AddTask failed: %v", err)
			}

			inspectionID, err := server.CreateInspection(inspectionType.Id)
			if err != nil {
				t.Fatalf("CreateInspection failed: %v", err)
			}
			runner = server.GetInspection(inspectionID)

			executionOrder := []string{}
			var observedPhase inspectionmetadata.TaskProgressPhase
			var observedFileSize int
			var observedErr error
			interceptor1 := func(ctx context.Context, req *inspectioncore.InspectionRequest, next func(context.Context) error) error {
				executionOrder = append(executionOrder, "interceptor1_start")
				err := next(ctx)
				executionOrder = append(executionOrder, "interceptor1_end")
				observedErr = err
				metadataSet := khictx.MustGetValue(ctx, inspectionmetadata.MapContextKey)
				if prog, found := typedmap.Get(metadataSet, inspectionmetadata.ProgressMetadataKey); found {
					observedPhase = prog.Snapshot().Phase
				}
				if header, found := typedmap.Get(metadataSet, inspectionmetadata.HeaderMetadataKey); found {
					observedFileSize = header.FileSize
				}
				return err
			}
			interceptor2 := func(ctx context.Context, req *inspectioncore.InspectionRequest, next func(context.Context) error) error {
				executionOrder = append(executionOrder, "interceptor2_start")
				err := next(ctx)
				executionOrder = append(executionOrder, "interceptor2_end")
				return err
			}

			runner.AddInterceptors(interceptor1, interceptor2)

			req := &inspectioncore.InspectionRequest{
				Values: map[string]any{},
			}
			if err := runner.Run(context.Background(), req); err != nil {
				t.Fatalf("Run failed: %v", err)
			}
			<-runner.Wait()

			expectedOrder := []string{
				"interceptor1_start",
				"interceptor2_start",
				"interceptor2_end",
				"interceptor1_end",
			}

			if diff := cmp.Diff(expectedOrder, executionOrder); diff != "" {
				t.Errorf("Execution order mismatch (-want +got):\n%s", diff)
			}
			if observedPhase != tc.wantPhase {
				t.Errorf("observedPhase = %q, want %q", observedPhase, tc.wantPhase)
			}
			if (observedErr != nil) != tc.wantErr {
				t.Errorf("observedErr = %v, wantErr %v", observedErr, tc.wantErr)
			}
			if tc.wantPositiveSize && observedFileSize <= 0 {
				t.Errorf("observedFileSize = %d, want > 0", observedFileSize)
			}
		})
	}
}

func TestIsTaskCompatible(t *testing.T) {
	tests := []struct {
		name           string
		scope          Scope
		inspectionType *InspectionType
		want           bool
	}{
		{
			name:  "Selector matches target labels",
			scope: Scope{"platform": "gke"},
			inspectionType: &InspectionType{
				Id:     "some-env",
				Labels: map[string]string{"platform": "gke", "provider": "google"},
			},
			want: true,
		},
		{
			name:  "Selector does not match target labels due to value mismatch",
			scope: Scope{"platform": "gke"},
			inspectionType: &InspectionType{
				Id:     "some-env",
				Labels: map[string]string{"platform": "gdc"},
			},
			want: false,
		},
		{
			name:  "Selector does not match target labels due to missing key in target",
			scope: Scope{"platform": "gke"},
			inspectionType: &InspectionType{
				Id:     "some-env",
				Labels: map[string]string{"provider": "google"},
			},
			want: false,
		},
		{
			name: "Multi-key selector matches when all keys match",
			scope: Scope{
				"platform": "gke",
				"provider": "google",
			},
			inspectionType: &InspectionType{
				Id:     "some-env",
				Labels: map[string]string{"platform": "gke", "provider": "google", "region": "us-central1"},
			},
			want: true,
		},
		{
			name: "Multi-key selector fails when only some keys match",
			scope: Scope{
				"platform": "gke",
				"provider": "aws",
			},
			inspectionType: &InspectionType{
				Id:     "some-env",
				Labels: map[string]string{"platform": "gke", "provider": "google"},
			},
			want: false,
		},
		{
			name:  "No selector (Global task)",
			scope: nil,
			inspectionType: &InspectionType{
				Id: "any-env",
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			task, err := applyScope(coretask.DefineConstant[any](
				taskid.NewDefaultImplementationID[any]("test-task"),
				nil,
			), tt.scope)
			if err != nil {
				t.Fatalf("applyScope() failed: %v", err)
			}

			got, _ := EvaluateTaskCompatibility(task, tt.inspectionType)
			if got != tt.want {
				t.Errorf("EvaluateTaskCompatibility() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDeduplicateTasksByPriority(t *testing.T) {
	taskRefA := taskid.NewTaskReference[any]("task-a")
	taskRefB := taskid.NewTaskReference[any]("task-b")

	taskAImpl1 := coretask.DefineConstant[any](
		taskid.NewImplementationID(taskRefA, "impl1"),
		nil,
		coretask.WithSelectionPriority(10),
	)
	taskAImpl2 := coretask.DefineConstant[any](
		taskid.NewImplementationID(taskRefA, "impl2"),
		nil,
		coretask.WithSelectionPriority(100),
	)
	taskAImpl3 := coretask.DefineConstant[any](
		taskid.NewImplementationID(taskRefA, "impl3"),
		nil,
		coretask.WithSelectionPriority(50),
	)
	taskBImpl1 := coretask.DefineConstant[any](
		taskid.NewImplementationID(taskRefB, "impl1"),
		nil,
		coretask.WithSelectionPriority(0),
	)
	taskATie1 := coretask.DefineConstant[any](
		taskid.NewImplementationID(taskRefA, "tie-a"),
		nil,
		coretask.WithSelectionPriority(20),
	)
	taskATie2 := coretask.DefineConstant[any](
		taskid.NewImplementationID(taskRefA, "tie-b"),
		nil,
		coretask.WithSelectionPriority(20),
	)

	tests := []struct {
		name    string
		tasks   []coretask.UntypedTask
		wantIDs []string
	}{
		{
			name:    "single task remains unchanged",
			tasks:   []coretask.UntypedTask{taskAImpl1},
			wantIDs: []string{"task-a#impl1"},
		},
		{
			name:    "distinct TaskRefs are all retained",
			tasks:   []coretask.UntypedTask{taskAImpl1, taskBImpl1},
			wantIDs: []string{"task-a#impl1", "task-b#impl1"},
		},
		{
			name:    "same TaskRef selects highest priority task",
			tasks:   []coretask.UntypedTask{taskAImpl1, taskAImpl2, taskAImpl3},
			wantIDs: []string{"task-a#impl2"},
		},
		{
			name:    "multiple TaskRefs select respective highest priority tasks",
			tasks:   []coretask.UntypedTask{taskAImpl1, taskAImpl2, taskBImpl1},
			wantIDs: []string{"task-a#impl2", "task-b#impl1"},
		},
		{
			name:    "same priority tie-break deterministically chooses higher string ID",
			tasks:   []coretask.UntypedTask{taskATie1, taskATie2},
			wantIDs: []string{"task-a#tie-b"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotTasks := deduplicateTasksByPriority(tc.tasks)
			gotIDs := make([]string, 0, len(gotTasks))
			for _, task := range gotTasks {
				gotIDs = append(gotIDs, task.UntypedID().String())
			}

			if diff := cmp.Diff(tc.wantIDs, gotIDs, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
				t.Errorf("deduplicateTasksByPriority() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSetInspectionType_SelectionPriority(t *testing.T) {
	tests := []struct {
		name                 string
		modules              []Module
		inspectionType       InspectionType
		wantAvailableTaskIDs []string
		wantFeatureListIDs   []string
		wantEnabledFeatures  []string
	}{
		// Selects the higher-priority GKE-scoped task over the generic fallback for the same reference ID.
		{
			name: "selects specialized task with higher priority over generic task",
			inspectionType: InspectionType{
				Id:     "gke-inspection",
				Name:   "GKE Inspection",
				Labels: map[string]string{"platform": "gke"},
			},
			modules: []Module{
				{
					Name: "generic",
					Tasks: []coretask.UntypedTask{
						// Generic implementation with priority 0, default feature
						coretask.DefineConstant[any](
							taskid.NewImplementationID(taskid.NewTaskReference[any]("audit-log-parser"), "generic"),
							nil,
							inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{Title: "Generic Audit Logs", Description: "Generic description", Order: 100, DefaultEnabled: true}),
							coretask.WithSelectionPriority(0),
						),
					},
				},
				{
					Name:  "gke",
					Scope: Scope{"platform": "gke"},
					Tasks: []coretask.UntypedTask{
						// GKE specialized implementation with priority 100, default feature
						coretask.DefineConstant[any](
							taskid.NewImplementationID(taskid.NewTaskReference[any]("audit-log-parser"), "gke"),
							nil,
							inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{Title: "GKE Audit Logs", Description: "GKE description", Order: 100, DefaultEnabled: true}),
							coretask.WithSelectionPriority(100),
						),
					},
				},
			},
			wantAvailableTaskIDs: []string{"audit-log-parser#gke"},
			wantFeatureListIDs:   []string{"audit-log-parser#gke"},
			wantEnabledFeatures:  []string{"audit-log-parser#gke"},
		},
		// Uses the higher-priority task's DefaultEnabled=false flag instead of the lower-priority generic task's default.
		{
			name: "higher priority task with defaultFeature false overrides generic defaultFeature true",
			inspectionType: InspectionType{
				Id:     "gke-inspection",
				Name:   "GKE Inspection",
				Labels: map[string]string{"platform": "gke"},
			},
			modules: []Module{
				{
					Name: "generic",
					Tasks: []coretask.UntypedTask{
						// Generic implementation with priority 0, default feature = true
						coretask.DefineConstant[any](
							taskid.NewImplementationID(taskid.NewTaskReference[any]("custom-feature"), "generic"),
							nil,
							inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{Title: "Generic Feature", Description: "Generic description", Order: 100, DefaultEnabled: true}),
							coretask.WithSelectionPriority(0),
						),
					},
				},
				{
					Name:  "gke",
					Scope: Scope{"platform": "gke"},
					Tasks: []coretask.UntypedTask{
						// GKE specialized implementation with priority 50, default feature = false
						coretask.DefineConstant[any](
							taskid.NewImplementationID(taskid.NewTaskReference[any]("custom-feature"), "gke"),
							nil,
							inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{Title: "GKE Feature", Description: "GKE description", Order: 100, DefaultEnabled: false}),
							coretask.WithSelectionPriority(50),
						),
					},
				},
			},
			wantAvailableTaskIDs: []string{"custom-feature#gke"},
			wantFeatureListIDs:   []string{"custom-feature#gke"},
			wantEnabledFeatures:  []string{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, err := NewServer(&inspectioncore.IOConfig{TemporaryFolder: t.TempDir()})
			if err != nil {
				t.Fatalf("NewServer failed: %v", err)
			}

			if err := server.AddInspectionType(tc.inspectionType); err != nil {
				t.Fatalf("AddInspectionType failed: %v", err)
			}

			if err := server.AddModules(tc.modules...); err != nil {
				t.Fatalf("AddModules failed: %v", err)
			}

			inspectionID, err := server.CreateInspection(tc.inspectionType.Id)
			if err != nil {
				t.Fatalf("CreateInspection failed: %v", err)
			}
			runner := server.GetInspection(inspectionID)

			// Verify available tasks
			gotAvailableTasks := runner.availableTasks.GetAll()
			gotAvailableIDs := []string{}
			for _, task := range gotAvailableTasks {
				// Exclude internal serializer/inspection core tasks from assertion if any
				for _, expectedID := range tc.wantAvailableTaskIDs {
					if task.UntypedID().String() == expectedID {
						gotAvailableIDs = append(gotAvailableIDs, task.UntypedID().String())
					}
				}
			}
			if diff := cmp.Diff(tc.wantAvailableTaskIDs, gotAvailableIDs, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
				t.Errorf("availableTasks mismatch (-want +got):\n%s", diff)
			}

			// Verify FeatureList
			catalog, err := runner.FeatureList()
			if err != nil {
				t.Fatalf("FeatureList failed: %v", err)
			}
			gotFeatureListIDs := []string{}
			for _, f := range catalog.Features {
				gotFeatureListIDs = append(gotFeatureListIDs, f.Id)
			}
			if diff := cmp.Diff(tc.wantFeatureListIDs, gotFeatureListIDs, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
				t.Errorf("FeatureList mismatch (-want +got):\n%s", diff)
			}

			// Verify enabledFeatures
			gotEnabledFeatures := []string{}
			for fID, enabled := range runner.enabledFeatures {
				if enabled {
					gotEnabledFeatures = append(gotEnabledFeatures, fID)
				}
			}
			if diff := cmp.Diff(tc.wantEnabledFeatures, gotEnabledFeatures, cmpopts.SortSlices(func(a, b string) bool { return a < b }), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("enabledFeatures mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestInspectionTaskRunner_Cancel(t *testing.T) {
	logger.InitGlobalKHILogger()

	testCases := []struct {
		name       string
		failTask   bool
		setupRun   func(t *testing.T, runner *InspectionTaskRunner)
		wantErrSub string
	}{
		{
			name:       "cancel before start returns error",
			setupRun:   func(t *testing.T, runner *InspectionTaskRunner) {},
			wantErrSub: "this task is not yet started",
		},
		{
			name: "cancel after successful completion returns already finished error",
			setupRun: func(t *testing.T, runner *InspectionTaskRunner) {
				req := &inspectioncore.InspectionRequest{Values: map[string]any{}}
				if err := runner.Run(context.Background(), req); err != nil {
					t.Fatalf("Run failed: %v", err)
				}
				<-runner.Wait()
			},
			wantErrSub: "is already finished",
		},
		{
			name:     "cancel after failed completion returns already finished error",
			failTask: true,
			setupRun: func(t *testing.T, runner *InspectionTaskRunner) {
				req := &inspectioncore.InspectionRequest{Values: map[string]any{}}
				_ = runner.Run(context.Background(), req)
				<-runner.Wait()
			},
			wantErrSub: "is already finished",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, err := NewServer(&inspectioncore.IOConfig{TemporaryFolder: t.TempDir()})
			if err != nil {
				t.Fatalf("NewServer failed: %v", err)
			}
			inspectionType := InspectionType{Id: "test-inspection", Name: "Test Inspection"}
			if err := server.AddInspectionType(inspectionType); err != nil {
				t.Fatalf("AddInspectionType failed: %v", err)
			}
			dummyTaskID := taskid.NewDefaultImplementationID[any]("dummy-task")
			dummyTask := coretask.Define(
				dummyTaskID,
				func(b *coretask.Binder) func(ctx context.Context) (any, error) {
					return func(ctx context.Context) (any, error) {
						if tc.failTask {
							return nil, fmt.Errorf("simulated failure")
						}
						return "success", nil
					}
				},
				coretask.WithLabelValue(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, true),
				coretask.WithLabelValue(inspectioncore.LabelKeyInspectionFeatureFlag, true),
			)
			if err := server.AddTask(dummyTask); err != nil {
				t.Fatalf("AddTask failed: %v", err)
			}
			inspectionID, err := server.CreateInspection(inspectionType.Id)
			if err != nil {
				t.Fatalf("CreateInspection failed: %v", err)
			}
			runner := server.GetInspection(inspectionID)

			tc.setupRun(t, runner)

			err = runner.Cancel()
			if err == nil {
				t.Fatalf("Cancel() expected error containing %q, got nil", tc.wantErrSub)
			}
			if !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Errorf("Cancel() error %q does not contain %q", err.Error(), tc.wantErrSub)
			}
		})
	}
}

func TestInspectionTaskRunner_TakeRunTaskGraphSnapshot(t *testing.T) {
	logger.InitGlobalKHILogger()

	testCases := []struct {
		name              string
		runInspection     bool
		failTask          bool
		wantErr           bool
		wantIsRunFinished bool
		wantPhase         coretask.TaskRunPhase
	}{
		{
			name:          "fails before the task graph execution starts",
			runInspection: false,
			wantErr:       true,
		},
		{
			name:              "reports done phase after a successful run",
			runInspection:     true,
			wantIsRunFinished: true,
			wantPhase:         coretask.TaskRunPhaseDone,
		},
		{
			name:              "reports error phase after a failed run",
			runInspection:     true,
			failTask:          true,
			wantIsRunFinished: true,
			wantPhase:         coretask.TaskRunPhaseError,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var taskErr error
			if tc.failTask {
				taskErr = fmt.Errorf("simulated failure")
			}
			server, inspectionID, taskImplID := newTestInspectionServer(t, taskErr)
			runner := server.GetInspection(inspectionID)

			if tc.runInspection {
				req := &inspectioncore.InspectionRequest{Values: map[string]any{}}
				if err := runner.Run(context.Background(), req); err != nil {
					t.Fatalf("Run failed: %v", err)
				}
				<-runner.Wait()
			}

			snapshot, err := runner.TakeRunTaskGraphSnapshot()
			if tc.wantErr {
				if !errors.Is(err, ErrRunTaskGraphNotStarted) {
					t.Fatalf("TakeRunTaskGraphSnapshot() error = %v, want ErrRunTaskGraphNotStarted", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("TakeRunTaskGraphSnapshot() failed: %v", err)
			}
			if snapshot.IsRunFinished != tc.wantIsRunFinished {
				t.Errorf("IsRunFinished = %v, want %v", snapshot.IsRunFinished, tc.wantIsRunFinished)
			}
			if !containsTaskImplID(snapshot.DAG, taskImplID) {
				t.Errorf("DAG does not contain %s", taskImplID)
			}
			status, found := snapshot.TaskRunStatuses[taskImplID]
			if !found {
				t.Fatalf("TaskRunStatuses has no entry for %s", taskImplID)
			}
			if status.Phase != tc.wantPhase {
				t.Errorf("TaskRunStatuses[%s].Phase = %v, want %v", taskImplID, status.Phase, tc.wantPhase)
			}
			if tc.failTask {
				if !errors.Is(status.Error, taskErr) {
					t.Errorf("TaskRunStatuses[%s].Error = %v, want %v", taskImplID, status.Error, taskErr)
				}
			} else {
				if status.Error != nil {
					t.Errorf("TaskRunStatuses[%s].Error = %v, want nil", taskImplID, status.Error)
				}
			}
		})
	}
}

// containsTaskImplID reports whether the DAG holds a node with the given task implementation ID.
func containsTaskImplID(dag *apiv1.TaskDAGInfo, taskImplID string) bool {
	for _, node := range dag.GetNodes() {
		if node.GetTaskImplementationId() == taskImplID {
			return true
		}
	}
	return false
}

// newTestInspectionServer registers an inspection type holding a single feature task and creates one
// inspection for it. The registered task fails with taskErr when taskErr is not nil.
// It returns the server, the created inspection ID, and the implementation ID of the registered task.
func newTestInspectionServer(t *testing.T, taskErr error) (*InspectionTaskServer, string, string) {
	t.Helper()
	server, err := NewServer(&inspectioncore.IOConfig{TemporaryFolder: t.TempDir()})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	inspectionType := InspectionType{Id: "test-inspection", Name: "Test Inspection"}
	if err := server.AddInspectionType(inspectionType); err != nil {
		t.Fatalf("AddInspectionType failed: %v", err)
	}
	dummyTaskID := taskid.NewDefaultImplementationID[any]("dummy-task")
	dummyTask := coretask.Define(
		dummyTaskID,
		func(b *coretask.Binder) func(ctx context.Context) (any, error) {
			return func(ctx context.Context) (any, error) {
				if taskErr != nil {
					return nil, taskErr
				}
				return "success", nil
			}
		},
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, true),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionFeatureFlag, true),
	)
	if err := server.AddTask(dummyTask); err != nil {
		t.Fatalf("AddTask failed: %v", err)
	}
	inspectionID, err := server.CreateInspection(inspectionType.Id)
	if err != nil {
		t.Fatalf("CreateInspection failed: %v", err)
	}
	return server, inspectionID, dummyTaskID.String()
}

func TestInspectionTaskRunner_ProgressInterceptor(t *testing.T) {
	logger.InitGlobalKHILogger()

	testCases := []struct {
		name               string
		taskIDStr          string
		labelOpts          []coretask.LabelOpt
		taskErr            error
		wantInFlightLabel  string
		wantFinalPhase     inspectionmetadata.TaskProgressPhase
		wantFinalRatio     float32
		checkTotalProgress bool
	}{
		{
			name:               "explicit progress title label and done phase",
			taskIDStr:          "khi.google.com/inspection/test/custom-task",
			labelOpts:          []coretask.LabelOpt{coretask.WithTitle("Custom Task Title")},
			wantInFlightLabel:  "Custom Task Title",
			wantFinalPhase:     inspectionmetadata.TaskPhaseDone,
			wantFinalRatio:     1.0,
			checkTotalProgress: true,
		},
		{
			name:               "default shortened task ID fallback without title label",
			taskIDStr:          "khi.google.com/inspection/test/shortened-task",
			labelOpts:          nil,
			wantInFlightLabel:  "test/shortened-task",
			wantFinalPhase:     inspectionmetadata.TaskPhaseDone,
			wantFinalRatio:     1.0,
			checkTotalProgress: true,
		},
		{
			name:               "task failure cleans up in-flight progress and marks error phase",
			taskIDStr:          "khi.google.com/inspection/test/failing-task",
			labelOpts:          []coretask.LabelOpt{coretask.WithTitle("Failing Task")},
			taskErr:            errors.New("simulated task failure"),
			wantInFlightLabel:  "Failing Task",
			wantFinalPhase:     inspectionmetadata.TaskPhaseError,
			checkTotalProgress: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, err := NewServer(&inspectioncore.IOConfig{TemporaryFolder: t.TempDir()})
			if err != nil {
				t.Fatalf("NewServer failed: %v", err)
			}
			inspectionType := InspectionType{Id: "test-progress-inspection", Name: "Test Progress Inspection"}
			if err := server.AddInspectionType(inspectionType); err != nil {
				t.Fatalf("AddInspectionType failed: %v", err)
			}

			var capturedSnapshot inspectionmetadata.ProgressSnapshot
			var capturedTaskCtx context.Context
			var runner *InspectionTaskRunner

			taskID := taskid.NewDefaultImplementationID[any](tc.taskIDStr)
			opts := append([]coretask.LabelOpt{
				coretask.WithLabelValue(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, true),
				coretask.WithLabelValue(inspectioncore.LabelKeyInspectionFeatureFlag, true),
			}, tc.labelOpts...)

			task := coretask.Define(
				taskID,
				func(b *coretask.Binder) func(ctx context.Context) (any, error) {
					return func(ctx context.Context) (any, error) {
						capturedTaskCtx = ctx
						progress.Report(ctx, 0.5, "Halfway through")
						meta, err := runner.GetCurrentMetadata()
						if err != nil {
							return nil, err
						}
						if prog, found := typedmap.Get(meta, inspectionmetadata.ProgressMetadataKey); found {
							capturedSnapshot = prog.Snapshot()
						}
						if tc.taskErr != nil {
							return nil, tc.taskErr
						}
						return "ok", nil
					}
				},
				opts...,
			)
			if err := server.AddTask(task); err != nil {
				t.Fatalf("AddTask failed: %v", err)
			}

			inspectionID, err := server.CreateInspection(inspectionType.Id)
			if err != nil {
				t.Fatalf("CreateInspection failed: %v", err)
			}
			runner = server.GetInspection(inspectionID)
			if err := runner.Run(t.Context(), &inspectioncore.InspectionRequest{Values: map[string]any{}}); err != nil {
				t.Fatalf("runner.Run failed: %v", err)
			}
			<-runner.Wait()

			if capturedTaskCtx == nil || capturedTaskCtx.Err() == nil {
				t.Errorf("capturedTaskCtx.Err() = %v, want non-nil after task exits", capturedTaskCtx.Err())
			}

			var foundCustomTask bool
			for _, tp := range capturedSnapshot.TaskProgresses {
				if tp.ID == taskID.String() {
					foundCustomTask = true
					if tp.Label != tc.wantInFlightLabel {
						t.Errorf("in-flight task progress Label = %q, want %q", tp.Label, tc.wantInFlightLabel)
					}
					if tp.Ratio != 0.5 {
						t.Errorf("in-flight task progress Ratio = %v, want 0.5", tp.Ratio)
					}
					if tp.Message != "Halfway through" {
						t.Errorf("in-flight task progress Message = %q, want %q", tp.Message, "Halfway through")
					}
				}
			}
			if !foundCustomTask {
				t.Errorf("task %q not found in in-flight TaskProgresses", taskID.String())
			}

			finalMeta, err := runner.GetCurrentMetadata()
			if err != nil {
				t.Fatalf("runner.GetCurrentMetadata failed: %v", err)
			}
			prog, found := typedmap.Get(finalMeta, inspectionmetadata.ProgressMetadataKey)
			if !found {
				t.Fatal("ProgressMetadataKey missing from final metadata")
			}
			finalSnap := prog.Snapshot()
			if finalSnap.Phase != tc.wantFinalPhase {
				t.Errorf("finalSnap.Phase = %v, want %v", finalSnap.Phase, tc.wantFinalPhase)
			}
			if len(finalSnap.TaskProgresses) != 0 {
				t.Errorf("len(finalSnap.TaskProgresses) = %d, want 0", len(finalSnap.TaskProgresses))
			}
			if tc.checkTotalProgress {
				if finalSnap.TotalProgress == nil || finalSnap.TotalProgress.Ratio != tc.wantFinalRatio {
					t.Errorf("finalSnap.TotalProgress = %+v, want Ratio == %v", finalSnap.TotalProgress, tc.wantFinalRatio)
				}
			}
		})
	}
}

func TestInspectionTaskRunner_ErrorUnwrapping(t *testing.T) {
	logger.InitGlobalKHILogger()
	wantErr := errors.New("simulated task failure")

	testCases := []struct {
		name string
		run  func(t *testing.T, runner *InspectionTaskRunner) error
	}{
		{
			name: "Run and Result preserves error chain",
			run: func(t *testing.T, runner *InspectionTaskRunner) error {
				req := &inspectioncore.InspectionRequest{Values: map[string]any{}}
				if err := runner.Run(context.Background(), req); err != nil {
					t.Fatalf("Run failed: %v", err)
				}
				<-runner.Wait()
				_, err := runner.Result()
				return err
			},
		},
		{
			name: "DryRun preserves error chain",
			run: func(t *testing.T, runner *InspectionTaskRunner) error {
				req := &inspectioncore.InspectionRequest{Values: map[string]any{}}
				_, err := runner.DryRun(context.Background(), req)
				return err
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, inspectionID, taskImplID := newTestInspectionServer(t, wantErr)
			runner := server.GetInspection(inspectionID)

			err := tc.run(t, runner)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !errors.Is(err, wantErr) {
				t.Errorf("errors.Is(err, %v) = false, want true", wantErr)
			}
			var taskErr *coretask.TaskError
			if !errors.As(err, &taskErr) {
				t.Fatalf("errors.As(err, *coretask.TaskError) = false, want true")
			}
			if taskErr.TaskID.String() != taskImplID {
				t.Errorf("taskErr.TaskID = %q, want %q", taskErr.TaskID.String(), taskImplID)
			}
		})
	}
}

func TestInspectionTaskRunner_RunContextErrorDoesNotCorruptState(t *testing.T) {
	logger.InitGlobalKHILogger()

	server, inspectionID, _ := newTestInspectionServer(t, nil)
	runner := server.GetInspection(inspectionID)

	failSetup := true
	cleanupDone := make(chan struct{})
	setupErr := errors.New("run context setup failed")
	runner.runContextOptions = append(runner.runContextOptions, func(ctx context.Context, mode inspectioncore.InspectionTaskModeType) (context.Context, error) {
		if failSetup {
			context.AfterFunc(ctx, func() {
				close(cleanupDone)
			})
			return ctx, setupErr
		}
		return ctx, nil
	})

	req := &inspectioncore.InspectionRequest{Values: map[string]any{}}
	err := runner.Run(context.Background(), req)
	if !errors.Is(err, setupErr) {
		t.Fatalf("first Run() error = %v, want %v", err, setupErr)
	}
	select {
	case <-cleanupDone:
	case <-time.After(time.Second):
		t.Errorf("timed out waiting for run context AfterFunc cleanup after failed RunContextOption")
	}
	if runner.Started() {
		t.Errorf("runner.Started() = true after failed RunContextOption, want false")
	}

	failSetup = false
	if err := runner.Run(context.Background(), req); err != nil {
		t.Fatalf("retry Run() failed: %v", err)
	}
	<-runner.Wait()
	if _, err := runner.Result(); err != nil {
		t.Errorf("runner.Result() after retry = %v, want nil", err)
	}
}

// TestInspectionTaskRunner_FeatureListCatalog verifies default label synthesis, axis inclusion/omission, value trimming, and deterministic ordering.
func TestInspectionTaskRunner_FeatureListCatalog(t *testing.T) {
	testCases := []struct {
		name    string
		modules []Module
		want    FeatureCatalog
	}{
		// Leaves labels and axes empty when features omit labels and no axis defines a default.
		{
			name: "unlabeled features yield empty labels and axes",
			modules: []Module{
				{
					Name: "test",
					Tasks: []coretask.UntypedTask{
						coretask.DefineConstant[any](
							taskid.NewDefaultImplementationID[any]("feat-a"),
							nil,
							inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{Title: "A"}),
						),
					},
				},
			},
			want: FeatureCatalog{
				Features: []FeatureListItem{
					{
						Id:    "feat-a#default",
						Label: "A",
					},
				},
				Axes: []inspectioncore.FeatureAxis{},
			},
		},
		// Omits a single-value defaulted axis with ShowChipForDefault=false and keeps a single-value axis with a visible chip while trimming unused values.
		{
			name: "omits hidden single-value default axis and keeps visible single-value axis",
			modules: []Module{
				{
					Name: "test",
					FeatureAxes: []inspectioncore.FeatureAxis{
						{
							Key:                "hidden",
							Label:              "By hidden",
							Order:              10,
							DefaultValue:       "Standard",
							ShowChipForDefault: false,
							Values: []inspectioncore.FeatureAxisValue{
								{Value: "Standard", Order: 1},
								{Value: "Special", Order: 2},
							},
						},
						{
							Key:                "visible",
							Label:              "By visible",
							Order:              20,
							DefaultValue:       "DefaultShown",
							ShowChipForDefault: true,
							Values: []inspectioncore.FeatureAxisValue{
								{Value: "DefaultShown", Order: 1},
								{Value: "Unused", Order: 2},
							},
						},
					},
					Tasks: []coretask.UntypedTask{
						coretask.DefineConstant[any](
							taskid.NewDefaultImplementationID[any]("feat-a"),
							nil,
							inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{Title: "A", DefaultEnabled: true}),
						),
					},
				},
			},
			want: FeatureCatalog{
				Features: []FeatureListItem{
					{
						Id:             "feat-a#default",
						Label:          "A",
						Enabled:        true,
						DefaultEnabled: true,
						Labels: []inspectioncore.FeatureLabel{
							{AxisKey: "visible", Value: "DefaultShown", Defaulted: true},
						},
					},
				},
				Axes: []inspectioncore.FeatureAxis{
					{
						Key:                "visible",
						Label:              "By visible",
						Order:              20,
						DefaultValue:       "DefaultShown",
						ShowChipForDefault: true,
						Values: []inspectioncore.FeatureAxisValue{
							{Value: "DefaultShown", Order: 1},
						},
					},
				},
			},
		},
		// Keeps an axis with ShowChipForDefault=false when features span two distinct values, fills defaulted labels, trims unused values, orders labels by axis order, and tie-breaks equal Order by Id.
		{
			name: "fills defaults keeps multi-value axis and sorts ties by id",
			modules: []Module{
				{
					Name: "test",
					FeatureAxes: []inspectioncore.FeatureAxis{
						{
							Key:                "channel",
							Label:              "By channel",
							Order:              50,
							DefaultValue:       "Standard",
							ShowChipForDefault: false,
							Values: []inspectioncore.FeatureAxisValue{
								{Value: "Standard", Order: 10},
								{Value: "Preview", Order: 20},
								{Value: "Unused", Order: 30},
							},
						},
						{
							Key:                "domain",
							Label:              "By domain",
							Order:              100,
							ShowChipForDefault: true,
							Values: []inspectioncore.FeatureAxisValue{
								{
									Value: "Core Kubernetes",
									Tone:  inspectioncore.FeatureChipTone("neutral"),
									Order: 200,
								},
							},
						},
					},
					Tasks: []coretask.UntypedTask{
						coretask.DefineConstant[any](
							taskid.NewDefaultImplementationID[any]("feat-b"),
							nil,
							inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
								Title: "B",
								Order: 100,
								Labels: []inspectioncore.FeatureLabel{
									{AxisKey: "domain", Value: "Core Kubernetes"},
								},
							}),
						),
						coretask.DefineConstant[any](
							taskid.NewDefaultImplementationID[any]("feat-a"),
							nil,
							inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
								Title: "A",
								Order: 100,
								Labels: []inspectioncore.FeatureLabel{
									{AxisKey: "domain", Value: "Core Kubernetes"},
									{AxisKey: "channel", Value: "Preview"},
								},
								Notes: []inspectioncore.FeatureNote{
									{Icon: "tune", Label: "Opt-in", Tooltip: "Enable first."},
								},
							}),
						),
					},
				},
			},
			want: FeatureCatalog{
				Features: []FeatureListItem{
					{
						Id:    "feat-a#default",
						Label: "A",
						Order: 100,
						Labels: []inspectioncore.FeatureLabel{
							{AxisKey: "channel", Value: "Preview"},
							{AxisKey: "domain", Value: "Core Kubernetes"},
						},
						Notes: []inspectioncore.FeatureNote{
							{Icon: "tune", Label: "Opt-in", Tooltip: "Enable first."},
						},
					},
					{
						Id:    "feat-b#default",
						Label: "B",
						Order: 100,
						Labels: []inspectioncore.FeatureLabel{
							{AxisKey: "channel", Value: "Standard", Defaulted: true},
							{AxisKey: "domain", Value: "Core Kubernetes"},
						},
					},
				},
				Axes: []inspectioncore.FeatureAxis{
					{
						Key:                "channel",
						Label:              "By channel",
						Order:              50,
						DefaultValue:       "Standard",
						ShowChipForDefault: false,
						Values: []inspectioncore.FeatureAxisValue{
							{Value: "Standard", Order: 10},
							{Value: "Preview", Order: 20},
						},
					},
					{
						Key:                "domain",
						Label:              "By domain",
						Order:              100,
						ShowChipForDefault: true,
						Values: []inspectioncore.FeatureAxisValue{
							{
								Value: "Core Kubernetes",
								Tone:  inspectioncore.FeatureChipTone("neutral"),
								Order: 200,
							},
						},
					},
				},
			},
		},
		// Sorts features by ascending Order before Id, skips unlabeled features on axes without a default, and omits axes with no matching features.
		{
			name: "sorts by distinct order and skips missing labels without default",
			modules: []Module{
				{
					Name: "test",
					FeatureAxes: []inspectioncore.FeatureAxis{
						{
							Key:                "optional",
							Label:              "By optional",
							Order:              10,
							ShowChipForDefault: false,
							Values: []inspectioncore.FeatureAxisValue{
								{Value: "Alpha", Order: 1},
							},
						},
						{
							Key:                "unused",
							Label:              "By unused",
							Order:              20,
							ShowChipForDefault: true,
							Values: []inspectioncore.FeatureAxisValue{
								{Value: "Never", Order: 1},
							},
						},
					},
					Tasks: []coretask.UntypedTask{
						coretask.DefineConstant[any](
							taskid.NewDefaultImplementationID[any]("feat-a"),
							nil,
							inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
								Title: "Later",
								Order: 200,
							}),
						),
						coretask.DefineConstant[any](
							taskid.NewDefaultImplementationID[any]("feat-z"),
							nil,
							inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
								Title: "Earlier",
								Order: 50,
								Labels: []inspectioncore.FeatureLabel{
									{AxisKey: "optional", Value: "Alpha"},
								},
							}),
						),
					},
				},
			},
			want: FeatureCatalog{
				Features: []FeatureListItem{
					{
						Id:    "feat-z#default",
						Label: "Earlier",
						Order: 50,
						Labels: []inspectioncore.FeatureLabel{
							{AxisKey: "optional", Value: "Alpha"},
						},
					},
					{
						Id:    "feat-a#default",
						Label: "Later",
						Order: 200,
					},
				},
				Axes: []inspectioncore.FeatureAxis{
					{
						Key:                "optional",
						Label:              "By optional",
						Order:              10,
						ShowChipForDefault: false,
						Values: []inspectioncore.FeatureAxisValue{
							{Value: "Alpha", Order: 1},
						},
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, err := NewServer(&inspectioncore.IOConfig{TemporaryFolder: t.TempDir()})
			if err != nil {
				t.Fatalf("NewServer() unexpected error: %v", err)
			}
			if err := server.AddInspectionType(InspectionType{Id: "test-type", Name: "Test"}); err != nil {
				t.Fatalf("AddInspectionType() unexpected error: %v", err)
			}
			if err := server.AddModules(tc.modules...); err != nil {
				t.Fatalf("AddModules() unexpected error: %v", err)
			}
			inspectionID, err := server.CreateInspection("test-type")
			if err != nil {
				t.Fatalf("CreateInspection() unexpected error: %v", err)
			}

			got, err := server.GetInspection(inspectionID).FeatureList()

			if err != nil {
				t.Fatalf("FeatureList() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("FeatureList() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestInspectionTaskRunner_FeatureListUninitialized verifies that FeatureList returns an error before SetInspectionType initializes available tasks.
func TestInspectionTaskRunner_FeatureListUninitialized(t *testing.T) {
	ioConfig := &inspectioncore.IOConfig{TemporaryFolder: t.TempDir()}
	server, err := NewServer(ioConfig)
	if err != nil {
		t.Fatalf("NewServer() unexpected error: %v", err)
	}
	runner := NewInspectionRunner(server, ioConfig, "uninitialized-inspection")

	got, err := runner.FeatureList()

	if err == nil {
		t.Fatalf("FeatureList() error = nil, want uninitialized error (got %+v)", got)
	}
	if !strings.Contains(err.Error(), "inspection type is not yet initialized") {
		t.Errorf("FeatureList() error = %q, want substring %q", err.Error(), "inspection type is not yet initialized")
	}
}
