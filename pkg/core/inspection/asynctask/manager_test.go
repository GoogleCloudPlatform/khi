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

package asynctask

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

var errTaskFailure = errors.New("task failure")

// TestAsyncTaskManager_DoAsyncOrGet verifies non-blocking status reporting, worker coalescing, and result memoization.
func TestAsyncTaskManager_DoAsyncOrGet(t *testing.T) {
	testCases := []struct {
		name        string
		workerVal   string
		workerErr   error
		wantInitial AsyncTaskResult[string]
		wantFinal   AsyncTaskResult[string]
	}{
		// Caches a completed worker result and avoids re-executing the worker while in flight.
		{
			name:        "successful async task execution and memoization",
			workerVal:   "success-result",
			wantInitial: AsyncTaskResult[string]{Status: StatusRunning},
			wantFinal:   AsyncTaskResult[string]{Status: StatusCompleted, Value: "success-result"},
		},
		// Caches a failed worker error and avoids re-executing the worker while in flight.
		{
			name:        "failed async task execution and error memoization",
			workerErr:   errTaskFailure,
			wantInitial: AsyncTaskResult[string]{Status: StatusRunning},
			wantFinal:   AsyncTaskResult[string]{Status: StatusFailed, Error: errTaskFailure},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange.
			mgr := NewAsyncTaskManager[string, string]()
			defer mgr.Close()
			var workerCalls atomic.Int32
			var initial, second, final AsyncTaskResult[string]

			// Act.
			synctest.Test(t, func(t *testing.T) {
				releaseCh := make(chan struct{})
				worker := func(ctx context.Context) (string, error) {
					workerCalls.Add(1)
					<-releaseCh
					return tc.workerVal, tc.workerErr
				}

				initial = mgr.DoAsyncOrGet("slot-1", "input-1", worker)
				// Querying the same inputKey while running must coalesce onto the active flight.
				second = mgr.DoAsyncOrGet("slot-1", "input-1", worker)
				close(releaseCh)
				synctest.Wait()
				final = mgr.DoAsyncOrGet("slot-1", "input-1", nil)
			})

			// Assert.
			if diff := cmp.Diff(tc.wantInitial, initial, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("initial result mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantInitial, second, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("in-flight result mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantFinal, final, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("final result mismatch (-want +got):\n%s", diff)
			}
			if gotCalls := workerCalls.Load(); gotCalls != 1 {
				t.Errorf("worker call count = %d, want 1", gotCalls)
			}
		})
	}
}

// TestAsyncTaskManager_CancelOnInputKeyChange verifies that changing inputKey cancels the outdated flight and discards its stale result.
func TestAsyncTaskManager_CancelOnInputKeyChange(t *testing.T) {
	// Arrange.
	mgr := NewAsyncTaskManager[string, string]()
	defer mgr.Close()
	var task1Canceled atomic.Bool
	var task2Ran atomic.Bool
	var resultB, resultA AsyncTaskResult[string]

	// Act.
	synctest.Test(t, func(t *testing.T) {
		task1Started := make(chan struct{})
		task2Started := make(chan struct{})
		releaseTask2 := make(chan struct{})

		mgr.DoAsyncOrGet("slot-1", "input-A", func(ctx context.Context) (string, error) {
			close(task1Started)
			<-ctx.Done()
			task1Canceled.Store(true)
			return "stale-A", nil
		})
		<-task1Started

		// Switch to input-B while task 1 is still active in m.inFlight.
		mgr.DoAsyncOrGet("slot-1", "input-B", func(ctx context.Context) (string, error) {
			task2Ran.Store(true)
			close(task2Started)
			<-releaseTask2
			return "result-B", nil
		})
		<-task2Started

		// Let task 1 run completeFlight while task 2 remains active in m.inFlight["slot-1"].
		synctest.Wait()

		close(releaseTask2)
		synctest.Wait()

		resultB = mgr.DoAsyncOrGet("slot-1", "input-B", nil)
		// Verify canceled input-A was not cached and starts a fresh flight.
		resultA = mgr.DoAsyncOrGet("slot-1", "input-A", func(ctx context.Context) (string, error) {
			return "fresh-A", nil
		})
		synctest.Wait()
	})

	// Assert.
	if !task1Canceled.Load() {
		t.Errorf("expected task 1 to be canceled upon input change, but it was not")
	}
	if !task2Ran.Load() {
		t.Errorf("expected task 2 to run for new input key, but it did not")
	}
	wantResultB := AsyncTaskResult[string]{
		Status: StatusCompleted,
		Value:  "result-B",
	}
	if diff := cmp.Diff(wantResultB, resultB, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("result B mismatch (-want +got):\n%s", diff)
	}
	wantResultA := AsyncTaskResult[string]{Status: StatusRunning}
	if diff := cmp.Diff(wantResultA, resultA, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("result A mismatch (-want +got):\n%s", diff)
	}
}

