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

package defaultinit

import (
	"net"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	"github.com/GoogleCloudPlatform/khi/pkg/server"
	mcp "github.com/GoogleCloudPlatform/khi/pkg/server/mcp"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/report"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
)

// InitializerIDMCPServer identifies the Initializer that sets up the MCP server.
const InitializerIDMCPServer coreinit.InitializerID = "khi.default/mcp-server"

// mcpAssetsPath is the route prefix of MCP-generated asset URLs under the base path.
const mcpAssetsPath = "/api/v1/mcp-assets/"

// mcpScenesPath is the route prefix of MCP-issued scene document URLs under the base path.
const mcpScenesPath = "/api/v1/mcp-scenes/"

// mcpReportUploadsPath is the route prefix of MCP-issued report upload URLs under the base path.
const mcpReportUploadsPath = "/api/v1/mcp-report-uploads/"

var (
	// MCPServerKey stores the mcp.Server instance.
	MCPServerKey = typedmap.NewTypedKey[*mcp.Server]("khi.google.com/init/mcp-server")
	// MCPAssetStoreKey stores the mcp.AssetStore instance used to serve MCP-generated assets over HTTP.
	MCPAssetStoreKey = typedmap.NewTypedKey[*mcp.AssetStore]("khi.google.com/init/mcp-asset-store")
	// MCPSceneStoreKey stores the scene.Store instance used to serve and resolve timeline scene documents over HTTP.
	MCPSceneStoreKey = typedmap.NewTypedKey[*scene.Store]("khi.google.com/init/mcp-scene-store")
	// MCPReportUploadStoreKey stores the mcp.ReportUploadStore instance used to accept and serve uploaded Markdown reports for validate_report.
	MCPReportUploadStoreKey = typedmap.NewTypedKey[*mcp.ReportUploadStore]("khi.google.com/init/mcp-report-upload-store")
	// MCPReportRegistryKey stores the report.Registry instance containing built-in and extension report embedders and middleware.
	MCPReportRegistryKey = typedmap.NewTypedKey[*report.Registry]("khi.google.com/init/mcp-report-registry")
)

