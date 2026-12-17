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

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/dpv2policy"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

func mockDPv2IngressLog(ts time.Time, dir, proto, srcIP string, srcPort int, podNS, podName string) *log.Log {
	return testlog.NewMockLog(ts, dpv2policy.PolicyActionFieldSet{
		Direction: dir,
		Protocol:  proto,
		Source:    dpv2policy.PolicyActionEndpoint{IP: srcIP, Port: srcPort},
		Destination: dpv2policy.PolicyActionEndpoint{
			PodNamespace: podNS,
			PodName:      podName,
		},
	})
}

// TestDPv2IngressPodIndexLookup verifies 1-hop direct, 2-hop SNAT, window boundaries, namespace scoping, tie breaking, and protocol/direction filtering.
func TestDPv2IngressPodIndexLookup(t *testing.T) {
	base := time.Date(2026, 6, 1, 12, 0, 10, 0, time.UTC)
	podA := newPodIdentity("app", "web-a")
	podB := newPodIdentity("app", "web-b")
	podOtherNS := newPodIdentity("other", "web-a")

	idx := buildDPv2IngressPodIndex([]*log.Log{
		// Deliberately unsorted to verify sorting before binary search.
		mockDPv2IngressLog(base.Add(1500*time.Millisecond), "ingress", "TCP", "198.51.100.1", 50001, "app", "web-b"),
		mockDPv2IngressLog(base.Add(-200*time.Millisecond), "ingress", "tcp", "198.51.100.1", 50001, "app", "web-a"),
		// SNAT observation from ingress Node IP preserving client port.
		mockDPv2IngressLog(base.Add(50*time.Millisecond), "ingress", "tcp", "10.0.0.4", 51000, "app", "web-b"),
		// Exact 2-second boundary observation and outside-window observation.
		mockDPv2IngressLog(base.Add(-2*time.Second), "ingress", "tcp", "198.51.100.2", 52000, "app", "web-a"),
		mockDPv2IngressLog(base.Add(2*time.Second+time.Nanosecond), "ingress", "tcp", "198.51.100.3", 52001, "app", "web-a"),
		// Exact tie between two distinct Pods at identical timestamp returns nil to avoid misattribution.
		mockDPv2IngressLog(base.Add(-2*time.Second), "ingress", "tcp", "198.51.100.4", 53000, "app", "web-a"),
		mockDPv2IngressLog(base.Add(-2*time.Second), "ingress", "tcp", "198.51.100.4", 53000, "app", "web-b"),
		// Exact tie between two Pods sharing a name in different namespaces returns nil when serviceNamespace is empty.
		mockDPv2IngressLog(base, "ingress", "tcp", "198.51.100.11", 53001, "app", "web-a"),
		mockDPv2IngressLog(base, "ingress", "tcp", "198.51.100.11", 53001, "other", "web-a"),
		// Earlier tie at -1s superseded by a single closer observation at -100ms.
		mockDPv2IngressLog(base.Add(-time.Second), "ingress", "tcp", "198.51.100.12", 53002, "app", "web-a"),
		mockDPv2IngressLog(base.Add(-time.Second), "ingress", "tcp", "198.51.100.12", 53002, "app", "web-b"),
		mockDPv2IngressLog(base.Add(-100*time.Millisecond), "ingress", "tcp", "198.51.100.12", 53002, "app", "web-b"),
		// Two distinct Pods both strictly inside a [base, base+1s] interval both have distance 0 and tie to nil.
		mockDPv2IngressLog(base.Add(100*time.Millisecond), "ingress", "tcp", "198.51.100.13", 53003, "app", "web-a"),
		mockDPv2IngressLog(base.Add(500*time.Millisecond), "ingress", "tcp", "198.51.100.13", 53003, "app", "web-b"),
		// Duplicate observations for the same Pod at the same timestamp remain unambiguous.
		mockDPv2IngressLog(base, "ingress", "tcp", "198.51.100.5", 54000, "app", "web-a"),
		mockDPv2IngressLog(base, "ingress", "tcp", "198.51.100.5", 54000, "app", "web-a"),
		// Cross-namespace candidate at the exact same port.
		mockDPv2IngressLog(base, "ingress", "tcp", "198.51.100.6", 55000, "other", "web-a"),
		// Ignored entries: egress, non-Pod destination, missing source IP, zero port, empty protocol.
		mockDPv2IngressLog(base, "egress", "tcp", "198.51.100.7", 56000, "app", "web-a"),
		mockDPv2IngressLog(base, "ingress", "tcp", "198.51.100.8", 56001, "", ""),
		mockDPv2IngressLog(base, "ingress", "tcp", "", 56002, "app", "web-a"),
		mockDPv2IngressLog(base, "ingress", "tcp", "198.51.100.9", 0, "app", "web-a"),
		mockDPv2IngressLog(base, "ingress", "", "198.51.100.10", 56003, "app", "web-a"),
	})

	testCases := []struct {
		desc  string
		query dpv2PodLookupQuery
		want  *k8saudit.ResourceIdentity
	}{
		// Direct match chooses the closest observation inside the window even when logs were inserted unsorted.
		{
			desc:  "direct match picks closest observation",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.1", clientPort: 50001, protocol: "tcp", windowStart: base, windowEnd: base},
			want:  podA,
		},
		// Observation inside a non-zero [windowStart, windowEnd] flow interval has distance 0 and wins over an earlier observation.
		{
			desc:  "observation inside flow interval wins",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.1", clientPort: 50001, protocol: "tcp", windowStart: base.Add(time.Second), windowEnd: base.Add(2 * time.Second)},
			want:  podB,
		},
		// When direct clientIP misses, 2-hop SNAT falls back to (serverVMIP, clientPort).
		{
			desc:  "snat fallback matches serverVMIP",
			query: dpv2PodLookupQuery{clientIP: "10.0.0.99", serverVMIP: "10.0.0.4", clientPort: 51000, protocol: "tcp", windowStart: base, windowEnd: base, serviceNamespace: "app"},
			want:  podB,
		},
		// Exact -2s boundary is inclusive.
		{
			desc:  "exact lower window boundary matches",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.2", clientPort: 52000, protocol: "tcp", windowStart: base, windowEnd: base},
			want:  podA,
		},
		// Observation 1ns past +2s boundary is excluded.
		{
			desc:  "past upper window boundary returns nil",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.3", clientPort: 52001, protocol: "tcp", windowStart: base, windowEnd: base},
			want:  nil,
		},
		// Tie between two different Pods at the exact lower boundary returns nil (also verifies leftmost binary search).
		{
			desc:  "ambiguous tie at lower boundary returns nil",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.4", clientPort: 53000, protocol: "tcp", windowStart: base, windowEnd: base},
			want:  nil,
		},
		// Tie between two Pods with the same name in different namespaces returns nil when serviceNamespace is empty.
		{
			desc:  "ambiguous cross-namespace tie returns nil",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.11", clientPort: 53001, protocol: "tcp", windowStart: base, windowEnd: base},
			want:  nil,
		},
		// A strictly closer single observation clears ambiguity from an earlier equidistant tie.
		{
			desc:  "closer observation clears earlier tie ambiguity",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.12", clientPort: 53002, protocol: "tcp", windowStart: base, windowEnd: base},
			want:  podB,
		},
		// Two distinct Pods both strictly inside the flow interval share distance 0 and return nil rather than picking one arbitrarily.
		{
			desc:  "two distinct pods inside flow interval tie to nil",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.13", clientPort: 53003, protocol: "tcp", windowStart: base, windowEnd: base.Add(time.Second)},
			want:  nil,
		},
		// Duplicate observations targeting the same Pod remain unambiguous.
		{
			desc:  "duplicate observations for same pod match",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.5", clientPort: 54000, protocol: "tcp", windowStart: base, windowEnd: base},
			want:  podA,
		},
		// Service namespace filter rejects a matching Pod in a different namespace.
		{
			desc:  "mismatched service namespace is filtered out",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.6", clientPort: 55000, protocol: "tcp", windowStart: base, windowEnd: base, serviceNamespace: "app"},
			want:  nil,
		},
		// Empty service namespace allows matching a Pod in any namespace.
		{
			desc:  "empty service namespace matches any namespace",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.6", clientPort: 55000, protocol: "tcp", windowStart: base, windowEnd: base},
			want:  podOtherNS,
		},
		// Different protocol does not collide on the same (srcIP, srcPort).
		{
			desc:  "protocol mismatch returns nil",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.1", clientPort: 50001, protocol: "udp", windowStart: base, windowEnd: base},
			want:  nil,
		},
		// Egress log is never indexed.
		{
			desc:  "egress log is ignored",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.7", clientPort: 56000, protocol: "tcp", windowStart: base, windowEnd: base},
			want:  nil,
		},
		// Non-positive port returns nil immediately.
		{
			desc:  "zero client port returns nil",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.1", clientPort: 0, protocol: "tcp", windowStart: base, windowEnd: base},
			want:  nil,
		},
		// Empty protocol returns nil immediately so unknown protocols do not match.
		{
			desc:  "empty protocol returns nil",
			query: dpv2PodLookupQuery{clientIP: "198.51.100.1", clientPort: 50001, protocol: "", windowStart: base, windowEnd: base},
			want:  nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			got := idx.lookupPod(tc.query)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("lookupPod() diff (-want +got):\n%s", diff)
			}
		})
	}
}

// TestBuildDPv2IngressPodIndex_SkipsZeroSourcePort verifies that portless/zero-port entries are never inserted into the index map.
func TestBuildDPv2IngressPodIndex_SkipsZeroSourcePort(t *testing.T) {
	base := time.Date(2026, 6, 1, 12, 0, 10, 0, time.UTC)
	idx := buildDPv2IngressPodIndex([]*log.Log{
		mockDPv2IngressLog(base, "ingress", "tcp", "198.51.100.9", 0, "app", "web-a"),
	})
	if len(idx.entries) != 0 {
		t.Errorf("len(idx.entries) = %d, want 0", len(idx.entries))
	}
}