// TestAsyncTaskManager_ResetAndCancel verifies slot Reset and Cancel behavior for cached and in-flight tasks.
func TestAsyncTaskManager_ResetAndCancel(t *testing.T) {
	testCases := []struct {
		name         string
		run          func(mgr *AsyncTaskManager[string, string], releaseCh chan struct{}, canceled, reRan *atomic.Bool) (AsyncTaskResult[string], AsyncTaskResult[string])
		wantCached   AsyncTaskResult[string]
		wantAfter    AsyncTaskResult[string]
		wantCanceled bool
		wantReRan    bool
	}{
		// Clears cached results on Reset so a subsequent request executes a new worker.
		{
			name: "reset clears cached result and allows re-execution",
			run: func(mgr *AsyncTaskManager[string, string], releaseCh chan struct{}, canceled, reRan *atomic.Bool) (AsyncTaskResult[string], AsyncTaskResult[string]) {
				mgr.DoAsyncOrGet("slot-1", "input-1", func(ctx context.Context) (string, error) {
					return "value-1", nil
				})
				synctest.Wait()

				cached := mgr.DoAsyncOrGet("slot-1", "input-1", nil)
				mgr.Reset("slot-1")

				afterReset := mgr.DoAsyncOrGet("slot-1", "input-1", func(ctx context.Context) (string, error) {
					reRan.Store(true)
					return "value-2", nil
				})
				synctest.Wait()
				return cached, afterReset
			},
			wantCached: AsyncTaskResult[string]{Status: StatusCompleted, Value: "value-1"},
			wantAfter:  AsyncTaskResult[string]{Status: StatusRunning},
			wantReRan:  true,
		},
		// Cancels an in-flight task on Reset, clears cached results, and discards stale results.
		{
			name: "reset cancels in-flight task and discards stale result",
			run: func(mgr *AsyncTaskManager[string, string], releaseCh chan struct{}, canceled, reRan *atomic.Bool) (AsyncTaskResult[string], AsyncTaskResult[string]) {
				mgr.DoAsyncOrGet("slot-1", "cached-input", func(ctx context.Context) (string, error) {
					return "cached-value", nil
				})
				synctest.Wait()

				started := make(chan struct{})
				mgr.DoAsyncOrGet("slot-1", "inflight-input", func(ctx context.Context) (string, error) {
					close(started)
					<-releaseCh
					canceled.Store(ctx.Err() != nil)
					return "stale-value", nil
				})
				<-started

				mgr.Reset("slot-1")
				close(releaseCh)
				synctest.Wait()

				cached := mgr.DoAsyncOrGet("slot-1", "cached-input", func(ctx context.Context) (string, error) {
					return "recomputed-cached", nil
				})
				synctest.Wait()
				afterReset := mgr.DoAsyncOrGet("slot-1", "inflight-input", func(ctx context.Context) (string, error) {
					reRan.Store(true)
					return "value-2", nil
				})
				synctest.Wait()
				return cached, afterReset
			},
			wantCached:   AsyncTaskResult[string]{Status: StatusRunning},
			wantAfter:    AsyncTaskResult[string]{Status: StatusRunning},
			wantCanceled: true,
			wantReRan:    true,
		},
		// Cancels an in-flight task on Cancel while keeping previously cached results intact.
		{
			name: "cancel stops in-flight task while preserving cached results",
			run: func(mgr *AsyncTaskManager[string, string], releaseCh chan struct{}, canceled, reRan *atomic.Bool) (AsyncTaskResult[string], AsyncTaskResult[string]) {
				mgr.DoAsyncOrGet("slot-1", "cached-input", func(ctx context.Context) (string, error) {
					return "cached-value", nil
				})
				synctest.Wait()

				started := make(chan struct{})
				mgr.DoAsyncOrGet("slot-1", "inflight-input", func(ctx context.Context) (string, error) {
					close(started)
					<-releaseCh
					canceled.Store(ctx.Err() != nil)
					return "stale-value", nil
				})
				<-started

				mgr.Cancel("slot-1")
				close(releaseCh)
				synctest.Wait()

				cached := mgr.DoAsyncOrGet("slot-1", "cached-input", nil)
				afterCancel := mgr.DoAsyncOrGet("slot-1", "inflight-input", func(ctx context.Context) (string, error) {
					reRan.Store(true)
					return "value-2", nil
				})
				synctest.Wait()
				return cached, afterCancel
			},
			wantCached:   AsyncTaskResult[string]{Status: StatusCompleted, Value: "cached-value"},
			wantAfter:    AsyncTaskResult[string]{Status: StatusRunning},
			wantCanceled: true,
			wantReRan:    true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange.
			mgr := NewAsyncTaskManager[string, string]()
			defer mgr.Close()
			var canceled atomic.Bool
			var reRan atomic.Bool
			var gotCached, gotAfter AsyncTaskResult[string]

			// Act.
			synctest.Test(t, func(t *testing.T) {
				releaseCh := make(chan struct{})
				gotCached, gotAfter = tc.run(mgr, releaseCh, &canceled, &reRan)
			})

			// Assert.
			if diff := cmp.Diff(tc.wantCached, gotCached, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("cached result mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantAfter, gotAfter, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("post-action result mismatch (-want +got):\n%s", diff)
			}
			if canceled.Load() != tc.wantCanceled {
				t.Errorf("in-flight canceled = %v, want %v", canceled.Load(), tc.wantCanceled)
			}
			if reRan.Load() != tc.wantReRan {
				t.Errorf("worker re-ran = %v, want %v", reRan.Load(), tc.wantReRan)
			}
		})
	}
}

