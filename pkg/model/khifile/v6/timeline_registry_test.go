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

package khifilev6

import (
	"errors"
	"sync"
	"testing"

	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
)

func TestTimelineRegistry_GetBuilder(t *testing.T) {
	idGen := id.NewGenerator()
	internPool := NewTestInternPool(idGen)
	pool := NewTimelinePathPool(idGen, internPool)

	id := uint32(1)
	typeA := &pb.TimelineType{Id: &id}

	path1 := pool.Get(nil, PathSegment{Name: "path1", Type: typeA})
	path2 := pool.Get(nil, PathSegment{Name: "path2", Type: typeA})

	testCases := []struct {
		name string
		test func(t *testing.T, registry *TimelineRegistry)
	}{
		{
			name: "should return identical builder for same path",
			test: func(t *testing.T, registry *TimelineRegistry) {
				b1 := registry.GetBuilder(path1)
				b2 := registry.GetBuilder(path1)

				if b1 != b2 {
					t.Errorf("expected identical builder pointers for same path")
				}
				if b1.Path != path1 {
					t.Errorf("expected builder to hold the correct path")
				}
				if b1.TimelineItemsID == 0 {
					t.Errorf("expected builder to have a valid TimelineItemsID")
				}
			},
		},
		{
			name: "should return different builder for different paths",
			test: func(t *testing.T, registry *TimelineRegistry) {
				b1 := registry.GetBuilder(path1)
				b2 := registry.GetBuilder(path2)

				if b1 == b2 {
					t.Errorf("expected different builder pointers for different paths")
				}
			},
		},
		{
			name: "should handle concurrent builder creation safely",
			test: func(t *testing.T, registry *TimelineRegistry) {
				const numGoroutines = 100
				var wg sync.WaitGroup
				wg.Add(numGoroutines)

				results := make([]*TimelineBuilder, numGoroutines)
				for i := 0; i < numGoroutines; i++ {
					go func(idx int) {
						defer wg.Done()
						results[idx] = registry.GetBuilder(path1)
					}(i)
				}
				wg.Wait()

				first := results[0]
				for i := 1; i < numGoroutines; i++ {
					if results[i] != first {
						t.Errorf("expected all concurrent calls to return the exact same builder pointer, mismatch at index %d", i)
					}
				}
			},
		},
		{
			name: "should resolve alias to target builder",
			test: func(t *testing.T, registry *TimelineRegistry) {
				if err := registry.SetAlias(path1, path2); err != nil {
					t.Fatalf("failed to set alias: %v", err)
				}
				b1 := registry.GetBuilder(path1)
				b2 := registry.GetBuilder(path2)

				if b1 != b2 {
					t.Errorf("expected alias path to resolve to target builder")
				}
				if b1.Path != path2 {
					t.Errorf("expected builder accessed via alias to hold target path, got %v, want %v", b1.Path, path2)
				}
			},
		},
		{
			name: "should return error if setting alias on path with attached builder",
			test: func(t *testing.T, registry *TimelineRegistry) {
				// Force attaching a builder to path1
				_ = registry.GetBuilder(path1)

				err := registry.SetAlias(path1, path2)
				if err == nil {
					t.Errorf("expected SetAlias to return an error when alias already has a builder")
				}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Use a fresh registry for each test case
			serverPool := NewTestServerInternPool(internPool, idGen)
			registry := NewTimelineRegistry(idGen, internPool, serverPool)
			tc.test(t, registry)
		})
	}
}

