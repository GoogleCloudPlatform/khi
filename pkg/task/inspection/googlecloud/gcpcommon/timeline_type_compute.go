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
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6/style"
)

// The following block defines resource-type-specific timeline styles for Compute Engine load balancing resources.
// Chip hue groups functional roles (blue for entry/VIP, indigo/purple for routing/proxies,
// teal/cyan for backends/instance groups, green for health checks, and amber/orange/magenta for TLS/security).
// Registering them in gcpcommon ensures callers across packages (such as cloudlb and networkapiaudit)
// resolve the exact same timeline type ID and merge onto one timeline path.
var (
	// TimelineTypeGCPForwardingRule is the timeline style for a Compute Engine forwarding rule.
	TimelineTypeGCPForwardingRule = style.MustRegisterTimelineType(
		"forwardingRule",
		"Compute Engine forwarding rule",
		"double_arrow",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.082, G: 0.396, B: 0.753, A: 1.0},
		style.ColorWhite,
		true,
		33,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPAddress is the timeline style for a Compute Engine regional or global IP address.
	TimelineTypeGCPAddress = style.MustRegisterTimelineType(
		"address",
		"Compute Engine IP address",
		"settings_ethernet",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.008, G: 0.467, B: 0.741, A: 1.0},
		style.ColorWhite,
		true,
		34,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPURLMap is the timeline style for a Compute Engine URL map.
	TimelineTypeGCPURLMap = style.MustRegisterTimelineType(
		"urlMap",
		"Compute Engine URL map",
		"alt_route",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.157, G: 0.208, B: 0.576, A: 1.0},
		style.ColorWhite,
		true,
		35,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPTargetHTTPProxy is the timeline style for a Compute Engine target HTTP proxy.
	TimelineTypeGCPTargetHTTPProxy = style.MustRegisterTimelineType(
		"targetHttpProxy",
		"Compute Engine target HTTP proxy",
		"http",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.271, G: 0.153, B: 0.627, A: 1.0},
		style.ColorWhite,
		true,
		36,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPTargetHTTPSProxy is the timeline style for a Compute Engine target HTTPS proxy.
	TimelineTypeGCPTargetHTTPSProxy = style.MustRegisterTimelineType(
		"targetHttpsProxy",
		"Compute Engine target HTTPS proxy",
		"lock",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.369, G: 0.208, B: 0.694, A: 1.0},
		style.ColorWhite,
		true,
		37,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPTargetTCPProxy is the timeline style for a Compute Engine target TCP proxy.
	TimelineTypeGCPTargetTCPProxy = style.MustRegisterTimelineType(
		"targetTcpProxy",
		"Compute Engine target TCP proxy",
		"swap_horiz",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.416, G: 0.106, B: 0.604, A: 1.0},
		style.ColorWhite,
		true,
		38,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPTargetSSLProxy is the timeline style for a Compute Engine target SSL proxy.
	TimelineTypeGCPTargetSSLProxy = style.MustRegisterTimelineType(
		"targetSslProxy",
		"Compute Engine target SSL proxy",
		"enhanced_encryption",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.482, G: 0.122, B: 0.635, A: 1.0},
		style.ColorWhite,
		true,
		39,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPBackendService is the timeline style for a Compute Engine backend service.
	TimelineTypeGCPBackendService = style.MustRegisterTimelineType(
		"backendService",
		"Compute Engine backend service",
		"hub",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.000, G: 0.412, B: 0.361, A: 1.0},
		style.ColorWhite,
		true,
		40,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPTargetPool is the timeline style for a Compute Engine target pool.
	TimelineTypeGCPTargetPool = style.MustRegisterTimelineType(
		"targetPool",
		"Compute Engine target pool",
		"workspaces",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.000, G: 0.376, B: 0.392, A: 1.0},
		style.ColorWhite,
		true,
		41,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPInstanceGroup is the timeline style for a Compute Engine instance group.
	TimelineTypeGCPInstanceGroup = style.MustRegisterTimelineType(
		"instanceGroup",
		"Compute Engine instance group",
		"grid_view",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.000, G: 0.302, B: 0.251, A: 1.0},
		style.ColorWhite,
		true,
		42,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPHealthCheck is the timeline style for a Compute Engine health check.
	TimelineTypeGCPHealthCheck = style.MustRegisterTimelineType(
		"healthCheck",
		"Compute Engine health check",
		"monitor_heart",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.180, G: 0.490, B: 0.196, A: 1.0},
		style.ColorWhite,
		true,
		43,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPHTTPHealthCheck is the timeline style for a legacy Compute Engine HTTP health check.
	TimelineTypeGCPHTTPHealthCheck = style.MustRegisterTimelineType(
		"httpHealthCheck",
		"Compute Engine legacy HTTP health check",
		"favorite",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.106, G: 0.369, B: 0.125, A: 1.0},
		style.ColorWhite,
		true,
		44,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPFirewall is the timeline style for a Compute Engine firewall rule.
	TimelineTypeGCPFirewall = style.MustRegisterTimelineType(
		"firewall",
		"Compute Engine firewall rule",
		"local_fire_department",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.749, G: 0.212, B: 0.047, A: 1.0},
		style.ColorWhite,
		true,
		45,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPSecurityPolicy is the timeline style for a Cloud Armor security policy.
	TimelineTypeGCPSecurityPolicy = style.MustRegisterTimelineType(
		"securityPolicy",
		"Compute Engine security policy",
		"policy",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.533, G: 0.055, B: 0.310, A: 1.0},
		style.ColorWhite,
		true,
		46,
		style.AlphabeticalSortPolicy(),
	)
	// TimelineTypeGCPSSLCertificate is the timeline style for a Compute Engine SSL certificate.
	TimelineTypeGCPSSLCertificate = style.MustRegisterTimelineType(
		"sslCertificate",
		"Compute Engine SSL certificate",
		"key",
		1.0,
		style.ColorWhite,
		style.ColorBlack,
		style.Color{R: 0.706, G: 0.325, B: 0.035, A: 1.0},
		style.ColorWhite,
		true,
		47,
		style.AlphabeticalSortPolicy(),
	)
)

