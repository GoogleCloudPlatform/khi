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

package coreinspection

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// TestRegisterImportedInspection_NameReservation verifies auto-numbering and reservation when importing inspections.
func TestRegisterImportedInspection_NameReservation(t *testing.T) {
	testCases := []struct {
		name                string
		importInspections   []string
		wantInspectionNames []string
		wantSuggestedFiles  []string
	}{
		{
			name:                "sequential imported inspections with the same name get auto-numbered and reserved",
			importInspections:   []string{"Google Kubernetes Engine", "Google Kubernetes Engine", "Google Kubernetes Engine"},
			wantInspectionNames: []string{"Google Kubernetes Engine", "Google Kubernetes Engine(1)", "Google Kubernetes Engine(2)"},
			wantSuggestedFiles:  []string{"Google Kubernetes Engine.khi", "Google Kubernetes Engine(1).khi", "Google Kubernetes Engine(2).khi"},
		},
		{
			name:                "empty inspection name falls back to Inspection and auto-numbers",
			importInspections:   []string{"", "   "},
			wantInspectionNames: []string{"Inspection", "Inspection(1)"},
			wantSuggestedFiles:  []string{"Inspection.khi", "Inspection(1).khi"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, err := NewServer(&inspectioncore.IOConfig{})
			if err != nil {
				t.Fatalf("failed to create inspection task server: %v", err)
			}

			for i, baseName := range tc.importInspections {
				id := fmt.Sprintf("imported-%d", i)
				md := typedmap.NewTypedMap()
				header := &inspectionmetadata.HeaderMetadata{
					InspectionName: baseName,
				}
				typedmap.Set(md, inspectionmetadata.HeaderMetadataKey, header)

				runner := server.RegisterImportedInspection(id, nil, md.AsReadonly())
				if runner == nil {
					t.Fatalf("RegisterImportedInspection returned nil")
				}

				wantName := tc.wantInspectionNames[i]
				if header.InspectionName != wantName {
					t.Errorf("imported inspection [%d] InspectionName = %q, want %q", i, header.InspectionName, wantName)
				}
				wantFile := tc.wantSuggestedFiles[i]
				if header.SuggestedFileName != wantFile {
					t.Errorf("imported inspection [%d] SuggestedFileName = %q, want %q", i, header.SuggestedFileName, wantFile)
				}

				if err := server.InspectionNameRegistry().ReserveName("other-id", wantName); !errors.Is(err, inspectioncore.ErrInspectionNameAlreadyInUse) {
					t.Errorf("expected %q to be reserved, but got error: %v", wantName, err)
				}
			}
		})
	}
}

