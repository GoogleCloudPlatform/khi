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
	"testing"

	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// TestFeatureAxisValues_ExportedLabelsMatchRegisteredValues verifies that every exported gcpcommon feature label resolves to an entry in FeatureAxisValues.
func TestFeatureAxisValues_ExportedLabelsMatchRegisteredValues(t *testing.T) {
	registeredValues := indexFeatureAxisValues(FeatureAxisValues)
	testCases := []struct {
		name  string
		label inspectioncore.FeatureLabel
	}{
		// Resolves the Managed Airflow domain label against registered domain values in FeatureAxisValues.
		{name: "DomainManagedAirflow", label: DomainManagedAirflow},
		// Resolves the Cloud Logging source label against registered source values in FeatureAxisValues.
		{name: "SourceCloudLogging", label: SourceCloudLogging},
		// Resolves the Cloud Asset Inventory source label against registered source values in FeatureAxisValues.
		{name: "SourceCloudAssetInventory", label: SourceCloudAssetInventory},
		// Resolves the Cloud Monitoring source label against registered source values in FeatureAxisValues.
		{name: "SourceCloudMonitoring", label: SourceCloudMonitoring},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			axisValues := registeredValues[tc.label.AxisKey]
			_, found := axisValues[tc.label.Value]

			if !found {
				t.Errorf("%s (%s=%q) is not registered in FeatureAxisValues", tc.name, tc.label.AxisKey, tc.label.Value)
			}
		})
	}
}

func indexFeatureAxisValues(groups []inspectioncore.FeatureAxisValueGroup) map[string]map[string]struct{} {
	valuesByAxis := make(map[string]map[string]struct{}, len(groups))
	for _, group := range groups {
		axisValues, exists := valuesByAxis[group.AxisKey]
		if !exists {
			axisValues = make(map[string]struct{}, len(group.Values))
			valuesByAxis[group.AxisKey] = axisValues
		}
		for _, val := range group.Values {
			axisValues[val.Value] = struct{}{}
		}
	}
	return valuesByAxis
}
