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

package tracing

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var (
	errTaskFailed       = errors.New("task execution failed")
	errInspectionFailed = errors.New("inspection execution failed")

	_ coretask.TaskRunner  = (*mockTaskRunner)(nil)
	_ coretask.UntypedTask = (*mockTask)(nil)
)

type mockTaskRunner struct {
	interceptors []coretask.Interceptor
}

type mockTask struct {
	id taskid.UntypedTaskImplementationID
}

type inspectionTraceOutcome struct {
	InterceptorCount          int
	TracingActiveInInspection bool
	TracingActiveInTask       bool
	TaskActiveSpanMatched     bool
	TaskResult                any
	Spans                     []recordedSpan
}

type concurrentTraceOutcome struct {
	InterceptorCount  int
	DistinctSpanCount int
	TaskActiveFlags   []bool
	TaskSpanValid     []bool
	TaskErrs          []error
	Spans             []recordedSpan
}

type recordedSpan struct {
	Name                string
	Attributes          map[string]string
	StatusCode          codes.Code
	StatusDescription   string
	Events              []recordedSpanEvent
	HasValidSpanContext bool
	HasParent           bool
	ParentIsRoot        bool
	SameTraceAsRoot     bool
}

type recordedSpanEvent struct {
	Name    string
	Message string
}

