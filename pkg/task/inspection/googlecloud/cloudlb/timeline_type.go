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
// These are registered as package-level variables so they are initialized immediately
// when this package is imported.
var (
	// TimelineTypeLBAccess is the timeline type for Cloud Load Balancing L7 access logs nested under Kubernetes resource timelines.
	TimelineTypeLBAccess = style.MustRegisterTimelineType(
		"lb-access",
		"Cloud Load Balancing L7 access logs",
		"alt_route",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#00796B"),
		style.ColorWhite,
		true,
		5003,
		style.AlphabeticalSortPolicy(),
	)

	// TimelineTypeLBFlow is the timeline type for Cloud Load Balancing L4 flow logs nested under Kubernetes resource timelines.
	TimelineTypeLBFlow = style.MustRegisterTimelineType(
		"lb-flow",
		"Cloud Load Balancing L4 flow logs",
		"swap_horiz",
		0.6,
		style.ColorWhite,
		style.ColorBlack,
		style.MustForceConvertSRGBHex("#0277BD"),
		style.ColorWhite,
		true,
		5004,
		style.AlphabeticalSortPolicy(),
	)
)
