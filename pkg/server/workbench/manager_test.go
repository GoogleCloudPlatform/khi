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

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/logger"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/inspectionserver"
)

func createTestInspectionServer(t *testing.T) (*coreinspection.InspectionTaskServer, string) {
	t.Helper()
	logger.InitGlobalKHILogger()
	return inspectionserver.NewServerWithInspection(t, inspectionserver.FeatureTask())
}

const testDefaultWorkbenchMemoryBytes int64 = 64 * 1024 * 1024

// newTestManager creates a manager whose background indexing is awaited before the test's temporary directories are removed.
func newTestManager(t *testing.T, inspectionServer *coreinspection.InspectionTaskServer, maxMemoryBytes int64) *WorkbenchManager {
	t.Helper()
	indexMgr := NewInspectionIndexManager(inspectionServer, t.TempDir())
	mgr := NewWorkbenchManager(inspectionServer, indexMgr, maxMemoryBytes)
	t.Cleanup(func() {
		mgr.mu.Lock()
		var loaded []*Workbench
		for _, e := range mgr.entries {
			if e.load.isLoaded() {
				loaded = append(loaded, e.load.wb)
			}
		}
		mgr.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, wb := range loaded {
			if state, _, _, _ := wb.IndexStatus(); state == IndexStateBuilding {
				_ = wb.AwaitIndex(ctx)
			}
			wb.Close()
		}
		indexMgr.Wait()
	})
	return mgr
}

// fakeClock is a manually advanced clock injected into the manager so tests can simulate long idle periods without sleeping.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(mgr *WorkbenchManager) *fakeClock {
	c := &fakeClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	mgr.now = c.Now
	return c
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func noopProgress(stage apiv1.OpenWorkbenchResponse_Stage, pct float64, msg string) error {
	return nil
}

func TestWorkbenchManager_Open(t *testing.T) {
	inspectionServer, validInspectionID := createTestInspectionServer(t)

	testCases := []struct {
		name         string
		inspectionID string
		wantErrIs    error
	}{
		{
			name:         "opens a workbench identified by the inspection ID",
			inspectionID: validInspectionID,
		},
		{
			name:         "fails when the inspection does not exist",
			inspectionID: "invalid-inspection",
			wantErrIs:    ErrInspectionNotFound,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mgr := newTestManager(t, inspectionServer, testDefaultWorkbenchMemoryBytes)

			var stages []apiv1.OpenWorkbenchResponse_Stage
			wb, err := mgr.Open(context.Background(), tc.inspectionID, AccessorBrowser, func(stage apiv1.OpenWorkbenchResponse_Stage, pct float64, msg string) error {
				stages = append(stages, stage)
				return nil
			})
			if tc.wantErrIs != nil {
				if !errors.Is(err, tc.wantErrIs) {
					t.Fatalf("Open() error = %v, want %v", err, tc.wantErrIs)
				}
				return
			}
			if err != nil {
				t.Fatalf("Open() unexpected error: %v", err)
			}
			if wb.ID() != tc.inspectionID {
				t.Errorf("wb.ID() = %q, want %q", wb.ID(), tc.inspectionID)
			}
			if len(stages) == 0 {
				t.Fatalf("Open() reported no progress")
			}
			if got := stages[len(stages)-1]; got != apiv1.OpenWorkbenchResponse_STAGE_READY {
				t.Errorf("final progress stage = %v, want STAGE_READY", got)
			}
		})
	}
}

