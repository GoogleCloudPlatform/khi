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
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/gin-gonic/gin"

	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1/apiv1connect"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
)

type stubRemoteStorageProvider struct {
	info remotestorage.ProviderInfo
}

func (p *stubRemoteStorageProvider) Info() remotestorage.ProviderInfo {
	return p.info
}

func (p *stubRemoteStorageProvider) ListEntries(ctx context.Context, req remotestorage.ListRequest) (*remotestorage.ListResult, error) {
	return &remotestorage.ListResult{}, nil
}

func (p *stubRemoteStorageProvider) DownloadEntry(ctx context.Context, req remotestorage.DownloadRequest, dest io.Writer, onProgress remotestorage.ProgressFunc) (*remotestorage.Entry, error) {
	return nil, nil
}

func (p *stubRemoteStorageProvider) UploadEntry(ctx context.Context, req remotestorage.UploadRequest, src io.Reader, onProgress remotestorage.ProgressFunc) (*remotestorage.UploadResult, error) {
	return &remotestorage.UploadResult{}, nil
}

// TestRemoteStorageServiceInitializer_SkipsInJobMode verifies job mode skips manager registration and route mounting.
func TestRemoteStorageServiceInitializer_SkipsInJobMode(t *testing.T) {
	_, ctx, ginEngine := setupRemoteStorageInitContext(t, true, "", nil)

	err := RemoteStorageServiceInitializer.Init(ctx)

	if err != nil {
		t.Fatalf("RemoteStorageServiceInitializer.Init() unexpected error: %v", err)
	}
	if _, hasManager := coreinit.Get(ctx, RemoteStorageManagerKey); hasManager {
		t.Errorf("RemoteStorageManagerKey was set unexpectedly in job mode")
	}
	req := httptest.NewRequest(http.MethodPost, apiv1connect.RemoteStorageServiceGetRemoteStorageInfoProcedure, nil)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	ginEngine.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("job mode route status = %d, want 404", w.Code)
	}
}

// TestRemoteStorageServiceInitializer_MountsService verifies disabled and enabled route mounting, manager registration, and termination cleanup.
func TestRemoteStorageServiceInitializer_MountsService(t *testing.T) {
	testCases := []struct {
		name            string
		basePath        string
		provider        remotestorage.Provider
		wantEnabled     bool
		wantDisplayName string
	}{
		// Mounts RemoteStorageService at root returning enabled=false when no provider is configured.
		{
			name:        "mounts disabled service when no provider is configured",
			basePath:    "",
			wantEnabled: false,
		},
		// Mounts RemoteStorageService under a custom base path returning configured provider metadata.
		{
			name:     "mounts enabled service with configured provider under custom base path",
			basePath: "/custom/prefix",
			provider: &stubRemoteStorageProvider{
				info: remotestorage.ProviderInfo{
					DisplayName: "Archive Store",
					Description: "Shared remote archive store",
					Capabilities: remotestorage.Capabilities{
						CanList:   true,
						CanImport: true,
					},
				},
			},
			wantEnabled:     true,
			wantDisplayName: "Archive Store",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			engine, ctx, ginEngine := setupRemoteStorageInitContext(t, false, tc.basePath, tc.provider)

			err := RemoteStorageServiceInitializer.Init(ctx)
			if err != nil {
				t.Fatalf("RemoteStorageServiceInitializer.Init() unexpected error: %v", err)
			}
			manager, hasManager := coreinit.Get(ctx, RemoteStorageManagerKey)
			if !hasManager {
				t.Fatalf("RemoteStorageManagerKey not set")
			}
			httpServer := httptest.NewServer(ginEngine)
			t.Cleanup(httpServer.Close)
			client := apiv1connect.NewRemoteStorageServiceClient(httpServer.Client(), httpServer.URL+tc.basePath)
			infoResp, err := client.GetRemoteStorageInfo(context.Background(), connect.NewRequest(&apiv1.GetRemoteStorageInfoRequest{}))
			termErr := engine.Terminate()

			if err != nil {
				t.Fatalf("GetRemoteStorageInfo() unexpected error: %v", err)
			}
			if termErr != nil {
				t.Fatalf("engine.Terminate() failed: %v", termErr)
			}
			if manager.Enabled() != tc.wantEnabled {
				t.Errorf("manager.Enabled() = %v, want %v", manager.Enabled(), tc.wantEnabled)
			}
			if infoResp.Msg.GetEnabled() != tc.wantEnabled {
				t.Errorf("GetRemoteStorageInfo().Enabled = %v, want %v", infoResp.Msg.GetEnabled(), tc.wantEnabled)
			}
			if infoResp.Msg.GetDisplayName() != tc.wantDisplayName {
				t.Errorf("GetRemoteStorageInfo().DisplayName = %q, want %q", infoResp.Msg.GetDisplayName(), tc.wantDisplayName)
			}
		})
	}
}

// TestRemoteStorageServiceInitializer_TerminateClosesManager verifies engine termination closes the registered Manager's async job managers.
func TestRemoteStorageServiceInitializer_TerminateClosesManager(t *testing.T) {
	provider := &stubRemoteStorageProvider{
		info: remotestorage.ProviderInfo{
			DisplayName:  "Archive Store",
			Capabilities: remotestorage.Capabilities{CanImport: true},
		},
	}
	engine, ctx, _ := setupRemoteStorageInitContext(t, false, "", provider)
	if err := RemoteStorageServiceInitializer.Init(ctx); err != nil {
		t.Fatalf("RemoteStorageServiceInitializer.Init() failed: %v", err)
	}
	manager := coreinit.MustGet(ctx, RemoteStorageManagerKey)

	termErr := engine.Terminate()
	_, closedErr := manager.StartImportTransfer(context.Background(), remotestorage.ImportRequest{EntryID: "after-close"}, 0)

	if termErr != nil {
		t.Fatalf("engine.Terminate() failed: %v", termErr)
	}
	if connect.CodeOf(closedErr) != connect.CodeFailedPrecondition {
		t.Errorf("StartImportTransfer() after Terminate code = %v, want CodeFailedPrecondition (err=%v)", connect.CodeOf(closedErr), closedErr)
	}
}

func setupRemoteStorageInitContext(
	t *testing.T,
	jobMode bool,
	basePath string,
	provider remotestorage.Provider,
) (*coreinit.Engine, *coreinit.InitContext, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	engine := coreinit.NewEngine(context.Background())
	t.Cleanup(func() {
		if err := engine.Terminate(); err != nil {
			t.Errorf("engine.Terminate() failed: %v", err)
		}
	})
	ctx := engine.Context()

	coreinit.Set(ctx, JobParametersKey, &parameters.JobParameters{
		JobMode: testutil.P(jobMode),
	})
	ginEngine := gin.New()
	var router gin.IRouter = ginEngine.Group(basePath)
	taskServer, err := coreinspection.NewServer(nil)
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	coreinit.Set(ctx, InspectionTaskServerKey, taskServer)
	coreinit.Set(ctx, InspectionIndexManagerKey, workbench.NewInspectionIndexManager(taskServer, t.TempDir()))
	coreinit.Set(ctx, GinRouterKey, router)
	coreinit.Set(ctx, BasePathKey, basePath)
	if provider != nil {
		coreinit.Set(ctx, RemoteStorageProviderKey, provider)
	}
	return engine, ctx, ginEngine
}