// TestTimelineRegistry_SetAlias verifies self-aliasing, idempotent aliasing, and diagnostic errors wrapping ErrTimelineAliasConflict on collisions.
func TestTimelineRegistry_SetAlias(t *testing.T) {
	idGen := id.NewGenerator()
	internPool := NewTestInternPool(idGen)
	pool := NewTimelinePathPool(idGen, internPool)

	ownsID := uint32(1)
	ownsLabel := "owns"
	ownsType := &pb.TimelineType{
		Id:    &ownsID,
		Label: &ownsLabel,
	}

	resourceID := uint32(2)
	resourceLabel := "resource"
	resourceType := &pb.TimelineType{
		Id:    &resourceID,
		Label: &resourceLabel,
	}

	subresourceID := uint32(3)
	subresourceLabel := "subresource"
	subresourceType := &pb.TimelineType{
		Id:    &subresourceID,
		Label: &subresourceLabel,
	}

	ownerPath := pool.Get(nil, PathSegment{Name: "my-deploy", Type: resourceType})
	aliasPath := pool.Get(ownerPath, PathSegment{Name: "my-rs[kind:replicaset]", Type: ownsType})
	targetPath := pool.Get(nil, PathSegment{Name: "my-rs", Type: resourceType})
	subresourcePath := pool.Get(targetPath, PathSegment{Name: "scale", Type: subresourceType})

	testCases := []struct {
		name           string
		setup          func(r *TimelineRegistry)
		alias          *TimelinePath
		target         *TimelinePath
		wantConflict   bool
		wantErrMessage string
		wantResolved   *TimelinePath
	}{
		// Succeeds as a no-op when aliasPath and targetPath are identical.
		{
			name:         "self alias succeeds",
			alias:        targetPath,
			target:       targetPath,
			wantResolved: targetPath,
		},
		// Succeeds idempotently when aliasPath is already aliased to the same targetPath.
		{
			name: "idempotent repeated alias succeeds",
			setup: func(r *TimelineRegistry) {
				if err := r.SetAlias(aliasPath, targetPath); err != nil {
					t.Fatalf("setup SetAlias() failed: %v", err)
				}
			},
			alias:        aliasPath,
			target:       targetPath,
			wantResolved: targetPath,
		},
		// Returns ErrTimelineAliasConflict with alias, existing, and target paths when aliasPath already has its own builder attached.
		{
			name: "conflict when alias already has own builder",
			setup: func(r *TimelineRegistry) {
				if got := r.GetBuilder(aliasPath); got.Path != aliasPath {
					t.Fatalf("setup GetBuilder(aliasPath).Path = %q, want %q", got.Path, aliasPath)
				}
			},
			alias:          aliasPath,
			target:         targetPath,
			wantConflict:   true,
			wantErrMessage: `timeline registry: cannot set alias on a path that already has a builder attached: alias="[resource] my-deploy > [owns] my-rs[kind:replicaset]", existing="[resource] my-deploy > [owns] my-rs[kind:replicaset]", target="[resource] my-rs"`,
			wantResolved:   aliasPath,
		},
		// Returns ErrTimelineAliasConflict with existing target and requested target paths when aliasPath is already aliased to a different target.
		{
			name: "conflict when alias already points to different target",
			setup: func(r *TimelineRegistry) {
				if err := r.SetAlias(aliasPath, targetPath); err != nil {
					t.Fatalf("setup SetAlias() failed: %v", err)
				}
			},
			alias:          aliasPath,
			target:         subresourcePath,
			wantConflict:   true,
			wantErrMessage: `timeline registry: cannot set alias on a path that already has a builder attached: alias="[resource] my-deploy > [owns] my-rs[kind:replicaset]", existing="[resource] my-rs", target="[resource] my-rs > [subresource] scale"`,
			wantResolved:   targetPath,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			serverPool := NewTestServerInternPool(internPool, idGen)
			registry := NewTimelineRegistry(idGen, internPool, serverPool)
			if tc.setup != nil {
				tc.setup(registry)
			}

			err := registry.SetAlias(tc.alias, tc.target)

			if tc.wantConflict {
				if !errors.Is(err, ErrTimelineAliasConflict) {
					t.Fatalf("SetAlias() error = %v, want errors.Is(_, ErrTimelineAliasConflict)", err)
				}
				if got := err.Error(); got != tc.wantErrMessage {
					t.Errorf("SetAlias() error = %q, want %q", got, tc.wantErrMessage)
				}
			} else if err != nil {
				t.Fatalf("SetAlias() returned unexpected error: %v", err)
			}

			if gotPath := registry.GetBuilder(tc.alias).Path; gotPath != tc.wantResolved {
				t.Errorf("GetBuilder(alias).Path = %q, want %q", gotPath, tc.wantResolved)
			}
		})
	}
}
