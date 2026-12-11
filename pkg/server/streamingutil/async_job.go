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
	"sync"
	"time"

	"connectrpc.com/connect"

	"github.com/GoogleCloudPlatform/khi/pkg/common/idgenerator"
	"github.com/GoogleCloudPlatform/khi/pkg/common/ttlcleaner"
)

const (
	// JobConcurrencySupersede cancels the previously active job when starting a new job.
	JobConcurrencySupersede JobConcurrencyMode = iota
	// JobConcurrencyConcurrent allows multiple jobs to execute concurrently without canceling previously started jobs.
	JobConcurrencyConcurrent
)

const defaultCleanerInterval = 10 * time.Second

var jobIDGenerator = idgenerator.NewPrefixIDGenerator("job-")

var _ ttlcleaner.ExpirableTarget[string] = (*AsyncJobManager[any, any])(nil)

// JobConcurrencyMode controls whether starting a new job cancels a previously active job.
type JobConcurrencyMode int

// JobRunner defines the signature of a long-running operation that reports progress and returns a result.
type JobRunner[P any, R any] func(ctx context.Context, onProgress func(P) error) (R, error)

// Job represents an asynchronous in-flight or completed operation.
type Job[P any, R any] struct {
	// ID is the unique identifier assigned to this job.
	ID             string
	mu             sync.RWMutex
	cancel         context.CancelFunc
	latestProgress P
	result         R
	err            error
	done           chan struct{}
	lastPollAt     time.Time
	expiresAt      time.Time
	hasProgress    bool
	isDone         bool
}

// AsyncJobManager manages execution, tracking, and polling for background jobs.
type AsyncJobManager[P any, R any] struct {
	mu              sync.Mutex
	jobs            map[string]*Job[P, R]
	currentJobID    string
	closed          bool
	abandonTimeout  time.Duration
	retentionTTL    time.Duration
	concurrencyMode JobConcurrencyMode
	cleaner         *ttlcleaner.TTLCleaner[string]
}

// PollStatus represents the output returned to a polling RPC caller.
type PollStatus[P any, R any] struct {
	// JobID is the unique identifier of the tracked job.
	JobID string
	// IsDone reports whether the job has finished execution.
	IsDone bool
	// Progress holds the latest progress value reported by the job.
	Progress P
	// HasProgress reports whether at least one progress update has been recorded.
	HasProgress bool
	// Result holds the final return value when IsDone is true and Err is nil.
	Result R
	// Err holds the error returned by the job when execution fails.
	Err error
}

// StreamJob executes a JobRunner synchronously within a streaming RPC, forwarding progress and the final result.
func StreamJob[P any, R any, Resp any](
	ctx context.Context,
	stream *connect.ServerStream[Resp],
	runner JobRunner[P, R],
	mapProgress func(P) *Resp,
	mapResult func(R) *Resp,
) error {
	result, err := runner(ctx, func(progress P) error {
		return stream.Send(mapProgress(progress))
	})
	if err != nil {
		return err
	}
	return stream.Send(mapResult(result))
}

// NewAsyncJobManager creates a new initialized AsyncJobManager configured with the given concurrency mode.
func NewAsyncJobManager[P any, R any](abandonTimeout time.Duration, retentionTTL time.Duration, mode JobConcurrencyMode) *AsyncJobManager[P, R] {
	manager := &AsyncJobManager[P, R]{
		jobs:            make(map[string]*Job[P, R]),
		abandonTimeout:  abandonTimeout,
		retentionTTL:    retentionTTL,
		concurrencyMode: mode,
	}
	manager.cleaner = ttlcleaner.NewTTLCleaner[string](manager, defaultCleanerInterval)
	manager.cleaner.Start()
	return manager
}

// Expirations returns a snapshot of tracked job expiration timestamps.
// It cancels the context of any in-progress job whose lastPollAt exceeds abandonTimeout.
func (m *AsyncJobManager[P, R]) Expirations() map[string]time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	expirations := make(map[string]time.Time, len(m.jobs))
	now := time.Now()
	for id, job := range m.jobs {
		job.mu.RLock()
		if !job.isDone && now.Sub(job.lastPollAt) > m.abandonTimeout {
			job.cancel()
		}
		expirations[id] = job.expiresAt
		job.mu.RUnlock()
	}
	return expirations
}

// Evict removes and cancels an expired job from the manager.
func (m *AsyncJobManager[P, R]) Evict(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if job, ok := m.jobs[key]; ok {
		job.cancel()
		delete(m.jobs, key)
	}
	if m.currentJobID == key {
		m.currentJobID = ""
	}
	return nil
}

// Cancel cancels the context of a tracked job and reports whether the job was found.
func (m *AsyncJobManager[P, R]) Cancel(jobID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if job, ok := m.jobs[jobID]; ok {
		job.cancel()
		return true
	}
	return false
}

// Close stops the background cleaner, cancels all tracked jobs, and rejects new jobs.
func (m *AsyncJobManager[P, R]) Close() {
	// Stop the cleaner before locking m.mu because Sweep calls Expirations and Evict under m.mu.
	m.cleaner.Stop()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	for _, job := range m.jobs {
		job.cancel()
	}
	m.jobs = make(map[string]*Job[P, R])
	m.currentJobID = ""
}

