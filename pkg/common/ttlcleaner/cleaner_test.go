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

package ttlcleaner

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"
)

type mockExpirableTarget[K comparable] struct {
	mu            sync.Mutex
	expirations   map[K]time.Time
	evicted       []K
	evictError    error
	evictErrors   map[K]error
	sweepCount    int
	onExpirations func(call int)
}

func (m *mockExpirableTarget[K]) Expirations() map[K]time.Time {
	m.mu.Lock()
	m.sweepCount++
	call := m.sweepCount
	onExpirations := m.onExpirations
	copied := make(map[K]time.Time, len(m.expirations))
	for key, expiresAt := range m.expirations {
		copied[key] = expiresAt
	}
	m.mu.Unlock()

	// Invoke the hook outside m.mu so synctest channel waits never block while holding a mutex.
	if onExpirations != nil {
		onExpirations(call)
	}
	return copied
}

func (m *mockExpirableTarget[K]) Evict(key K) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err, ok := m.evictErrors[key]; ok {
		return err
	}
	if m.evictError != nil {
		return m.evictError
	}
	m.evicted = append(m.evicted, key)
	delete(m.expirations, key)
	return nil
}

// TestTTLCleaner_Sweep verifies that Sweep evicts strictly expired entries and continues on individual eviction errors.
func TestTTLCleaner_Sweep(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	testCases := []struct {
		name        string
		expirations map[string]time.Time
		evictError  error
		evictErrors map[string]error
		wantEvicted []string
	}{
		{
			name: "evicts expired entries and keeps active ones",
			expirations: map[string]time.Time{
				"expired-1": now.Add(-10 * time.Minute),
				"expired-2": now.Add(-1 * time.Minute),
				"active-1":  now.Add(5 * time.Minute),
				"active-2":  now.Add(1 * time.Hour),
			},
			wantEvicted: []string{"expired-1", "expired-2"},
		},
		{
			name: "no entries expired",
			expirations: map[string]time.Time{
				"active-1": now.Add(1 * time.Minute),
				"active-2": now.Add(10 * time.Minute),
			},
			wantEvicted: nil,
		},
		{
			name: "handles eviction error gracefully",
			expirations: map[string]time.Time{
				"expired-1": now.Add(-5 * time.Minute),
			},
			evictError:  errors.New("eviction failed"),
			wantEvicted: nil,
		},
		// Keeps an entry whose expiration equals now because Sweep requires now to be strictly after expiresAt.
		{
			name: "keeps entry expiring exactly at now",
			expirations: map[string]time.Time{
				"boundary": now,
			},
			wantEvicted: nil,
		},
		// Evicts other expired entries when one expired key fails eviction.
		{
			name: "continues sweeping remaining expired entries after one fails",
			expirations: map[string]time.Time{
				"expired-fail": now.Add(-2 * time.Minute),
				"expired-ok":   now.Add(-1 * time.Minute),
			},
			evictErrors: map[string]error{
				"expired-fail": errors.New("eviction failed"),
			},
			wantEvicted: []string{"expired-ok"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			target := &mockExpirableTarget[string]{
				expirations: tc.expirations,
				evictError:  tc.evictError,
				evictErrors: tc.evictErrors,
			}
			cleaner := NewTTLCleaner[string](target, time.Minute)

			gotEvicted := cleaner.Sweep(now)
			slices.Sort(gotEvicted)

			if diff := cmp.Diff(tc.wantEvicted, gotEvicted); diff != "" {
				t.Errorf("Sweep() evicted keys mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestTTLCleaner_StartStop verifies that Start and Stop are idempotent, periodically evict expired entries, and stop further sweeps.
func TestTTLCleaner_StartStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const interval = 10 * time.Millisecond
		now := time.Now()
		target := &mockExpirableTarget[string]{
			expirations: map[string]time.Time{
				"expired": now.Add(-1 * time.Minute),
				"active":  now.Add(1 * time.Hour),
			},
		}
		cleaner := NewTTLCleaner[string](target, interval)

		cleaner.Start()
		cleaner.Start()
		<-time.After(interval + interval/2)
		synctest.Wait()
		cleaner.Stop()
		cleaner.Stop()
		<-time.After(3 * interval)
		synctest.Wait()

		target.mu.Lock()
		gotEvicted := slices.Clone(target.evicted)
		gotSweeps := target.sweepCount
		target.mu.Unlock()
		if diff := cmp.Diff([]string{"expired"}, gotEvicted); diff != "" {
			t.Errorf("evicted keys mismatch (-want +got):\n%s", diff)
		}
		if gotSweeps != 1 {
			t.Errorf("sweepCount = %d, want 1", gotSweeps)
		}
	})
}

// TestTTLCleaner_StopBeforeStart verifies that calling Stop before Start is a safe no-op that performs no sweeps.
func TestTTLCleaner_StopBeforeStart(t *testing.T) {
	target := &mockExpirableTarget[string]{
		expirations: map[string]time.Time{
			"expired": time.Now().Add(-1 * time.Minute),
		},
	}
	cleaner := NewTTLCleaner[string](target, 10*time.Millisecond)

	cleaner.Stop()

	target.mu.Lock()
	gotSweeps := target.sweepCount
	gotEvictedCount := len(target.evicted)
	target.mu.Unlock()
	if gotSweeps != 0 {
		t.Errorf("sweepCount = %d, want 0", gotSweeps)
	}
	if gotEvictedCount != 0 {
		t.Errorf("evicted count = %d, want 0", gotEvictedCount)
	}
}

// TestTTLCleaner_Restart verifies that calling Start after Stop restarts periodic sweeps without panicking.
func TestTTLCleaner_Restart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const interval = 10 * time.Millisecond
		now := time.Now()
		target := &mockExpirableTarget[string]{
			expirations: map[string]time.Time{
				"expired-first":  now.Add(-1 * time.Minute),
				"expired-second": now.Add(2*interval + interval/2),
			},
		}
		cleaner := NewTTLCleaner[string](target, interval)

		cleaner.Start()
		<-time.After(interval + interval/2)
		synctest.Wait()
		cleaner.Stop()
		<-time.After(2 * interval)
		cleaner.Start()
		<-time.After(interval + interval/2)
		synctest.Wait()
		cleaner.Stop()

		target.mu.Lock()
		gotEvicted := slices.Clone(target.evicted)
		gotSweeps := target.sweepCount
		target.mu.Unlock()
		if diff := cmp.Diff([]string{"expired-first", "expired-second"}, gotEvicted); diff != "" {
			t.Errorf("evicted keys mismatch (-want +got):\n%s", diff)
		}
		if gotSweeps != 2 {
			t.Errorf("sweepCount = %d, want 2", gotSweeps)
		}
	})
}

