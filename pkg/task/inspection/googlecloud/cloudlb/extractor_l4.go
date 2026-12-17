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
	"strconv"
	"strings"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khierrors"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
)

const (
	// ResourceTypeExternalNetworkLoadBalancerRule is the Cloud Logging monitored resource type for regional external Passthrough Network Load Balancers.
	ResourceTypeExternalNetworkLoadBalancerRule = "loadbalancing.googleapis.com/ExternalNetworkLoadBalancerRule"

	// ResourceTypeInternalNetworkLoadBalancerRule is the Cloud Logging monitored resource type for regional internal Passthrough Network Load Balancers.
	ResourceTypeInternalNetworkLoadBalancerRule = "loadbalancing.googleapis.com/InternalNetworkLoadBalancerRule"

	// ResourceTypeL4ProxyRule is the Cloud Logging monitored resource type for global and regional Proxy Network Load Balancers.
	ResourceTypeL4ProxyRule = "l4_proxy_rule"
)

const (
	backendScopeTypeZone = "ZONE"
	internalSchemePrefix = "INTERNAL"
)

var (
	pathL4BackendGroupName    = structured.CompileFieldPath("resource.labels.backend_group_name")
	pathL4BackendGroupType    = structured.CompileFieldPath("resource.labels.backend_group_type")
	pathL4BackendTargetType   = structured.CompileFieldPath("resource.labels.backend_target_type")
	pathL4BackendZone         = structured.CompileFieldPath("resource.labels.backend_zone")
	pathL4BackendScope        = structured.CompileFieldPath("resource.labels.backend_scope")
	pathL4BackendScopeType    = structured.CompileFieldPath("resource.labels.backend_scope_type")
	pathL4LoadBalancingScheme = structured.CompileFieldPath("resource.labels.load_balancing_scheme")
	pathL4TargetPool          = structured.CompileFieldPath("resource.labels.target_pool")
	pathL4PrimaryTargetPool   = structured.CompileFieldPath("resource.labels.primary_target_pool")
	pathL4ClientIP            = structured.CompileFieldPath("jsonPayload.connection.clientIp")
	pathL4ClientPort          = structured.CompileFieldPath("jsonPayload.connection.clientPort")
	pathL4ServerIP            = structured.CompileFieldPath("jsonPayload.connection.serverIp")
	pathL4ServerPort          = structured.CompileFieldPath("jsonPayload.connection.serverPort")
	pathL4Protocol            = structured.CompileFieldPath("jsonPayload.connection.protocol")
	pathL4StartTime           = structured.CompileFieldPath("jsonPayload.startTime")
	pathL4EndTime             = structured.CompileFieldPath("jsonPayload.endTime")
	pathL4PacketsSent         = structured.CompileFieldPath("jsonPayload.packetsSent")
	pathL4PacketsReceived     = structured.CompileFieldPath("jsonPayload.packetsReceived")
	pathL4BytesSent           = structured.CompileFieldPath("jsonPayload.bytesSent")
	pathL4BytesReceived       = structured.CompileFieldPath("jsonPayload.bytesReceived")
	pathL4ServerBytesSent     = structured.CompileFieldPath("jsonPayload.serverBytesSent")
	pathL4ServerBytesReceived = structured.CompileFieldPath("jsonPayload.serverBytesReceived")
	pathL4RTT                 = structured.CompileFieldPath("jsonPayload.rtt")
	pathL4ServerVM            = structured.CompileFieldPath("jsonPayload.serverInstance.vm")
	pathL4ServerVMIP          = structured.CompileFieldPath("jsonPayload.serverInstance.vmIp")
	pathL4ServerVMZone        = structured.CompileFieldPath("jsonPayload.serverInstance.zone")
	pathL4ServerGKECluster    = structured.CompileFieldPath("jsonPayload.serverGkeDetails.cluster.cluster")
	pathL4ServerGKEServices   = structured.CompileFieldPath("jsonPayload.serverGkeDetails.service")
	pathL4GKEServiceNamespace = structured.CompileFieldPath("serviceNamespace")
	pathL4GKEServiceName      = structured.CompileFieldPath("service")

	// l4FlowLogCacheKey caches extracted L4 fields because the ingester, grouper, and mapper read the same log.
	l4FlowLogCacheKey = structured.NewCacheKey[L4FlowLogFieldSet]()
)

