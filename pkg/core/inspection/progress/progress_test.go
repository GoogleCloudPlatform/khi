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

package progress

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
)

// TestResolveTitle verifies task display title resolution from explicit labels and shortened task IDs.
func TestResolveTitle(t *testing.T) {
	testCases := []struct {
		name      string
		baseID    string
		hash      string
		opts      []coretask.LabelOpt
		wantTitle string
	}{
		{
			name:      "explicit progress title label",
			baseID:    "khi.google.com/inspection/googlecloudcommon/list-log-entries",
			hash:      "k8s_audit",
			opts:      []coretask.LabelOpt{coretask.WithTitle("Fetch k8s_audit logs")},
			wantTitle: "Fetch k8s_audit logs",
		},
		{
			name:      "strip khi.google.com/inspection/ prefix with hash",
			baseID:    "khi.google.com/inspection/googlecloudcommon/list-log-entries",
			hash:      "k8s_audit",
			opts:      nil,
			wantTitle: "googlecloudcommon/list-log-entries#k8s_audit",
		},
		{
			name:      "strip khi.google.com/inspection/ prefix",
			baseID:    "khi.google.com/inspection/commonlogk8saudit/manifest-generator",
			opts:      nil,
			wantTitle: "commonlogk8saudit/manifest-generator",
		},
		{
			name:      "strip khi.google.com/ prefix",
			baseID:    "khi.google.com/core/config-loader",
			opts:      nil,
			wantTitle: "core/config-loader",
		},
		{
			name:      "custom task ID without prefix",
			baseID:    "custom-task-id",
			opts:      nil,
			wantTitle: "custom-task-id",
		},
		// Falls back to the shortened task ID when the explicit title label is empty.
		{
			name:      "empty title label falls back to shortened ID",
			baseID:    "khi.google.com/inspection/googlecloudcommon/list-log-entries",
			hash:      "k8s_audit",
			opts:      []coretask.LabelOpt{coretask.WithTitle("")},
			wantTitle: "googlecloudcommon/list-log-entries#k8s_audit",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var id taskid.TaskImplementationID[any]
			if tc.hash != "" {
				id = taskid.NewImplementationID(taskid.NewTaskReference[any](tc.baseID), tc.hash)
			} else {
				id = taskid.NewDefaultImplementationID[any](tc.baseID)
			}
			task := coretask.DefineConstant[any](id, nil, tc.opts...)

			got := ResolveTitle(task)
			if got != tc.wantTitle {
				t.Errorf("ResolveTitle() = %q, want %q", got, tc.wantTitle)
			}
		})
	}
}