var gcpResourceTimelineTypes = map[string]*pb.TimelineType{
	"forwardingRules":    TimelineTypeGCPForwardingRule,
	"addresses":          TimelineTypeGCPAddress,
	"urlMaps":            TimelineTypeGCPURLMap,
	"targetHttpProxies":  TimelineTypeGCPTargetHTTPProxy,
	"targetHttpsProxies": TimelineTypeGCPTargetHTTPSProxy,
	"targetTcpProxies":   TimelineTypeGCPTargetTCPProxy,
	"targetSslProxies":   TimelineTypeGCPTargetSSLProxy,
	"backendServices":    TimelineTypeGCPBackendService,
	"targetPools":        TimelineTypeGCPTargetPool,
	"instanceGroups":     TimelineTypeGCPInstanceGroup,
	"healthChecks":       TimelineTypeGCPHealthCheck,
	"httpHealthChecks":   TimelineTypeGCPHTTPHealthCheck,
	"firewalls":          TimelineTypeGCPFirewall,
	"securityPolicies":   TimelineTypeGCPSecurityPolicy,
	"sslCertificates":    TimelineTypeGCPSSLCertificate,
}

// GCPResourceTimelineType returns the dedicated timeline type for a known GCP API collection name
// (such as "backendServices"), or TimelineTypeGCPResource when no dedicated type is registered.
func GCPResourceTimelineType(resourceType string) *pb.TimelineType {
	if timelineType, ok := gcpResourceTimelineTypes[resourceType]; ok {
		return timelineType
	}
	return TimelineTypeGCPResource
}
