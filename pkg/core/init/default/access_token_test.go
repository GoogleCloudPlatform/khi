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
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/accesstoken"
	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/logger"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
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

// TestAccessTokenInitializer_CacheVersionComposition verifies that AccessTokenInitializer composes with additional CacheVersionProviders in either registration order without replacing GlobalSharedMap or erasing unrelated entries.
func TestAccessTokenInitializer_CacheVersionComposition(t *testing.T) {
	logger.InitGlobalKHILogger()

	testCases := []struct {
		name               string
		extraProviderFirst bool
	}{
		// Registers an additional CacheVersionProvider before AccessTokenInitializer.
		{
			name:               "extra provider registered before AccessTokenInitializer",
			extraProviderFirst: true,
		},
		// Registers an additional CacheVersionProvider after AccessTokenInitializer.
		{
			name:               "extra provider registered after AccessTokenInitializer",
			extraProviderFirst: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			taskServer, err := coreinspection.NewServer(&inspectioncore.IOConfig{TemporaryFolder: t.TempDir()})
			if err != nil {
				t.Fatalf("coreinspection.NewServer() failed: %v", err)
			}
			if err := taskServer.AddInspectionType(coreinspection.InspectionType{Id: "test-type", Name: "Test"}); err != nil {
				t.Fatalf("AddInspectionType() failed: %v", err)
			}

			extraVersion := "ext-1"
			extraOpt := coreinspection.RunContextOptionArrayElementFromValue(
				inspectioncore.CacheVersionProvidersContextKey,
				inspectioncore.CacheVersionProvider(func() string {
					return extraVersion
				}),
			)
			if tc.extraProviderFirst {
				taskServer.AddRunContextOption(extraOpt)
			}
			store := initTestAccessTokenStore(t, taskServer)
			if !tc.extraProviderFirst {
				taskServer.AddRunContextOption(extraOpt)
			}

			computeCount := 0
			var observedMaps []*typedmap.TypedMap
			cachedTaskID := taskid.NewDefaultImplementationID[int](fmt.Sprintf("khi.google.com/test/global-cached-autocomplete-%t", tc.extraProviderFirst))
			cachedTask := inspectiontaskbase.DefineCachedTask(
				cachedTaskID,
				func(_ *coretask.Binder) inspectiontaskbase.CachedTaskSpec[int] {
					return inspectiontaskbase.CachedTaskSpec[int]{
						Scope: inspectiontaskbase.CacheScopeGlobal,
						InputDigest: func(ctx context.Context) string {
							observedMaps = append(observedMaps, khictx.MustGetValue(ctx, inspectioncore.GlobalSharedMap))
							return "static-query"
						},
						Compute: func(_ context.Context) (int, error) {
							computeCount++
							return computeCount, nil
						},
					}
				},
				coretask.WithLabelValue(inspectioncore.LabelKeyInspectionFeatureFlag, true),
				coretask.WithLabelValue(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, true),
			)
			if err := taskServer.AddTask(cachedTask); err != nil {
				t.Fatalf("AddTask() failed: %v", err)
			}

			// Initial run populates the global cache and captures the shared GlobalSharedMap instance.
			dryRunNewInspection(t, taskServer, "test-type")
			counts := []int{computeCount}
			if len(observedMaps) == 0 {
				t.Fatal("cached task did not run and capture GlobalSharedMap")
			}

			initialGlobalMap := observedMaps[0]
			unrelatedKey := typedmap.NewTypedKey[string](fmt.Sprintf("text-form-pv-preserved-%t", tc.extraProviderFirst))
			typedmap.Set(initialGlobalMap, unrelatedKey, "previous-user-input")

			// Repeated run with unchanged versions hits the global cache.
			dryRunNewInspection(t, taskServer, "test-type")
			counts = append(counts, computeCount)

			// Updating the access token invalidates the cache without replacing GlobalSharedMap.
			if err := store.Update("tok-1"); err != nil {
				t.Fatalf("store.Update() failed: %v", err)
			}
			dryRunNewInspection(t, taskServer, "test-type")
			counts = append(counts, computeCount)
			dryRunNewInspection(t, taskServer, "test-type")
			counts = append(counts, computeCount)

			// Updating the independent provider also invalidates the cache regardless of registration order.
			extraVersion = "ext-2"
			dryRunNewInspection(t, taskServer, "test-type")
			counts = append(counts, computeCount)
			dryRunNewInspection(t, taskServer, "test-type")
			counts = append(counts, computeCount)

			// Clearing the access token invalidates the cache again.
			store.Clear()
			dryRunNewInspection(t, taskServer, "test-type")
			counts = append(counts, computeCount)

			wantCounts := []int{1, 1, 2, 2, 3, 3, 4}
			if diff := cmp.Diff(wantCounts, counts); diff != "" {
				t.Errorf("compute counts mismatch (-want +got):\n%s", diff)
			}
			if slices.ContainsFunc(observedMaps, func(m *typedmap.TypedMap) bool { return m != initialGlobalMap }) {
				t.Errorf("GlobalSharedMap pointer was unexpectedly replaced across runs")
			}
			if got, found := typedmap.Get(initialGlobalMap, unrelatedKey); !found || got != "previous-user-input" {
				t.Errorf("unrelated GlobalSharedMap entry = (%q, %v), want (%q, true)", got, found, "previous-user-input")
			}
		})
	}
}

func initTestAccessTokenStore(t *testing.T, taskServer *coreinspection.InspectionTaskServer) *accesstoken.Store {
	t.Helper()
	engine := coreinit.NewEngine(t.Context())
	initCtx := engine.Context()
	jobMode := true
	coreinit.Set(initCtx, InspectionTaskServerKey, taskServer)
	coreinit.Set(initCtx, JobParametersKey, &parameters.JobParameters{JobMode: &jobMode})
	coreinit.Set(initCtx, AuthParametersKey, newTestAuthParameters(false))
	if err := AccessTokenInitializer.Init(initCtx); err != nil {
		t.Fatalf("AccessTokenInitializer.Init() failed: %v", err)
	}
	return coreinit.MustGet(initCtx, AccessTokenStoreKey)
}

func dryRunNewInspection(t *testing.T, taskServer *coreinspection.InspectionTaskServer, inspectionTypeID string) {
	t.Helper()
	inspectionID, err := taskServer.CreateInspection(inspectionTypeID)
	if err != nil {
		t.Fatalf("CreateInspection() failed: %v", err)
	}
	if _, err := taskServer.GetInspection(inspectionID).DryRun(t.Context(), &inspectioncore.InspectionRequest{Values: map[string]any{}}); err != nil {
		t.Fatalf("DryRun() failed: %v", err)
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
