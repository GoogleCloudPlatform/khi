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

type accessTokenCacheCompositionHarness struct {
	taskServer       *coreinspection.InspectionTaskServer
	store            *accesstoken.Store
	extraVersion     string
	computeCount     int
	unrelatedKey     typedmap.TypedKey[string]
	initialGlobalMap *typedmap.TypedMap
	observedMap      *typedmap.TypedMap
}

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
			logger.InitGlobalKHILogger()
			harness := newAccessTokenCacheCompositionHarness(t, tc.extraProviderFirst)

			counts := []int{
				harness.dryRunAndVerify(t),
				harness.dryRunAndVerify(t),
			}
			mustSucceed(t, "store.Update()", harness.store.Update("tok-1"))
			counts = append(counts, harness.dryRunAndVerify(t), harness.dryRunAndVerify(t))

			harness.extraVersion = "ext-2"
			counts = append(counts, harness.dryRunAndVerify(t), harness.dryRunAndVerify(t))

			harness.store.Clear()
			counts = append(counts, harness.dryRunAndVerify(t))

			wantCounts := []int{1, 1, 2, 2, 3, 3, 4}
			if diff := cmp.Diff(wantCounts, counts); diff != "" {
				t.Errorf("compute counts mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func newAccessTokenCacheCompositionHarness(t *testing.T, extraProviderFirst bool) *accessTokenCacheCompositionHarness {
	t.Helper()

	taskServer, err := coreinspection.NewServer(&inspectioncore.IOConfig{TemporaryFolder: t.TempDir()})
	mustSucceed(t, "coreinspection.NewServer()", err)
	mustSucceed(t, "AddInspectionType()", taskServer.AddInspectionType(coreinspection.InspectionType{Id: "test-type", Name: "Test"}))

	h := &accessTokenCacheCompositionHarness{
		taskServer:   taskServer,
		extraVersion: "ext-1",
		unrelatedKey: typedmap.NewTypedKey[string](fmt.Sprintf("text-form-pv-preserved-%t", extraProviderFirst)),
	}
	extraOpt := coreinspection.RunContextOptionArrayElementFromValue(
		inspectioncore.CacheVersionProvidersContextKey,
		inspectioncore.CacheVersionProvider(func() string {
			return h.extraVersion
		}),
	)

	if extraProviderFirst {
		taskServer.AddRunContextOption(extraOpt)
	}
	h.store = initAccessTokenForTest(t, taskServer)
	if !extraProviderFirst {
		taskServer.AddRunContextOption(extraOpt)
	}

	cachedTaskID := taskid.NewDefaultImplementationID[int](fmt.Sprintf("khi.google.com/test/global-cached-autocomplete-%t", extraProviderFirst))
	cachedTask := inspectiontaskbase.DefineCachedTask(
		cachedTaskID,
		func(_ *coretask.Binder) inspectiontaskbase.CachedTaskSpec[int] {
			return inspectiontaskbase.CachedTaskSpec[int]{
				Scope: inspectiontaskbase.CacheScopeGlobal,
				InputDigest: func(ctx context.Context) string {
					h.observedMap = khictx.MustGetValue(ctx, inspectioncore.GlobalSharedMap)
					return "static-query"
				},
				Compute: func(_ context.Context) (int, error) {
					h.computeCount++
					return h.computeCount, nil
				},
			}
		},
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionFeatureFlag, true),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, true),
	)
	mustSucceed(t, "AddTask()", taskServer.AddTask(cachedTask))
	return h
}

func (h *accessTokenCacheCompositionHarness) dryRunAndVerify(t *testing.T) int {
	t.Helper()
	inspectionID, err := h.taskServer.CreateInspection("test-type")
	mustSucceed(t, "CreateInspection()", err)
	_, err = h.taskServer.GetInspection(inspectionID).DryRun(t.Context(), &inspectioncore.InspectionRequest{Values: map[string]any{}})
	mustSucceed(t, "DryRun()", err)

	if h.observedMap == nil {
		t.Fatal("cached task did not run and capture GlobalSharedMap")
	}
	if h.initialGlobalMap == nil {
		h.initialGlobalMap = h.observedMap
		typedmap.Set(h.initialGlobalMap, h.unrelatedKey, "previous-user-input")
	}
	if h.observedMap != h.initialGlobalMap {
		t.Fatal("GlobalSharedMap pointer was unexpectedly replaced")
	}
	if got, found := typedmap.Get(h.initialGlobalMap, h.unrelatedKey); !found || got != "previous-user-input" {
		t.Fatalf("unrelated GlobalSharedMap entry = (%q, %v), want (%q, true)", got, found, "previous-user-input")
	}
	return h.computeCount
}

func initAccessTokenForTest(t *testing.T, taskServer *coreinspection.InspectionTaskServer) *accesstoken.Store {
	t.Helper()
	engine := coreinit.NewEngine(t.Context())
	initCtx := engine.Context()
	jobMode := true
	coreinit.Set(initCtx, InspectionTaskServerKey, taskServer)
	coreinit.Set(initCtx, JobParametersKey, &parameters.JobParameters{JobMode: &jobMode})
	coreinit.Set(initCtx, AuthParametersKey, newTestAuthParameters(false))
	mustSucceed(t, "AccessTokenInitializer.Init()", AccessTokenInitializer.Init(initCtx))
	return coreinit.MustGet(initCtx, AccessTokenStoreKey)
}

func mustSucceed(t *testing.T, op string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s failed: %v", op, err)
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
