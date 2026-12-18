// Copyright 2024 Google LLC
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

package inspection_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/logger"
	"github.com/GoogleCloudPlatform/khi/pkg/generated"
	"github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6/style"
	"github.com/GoogleCloudPlatform/khi/pkg/server/upload"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// ConformanceTestForInspectionTypes validates inspection type registration, icons, features, and task graph resolution.
func ConformanceTestForInspectionTypes(t *testing.T) {
	logger.InitGlobalKHILogger()
	oldStore := upload.DefaultUploadFileStore
	upload.DefaultUploadFileStore = upload.NewUploadFileStore(upload.NewLocalUploadFileStoreProvider(t.TempDir()))
	t.Cleanup(func() {
		upload.DefaultUploadFileStore = oldStore
	})
	ioConfig, err := inspectioncore.NewIOConfigForTest()
	if err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	testServer, err := coreinspection.NewServer(ioConfig)
	if err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	err = generated.RegisterAllInspectionTasks(testServer)
	if err != nil {
		t.Fatalf("unexpected error %v. failed to complete the preparation step", err)
	}
	style.LockRegistry()

	t.Run("feature-axis-values-are-valid", func(t *testing.T) {
		if err := testServer.ValidateFeatureAxisValues(); err != nil {
			t.Errorf("ValidateFeatureAxisValues() failed: %v", err)
		}
	})

	t.Run("all-registered-features-have-valid-labels", func(t *testing.T) {
		validateRegisteredFeatureLabels(t, testServer)
	})

	for _, inspectionType := range testServer.GetAllInspectionTypes() {
		t.Run(fmt.Sprintf("%s-contains-at-least-one-feature", inspectionType.Name), func(t *testing.T) {
			taskId, err := testServer.CreateInspection(inspectionType.Id)
			if err != nil {
				t.Errorf("unexpected error\n%v", err)
			}
			catalog, err := testServer.GetInspection(taskId).FeatureList()
			if err != nil {
				t.Errorf("unexpected error\n%v", err)
			}
			if len(catalog.Features) == 0 {
				t.Errorf("feature=`%s` had no feature", inspectionType.Name)
			}
			result := ""
			for _, feature := range catalog.Features {
				result += fmt.Sprintf("* %s", feature.Label)
			}
			fmt.Printf("Feature=%s\n%s\n", inspectionType.Id, result)
		})

		// icons must be in relative path for frontend to read it when the base path was rewritten
		t.Run(fmt.Sprintf("%s-icon-must-be-relative-path", inspectionType.Name), func(t *testing.T) {
			if strings.HasPrefix(inspectionType.Icon, "/") {
				t.Errorf("icon path must be relative path, got %s", inspectionType.Icon)
			}
		})

		t.Run(fmt.Sprintf("%s-resolves-task-graph-with-all-features-enabled", inspectionType.Name), func(t *testing.T) {
			taskId, err := testServer.CreateInspection(inspectionType.Id)
			if err != nil {
				t.Fatalf("unexpected error creating inspection: %v", err)
			}
			runner := testServer.GetInspection(taskId)
			catalog, err := runner.FeatureList()
			if err != nil {
				t.Fatalf("unexpected error getting feature list: %v", err)
			}
			allFeatureIds := make([]string, len(catalog.Features))
			for i, feature := range catalog.Features {
				allFeatureIds[i] = feature.Id
			}
			if err := runner.SetFeatureList(allFeatureIds); err != nil {
				t.Fatalf("unexpected error setting feature list: %v", err)
			}
			_, err = runner.ResolveTaskGraph()
			if err != nil {
				t.Errorf("failed to resolve task graph with all features enabled: %v", err)
			}
		})
	}
}

// validateRegisteredFeatureLabels checks every registered feature task's labels, axis values, and user-facing copy against the server's registered axes.
func validateRegisteredFeatureLabels(t *testing.T, server *coreinspection.InspectionTaskServer) {
	t.Helper()
	axes := server.GetAllFeatureAxes()
	validateFeatureAxisCopy(t, axes)
	valuesByAxis := make(map[string]map[string]inspectioncore.FeatureAxisValue, len(axes))
	for _, axis := range axes {
		valMap := make(map[string]inspectioncore.FeatureAxisValue, len(axis.Values))
		for _, val := range axis.Values {
			valMap[val.Value] = val
		}
		valuesByAxis[axis.Key] = valMap
	}

	for _, task := range server.GetAllRegisteredTasks() {
		if !typedmap.GetOrDefault(task.Labels(), inspectioncore.LabelKeyInspectionFeatureFlag, false) {
			continue
		}
		taskID := task.UntypedID().String()
		validateFeatureTaskCopy(t, taskID, task.Labels())
		rawLabels := typedmap.GetOrDefault(task.Labels(), inspectioncore.LabelKeyFeatureTaskLabels, nil)
		seenAxes := make(map[string]struct{}, len(rawLabels))
		for _, lbl := range rawLabels {
			validateSingleFeatureLabel(t, taskID, lbl, valuesByAxis, seenAxes)
		}
		for _, axis := range axes {
			if axis.DefaultValue != "" {
				continue
			}
			if _, present := seenAxes[axis.Key]; !present {
				t.Errorf("feature task %q is missing required label for axis %q", taskID, axis.Key)
			}
		}
	}
}

