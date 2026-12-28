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

package metric

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

var _ MetricCollector = (*fakeMetricCollector)(nil)

type fakeMetricCollector struct {
	descriptor ResolvedDescriptor
	fragments  []*RawSeriesFragment
	lastReq    QueryRequest
}

func (f *fakeMetricCollector) EstimateSeriesCount(_ context.Context, req QueryRequest) (uint64, error) {
	f.lastReq = req
	return uint64(len(f.fragments)), nil
}

func (f *fakeMetricCollector) ResolveDescriptor(_ context.Context, req QueryRequest) (*ResolvedDescriptor, error) {
	f.lastReq = req
	desc := f.descriptor
	return &desc, nil
}

func (f *fakeMetricCollector) FetchTimeSeries(
	_ context.Context,
	req QueryRequest,
	onFragment func(*RawSeriesFragment) error,
) (*FetchSummary, error) {
	f.lastReq = req
	totalPoints := 0
	for _, frag := range f.fragments {
		if err := onFragment(frag); err != nil {
			return nil, err
		}
		batchPoints := len(frag.ScalarPoints) + len(frag.DistributionPoints)
		totalPoints += batchPoints
		if req.OnProgress != nil {
			req.OnProgress(totalPoints)
		}
	}
	return &FetchSummary{
		TotalSeries:        len(f.fragments),
		TotalPoints:        totalPoints,
		SkippedNotFound:    len(f.fragments) == 0,
		ResolvedDescriptor: f.descriptor,
	}, nil
}