func TestWorkbenchManager_SharesWorkbenchAcrossBrowsersAndMCP(t *testing.T) {
	inspectionServer, inspectionID := createTestInspectionServer(t)
	mgr := newTestManager(t, inspectionServer, testDefaultWorkbenchMemoryBytes)

	accessors := []Accessor{AccessorBrowser, AccessorBrowser, AccessorMCP}
	handles := make([]*LoadHandle, len(accessors))
	workbenches := make([]*Workbench, len(accessors))
	errs := make([]error, len(accessors))
	var wg sync.WaitGroup
	for i, accessor := range accessors {
		wg.Add(1)
		go func() {
			defer wg.Done()
			handles[i] = mgr.Load(inspectionID, accessor)
			workbenches[i], errs[i] = handles[i].Wait(context.Background(), noopProgress)
		}()
	}
	wg.Wait()

	for i := range accessors {
		if errs[i] != nil {
			t.Fatalf("caller %d returned error: %v", i, errs[i])
		}
		if handles[i] != handles[0] {
			t.Errorf("caller %d received load handle %p, want the shared handle %p", i, handles[i], handles[0])
		}
		if workbenches[i] != workbenches[0] {
			t.Errorf("caller %d received workbench %p, want the shared workbench %p", i, workbenches[i], workbenches[0])
		}
	}
	got, err := mgr.Get(inspectionID, AccessorMCP)
	if err != nil {
		t.Fatalf("Get() unexpected error: %v", err)
	}
	if got != workbenches[0] {
		t.Errorf("Get() = %p, want the shared workbench %p", got, workbenches[0])
	}
}

