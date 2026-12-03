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
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/accesstoken"
	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1/apiv1connect"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// TestAccessTokenInitializer verifies route registration across root/custom base paths and job mode, as well as store registration in InitContext.
func TestAccessTokenInitializer(t *testing.T) {
	gin.SetMode(gin.TestMode)

	testCases := []struct {
		name         string
		jobMode      bool
		oauthEnabled bool
		basePath     string
		requestPath  string
		wantHit      bool
	}{
		// Mounts AccessTokenService at the root path when not in job mode.
		{
			name:        "registers route at root in server mode",
			jobMode:     false,
			basePath:    "",
			requestPath: apiv1connect.AccessTokenServiceGetAccessTokenStatusProcedure,
			wantHit:     true,
		},
		// Mounts AccessTokenService under a custom base path prefix.
		{
			name:        "registers route under custom base path",
			jobMode:     false,
			basePath:    "/khi",
			requestPath: "/khi" + apiv1connect.AccessTokenServiceGetAccessTokenStatusProcedure,
			wantHit:     true,
		},
		// Mounts AccessTokenService when OAuth parameters are enabled.
		{
			name:         "registers route when oauth is enabled",
			jobMode:      false,
			oauthEnabled: true,
			basePath:     "",
			requestPath:  apiv1connect.AccessTokenServiceGetAccessTokenStatusProcedure,
			wantHit:      true,
		},
		// Skips HTTP route registration when running in job mode while still initializing AccessTokenStoreKey.
		{
			name:        "skips route registration in job mode",
			jobMode:     true,
			basePath:    "",
			requestPath: apiv1connect.AccessTokenServiceGetAccessTokenStatusProcedure,
			wantHit:     false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			engine := coreinit.NewEngine(context.Background())
			ctx := engine.Context()

			taskServer, err := coreinspection.NewServer(nil)
			if err != nil {
				t.Fatalf("coreinspection.NewServer() failed: %v", err)
			}
			coreinit.Set(ctx, InspectionTaskServerKey, taskServer)
			coreinit.Set(ctx, JobParametersKey, &parameters.JobParameters{JobMode: &tc.jobMode})
			coreinit.Set(ctx, AuthParametersKey, newTestAuthParameters(tc.oauthEnabled))

			ginEngine := gin.New()
			if !tc.jobMode {
				coreinit.Set(ctx, GinRouterKey, gin.IRouter(ginEngine.Group(tc.basePath)))
				coreinit.Set(ctx, BasePathKey, tc.basePath)
			}

			if err := AccessTokenInitializer.Init(ctx); err != nil {
				t.Fatalf("AccessTokenInitializer.Init() unexpected error: %v", err)
			}

			store, found := coreinit.Get(ctx, AccessTokenStoreKey)
			if !found || store == nil {
				t.Fatal("AccessTokenStoreKey not set in InitContext")
			}

			req := httptest.NewRequest(http.MethodPost, tc.requestPath, bytes.NewBufferString(`{}`))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			ginEngine.ServeHTTP(rec, req)

			if tc.wantHit && rec.Code != http.StatusOK {
				t.Errorf("POST %q status = %d, want %d (body: %s)", tc.requestPath, rec.Code, http.StatusOK, rec.Body.String())
			}
			if !tc.wantHit && rec.Code != http.StatusNotFound {
				t.Errorf("POST %q status = %d, want %d", tc.requestPath, rec.Code, http.StatusNotFound)
			}
		})
	}
}

// TestAccessTokenCacheInvalidationInterceptor verifies that GlobalSharedMap is preserved until the override store version changes and replaced on update and clear.
func TestAccessTokenCacheInvalidationInterceptor(t *testing.T) {
	store := accesstoken.NewStore()
	interceptor := newAccessTokenCacheInvalidationInterceptor(store)
	initialMap := typedmap.NewTypedMap()
	baseCtx := khictx.WithValue(t.Context(), inspectioncore.GlobalSharedMap, initialMap)

	captureMap := func() *typedmap.TypedMap {
		t.Helper()
		var got *typedmap.TypedMap
		err := interceptor(baseCtx, &inspectioncore.InspectionRequest{}, func(nextCtx context.Context) error {
			got = khictx.MustGetValue(nextCtx, inspectioncore.GlobalSharedMap)
			return nil
		})
		if err != nil {
			t.Fatalf("interceptor() unexpected error: %v", err)
		}
		return got
	}

	firstMap := captureMap()
	if firstMap != initialMap {
		t.Error("expected original GlobalSharedMap before any token update")
	}

	if err := store.Update("tok-1"); err != nil {
		t.Fatalf("store.Update() unexpected error: %v", err)
	}
	secondMap := captureMap()
	if secondMap == initialMap {
		t.Error("expected a new GlobalSharedMap after store.Update()")
	}
	thirdMap := captureMap()
	if thirdMap != secondMap {
		t.Error("expected GlobalSharedMap to be reused while version is unchanged")
	}

	store.Clear()
	fourthMap := captureMap()
	if fourthMap == secondMap || fourthMap == initialMap {
		t.Error("expected a fresh GlobalSharedMap after store.Clear()")
	}
}

// newTestAuthParameters constructs an AuthParameters value with OAuth either enabled or disabled.
func newTestAuthParameters(oauthEnabled bool) *parameters.AuthParameters {
	empty := ""
	if !oauthEnabled {
		return &parameters.AuthParameters{
			OAuthClientID:                  &empty,
			OAuthClientSecret:              &empty,
			OAuthRedirectURI:               &empty,
			OAuthRedirectTargetServingPath: &empty,
		}
	}
	clientID := "client-id"
	clientSecret := "client-secret"
	redirectURI := "http://127.0.0.1:8080/oauth/callback"
	servingPath := "/oauth/callback"
	return &parameters.AuthParameters{
		OAuthClientID:                  &clientID,
		OAuthClientSecret:              &clientSecret,
		OAuthRedirectURI:               &redirectURI,
		OAuthRedirectTargetServingPath: &servingPath,
	}
}
