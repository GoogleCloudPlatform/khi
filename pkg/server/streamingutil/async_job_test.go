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

package streamingutil

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// TestStreamJob verifies streaming progress updates, final results, and runner error propagation.
func TestStreamJob(t *testing.T) {
	errRunner := errors.New("runner failed")
	testCases := []struct {
		name      string
		runnerErr error
		wantSent  []string
		wantErr   error
	}{
		// Streams progress updates followed by the mapped final result on success.
		{
			name:     "streams progress and final result",
			wantSent: []string{"progress:p1", "result:42"},
		},
		// Returns the runner error unwrapped after sending progress without sending a final result.
		{
			name:      "runner error skips final result",
			runnerErr: errRunner,
			wantSent:  []string{"progress:p1"},
			wantErr:   errRunner,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var serverErr error

			got, clientErr := runStringServerStream(t, context.Background(), func(reqCtx context.Context, stream *connect.ServerStream[wrapperspb.StringValue]) error {
				serverErr = StreamJob(
					reqCtx,
					stream,
					func(runCtx context.Context, onProgress func(string) error) (string, error) {
						if err := onProgress("p1"); err != nil {
							return "", err
						}
						return "42", tc.runnerErr
					},
					func(progress string) *wrapperspb.StringValue {
						return wrapperspb.String("progress:" + progress)
					},
					func(result string) *wrapperspb.StringValue {
						return wrapperspb.String("result:" + result)
					},
				)
				return serverErr
			})

			if !errors.Is(serverErr, tc.wantErr) {
				t.Fatalf("StreamJob() server error = %v, want %v", serverErr, tc.wantErr)
			}
			if (clientErr != nil) != (tc.wantErr != nil) {
				t.Fatalf("StreamJob() client error = %v, want non-nil=%v", clientErr, tc.wantErr != nil)
			}
			if diff := cmp.Diff(tc.wantSent, got); diff != "" {
				t.Errorf("StreamJob() sent mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestStreamJob_SendError verifies StreamJob propagates stream.Send errors through onProgress without completing.
func TestStreamJob_SendError(t *testing.T) {
	var serverErr error

	got, clientErr := runStringServerStream(t, context.Background(), func(reqCtx context.Context, stream *connect.ServerStream[wrapperspb.StringValue]) error {
		serverErr = StreamJob(
			reqCtx,
			stream,
			func(runCtx context.Context, onProgress func(string) error) (string, error) {
				if err := onProgress("p1"); err != nil {
					return "", err
				}
				return "42", nil
			},
			func(progress string) *wrapperspb.StringValue {
				return wrapperspb.String("progress:" + progress)
			},
			func(result string) *wrapperspb.StringValue {
				return wrapperspb.String("result:" + result)
			},
		)
		return serverErr
	}, connect.WithSendMaxBytes(1))

	if connect.CodeOf(serverErr) != connect.CodeResourceExhausted {
		t.Errorf("StreamJob() server code = %v, want %v (err=%v)", connect.CodeOf(serverErr), connect.CodeResourceExhausted, serverErr)
	}
	if clientErr == nil {
		t.Errorf("StreamJob() expected non-nil client error on send failure")
	}
	if len(got) != 0 {
		t.Errorf("StreamJob() sent %v, want empty", got)
	}
}

// TestAsyncJobManager_Poll_FastPath verifies immediate job completion within fastWait.
func TestAsyncJobManager_Poll_FastPath(t *testing.T) {
	errBoom := errors.New("fast fail")
	testCases := []struct {
		name       string
		runner     JobRunner[string, int]
		wantStatus *PollStatus[string, int]
	}{
		// Returns the completed result when the runner finishes within fastWait.
		{
			name: "job completes immediately",
			runner: func(ctx context.Context, onProgress func(string) error) (int, error) {
				return 42, nil
			},
			wantStatus: &PollStatus[string, int]{
				IsDone: true,
				Result: 42,
			},
		},
		// Preserves recorded progress and runner error when failing within fastWait.
		{
			name: "job reports progress and fails immediately",
			runner: func(ctx context.Context, onProgress func(string) error) (int, error) {
				if err := onProgress("step-1"); err != nil {
					return 0, err
				}
				return 0, errBoom
			},
			wantStatus: &PollStatus[string, int]{
				IsDone:      true,
				Progress:    "step-1",
				HasProgress: true,
				Err:         errBoom,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var status *PollStatus[string, int]
			var err error

			synctest.Test(t, func(t *testing.T) {
				manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencySupersede)
				defer manager.Close()

				status, err = manager.Poll(context.Background(), "", 100*time.Millisecond, tc.runner)
			})

			if err != nil {
				t.Fatalf("Poll() unexpected error: %v", err)
			}
			if status.JobID == "" {
				t.Errorf("Poll() returned empty JobID")
			}
			if diff := cmp.Diff(tc.wantStatus, status, cmpopts.IgnoreFields(PollStatus[string, int]{}, "JobID"), cmpopts.EquateErrors()); diff != "" {
				t.Errorf("Poll() status mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAsyncJobManager_Poll_MultiTurn verifies multi-turn polling for progress, completion, and errors.
func TestAsyncJobManager_Poll_MultiTurn(t *testing.T) {
	errStep := errors.New("step failed")
	testCases := []struct {
		name       string
		runnerErr  error
		wantResult int
	}{
		// Returns recorded progress while running and final result on subsequent poll.
		{
			name:       "job returns progress and then result on subsequent poll",
			wantResult: 100,
		},
		// Returns recorded progress while running and runner error on subsequent poll.
		{
			name:      "job returns progress and then error on subsequent poll",
			runnerErr: errStep,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var status1, status2 *PollStatus[string, int]
			var err1, err2, progressErr error

			synctest.Test(t, func(t *testing.T) {
				manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencySupersede)
				defer manager.Close()

				releaseCh := make(chan struct{})
				runner := func(ctx context.Context, onProgress func(string) error) (int, error) {
					progressErr = onProgress("phase-1")
					<-releaseCh
					return tc.wantResult, tc.runnerErr
				}

				status1, err1 = manager.Poll(context.Background(), "", 5*time.Millisecond, runner)
				close(releaseCh)
				synctest.Wait()
				status2, err2 = manager.Poll(context.Background(), status1.JobID, 5*time.Millisecond, runner)
			})

			if err1 != nil || err2 != nil {
				t.Fatalf("Poll() unexpected errors: first=%v, second=%v", err1, err2)
			}
			if progressErr != nil {
				t.Fatalf("onProgress() unexpected error: %v", progressErr)
			}
			want1 := &PollStatus[string, int]{JobID: status1.JobID, IsDone: false, Progress: "phase-1", HasProgress: true}
			if diff := cmp.Diff(want1, status1); diff != "" {
				t.Errorf("first Poll() mismatch (-want +got):\n%s", diff)
			}
			want2 := &PollStatus[string, int]{JobID: status1.JobID, IsDone: true, Progress: "phase-1", HasProgress: true, Result: tc.wantResult, Err: tc.runnerErr}
			if diff := cmp.Diff(want2, status2, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("second Poll() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAsyncJobManager_Cancel verifies job cancellation across running and retained completed jobs.
func TestAsyncJobManager_Cancel(t *testing.T) {
	testCases := []struct {
		name         string
		run          func(ctx context.Context, canceled *bool) (int, error)
		wantCanceled bool
	}{
		// Cancels an in-flight job context and returns true.
		{
			name: "cancel aborts job context",
			run: func(ctx context.Context, canceled *bool) (int, error) {
				<-ctx.Done()
				*canceled = true
				return 0, ctx.Err()
			},
			wantCanceled: true,
		},
		// Returns true when canceling a retained completed job without triggering running cancellation.
		{
			name: "cancel returns true for retained finished job",
			run: func(ctx context.Context, canceled *bool) (int, error) {
				return 7, nil
			},
			wantCanceled: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var ok, canceled, canceledBeforeClose bool

			synctest.Test(t, func(t *testing.T) {
				manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencySupersede)
				defer manager.Close()

				status, err := manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
					return tc.run(ctx, &canceled)
				})
				if err != nil {
					t.Fatalf("Poll() unexpected error: %v", err)
				}
				ok = manager.Cancel(status.JobID)
				synctest.Wait()
				canceledBeforeClose = canceled
			})

			if !ok {
				t.Errorf("Cancel() = false, want true")
			}
			if canceledBeforeClose != tc.wantCanceled {
				t.Errorf("canceled = %v, want %v", canceledBeforeClose, tc.wantCanceled)
			}
		})
	}
}

// TestAsyncJobManager_Cancel_UnknownJob verifies Cancel returns false for an untracked job ID.
func TestAsyncJobManager_Cancel_UnknownJob(t *testing.T) {
	var ok bool

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencySupersede)
		defer manager.Close()

		ok = manager.Cancel("missing-job")
	})

	if ok {
		t.Errorf("Cancel() = true, want false")
	}
}

// TestAsyncJobManager_ProgressAfterCancel verifies onProgress returns context.Canceled and skips updating progress once a job is canceled.
func TestAsyncJobManager_ProgressAfterCancel(t *testing.T) {
	var initialProgressErr, canceledProgressErr, pollErr error
	var cancelOK bool
	var finalStatus *PollStatus[string, int]

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencySupersede)
		defer manager.Close()

		status, err := manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			initialProgressErr = onProgress("before-cancel")
			<-ctx.Done()
			canceledProgressErr = onProgress("after-cancel")
			return 0, canceledProgressErr
		})
		if err != nil {
			t.Fatalf("initial Poll() unexpected error: %v", err)
		}

		cancelOK = manager.Cancel(status.JobID)
		synctest.Wait()
		finalStatus, pollErr = manager.Poll(context.Background(), status.JobID, 5*time.Millisecond, nil)
	})

	if initialProgressErr != nil {
		t.Fatalf("initial onProgress() unexpected error: %v", initialProgressErr)
	}
	if !cancelOK {
		t.Fatalf("Cancel() = false, want true")
	}
	if !errors.Is(canceledProgressErr, context.Canceled) {
		t.Errorf("canceled onProgress() error = %v, want context.Canceled", canceledProgressErr)
	}
	if pollErr != nil {
		t.Fatalf("final Poll() unexpected error: %v", pollErr)
	}
	want := &PollStatus[string, int]{
		IsDone:      true,
		Progress:    "before-cancel",
		HasProgress: true,
		Err:         context.Canceled,
	}
	if diff := cmp.Diff(want, finalStatus, cmpopts.IgnoreFields(PollStatus[string, int]{}, "JobID"), cmpopts.EquateErrors()); diff != "" {
		t.Errorf("final Poll() status mismatch (-want +got):\n%s", diff)
	}
}

// TestAsyncJobManager_Poll_SupersedesActiveJob verifies starting a new job cancels the active job.
func TestAsyncJobManager_Poll_SupersedesActiveJob(t *testing.T) {
	var first, second *PollStatus[string, int]
	var secondErr error
	var prevCanceled, prevCanceledBeforeClose bool

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencySupersede)
		defer manager.Close()
		releaseSecond := make(chan struct{})

		var firstErr error
		first, firstErr = manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			<-ctx.Done()
			prevCanceled = true
			return 0, ctx.Err()
		})
		if firstErr != nil {
			t.Fatalf("first Poll() unexpected error: %v", firstErr)
		}
		second, secondErr = manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			<-releaseSecond
			return 2, nil
		})
		close(releaseSecond)
		synctest.Wait()
		prevCanceledBeforeClose = prevCanceled
	})

	if secondErr != nil {
		t.Fatalf("second Poll() unexpected error: %v", secondErr)
	}
	if second.JobID == first.JobID {
		t.Errorf("expected distinct JobID, got %q", second.JobID)
	}
	if !prevCanceledBeforeClose {
		t.Errorf("expected prior active job to be canceled")
	}
}

