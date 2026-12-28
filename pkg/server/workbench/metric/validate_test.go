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
	"strings"
	"testing"

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
)

// TestValidateQueryCombination_InvalidEnums verifies that unspecified and out-of-range enum values are rejected.
func TestValidateQueryCombination_InvalidEnums(t *testing.T) {
	testCases := []struct {
		name          string
		kind          apiv1.MetricKind
		valueType     apiv1.MetricValueType
		transform     apiv1.MetricTransform
		reducer       apiv1.MetricReducer
		wantErrSubstr string
	}{
		// Rejects METRIC_KIND_UNSPECIFIED.
		{
			name:          "kind unspecified",
			kind:          apiv1.MetricKind_METRIC_KIND_UNSPECIFIED,
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			transform:     apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_SUM,
			wantErrSubstr: "invalid metric kind",
		},
		// Rejects positive out-of-range MetricKind value.
		{
			name:          "kind unknown positive",
			kind:          apiv1.MetricKind(99),
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			transform:     apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_SUM,
			wantErrSubstr: "invalid metric kind",
		},
		// Rejects negative out-of-range MetricKind value.
		{
			name:          "kind unknown negative",
			kind:          apiv1.MetricKind(-1),
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			transform:     apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_SUM,
			wantErrSubstr: "invalid metric kind",
		},
		// Rejects METRIC_VALUE_TYPE_UNSPECIFIED.
		{
			name:          "value type unspecified",
			kind:          apiv1.MetricKind_METRIC_KIND_GAUGE,
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_UNSPECIFIED,
			transform:     apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_SUM,
			wantErrSubstr: "invalid metric value type",
		},
		// Rejects positive out-of-range MetricValueType value.
		{
			name:          "value type unknown positive",
			kind:          apiv1.MetricKind_METRIC_KIND_GAUGE,
			valueType:     apiv1.MetricValueType(99),
			transform:     apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_SUM,
			wantErrSubstr: "invalid metric value type",
		},
		// Rejects negative out-of-range MetricValueType value.
		{
			name:          "value type unknown negative",
			kind:          apiv1.MetricKind_METRIC_KIND_GAUGE,
			valueType:     apiv1.MetricValueType(-1),
			transform:     apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_SUM,
			wantErrSubstr: "invalid metric value type",
		},
		// Rejects METRIC_TRANSFORM_UNSPECIFIED.
		{
			name:          "transform unspecified",
			kind:          apiv1.MetricKind_METRIC_KIND_GAUGE,
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			transform:     apiv1.MetricTransform_METRIC_TRANSFORM_UNSPECIFIED,
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_SUM,
			wantErrSubstr: "invalid metric transform",
		},
		// Rejects positive out-of-range MetricTransform value.
		{
			name:          "transform unknown positive",
			kind:          apiv1.MetricKind_METRIC_KIND_GAUGE,
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			transform:     apiv1.MetricTransform(99),
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_SUM,
			wantErrSubstr: "invalid metric transform",
		},
		// Rejects negative out-of-range MetricTransform value.
		{
			name:          "transform unknown negative",
			kind:          apiv1.MetricKind_METRIC_KIND_GAUGE,
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			transform:     apiv1.MetricTransform(-1),
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_SUM,
			wantErrSubstr: "invalid metric transform",
		},
		// Rejects METRIC_REDUCER_UNSPECIFIED.
		{
			name:          "reducer unspecified",
			kind:          apiv1.MetricKind_METRIC_KIND_GAUGE,
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			transform:     apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_UNSPECIFIED,
			wantErrSubstr: "invalid metric reducer",
		},
		// Rejects positive out-of-range MetricReducer value.
		{
			name:          "reducer unknown positive",
			kind:          apiv1.MetricKind_METRIC_KIND_GAUGE,
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			transform:     apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			reducer:       apiv1.MetricReducer(99),
			wantErrSubstr: "invalid metric reducer",
		},
		// Rejects negative out-of-range MetricReducer value.
		{
			name:          "reducer unknown negative",
			kind:          apiv1.MetricKind_METRIC_KIND_GAUGE,
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			transform:     apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			reducer:       apiv1.MetricReducer(-1),
			wantErrSubstr: "invalid metric reducer",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateQueryCombination(tc.kind, tc.valueType, tc.transform, tc.reducer, nil)

			if err == nil {
				t.Fatalf("ValidateQueryCombination() = nil, want error containing %q", tc.wantErrSubstr)
			}
			if !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("ValidateQueryCombination() error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
			}
		})
	}
}

