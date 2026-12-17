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
	"fmt"
	"net"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khierrors"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
)

const (
	// ResourceTypeHTTPLoadBalancer is the Cloud Logging monitored resource type for global external Application Load Balancers.
	ResourceTypeHTTPLoadBalancer = "http_load_balancer"

	// ResourceTypeHTTPExternalRegionalLBRule is the Cloud Logging monitored resource type for regional external Application Load Balancers.
	ResourceTypeHTTPExternalRegionalLBRule = "http_external_regional_lb_rule"

	// ResourceTypeInternalHTTPLBRule is the Cloud Logging monitored resource type for regional internal Application Load Balancers.
	ResourceTypeInternalHTTPLBRule = "internal_http_lb_rule"
)

var (
	pathL7ResourceType       = structured.CompileFieldPath("resource.type")
	pathL7Region             = structured.CompileFieldPath("resource.labels.region")
	pathL7ForwardingRuleName = structured.CompileFieldPath("resource.labels.forwarding_rule_name")
	pathL7URLMapName         = structured.CompileFieldPath("resource.labels.url_map_name")
	pathL7TargetProxyName    = structured.CompileFieldPath("resource.labels.target_proxy_name")
	pathL7BackendServiceName = structured.CompileFieldPath("resource.labels.backend_service_name")
	pathL7BackendName        = structured.CompileFieldPath("resource.labels.backend_name")
	pathL7BackendTargetName  = structured.CompileFieldPath("resource.labels.backend_target_name")
	pathL7BackendType        = structured.CompileFieldPath("resource.labels.backend_type")
	pathL7StatusDetails      = structured.CompileFieldPath("jsonPayload.statusDetails")
	pathL7ProxyStatus        = structured.CompileFieldPath("jsonPayload.proxyStatus")
)

// L7AccessLogFieldSet holds normalized fields extracted from a Cloud Load Balancing L7 access log entry.
type L7AccessLogFieldSet struct {
	// ResourceType is the Cloud Logging resource.type value (http_load_balancer, http_external_regional_lb_rule, or internal_http_lb_rule).
	ResourceType string
	// Scope is "global" for global Application Load Balancers or the GCP region for regional and internal Application Load Balancers.
	Scope string
	// ForwardingRuleName is the short name of the Compute Engine forwarding rule that received the request.
	ForwardingRuleName string
	// URLMapName is the short name of the Compute Engine URL map that routed the request.
	URLMapName string
	// TargetProxyName is the short name of the Compute Engine target HTTP(S) proxy that terminated the request.
	TargetProxyName string
	// BackendServiceName is the backend_service_name label emitted by global http_load_balancer logs.
	BackendServiceName string
	// BackendName is the backend_name label (such as a NEG short name) emitted by regional and internal L7 logs.
	BackendName string
	// BackendTargetName is the backend_target_name label (such as a BackendService short name) emitted by regional and internal L7 logs.
	BackendTargetName string
	// BackendType is the backend_type label (such as NETWORK_ENDPOINT_GROUP or UNKNOWN) emitted by regional and internal L7 logs.
	BackendType string
	// StatusDetails is the jsonPayload.statusDetails reason string emitted by global L7 logs.
	StatusDetails string
	// ProxyStatus is the jsonPayload.proxyStatus diagnostic string emitted by regional L7 logs when present.
	ProxyStatus string
	// Method is the HTTP request method.
	Method string
	// RequestURL is the requested HTTP URL.
	RequestURL string
	// Status is the HTTP response status code.
	Status int
	// RemoteIP is the client IP address with any trailing port stripped.
	RemoteIP string
	// ServerIP is the selected backend IP address (Pod IP for NEGs, Node IP for instance groups) with any trailing port stripped.
	ServerIP string
	// Latency is the formatted request processing latency from httpRequest.latency.
	Latency string
}

// IsRegional reports whether the access log was emitted by a regional external or internal Application Load Balancer.
func (f L7AccessLogFieldSet) IsRegional() bool {
	return f.ResourceType == ResourceTypeHTTPExternalRegionalLBRule || f.ResourceType == ResourceTypeInternalHTTPLBRule
}

// TimelineType returns TimelineTypeInternalL7 for internal Application Load Balancers and TimelineTypeExternalL7 otherwise.
func (f L7AccessLogFieldSet) TimelineType() *pb.TimelineType {
	if f.ResourceType == ResourceTypeInternalHTTPLBRule {
		return TimelineTypeInternalL7
	}
	return TimelineTypeExternalL7
}

// ExtractL7AccessLog extracts normalized Cloud Load Balancing L7 access log fields from reader.
func ExtractL7AccessLog(reader *structured.NodeReader) (L7AccessLogFieldSet, error) {
	if mock, ok := structured.GetMock[L7AccessLogFieldSet](reader); ok {
		return mock, nil
	}

	resourceType, err := reader.ReadString(pathL7ResourceType)
	if err != nil {
		return L7AccessLogFieldSet{}, err
	}

	var scope string
	switch resourceType {
	case ResourceTypeHTTPLoadBalancer:
		scope = GlobalResourceScope
	case ResourceTypeHTTPExternalRegionalLBRule, ResourceTypeInternalHTTPLBRule:
		scope = strings.TrimSpace(reader.ReadStringOrDefault(pathL7Region, ""))
	default:
		return L7AccessLogFieldSet{}, fmt.Errorf("unsupported Cloud LB L7 resource.type %q: %w", resourceType, khierrors.ErrInvalidInput)
	}

	httpLog, err := gcpcommon.ExtractGCPAccessLog(reader)
	if err != nil {
		return L7AccessLogFieldSet{}, err
	}

	return L7AccessLogFieldSet{
		ResourceType:       resourceType,
		Scope:              scope,
		ForwardingRuleName: strings.TrimSpace(reader.ReadStringOrDefault(pathL7ForwardingRuleName, "")),
		URLMapName:         strings.TrimSpace(reader.ReadStringOrDefault(pathL7URLMapName, "")),
		TargetProxyName:    strings.TrimSpace(reader.ReadStringOrDefault(pathL7TargetProxyName, "")),
		BackendServiceName: strings.TrimSpace(reader.ReadStringOrDefault(pathL7BackendServiceName, "")),
		BackendName:        strings.TrimSpace(reader.ReadStringOrDefault(pathL7BackendName, "")),
		BackendTargetName:  strings.TrimSpace(reader.ReadStringOrDefault(pathL7BackendTargetName, "")),
		BackendType:        strings.TrimSpace(reader.ReadStringOrDefault(pathL7BackendType, "")),
		StatusDetails:      strings.TrimSpace(reader.ReadStringOrDefault(pathL7StatusDetails, "")),
		ProxyStatus:        strings.TrimSpace(reader.ReadStringOrDefault(pathL7ProxyStatus, "")),
		Method:             httpLog.Method,
		RequestURL:         httpLog.RequestURL,
		Status:             httpLog.Status,
		RemoteIP:           stripHostPort(httpLog.RemoteIP),
		ServerIP:           stripHostPort(httpLog.ServerIP),
		Latency:            strings.TrimSpace(httpLog.Latency),
	}, nil
}

// stripHostPort removes a trailing ":port" suffix (and surrounding brackets on portless IPv6 literals) from IP endpoints emitted by regional L7 logs.
func stripHostPort(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		return host
	}
	return strings.Trim(trimmed, "[]")
}