// TestAsyncJobManager_Poll_UnknownJob verifies polling an unknown jobID returns CodeNotFound.
func TestAsyncJobManager_Poll_UnknownJob(t *testing.T) {
	var err error

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencySupersede)
		defer manager.Close()

		_, err = manager.Poll(context.Background(), "job-does-not-exist", 5*time.Millisecond, nil)
	})

	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("Poll() code = %v, want %v (err=%v)", connect.CodeOf(err), connect.CodeNotFound, err)
	}
}

// TestAsyncJobManager_Poll_CallerContextCanceled verifies Poll returns ctx.Err when caller cancels during fastWait.
func TestAsyncJobManager_Poll_CallerContextCanceled(t *testing.T) {
	var err error

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencySupersede)
		defer manager.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
		defer cancel()
		releaseCh := make(chan struct{})

		_, err = manager.Poll(ctx, "", time.Second, func(jobCtx context.Context, onProgress func(string) error) (int, error) {
			<-releaseCh
			return 1, nil
		})
		close(releaseCh)
		synctest.Wait()
	})

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Poll() error = %v, want context.DeadlineExceeded", err)
	}
}

// TestAsyncJobManager_Close verifies Close clears tracked jobs, rejects new jobs, and is idempotent.
func TestAsyncJobManager_Close(t *testing.T) {
	var pollErr, newErr error

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencySupersede)
		status, err := manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			<-ctx.Done()
			return 0, ctx.Err()
		})
		if err != nil {
			t.Fatalf("Poll() unexpected error: %v", err)
		}

		manager.Close()
		manager.Close()
		_, pollErr = manager.Poll(context.Background(), status.JobID, 5*time.Millisecond, nil)
		_, newErr = manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			return 1, nil
		})
	})

	if connect.CodeOf(pollErr) != connect.CodeNotFound {
		t.Errorf("existing Poll() after Close code = %v, want CodeNotFound", connect.CodeOf(pollErr))
	}
	if connect.CodeOf(newErr) != connect.CodeFailedPrecondition {
		t.Errorf("new Poll() after Close code = %v, want CodeFailedPrecondition", connect.CodeOf(newErr))
	}
}

