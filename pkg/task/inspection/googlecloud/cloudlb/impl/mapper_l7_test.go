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
	"github.com/GoogleCloudPlatform/khi/pkg/model/history/resourceinfo/resourcelease"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testchangeset"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

// TestProcessL7AccessLog verifies summary formatting, log type, and severity elevation for 4xx/5xx L7 access logs.
func TestProcessL7AccessLog(t *testing.T) {
	ts := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	testCases := []struct {
		desc         string
		entry        cloudlb.L7AccessLogFieldSet
		gcpSeverity  *pb.Severity
		wantSummary  string
		wantSeverity *pb.Severity
	}{
		// 200 global response formats millisecond latency and statusDetails with Info severity.
		{
			desc: "global 200 ok",
			entry: cloudlb.L7AccessLogFieldSet{
				Status:        200,
				Method:        "GET",
				RequestURL:    "http://198.51.100.1/ok",
				Latency:       "0.006300s",
				StatusDetails: "response_sent_by_backend",
			},
			gcpSeverity:  inspectioncore.SeverityInfo,
			wantSummary:  "200 GET http://198.51.100.1/ok (6.3ms) [response_sent_by_backend]",
			wantSeverity: inspectioncore.SeverityInfo,
		},
		// Boundary 500 response is elevated from GCP WARNING severity to Error severity and formats exact 1s latency in seconds.
		{
			desc: "500 elevated from warning to error with 1s latency",
			entry: cloudlb.L7AccessLogFieldSet{
				Status:        500,
				Method:        "GET",
				RequestURL:    "http://198.51.100.1/zero",
				Latency:       "1s",
				StatusDetails: "failed_to_connect_to_backend",
			},
			gcpSeverity:  inspectioncore.SeverityWarning,
			wantSummary:  "500 GET http://198.51.100.1/zero (1.00s) [failed_to_connect_to_backend]",
			wantSeverity: inspectioncore.SeverityError,
		},
		// Boundary 400 regional response uses proxyStatus fallback when statusDetails is absent and maps to Warning severity.
		{
			desc: "regional 400 with proxyStatus",
			entry: cloudlb.L7AccessLogFieldSet{
				Status:      400,
				Method:      "GET",
				RequestURL:  "http://198.51.100.2/missing",
				ProxyStatus: `error="http_request_error"`,
			},
			gcpSeverity:  inspectioncore.SeverityInfo,
			wantSummary:  `400 GET http://198.51.100.2/missing [error="http_request_error"]`,
			wantSeverity: inspectioncore.SeverityWarning,
		},
		// Zero status is omitted from summary, unparseable latency is preserved verbatim, and unknown GCP severity defaults to Info.
		{
			desc: "zero status raw latency and default severity",
			entry: cloudlb.L7AccessLogFieldSet{
				Status:     0,
				Method:     "HEAD",
				RequestURL: "/redirect",
				Latency:    "invalid-duration",
			},
			gcpSeverity:  inspectioncore.SeverityUnknown,
			wantSummary:  "HEAD /redirect (invalid-duration)",
			wantSeverity: inspectioncore.SeverityInfo,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			mocks := []any{ts, tc.entry}
			if tc.gcpSeverity != nil {
				mocks = append(mocks, tc.gcpSeverity)
			}
			l := testlog.NewMockLog(mocks...)
			cs, err := processL7AccessLog(t.Context(), l)
			if err != nil {
				t.Fatalf("processL7AccessLog() failed: %v", err)
			}
			testchangeset.AssertLog(t, cs).
				HasSummary(tc.wantSummary).
				HasLogType(cloudlb.LogTypeCloudLBL7Access).
				HasSeverity(tc.wantSeverity)
		})
	}
}