// TestNewInspectionTraceInterceptor verifies root and task span recording, context propagation, and error handling.
func TestNewInspectionTraceInterceptor(t *testing.T) {
	testCases := []struct {
		name          string
		mode          inspectioncore.InspectionTaskModeType
		taskResult    any
		taskErr       error
		inspectionErr error
		wantTaskErr   error
		wantErr       error
		want          inspectionTraceOutcome
	}{
		// Records root and child task spans with active tracing context in run mode.
		{
			name:       "run mode success",
			mode:       inspectioncore.TaskModeRun,
			taskResult: "result",
			want: inspectionTraceOutcome{
				InterceptorCount:          1,
				TracingActiveInInspection: true,
				TracingActiveInTask:       true,
				TaskActiveSpanMatched:     true,
				TaskResult:                "result",
				Spans: []recordedSpan{
					{
						Name:                "test-task#default",
						Attributes:          map[string]string{"task_id": "test-task#default"},
						StatusCode:          codes.Unset,
						HasValidSpanContext: true,
						HasParent:           true,
						ParentIsRoot:        true,
						SameTraceAsRoot:     true,
					},
					{
						Name: "inspection-test-inspection-id",
						Attributes: map[string]string{
							"inspection_id": "test-inspection-id",
							"run_id":        "test-run-id",
							"mode":          "run",
						},
						StatusCode:          codes.Unset,
						HasValidSpanContext: true,
						SameTraceAsRoot:     true,
					},
				},
			},
		},
		// Records dry-run mode attribute on the root span alongside the child task span.
		{
			name:       "dry-run mode success",
			mode:       inspectioncore.TaskModeDryRun,
			taskResult: "dry-run-result",
			want: inspectionTraceOutcome{
				InterceptorCount:          1,
				TracingActiveInInspection: true,
				TracingActiveInTask:       true,
				TaskActiveSpanMatched:     true,
				TaskResult:                "dry-run-result",
				Spans: []recordedSpan{
					{
						Name:                "test-task#default",
						Attributes:          map[string]string{"task_id": "test-task#default"},
						StatusCode:          codes.Unset,
						HasValidSpanContext: true,
						HasParent:           true,
						ParentIsRoot:        true,
						SameTraceAsRoot:     true,
					},
					{
						Name: "inspection-test-inspection-id",
						Attributes: map[string]string{
							"inspection_id": "test-inspection-id",
							"run_id":        "test-run-id",
							"mode":          "dry-run",
						},
						StatusCode:          codes.Unset,
						HasValidSpanContext: true,
						SameTraceAsRoot:     true,
					},
				},
			},
		},
		// Records error status and exception event on the failing task span while leaving the root span unset.
		{
			name:        "task execution error",
			mode:        inspectioncore.TaskModeRun,
			taskErr:     errTaskFailed,
			wantTaskErr: errTaskFailed,
			want: inspectionTraceOutcome{
				InterceptorCount:          1,
				TracingActiveInInspection: true,
				TracingActiveInTask:       true,
				TaskActiveSpanMatched:     true,
				Spans: []recordedSpan{
					{
						Name:              "test-task#default",
						Attributes:        map[string]string{"task_id": "test-task#default"},
						StatusCode:        codes.Error,
						StatusDescription: errTaskFailed.Error(),
						Events: []recordedSpanEvent{
							{
								Name:    semconv.ExceptionEventName,
								Message: errTaskFailed.Error(),
							},
						},
						HasValidSpanContext: true,
						HasParent:           true,
						ParentIsRoot:        true,
						SameTraceAsRoot:     true,
					},
					{
						Name: "inspection-test-inspection-id",
						Attributes: map[string]string{
							"inspection_id": "test-inspection-id",
							"run_id":        "test-run-id",
							"mode":          "run",
						},
						StatusCode:          codes.Unset,
						HasValidSpanContext: true,
						SameTraceAsRoot:     true,
					},
				},
			},
		},
		// Records error status and exception event on the root span when inspection execution fails after a task succeeds.
		{
			name:          "inspection execution error",
			mode:          inspectioncore.TaskModeRun,
			taskResult:    "result",
			inspectionErr: errInspectionFailed,
			wantErr:       errInspectionFailed,
			want: inspectionTraceOutcome{
				InterceptorCount:          1,
				TracingActiveInInspection: true,
				TracingActiveInTask:       true,
				TaskActiveSpanMatched:     true,
				TaskResult:                "result",
				Spans: []recordedSpan{
					{
						Name:                "test-task#default",
						Attributes:          map[string]string{"task_id": "test-task#default"},
						StatusCode:          codes.Unset,
						HasValidSpanContext: true,
						HasParent:           true,
						ParentIsRoot:        true,
						SameTraceAsRoot:     true,
					},
					{
						Name: "inspection-test-inspection-id",
						Attributes: map[string]string{
							"inspection_id": "test-inspection-id",
							"run_id":        "test-run-id",
							"mode":          "run",
						},
						StatusCode:        codes.Error,
						StatusDescription: errInspectionFailed.Error(),
						Events: []recordedSpanEvent{
							{
								Name:    semconv.ExceptionEventName,
								Message: errInspectionFailed.Error(),
							},
						},
						HasValidSpanContext: true,
						SameTraceAsRoot:     true,
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tracer, exporter := newInMemoryTracer(t)
			interceptor := NewInspectionTraceInterceptor(tracer)
			mockRunner := &mockTaskRunner{}
			targetTask := &mockTask{
				id: taskid.NewDefaultImplementationID[any]("test-task"),
			}
			ctx := newInspectionTestContext(mockRunner, "test-inspection-id", "test-run-id", tc.mode)
			var (
				got            inspectionTraceOutcome
				gotTaskSpanCtx trace.SpanContext
				gotTaskErr     error
			)

			err := interceptor(ctx, &inspectioncore.InspectionRequest{}, func(inspCtx context.Context) error {
				got.InterceptorCount = len(mockRunner.interceptors)
				got.TracingActiveInInspection, _ = khictx.GetValue(inspCtx, inspectioncore.TracingActive)
				if len(mockRunner.interceptors) == 1 {
					got.TaskResult, gotTaskErr = mockRunner.interceptors[0](inspCtx, targetTask, func(taskCtx context.Context) (any, error) {
						got.TracingActiveInTask, _ = khictx.GetValue(taskCtx, inspectioncore.TracingActive)
						gotTaskSpanCtx = trace.SpanContextFromContext(taskCtx)
						return tc.taskResult, tc.taskErr
					})
				}
				return tc.inspectionErr
			})

			spans := exporter.GetSpans()
			got.TaskActiveSpanMatched = len(spans) > 0 && gotTaskSpanCtx.IsValid() && spans[0].SpanContext.SpanID() == gotTaskSpanCtx.SpanID()
			got.Spans = summarizeSpans(spans)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("interceptor() error = %v, want %v", err, tc.wantErr)
			}
			if !errors.Is(gotTaskErr, tc.wantTaskErr) {
				t.Errorf("task interceptor error = %v, want %v", gotTaskErr, tc.wantTaskErr)
			}
			if diff := gocmp.Diff(tc.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("inspection trace outcome mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestNewInspectionTraceInterceptorConcurrentTasks verifies concurrent task span creation shares the root trace safely.
func TestNewInspectionTraceInterceptorConcurrentTasks(t *testing.T) {
	tracer, exporter := newInMemoryTracer(t)
	interceptor := NewInspectionTraceInterceptor(tracer)
	mockRunner := &mockTaskRunner{}
	ctx := newInspectionTestContext(mockRunner, "concurrent-inspection", "concurrent-run", inspectioncore.TaskModeRun)
	taskIDs := []string{"task-alpha", "task-beta", "task-gamma"}
	got := concurrentTraceOutcome{
		TaskActiveFlags: make([]bool, len(taskIDs)),
		TaskSpanValid:   make([]bool, len(taskIDs)),
		TaskErrs:        make([]error, len(taskIDs)),
	}
	want := concurrentTraceOutcome{
		InterceptorCount:  1,
		DistinctSpanCount: 4,
		TaskActiveFlags:   []bool{true, true, true},
		TaskSpanValid:     []bool{true, true, true},
		TaskErrs:          []error{nil, nil, nil},
		Spans: []recordedSpan{
			{
				Name: "inspection-concurrent-inspection",
				Attributes: map[string]string{
					"inspection_id": "concurrent-inspection",
					"run_id":        "concurrent-run",
					"mode":          "run",
				},
				StatusCode:          codes.Unset,
				HasValidSpanContext: true,
				SameTraceAsRoot:     true,
			},
			{
				Name:                "task-alpha#default",
				Attributes:          map[string]string{"task_id": "task-alpha#default"},
				StatusCode:          codes.Unset,
				HasValidSpanContext: true,
				HasParent:           true,
				ParentIsRoot:        true,
				SameTraceAsRoot:     true,
			},
			{
				Name:                "task-beta#default",
				Attributes:          map[string]string{"task_id": "task-beta#default"},
				StatusCode:          codes.Unset,
				HasValidSpanContext: true,
				HasParent:           true,
				ParentIsRoot:        true,
				SameTraceAsRoot:     true,
			},
			{
				Name:                "task-gamma#default",
				Attributes:          map[string]string{"task_id": "task-gamma#default"},
				StatusCode:          codes.Unset,
				HasValidSpanContext: true,
				HasParent:           true,
				ParentIsRoot:        true,
				SameTraceAsRoot:     true,
			},
		},
	}

	err := interceptor(ctx, &inspectioncore.InspectionRequest{}, func(inspCtx context.Context) error {
		got.InterceptorCount = len(mockRunner.interceptors)
		if len(mockRunner.interceptors) != 1 {
			return nil
		}
		taskInterceptor := mockRunner.interceptors[0]
		entered := make(chan struct{}, len(taskIDs))
		release := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(len(taskIDs))
		for i, taskID := range taskIDs {
			targetTask := &mockTask{id: taskid.NewDefaultImplementationID[any](taskID)}
			go func(taskIndex int, task coretask.UntypedTask) {
				defer wg.Done()
				_, taskErr := taskInterceptor(inspCtx, task, func(taskCtx context.Context) (any, error) {
					got.TaskActiveFlags[taskIndex], _ = khictx.GetValue(taskCtx, inspectioncore.TracingActive)
					got.TaskSpanValid[taskIndex] = trace.SpanContextFromContext(taskCtx).IsValid()
					entered <- struct{}{}
					<-release
					return task.UntypedID().String(), nil
				})
				got.TaskErrs[taskIndex] = taskErr
			}(i, targetTask)
		}
		for range taskIDs {
			<-entered
		}
		close(release)
		wg.Wait()
		return nil
	})

	spans := exporter.GetSpans()
	got.DistinctSpanCount = countDistinctSpanIDs(spans)
	got.Spans = summarizeSpans(spans)
	slices.SortFunc(got.Spans, func(a, b recordedSpan) int {
		return cmp.Compare(a.Name, b.Name)
	})
	if err != nil {
		t.Errorf("interceptor() error = %v, want nil", err)
	}
	if diff := gocmp.Diff(want, got, cmpopts.EquateEmpty(), cmpopts.EquateErrors()); diff != "" {
		t.Errorf("concurrent trace outcome mismatch (-want +got):\n%s", diff)
	}
}

func (m *mockTaskRunner) Run(ctx context.Context) error {
	return nil
}

func (m *mockTaskRunner) TaskRunStatuses() map[string]coretask.TaskRunStatus {
	return nil
}

func (m *mockTaskRunner) Wait() <-chan interface{} {
	return nil
}

func (m *mockTaskRunner) Result() (*typedmap.ReadonlyTypedMap, error) {
	return nil, nil
}

func (m *mockTaskRunner) Tasks() []coretask.UntypedTask {
	return nil
}

func (m *mockTaskRunner) AddInterceptor(interceptor coretask.Interceptor) {
	m.interceptors = append(m.interceptors, interceptor)
}

func (m *mockTask) ResultType() reflect.Type {
	return reflect.TypeFor[any]()
}

func (m *mockTask) UntypedID() taskid.UntypedTaskImplementationID {
	return m.id
}

func (m *mockTask) Inputs() []coretask.InputSpec {
	return nil
}

func (m *mockTask) UntypedRun(ctx context.Context) (any, error) {
	return nil, nil
}

func (m *mockTask) Labels() *typedmap.ReadonlyTypedMap {
	return typedmap.NewTypedMap().AsReadonly()
}

// newInMemoryTracer creates a synchronous in-memory OpenTelemetry tracer and shuts down its provider on cleanup.
func newInMemoryTracer(t *testing.T) (trace.Tracer, *tracetest.InMemoryExporter) {
	t.Helper()
	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	t.Cleanup(func() {
		if err := tp.Shutdown(context.Background()); err != nil {
			t.Errorf("failed to shut down tracer provider: %v", err)
		}
	})
	return tp.Tracer("test-tracer"), exporter
}

// newInspectionTestContext builds an inspection context populated with required tracing metadata.
func newInspectionTestContext(runner coretask.TaskRunner, inspectionID, runID string, mode inspectioncore.InspectionTaskModeType) context.Context {
	ctx := context.Background()
	ctx = khictx.WithValue(ctx, inspectioncore.TaskRunner, runner)
	ctx = khictx.WithValue(ctx, inspectioncore.InspectionTaskInspectionID, inspectionID)
	ctx = khictx.WithValue(ctx, inspectioncore.InspectionTaskRunID, runID)
	ctx = khictx.WithValue(ctx, inspectioncore.InspectionTaskMode, mode)
	return ctx
}

// summarizeSpans projects recorded OpenTelemetry spans into deterministic summaries linked to the root span.
func summarizeSpans(spans []tracetest.SpanStub) []recordedSpan {
	var rootCtx trace.SpanContext
	for _, span := range spans {
		if !span.Parent.IsValid() {
			rootCtx = span.SpanContext
			break
		}
	}
	summaries := make([]recordedSpan, 0, len(spans))
	for _, span := range spans {
		summaries = append(summaries, summarizeSpan(span, rootCtx))
	}
	return summaries
}

// summarizeSpan converts a single SpanStub into a deterministic recordedSpan summary.
func summarizeSpan(span tracetest.SpanStub, rootCtx trace.SpanContext) recordedSpan {
	attrs := make(map[string]string, len(span.Attributes))
	for _, attr := range span.Attributes {
		attrs[string(attr.Key)] = attr.Value.AsString()
	}
	events := make([]recordedSpanEvent, 0, len(span.Events))
	for _, ev := range span.Events {
		var msg string
		for _, attr := range ev.Attributes {
			if attr.Key == semconv.ExceptionMessageKey {
				msg = attr.Value.AsString()
			}
		}
		events = append(events, recordedSpanEvent{
			Name:    ev.Name,
			Message: msg,
		})
	}
	return recordedSpan{
		Name:                span.Name,
		Attributes:          attrs,
		StatusCode:          span.Status.Code,
		StatusDescription:   span.Status.Description,
		Events:              events,
		HasValidSpanContext: span.SpanContext.IsValid(),
		HasParent:           span.Parent.IsValid(),
		ParentIsRoot:        rootCtx.IsValid() && span.Parent.SpanID() == rootCtx.SpanID() && span.Parent.TraceID() == rootCtx.TraceID(),
		SameTraceAsRoot:     rootCtx.IsValid() && span.SpanContext.TraceID() == rootCtx.TraceID(),
	}
}

// countDistinctSpanIDs counts unique span IDs across the recorded spans.
func countDistinctSpanIDs(spans []tracetest.SpanStub) int {
	seen := make(map[trace.SpanID]struct{}, len(spans))
	for _, span := range spans {
		seen[span.SpanContext.SpanID()] = struct{}{}
	}
	return len(seen)
}