// TestAsyncJobManager_Expirations_AbandonmentTimeout verifies abandonment cancellation and expiration extension on poll.
func TestAsyncJobManager_Expirations_AbandonmentTimeout(t *testing.T) {
	var start, pollTime, expBefore, expMid time.Time
	var expAfterAbandon map[string]time.Time
	var jobID string
	var canceledBeforeTimeout, canceled, canceledAfterAbandon bool

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](2*time.Second, 5*time.Second, JobConcurrencySupersede)
		defer manager.Close()
		start = time.Now()

		status, err := manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			<-ctx.Done()
			canceled = true
			return 0, ctx.Err()
		})
		if err != nil {
			t.Fatalf("Poll() unexpected error: %v", err)
		}
		jobID = status.JobID
		expBefore = manager.Expirations()[jobID]
		<-time.After(1500 * time.Millisecond)
		pollTime = time.Now()
		if _, err := manager.Poll(context.Background(), jobID, 5*time.Millisecond, nil); err != nil {
			t.Fatalf("mid Poll() unexpected error: %v", err)
		}
		<-time.After(1500 * time.Millisecond)
		expMid = manager.Expirations()[jobID]
		synctest.Wait()
		canceledBeforeTimeout = canceled
		<-time.After(time.Second)
		expAfterAbandon = manager.Expirations()
		synctest.Wait()
		canceledAfterAbandon = canceled
	})

	if !expBefore.Equal(start.Add(7 * time.Second)) {
		t.Errorf("initial expiresAt = %v, want %v", expBefore, start.Add(7*time.Second))
	}
	if !expMid.Equal(pollTime.Add(7 * time.Second)) {
		t.Errorf("extended expiresAt = %v, want %v", expMid, pollTime.Add(7*time.Second))
	}
	if _, ok := expAfterAbandon[jobID]; !ok {
		t.Errorf("expected abandoned job %q to remain tracked until evicted", jobID)
	}
	if canceledBeforeTimeout {
		t.Errorf("expected job not to be canceled before abandonTimeout")
	}
	if !canceledAfterAbandon {
		t.Errorf("expected abandoned job to be canceled after abandonTimeout")
	}
}

