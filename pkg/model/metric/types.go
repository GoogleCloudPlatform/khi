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
	"strings"
	"time"
)

const (
	// ResourceLabelPrefix is the canonical namespace prefix for monitored resource labels.
	ResourceLabelPrefix = "resource."
	// MetricLabelPrefix is the canonical namespace prefix for metric labels.
	MetricLabelPrefix = "metric."
)

const (
	// KindUnspecified represents an unspecified metric kind.
	KindUnspecified Kind = iota
	// KindGauge represents an instantaneous measurement of a value.
	KindGauge
	// KindDelta represents the change in a value during a time interval.
	KindDelta
	// KindCumulative represents a value accumulated over a time interval starting at a reset time.
	KindCumulative
)

const (
	// ValueTypeUnspecified represents an unspecified metric point value type.
	ValueTypeUnspecified ValueType = iota
	// ValueTypeDouble represents a 64-bit floating-point metric value.
	ValueTypeDouble
	// ValueTypeInt64 represents a 64-bit signed integer metric value.
	ValueTypeInt64
	// ValueTypeDistribution represents a histogram distribution metric value.
	ValueTypeDistribution
)

const (
	// VisualizationUnspecified represents an unspecified metric visualization type.
	VisualizationUnspecified VisualizationType = iota
	// VisualizationLine renders scalar time series as a line chart.
	VisualizationLine
	// VisualizationHeatmap renders distribution time series as a heatmap.
	VisualizationHeatmap
)

const (
	// TransformUnspecified represents an unspecified per-series temporal transform.
	TransformUnspecified Transform = iota
	// TransformRaw plots stored metric point values without temporal transformation.
	TransformRaw
	// TransformRate converts delta or cumulative counters into per-second rates.
	TransformRate
	// TransformDelta converts cumulative counters into per-interval deltas.
	TransformDelta
)

const (
	// ReducerUnspecified represents an unspecified cross-series aggregation reducer.
	ReducerUnspecified Reducer = iota
	// ReducerNone keeps individual series separate without cross-series reduction.
	ReducerNone
	// ReducerSum sums aligned values across grouped series.
	ReducerSum
	// ReducerMean averages aligned values across grouped series.
	ReducerMean
	// ReducerMin selects the minimum aligned value across grouped series.
	ReducerMin
	// ReducerMax selects the maximum aligned value across grouped series.
	ReducerMax
	// ReducerCount counts aligned samples across grouped series.
	ReducerCount
	// ReducerPercentile50 computes the 50th percentile across grouped distributions or series.
	ReducerPercentile50
	// ReducerPercentile95 computes the 95th percentile across grouped distributions or series.
	ReducerPercentile95
	// ReducerPercentile99 computes the 99th percentile across grouped distributions or series.
	ReducerPercentile99
	// ReducerDistributionSum merges histogram distributions by summing matching buckets across grouped series.
	ReducerDistributionSum
)

const (
	// BucketOptionsUnspecified represents an unspecified histogram bucket layout.
	BucketOptionsUnspecified BucketOptionsKind = iota
	// BucketOptionsExplicit specifies histogram buckets using explicit upper bounds.
	BucketOptionsExplicit
	// BucketOptionsLinear specifies equal-width linear histogram buckets.
	BucketOptionsLinear
	// BucketOptionsExponential specifies geometrically growing histogram buckets.
	BucketOptionsExponential
)

// Kind identifies the temporal semantics of a metric series.
type Kind int

// ValueType identifies the data representation stored in each point of a metric series.
type ValueType int

// VisualizationType identifies the default chart renderer for a metric binding template.
type VisualizationType int

// Transform identifies the temporal transformation applied to a metric series before reduction.
type Transform int

// Reducer identifies the cross-series aggregation applied when grouping multiple metric series.
type Reducer int

// BucketOptionsKind identifies how histogram bucket boundaries are defined.
type BucketOptionsKind int

// LabelFilter represents an exact-match equality filter on a canonical metric or resource label key.
type LabelFilter struct {
	// Key is the canonical label key (for example, prefixed with ResourceLabelPrefix or MetricLabelPrefix).
	Key string
	// Value is the exact label value required to match.
	Value string
}

