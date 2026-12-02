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

package worker

import (
	"context"
	"errors"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"
)

// TestParallelChunkMap verifies chunk partitioning, worker count clamping, result ordering, and error propagation.
func TestParallelChunkMap(t *testing.T) {
	testCases := []struct {
		name        string
		items       []int
		numWorkers  int
		workerFunc  func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) ([]int, error)
		wantResults [][]int
		wantErr     bool
	}{
		// Returns nil without invoking workers for a nil input slice.
		{
			name:       "processes empty slice",
			items:      nil,
			numWorkers: 4,
			workerFunc: func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) ([]int, error) {
				return chunk, nil
			},
			wantResults: nil,
			wantErr:     false,
		},
		// Maps integers across chunks and preserves worker chunk order.
		{
			name:       "maps integers across chunks in order",
			items:      []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
			numWorkers: 3,
			workerFunc: func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) ([]int, error) {
				mapped := make([]int, len(chunk))
				for idx, item := range chunk {
					mapped[idx] = item * 2
					onProcessed(1)
				}
				return mapped, nil
			},
			wantResults: [][]int{
				{2, 4, 6, 8},
				{10, 12, 14, 16},
				{18, 20},
			},
			wantErr: false,
		},
		// Reduces worker count when chunk-size rounding yields fewer chunks than requested.
		{
			name:       "adjusts worker count when chunkSize rounding yields fewer chunks",
			items:      []int{1, 2, 3, 4, 5},
			numWorkers: 4,
			workerFunc: func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) ([]int, error) {
				return chunk, nil
			},
			wantResults: [][]int{
				{1, 2},
				{3, 4},
				{5},
			},
			wantErr: false,
		},
		// Clamps NumWorkers above item count down to len(items).
		{
			name:       "clamps worker count to item count",
			items:      []int{1, 2},
			numWorkers: 10,
			workerFunc: func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) ([]int, error) {
				return chunk, nil
			},
			wantResults: [][]int{{1}, {2}},
			wantErr:     false,
		},
		// Propagates errors returned by any worker goroutine.
		{
			name:       "propagates error from worker function",
			items:      []int{1, 2, 3, 4},
			numWorkers: 2,
			workerFunc: func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) ([]int, error) {
				if workerIdx == 1 {
					return nil, errors.New("test worker error")
				}
				return chunk, nil
			},
			wantResults: nil,
			wantErr:     true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParallelChunkMap(
				t.Context(),
				tc.items,
				tc.workerFunc,
				nil,
				ProgressOptions{NumWorkers: tc.numWorkers},
			)

			if (err != nil) != tc.wantErr {
				t.Fatalf("ParallelChunkMap() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if diff := cmp.Diff(tc.wantResults, got); diff != "" {
				t.Errorf("ParallelChunkMap() results mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestParallelChunkMap_DefaultNumWorkers verifies that non-positive NumWorkers defaults to GOMAXPROCS.
func TestParallelChunkMap_DefaultNumWorkers(t *testing.T) {
	prev := runtime.GOMAXPROCS(2)
	t.Cleanup(func() {
		runtime.GOMAXPROCS(prev)
	})

	testCases := []struct {
		name        string
		numWorkers  int
		wantResults [][]int
	}{
		// Defaults zero NumWorkers to GOMAXPROCS and partitions four items into two chunks.
		{
			name:        "zero NumWorkers defaults to GOMAXPROCS",
			numWorkers:  0,
			wantResults: [][]int{{1, 2}, {3, 4}},
		},
		// Defaults negative NumWorkers to GOMAXPROCS and partitions four items into two chunks.
		{
			name:        "negative NumWorkers defaults to GOMAXPROCS",
			numWorkers:  -1,
			wantResults: [][]int{{1, 2}, {3, 4}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParallelChunkMap(
				t.Context(),
				[]int{1, 2, 3, 4},
				func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) ([]int, error) {
					return chunk, nil
				},
				nil,
				ProgressOptions{NumWorkers: tc.numWorkers},
			)

			if err != nil {
				t.Fatalf("ParallelChunkMap() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.wantResults, got); diff != "" {
				t.Errorf("ParallelChunkMap() results mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestParallelChunkMap_ProgressReporting deterministically verifies periodic progress updates and the final progress report.
func TestParallelChunkMap_ProgressReporting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		items := make([]int, 100)
		tickObserved := make(chan struct{})
		var observeOnce sync.Once
		var reportedPcts []float64
		var reportedMsgs []string
		onProgress := func(pct float64, msg string) error {
			reportedPcts = append(reportedPcts, pct)
			reportedMsgs = append(reportedMsgs, msg)
			observeOnce.Do(func() { close(tickObserved) })
			return nil
		}
		opts := ProgressOptions{
			Interval:    10 * time.Millisecond,
			MessageFmt:  "Items (%d/%d)",
			MinProgress: 0.10,
			MaxProgress: 0.80,
			NumWorkers:  4,
		}

		_, err := ParallelChunkMap(
			t.Context(),
			items,
			func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) (int, error) {
				half := len(chunk) / 2
				onProcessed(half)
				<-tickObserved
				onProcessed(len(chunk) - half)
				return len(chunk), nil
			},
			onProgress,
			opts,
		)

		if err != nil {
			t.Fatalf("ParallelChunkMap() unexpected error = %v", err)
		}
		if len(reportedPcts) < 2 {
			t.Fatalf("len(reportedPcts) = %d, want >= 2 (periodic and final)", len(reportedPcts))
		}
		if firstPct := reportedPcts[0]; firstPct <= 0.10 || firstPct >= 0.80 {
			t.Errorf("first periodic progress = %f, want strictly between 0.10 and 0.80", firstPct)
		}
		if lastPct := reportedPcts[len(reportedPcts)-1]; lastPct != 0.80 {
			t.Errorf("final progress = %f, want 0.80", lastPct)
		}
		if lastMsg := reportedMsgs[len(reportedMsgs)-1]; lastMsg != "Items (100/100)" {
			t.Errorf("final message = %q, want %q", lastMsg, "Items (100/100)")
		}
	})
}

// TestParallelChunkMap_ProgressFormatting verifies progress fraction clamping, bounds fallback, message formatting, and ignored callback errors.
func TestParallelChunkMap_ProgressFormatting(t *testing.T) {
	type progressReport struct {
		Pct float64
		Msg string
	}

	testCases := []struct {
		name        string
		deltaOffset int
		opts        ProgressOptions
		progressErr error
		want        progressReport
	}{
		// Clamps fraction above 1.0 to MaxProgress when workers report more items than total.
		{
			name:        "clamps processed count above total to MaxProgress",
			deltaOffset: 10,
			opts: ProgressOptions{
				MessageFmt:  "Items (%d/%d)",
				MinProgress: 0.20,
				MaxProgress: 0.80,
				NumWorkers:  1,
			},
			want: progressReport{Pct: 0.80, Msg: "Items (14/4)"},
		},
		// Clamps negative processed counts to 0.0 fraction so progress stays at MinProgress.
		{
			name:        "clamps negative processed count to MinProgress",
			deltaOffset: -10,
			opts: ProgressOptions{
				MessageFmt:  "Items (%d/%d)",
				MinProgress: 0.25,
				MaxProgress: 0.75,
				NumWorkers:  1,
			},
			want: progressReport{Pct: 0.25, Msg: "Items (-6/4)"},
		},
		// Preserves non-decreasing progress when MinProgress exceeds 1.0 and MaxProgress is unset.
		{
			name: "keeps non-decreasing progress when MinProgress exceeds one",
			opts: ProgressOptions{
				MinProgress: 2.0,
				MaxProgress: 0.0,
				NumWorkers:  1,
			},
			want: progressReport{Pct: 2.0, Msg: ""},
		},
		// Defaults MaxProgress to 1.0 when MaxProgress <= MinProgress and MinProgress <= 1.0.
		{
			name: "defaults MaxProgress to one when not above MinProgress",
			opts: ProgressOptions{
				MinProgress: 0.50,
				MaxProgress: 0.0,
				NumWorkers:  1,
			},
			want: progressReport{Pct: 1.0, Msg: ""},
		},
		// Defaults MaxProgress to 1.0 when MaxProgress equals MinProgress below 1.0.
		{
			name: "defaults MaxProgress to one when equal to MinProgress",
			opts: ProgressOptions{
				MinProgress: 0.50,
				MaxProgress: 0.50,
				NumWorkers:  1,
			},
			want: progressReport{Pct: 1.0, Msg: ""},
		},
		// Emits MessageFmt verbatim when fewer than two %d verbs are present.
		{
			name: "emits MessageFmt verbatim with fewer than two %d verbs",
			opts: ProgressOptions{
				MessageFmt:  "Processing (%d)",
				MinProgress: 0.0,
				MaxProgress: 1.0,
				NumWorkers:  1,
			},
			want: progressReport{Pct: 1.0, Msg: "Processing (%d)"},
		},
		// Emits MessageFmt verbatim when three %d verbs are present instead of producing MISSING placeholders.
		{
			name: "emits MessageFmt verbatim with three %d verbs",
			opts: ProgressOptions{
				MessageFmt:  "Step %d/%d/%d",
				MinProgress: 0.0,
				MaxProgress: 1.0,
				NumWorkers:  1,
			},
			want: progressReport{Pct: 1.0, Msg: "Step %d/%d/%d"},
		},
		// Ignores errors returned by onProgress and completes ParallelChunkMap normally.
		{
			name: "ignores error returned by onProgress",
			opts: ProgressOptions{
				MessageFmt:  "Done %d/%d",
				MinProgress: 0.0,
				MaxProgress: 1.0,
				NumWorkers:  1,
			},
			progressErr: errors.New("callback error"),
			want:        progressReport{Pct: 1.0, Msg: "Done 4/4"},
		},
		// Emits MessageFmt verbatim when escaped %% precedes d placeholders instead of formatting.
		{
			name: "emits MessageFmt verbatim with escaped %%d placeholders",
			opts: ProgressOptions{
				MessageFmt:  "%%d/%%d",
				MinProgress: 0.0,
				MaxProgress: 1.0,
				NumWorkers:  1,
			},
			want: progressReport{Pct: 1.0, Msg: "%%d/%%d"},
		},
		// Emits MessageFmt verbatim when an extra non-%d verb is present alongside two %d verbs.
		{
			name: "emits MessageFmt verbatim with extra %s verb",
			opts: ProgressOptions{
				MessageFmt:  "%d/%d %s",
				MinProgress: 0.0,
				MaxProgress: 1.0,
				NumWorkers:  1,
			},
			want: progressReport{Pct: 1.0, Msg: "%d/%d %s"},
		},
		// Formats MessageFmt when escaped %% appears alongside exactly two unescaped %d verbs.
		{
			name: "formats MessageFmt with escaped %% and two %d verbs",
			opts: ProgressOptions{
				MessageFmt:  "100%% (%d/%d)",
				MinProgress: 0.0,
				MaxProgress: 1.0,
				NumWorkers:  1,
			},
			want: progressReport{Pct: 1.0, Msg: "100% (4/4)"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var gotReports []progressReport
			onProgress := func(pct float64, msg string) error {
				gotReports = append(gotReports, progressReport{Pct: pct, Msg: msg})
				return tc.progressErr
			}

			gotResults, err := ParallelChunkMap(
				t.Context(),
				[]int{1, 2, 3, 4},
				func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) (int, error) {
					onProcessed(len(chunk) + tc.deltaOffset)
					return len(chunk), nil
				},
				onProgress,
				tc.opts,
			)

			if err != nil {
				t.Fatalf("ParallelChunkMap() unexpected error = %v", err)
			}
			if diff := cmp.Diff([]int{4}, gotResults); diff != "" {
				t.Errorf("ParallelChunkMap() results mismatch (-want +got):\n%s", diff)
			}
			if len(gotReports) == 0 {
				t.Fatalf("expected at least one progress report, got none")
			}
			if diff := cmp.Diff(tc.want, gotReports[len(gotReports)-1]); diff != "" {
				t.Errorf("final progress report mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestParallelChunkMap_Cancellation verifies pre-canceled context checks, empty-slice precedence, and mid-flight cancellation.
func TestParallelChunkMap_Cancellation(t *testing.T) {
	type callCounts struct {
		workers  atomic.Int32
		progress atomic.Int32
	}

	testCases := []struct {
		name      string
		items     []int
		setup     func(t *testing.T, counts *callCounts) (context.Context, func(context.Context, int, []int, func(int)) (int, error), ProgressCallback, func())
		wantNoOps bool
		wantErr   error
	}{
		// Returns context.Canceled immediately without invoking workers when ctx is pre-canceled.
		{
			name:  "returns error immediately when context is already canceled",
			items: []int{1, 2, 3, 4, 5, 6, 7, 8},
			setup: func(t *testing.T, counts *callCounts) (context.Context, func(context.Context, int, []int, func(int)) (int, error), ProgressCallback, func()) {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				worker := func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) (int, error) {
					counts.workers.Add(1)
					return len(chunk), nil
				}
				onProgress := func(pct float64, msg string) error {
					counts.progress.Add(1)
					return nil
				}
				return ctx, worker, onProgress, func() {}
			},
			wantNoOps: true,
			wantErr:   context.Canceled,
		},
		// Checks ctx.Err() before len(items) == 0 so a pre-canceled context with empty items returns context.Canceled.
		{
			name:  "returns error before empty slice check when context is already canceled",
			items: nil,
			setup: func(t *testing.T, counts *callCounts) (context.Context, func(context.Context, int, []int, func(int)) (int, error), ProgressCallback, func()) {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				worker := func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) (int, error) {
					counts.workers.Add(1)
					return len(chunk), nil
				}
				onProgress := func(pct float64, msg string) error {
					counts.progress.Add(1)
					return nil
				}
				return ctx, worker, onProgress, func() {}
			},
			wantNoOps: true,
			wantErr:   context.Canceled,
		},
		// Cancels mid-flight workers deterministically via channel handshaking once execution starts.
		{
			name:  "aborts worker execution when context is canceled mid-flight",
			items: []int{1, 2, 3, 4, 5, 6, 7, 8},
			setup: func(t *testing.T, counts *callCounts) (context.Context, func(context.Context, int, []int, func(int)) (int, error), ProgressCallback, func()) {
				ctx, cancel := context.WithCancel(t.Context())
				started := make(chan struct{})
				triggerDone := make(chan struct{})
				var once sync.Once
				go func() {
					defer close(triggerDone)
					<-started
					cancel()
				}()
				worker := func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) (int, error) {
					counts.workers.Add(1)
					once.Do(func() { close(started) })
					<-ctx.Done()
					return 0, ctx.Err()
				}
				cleanup := func() {
					cancel()
					<-triggerDone
				}
				return ctx, worker, nil, cleanup
			},
			wantErr: context.Canceled,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var counts callCounts
			ctx, worker, onProgress, cleanup := tc.setup(t, &counts)
			defer cleanup()

			_, err := ParallelChunkMap(
				ctx,
				tc.items,
				worker,
				onProgress,
				ProgressOptions{NumWorkers: 2},
			)

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ParallelChunkMap() error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantNoOps && (counts.workers.Load() != 0 || counts.progress.Load() != 0) {
				t.Errorf("got worker=%d progress=%d calls, want 0", counts.workers.Load(), counts.progress.Load())
			}
		})
	}
}

// TestParallelChunkMap_CancelStopsProgressReporter deterministically verifies that canceling ctx stops the reporter goroutine before workers exit.
func TestParallelChunkMap_CancelStopsProgressReporter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		workerStarted := make(chan struct{})
		releaseWorker := make(chan struct{})
		errCh := make(chan error, 1)
		var progressCount atomic.Int32

		go func() {
			_, err := ParallelChunkMap(
				ctx,
				[]int{1, 2},
				func(ctx context.Context, workerIdx int, chunk []int, onProcessed func(int)) (int, error) {
					close(workerStarted)
					<-releaseWorker
					return len(chunk), ctx.Err()
				},
				func(pct float64, msg string) error {
					progressCount.Add(1)
					return nil
				},
				ProgressOptions{Interval: 10 * time.Millisecond, NumWorkers: 1},
			)
			errCh <- err
		}()

		<-workerStarted
		cancel()
		// Wait until the reporter goroutine exits on <-ctx.Done() while the worker stays blocked.
		synctest.Wait()

		// Advance fake time past Interval to verify the stopped reporter emits no periodic ticks.
		timer := time.NewTimer(25 * time.Millisecond)
		defer timer.Stop()
		<-timer.C

		countAfterCancel := progressCount.Load()
		close(releaseWorker)
		err := <-errCh

		if !errors.Is(err, context.Canceled) {
			t.Errorf("ParallelChunkMap() error = %v, want %v", err, context.Canceled)
		}
		if countAfterCancel != 0 {
			t.Errorf("progress reports before worker exit = %d, want 0", countAfterCancel)
		}
		if finalCount := progressCount.Load(); finalCount != 1 {
			t.Errorf("final progress reports after worker exit = %d, want 1", finalCount)
		}
	})
}

// TestParallelChunkMap_MaxIntZeroSizeItems verifies chunk layout and slice bounds do not overflow signed int on math.MaxInt zero-size items.
func TestParallelChunkMap_MaxIntZeroSizeItems(t *testing.T) {
	items := make([]struct{}, math.MaxInt)
	testCases := []struct {
		name       string
		numWorkers int
	}{
		// Processes math.MaxInt items with a single worker without chunk-size overflow.
		{
			name:       "single worker",
			numWorkers: 1,
		},
		// Processes math.MaxInt items across two workers without chunk-size overflow.
		{
			name:       "two workers",
			numWorkers: 2,
		},
		// Processes math.MaxInt items across three workers without chunk-size or slice-end overflow.
		{
			name:       "three workers",
			numWorkers: 3,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParallelChunkMap(
				t.Context(),
				items,
				func(ctx context.Context, workerIdx int, chunk []struct{}, onProcessed func(int)) (int, error) {
					return len(chunk), nil
				},
				nil,
				ProgressOptions{NumWorkers: tc.numWorkers},
			)

			if err != nil {
				t.Fatalf("ParallelChunkMap() unexpected error: %v", err)
			}
			if len(got) != tc.numWorkers {
				t.Fatalf("len(got) = %d, want %d", len(got), tc.numWorkers)
			}
			var total uint64
			for _, chunkLen := range got {
				total += uint64(chunkLen)
			}
			if total != uint64(math.MaxInt) {
				t.Errorf("total processed = %d, want %d", total, uint64(math.MaxInt))
			}
		})
	}
}
