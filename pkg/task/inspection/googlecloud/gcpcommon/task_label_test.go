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

package gcpcommon

import (
	"strings"
	"testing"

	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// TestFeatureAxisValues_ExportedLabelsMatchRegisteredValues verifies that every exported gcpcommon feature label matches a unique, well-formed entry in FeatureAxisValues.
func TestFeatureAxisValues_ExportedLabelsMatchRegisteredValues(t *testing.T) {
	valuesByAxis := make(map[string]map[string]inspectioncore.FeatureAxisValue)
	for _, group := range FeatureAxisValues {
		if _, exists := valuesByAxis[group.AxisKey]; !exists {
			valuesByAxis[group.AxisKey] = make(map[string]inspectioncore.FeatureAxisValue)
		}
		for _, val := range group.Values {
			if _, dup := valuesByAxis[group.AxisKey][val.Value]; dup {
				t.Errorf("duplicate value %q in FeatureAxisValues for axis %q", val.Value, group.AxisKey)
			}
			if strings.TrimSpace(val.Value) == "" {
				t.Errorf("FeatureAxisValues entry for axis %q has empty Value", group.AxisKey)
			}
			if strings.TrimSpace(val.Icon) == "" {
				t.Errorf("FeatureAxisValues entry %q for axis %q has empty Icon", val.Value, group.AxisKey)
			}
			if strings.TrimSpace(val.Description) == "" || strings.HasSuffix(val.Description, ".") || strings.Contains(val.Description, "\u2014") {
				t.Errorf("FeatureAxisValues entry %q for axis %q has invalid Description %q", val.Value, group.AxisKey, val.Description)
			}
			valuesByAxis[group.AxisKey][val.Value] = val
		}
	}

	exportedLabels := []struct {
		name  string
		label inspectioncore.FeatureLabel
	}{
		// Checks DomainManagedAirflow against registered domain values.
		{name: "DomainManagedAirflow", label: DomainManagedAirflow},
		// Checks SourceCloudLogging against registered source values.
		{name: "SourceCloudLogging", label: SourceCloudLogging},
		// Checks SourceCloudAssetInventory against registered source values.
		{name: "SourceCloudAssetInventory", label: SourceCloudAssetInventory},
		// Checks SourceCloudMonitoring against registered source values.
		{name: "SourceCloudMonitoring", label: SourceCloudMonitoring},
	}

	for _, tc := range exportedLabels {
		t.Run(tc.name, func(t *testing.T) {
			axisValues, axisExists := valuesByAxis[tc.label.AxisKey]
			if !axisExists {
				t.Fatalf("%s references unregistered axis %q", tc.name, tc.label.AxisKey)
			}
			if _, valueExists := axisValues[tc.label.Value]; !valueExists {
				t.Errorf("%s references unregistered value %q for axis %q", tc.name, tc.label.Value, tc.label.AxisKey)
			}
		})
	}
}
