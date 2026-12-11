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

package metadata

import (
	"context"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestWithRecorderAndFromContext verifies recorder attachment, nested reuse, and nil or absent context handling.
func TestWithRecorderAndFromContext(t *testing.T) {
	t.Run("attaches new recorder to plain context", func(t *testing.T) {
		ctx, rec := WithRecorder(context.Background())

		got, ok := FromContext(ctx)
		if !ok {
			t.Fatal("FromContext() ok = false, want true")
		}
		if got != rec {
			t.Errorf("FromContext() = %p, want %p", got, rec)
		}
		if diff := cmp.Diff(Snapshot{}, rec.Snapshot()); diff != "" {
			t.Errorf("Snapshot() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("reuses existing recorder in nested middleware chain", func(t *testing.T) {
		outerCtx, outerRec := WithRecorder(context.Background())

		innerCtx, innerRec := WithRecorder(outerCtx)
		SetErrorCode(innerCtx, "INVALID_ARGUMENT")

		if innerRec != outerRec {
			t.Fatalf("WithRecorder() inner = %p, want outer %p", innerRec, outerRec)
		}
		if innerCtx != outerCtx {
			t.Errorf("WithRecorder() returned a different context when recorder already existed")
		}
		want := Snapshot{
			ErrorCode: "INVALID_ARGUMENT",
		}
		if diff := cmp.Diff(want, outerRec.Snapshot()); diff != "" {
			t.Errorf("outerRec.Snapshot() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("handles nil context in WithRecorder safely", func(t *testing.T) {
		var nilCtx context.Context

		ctx, rec := WithRecorder(nilCtx)

		if ctx == nil {
			t.Fatal("WithRecorder(nil) returned nil context")
		}
		if rec == nil {
			t.Fatal("WithRecorder(nil) returned nil recorder")
		}
		SetHasMore(ctx, true)
		want := Snapshot{
			HasMore: true,
		}
		if diff := cmp.Diff(want, rec.Snapshot()); diff != "" {
			t.Errorf("Snapshot() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("FromContext returns false on nil or unattached context", func(t *testing.T) {
		testCases := []struct {
			name string
			ctx  context.Context
		}{
			// Returns (nil, false) when context is nil.
			{
				name: "nil context",
				ctx:  nil,
			},
			// Returns (nil, false) when context carries no recorder.
			{
				name: "plain background context",
				ctx:  context.Background(),
			},
			// Returns (nil, false) when context carries a typed nil Recorder pointer.
			{
				name: "typed nil recorder in context",
				ctx:  context.WithValue(context.Background(), contextKey{}, (*Recorder)(nil)),
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				got, ok := FromContext(tc.ctx)

				if ok {
					t.Errorf("FromContext() ok = true, want false")
				}
				if got != nil {
					t.Errorf("FromContext() = %p, want nil", got)
				}
			})
		}
	})
}

// TestSettersNoOpWithoutRecorder verifies all context-level setters safely no-op on nil or unattached contexts.
func TestSettersNoOpWithoutRecorder(t *testing.T) {
	testCases := []struct {
		name string
		ctx  context.Context
	}{
		// Safely ignores writes when context is nil.
		{
			name: "nil context",
			ctx:  nil,
		},
		// Safely ignores writes when context has no attached recorder.
		{
			name: "unattached context",
			ctx:  context.Background(),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			SetHasMore(tc.ctx, true)
			SetErrorCode(tc.ctx, "INVALID_ARGUMENT")
			SetResourceTemplate(tc.ctx, "khi://inspections/{id}")
			SetValidationSummary(tc.ctx, ValidationSummary{
				InspectionCount:      1,
				CheckedSpanCount:     2,
				TotalFindings:        3,
				LogExistenceFindings: 3,
			})

			if rec, ok := FromContext(tc.ctx); ok || rec != nil {
				t.Errorf("FromContext() = (%v, %v), want (nil, false)", rec, ok)
			}
		})
	}
}

// TestRecorderSnapshotAndOverwrite verifies field recording, overwrite semantics, and ValidationSummary deep-copy isolation.
func TestRecorderSnapshotAndOverwrite(t *testing.T) {
	ctx, rec := WithRecorder(context.Background())

	SetHasMore(ctx, true)
	SetErrorCode(ctx, "INVALID_CEL")
	SetResourceTemplate(ctx, "khi://inspections/{id}")
	SetValidationSummary(ctx, ValidationSummary{
		InspectionCount:      2,
		CheckedSpanCount:     10,
		TotalFindings:        3,
		LogExistenceFindings: 2,
	})
	firstSnap := rec.Snapshot()

	wantFirst := Snapshot{
		HasMore:          true,
		ErrorCode:        "INVALID_CEL",
		ResourceTemplate: "khi://inspections/{id}",
		ValidationSummary: &ValidationSummary{
			InspectionCount:      2,
			CheckedSpanCount:     10,
			TotalFindings:        3,
			LogExistenceFindings: 2,
		},
	}
	if diff := cmp.Diff(wantFirst, firstSnap); diff != "" {
		t.Fatalf("first Snapshot() mismatch (-want +got):\n%s", diff)
	}

	// Mutating the caller's returned ValidationSummary must not affect the recorder.
	firstSnap.ValidationSummary.TotalFindings = 999
	afterCallerMutation := rec.Snapshot()
	if diff := cmp.Diff(wantFirst, afterCallerMutation); diff != "" {
		t.Errorf("Snapshot() changed after mutating prior snapshot (-want +got):\n%s", diff)
	}

	// Subsequent writes must overwrite recorded values without mutating earlier snapshots.
	SetHasMore(ctx, false)
	SetErrorCode(ctx, "WORKBENCH_LOADING")
	SetResourceTemplate(ctx, "khi://inspections")
	SetValidationSummary(ctx, ValidationSummary{
		InspectionCount:      1,
		CheckedSpanCount:     4,
		TotalFindings:        0,
		LogExistenceFindings: 0,
	})
	secondSnap := rec.Snapshot()

	wantSecond := Snapshot{
		HasMore:          false,
		ErrorCode:        "WORKBENCH_LOADING",
		ResourceTemplate: "khi://inspections",
		ValidationSummary: &ValidationSummary{
			InspectionCount:      1,
			CheckedSpanCount:     4,
			TotalFindings:        0,
			LogExistenceFindings: 0,
		},
	}
	if diff := cmp.Diff(wantSecond, secondSnap); diff != "" {
		t.Errorf("second Snapshot() mismatch (-want +got):\n%s", diff)
	}
	if afterCallerMutation.ValidationSummary.TotalFindings != 3 {
		t.Errorf("earlier snapshot ValidationSummary.TotalFindings = %d, want 3", afterCallerMutation.ValidationSummary.TotalFindings)
	}
}

// TestRecorderConcurrentAccess verifies concurrent writes and Snapshot reads stay race-free and internally consistent.
func TestRecorderConcurrentAccess(t *testing.T) {
	iterations, workers := 500, 16
	if testing.Short() {
		iterations, workers = 20, 4
	}

	ctx, rec := WithRecorder(context.Background())
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			exerciseConcurrentRecorderWorker(t, ctx, rec, workerID, iterations)
		}(w)
	}
	wg.Wait()

	finalSnap := rec.Snapshot()
	if finalSnap.ErrorCode != "INVALID_ARGUMENT" {
		t.Errorf("finalSnap.ErrorCode = %q, want %q", finalSnap.ErrorCode, "INVALID_ARGUMENT")
	}
	if finalSnap.ResourceTemplate != "khi://inspections/{id}" {
		t.Errorf("finalSnap.ResourceTemplate = %q, want %q", finalSnap.ResourceTemplate, "khi://inspections/{id}")
	}
	if finalSnap.ValidationSummary == nil {
		t.Fatal("finalSnap.ValidationSummary = nil, want non-nil")
	}
	if finalSnap.ValidationSummary.InspectionCount != 1 {
		t.Errorf("finalSnap.ValidationSummary.InspectionCount = %d, want 1", finalSnap.ValidationSummary.InspectionCount)
	}
}

func exerciseConcurrentRecorderWorker(t *testing.T, ctx context.Context, rec *Recorder, workerID, iterations int) {
	t.Helper()
	for i := range iterations {
		SetHasMore(ctx, i%2 == 0)
		SetErrorCode(ctx, "INVALID_ARGUMENT")
		SetResourceTemplate(ctx, "khi://inspections/{id}")
		count := workerID + i + 1
		SetValidationSummary(ctx, ValidationSummary{
			InspectionCount:      1,
			CheckedSpanCount:     count,
			TotalFindings:        count,
			LogExistenceFindings: count,
		})
		snap := rec.Snapshot()
		if snap.ValidationSummary == nil {
			continue
		}
		if snap.ValidationSummary.CheckedSpanCount != snap.ValidationSummary.TotalFindings {
			t.Errorf("inconsistent ValidationSummary snapshot: %+v", *snap.ValidationSummary)
			return
		}
		if snap.ValidationSummary.TotalFindings != snap.ValidationSummary.LogExistenceFindings {
			t.Errorf("inconsistent ValidationSummary snapshot: %+v", *snap.ValidationSummary)
			return
		}
		// Mutate the copied summary to prove Snapshot isolates concurrent readers.
		snap.ValidationSummary.TotalFindings = -1
	}
}