// TestTTLCleaner_StopWaitsForInFlightSweep verifies that concurrent Stop callers all block until an in-flight sweep exits and discard buffered ticks.
func TestTTLCleaner_StopWaitsForInFlightSweep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Arrange.
		const interval = 10 * time.Millisecond
		sweepStarted := make(chan struct{})
		sweepRelease := make(chan struct{})
		target := &mockExpirableTarget[string]{
			onExpirations: func(call int) {
				if call == 1 {
					close(sweepStarted)
					<-sweepRelease
				}
			},
		}
		cleaner := NewTTLCleaner[string](target, interval)

		// Act.
		cleaner.Start()
		<-sweepStarted
		<-time.After(2 * interval)
		stop1Done := make(chan struct{})
		stop2Done := make(chan struct{})
		go func() {
			cleaner.Stop()
			close(stop1Done)
		}()
		go func() {
			cleaner.Stop()
			close(stop2Done)
		}()
		synctest.Wait()

		var stop1ReturnedEarly, stop2ReturnedEarly bool
		select {
		case <-stop1Done:
			stop1ReturnedEarly = true
		default:
		}
		select {
		case <-stop2Done:
			stop2ReturnedEarly = true
		default:
		}
		close(sweepRelease)
		<-stop1Done
		<-stop2Done

		// Assert.
		target.mu.Lock()
		gotSweeps := target.sweepCount
		target.mu.Unlock()
		if stop1ReturnedEarly {
			t.Errorf("first Stop() returned before in-flight sweep completed")
		}
		if stop2ReturnedEarly {
			t.Errorf("second Stop() returned before in-flight sweep completed")
		}
		if gotSweeps != 1 {
			t.Errorf("sweepCount = %d, want 1", gotSweeps)
		}
	})
}

