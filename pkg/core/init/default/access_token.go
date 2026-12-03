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
	"sync"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/accesstoken"
	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/options"
	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1/apiv1connect"
	apiv1impl "github.com/GoogleCloudPlatform/khi/pkg/server/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// InitializerIDAccessToken initializes the runtime access token override store, cache invalidation, and AccessTokenService.
const InitializerIDAccessToken coreinit.InitializerID = "khi.default/access-token"

var (
	// AccessTokenStoreKey stores the process-wide runtime accesstoken.Store instance.
	AccessTokenStoreKey = typedmap.NewTypedKey[*accesstoken.Store]("khi.google.com/init/access-token-store")

	// AccessTokenInitializer wires runtime Google Cloud access token overriding into the inspection server and mounts AccessTokenService in server mode.
	AccessTokenInitializer = &coreinit.Initializer{
		ID: InitializerIDAccessToken,
		Dependencies: []coreinit.InitializerID{
			InitializerIDParameterParse,
			InitializerIDInspectionTaskServer,
			InitializerIDGinServer,
		},
		Before: []coreinit.InitializerID{
			InitializerIDOAuth,
			InitializerIDServerRunner,
			InitializerIDJobRunner,
		},
		Init: func(ctx *coreinit.InitContext) error {
			authParams := coreinit.MustGet(ctx, AuthParametersKey)
			jobParams := coreinit.MustGet(ctx, JobParametersKey)
			taskServer := coreinit.MustGet(ctx, InspectionTaskServerKey)

			store := accesstoken.NewStore()
			coreinit.Set(ctx, AccessTokenStoreKey, store)

			taskServer.AddRunContextOption(func(taskCtx context.Context, _ inspectioncore.InspectionTaskModeType) (context.Context, error) {
				return khictx.WithValue(taskCtx, gcpcommon.APIClientAuthVersionProviderContextKey, store.Version), nil
			})
			taskServer.AddInspectionInterceptor(newAccessTokenCacheInvalidationInterceptor(store))

			if !authParams.OAuthEnabled() {
				taskServer.AddRunContextOption(coreinspection.RunContextOptionArrayElementFromValue(
					gcpcommon.APIClientFactoryOptionsContextKey,
					options.AccessTokenOverride(store),
				))
			}

			if *jobParams.JobMode {
				return nil
			}

			router := coreinit.MustGet(ctx, GinRouterKey)
			basePath := coreinit.MustGet(ctx, BasePathKey)
			connectOpts, _ := coreinit.Get(ctx, ConnectHandlerOptionsKey)

			servicePath, serviceHandler := apiv1connect.NewAccessTokenServiceHandler(
				apiv1impl.NewAccessTokenServiceServer(store, authParams.OAuthEnabled()),
				connectOpts...,
			)
			coreinit.RegisterConnectServiceHandler(router, basePath, servicePath, serviceHandler)
			return nil
		},
	}
)

func init() {
	coreinit.RegisterInitializer(AccessTokenInitializer)
}

// newAccessTokenCacheInvalidationInterceptor swaps GlobalSharedMap whenever store.Version advances so global-scoped autocomplete tasks re-query with updated credentials.
func newAccessTokenCacheInvalidationInterceptor(store *accesstoken.Store) coreinspection.InspectionInterceptor {
	var (
		mu               sync.Mutex
		cachedVersion    = store.Version()
		currentGlobalMap *typedmap.TypedMap
	)
	return func(taskCtx context.Context, _ *inspectioncore.InspectionRequest, next func(context.Context) error) error {
		mu.Lock()
		if version := store.Version(); version != cachedVersion {
			cachedVersion = version
			currentGlobalMap = typedmap.NewTypedMap()
		}
		overrideMap := currentGlobalMap
		mu.Unlock()

		if overrideMap != nil {
			taskCtx = khictx.WithValue(taskCtx, inspectioncore.GlobalSharedMap, overrideMap)
		}
		return next(taskCtx)
	}
}
