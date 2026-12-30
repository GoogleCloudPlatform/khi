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

package progress

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
)

// TestFormatETA verifies formatting of remaining durations into human-readable ETA strings.
func TestFormatETA(t *testing.T) {
	testCases := []struct {
		name  string
		input time.Duration
		want  string
	}{
		{name: "negative duration", input: -5 * time.Second, want: "0s"},
		{name: "zero duration", input: 0, want: "0s"},
		{name: "seconds under one minute", input: 45 * time.Second, want: "45s"},
		{name: "rounding seconds", input: 14*time.Second + 600*time.Millisecond, want: "15s"},
		{name: "exact one minute", input: 60 * time.Second, want: "1m00s"},
		{name: "minutes and single-digit seconds", input: 65 * time.Second, want: "1m05s"},
		{name: "minutes and double-digit seconds", input: 95 * time.Second, want: "1m35s"},
		{name: "exact one hour", input: 3600 * time.Second, want: "1h00m"},
		{name: "hours and single-digit minutes", input: 3600*time.Second + 5*time.Minute, want: "1h05m"},
		{name: "hours and double-digit minutes", input: 2*time.Hour + 30*time.Minute, want: "2h30m"},
		// Formats the maximum representable time.Duration without 32-bit integer overflow.
		{name: "max duration without int32 overflow", input: math.MaxInt64, want: "2562047h47m"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatETA(tc.input)
			if got != tc.want {
				t.Errorf("formatETA(%v) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestCalculateETA verifies ETA calculation across boundary conditions, non-finite ratios, and valid progress ranges.
func TestCalculateETA(t *testing.T) {
	testCases := []struct {
		name          string
		elapsed       time.Duration
		completeRatio float32
		wantETA       string
	}{
		{
			name:          "elapsed under 1 second returns placeholder",
			elapsed:       500 * time.Millisecond,
			completeRatio: 0.5,
			wantETA:       "--",
		},
		{
			name:          "ratio zero returns placeholder",
			elapsed:       10 * time.Second,
			completeRatio: 0,
			wantETA:       "--",
		},
		{
			name:          "ratio under 0.005 returns placeholder",
			elapsed:       10 * time.Second,
			completeRatio: 0.001,
			wantETA:       "--",
		},
		{
			name:          "100 percent complete returns 0s",
			elapsed:       10 * time.Second,
			completeRatio: 1.0,
			wantETA:       "0s",
		},
		{
			name:          "ratio exceeding 1.0 returns 0s",
			elapsed:       10 * time.Second,
			completeRatio: 1.2,
			wantETA:       "0s",
		},
		{
			name:          "50 percent complete after 10s returns 10s",
			elapsed:       10 * time.Second,
			completeRatio: 0.5,
			wantETA:       "10s",
		},
		{
			name:          "25 percent complete after 30s returns 1m30s",
			elapsed:       30 * time.Second,
			completeRatio: 0.25,
			wantETA:       "1m30s",
		},
		{
			name:          "10 percent complete after 10 minutes returns 1h30m",
			elapsed:       10 * time.Minute,
			completeRatio: 0.1,
			wantETA:       "1h30m",
		},
		// Calculates a concrete ETA at the exact 1s elapsed lower boundary.
		{
			name:          "exact 1 second elapsed calculates ETA",
			elapsed:       time.Second,
			completeRatio: 0.5,
			wantETA:       "1s",
		},
		// Returns placeholder when ratio sits on the 0.005 inclusive cutoff.
		{
			name:          "exact 0.005 ratio returns placeholder",
			elapsed:       10 * time.Second,
			completeRatio: 0.005,
			wantETA:       "--",
		},
		// Returns placeholder when completion ratio is NaN.
		{
			name:          "NaN ratio returns placeholder",
			elapsed:       10 * time.Second,
			completeRatio: float32(math.NaN()),
			wantETA:       "--",
		},
		// Returns placeholder when completion ratio is positive infinity.
		{
			name:          "positive infinity ratio returns placeholder",
			elapsed:       10 * time.Second,
			completeRatio: float32(math.Inf(1)),
			wantETA:       "--",
		},
		// Returns placeholder when completion ratio is negative infinity.
		{
			name:          "negative infinity ratio returns placeholder",
			elapsed:       10 * time.Second,
			completeRatio: float32(math.Inf(-1)),
			wantETA:       "--",
		},
		// Returns placeholder instead of overflowing time.Duration when remaining time exceeds int64 capacity.
		{
			name:          "overflowing remaining duration returns placeholder",
			elapsed:       10 * 365 * 24 * time.Hour,
			completeRatio: 0.01,
			wantETA:       "--",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := calculateETA(tc.elapsed, tc.completeRatio)
			if got != tc.wantETA {
				t.Errorf("calculateETA(%v, %v) = %q, want %q", tc.elapsed, tc.completeRatio, got, tc.wantETA)
			}
		})
	}
}

// TestTrackerLifecycle verifies discrete item tracking, background ticker flushes, rate/ETA formatting, clamping, and Done semantics.
func TestTrackerLifecycle(t *testing.T) {
	testCases := []struct {
		name    string
		total   int
		opts    []TrackerOption
		actions func(tracker *Tracker)
		advance time.Duration
		want    inspectionmetadata.TaskProgressSnapshot
	}{
		// Flushes unit-labeled discrete progress on the background ticker interval.
		{
			name:  "discrete progress with unit",
			total: 10,
			opts: []TrackerOption{
				WithUnit("logs"),
			},
			actions: func(tracker *Tracker) {
				tracker.Add(4)
				tracker.Inc()
			},
			advance: defaultUpdateInterval,
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "task-id",
				Label:   "task-id",
				Message: "5/10 logs",
				Ratio:   0.5,
			},
		},
		// Formats throughput rate and ETA after more than one second of virtual elapsed time.
		{
			name:  "elapsed over 1s formats throughput rate and ETA",
			total: 10,
			opts: []TrackerOption{
				WithUnit("logs"),
			},
			actions: func(tracker *Tracker) {
				tracker.Add(5)
			},
			advance: 2 * time.Second,
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "task-id",
				Label:   "task-id",
				Message: "5/10 logs (2.5 logs/s, ETA 2s)",
				Ratio:   0.5,
			},
		},
		// Flushes throughput rate and ETA at the exact 1s elapsed boundary.
		{
			name:  "exact 1s elapsed formats throughput rate and ETA",
			total: 10,
			opts: []TrackerOption{
				WithUnit("logs"),
			},
			actions: func(tracker *Tracker) {
				tracker.Add(5)
			},
			advance: time.Second,
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "task-id",
				Label:   "task-id",
				Message: "5/10 logs (5.0 logs/s, ETA 1s)",
				Ratio:   0.5,
			},
		},
		// Flushes the final completed count immediately when Done is called.
		{
			name:  "tracker done flushes completed count",
			total: 5,
			opts: []TrackerOption{
				WithUnit("items"),
			},
			actions: func(tracker *Tracker) {
				tracker.Add(5)
				tracker.Done()
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "task-id",
				Label:   "task-id",
				Message: "5/5 items",
				Ratio:   1.0,
			},
		},
		// Clamps counts above total to total and treats repeated Done calls as no-ops.
		{
			name:  "clamps count exceeding total and handles multiple Done calls",
			total: 5,
			opts: []TrackerOption{
				WithUnit("items"),
			},
			actions: func(tracker *Tracker) {
				tracker.Add(8)
				tracker.Done()
				tracker.Done()
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "task-id",
				Label:   "task-id",
				Message: "5/5 items",
				Ratio:   1.0,
			},
		},
		// Clamps negative completed counts to zero rather than emitting negative ratios or counts.
		{
			name:  "clamps negative count to zero",
			total: 10,
			opts: []TrackerOption{
				WithUnit("logs"),
			},
			actions: func(tracker *Tracker) {
				tracker.Add(-3)
				tracker.Done()
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "task-id",
				Label:   "task-id",
				Message: "0/10 logs",
				Ratio:   0,
			},
		},
		// Marks zero-total trackers indeterminate until Done is invoked.
		{
			name:    "zero total starts indeterminate before done is called",
			total:   0,
			actions: func(_ *Tracker) {},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:            "task-id",
				Label:         "task-id",
				Indeterminate: true,
			},
		},
		// Marks negative-total trackers indeterminate until Done is invoked.
		{
			name:    "negative total starts indeterminate before done is called",
			total:   -5,
			actions: func(_ *Tracker) {},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:            "task-id",
				Label:         "task-id",
				Indeterminate: true,
			},
		},
		// Transitions a zero-total indeterminate tracker to Complete when Done is called.
		{
			name:  "zero total starts indeterminate and resolves on done",
			total: 0,
			actions: func(tracker *Tracker) {
				tracker.Done()
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "task-id",
				Label:   "task-id",
				Message: "Complete",
				Ratio:   1.0,
			},
		},
		// Formats raw counts and items/s when no unit option is provided.
		{
			name:  "discrete progress without unit option formats raw count and items/s",
			total: 10,
			actions: func(tracker *Tracker) {
				tracker.Add(5)
			},
			advance: 2 * time.Second,
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "task-id",
				Label:   "task-id",
				Message: "5/10 (2.5 items/s, ETA 2s)",
				Ratio:   0.5,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			taskProgress := inspectionmetadata.NewTaskProgressMetadata("task-id")
			ctx := WithContext(context.Background(), taskProgress)
			var got inspectionmetadata.TaskProgressSnapshot

			synctest.Test(t, func(t *testing.T) {
				tracker := NewTracker(ctx, tc.total, tc.opts...)
				defer tracker.Done()
				tc.actions(tracker)
				if tc.advance > 0 {
					<-time.After(tc.advance)
					synctest.Wait()
				}
				got = taskProgress.Snapshot()
			})

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("TaskProgressMetadata.Snapshot() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestTrackerDoneStopsTicker verifies Done stops the background ticker so subsequent ticks cannot overwrite later updates.
func TestTrackerDoneStopsTicker(t *testing.T) {
	taskProgress := inspectionmetadata.NewTaskProgressMetadata("task-id")
	var got inspectionmetadata.TaskProgressSnapshot

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(WithContext(context.Background(), taskProgress))
		defer cancel()

		tracker := NewTracker(ctx, 10, WithUnit("logs"))
		tracker.Add(5)
		tracker.Done()
		Report(ctx, 0.2, "after done")

		<-time.After(defaultUpdateInterval)
		synctest.Wait()
		got = taskProgress.Snapshot()
	})

	want := inspectionmetadata.TaskProgressSnapshot{
		ID:      "task-id",
		Label:   "task-id",
		Message: "after done",
		Ratio:   0.2,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("TaskProgressMetadata.Snapshot() mismatch (-want +got):\n%s", diff)
	}
}

// TestTrackerConcurrentUpdatesAndDone verifies thread-safe concurrent Inc/Add updates and concurrent Done calls under -race.
func TestTrackerConcurrentUpdatesAndDone(t *testing.T) {
	workers, iterations, doneCallers := 16, 50, 8
	if testing.Short() {
		workers, iterations, doneCallers = 4, 10, 4
	}
	total := workers * iterations * 3

	taskProgress := inspectionmetadata.NewTaskProgressMetadata("task-id")
	ctx := WithContext(context.Background(), taskProgress)
	tracker := NewTracker(ctx, total, WithUnit("logs"))

	startUpdates := make(chan struct{})
	var updatesWG sync.WaitGroup
	updatesWG.Add(workers)
	for range workers {
		go func() {
			defer updatesWG.Done()
			<-startUpdates
			for range iterations {
				tracker.Inc()
				tracker.Add(2)
			}
		}()
	}

	close(startUpdates)
	updatesWG.Wait()

	startDone := make(chan struct{})
	var doneWG sync.WaitGroup
	doneWG.Add(doneCallers)
	for range doneCallers {
		go func() {
			defer doneWG.Done()
			<-startDone
			tracker.Done()
		}()
	}

	close(startDone)
	doneWG.Wait()

	got := taskProgress.Snapshot()
	wantWithoutMessage := inspectionmetadata.TaskProgressSnapshot{
		ID:    "task-id",
		Label: "task-id",
		Ratio: 1.0,
	}
	if diff := cmp.Diff(wantWithoutMessage, got, cmpopts.IgnoreFields(inspectionmetadata.TaskProgressSnapshot{}, "Message")); diff != "" {
		t.Errorf("TaskProgressMetadata.Snapshot() mismatch (-want +got):\n%s", diff)
	}
	wantPrefix := fmt.Sprintf("%d/%d logs", total, total)
	if !strings.HasPrefix(got.Message, wantPrefix) {
		t.Errorf("got.Message = %q, want prefix %q", got.Message, wantPrefix)
	}
}

// TestForEach verifies slice iteration, progress reporting, and early exit on errors or context cancellation.
func TestForEach(t *testing.T) {
	errProcessing := errors.New("processing error")

	testCases := []struct {
		name          string
		items         []int
		cancelAtIndex int
		failAtIndex   int
		wantErr       error
		wantVisited   []int
		wantSnap      inspectionmetadata.TaskProgressSnapshot
	}{
		// Iterates through every item in order and completes with 100 percent progress.
		{
			name:          "completes all items successfully",
			items:         []int{10, 20, 30, 40},
			cancelAtIndex: -1,
			failAtIndex:   -1,
			wantVisited:   []int{10, 20, 30, 40},
			wantSnap: inspectionmetadata.TaskProgressSnapshot{
				ID:      "foreach-task",
				Label:   "foreach-task",
				Message: "4/4 lines",
				Ratio:   1.0,
			},
		},
		// Completes an empty slice immediately as Complete with ratio 1.0.
		{
			name:          "empty slice completes immediately with ratio 1.0",
			items:         []int{},
			cancelAtIndex: -1,
			failAtIndex:   -1,
			wantSnap: inspectionmetadata.TaskProgressSnapshot{
				ID:      "foreach-task",
				Label:   "foreach-task",
				Message: "Complete",
				Ratio:   1.0,
			},
		},
		// Stops on callback error, returns that error, and flushes completed items up to failure.
		{
			name:          "stops early on error and preserves actual progress",
			items:         []int{10, 20, 30, 40},
			cancelAtIndex: -1,
			failAtIndex:   2,
			wantErr:       errProcessing,
			wantVisited:   []int{10, 20, 30},
			wantSnap: inspectionmetadata.TaskProgressSnapshot{
				ID:      "foreach-task",
				Label:   "foreach-task",
				Message: "2/4 lines",
				Ratio:   0.5,
			},
		},
		// Stops on the next iteration after context cancellation and returns context.Canceled.
		{
			name:          "stops early when context is cancelled",
			items:         []int{10, 20, 30, 40},
			cancelAtIndex: 1,
			failAtIndex:   -1,
			wantErr:       context.Canceled,
			wantVisited:   []int{10, 20},
			wantSnap: inspectionmetadata.TaskProgressSnapshot{
				ID:      "foreach-task",
				Label:   "foreach-task",
				Message: "2/4 lines",
				Ratio:   0.5,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			taskProgress := inspectionmetadata.NewTaskProgressMetadata("foreach-task")
			var visited []int
			var gotErr error
			var gotSnap inspectionmetadata.TaskProgressSnapshot

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(WithContext(context.Background(), taskProgress))
				defer cancel()

				gotErr = ForEach(ctx, tc.items, func(index int, item int) error {
					visited = append(visited, item)
					switch index {
					case tc.cancelAtIndex:
						cancel()
					case tc.failAtIndex:
						return errProcessing
					}
					return nil
				}, WithUnit("lines"))
				gotSnap = taskProgress.Snapshot()
			})

			if !errors.Is(gotErr, tc.wantErr) {
				t.Errorf("ForEach() error = %v, want %v", gotErr, tc.wantErr)
			}
			if diff := cmp.Diff(tc.wantVisited, visited); diff != "" {
				t.Errorf("visited items mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantSnap, gotSnap); diff != "" {
				t.Errorf("TaskProgressMetadata.Snapshot() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRatioTracker verifies streaming ratio updates, step prefixes, throughput/ETA formatting, and Done semantics.
func TestRatioTracker(t *testing.T) {
	testCases := []struct {
		name    string
		opts    []TrackerOption
		advance time.Duration
		actions func(ctx context.Context, tracker *RatioTracker)
		want    inspectionmetadata.TaskProgressSnapshot
	}{
		// Formats sub-second streaming progress with step prefix and unit label.
		{
			name: "sub-second update with step and log unit",
			opts: []TrackerOption{WithUnit("logs")},
			actions: func(_ context.Context, tracker *RatioTracker) {
				tracker.Update(0.25, 500, WithStep(1, 4))
				tracker.Done()
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "ratio-task",
				Label:   "ratio-task",
				Message: "[1/4] 500 logs",
				Ratio:   0.25,
			},
		},
		// Formats throughput and ETA with a custom unit when elapsed exceeds one second.
		{
			name:    "elapsed over 1s with non-log unit formats chunks/s and ETA",
			opts:    []TrackerOption{WithUnit("chunks")},
			advance: 2 * time.Second,
			actions: func(_ context.Context, tracker *RatioTracker) {
				tracker.Update(0.5, 20)
				tracker.Done()
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "ratio-task",
				Label:   "ratio-task",
				Message: "20 chunks (10.00 chunks/s, ETA 2s)",
				Ratio:   0.5,
			},
		},
		// Formats throughput and ETA at the exact 1s elapsed boundary.
		{
			name:    "exact 1s elapsed formats rate and ETA",
			opts:    []TrackerOption{WithUnit("logs")},
			advance: time.Second,
			actions: func(_ context.Context, tracker *RatioTracker) {
				tracker.Update(0.5, 10)
				tracker.Done()
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "ratio-task",
				Label:   "ratio-task",
				Message: "10 logs (10.00 logs/s, ETA 1s)",
				Ratio:   0.5,
			},
		},
		// Formats rate using items/s and ETA 0s when unit is empty and ratio reaches 1.0.
		{
			name:    "elapsed over 1s with empty unit formats items/s",
			advance: 2 * time.Second,
			actions: func(_ context.Context, tracker *RatioTracker) {
				tracker.Update(1.0, 100)
				tracker.Done()
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "ratio-task",
				Label:   "ratio-task",
				Message: "100 (50.00 items/s, ETA 0s)",
				Ratio:   1.0,
			},
		},
		// Marks progress Complete when Done is called without any prior Update calls.
		{
			name: "zero updates before Done marks Complete",
			opts: []TrackerOption{WithUnit("logs")},
			actions: func(_ context.Context, tracker *RatioTracker) {
				tracker.Done()
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "ratio-task",
				Label:   "ratio-task",
				Message: "Complete",
				Ratio:   1.0,
			},
		},
		// Ignores late Update calls after Done has finalized the tracker.
		{
			name: "update after Done is ignored",
			opts: []TrackerOption{WithUnit("logs")},
			actions: func(_ context.Context, tracker *RatioTracker) {
				tracker.Done()
				tracker.Update(0.5, 10)
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "ratio-task",
				Label:   "ratio-task",
				Message: "Complete",
				Ratio:   1.0,
			},
		},
		// Treats subsequent Done calls as no-ops even when no Update occurred before the first Done.
		{
			name: "repeated Done without Update preserves subsequent Report",
			opts: []TrackerOption{WithUnit("logs")},
			actions: func(ctx context.Context, tracker *RatioTracker) {
				tracker.Done()
				Report(ctx, 0.2, "after done")
				tracker.Done()
			},
			want: inspectionmetadata.TaskProgressSnapshot{
				ID:      "ratio-task",
				Label:   "ratio-task",
				Message: "after done",
				Ratio:   0.2,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			taskProgress := inspectionmetadata.NewTaskProgressMetadata("ratio-task")
			ctx := WithContext(context.Background(), taskProgress)
			var got inspectionmetadata.TaskProgressSnapshot

			synctest.Test(t, func(t *testing.T) {
				tracker := NewRatioTracker(ctx, tc.opts...)
				if tc.advance > 0 {
					<-time.After(tc.advance)
					synctest.Wait()
				}
				tc.actions(ctx, tracker)
				got = taskProgress.Snapshot()
			})

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("TaskProgressMetadata.Snapshot() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRatioTrackerConcurrentUpdateAndDone verifies linearizable outcomes and post-Done immutability under concurrent Update and Done calls.
func TestRatioTrackerConcurrentUpdateAndDone(t *testing.T) {
	updateWorkers, doneWorkers := 16, 8
	if testing.Short() {
		updateWorkers, doneWorkers = 4, 4
	}

	taskProgress := inspectionmetadata.NewTaskProgressMetadata("ratio-task")
	ctx := WithContext(context.Background(), taskProgress)
	tracker := NewRatioTracker(ctx, WithUnit("logs"))

	startGate := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(updateWorkers + doneWorkers)
	for range updateWorkers {
		go func() {
			defer wg.Done()
			<-startGate
			tracker.Update(0.5, 10, WithStep(1, 2))
		}()
	}
	for range doneWorkers {
		go func() {
			defer wg.Done()
			<-startGate
			tracker.Done()
		}()
	}

	close(startGate)
	wg.Wait()
	afterRace := taskProgress.Snapshot()
	tracker.Done()
	tracker.Update(0.9, 99)
	afterPostDone := taskProgress.Snapshot()

	wantComplete := inspectionmetadata.TaskProgressSnapshot{
		ID:      "ratio-task",
		Label:   "ratio-task",
		Message: "Complete",
		Ratio:   1.0,
	}
	isValidUpdated := afterRace.Ratio == 0.5 && afterRace.Message != "" && !afterRace.Indeterminate
	if cmp.Diff(wantComplete, afterRace) != "" && !isValidUpdated {
		t.Errorf("concurrent terminal snapshot = %+v, want Complete (1.0) or valid Update (0.5)", afterRace)
	}
	if diff := cmp.Diff(afterRace, afterPostDone); diff != "" {
		t.Errorf("post-Done snapshot mutated (-before +after):\n%s", diff)
	}
}
