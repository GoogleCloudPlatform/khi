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

package gcpcommon_impl

import (
	"context"
	"errors"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	optionspkg "github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/options"
	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/ratelimit"
	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/khierrors"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// apiClientFactoryOptionsTask is the default implementation to provide the list of googlecloud.ClientFactoryOption.
// User can extend this behavior with defining new task for gcpcommon.APIClientFactoryOptionsTaskID with higher selection priority.
var apiClientFactoryOptionsTask = inspectiontaskbase.DefineInspectionTask(
	gcpcommon.APIClientFactoryOptionsTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[[]googlecloud.ClientFactoryOption] {
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) ([]googlecloud.ClientFactoryOption, error) {
			var options []googlecloud.ClientFactoryOption
			optionsFromContext, err := khictx.GetValue(ctx, gcpcommon.APIClientFactoryOptionsContextKey)
			if err != nil && !errors.Is(err, khierrors.ErrNotFound) {
				return nil, err
			}
			if optionsFromContext != nil {
				options = *optionsFromContext
			}

			quotaProjectID := ""
			if parameters.Auth.QuotaProjectID != nil {
				quotaProjectID = *parameters.Auth.QuotaProjectID
			}
			if parameters.RateLimit.LoggingAdaptiveRateLimitEnabled == nil || *parameters.RateLimit.LoggingAdaptiveRateLimitEnabled {
				limiterPool := newAdaptiveRateLimiterPool(quotaProjectID, adaptiveRateLimitOverrides{
					initialQPS: parameters.RateLimit.LoggingInitialQPS,
					minQPS:     parameters.RateLimit.LoggingMinQPS,
					maxQPS:     parameters.RateLimit.LoggingMaxQPS,
				})
				options = append(options, optionspkg.AdaptiveRateLimiter(limiterPool))
			}
			if parameters.RateLimit.MonitoringAdaptiveRateLimitEnabled == nil || *parameters.RateLimit.MonitoringAdaptiveRateLimitEnabled {
				limiterPool := newAdaptiveRateLimiterPool(quotaProjectID, adaptiveRateLimitOverrides{
					initialQPS: parameters.RateLimit.MonitoringInitialQPS,
					minQPS:     parameters.RateLimit.MonitoringMinQPS,
					maxQPS:     parameters.RateLimit.MonitoringMaxQPS,
				})
				options = append(options, optionspkg.MonitoringAdaptiveRateLimiter(limiterPool))
			}

			return options, nil
		}
	},
	coretask.WithSelectionPriority(gcpcommon.DefaultAPIClientOptionTasksPriority),
)

// apiClientCallOptionsInjectorTask is the default implementation to provide the CallOptionInjector.
// Each APIClient use must call this injector method before to supply parameters correctly.
var apiClientCallOptionsInjectorTask = inspectiontaskbase.DefineInspectionTask(
	gcpcommon.APIClientCallOptionsInjectorTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[*googlecloud.CallOptionInjector] {
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (*googlecloud.CallOptionInjector, error) {
			var options []googlecloud.CallOptionInjectorOption
			optionsFromContext, err := khictx.GetValue(ctx, gcpcommon.APICallOptionsInjectorContextKey)
			if err != nil && !errors.Is(err, khierrors.ErrNotFound) {
				return nil, err
			}
			if optionsFromContext != nil {
				options = *optionsFromContext
			}
			return googlecloud.NewCallOptionInjector(options...), nil
		}
	},
	coretask.WithSelectionPriority(gcpcommon.DefaultAPIClientOptionTasksPriority),
)

type adaptiveRateLimitOverrides struct {
	initialQPS *float64
	minQPS     *float64
	maxQPS     *float64
}

func newAdaptiveRateLimiterPool(quotaProjectID string, overrides adaptiveRateLimitOverrides) *ratelimit.Pool {
	cfg := ratelimit.DefaultAdaptiveRateLimiterConfig()
	if overrides.initialQPS != nil {
		cfg.InitialQPS = *overrides.initialQPS
	}
	if overrides.minQPS != nil {
		cfg.MinQPS = *overrides.minQPS
	}
	if overrides.maxQPS != nil {
		cfg.MaxQPS = *overrides.maxQPS
	}
	return ratelimit.NewPool(cfg, quotaProjectID)
}
