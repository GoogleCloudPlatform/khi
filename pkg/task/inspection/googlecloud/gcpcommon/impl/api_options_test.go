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
	"net/http"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/options"
	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/ratelimit"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
)

type mockCallerOptionsInjectorOpton struct {
}

// ApplyToCallContext implements googlecloud.CallOptionInjectorOption.
func (m *mockCallerOptionsInjectorOpton) ApplyToCallContext(ctx context.Context, container googlecloud.ResourceContainer) context.Context {
	return ctx
}

// ApplyToRawHTTPHeader implements googlecloud.CallOptionInjectorOption.
func (m *mockCallerOptionsInjectorOpton) ApplyToRawHTTPHeader(header http.Header, container googlecloud.ResourceContainer) {
}

var _ googlecloud.CallOptionInjectorOption = (*mockCallerOptionsInjectorOpton)(nil)

// TestAPIClientFactoryOptionsTask verifies that apiClientFactoryOptionsTask attaches context options and independent Logging and Monitoring adaptive rate limiter pools according to parameter flags.
func TestAPIClientFactoryOptionsTask(t *testing.T) {
	option1 := options.QuotaProject("foo")
	option2 := options.QuotaProject("bar")

	type wantOptionCounts struct {
		TotalOptions      int
		ClientOptions     int
		LoggingOptions    int
		MonitoringOptions int
	}

	testCases := []struct {
		desc           string
		prepareContext func(ctx context.Context) context.Context
		rateLimit      parameters.RateLimitParameters
		quotaProjectID *string
		want           wantOptionCounts
	}{
		// Enables both Logging and Monitoring adaptive rate limiters by default when flags are unset.
		{
			desc: "without options in context includes both adaptive rate limiters by default",
			prepareContext: func(ctx context.Context) context.Context {
				return ctx
			},
			rateLimit: parameters.RateLimitParameters{},
			want: wantOptionCounts{
				TotalOptions:      2,
				ClientOptions:     0,
				LoggingOptions:    1,
				MonitoringOptions: 1,
			},
		},
		// Combines context-provided options with both adaptive rate limiters and custom QPS bounds.
		{
			desc: "with options in context and both rate limiters enabled",
			prepareContext: func(ctx context.Context) context.Context {
				opt1 := coreinspection.RunContextOptionArrayElementFromValue(gcpcommon.APIClientFactoryOptionsContextKey, option1)
				opt2 := coreinspection.RunContextOptionArrayElementFromValue(gcpcommon.APIClientFactoryOptionsContextKey, option2)
				ctx, _ = opt1(ctx, inspectioncore.TaskModeRun)
				ctx, _ = opt2(ctx, inspectioncore.TaskModeRun)
				return ctx
			},
			rateLimit: parameters.RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(2.0),
				LoggingMinQPS:                      testutil.P(1.0),
				LoggingMaxQPS:                      testutil.P(50.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(5.0),
				MonitoringMinQPS:                   testutil.P(1.0),
				MonitoringMaxQPS:                   testutil.P(80.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			quotaProjectID: testutil.P("quota-project"),
			want: wantOptionCounts{
				TotalOptions:      4,
				ClientOptions:     2,
				LoggingOptions:    1,
				MonitoringOptions: 1,
			},
		},
		// Attaches only the Monitoring adaptive rate limiter when Logging rate limiting is disabled.
		{
			desc: "with logging disabled and monitoring enabled",
			prepareContext: func(ctx context.Context) context.Context {
				return ctx
			},
			rateLimit: parameters.RateLimitParameters{
				LoggingAdaptiveRateLimitEnabled:    testutil.P(false),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			want: wantOptionCounts{
				TotalOptions:      1,
				ClientOptions:     0,
				LoggingOptions:    0,
				MonitoringOptions: 1,
			},
		},
		// Attaches only the Logging adaptive rate limiter when Monitoring rate limiting is disabled.
		{
			desc: "with logging enabled and monitoring disabled",
			prepareContext: func(ctx context.Context) context.Context {
				return ctx
			},
			rateLimit: parameters.RateLimitParameters{
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(false),
			},
			want: wantOptionCounts{
				TotalOptions:      1,
				ClientOptions:     0,
				LoggingOptions:    1,
				MonitoringOptions: 0,
			},
		},
		// Attaches no rate limiter options when both Logging and Monitoring rate limiting are disabled.
		{
			desc: "with both adaptive rate limiters disabled",
			prepareContext: func(ctx context.Context) context.Context {
				return ctx
			},
			rateLimit: parameters.RateLimitParameters{
				LoggingAdaptiveRateLimitEnabled:    testutil.P(false),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(false),
			},
			want: wantOptionCounts{
				TotalOptions:      0,
				ClientOptions:     0,
				LoggingOptions:    0,
				MonitoringOptions: 0,
			},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			rateLimitBefore := *parameters.RateLimit
			quotaProjectBefore := parameters.Auth.QuotaProjectID
			*parameters.RateLimit = tc.rateLimit
			parameters.Auth.QuotaProjectID = tc.quotaProjectID
			t.Cleanup(func() {
				*parameters.RateLimit = rateLimitBefore
				parameters.Auth.QuotaProjectID = quotaProjectBefore
			})

			ctx := tc.prepareContext(context.Background())
			ctx = inspectiontest.WithDefaultTestInspectionTaskContext(ctx)
			gotOptions, _, err := inspectiontest.Run(t, ctx, apiClientFactoryOptionsTask, inspectioncore.TaskModeRun, map[string]any{})
			if err != nil {
				t.Fatalf("apiClientFactoryOptionsTask failed: %v", err)
			}
			factory, err := googlecloud.NewClientFactory(gotOptions...)
			if err != nil {
				t.Fatalf("NewClientFactory() unexpected error: %v", err)
			}

			got := wantOptionCounts{
				TotalOptions:      len(gotOptions),
				ClientOptions:     len(factory.ClientOptions),
				LoggingOptions:    len(factory.LoggingClientOptions),
				MonitoringOptions: len(factory.MonitoringMetricClientOptions),
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("client factory options mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestNewAdaptiveRateLimiterPool verifies that newAdaptiveRateLimiterPool applies default and custom QPS overrides and honors quota project scoping.
func TestNewAdaptiveRateLimiterPool(t *testing.T) {
	defaultCfg := ratelimit.DefaultAdaptiveRateLimiterConfig()
	testCases := []struct {
		name           string
		quotaProjectID string
		overrides      adaptiveRateLimitOverrides
		wantCfg        ratelimit.AdaptiveRateLimiterConfig
		wantShared     bool
	}{
		// Uses DefaultAdaptiveRateLimiterConfig when all QPS override pointers are nil and scopes limiters per project.
		{
			name:           "default config without overrides",
			quotaProjectID: "",
			overrides:      adaptiveRateLimitOverrides{},
			wantCfg:        defaultCfg,
			wantShared:     false,
		},
		// Applies explicit initial, min, and max QPS overrides and shares one limiter across projects when quota project is set.
		{
			name:           "custom QPS overrides with quota project",
			quotaProjectID: "shared-quota-project",
			overrides: adaptiveRateLimitOverrides{
				initialQPS: testutil.P(15.0),
				minQPS:     testutil.P(3.0),
				maxQPS:     testutil.P(40.0),
			},
			wantCfg: ratelimit.AdaptiveRateLimiterConfig{
				InitialQPS:       15.0,
				MinQPS:           3.0,
				MaxQPS:           40.0,
				IncreaseStep:     defaultCfg.IncreaseStep,
				DecreaseFactor:   defaultCfg.DecreaseFactor,
				DecreaseCooldown: defaultCfg.DecreaseCooldown,
				Burst:            defaultCfg.Burst,
			},
			wantShared: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			pool := newAdaptiveRateLimiterPool(tc.quotaProjectID, tc.overrides)
			limiterA := pool.GetLimiter(googlecloud.Project("project-a"))
			limiterB := pool.GetLimiter(googlecloud.Project("project-b"))

			if diff := cmp.Diff(tc.wantCfg, limiterA.Config()); diff != "" {
				t.Errorf("limiter Config() mismatch (-want +got):\n%s", diff)
			}
			if gotShared := limiterA == limiterB; gotShared != tc.wantShared {
				t.Errorf("limiter sharing across projects = %v, want %v", gotShared, tc.wantShared)
			}
		})
	}
}

func TestAPICallOptionsInjectorTask(t *testing.T) {
	option1 := &mockCallerOptionsInjectorOpton{}
	option2 := &mockCallerOptionsInjectorOpton{}

	testCases := []struct {
		desc                    string
		prepareContext          func(ctx context.Context) context.Context
		wantCallOptionsInjector *googlecloud.CallOptionInjector
	}{
		{
			desc: "without options in context",
			prepareContext: func(ctx context.Context) context.Context {
				return ctx
			},
			wantCallOptionsInjector: googlecloud.NewCallOptionInjector(),
		},
		{
			desc: "with options",
			prepareContext: func(ctx context.Context) context.Context {
				opt1 := coreinspection.RunContextOptionArrayElementFromValue[googlecloud.CallOptionInjectorOption](gcpcommon.APICallOptionsInjectorContextKey, option1)
				opt2 := coreinspection.RunContextOptionArrayElementFromValue[googlecloud.CallOptionInjectorOption](gcpcommon.APICallOptionsInjectorContextKey, option2)
				ctx, _ = opt1(ctx, inspectioncore.TaskModeRun)
				ctx, _ = opt2(ctx, inspectioncore.TaskModeRun)
				return ctx
			},
			wantCallOptionsInjector: googlecloud.NewCallOptionInjector(option1, option2),
		},
	}
	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ctx := tc.prepareContext(context.Background())
			ctx = inspectiontest.WithDefaultTestInspectionTaskContext(ctx)
			gotCallOptionsInjector, _, err := inspectiontest.Run(t, ctx, apiClientCallOptionsInjectorTask, inspectioncore.TaskModeRun, map[string]any{})
			if err != nil {
				t.Fatalf("apiClientCallOptionsInjectorTask failed: %v", err)
			}
			if diff := cmp.Diff(tc.wantCallOptionsInjector, gotCallOptionsInjector, cmp.AllowUnexported(googlecloud.CallOptionInjector{})); diff != "" {
				t.Errorf("APICallOptionsInjectorTask returned unexpected diff (-want +got):\n%s", diff)
			}
		})
	}
}
