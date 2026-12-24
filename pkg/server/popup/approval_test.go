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

package popup

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestNonInteractiveContext verifies WithNonInteractive sets the flag on derived contexts without altering the parent context.
func TestNonInteractiveContext(t *testing.T) {
	t.Parallel()
	base := context.Background()

	derived := WithNonInteractive(base)
	child := context.WithoutCancel(derived)

	if IsNonInteractive(base) {
		t.Error("IsNonInteractive(base) = true, want false")
	}
	if !IsNonInteractive(derived) {
		t.Error("IsNonInteractive(derived) = false, want true")
	}
	if !IsNonInteractive(child) {
		t.Error("IsNonInteractive(child) = false, want true")
	}
}

// TestErrApprovalRequired_Error verifies the formatted error string includes the key and title.
func TestErrApprovalRequired_Error(t *testing.T) {
	t.Parallel()
	err := &ErrApprovalRequired{
		Request: ConfirmRequest{
			Key:   "action/export",
			Title: "Export Data",
		},
	}

	got := err.Error()

	want := `approval required for "action/export": Export Data`
	if got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// TestApprovalStore verifies pending recording, approval transitions, version increments, and sorted snapshots.
func TestApprovalStore(t *testing.T) {
	t.Parallel()
	store := NewApprovalStore()
	reqB := ConfirmRequest{Key: "b-key", Title: "B Title"}
	reqA := ConfirmRequest{Key: "a-key", Title: "A Title"}

	initialVersion := store.Version()
	store.RecordPending(reqB)
	store.RecordPending(reqA)
	pendingBefore := store.ListPending()
	gotA, foundA := store.Pending("a-key")
	store.Approve("b-key")
	store.RecordPending(ConfirmRequest{Key: "b-key", Title: "Ignored After Approval"})
	versionAfterOne := store.Version()
	store.Approve("a-key")
	versionAfterTwo := store.Version()
	_, foundBAfter := store.Pending("b-key")

	if initialVersion != 0 || versionAfterOne != 1 || versionAfterTwo != 2 {
		t.Errorf("versions = (%d, %d, %d), want (0, 1, 2)", initialVersion, versionAfterOne, versionAfterTwo)
	}
	if !foundA {
		t.Fatalf("Pending(a-key) found = false, want true")
	}
	if diff := cmp.Diff(reqA, gotA); diff != "" {
		t.Errorf("Pending(a-key) mismatch (-want +got):\n%s", diff)
	}
	if foundBAfter {
		t.Error("Pending(b-key) found = true after Approve, want false")
	}
	if !store.IsApproved("a-key") || !store.IsApproved("b-key") || store.IsApproved("missing") {
		t.Errorf("unexpected IsApproved states: a=%v b=%v missing=%v", store.IsApproved("a-key"), store.IsApproved("b-key"), store.IsApproved("missing"))
	}
	if diff := cmp.Diff([]ConfirmRequest{reqA, reqB}, pendingBefore); diff != "" {
		t.Errorf("ListPending() mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"a-key", "b-key"}, store.ApprovedKeys()); diff != "" {
		t.Errorf("ApprovedKeys() mismatch (-want +got):\n%s", diff)
	}
	if gotRemaining := store.ListPending(); len(gotRemaining) != 0 {
		t.Errorf("ListPending() after approving all = %+v, want empty", gotRemaining)
	}
}

// TestApprovalStore_ConcurrentAccess verifies concurrent RecordPending, Approve, and reads remain race-free and consistent.
func TestApprovalStore_ConcurrentAccess(t *testing.T) {
	t.Parallel()
	workers := 32
	if testing.Short() {
		workers = 8
	}
	store := NewApprovalStore()
	var wg sync.WaitGroup
	wg.Add(workers)

	for i := range workers {
		go func(idx int) {
			defer wg.Done()
			key := fmt.Sprintf("key-%02d", idx)
			store.RecordPending(ConfirmRequest{Key: key, Title: "Title"})
			_ = store.ListPending()
			store.Approve(key)
			_ = store.IsApproved(key)
			_ = store.ApprovedKeys()
		}(i)
	}
	wg.Wait()

	if got := store.Version(); got != uint64(workers) {
		t.Errorf("Version() = %d, want %d", got, workers)
	}
	if got := len(store.ApprovedKeys()); got != workers {
		t.Errorf("len(ApprovedKeys()) = %d, want %d", got, workers)
	}
	if got := len(store.ListPending()); got != 0 {
		t.Errorf("len(ListPending()) = %d, want 0", got)
	}
}

// TestPendingCollector verifies context propagation, deduplication by key, and ascending sort order.
func TestPendingCollector(t *testing.T) {
	t.Parallel()
	base := context.Background()
	_, foundBefore := PendingCollectorFromContext(base)

	ctx, collector := WithPendingCollector(base)
	gotCollector, foundAfter := PendingCollectorFromContext(ctx)
	collector.Record(ConfirmRequest{Key: "z", Title: "Z"})
	collector.Record(ConfirmRequest{Key: "a", Title: "First"})
	collector.Record(ConfirmRequest{Key: "a", Title: "Updated"})
	gotList := gotCollector.List()

	if foundBefore {
		t.Error("PendingCollectorFromContext(base) = true, want false")
	}
	if !foundAfter || gotCollector != collector {
		t.Errorf("PendingCollectorFromContext(ctx) = (%p, %v), want (%p, true)", gotCollector, foundAfter, collector)
	}
	want := []ConfirmRequest{
		{Key: "a", Title: "Updated"},
		{Key: "z", Title: "Z"},
	}
	if diff := cmp.Diff(want, gotList); diff != "" {
		t.Errorf("List() mismatch (-want +got):\n%s", diff)
	}
}