// TestAsyncJobManager_Expirations_CompletionRetention verifies completion sets retentionTTL without extending on subsequent polls.
func TestAsyncJobManager_Expirations_CompletionRetention(t *testing.T) {
	var completedAt, expAtDone, expAfterPoll time.Time

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](2*time.Second, 5*time.Second, JobConcurrencySupersede)
		defer manager.Close()

		status, err := manager.Poll(context.Background(), "", 100*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			return 9, nil
		})
		if err != nil {
			t.Fatalf("Poll() unexpected error: %v", err)
		}
		completedAt = time.Now()
		expAtDone = manager.Expirations()[status.JobID]
		<-time.After(time.Second)
		if _, err := manager.Poll(context.Background(), status.JobID, 5*time.Millisecond, nil); err != nil {
			t.Fatalf("completed Poll() unexpected error: %v", err)
		}
		expAfterPoll = manager.Expirations()[status.JobID]
	})

	if !expAtDone.Equal(completedAt.Add(5 * time.Second)) {
		t.Errorf("completed job expiresAt = %v, want %v", expAtDone, completedAt.Add(5*time.Second))
	}
	if !expAfterPoll.Equal(expAtDone) {
		t.Errorf("completed job expiresAt changed from %v to %v", expAtDone, expAfterPoll)
	}
}

// TestAsyncJobManager_Evict verifies manual eviction cancels and removes tracked jobs while ignoring missing keys.
func TestAsyncJobManager_Evict(t *testing.T) {
	var canceled, canceledAfterEvict bool
	var missErr, evictErr, pollErr error

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](2*time.Second, 5*time.Second, JobConcurrencySupersede)
		defer manager.Close()
		status, err := manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			<-ctx.Done()
			canceled = true
			return 0, ctx.Err()
		})
		if err != nil {
			t.Fatalf("Poll() unexpected error: %v", err)
		}

		missErr = manager.Evict("unknown")
		evictErr = manager.Evict(status.JobID)
		synctest.Wait()
		canceledAfterEvict = canceled
		_, pollErr = manager.Poll(context.Background(), status.JobID, 5*time.Millisecond, nil)
	})

	if missErr != nil || evictErr != nil {
		t.Fatalf("Evict() unexpected error: miss=%v, evict=%v", missErr, evictErr)
	}
	if !canceledAfterEvict {
		t.Errorf("expected Evict() to cancel running job")
	}
	if connect.CodeOf(pollErr) != connect.CodeNotFound {
		t.Errorf("Poll() after Evict code = %v, want CodeNotFound", connect.CodeOf(pollErr))
	}
}

// TestAsyncJobManager_Evict_PreservesCurrentJob verifies evicting an unrelated key does not clear currentJobID superseding.
func TestAsyncJobManager_Evict_PreservesCurrentJob(t *testing.T) {
	var j1Canceled, j1CanceledBeforeClose bool
	var evictErr, j1Err, j2Err error
	var j1, j2 *PollStatus[string, int]

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencySupersede)
		defer manager.Close()
		releaseSecond := make(chan struct{})

		j1, j1Err = manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			<-ctx.Done()
			j1Canceled = true
			return 0, ctx.Err()
		})
		evictErr = manager.Evict("unknown")
		j2, j2Err = manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			<-releaseSecond
			return 2, nil
		})
		close(releaseSecond)
		synctest.Wait()
		j1CanceledBeforeClose = j1Canceled
	})

	if j1Err != nil || j2Err != nil {
		t.Fatalf("Poll() unexpected errors: j1=%v, j2=%v", j1Err, j2Err)
	}
	if evictErr != nil {
		t.Fatalf("Evict() unexpected error: %v", evictErr)
	}
	if !j1CanceledBeforeClose {
		t.Errorf("expected active job j1 to be canceled when j2 starts after unrelated Evict")
	}
	if j2.JobID == j1.JobID {
		t.Errorf("expected distinct JobID for j2, got %q", j2.JobID)
	}
}