// TestValidateQueryCombination_GroupByConstraints verifies that METRIC_REDUCER_NONE rejects non-empty groupBy while aggregating reducers accept non-empty groupBy.
func TestValidateQueryCombination_GroupByConstraints(t *testing.T) {
	testCases := []struct {
		name          string
		valueType     apiv1.MetricValueType
		reducer       apiv1.MetricReducer
		groupBy       []string
		wantErr       bool
		wantErrSubstr string
	}{
		// Allows METRIC_REDUCER_NONE with nil groupBy.
		{
			name:      "none with nil group_by",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_NONE,
			groupBy:   nil,
			wantErr:   false,
		},
		// Allows METRIC_REDUCER_NONE with empty non-nil groupBy slice.
		{
			name:      "none with empty group_by",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_NONE,
			groupBy:   []string{},
			wantErr:   false,
		},
		// Rejects METRIC_REDUCER_NONE with a single groupBy key.
		{
			name:          "none with single group_by",
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_NONE,
			groupBy:       []string{"resource.pod_name"},
			wantErr:       true,
			wantErrSubstr: "group_by",
		},
		// Rejects METRIC_REDUCER_NONE with multiple groupBy keys.
		{
			name:          "none with multiple group_by",
			valueType:     apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:       apiv1.MetricReducer_METRIC_REDUCER_NONE,
			groupBy:       []string{"resource.namespace_name", "resource.pod_name"},
			wantErr:       true,
			wantErrSubstr: "group_by",
		},
		// Allows scalar aggregating reducer with non-empty groupBy.
		{
			name:      "sum with group_by",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_SUM,
			groupBy:   []string{"resource.pod_name"},
			wantErr:   false,
		},
		// Allows distribution sum reducer with non-empty groupBy.
		{
			name:      "distribution sum with group_by",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DISTRIBUTION,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_DISTRIBUTION_SUM,
			groupBy:   []string{"resource.node_name"},
			wantErr:   false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateQueryCombination(
				apiv1.MetricKind_METRIC_KIND_GAUGE,
				tc.valueType,
				apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
				tc.reducer,
				tc.groupBy,
			)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("ValidateQueryCombination() = nil, want error containing %q", tc.wantErrSubstr)
				}
				if !strings.Contains(err.Error(), tc.wantErrSubstr) {
					t.Errorf("ValidateQueryCombination() error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
				}
				return
			}
			if err != nil {
				t.Errorf("ValidateQueryCombination() unexpected error: %v", err)
			}
		})
	}
}