// Poll handles starting a new job or retrieving the status of an existing job.
func (m *AsyncJobManager[P, R]) Poll(
	ctx context.Context,
	jobID string,
	fastWait time.Duration,
	runner JobRunner[P, R],
) (*PollStatus[P, R], error) {
	if jobID == "" {
		return m.startJob(ctx, fastWait, runner)
	}
	return m.pollExistingJob(jobID)
}

// Wait touches lastPollAt, refreshes expiresAt while the job is active, and waits until the job finishes, waitTimeout expires, or ctx is canceled.
// A non-positive waitTimeout returns an immediate status snapshot without blocking.
func (m *AsyncJobManager[P, R]) Wait(ctx context.Context, jobID string, waitTimeout time.Duration) (*PollStatus[P, R], error) {
	job, exists := m.lookupJob(jobID)
	if !exists {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("job not found or expired"))
	}

	status := m.touchJob(job)
	if waitTimeout <= 0 {
		return status, nil
	}

	timer := time.NewTimer(waitTimeout)
	defer timer.Stop()

	select {
	case <-job.done:
		return m.touchJob(job), nil
	case <-timer.C:
		return m.touchJob(job), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// CancelAndWait cancels a tracked job, waits for its runner to terminate or ctx to cancel, and returns the terminal status snapshot.
func (m *AsyncJobManager[P, R]) CancelAndWait(ctx context.Context, jobID string) (*PollStatus[P, R], error) {
	job, exists := m.lookupJob(jobID)
	if !exists {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("job not found or expired"))
	}

	job.cancel()

	select {
	case <-job.done:
		return m.touchJob(job), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *AsyncJobManager[P, R]) startJob(
	ctx context.Context,
	fastWait time.Duration,
	runner JobRunner[P, R],
) (*PollStatus[P, R], error) {
	now := time.Now()
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("async job manager is closed"))
	}
	if m.concurrencyMode == JobConcurrencySupersede {
		if prev, ok := m.jobs[m.currentJobID]; ok {
			prev.cancel()
		}
	}

	newID := jobIDGenerator.Generate()
	jobCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	job := &Job[P, R]{
		ID:         newID,
		cancel:     cancel,
		done:       make(chan struct{}),
		lastPollAt: now,
		expiresAt:  now.Add(m.abandonTimeout).Add(m.retentionTTL),
	}
	m.jobs[newID] = job
	if m.concurrencyMode == JobConcurrencySupersede {
		m.currentJobID = newID
	}
	m.mu.Unlock()

	go m.runJob(jobCtx, cancel, job, runner)

	timer := time.NewTimer(fastWait)
	defer timer.Stop()

	select {
	case <-job.done:
		return job.snapshotStatus(newID), nil
	case <-timer.C:
		return job.snapshotStatus(newID), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *AsyncJobManager[P, R]) runJob(
	jobCtx context.Context,
	cancel context.CancelFunc,
	job *Job[P, R],
	runner JobRunner[P, R],
) {
	// LIFO defers cancel jobCtx before closing job.done so child contexts release before waiters wake.
	defer close(job.done)
	defer cancel()

	result, err := runner(jobCtx, func(progress P) error {
		if err := jobCtx.Err(); err != nil {
			return err
		}
		job.mu.Lock()
		job.latestProgress = progress
		job.hasProgress = true
		job.mu.Unlock()
		return nil
	})
	job.mu.Lock()
	job.isDone = true
	job.result = result
	job.err = err
	job.expiresAt = time.Now().Add(m.retentionTTL)
	job.mu.Unlock()
}

func (m *AsyncJobManager[P, R]) pollExistingJob(jobID string) (*PollStatus[P, R], error) {
	job, exists := m.lookupJob(jobID)
	if !exists {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("job not found or expired"))
	}
	return m.touchJob(job), nil
}

func (m *AsyncJobManager[P, R]) lookupJob(jobID string) (*Job[P, R], bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, exists := m.jobs[jobID]
	return job, exists
}

func (m *AsyncJobManager[P, R]) touchJob(job *Job[P, R]) *PollStatus[P, R] {
	job.mu.Lock()
	defer job.mu.Unlock()
	now := time.Now()
	job.lastPollAt = now
	if !job.isDone {
		job.expiresAt = now.Add(m.abandonTimeout).Add(m.retentionTTL)
	}
	return job.snapshotStatusLocked(job.ID)
}

func (j *Job[P, R]) snapshotStatus(jobID string) *PollStatus[P, R] {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return j.snapshotStatusLocked(jobID)
}

func (j *Job[P, R]) snapshotStatusLocked(jobID string) *PollStatus[P, R] {
	return &PollStatus[P, R]{
		JobID:       jobID,
		IsDone:      j.isDone,
		Progress:    j.latestProgress,
		HasProgress: j.hasProgress,
		Result:      j.result,
		Err:         j.err,
	}
}