// TestAsyncJobManager_TTLCleanerEviction verifies background TTLCleaner sweep removes expired jobs.
func TestAsyncJobManager_TTLCleanerEviction(t *testing.T) {
	var pollErr error

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](2*time.Second, 2*time.Second, JobConcurrencySupersede)
		defer manager.Close()
		status, err := manager.Poll(context.Background(), "", 100*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			return 11, nil
		})
		if err != nil {
			t.Fatalf("Poll() unexpected error: %v", err)
		}

		<-time.After(11 * time.Second)
		synctest.Wait()
		_, pollErr = manager.Poll(context.Background(), status.JobID, 5*time.Millisecond, nil)
	})

	if connect.CodeOf(pollErr) != connect.CodeNotFound {
		t.Errorf("Poll() after TTLCleaner sweep code = %v, want CodeNotFound", connect.CodeOf(pollErr))
	}
}

// TestAsyncJobManager_Expirations_NoDurationOverflow verifies large timeouts do not wrap expiration timestamps into the past.
func TestAsyncJobManager_Expirations_NoDurationOverflow(t *testing.T) {
	largeDuration := time.Duration(math.MaxInt64/2 + 1)
	var startNow, pollNow, initialExp, extendedExp time.Time
	var initialEvicted, extendedEvicted []string

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](largeDuration, largeDuration, JobConcurrencySupersede)
		defer manager.Close()

		status, err := manager.Poll(context.Background(), "", 0, func(ctx context.Context, onProgress func(string) error) (int, error) {
			<-ctx.Done()
			return 0, ctx.Err()
		})
		if err != nil {
			t.Fatalf("initial Poll() unexpected error: %v", err)
		}
		startNow = time.Now()
		initialExp = manager.Expirations()[status.JobID]
		initialEvicted = manager.cleaner.Sweep(startNow)

		<-time.After(time.Second)
		if _, err := manager.Poll(context.Background(), status.JobID, 0, nil); err != nil {
			t.Fatalf("subsequent Poll() unexpected error: %v", err)
		}
		pollNow = time.Now()
		extendedExp = manager.Expirations()[status.JobID]
		extendedEvicted = manager.cleaner.Sweep(pollNow)
	})

	if !initialExp.After(startNow) {
		t.Errorf("initial expiresAt = %v, want strictly after %v", initialExp, startNow)
	}
	if len(initialEvicted) != 0 {
		t.Errorf("initial Sweep() evicted %v, want empty", initialEvicted)
	}
	if !extendedExp.After(pollNow) {
		t.Errorf("extended expiresAt = %v, want strictly after %v", extendedExp, pollNow)
	}
	if len(extendedEvicted) != 0 {
		t.Errorf("extended Sweep() evicted %v, want empty", extendedEvicted)
	}
}

// TestAsyncJobManager_ConcurrentAccess exercises concurrent operations under the race detector.
func TestAsyncJobManager_ConcurrentAccess(t *testing.T) {
	workers, iterations := 8, 20
	if testing.Short() {
		workers, iterations = 4, 5
	}
	manager := NewAsyncJobManager[string, int](50*time.Millisecond, 50*time.Millisecond, JobConcurrencySupersede)
	defer manager.Close()

	startCh := make(chan struct{})
	var ready sync.WaitGroup
	ready.Add(workers)
	var wg sync.WaitGroup
	errs := make(chan error, workers*iterations*2)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runConcurrentJobWorker(manager, &ready, startCh, iterations, errs)
		}()
	}

	ready.Wait()
	close(startCh)
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("unexpected concurrent operation error: %v", err)
	}
}

func runConcurrentJobWorker(manager *AsyncJobManager[string, int], ready *sync.WaitGroup, startCh <-chan struct{}, iterations int, errs chan<- error) {
	ready.Done()
	<-startCh
	for range iterations {
		status, err := manager.Poll(context.Background(), "", time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			return 1, onProgress("tick")
		})
		if err != nil {
			errs <- err
			continue
		}
		manager.Cancel(status.JobID)
		if expirations := manager.Expirations(); expirations == nil {
			errs <- errors.New("Expirations() returned nil map")
		}
		if err := manager.Evict(status.JobID); err != nil {
			errs <- err
		}
	}
}

type testContextValueKey struct{}

