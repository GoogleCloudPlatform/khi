// Copyright 2025 Google LLC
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

package inspectiontaskbase

import (
	"context"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestDefineCachedTask(t *testing.T) {
	sourceTaskID := taskid.NewDefaultImplementationID[string]("source")
	taskID := taskid.NewDefaultImplementationID[int]("cached-task")

	newTask := func(scope CacheScope, computeCount *int, failFirst bool) coretask.Task[int] {
		return DefineCachedTask(taskID, func(b *coretask.Binder) CachedTaskSpec[int] {
			source := coretask.Use(b, sourceTaskID.Ref())
			return CachedTaskSpec[int]{
				Scope:       scope,
				InputDigest: source.Get,
				Compute: func(ctx context.Context) (int, error) {
					*computeCount++
					if failFirst && *computeCount == 1 {
						return 0, errors.New("simulated compute failure")
					}
					return *computeCount, nil
				},
			}
		})
	}

	testCases := []struct {
		name             string
		scope            CacheScope
		secondInput      string
		newInspection    bool
		failFirst        bool
		wantFirstErr     bool
		want             []int
		wantComputeCount int
	}{
		{
			name:             "inspection scope, same input in the same inspection",
			scope:            CacheScopeInspection,
			secondInput:      "input-a",
			newInspection:    false,
			failFirst:        false,
			wantFirstErr:     false,
			want:             []int{1, 1},
			wantComputeCount: 1,
		},
		{
			name:             "inspection scope, different input",
			scope:            CacheScopeInspection,
			secondInput:      "input-b",
			newInspection:    false,
			failFirst:        false,
			wantFirstErr:     false,
			want:             []int{1, 2},
			wantComputeCount: 2,
		},
		{
			name:             "inspection scope, same input in a new inspection",
			scope:            CacheScopeInspection,
			secondInput:      "input-a",
			newInspection:    true,
			failFirst:        false,
			wantFirstErr:     false,
			want:             []int{1, 2},
			wantComputeCount: 2,
		},
		{
			name:             "global scope, same input in a new inspection",
			scope:            CacheScopeGlobal,
			secondInput:      "input-a",
			newInspection:    true,
			failFirst:        false,
			wantFirstErr:     false,
			want:             []int{1, 1},
			wantComputeCount: 1,
		},
		{
			name:             "compute error is not cached",
			scope:            CacheScopeInspection,
			secondInput:      "input-a",
			newInspection:    false,
			failFirst:        true,
			wantFirstErr:     true,
			want:             []int{2},
			wantComputeCount: 2,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			computeCount := 0
			task := newTask(tc.scope, &computeCount, tc.failFirst)

			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			res1, _, err1 := inspectiontest.Run(t, ctx, task, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.Given(sourceTaskID.Ref(), "input-a"),
			)
			if tc.wantFirstErr {
				if err1 == nil {
					t.Fatalf("first run expected error, got nil")
				}
			} else if err1 != nil {
				t.Fatalf("first run failed: %v", err1)
			}

			secondCtx := ctx
			if tc.newInspection {
				secondCtx = inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
				globalSharedMap := khictx.MustGetValue(ctx, inspectioncore.GlobalSharedMap)
				secondCtx = khictx.WithValue(secondCtx, inspectioncore.GlobalSharedMap, globalSharedMap)
			}

			res2, _, err2 := inspectiontest.Run(t, secondCtx, task, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.Given(sourceTaskID.Ref(), tc.secondInput),
			)
			if err2 != nil {
				t.Fatalf("second run failed: %v", err2)
			}

			var gotResults []int
			if !tc.wantFirstErr {
				gotResults = append(gotResults, res1)
			}
			gotResults = append(gotResults, res2)

			if diff := cmp.Diff(tc.want, gotResults); diff != "" {
				t.Errorf("results mismatch (-want +got):\n%s", diff)
			}
			if computeCount != tc.wantComputeCount {
				t.Errorf("compute count = %d, want %d", computeCount, tc.wantComputeCount)
			}
		})
	}

	t.Run("declares required input on source reference", func(t *testing.T) {
		task := newTask(CacheScopeInspection, new(int), false)
		wantInputs := []string{"required source"}
		if diff := cmp.Diff(wantInputs, describeInputs(task.Inputs())); diff != "" {
			t.Errorf("Inputs() mismatch (-want +got):\n%s", diff)
		}
	})
}

