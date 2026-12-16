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

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khierrors"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
)

func readerFromJSON(t *testing.T, raw string) *structured.NodeReader {
	t.Helper()
	node, err := structured.FromYAML(raw)
	if err != nil {
		t.Fatalf("structured.FromYAML() failed: %v", err)
	}
	return structured.NewNodeReader(node)
}

// TestExtractL7AccessLog verifies normalization of global, regional external, and internal L7 ALB log payloads including host-port stripping.
func TestExtractL7AccessLog(t *testing.T) {
	testCases := []struct {
		desc         string
		rawJSON      string
		want         L7AccessLogFieldSet
		wantRegional bool
	}{
		// Global external ALB log assigns global scope, extracts statusDetails, and preserves bare IPv4 addresses.
		{
			desc: "global http_load_balancer",
			rawJSON: `{
				"resource": {
					"type": "http_load_balancer",
					"labels": {
						"zone": "global",
						"forwarding_rule_name": "fr-global",
						"url_map_name": "um-global",
						"target_proxy_name": "tp-global",
						"backend_service_name": "bs-global"
					}
				},
				"httpRequest": {
					"requestMethod": "GET",
					"requestUrl": "http://198.51.100.10/ok",
					"status": 200,
					"remoteIp": "203.0.113.5",
					"serverIp": "10.0.1.12",
					"latency": "0.006300s"
				},
				"jsonPayload": {
					"statusDetails": "response_sent_by_backend"
				}
			}`,
			want: L7AccessLogFieldSet{
				ResourceType:       ResourceTypeHTTPLoadBalancer,
				Scope:              GlobalResourceScope,
				ForwardingRuleName: "fr-global",
				URLMapName:         "um-global",
				TargetProxyName:    "tp-global",
				BackendServiceName: "bs-global",
				StatusDetails:      "response_sent_by_backend",
				Method:             "GET",
				RequestURL:         "http://198.51.100.10/ok",
				Status:             200,
				RemoteIP:           "203.0.113.5",
				ServerIP:           "10.0.1.12",
				Latency:            "0.006300s",
			},
		},
		// Global ALB log assigns global scope even when the zone label is omitted.
		{
			desc: "global http_load_balancer missing zone defaults to global",
			rawJSON: `{
				"resource": {"type": "http_load_balancer", "labels": {"forwarding_rule_name": "fr-global"}},
				"httpRequest": {"requestMethod": "POST", "status": 502}
			}`,
			want: L7AccessLogFieldSet{
				ResourceType:       ResourceTypeHTTPLoadBalancer,
				Scope:              GlobalResourceScope,
				ForwardingRuleName: "fr-global",
				Method:             "POST",
				Status:             502,
			},
		},
		// Regional external ALB log uses region scope, extracts proxyStatus and backend labels, and strips IPv4 and IPv6 ports.
		{
			desc: "regional external ALB with port suffixes",
			rawJSON: `{
				"resource": {
					"type": "http_external_regional_lb_rule",
					"labels": {
						"region": "us-central1",
						"forwarding_rule_name": "fr-reg",
						"url_map_name": "um-reg",
						"target_proxy_name": "tp-reg",
						"backend_name": "neg-reg",
						"backend_target_name": "bs-reg",
						"backend_type": "NETWORK_ENDPOINT_GROUP"
					}
				},
				"httpRequest": {
					"requestMethod": "GET",
					"requestUrl": "http://198.51.100.20/api",
					"status": 500,
					"remoteIp": "[2001:db8::1]:54321",
					"serverIp": "10.0.2.8:8080",
					"latency": "0.120s"
				},
				"jsonPayload": {
					"proxyStatus": "error=\"http_request_error\""
				}
			}`,
			want: L7AccessLogFieldSet{
				ResourceType:       ResourceTypeHTTPExternalRegionalLBRule,
				Scope:              "us-central1",
				ForwardingRuleName: "fr-reg",
				URLMapName:         "um-reg",
				TargetProxyName:    "tp-reg",
				BackendName:        "neg-reg",
				BackendTargetName:  "bs-reg",
				BackendType:        "NETWORK_ENDPOINT_GROUP",
				ProxyStatus:        `error="http_request_error"`,
				Method:             "GET",
				RequestURL:         "http://198.51.100.20/api",
				Status:             500,
				RemoteIP:           "2001:db8::1",
				ServerIP:           "10.0.2.8",
				Latency:            "0.120s",
			},
			wantRegional: true,
		},
		// Regional internal ALB log strips brackets from portless IPv6 addresses and handles empty backend_name during zero-backend 503.
		{
			desc: "regional internal ALB zero-backend",
			rawJSON: `{
				"resource": {
					"type": "internal_http_lb_rule",
					"labels": {
						"region": "europe-west1",
						"forwarding_rule_name": "fr-int",
						"backend_name": "",
						"backend_target_name": "bs-zero",
						"backend_type": "UNKNOWN"
					}
				},
				"httpRequest": {
					"requestMethod": "GET",
					"requestUrl": "http://10.10.0.5/zero",
					"status": 503,
					"remoteIp": "[2001:db8::2]",
					"serverIp": ""
				}
			}`,
			want: L7AccessLogFieldSet{
				ResourceType:       ResourceTypeInternalHTTPLBRule,
				Scope:              "europe-west1",
				ForwardingRuleName: "fr-int",
				BackendTargetName:  "bs-zero",
				BackendType:        "UNKNOWN",
				Method:             "GET",
				RequestURL:         "http://10.10.0.5/zero",
				Status:             503,
				RemoteIP:           "2001:db8::2",
			},
			wantRegional: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			got, err := ExtractL7AccessLog(readerFromJSON(t, tc.rawJSON))
			if err != nil {
				t.Fatalf("ExtractL7AccessLog() failed: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ExtractL7AccessLog() diff (-want +got):\n%s", diff)
			}
			if got.IsRegional() != tc.wantRegional {
				t.Errorf("IsRegional() = %v, want %v", got.IsRegional(), tc.wantRegional)
			}
		})
	}
}

// TestExtractL7AccessLog_MockShortCircuit returns a mocked fieldset directly without inspecting the underlying node.
func TestExtractL7AccessLog_MockShortCircuit(t *testing.T) {
	want := L7AccessLogFieldSet{ResourceType: ResourceTypeHTTPLoadBalancer, Scope: GlobalResourceScope, Status: 204}
	reader := structured.NewNodeReader(structured.NewMockNode(want))

	got, err := ExtractL7AccessLog(reader)

	if err != nil {
		t.Fatalf("ExtractL7AccessLog() failed: %v", err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ExtractL7AccessLog() diff (-want +got):\n%s", diff)
	}
}

// TestExtractL7AccessLog_UnsupportedResourceType rejects non-L7 load balancer resource types with ErrInvalidInput.
func TestExtractL7AccessLog_UnsupportedResourceType(t *testing.T) {
	_, err := ExtractL7AccessLog(readerFromJSON(t, `{"resource":{"type":"l4_proxy_rule"}}`))
	if !errors.Is(err, khierrors.ErrInvalidInput) {
		t.Errorf("ExtractL7AccessLog() err = %v, want ErrInvalidInput", err)
	}
}

// TestExtractL7AccessLog_MissingResourceType returns an error when resource.type is absent from the log entry.
func TestExtractL7AccessLog_MissingResourceType(t *testing.T) {
	if _, err := ExtractL7AccessLog(readerFromJSON(t, `{}`)); err == nil {
		t.Error("ExtractL7AccessLog() succeeded for empty JSON, want error")
	}
}
