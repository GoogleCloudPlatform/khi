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

package cloudlb_impl

import (
	"testing"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testchangeset"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

// TestProcessL4FlowLog verifies log type, severity defaulting, protocol/endpoint formatting, tx/rx counters, RTT, ingress node, and proxy backend zone suffix.
func TestProcessL4FlowLog(t *testing.T) {
	ts := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	testCases := []struct {
		desc         string
		entry        cloudlb.L4FlowLogFieldSet
		gcpSeverity  *pb.Severity
		wantSummary  string
		wantSeverity *pb.Severity
	}{
		// Full optional internal NLB log formats protocol, tuple, tx/rx packets+bytes, RTT, ingress VM, and defaults severity to Info.
		{
			desc: "full optional internal flow log",
			entry: cloudlb.L4FlowLogFieldSet{
				Protocol:        6,
				ClientIP:        "10.0.0.10",
				ClientPort:      60012,
				ServerIP:        "10.0.0.4",
				ServerPort:      80,
				PacketsSent:     "4",
				BytesSent:       "4472",
				PacketsReceived: "16",
				BytesReceived:   "1024",
				RTT:             "0.0015s",
				ServerVM:        "gke-node-a",
			},
			gcpSeverity:  inspectioncore.SeverityUnknown,
			wantSummary:  "TCP 10.0.0.10:60012 -> 10.0.0.4:80 (tx=4p/4472B, rx=16p/1024B, rtt=1.5ms) via gke-node-a",
			wantSeverity: inspectioncore.SeverityInfo,
		},
		// Default log with packets-only tx and bytes-only rx omits empty halves and preserves explicit GCP severity.
		{
			desc: "partial counters and explicit severity",
			entry: cloudlb.L4FlowLogFieldSet{
				Protocol:      17,
				ClientIP:      "2001:db8::1",
				ClientPort:    53000,
				ServerIP:      "2001:db8::2",
				ServerPort:    53,
				PacketsSent:   "8",
				BytesReceived: "512",
			},
			gcpSeverity:  inspectioncore.SeverityWarning,
			wantSummary:  "UDP [2001:db8::1]:53000 -> [2001:db8::2]:53 (tx=8p, rx=512B)",
			wantSeverity: inspectioncore.SeverityWarning,
		},
		// Missing IPs, zero ports, zero protocol, and empty counters omit protocol and stats and render unknown hosts.
		{
			desc:         "minimal missing fields",
			entry:        cloudlb.L4FlowLogFieldSet{},
			gcpSeverity:  nil,
			wantSummary:  "unknown -> unknown",
			wantSeverity: inspectioncore.SeverityInfo,
		},
		// Proxy NLB log formats byte-only tx/rx counters and appends the backend zone suffix.
		{
			desc: "proxy NLB log includes backend zone",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:  cloudlb.ResourceTypeL4ProxyRule,
				Protocol:      6,
				ClientIP:      "10.100.0.10",
				ClientPort:    54556,
				ServerIP:      "10.100.0.9",
				ServerPort:    80,
				BytesSent:     "873",
				BytesReceived: "221",
				BackendZone:   "us-central1-b",
			},
			gcpSeverity:  inspectioncore.SeverityInfo,
			wantSummary:  "TCP 10.100.0.10:54556 -> 10.100.0.9:80 (tx=873B, rx=221B) in us-central1-b",
			wantSeverity: inspectioncore.SeverityInfo,
		},
		// Passthrough NLB log with BackendZone populated and empty ServerVM does not append the proxy-only zone suffix.
		{
			desc: "passthrough NLB log omits backend zone suffix",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType: cloudlb.ResourceTypeExternalNetworkLoadBalancerRule,
				Protocol:     6,
				ClientIP:     "198.51.100.1",
				ClientPort:   40001,
				ServerIP:     "203.0.113.10",
				ServerPort:   80,
				BackendZone:  "us-central1-b",
			},
			gcpSeverity:  inspectioncore.SeverityInfo,
			wantSummary:  "TCP 198.51.100.1:40001 -> 203.0.113.10:80",
			wantSeverity: inspectioncore.SeverityInfo,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			mocks := []any{ts, tc.entry}
			if tc.gcpSeverity != nil {
				mocks = append(mocks, tc.gcpSeverity)
			}
			cs, err := processL4FlowLog(t.Context(), testlog.NewMockLog(mocks...))
			if err != nil {
				t.Fatalf("processL4FlowLog() failed: %v", err)
			}
			testchangeset.AssertLog(t, cs).
				HasSummary(tc.wantSummary).
				HasLogType(cloudlb.LogTypeCloudLBL4Access).
				HasSeverity(tc.wantSeverity)
		})
	}
}