// TestMapL7AccessLog verifies mapping of global, regional, zero-backend, gateway 404, legacy node IG, and deduplicated logs onto ext-l7 and int-l7 timelines.
func TestMapL7AccessLog(t *testing.T) {
	leaseTime := time.Date(2026, 6, 1, 11, 0, 0, 0, time.UTC)
	logTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	gwID := newGatewayIdentity("app", "main-gw")
	ingID := newIngressIdentity("app", "main-ing")
	svcID := newServiceIdentity("app", "web")
	svcZeroID := newServiceIdentity("app", "zero")
	podID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "pod", Namespace: "app", Name: "web-0"}
	nodeID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "node", Name: "node-a"}

	leases := resourcelease.NewResourceLeaseHistory[*k8saudit.ResourceIdentity]()
	leases.TouchResourceLease("10.0.1.10", leaseTime, podID)
	leases.TouchResourceLease("10.0.0.4", leaseTime, nodeID)

	lookup := l7TopologyLookup{
		forwardingRuleToEntry: cloudlb.ResourceIdentityMap{
			"global/fr-gw":      gwID,
			"us-central1/fr-rg": gwID,
			"global/fr-svc":     svcID,
		},
		urlMapToEntry: cloudlb.ResourceIdentityMap{
			"global/um-ing": ingID,
		},
		targetProxyToEntry: cloudlb.ResourceIdentityMap{
			"global/tp-ing": ingID,
		},
		negToService: cloudlb.ResourceIdentityMap{
			"neg-web": svcID,
		},
		backendServiceToService: cloudlb.ResourceIdentityMap{
			"global/bs-web":       svcID,
			"bs-web-unscoped":     svcID,
			"us-central1/bs-zero": svcZeroID,
		},
		ipLeaseHistory: leases,
	}

	nodeTarget := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "node", Namespace: k8saudit.ClusterScopeNamespace, Name: "node-a"}
	testCases := []struct {
		desc             string
		entry            cloudlb.L7AccessLogFieldSet
		wantTimelineType *pb.TimelineType
		wantTimelineName string
		wantTargets      []*k8saudit.ResourceIdentity
	}{
		// Global 200 with pod serverIp maps to Gateway, Service, and Pod timelines labeled with the resolved Gateway identity.
		{
			desc: "global 200 maps to gateway, service, and pod",
			entry: cloudlb.L7AccessLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeHTTPLoadBalancer,
				Scope:              cloudlb.GlobalResourceScope,
				ForwardingRuleName: "fr-gw",
				BackendServiceName: "bs-web",
				ServerIP:           "10.0.1.10",
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL7,
			wantTimelineName: "gateway:app/main-gw",
			wantTargets:      []*k8saudit.ResourceIdentity{gwID, svcID, podID},
		},
		// Gateway unmatched 404 with synthetic backend service and no serverIp maps to Gateway only.
		{
			desc: "gateway unmatched 404 maps to gateway only",
			entry: cloudlb.L7AccessLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeHTTPLoadBalancer,
				Scope:              cloudlb.GlobalResourceScope,
				ForwardingRuleName: "fr-gw",
				BackendServiceName: "gkegw1-synthetic-serve404",
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL7,
			wantTimelineName: "gateway:app/main-gw",
			wantTargets:      []*k8saudit.ResourceIdentity{gwID},
		},
		// Regional ALB prefers NEGToService when backend_type is NETWORK_ENDPOINT_GROUP and resolves Pod IP.
		{
			desc: "regional NEG backend resolves gateway, service, and pod",
			entry: cloudlb.L7AccessLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeHTTPExternalRegionalLBRule,
				Scope:              "us-central1",
				ForwardingRuleName: "fr-rg",
				BackendName:        "neg-web",
				BackendTargetName:  "bs-zero",
				BackendType:        backendTypeNEG,
				ServerIP:           "10.0.1.10",
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL7,
			wantTimelineName: "gateway:app/main-gw",
			wantTargets:      []*k8saudit.ResourceIdentity{gwID, svcID, podID},
		},
		// Regional zero-backend 503 with empty backend_name and UNKNOWN backend_type falls back to backend_target_name and omits Pod.
		{
			desc: "regional zero-backend falls back to backend_target_name",
			entry: cloudlb.L7AccessLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeInternalHTTPLBRule,
				Scope:              "us-central1",
				ForwardingRuleName: "fr-rg",
				BackendName:        "",
				BackendTargetName:  "bs-zero",
				BackendType:        "UNKNOWN",
			},
			wantTimelineType: cloudlb.TimelineTypeInternalL7,
			wantTimelineName: "gateway:app/main-gw",
			wantTargets:      []*k8saudit.ResourceIdentity{gwID, svcZeroID},
		},
		// Legacy non-NEG Ingress resolves entry via URL map fallback, Service via unscoped BackendService fallback, and Node via Node IP lease.
		{
			desc: "legacy instance group maps to ingress, service, and node",
			entry: cloudlb.L7AccessLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeHTTPLoadBalancer,
				Scope:              cloudlb.GlobalResourceScope,
				URLMapName:         "um-ing",
				BackendServiceName: "bs-web-unscoped",
				ServerIP:           "10.0.0.4",
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL7,
			wantTimelineName: "ingress:app/main-ing",
			wantTargets:      []*k8saudit.ResourceIdentity{ingID, svcID, nodeTarget},
		},
		// Regional non-NEG backend skips NEGToService even when backend_name matches, falling back to backend_target_name.
		{
			desc: "regional non-NEG backend ignores NEGToService",
			entry: cloudlb.L7AccessLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeInternalHTTPLBRule,
				Scope:              "us-central1",
				ForwardingRuleName: "fr-rg",
				BackendName:        "neg-web",
				BackendTargetName:  "bs-zero",
				BackendType:        "INSTANCE_GROUP",
				ServerIP:           "10.0.1.99",
			},
			wantTimelineType: cloudlb.TimelineTypeInternalL7,
			wantTimelineName: "gateway:app/main-gw",
			wantTargets:      []*k8saudit.ResourceIdentity{gwID, svcZeroID},
		},
		// Regional NEG name absent from NEGToService falls back to backend_target_name.
		{
			desc: "regional unknown NEG falls back to backend_target_name",
			entry: cloudlb.L7AccessLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeInternalHTTPLBRule,
				Scope:              "us-central1",
				ForwardingRuleName: "fr-rg",
				BackendName:        "neg-missing",
				BackendTargetName:  "bs-zero",
				BackendType:        backendTypeNEG,
			},
			wantTimelineType: cloudlb.TimelineTypeInternalL7,
			wantTimelineName: "gateway:app/main-gw",
			wantTargets:      []*k8saudit.ResourceIdentity{gwID, svcZeroID},
		},
		// Target proxy fallback is used when forwarding rule is absent from inventory and URL map is empty.
		{
			desc: "target proxy fallback resolves ingress",
			entry: cloudlb.L7AccessLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeHTTPLoadBalancer,
				Scope:              cloudlb.GlobalResourceScope,
				ForwardingRuleName: "fr-missing",
				TargetProxyName:    "tp-ing",
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL7,
			wantTimelineName: "ingress:app/main-ing",
			wantTargets:      []*k8saudit.ResourceIdentity{ingID},
		},
		// Unresolved entry falls back to forwarding-rule:<name> while still attaching to the resolved Service timeline.
		{
			desc: "unresolved entry falls back to forwarding rule timeline name",
			entry: cloudlb.L7AccessLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeHTTPLoadBalancer,
				Scope:              cloudlb.GlobalResourceScope,
				ForwardingRuleName: "fr-unmanaged",
				BackendServiceName: "bs-web",
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL7,
			wantTimelineName: "forwarding-rule:fr-unmanaged",
			wantTargets:      []*k8saudit.ResourceIdentity{svcID},
		},
		// Duplicate resolved targets (same Service from entry and backend service) emit only one timeline event.
		{
			desc: "duplicate target identities are deduplicated",
			entry: cloudlb.L7AccessLogFieldSet{
				ResourceType:       cloudlb.ResourceTypeHTTPLoadBalancer,
				Scope:              cloudlb.GlobalResourceScope,
				ForwardingRuleName: "fr-svc",
				BackendServiceName: "bs-web",
			},
			wantTimelineType: cloudlb.TimelineTypeExternalL7,
			wantTimelineName: "service:app/web",
			wantTargets:      []*k8saudit.ResourceIdentity{svcID},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			builder := khifilev6.NewTestBuilder(id.NewGenerator())
			ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
			l := testlog.NewMockLog(logTime, tc.entry)

			cs, err := mapL7AccessLog(ctx, l, "test-cluster", lookup)
			if err != nil {
				t.Fatalf("mapL7AccessLog() failed: %v", err)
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

// TestFormatL7TimelineName verifies timeline label precedence across namespaced K8s, cluster-scoped K8s, GCP LB labels, and empty fallback.
func TestFormatL7TimelineName(t *testing.T) {
	testCases := []struct {
		desc          string
		entry         cloudlb.L7AccessLogFieldSet
		entryResource *k8saudit.ResourceIdentity
		want          string
	}{
		// Namespaced Kubernetes resource uses kind:namespace/name.
		{
			desc:          "namespaced gateway",
			entryResource: &k8saudit.ResourceIdentity{Kind: "gateway", Namespace: "prod", Name: "edge"},
			want:          "gateway:prod/edge",
		},
		// Cluster-scoped Kubernetes resource omits the synthetic cluster-scope namespace.
		{
			desc:          "cluster-scoped resource omits namespace",
			entryResource: &k8saudit.ResourceIdentity{Kind: "gateway", Namespace: k8saudit.ClusterScopeNamespace, Name: "global"},
			want:          "gateway:global",
		},
		// Unresolved entry prefers forwarding-rule label.
		{
			desc:  "forwarding rule fallback",
			entry: cloudlb.L7AccessLogFieldSet{ForwardingRuleName: "fr-a", URLMapName: "um-a", TargetProxyName: "tp-a"},
			want:  "forwarding-rule:fr-a",
		},
		// Unresolved entry without forwarding rule falls back to url-map label.
		{
			desc:  "url map fallback",
			entry: cloudlb.L7AccessLogFieldSet{URLMapName: "um-a", TargetProxyName: "tp-a"},
			want:  "url-map:um-a",
		},
		// Unresolved entry with only target proxy falls back to target-proxy label.
		{
			desc:  "target proxy fallback",
			entry: cloudlb.L7AccessLogFieldSet{TargetProxyName: "tp-a"},
			want:  "target-proxy:tp-a",
		},
		// Missing entry and LB labels return empty string so MustLBTimeline applies DefaultLBAccessTimelineName.
		{
			desc: "empty fallback",
			want: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := formatL7TimelineName(tc.entry, tc.entryResource); got != tc.want {
				t.Errorf("formatL7TimelineName() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestGroupL7AccessLog verifies grouping key precedence across backend_service_name, backend_target_name, forwarding_rule_name, and fallback.
func TestGroupL7AccessLog(t *testing.T) {
	ts := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	testCases := []struct {
		desc  string
		entry cloudlb.L7AccessLogFieldSet
		want  string
	}{
		// Global backend service name takes precedence over forwarding rule name.
		{desc: "backend_service_name", entry: cloudlb.L7AccessLogFieldSet{BackendServiceName: "bs-a", ForwardingRuleName: "fr-a"}, want: "bs-a"},
		// Regional backend target name is used when backend_service_name is empty.
		{desc: "backend_target_name", entry: cloudlb.L7AccessLogFieldSet{BackendTargetName: "bs-r", ForwardingRuleName: "fr-r"}, want: "bs-r"},
		// Forwarding rule name is used when no backend label is populated.
		{desc: "forwarding_rule_name", entry: cloudlb.L7AccessLogFieldSet{ForwardingRuleName: "fr-only"}, want: "fr-only"},
		// Empty labels fall back to "unknown".
		{desc: "fallback unknown", entry: cloudlb.L7AccessLogFieldSet{}, want: "unknown"},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			got := groupL7AccessLog(t.Context(), testlog.NewMockLog(ts, tc.entry))
			if got != tc.want {
				t.Errorf("groupL7AccessLog() = %q, want %q", got, tc.want)
			}
		})
	}
}