func TestInspectionTaskServer_AddModules(t *testing.T) {
	testCases := []struct {
		name                  string
		modules               []Module
		wantInspectionTypeIDs []string
		wantSelectors         map[string]inspectioncore.LabelSelector
		wantErrSubstr         string
	}{
		{
			name: "registers inspection types and scoped tasks of all modules",
			modules: []Module{
				{
					Name:            "first",
					Scope:           Scope{"env": "cloud"},
					InspectionTypes: []InspectionType{{Id: "type-a"}},
					Tasks:           []coretask.UntypedTask{newModuleTestTask("task-a")},
				},
				{
					Name:  "second",
					Tasks: []coretask.UntypedTask{newModuleTestTask("task-b")},
				},
			},
			wantInspectionTypeIDs: []string{"type-a"},
			wantSelectors: map[string]inspectioncore.LabelSelector{
				"task-a": {"env": "cloud"},
				"task-b": nil,
			},
		},
		{
			name: "duplicated task ID returns error with module name",
			modules: []Module{
				{Name: "first", Tasks: []coretask.UntypedTask{newModuleTestTask("task-a")}},
				{Name: "second", Tasks: []coretask.UntypedTask{newModuleTestTask("task-a")}},
			},
			wantErrSubstr: "module second: task id:task-a",
		},
		{
			name: "duplicated inspection type ID returns error with module name",
			modules: []Module{
				{Name: "first", InspectionTypes: []InspectionType{{Id: "type-a"}}},
				{Name: "second", InspectionTypes: []InspectionType{{Id: "type-a"}}},
			},
			wantErrSubstr: "module second: inspection type id:type-a is duplicated",
		},
		{
			name: "scope conflict returns error",
			modules: []Module{{
				Name:       "parent",
				Scope:      Scope{"cluster": "gke"},
				SubModules: []Module{{Name: "child", Scope: Scope{"cluster": "gdcv"}}},
			}},
			wantErrSubstr: "module parent/child: scope condition",
		},
		// Rejects a duplicate feature axis key and prefixes the error with the offending module name.
		{
			name: "duplicated feature axis key returns error with module name",
			modules: []Module{
				{Name: "first", FeatureAxes: []inspectioncore.FeatureAxis{{Key: "tier", Label: "By tier", Order: 400}}},
				{Name: "second", FeatureAxes: []inspectioncore.FeatureAxis{{Key: "tier", Label: "By tier duplicate", Order: 500}}},
			},
			wantErrSubstr: "module second: feature axis key:tier is duplicated",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, err := NewServer(&inspectioncore.IOConfig{})
			if err != nil {
				t.Fatalf("failed to create inspection task server: %v", err)
			}

			err = server.AddModules(tc.modules...)
			if tc.wantErrSubstr != "" {
				if err == nil {
					t.Fatalf("AddModules() returned nil error, want error containing %q", tc.wantErrSubstr)
				}
				if !strings.Contains(err.Error(), tc.wantErrSubstr) {
					t.Errorf("AddModules() error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("AddModules() returned unexpected error: %v", err)
			}
			for _, id := range tc.wantInspectionTypeIDs {
				if server.GetInspectionType(id) == nil {
					t.Errorf("GetInspectionType(%q) = nil, want the registered inspection type", id)
				}
			}
			var moduleTasks []coretask.UntypedTask
			for _, task := range server.GetAllRegisteredTasks() {
				if _, found := tc.wantSelectors[task.UntypedID().ReferenceIDString()]; found {
					moduleTasks = append(moduleTasks, task)
				}
			}
			if diff := cmp.Diff(tc.wantSelectors, selectorsByReferenceID(moduleTasks)); diff != "" {
				t.Errorf("registered task selectors mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestInspectionTaskServer_FeatureAxesMerging verifies that FeatureAxisValues merge across modules regardless of registration order and sort deterministically.
func TestInspectionTaskServer_FeatureAxesMerging(t *testing.T) {
	server, err := NewServer(&inspectioncore.IOConfig{})
	if err != nil {
		t.Fatalf("failed to create inspection task server: %v", err)
	}

	err = server.AddModules(
		Module{
			Name: "values-first",
			FeatureAxisValues: []inspectioncore.FeatureAxisValueGroup{
				{
					AxisKey: "channel",
					Values: []inspectioncore.FeatureAxisValue{
						{Value: "Zeta", Order: 20},
						{Value: "Alpha", Order: 20},
					},
				},
			},
		},
		Module{
			Name: "axis-later",
			SubModules: []Module{
				{
					Name:  "nested",
					Scope: Scope{"env": "custom"},
					FeatureAxes: []inspectioncore.FeatureAxis{
						{
							Key:   "channel",
							Label: "By channel",
							Order: 50,
							Values: []inspectioncore.FeatureAxisValue{
								{Value: "Standard", Order: 10},
							},
						},
					},
				},
			},
		},
	)
	if err != nil {
		t.Fatalf("AddModules() unexpected error: %v", err)
	}

	gotAxes := server.GetAllFeatureAxes()

	if len(gotAxes) != 1 {
		t.Fatalf("len(GetAllFeatureAxes()) = %d, want 1", len(gotAxes))
	}
	wantAxis := inspectioncore.FeatureAxis{
		Key:   "channel",
		Label: "By channel",
		Order: 50,
		Values: []inspectioncore.FeatureAxisValue{
			{Value: "Standard", Order: 10},
			{Value: "Alpha", Order: 20},
			{Value: "Zeta", Order: 20},
		},
	}
	if diff := cmp.Diff(wantAxis, gotAxes[0]); diff != "" {
		t.Errorf("first axis mismatch (-want +got):\n%s", diff)
	}
	gotKeys := []string{gotAxes[0].Key}
	wantKeys := []string{"channel"}
	if diff := cmp.Diff(wantKeys, gotKeys); diff != "" {
		t.Errorf("axis keys mismatch (-want +got):\n%s", diff)
	}
	if err := server.ValidateFeatureAxisValues(); err != nil {
		t.Errorf("ValidateFeatureAxisValues() unexpected error: %v", err)
	}
}

// TestInspectionTaskServer_ValidateFeatureAxisValues verifies that unknown axis keys and duplicate values are rejected.
func TestInspectionTaskServer_ValidateFeatureAxisValues(t *testing.T) {
	testCases := []struct {
		name          string
		modules       []Module
		wantErrSubstr string
	}{
		// Succeeds when every value group matches a registered axis and all values are unique.
		{
			name: "valid axis value group",
			modules: []Module{
				{
					Name:        "custom",
					FeatureAxes: []inspectioncore.FeatureAxis{{Key: "source", Label: "By source"}},
					FeatureAxisValues: []inspectioncore.FeatureAxisValueGroup{
						{
							AxisKey: "source",
							Values:  []inspectioncore.FeatureAxisValue{{Value: "Custom Stream", Order: 10}},
						},
					},
				},
			},
		},
		// Rejects a value group referencing an axis key that was never registered.
		{
			name: "unknown axis key",
			modules: []Module{
				{
					Name: "custom",
					FeatureAxisValues: []inspectioncore.FeatureAxisValueGroup{
						{
							AxisKey: "missing",
							Values:  []inspectioncore.FeatureAxisValue{{Value: "Foo", Order: 10}},
						},
					},
				},
			},
			wantErrSubstr: `unknown axis "missing"`,
		},
		// Rejects a duplicate value declared inside a single axis definition.
		{
			name: "duplicate value in axis definition",
			modules: []Module{
				{
					Name: "custom",
					FeatureAxes: []inspectioncore.FeatureAxis{
						{
							Key: "tier",
							Values: []inspectioncore.FeatureAxisValue{
								{Value: "Gold", Order: 10},
								{Value: "Gold", Order: 20},
							},
						},
					},
				},
			},
			wantErrSubstr: `feature axis "tier" has duplicate value "Gold"`,
		},
		// Rejects a value group duplicating a value already declared on the target axis.
		{
			name: "duplicate value across axis and value group",
			modules: []Module{
				{
					Name: "custom",
					FeatureAxes: []inspectioncore.FeatureAxis{
						{
							Key:    "domain",
							Label:  "By domain",
							Values: []inspectioncore.FeatureAxisValue{{Value: "Core Kubernetes", Order: 200}},
						},
					},
					FeatureAxisValues: []inspectioncore.FeatureAxisValueGroup{
						{
							AxisKey: "domain",
							Values:  []inspectioncore.FeatureAxisValue{{Value: "Core Kubernetes", Order: 999}},
						},
					},
				},
			},
			wantErrSubstr: `feature axis "domain" has duplicate value "Core Kubernetes"`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, err := NewServer(&inspectioncore.IOConfig{})
			if err != nil {
				t.Fatalf("failed to create inspection task server: %v", err)
			}
			if err := server.AddModules(tc.modules...); err != nil {
				t.Fatalf("AddModules() unexpected error: %v", err)
			}

			err = server.ValidateFeatureAxisValues()

			if tc.wantErrSubstr == "" {
				if err != nil {
					t.Fatalf("ValidateFeatureAxisValues() unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidateFeatureAxisValues() = nil, want error containing %q", tc.wantErrSubstr)
			}
			if !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("ValidateFeatureAxisValues() error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
			}
		})
	}
}