// TestAsyncJobManager_Poll_ConcurrentMode verifies JobConcurrencyConcurrent runs multiple jobs simultaneously without canceling prior jobs.
func TestAsyncJobManager_Poll_ConcurrentMode(t *testing.T) {
	var first, second, firstFinal, secondFinal *PollStatus[string, int]
	var firstErr, secondErr, firstFinalErr, secondFinalErr error
	var firstCanceled bool

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencyConcurrent)
		defer manager.Close()
		releaseFirst := make(chan struct{})
		releaseSecond := make(chan struct{})

		first, firstErr = manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			select {
			case <-releaseFirst:
				return 10, nil
			case <-ctx.Done():
				firstCanceled = true
				return 0, ctx.Err()
			}
		})
		second, secondErr = manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			<-releaseSecond
			return 20, nil
		})
		close(releaseFirst)
		close(releaseSecond)
		synctest.Wait()
		firstFinal, firstFinalErr = manager.Poll(context.Background(), first.JobID, 0, nil)
		secondFinal, secondFinalErr = manager.Poll(context.Background(), second.JobID, 0, nil)
	})

	if err := errors.Join(firstErr, secondErr, firstFinalErr, secondFinalErr); err != nil {
		t.Fatalf("Poll() unexpected error: %v", err)
	}
	if firstCanceled {
		t.Errorf("expected first job to stay active under JobConcurrencyConcurrent")
	}
	if first.JobID == second.JobID {
		t.Errorf("expected distinct JobIDs, both got %q", first.JobID)
	}
	wantFirst := &PollStatus[string, int]{JobID: first.JobID, IsDone: true, Result: 10}
	if diff := cmp.Diff(wantFirst, firstFinal); diff != "" {
		t.Errorf("first final status mismatch (-want +got):\n%s", diff)
	}
	wantSecond := &PollStatus[string, int]{JobID: second.JobID, IsDone: true, Result: 20}
	if diff := cmp.Diff(wantSecond, secondFinal); diff != "" {
		t.Errorf("second final status mismatch (-want +got):\n%s", diff)
	}
}

// TestAsyncJobManager_Poll_ContextValuePropagation verifies request-scoped context values propagate into detached background jobs after caller cancellation.
func TestAsyncJobManager_Poll_ContextValuePropagation(t *testing.T) {
	var gotValue string
	var gotJobCtxErr error
	var finalStatus *PollStatus[string, int]
	var pollErr error

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencyConcurrent)
		defer manager.Close()
		callerCtx, cancelCaller := context.WithCancel(context.WithValue(context.Background(), testContextValueKey{}, "trace-abc"))
		releaseCh := make(chan struct{})

		started, err := manager.Poll(callerCtx, "", 5*time.Millisecond, func(jobCtx context.Context, onProgress func(string) error) (int, error) {
			<-releaseCh
			gotValue, _ = jobCtx.Value(testContextValueKey{}).(string)
			gotJobCtxErr = jobCtx.Err()
			return 99, nil
		})
		if err != nil {
			t.Fatalf("initial Poll() unexpected error: %v", err)
		}
		cancelCaller()
		close(releaseCh)
		synctest.Wait()
		finalStatus, pollErr = manager.Poll(context.Background(), started.JobID, 0, nil)
	})

	if pollErr != nil {
		t.Fatalf("final Poll() unexpected error: %v", pollErr)
	}
	if gotValue != "trace-abc" {
		t.Errorf("jobCtx value = %q, want %q", gotValue, "trace-abc")
	}
	if gotJobCtxErr != nil {
		t.Errorf("jobCtx.Err() after caller cancel = %v, want nil", gotJobCtxErr)
	}
	if !finalStatus.IsDone || finalStatus.Result != 99 {
		t.Errorf("finalStatus = (IsDone=%v, Result=%d), want (true, 99)", finalStatus.IsDone, finalStatus.Result)
	}
}

// TestAsyncJobManager_Wait verifies waiting for completion, timeout snapshots, non-positive immediate snapshots, and expiration refresh.
func TestAsyncJobManager_Wait(t *testing.T) {
	testCases := []struct {
		name         string
		waitTimeout  time.Duration
		releaseAfter time.Duration
		alreadyDone  bool
		canceledCtx  bool
		wantStatus   *PollStatus[string, int]
		wantExtend   bool
	}{
		// Waits until an in-flight job completes before waitTimeout and returns the final result.
		{
			name:         "completes before waitTimeout",
			waitTimeout:  2 * time.Second,
			releaseAfter: 500 * time.Millisecond,
			wantStatus: &PollStatus[string, int]{
				IsDone:      true,
				Progress:    "running",
				HasProgress: true,
				Result:      77,
			},
			wantExtend: false,
		},
		// Returns an in-progress snapshot after waitTimeout elapses and extends active job expiration.
		{
			name:        "times out while job is still running",
			waitTimeout: 500 * time.Millisecond,
			wantStatus:  &PollStatus[string, int]{IsDone: false, Progress: "running", HasProgress: true},
			wantExtend:  true,
		},
		// Returns an immediate snapshot without blocking or checking caller cancellation when waitTimeout is zero.
		{
			name:        "zero waitTimeout returns immediate snapshot",
			waitTimeout: 0,
			canceledCtx: true,
			wantStatus:  &PollStatus[string, int]{IsDone: false, Progress: "running", HasProgress: true},
			wantExtend:  true,
		},
		// Returns an immediate snapshot without blocking when waitTimeout is negative.
		{
			name:        "negative waitTimeout returns immediate snapshot",
			waitTimeout: -time.Second,
			wantStatus:  &PollStatus[string, int]{IsDone: false, Progress: "running", HasProgress: true},
			wantExtend:  true,
		},
		// Returns immediately without altering expiration when the job is already finished.
		{
			name:        "already done job returns immediately without extending expiry",
			waitTimeout: 2 * time.Second,
			alreadyDone: true,
			wantStatus:  &PollStatus[string, int]{IsDone: true, Progress: "running", HasProgress: true, Result: 77},
			wantExtend:  false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var got *PollStatus[string, int]
			var err error
			var expBefore, expAfter time.Time

			synctest.Test(t, func(t *testing.T) {
				got, expBefore, expAfter, err = runSynctestWaitScenario(t, tc.waitTimeout, tc.releaseAfter, tc.alreadyDone, tc.canceledCtx)
			})

			if err != nil {
				t.Fatalf("Wait() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.wantStatus, got, cmpopts.IgnoreFields(PollStatus[string, int]{}, "JobID")); diff != "" {
				t.Errorf("Wait() status mismatch (-want +got):\n%s", diff)
			}
			if tc.wantExtend && !expAfter.After(expBefore) {
				t.Errorf("Wait() did not extend expiresAt: before=%v, after=%v", expBefore, expAfter)
			}
			if tc.alreadyDone && !expAfter.Equal(expBefore) {
				t.Errorf("Wait() changed completed expiresAt: before=%v, after=%v", expBefore, expAfter)
			}
		})
	}
}