// L4FlowLogFieldSet holds normalized fields extracted from a Cloud Load Balancing L4 Passthrough flow or Proxy connection log entry.
type L4FlowLogFieldSet struct {
	// ResourceType is the Cloud Logging resource.type value for Passthrough or Proxy Network Load Balancers.
	ResourceType string
	// Region is the GCP region of the forwarding rule, or "global" for global Proxy Network Load Balancers.
	Region string
	// LoadBalancingScheme is the load_balancing_scheme label (such as EXTERNAL_MANAGED or INTERNAL_MANAGED) emitted by l4_proxy_rule logs.
	LoadBalancingScheme string
	// ForwardingRuleName is the short name of the Compute Engine forwarding rule.
	ForwardingRuleName string
	// TargetProxyName is the short name of the Compute Engine target TCP/SSL proxy emitted by l4_proxy_rule logs.
	TargetProxyName string
	// BackendServiceName is the backend service short name (backend_service_name for Passthrough, backend_target_name for l4_proxy_rule).
	BackendServiceName string
	// BackendGroupName is the backend group short name (backend_group_name for Passthrough, backend_name for l4_proxy_rule).
	BackendGroupName string
	// BackendGroupType is the backend group type label (backend_group_type for Passthrough, backend_type for l4_proxy_rule).
	BackendGroupType string
	// BackendTargetType is the backend target type label when emitted.
	BackendTargetType string
	// BackendZone is the backend zone (backend_zone for Passthrough, or backend_scope for l4_proxy_rule when backend_scope_type is ZONE).
	BackendZone string
	// TargetPool is the target pool label emitted by external Passthrough NLB logs when present.
	TargetPool string
	// PrimaryTargetPool is the primary target pool label emitted by external Passthrough NLB logs when present.
	PrimaryTargetPool string
	// ClientIP is the flow source IP address from jsonPayload.connection.clientIp.
	ClientIP string
	// ClientPort is the flow source port from jsonPayload.connection.clientPort.
	ClientPort int
	// ServerIP is the load balancer VIP from jsonPayload.connection.serverIp (not the backend Node or Pod IP).
	ServerIP string
	// ServerPort is the load balancer destination port from jsonPayload.connection.serverPort.
	ServerPort int
	// Protocol is the IANA IP protocol number from jsonPayload.connection.protocol (for example 6 for TCP).
	Protocol int
	// StartTime is the parsed flow start timestamp from jsonPayload.startTime, or zero when absent or invalid.
	StartTime time.Time
	// EndTime is the parsed flow end timestamp from jsonPayload.endTime, or zero when absent or invalid.
	EndTime time.Time
	// PacketsSent is the stringified packet count sent from server to client when emitted.
	PacketsSent string
	// PacketsReceived is the stringified packet count received by the server when emitted.
	PacketsReceived string
	// BytesSent is the stringified byte count sent from server to client (bytesSent for Passthrough, serverBytesSent for l4_proxy_rule).
	BytesSent string
	// BytesReceived is the stringified byte count received by the server (bytesReceived for Passthrough, serverBytesReceived for l4_proxy_rule).
	BytesReceived string
	// RTT is the measured round-trip duration string emitted by internal Passthrough NLB logs when present.
	RTT string
	// ServerVM is the GCE instance name of the ingress Node when INCLUDE_ALL_OPTIONAL is enabled.
	ServerVM string
	// ServerVMIP is the internal IP of the ingress Node when INCLUDE_ALL_OPTIONAL is enabled.
	ServerVMIP string
	// ServerVMZone is the zone of the ingress Node when INCLUDE_ALL_OPTIONAL is enabled.
	ServerVMZone string
	// ServerGKEClusterName is the GKE cluster name from serverGkeDetails.cluster.cluster when optional fields are enabled.
	ServerGKEClusterName string
	// ServerGKEServiceNamespace is the namespace of the unique service entry in serverGkeDetails.service.
	ServerGKEServiceNamespace string
	// ServerGKEServiceName is the name of the unique service entry in serverGkeDetails.service.
	ServerGKEServiceName string
}

