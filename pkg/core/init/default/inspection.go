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
	"strconv"

	"go.opentelemetry.io/otel"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/options"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/tracing"
	"github.com/GoogleCloudPlatform/khi/pkg/generated"
	"github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6/style"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// InitializerIDInspectionTaskServer creates InspectionTaskServer and registers tasks.
const InitializerIDInspectionTaskServer coreinit.InitializerID = "khi.default/inspection-task-server"

var (
	// IOConfigKey stores the IOConfig instance.
	IOConfigKey = typedmap.NewTypedKey[*inspectioncore.IOConfig]("khi.google.com/init/io-config")

	// InspectionTaskServerKey stores the InspectionTaskServer instance.
	InspectionTaskServerKey = typedmap.NewTypedKey[*coreinspection.InspectionTaskServer]("khi.google.com/init/inspection-task-server")

	// ApprovalStoreKey stores the process-wide popup ApprovalStore instance.
	ApprovalStoreKey = typedmap.NewTypedKey[*popup.ApprovalStore]("khi.google.com/init/approval-store")

	// ConfirmationGateKey stores the process-wide popup ConfirmationGate instance.
	ConfirmationGateKey = typedmap.NewTypedKey[*popup.ConfirmationGate]("khi.google.com/init/confirmation-gate")
)

// InspectionTaskServerInitializer constructs the inspection task server and registers all tasks.
var InspectionTaskServerInitializer = &coreinit.Initializer{
	ID: InitializerIDInspectionTaskServer,
	Dependencies: []coreinit.InitializerID{
		InitializerIDParameterParse,
		InitializerIDDebugFeatures,
		InitializerIDK8sMergeConfig,
	},
	Init: func(ctx *coreinit.InitContext) error {
		commonParams := coreinit.MustGet(ctx, CommonParametersKey)
		authParams := coreinit.MustGet(ctx, AuthParametersKey)
		debugParams := coreinit.MustGet(ctx, DebugParametersKey)

		ioconfig, err := inspectioncore.NewIOConfigFromParameter(commonParams)
		if err != nil {
			return fmt.Errorf("failed to construct IOConfig: %w", err)
		}
		inspectionServer, err := coreinspection.NewServer(ioconfig)
		if err != nil {
			return fmt.Errorf("failed to construct inspection server: %w", err)
		}

		if err := generated.RegisterAllInspectionTasks(inspectionServer); err != nil {
			return err
		}
		style.LockRegistry()
		inspectionServer.AddRunContextOption(coreinspection.RunContextOptionArrayElementFromValue(
			gcpcommon.APIClientFactoryOptionsContextKey,
			options.GRPCConnPool(*authParams.GRPCConnPool),
		))
		if *authParams.QuotaProjectID != "" {
			inspectionServer.AddRunContextOption(coreinspection.RunContextOptionArrayElementFromValue(
				gcpcommon.APIClientFactoryOptionsContextKey,
				options.QuotaProject(*authParams.QuotaProjectID),
			))
		}
		if *debugParams.CloudTrace {
			inspectionServer.AddInspectionInterceptor(tracing.NewInspectionTraceInterceptor(otel.Tracer("khi")))
		}

		approvalStore := popup.NewApprovalStore()
		confirmationGate := popup.NewConfirmationGate(popup.Instance, approvalStore)
		inspectionServer.AddRunContextOption(coreinspection.RunContextOptionArrayElementFromValue(
			inspectioncore.CacheVersionProvidersContextKey,
			inspectioncore.CacheVersionProvider(func() string {
				return strconv.FormatUint(approvalStore.Version(), 10)
			}),
		))

		coreinit.Set(ctx, IOConfigKey, ioconfig)
		coreinit.Set(ctx, InspectionTaskServerKey, inspectionServer)
		coreinit.Set(ctx, ApprovalStoreKey, approvalStore)
		coreinit.Set(ctx, ConfirmationGateKey, confirmationGate)
		return nil
	},
}

func init() {
	coreinit.RegisterInitializer(InspectionTaskServerInitializer)
}
