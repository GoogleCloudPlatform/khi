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

import "context"

// MetricCollector defines the provider-agnostic interface for estimating, resolving, and streaming metric time series.
type MetricCollector interface {
	// EstimateSeriesCount estimates the number of distinct time series matched by req.
	EstimateSeriesCount(ctx context.Context, req QueryRequest) (uint64, error)
	// ResolveDescriptor resolves descriptor metadata for the metric specified in req.
	ResolveDescriptor(ctx context.Context, req QueryRequest) (*ResolvedDescriptor, error)
	// FetchTimeSeries streams time-series fragments matching req to onFragment and returns an aggregate summary.
	FetchTimeSeries(
		ctx context.Context,
		req QueryRequest,
		onFragment func(*RawSeriesFragment) error,
	) (*FetchSummary, error)
}
