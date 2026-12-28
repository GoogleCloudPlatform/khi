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

package parameters

import (
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
)

// TestRateLimitParameters verifies that Prepare parses default Logging and Monitoring rate limit flags accurately.
func TestRateLimitParameters(t *testing.T) {
	testCases := []struct {
		name   string
		want   *RateLimitParameters
		before func()
	}{
		// Populates default QPS bounds and enabled flags for both Logging and Monitoring.
		{
			name: "default values",
			want: &RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(1.0),
				LoggingMinQPS:                      testutil.P(1.0),
				LoggingMaxQPS:                      testutil.P(100.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(5.0),
				MonitoringMinQPS:                   testutil.P(1.0),
				MonitoringMaxQPS:                   testutil.P(100.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			before: func() {
				os.Args = []string{os.Args[0]}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prepareFlagParsingTest(t)
			tc.before()
			store := &RateLimitParameters{}
			ResetStore()
			AddStore(store)
			err := Parse()
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.want, store); diff != "" {
				t.Errorf("unexpected result (-want +got)\n%s", diff)
			}
		})
	}
}

// TestRateLimitParameters_PostProcess verifies that PostProcess validates QPS bounds identically for Logging and Monitoring.
func TestRateLimitParameters_PostProcess(t *testing.T) {
	testCases := []struct {
		name          string
		params        *RateLimitParameters
		expectErr     bool
		wantErrSubstr string
	}{
		// Accepts default QPS bounds for Logging and Monitoring.
		{
			name: "valid default values",
			params: &RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(1.0),
				LoggingMinQPS:                      testutil.P(1.0),
				LoggingMaxQPS:                      testutil.P(100.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(5.0),
				MonitoringMinQPS:                   testutil.P(1.0),
				MonitoringMaxQPS:                   testutil.P(100.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			expectErr: false,
		},
		// Accepts custom in-range QPS bounds including equal min, initial, and max values.
		{
			name: "valid custom values",
			params: &RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(5.0),
				LoggingMinQPS:                      testutil.P(1.0),
				LoggingMaxQPS:                      testutil.P(10.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(5.0),
				MonitoringMinQPS:                   testutil.P(5.0),
				MonitoringMaxQPS:                   testutil.P(5.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			expectErr: false,
		},
		// Rejects zero LoggingMinQPS.
		{
			name: "invalid: non-positive min qps",
			params: &RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(1.0),
				LoggingMinQPS:                      testutil.P(0.0),
				LoggingMaxQPS:                      testutil.P(100.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(5.0),
				MonitoringMinQPS:                   testutil.P(1.0),
				MonitoringMaxQPS:                   testutil.P(100.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			expectErr:     true,
			wantErrSubstr: "--logging-min-qps",
		},
		// Rejects LoggingMaxQPS below LoggingMinQPS.
		{
			name: "invalid: max qps less than min qps",
			params: &RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(1.0),
				LoggingMinQPS:                      testutil.P(5.0),
				LoggingMaxQPS:                      testutil.P(2.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(5.0),
				MonitoringMinQPS:                   testutil.P(1.0),
				MonitoringMaxQPS:                   testutil.P(100.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			expectErr:     true,
			wantErrSubstr: "--logging-max-qps",
		},
		// Rejects LoggingInitialQPS below LoggingMinQPS.
		{
			name: "invalid: initial qps less than min qps",
			params: &RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(0.5),
				LoggingMinQPS:                      testutil.P(1.0),
				LoggingMaxQPS:                      testutil.P(100.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(5.0),
				MonitoringMinQPS:                   testutil.P(1.0),
				MonitoringMaxQPS:                   testutil.P(100.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			expectErr:     true,
			wantErrSubstr: "--logging-initial-qps",
		},
		// Rejects LoggingInitialQPS above LoggingMaxQPS.
		{
			name: "invalid: initial qps greater than max qps",
			params: &RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(150.0),
				LoggingMinQPS:                      testutil.P(1.0),
				LoggingMaxQPS:                      testutil.P(100.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(5.0),
				MonitoringMinQPS:                   testutil.P(1.0),
				MonitoringMaxQPS:                   testutil.P(100.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			expectErr:     true,
			wantErrSubstr: "--logging-initial-qps",
		},
		// Rejects zero MonitoringMinQPS.
		{
			name: "invalid: non-positive monitoring min qps",
			params: &RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(1.0),
				LoggingMinQPS:                      testutil.P(1.0),
				LoggingMaxQPS:                      testutil.P(100.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(5.0),
				MonitoringMinQPS:                   testutil.P(0.0),
				MonitoringMaxQPS:                   testutil.P(100.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			expectErr:     true,
			wantErrSubstr: "--monitoring-min-qps",
		},
		// Rejects MonitoringMaxQPS below MonitoringMinQPS.
		{
			name: "invalid: monitoring max qps less than min qps",
			params: &RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(1.0),
				LoggingMinQPS:                      testutil.P(1.0),
				LoggingMaxQPS:                      testutil.P(100.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(5.0),
				MonitoringMinQPS:                   testutil.P(10.0),
				MonitoringMaxQPS:                   testutil.P(5.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			expectErr:     true,
			wantErrSubstr: "--monitoring-max-qps",
		},
		// Rejects MonitoringInitialQPS below MonitoringMinQPS.
		{
			name: "invalid: monitoring initial qps less than min qps",
			params: &RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(1.0),
				LoggingMinQPS:                      testutil.P(1.0),
				LoggingMaxQPS:                      testutil.P(100.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(0.5),
				MonitoringMinQPS:                   testutil.P(1.0),
				MonitoringMaxQPS:                   testutil.P(100.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			expectErr:     true,
			wantErrSubstr: "--monitoring-initial-qps",
		},
		// Rejects MonitoringInitialQPS above MonitoringMaxQPS.
		{
			name: "invalid: monitoring initial qps greater than max qps",
			params: &RateLimitParameters{
				LoggingInitialQPS:                  testutil.P(1.0),
				LoggingMinQPS:                      testutil.P(1.0),
				LoggingMaxQPS:                      testutil.P(100.0),
				LoggingAdaptiveRateLimitEnabled:    testutil.P(true),
				MonitoringInitialQPS:               testutil.P(150.0),
				MonitoringMinQPS:                   testutil.P(1.0),
				MonitoringMaxQPS:                   testutil.P(100.0),
				MonitoringAdaptiveRateLimitEnabled: testutil.P(true),
			},
			expectErr:     true,
			wantErrSubstr: "--monitoring-initial-qps",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.params.PostProcess()

			if (err != nil) != tc.expectErr {
				t.Errorf("PostProcess() error = %v, expectErr %v", err, tc.expectErr)
			}
			if tc.wantErrSubstr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErrSubstr)) {
				t.Errorf("PostProcess() error = %v, want substring %q", err, tc.wantErrSubstr)
			}
		})
	}
}