// TestResourceLabelKey verifies that ResourceLabelKey applies ResourceLabelPrefix idempotently and preserves empty strings.
func TestResourceLabelKey(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		// Adds the resource prefix to a plain label name.
		{
			name:  "plain name",
			input: "pod_name",
			want:  "resource.pod_name",
		},
		// Keeps an already resource-prefixed label name unchanged.
		{
			name:  "already prefixed",
			input: "resource.pod_name",
			want:  "resource.pod_name",
		},
		// Preserves an empty label name instead of emitting a bare prefix.
		{
			name:  "empty string",
			input: "",
			want:  "",
		},
		// Prefixes a key that starts with the metric prefix rather than the resource prefix.
		{
			name:  "different prefix",
			input: "metric.pod_name",
			want:  "resource.metric.pod_name",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResourceLabelKey(tc.input)

			if got != tc.want {
				t.Errorf("ResourceLabelKey(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestMetricLabelKey verifies that MetricLabelKey applies MetricLabelPrefix idempotently and preserves empty strings.
func TestMetricLabelKey(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		// Adds the metric prefix to a plain label name.
		{
			name:  "plain name",
			input: "memory_type",
			want:  "metric.memory_type",
		},
		// Keeps an already metric-prefixed label name unchanged.
		{
			name:  "already prefixed",
			input: "metric.memory_type",
			want:  "metric.memory_type",
		},
		// Preserves an empty label name instead of emitting a bare prefix.
		{
			name:  "empty string",
			input: "",
			want:  "",
		},
		// Prefixes a key that starts with the resource prefix rather than the metric prefix.
		{
			name:  "different prefix",
			input: "resource.memory_type",
			want:  "metric.resource.memory_type",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := MetricLabelKey(tc.input)

			if got != tc.want {
				t.Errorf("MetricLabelKey(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestEnumStrings verifies that every metric enum String method formats known values and unknown fallbacks deterministically.
func TestEnumStrings(t *testing.T) {
	testCases := []struct {
		name   string
		string func() string
		want   string
	}{
		// Formats KindUnspecified.
		{name: "KindUnspecified", string: KindUnspecified.String, want: "unspecified"},
		// Formats KindGauge.
		{name: "KindGauge", string: KindGauge.String, want: "gauge"},
		// Formats KindDelta.
		{name: "KindDelta", string: KindDelta.String, want: "delta"},
		// Formats KindCumulative.
		{name: "KindCumulative", string: KindCumulative.String, want: "cumulative"},
		// Formats an unknown Kind fallback.
		{name: "KindUnknown", string: Kind(99).String, want: "Kind(99)"},
		// Formats ValueTypeUnspecified.
		{name: "ValueTypeUnspecified", string: ValueTypeUnspecified.String, want: "unspecified"},
		// Formats ValueTypeDouble.
		{name: "ValueTypeDouble", string: ValueTypeDouble.String, want: "double"},
		// Formats ValueTypeInt64.
		{name: "ValueTypeInt64", string: ValueTypeInt64.String, want: "int64"},
		// Formats ValueTypeDistribution.
		{name: "ValueTypeDistribution", string: ValueTypeDistribution.String, want: "distribution"},
		// Formats an unknown ValueType fallback.
		{name: "ValueTypeUnknown", string: ValueType(99).String, want: "ValueType(99)"},
		// Formats VisualizationUnspecified.
		{name: "VisualizationUnspecified", string: VisualizationUnspecified.String, want: "unspecified"},
		// Formats VisualizationLine.
		{name: "VisualizationLine", string: VisualizationLine.String, want: "line"},
		// Formats VisualizationHeatmap.
		{name: "VisualizationHeatmap", string: VisualizationHeatmap.String, want: "heatmap"},
		// Formats an unknown VisualizationType fallback.
		{name: "VisualizationUnknown", string: VisualizationType(99).String, want: "VisualizationType(99)"},
		// Formats TransformUnspecified.
		{name: "TransformUnspecified", string: TransformUnspecified.String, want: "unspecified"},
		// Formats TransformRaw.
		{name: "TransformRaw", string: TransformRaw.String, want: "raw"},
		// Formats TransformRate.
		{name: "TransformRate", string: TransformRate.String, want: "rate"},
		// Formats TransformDelta.
		{name: "TransformDelta", string: TransformDelta.String, want: "delta"},
		// Formats an unknown Transform fallback.
		{name: "TransformUnknown", string: Transform(99).String, want: "Transform(99)"},
		// Formats ReducerUnspecified.
		{name: "ReducerUnspecified", string: ReducerUnspecified.String, want: "unspecified"},
		// Formats ReducerNone.
		{name: "ReducerNone", string: ReducerNone.String, want: "none"},
		// Formats ReducerSum.
		{name: "ReducerSum", string: ReducerSum.String, want: "sum"},
		// Formats ReducerMean.
		{name: "ReducerMean", string: ReducerMean.String, want: "mean"},
		// Formats ReducerMin.
		{name: "ReducerMin", string: ReducerMin.String, want: "min"},
		// Formats ReducerMax.
		{name: "ReducerMax", string: ReducerMax.String, want: "max"},
		// Formats ReducerCount.
		{name: "ReducerCount", string: ReducerCount.String, want: "count"},
		// Formats ReducerPercentile50.
		{name: "ReducerPercentile50", string: ReducerPercentile50.String, want: "percentile_50"},
		// Formats ReducerPercentile95.
		{name: "ReducerPercentile95", string: ReducerPercentile95.String, want: "percentile_95"},
		// Formats ReducerPercentile99.
		{name: "ReducerPercentile99", string: ReducerPercentile99.String, want: "percentile_99"},
		// Formats ReducerDistributionSum.
		{name: "ReducerDistributionSum", string: ReducerDistributionSum.String, want: "distribution_sum"},
		// Formats an unknown Reducer fallback.
		{name: "ReducerUnknown", string: Reducer(99).String, want: "Reducer(99)"},
		// Formats BucketOptionsUnspecified.
		{name: "BucketOptionsUnspecified", string: BucketOptionsUnspecified.String, want: "unspecified"},
		// Formats BucketOptionsExplicit.
		{name: "BucketOptionsExplicit", string: BucketOptionsExplicit.String, want: "explicit"},
		// Formats BucketOptionsLinear.
		{name: "BucketOptionsLinear", string: BucketOptionsLinear.String, want: "linear"},
		// Formats BucketOptionsExponential.
		{name: "BucketOptionsExponential", string: BucketOptionsExponential.String, want: "exponential"},
		// Formats an unknown BucketOptionsKind fallback.
		{name: "BucketOptionsUnknown", string: BucketOptionsKind(99).String, want: "BucketOptionsKind(99)"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.string()

			if got != tc.want {
				t.Errorf("%s.String() = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

// TestMetricCollector_StreamingContract verifies that MetricCollector implementations resolve descriptors, estimate series, stream scalar and distribution fragments, and propagate callback errors.
func TestMetricCollector_StreamingContract(t *testing.T) {
	startTime := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	endTime := startTime.Add(5 * time.Minute)
	descriptor := ResolvedDescriptor{
		MetricType:        "kubernetes.io/container/cpu/core_usage_time",
		DisplayName:       "CPU usage time",
		SourceProvider:    "cloud_monitoring",
		ResourceType:      "k8s_container",
		Kind:              KindCumulative,
		ValueType:         ValueTypeDouble,
		Unit:              "s",
		SamplePeriodNs:    int64(time.Minute),
		IngestDelayNs:     int64(2 * time.Minute),
		PermissionWarning: "",
	}
	scalarFragment := &RawSeriesFragment{
		MetricType: descriptor.MetricType,
		Descriptor: descriptor,
		Labels: map[string]string{
			ResourceLabelKey("pod_name"):  "web-0",
			MetricLabelKey("memory_type"): "non-evictable",
		},
		ScalarPoints: []ScalarPoint{
			{
				StartTimeNs: startTime.UnixNano(),
				EndTimeNs:   startTime.Add(time.Minute).UnixNano(),
				DoubleValue: 0.75,
				Int64Value:  0,
			},
		},
		HasInWindow: true,
	}
	distFragment := &RawSeriesFragment{
		MetricType: "kubernetes.io/pod/request_latency",
		Descriptor: ResolvedDescriptor{
			MetricType:     "kubernetes.io/pod/request_latency",
			DisplayName:    "Request latency",
			SourceProvider: "cloud_monitoring",
			ResourceType:   "k8s_pod",
			Kind:           KindDelta,
			ValueType:      ValueTypeDistribution,
			Unit:           "ms",
		},
		Labels: map[string]string{
			ResourceLabelKey("pod_name"): "web-0",
		},
		DistributionPoints: []DistributionPoint{
			{
				StartTimeNs: startTime.UnixNano(),
				EndTimeNs:   endTime.Add(-time.Minute).UnixNano(),
				BucketOptions: BucketOptions{
					Kind:             BucketOptionsExplicit,
					NumFiniteBuckets: 2,
					Width:            0,
					Offset:           0,
					GrowthFactor:     0,
					Scale:            0,
					Bounds:           []float64{10, 50, 100},
				},
				Count:        3,
				Mean:         40,
				BucketCounts: []uint64{1, 1, 1, 0},
			},
		},
		HasInWindow: true,
	}
	template := BindingTemplateSpec{
		DefaultGroupBy:   []string{ResourceLabelKey("pod_name")},
		DefaultTransform: TransformRate,
		DefaultReducer:   ReducerSum,
		Visualization:    VisualizationLine,
		DisplayUnit:      "cores",
		ZeroBasedYAxis:   true,
	}

	var collector MetricCollector = &fakeMetricCollector{
		descriptor: descriptor,
		fragments:  []*RawSeriesFragment{scalarFragment, distFragment},
	}
	var progressCounts []int
	req := QueryRequest{
		ProjectID:    "test-project",
		MetricType:   descriptor.MetricType,
		ResourceType: descriptor.ResourceType,
		ExtraFilter:  `resource.labels.cluster_name = "prod"`,
		LabelFilters: []LabelFilter{
			{
				Key:   ResourceLabelKey("namespace_name"),
				Value: "default",
			},
		},
		StartTime:  startTime,
		EndTime:    endTime,
		Descriptor: descriptor,
		OnProgress: func(fetchedPoints int) {
			progressCounts = append(progressCounts, fetchedPoints)
		},
	}

	ctx := t.Context()
	gotCount, err := collector.EstimateSeriesCount(ctx, req)
	if err != nil {
		t.Fatalf("EstimateSeriesCount() unexpected error: %v", err)
	}
	gotDescriptor, err := collector.ResolveDescriptor(ctx, req)
	if err != nil {
		t.Fatalf("ResolveDescriptor() unexpected error: %v", err)
	}
	var received []*RawSeriesFragment
	gotSummary, err := collector.FetchTimeSeries(ctx, req, func(frag *RawSeriesFragment) error {
		received = append(received, frag)
		return nil
	})
	if err != nil {
		t.Fatalf("FetchTimeSeries() unexpected error: %v", err)
	}

	if gotCount != 2 {
		t.Errorf("EstimateSeriesCount() = %d, want 2", gotCount)
	}
	if diff := cmp.Diff(&descriptor, gotDescriptor); diff != "" {
		t.Errorf("ResolveDescriptor() mismatch (-want +got):\n%s", diff)
	}
	wantSummary := &FetchSummary{
		TotalSeries:        2,
		TotalPoints:        2,
		SkippedNotFound:    false,
		ResolvedDescriptor: descriptor,
	}
	if diff := cmp.Diff(wantSummary, gotSummary); diff != "" {
		t.Errorf("FetchTimeSeries() summary mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]*RawSeriesFragment{scalarFragment, distFragment}, received); diff != "" {
		t.Errorf("FetchTimeSeries() fragments mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]int{1, 2}, progressCounts); diff != "" {
		t.Errorf("OnProgress counts mismatch (-want +got):\n%s", diff)
	}
	for _, frag := range received {
		for _, groupKey := range template.DefaultGroupBy {
			if frag.Labels[groupKey] == "" {
				t.Errorf("fragment %q missing BindingTemplateSpec DefaultGroupBy label %q", frag.MetricType, groupKey)
			}
		}
	}
}

// TestMetricCollector_PropagatesFragmentError verifies that FetchTimeSeries aborts streaming and returns errors from onFragment.
func TestMetricCollector_PropagatesFragmentError(t *testing.T) {
	wantErr := errors.New("consumer stopped")
	var collector MetricCollector = &fakeMetricCollector{
		fragments: []*RawSeriesFragment{
			{
				MetricType:  "test.metric/a",
				HasInWindow: true,
			},
			{
				MetricType:  "test.metric/b",
				HasInWindow: true,
			},
		},
	}
	seen := 0

	gotSummary, err := collector.FetchTimeSeries(t.Context(), QueryRequest{ProjectID: "test-project"}, func(_ *RawSeriesFragment) error {
		seen++
		return wantErr
	})

	if !errors.Is(err, wantErr) {
		t.Fatalf("FetchTimeSeries() error = %v, want %v", err, wantErr)
	}
	if gotSummary != nil {
		t.Errorf("FetchTimeSeries() summary = %+v, want nil on callback error", gotSummary)
	}
	if seen != 1 {
		t.Errorf("onFragment call count = %d, want 1", seen)
	}
}
