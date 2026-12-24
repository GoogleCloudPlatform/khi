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

	"github.com/google/go-cmp/cmp"

	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/logger"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// TestInspectionTaskServerInitializer_ApprovalCacheInvalidation verifies ApprovalStoreKey invalidates global cached tasks on Approve alongside AccessTokenInitializer.
func TestInspectionTaskServerInitializer_ApprovalCacheInvalidation(t *testing.T) {
	logger.InitGlobalKHILogger()
	engine := coreinit.NewEngine(context.Background())
	initCtx := engine.Context()
	tmpDir := t.TempDir()
	dataDir := t.TempDir()
	uploadDir := t.TempDir()
	grpcPool := 1
	quotaProject := ""
	cloudTrace := false
	authParams := newTestAuthParameters(false)
	authParams.GRPCConnPool = &grpcPool
	authParams.QuotaProjectID = &quotaProject
	coreinit.Set(initCtx, CommonParametersKey, &parameters.CommonParameters{
		TemporaryFolder:       &tmpDir,
		DataDestinationFolder: &dataDir,
		UploadFileStoreFolder: &uploadDir,
	})
	coreinit.Set(initCtx, AuthParametersKey, authParams)
	coreinit.Set(initCtx, DebugParametersKey, &parameters.DebugParameters{
		CloudTrace: &cloudTrace,
	})
	if err := InspectionTaskServerInitializer.Init(initCtx); err != nil {
		t.Fatalf("InspectionTaskServerInitializer.Init() failed: %v", err)
	}
	taskServer := coreinit.MustGet(initCtx, InspectionTaskServerKey)
	approvalStore := coreinit.MustGet(initCtx, ApprovalStoreKey)
	confirmationGate := coreinit.MustGet(initCtx, ConfirmationGateKey)
	tokenStore := initTestAccessTokenStore(t, taskServer)
	if confirmationGate == nil {
		t.Fatal("ConfirmationGateKey is nil")
	}

	const testTypeID = "approval-cache-test-type"
	if err := taskServer.AddInspectionType(coreinspection.InspectionType{Id: testTypeID, Name: "Approval Cache Test"}); err != nil {
		t.Fatalf("AddInspectionType() failed: %v", err)
	}
	computeCount := 0
	cachedTask := inspectiontaskbase.DefineCachedTask(
		taskid.NewDefaultImplementationID[int]("khi.google.com/test/approval-cache-invalidation"),
		func(_ *coretask.Binder) inspectiontaskbase.CachedTaskSpec[int] {
			return inspectiontaskbase.CachedTaskSpec[int]{
				Scope: inspectiontaskbase.CacheScopeGlobal,
				InputDigest: func(_ context.Context) string {
					return "static-input"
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

	dryRunNewInspection(t, taskServer, testTypeID)
	counts := []int{computeCount}
	dryRunNewInspection(t, taskServer, testTypeID)
	counts = append(counts, computeCount)
	approvalStore.Approve("confirm-step")
	dryRunNewInspection(t, taskServer, testTypeID)
	counts = append(counts, computeCount)
	if err := tokenStore.Update("tok-next"); err != nil {
		t.Fatalf("tokenStore.Update() failed: %v", err)
	}
	dryRunNewInspection(t, taskServer, testTypeID)
	counts = append(counts, computeCount)

	wantCounts := []int{1, 1, 2, 3}
	if diff := cmp.Diff(wantCounts, counts); diff != "" {
		t.Errorf("compute counts mismatch (-want +got):\n%s", diff)
	}
}
