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
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"

	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
)

// TestOAuthInitializer_Init_Enabled verifies OAuthServer creation, scope merging via AddOAuthScopes, and callback route mounting.
func TestOAuthInitializer_Init_Enabled(t *testing.T) {
	testCases := []struct {
		name         string
		scopeBatches [][]string
		wantScopes   []string
	}{
		// Initializes OAuthServer with DefaultOAuthScope when no extra scopes are registered.
		{
			name:       "default scope only",
			wantScopes: []string{parameters.DefaultOAuthScope},
		},
		// Merges, trims, and deduplicates scopes contributed across multiple AddOAuthScopes calls in order.
		{
			name: "merges and deduplicates scopes from multiple AddOAuthScopes calls",
			scopeBatches: [][]string{
				{"  https://www.googleapis.com/auth/drive.readonly  ", ""},
				{
					parameters.DefaultOAuthScope,
					"https://www.googleapis.com/auth/drive.readonly",
					"https://www.googleapis.com/auth/userinfo.email",
				},
			},
			wantScopes: []string{
				parameters.DefaultOAuthScope,
				"https://www.googleapis.com/auth/drive.readonly",
				"https://www.googleapis.com/auth/userinfo.email",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, ginEngine := setupOAuthInitContext(t, false, newEnabledOAuthParams(), true, tc.scopeBatches)

			err := OAuthInitializer.Init(ctx)

			if err != nil {
				t.Fatalf("OAuthInitializer.Init() unexpected error: %v", err)
			}
			oauthServer, ok := coreinit.Get(ctx, OAuthServerKey)
			if !ok || oauthServer == nil {
				t.Fatalf("OAuthServerKey = (%v, %v), want non-nil *oauth.OAuthServer", oauthServer, ok)
			}
			if oauthServer.TokenSource() == nil {
				t.Error("oauthServer.TokenSource() = nil, want non-nil oauth2.TokenSource")
			}
			if diff := cmp.Diff(tc.wantScopes, oauthServer.Scopes()); diff != "" {
				t.Errorf("oauthServer.Scopes() mismatch (-want +got):\n%s", diff)
			}
			assertGinRouteRegistered(t, ginEngine, http.MethodGet, "/oauth/callback")
		})
	}
}

// TestOAuthInitializer_Init_SkipsAndErrors verifies job-mode skipping, disabled-OAuth skipping, and invalid-scope error handling.
func TestOAuthInitializer_Init_SkipsAndErrors(t *testing.T) {
	testCases := []struct {
		name          string
		jobMode       bool
		authParams    *parameters.AuthParameters
		provideEngine bool
		scopeBatches  [][]string
		wantErr       bool
	}{
		// Skips OAuth setup in job mode without requiring GinEngineKey even when OAuth parameters are set.
		{
			name:          "skips initialization in job mode",
			jobMode:       true,
			authParams:    newEnabledOAuthParams(),
			provideEngine: false,
		},
		// Skips OAuth setup when OAuth parameters are not configured.
		{
			name:          "skips initialization when OAuth is disabled",
			jobMode:       false,
			authParams:    newDisabledOAuthParams(),
			provideEngine: true,
		},
		// Fails initialization without setting OAuthServerKey when a contributed scope violates RFC 6749 syntax.
		{
			name:          "returns error on invalid contributed scope",
			jobMode:       false,
			authParams:    newEnabledOAuthParams(),
			provideEngine: true,
			scopeBatches: [][]string{
				{"https://www.googleapis.com/auth/drive https://www.googleapis.com/auth/userinfo.email"},
			},
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := setupOAuthInitContext(t, tc.jobMode, tc.authParams, tc.provideEngine, tc.scopeBatches)

			err := OAuthInitializer.Init(ctx)

			if (err != nil) != tc.wantErr {
				t.Fatalf("OAuthInitializer.Init() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if _, ok := coreinit.Get(ctx, OAuthServerKey); ok {
				t.Errorf("OAuthServerKey was set unexpectedly")
			}
		})
	}
}

