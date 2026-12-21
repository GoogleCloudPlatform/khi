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

package gcpcommon

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestMustComposerEnvironmentTimeline(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	projectTimeline := MustGCPProjectTimeline(ctx, "test-project")

	testCases := []struct {
		name            string
		parent          *khifilev6.TimelinePath
		environmentName string
		wantPanic       bool
		panicMsg        string
		wantName        string
	}{
		{
			name:            "valid environment name",
			parent:          projectTimeline,
			environmentName: "my-composer-environment",
			wantPanic:       false,
			wantName:        "my-composer-environment",
		},
		{
			name:            "empty environment name",
			parent:          projectTimeline,
			environmentName: "",
			wantPanic:       false,
			wantName:        "unknown",
		},
		{
			name:            "nil project path",
			parent:          nil,
			environmentName: "my-composer-environment",
			wantPanic:       true,
			panicMsg:        "parent timeline path must be GCP Project type",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantPanic {
				defer func() {
					r := recover()
					if r == nil {
						t.Errorf("MustComposerEnvironmentTimeline() did not panic, want panic: %s", tc.panicMsg)
					} else if !strings.Contains(fmt.Sprint(r), tc.panicMsg) {
						t.Errorf("MustComposerEnvironmentTimeline() panic = %v, want panic containing %q", r, tc.panicMsg)
					}
				}()
			}

			got := MustManagedAirflowEnvironmentTimeline(ctx, tc.parent, tc.environmentName)
			if !tc.wantPanic {
				if got == nil {
					t.Fatal("expected timeline path to be not nil")
				}
				if diff := cmp.Diff(tc.wantName, got.Name.Resolve()); diff != "" {
					t.Errorf("MustComposerEnvironmentTimeline() mismatch (-want +got):\n%s", diff)
				}
				if got.Type.GetId() != TimelineTypeManagedAirflowEnvironment.GetId() {
					t.Errorf("MustComposerEnvironmentTimeline().Type = %v, want %v", got.Type, TimelineTypeManagedAirflowEnvironment)
				}
				if got.Parent == nil || got.Parent.Type.GetId() != TimelineTypeGCPProject.GetId() {
					t.Errorf("MustComposerEnvironmentTimeline().Parent = %v, want GCP Project timeline", got.Parent)
				}
			}
		})
	}
}

func TestMustGKEClusterTimeline(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	projectTimeline := MustGCPProjectTimeline(ctx, "test-project")

	testCases := []struct {
		name        string
		parent      *khifilev6.TimelinePath
		clusterName string
		wantPanic   bool
		panicMsg    string
		wantName    string
	}{
		{
			name:        "valid cluster name",
			parent:      projectTimeline,
			clusterName: "my-gke-cluster",
			wantPanic:   false,
			wantName:    "my-gke-cluster",
		},
		{
			name:        "empty cluster name",
			parent:      projectTimeline,
			clusterName: "",
			wantPanic:   false,
			wantName:    "unknown",
		},
		{
			name:        "nil project path",
			parent:      nil,
			clusterName: "my-gke-cluster",
			wantPanic:   true,
			panicMsg:    "parent timeline path must be GCP Project type",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantPanic {
				defer func() {
					r := recover()
					if r == nil {
						t.Error("expected panic but did not panic")
					} else {
						errStr := fmt.Sprintf("%v", r)
						if !strings.Contains(errStr, tc.panicMsg) {
							t.Errorf("expected panic message to contain %q, got %q", tc.panicMsg, errStr)
						}
					}
				}()
			}

			got := MustGKEClusterTimeline(ctx, tc.parent, tc.clusterName)
			if !tc.wantPanic {
				if got == nil {
					t.Fatal("expected timeline path to be not nil")
				}
				if diff := cmp.Diff(tc.wantName, got.Name.Resolve()); diff != "" {
					t.Errorf("MustGKEClusterTimeline() mismatch (-want +got):\n%s", diff)
				}
			}
		})
	}
}

