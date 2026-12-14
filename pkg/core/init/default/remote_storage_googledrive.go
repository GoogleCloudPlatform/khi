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
	"strings"

	"golang.org/x/oauth2"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/accesstoken"
	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage/googledrive"
)

const (
	// InitializerIDRemoteStorageParameterStore registers RemoteStorageParameters ahead of flag parsing.
	InitializerIDRemoteStorageParameterStore coreinit.InitializerID = "khi.default/remote-storage-parameter-store"

	// InitializerIDRemoteStorageOAuthScopes contributes Google Drive OAuth 2.0 scopes before OAuthInitializer runs.
	InitializerIDRemoteStorageOAuthScopes coreinit.InitializerID = "khi.default/remote-storage-oauth-scopes"

	// InitializerIDRemoteStorageProvider registers the built-in Google Drive remote storage provider when configured.
	InitializerIDRemoteStorageProvider coreinit.InitializerID = "khi.default/remote-storage-provider"
)

var (
	// RemoteStorageOAuthScopesInitializer contributes Google Drive OAuth scopes when Google Drive storage is enabled in server mode.
	RemoteStorageOAuthScopesInitializer = &coreinit.Initializer{
		ID: InitializerIDRemoteStorageOAuthScopes,
		Dependencies: []coreinit.InitializerID{
			InitializerIDParameterParse,
		},
		Before: []coreinit.InitializerID{
			InitializerIDOAuth,
		},
		Init: func(ctx *coreinit.InitContext) error {
			jobParams := coreinit.MustGet(ctx, JobParametersKey)
			if *jobParams.JobMode || !parameters.RemoteStorage.GoogleDriveEnabled() {
				return nil
			}
			AddOAuthScopes(ctx, parameters.RemoteStorage.GoogleDriveOAuthScope())
			return nil
		},
	}

	// RemoteStorageProviderInitializer initializes the default Google Drive remote storage provider when enabled
	// and no custom provider has already been registered under RemoteStorageProviderKey.
	RemoteStorageProviderInitializer = &coreinit.Initializer{
		ID: InitializerIDRemoteStorageProvider,
		Dependencies: []coreinit.InitializerID{
			InitializerIDParameterParse,
			InitializerIDAccessToken,
			InitializerIDOAuth,
		},
		Before: []coreinit.InitializerID{
			InitializerIDRemoteStorageService,
		},
		Init: func(ctx *coreinit.InitContext) error {
			jobParams := coreinit.MustGet(ctx, JobParametersKey)
			if *jobParams.JobMode || !parameters.RemoteStorage.GoogleDriveEnabled() {
				return nil
			}
			if existing, _ := coreinit.Get(ctx, RemoteStorageProviderKey); existing != nil {
				return nil
			}

			providerCfg := buildGoogleDriveProviderConfig(ctx, parameters.RemoteStorage)
			coreinit.Set[remotestorage.Provider](ctx, RemoteStorageProviderKey, googledrive.NewProvider(providerCfg))
			return nil
		},
	}
)

func init() {
	registerRemoteStorageGoogleDriveInitializers()
}

func registerRemoteStorageGoogleDriveInitializers() {
	RegisterParameterStore(InitializerIDRemoteStorageParameterStore, parameters.RemoteStorage)
	coreinit.RegisterInitializer(RemoteStorageOAuthScopesInitializer)
	coreinit.RegisterInitializer(RemoteStorageProviderInitializer)
}

func buildGoogleDriveClientFactoryConfig(ctx *coreinit.InitContext, params *parameters.RemoteStorageParameters) googledrive.DefaultClientFactoryConfig {
	var tokenSource oauth2.TokenSource
	var accessTokenStore *accesstoken.Store
	if oauthServer, _ := coreinit.Get(ctx, OAuthServerKey); oauthServer != nil {
		tokenSource = oauthServer.TokenSource()
	} else {
		accessTokenStore, _ = coreinit.Get(ctx, AccessTokenStoreKey)
	}
	var quotaProjectID string
	if authParams, _ := coreinit.Get(ctx, AuthParametersKey); authParams != nil && authParams.QuotaProjectID != nil {
		quotaProjectID = strings.TrimSpace(*authParams.QuotaProjectID)
	}
	return googledrive.DefaultClientFactoryConfig{
		TokenSource:      tokenSource,
		AccessTokenStore: accessTokenStore,
		Scope:            params.GoogleDriveOAuthScope(),
		QuotaProjectID:   quotaProjectID,
	}
}

func buildGoogleDriveProviderConfig(ctx *coreinit.InitContext, params *parameters.RemoteStorageParameters) googledrive.Config {
	var displayName string
	if params.GoogleDriveDisplayName != nil {
		displayName = *params.GoogleDriveDisplayName
	}
	readOnly := params.GoogleDriveReadOnly != nil && *params.GoogleDriveReadOnly
	return googledrive.Config{
		DisplayName:   displayName,
		ReadOnly:      readOnly,
		RootResolver:  googledrive.NewStaticRootFolderResolver(*params.GoogleDriveFolderID),
		ClientFactory: googledrive.NewDefaultDriveClientFactory(buildGoogleDriveClientFactoryConfig(ctx, params)),
	}
}