// TestAddOAuthScopes_DefensiveCopy verifies AddOAuthScopes trims, skips empty or duplicate entries, and does not mutate previously retrieved slices.
func TestAddOAuthScopes_DefensiveCopy(t *testing.T) {
	engine := coreinit.NewEngine(context.Background())
	t.Cleanup(func() {
		if err := engine.Terminate(); err != nil {
			t.Errorf("engine.Terminate() failed: %v", err)
		}
	})
	ctx := engine.Context()

	AddOAuthScopes(ctx, "  https://www.googleapis.com/auth/drive.readonly  ", "", "   ")
	firstSnapshot, ok := coreinit.Get(ctx, OAuthScopesKey)
	if !ok {
		t.Fatal("OAuthScopesKey not found after first AddOAuthScopes call")
	}
	AddOAuthScopes(ctx, "https://www.googleapis.com/auth/drive.readonly", "https://www.googleapis.com/auth/userinfo.email", "")
	secondSnapshot, ok := coreinit.Get(ctx, OAuthScopesKey)
	if !ok {
		t.Fatal("OAuthScopesKey not found after second AddOAuthScopes call")
	}

	wantFirst := []string{"https://www.googleapis.com/auth/drive.readonly"}
	wantSecond := []string{
		"https://www.googleapis.com/auth/drive.readonly",
		"https://www.googleapis.com/auth/userinfo.email",
	}
	if diff := cmp.Diff(wantFirst, firstSnapshot); diff != "" {
		t.Errorf("first snapshot mutated (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantSecond, secondSnapshot); diff != "" {
		t.Errorf("second snapshot mismatch (-want +got):\n%s", diff)
	}
}

// setupOAuthInitContext constructs an isolated InitContext populated with dependencies required by OAuthInitializer.
func setupOAuthInitContext(
	t *testing.T,
	jobMode bool,
	authParams *parameters.AuthParameters,
	provideEngine bool,
	scopeBatches [][]string,
) (*coreinit.InitContext, *gin.Engine) {
	t.Helper()
	t.Cleanup(func() {
		gin.SetMode(gin.TestMode)
	})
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
	coreinit.Set(ctx, AuthParametersKey, authParams)

	var ginEngine *gin.Engine
	if provideEngine {
		ginEngine = gin.New()
		coreinit.Set(ctx, GinEngineKey, ginEngine)
	}
	taskServer, err := coreinspection.NewServer(nil)
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	coreinit.Set(ctx, InspectionTaskServerKey, taskServer)

	for _, batch := range scopeBatches {
		AddOAuthScopes(ctx, batch...)
	}
	return ctx, ginEngine
}

// assertGinRouteRegistered fails the test when method and path are not mounted on ginEngine.
func assertGinRouteRegistered(t *testing.T, ginEngine *gin.Engine, method string, path string) {
	t.Helper()
	for _, route := range ginEngine.Routes() {
		if route.Method == method && route.Path == path {
			return
		}
	}
	t.Errorf("expected route %s %s to be registered on Gin engine", method, path)
}

func newEnabledOAuthParams() *parameters.AuthParameters {
	return &parameters.AuthParameters{
		OAuthClientID:                  testutil.P("client-id"),
		OAuthClientSecret:              testutil.P("client-secret"),
		OAuthRedirectURI:               testutil.P("https://example.com/oauth/callback"),
		OAuthRedirectTargetServingPath: testutil.P("/oauth/callback"),
		OAuthStateSuffix:               testutil.P("-suffix"),
	}
}

func newDisabledOAuthParams() *parameters.AuthParameters {
	return &parameters.AuthParameters{
		OAuthClientID:                  testutil.P(""),
		OAuthClientSecret:              testutil.P(""),
		OAuthRedirectURI:               testutil.P(""),
		OAuthRedirectTargetServingPath: testutil.P("/oauth/callback"),
		OAuthStateSuffix:               testutil.P(""),
	}
}