func TestMustGKENodePoolTimeline(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	projectTimeline := MustGCPProjectTimeline(ctx, "test-project")
	gkeClusterTimeline := MustGKEClusterTimeline(ctx, projectTimeline, "test-gke-cluster")
	invalidParentTimeline := builder.TimelineAccumulator.GetPath(nil, khifilev6.PathSegment{
		Name: "invalid",
		Type: TimelineTypeOperation,
	})

	testCases := []struct {
		name         string
		parent       *khifilev6.TimelinePath
		nodePoolName string
		wantPanic    bool
		panicMsg     string
		wantName     string
	}{
		{
			name:         "valid nodepool name",
			parent:       gkeClusterTimeline,
			nodePoolName: "default-pool",
			wantPanic:    false,
			wantName:     "default-pool",
		},
		{
			name:         "invalid parent type",
			parent:       invalidParentTimeline,
			nodePoolName: "default-pool",
			wantPanic:    true,
			panicMsg:     "parent timeline path must be GKE type",
		},
		{
			name:         "empty nodepool name",
			parent:       gkeClusterTimeline,
			nodePoolName: "",
			wantPanic:    false,
			wantName:     "unknown",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantPanic {
				defer func() {
					r := recover()
					if r == nil {
						t.Error("expected panic but did not panic")
					} else {
						errStr := fmt.Sprintf("%v", r)
						if !strings.Contains(errStr, tc.panicMsg) {
							t.Errorf("expected panic message to contain %q, got %q", tc.panicMsg, errStr)
						}
					}
				}()
			}

			got := MustGKENodePoolTimeline(ctx, tc.parent, tc.nodePoolName)
			if !tc.wantPanic {
				if got == nil {
					t.Fatal("expected timeline path to be not nil")
				}
				if diff := cmp.Diff(tc.wantName, got.Name.Resolve()); diff != "" {
					t.Errorf("MustGKENodePoolTimeline() mismatch (-want +got):\n%s", diff)
				}
				if got.Parent == nil || got.Parent.Type.GetId() != TimelineTypeGKENodePools.GetId() {
					t.Errorf("expected parent of NodePool timeline to be NodePools category timeline, got %v", got.Parent)
				}
				if got.Parent.Parent != tc.parent {
					t.Errorf("expected parent of NodePools category timeline to be the GKE cluster timeline, got %v", got.Parent.Parent)
				}
			}
		})
	}
}

func TestMustGCPOperationTimeline(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	projectTimeline := MustGCPProjectTimeline(ctx, "test-project")
	gkeClusterTimeline := MustGKEClusterTimeline(ctx, projectTimeline, "test-gke-cluster")

	testCases := []struct {
		name            string
		parent          *khifilev6.TimelinePath
		shortMethodName string
		operationID     string
		wantPanic       bool
		panicMsg        string
		wantName        string
	}{
		{
			name:            "valid inputs",
			parent:          gkeClusterTimeline,
			shortMethodName: "CreateMesh",
			operationID:     "op1",
			wantPanic:       false,
			wantName:        "CreateMesh-op1",
		},
		{
			name:            "nil parent",
			parent:          nil,
			shortMethodName: "CreateMesh",
			operationID:     "op1",
			wantPanic:       true,
			panicMsg:        "parent timeline path must not be nil",
		},
		{
			name:            "empty shortMethodName",
			parent:          gkeClusterTimeline,
			shortMethodName: "",
			operationID:     "op1",
			wantPanic:       false,
			wantName:        "unknown-op1",
		},
		{
			name:            "empty operationID",
			parent:          gkeClusterTimeline,
			shortMethodName: "CreateMesh",
			operationID:     "",
			wantPanic:       false,
			wantName:        "CreateMesh-unknown",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantPanic {
				defer func() {
					r := recover()
					if r == nil {
						t.Error("expected panic but did not panic")
					} else {
						errStr := fmt.Sprintf("%v", r)
						if !strings.Contains(errStr, tc.panicMsg) {
							t.Errorf("expected panic message to contain %q, got %q", tc.panicMsg, errStr)
						}
					}
				}()
			}

			got := MustGCPOperationTimeline(ctx, tc.parent, tc.shortMethodName, tc.operationID)
			if !tc.wantPanic {
				if got == nil {
					t.Fatal("expected timeline path to be not nil")
				}
				if diff := cmp.Diff(tc.wantName, got.Name.Resolve()); diff != "" {
					t.Errorf("MustGCPOperationTimeline() mismatch (-want +got):\n%s", diff)
				}
			}
		})
	}
}

