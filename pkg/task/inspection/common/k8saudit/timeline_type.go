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

package k8saudit

import (
	"github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6/style"
)

// The following block defines the registered timeline style TimelineTypes.
// These are registered as package-level variables so they are initialized immediately
// when this package is imported.
var (
	// TimelineTypeResourceCondition is the timeline type style for Kubernetes resource status conditions.
	TimelineTypeResourceCondition = style.MustRegisterTimelineType(
		"condition",
		"Status conditions of the resource (from .status.conditions)",
		"conditions",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#4c29e8"),
		style.ColorWhite,
		true,
		2000,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeEndpointSlice is the timeline type style for Kubernetes EndpointSlice serving statuses.
	TimelineTypeEndpointSlice = style.MustRegisterTimelineType(
		"endpoint",
		"Pod serving status (from EndpointSlice)",
		"line_end_diamond",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#008000"),
		style.ColorWhite,
		true,
		20000,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeOwnerReference is the timeline type style for child resources referenced via ownerReferences.
	TimelineTypeOwnerReference = style.MustRegisterTimelineType(
		"owns",
		"Child resources owned by the resource (from .metadata.ownerReferences)",
		"link",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#33DD88"),
		style.ColorBlack,
		true,
		7000,
		style.GroupedChronologicalSortPolicy("-"),
	)
	// TimelineTypePodPhase is the timeline type style for Kubernetes Pod phase transitions.
	TimelineTypePodPhase = style.MustRegisterTimelineType(
		"pod",
		"Phase transitions of the pod (from .status.phase)",
		"token",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#FF8855"),
		style.ColorBlack,
		true,
		8000,
		style.ChronologicalSortPolicy(1),
	)
	// TimelineTypeContainer is the timeline type style for Kubernetes containers.
	TimelineTypeContainer = style.MustSetTimelineTypeDefaultCollapsed(style.MustRegisterTimelineType(
		"container",
		"Lifecycle states and logs of the container",
		"activity_zone",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#fe9bab"),
		style.ColorBlack,
		true,
		5000,
		style.AlphabeticalSortPolicy(),
	))
	// TimelineTypeSession is the timeline type style for long-running interactive Kubernetes subresource sessions (exec, attach, and portforward).
	TimelineTypeSession = style.MustRegisterTimelineType(
		"session",
		"Interactive streaming sessions associated with a Kubernetes subresource",
		"cable",
		0.6,
		style.Color{R: 0.941, G: 0.941, B: 0.941, A: 1.0},
		style.ColorBlack,
		style.ColorBlack,
		style.ColorWhite,
		true,
		1300,
		style.ChronologicalSortPolicy(0),
	)
)
