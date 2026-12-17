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
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khierrors"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
)

// TestExtractL4FlowLog verifies normalization of external and internal Passthrough and Proxy NLB logs.
func TestExtractL4FlowLog(t *testing.T) {
	testCases := []struct {
		desc    string
		rawJSON string
		want    L4FlowLogFieldSet
	}{
		// External Passthrough NLB default log (without optional fields) populates target pool labels, connection tuple, counters, and timestamps.
		{
			desc: "external default flow log",
			rawJSON: `{
				"resource": {
					"type": "loadbalancing.googleapis.com/ExternalNetworkLoadBalancerRule",
					"labels": {
						"region": "us-central1",
						"forwarding_rule_name": "fr-ext-l4",
						"backend_service_name": "bs-ext-l4",
						"backend_group_name": "neg-ext-l4",
						"backend_group_type": "NETWORK_ENDPOINT_GROUP",
						"backend_target_type": "BACKEND_SERVICE",
						"backend_zone": "us-central1-b",
						"target_pool": "tp-ext",
						"primary_target_pool": "tp-primary"
					}
				},
				"jsonPayload": {
					"connection": {
						"clientIp": "198.51.100.10",
						"clientPort": 40356,
						"serverIp": "203.0.113.20",
						"serverPort": 80,
						"protocol": 6
					},
					"startTime": "2026-06-01T12:00:00.100Z",
					"endTime": "2026-06-01T12:00:00.250Z",
					"packetsSent": "4",
					"bytesSent": "4472"
				}
			}`,
			want: L4FlowLogFieldSet{
				ResourceType:       ResourceTypeExternalNetworkLoadBalancerRule,
				Region:             "us-central1",
				ForwardingRuleName: "fr-ext-l4",
				BackendServiceName: "bs-ext-l4",
				BackendGroupName:   "neg-ext-l4",
				BackendGroupType:   "NETWORK_ENDPOINT_GROUP",
				BackendTargetType:  "BACKEND_SERVICE",
				BackendZone:        "us-central1-b",
				TargetPool:         "tp-ext",
				PrimaryTargetPool:  "tp-primary",
				ClientIP:           "198.51.100.10",
				ClientPort:         40356,
				ServerIP:           "203.0.113.20",
				ServerPort:         80,
				Protocol:           6,
				StartTime:          time.Date(2026, 6, 1, 12, 0, 0, 100_000_000, time.UTC),
				EndTime:            time.Date(2026, 6, 1, 12, 0, 0, 250_000_000, time.UTC),
				PacketsSent:        "4",
				BytesSent:          "4472",
			},
		},
		// Internal Passthrough NLB optional log extracts serverInstance, RTT, receive counters, and the unique serverGkeDetails service entry.
		{
			desc: "internal optional flow log",
			rawJSON: `{
				"resource": {
					"type": "loadbalancing.googleapis.com/InternalNetworkLoadBalancerRule",
					"labels": {
						"region": "us-central1",
						"forwarding_rule_name": "fr-int-l4",
						"backend_service_name": "bs-int-l4"
					}
				},
				"jsonPayload": {
					"connection": {
						"clientIp": "10.0.0.10",
						"clientPort": 60012,
						"serverIp": "10.0.0.4",
						"serverPort": 8080,
						"protocol": 17
					},
					"startTime": "not-a-timestamp",
					"packetsReceived": "16",
					"bytesReceived": "1024",
					"rtt": "0.0015s",
					"serverInstance": {
						"vm": "gke-node-a",
						"vmIp": "10.0.0.7",
						"zone": "us-central1-c"
					},
					"serverGkeDetails": {
						"cluster": {"cluster": "cluster-a"},
						"service": [{"serviceNamespace": "app", "service": "svc-int"}]
					}
				}
			}`,
			want: L4FlowLogFieldSet{
				ResourceType:              ResourceTypeInternalNetworkLoadBalancerRule,
				Region:                    "us-central1",
				ForwardingRuleName:        "fr-int-l4",
				BackendServiceName:        "bs-int-l4",
				ClientIP:                  "10.0.0.10",
				ClientPort:                60012,
				ServerIP:                  "10.0.0.4",
				ServerPort:                8080,
				Protocol:                  17,
				PacketsReceived:           "16",
				BytesReceived:             "1024",
				RTT:                       "0.0015s",
				ServerVM:                  "gke-node-a",
				ServerVMIP:                "10.0.0.7",
				ServerVMZone:              "us-central1-c",
				ServerGKEClusterName:      "cluster-a",
				ServerGKEServiceNamespace: "app",
				ServerGKEServiceName:      "svc-int",
			},
		},
		// Ambiguous serverGkeDetails.service with multiple entries leaves service namespace and name empty while keeping the cluster name.
		{
			desc: "multiple serverGkeDetails services are ignored",
			rawJSON: `{
				"resource": {"type": "loadbalancing.googleapis.com/InternalNetworkLoadBalancerRule", "labels": {"region": "us-central1"}},
				"jsonPayload": {
					"serverGkeDetails": {
						"cluster": {"cluster": "cluster-a"},
						"service": [
							{"serviceNamespace": "app", "service": "svc-a"},
							{"serviceNamespace": "app", "service": "svc-b"}
						]
					}
				}
			}`,
			want: L4FlowLogFieldSet{
				ResourceType:         ResourceTypeInternalNetworkLoadBalancerRule,
				Region:               "us-central1",
				ServerGKEClusterName: "cluster-a",
			},
		},
		// Single serverGkeDetails.service entry missing either namespace or name leaves both fields empty.
		{
			desc: "incomplete serverGkeDetails service is ignored",
			rawJSON: `{
				"resource": {"type": "loadbalancing.googleapis.com/ExternalNetworkLoadBalancerRule", "labels": {"region": "us-central1"}},
				"jsonPayload": {
					"serverGkeDetails": {
						"service": [{"serviceNamespace": "app", "service": ""}]
					}
				}
			}`,
			want: L4FlowLogFieldSet{
				ResourceType: ResourceTypeExternalNetworkLoadBalancerRule,
				Region:       "us-central1",
			},
		},
		// Regional internal Proxy NLB log normalizes backend_target_name, backend_name, ZONE backend_scope, target_proxy_name, and server byte counters.
		{
			desc: "regional internal proxy NLB log",
			rawJSON: `{
				"resource": {
					"type": "l4_proxy_rule",
					"labels": {
						"region": "us-central1",
						"load_balancing_scheme": "INTERNAL_MANAGED",
						"forwarding_rule_name": "fr-int-proxy",
						"target_proxy_name": "tp-int-proxy",
						"backend_target_name": "bs-int-proxy",
						"backend_target_type": "BACKEND_SERVICE",
						"backend_name": "sneg-proxy",
						"backend_type": "NETWORK_ENDPOINT_GROUP",
						"backend_scope_type": "ZONE",
						"backend_scope": "us-central1-b"
					}
				},
				"jsonPayload": {
					"connection": {
						"clientIp": "10.100.0.10",
						"clientPort": 54556,
						"serverIp": "10.100.0.9",
						"serverPort": 80,
						"protocol": 6
					},
					"startTime": "2026-06-01T12:00:00.100Z",
					"endTime": "2026-06-01T12:00:00.125Z",
					"serverBytesSent": "873",
					"serverBytesReceived": "221"
				}
			}`,
			want: L4FlowLogFieldSet{
				ResourceType:        ResourceTypeL4ProxyRule,
				Region:              "us-central1",
				LoadBalancingScheme: "INTERNAL_MANAGED",
				ForwardingRuleName:  "fr-int-proxy",
				TargetProxyName:     "tp-int-proxy",
				BackendServiceName:  "bs-int-proxy",
				BackendTargetType:   "BACKEND_SERVICE",
				BackendGroupName:    "sneg-proxy",
				BackendGroupType:    "NETWORK_ENDPOINT_GROUP",
				BackendZone:         "us-central1-b",
				ClientIP:            "10.100.0.10",
				ClientPort:          54556,
				ServerIP:            "10.100.0.9",
				ServerPort:          80,
				Protocol:            6,
				StartTime:           time.Date(2026, 6, 1, 12, 0, 0, 100_000_000, time.UTC),
				EndTime:             time.Date(2026, 6, 1, 12, 0, 0, 125_000_000, time.UTC),
				BytesSent:           "873",
				BytesReceived:       "221",
			},
		},
		// Global external Proxy NLB log preserves region "global" and leaves BackendZone empty when backend_scope_type is not ZONE.
		{
			desc: "global external proxy NLB log with non-zone scope",
			rawJSON: `{
				"resource": {
					"type": "l4_proxy_rule",
					"labels": {
						"region": "global",
						"load_balancing_scheme": "EXTERNAL_MANAGED",
						"forwarding_rule_name": "fr-ext-proxy",
						"backend_scope_type": "REGION",
						"backend_scope": "us-central1"
					}
				},
				"jsonPayload": {
					"connection": {
						"clientIp": "198.51.100.20",
						"clientPort": 39684,
						"serverIp": "203.0.113.40",
						"serverPort": 80,
						"protocol": 6
					}
				}
			}`,
			want: L4FlowLogFieldSet{
				ResourceType:        ResourceTypeL4ProxyRule,
				Region:              "global",
				LoadBalancingScheme: "EXTERNAL_MANAGED",
				ForwardingRuleName:  "fr-ext-proxy",
				ClientIP:            "198.51.100.20",
				ClientPort:          39684,
				ServerIP:            "203.0.113.40",
				ServerPort:          80,
				Protocol:            6,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			reader := readerFromJSON(t, tc.rawJSON)
			got, err := ExtractL4FlowLog(reader)
			if err != nil {
				t.Fatalf("ExtractL4FlowLog() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ExtractL4FlowLog() diff (-want +got):\n%s", diff)
			}
		})
	}
}

