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
	"errors"
	"strconv"
	"testing"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestAPIClientFactoryTask(t *testing.T) {
	mockOptionCalledCount := 0
	mockOption := func(s *googlecloud.ClientFactory) error {
		mockOptionCalledCount++
		return nil
	}
	testCases := []struct {
		desc                string
		options             []googlecloud.ClientFactoryOption
		wantOptionCallCount int
		wantErr             bool
	}{
		{
			desc:                "no options",
			options:             nil,
			wantOptionCallCount: 0,
		},
		{
			desc:                "with options",
			options:             []googlecloud.ClientFactoryOption{mockOption},
			wantOptionCallCount: 1,
		},
		{
			desc: "error option",
			options: []googlecloud.ClientFactoryOption{
				func(_ *googlecloud.ClientFactory) error {
					return errors.New("test error")
				},
			},
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			mockOptionCalledCount = 0
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			clientFactory, _, err := inspectiontest.Run(t, ctx, apiClientFactoryTask, inspectioncore.TaskModeRun, map[string]any{}, tasktest.Given(gcpcommon.APIClientFactoryOptionsTaskID.Ref(), tc.options))
			if !tc.wantErr && err != nil {
				t.Errorf("apiClientFactoryTask failed: %v", err)
			}
			if tc.wantErr {
				if err == nil {
					t.Errorf("apiClientFactoryTask didn't return error unexpectedly")
				}
				return
			}
			if clientFactory == nil {
				t.Errorf("apiClientFactoryTask returned nil")
			}

			clientFactory2, _, err := inspectiontest.Run(t, ctx, apiClientFactoryTask, inspectioncore.TaskModeRun, map[string]any{}, tasktest.Given(gcpcommon.APIClientFactoryOptionsTaskID.Ref(), tc.options))
			if err != nil {
				t.Errorf("apiClientFactoryTask failed on the second time: %v", err)
			}
			if clientFactory != clientFactory2 {
				t.Errorf("APIClientFactoryTask returned different instances")
			}
			if mockOptionCalledCount != tc.wantOptionCallCount {
				t.Errorf("mockOption was called %d times, want %d", mockOptionCalledCount, tc.wantOptionCallCount)
			}
		})
	}
}

// TestAPIClientFactoryTask_RebuildsOnAuthVersionChange verifies that apiClientFactoryTask reuses the cached factory while all registered CacheVersionProviders are unchanged and rebuilds whenever any provider changes.
func TestAPIClientFactoryTask_RebuildsOnAuthVersionChange(t *testing.T) {
	var authVersion uint64
	envVersion := "env-a"
	optionCallCount := 0
	mockOption := func(_ *googlecloud.ClientFactory) error {
		optionCallCount++
		return nil
	}

	providers := []inspectioncore.CacheVersionProvider{
		func() string {
			return strconv.FormatUint(authVersion, 10)
		},
		func() string {
			return envVersion
		},
	}

	ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	ctx = khictx.WithValue(ctx, inspectioncore.CacheVersionProvidersContextKey, &providers)
	givenOpts := tasktest.Given(gcpcommon.APIClientFactoryOptionsTaskID.Ref(), []googlecloud.ClientFactoryOption{mockOption})

	first, _, err := inspectiontest.Run(t, ctx, apiClientFactoryTask, inspectioncore.TaskModeDryRun, map[string]any{}, givenOpts)
	if err != nil {
		t.Fatalf("first Run() unexpected error: %v", err)
	}
	second, _, err := inspectiontest.Run(t, ctx, apiClientFactoryTask, inspectioncore.TaskModeDryRun, map[string]any{}, givenOpts)
	if err != nil {
		t.Fatalf("second Run() unexpected error: %v", err)
	}
	if first != second {
		t.Error("expected cached ClientFactory instance when cache version providers are unchanged")
	}

	authVersion++
	third, _, err := inspectiontest.Run(t, ctx, apiClientFactoryTask, inspectioncore.TaskModeDryRun, map[string]any{}, givenOpts)
	if err != nil {
		t.Fatalf("third Run() unexpected error: %v", err)
	}
	if third == first {
		t.Error("expected a rebuilt ClientFactory instance after auth version incremented")
	}

	envVersion = "env-b"
	fourth, _, err := inspectiontest.Run(t, ctx, apiClientFactoryTask, inspectioncore.TaskModeDryRun, map[string]any{}, givenOpts)
	if err != nil {
		t.Fatalf("fourth Run() unexpected error: %v", err)
	}
	if fourth == third {
		t.Error("expected a rebuilt ClientFactory instance after second cache version provider changed")
	}
	if optionCallCount != 3 {
		t.Errorf("optionCallCount = %d, want 3", optionCallCount)
	}
}
