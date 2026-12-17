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
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestMustLBAccessTimeline(t *testing.T) {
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
	wantDefaultPath := builder.TimelineAccumulator.GetPath(servicePath, khifilev6.PathSegment{
		Name: "unknown",
		Type: TimelineTypeLBAccess,
	})
	wantCustomPath := builder.TimelineAccumulator.GetPath(servicePath, khifilev6.PathSegment{
		Name: "lb-access:custom",
		Type: TimelineTypeLBAccess,
	})

	testCases := []struct {
		desc         string
		parent       *khifilev6.TimelinePath
		timelineName string
		want         *khifilev6.TimelinePath
		wantPanicMsg string
	}{
		// Non-empty timelineName creates a child lb-access timeline with that exact name.
		{
			desc:         "custom timeline name under a resource timeline",
			parent:       servicePath,
			timelineName: "lb-access:custom",
			want:         wantCustomPath,
		},
		// Empty timelineName defaults to DefaultLBAccessTimelineName.
		{
			desc:         "empty timeline name defaults to unknown",
			parent:       servicePath,
			timelineName: "",
			want:         wantDefaultPath,
		},
		// Passing a non-Resource parent timeline panics with the expected guard message.
		{
			desc:         "parent timeline is not a resource timeline",
			parent:       namespacePath,
			timelineName: DefaultLBAccessTimelineName,
			wantPanicMsg: "parent timeline path must be Resource type",
		},
		// Passing a nil parent timeline panics with the expected guard message.
		{
			desc:         "parent timeline is nil",
			parent:       nil,
			timelineName: DefaultLBAccessTimelineName,
			wantPanicMsg: "parent timeline path must be Resource type",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if tc.wantPanicMsg != "" {
				defer func() {
					r := recover()
					if r == nil {
						t.Fatalf("MustLBAccessTimeline() did not panic, want panic containing %q", tc.wantPanicMsg)
					}
					if got := fmt.Sprintf("%v", r); !strings.Contains(got, tc.wantPanicMsg) {
						t.Errorf("MustLBAccessTimeline() panicked with %q, want message containing %q", got, tc.wantPanicMsg)
					}
				}()
			}

			got := MustLBAccessTimeline(ctx, tc.parent, tc.timelineName)
			if got != tc.want {
				t.Errorf("MustLBAccessTimeline() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMustLBAccessZoneTimeline(t *testing.T) {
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
	wantZonePath := builder.TimelineAccumulator.GetPath(servicePath, khifilev6.PathSegment{
		Name: "lb-access:us-central1-a",
		Type: TimelineTypeLBAccess,
	})
	wantDefaultPath := builder.TimelineAccumulator.GetPath(servicePath, khifilev6.PathSegment{
		Name: "unknown",
		Type: TimelineTypeLBAccess,
	})

	testCases := []struct {
		desc         string
		parent       *khifilev6.TimelinePath
		zone         string
		want         *khifilev6.TimelinePath
		wantPanicMsg string
	}{
		// Non-empty zone formats the timeline segment name as "lb-access:<zone>".
		{
			desc:   "non-empty zone appends zone suffix",
			parent: servicePath,
			zone:   "us-central1-a",
			want:   wantZonePath,
		},
		// Empty zone falls back to the default "unknown" segment name.
		{
			desc:   "empty zone uses default timeline name",
			parent: servicePath,
			zone:   "",
			want:   wantDefaultPath,
		},
		// Non-Resource parent timeline panics via MustLBAccessTimeline validation.
		{
			desc:         "non-resource parent panics",
			parent:       namespacePath,
			zone:         "us-central1-a",
			wantPanicMsg: "parent timeline path must be Resource type",
		},
		// Nil parent timeline panics via MustLBAccessTimeline validation.
		{
			desc:         "nil parent panics",
			parent:       nil,
			zone:         "us-central1-a",
			wantPanicMsg: "parent timeline path must be Resource type",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if tc.wantPanicMsg != "" {
				defer func() {
					r := recover()
					if r == nil {
						t.Fatalf("MustLBAccessZoneTimeline() did not panic, want panic containing %q", tc.wantPanicMsg)
					}
					if got := fmt.Sprintf("%v", r); !strings.Contains(got, tc.wantPanicMsg) {
						t.Errorf("MustLBAccessZoneTimeline() panicked with %q, want message containing %q", got, tc.wantPanicMsg)
					}
				}()
			}

			got := MustLBAccessZoneTimeline(ctx, tc.parent, tc.zone)
			if got != tc.want {
				t.Errorf("MustLBAccessZoneTimeline() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMustLBFlowTimeline(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	servicePath := builder.TimelineAccumulator.GetPath(nil,
		khifilev6.PathSegment{Name: "test-cluster", Type: inspectioncore.TimelineTypeK8sCluster},
		khifilev6.PathSegment{Name: "core/v1", Type: inspectioncore.TimelineTypeAPIVersion},
		khifilev6.PathSegment{Name: "service", Type: inspectioncore.TimelineTypeKind},
		khifilev6.PathSegment{Name: "default", Type: inspectioncore.TimelineTypeNamespace},
		khifilev6.PathSegment{Name: "my-service", Type: inspectioncore.TimelineTypeResource},
	)
	wantNamedPath := builder.TimelineAccumulator.GetPath(servicePath, khifilev6.PathSegment{
		Name: "service:default/my-service",
		Type: TimelineTypeLBFlow,
	})
	wantDefaultPath := builder.TimelineAccumulator.GetPath(servicePath, khifilev6.PathSegment{
		Name: "unknown",
		Type: TimelineTypeLBFlow,
	})

	testCases := []struct {
		desc         string
		timelineName string
		want         *khifilev6.TimelinePath
	}{
		// Non-empty timelineName creates a child lb-flow timeline with that exact name.
		{desc: "named lb-flow timeline", timelineName: "service:default/my-service", want: wantNamedPath},
		// Empty timelineName defaults to "unknown" under TimelineTypeLBFlow.
		{desc: "empty timeline name defaults to unknown", timelineName: "", want: wantDefaultPath},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := MustLBFlowTimeline(ctx, servicePath, tc.timelineName); got != tc.want {
				t.Errorf("MustLBFlowTimeline() = %v, want %v", got, tc.want)
			}
		})
	}
}
