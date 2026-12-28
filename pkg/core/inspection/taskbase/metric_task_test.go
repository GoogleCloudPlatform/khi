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

package inspectiontaskbase

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// TestDefineMetricFeatureTask verifies that DefineMetricFeatureTask attaches FeatureTaskSpec and extra labels and waits for all declared dependencies.
func TestDefineMetricFeatureTask(t *testing.T) {
	extraLabelKey := coretask.NewTaskLabelKey[string]("metric-feature-test.extra")
	dep1ID := taskid.NewDefaultImplementationID[struct{}]("metric-feature-test.dep1")
	dep2ID := taskid.NewDefaultImplementationID[struct{}]("metric-feature-test.dep2")
	featureID := taskid.NewDefaultImplementationID[struct{}]("metric-feature-test.feature")

	var mu sync.Mutex
	var completedDeps []string
	var featureRanAfter []string
	dep1Task := coretask.Define(dep1ID, func(_ *coretask.Binder) func(context.Context) (struct{}, error) {
		return func(_ context.Context) (struct{}, error) {
			mu.Lock()
			completedDeps = append(completedDeps, "dep1")
			mu.Unlock()
			return struct{}{}, nil
		}
	})
	dep2Task := coretask.Define(dep2ID, func(_ *coretask.Binder) func(context.Context) (struct{}, error) {
		return func(_ context.Context) (struct{}, error) {
			mu.Lock()
			completedDeps = append(completedDeps, "dep2")
			mu.Unlock()
			return struct{}{}, nil
		}
	})
	spec := inspectioncore.FeatureTaskSpec{
		Title:          "Cluster CPU Metrics",
		Description:    "CPU utilization time series for cluster nodes and pods.",
		Order:          350,
		DefaultEnabled: true,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainCoreKubernetes,
			inspectioncore.CostLight,
		},
		Notes: []inspectioncore.FeatureNote{
			{
				Icon:    "monitoring",
				Label:   "Metric query",
				Tooltip: "Queries time-series metrics for the inspection window.",
			},
		},
	}

	featureTask := DefineMetricFeatureTask(
		featureID,
		[]coretask.Dependency{dep1ID.Ref(), dep2ID.Ref()},
		spec,
		coretask.WithLabelValue(extraLabelKey, "extra-value"),
	)
	resolved, err := coretask.ResolveGraph(
		[]coretask.UntypedTask{featureTask},
		[]coretask.UntypedTask{dep1Task, dep2Task, featureTask},
		nil,
	)
	if err != nil {
		t.Fatalf("ResolveGraph() unexpected error: %v", err)
	}
	runner, err := coretask.NewLocalRunner(resolved)
	if err != nil {
		t.Fatalf("NewLocalRunner() unexpected error: %v", err)
	}
	runner.AddInterceptor(func(ctx context.Context, task coretask.UntypedTask, next func(context.Context) (any, error)) (any, error) {
		if task.UntypedID().String() == featureID.String() {
			mu.Lock()
			featureRanAfter = append([]string(nil), completedDeps...)
			mu.Unlock()
		}
		return next(ctx)
	})
	if err := runner.Run(t.Context()); err != nil {
		t.Fatalf("runner.Run() unexpected error: %v", err)
	}
	<-runner.Wait()
	if _, err := runner.Result(); err != nil {
		t.Fatalf("runner.Result() unexpected error: %v", err)
	}

	type labelSummary struct {
		FeatureFlag    bool
		Title          string
		Description    string
		Order          int
		DefaultEnabled bool
		Labels         []inspectioncore.FeatureLabel
		Notes          []inspectioncore.FeatureNote
		Extra          string
	}
	labels := featureTask.Labels()
	gotLabels := labelSummary{
		FeatureFlag:    typedmap.GetOrDefault(labels, inspectioncore.LabelKeyInspectionFeatureFlag, false),
		Title:          typedmap.GetOrDefault(labels, inspectioncore.LabelKeyFeatureTaskTitle, ""),
		Description:    typedmap.GetOrDefault(labels, inspectioncore.LabelKeyFeatureTaskDescription, ""),
		Order:          typedmap.GetOrDefault(labels, inspectioncore.LabelKeyFeatureTaskOrder, 0),
		DefaultEnabled: typedmap.GetOrDefault(labels, inspectioncore.LabelKeyInspectionDefaultFeatureFlag, false),
		Labels:         typedmap.GetOrDefault(labels, inspectioncore.LabelKeyFeatureTaskLabels, nil),
		Notes:          typedmap.GetOrDefault(labels, inspectioncore.LabelKeyFeatureTaskNotes, nil),
		Extra:          typedmap.GetOrDefault(labels, extraLabelKey, ""),
	}
	wantLabels := labelSummary{
		FeatureFlag:    true,
		Title:          "Cluster CPU Metrics",
		Description:    "CPU utilization time series for cluster nodes and pods.",
		Order:          350,
		DefaultEnabled: true,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainCoreKubernetes,
			inspectioncore.CostLight,
		},
		Notes: []inspectioncore.FeatureNote{
			{
				Icon:    "monitoring",
				Label:   "Metric query",
				Tooltip: "Queries time-series metrics for the inspection window.",
			},
		},
		Extra: "extra-value",
	}
	if diff := cmp.Diff(wantLabels, gotLabels); diff != "" {
		t.Errorf("feature task labels mismatch (-want +got):\n%s", diff)
	}
	wantInputs := []string{
		"ordering metric-feature-test.dep1",
		"ordering metric-feature-test.dep2",
	}
	if diff := cmp.Diff(wantInputs, describeInputs(featureTask.Inputs())); diff != "" {
		t.Errorf("feature task inputs mismatch (-want +got):\n%s", diff)
	}
	if len(featureRanAfter) != 2 {
		t.Errorf("feature task ran after %v, want both dep1 and dep2 completed first", featureRanAfter)
	}
}

