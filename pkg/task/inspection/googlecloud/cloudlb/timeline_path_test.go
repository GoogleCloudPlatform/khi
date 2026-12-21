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
	"strings"
	"testing"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestMustLBTimeline(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	servicePath := builder.TimelineAccumulator.GetPath(nil,
		khifilev6.PathSegment{Name: "test-cluster", Type: inspectioncore.TimelineTypeK8sCluster},
		khifilev6.PathSegment{Name: "core/v1", Type: inspectioncore.TimelineTypeAPIVersion},
		khifilev6.PathSegment{Name: "service", Type: inspectioncore.TimelineTypeKind},
		khifilev6.PathSegment{Name: "default", Type: inspectioncore.TimelineTypeNamespace},
		khifilev6.PathSegment{Name: "my-service", Type: inspectioncore.TimelineTypeResource},
	)
	namespacePath := builder.TimelineAccumulator.GetPath(nil,
		khifilev6.PathSegment{Name: "test-cluster", Type: inspectioncore.TimelineTypeK8sCluster},
		khifilev6.PathSegment{Name: "core/v1", Type: inspectioncore.TimelineTypeAPIVersion},
		khifilev6.PathSegment{Name: "service", Type: inspectioncore.TimelineTypeKind},
		khifilev6.PathSegment{Name: "default", Type: inspectioncore.TimelineTypeNamespace},
	)
	wantNamedL7Path := builder.TimelineAccumulator.GetPath(servicePath, khifilev6.PathSegment{
		Name: "gateway:default/edge",
		Type: TimelineTypeExternalL7,
	})
	wantDefaultL4Path := builder.TimelineAccumulator.GetPath(servicePath, khifilev6.PathSegment{
		Name: "unknown",
		Type: TimelineTypeInternalL4Passthrough,
	})

	testCases := []struct {
		desc         string
		parent       *khifilev6.TimelinePath
		timelineType *pb.TimelineType
		timelineName string
		want         *khifilev6.TimelinePath
		wantPanicMsg string
	}{
		// Non-empty timelineName creates a child timeline with the exact supplied TimelineType and name.
		{
			desc:         "named external L7 timeline under a resource timeline",
			parent:       servicePath,
			timelineType: TimelineTypeExternalL7,
			timelineName: "gateway:default/edge",
			want:         wantNamedL7Path,
		},
		// Empty timelineName defaults to "unknown" under the supplied TimelineType.
		{
			desc:         "empty timeline name defaults to unknown",
			parent:       servicePath,
			timelineType: TimelineTypeInternalL4Passthrough,
			timelineName: "",
			want:         wantDefaultL4Path,
		},
		// Passing a non-Resource parent timeline panics with the expected guard message.
		{
			desc:         "parent timeline is not a resource timeline",
			parent:       namespacePath,
			timelineType: TimelineTypeExternalL7,
			timelineName: "gateway:default/edge",
			wantPanicMsg: "parent timeline path must be Resource type",
		},
		// Passing a nil parent timeline panics with the expected guard message.
		{
			desc:         "parent timeline is nil",
			parent:       nil,
			timelineType: TimelineTypeExternalL4Passthrough,
			timelineName: "service:default/my-service",
			wantPanicMsg: "parent timeline path must be Resource type",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if tc.wantPanicMsg != "" {
				defer func() {
					r := recover()
					if r == nil {
						t.Fatalf("MustLBTimeline() did not panic, want panic containing %q", tc.wantPanicMsg)
					}
					if got := fmt.Sprintf("%v", r); !strings.Contains(got, tc.wantPanicMsg) {
						t.Errorf("MustLBTimeline() panicked with %q, want message containing %q", got, tc.wantPanicMsg)
					}
				}()
			}

			got := MustLBTimeline(ctx, tc.parent, tc.timelineType, tc.timelineName)
			if got != tc.want {
				t.Errorf("MustLBTimeline() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestMustGCPResourceTimeline verifies that Cloud LB GCP resource paths nest under project, location, resource type, and resource name.
func TestMustGCPResourceTimeline(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	// Located GCP LB resources nest under project, location, resource type, and resource name using the collection's dedicated type.
	want := builder.TimelineAccumulator.GetPath(nil,
		khifilev6.PathSegment{Name: "my-project", Type: gcpcommon.TimelineTypeGCPProject},
		khifilev6.PathSegment{Name: "us-central1", Type: gcpcommon.TimelineTypeGCPLocation},
		khifilev6.PathSegment{Name: "backendServices", Type: gcpcommon.TimelineTypeGCPResourceType},
		khifilev6.PathSegment{Name: "my-bs", Type: gcpcommon.TimelineTypeGCPBackendService},
	)
	got := MustGCPResourceTimeline(ctx, "my-project", "us-central1", "backendServices", "my-bs")
	if got != want {
		t.Errorf("MustGCPResourceTimeline() = %v, want %v", got, want)
	}
}

func TestFieldSetTimelineTypes(t *testing.T) {
	testCases := []struct {
		desc      string
		got       *pb.TimelineType
		want      *pb.TimelineType
		wantLabel string
	}{
		// Global external ALB maps to ext-l7.
		{
			desc:      "global external ALB",
			got:       (L7AccessLogFieldSet{ResourceType: ResourceTypeHTTPLoadBalancer}).TimelineType(),
			want:      TimelineTypeExternalL7,
			wantLabel: "ext-l7",
		},
		// Regional external ALB maps to ext-l7.
		{
			desc:      "regional external ALB",
			got:       (L7AccessLogFieldSet{ResourceType: ResourceTypeHTTPExternalRegionalLBRule}).TimelineType(),
			want:      TimelineTypeExternalL7,
			wantLabel: "ext-l7",
		},
		// Internal ALB maps to int-l7.
		{
			desc:      "internal ALB",
			got:       (L7AccessLogFieldSet{ResourceType: ResourceTypeInternalHTTPLBRule}).TimelineType(),
			want:      TimelineTypeInternalL7,
			wantLabel: "int-l7",
		},
		// External Passthrough NLB maps to ext-l4-passthrough.
		{
			desc:      "external passthrough NLB",
			got:       (L4FlowLogFieldSet{ResourceType: ResourceTypeExternalNetworkLoadBalancerRule}).TimelineType(),
			want:      TimelineTypeExternalL4Passthrough,
			wantLabel: "ext-l4-passthrough",
		},
		// Internal Passthrough NLB maps to int-l4-passthrough.
		{
			desc:      "internal passthrough NLB",
			got:       (L4FlowLogFieldSet{ResourceType: ResourceTypeInternalNetworkLoadBalancerRule}).TimelineType(),
			want:      TimelineTypeInternalL4Passthrough,
			wantLabel: "int-l4-passthrough",
		},
		// External managed Proxy NLB maps to ext-l4-proxy.
		{
			desc: "external managed proxy NLB",
			got: (L4FlowLogFieldSet{
				ResourceType:        ResourceTypeL4ProxyRule,
				LoadBalancingScheme: "EXTERNAL_MANAGED",
			}).TimelineType(),
			want:      TimelineTypeExternalL4Proxy,
			wantLabel: "ext-l4-proxy",
		},
		// Classic external Proxy NLB maps to ext-l4-proxy.
		{
			desc: "external proxy NLB",
			got: (L4FlowLogFieldSet{
				ResourceType:        ResourceTypeL4ProxyRule,
				LoadBalancingScheme: "EXTERNAL",
			}).TimelineType(),
			want:      TimelineTypeExternalL4Proxy,
			wantLabel: "ext-l4-proxy",
		},
		// Internal managed Proxy NLB maps to int-l4-proxy.
		{
			desc: "internal managed proxy NLB",
			got: (L4FlowLogFieldSet{
				ResourceType:        ResourceTypeL4ProxyRule,
				LoadBalancingScheme: "INTERNAL_MANAGED",
			}).TimelineType(),
			want:      TimelineTypeInternalL4Proxy,
			wantLabel: "int-l4-proxy",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("TimelineType() = %v, want %v", tc.got, tc.want)
			}
			if tc.got.GetLabel() != tc.wantLabel {
				t.Errorf("TimelineType().GetLabel() = %q, want %q", tc.got.GetLabel(), tc.wantLabel)
			}
		})
	}
}
