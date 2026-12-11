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
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	"github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1/apiv1connect"
	serverapiv1 "github.com/GoogleCloudPlatform/khi/pkg/server/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
)

// InitializerIDRemoteStorageService mounts Connect-RPC RemoteStorageService onto the Gin router.
const InitializerIDRemoteStorageService coreinit.InitializerID = "khi.default/remote-storage-service"

var (
	// RemoteStorageProviderKey stores the optional active remotestorage.Provider in the init context.
	RemoteStorageProviderKey = typedmap.NewTypedKey[remotestorage.Provider]("khi.google.com/init/remote-storage-provider")
	// RemoteStorageManagerKey stores the initialized remotestorage.Manager in the init context.
	RemoteStorageManagerKey = typedmap.NewTypedKey[*remotestorage.Manager]("khi.google.com/init/remote-storage-manager")
)

// RemoteStorageServiceInitializer initializes the remote storage manager and registers the RemoteStorageService Connect handler.
var RemoteStorageServiceInitializer = &coreinit.Initializer{
	ID: InitializerIDRemoteStorageService,
	Dependencies: []coreinit.InitializerID{
		InitializerIDGinServer,
		InitializerIDInspectionTaskServer,
		InitializerIDInspectionIndexManager,
	},
	Before: []coreinit.InitializerID{
		InitializerIDServerRunner,
	},
	Init: func(ctx *coreinit.InitContext) error {
		jobParams := coreinit.MustGet(ctx, JobParametersKey)
		if *jobParams.JobMode {
			return nil
		}

		inspectionServer := coreinit.MustGet(ctx, InspectionTaskServerKey)
		indexManager := coreinit.MustGet(ctx, InspectionIndexManagerKey)
		router := coreinit.MustGet(ctx, GinRouterKey)
		basePath := coreinit.MustGet(ctx, BasePathKey)
		connectOpts, _ := coreinit.Get(ctx, ConnectHandlerOptionsKey)
		provider, _ := coreinit.Get(ctx, RemoteStorageProviderKey)

		manager := remotestorage.NewManager(provider, inspectionServer, indexManager)
		ctx.OnTerminate(func() error {
			manager.Close()
			return nil
		})
		coreinit.Set(ctx, RemoteStorageManagerKey, manager)

		path, handler := apiv1connect.NewRemoteStorageServiceHandler(
			serverapiv1.NewRemoteStorageServiceServer(manager),
			connectOpts...,
		)
		coreinit.RegisterConnectServiceHandler(router, basePath, path, handler)
		return nil
	},
}

func init() {
	coreinit.RegisterInitializer(RemoteStorageServiceInitializer)
}