// ProtocolName returns the lowercase protocol name for common IANA numbers (tcp, udp, icmp, icmpv6), the decimal number for other positive values, or "".
func (f L4FlowLogFieldSet) ProtocolName() string {
	switch f.Protocol {
	case 6:
		return "tcp"
	case 17:
		return "udp"
	case 1:
		return "icmp"
	case 58:
		return "icmpv6"
	default:
		if f.Protocol <= 0 {
			return ""
		}
		return strconv.Itoa(f.Protocol)
	}
}

// IsProxy reports whether the log entry was emitted by a Proxy Network Load Balancer (l4_proxy_rule).
func (f L4FlowLogFieldSet) IsProxy() bool {
	return f.ResourceType == ResourceTypeL4ProxyRule
}

// TimelineType returns the registered external or internal L4 Passthrough or Proxy TimelineType for the entry.
func (f L4FlowLogFieldSet) TimelineType() *pb.TimelineType {
	if f.IsProxy() {
		if strings.HasPrefix(f.LoadBalancingScheme, internalSchemePrefix) {
			return TimelineTypeInternalL4Proxy
		}
		return TimelineTypeExternalL4Proxy
	}
	if f.ResourceType == ResourceTypeInternalNetworkLoadBalancerRule {
		return TimelineTypeInternalL4Passthrough
	}
	return TimelineTypeExternalL4Passthrough
}

// ExtractL4FlowLog extracts normalized Cloud Load Balancing L4 Passthrough flow or Proxy connection log fields from reader.
func ExtractL4FlowLog(reader *structured.NodeReader) (L4FlowLogFieldSet, error) {
	if mock, ok := structured.GetMock[L4FlowLogFieldSet](reader); ok {
		return mock, nil
	}
	if cached, ok := structured.GetCache(reader, l4FlowLogCacheKey); ok {
		return cached, nil
	}

	resourceType, err := reader.ReadString(pathL7ResourceType)
	if err != nil {
		return L4FlowLogFieldSet{}, err
	}
	switch resourceType {
	case ResourceTypeExternalNetworkLoadBalancerRule, ResourceTypeInternalNetworkLoadBalancerRule, ResourceTypeL4ProxyRule:
	default:
		return L4FlowLogFieldSet{}, fmt.Errorf("unsupported Cloud LB L4 resource.type %q: %w", resourceType, khierrors.ErrInvalidInput)
	}

	result := L4FlowLogFieldSet{
		ResourceType:       resourceType,
		Region:             strings.TrimSpace(reader.ReadStringOrDefault(pathL7Region, "")),
		ForwardingRuleName: strings.TrimSpace(reader.ReadStringOrDefault(pathL7ForwardingRuleName, "")),
		BackendTargetType:  strings.TrimSpace(reader.ReadStringOrDefault(pathL4BackendTargetType, "")),
		ClientIP:           strings.TrimSpace(reader.ReadStringOrDefault(pathL4ClientIP, "")),
		ClientPort:         reader.ReadIntOrDefault(pathL4ClientPort, 0),
		ServerIP:           strings.TrimSpace(reader.ReadStringOrDefault(pathL4ServerIP, "")),
		ServerPort:         reader.ReadIntOrDefault(pathL4ServerPort, 0),
		Protocol:           reader.ReadIntOrDefault(pathL4Protocol, 0),
		StartTime:          parseRFC3339OrZero(reader.ReadStringOrDefault(pathL4StartTime, "")),
		EndTime:            parseRFC3339OrZero(reader.ReadStringOrDefault(pathL4EndTime, "")),
	}
	if resourceType == ResourceTypeL4ProxyRule {
		populateL4ProxyFields(reader, &result)
	} else {
		populateL4PassthroughFields(reader, &result)
	}
	structured.SetCache(reader, l4FlowLogCacheKey, result)
	return result, nil
}