func TestMustGCPProjectTimeline(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	testCases := []struct {
		name      string
		projectID string
		wantName  string
	}{
		{
			name:      "valid project",
			projectID: "my-project",
			wantName:  "my-project",
		},
		{
			name:      "empty project",
			projectID: "",
			wantName:  "unknown",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := MustGCPProjectTimeline(ctx, tc.projectID)
			if got == nil {
				t.Fatal("expected timeline path to be not nil")
			}
			if diff := cmp.Diff(tc.wantName, got.Name.Resolve()); diff != "" {
				t.Errorf("MustGCPProjectTimeline() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestMustGCPLocationTimeline verifies location path creation under a project, empty-name fallback, and parent-type panic guards.
func TestMustGCPLocationTimeline(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	projectTimeline := MustGCPProjectTimeline(ctx, "test-project")
	invalidParentTimeline := builder.TimelineAccumulator.GetPath(nil, khifilev6.PathSegment{
		Name: "invalid",
		Type: TimelineTypeOperation,
	})

	testCases := []struct {
		name      string
		parent    *khifilev6.TimelinePath
		location  string
		wantPanic bool
		panicMsg  string
		wantName  string
	}{
		// Valid location under a project creates a location child segment with the supplied name.
		{
			name:     "valid location",
			parent:   projectTimeline,
			location: "us-central1",
			wantName: "us-central1",
		},
		// Non-project parent triggers a panic guarding the timeline hierarchy.
		{
			name:      "invalid parent type",
			parent:    invalidParentTimeline,
			location:  "global",
			wantPanic: true,
			panicMsg:  "parent timeline path must be GCPProject type",
		},
		// Nil parent triggers a panic guarding the timeline hierarchy.
		{
			name:      "nil parent",
			parent:    nil,
			location:  "global",
			wantPanic: true,
			panicMsg:  "parent timeline path must be GCPProject type",
		},
		// Empty location defaults to "unknown".
		{
			name:     "empty location",
			parent:   projectTimeline,
			location: "",
			wantName: "unknown",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantPanic {
				defer func() {
					r := recover()
					if r == nil {
						t.Error("expected panic but did not panic")
					} else if errStr := fmt.Sprintf("%v", r); !strings.Contains(errStr, tc.panicMsg) {
						t.Errorf("expected panic message to contain %q, got %q", tc.panicMsg, errStr)
					}
				}()
			}

			got := MustGCPLocationTimeline(ctx, tc.parent, tc.location)
			if !tc.wantPanic {
				if got == nil {
					t.Fatal("expected timeline path to be not nil")
				}
				if got.Parent != tc.parent {
					t.Errorf("got parent %v, want %v", got.Parent, tc.parent)
				}
				if got.Type.GetId() != TimelineTypeGCPLocation.GetId() {
					t.Errorf("got type %v, want %v", got.Type, TimelineTypeGCPLocation)
				}
				if gotName := got.Name.Resolve(); gotName != tc.wantName {
					t.Errorf("MustGCPLocationTimeline() name = %q, want %q", gotName, tc.wantName)
				}
			}
		})
	}
}

// TestMustGCPResourceTypeTimeline verifies resource-type path creation under either a project or location parent and panic guards for other parent types.
func TestMustGCPResourceTypeTimeline(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	projectTimeline := MustGCPProjectTimeline(ctx, "test-project")
	locationTimeline := MustGCPLocationTimeline(ctx, projectTimeline, "global")
	invalidParentTimeline := builder.TimelineAccumulator.GetPath(nil, khifilev6.PathSegment{
		Name: "invalid",
		Type: TimelineTypeOperation,
	})

	testCases := []struct {
		name         string
		parent       *khifilev6.TimelinePath
		resourceType string
		wantPanic    bool
		panicMsg     string
		wantName     string
	}{
		// Project parent produces a resource type timeline directly under the project.
		{
			name:         "valid type under project",
			parent:       projectTimeline,
			resourceType: "meshes",
			wantPanic:    false,
			wantName:     "meshes",
		},
		// Location parent produces a resource type timeline nested under the location.
		{
			name:         "valid type under location",
			parent:       locationTimeline,
			resourceType: "backendServices",
			wantPanic:    false,
			wantName:     "backendServices",
		},
		// Non-project/non-location parent panics with the expected guard message.
		{
			name:         "invalid parent type",
			parent:       invalidParentTimeline,
			resourceType: "meshes",
			wantPanic:    true,
			panicMsg:     "parent timeline path must be GCPProject or GCPLocation type",
		},
		// Empty resource type defaults to "unknown".
		{
			name:         "empty resource type",
			parent:       projectTimeline,
			resourceType: "",
			wantPanic:    false,
			wantName:     "unknown",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantPanic {
				defer func() {
					r := recover()
					if r == nil {
						t.Error("expected panic but did not panic")
					} else {
						errStr := fmt.Sprintf("%v", r)
						if !strings.Contains(errStr, tc.panicMsg) {
							t.Errorf("expected panic message to contain %q, got %q", tc.panicMsg, errStr)
						}
					}
				}()
			}

			got := MustGCPResourceTypeTimeline(ctx, tc.parent, tc.resourceType)
			if !tc.wantPanic {
				if got == nil {
					t.Fatal("expected timeline path to be not nil")
				}
				if got.Parent != tc.parent {
					t.Errorf("got parent %v, want %v", got.Parent, tc.parent)
				}
				if gotName := got.Name.Resolve(); gotName != tc.wantName {
					t.Errorf("MustGCPResourceTypeTimeline() name = %q, want %q", gotName, tc.wantName)
				}
			}
		})
	}
}

func TestMustGCPResourceTimeline(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	projectTimeline := MustGCPProjectTimeline(ctx, "test-project")
	resourceTypeTimeline := MustGCPResourceTypeTimeline(ctx, projectTimeline, "meshes")
	invalidParentTimeline := builder.TimelineAccumulator.GetPath(nil, khifilev6.PathSegment{
		Name: "invalid",
		Type: TimelineTypeOperation,
	})

	testCases := []struct {
		name         string
		parent       *khifilev6.TimelinePath
		resourceName string
		wantPanic    bool
		panicMsg     string
		wantName     string
	}{
		{
			name:         "valid resource name",
			parent:       resourceTypeTimeline,
			resourceName: "my-mesh",
			wantPanic:    false,
			wantName:     "my-mesh",
		},
		{
			name:         "invalid parent type",
			parent:       invalidParentTimeline,
			resourceName: "my-mesh",
			wantPanic:    true,
			panicMsg:     "parent timeline path must be GCPResourceType type",
		},
		{
			name:         "empty resource name",
			parent:       resourceTypeTimeline,
			resourceName: "",
			wantPanic:    false,
			wantName:     "unknown",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantPanic {
				defer func() {
					r := recover()
					if r == nil {
						t.Error("expected panic but did not panic")
					} else {
						errStr := fmt.Sprintf("%v", r)
						if !strings.Contains(errStr, tc.panicMsg) {
							t.Errorf("expected panic message to contain %q, got %q", tc.panicMsg, errStr)
						}
					}
				}()
			}

			got := MustGCPResourceTimeline(ctx, tc.parent, tc.resourceName)
			if !tc.wantPanic {
				if got == nil {
					t.Fatal("expected timeline path to be not nil")
				}
				if gotName := got.Name.Resolve(); gotName != tc.wantName {
					t.Errorf("MustGCPResourceTimeline() name = %q, want %q", gotName, tc.wantName)
				}
				if got.Type.GetId() != TimelineTypeGCPResource.GetId() {
					t.Errorf("MustGCPResourceTimeline() type ID = %d, want fallback %d", got.Type.GetId(), TimelineTypeGCPResource.GetId())
				}
			}
		})
	}
}

// TestGCPResourceTimelineType verifies that all 15 Compute Engine LB collections map to distinct height-1.0 timeline types and unregistered collections fall back to TimelineTypeGCPResource.
func TestGCPResourceTimelineType(t *testing.T) {
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	locationPath := MustGCPLocationTimeline(ctx, MustGCPProjectTimeline(ctx, "test-project"), "global")

	wantTypes := map[string]*pb.TimelineType{
		"forwardingRules":    TimelineTypeGCPForwardingRule,
		"addresses":          TimelineTypeGCPAddress,
		"urlMaps":            TimelineTypeGCPURLMap,
		"targetHttpProxies":  TimelineTypeGCPTargetHTTPProxy,
		"targetHttpsProxies": TimelineTypeGCPTargetHTTPSProxy,
		"targetTcpProxies":   TimelineTypeGCPTargetTCPProxy,
		"targetSslProxies":   TimelineTypeGCPTargetSSLProxy,
		"backendServices":    TimelineTypeGCPBackendService,
		"targetPools":        TimelineTypeGCPTargetPool,
		"instanceGroups":     TimelineTypeGCPInstanceGroup,
		"healthChecks":       TimelineTypeGCPHealthCheck,
		"httpHealthChecks":   TimelineTypeGCPHTTPHealthCheck,
		"firewalls":          TimelineTypeGCPFirewall,
		"securityPolicies":   TimelineTypeGCPSecurityPolicy,
		"sslCertificates":    TimelineTypeGCPSSLCertificate,
	}

	seenIDs := make(map[uint32]string, len(wantTypes))
	seenLabels := make(map[string]string, len(wantTypes))
	for collection, want := range wantTypes {
		// Known collections map to distinct, height-1.0 timeline types and propagate through MustGCPResourceTimeline.
		got := GCPResourceTimelineType(collection)
		if got.GetId() != want.GetId() {
			t.Errorf("GCPResourceTimelineType(%q) id = %d, want %d", collection, got.GetId(), want.GetId())
		}
		if got.GetHeight() != 1.0 {
			t.Errorf("GCPResourceTimelineType(%q) height = %v, want 1.0", collection, got.GetHeight())
		}
		if prev, dup := seenIDs[got.GetId()]; dup {
			t.Errorf("GCPResourceTimelineType(%q) shares id %d with %q", collection, got.GetId(), prev)
		}
		seenIDs[got.GetId()] = collection
		if prev, dup := seenLabels[got.GetLabel()]; dup {
			t.Errorf("GCPResourceTimelineType(%q) shares label %q with %q", collection, got.GetLabel(), prev)
		}
		seenLabels[got.GetLabel()] = collection

		typePath := MustGCPResourceTypeTimeline(ctx, locationPath, collection)
		resPath := MustGCPResourceTimeline(ctx, typePath, "res-1")
		if resPath.Type.GetId() != want.GetId() {
			t.Errorf("MustGCPResourceTimeline(%q) type id = %d, want %d", collection, resPath.Type.GetId(), want.GetId())
		}
	}

	// Unregistered collections fall back to TimelineTypeGCPResource.
	if got := GCPResourceTimelineType("meshes"); got.GetId() != TimelineTypeGCPResource.GetId() {
		t.Errorf("GCPResourceTimelineType(meshes) id = %d, want fallback %d", got.GetId(), TimelineTypeGCPResource.GetId())
	}
}
