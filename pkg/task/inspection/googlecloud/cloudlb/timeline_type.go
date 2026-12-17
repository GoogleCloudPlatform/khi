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

package cloudlb

import (
	"github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6/style"
)

// The following block defines the registered timeline style TimelineTypes.
// Hue identifies the load balancer family (teal for L7 ALB, blue for L4 Passthrough NLB,
// and indigo for L4 Proxy NLB), while shade and icon distinguish external (darker, "public")
// from internal (lighter, "lan").
var (
	// TimelineTypeExternalL7 is the timeline type for external Cloud Load Balancing L7 access logs nested under Kubernetes resource timelines.
	TimelineTypeExternalL7 = style.MustRegisterTimelineType(
		"ext-l7",
		"External Cloud Load Balancing L7 access logs",
		"public",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#00695C"),
		style.ColorWhite,
		true,
		5003,
		style.AlphabeticalSortPolicy(),
	)

	// TimelineTypeInternalL7 is the timeline type for internal Cloud Load Balancing L7 access logs nested under Kubernetes resource timelines.
	TimelineTypeInternalL7 = style.MustRegisterTimelineType(
		"int-l7",
		"Internal Cloud Load Balancing L7 access logs",
		"lan",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#00897B"),
		style.ColorWhite,
		true,
		5004,
		style.AlphabeticalSortPolicy(),
	)

	// TimelineTypeExternalL4Passthrough is the timeline type for external Cloud Load Balancing L4 Passthrough flow logs nested under Kubernetes resource timelines.
	TimelineTypeExternalL4Passthrough = style.MustRegisterTimelineType(
		"ext-l4-passthrough",
		"External Cloud Load Balancing L4 Passthrough flow logs",
		"public",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#01579B"),
		style.ColorWhite,
		true,
		5005,
		style.AlphabeticalSortPolicy(),
	)

	// TimelineTypeInternalL4Passthrough is the timeline type for internal Cloud Load Balancing L4 Passthrough flow logs nested under Kubernetes resource timelines.
	TimelineTypeInternalL4Passthrough = style.MustRegisterTimelineType(
		"int-l4-passthrough",
		"Internal Cloud Load Balancing L4 Passthrough flow logs",
		"lan",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#0288D1"),
		style.ColorWhite,
		true,
		5006,
		style.AlphabeticalSortPolicy(),
	)

	// TimelineTypeExternalL4Proxy is the timeline type for external Cloud Load Balancing L4 Proxy connection logs nested under Kubernetes resource timelines.
	TimelineTypeExternalL4Proxy = style.MustRegisterTimelineType(
		"ext-l4-proxy",
		"External Cloud Load Balancing L4 Proxy connection logs",
		"public",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#1A237E"),
		style.ColorWhite,
		true,
		5007,
		style.AlphabeticalSortPolicy(),
	)

	// TimelineTypeInternalL4Proxy is the timeline type for internal Cloud Load Balancing L4 Proxy connection logs nested under Kubernetes resource timelines.
	TimelineTypeInternalL4Proxy = style.MustRegisterTimelineType(
		"int-l4-proxy",
		"Internal Cloud Load Balancing L4 Proxy connection logs",
		"lan",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#3F51B5"),
		style.ColorWhite,
		true,
		5008,
		style.AlphabeticalSortPolicy(),
	)
)