func runSynctestWaitScenario(
	t *testing.T,
	waitTimeout time.Duration,
	releaseAfter time.Duration,
	alreadyDone bool,
	canceledCtx bool,
) (*PollStatus[string, int], time.Time, time.Time, error) {
	t.Helper()
	manager := NewAsyncJobManager[string, int](2*time.Second, 5*time.Second, JobConcurrencyConcurrent)
	defer manager.Close()

	releaseCh := make(chan struct{})
	if alreadyDone {
		close(releaseCh)
	}
	started, startErr := manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
		if err := onProgress("running"); err != nil {
			return 0, err
		}
		<-releaseCh
		return 77, nil
	})
	if startErr != nil {
		t.Fatalf("Poll() unexpected error: %v", startErr)
	}
	expBefore := manager.Expirations()[started.JobID]
	<-time.After(time.Second)

	if releaseAfter > 0 {
		go func() {
			<-time.After(releaseAfter)
			close(releaseCh)
		}()
	}
	waitCtx := context.Background()
	if canceledCtx {
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithCancel(waitCtx)
		cancel()
		var got *PollStatus[string, int]
		var err error
		for range 32 {
			got, err = manager.Wait(waitCtx, started.JobID, waitTimeout)
			if err != nil {
				close(releaseCh)
				synctest.Wait()
				return nil, expBefore, manager.Expirations()[started.JobID], err
			}
		}
		expAfter := manager.Expirations()[started.JobID]
		close(releaseCh)
		synctest.Wait()
		return got, expBefore, expAfter, nil
	}
	got, err := manager.Wait(waitCtx, started.JobID, waitTimeout)
	expAfter := manager.Expirations()[started.JobID]
	if !alreadyDone && releaseAfter == 0 {
		close(releaseCh)
	}
	synctest.Wait()
	return got, expBefore, expAfter, err
}

// TestAsyncJobManager_Wait_Errors verifies Wait returns CodeNotFound for unknown jobs and ctx.Err on caller cancellation.
func TestAsyncJobManager_Wait_Errors(t *testing.T) {
	var missingErr, timeoutErr error

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencyConcurrent)
		defer manager.Close()

		_, missingErr = manager.Wait(context.Background(), "missing-job", time.Second)

		releaseCh := make(chan struct{})
		started, err := manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			<-releaseCh
			return 1, nil
		})
		if err != nil {
			t.Fatalf("Poll() unexpected error: %v", err)
		}
		waitCtx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_, timeoutErr = manager.Wait(waitCtx, started.JobID, 2*time.Second)
		close(releaseCh)
		synctest.Wait()
	})

	if connect.CodeOf(missingErr) != connect.CodeNotFound {
		t.Errorf("Wait(missing) code = %v, want CodeNotFound (err=%v)", connect.CodeOf(missingErr), missingErr)
	}
	if !errors.Is(timeoutErr, context.DeadlineExceeded) {
		t.Errorf("Wait(caller timeout) error = %v, want context.DeadlineExceeded", timeoutErr)
	}
}