func populateL4PassthroughFields(reader *structured.NodeReader, result *L4FlowLogFieldSet) {
	clusterName, svcNS, svcName := extractL4ServerGKEDetails(reader)
	result.BackendServiceName = strings.TrimSpace(reader.ReadStringOrDefault(pathL7BackendServiceName, ""))
	result.BackendGroupName = strings.TrimSpace(reader.ReadStringOrDefault(pathL4BackendGroupName, ""))
	result.BackendGroupType = strings.TrimSpace(reader.ReadStringOrDefault(pathL4BackendGroupType, ""))
	result.BackendZone = strings.TrimSpace(reader.ReadStringOrDefault(pathL4BackendZone, ""))
	result.TargetPool = strings.TrimSpace(reader.ReadStringOrDefault(pathL4TargetPool, ""))
	result.PrimaryTargetPool = strings.TrimSpace(reader.ReadStringOrDefault(pathL4PrimaryTargetPool, ""))
	result.PacketsSent = strings.TrimSpace(reader.ReadStringOrDefault(pathL4PacketsSent, ""))
	result.PacketsReceived = strings.TrimSpace(reader.ReadStringOrDefault(pathL4PacketsReceived, ""))
	result.BytesSent = strings.TrimSpace(reader.ReadStringOrDefault(pathL4BytesSent, ""))
	result.BytesReceived = strings.TrimSpace(reader.ReadStringOrDefault(pathL4BytesReceived, ""))
	result.RTT = strings.TrimSpace(reader.ReadStringOrDefault(pathL4RTT, ""))
	result.ServerVM = strings.TrimSpace(reader.ReadStringOrDefault(pathL4ServerVM, ""))
	result.ServerVMIP = strings.TrimSpace(reader.ReadStringOrDefault(pathL4ServerVMIP, ""))
	result.ServerVMZone = strings.TrimSpace(reader.ReadStringOrDefault(pathL4ServerVMZone, ""))
	result.ServerGKEClusterName = clusterName
	result.ServerGKEServiceNamespace = svcNS
	result.ServerGKEServiceName = svcName
}

func populateL4ProxyFields(reader *structured.NodeReader, result *L4FlowLogFieldSet) {
	result.LoadBalancingScheme = strings.TrimSpace(reader.ReadStringOrDefault(pathL4LoadBalancingScheme, ""))
	result.TargetProxyName = strings.TrimSpace(reader.ReadStringOrDefault(pathL7TargetProxyName, ""))
	result.BackendServiceName = strings.TrimSpace(reader.ReadStringOrDefault(pathL7BackendTargetName, ""))
	result.BackendGroupName = strings.TrimSpace(reader.ReadStringOrDefault(pathL7BackendName, ""))
	result.BackendGroupType = strings.TrimSpace(reader.ReadStringOrDefault(pathL7BackendType, ""))
	if strings.TrimSpace(reader.ReadStringOrDefault(pathL4BackendScopeType, "")) == backendScopeTypeZone {
		result.BackendZone = strings.TrimSpace(reader.ReadStringOrDefault(pathL4BackendScope, ""))
	}
	result.BytesSent = strings.TrimSpace(reader.ReadStringOrDefault(pathL4ServerBytesSent, ""))
	result.BytesReceived = strings.TrimSpace(reader.ReadStringOrDefault(pathL4ServerBytesReceived, ""))
}

func extractL4ServerGKEDetails(reader *structured.NodeReader) (string, string, string) {
	clusterName := strings.TrimSpace(reader.ReadStringOrDefault(pathL4ServerGKECluster, ""))
	servicesReader, err := reader.GetReader(pathL4ServerGKEServices)
	if err != nil {
		return clusterName, "", ""
	}
	var svcNS, svcName string
	seen := 0
	for _, child := range servicesReader.Children() {
		seen++
		if seen > 1 {
			return clusterName, "", ""
		}
		svcNS = strings.TrimSpace(child.ReadStringOrDefault(pathL4GKEServiceNamespace, ""))
		svcName = strings.TrimSpace(child.ReadStringOrDefault(pathL4GKEServiceName, ""))
	}
	if svcNS == "" || svcName == "" {
		return clusterName, "", ""
	}
	return clusterName, svcNS, svcName
}

func parseRFC3339OrZero(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		return time.Time{}
	}
	return parsed
}