// TestExtractL4FlowLog_ReturnsCachedValue verifies that a previously cached L4FlowLogFieldSet is returned without re-reading the underlying node.
func TestExtractL4FlowLog_ReturnsCachedValue(t *testing.T) {
	want := L4FlowLogFieldSet{ForwardingRuleName: "cached-fr", Protocol: 6}
	reader := readerFromJSON(t, `{}`)
	structured.SetCache(reader, l4FlowLogCacheKey, want)

	got, err := ExtractL4FlowLog(reader)
	if err != nil {
		t.Fatalf("ExtractL4FlowLog() unexpected error: %v", err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ExtractL4FlowLog() diff (-want +got):\n%s", diff)
	}
}

// TestExtractL4FlowLog_Errors verifies that missing or unsupported resource.type values return an error.
func TestExtractL4FlowLog_Errors(t *testing.T) {
	testCases := []struct {
		desc       string
		rawJSON    string
		wantTarget error
	}{
		// Missing resource.type returns a field-read error.
		{desc: "missing resource type", rawJSON: `{"jsonPayload": {}}`},
		// Non-L4 resource.type returns ErrInvalidInput.
		{desc: "unsupported resource type", rawJSON: `{"resource": {"type": "http_load_balancer"}}`, wantTarget: khierrors.ErrInvalidInput},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			_, err := ExtractL4FlowLog(readerFromJSON(t, tc.rawJSON))
			if err == nil {
				t.Fatalf("ExtractL4FlowLog() = nil error, want error")
			}
			if tc.wantTarget != nil && !errors.Is(err, tc.wantTarget) {
				t.Fatalf("ExtractL4FlowLog() error = %v, want %v", err, tc.wantTarget)
			}
		})
	}
}

