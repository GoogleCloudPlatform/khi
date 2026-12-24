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
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/server/cdp"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/report"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
	"github.com/GoogleCloudPlatform/khi/pkg/server/uploadurl"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

type mcpOriginOutcome struct {
	Forbidden        bool
	ForbiddenBody    string
	AllowedReachable bool
}

type testStreamAsset struct {
	data []byte
}

type testReportEmbedder struct {
	embedType string
}

func TestMCPServerInitializer(t *testing.T) {
	gin.SetMode(gin.TestMode)

	pngBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	khiBytes := []byte("KHI-STREAM-ARCHIVE")

	type assetServeResult struct {
		GetStatus       int
		GetContentType  string
		GetDisposition  string
		GetBody         []byte
		HeadStatus      int
		HeadBodyByteLen int
	}

	type sceneServeResult struct {
		GetStatus       int
		GetContentType  string
		GetInspectionID string
		HeadStatus      int
		HeadBodyByteLen int
	}

	type initOutcome struct {
		HasMCPServer             bool
		HasAssetStore            bool
		HasSceneStore            bool
		AssetServe               *assetServeResult
		StreamAssetServe         *assetServeResult
		SceneServe               *sceneServeResult
		HasRenderToolByTransport map[string]bool
		HasExportToolByTransport map[string]bool
		ProbeStatuses            map[string]int
	}

	testCases := []struct {
		name           string
		jobMode        bool
		withCDPBrowser bool
		basePath       string
		probePaths     []string
		want           initOutcome
	}{
		{
			name:    "skips initialization in job mode",
			jobMode: true,
			want: initOutcome{
				HasMCPServer:  false,
				HasAssetStore: false,
				HasSceneStore: false,
			},
		},
		{
			name:     "mounts endpoints, asset store, and scene store without render_timelines when CDPBrowserKey is absent",
			basePath: "",
			want: initOutcome{
				HasMCPServer:  true,
				HasAssetStore: true,
				HasSceneStore: true,
				AssetServe: &assetServeResult{
					GetStatus:       http.StatusOK,
					GetContentType:  "image/png",
					GetBody:         pngBytes,
					HeadStatus:      http.StatusOK,
					HeadBodyByteLen: 0,
				},
				StreamAssetServe: &assetServeResult{
					GetStatus:       http.StatusOK,
					GetContentType:  "application/octet-stream",
					GetDisposition:  "attachment; filename=cluster.khi",
					GetBody:         khiBytes,
					HeadStatus:      http.StatusOK,
					HeadBodyByteLen: 0,
				},
				SceneServe: &sceneServeResult{
					GetStatus:       http.StatusOK,
					GetContentType:  "application/json; charset=utf-8",
					GetInspectionID: "insp-init",
					HeadStatus:      http.StatusOK,
					HeadBodyByteLen: 0,
				},
				HasRenderToolByTransport: map[string]bool{
					"streamable": false,
					"sse":        false,
				},
				HasExportToolByTransport: map[string]bool{
					"streamable": true,
					"sse":        true,
				},
			},
		},
		{
			name:           "mounts endpoints with render_timelines at root base path",
			withCDPBrowser: true,
			basePath:       "",
			want: initOutcome{
				HasMCPServer:  true,
				HasAssetStore: true,
				HasSceneStore: true,
				AssetServe: &assetServeResult{
					GetStatus:       http.StatusOK,
					GetContentType:  "image/png",
					GetBody:         pngBytes,
					HeadStatus:      http.StatusOK,
					HeadBodyByteLen: 0,
				},
				StreamAssetServe: &assetServeResult{
					GetStatus:       http.StatusOK,
					GetContentType:  "application/octet-stream",
					GetDisposition:  "attachment; filename=cluster.khi",
					GetBody:         khiBytes,
					HeadStatus:      http.StatusOK,
					HeadBodyByteLen: 0,
				},
				SceneServe: &sceneServeResult{
					GetStatus:       http.StatusOK,
					GetContentType:  "application/json; charset=utf-8",
					GetInspectionID: "insp-init",
					HeadStatus:      http.StatusOK,
					HeadBodyByteLen: 0,
				},
				HasRenderToolByTransport: map[string]bool{
					"streamable": true,
					"sse":        true,
				},
				HasExportToolByTransport: map[string]bool{
					"streamable": true,
					"sse":        true,
				},
			},
		},
		{
			name:           "mounts endpoints with render_timelines under custom base path",
			withCDPBrowser: true,
			basePath:       "/khi-base",
			probePaths: []string{
				"/mcp",
				"/mcp/sse",
				"/api/v1/mcp-assets/missing.png",
				"/api/v1/mcp-scenes/scn_missing",
			},
			want: initOutcome{
				HasMCPServer:  true,
				HasAssetStore: true,
				HasSceneStore: true,
				AssetServe: &assetServeResult{
					GetStatus:       http.StatusOK,
					GetContentType:  "image/png",
					GetBody:         pngBytes,
					HeadStatus:      http.StatusOK,
					HeadBodyByteLen: 0,
				},
				StreamAssetServe: &assetServeResult{
					GetStatus:       http.StatusOK,
					GetContentType:  "application/octet-stream",
					GetDisposition:  "attachment; filename=cluster.khi",
					GetBody:         khiBytes,
					HeadStatus:      http.StatusOK,
					HeadBodyByteLen: 0,
				},
				SceneServe: &sceneServeResult{
					GetStatus:       http.StatusOK,
					GetContentType:  "application/json; charset=utf-8",
					GetInspectionID: "insp-init",
					HeadStatus:      http.StatusOK,
					HeadBodyByteLen: 0,
				},
				HasRenderToolByTransport: map[string]bool{
					"streamable": true,
					"sse":        true,
				},
				HasExportToolByTransport: map[string]bool{
					"streamable": true,
					"sse":        true,
				},
				ProbeStatuses: map[string]int{
					"/mcp":                           http.StatusNotFound,
					"/mcp/sse":                       http.StatusNotFound,
					"/api/v1/mcp-assets/missing.png": http.StatusNotFound,
					"/api/v1/mcp-scenes/scn_missing": http.StatusNotFound,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			engine := coreinit.NewEngine(context.Background())
			t.Cleanup(func() {
				if err := engine.Terminate(); err != nil {
					t.Errorf("engine.Terminate() failed: %v", err)
				}
			})
			ctx := engine.Context()

			coreinit.Set(ctx, JobParametersKey, &parameters.JobParameters{
				JobMode: &tc.jobMode,
			})
			host := "127.0.0.1"
			port := 8080
			coreinit.Set(ctx, ServerParametersKey, &parameters.ServerParameters{
				Host: &host,
				Port: &port,
			})
			coreinit.Set(ctx, BasePathKey, tc.basePath)
			if tc.withCDPBrowser {
				coreinit.Set(ctx, CDPBrowserKey, cdp.NewBrowserFromPageWSURL("ws://127.0.0.1:9222/devtools/page/1"))
			}

			taskServer, err := coreinspection.NewServer(nil)
			if err != nil {
				t.Fatalf("coreinspection.NewServer() failed: %v", err)
			}
			coreinit.Set(ctx, InspectionTaskServerKey, taskServer)

			indexMgr := workbench.NewInspectionIndexManager(taskServer, t.TempDir())
			workbenchMgr := workbench.NewWorkbenchManager(taskServer, indexMgr, 64*1024*1024)
			coreinit.Set(ctx, WorkbenchManagerKey, workbenchMgr)
			coreinit.Set(ctx, UploadURLIssuerKey, uploadurl.NewIssuer("http://127.0.0.1:8080/api/v1/file-upload/", 1024, uploadurl.DefaultTTL))

			ginEngine := gin.New()
			var router gin.IRouter = ginEngine.Group(tc.basePath)
			coreinit.Set(ctx, GinRouterKey, router)

			if err := MCPServerInitializer.Init(ctx); err != nil {
				t.Fatalf("MCPServerInitializer.Init() failed: %v", err)
			}

			_, hasMCPServer := coreinit.Get(ctx, MCPServerKey)
			assetStore, hasAssetStore := coreinit.Get(ctx, MCPAssetStoreKey)
			sceneStore, hasSceneStore := coreinit.Get(ctx, MCPSceneStoreKey)

			got := initOutcome{
				HasMCPServer:  hasMCPServer,
				HasAssetStore: hasAssetStore,
				HasSceneStore: hasSceneStore,
			}

			if hasAssetStore {
				grant, err := assetStore.Issue(pngBytes, "image/png", ".png", "")
				if err != nil {
					t.Fatalf("assetStore.Issue() unexpected error = %v", err)
				}

				getReq := httptest.NewRequest(http.MethodGet, grant.URL, nil)
				getRec := httptest.NewRecorder()
				ginEngine.ServeHTTP(getRec, getReq)

				headReq := httptest.NewRequest(http.MethodHead, grant.URL, nil)
				headRec := httptest.NewRecorder()
				ginEngine.ServeHTTP(headRec, headReq)

				got.AssetServe = &assetServeResult{
					GetStatus:       getRec.Code,
					GetContentType:  getRec.Header().Get("Content-Type"),
					GetDisposition:  getRec.Header().Get("Content-Disposition"),
					GetBody:         getRec.Body.Bytes(),
					HeadStatus:      headRec.Code,
					HeadBodyByteLen: headRec.Body.Len(),
				}

				streamGrant := assetStore.IssueStream(testStreamAsset{data: khiBytes}, "application/octet-stream", ".khi", "cluster.khi")

				streamGetReq := httptest.NewRequest(http.MethodGet, streamGrant.URL, nil)
				streamGetRec := httptest.NewRecorder()
				ginEngine.ServeHTTP(streamGetRec, streamGetReq)

				streamHeadReq := httptest.NewRequest(http.MethodHead, streamGrant.URL, nil)
				streamHeadRec := httptest.NewRecorder()
				ginEngine.ServeHTTP(streamHeadRec, streamHeadReq)

				got.StreamAssetServe = &assetServeResult{
					GetStatus:       streamGetRec.Code,
					GetContentType:  streamGetRec.Header().Get("Content-Type"),
					GetDisposition:  streamGetRec.Header().Get("Content-Disposition"),
					GetBody:         streamGetRec.Body.Bytes(),
					HeadStatus:      streamHeadRec.Code,
					HeadBodyByteLen: streamHeadRec.Body.Len(),
				}
			}

			if hasSceneStore {
				stored, err := sceneStore.Issue("", scene.Spec{InspectionID: "insp-init"}, scene.Document{InspectionID: "insp-init"})
				if err != nil {
					t.Fatalf("sceneStore.Issue() failed: %v", err)
				}
				sceneURL := "http://127.0.0.1:8080" + tc.basePath + mcpScenesPath + stored.SceneID

				getReq := httptest.NewRequest(http.MethodGet, sceneURL, nil)
				getRec := httptest.NewRecorder()
				ginEngine.ServeHTTP(getRec, getReq)

				var decoded scene.Document
				if getRec.Code == http.StatusOK {
					if err := json.Unmarshal(getRec.Body.Bytes(), &decoded); err != nil {
						t.Fatalf("json.Unmarshal(scene response) failed: %v", err)
					}
				}

				headReq := httptest.NewRequest(http.MethodHead, sceneURL, nil)
				headRec := httptest.NewRecorder()
				ginEngine.ServeHTTP(headRec, headReq)

				got.SceneServe = &sceneServeResult{
					GetStatus:       getRec.Code,
					GetContentType:  getRec.Header().Get("Content-Type"),
					GetInspectionID: decoded.InspectionID,
					HeadStatus:      headRec.Code,
					HeadBodyByteLen: headRec.Body.Len(),
				}
			}

			if len(tc.probePaths) > 0 {
				got.ProbeStatuses = make(map[string]int, len(tc.probePaths))
				for _, path := range tc.probePaths {
					req := httptest.NewRequest(http.MethodGet, path, nil)
					rec := httptest.NewRecorder()
					ginEngine.ServeHTTP(rec, req)
					got.ProbeStatuses[path] = rec.Code
				}
			}

			if hasMCPServer {
				ts := httptest.NewServer(ginEngine)
				defer ts.Close()

				transports := []struct {
					name      string
					transport mcpsdk.Transport
				}{
					{
						name: "streamable",
						transport: &mcpsdk.StreamableClientTransport{
							Endpoint: ts.URL + tc.basePath + "/mcp",
						},
					},
					{
						name: "sse",
						transport: &mcpsdk.SSEClientTransport{
							Endpoint: ts.URL + tc.basePath + "/mcp/sse",
						},
					},
				}

				got.HasRenderToolByTransport = make(map[string]bool, len(transports))
				got.HasExportToolByTransport = make(map[string]bool, len(transports))
				for _, tr := range transports {
					clientCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					client := mcpsdk.NewClient(&mcpsdk.Implementation{
						Name:    "test-client",
						Version: "1.0.0",
					}, nil)

					session, err := client.Connect(clientCtx, tr.transport, nil)
					if err != nil {
						cancel()
						t.Fatalf("client.Connect() failed for %s: %v", tr.name, err)
					}

					tools, err := session.ListTools(clientCtx, nil)
					session.Close()
					cancel()
					if err != nil {
						t.Fatalf("session.ListTools() failed for %s: %v", tr.name, err)
					}

					got.HasRenderToolByTransport[tr.name] = slices.ContainsFunc(tools.Tools, func(tool *mcpsdk.Tool) bool {
						return tool.Name == "render_timelines"
					})
					got.HasExportToolByTransport[tr.name] = slices.ContainsFunc(tools.Tools, func(tool *mcpsdk.Tool) bool {
						return tool.Name == "export_inspection"
					})
				}
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("MCPServerInitializer.Init() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestMCPServerInitializer_OriginProtection verifies that MCPServerInitializer wires MCPOriginProtectionMiddleware onto /mcp and /mcp/sse (including custom base paths).
func TestMCPServerInitializer_OriginProtection(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const wantForbiddenBody = "Forbidden: cross-origin request rejected"

	testCases := []struct {
		name            string
		basePath        string
		requestPath     string
		secFetchSite    string
		origin          string
		useServerOrigin bool
		want            mcpOriginOutcome
	}{
		// Rejects cross-site GET requests to /mcp with a static 403 body without reflecting Origin.
		{
			name:         "rejects cross-site GET to /mcp",
			requestPath:  "/mcp",
			secFetchSite: "cross-site",
			origin:       "https://other.example.net",
			want: mcpOriginOutcome{
				Forbidden:     true,
				ForbiddenBody: wantForbiddenBody,
			},
		},
		// Rejects cross-site GET requests to /mcp/sse with a static 403 body without reflecting Origin.
		{
			name:         "rejects cross-site GET to /mcp/sse",
			requestPath:  "/mcp/sse",
			secFetchSite: "cross-site",
			origin:       "https://other.example.net",
			want: mcpOriginOutcome{
				Forbidden:     true,
				ForbiddenBody: wantForbiddenBody,
			},
		},
		// Rejects legacy GET requests to /mcp/sse with a foreign Origin header and no Sec-Fetch-Site.
		{
			name:        "rejects foreign Origin GET to /mcp/sse",
			requestPath: "/mcp/sse",
			origin:      "http://other.example.net",
			want: mcpOriginOutcome{
				Forbidden:     true,
				ForbiddenBody: wantForbiddenBody,
			},
		},
		// Rejects cross-site GET requests to /mcp/sse even when mounted under a custom base path.
		{
			name:         "rejects cross-site GET to /mcp/sse under custom base path",
			basePath:     "/khi",
			requestPath:  "/khi/mcp/sse",
			secFetchSite: "cross-site",
			origin:       "https://other.example.net",
			want: mcpOriginOutcome{
				Forbidden:     true,
				ForbiddenBody: wantForbiddenBody,
			},
		},
		// Allows same-origin browser GET requests to /mcp.
		{
			name:         "allows same-origin GET to /mcp",
			requestPath:  "/mcp",
			secFetchSite: "same-origin",
			want:         mcpOriginOutcome{AllowedReachable: true},
		},
		// Allows legacy GET requests to /mcp/sse without Sec-Fetch-Site when Origin matches the server Host.
		{
			name:            "allows matching Origin GET to /mcp/sse",
			requestPath:     "/mcp/sse",
			useServerOrigin: true,
			want:            mcpOriginOutcome{AllowedReachable: true},
		},
		// Allows non-browser MCP client GET requests to /mcp/sse without Sec-Fetch-Site or Origin headers.
		{
			name:        "allows non-browser GET to /mcp/sse",
			requestPath: "/mcp/sse",
			want:        mcpOriginOutcome{AllowedReachable: true},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts := startMCPTestServer(t, tc.basePath, false, nil)
			origin := tc.origin
			if tc.useServerOrigin {
				origin = ts.URL
			}
			req, cancel := newMCPOriginGETRequest(t, ts.URL+tc.requestPath, tc.secFetchSite, origin)

			resp, err := ts.Client().Do(req)
			if err != nil {
				cancel()
				t.Fatalf("client.Do() failed: %v", err)
			}
			got := readMCPOriginOutcome(t, resp)
			_ = resp.Body.Close()
			cancel()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("GET %s outcome mismatch (-want +got):\n%s", tc.requestPath, diff)
			}
		})
	}
}

// startMCPTestServer initializes an MCP test server mounted at basePath with optional remote storage manager wiring and registers cleanup.
func startMCPTestServer(t *testing.T, basePath string, setRemoteManager bool, provider remotestorage.Provider) *httptest.Server {
	t.Helper()
	engine := coreinit.NewEngine(context.Background())
	t.Cleanup(func() {
		if err := engine.Terminate(); err != nil {
			t.Errorf("engine.Terminate() failed: %v", err)
		}
	})
	ctx := engine.Context()

	jobMode := false
	host := "127.0.0.1"
	port := 8080
	coreinit.Set(ctx, JobParametersKey, &parameters.JobParameters{
		JobMode: &jobMode,
	})
	coreinit.Set(ctx, ServerParametersKey, &parameters.ServerParameters{
		Host: &host,
		Port: &port,
	})
	coreinit.Set(ctx, BasePathKey, basePath)

	taskServer, err := coreinspection.NewServer(nil)
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	coreinit.Set(ctx, InspectionTaskServerKey, taskServer)

	indexMgr := workbench.NewInspectionIndexManager(taskServer, t.TempDir())
	workbenchMgr := workbench.NewWorkbenchManager(taskServer, indexMgr, 64*1024*1024)
	coreinit.Set(ctx, WorkbenchManagerKey, workbenchMgr)
	coreinit.Set(ctx, UploadURLIssuerKey, uploadurl.NewIssuer("http://127.0.0.1:8080/api/v1/file-upload/", 1024, uploadurl.DefaultTTL))
	if setRemoteManager {
		manager := remotestorage.NewManager(provider, taskServer, indexMgr)
		t.Cleanup(manager.Close)
		coreinit.Set(ctx, RemoteStorageManagerKey, manager)
	}

	ginEngine := gin.New()
	var router gin.IRouter = ginEngine.Group(basePath)
	coreinit.Set(ctx, GinRouterKey, router)

	if err := MCPServerInitializer.Init(ctx); err != nil {
		t.Fatalf("MCPServerInitializer.Init() failed: %v", err)
	}

	ts := httptest.NewServer(ginEngine)
	t.Cleanup(ts.Close)
	return ts
}

// newMCPOriginGETRequest builds a timed GET request with optional Sec-Fetch-Site and Origin headers.
func newMCPOriginGETRequest(t *testing.T, targetURL string, secFetchSite string, origin string) (*http.Request, context.CancelFunc) {
	t.Helper()
	reqCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		cancel()
		t.Fatalf("http.NewRequestWithContext() failed: %v", err)
	}
	if secFetchSite != "" {
		req.Header.Set("Sec-Fetch-Site", secFetchSite)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	return req, cancel
}

// readMCPOriginOutcome maps an HTTP response to mcpOriginOutcome without blocking on open SSE streams.
func readMCPOriginOutcome(t *testing.T, resp *http.Response) mcpOriginOutcome {
	t.Helper()
	if resp.StatusCode == http.StatusForbidden {
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("io.ReadAll() failed: %v", err)
		}
		return mcpOriginOutcome{
			Forbidden:     true,
			ForbiddenBody: string(body),
		}
	}
	return mcpOriginOutcome{
		AllowedReachable: resp.StatusCode != http.StatusNotFound && resp.StatusCode < http.StatusInternalServerError,
	}
}

func (a testStreamAsset) Size() (int64, error) {
	return int64(len(a.data)), nil
}

func (a testStreamAsset) OpenRange(offset, length int64) (io.ReadCloser, error) {
	end := min(offset+length, int64(len(a.data)))
	return io.NopCloser(bytes.NewReader(a.data[offset:end])), nil
}

// TestMCPServerInitializer_RemoteStorage verifies MCPServerInitializer declares its dependency on RemoteStorageServiceInitializer and wires RemoteStorageManagerKey into khi://remote-storage and remote storage tools.
func TestMCPServerInitializer_RemoteStorage(t *testing.T) {
	gin.SetMode(gin.TestMode)

	if !slices.Contains(MCPServerInitializer.Dependencies, InitializerIDRemoteStorageService) {
		t.Errorf("MCPServerInitializer.Dependencies = %v, want %q included", MCPServerInitializer.Dependencies, InitializerIDRemoteStorageService)
	}

	type remoteWiringOutcome struct {
		HasListTool      bool
		ResourceContains bool
		ListIsError      bool
		ListContains     bool
	}

	testCases := []struct {
		name             string
		setManagerKey    bool
		provider         remotestorage.Provider
		wantResourcePart string
		wantListPart     string
		want             remoteWiringOutcome
	}{
		// Reports DISABLED on khi://remote-storage and returns REMOTE_STORAGE_DISABLED when RemoteStorageManagerKey is absent.
		{
			name:             "absent RemoteStorageManagerKey reports disabled",
			setManagerKey:    false,
			wantResourcePart: "- Status: DISABLED",
			wantListPart:     "Error: REMOTE_STORAGE_DISABLED",
			want: remoteWiringOutcome{
				HasListTool:      true,
				ResourceContains: true,
				ListIsError:      true,
				ListContains:     true,
			},
		},
		// Reports DISABLED when RemoteStorageManagerKey holds a manager with no configured provider.
		{
			name:             "disabled manager reports disabled",
			setManagerKey:    true,
			provider:         nil,
			wantResourcePart: "- Status: DISABLED",
			wantListPart:     "Error: REMOTE_STORAGE_DISABLED",
			want: remoteWiringOutcome{
				HasListTool:      true,
				ResourceContains: true,
				ListIsError:      true,
				ListContains:     true,
			},
		},
		// Reports ENABLED with provider metadata and serves list_remote_files when RemoteStorageManagerKey holds an enabled manager.
		{
			name:          "enabled manager exposes remote storage status and tools",
			setManagerKey: true,
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					DisplayName: "Shared Archive Store",
					Capabilities: remotestorage.Capabilities{
						CanList: true,
					},
				},
			},
			wantResourcePart: "- Provider: Shared Archive Store",
			wantListPart:     "No folders or `.khi` files found.",
			want: remoteWiringOutcome{
				HasListTool:      true,
				ResourceContains: true,
				ListIsError:      false,
				ListContains:     true,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ts := startMCPTestServer(t, "", tc.setManagerKey, tc.provider)
			clientCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			client := mcpsdk.NewClient(&mcpsdk.Implementation{
				Name:    "test-client",
				Version: "1.0.0",
			}, nil)
			session, err := client.Connect(clientCtx, &mcpsdk.StreamableClientTransport{
				Endpoint: ts.URL + "/mcp",
			}, nil)
			if err != nil {
				t.Fatalf("client.Connect() failed: %v", err)
			}
			defer session.Close()

			tools, err := session.ListTools(clientCtx, nil)
			if err != nil {
				t.Fatalf("session.ListTools() failed: %v", err)
			}
			resourceRes, err := session.ReadResource(clientCtx, &mcpsdk.ReadResourceParams{
				URI: "khi://remote-storage",
			})
			if err != nil {
				t.Fatalf("session.ReadResource(khi://remote-storage) failed: %v", err)
			}
			if len(resourceRes.Contents) != 1 {
				t.Fatalf("len(resourceRes.Contents) = %d, want 1", len(resourceRes.Contents))
			}
			listRes, err := session.CallTool(clientCtx, &mcpsdk.CallToolParams{
				Name:      "list_remote_files",
				Arguments: map[string]any{},
			})
			if err != nil {
				t.Fatalf("session.CallTool(list_remote_files) failed: %v", err)
			}
			if len(listRes.Content) != 1 {
				t.Fatalf("len(listRes.Content) = %d, want 1", len(listRes.Content))
			}
			listTextContent, ok := listRes.Content[0].(*mcpsdk.TextContent)
			if !ok {
				t.Fatalf("list_remote_files content type = %T, want *mcpsdk.TextContent", listRes.Content[0])
			}

			got := remoteWiringOutcome{
				HasListTool: slices.ContainsFunc(tools.Tools, func(tool *mcpsdk.Tool) bool {
					return tool.Name == "list_remote_files"
				}),
				ResourceContains: strings.Contains(resourceRes.Contents[0].Text, tc.wantResourcePart),
				ListIsError:      listRes.IsError,
				ListContains:     strings.Contains(listTextContent.Text, tc.wantListPart),
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("remote storage MCP wiring mismatch (-want +got):\n%s\nresource:\n%s\nlist:\n%s",
					diff, resourceRes.Contents[0].Text, listTextContent.Text)
			}
		})
	}
}

// TestMCPServerInitializer_ReportUploads verifies MCPReportUploadStoreKey, PUT /api/v1/mcp-report-uploads/:uploadToken route wiring, custom base path scoping, and request_report_upload tool registration.
func TestMCPServerInitializer_ReportUploads(t *testing.T) {
	gin.SetMode(gin.TestMode)

	type reportUploadInitOutcome struct {
		HasReportUploadStore   bool
		PutStatus              int
		PutContentType         string
		PutContentTypeOptions  string
		PutResponseStatus      string
		PutResponseSizeBytes   int64
		PutResponseIDMatches   bool
		StoredContent          string
		UnprefixedProbeStatus  int
		HasRequestToolByStream bool
		HasRequestToolBySSE    bool
	}

	testCases := []struct {
		name     string
		jobMode  bool
		basePath string
		want     reportUploadInitOutcome
	}{
		// Omits MCPReportUploadStoreKey when running in job mode.
		{
			name:    "skips report upload store in job mode",
			jobMode: true,
			want: reportUploadInitOutcome{
				HasReportUploadStore: false,
			},
		},
		// Mounts PUT /api/v1/mcp-report-uploads/:uploadToken and registers request_report_upload at the root base path.
		{
			name:     "mounts report upload route and MCP tool at root base path",
			basePath: "",
			want: reportUploadInitOutcome{
				HasReportUploadStore:   true,
				PutStatus:              http.StatusOK,
				PutContentType:         "application/json",
				PutContentTypeOptions:  "nosniff",
				PutResponseStatus:      "UPLOADED",
				PutResponseSizeBytes:   21,
				PutResponseIDMatches:   true,
				StoredContent:          "# Report\n`pod-alpha`\n",
				HasRequestToolByStream: true,
				HasRequestToolBySSE:    true,
			},
		},
		// Scopes report upload URLs and route mounting under a custom base path while leaving unprefixed path unmounted.
		{
			name:     "mounts report upload route under custom base path",
			basePath: "/khi-base",
			want: reportUploadInitOutcome{
				HasReportUploadStore:   true,
				PutStatus:              http.StatusOK,
				PutContentType:         "application/json",
				PutContentTypeOptions:  "nosniff",
				PutResponseStatus:      "UPLOADED",
				PutResponseSizeBytes:   21,
				PutResponseIDMatches:   true,
				StoredContent:          "# Report\n`pod-alpha`\n",
				UnprefixedProbeStatus:  http.StatusNotFound,
				HasRequestToolByStream: true,
				HasRequestToolBySSE:    true,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			engine := coreinit.NewEngine(context.Background())
			t.Cleanup(func() {
				if err := engine.Terminate(); err != nil {
					t.Errorf("engine.Terminate() failed: %v", err)
				}
			})
			ctx := engine.Context()

			host := "127.0.0.1"
			port := 8080
			coreinit.Set(ctx, JobParametersKey, &parameters.JobParameters{JobMode: &tc.jobMode})
			coreinit.Set(ctx, ServerParametersKey, &parameters.ServerParameters{
				Host: &host,
				Port: &port,
			})
			coreinit.Set(ctx, BasePathKey, tc.basePath)

			taskServer, err := coreinspection.NewServer(nil)
			if err != nil {
				t.Fatalf("coreinspection.NewServer() failed: %v", err)
			}
			coreinit.Set(ctx, InspectionTaskServerKey, taskServer)
			indexMgr := workbench.NewInspectionIndexManager(taskServer, t.TempDir())
			coreinit.Set(ctx, WorkbenchManagerKey, workbench.NewWorkbenchManager(taskServer, indexMgr, 64*1024*1024))
			coreinit.Set(ctx, UploadURLIssuerKey, uploadurl.NewIssuer("http://127.0.0.1:8080/api/v1/file-upload/", 1024, uploadurl.DefaultTTL))

			ginEngine := gin.New()
			var router gin.IRouter = ginEngine.Group(tc.basePath)
			coreinit.Set(ctx, GinRouterKey, router)

			if err := MCPServerInitializer.Init(ctx); err != nil {
				t.Fatalf("MCPServerInitializer.Init() failed: %v", err)
			}

			reportUploadStore, hasStore := coreinit.Get(ctx, MCPReportUploadStoreKey)
			got := reportUploadInitOutcome{
				HasReportUploadStore: hasStore,
			}
			if !hasStore {
				if diff := cmp.Diff(tc.want, got); diff != "" {
					t.Errorf("MCPServerInitializer report upload outcome mismatch (-want +got):\n%s", diff)
				}
				return
			}

			grant := reportUploadStore.Issue()
			putRec := httptest.NewRecorder()
			ginEngine.ServeHTTP(putRec, httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("# Report\n`pod-alpha`\n")))
			var decoded struct {
				ReportUploadID string `json:"reportUploadId"`
				Status         string `json:"status"`
				SizeBytes      int64  `json:"sizeBytes"`
			}
			if err := json.Unmarshal(putRec.Body.Bytes(), &decoded); err != nil {
				t.Fatalf("json.Unmarshal(PUT response) failed: %v", err)
			}
			stored, err := reportUploadStore.Lookup(grant.ReportUploadID)
			if err != nil {
				t.Fatalf("reportUploadStore.Lookup() failed: %v", err)
			}
			got.PutStatus = putRec.Code
			got.PutContentType = putRec.Header().Get("Content-Type")
			got.PutContentTypeOptions = putRec.Header().Get("X-Content-Type-Options")
			got.PutResponseStatus = decoded.Status
			got.PutResponseSizeBytes = decoded.SizeBytes
			got.PutResponseIDMatches = decoded.ReportUploadID == grant.ReportUploadID
			got.StoredContent = stored

			if tc.basePath != "" {
				probeRec := httptest.NewRecorder()
				ginEngine.ServeHTTP(probeRec, httptest.NewRequest(http.MethodPut, mcpReportUploadsPath+"missing", strings.NewReader("# Report")))
				got.UnprefixedProbeStatus = probeRec.Code
			}

			ts := httptest.NewServer(ginEngine)
			defer ts.Close()
			got.HasRequestToolByStream = mcpTransportHasTool(t, &mcpsdk.StreamableClientTransport{
				Endpoint: ts.URL + tc.basePath + "/mcp",
			}, "request_report_upload")
			got.HasRequestToolBySSE = mcpTransportHasTool(t, &mcpsdk.SSEClientTransport{
				Endpoint: ts.URL + tc.basePath + "/mcp/sse",
			}, "request_report_upload")

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("MCPServerInitializer report upload outcome mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestBuildReportRegistry verifies extra embedder registration alongside defaults and duplicate rejection.
func TestBuildReportRegistry(t *testing.T) {
	defaultSpecs := report.NewDefaultRegistry().List()
	defaultTypes := make([]string, len(defaultSpecs))
	for i, spec := range defaultSpecs {
		defaultTypes[i] = spec.Type
	}
	wantWithCustom := append([]string{
		"custom_note",
	}, defaultTypes...)
	testCases := []struct {
		name        string
		extraTypes  []string
		wantErrPart string
		wantTypes   []string
	}{
		// Registers an extra embedder alongside the default registry embedders.
		{
			name: "registers extra embedder",
			extraTypes: []string{
				"custom_note",
			},
			wantTypes: wantWithCustom,
		},
		// Rejects a duplicate extra embedder sharing an already registered type.
		{
			name: "rejects duplicate embedder",
			extraTypes: []string{
				"custom_note",
				"custom_note",
			},
			wantErrPart: "custom_note",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			engine := coreinit.NewEngine(context.Background())
			t.Cleanup(func() {
				if termErr := engine.Terminate(); termErr != nil {
					t.Errorf("engine.Terminate() failed: %v", termErr)
				}
			})
			ctx := engine.Context()
			for _, extraType := range tc.extraTypes {
				AddReportEmbedders(ctx, testReportEmbedder{
					embedType: extraType,
				})
			}

			reg, err := buildReportRegistry(ctx)

			if tc.wantErrPart != "" {
				if err == nil {
					t.Fatalf("buildReportRegistry() err = nil, want error containing %q", tc.wantErrPart)
				}
				if !strings.Contains(err.Error(), tc.wantErrPart) {
					t.Errorf("buildReportRegistry() err = %q, want substring %q", err.Error(), tc.wantErrPart)
				}
				return
			}
			if err != nil {
				t.Fatalf("buildReportRegistry() unexpected error: %v", err)
			}
			specs := reg.List()
			gotTypes := make([]string, len(specs))
			for i, spec := range specs {
				gotTypes[i] = spec.Type
			}
			if diff := cmp.Diff(tc.wantTypes, gotTypes); diff != "" {
				t.Errorf("registry types mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func mcpTransportHasTool(t *testing.T, transport mcpsdk.Transport, toolName string) bool {
	t.Helper()
	clientCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := mcpsdk.NewClient(&mcpsdk.Implementation{
		Name:    "test-client",
		Version: "1.0.0",
	}, nil)
	session, err := client.Connect(clientCtx, transport, nil)
	if err != nil {
		t.Fatalf("client.Connect() failed: %v", err)
	}
	defer session.Close()
	tools, err := session.ListTools(clientCtx, nil)
	if err != nil {
		t.Fatalf("session.ListTools() failed: %v", err)
	}
	return slices.ContainsFunc(tools.Tools, func(tool *mcpsdk.Tool) bool {
		return tool.Name == toolName
	})
}

func (e testReportEmbedder) Type() string {
	return e.embedType
}

func (e testReportEmbedder) Describe() report.EmbedderSpec {
	return report.EmbedderSpec{
		Type:    e.embedType,
		Summary: "test embedder",
		Example: "example",
	}
}

func (e testReportEmbedder) Validate(_ context.Context, _ *report.EmbedContext, _ report.EmbedRequest) []report.DirectiveDiagnostic {
	return nil
}

func (e testReportEmbedder) Render(_ context.Context, _ *report.EmbedContext, _ report.EmbedRequest) (string, error) {
	return "ok", nil
}

// TestMCPServerInitializer_ApproveConfirmationTool verifies approve_confirmation is registered on both /mcp and /mcp/sse and updates a shared ApprovalStoreKey when provided.
func TestMCPServerInitializer_ApproveConfirmationTool(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := coreinit.NewEngine(context.Background())
	t.Cleanup(func() {
		if err := engine.Terminate(); err != nil {
			t.Errorf("engine.Terminate() failed: %v", err)
		}
	})
	ctx := engine.Context()
	jobMode := false
	host := "127.0.0.1"
	port := 8080
	coreinit.Set(ctx, JobParametersKey, &parameters.JobParameters{JobMode: &jobMode})
	coreinit.Set(ctx, ServerParametersKey, &parameters.ServerParameters{Host: &host, Port: &port})
	coreinit.Set(ctx, BasePathKey, "")
	taskServer, err := coreinspection.NewServer(nil)
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	coreinit.Set(ctx, InspectionTaskServerKey, taskServer)
	indexMgr := workbench.NewInspectionIndexManager(taskServer, t.TempDir())
	coreinit.Set(ctx, WorkbenchManagerKey, workbench.NewWorkbenchManager(taskServer, indexMgr, 64*1024*1024))
	coreinit.Set(ctx, UploadURLIssuerKey, uploadurl.NewIssuer("http://127.0.0.1:8080/api/v1/file-upload/", 1024, uploadurl.DefaultTTL))
	sharedStore := popup.NewApprovalStore()
	sharedStore.RecordPending(popup.ConfirmRequest{Key: "shared-confirm", Title: "Shared Step"})
	coreinit.Set(ctx, ApprovalStoreKey, sharedStore)
	ginEngine := gin.New()
	coreinit.Set(ctx, GinRouterKey, gin.IRouter(ginEngine.Group("")))
	if err := MCPServerInitializer.Init(ctx); err != nil {
		t.Fatalf("MCPServerInitializer.Init() failed: %v", err)
	}
	ts := httptest.NewServer(ginEngine)
	t.Cleanup(ts.Close)

	hasStreamable := mcpTransportHasTool(t, &mcpsdk.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, "approve_confirmation")
	hasSSE := mcpTransportHasTool(t, &mcpsdk.SSEClientTransport{Endpoint: ts.URL + "/mcp/sse"}, "approve_confirmation")
	clientCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(clientCtx, &mcpsdk.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatalf("client.Connect() failed: %v", err)
	}
	defer session.Close()
	callRes, callErr := session.CallTool(clientCtx, &mcpsdk.CallToolParams{
		Name:      "approve_confirmation",
		Arguments: map[string]any{"key": "shared-confirm"},
	})

	if !hasStreamable || !hasSSE {
		t.Errorf("approve_confirmation exposure = (streamable:%v, sse:%v), want (true, true)", hasStreamable, hasSSE)
	}
	if callErr != nil || callRes.IsError {
		t.Fatalf("CallTool(approve_confirmation) = (%+v, %v), want success", callRes, callErr)
	}
	if !sharedStore.IsApproved("shared-confirm") {
		t.Error("sharedStore.IsApproved(shared-confirm) = false after tool call, want true")
	}
}
