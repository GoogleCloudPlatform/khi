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
	"fmt"
	"slices"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/oauth"
	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/options"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
)

// InitializerIDOAuth initializes OAuth authentication handlers if enabled.
const InitializerIDOAuth coreinit.InitializerID = "khi.default/oauth"

var (
	// OAuthScopesKey stores additional OAuth 2.0 scopes contributed by initializers before OAuthInitializer runs.
	OAuthScopesKey = typedmap.NewTypedKey[[]string]("khi.google.com/init/oauth-scopes")

	// OAuthServerKey stores the initialized *oauth.OAuthServer instance when OAuth is enabled.
	OAuthServerKey = typedmap.NewTypedKey[*oauth.OAuthServer]("khi.google.com/init/oauth-server")
)

// OAuthInitializer sets up OAuth server endpoints and attaches credentials to the inspection task server.
var OAuthInitializer = &coreinit.Initializer{
	ID: InitializerIDOAuth,
	Dependencies: []coreinit.InitializerID{
		InitializerIDGinServer,
		InitializerIDInspectionTaskServer,
		InitializerIDParameterParse,
		InitializerIDAccessToken,
	},
	Before: []coreinit.InitializerID{
		InitializerIDServerRunner,
	},
	Init: func(ctx *coreinit.InitContext) error {
		jobParams := coreinit.MustGet(ctx, JobParametersKey)
		if *jobParams.JobMode {
			return nil
		}
		authParams := coreinit.MustGet(ctx, AuthParametersKey)
		if !authParams.OAuthEnabled() {
			return nil
		}
		engine := coreinit.MustGet(ctx, GinEngineKey)
		taskServer := coreinit.MustGet(ctx, InspectionTaskServerKey)
		overrideStore, _ := coreinit.Get(ctx, AccessTokenStoreKey)
		extraScopes, _ := coreinit.Get(ctx, OAuthScopesKey)

		oauthConfig, err := authParams.GetOAuthConfig(extraScopes)
		if err != nil {
			return fmt.Errorf("failed to construct OAuth config: %w", err)
		}

		oauthServer := oauth.NewOAuthServer(engine, oauthConfig, *authParams.OAuthRedirectTargetServingPath, *authParams.OAuthStateSuffix, overrideStore)
		coreinit.Set(ctx, OAuthServerKey, oauthServer)
		taskServer.AddRunContextOption(
			coreinspection.RunContextOptionArrayElementFromValue(gcpcommon.APIClientFactoryOptionsContextKey, options.OAuth(oauthServer)),
		)
		return nil
	},
}

func init() {
	coreinit.RegisterInitializer(OAuthInitializer)
}

// AddOAuthScopes appends additional OAuth 2.0 scopes to InitContext so OAuthInitializer requests them when creating OAuthServer.
// Callers must invoke this from an Initializer scheduled before InitializerIDOAuth.
func AddOAuthScopes(ctx *coreinit.InitContext, scopes ...string) {
	existing, _ := coreinit.Get(ctx, OAuthScopesKey)
	merged := slices.Clone(existing)
	for _, rawScope := range scopes {
		scope := strings.TrimSpace(rawScope)
		if scope == "" || slices.Contains(merged, scope) {
			continue
		}
		merged = append(merged, scope)
	}
	coreinit.Set(ctx, OAuthScopesKey, merged)
}
