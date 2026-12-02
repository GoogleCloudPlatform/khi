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
	"sync"
)

const (
	// StatusPending indicates the zero-value unstarted state; AsyncTaskManager transitions tasks directly to StatusRunning.
	StatusPending TaskStatus = iota

	// StatusRunning indicates the task is currently executing in the background.
	StatusRunning

	// StatusCompleted indicates the task has finished successfully with a result.
	StatusCompleted

	// StatusFailed indicates the task execution encountered an error.
	StatusFailed
)

// TaskStatus represents the lifecycle state of an asynchronous background task.
type TaskStatus int

// AsyncTaskResult contains the current execution status, value, or error of an asynchronous task.
type AsyncTaskResult[T any] struct {
	// Status indicates the current lifecycle state of the asynchronous task.
	Status TaskStatus
	// Value holds the result returned by the worker when Status is StatusCompleted.
	Value T
	// Error holds the error returned by the worker when Status is StatusFailed.
	Error error
}

// AsyncTaskManager coordinates background tasks for inspection task slots.
// It provides memoization of results by input key, non-blocking execution status checks,
// and automatic cancellation of outdated in-flight tasks when input keys change.
type AsyncTaskManager[K comparable, T any] struct {
	mu       sync.Mutex
	cache    map[string]map[K]AsyncTaskResult[T]
	inFlight map[string]*taskFlight[K]
}

type taskFlight[K comparable] struct {
	inputKey K
	cancel   context.CancelFunc
	done     chan struct{}
}

// NewAsyncTaskManager creates a new AsyncTaskManager instance.
func NewAsyncTaskManager[K comparable, T any]() *AsyncTaskManager[K, T] {
	return &AsyncTaskManager[K, T]{
		cache:    make(map[string]map[K]AsyncTaskResult[T]),
		inFlight: make(map[string]*taskFlight[K]),
	}
}

// DoAsyncOrGet queries the current execution status or cached result for the given slotKey and inputKey.
// If the result is already cached, it returns the cached result immediately.
// If a task with the same inputKey is already running, it returns StatusRunning immediately without blocking.
// If a task with a different inputKey was running for this slotKey, it cancels the previous task and starts a new one.
// If no task has started, it initiates the background worker and returns StatusRunning immediately.
func (m *AsyncTaskManager[K, T]) DoAsyncOrGet(
	slotKey string,
	inputKey K,
	worker func(ctx context.Context) (T, error),
) AsyncTaskResult[T] {
	result, _ := m.acquireOrStart(slotKey, inputKey, worker)
	return result
}

// DoSyncOrGet queries the cached result or executes/waits for the task synchronously.
// If a task with the same inputKey is already running in the background, it waits for completion.
// If the context is canceled while waiting, it returns ctx.Err().
func (m *AsyncTaskManager[K, T]) DoSyncOrGet(
	ctx context.Context,
	slotKey string,
	inputKey K,
	worker func(ctx context.Context) (T, error),
) (T, error) {
	for {
		if err := ctx.Err(); err != nil {
			var zero T
			return zero, err
		}

		result, doneCh := m.acquireOrStart(slotKey, inputKey, worker)
		if result.Status == StatusCompleted {
			return result.Value, nil
		}
		if result.Status == StatusFailed {
			return result.Value, result.Error
		}

		select {
		case <-doneCh:
			continue
		case <-ctx.Done():
			var zero T
			return zero, ctx.Err()
		}
	}
}

// Cancel cancels the active in-flight task for slotKey, if one exists.
func (m *AsyncTaskManager[K, T]) Cancel(slotKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.cancelInFlightLocked(slotKey)
}

// Reset cancels any in-flight task and clears all cached results for slotKey.
func (m *AsyncTaskManager[K, T]) Reset(slotKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.cancelInFlightLocked(slotKey)
	delete(m.cache, slotKey)
}

// Close cancels all in-flight tasks and clears all caches across all slots.
func (m *AsyncTaskManager[K, T]) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, flight := range m.inFlight {
		flight.cancel()
	}
	m.inFlight = make(map[string]*taskFlight[K])
	m.cache = make(map[string]map[K]AsyncTaskResult[T])
}

// acquireOrStart returns a cached result or active/newly-started flight done channel for slotKey and inputKey.
func (m *AsyncTaskManager[K, T]) acquireOrStart(
	slotKey string,
	inputKey K,
	worker func(ctx context.Context) (T, error),
) (AsyncTaskResult[T], <-chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if cached, exists := m.cache[slotKey][inputKey]; exists {
		return cached, nil
	}

	if flight, exists := m.inFlight[slotKey]; exists {
		if flight.inputKey == inputKey {
			return AsyncTaskResult[T]{Status: StatusRunning}, flight.done
		}
		// Cancel the outdated in-flight task before replacing it with the new inputKey.
		m.cancelInFlightLocked(slotKey)
	}

	workerCtx, cancel := context.WithCancel(context.Background())
	flight := &taskFlight[K]{
		inputKey: inputKey,
		cancel:   cancel,
		done:     make(chan struct{}),
	}
	m.inFlight[slotKey] = flight

	go m.runFlight(slotKey, flight, workerCtx, worker)

	return AsyncTaskResult[T]{Status: StatusRunning}, flight.done
}

// runFlight executes worker and records completion while ensuring context cleanup before signaling waiters.
func (m *AsyncTaskManager[K, T]) runFlight(
	slotKey string,
	flight *taskFlight[K],
	workerCtx context.Context,
	worker func(ctx context.Context) (T, error),
) {
	// Register close(done) first and cancel() second so cancel releases context resources after
	// completeFlight finishes caching, and waiters wake up only after m.cache is populated.
	defer close(flight.done)
	defer flight.cancel()

	resultValue, err := worker(workerCtx)
	m.completeFlight(slotKey, flight, workerCtx, resultValue, err)
}

// completeFlight stores the worker result for flight if it is still active and uncanceled.
func (m *AsyncTaskManager[K, T]) completeFlight(
	slotKey string,
	flight *taskFlight[K],
	workerCtx context.Context,
	resultValue T,
	err error,
) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Verify this flight is still active; canceled or superseded flights were already removed.
	current, exists := m.inFlight[slotKey]
	if !exists || current != flight {
		return
	}

	delete(m.inFlight, slotKey)

	// Do not cache if the worker context was canceled.
	if workerCtx.Err() != nil {
		return
	}

	if m.cache[slotKey] == nil {
		m.cache[slotKey] = make(map[K]AsyncTaskResult[T])
	}

	if err != nil {
		m.cache[slotKey][flight.inputKey] = AsyncTaskResult[T]{
			Status: StatusFailed,
			Error:  err,
		}
		return
	}

	m.cache[slotKey][flight.inputKey] = AsyncTaskResult[T]{
		Status: StatusCompleted,
		Value:  resultValue,
	}
}

// cancelInFlightLocked cancels and removes the active flight for slotKey; callers must hold m.mu.
func (m *AsyncTaskManager[K, T]) cancelInFlightLocked(slotKey string) {
	if flight, exists := m.inFlight[slotKey]; exists {
		flight.cancel()
		delete(m.inFlight, slotKey)
	}
}