// TestMetricTags_ActiveGraphResolution verifies that FromActiveGraph consumers wait for active metric ingester and binder tasks without pulling inactive ones.
func TestMetricTags_ActiveGraphResolution(t *testing.T) {
	testCases := []struct {
		name            string
		selectFeature   bool
		wantBoundRefIDs []string
		wantRunOrder    []string
	}{
		// Runs ingester and binder before the downstream consumer when the metric feature is selected.
		{
			name:          "metric feature selected",
			selectFeature: true,
			wantBoundRefIDs: []string{
				"metric-tag-test.binder",
				"metric-tag-test.consumer",
				"metric-tag-test.feature",
				"metric-tag-test.ingester",
			},
			wantRunOrder: []string{"ingester", "binder", "consumer"},
		},
		// Omits both ingester and binder from the resolved graph when no metric feature is selected.
		{
			name:          "metric feature not selected",
			selectFeature: false,
			wantBoundRefIDs: []string{
				"metric-tag-test.consumer",
			},
			wantRunOrder: []string{"consumer"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ingesterID := taskid.NewDefaultImplementationID[struct{}]("metric-tag-test.ingester")
			binderID := taskid.NewDefaultImplementationID[struct{}]("metric-tag-test.binder")
			featureID := taskid.NewDefaultImplementationID[struct{}]("metric-tag-test.feature")
			consumerID := taskid.NewDefaultImplementationID[struct{}]("metric-tag-test.consumer")

			var mu sync.Mutex
			var runOrder []string
			record := func(step string) {
				mu.Lock()
				runOrder = append(runOrder, step)
				mu.Unlock()
			}
			ingesterTask := coretask.Define(ingesterID, func(_ *coretask.Binder) func(context.Context) (struct{}, error) {
				return func(_ context.Context) (struct{}, error) {
					record("ingester")
					return struct{}{}, nil
				}
			}, coretask.ProvidesTag(TagMetricIngester))
			binderTask := coretask.Define(binderID, func(b *coretask.Binder) func(context.Context) (struct{}, error) {
				coretask.After(b, ingesterID.Ref())
				return func(_ context.Context) (struct{}, error) {
					record("binder")
					return struct{}{}, nil
				}
			}, coretask.ProvidesTag(TagMetricBinder))
			featureTask := DefineMetricFeatureTask(
				featureID,
				[]coretask.Dependency{binderID.Ref()},
				inspectioncore.FeatureTaskSpec{
					Title:       "Test Metric Feature",
					Description: "Test metric time series.",
				},
			)
			consumerTask := coretask.Define(consumerID, func(b *coretask.Binder) func(context.Context) (struct{}, error) {
				coretask.After(b, TagMetricIngester.Ref(coretask.FromActiveGraph))
				coretask.After(b, TagMetricBinder.Ref(coretask.FromActiveGraph))
				return func(_ context.Context) (struct{}, error) {
					record("consumer")
					return struct{}{}, nil
				}
			})

			available := []coretask.UntypedTask{ingesterTask, binderTask, featureTask, consumerTask}
			initial := []coretask.UntypedTask{consumerTask}
			if tc.selectFeature {
				initial = append(initial, featureTask)
			}

			resolved, err := coretask.ResolveGraph(initial, available, nil)
			if err != nil {
				t.Fatalf("ResolveGraph() unexpected error: %v", err)
			}
			runner, err := coretask.NewLocalRunner(resolved)
			if err != nil {
				t.Fatalf("NewLocalRunner() unexpected error: %v", err)
			}
			if err := runner.Run(t.Context()); err != nil {
				t.Fatalf("runner.Run() unexpected error: %v", err)
			}
			<-runner.Wait()
			if _, err := runner.Result(); err != nil {
				t.Fatalf("runner.Result() unexpected error: %v", err)
			}

			gotBound := make([]string, 0, len(resolved.GetAll()))
			for _, task := range resolved.GetAll() {
				gotBound = append(gotBound, task.UntypedID().ReferenceIDString())
			}
			slices.Sort(gotBound)
			if diff := cmp.Diff(tc.wantBoundRefIDs, gotBound); diff != "" {
				t.Errorf("resolved bound tasks mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantRunOrder, runOrder); diff != "" {
				t.Errorf("execution order mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