// TestTTLCleaner_StartWaitsForStoppingSweep verifies that Start waits for a stopping run goroutine to exit before launching a new run.
func TestTTLCleaner_StartWaitsForStoppingSweep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Arrange.
		const interval = 10 * time.Millisecond
		sweep1Started := make(chan struct{})
		sweep1Release := make(chan struct{})
		sweep2Done := make(chan struct{})
		var inFlight, maxInFlight atomic.Int32
		target := &mockExpirableTarget[string]{
			onExpirations: func(call int) {
				cur := inFlight.Add(1)
				for {
					prev := maxInFlight.Load()
					if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
						break
					}
				}
				defer inFlight.Add(-1)
				if call == 1 {
					close(sweep1Started)
					<-sweep1Release
				} else if call == 2 {
					close(sweep2Done)
				}
			},
		}
		cleaner := NewTTLCleaner[string](target, interval)

		// Act.
		cleaner.Start()
		<-sweep1Started
		stopDone := make(chan struct{})
		go func() {
			cleaner.Stop()
			close(stopDone)
		}()
		synctest.Wait()

		startDone := make(chan struct{})
		go func() {
			cleaner.Start()
			close(startDone)
		}()
		synctest.Wait()

		var stopReturnedEarly, startReturnedEarly bool
		select {
		case <-stopDone:
			stopReturnedEarly = true
		default:
		}
		select {
		case <-startDone:
			startReturnedEarly = true
		default:
		}
		close(sweep1Release)
		<-stopDone
		<-startDone
		<-sweep2Done
		cleaner.Stop()

		// Assert.
		target.mu.Lock()
		gotSweeps := target.sweepCount
		target.mu.Unlock()
		if stopReturnedEarly {
			t.Errorf("Stop() returned before in-flight sweep completed")
		}
		if startReturnedEarly {
			t.Errorf("Start() returned before stopping sweep completed")
		}
		if gotMax := maxInFlight.Load(); gotMax != 1 {
			t.Errorf("maxInFlight = %d, want 1", gotMax)
		}
		if gotSweeps != 2 {
			t.Errorf("sweepCount = %d, want 2", gotSweeps)
		}
	})
}

// TestTTLCleaner_StartNonPositiveIntervalPanics verifies that Start panics synchronously on non-positive intervals without corrupting Stop.
func TestTTLCleaner_StartNonPositiveIntervalPanics(t *testing.T) {
	testCases := []struct {
		name     string
		interval time.Duration
	}{
		// Panics synchronously on a zero interval and allows Stop to return cleanly.
		{
			name:     "zero interval",
			interval: 0,
		},
		// Panics synchronously on a negative interval and allows Stop to return cleanly.
		{
			name:     "negative interval",
			interval: -time.Second,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			target := &mockExpirableTarget[string]{}
			cleaner := NewTTLCleaner[string](target, tc.interval)

			var recovered any
			func() {
				defer func() {
					recovered = recover()
				}()
				cleaner.Start()
			}()
			cleaner.Stop()

			if recovered == nil {
				t.Errorf("Start() with interval %v did not panic, want panic", tc.interval)
			}
		})
	}
}

// TestTTLCleaner_ConcurrentStartStopRace verifies concurrent Start, Stop, and Sweep calls remain race-free and preserve active entries.
func TestTTLCleaner_ConcurrentStartStopRace(t *testing.T) {
	goroutines, iterations, minDirectSweeps := 8, 50, 128
	if testing.Short() {
		goroutines, iterations, minDirectSweeps = 4, 10, 12
	}
	now := time.Now()
	target := &mockExpirableTarget[string]{
		expirations: map[string]time.Time{
			"expired": now.Add(-1 * time.Hour),
			"active":  now.Add(24 * time.Hour),
		},
	}
	cleaner := NewTTLCleaner[string](target, time.Millisecond)

	var wg sync.WaitGroup
	for g := range goroutines {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for i := range iterations {
				switch (workerID + i) % 3 {
				case 0:
					cleaner.Start()
				case 1:
					cleaner.Stop()
				case 2:
					cleaner.Sweep(now)
				}
			}
		}(g)
	}
	wg.Wait()
	cleaner.Stop()

	target.mu.Lock()
	gotSweeps := target.sweepCount
	gotEvicted := slices.Clone(target.evicted)
	_, activePresent := target.expirations["active"]
	target.mu.Unlock()
	if gotSweeps < minDirectSweeps {
		t.Errorf("sweepCount = %d, want >= %d", gotSweeps, minDirectSweeps)
	}
	if !activePresent {
		t.Errorf("active entry was unexpectedly evicted")
	}
	if !slices.Contains(gotEvicted, "expired") {
		t.Errorf("evicted keys = %v, want expired to be evicted", gotEvicted)
	}
	if slices.Contains(gotEvicted, "active") {
		t.Errorf("evicted keys = %v, must not contain active", gotEvicted)
	}
}
