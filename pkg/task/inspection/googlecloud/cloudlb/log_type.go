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

// The following block defines the registered timeline style LogTypes.
// These are registered as package-level variables so they are initialized immediately
// when this package is imported.
var (
	// LogTypeCloudLBL7Access is the log type of Cloud Load Balancing L7 access logs.
	LogTypeCloudLBL7Access = style.MustRegisterLogType(
		"cloud lb l7",
		"Cloud Load Balancing L7 Access Logs",
		style.MustForceConvertSRGBHex("#00796B"),
		style.ColorWhite,
	)

	// LogTypeCloudLBL4Access is the log type of Cloud Load Balancing L4 Passthrough flow and Proxy connection logs.
	LogTypeCloudLBL4Access = style.MustRegisterLogType(
		"cloud lb l4",
		"Cloud Load Balancing L4 Flow and Proxy Logs",
		style.MustForceConvertSRGBHex("#0277BD"),
		style.ColorWhite,
	)

	// LogTypeCloudLBAudit is the log type of Compute Engine Cloud Load Balancing resource audit logs.
	LogTypeCloudLBAudit = style.MustRegisterLogType(
		"cloud lb audit",
		"Cloud Load Balancing Resource Audit Logs",
		style.MustForceConvertSRGBHex("#D97706"),
		style.ColorWhite,
	)
)
