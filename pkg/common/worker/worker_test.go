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
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"
)

// TestPool_RunAndWait verifies task execution, completion synchronization, and maxParallelCount clamping.
func TestPool_RunAndWait(t *testing.T) {
	testCases := []struct {
		name             string
		maxParallelCount int
		taskCount        int
		want             []int
	}{
		// Executes all scheduled tasks when maxParallelCount is 1.
		{
			name:             "single worker executes all tasks",
			maxParallelCount: 1,
			taskCount:        3,
			want:             []int{10, 20, 30},
		},
		// Executes tasks across multiple concurrent workers and waits for all completions.
		{
			name:             "multiple workers execute all tasks",
			maxParallelCount: 3,
			taskCount:        6,
			want:             []int{10, 20, 30, 40, 50, 60},
		},
		// Returns immediately from Wait when no tasks are scheduled.
		{
			name:             "zero tasks completes immediately",
			maxParallelCount: 2,
			taskCount:        0,
			want:             []int{},
		},
		// Clamps zero maxParallelCount to 1 without deadlocking on Run.
		{
			name:             "zero maxParallelCount clamps to one",
			maxParallelCount: 0,
			taskCount:        3,
			want:             []int{10, 20, 30},
		},
		// Clamps negative maxParallelCount to 1 without panicking on NewPool.
		{
			name:             "negative maxParallelCount clamps to one",
			maxParallelCount: -3,
			taskCount:        3,
			want:             []int{10, 20, 30},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			pool := NewPool(tc.maxParallelCount)
			got := make([]int, tc.taskCount)

			for taskIdx := range tc.taskCount {
				pool.Run(func() {
					got[taskIdx] = (taskIdx + 1) * 10
				})
			}
			pool.Wait()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Pool results mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestPool_MaxParallelCountBound deterministically verifies that Run enforces the concurrency limit and blocks excess callers until a slot is freed.
func TestPool_MaxParallelCountBound(t *testing.T) {
	testCases := []struct {
		name             string
		maxParallelCount int
		wantLimit        int
	}{
		// Enforces positive maxParallelCount as the active worker concurrency limit.
		{
			name:             "enforces positive concurrency limit",
			maxParallelCount: 2,
			wantLimit:        2,
		},
		// Clamps zero maxParallelCount to an active concurrency limit of one.
		{
			name:             "clamps zero maxParallelCount to limit one",
			maxParallelCount: 0,
			wantLimit:        1,
		},
		// Clamps negative maxParallelCount to an active concurrency limit of one.
		{
			name:             "clamps negative maxParallelCount to limit one",
			maxParallelCount: -3,
			wantLimit:        1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assertPoolConcurrencyBound(t, tc.maxParallelCount, tc.wantLimit)
		})
	}
}

// assertPoolConcurrencyBound verifies that Pool allows wantLimit concurrent tasks and blocks an extra Run until a slot opens.
func assertPoolConcurrencyBound(t *testing.T, maxParallelCount, wantLimit int) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		pool := NewPool(maxParallelCount)
		release := make(chan struct{})
		callerDone := make(chan struct{})
		var startedCount atomic.Int32
		var extraScheduled atomic.Bool

		for range wantLimit {
			pool.Run(func() {
				startedCount.Add(1)
				<-release
			})
		}
		synctest.Wait()

		go func() {
			defer close(callerDone)
			pool.Run(func() {
				startedCount.Add(1)
				<-release
			})
			extraScheduled.Store(true)
		}()
		synctest.Wait()

		startedWhileSaturated := startedCount.Load()
		extraScheduledWhileSaturated := extraScheduled.Load()
		close(release)
		<-callerDone
		pool.Wait()

		if startedWhileSaturated != int32(wantLimit) {
			t.Errorf("started tasks while pool saturated = %d, want %d", startedWhileSaturated, wantLimit)
		}
		if extraScheduledWhileSaturated {
			t.Errorf("extra Run returned while pool was saturated")
		}
		if got := startedCount.Load(); got != int32(wantLimit+1) {
			t.Errorf("started tasks after release = %d, want %d", got, wantLimit+1)
		}
		if !extraScheduled.Load() {
			t.Errorf("extra Run did not complete after pool slot opened")
		}
	})
}