// MCPServerInitializer mounts MCP endpoints onto the Gin router when not in job mode.
var MCPServerInitializer = &coreinit.Initializer{
	ID: InitializerIDMCPServer,
	Dependencies: []coreinit.InitializerID{
		InitializerIDGinServer,
		InitializerIDInspectionTaskServer,
		InitializerIDWorkbenchService,
		InitializerIDFileParameterUpload,
		InitializerIDCDPBrowser,
		InitializerIDRemoteStorageService,
	},
	Before: []coreinit.InitializerID{
		InitializerIDServerRunner,
	},
	Init: func(ctx *coreinit.InitContext) error {
		jobParams := coreinit.MustGet(ctx, JobParametersKey)
		if *jobParams.JobMode {
			return nil
		}
		inspectionServer := coreinit.MustGet(ctx, InspectionTaskServerKey)
		workbenchManager := coreinit.MustGet(ctx, WorkbenchManagerKey)
		uploadURLIssuer := coreinit.MustGet(ctx, UploadURLIssuerKey)
		serverParams := coreinit.MustGet(ctx, ServerParametersKey)
		basePath := coreinit.MustGet(ctx, BasePathKey)
		router := coreinit.MustGet(ctx, GinRouterKey)

		baseURL := localServerBaseURL(*serverParams.Host, *serverParams.Port, basePath)

		assetStore := mcp.NewAssetStore(baseURL+mcpAssetsPath, mcp.DefaultAssetTTL)
		coreinit.Set(ctx, MCPAssetStoreKey, assetStore)
		serveAsset := func(c *gin.Context) {
			assetStore.ServeAsset(c.Writer, c.Request, c.Param("fileName"))
		}
		router.GET(mcpAssetsPath+":fileName", serveAsset)
		router.HEAD(mcpAssetsPath+":fileName", serveAsset)

		sceneStore := scene.NewStore(scene.DefaultTTL)
		coreinit.Set(ctx, MCPSceneStoreKey, sceneStore)
		serveScene := func(c *gin.Context) {
			sceneStore.ServeScene(c.Writer, c.Request, c.Param("sceneId"))
		}
		router.GET(mcpScenesPath+":sceneId", serveScene)
		router.HEAD(mcpScenesPath+":sceneId", serveScene)

		reportUploadStore := mcp.NewReportUploadStore(
			baseURL+mcpReportUploadsPath,
			mcp.DefaultMaxReportUploadBytes,
			mcp.DefaultReportUploadTTL,
		)
		coreinit.Set(ctx, MCPReportUploadStoreKey, reportUploadStore)
		router.PUT(mcpReportUploadsPath+":uploadToken", func(c *gin.Context) {
			reportUploadStore.ServeUpload(c.Writer, c.Request, c.Param("uploadToken"))
		})

		var timelineRenderer mcp.TimelineImageRenderer
		if browser, found := coreinit.Get(ctx, CDPBrowserKey); found && browser != nil {
			renderer := mcp.NewChromeTimelineImageRenderer(browser, baseURL)
			ctx.OnTerminate(func() error {
				return renderer.Close()
			})
			timelineRenderer = renderer
		}

		reportRegistry, err := buildReportRegistry(ctx)
		if err != nil {
			return err
		}
		coreinit.Set(ctx, MCPReportRegistryKey, reportRegistry)

		remoteStorageManager, _ := coreinit.Get(ctx, RemoteStorageManagerKey)

		srv := mcp.NewServer(
			mcp.NewInspectionHandler(inspectionServer, uploadURLIssuer, assetStore, basePath),
			mcp.NewWorkbenchHandler(mcp.WorkbenchHandlerConfig{
				Manager:           workbenchManager,
				Renderer:          timelineRenderer,
				AssetStore:        assetStore,
				SceneStore:        sceneStore,
				ReportUploadStore: reportUploadStore,
				BaseURL:           baseURL,
			}),
			mcp.NewRemoteStorageHandler(remoteStorageManager),
		)
		coreinit.Set(ctx, MCPServerKey, srv)

		mcpOriginProtection := server.MCPOriginProtectionMiddleware()
		router.Any("/mcp", mcpOriginProtection, gin.WrapH(srv.HTTPHandler()))
		router.Any("/mcp/sse", mcpOriginProtection, gin.WrapH(srv.SSEHandler()))
		return nil
	},
}

var (
	mcpReportEmbeddersKey  = typedmap.NewTypedKey[[]report.Embedder]("khi.google.com/init/mcp-report-embedders")
	mcpReportMiddlewareKey = typedmap.NewTypedKey[[]report.Middleware]("khi.google.com/init/mcp-report-middleware")
)

func init() {
	coreinit.RegisterInitializer(MCPServerInitializer)
}

// AddReportEmbedders appends extra report.Embedder implementations to InitContext before MCPServerInitializer runs.
func AddReportEmbedders(ctx *coreinit.InitContext, embedders ...report.Embedder) {
	existing, _ := coreinit.Get(ctx, mcpReportEmbeddersKey)
	existing = append(existing, embedders...)
	coreinit.Set(ctx, mcpReportEmbeddersKey, existing)
}

// AddReportMiddleware appends deterministic report.Middleware wrappers to InitContext before MCPServerInitializer runs.
func AddReportMiddleware(ctx *coreinit.InitContext, middlewares ...report.Middleware) {
	existing, _ := coreinit.Get(ctx, mcpReportMiddlewareKey)
	existing = append(existing, middlewares...)
	coreinit.Set(ctx, mcpReportMiddlewareKey, existing)
}

func buildReportRegistry(ctx *coreinit.InitContext) (*report.Registry, error) {
	registry := report.NewDefaultRegistry()
	extraEmbedders, _ := coreinit.Get(ctx, mcpReportEmbeddersKey)
	for _, emb := range extraEmbedders {
		if err := registry.Register(emb); err != nil {
			return nil, err
		}
	}
	extraMiddleware, _ := coreinit.Get(ctx, mcpReportMiddlewareKey)
	registry.Use(extraMiddleware...)
	return registry, nil
}

func localServerBaseURL(host string, port int, basePath string) string {
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + basePath
}
