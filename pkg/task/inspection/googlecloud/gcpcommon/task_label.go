// Copyright 2025 Google LLC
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
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	// InspectionTypeLabelKeyProduct is the label key for the Google Cloud product name running on the cluster.
	// Expected values of this label key: "composer", etc.
	InspectionTypeLabelKeyProduct = "cloud.google.com/product"

	// InspectionTypeLabelKeyClusterType is the label key for the cluster type.
	// Expected values of this label key: "gke", "gdc", "gke_multicloud", etc.
	InspectionTypeLabelKeyClusterType = "cloud.google.com/cluster_type"

	// InspectionTypeLabelKeyClusterSubType is the label key for the cluster sub type.
	// Expected values of this label key: "aws", "azure", etc.
	InspectionTypeLabelKeyClusterSubType = "cloud.google.com/cluster_subtype"
)

var (
	// RequestOptionalInputResourceNameTaskLabel is a label assigned to a task that requests the Cloud Logging resource name optionally.
	// The value is the query ID.
	RequestOptionalInputResourceNameTaskLabel = typedmap.NewTypedKey[string]("request-optional-input-resource-name")

	// FeatureAxisValues lists Google Cloud domain and telemetry source values contributed to the core feature axes.
	FeatureAxisValues = []inspectioncore.FeatureAxisValueGroup{
		{
			AxisKey: inspectioncore.FeatureAxisKeyDomain,
			Values: []inspectioncore.FeatureAxisValue{
				{
					Value:       "Managed Airflow",
					Description: "Managed Service for Apache Airflow logs and API",
					Icon:        "air",
					Order:       100,
				},
			},
		},
		{
			AxisKey: inspectioncore.FeatureAxisKeySource,
			Values: []inspectioncore.FeatureAxisValue{
				{
					Value:       "Cloud Logging",
					Description: "Admin audit, runtime, event, node, container, access, and flow logs",
					Icon:        "terminal",
					Order:       100,
				},
				{
					Value:       "Cloud Asset Inventory",
					Description: "Point-in-time resource snapshot API (ListAssets)",
					Icon:        "layers",
					Order:       200,
				},
				{
					Value:       "Cloud Monitoring",
					Description: "Time-series metrics from Cloud Monitoring (ListTimeSeries)",
					Icon:        "monitoring",
					Order:       300,
				},
			},
		},
	}

	// DomainManagedAirflow labels a feature belonging to Managed Airflow.
	DomainManagedAirflow = inspectioncore.FeatureAxisDomain.NewLabel("Managed Airflow")

	// SourceCloudLogging labels a feature reading from Cloud Logging, including Cloud Audit Logs.
	SourceCloudLogging = inspectioncore.FeatureAxisSource.NewLabel("Cloud Logging")

	// SourceCloudAssetInventory labels a feature reading from the Cloud Asset Inventory API.
	SourceCloudAssetInventory = inspectioncore.FeatureAxisSource.NewLabel("Cloud Asset Inventory")

	// SourceCloudMonitoring labels a feature reading time-series metrics from the Cloud Monitoring API.
	SourceCloudMonitoring = inspectioncore.FeatureAxisSource.NewLabel("Cloud Monitoring")
)

// NewOptInLogNote returns a FeatureNote indicating that a feature requires opt-in logging configuration.
func NewOptInLogNote(tooltip string) inspectioncore.FeatureNote {
	return inspectioncore.FeatureNote{
		Icon:    "tune",
		Label:   "Opt-in log",
		Tooltip: tooltip,
	}
}
