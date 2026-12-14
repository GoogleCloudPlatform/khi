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
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"
	"golang.org/x/oauth2"
	"google.golang.org/api/drive/v3"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/accesstoken"
	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/oauth"
	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage/googledrive"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
)

// TestRemoteStorageOAuthScopesInitializer verifies OAuth scope contribution across disabled, job-mode, read-write, and read-only configurations.
func TestRemoteStorageOAuthScopesInitializer(t *testing.T) {
	testCases := []struct {
		name       string
		jobMode    bool
		params     *parameters.RemoteStorageParameters
		wantScopes []string
	}{
		// Skips scope contribution when Google Drive remote storage is disabled.
		{
			name:    "disabled skips scope contribution",
			jobMode: false,
			params: &parameters.RemoteStorageParameters{
				GoogleDriveFolderID: testutil.P(""),
				GoogleDriveReadOnly: testutil.P(false),
			},
			wantScopes: nil,
		},
		// Skips scope contribution in job mode even when Google Drive folder ID is configured.
		{
			name:    "job mode skips scope contribution",
			jobMode: true,
			params: &parameters.RemoteStorageParameters{
				GoogleDriveFolderID: testutil.P("root-folder-1"),
				GoogleDriveReadOnly: testutil.P(false),
			},
			wantScopes: nil,
		},
		// Contributes full DriveScope when Google Drive storage is enabled in read-write mode.
		{
			name:    "enabled read-write contributes DriveScope",
			jobMode: false,
			params: &parameters.RemoteStorageParameters{
				GoogleDriveFolderID: testutil.P("root-folder-1"),
				GoogleDriveReadOnly: testutil.P(false),
			},
			wantScopes: []string{drive.DriveScope},
		},
		// Contributes DriveReadonlyScope when Google Drive storage is enabled in read-only mode.
		{
			name:    "enabled read-only contributes DriveReadonlyScope",
			jobMode: false,
			params: &parameters.RemoteStorageParameters{
				GoogleDriveFolderID: testutil.P("root-folder-1"),
				GoogleDriveReadOnly: testutil.P(true),
			},
			wantScopes: []string{drive.DriveReadonlyScope},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			overrideRemoteStorageParamsForTest(t, tc.params)
			ctx := setupGoogleDriveProviderInitContext(t, tc.jobMode, nil, nil)

			err := RemoteStorageOAuthScopesInitializer.Init(ctx)

			if err != nil {
				t.Fatalf("RemoteStorageOAuthScopesInitializer.Init() unexpected error: %v", err)
			}
			gotScopes, _ := coreinit.Get(ctx, OAuthScopesKey)
			if diff := cmp.Diff(tc.wantScopes, gotScopes); diff != "" {
				t.Errorf("OAuthScopesKey mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRemoteStorageProviderInitializer verifies provider registration, read-only vs read-write capabilities, job-mode skip, and custom provider preservation.
func TestRemoteStorageProviderInitializer(t *testing.T) {
	customProvider := &stubRemoteStorageProvider{
		info: remotestorage.ProviderInfo{
			DisplayName: "Custom Pre-Registered Provider",
		},
	}

	testCases := []struct {
		name                string
		jobMode             bool
		params              *parameters.RemoteStorageParameters
		preRegistered       remotestorage.Provider
		withOAuthServer     bool
		wantProviderSet     bool
		wantCustomPreserved bool
		wantInfo            remotestorage.ProviderInfo
	}{
		// Skips provider registration when Google Drive folder ID is empty.
		{
			name:    "disabled does not register provider",
			jobMode: false,
			params: &parameters.RemoteStorageParameters{
				GoogleDriveFolderID:    testutil.P(""),
				GoogleDriveReadOnly:    testutil.P(false),
				GoogleDriveDisplayName: testutil.P(parameters.DefaultGoogleDriveDisplayName),
			},
			wantProviderSet: false,
		},
		// Skips provider registration in job mode even when Google Drive is configured.
		{
			name:    "job mode skips provider registration",
			jobMode: true,
			params: &parameters.RemoteStorageParameters{
				GoogleDriveFolderID:    testutil.P("root-folder-1"),
				GoogleDriveReadOnly:    testutil.P(false),
				GoogleDriveDisplayName: testutil.P("Google Drive"),
			},
			wantProviderSet: false,
		},
		// Preserves an already-registered custom provider without overwriting RemoteStorageProviderKey.
		{
			name:    "preserves pre-registered custom provider",
			jobMode: false,
			params: &parameters.RemoteStorageParameters{
				GoogleDriveFolderID:    testutil.P("root-folder-1"),
				GoogleDriveReadOnly:    testutil.P(false),
				GoogleDriveDisplayName: testutil.P("Google Drive"),
			},
			preRegistered:       customProvider,
			wantProviderSet:     true,
			wantCustomPreserved: true,
		},
		// Registers a read-write Google Drive provider wired to OAuthServerKey when enabled in read-write mode.
		{
			name:    "registers read-write Google Drive provider with OAuthServer",
			jobMode: false,
			params: &parameters.RemoteStorageParameters{
				GoogleDriveFolderID:    testutil.P("root-folder-1"),
				GoogleDriveReadOnly:    testutil.P(false),
				GoogleDriveDisplayName: testutil.P("Team Archives"),
			},
			withOAuthServer: true,
			wantProviderSet: true,
			wantInfo: remotestorage.ProviderInfo{
				DisplayName: "Team Archives",
				Description: "Google Drive remote inspection storage",
				Icon:        "assets/icons/google_drive.svg",
				Capabilities: remotestorage.Capabilities{
					CanList:           true,
					CanImport:         true,
					CanSave:           true,
					SupportsFolders:   true,
					SupportsOverwrite: true,
					SupportsURILookup: false,
				},
			},
		},
		// Registers a read-only Google Drive provider with ADC fallback and default display name when display name pointer is nil.
		{
			name:    "registers read-only Google Drive provider with ADC fallback",
			jobMode: false,
			params: &parameters.RemoteStorageParameters{
				GoogleDriveFolderID: testutil.P("root-folder-1"),
				GoogleDriveReadOnly: testutil.P(true),
			},
			withOAuthServer: false,
			wantProviderSet: true,
			wantInfo: remotestorage.ProviderInfo{
				DisplayName: parameters.DefaultGoogleDriveDisplayName,
				Description: "Google Drive remote inspection storage",
				Icon:        "assets/icons/google_drive.svg",
				Capabilities: remotestorage.Capabilities{
					CanList:           true,
					CanImport:         true,
					CanSave:           false,
					SupportsFolders:   true,
					SupportsOverwrite: false,
					SupportsURILookup: false,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			overrideRemoteStorageParamsForTest(t, tc.params)
			var oauthServer *oauth.OAuthServer
			if tc.withOAuthServer {
				oauthServer = newTestOAuthServer(t, "oauth-access-token")
			}
			ctx := setupGoogleDriveProviderInitContext(t, tc.jobMode, tc.preRegistered, oauthServer)

			err := RemoteStorageProviderInitializer.Init(ctx)

			if err != nil {
				t.Fatalf("RemoteStorageProviderInitializer.Init() unexpected error: %v", err)
			}
			gotProvider, hasProvider := coreinit.Get(ctx, RemoteStorageProviderKey)
			if hasProvider != tc.wantProviderSet {
				t.Fatalf("hasProvider = %v, want %v", hasProvider, tc.wantProviderSet)
			}
			if !tc.wantProviderSet {
				return
			}
			if tc.wantCustomPreserved {
				if gotProvider != customProvider {
					t.Errorf("gotProvider = %T, want original customProvider preserved", gotProvider)
				}
				return
			}
			if _, isGoogleDrive := gotProvider.(*googledrive.Provider); !isGoogleDrive {
				t.Fatalf("gotProvider type = %T, want *googledrive.Provider", gotProvider)
			}
			if diff := cmp.Diff(tc.wantInfo, gotProvider.Info()); diff != "" {
				t.Errorf("provider.Info() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestBuildGoogleDriveClientFactoryConfig_OAuthAndADCFallback verifies OAuthServerKey token source wiring, ADC AccessTokenStore fallback, and QuotaProjectID propagation.
func TestBuildGoogleDriveClientFactoryConfig_OAuthAndADCFallback(t *testing.T) {
	overrideStore := accesstoken.NewStore()
	if err := overrideStore.Update("override-adc-token"); err != nil {
		t.Fatalf("overrideStore.Update() failed: %v", err)
	}

	testCases := []struct {
		name               string
		readOnly           bool
		withOAuthServer    bool
		withAccessStore    bool
		quotaProjectID     string
		wantToken          string
		wantScope          string
		wantOverrideStore  bool
		wantQuotaProjectID string
	}{
		// Wires OAuthServer.TokenSource() when OAuthServerKey is present and skips separate AccessTokenStore wiring.
		{
			name:               "reuses OAuthServer TokenSource when OAuthServerKey is present",
			readOnly:           false,
			withOAuthServer:    true,
			withAccessStore:    true,
			quotaProjectID:     "  quota-proj-1  ",
			wantToken:          "wired-oauth-token",
			wantScope:          drive.DriveScope,
			wantOverrideStore:  false,
			wantQuotaProjectID: "quota-proj-1",
		},
		// Wires AccessTokenStore and QuotaProjectID for ADC fallback when OAuthServerKey is absent.
		{
			name:               "falls back to ADC with AccessTokenStore and QuotaProjectID when OAuthServerKey is absent",
			readOnly:           true,
			withOAuthServer:    false,
			withAccessStore:    true,
			quotaProjectID:     "quota-proj-adc",
			wantToken:          "",
			wantScope:          drive.DriveReadonlyScope,
			wantOverrideStore:  true,
			wantQuotaProjectID: "quota-proj-adc",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			params := &parameters.RemoteStorageParameters{
				GoogleDriveFolderID: testutil.P("root-folder-1"),
				GoogleDriveReadOnly: testutil.P(tc.readOnly),
			}
			var oauthServer *oauth.OAuthServer
			if tc.withOAuthServer {
				oauthServer = newTestOAuthServer(t, tc.wantToken)
			}
			ctx := setupGoogleDriveProviderInitContext(t, false, nil, oauthServer)
			if tc.withAccessStore {
				coreinit.Set(ctx, AccessTokenStoreKey, overrideStore)
			}
			if tc.quotaProjectID != "" {
				coreinit.Set(ctx, AuthParametersKey, &parameters.AuthParameters{
					QuotaProjectID: testutil.P(tc.quotaProjectID),
				})
			}

			gotCfg := buildGoogleDriveClientFactoryConfig(ctx, params)

			if gotCfg.Scope != tc.wantScope {
				t.Errorf("Scope = %q, want %q", gotCfg.Scope, tc.wantScope)
			}
			if gotCfg.QuotaProjectID != tc.wantQuotaProjectID {
				t.Errorf("QuotaProjectID = %q, want %q", gotCfg.QuotaProjectID, tc.wantQuotaProjectID)
			}
			if (gotCfg.AccessTokenStore == overrideStore) != tc.wantOverrideStore {
				t.Errorf("AccessTokenStore wired = %v, want %v", gotCfg.AccessTokenStore == overrideStore, tc.wantOverrideStore)
			}
			if tc.withOAuthServer {
				if gotCfg.TokenSource == nil {
					t.Fatal("TokenSource = nil, want non-nil TokenSource from OAuthServer")
				}
				tok, err := gotCfg.TokenSource.Token()
				if err != nil {
					t.Fatalf("TokenSource.Token() unexpected error: %v", err)
				}
				if tok.AccessToken != tc.wantToken {
					t.Errorf("AccessToken = %q, want %q", tok.AccessToken, tc.wantToken)
				}
				return
			}
			if gotCfg.TokenSource != nil {
				t.Errorf("TokenSource = %v, want nil for ADC fallback", gotCfg.TokenSource)
			}
		})
	}
}

// TestRemoteStorageGoogleDriveInitializers_DAGOrdering verifies initializer dependency ordering relative to parameter parse, AccessToken, OAuth, and RemoteStorageService.
func TestRemoteStorageGoogleDriveInitializers_DAGOrdering(t *testing.T) {
	coreinit.ResetInitializersForTest()
	parameters.ResetStore()
	t.Cleanup(func() {
		coreinit.ResetInitializersForTest()
		parameters.ResetStore()
	})
	overrideRemoteStorageParamsForTest(t, &parameters.RemoteStorageParameters{
		GoogleDriveFolderID: testutil.P(""),
		GoogleDriveReadOnly: testutil.P(false),
	})

	registerRemoteStorageGoogleDriveInitializers()
	coreinit.RegisterInitializer(&coreinit.Initializer{
		ID: InitializerIDParameterParse,
		Init: func(ctx *coreinit.InitContext) error {
			coreinit.Set(ctx, JobParametersKey, &parameters.JobParameters{
				JobMode: testutil.P(false),
			})
			return nil
		},
	})
	coreinit.RegisterInitializer(&coreinit.Initializer{
		ID: InitializerIDAccessToken,
		Init: func(_ *coreinit.InitContext) error {
			return nil
		},
	})
	coreinit.RegisterInitializer(&coreinit.Initializer{
		ID: InitializerIDOAuth,
		Init: func(_ *coreinit.InitContext) error {
			return nil
		},
	})
	coreinit.RegisterInitializer(&coreinit.Initializer{
		ID: InitializerIDRemoteStorageService,
		Init: func(_ *coreinit.InitContext) error {
			return nil
		},
	})

	engine := coreinit.NewEngine(context.Background())
	t.Cleanup(func() {
		if err := engine.Terminate(); err != nil {
			t.Errorf("engine.Terminate() failed: %v", err)
		}
	})
	if err := engine.Init(); err != nil {
		t.Fatalf("engine.Init() unexpected error: %v", err)
	}
	resolved, ok := coreinit.Get(engine.Context(), coreinit.ResolvedInitializersKey)
	if !ok {
		t.Fatal("ResolvedInitializersKey not set")
	}

	positions := make(map[coreinit.InitializerID]int, len(resolved))
	for i, item := range resolved {
		positions[item.ID] = i
	}
	assertInitializerOrder(t, positions, InitializerIDRemoteStorageParameterStore, InitializerIDParameterParse)
	assertInitializerOrder(t, positions, InitializerIDParameterParse, InitializerIDRemoteStorageOAuthScopes)
	assertInitializerOrder(t, positions, InitializerIDRemoteStorageOAuthScopes, InitializerIDOAuth)
	assertInitializerOrder(t, positions, InitializerIDAccessToken, InitializerIDRemoteStorageProvider)
	assertInitializerOrder(t, positions, InitializerIDOAuth, InitializerIDRemoteStorageProvider)
	assertInitializerOrder(t, positions, InitializerIDRemoteStorageProvider, InitializerIDRemoteStorageService)
}

func overrideRemoteStorageParamsForTest(t *testing.T, params *parameters.RemoteStorageParameters) {
	t.Helper()
	prev := parameters.RemoteStorage
	parameters.RemoteStorage = params
	t.Cleanup(func() {
		parameters.RemoteStorage = prev
	})
}

func setupGoogleDriveProviderInitContext(
	t *testing.T,
	jobMode bool,
	preRegistered remotestorage.Provider,
	oauthServer *oauth.OAuthServer,
) *coreinit.InitContext {
	t.Helper()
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
	if preRegistered != nil {
		coreinit.Set(ctx, RemoteStorageProviderKey, preRegistered)
	}
	if oauthServer != nil {
		coreinit.Set(ctx, OAuthServerKey, oauthServer)
	}
	return ctx
}

func newTestOAuthServer(t *testing.T, accessToken string) *oauth.OAuthServer {
	t.Helper()
	gin.SetMode(gin.TestMode)
	store := accesstoken.NewStore()
	if err := store.Update(accessToken); err != nil {
		t.Fatalf("accesstoken.Store.Update() failed: %v", err)
	}
	return oauth.NewOAuthServer(
		gin.New(),
		&oauth2.Config{
			ClientID:     "client-id",
			ClientSecret: "client-secret",
			RedirectURL:  "https://example.com/oauth/callback",
		},
		"/oauth/callback",
		"",
		store,
	)
}

func assertInitializerOrder(
	t *testing.T,
	positions map[coreinit.InitializerID]int,
	before coreinit.InitializerID,
	after coreinit.InitializerID,
) {
	t.Helper()
	beforeIdx, hasBefore := positions[before]
	if !hasBefore {
		t.Errorf("initializer %q not found in resolved graph", before)
		return
	}
	afterIdx, hasAfter := positions[after]
	if !hasAfter {
		t.Errorf("initializer %q not found in resolved graph", after)
		return
	}
	if beforeIdx >= afterIdx {
		t.Errorf("initializer %q (pos %d) did not execute before %q (pos %d)", before, beforeIdx, after, afterIdx)
	}
}
