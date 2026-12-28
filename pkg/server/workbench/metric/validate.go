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

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
)

// ValidateQueryCombination verifies that a metric's kind, value type, transform, reducer, and groupBy keys form a valid query.
func ValidateQueryCombination(
	kind apiv1.MetricKind,
	valueType apiv1.MetricValueType,
	transform apiv1.MetricTransform,
	reducer apiv1.MetricReducer,
	groupBy []string,
) error {
	if err := validateMetricKind(kind); err != nil {
		return err
	}
	if err := validateMetricValueType(valueType); err != nil {
		return err
	}
	if err := validateMetricTransform(transform); err != nil {
		return err
	}
	if err := validateMetricReducer(reducer); err != nil {
		return err
	}
	if reducer == apiv1.MetricReducer_METRIC_REDUCER_NONE && len(groupBy) > 0 {
		return fmt.Errorf("reducer %v cannot be used with non-empty group_by", reducer)
	}
	if valueType == apiv1.MetricValueType_METRIC_VALUE_TYPE_DISTRIBUTION {
		return validateDistributionQuery(kind, transform, reducer)
	}
	return validateScalarQuery(kind, valueType, transform, reducer)
}

func validateMetricKind(kind apiv1.MetricKind) error {
	switch kind {
	case apiv1.MetricKind_METRIC_KIND_GAUGE,
		apiv1.MetricKind_METRIC_KIND_DELTA,
		apiv1.MetricKind_METRIC_KIND_CUMULATIVE:
		return nil
	default:
		return fmt.Errorf("invalid metric kind: %v", kind)
	}
}

func validateMetricValueType(valueType apiv1.MetricValueType) error {
	switch valueType {
	case apiv1.MetricValueType_METRIC_VALUE_TYPE_DOUBLE,
		apiv1.MetricValueType_METRIC_VALUE_TYPE_INT64,
		apiv1.MetricValueType_METRIC_VALUE_TYPE_DISTRIBUTION:
		return nil
	default:
		return fmt.Errorf("invalid metric value type: %v", valueType)
	}
}

func validateMetricTransform(transform apiv1.MetricTransform) error {
	switch transform {
	case apiv1.MetricTransform_METRIC_TRANSFORM_RAW,
		apiv1.MetricTransform_METRIC_TRANSFORM_RATE,
		apiv1.MetricTransform_METRIC_TRANSFORM_DELTA:
		return nil
	default:
		return fmt.Errorf("invalid metric transform: %v", transform)
	}
}

func validateMetricReducer(reducer apiv1.MetricReducer) error {
	switch reducer {
	case apiv1.MetricReducer_METRIC_REDUCER_NONE,
		apiv1.MetricReducer_METRIC_REDUCER_SUM,
		apiv1.MetricReducer_METRIC_REDUCER_MEAN,
		apiv1.MetricReducer_METRIC_REDUCER_MIN,
		apiv1.MetricReducer_METRIC_REDUCER_MAX,
		apiv1.MetricReducer_METRIC_REDUCER_COUNT,
		apiv1.MetricReducer_METRIC_REDUCER_P50,
		apiv1.MetricReducer_METRIC_REDUCER_P95,
		apiv1.MetricReducer_METRIC_REDUCER_P99,
		apiv1.MetricReducer_METRIC_REDUCER_DISTRIBUTION_SUM:
		return nil
	default:
		return fmt.Errorf("invalid metric reducer: %v", reducer)
	}
}

func validateDistributionQuery(
	kind apiv1.MetricKind,
	transform apiv1.MetricTransform,
	reducer apiv1.MetricReducer,
) error {
	if reducer != apiv1.MetricReducer_METRIC_REDUCER_DISTRIBUTION_SUM {
		return fmt.Errorf(
			"distribution metric requires reducer %v, got %v",
			apiv1.MetricReducer_METRIC_REDUCER_DISTRIBUTION_SUM,
			reducer,
		)
	}
	switch kind {
	case apiv1.MetricKind_METRIC_KIND_GAUGE:
		if transform != apiv1.MetricTransform_METRIC_TRANSFORM_RAW {
			return fmt.Errorf("distribution metric with kind %v does not support transform %v", kind, transform)
		}
	case apiv1.MetricKind_METRIC_KIND_DELTA:
		if transform != apiv1.MetricTransform_METRIC_TRANSFORM_DELTA {
			return fmt.Errorf("distribution metric with kind %v does not support transform %v", kind, transform)
		}
	case apiv1.MetricKind_METRIC_KIND_CUMULATIVE:
		if transform == apiv1.MetricTransform_METRIC_TRANSFORM_RATE {
			return fmt.Errorf("distribution metric with kind %v does not support transform %v", kind, transform)
		}
	}
	return nil
}

func validateScalarQuery(
	kind apiv1.MetricKind,
	valueType apiv1.MetricValueType,
	transform apiv1.MetricTransform,
	reducer apiv1.MetricReducer,
) error {
	if reducer == apiv1.MetricReducer_METRIC_REDUCER_DISTRIBUTION_SUM {
		return fmt.Errorf("scalar metric with value type %v does not support reducer %v", valueType, reducer)
	}
	// Cumulative scalars support RAW, DELTA, and RATE, so only GAUGE and DELTA restrict transforms.
	switch kind {
	case apiv1.MetricKind_METRIC_KIND_GAUGE:
		if transform != apiv1.MetricTransform_METRIC_TRANSFORM_RAW {
			return fmt.Errorf("scalar metric with kind %v and value type %v does not support transform %v", kind, valueType, transform)
		}
	case apiv1.MetricKind_METRIC_KIND_DELTA:
		if transform == apiv1.MetricTransform_METRIC_TRANSFORM_RAW {
			return fmt.Errorf("scalar metric with kind %v and value type %v does not support transform %v", kind, valueType, transform)
		}
	}
	return nil
}