// TestExtractL4FlowLog_MockShortCircuit returns a mocked fieldset directly without inspecting the underlying node.
func TestExtractL4FlowLog_MockShortCircuit(t *testing.T) {
	want := L4FlowLogFieldSet{ForwardingRuleName: "mock-fr", Protocol: 6}
	reader := structured.NewNodeReader(structured.NewMockNode(want))
	got, err := ExtractL4FlowLog(reader)
	if err != nil {
		t.Fatalf("ExtractL4FlowLog() unexpected error: %v", err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ExtractL4FlowLog() diff (-want +got):\n%s", diff)
	}
}

// TestL4ProtocolName verifies IANA protocol number formatting across common protocols, unknown positive numbers, and non-positive values.
func TestL4ProtocolName(t *testing.T) {
	testCases := []struct {
		desc     string
		protocol int
		want     string
	}{
		// TCP (6) maps to lowercase "tcp".
		{desc: "tcp", protocol: 6, want: "tcp"},
		// UDP (17) maps to lowercase "udp".
		{desc: "udp", protocol: 17, want: "udp"},
		// ICMP (1) maps to lowercase "icmp".
		{desc: "icmp", protocol: 1, want: "icmp"},
		// ICMPv6 (58) maps to lowercase "icmpv6".
		{desc: "icmpv6", protocol: 58, want: "icmpv6"},
		// Other positive numbers format as decimal strings.
		{desc: "sctp decimal", protocol: 132, want: "132"},
		// Zero (omitted) returns empty string.
		{desc: "zero", protocol: 0, want: ""},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := (L4FlowLogFieldSet{Protocol: tc.protocol}).ProtocolName(); got != tc.want {
				t.Errorf("ProtocolName() = %q, want %q", got, tc.want)
			}
		})
	}
}