// TestMapL4FlowLog verifies L4 Passthrough and Proxy timeline attachment, deduplication, and Proxy skipping of Node/DPv2 Pod correlation.
func TestMapL4FlowLog(t *testing.T) {
	logTime := time.Date(2026, 6, 1, 12, 0, 10, 0, time.UTC)
	cluster := k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project", ClusterName: "test-cluster", Location: "us-central1"}
	gwTCP := newGatewayIdentity("app", "gw-tcp")
	svcExt := newServiceIdentity("app", "svc-ext")
	svcInt := newServiceIdentity("app", "svc-int")
	svcTP := newServiceIdentity("app", "svc-tp")
	svcNEG := newServiceIdentity("app", "svc-neg")
	svcGKE := newServiceIdentity("app", "svc-gke")
	svcProxy := newServiceIdentity("app", "svc-proxy")
	nodeA := newNodeIdentity("gke-node-a")
	podLocal := newPodIdentity("app", "echo-local")
	podRemote := newPodIdentity("app", "echo-remote")

	lookup := l4TopologyLookup{
		forwardingRuleToEntry: cloudlb.ResourceIdentityMap{
			"us-central1/fr-ext": svcExt,
			"global/fr-gpx":      newServiceIdentity("app", "svc-proxy"),
		},
		targetProxyToEntry: cloudlb.ResourceIdentityMap{
			"us-central1/tp-gw": gwTCP,
		},
		backendServiceToService: cloudlb.ResourceIdentityMap{
			"us-central1/bs-int": svcInt,
			"global/bs-gpx":      svcProxy,
			"us-central1/bs-gw":  svcProxy,
		},
		targetPoolToService: cloudlb.ResourceIdentityMap{"us-central1/tp-legacy": svcTP, "us-central1/tp-primary": svcTP},
		negToService:        cloudlb.ResourceIdentityMap{"neg-l4": svcNEG, "neg-proxy": svcProxy},
		dpv2Index: buildDPv2IngressPodIndex([]*log.Log{
			mockDPv2IngressLog(logTime.Add(20*time.Millisecond), "ingress", "tcp", "198.51.100.1", 40001, "app", "echo-local"),
			mockDPv2IngressLog(logTime.Add(-5*time.Second+20*time.Millisecond), "ingress", "tcp", "198.51.100.20", 40010, "app", "echo-local"),
			mockDPv2IngressLog(logTime.Add(-20*time.Millisecond), "ingress", "tcp", "10.0.0.4", 40002, "app", "echo-remote"),
			mockDPv2IngressLog(logTime, "ingress", "tcp", "198.51.100.30", 40020, "other", "echo-other"),
		}),
	}

	testCases := []struct {
		desc             string
		entry            cloudlb.L4FlowLogFieldSet
		dpv2Empty        bool
		wantTimelineType *pb.TimelineType
		wantTimelineName string
		wantTargets      []*k8saudit.ResourceIdentity
	}{
		// Default log without optional fields or DPv2 logs attaches only to the resolved Service (never using serverIp VIP as a Node/Pod).
		{
			desc: "default log maps to service only",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeExternalNetworkLoadBalancerRule,
				Region:             "us-central1",
				ForwardingRuleName: "fr-ext",
				ServerIP:           "203.0.113.20",
				Protocol:           6,
			},
			dpv2Empty:        true,
			wantTimelineType: cloudlb.TimelineTypeExternalL4Passthrough,
			wantTimelineName: "service:app/svc-ext",
			wantTargets:      []*k8saudit.ResourceIdentity{svcExt},
		},
		// Optional log uses explicit StartTime/EndTime earlier than logTime with direct DPv2 match to map Service, Ingress Node, and Pod under ext-l4-passthrough.
		{
			desc: "optional log with direct DPv2 maps to service node and pod",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeExternalNetworkLoadBalancerRule,
				Region:             "us-central1",
				ForwardingRuleName: "fr-ext",
				ClientIP:           "198.51.100.20",
				ClientPort:         40010,
				Protocol:           6,
				ServerVM:           "gke-node-a",
				ServerVMIP:         "10.0.0.4",
				StartTime:          logTime.Add(-5 * time.Second),
				EndTime:            logTime.Add(-5*time.Second + 10*time.Millisecond),
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL4Passthrough,
			wantTimelineName: "service:app/svc-ext",
			wantTargets:      []*k8saudit.ResourceIdentity{svcExt, nodeA, podLocal},
		},
		// Optional internal log with 2-hop SNAT maps via backendService and (serverVMIP, clientPort) to the remote Pod.
		{
			desc: "optional internal log with SNAT DPv2 maps to remote pod",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeInternalNetworkLoadBalancerRule,
				Region:             "us-central1",
				BackendServiceName: "bs-int",
				ClientIP:           "10.0.0.99",
				ClientPort:         40002,
				Protocol:           6,
				ServerVM:           "gke-node-a",
				ServerVMIP:         "10.0.0.4",
			},
			wantTimelineType: cloudlb.TimelineTypeInternalL4Passthrough,
			wantTimelineName: "service:app/svc-int",
			wantTargets:      []*k8saudit.ResourceIdentity{svcInt, nodeA, podRemote},
		},
		// External log with target_pool resolves via TargetPoolToServiceInventory.
		{
			desc: "target pool fallback resolves service",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType: cloudlb.ResourceTypeExternalNetworkLoadBalancerRule,
				Region:       "us-central1",
				TargetPool:   "tp-legacy",
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL4Passthrough,
			wantTimelineName: "service:app/svc-tp",
			wantTargets:      []*k8saudit.ResourceIdentity{svcTP},
		},
		// External log with primary_target_pool resolves when target_pool is empty.
		{
			desc: "primary target pool fallback resolves service",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:      cloudlb.ResourceTypeExternalNetworkLoadBalancerRule,
				Region:            "us-central1",
				PrimaryTargetPool: "tp-primary",
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL4Passthrough,
			wantTimelineName: "service:app/svc-tp",
			wantTargets:      []*k8saudit.ResourceIdentity{svcTP},
		},
		// NEG backend_group_name resolves when forwarding rule, backend service, and target pool miss.
		{
			desc: "NEG backend group fallback resolves service",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:     cloudlb.ResourceTypeInternalNetworkLoadBalancerRule,
				Region:           "us-central1",
				BackendGroupName: "neg-l4",
				BackendGroupType: backendTypeNEG,
			},
			wantTimelineType: cloudlb.TimelineTypeInternalL4Passthrough,
			wantTimelineName: "service:app/svc-neg",
			wantTargets:      []*k8saudit.ResourceIdentity{svcNEG},
		},
		// Matching serverGkeDetails service resolves when inventories miss.
		{
			desc: "serverGkeDetails fallback resolves service for matching cluster",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:              cloudlb.ResourceTypeInternalNetworkLoadBalancerRule,
				Region:                    "us-central1",
				ServerGKEClusterName:      "test-cluster",
				ServerGKEServiceNamespace: "app",
				ServerGKEServiceName:      "svc-gke",
			},
			wantTimelineType: cloudlb.TimelineTypeInternalL4Passthrough,
			wantTimelineName: "service:app/svc-gke",
			wantTargets:      []*k8saudit.ResourceIdentity{svcGKE},
		},
		// Mismatched serverGkeDetails cluster is ignored so cross-cluster metadata is never attributed, leaving only the Node with unknown fallback name.
		{
			desc: "mismatched serverGkeDetails cluster ignored and defaults name to unknown",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:              cloudlb.ResourceTypeInternalNetworkLoadBalancerRule,
				Region:                    "us-central1",
				ServerVM:                  "gke-node-a",
				ServerGKEClusterName:      "other-cluster",
				ServerGKEServiceNamespace: "app",
				ServerGKEServiceName:      "svc-gke",
			},
			dpv2Empty:        true,
			wantTimelineType: cloudlb.TimelineTypeInternalL4Passthrough,
			wantTimelineName: "unknown",
			wantTargets:      []*k8saudit.ResourceIdentity{nodeA},
		},
		// Non-NEG backend_group_type skips negToService even when backend_group_name matches a NEG key.
		{
			desc: "non-NEG backend group ignores negToService",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:     cloudlb.ResourceTypeInternalNetworkLoadBalancerRule,
				Region:           "us-central1",
				BackendGroupName: "neg-l4",
				BackendGroupType: "INSTANCE_GROUP",
			},
			wantTimelineName: "unknown",
			wantTargets:      nil,
		},
		// Incomplete serverGkeDetails missing namespace is ignored rather than emitting a namespace-less Service identity.
		{
			desc: "incomplete serverGkeDetails missing namespace is ignored",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:         cloudlb.ResourceTypeInternalNetworkLoadBalancerRule,
				Region:               "us-central1",
				ServerGKEClusterName: "test-cluster",
				ServerGKEServiceName: "svc-gke",
			},
			wantTimelineName: "unknown",
			wantTargets:      nil,
		},
		// Resolved Service namespace filters out a DPv2 Pod candidate in a different namespace sharing the same client tuple.
		{
			desc: "resolved service scopes DPv2 pod lookup to service namespace",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeExternalNetworkLoadBalancerRule,
				Region:             "us-central1",
				ForwardingRuleName: "fr-ext",
				ClientIP:           "198.51.100.30",
				ClientPort:         40020,
				Protocol:           6,
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL4Passthrough,
			wantTimelineName: "service:app/svc-ext",
			wantTargets:      []*k8saudit.ResourceIdentity{svcExt},
		},
		// EndTime 3s before StartTime would put the logTime+20ms DPv2 observation past EndTime+2s unless EndTime collapses to StartTime.
		{
			desc: "inverted endTime collapses to startTime",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType: cloudlb.ResourceTypeExternalNetworkLoadBalancerRule,
				Region:       "us-central1",
				ClientIP:     "198.51.100.1",
				ClientPort:   40001,
				Protocol:     6,
				StartTime:    logTime,
				EndTime:      logTime.Add(-3 * time.Second),
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL4Passthrough,
			wantTimelineName: "unknown",
			wantTargets:      []*k8saudit.ResourceIdentity{podLocal},
		},
		// Global external Proxy NLB deduplicates forwardingRule and backendService resolving to the same Service, and skips Node and DPv2 Pod joins despite a matching client tuple.
		{
			desc: "global external proxy NLB deduplicates service and skips node and pod",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:        cloudlb.ResourceTypeL4ProxyRule,
				Region:              cloudlb.GlobalResourceScope,
				LoadBalancingScheme: "EXTERNAL_MANAGED",
				ForwardingRuleName:  "fr-gpx",
				BackendServiceName:  "bs-gpx",
				ClientIP:            "198.51.100.1",
				ClientPort:          40001,
				Protocol:            6,
				ServerVM:            "gke-node-a",
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL4Proxy,
			wantTimelineName: "service:app/svc-proxy",
			wantTargets:      []*k8saudit.ResourceIdentity{svcProxy},
		},
		// Internal Proxy NLB falls back to standalone NEG mapping and uses int-l4-proxy when forwarding rule and backend service maps miss.
		{
			desc: "internal proxy NLB resolves via standalone NEG fallback",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:        cloudlb.ResourceTypeL4ProxyRule,
				Region:              "us-central1",
				LoadBalancingScheme: "INTERNAL_MANAGED",
				BackendGroupType:    backendTypeNEG,
				BackendGroupName:    "neg-proxy",
			},
			wantTimelineType: cloudlb.TimelineTypeInternalL4Proxy,
			wantTimelineName: "service:app/svc-proxy",
			wantTargets:      []*k8saudit.ResourceIdentity{svcProxy},
		},
		// Proxy NLB whose target proxy maps to a Gateway and backend service maps to a Service attaches to both timelines named after the Gateway.
		{
			desc: "proxy NLB maps to gateway and service via target proxy",
			entry: cloudlb.L4FlowLogFieldSet{
				ResourceType:        cloudlb.ResourceTypeL4ProxyRule,
				Region:              "us-central1",
				LoadBalancingScheme: "INTERNAL_MANAGED",
				TargetProxyName:     "tp-gw",
				BackendServiceName:  "bs-gw",
			},
			wantTimelineType: cloudlb.TimelineTypeInternalL4Proxy,
			wantTimelineName: "gateway:app/gw-tcp",
			wantTargets:      []*k8saudit.ResourceIdentity{gwTCP, svcProxy},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			builder := khifilev6.NewTestBuilder(id.NewGenerator())
			ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
			activeLookup := lookup
			if tc.dpv2Empty {
				activeLookup.dpv2Index = buildDPv2IngressPodIndex(nil)
			}

			cs, err := mapL4FlowLog(ctx, testlog.NewMockLog(logTime, tc.entry), cluster, activeLookup)
			if err != nil {
				t.Fatalf("mapL4FlowLog() failed: %v", err)
			}
			assertion := testchangeset.AssertTimeline(t, cs).HasEventCount(len(tc.wantTargets))
			for _, target := range tc.wantTargets {
				wantPath := builder.TimelineAccumulator.GetPath(nil,
					khifilev6.PathSegment{Name: "test-cluster", Type: inspectioncore.TimelineTypeK8sCluster},
					khifilev6.PathSegment{Name: target.APIVersion, Type: inspectioncore.TimelineTypeAPIVersion},
					khifilev6.PathSegment{Name: target.Kind, Type: inspectioncore.TimelineTypeKind},
					khifilev6.PathSegment{Name: target.Namespace, Type: inspectioncore.TimelineTypeNamespace},
					khifilev6.PathSegment{Name: target.Name, Type: inspectioncore.TimelineTypeResource},
					khifilev6.PathSegment{Name: tc.wantTimelineName, Type: tc.wantTimelineType},
				)
				assertion.HasEvent(wantPath)
			}
		})
	}
}