// TestAsyncJobManager_CancelAndWait verifies synchronous cancellation of running jobs and immediate return for completed jobs.
func TestAsyncJobManager_CancelAndWait(t *testing.T) {
	testCases := []struct {
		name              string
		run               func(ctx context.Context, runnerErr *error) (int, error)
		wantStatus        *PollStatus[string, int]
		wantRunnerExitErr error
	}{
		// Cancels an in-flight job, waits for runner exit, and returns the terminal canceled status.
		{
			name: "cancels running job and waits for termination",
			run: func(ctx context.Context, runnerErr *error) (int, error) {
				<-ctx.Done()
				*runnerErr = ctx.Err()
				return 0, ctx.Err()
			},
			wantStatus: &PollStatus[string, int]{
				IsDone: true,
				Err:    context.Canceled,
			},
			wantRunnerExitErr: context.Canceled,
		},
		// Returns the retained completed status immediately when the job already finished.
		{
			name: "returns completed status for already-done job",
			run: func(ctx context.Context, runnerErr *error) (int, error) {
				return 55, nil
			},
			wantStatus: &PollStatus[string, int]{
				IsDone: true,
				Result: 55,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var got *PollStatus[string, int]
			var err, runnerErr error

			synctest.Test(t, func(t *testing.T) {
				manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencyConcurrent)
				defer manager.Close()
				started, startErr := manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
					return tc.run(ctx, &runnerErr)
				})
				if startErr != nil {
					t.Fatalf("Poll() unexpected error: %v", startErr)
				}
				got, err = manager.CancelAndWait(context.Background(), started.JobID)
				synctest.Wait()
			})

			if err != nil {
				t.Fatalf("CancelAndWait() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.wantStatus, got, cmpopts.IgnoreFields(PollStatus[string, int]{}, "JobID"), cmpopts.EquateErrors()); diff != "" {
				t.Errorf("CancelAndWait() status mismatch (-want +got):\n%s", diff)
			}
			if !errors.Is(runnerErr, tc.wantRunnerExitErr) {
				t.Errorf("runner exit error = %v, want %v", runnerErr, tc.wantRunnerExitErr)
			}
		})
	}
}

// TestAsyncJobManager_CancelAndWait_Errors verifies CancelAndWait returns CodeNotFound for unknown jobs and ctx.Err when caller times out.
func TestAsyncJobManager_CancelAndWait_Errors(t *testing.T) {
	var missingErr, timeoutErr error

	synctest.Test(t, func(t *testing.T) {
		manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencyConcurrent)
		defer manager.Close()

		_, missingErr = manager.CancelAndWait(context.Background(), "missing-job")

		releaseBlocked := make(chan struct{})
		started, err := manager.Poll(context.Background(), "", 5*time.Millisecond, func(ctx context.Context, onProgress func(string) error) (int, error) {
			<-ctx.Done()
			<-releaseBlocked
			return 0, ctx.Err()
		})
		if err != nil {
			t.Fatalf("Poll() unexpected error: %v", err)
		}
		cancelCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		_, timeoutErr = manager.CancelAndWait(cancelCtx, started.JobID)
		close(releaseBlocked)
		synctest.Wait()
	})

	if connect.CodeOf(missingErr) != connect.CodeNotFound {
		t.Errorf("CancelAndWait(missing) code = %v, want CodeNotFound (err=%v)", connect.CodeOf(missingErr), missingErr)
	}
	if !errors.Is(timeoutErr, context.DeadlineExceeded) {
		t.Errorf("CancelAndWait(caller timeout) error = %v, want context.DeadlineExceeded", timeoutErr)
	}
}

// TestAsyncJobManager_ConcurrentMode_WaitAndCancelRace exercises concurrent Poll, Wait, and CancelAndWait calls under the race detector.
func TestAsyncJobManager_ConcurrentMode_WaitAndCancelRace(t *testing.T) {
	workers, iterations := 6, 15
	if testing.Short() {
		workers, iterations = 3, 4
	}
	manager := NewAsyncJobManager[string, int](time.Minute, time.Minute, JobConcurrencyConcurrent)
	defer manager.Close()

	startCh := make(chan struct{})
	var ready sync.WaitGroup
	ready.Add(workers)
	var wg sync.WaitGroup
	errs := make(chan error, workers*iterations*2)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runConcurrentWaitCancelWorker(manager, &ready, startCh, iterations, errs)
		}()
	}

	ready.Wait()
	close(startCh)
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("unexpected concurrent operation error: %v", err)
	}
}

func runConcurrentWaitCancelWorker(manager *AsyncJobManager[string, int], ready *sync.WaitGroup, startCh <-chan struct{}, iterations int, errs chan<- error) {
	ready.Done()
	<-startCh
	for i := range iterations {
		releaseCh := make(chan struct{})
		status, err := manager.Poll(context.Background(), "", 0, func(ctx context.Context, onProgress func(string) error) (int, error) {
			if progressErr := onProgress("step"); progressErr != nil {
				return 0, progressErr
			}
			select {
			case <-releaseCh:
				return i, nil
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		})
		if err != nil {
			errs <- err
			close(releaseCh)
			continue
		}
		if i%2 == 0 {
			close(releaseCh)
			if _, err := manager.Wait(context.Background(), status.JobID, time.Second); err != nil {
				errs <- err
			}
			continue
		}
		if _, err := manager.CancelAndWait(context.Background(), status.JobID); err != nil {
			errs <- err
		}
		close(releaseCh)
	}
}