// validateFeatureAxisCopy checks that every registered axis value description is concise, single-line, and free of em-dashes or trailing periods.
func validateFeatureAxisCopy(t *testing.T, axes []inspectioncore.FeatureAxis) {
	t.Helper()
	for _, axis := range axes {
		for _, val := range axis.Values {
			subject := fmt.Sprintf("feature axis %q value %q description", axis.Key, val.Value)
			validateSingleLineText(t, subject, val.Description, false)
			if strings.Contains(val.Description, "\u2014") {
				t.Errorf("%s must not contain an em-dash: %q", subject, val.Description)
			}
		}
	}
}

// validateFeatureTaskCopy checks formatting of the feature's title, description, and advisory notes.
func validateFeatureTaskCopy(t *testing.T, taskID string, labels *typedmap.ReadonlyTypedMap) {
	t.Helper()
	title := typedmap.GetOrDefault(labels, inspectioncore.LabelKeyFeatureTaskTitle, "")
	description := typedmap.GetOrDefault(labels, inspectioncore.LabelKeyFeatureTaskDescription, "")
	validateSingleLineText(t, fmt.Sprintf("feature task %q title", taskID), title, false)
	validateSingleLineText(t, fmt.Sprintf("feature task %q description", taskID), description, true)
	notes := typedmap.GetOrDefault(labels, inspectioncore.LabelKeyFeatureTaskNotes, nil)
	for i, note := range notes {
		validateSingleLineText(t, fmt.Sprintf("feature task %q note[%d] label", taskID, i), note.Label, false)
		validateSingleLineText(t, fmt.Sprintf("feature task %q note[%d] tooltip", taskID, i), note.Tooltip, true)
	}
}

// validateSingleFeatureLabel checks that lbl references a registered axis and value, is not duplicated, and satisfies tooltip rules.
func validateSingleFeatureLabel(
	t *testing.T,
	taskID string,
	lbl inspectioncore.FeatureLabel,
	valuesByAxis map[string]map[string]inspectioncore.FeatureAxisValue,
	seenAxes map[string]struct{},
) {
	t.Helper()
	valMap, exists := valuesByAxis[lbl.AxisKey]
	if !exists {
		t.Errorf("feature task %q has label with unregistered axis_key %q", taskID, lbl.AxisKey)
		return
	}
	if lbl.Value == "" {
		t.Errorf("feature task %q has label for axis %q with empty value", taskID, lbl.AxisKey)
		return
	}
	if _, dup := seenAxes[lbl.AxisKey]; dup {
		t.Errorf("feature task %q has duplicate label for axis %q", taskID, lbl.AxisKey)
		return
	}
	seenAxes[lbl.AxisKey] = struct{}{}
	axisVal, found := valMap[lbl.Value]
	if !found {
		t.Errorf("feature task %q has unregistered value %q for axis %q", taskID, lbl.Value, lbl.AxisKey)
		return
	}
	if axisVal.RequireTooltip && strings.TrimSpace(lbl.Tooltip) == "" {
		t.Errorf("feature task %q has label %s=%q without required tooltip", taskID, lbl.AxisKey, lbl.Value)
		return
	}
	if lbl.Tooltip != "" {
		validateSingleLineText(t, fmt.Sprintf("feature task %q label %s=%q tooltip", taskID, lbl.AxisKey, lbl.Value), lbl.Tooltip, true)
	}
}

// validateSingleLineText verifies that value is non-empty, trimmed, single-line, and matches the trailing-period convention.
func validateSingleLineText(t *testing.T, subject, value string, wantPeriod bool) {
	t.Helper()
	if strings.TrimSpace(value) == "" {
		t.Errorf("%s must not be empty", subject)
		return
	}
	if value != strings.TrimSpace(value) {
		t.Errorf("%s must not have leading or trailing whitespace: %q", subject, value)
	}
	if strings.ContainsAny(value, "\r\n") {
		t.Errorf("%s must be a single line: %q", subject, value)
	}
	hasPeriod := strings.HasSuffix(value, ".")
	if wantPeriod && !hasPeriod {
		t.Errorf("%s must end with a period: %q", subject, value)
	}
	if !wantPeriod && hasPeriod {
		t.Errorf("%s must not end with a period: %q", subject, value)
	}
}
