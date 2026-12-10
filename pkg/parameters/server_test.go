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
	"errors"
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
)

func unsetEnvForTest(t *testing.T, key string) {
	t.Helper()
	prev, had := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("os.Unsetenv(%s) failed: %v", key, err)
	}
	t.Cleanup(func() {
		if had {
			if err := os.Setenv(key, prev); err != nil {
				t.Errorf("os.Setenv(%s) cleanup failed: %v", key, err)
			}
			return
		}
		if err := os.Unsetenv(key); err != nil {
			t.Errorf("os.Unsetenv(%s) cleanup failed: %v", key, err)
		}
	})
}

// TestServerParameters verifies default values, CLI flag parsing, environment variable fallbacks, and validation for ServerParameters.
func TestServerParameters(t *testing.T) {
	unsetEnvForTest(t, "KHI_ALLOWED_HOSTS")
	unsetEnvForTest(t, "KHI_MAX_LOADED_WORKBENCH_MEMORY_MB")

	origDetectTotalMemory := detectServerMemoryBytes
	t.Cleanup(func() {
		detectServerMemoryBytes = origDetectTotalMemory
	})

	testCases := []struct {
		name            string
		want            *ServerParameters
		wantErrContains string
		before          func(t *testing.T)
	}{
		// Uses default ServerParameters values with 1/4 of detected 16 GiB host memory (4096 MiB) when no flags or environment variables are set.
		{
			before: func(t *testing.T) {
				os.Args = []string{os.Args[0]}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name: "default resolves to one quarter of host memory",
			want: &ServerParameters{
				Port:                       testutil.P(8080),
				Host:                       testutil.P("127.0.0.1"),
				AllowedHosts:               testutil.P(""),
				BasePath:                   testutil.P("/"),
				FrontendResourceBasePath:   testutil.P("/"),
				FrontendAssetFolder:        testutil.P(""),
				MaxUploadFileSizeInBytes:   testutil.P(1024 * 1024 * 1024),
				MaxLoadedWorkbenchMemoryMB: testutil.P(4096),
				MCPDisableRenderer:         testutil.P(false),
			},
		},
		// Sets FrontendResourceBasePath from BasePath and appends a trailing slash when omitted.
		{
			before: func(t *testing.T) {
				os.Args = []string{os.Args[0], "--base-path", "/foo/bar"}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name: "FrontendResourceBasePath uses BasePath when not set",
			want: &ServerParameters{
				Port:                       testutil.P(8080),
				Host:                       testutil.P("127.0.0.1"),
				AllowedHosts:               testutil.P(""),
				BasePath:                   testutil.P("/foo/bar/"),
				FrontendResourceBasePath:   testutil.P("/foo/bar/"),
				FrontendAssetFolder:        testutil.P(""),
				MaxUploadFileSizeInBytes:   testutil.P(1024 * 1024 * 1024),
				MaxLoadedWorkbenchMemoryMB: testutil.P(4096),
				MCPDisableRenderer:         testutil.P(false),
			},
		},
		// Appends a trailing slash to an explicit FrontendResourceBasePath independently of BasePath.
		{
			before: func(t *testing.T) {
				os.Args = []string{os.Args[0], "--base-path", "/foo/bar", "--frontend-resource-base-path", "/foo"}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name: "FrontendResourceBasePath should complement the last /",
			want: &ServerParameters{
				Port:                       testutil.P(8080),
				Host:                       testutil.P("127.0.0.1"),
				AllowedHosts:               testutil.P(""),
				BasePath:                   testutil.P("/foo/bar/"),
				FrontendResourceBasePath:   testutil.P("/foo/"),
				FrontendAssetFolder:        testutil.P(""),
				MaxUploadFileSizeInBytes:   testutil.P(1024 * 1024 * 1024),
				MaxLoadedWorkbenchMemoryMB: testutil.P(4096),
				MCPDisableRenderer:         testutil.P(false),
			},
		},
		// Accepts an explicit positive --max-loaded-workbench-memory-mb CLI value.
		{
			before: func(t *testing.T) {
				os.Args = []string{os.Args[0], "--max-loaded-workbench-memory-mb", "512"}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name: "MaxLoadedWorkbenchMemoryMB accepts explicit positive value",
			want: &ServerParameters{
				Port:                       testutil.P(8080),
				Host:                       testutil.P("127.0.0.1"),
				AllowedHosts:               testutil.P(""),
				BasePath:                   testutil.P("/"),
				FrontendResourceBasePath:   testutil.P("/"),
				FrontendAssetFolder:        testutil.P(""),
				MaxUploadFileSizeInBytes:   testutil.P(1024 * 1024 * 1024),
				MaxLoadedWorkbenchMemoryMB: testutil.P(512),
				MCPDisableRenderer:         testutil.P(false),
			},
		},
		// Reads KHI_MAX_LOADED_WORKBENCH_MEMORY_MB when the CLI flag is omitted.
		{
			before: func(t *testing.T) {
				t.Setenv("KHI_MAX_LOADED_WORKBENCH_MEMORY_MB", "2048")
				os.Args = []string{os.Args[0]}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name: "MaxLoadedWorkbenchMemoryMB reads environment variable",
			want: &ServerParameters{
				Port:                       testutil.P(8080),
				Host:                       testutil.P("127.0.0.1"),
				AllowedHosts:               testutil.P(""),
				BasePath:                   testutil.P("/"),
				FrontendResourceBasePath:   testutil.P("/"),
				FrontendAssetFolder:        testutil.P(""),
				MaxUploadFileSizeInBytes:   testutil.P(1024 * 1024 * 1024),
				MaxLoadedWorkbenchMemoryMB: testutil.P(2048),
				MCPDisableRenderer:         testutil.P(false),
			},
		},
		// Falls back to 1024 MiB when host total memory detection returns an error.
		{
			before: func(t *testing.T) {
				detectServerMemoryBytes = func() (uint64, error) {
					return 0, errors.New("mem detection unavailable")
				}
				os.Args = []string{os.Args[0]}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name: "MaxLoadedWorkbenchMemoryMB falls back when memory detection fails",
			want: &ServerParameters{
				Port:                       testutil.P(8080),
				Host:                       testutil.P("127.0.0.1"),
				AllowedHosts:               testutil.P(""),
				BasePath:                   testutil.P("/"),
				FrontendResourceBasePath:   testutil.P("/"),
				FrontendAssetFolder:        testutil.P(""),
				MaxUploadFileSizeInBytes:   testutil.P(1024 * 1024 * 1024),
				MaxLoadedWorkbenchMemoryMB: testutil.P(1024),
				MCPDisableRenderer:         testutil.P(false),
			},
		},
		// Clamps the auto-computed default to 256 MiB when 1/4 of host memory is smaller.
		{
			before: func(t *testing.T) {
				detectServerMemoryBytes = func() (uint64, error) {
					return 512 * 1024 * 1024, nil
				}
				os.Args = []string{os.Args[0]}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name: "MaxLoadedWorkbenchMemoryMB clamps small auto default to minimum",
			want: &ServerParameters{
				Port:                       testutil.P(8080),
				Host:                       testutil.P("127.0.0.1"),
				AllowedHosts:               testutil.P(""),
				BasePath:                   testutil.P("/"),
				FrontendResourceBasePath:   testutil.P("/"),
				FrontendAssetFolder:        testutil.P(""),
				MaxUploadFileSizeInBytes:   testutil.P(1024 * 1024 * 1024),
				MaxLoadedWorkbenchMemoryMB: testutil.P(256),
				MCPDisableRenderer:         testutil.P(false),
			},
		},
		// Enables MCPDisableRenderer when --mcp-disable-renderer is passed on the CLI.
		{
			before: func(t *testing.T) {
				os.Args = []string{os.Args[0], "--mcp-disable-renderer"}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name: "MCPDisableRenderer can be enabled via flag",
			want: &ServerParameters{
				Port:                       testutil.P(8080),
				Host:                       testutil.P("127.0.0.1"),
				AllowedHosts:               testutil.P(""),
				BasePath:                   testutil.P("/"),
				FrontendResourceBasePath:   testutil.P("/"),
				FrontendAssetFolder:        testutil.P(""),
				MaxUploadFileSizeInBytes:   testutil.P(1024 * 1024 * 1024),
				MaxLoadedWorkbenchMemoryMB: testutil.P(4096),
				MCPDisableRenderer:         testutil.P(true),
			},
		},
		// Parses --allowed-hosts CLI flag into ServerParameters.AllowedHosts.
		{
			before: func(t *testing.T) {
				os.Args = []string{os.Args[0], "--allowed-hosts", "khi.example.com,*.proxy.example.com"}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name: "AllowedHosts can be configured via flag",
			want: &ServerParameters{
				Port:                       testutil.P(8080),
				Host:                       testutil.P("127.0.0.1"),
				AllowedHosts:               testutil.P("khi.example.com,*.proxy.example.com"),
				BasePath:                   testutil.P("/"),
				FrontendResourceBasePath:   testutil.P("/"),
				FrontendAssetFolder:        testutil.P(""),
				MaxUploadFileSizeInBytes:   testutil.P(1024 * 1024 * 1024),
				MaxLoadedWorkbenchMemoryMB: testutil.P(4096),
				MCPDisableRenderer:         testutil.P(false),
			},
		},
		// Reads KHI_ALLOWED_HOSTS into ServerParameters.AllowedHosts when the --allowed-hosts flag is omitted.
		{
			before: func(t *testing.T) {
				t.Setenv("KHI_ALLOWED_HOSTS", "app.example.com,*-dot-app.example.com")
				os.Args = []string{os.Args[0]}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name: "AllowedHosts falls back to KHI_ALLOWED_HOSTS environment variable",
			want: &ServerParameters{
				Port:                       testutil.P(8080),
				Host:                       testutil.P("127.0.0.1"),
				AllowedHosts:               testutil.P("app.example.com,*-dot-app.example.com"),
				BasePath:                   testutil.P("/"),
				FrontendResourceBasePath:   testutil.P("/"),
				FrontendAssetFolder:        testutil.P(""),
				MaxUploadFileSizeInBytes:   testutil.P(1024 * 1024 * 1024),
				MaxLoadedWorkbenchMemoryMB: testutil.P(4096),
				MCPDisableRenderer:         testutil.P(false),
			},
		},
		// Rejects negative MaxLoadedWorkbenchMemoryMB values with a validation error during PostProcess.
		{
			before: func(t *testing.T) {
				os.Args = []string{os.Args[0], "--max-loaded-workbench-memory-mb", "-1"}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name:            "MaxLoadedWorkbenchMemoryMB rejects negative values",
			wantErrContains: "--max-loaded-workbench-memory-mb must be 0 or greater",
		},
		// Falls back to 1024 MiB when host memory detection succeeds but reports 0 bytes.
		{
			before: func(t *testing.T) {
				detectServerMemoryBytes = func() (uint64, error) {
					return 0, nil
				}
				os.Args = []string{os.Args[0]}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
			name: "MaxLoadedWorkbenchMemoryMB falls back when detected memory is zero",
			want: &ServerParameters{
				Port:                       testutil.P(8080),
				Host:                       testutil.P("127.0.0.1"),
				AllowedHosts:               testutil.P(""),
				BasePath:                   testutil.P("/"),
				FrontendResourceBasePath:   testutil.P("/"),
				FrontendAssetFolder:        testutil.P(""),
				MaxUploadFileSizeInBytes:   testutil.P(1024 * 1024 * 1024),
				MaxLoadedWorkbenchMemoryMB: testutil.P(1024),
				MCPDisableRenderer:         testutil.P(false),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			detectServerMemoryBytes = func() (uint64, error) {
				return 16 * 1024 * 1024 * 1024, nil
			}
			prepareFlagParsingTest(t)
			store := &ServerParameters{}
			tc.before(t)
			ResetStore()
			AddStore(store)
			err := Parse()
			if tc.wantErrContains != "" {
				if err == nil {
					t.Fatal("Parse() returned nil error, want an error")
				}
				if !strings.Contains(err.Error(), tc.wantErrContains) {
					t.Errorf("Parse() error = %q, want error containing %q", err.Error(), tc.wantErrContains)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.want, store); diff != "" {
				t.Errorf("unexpected result (-want +got)\n%s", diff)
			}
		})
	}
}
