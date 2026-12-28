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
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// Compile-time contract references for exported provider-agnostic model types used by downstream collector and task packages.
var (
	_ MetricCollector
	_ LabelFilter
	_ BucketOptions
	_ ScalarPoint
	_ DistributionPoint
	_ RawSeriesFragment
	_ ResolvedDescriptor
	_ QueryRequest
	_ FetchSummary
	_ BindingTemplateSpec
)

// TestResourceLabelKey verifies that ResourceLabelKey applies ResourceLabelPrefix idempotently.
func TestResourceLabelKey(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		// Prepends the resource prefix when given an unprefixed label name.
		{
			name:  "plain name",
			input: "pod_name",
			want:  "resource.pod_name",
		},
		// Keeps an already resource-prefixed label name unchanged without double-prefixing.
		{
			name:  "already prefixed",
			input: "resource.pod_name",
			want:  "resource.pod_name",
		},
		// Prepends the resource prefix when the name starts with a different prefix.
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

// TestMetricLabelKey verifies that MetricLabelKey applies MetricLabelPrefix idempotently.
func TestMetricLabelKey(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		// Prepends the metric prefix when given an unprefixed label name.
		{
			name:  "plain name",
			input: "memory_type",
			want:  "metric.memory_type",
		},
		// Keeps an already metric-prefixed label name unchanged without double-prefixing.
		{
			name:  "already prefixed",
			input: "metric.memory_type",
			want:  "metric.memory_type",
		},
		// Prepends the metric prefix when the name starts with a different prefix.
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

// TestEnumStrings verifies that every metric enum String method formats all known values and unknown numeric fallbacks deterministically.
func TestEnumStrings(t *testing.T) {
	testCases := []struct {
		name   string
		values []fmt.Stringer
		want   []string
	}{
		// Formats all Kind enum variants and an out-of-range fallback value into canonical lowercase names.
		{
			name:   "Kind",
			values: []fmt.Stringer{KindUnspecified, KindGauge, KindDelta, KindCumulative, Kind(99)},
			want:   []string{"unspecified", "gauge", "delta", "cumulative", "Kind(99)"},
		},
		// Formats all ValueType enum variants and an out-of-range fallback value into canonical lowercase names.
		{
			name:   "ValueType",
			values: []fmt.Stringer{ValueTypeUnspecified, ValueTypeDouble, ValueTypeInt64, ValueTypeDistribution, ValueType(99)},
			want:   []string{"unspecified", "double", "int64", "distribution", "ValueType(99)"},
		},
		// Formats all VisualizationType enum variants and an out-of-range fallback value into canonical lowercase names.
		{
			name:   "VisualizationType",
			values: []fmt.Stringer{VisualizationUnspecified, VisualizationLine, VisualizationHeatmap, VisualizationType(99)},
			want:   []string{"unspecified", "line", "heatmap", "VisualizationType(99)"},
		},
		// Formats all Transform enum variants and an out-of-range fallback value into canonical lowercase names.
		{
			name:   "Transform",
			values: []fmt.Stringer{TransformUnspecified, TransformRaw, TransformRate, TransformDelta, Transform(99)},
			want:   []string{"unspecified", "raw", "rate", "delta", "Transform(99)"},
		},
		// Formats all Reducer enum variants and an out-of-range fallback value into canonical lowercase names.
		{
			name: "Reducer",
			values: []fmt.Stringer{
				ReducerUnspecified,
				ReducerNone,
				ReducerSum,
				ReducerMean,
				ReducerMin,
				ReducerMax,
				ReducerCount,
				ReducerPercentile50,
				ReducerPercentile95,
				ReducerPercentile99,
				ReducerDistributionSum,
				Reducer(99),
			},
			want: []string{
				"unspecified",
				"none",
				"sum",
				"mean",
				"min",
				"max",
				"count",
				"percentile_50",
				"percentile_95",
				"percentile_99",
				"distribution_sum",
				"Reducer(99)",
			},
		},
		// Formats all BucketOptionsKind enum variants and an out-of-range fallback value into canonical lowercase names.
		{
			name:   "BucketOptionsKind",
			values: []fmt.Stringer{BucketOptionsUnspecified, BucketOptionsExplicit, BucketOptionsLinear, BucketOptionsExponential, BucketOptionsKind(99)},
			want:   []string{"unspecified", "explicit", "linear", "exponential", "BucketOptionsKind(99)"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := make([]string, len(tc.values))
			for i, v := range tc.values {
				got[i] = v.String()
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("%s.String() mismatch (-want +got):\n%s", tc.name, diff)
			}
		})
	}
}
