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
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"

	coreinit "github.com/GoogleCloudPlatform/khi/pkg/core/init"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/logger"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
	"github.com/GoogleCloudPlatform/khi/pkg/server/upload"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// TestJobRunnerInitializer_NonInteractiveContext verifies JobRunnerInitializer runs job-mode inspections with popup.WithNonInteractive attached to the task context.
func TestJobRunnerInitializer_NonInteractiveContext(t *testing.T) {
	logger.InitGlobalKHILogger()
	prevStore := upload.DefaultUploadFileStore
	t.Cleanup(func() {
		upload.DefaultUploadFileStore = prevStore
	})

	taskServer, err := coreinspection.NewServer(&inspectioncore.IOConfig{
		TemporaryFolder: t.TempDir(),
		DataDestination: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	const inspectionType = "job-runner-test-type"
	const featureID = "khi.google.com/test/job-non-interactive"
	if err := taskServer.AddInspectionType(coreinspection.InspectionType{Id: inspectionType, Name: "Job Runner Test"}); err != nil {
		t.Fatalf("AddInspectionType() failed: %v", err)
	}
	var ran atomic.Bool
	var sawNonInteractive atomic.Bool
	probeTask := coretask.Define(
		taskid.NewDefaultImplementationID[any](featureID),
		func(_ *coretask.Binder) func(ctx context.Context) (any, error) {
			return func(ctx context.Context) (any, error) {
				sawNonInteractive.Store(popup.IsNonInteractive(ctx))
				ran.Store(true)
				return nil, errors.New("stop after recording context")
			}
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:          "Probe Feature",
			Description:    "Captures context flags",
			DefaultEnabled: true,
		}),
	)
	if err := taskServer.AddTask(probeTask); err != nil {
		t.Fatalf("AddTask() failed: %v", err)
	}

	engine := coreinit.NewEngine(context.Background())
	initCtx := engine.Context()
	jobMode := true
	inspType := inspectionType
	features := "ALL"
	values := "{}"
	dest := filepath.Join(t.TempDir(), "out.khi")
	coreinit.Set(initCtx, InspectionTaskServerKey, taskServer)
	coreinit.Set(initCtx, JobParametersKey, &parameters.JobParameters{
		JobMode:            &jobMode,
		InspectionType:     &inspType,
		InspectionFeatures: &features,
		InspectionValues:   &values,
		ExportDestination:  &dest,
	})
	if err := JobRunnerInitializer.Init(initCtx); err != nil {
		t.Fatalf("JobRunnerInitializer.Init() failed: %v", err)
	}

	runErr := engine.Run()

	if runErr == nil {
		t.Fatal("engine.Run() error = nil, want non-nil error from probe task")
	}
	if !ran.Load() {
		t.Fatal("probe task did not execute in job mode")
	}
	if !sawNonInteractive.Load() {
		t.Error("popup.IsNonInteractive(ctx) = false in job mode, want true")
	}
}