// BucketOptions describes the histogram bucket geometry for a distribution point.
type BucketOptions struct {
	// Kind selects whether buckets are explicit, linear, or exponential.
	Kind BucketOptionsKind
	// NumFiniteBuckets specifies the number of finite buckets for linear or exponential layouts.
	NumFiniteBuckets int32
	// Width specifies the constant bucket width for linear layouts.
	Width float64
	// Offset specifies the lower bound of the first finite bucket for linear layouts.
	Offset float64
	// GrowthFactor specifies the geometric multiplier between consecutive buckets for exponential layouts.
	GrowthFactor float64
	// Scale specifies the upper bound of the underflow bucket for exponential layouts.
	Scale float64
	// Bounds specifies strictly increasing explicit finite bucket boundaries for explicit layouts.
	Bounds []float64
}

// ScalarPoint represents a single numeric sample over a time interval.
type ScalarPoint struct {
	// StartTimeNs is the interval start timestamp in Unix nanoseconds.
	StartTimeNs int64
	// EndTimeNs is the interval end timestamp in Unix nanoseconds.
	EndTimeNs int64
	// DoubleValue stores the floating-point value when ValueType is ValueTypeDouble.
	DoubleValue float64
	// Int64Value stores the signed integer value when ValueType is ValueTypeInt64.
	Int64Value int64
}

// DistributionPoint represents a single histogram sample over a time interval.
type DistributionPoint struct {
	// StartTimeNs is the interval start timestamp in Unix nanoseconds.
	StartTimeNs int64
	// EndTimeNs is the interval end timestamp in Unix nanoseconds.
	EndTimeNs int64
	// BucketOptions describes the bucket boundaries for BucketCounts.
	BucketOptions BucketOptions
	// Count is the total number of observations recorded in the distribution.
	Count uint64
	// Mean is the arithmetic mean of observations recorded in the distribution.
	Mean float64
	// BucketCounts stores the observation count in each histogram bucket.
	BucketCounts []uint64
}

// ResolvedDescriptor holds normalized metadata resolved for a collected metric.
type ResolvedDescriptor struct {
	// MetricType is the provider-specific metric identifier (for example, "kubernetes.io/container/cpu/core_usage_time").
	MetricType string
	// DisplayName is the human-readable metric title shown in the UI.
	DisplayName string
	// SourceProvider identifies the telemetry backend that produced the metric (for example, "cloud_monitoring").
	SourceProvider string
	// ResourceType is the monitored resource type associated with the metric (for example, "k8s_container").
	ResourceType string
	// Kind is the temporal metric kind (gauge, delta, or cumulative).
	Kind Kind
	// ValueType is the data type stored in the metric points.
	ValueType ValueType
	// Unit is the raw unit string reported by the metric descriptor (for example, "s", "By", "1").
	Unit string
	// SamplePeriodNs is the expected sampling interval in nanoseconds, or zero when unknown.
	SamplePeriodNs int64
	// IngestDelayNs is the expected ingestion delay in nanoseconds, or zero when unknown.
	IngestDelayNs int64
	// PermissionWarning stores a non-fatal warning when descriptor metadata fell back due to missing permissions.
	PermissionWarning string
}

// RawSeriesFragment represents a streamed batch of points belonging to a single metric time series.
type RawSeriesFragment struct {
	// MetricType identifies the metric type that produced this series fragment.
	MetricType string
	// Descriptor holds the resolved descriptor metadata associated with the series.
	Descriptor ResolvedDescriptor
	// Labels maps canonical resource and metric label keys to their string values.
	Labels map[string]string
	// ScalarPoints contains scalar samples when Descriptor.ValueType is ValueTypeDouble or ValueTypeInt64.
	ScalarPoints []ScalarPoint
	// DistributionPoints contains histogram samples when Descriptor.ValueType is ValueTypeDistribution.
	DistributionPoints []DistributionPoint
	// HasInWindow reports whether the fragment contains at least one point inside the requested inspection window.
	HasInWindow bool
}

// QueryRequest specifies provider-agnostic parameters for estimating, resolving, and fetching metric time series.
type QueryRequest struct {
	// ProjectID identifies the target project or tenant scope to query.
	ProjectID string
	// MetricType is the provider-specific metric identifier to query.
	MetricType string
	// ResourceType restricts results to a monitored resource type when non-empty.
	ResourceType string
	// ExtraFilter appends an optional provider-specific filter expression.
	ExtraFilter string
	// LabelFilters specifies exact-match filters on canonical label keys.
	LabelFilters []LabelFilter
	// StartTime is the inclusive start of the requested query window.
	StartTime time.Time
	// EndTime is the inclusive end of the requested query window.
	EndTime time.Time
	// Descriptor carries pre-resolved descriptor metadata when available.
	Descriptor ResolvedDescriptor
	// OnProgress is an optional callback invoked as batches of points are fetched.
	OnProgress func(fetchedPoints int)
}