// TestEffectiveInputDigest verifies length-prefixed digest framing, nil/empty provider handling, and collision freedom across version boundaries.
func TestEffectiveInputDigest(t *testing.T) {
	staticProvider := func(v string) inspectioncore.CacheVersionProvider {
		return func() string { return v }
	}
	emptySlice := []inspectioncore.CacheVersionProvider{}
	onlyNilSlice := []inspectioncore.CacheVersionProvider{nil, nil}
	singleEmptyToken := []inspectioncore.CacheVersionProvider{staticProvider("")}
	twoEmptyTokens := []inspectioncore.CacheVersionProvider{staticProvider(""), staticProvider("")}
	splitAB := []inspectioncore.CacheVersionProvider{staticProvider("a"), staticProvider("bc")}
	splitABC := []inspectioncore.CacheVersionProvider{staticProvider("ab"), staticProvider("c")}
	mixedNilProviders := []inspectioncore.CacheVersionProvider{nil, staticProvider("v1"), nil, staticProvider("v2")}
	baseSplit1 := []inspectioncore.CacheVersionProvider{staticProvider("bc")}
	baseSplit2 := []inspectioncore.CacheVersionProvider{staticProvider("c")}

	testCases := []struct {
		name         string
		baseDigest   string
		setKey       bool
		providersPtr *[]inspectioncore.CacheVersionProvider
		want         string
	}{
		// Returns baseDigest directly when CacheVersionProvidersContextKey is absent.
		{
			name:       "absent context key returns base digest",
			baseDigest: "input-a",
			setKey:     false,
			want:       "input-a",
		},
		// Returns baseDigest directly when CacheVersionProvidersContextKey holds a nil slice pointer.
		{
			name:         "nil slice pointer returns base digest",
			baseDigest:   "input-a",
			setKey:       true,
			providersPtr: nil,
			want:         "input-a",
		},
		// Returns baseDigest directly when the registered provider slice is empty.
		{
			name:         "empty provider slice returns base digest",
			baseDigest:   "input-a",
			setKey:       true,
			providersPtr: &emptySlice,
			want:         "input-a",
		},
		// Returns baseDigest directly when all registered provider entries are nil.
		{
			name:         "all-nil providers return base digest",
			baseDigest:   "input-a",
			setKey:       true,
			providersPtr: &onlyNilSlice,
			want:         "input-a",
		},
		// Skips nil providers and frames remaining providers with explicit lengths.
		{
			name:         "skips nil entries and frames active providers",
			baseDigest:   "base",
			setKey:       true,
			providersPtr: &mixedNilProviders,
			want:         "4:base2:v12:v2",
		},
		// Distinguishes ["a", "bc"] from ["ab", "c"] using length prefixes.
		{
			name:         "frames a followed by bc",
			baseDigest:   "x",
			setKey:       true,
			providersPtr: &splitAB,
			want:         "1:x1:a2:bc",
		},
		// Produces a distinct digest for ["ab", "c"] compared to ["a", "bc"].
		{
			name:         "frames ab followed by c",
			baseDigest:   "x",
			setKey:       true,
			providersPtr: &splitABC,
			want:         "1:x2:ab1:c",
		},
		// Distinguishes base="a", token="bc" from base="ab", token="c".
		{
			name:         "frames base a with token bc",
			baseDigest:   "a",
			setKey:       true,
			providersPtr: &baseSplit1,
			want:         "1:a2:bc",
		},
		// Produces a distinct digest for base="ab", token="c".
		{
			name:         "frames base ab with token c",
			baseDigest:   "ab",
			setKey:       true,
			providersPtr: &baseSplit2,
			want:         "2:ab1:c",
		},
		// Distinguishes one empty version token from two empty version tokens.
		{
			name:         "frames single empty token",
			baseDigest:   "x",
			setKey:       true,
			providersPtr: &singleEmptyToken,
			want:         "1:x0:",
		},
		// Produces a distinct digest for two empty version tokens.
		{
			name:         "frames two empty tokens",
			baseDigest:   "x",
			setKey:       true,
			providersPtr: &twoEmptyTokens,
			want:         "1:x0:0:",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			if tc.setKey {
				ctx = khictx.WithValue(ctx, inspectioncore.CacheVersionProvidersContextKey, tc.providersPtr)
			}
			got := effectiveInputDigest(ctx, tc.baseDigest)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("effectiveInputDigest() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestDefineCachedTask_CacheVersionProviders verifies cache invalidation across scopes, multi-provider composition, boundary collision prevention, nil provider safety, and GlobalSharedMap preservation.
func TestDefineCachedTask_CacheVersionProviders(t *testing.T) {
	taskID := taskid.NewDefaultImplementationID[int]("versioned-cached-task")
	formHistoryKey := typedmap.NewTypedKey[string]("text-form-pv-test")

	newCounterTask := func(scope CacheScope, computeCount *int) coretask.Task[int] {
		return DefineCachedTask(taskID, func(b *coretask.Binder) CachedTaskSpec[int] {
			return CachedTaskSpec[int]{
				Scope: scope,
				InputDigest: func(_ context.Context) string {
					return "fixed-input"
				},
				Compute: func(_ context.Context) (int, error) {
					*computeCount++
					return *computeCount, nil
				},
			}
		})
	}

	runStep := func(t *testing.T, ctx context.Context, task coretask.Task[int]) int {
		t.Helper()
		res, _, err := inspectiontest.Run(t, ctx, task, inspectioncore.TaskModeRun, map[string]any{})
		if err != nil {
			t.Fatalf("inspectiontest.Run() unexpected error: %v", err)
		}
		return res
	}

	testCases := []struct {
		name            string
		scope           CacheScope
		newInspection   bool
		includeNil      bool
		versionSequence [][2]string
		wantResults     []int
	}{
		// Recomputes in CacheScopeInspection when a single provider changes and hits cache while unchanged.
		{
			name:            "inspection scope recomputes on single provider change",
			scope:           CacheScopeInspection,
			newInspection:   false,
			versionSequence: [][2]string{{"v1", "e1"}, {"v1", "e1"}, {"v2", "e1"}},
			wantResults:     []int{1, 1, 2},
		},
		// Recomputes in CacheScopeGlobal across inspections when either provider changes and hits cache when both are unchanged.
		{
			name:            "global scope recomputes when either of multiple providers changes",
			scope:           CacheScopeGlobal,
			newInspection:   true,
			versionSequence: [][2]string{{"v1", "e1"}, {"v1", "e1"}, {"v2", "e1"}, {"v2", "e1"}, {"v2", "e2"}},
			wantResults:     []int{1, 1, 2, 2, 3},
		},
		// Avoids false cache hits across ambiguous token boundaries such as ["a", "bc"] vs ["ab", "c"].
		{
			name:            "boundary ambiguity does not false-hit cache",
			scope:           CacheScopeGlobal,
			newInspection:   true,
			versionSequence: [][2]string{{"a", "bc"}, {"ab", "c"}},
			wantResults:     []int{1, 2},
		},
		// Safely ignores nil providers mixed into the slice while still invalidating on active provider changes.
		{
			name:            "nil providers are safely ignored",
			scope:           CacheScopeInspection,
			newInspection:   false,
			includeNil:      true,
			versionSequence: [][2]string{{"v1", "e1"}, {"v1", "e1"}, {"v2", "e1"}},
			wantResults:     []int{1, 1, 2},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			computeCount := 0
			task := newCounterTask(tc.scope, &computeCount)

			var v1, v2 string
			providers := []inspectioncore.CacheVersionProvider{
				func() string { return v1 },
				func() string { return v2 },
			}
			if tc.includeNil {
				providers = []inspectioncore.CacheVersionProvider{nil, providers[0], nil, providers[1], nil}
			}

			baseCtx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			baseCtx = khictx.WithValue(baseCtx, inspectioncore.CacheVersionProvidersContextKey, &providers)
			initialGlobalMap := khictx.MustGetValue(baseCtx, inspectioncore.GlobalSharedMap)
			typedmap.Set(initialGlobalMap, formHistoryKey, "saved-form-value")

			gotResults := make([]int, 0, len(tc.versionSequence))
			for i, pair := range tc.versionSequence {
				v1, v2 = pair[0], pair[1]
				runCtx := baseCtx
				if tc.newInspection && i > 0 {
					runCtx = inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
					runCtx = khictx.WithValue(runCtx, inspectioncore.GlobalSharedMap, initialGlobalMap)
					runCtx = khictx.WithValue(runCtx, inspectioncore.CacheVersionProvidersContextKey, &providers)
				}
				gotResults = append(gotResults, runStep(t, runCtx, task))
			}

			if diff := cmp.Diff(tc.wantResults, gotResults); diff != "" {
				t.Errorf("results mismatch (-want +got):\n%s", diff)
			}
			if gotGlobalMap := khictx.MustGetValue(baseCtx, inspectioncore.GlobalSharedMap); gotGlobalMap != initialGlobalMap {
				t.Error("expected GlobalSharedMap pointer to remain unchanged across version updates")
			}
			if gotHistory, found := typedmap.Get(initialGlobalMap, formHistoryKey); !found || gotHistory != "saved-form-value" {
				t.Errorf("GlobalSharedMap unrelated entry = (%q, %v), want (%q, true)", gotHistory, found, "saved-form-value")
			}
		})
	}
}

// TestDefineCachedTask_ReplaysPendingApprovalsOnCacheHit verifies a cache hit replays pending approvals recorded during the initial Compute without re-invoking Compute.
func TestDefineCachedTask_ReplaysPendingApprovalsOnCacheHit(t *testing.T) {
	req := popup.ConfirmRequest{Key: "step/confirm", Title: "Confirm Step"}
	computeCount := 0
	task := DefineCachedTask(
		taskid.NewDefaultImplementationID[string]("pending-replay-hit-task"),
		func(_ *coretask.Binder) CachedTaskSpec[string] {
			return CachedTaskSpec[string]{
				Scope:       CacheScopeInspection,
				InputDigest: func(_ context.Context) string { return "input" },
				Compute: func(ctx context.Context) (string, error) {
					computeCount++
					if collector, ok := popup.PendingCollectorFromContext(ctx); ok {
						collector.Record(req)
					}
					return "ok", nil
				},
			}
		},
	)
	baseCtx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	seedCtx, _ := popup.WithPendingCollector(baseCtx)
	if _, _, err := inspectiontest.Run(t, seedCtx, task, inspectioncore.TaskModeDryRun, map[string]any{}); err != nil {
		t.Fatalf("seed Run() failed: %v", err)
	}

	hitCtx, hitCollector := popup.WithPendingCollector(baseCtx)
	_, _, err := inspectiontest.Run(t, hitCtx, task, inspectioncore.TaskModeDryRun, map[string]any{})

	if err != nil {
		t.Fatalf("cache-hit Run() unexpected error: %v", err)
	}
	if computeCount != 1 {
		t.Errorf("computeCount = %d, want 1", computeCount)
	}
	if diff := cmp.Diff([]popup.ConfirmRequest{req}, hitCollector.List()); diff != "" {
		t.Errorf("cached-hit collector mismatch (-want +got):\n%s", diff)
	}
}

// TestDefineCachedTask_ClearsPendingApprovalsOnVersionInvalidation verifies changing CacheVersionProviders recomputes the task and stops replaying previously cached pending approvals.
func TestDefineCachedTask_ClearsPendingApprovalsOnVersionInvalidation(t *testing.T) {
	req := popup.ConfirmRequest{Key: "step/confirm", Title: "Confirm Step"}
	version := "0"
	providers := []inspectioncore.CacheVersionProvider{func() string { return version }}
	emitPending := true
	computeCount := 0
	task := DefineCachedTask(
		taskid.NewDefaultImplementationID[string]("pending-replay-invalidate-task"),
		func(_ *coretask.Binder) CachedTaskSpec[string] {
			return CachedTaskSpec[string]{
				Scope:       CacheScopeInspection,
				InputDigest: func(_ context.Context) string { return "input" },
				Compute: func(ctx context.Context) (string, error) {
					computeCount++
					if emitPending {
						if collector, ok := popup.PendingCollectorFromContext(ctx); ok {
							collector.Record(req)
						}
					}
					return "ok", nil
				},
			}
		},
	)
	baseCtx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	baseCtx = khictx.WithValue(baseCtx, inspectioncore.CacheVersionProvidersContextKey, &providers)
	seedCtx, _ := popup.WithPendingCollector(baseCtx)
	if _, _, err := inspectiontest.Run(t, seedCtx, task, inspectioncore.TaskModeDryRun, map[string]any{}); err != nil {
		t.Fatalf("seed Run() failed: %v", err)
	}
	version = "1"
	emitPending = false

	invalidatedCtx, invalidatedCollector := popup.WithPendingCollector(baseCtx)
	_, _, err := inspectiontest.Run(t, invalidatedCtx, task, inspectioncore.TaskModeDryRun, map[string]any{})

	if err != nil {
		t.Fatalf("invalidated Run() unexpected error: %v", err)
	}
	if computeCount != 2 {
		t.Errorf("computeCount = %d, want 2", computeCount)
	}
	if len(invalidatedCollector.List()) != 0 {
		t.Errorf("invalidated collector = %+v, want empty", invalidatedCollector.List())
	}
}

// TestDefineCachedTask_ForwardsPendingApprovalsOnComputeError verifies pending approvals recorded before Compute returns an error are still forwarded to the parent collector.
func TestDefineCachedTask_ForwardsPendingApprovalsOnComputeError(t *testing.T) {
	req := popup.ConfirmRequest{Key: "step/confirm", Title: "Confirm Step"}
	task := DefineCachedTask(
		taskid.NewDefaultImplementationID[string]("pending-replay-error-task"),
		func(_ *coretask.Binder) CachedTaskSpec[string] {
			return CachedTaskSpec[string]{
				Scope:       CacheScopeInspection,
				InputDigest: func(_ context.Context) string { return "input" },
				Compute: func(ctx context.Context) (string, error) {
					if collector, ok := popup.PendingCollectorFromContext(ctx); ok {
						collector.Record(req)
					}
					return "", errors.New("boom")
				},
			}
		},
	)
	baseCtx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())

	errCtx, errCollector := popup.WithPendingCollector(baseCtx)
	_, _, err := inspectiontest.Run(t, errCtx, task, inspectioncore.TaskModeDryRun, map[string]any{})

	if err == nil {
		t.Fatal("Run() error = nil, want non-nil error")
	}
	if diff := cmp.Diff([]popup.ConfirmRequest{req}, errCollector.List()); diff != "" {
		t.Errorf("failed-compute collector mismatch (-want +got):\n%s", diff)
	}
}