// TestFormatL4TimelineName verifies fallback precedence when the backing Kubernetes Service is unresolved.
func TestFormatL4TimelineName(t *testing.T) {
	testCases := []struct {
		desc    string
		entry   cloudlb.L4FlowLogFieldSet
		service *k8saudit.ResourceIdentity
		want    string
	}{
		// Resolved Service uses service:<namespace>/<name>.
		{desc: "resolved service", service: newServiceIdentity("prod", "api"), want: "service:prod/api"},
		// Unresolved entry prefers forwarding-rule label.
		{
			desc: "forwarding rule fallback",
			entry: cloudlb.L4FlowLogFieldSet{
				ForwardingRuleName: "fr-a",
				TargetProxyName:    "tp-proxy",
				BackendServiceName: "bs-a",
			},
			want: "forwarding-rule:fr-a",
		},
		// Without forwarding rule, falls back to target-proxy label.
		{
			desc: "target proxy fallback",
			entry: cloudlb.L4FlowLogFieldSet{
				TargetProxyName:    "tp-proxy",
				BackendServiceName: "bs-a",
			},
			want: "target-proxy:tp-proxy",
		},
		// Without forwarding rule, falls back to backend-service label.
		{desc: "backend service fallback", entry: cloudlb.L4FlowLogFieldSet{BackendServiceName: "bs-a", TargetPool: "tp-a"}, want: "backend-service:bs-a"},
		// Without backend service, falls back to target-pool label.
		{desc: "target pool fallback", entry: cloudlb.L4FlowLogFieldSet{TargetPool: "tp-a", PrimaryTargetPool: "tp-p"}, want: "target-pool:tp-a"},
		// Without target pool, falls back to primary-target-pool label.
		{desc: "primary target pool fallback", entry: cloudlb.L4FlowLogFieldSet{PrimaryTargetPool: "tp-p"}, want: "target-pool:tp-p"},
		// Missing all labels returns empty string so MustLBTimeline defaults to "unknown".
		{desc: "empty fallback", want: ""},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := formatL4TimelineName(tc.entry, tc.service); got != tc.want {
				t.Errorf("formatL4TimelineName() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestGroupL4FlowLog verifies grouper key selection and "unknown" fallback.
func TestGroupL4FlowLog(t *testing.T) {
	ts := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	testCases := []struct {
		desc string
		l    *log.Log
		want string
	}{
		// Prefers backend service name when populated.
		{desc: "backend service", l: testlog.NewMockLog(ts, cloudlb.L4FlowLogFieldSet{BackendServiceName: "bs-a", TargetPool: "tp-a"}), want: "bs-a"},
		// Falls back to target pool when backend service is empty.
		{desc: "target pool", l: testlog.NewMockLog(ts, cloudlb.L4FlowLogFieldSet{TargetPool: "tp-a", ForwardingRuleName: "fr-a"}), want: "tp-a"},
		// Falls back to primary target pool next.
		{desc: "primary target pool", l: testlog.NewMockLog(ts, cloudlb.L4FlowLogFieldSet{PrimaryTargetPool: "tp-p", ForwardingRuleName: "fr-a"}), want: "tp-p"},
		// Falls back to forwarding rule name when only that label is populated.
		{desc: "forwarding rule", l: testlog.NewMockLog(ts, cloudlb.L4FlowLogFieldSet{ForwardingRuleName: "fr-a"}), want: "fr-a"},
		// Returns "unknown" when all grouping labels are empty.
		{desc: "empty labels", l: testlog.NewMockLog(ts, cloudlb.L4FlowLogFieldSet{}), want: "unknown"},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := groupL4FlowLog(t.Context(), tc.l); got != tc.want {
				t.Errorf("groupL4FlowLog() = %q, want %q", got, tc.want)
			}
		})
	}
}