// TestValidateQueryCombination_DistributionTransforms verifies the full Kind x Transform compatibility matrix for distribution metrics.
func TestValidateQueryCombination_DistributionTransforms(t *testing.T) {
	testCases := []struct {
		name      string
		kind      apiv1.MetricKind
		transform apiv1.MetricTransform
		wantErr   bool
	}{
		// Accepts GAUGE distribution with RAW transform.
		{
			name:      "gauge raw",
			kind:      apiv1.MetricKind_METRIC_KIND_GAUGE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			wantErr:   false,
		},
		// Rejects GAUGE distribution with DELTA transform.
		{
			name:      "gauge delta",
			kind:      apiv1.MetricKind_METRIC_KIND_GAUGE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_DELTA,
			wantErr:   true,
		},
		// Rejects GAUGE distribution with RATE transform.
		{
			name:      "gauge rate",
			kind:      apiv1.MetricKind_METRIC_KIND_GAUGE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RATE,
			wantErr:   true,
		},
		// Rejects DELTA distribution with RAW transform.
		{
			name:      "delta raw",
			kind:      apiv1.MetricKind_METRIC_KIND_DELTA,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			wantErr:   true,
		},
		// Accepts DELTA distribution with DELTA transform.
		{
			name:      "delta delta",
			kind:      apiv1.MetricKind_METRIC_KIND_DELTA,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_DELTA,
			wantErr:   false,
		},
		// Rejects DELTA distribution with RATE transform.
		{
			name:      "delta rate",
			kind:      apiv1.MetricKind_METRIC_KIND_DELTA,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RATE,
			wantErr:   true,
		},
		// Accepts CUMULATIVE distribution with RAW transform.
		{
			name:      "cumulative raw",
			kind:      apiv1.MetricKind_METRIC_KIND_CUMULATIVE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			wantErr:   false,
		},
		// Accepts CUMULATIVE distribution with DELTA transform.
		{
			name:      "cumulative delta",
			kind:      apiv1.MetricKind_METRIC_KIND_CUMULATIVE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_DELTA,
			wantErr:   false,
		},
		// Rejects CUMULATIVE distribution with RATE transform.
		{
			name:      "cumulative rate",
			kind:      apiv1.MetricKind_METRIC_KIND_CUMULATIVE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RATE,
			wantErr:   true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateQueryCombination(
				tc.kind,
				apiv1.MetricValueType_METRIC_VALUE_TYPE_DISTRIBUTION,
				tc.transform,
				apiv1.MetricReducer_METRIC_REDUCER_DISTRIBUTION_SUM,
				nil,
			)

			if (err != nil) != tc.wantErr {
				t.Errorf("ValidateQueryCombination() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

// TestValidateQueryCombination_DistributionRejectsScalarReducers verifies that every scalar reducer is rejected for distribution metrics.
func TestValidateQueryCombination_DistributionRejectsScalarReducers(t *testing.T) {
	testCases := []struct {
		name    string
		reducer apiv1.MetricReducer
	}{
		// Rejects NONE reducer on distribution metric.
		{
			name:    "none",
			reducer: apiv1.MetricReducer_METRIC_REDUCER_NONE,
		},
		// Rejects SUM reducer on distribution metric.
		{
			name:    "sum",
			reducer: apiv1.MetricReducer_METRIC_REDUCER_SUM,
		},
		// Rejects MEAN reducer on distribution metric.
		{
			name:    "mean",
			reducer: apiv1.MetricReducer_METRIC_REDUCER_MEAN,
		},
		// Rejects MIN reducer on distribution metric.
		{
			name:    "min",
			reducer: apiv1.MetricReducer_METRIC_REDUCER_MIN,
		},
		// Rejects MAX reducer on distribution metric.
		{
			name:    "max",
			reducer: apiv1.MetricReducer_METRIC_REDUCER_MAX,
		},
		// Rejects COUNT reducer on distribution metric.
		{
			name:    "count",
			reducer: apiv1.MetricReducer_METRIC_REDUCER_COUNT,
		},
		// Rejects P50 reducer on distribution metric.
		{
			name:    "p50",
			reducer: apiv1.MetricReducer_METRIC_REDUCER_P50,
		},
		// Rejects P95 reducer on distribution metric.
		{
			name:    "p95",
			reducer: apiv1.MetricReducer_METRIC_REDUCER_P95,
		},
		// Rejects P99 reducer on distribution metric.
		{
			name:    "p99",
			reducer: apiv1.MetricReducer_METRIC_REDUCER_P99,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateQueryCombination(
				apiv1.MetricKind_METRIC_KIND_GAUGE,
				apiv1.MetricValueType_METRIC_VALUE_TYPE_DISTRIBUTION,
				apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
				tc.reducer,
				nil,
			)

			if err == nil {
				t.Fatalf("ValidateQueryCombination() = nil for distribution with reducer %v, want error", tc.reducer)
			}
			if !strings.Contains(err.Error(), "requires reducer") {
				t.Errorf("ValidateQueryCombination() error = %q, want substring %q", err.Error(), "requires reducer")
			}
		})
	}
}

// TestValidateQueryCombination_ScalarTransforms verifies the full Kind x Transform matrix for both DOUBLE and INT64 scalar metrics.
func TestValidateQueryCombination_ScalarTransforms(t *testing.T) {
	testCases := []struct {
		name      string
		valueType apiv1.MetricValueType
		kind      apiv1.MetricKind
		transform apiv1.MetricTransform
		wantErr   bool
	}{
		// Accepts DOUBLE GAUGE with RAW transform.
		{
			name:      "double gauge raw",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			kind:      apiv1.MetricKind_METRIC_KIND_GAUGE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			wantErr:   false,
		},
		// Rejects DOUBLE GAUGE with DELTA transform.
		{
			name:      "double gauge delta",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			kind:      apiv1.MetricKind_METRIC_KIND_GAUGE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_DELTA,
			wantErr:   true,
		},
		// Rejects DOUBLE GAUGE with RATE transform.
		{
			name:      "double gauge rate",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			kind:      apiv1.MetricKind_METRIC_KIND_GAUGE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RATE,
			wantErr:   true,
		},
		// Rejects DOUBLE DELTA with RAW transform.
		{
			name:      "double delta raw",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			kind:      apiv1.MetricKind_METRIC_KIND_DELTA,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			wantErr:   true,
		},
		// Accepts DOUBLE DELTA with DELTA transform.
		{
			name:      "double delta delta",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			kind:      apiv1.MetricKind_METRIC_KIND_DELTA,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_DELTA,
			wantErr:   false,
		},
		// Accepts DOUBLE DELTA with RATE transform.
		{
			name:      "double delta rate",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			kind:      apiv1.MetricKind_METRIC_KIND_DELTA,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RATE,
			wantErr:   false,
		},
		// Accepts DOUBLE CUMULATIVE with RAW transform.
		{
			name:      "double cumulative raw",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			kind:      apiv1.MetricKind_METRIC_KIND_CUMULATIVE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			wantErr:   false,
		},
		// Accepts DOUBLE CUMULATIVE with DELTA transform.
		{
			name:      "double cumulative delta",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			kind:      apiv1.MetricKind_METRIC_KIND_CUMULATIVE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_DELTA,
			wantErr:   false,
		},
		// Accepts DOUBLE CUMULATIVE with RATE transform.
		{
			name:      "double cumulative rate",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			kind:      apiv1.MetricKind_METRIC_KIND_CUMULATIVE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RATE,
			wantErr:   false,
		},
		// Accepts INT64 GAUGE with RAW transform.
		{
			name:      "int64 gauge raw",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			kind:      apiv1.MetricKind_METRIC_KIND_GAUGE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			wantErr:   false,
		},
		// Rejects INT64 GAUGE with DELTA transform.
		{
			name:      "int64 gauge delta",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			kind:      apiv1.MetricKind_METRIC_KIND_GAUGE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_DELTA,
			wantErr:   true,
		},
		// Rejects INT64 GAUGE with RATE transform.
		{
			name:      "int64 gauge rate",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			kind:      apiv1.MetricKind_METRIC_KIND_GAUGE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RATE,
			wantErr:   true,
		},
		// Rejects INT64 DELTA with RAW transform.
		{
			name:      "int64 delta raw",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			kind:      apiv1.MetricKind_METRIC_KIND_DELTA,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			wantErr:   true,
		},
		// Accepts INT64 DELTA with DELTA transform.
		{
			name:      "int64 delta delta",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			kind:      apiv1.MetricKind_METRIC_KIND_DELTA,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_DELTA,
			wantErr:   false,
		},
		// Accepts INT64 DELTA with RATE transform.
		{
			name:      "int64 delta rate",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			kind:      apiv1.MetricKind_METRIC_KIND_DELTA,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RATE,
			wantErr:   false,
		},
		// Accepts INT64 CUMULATIVE with RAW transform.
		{
			name:      "int64 cumulative raw",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			kind:      apiv1.MetricKind_METRIC_KIND_CUMULATIVE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
			wantErr:   false,
		},
		// Accepts INT64 CUMULATIVE with DELTA transform.
		{
			name:      "int64 cumulative delta",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			kind:      apiv1.MetricKind_METRIC_KIND_CUMULATIVE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_DELTA,
			wantErr:   false,
		},
		// Accepts INT64 CUMULATIVE with RATE transform.
		{
			name:      "int64 cumulative rate",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			kind:      apiv1.MetricKind_METRIC_KIND_CUMULATIVE,
			transform: apiv1.MetricTransform_METRIC_TRANSFORM_RATE,
			wantErr:   false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateQueryCombination(
				tc.kind,
				tc.valueType,
				tc.transform,
				apiv1.MetricReducer_METRIC_REDUCER_SUM,
				nil,
			)

			if (err != nil) != tc.wantErr {
				t.Errorf("ValidateQueryCombination() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

// TestValidateQueryCombination_ScalarReducers verifies that every scalar reducer is accepted and DISTRIBUTION_SUM is rejected for both DOUBLE and INT64 metrics.
func TestValidateQueryCombination_ScalarReducers(t *testing.T) {
	testCases := []struct {
		name      string
		valueType apiv1.MetricValueType
		reducer   apiv1.MetricReducer
		wantErr   bool
	}{
		// Accepts NONE reducer on DOUBLE metric.
		{
			name:      "double none",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_NONE,
			wantErr:   false,
		},
		// Accepts SUM reducer on DOUBLE metric.
		{
			name:      "double sum",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_SUM,
			wantErr:   false,
		},
		// Accepts MEAN reducer on DOUBLE metric.
		{
			name:      "double mean",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_MEAN,
			wantErr:   false,
		},
		// Accepts MIN reducer on DOUBLE metric.
		{
			name:      "double min",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_MIN,
			wantErr:   false,
		},
		// Accepts MAX reducer on DOUBLE metric.
		{
			name:      "double max",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_MAX,
			wantErr:   false,
		},
		// Accepts COUNT reducer on DOUBLE metric.
		{
			name:      "double count",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_COUNT,
			wantErr:   false,
		},
		// Accepts P50 reducer on DOUBLE metric.
		{
			name:      "double p50",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_P50,
			wantErr:   false,
		},
		// Accepts P95 reducer on DOUBLE metric.
		{
			name:      "double p95",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_P95,
			wantErr:   false,
		},
		// Accepts P99 reducer on DOUBLE metric.
		{
			name:      "double p99",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_P99,
			wantErr:   false,
		},
		// Rejects DISTRIBUTION_SUM reducer on DOUBLE metric.
		{
			name:      "double distribution sum",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_DISTRIBUTION_SUM,
			wantErr:   true,
		},
		// Accepts NONE reducer on INT64 metric.
		{
			name:      "int64 none",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_NONE,
			wantErr:   false,
		},
		// Accepts SUM reducer on INT64 metric.
		{
			name:      "int64 sum",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_SUM,
			wantErr:   false,
		},
		// Accepts MEAN reducer on INT64 metric.
		{
			name:      "int64 mean",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_MEAN,
			wantErr:   false,
		},
		// Accepts MIN reducer on INT64 metric.
		{
			name:      "int64 min",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_MIN,
			wantErr:   false,
		},
		// Accepts MAX reducer on INT64 metric.
		{
			name:      "int64 max",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_MAX,
			wantErr:   false,
		},
		// Accepts COUNT reducer on INT64 metric.
		{
			name:      "int64 count",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_COUNT,
			wantErr:   false,
		},
		// Accepts P50 reducer on INT64 metric.
		{
			name:      "int64 p50",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_P50,
			wantErr:   false,
		},
		// Accepts P95 reducer on INT64 metric.
		{
			name:      "int64 p95",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_P95,
			wantErr:   false,
		},
		// Accepts P99 reducer on INT64 metric.
		{
			name:      "int64 p99",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_P99,
			wantErr:   false,
		},
		// Rejects DISTRIBUTION_SUM reducer on INT64 metric.
		{
			name:      "int64 distribution sum",
			valueType: apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
			reducer:   apiv1.MetricReducer_METRIC_REDUCER_DISTRIBUTION_SUM,
			wantErr:   true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateQueryCombination(
				apiv1.MetricKind_METRIC_KIND_GAUGE,
				tc.valueType,
				apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
				tc.reducer,
				nil,
			)

			if (err != nil) != tc.wantErr {
				t.Errorf("ValidateQueryCombination() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
