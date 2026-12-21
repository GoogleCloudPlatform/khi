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
	"github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6/style"
)

// The following block defines the registered timeline style TimelineTypes.
// These are registered as package-level variables so they are initialized immediately
// when this package is imported.
var (
	// TimelineTypeManagedAirflowEnvironment is the timeline style for a Managed Airflow environment under a GCP project.
	TimelineTypeManagedAirflowEnvironment = style.MustRegisterTimelineType(
		"Managed Airflow",
		"Timeline for Managed Airflow",
		"cloud",
		1.0,
		style.Color{R: 0.780, G: 0.863, B: 1.000, A: 1.0},
		style.ColorBlack,
		style.Color{R: 0.780, G: 0.863, B: 1.000, A: 1.0},
		style.ColorBlack,
		true,
		40,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGKE is the timeline style for a GKE cluster under a GCP project.
	TimelineTypeGKE = style.MustRegisterTimelineType(
		"gke",
		"Control plane operations and lifecycle logs of the GKE cluster",
		"cloud",
		1.0,
		style.Color{R: 0.780, G: 0.863, B: 1.000, A: 1.0},
		style.ColorBlack,
		style.Color{R: 0.780, G: 0.863, B: 1.000, A: 1.0},
		style.ColorBlack,
		true,
		40,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGKEControlPlanes is the timeline style for a GKE control planes folder.
	TimelineTypeGKEControlPlanes = style.MustRegisterTimelineType(
		"controlplanes",
		"Control Plane",
		"category",
		0.6,
		style.Color{R: 0.361, G: 0.604, B: 1.000, A: 1.0},
		style.ColorWhite,
		style.Color{R: 0.361, G: 0.604, B: 1.000, A: 1.0},
		style.ColorWhite,
		false,
		3002,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGKENodePools is the timeline style for a GKE node pools folder.
	TimelineTypeGKENodePools = style.MustRegisterTimelineType(
		"nodepools",
		"Node Pools",
		"dns",
		0.6,
		style.Color{R: 0.361, G: 0.604, B: 1.000, A: 1.0},
		style.ColorWhite,
		style.Color{R: 0.361, G: 0.604, B: 1.000, A: 1.0},
		style.ColorWhite,
		false,
		3001, // Must be higher than Operations
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeOtherGKEResources is the timeline style for other GKE resources.
	TimelineTypeOtherGKEResources = style.MustRegisterTimelineType(
		"other_gke_resources",
		"Other GKE Resources",
		"category",
		0.6,
		style.Color{R: 0.361, G: 0.604, B: 1.000, A: 1.0},
		style.ColorWhite,
		style.Color{R: 0.361, G: 0.604, B: 1.000, A: 1.0},
		style.ColorWhite,
		false,
		3003,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGKENodePool is the style for a GKE node pool.
	TimelineTypeGKENodePool = style.MustRegisterTimelineType(
		"nodepool",
		"Grouping timeline for GKE nodepools",
		"dns",
		0.8,
		style.Color{R: 0.941, G: 0.965, B: 1.000, A: 1.0},
		style.ColorBlack,
		style.Color{R: 0.941, G: 0.965, B: 1.000, A: 1.0},
		style.ColorBlack,
		true,
		45,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeOperation is the timeline style for Google Cloud long-running operations on a resource.
	TimelineTypeOperation = style.MustRegisterTimelineType(
		"operation",
		"Google Cloud operations associated with the resource",
		"engineering",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.ColorBlack,
		style.ColorWhite,
		true,
		3000,
		style.ChronologicalSortPolicy(0),
	)
	// TimelineTypeGCPProject is the timeline style for a Google Cloud project root timeline.
	TimelineTypeGCPProject = style.MustRegisterTimelineType(
		"project",
		"Timeline representing a Google Cloud project",
		"cloud",
		0.6,
		style.Color{R: 0.102, G: 0.451, B: 0.910, A: 1.0},
		style.ColorWhite,
		style.Color{R: 0.102, G: 0.451, B: 0.910, A: 1.0},
		style.ColorWhite,
		true,
		30,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPLocation is the timeline style for a Google Cloud location (global, region, or zone) under a GCP project.
	TimelineTypeGCPLocation = style.MustRegisterTimelineType(
		"location",
		"Timeline representing a Google Cloud location (global, region, or zone)",
		"location_on",
		0.6,
		style.Color{R: 0.145, G: 0.278, B: 0.490, A: 1.0},
		style.ColorWhite,
		style.Color{R: 0.890, G: 0.929, B: 0.988, A: 1.0},
		style.ColorBlack,
		true,
		31,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPResourceType is the timeline style for a GCP resource type grouping timeline.
	TimelineTypeGCPResourceType = style.MustRegisterTimelineType(
		"gcp_resource_type",
		"Grouping timeline for Google Cloud resource types",
		"category",
		0.6,
		style.Color{R: 0.271, G: 0.353, B: 0.392, A: 1.0},
		style.ColorWhite,
		style.Color{R: 0.902, G: 0.922, B: 0.933, A: 1.0},
		style.ColorBlack,
		true,
		32,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPResource is the fallback timeline style for an individual Google Cloud resource without a resource-type-specific style.
	TimelineTypeGCPResource = style.MustRegisterTimelineType(
		"gcp_resource",
		"Timeline representing a Google Cloud resource",
		"deployed_code",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#FBBC05"),
		style.ColorBlack,
		true,
		48,
		style.AlphabeticalSortPolicy(),
	)
)