// TestContextPropagationAndReport verifies context binding, progress reporting, and no-op fallbacks.
func TestContextPropagationAndReport(t *testing.T) {
	testCases := []struct {
		name        string
		setupCtx    func(taskProgress *inspectionmetadata.TaskProgressMetadata) context.Context
		action      func(ctx context.Context)
		want        inspectionmetadata.TaskProgressSnapshot
		wantContext inspectionmetadata.TaskProgressSnapshot
	}{
		// Reports ratio and message onto the TaskProgressMetadata attached to the context.
		{
			name: "Report updates ratio and message on populated context",
			setupCtx: func(taskProgress *inspectionmetadata.TaskProgressMetadata) context.Context {
				return WithContext(context.Background(), taskProgress)
			},
			action: func(ctx context.Context) {
				Report(ctx, 0.5, "Halfway done")
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "test-task",
				Label:   "test-task",
				Message: "Halfway done",
				Ratio:   0.5,
			},
			wantContext: inspectionmetadata.TaskProgressSnapshot{
				ID:      "test-task",
				Label:   "test-task",
				Message: "Halfway done",
				Ratio:   0.5,
			},
		},
		// Switches a previously determinate progress to indeterminate with a new message.
		{
			name: "ReportIndeterminate sets indeterminate flag and message",
			setupCtx: func(taskProgress *inspectionmetadata.TaskProgressMetadata) context.Context {
				return WithContext(context.Background(), taskProgress)
			},
			action: func(ctx context.Context) {
				Report(ctx, 0.5, "Halfway done")
				ReportIndeterminate(ctx, "Searching resources...")
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:            "test-task",
				Label:         "test-task",
				Message:       "Searching resources...",
				Indeterminate: true,
			},
			wantContext: inspectionmetadata.TaskProgressSnapshot{
				ID:            "test-task",
				Label:         "test-task",
				Message:       "Searching resources...",
				Indeterminate: true,
			},
		},
		// Ignores updates and preserves the immutable no-op snapshot when context has no progress bound.
		{
			name: "FromContext and Report on empty context safely no-op without panic",
			setupCtx: func(_ *inspectionmetadata.TaskProgressMetadata) context.Context {
				return context.Background()
			},
			action: func(ctx context.Context) {
				Report(ctx, 0.8, "No panic on empty context")
				ReportIndeterminate(ctx, "No indeterminate mutation")
				FromContext(ctx).SetLabel("mutated")
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:    "test-task",
				Label: "test-task",
			},
			wantContext: inspectionmetadata.TaskProgressSnapshot{
				ID:    "noop",
				Label: "noop",
			},
		},
		// Returns the unmodified no-op metadata when WithContext is explicitly called with a nil pointer.
		{
			name: "WithContext with nil metadata falls back to unmodified noop metadata",
			setupCtx: func(_ *inspectionmetadata.TaskProgressMetadata) context.Context {
				return WithContext(context.Background(), nil)
			},
			action: func(ctx context.Context) {
				Report(ctx, 0.8, "Ignored by noop")
				ReportIndeterminate(ctx, "Ignored indeterminate")
				FromContext(ctx).SetLabel("mutated")
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:    "test-task",
				Label: "test-task",
			},
			wantContext: inspectionmetadata.TaskProgressSnapshot{
				ID:    "noop",
				Label: "noop",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			taskProgress := inspectionmetadata.NewTaskProgressMetadata("test-task")
			ctx := tc.setupCtx(taskProgress)

			tc.action(ctx)

			if diff := cmp.Diff(tc.want, taskProgress.Snapshot()); diff != "" {
				t.Errorf("taskProgress.Snapshot() mismatch (-want +got):\n%s", diff)
			}
			gotContextMeta := FromContext(ctx)
			if gotContextMeta == nil {
				t.Fatal("FromContext() returned nil, want non-nil no-op instance")
			}
			if diff := cmp.Diff(tc.wantContext, gotContextMeta.Snapshot()); diff != "" {
				t.Errorf("FromContext(ctx).Snapshot() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestTaskInterceptor verifies progress metadata attachment, context cancellation, and task resolution across normal, error, and degraded contexts.
func TestTaskInterceptor(t *testing.T) {
	errTaskFailed := errors.New("task failed")
	newReadyProgress := func() *inspectionmetadata.Progress {
		prog := inspectionmetadata.NewProgress()
		prog.SetTotalTaskCount(1)
		return prog
	}

	type taskInterceptorSnapshots struct {
		InFlightTask inspectionmetadata.TaskProgressSnapshot
		InFlight     inspectionmetadata.ProgressSnapshot
		After        inspectionmetadata.ProgressSnapshot
	}

	testCases := []struct {
		name          string
		setupCtx      func(t *testing.T) (context.Context, *inspectionmetadata.Progress)
		taskResult    any
		taskErr       error
		wantResult    any
		wantErr       error
		wantSnapshots taskInterceptorSnapshots
	}{
		// Attaches task progress during execution, cancels taskCtx, and resolves the task on success.
		{
			name: "attaches progress, cancels task context on exit, and resolves task",
			setupCtx: func(_ *testing.T) (context.Context, *inspectionmetadata.Progress) {
				prog := newReadyProgress()
				md := typedmap.NewTypedMap()
				typedmap.Set(md, inspectionmetadata.ProgressMetadataKey, prog)
				ctx := khictx.WithValue(context.Background(), inspectionmetadata.MapContextKey, md.AsReadonly())
				return ctx, prog
			},
			taskResult: "ok",
			wantResult: "ok",
			wantSnapshots: taskInterceptorSnapshots{
				InFlightTask: inspectionmetadata.TaskProgressSnapshot{
					ID:      "test-task#default",
					Label:   "Test Task",
					Message: "in progress",
					Ratio:   0.5,
				},
				InFlight: inspectionmetadata.ProgressSnapshot{
					Phase: inspectionmetadata.TaskPhaseRunning,
					TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
						ID:      "Total",
						Label:   "Total",
						Message: "0 of 1 tasks complete",
					},
					TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{
						{
							ID:      "test-task#default",
							Label:   "Test Task",
							Message: "in progress",
							Ratio:   0.5,
						},
					},
				},
				After: inspectionmetadata.ProgressSnapshot{
					Phase: inspectionmetadata.TaskPhaseRunning,
					TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
						ID:      "Total",
						Label:   "Total",
						Message: "1 of 1 tasks complete",
						Ratio:   1,
					},
					TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{},
				},
			},
		},
		// Propagates task errors while still cancelling taskCtx and resolving the task in Progress.
		{
			name: "propagates task error while still cancelling context and resolving task",
			setupCtx: func(_ *testing.T) (context.Context, *inspectionmetadata.Progress) {
				prog := newReadyProgress()
				md := typedmap.NewTypedMap()
				typedmap.Set(md, inspectionmetadata.ProgressMetadataKey, prog)
				ctx := khictx.WithValue(context.Background(), inspectionmetadata.MapContextKey, md.AsReadonly())
				return ctx, prog
			},
			taskResult: "partial",
			taskErr:    errTaskFailed,
			wantResult: "partial",
			wantErr:    errTaskFailed,
			wantSnapshots: taskInterceptorSnapshots{
				InFlightTask: inspectionmetadata.TaskProgressSnapshot{
					ID:      "test-task#default",
					Label:   "Test Task",
					Message: "in progress",
					Ratio:   0.5,
				},
				InFlight: inspectionmetadata.ProgressSnapshot{
					Phase: inspectionmetadata.TaskPhaseRunning,
					TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
						ID:      "Total",
						Label:   "Total",
						Message: "0 of 1 tasks complete",
					},
					TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{
						{
							ID:      "test-task#default",
							Label:   "Test Task",
							Message: "in progress",
							Ratio:   0.5,
						},
					},
				},
				After: inspectionmetadata.ProgressSnapshot{
					Phase: inspectionmetadata.TaskPhaseRunning,
					TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
						ID:      "Total",
						Label:   "Total",
						Message: "1 of 1 tasks complete",
						Ratio:   1,
					},
					TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{},
				},
			},
		},
		// Runs next with a cancelable context and no-op progress when the metadata map is absent.
		{
			name: "executes safely when metadata map is absent from context",
			setupCtx: func(_ *testing.T) (context.Context, *inspectionmetadata.Progress) {
				return context.Background(), newReadyProgress()
			},
			taskResult: "ok",
			wantResult: "ok",
			wantSnapshots: taskInterceptorSnapshots{
				InFlightTask: inspectionmetadata.TaskProgressSnapshot{
					ID:    "noop",
					Label: "noop",
				},
				InFlight: inspectionmetadata.ProgressSnapshot{
					Phase: inspectionmetadata.TaskPhaseRunning,
					TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
						ID:      "Total",
						Label:   "Total",
						Message: "0 of 1 tasks complete",
					},
					TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{},
				},
				After: inspectionmetadata.ProgressSnapshot{
					Phase: inspectionmetadata.TaskPhaseRunning,
					TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
						ID:      "Total",
						Label:   "Total",
						Message: "0 of 1 tasks complete",
					},
					TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{},
				},
			},
		},
		// Runs next with a cancelable context and no-op progress when ProgressMetadataKey is missing from the metadata map.
		{
			name: "executes safely when ProgressMetadataKey is absent from metadata map",
			setupCtx: func(_ *testing.T) (context.Context, *inspectionmetadata.Progress) {
				md := typedmap.NewTypedMap()
				ctx := khictx.WithValue(context.Background(), inspectionmetadata.MapContextKey, md.AsReadonly())
				return ctx, newReadyProgress()
			},
			taskResult: "ok",
			wantResult: "ok",
			wantSnapshots: taskInterceptorSnapshots{
				InFlightTask: inspectionmetadata.TaskProgressSnapshot{
					ID:    "noop",
					Label: "noop",
				},
				InFlight: inspectionmetadata.ProgressSnapshot{
					Phase: inspectionmetadata.TaskPhaseRunning,
					TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
						ID:      "Total",
						Label:   "Total",
						Message: "0 of 1 tasks complete",
					},
					TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{},
				},
				After: inspectionmetadata.ProgressSnapshot{
					Phase: inspectionmetadata.TaskPhaseRunning,
					TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
						ID:      "Total",
						Label:   "Total",
						Message: "0 of 1 tasks complete",
					},
					TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{},
				},
			},
		},
		// Runs next with no-op progress when Progress has already transitioned out of RUNNING.
		{
			name: "executes safely when progress is already cancelled",
			setupCtx: func(t *testing.T) (context.Context, *inspectionmetadata.Progress) {
				t.Helper()
				prog := newReadyProgress()
				if err := prog.MarkCancelled(); err != nil {
					t.Fatalf("prog.MarkCancelled() unexpected error: %v", err)
				}
				md := typedmap.NewTypedMap()
				typedmap.Set(md, inspectionmetadata.ProgressMetadataKey, prog)
				ctx := khictx.WithValue(context.Background(), inspectionmetadata.MapContextKey, md.AsReadonly())
				return ctx, prog
			},
			taskResult: "ok",
			wantResult: "ok",
			wantSnapshots: taskInterceptorSnapshots{
				InFlightTask: inspectionmetadata.TaskProgressSnapshot{
					ID:    "noop",
					Label: "noop",
				},
				InFlight: inspectionmetadata.ProgressSnapshot{
					Phase: inspectionmetadata.TaskPhaseCancelled,
					TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
						ID:      "Total",
						Label:   "Total",
						Message: "0 of 1 tasks complete",
					},
					TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{},
				},
				After: inspectionmetadata.ProgressSnapshot{
					Phase: inspectionmetadata.TaskPhaseCancelled,
					TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
						ID:      "Total",
						Label:   "Total",
						Message: "0 of 1 tasks complete",
					},
					TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, prog := tc.setupCtx(t)
			taskID := taskid.NewDefaultImplementationID[any]("test-task")
			task := coretask.DefineConstant[any](taskID, nil, coretask.WithTitle("Test Task"))

			var capturedCtx context.Context
			var gotSnapshots taskInterceptorSnapshots

			gotResult, err := TaskInterceptor(ctx, task, func(tCtx context.Context) (any, error) {
				capturedCtx = tCtx
				Report(tCtx, 0.5, "in progress")
				gotSnapshots.InFlightTask = FromContext(tCtx).Snapshot()
				gotSnapshots.InFlight = prog.Snapshot()
				return tc.taskResult, tc.taskErr
			})
			gotSnapshots.After = prog.Snapshot()

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("TaskInterceptor() error = %v, want %v", err, tc.wantErr)
			}
			if gotResult != tc.wantResult {
				t.Errorf("TaskInterceptor() result = %v, want %v", gotResult, tc.wantResult)
			}
			if !errors.Is(capturedCtx.Err(), context.Canceled) {
				t.Errorf("capturedCtx.Err() = %v, want %v", capturedCtx.Err(), context.Canceled)
			}
			if diff := cmp.Diff(tc.wantSnapshots, gotSnapshots); diff != "" {
				t.Errorf("TaskInterceptor() snapshots mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestTaskInterceptorStopsUnfinishedTracker verifies TaskInterceptor cancels taskCtx and stops unfinished background Tracker goroutines on exit.
func TestTaskInterceptorStopsUnfinishedTracker(t *testing.T) {
	prog := inspectionmetadata.NewProgress()
	prog.SetTotalTaskCount(1)
	md := typedmap.NewTypedMap()
	typedmap.Set(md, inspectionmetadata.ProgressMetadataKey, prog)
	ctx := khictx.WithValue(context.Background(), inspectionmetadata.MapContextKey, md.AsReadonly())
	task := coretask.DefineConstant[any](taskid.NewDefaultImplementationID[any]("test-task"), nil, coretask.WithTitle("Test Task"))

	var capturedCtxErr error
	var inFlightSnap inspectionmetadata.ProgressSnapshot
	var gotResult any
	var gotErr error

	synctest.Test(t, func(t *testing.T) {
		var capturedCtx context.Context
		gotResult, gotErr = TaskInterceptor(ctx, task, func(tCtx context.Context) (any, error) {
			capturedCtx = tCtx
			tracker := NewTracker(tCtx, 100, WithUnit("logs"))
			tracker.Inc()
			inFlightSnap = prog.Snapshot()
			return "ok", nil
		})
		synctest.Wait()
		capturedCtxErr = capturedCtx.Err()
	})

	if gotErr != nil {
		t.Fatalf("TaskInterceptor() unexpected error: %v", gotErr)
	}
	if gotResult != "ok" {
		t.Errorf("TaskInterceptor() result = %v, want %q", gotResult, "ok")
	}
	if !errors.Is(capturedCtxErr, context.Canceled) {
		t.Errorf("capturedCtx.Err() = %v, want %v", capturedCtxErr, context.Canceled)
	}
	wantInFlight := inspectionmetadata.ProgressSnapshot{
		Phase: inspectionmetadata.TaskPhaseRunning,
		TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
			ID:      "Total",
			Label:   "Total",
			Message: "0 of 1 tasks complete",
		},
		TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{
			{
				ID:      "test-task#default",
				Label:   "Test Task",
				Message: "0/100 logs",
				Ratio:   0,
			},
		},
	}
	if diff := cmp.Diff(wantInFlight, inFlightSnap); diff != "" {
		t.Errorf("in-flight Progress.Snapshot() mismatch (-want +got):\n%s", diff)
	}
	wantAfter := inspectionmetadata.ProgressSnapshot{
		Phase: inspectionmetadata.TaskPhaseRunning,
		TotalProgress: &inspectionmetadata.TaskProgressSnapshot{
			ID:      "Total",
			Label:   "Total",
			Message: "1 of 1 tasks complete",
			Ratio:   1,
		},
		TaskProgresses: []inspectionmetadata.TaskProgressSnapshot{},
	}
	if diff := cmp.Diff(wantAfter, prog.Snapshot()); diff != "" {
		t.Errorf("post-exit Progress.Snapshot() mismatch (-want +got):\n%s", diff)
	}
}