// TestAsyncTaskManager_DoSyncOrGet verifies synchronous execution, in-flight coalescing, error propagation, and caller cancellation.
func TestAsyncTaskManager_DoSyncOrGet(t *testing.T) {
	workerErr := errors.New("worker execution failed")

	testCases := []struct {
		name             string
		setup            func(mgr *AsyncTaskManager[string, string], releaseCh <-chan struct{})
		worker           func(ctx context.Context) (string, error)
		unblock          func(cancel context.CancelFunc, releaseCh chan struct{})
		cleanup          func(releaseCh chan struct{})
		wantVal          string
		wantErr          error
		wantPostCall     AsyncTaskResult[string]
		wantAfterCleanup AsyncTaskResult[string]
	}{
		// Executes a new worker synchronously and caches the completed result.
		{
			name:  "immediate synchronous completion and caching when no task is running",
			setup: func(mgr *AsyncTaskManager[string, string], releaseCh <-chan struct{}) {},
			worker: func(ctx context.Context) (string, error) {
				return "immediate-result", nil
			},
			unblock:          func(cancel context.CancelFunc, releaseCh chan struct{}) { close(releaseCh) },
			cleanup:          func(releaseCh chan struct{}) {},
			wantVal:          "immediate-result",
			wantErr:          nil,
			wantPostCall:     AsyncTaskResult[string]{Status: StatusCompleted, Value: "immediate-result"},
			wantAfterCleanup: AsyncTaskResult[string]{Status: StatusCompleted, Value: "immediate-result"},
		},
		// Waits for an already running flight with the same inputKey instead of launching a duplicate worker.
		{
			name: "waits for already in-flight task started via DoAsyncOrGet",
			setup: func(mgr *AsyncTaskManager[string, string], releaseCh <-chan struct{}) {
				mgr.DoAsyncOrGet("slot-1", "input-1", func(ctx context.Context) (string, error) {
					<-releaseCh
					return "in-flight-result", nil
				})
			},
			worker: func(ctx context.Context) (string, error) {
				return "should-not-run", nil
			},
			unblock:          func(cancel context.CancelFunc, releaseCh chan struct{}) { close(releaseCh) },
			cleanup:          func(releaseCh chan struct{}) {},
			wantVal:          "in-flight-result",
			wantErr:          nil,
			wantPostCall:     AsyncTaskResult[string]{Status: StatusCompleted, Value: "in-flight-result"},
			wantAfterCleanup: AsyncTaskResult[string]{Status: StatusCompleted, Value: "in-flight-result"},
		},
		// Propagates and caches the worker error when the synchronous execution fails.
		{
			name:  "returns worker error when worker fails",
			setup: func(mgr *AsyncTaskManager[string, string], releaseCh <-chan struct{}) {},
			worker: func(ctx context.Context) (string, error) {
				return "", workerErr
			},
			unblock:          func(cancel context.CancelFunc, releaseCh chan struct{}) { close(releaseCh) },
			cleanup:          func(releaseCh chan struct{}) {},
			wantVal:          "",
			wantErr:          workerErr,
			wantPostCall:     AsyncTaskResult[string]{Status: StatusFailed, Error: workerErr},
			wantAfterCleanup: AsyncTaskResult[string]{Status: StatusFailed, Error: workerErr},
		},
		// Returns the caller context error when canceled while waiting without canceling the background flight.
		{
			name: "returns context error when context is canceled while waiting",
			setup: func(mgr *AsyncTaskManager[string, string], releaseCh <-chan struct{}) {
				mgr.DoAsyncOrGet("slot-1", "input-1", func(ctx context.Context) (string, error) {
					<-releaseCh
					return "slow-result", nil
				})
			},
			worker: func(ctx context.Context) (string, error) {
				return "should-not-run", nil
			},
			unblock:          func(cancel context.CancelFunc, releaseCh chan struct{}) { cancel() },
			cleanup:          func(releaseCh chan struct{}) { close(releaseCh) },
			wantVal:          "",
			wantErr:          context.Canceled,
			wantPostCall:     AsyncTaskResult[string]{Status: StatusRunning},
			wantAfterCleanup: AsyncTaskResult[string]{Status: StatusCompleted, Value: "slow-result"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange.
			mgr := NewAsyncTaskManager[string, string]()
			defer mgr.Close()
			var gotVal string
			var gotErr error
			var postCall, afterCleanup AsyncTaskResult[string]

			// Act.
			synctest.Test(t, func(t *testing.T) {
				releaseCh := make(chan struct{})
				syncDone := make(chan struct{})
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()

				tc.setup(mgr, releaseCh)
				go func() {
					gotVal, gotErr = mgr.DoSyncOrGet(ctx, "slot-1", "input-1", tc.worker)
					close(syncDone)
				}()
				synctest.Wait()

				tc.unblock(cancel, releaseCh)
				<-syncDone
				postCall = mgr.DoAsyncOrGet("slot-1", "input-1", nil)

				tc.cleanup(releaseCh)
				synctest.Wait()
				afterCleanup = mgr.DoAsyncOrGet("slot-1", "input-1", nil)
			})

			// Assert.
			if gotVal != tc.wantVal {
				t.Errorf("DoSyncOrGet() value = %q, want %q", gotVal, tc.wantVal)
			}
			if !errors.Is(gotErr, tc.wantErr) {
				t.Errorf("DoSyncOrGet() error = %v, want %v", gotErr, tc.wantErr)
			}
			if diff := cmp.Diff(tc.wantPostCall, postCall, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("post-call result mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantAfterCleanup, afterCleanup, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("after-cleanup result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAsyncTaskManager_Cancel_IdleSlot verifies that canceling an idle or unknown slot is a no-op and preserves cached results.
func TestAsyncTaskManager_Cancel_IdleSlot(t *testing.T) {
	// Arrange.
	mgr := NewAsyncTaskManager[string, string]()
	defer mgr.Close()
	var cached AsyncTaskResult[string]

	// Act.
	synctest.Test(t, func(t *testing.T) {
		mgr.DoAsyncOrGet("slot-1", "input-1", func(ctx context.Context) (string, error) {
			return "cached-value", nil
		})
		synctest.Wait()

		mgr.Cancel("slot-1")
		mgr.Cancel("unknown-slot")
		cached = mgr.DoAsyncOrGet("slot-1", "input-1", nil)
	})

	// Assert.
	want := AsyncTaskResult[string]{Status: StatusCompleted, Value: "cached-value"}
	if diff := cmp.Diff(want, cached, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("cached result mismatch (-want +got):\n%s", diff)
	}
}

// TestAsyncTaskManager_DoSyncOrGet_ContextCancellation verifies pre-canceled contexts and simultaneous caller and flight cancellation.
func TestAsyncTaskManager_DoSyncOrGet_ContextCancellation(t *testing.T) {
	testCases := []struct {
		name      string
		run       func(mgr *AsyncTaskManager[string, string], workerCalls *atomic.Int32) (string, error)
		wantCalls int32
	}{
		// Returns the context error immediately without starting a worker when ctx is already canceled.
		{
			name: "pre-canceled context does not launch worker",
			run: func(mgr *AsyncTaskManager[string, string], workerCalls *atomic.Int32) (string, error) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return mgr.DoSyncOrGet(ctx, "slot-1", "input-1", func(ctx context.Context) (string, error) {
					workerCalls.Add(1)
					return "should-not-run", nil
				})
			},
			wantCalls: 0,
		},
		// Returns the context error without restarting the worker when caller ctx and flight cancel together.
		{
			name: "simultaneous caller cancel and flight cancel returns context error without restarting",
			run: func(mgr *AsyncTaskManager[string, string], workerCalls *atomic.Int32) (string, error) {
				releaseCh := make(chan struct{})
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()

				var gotVal string
				var gotErr error
				syncDone := make(chan struct{})
				go func() {
					gotVal, gotErr = mgr.DoSyncOrGet(ctx, "slot-1", "input-1", func(ctx context.Context) (string, error) {
						workerCalls.Add(1)
						<-releaseCh
						return "stale", nil
					})
					close(syncDone)
				}()
				synctest.Wait()

				// Cancel both the caller context and the active flight, then release the worker.
				cancel()
				mgr.Cancel("slot-1")
				close(releaseCh)
				<-syncDone
				synctest.Wait()
				return gotVal, gotErr
			},
			wantCalls: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange.
			mgr := NewAsyncTaskManager[string, string]()
			defer mgr.Close()
			var workerCalls atomic.Int32
			var gotVal string
			var gotErr error

			// Act.
			synctest.Test(t, func(t *testing.T) {
				gotVal, gotErr = tc.run(mgr, &workerCalls)
			})

			// Assert.
			if gotVal != "" {
				t.Errorf("DoSyncOrGet() value = %q, want empty", gotVal)
			}
			if !errors.Is(gotErr, context.Canceled) {
				t.Errorf("DoSyncOrGet() error = %v, want %v", gotErr, context.Canceled)
			}
			if gotCalls := workerCalls.Load(); gotCalls != tc.wantCalls {
				t.Errorf("worker call count = %d, want %d", gotCalls, tc.wantCalls)
			}
		})
	}
}

// TestAsyncTaskManager_DoSyncOrGet_RestartsAfterReset verifies that DoSyncOrGet restarts and returns the new result when Reset cancels the active flight.
func TestAsyncTaskManager_DoSyncOrGet_RestartsAfterReset(t *testing.T) {
	// Arrange.
	mgr := NewAsyncTaskManager[string, string]()
	defer mgr.Close()
	var gotVal string
	var gotErr error

	// Act.
	synctest.Test(t, func(t *testing.T) {
		releaseFirst := make(chan struct{})
		mgr.DoAsyncOrGet("slot-1", "input-1", func(ctx context.Context) (string, error) {
			<-releaseFirst
			return "stale-first", nil
		})

		syncDone := make(chan struct{})
		go func() {
			gotVal, gotErr = mgr.DoSyncOrGet(context.Background(), "slot-1", "input-1", func(ctx context.Context) (string, error) {
				return "restarted-value", nil
			})
			close(syncDone)
		}()
		synctest.Wait()

		mgr.Reset("slot-1")
		close(releaseFirst)
		<-syncDone
		synctest.Wait()
	})

	// Assert.
	if gotErr != nil {
		t.Fatalf("DoSyncOrGet() unexpected error: %v", gotErr)
	}
	if gotVal != "restarted-value" {
		t.Errorf("DoSyncOrGet() value = %q, want %q", gotVal, "restarted-value")
	}
}

// TestAsyncTaskManager_CacheIsolationBySlotAndInput verifies that cached results are isolated by both slotKey and inputKey.
func TestAsyncTaskManager_CacheIsolationBySlotAndInput(t *testing.T) {
	// Arrange.
	mgr := NewAsyncTaskManager[string, string]()
	defer mgr.Close()
	var sameSlotOtherInput, otherSlotSameInput, finalOtherInput AsyncTaskResult[string]

	// Act.
	synctest.Test(t, func(t *testing.T) {
		mgr.DoAsyncOrGet("slot-1", "input-1", func(ctx context.Context) (string, error) {
			return "val-1", nil
		})
		synctest.Wait()

		sameSlotOtherInput = mgr.DoAsyncOrGet("slot-1", "input-2", func(ctx context.Context) (string, error) {
			return "val-2", nil
		})
		otherSlotSameInput = mgr.DoAsyncOrGet("slot-2", "input-1", func(ctx context.Context) (string, error) {
			return "val-3", nil
		})
		synctest.Wait()

		finalOtherInput = mgr.DoAsyncOrGet("slot-1", "input-2", nil)
	})

	// Assert.
	if diff := cmp.Diff(AsyncTaskResult[string]{Status: StatusRunning}, sameSlotOtherInput, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("same-slot different-input mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(AsyncTaskResult[string]{Status: StatusRunning}, otherSlotSameInput, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("different-slot same-input mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(AsyncTaskResult[string]{Status: StatusCompleted, Value: "val-2"}, finalOtherInput, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("final cached result mismatch (-want +got):\n%s", diff)
	}
}

// TestAsyncTaskManager_Close verifies that Close cancels all in-flight tasks, clears all caches, and leaves the manager reusable.
func TestAsyncTaskManager_Close(t *testing.T) {
	// Arrange.
	mgr := NewAsyncTaskManager[string, string]()
	var inFlightCanceled, reusedInFlightRan atomic.Bool
	var cachedAfterClose, inFlightAfterClose, reusedCachedFinal, reusedInFlightFinal AsyncTaskResult[string]

	// Act.
	synctest.Test(t, func(t *testing.T) {
		releaseCh := make(chan struct{})
		started := make(chan struct{})

		mgr.DoAsyncOrGet("slot-cached", "input-1", func(ctx context.Context) (string, error) {
			return "cached", nil
		})
		synctest.Wait()

		mgr.DoAsyncOrGet("slot-inflight", "input-1", func(ctx context.Context) (string, error) {
			close(started)
			<-releaseCh
			inFlightCanceled.Store(ctx.Err() != nil)
			return "stale", nil
		})
		<-started

		mgr.Close()

		// Start a new task on the same slot before the canceled worker exits to verify
		// Close removes the stale flight immediately and isolates its late completion.
		inFlightAfterClose = mgr.DoAsyncOrGet("slot-inflight", "input-1", func(ctx context.Context) (string, error) {
			reusedInFlightRan.Store(true)
			return "reused-2", nil
		})
		synctest.Wait()

		close(releaseCh)
		synctest.Wait()

		cachedAfterClose = mgr.DoAsyncOrGet("slot-cached", "input-1", func(ctx context.Context) (string, error) {
			return "reused-1", nil
		})
		synctest.Wait()
		reusedCachedFinal = mgr.DoAsyncOrGet("slot-cached", "input-1", nil)
		reusedInFlightFinal = mgr.DoAsyncOrGet("slot-inflight", "input-1", nil)
	})

	// Assert.
	if !inFlightCanceled.Load() {
		t.Errorf("expected in-flight worker context to be canceled by Close")
	}
	if !reusedInFlightRan.Load() {
		t.Errorf("expected new worker for slot-inflight to run after Close")
	}
	if diff := cmp.Diff(AsyncTaskResult[string]{Status: StatusRunning}, cachedAfterClose, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("cached slot post-Close mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(AsyncTaskResult[string]{Status: StatusRunning}, inFlightAfterClose, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("in-flight slot post-Close mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(AsyncTaskResult[string]{Status: StatusCompleted, Value: "reused-1"}, reusedCachedFinal, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("reused cached slot final mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(AsyncTaskResult[string]{Status: StatusCompleted, Value: "reused-2"}, reusedInFlightFinal, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("reused in-flight slot final mismatch (-want +got):\n%s", diff)
	}
}

// TestAsyncTaskManager_CancelsWorkerContextAfterCompletion verifies that normal worker completion cancels workerCtx after caching the result.
func TestAsyncTaskManager_CancelsWorkerContextAfterCompletion(t *testing.T) {
	// Arrange.
	mgr := NewAsyncTaskManager[string, string]()
	defer mgr.Close()
	var capturedCtx context.Context
	var cached AsyncTaskResult[string]

	// Act.
	synctest.Test(t, func(t *testing.T) {
		mgr.DoAsyncOrGet("slot-1", "input-1", func(ctx context.Context) (string, error) {
			capturedCtx = ctx
			return "done", nil
		})
		synctest.Wait()
		cached = mgr.DoAsyncOrGet("slot-1", "input-1", nil)
	})

	// Assert.
	wantCached := AsyncTaskResult[string]{Status: StatusCompleted, Value: "done"}
	if diff := cmp.Diff(wantCached, cached, cmpopts.EquateErrors()); diff != "" {
		t.Errorf("cached result mismatch (-want +got):\n%s", diff)
	}
	if !errors.Is(capturedCtx.Err(), context.Canceled) {
		t.Errorf("worker ctx.Err() = %v, want %v", capturedCtx.Err(), context.Canceled)
	}
}

// TestAsyncTaskManager_ConcurrentAccess verifies race-free concurrent execution across DoAsyncOrGet, DoSyncOrGet, Cancel, Reset, and Close.
func TestAsyncTaskManager_ConcurrentAccess(t *testing.T) {
	// Arrange.
	iterations, workers := 40, 8
	if testing.Short() {
		iterations, workers = 10, 4
	}
	mgr := NewAsyncTaskManager[int, string]()
	defer mgr.Close()
	errCh := make(chan error, workers*iterations)

	// Act.
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for i := range iterations {
				runConcurrentStep(mgr, w, i, errCh)
			}
		})
	}
	wg.Wait()
	close(errCh)

	// Assert.
	for err := range errCh {
		t.Errorf("unexpected concurrent execution error: %v", err)
	}
}

// runConcurrentStep executes one mixed AsyncTaskManager operation sequence and reports invariant violations to errCh.
func runConcurrentStep(mgr *AsyncTaskManager[int, string], workerID, step int, errCh chan<- error) {
	slot := "slot-" + string(rune('a'+(workerID%3)))
	inputKey := step % 3

	mgr.DoAsyncOrGet(slot, inputKey, func(ctx context.Context) (string, error) {
		return "ok", nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if step%5 == 0 {
		cancel()
	}

	gotVal, err := mgr.DoSyncOrGet(ctx, slot, inputKey, func(ctx context.Context) (string, error) {
		return "ok", nil
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		errCh <- err
		return
	}
	if err == nil && gotVal != "ok" {
		errCh <- errors.New("unexpected DoSyncOrGet value")
	}

	switch step % 7 {
	case 0:
		mgr.Cancel(slot)
	case 1:
		mgr.Reset(slot)
	case 2:
		if workerID == 0 && step%14 == 2 {
			mgr.Close()
		}
	}
}