// FetchSummary summarizes the outcome of a FetchTimeSeries call.
type FetchSummary struct {
	// TotalSeries is the total number of distinct time series received during the fetch.
	TotalSeries int
	// TotalPoints is the total number of data points received across all series.
	TotalPoints int
	// SkippedNotFound reports whether the metric type or resource did not exist and was skipped cleanly.
	SkippedNotFound bool
	// ResolvedDescriptor holds the final descriptor metadata used for the fetched series.
	ResolvedDescriptor ResolvedDescriptor
}

// BindingTemplateSpec defines default visualization and aggregation settings for binding a metric to timelines.
type BindingTemplateSpec struct {
	// DefaultGroupBy lists canonical label keys used to group series by default.
	DefaultGroupBy []string
	// DefaultTransform specifies the default temporal transform applied to series.
	DefaultTransform Transform
	// DefaultReducer specifies the default cross-series reducer applied across grouped series.
	DefaultReducer Reducer
	// Visualization selects the default chart representation for the bound metric.
	Visualization VisualizationType
	// DisplayUnit overrides the formatted display unit when non-empty.
	DisplayUnit string
	// ZeroBasedYAxis forces the chart Y-axis baseline to start at zero when true.
	ZeroBasedYAxis bool
}

// ResourceLabelKey returns name prefixed with ResourceLabelPrefix once, leaving empty strings unchanged.
func ResourceLabelKey(name string) string {
	return ensureLabelPrefix(ResourceLabelPrefix, name)
}

// MetricLabelKey returns name prefixed with MetricLabelPrefix once, leaving empty strings unchanged.
func MetricLabelKey(name string) string {
	return ensureLabelPrefix(MetricLabelPrefix, name)
}

// String returns the canonical string name of the metric kind.
func (k Kind) String() string {
	switch k {
	case KindUnspecified:
		return "unspecified"
	case KindGauge:
		return "gauge"
	case KindDelta:
		return "delta"
	case KindCumulative:
		return "cumulative"
	default:
		return fmt.Sprintf("Kind(%d)", int(k))
	}
}

// String returns the canonical string name of the metric value type.
func (v ValueType) String() string {
	switch v {
	case ValueTypeUnspecified:
		return "unspecified"
	case ValueTypeDouble:
		return "double"
	case ValueTypeInt64:
		return "int64"
	case ValueTypeDistribution:
		return "distribution"
	default:
		return fmt.Sprintf("ValueType(%d)", int(v))
	}
}

// String returns the canonical string name of the visualization type.
func (v VisualizationType) String() string {
	switch v {
	case VisualizationUnspecified:
		return "unspecified"
	case VisualizationLine:
		return "line"
	case VisualizationHeatmap:
		return "heatmap"
	default:
		return fmt.Sprintf("VisualizationType(%d)", int(v))
	}
}

// String returns the canonical string name of the series transform.
func (t Transform) String() string {
	switch t {
	case TransformUnspecified:
		return "unspecified"
	case TransformRaw:
		return "raw"
	case TransformRate:
		return "rate"
	case TransformDelta:
		return "delta"
	default:
		return fmt.Sprintf("Transform(%d)", int(t))
	}
}

// String returns the canonical string name of the cross-series reducer.
func (r Reducer) String() string {
	switch r {
	case ReducerUnspecified:
		return "unspecified"
	case ReducerNone:
		return "none"
	case ReducerSum:
		return "sum"
	case ReducerMean:
		return "mean"
	case ReducerMin:
		return "min"
	case ReducerMax:
		return "max"
	case ReducerCount:
		return "count"
	case ReducerPercentile50:
		return "percentile_50"
	case ReducerPercentile95:
		return "percentile_95"
	case ReducerPercentile99:
		return "percentile_99"
	case ReducerDistributionSum:
		return "distribution_sum"
	default:
		return fmt.Sprintf("Reducer(%d)", int(r))
	}
}

// String returns the canonical string name of the bucket options kind.
func (k BucketOptionsKind) String() string {
	switch k {
	case BucketOptionsUnspecified:
		return "unspecified"
	case BucketOptionsExplicit:
		return "explicit"
	case BucketOptionsLinear:
		return "linear"
	case BucketOptionsExponential:
		return "exponential"
	default:
		return fmt.Sprintf("BucketOptionsKind(%d)", int(k))
	}
}

func ensureLabelPrefix(prefix string, name string) string {
	if name == "" || strings.HasPrefix(name, prefix) {
		return name
	}
	return prefix + name
}