func TestWorkbenchManager_EvictsOnNewLoadOverLimit(t *testing.T) {
	const (
		recent  = time.Second
		longAgo = 24 * time.Hour
	)
	type seed struct {
		id          string
		loading     bool
		memoryBytes int64
		// Each duration is how long before the new load the corresponding access happened.
		lastAccessAgo  time.Duration
		browserSeenAgo time.Duration
		mcpUsedAgo     time.Duration
	}
	testCases := []struct {
		name           string
		maxMemoryBytes int64
		seeds          []seed
		wantRemaining  []string
	}{
		// Evicts the least recently accessed idle workbench when total memory hits the budget.
		{
			name:           "evicts the least recently accessed workbench that is not in use",
			maxMemoryBytes: 1000,
			seeds: []seed{
				{id: "older", memoryBytes: 500, lastAccessAgo: 10 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
				{id: "newer", memoryBytes: 500, lastAccessAgo: 5 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
			},
			wantRemaining: []string{"newer"},
		},
		// Keeps a workbench currently shown in a browser and evicts the idle workbench instead.
		{
			name:           "keeps a workbench shown in a browser",
			maxMemoryBytes: 1000,
			seeds: []seed{
				{id: "shown", memoryBytes: 500, lastAccessAgo: 10 * time.Minute, browserSeenAgo: 10 * time.Second, mcpUsedAgo: longAgo},
				{id: "idle", memoryBytes: 500, lastAccessAgo: 5 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
			},
			wantRemaining: []string{"shown"},
		},
		// Evicts a workbench whose browser heartbeat expired ahead of a more recently accessed idle workbench.
		{
			name:           "evicts a workbench whose browser stopped sending heartbeats",
			maxMemoryBytes: 1000,
			seeds: []seed{
				{id: "hidden-tab", memoryBytes: 500, lastAccessAgo: 10 * time.Minute, browserSeenAgo: time.Minute, mcpUsedAgo: longAgo},
				{id: "idle", memoryBytes: 500, lastAccessAgo: 5 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
			},
			wantRemaining: []string{"idle"},
		},
		// Keeps a workbench recently accessed by MCP and evicts the idle workbench instead.
		{
			name:           "keeps a workbench recently used by MCP",
			maxMemoryBytes: 1000,
			seeds: []seed{
				{id: "mcp", memoryBytes: 500, lastAccessAgo: 10 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: time.Minute},
				{id: "idle", memoryBytes: 500, lastAccessAgo: 5 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
			},
			wantRemaining: []string{"mcp"},
		},
		// Falls back to evicting the oldest in-use workbench when every loaded workbench is in use.
		{
			name:           "falls back to the least recently accessed workbench when all are in use",
			maxMemoryBytes: 1000,
			seeds: []seed{
				{id: "older", memoryBytes: 500, lastAccessAgo: 10 * time.Minute, browserSeenAgo: recent, mcpUsedAgo: longAgo},
				{id: "newer", memoryBytes: 500, lastAccessAgo: 5 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: recent},
			},
			wantRemaining: []string{"newer"},
		},
		// Never evicts a workbench that is still loading even if it is the oldest entry.
		{
			name:           "never evicts a workbench that is still loading",
			maxMemoryBytes: 1000,
			seeds: []seed{
				{id: "loading", loading: true, memoryBytes: 500, lastAccessAgo: 10 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
				{id: "loaded", memoryBytes: 500, lastAccessAgo: 5 * time.Minute, browserSeenAgo: recent, mcpUsedAgo: recent},
			},
			wantRemaining: []string{"loading"},
		},
		// Allows the budget to be exceeded temporarily when only in-flight loads exist.
		{
			name:           "exceeds the limit when only loading workbenches remain",
			maxMemoryBytes: 500,
			seeds: []seed{
				{id: "loading", loading: true, memoryBytes: 500, lastAccessAgo: 10 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
			},
			wantRemaining: []string{"loading"},
		},
		// Does not evict entries while total estimated memory stays below the budget.
		{
			name:           "does not evict below the limit even after long inactivity",
			maxMemoryBytes: 1500,
			seeds: []seed{
				{id: "a", memoryBytes: 500, lastAccessAgo: 30 * 24 * time.Hour, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
				{id: "b", memoryBytes: 500, lastAccessAgo: 5 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
			},
			wantRemaining: []string{"a", "b"},
		},
		// Keeps more than three small workbenches resident when their combined memory stays below budget.
		{
			name:           "keeps arbitrary number of small workbenches within memory budget",
			maxMemoryBytes: 1000,
			seeds: []seed{
				{id: "a", memoryBytes: 100, lastAccessAgo: 50 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
				{id: "b", memoryBytes: 100, lastAccessAgo: 40 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
				{id: "c", memoryBytes: 100, lastAccessAgo: 30 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
				{id: "d", memoryBytes: 100, lastAccessAgo: 20 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
				{id: "e", memoryBytes: 100, lastAccessAgo: 10 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
			},
			wantRemaining: []string{"a", "b", "c", "d", "e"},
		},
		// Evicts multiple old entries when needed until remaining memory falls under the budget.
		{
			name:           "evicts multiple entries until total memory falls below budget",
			maxMemoryBytes: 1000,
			seeds: []seed{
				{id: "oldest", memoryBytes: 400, lastAccessAgo: 30 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
				{id: "middle", memoryBytes: 400, lastAccessAgo: 20 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
				{id: "newest", memoryBytes: 600, lastAccessAgo: 10 * time.Minute, browserSeenAgo: longAgo, mcpUsedAgo: longAgo},
			},
			wantRemaining: []string{"newest"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			inspectionServer, _ := createTestInspectionServer(t)
			mgr := newTestManager(t, inspectionServer, tc.maxMemoryBytes)
			clock := newFakeClock(mgr)
			now := clock.Now()

			workbenches := map[string]*Workbench{}
			for _, s := range tc.seeds {
				h := newLoadHandle()
				if !s.loading {
					wb := NewWorkbench(s.id, s.id)
					workbenches[s.id] = wb
					h.finish(wb, nil)
				}
				mgr.entries[s.id] = &entry{
					load:          h,
					memoryBytes:   s.memoryBytes,
					lastAccess:    now.Add(-s.lastAccessAgo),
					browserSeenAt: now.Add(-s.browserSeenAgo),
					mcpUsedAt:     now.Add(-s.mcpUsedAgo),
				}
			}

			// The new inspection does not exist, so its own load fails and is discarded; only the eviction matters here.
			_, _ = mgr.Open(context.Background(), "new-inspection", AccessorMCP, noopProgress)

			mgr.mu.Lock()
			var remaining []string
			for id := range mgr.entries {
				remaining = append(remaining, id)
			}
			mgr.mu.Unlock()
			slices.Sort(remaining)
			if diff := cmp.Diff(tc.wantRemaining, remaining); diff != "" {
				t.Errorf("remaining workbenches mismatch (-want +got):\n%s", diff)
			}
			for id, wb := range workbenches {
				wantClosed := !slices.Contains(tc.wantRemaining, id)
				if wb.IsClosed() != wantClosed {
					t.Errorf("workbench %q IsClosed() = %v, want %v", id, wb.IsClosed(), wantClosed)
				}
			}
		})
	}
}

func TestWorkbenchManager_LoadContinuesAfterCallerCancel(t *testing.T) {
	inspectionServer, inspectionID := createTestInspectionServer(t)
	mgr := newTestManager(t, inspectionServer, testDefaultWorkbenchMemoryBytes)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := mgr.Open(ctx, inspectionID, AccessorMCP, noopProgress); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("Open() with a cancelled context error = %v, want nil or context.Canceled", err)
	}

	h := mgr.Load(inspectionID, AccessorBrowser)
	waitCtx, waitCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer waitCancel()
	wb, err := h.Wait(waitCtx, noopProgress)
	if err != nil {
		t.Fatalf("Wait() error = %v, want nil", err)
	}
	if wb.IsClosed() {
		t.Errorf("loaded workbench is closed")
	}
}

func TestWorkbenchManager_RetriesFailedLoad(t *testing.T) {
	inspectionServer, _ := createTestInspectionServer(t)
	mgr := newTestManager(t, inspectionServer, testDefaultWorkbenchMemoryBytes)

	first := mgr.Load("missing-inspection", AccessorMCP)
	if _, err := first.Wait(context.Background(), noopProgress); !errors.Is(err, ErrInspectionNotFound) {
		t.Fatalf("first Wait() error = %v, want ErrInspectionNotFound", err)
	}

	second := mgr.Load("missing-inspection", AccessorMCP)
	if second == first {
		t.Errorf("Load() after a failed load returned the failed handle, want a new load")
	}
	_, _ = second.Wait(context.Background(), noopProgress)
}

func TestWorkbenchManager_Heartbeat(t *testing.T) {
	testCases := []struct {
		name  string
		setup func(t *testing.T, mgr *WorkbenchManager, inspectionID string, otherInspectionID string) string
		want  bool
	}{
		{
			name: "loaded workbench is active",
			setup: func(t *testing.T, mgr *WorkbenchManager, inspectionID string, otherInspectionID string) string {
				if _, err := mgr.Open(context.Background(), inspectionID, AccessorBrowser, noopProgress); err != nil {
					t.Fatalf("Open() unexpected error: %v", err)
				}
				return inspectionID
			},
			want: true,
		},
		{
			name: "unknown workbench is inactive",
			setup: func(t *testing.T, mgr *WorkbenchManager, inspectionID string, otherInspectionID string) string {
				return "unknown-inspection"
			},
			want: false,
		},
		{
			name: "evicted workbench is inactive",
			setup: func(t *testing.T, mgr *WorkbenchManager, inspectionID string, otherInspectionID string) string {
				if _, err := mgr.Open(context.Background(), inspectionID, AccessorBrowser, noopProgress); err != nil {
					t.Fatalf("Open() unexpected error: %v", err)
				}
				if _, err := mgr.Open(context.Background(), otherInspectionID, AccessorBrowser, noopProgress); err != nil {
					t.Fatalf("Open(other) unexpected error: %v", err)
				}
				return inspectionID
			},
			want: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			inspectionServer, inspectionID := createTestInspectionServer(t)
			otherInspectionID := inspectionserver.RunInspection(t, inspectionServer)
			mgr := newTestManager(t, inspectionServer, 1)

			target := tc.setup(t, mgr, inspectionID, otherInspectionID)
			if got := mgr.Heartbeat(target); got != tc.want {
				t.Errorf("Heartbeat(%q) = %v, want %v", target, got, tc.want)
			}
		})
	}
}

func TestWorkbenchManager_Get(t *testing.T) {
	inspectionServer, inspectionID := createTestInspectionServer(t)
	mgr := newTestManager(t, inspectionServer, testDefaultWorkbenchMemoryBytes)
	wb, err := mgr.Open(context.Background(), inspectionID, AccessorBrowser, noopProgress)
	if err != nil {
		t.Fatalf("Open() unexpected error: %v", err)
	}

	testCases := []struct {
		name         string
		inspectionID string
		want         *Workbench
		wantErrIs    error
	}{
		{
			name:         "returns the loaded workbench",
			inspectionID: inspectionID,
			want:         wb,
		},
		{
			name:         "returns ErrWorkbenchNotFound for an inspection that is not loaded",
			inspectionID: "unknown-inspection",
			wantErrIs:    ErrWorkbenchNotFound,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := mgr.Get(tc.inspectionID, AccessorBrowser)
			if !errors.Is(err, tc.wantErrIs) {
				t.Fatalf("Get(%q) error = %v, want %v", tc.inspectionID, err, tc.wantErrIs)
			}
			if got != tc.want {
				t.Errorf("Get(%q) = %p, want %p", tc.inspectionID, got, tc.want)
			}
		})
	}
}

func TestWorkbenchManager_MarkBrowserClosedMakesWorkbenchEvictable(t *testing.T) {
	inspectionServer, closedInspectionID := createTestInspectionServer(t)
	shownInspectionID := inspectionserver.RunInspection(t, inspectionServer)
	newInspectionID := inspectionserver.RunInspection(t, inspectionServer)
	mgr := newTestManager(t, inspectionServer, testDefaultWorkbenchMemoryBytes)
	clock := newFakeClock(mgr)

	shown, err := mgr.Open(context.Background(), shownInspectionID, AccessorBrowser, noopProgress)
	if err != nil {
		t.Fatalf("Open(shown) unexpected error: %v", err)
	}
	clock.Advance(time.Second)
	closed, err := mgr.Open(context.Background(), closedInspectionID, AccessorBrowser, noopProgress)
	if err != nil {
		t.Fatalf("Open(closed) unexpected error: %v", err)
	}

	// Set the budget so two workbenches fit (including the incoming pre-load estimate), while adding a third forces one eviction.
	mgr.mu.Lock()
	mgr.maxLoadedMemoryBytes = max(
		shown.EstimatedMemoryBytes()+closed.EstimatedMemoryBytes(),
		shown.EstimatedMemoryBytes()+mgr.estimateIncomingMemoryBytes(newInspectionID),
	)
	mgr.mu.Unlock()

	mgr.MarkBrowserClosed(closedInspectionID)
	if closed.IsClosed() {
		t.Fatalf("MarkBrowserClosed() released the workbench, want it to stay loaded")
	}

	// The closed workbench was accessed more recently, but it is the only one not in use.
	if _, err := mgr.Open(context.Background(), newInspectionID, AccessorBrowser, noopProgress); err != nil {
		t.Fatalf("Open(new) unexpected error: %v", err)
	}
	if !closed.IsClosed() {
		t.Errorf("workbench closed by the browser was not evicted")
	}
	if shown.IsClosed() {
		t.Errorf("workbench shown in a browser was evicted")
	}
}

func TestWorkbenchManager_WithInspectionIndexManager(t *testing.T) {
	testCases := []struct {
		name              string
		withPrebuiltIndex bool
	}{
		{
			name:              "loads prebuilt index when available in indexManager",
			withPrebuiltIndex: true,
		},
		{
			name:              "indexes asynchronously on demand when not prebuilt",
			withPrebuiltIndex: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			inspectionServer, validInspectionID := createTestInspectionServer(t)
			wbMgr := newTestManager(t, inspectionServer, testDefaultWorkbenchMemoryBytes)

			if tc.withPrebuiltIndex {
				wbMgr.indexManager.StartAsyncIndexing(context.Background(), validInspectionID)
				wbMgr.indexManager.Wait()
				if state, _, _, _ := wbMgr.indexManager.IndexStatus(validInspectionID); state != IndexStateReady {
					t.Fatalf("IndexStatus() = %v, want %v", state, IndexStateReady)
				}
			}

			wb, err := wbMgr.Open(context.Background(), validInspectionID, AccessorBrowser, noopProgress)
			if err != nil {
				t.Fatalf("Open() failed: %v", err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := wb.AwaitIndex(ctx); err != nil {
				t.Fatalf("AwaitIndex() error = %v", err)
			}
			if wb.searchIndex == nil || wb.searchIndex.TrigramIndex == nil {
				t.Errorf("expected searchIndex.TrigramIndex to be populated")
			}
		})
	}
}

func TestNewWorkbenchManager_PanicsOnNilIndexManager(t *testing.T) {
	inspectionServer, _ := createTestInspectionServer(t)
	defer func() {
		r := recover()
		if r == nil {
			t.Errorf("expected panic when indexManager is nil, got none")
		}
	}()
	NewWorkbenchManager(inspectionServer, nil, testDefaultWorkbenchMemoryBytes)
}

// TestNewWorkbenchManager_PanicsOnNonPositiveMemoryBudget verifies that NewWorkbenchManager rejects zero or negative memory budgets.
func TestNewWorkbenchManager_PanicsOnNonPositiveMemoryBudget(t *testing.T) {
	testCases := []struct {
		name           string
		maxMemoryBytes int64
	}{
		// Panics when the memory budget is zero.
		{
			name:           "zero memory budget",
			maxMemoryBytes: 0,
		},
		// Panics when the memory budget is negative.
		{
			name:           "negative memory budget",
			maxMemoryBytes: -1024,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			inspectionServer, _ := createTestInspectionServer(t)
			indexMgr := NewInspectionIndexManager(inspectionServer, t.TempDir())
			t.Cleanup(indexMgr.Wait)

			didPanic := false
			func() {
				defer func() {
					if recover() != nil {
						didPanic = true
					}
				}()
				NewWorkbenchManager(inspectionServer, indexMgr, tc.maxMemoryBytes)
			}()

			if !didPanic {
				t.Errorf("NewWorkbenchManager(..., %d) did not panic, want panic", tc.maxMemoryBytes)
			}
		})
	}
}

// TestWorkbenchManager_RetainsSoleWorkbenchOverBudget verifies that a single workbench exceeding the memory budget still loads and remains active.
func TestWorkbenchManager_RetainsSoleWorkbenchOverBudget(t *testing.T) {
	inspectionServer, inspectionID := createTestInspectionServer(t)
	mgr := newTestManager(t, inspectionServer, 1)

	wb, err := mgr.Open(context.Background(), inspectionID, AccessorMCP, noopProgress)
	if err != nil {
		t.Fatalf("Open() unexpected error: %v", err)
	}

	if wb.IsClosed() {
		t.Errorf("sole workbench over budget was closed, want open")
	}
	got, err := mgr.Get(inspectionID, AccessorMCP)
	if err != nil {
		t.Fatalf("Get() unexpected error: %v", err)
	}
	if got != wb {
		t.Errorf("Get() = %p, want %p", got, wb)
	}
}

// TestWorkbenchManager_RetainsManyWorkbenchesWithinBudget verifies that more than three inspections stay loaded simultaneously when total estimated memory fits within the budget.
func TestWorkbenchManager_RetainsManyWorkbenchesWithinBudget(t *testing.T) {
	inspectionServer, firstID := createTestInspectionServer(t)
	ids := []string{firstID}
	for range 4 {
		ids = append(ids, inspectionserver.RunInspection(t, inspectionServer))
	}
	mgr := newTestManager(t, inspectionServer, testDefaultWorkbenchMemoryBytes)

	opened := make([]*Workbench, len(ids))
	for i, id := range ids {
		wb, err := mgr.Open(context.Background(), id, AccessorMCP, noopProgress)
		if err != nil {
			t.Fatalf("Open(%q) unexpected error: %v", id, err)
		}
		opened[i] = wb
	}

	for i, id := range ids {
		if opened[i].IsClosed() {
			t.Errorf("workbench %q was unexpectedly closed", id)
		}
		got, err := mgr.Get(id, AccessorMCP)
		if err != nil {
			t.Errorf("Get(%q) unexpected error: %v", id, err)
		}
		if got != opened[i] {
			t.Errorf("Get(%q) = %p, want %p", id, got, opened[i])
		}
	}
}

func registerCompressibleInspection(t *testing.T) (*coreinspection.InspectionTaskServer, string, int64, int64) {
	t.Helper()
	inspectionServer := inspectionserver.NewServer(t)
	inspectionID := "compressible-inspection"
	archivePath := filepath.Join(t.TempDir(), inspectionID+".khi")
	var buf bytes.Buffer
	writer, err := khifilev6model.NewWriter(&buf)
	if err != nil {
		t.Fatalf("NewWriter() unexpected error: %v", err)
	}
	gen := id.NewGenerator()
	builder := khifilev6model.NewBuilder(gen, writer)
	payload := strings.Repeat("compressible-payload-", 4096)
	bodyNode := structured.NewStandardMap([]string{"msg"}, []structured.Node{structured.NewStandardScalarNode(payload)})
	at := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	entryLog := log.NewLogWithTimestamp(gen, structured.NewNodeReader(bodyNode), at)
	if err := builder.LogAccumulator.AddLog(&khifilev6model.StagingLog{
		Log:       entryLog,
		Summary:   payload,
		Timestamp: at,
		Severity:  inspectioncore.SeverityInfo,
		LogType:   k8saudit.LogTypeAudit,
	}); err != nil {
		t.Fatalf("AddLog() unexpected error: %v", err)
	}
	if err := builder.Build(context.Background()); err != nil {
		t.Fatalf("Build() unexpected error: %v", err)
	}
	if err := os.WriteFile(archivePath, buf.Bytes(), 0600); err != nil {
		t.Fatalf("os.WriteFile() unexpected error: %v", err)
	}
	store := inspectioncore.NewFileSystemInspectionResultRepository(archivePath)
	inspectionServer.RegisterImportedInspection(inspectionID, store, typedmap.NewTypedMap().AsReadonly())

	probeMgr := newTestManager(t, inspectionServer, testDefaultWorkbenchMemoryBytes)
	probeWB, err := probeMgr.Open(context.Background(), inspectionID, AccessorMCP, noopProgress)
	if err != nil {
		t.Fatalf("probe Open() unexpected error: %v", err)
	}
	actualBytes := probeWB.EstimatedMemoryBytes()
	preEstimate := probeMgr.estimateIncomingMemoryBytes(inspectionID)
	if actualBytes <= preEstimate {
		t.Fatalf("expected actualBytes (%d) > preEstimate (%d) for compressible archive", actualBytes, preEstimate)
	}
	return inspectionServer, inspectionID, actualBytes, preEstimate
}

// TestWorkbenchManager_PostLoadEvictionWhenActualExceedsEstimate verifies that post-load eviction removes older workbenches when a loaded workbench's measured memory exceeds its pre-load estimate.
func TestWorkbenchManager_PostLoadEvictionWhenActualExceedsEstimate(t *testing.T) {
	inspectionServer, inspectionID, actualBytes, preEstimate := registerCompressibleInspection(t)

	// Budget fits seeded + preEstimate (so pre-load eviction does not fire), while seeded + actualBytes exceeds budget (triggering post-load eviction).
	budget := actualBytes + 1024
	seededBytes := budget - preEstimate
	mgr := newTestManager(t, inspectionServer, budget)
	clock := newFakeClock(mgr)
	now := clock.Now()
	seededWB := NewWorkbench("seeded", "seeded")
	seededHandle := newLoadHandle()
	seededHandle.finish(seededWB, nil)
	mgr.mu.Lock()
	mgr.entries["seeded"] = &entry{
		load:          seededHandle,
		memoryBytes:   seededBytes,
		lastAccess:    now.Add(-10 * time.Minute),
		browserSeenAt: now.Add(-24 * time.Hour),
		mcpUsedAt:     now.Add(-24 * time.Hour),
	}
	needsPreEvict := mgr.needsPreLoadEvictionLocked(preEstimate)
	mgr.mu.Unlock()
	if needsPreEvict {
		t.Fatalf("expected pre-load eviction check to be false (seeded=%d, preEstimate=%d, budget=%d)", seededBytes, preEstimate, budget)
	}

	loaded, err := mgr.Open(context.Background(), inspectionID, AccessorMCP, noopProgress)
	if err != nil {
		t.Fatalf("Open() unexpected error: %v", err)
	}

	if loaded.IsClosed() {
		t.Errorf("newly loaded workbench was closed, want open")
	}
	if !seededWB.IsClosed() {
		t.Errorf("seeded workbench was not evicted once measured memory exceeded budget")
	}
}

// TestWorkbenchManager_PostLoadKeepsEntriesAtExactBudget verifies that post-load eviction does not evict existing workbenches when total measured memory equals the budget exactly.
func TestWorkbenchManager_PostLoadKeepsEntriesAtExactBudget(t *testing.T) {
	inspectionServer, inspectionID, actualBytes, preEstimate := registerCompressibleInspection(t)

	// Because preEstimate < actualBytes, seeded + preEstimate < budget while seeded + actualBytes == budget exactly.
	seededBytes := actualBytes
	budget := seededBytes + actualBytes
	mgr := newTestManager(t, inspectionServer, budget)
	clock := newFakeClock(mgr)
	now := clock.Now()
	seededWB := NewWorkbench("seeded", "seeded")
	seededHandle := newLoadHandle()
	seededHandle.finish(seededWB, nil)
	mgr.mu.Lock()
	mgr.entries["seeded"] = &entry{
		load:          seededHandle,
		memoryBytes:   seededBytes,
		lastAccess:    now.Add(-10 * time.Minute),
		browserSeenAt: now.Add(-24 * time.Hour),
		mcpUsedAt:     now.Add(-24 * time.Hour),
	}
	needsPreEvict := mgr.needsPreLoadEvictionLocked(preEstimate)
	mgr.mu.Unlock()
	if needsPreEvict {
		t.Fatalf("expected pre-load eviction check to be false (seeded=%d, preEstimate=%d, budget=%d)", seededBytes, preEstimate, budget)
	}

	loaded, err := mgr.Open(context.Background(), inspectionID, AccessorMCP, noopProgress)
	if err != nil {
		t.Fatalf("Open() unexpected error: %v", err)
	}

	if loaded.IsClosed() {
		t.Errorf("newly loaded workbench was closed, want open")
	}
	if seededWB.IsClosed() {
		t.Errorf("seeded workbench was evicted at exact memory budget (%d == %d), want retained", seededBytes+actualBytes, budget)
	}
}

// TestWorkbenchManager_OpenJobManager_TimeoutsAndSupersede verifies OpenJobManager retains 15s abandonTimeout, 1m retentionTTL, and supersede mode.
func TestWorkbenchManager_OpenJobManager_TimeoutsAndSupersede(t *testing.T) {
	inspectionServer, _ := createTestInspectionServer(t)
	var start, activeExp, doneExp time.Time
	var firstCanceled bool

	synctest.Test(t, func(t *testing.T) {
		indexMgr := NewInspectionIndexManager(inspectionServer, t.TempDir())
		mgr := NewWorkbenchManager(inspectionServer, indexMgr, 64*1024*1024)
		defer mgr.OpenJobManager().Close()
		start = time.Now()

		first, err := mgr.OpenJobManager().Poll(context.Background(), "", 0, func(ctx context.Context, _ func(*apiv1.OpenWorkbenchSyncResponse) error) (string, error) {
			<-ctx.Done()
			firstCanceled = true
			return "", ctx.Err()
		})
		if err != nil {
			t.Fatalf("OpenJobManager().Poll(1) failed: %v", err)
		}
		activeExp = mgr.OpenJobManager().Expirations()[first.JobID]
		second, err := mgr.OpenJobManager().Poll(context.Background(), "", time.Second, func(ctx context.Context, _ func(*apiv1.OpenWorkbenchSyncResponse) error) (string, error) {
			return "wb-1", nil
		})
		if err != nil {
			t.Fatalf("OpenJobManager().Poll(2) failed: %v", err)
		}
		doneExp = mgr.OpenJobManager().Expirations()[second.JobID]
		synctest.Wait()
	})

	type jobManagerCheck struct {
		Active   time.Time
		Done     time.Time
		Canceled bool
	}
	want := jobManagerCheck{
		Active:   start.Add(15 * time.Second).Add(time.Minute),
		Done:     start.Add(time.Minute),
		Canceled: true,
	}
	got := jobManagerCheck{
		Active:   activeExp,
		Done:     doneExp,
		Canceled: firstCanceled,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("openJobs mismatch (-want +got):\n%s", diff)
	}
}
