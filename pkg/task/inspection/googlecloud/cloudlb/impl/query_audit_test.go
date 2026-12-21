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
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// TestGenerateAuditLogStructuredQueries verifies dry-run previews, empty-target skipping, proxy expansion, scoped deduplication, and ProjectID-only completeness checks.
func TestGenerateAuditLogStructuredQueries(t *testing.T) {
	cluster := k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project", ClusterName: "test-cluster", Location: "us-central1"}
	svc := newServiceIdentity("default", "svc")

	testCases := []struct {
		desc    string
		mode    inspectioncore.InspectionTaskModeType
		cluster k8scommon.GoogleCloudClusterIdentity
		targets *auditResourceTargetSet
		want    []renderedL7Query
	}{
		// Dry-run emits an incomplete preview query filtering compute activity logs without restricting resource.type.
		{
			desc:    "dry run preview",
			mode:    inspectioncore.TaskModeDryRun,
			cluster: cluster,
			want: []renderedL7Query{
				{
					Query: `LOG_ID("cloudaudit.googleapis.com/activity")
protoPayload.serviceName="compute.googleapis.com"
-- load balancer resource filters to be determined after Cloud LB topology discovery`,
					Incomplete: true,
				},
			},
		},
		// Empty discovered target set skips Cloud Logging queries completely in run mode.
		{
			desc:    "run mode skips when no resources discovered",
			mode:    inspectioncore.TaskModeRun,
			cluster: cluster,
			targets: newAuditResourceTargetSet().finalize(),
			want:    nil,
		},
		// Single discovered resource omits parentheses around protoPayload.resourceName and project prefix.
		{
			desc:    "run mode with single backend service",
			mode:    inspectioncore.TaskModeRun,
			cluster: cluster,
			targets: buildCoreAuditTargetSet(nil, nil, nil, cloudlb.ResourceIdentityMap{"global/bs-a": svc}, nil),
			want: []renderedL7Query{
				{
					Query: `LOG_ID("cloudaudit.googleapis.com/activity")
protoPayload.serviceName="compute.googleapis.com"
protoPayload.resourceName:"/global/backendServices/bs-a"`,
					Incomplete: false,
				},
			},
		},
		// Missing ClusterName or Location does not mark the query incomplete when ProjectID is present, and malformed keys are ignored while scoped backend services suppress unscoped duplicates.
		{
			desc:    "run mode expands proxies, ignores malformed keys, and stays complete with ProjectID only",
			mode:    inspectioncore.TaskModeRun,
			cluster: k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project"},
			targets: buildCoreAuditTargetSet(
				cloudlb.ResourceIdentityMap{"us-central1/fr-1": svc, "/missing-scope": svc, "global/": svc, "": svc},
				cloudlb.ResourceIdentityMap{"global/um-1": svc},
				cloudlb.ResourceIdentityMap{"global/tp-1": svc},
				cloudlb.ResourceIdentityMap{"global/bs-1": svc, "bs-1": svc, "bs-unscoped": svc},
				cloudlb.ResourceIdentityMap{"us-central1/pool-1": svc},
			),
			want: []renderedL7Query{
				{
					Query: `LOG_ID("cloudaudit.googleapis.com/activity")
protoPayload.serviceName="compute.googleapis.com"
protoPayload.resourceName:("/backendServices/bs-unscoped" OR "/global/backendServices/bs-1" OR "/global/targetHttpProxies/tp-1" OR "/global/targetHttpsProxies/tp-1" OR "/global/targetSslProxies/tp-1" OR "/global/targetTcpProxies/tp-1" OR "/global/urlMaps/um-1" OR "/regions/us-central1/forwardingRules/fr-1" OR "/regions/us-central1/targetPools/pool-1")`,
					Incomplete: false,
				},
			},
		},
		// Missing ProjectID marks the generated run-mode query as incomplete.
		{
			desc:    "run mode marks query incomplete when ProjectID is empty",
			mode:    inspectioncore.TaskModeRun,
			cluster: k8scommon.GoogleCloudClusterIdentity{ClusterName: "test-cluster", Location: "us-central1"},
			targets: buildCoreAuditTargetSet(nil, nil, nil, cloudlb.ResourceIdentityMap{"global/bs-a": svc}, nil),
			want: []renderedL7Query{
				{
					Query: `LOG_ID("cloudaudit.googleapis.com/activity")
protoPayload.serviceName="compute.googleapis.com"
protoPayload.resourceName:"/global/backendServices/bs-a"`,
					Incomplete: true,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			var got []renderedL7Query
			for _, q := range generateAuditLogStructuredQueries(tc.mode, tc.cluster, tc.targets) {
				got = append(got, renderedL7Query{
					Query:      q.GenerateCloudLoggingQuery(),
					Incomplete: q.Incomplete,
				})
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("generateAuditLogStructuredQueries() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestGenerateAuditLogStructuredQueries_Batching verifies that exceeding maxAuditSuffixesPerQuery splits resource filters into multiple queries.
func TestGenerateAuditLogStructuredQueries_Batching(t *testing.T) {
	cluster := k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project", ClusterName: "c", Location: "us-central1"}
	svc := newServiceIdentity("default", "svc")
	frs := make(cloudlb.ResourceIdentityMap, maxAuditSuffixesPerQuery+5)
	for i := range maxAuditSuffixesPerQuery + 5 {
		frs[fmt.Sprintf("global/fr-%03d", i)] = svc
	}
	targets := buildCoreAuditTargetSet(frs, nil, nil, nil, nil)
	got := generateAuditLogStructuredQueries(inspectioncore.TaskModeRun, cluster, targets)
	if len(got) != 2 {
		t.Fatalf("len(queries) = %d, want 2", len(got))
	}
}

// TestParseComputeResourceRef_AndTargetMatching verifies URL parsing, canonical keys, suffix formatting, and exact vs unscoped target matching across valid and malformed inputs.
func TestParseComputeResourceRef_AndTargetMatching(t *testing.T) {
	svc := newServiceIdentity("default", "svc")
	targets := buildCoreAuditTargetSet(
		cloudlb.ResourceIdentityMap{"us-central1/fr-a": svc},
		nil,
		nil,
		cloudlb.ResourceIdentityMap{"global/bs-a": svc, "bs-neg": svc},
		nil,
	)

	testCases := []struct {
		desc          string
		raw           string
		wantCanonical string
		wantSuffix    string
		wantMatch     bool
	}{
		// Global resource name with numeric project ID matches scoped canonical target.
		{
			desc:          "global numeric project ID matches",
			raw:           "projects/123456789/global/backendServices/bs-a",
			wantCanonical: "global/backendServices/bs-a",
			wantSuffix:    "/global/backendServices/bs-a",
			wantMatch:     true,
		},
		// Substring-extended name (such as -ipv6) does not match exact target set.
		{
			desc:          "substring suffix mismatch is rejected",
			raw:           "projects/test-project/regions/us-central1/forwardingRules/fr-a-ipv6",
			wantCanonical: "us-central1/forwardingRules/fr-a-ipv6",
			wantSuffix:    "/regions/us-central1/forwardingRules/fr-a-ipv6",
			wantMatch:     false,
		},
		// Same name in a different scope does not match a global-only target.
		{
			desc:          "wrong scope is rejected",
			raw:           "projects/test-project/regions/us-central1/backendServices/bs-a",
			wantCanonical: "us-central1/backendServices/bs-a",
			wantSuffix:    "/regions/us-central1/backendServices/bs-a",
			wantMatch:     false,
		},
		// Unscoped NEG-joined backend service matches across scopes.
		{
			desc:          "unscoped backend service matches",
			raw:           "projects/test-project/regions/us-central1/backendServices/bs-neg",
			wantCanonical: "us-central1/backendServices/bs-neg",
			wantSuffix:    "/regions/us-central1/backendServices/bs-neg",
			wantMatch:     true,
		},
		// Zonal resource parses scopeKind zones and canonical key.
		{
			desc:          "zonal instance group parses cleanly",
			raw:           "projects/test-project/zones/us-central1-a/instanceGroups/ig-1",
			wantCanonical: "us-central1-a/instanceGroups/ig-1",
			wantSuffix:    "/zones/us-central1-a/instanceGroups/ig-1",
			wantMatch:     false,
		},
		// Unscoped resource URL without global/regions/zones produces empty canonical key and suffix and does not match.
		{
			desc:          "unknown scope kind returns empty canonical key and suffix",
			raw:           "projects/test-project/locations/us-central1/backendServices/bs-other",
			wantCanonical: "",
			wantSuffix:    "",
			wantMatch:     false,
		},
		// Malformed short URL produces empty fields and never matches.
		{
			desc:          "malformed short path is rejected",
			raw:           "invalid",
			wantCanonical: "",
			wantSuffix:    "",
			wantMatch:     false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ref := parseComputeResourceRef(tc.raw)
			if ref.canonicalKey() != tc.wantCanonical {
				t.Errorf("canonicalKey() = %q, want %q", ref.canonicalKey(), tc.wantCanonical)
			}
			if ref.resourceNameSuffix() != tc.wantSuffix {
				t.Errorf("resourceNameSuffix() = %q, want %q", ref.resourceNameSuffix(), tc.wantSuffix)
			}
			if got := targets.matches(ref); got != tc.wantMatch {
				t.Errorf("matches() = %v, want %v", got, tc.wantMatch)
			}
		})
	}
}

// TestComputeResourceRefFormattingBoundaries verifies empty-field guards on canonicalKey and resourceNameSuffix.
func TestComputeResourceRefFormattingBoundaries(t *testing.T) {
	testCases := []struct {
		desc          string
		ref           computeResourceRef
		wantCanonical string
		wantSuffix    string
	}{
		// Missing scope returns empty canonicalKey and empty regional suffix.
		{
			desc:          "missing scope",
			ref:           computeResourceRef{scopeKind: "regions", resourceType: "backendServices", name: "bs-a"},
			wantCanonical: "",
			wantSuffix:    "",
		},
		// Missing resourceType returns empty canonicalKey and empty suffix.
		{
			desc:          "missing resourceType",
			ref:           computeResourceRef{scope: "global", scopeKind: "global", name: "bs-a"},
			wantCanonical: "",
			wantSuffix:    "",
		},
		// Missing name returns empty canonicalKey and empty suffix.
		{
			desc:          "missing name",
			ref:           computeResourceRef{scope: "global", scopeKind: "global", resourceType: "backendServices"},
			wantCanonical: "",
			wantSuffix:    "",
		},
		// Unknown scopeKind returns canonicalKey when scope is set but empty resourceNameSuffix.
		{
			desc:          "unknown scopeKind",
			ref:           computeResourceRef{scope: "us-central1", scopeKind: "other", resourceType: "backendServices", name: "bs-a"},
			wantCanonical: "us-central1/backendServices/bs-a",
			wantSuffix:    "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := tc.ref.canonicalKey(); got != tc.wantCanonical {
				t.Errorf("canonicalKey() = %q, want %q", got, tc.wantCanonical)
			}
			if got := tc.ref.resourceNameSuffix(); got != tc.wantSuffix {
				t.Errorf("resourceNameSuffix() = %q, want %q", got, tc.wantSuffix)
			}
		})
	}
}
