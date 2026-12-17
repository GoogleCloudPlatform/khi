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
	"fmt"
	"log/slog"

	"github.com/GoogleCloudPlatform/khi/pkg/common/flag"
)

const (
	// fallbackMaxLoadedWorkbenchMemoryMB is used when available memory cannot be detected.
	fallbackMaxLoadedWorkbenchMemoryMB = 1024
	// minAutoMaxLoadedWorkbenchMemoryMB clamps auto-computed defaults on very small hosts or containers.
	minAutoMaxLoadedWorkbenchMemoryMB = 256
	bytesPerMiB                       = 1024 * 1024
)

// Server holds the singleton instance of ServerParameters.
var Server *ServerParameters = &ServerParameters{}

var _ ParameterStore = (*ServerParameters)(nil)

var detectServerMemoryBytes = detectEffectiveMemoryBytes

// ServerParameters stores parameters for configuring the KHI HTTP server.
type ServerParameters struct {
	// Port is the port number where KHI server listens.
	Port *int
	// Host is the host address where KHI server serves.
	Host *string
	// AllowedHosts is a comma-separated list of allowed Host header patterns.
	AllowedHosts *string
	// BasePath specifies the base address of API endpoints. This path always ends with `/`.
	BasePath *string
	// FrontendResourceBasePath is another base address only for frontend assets. If this value is not set, this uses the BasePath value by default.
	FrontendResourceBasePath *string
	// FrontendAssetFolder is the root folder of the assets used in frontend including index.html.
	FrontendAssetFolder *string
	// MaxUploadFileSizeInBytes is the maximum limit of uploaded file. Server returns 400 when the request exceeds it.
	MaxUploadFileSizeInBytes *int
	// MaxLoadedWorkbenchMemoryMB is the maximum total estimated memory in MiB for workbenches kept loaded in memory at the same time.
	// A value of 0 resolves to 1/4 of effective available memory (the minimum of host RAM, container cgroup memory limit, and GOMEMLIMIT) during PostProcess.
	MaxLoadedWorkbenchMemoryMB *int
	// MCPDisableRenderer disables the headless Chrome renderer and omits the render_timelines MCP tool when true.
	MCPDisableRenderer *bool
}

// PostProcess implements ParameterStore.
func (s *ServerParameters) PostProcess() error {
	ensureEndsWithSlash(s.BasePath)
	if *s.FrontendResourceBasePath == "" {
		*s.FrontendResourceBasePath = *s.BasePath
	}
	ensureEndsWithSlash(s.FrontendResourceBasePath)
	if *s.MaxLoadedWorkbenchMemoryMB < 0 {
		return fmt.Errorf("--max-loaded-workbench-memory-mb must be 0 or greater, got %d", *s.MaxLoadedWorkbenchMemoryMB)
	}
	if *s.MaxLoadedWorkbenchMemoryMB == 0 {
		*s.MaxLoadedWorkbenchMemoryMB = defaultMaxLoadedWorkbenchMemoryMB()
	}
	return nil
}

// Prepare implements ParameterStore.
func (s *ServerParameters) Prepare() error {
	s.Port = flag.Int("port", 8080, "The port number where KHI server listens.", "PORT")
	s.Host = flag.String("host", "127.0.0.1", "The host address where KHI server serves.", "HOST")
	s.AllowedHosts = flag.String("allowed-hosts", "", "Comma-separated list of allowed Host header patterns (for example, 'khi.example.com,*.proxy.example.com'). Use '*' to allow all valid hosts.", "KHI_ALLOWED_HOSTS")
	s.BasePath = flag.String("base-path", "/", "The base address of API endpoints.", "KHI_BASE_PATH")
	s.FrontendResourceBasePath = flag.String("frontend-resource-base-path", "", "Another base address only for frontend assets. If this value is not set, this uses the --base-path value by default.", "KHI_FRONTEND_RESOURCE_PATH")
	s.FrontendAssetFolder = flag.String("frontend-asset-folder", "", "The root folder of the assets used in frontend including index.html. If this value is not set, the assets embedded into the executable are used.", "KHI_FRONTEND_ASSET_FOLDER")
	s.MaxUploadFileSizeInBytes = flag.Int("max-upload-file-size-in-bytes", 1024*1024*1024, "The maximum limit of uploaded file. Server returns 400 when the request exceeds it.", "")
	s.MaxLoadedWorkbenchMemoryMB = flag.Int("max-loaded-workbench-memory-mb", 0, "The maximum total estimated memory in MiB for workbenches kept loaded in memory at the same time (0 defaults to 1/4 of effective available memory considering host RAM, cgroup memory limit, and GOMEMLIMIT). At least one workbench is always kept loaded.", "KHI_MAX_LOADED_WORKBENCH_MEMORY_MB")
	s.MCPDisableRenderer = flag.Bool("mcp-disable-renderer", false, "Disable the headless Chrome renderer and omit the render_timelines MCP tool.", "KHI_MCP_DISABLE_RENDERER")
	return nil
}

func defaultMaxLoadedWorkbenchMemoryMB() int {
	totalBytes, err := detectServerMemoryBytes()
	if err != nil || totalBytes == 0 {
		slog.Warn("failed to detect available memory; using fallback workbench memory budget",
			"error", err,
			"fallbackMB", fallbackMaxLoadedWorkbenchMemoryMB)
		return fallbackMaxLoadedWorkbenchMemoryMB
	}
	quarterMB := int(totalBytes / 4 / bytesPerMiB)
	if quarterMB < minAutoMaxLoadedWorkbenchMemoryMB {
		return minAutoMaxLoadedWorkbenchMemoryMB
	}
	return quarterMB
}

func ensureEndsWithSlash(v *string) {
	if *v != "" && (*v)[len(*v)-1] != '/' {
		*v += "/"
	}
}
