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

package logestimator

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
)

type mockMetricLogCountFetcher struct {
	delay    time.Duration
	count    int64
	err      error
	callHook func(ctx context.Context)
}

func (m *mockMetricLogCountFetcher) QueryMetricCount(ctx context.Context, container googlecloud.ResourceContainer, metricFilter string, startTime, endTime time.Time) (int64, error) {
	if m.callHook != nil {
		m.callHook(ctx)
	}
	if m.delay > 0 {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(m.delay):
		}
	}
	return m.count, m.err
}

func TestCachedStructuredLogEstimator_CacheHit(t *testing.T) {
	cachedEstimator := NewCachedStructuredLogEstimator()
	defer cachedEstimator.Close()

	var providerCalls int64
	provider := func(ctx context.Context, container googlecloud.ResourceContainer) (*StructuredLogEstimator, error) {
		atomic.AddInt64(&providerCalls, 1)
		return NewStructuredLogEstimator(&mockMetricLogCountFetcher{count: 100}, nil, nil), nil
	}

	query := &StructuredLogQuery{
		ResourceTypes: []string{"k8s_cluster"},
		Filters:       []LoggingMonitoringMatcher{ResourceLabel("cluster_name", Exact("cluster-1"))},
	}
	container := googlecloud.Project("test-project")
	now := time.Now()
	startTime := now.Add(-time.Hour)
	endTime := now

	// First call -> executes provider
	res1, err := cachedEstimator.EstimateWithTaskSlot(context.Background(), "task-1", container, query, startTime, endTime, provider)
	if err != nil {
		t.Fatalf("first EstimateWithTaskSlot() error = %v", err)
	}
	if res1.EstimatedCount != 100 {
		t.Errorf("res1.EstimatedCount = %d, want 100", res1.EstimatedCount)
	}

	// Second call with identical inputs -> cache hit, provider is not called again
	res2, err := cachedEstimator.EstimateWithTaskSlot(context.Background(), "task-1", container, query, startTime, endTime, provider)
	if err != nil {
		t.Fatalf("second EstimateWithTaskSlot() error = %v", err)
	}
	if diff := cmp.Diff(res1, res2); diff != "" {
		t.Errorf("cached result mismatch (-want +got):\n%s", diff)
	}

	if calls := atomic.LoadInt64(&providerCalls); calls != 1 {
		t.Errorf("providerCalls = %d, want 1", calls)
	}
}

func TestCachedStructuredLogEstimator_SingleflightDeduplication(t *testing.T) {
	cachedEstimator := NewCachedStructuredLogEstimator()
	defer cachedEstimator.Close()

	var providerCalls int64
	provider := func(ctx context.Context, container googlecloud.ResourceContainer) (*StructuredLogEstimator, error) {
		atomic.AddInt64(&providerCalls, 1)
		return NewStructuredLogEstimator(&mockMetricLogCountFetcher{
			delay: 50 * time.Millisecond,
			count: 200,
		}, nil, nil), nil
	}

	query := &StructuredLogQuery{
		ResourceTypes: []string{"k8s_cluster"},
		Filters:       []LoggingMonitoringMatcher{ResourceLabel("cluster_name", Exact("cluster-1"))},
	}
	container := googlecloud.Project("test-project")
	now := time.Now()
	startTime := now.Add(-time.Hour)
	endTime := now

	var wg sync.WaitGroup
	results := make([]*EstimateResult, 5)
	errs := make([]error, 5)

	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, err := cachedEstimator.EstimateWithTaskSlot(context.Background(), "task-slot", container, query, startTime, endTime, provider)
			results[idx] = res
			errs[idx] = err
		}(i)
	}

	wg.Wait()

	for i := 0; i < 5; i++ {
		if errs[i] != nil {
			t.Errorf("results[%d] had error: %v", i, errs[i])
		}
		if results[i] == nil || results[i].EstimatedCount != 200 {
			t.Errorf("results[%d] = %v, want EstimatedCount=200", i, results[i])
		}
	}

	if calls := atomic.LoadInt64(&providerCalls); calls != 1 {
		t.Errorf("providerCalls = %d, want 1", calls)
	}
}

func TestCachedStructuredLogEstimator_OutdatedQueryCancellation(t *testing.T) {
	cachedEstimator := NewCachedStructuredLogEstimator()
	defer cachedEstimator.Close()

	query1Cancelled := make(chan struct{})
	provider1 := func(ctx context.Context, container googlecloud.ResourceContainer) (*StructuredLogEstimator, error) {
		return NewStructuredLogEstimator(&mockMetricLogCountFetcher{
			delay: 500 * time.Millisecond,
			callHook: func(queryCtx context.Context) {
				go func() {
					<-queryCtx.Done()
					close(query1Cancelled)
				}()
			},
			count: 100,
		}, nil, nil), nil
	}

	provider2 := func(ctx context.Context, container googlecloud.ResourceContainer) (*StructuredLogEstimator, error) {
		return NewStructuredLogEstimator(&mockMetricLogCountFetcher{
			delay: 10 * time.Millisecond,
			count: 300,
		}, nil, nil), nil
	}

	query1 := &StructuredLogQuery{
		ResourceTypes: []string{"k8s_cluster"},
		Filters:       []LoggingMonitoringMatcher{ResourceLabel("cluster_name", Exact("cluster-1"))},
	}
	query2 := &StructuredLogQuery{
		ResourceTypes: []string{"k8s_cluster"},
		Filters:       []LoggingMonitoringMatcher{ResourceLabel("cluster_name", Exact("cluster-2"))},
	}

	container := googlecloud.Project("test-project")
	now := time.Now()
	startTime := now.Add(-time.Hour)
	endTime := now

	// Start query1 on taskSlot
	go func() {
		_, _ = cachedEstimator.EstimateWithTaskSlot(context.Background(), "task-slot-A", container, query1, startTime, endTime, provider1)
	}()

	// Allow query1 to start
	time.Sleep(20 * time.Millisecond)

	// Now send query2 on the SAME taskSlot -> should cancel query1
	res2, err := cachedEstimator.EstimateWithTaskSlot(context.Background(), "task-slot-A", container, query2, startTime, endTime, provider2)
	if err != nil {
		t.Fatalf("query2 EstimateWithTaskSlot() error = %v", err)
	}
	if res2.EstimatedCount != 300 {
		t.Errorf("res2.EstimatedCount = %d, want 300", res2.EstimatedCount)
	}

	// Verify query1's context was cancelled
	select {
	case <-query1Cancelled:
		// Success: query1 was cancelled
	case <-time.After(200 * time.Millisecond):
		t.Errorf("expected query1 to be cancelled when query2 was sent to the same task slot")
	}
}

func TestCachedStructuredLogEstimator_IdenticalQueryDoesNotCancel(t *testing.T) {
	cachedEstimator := NewCachedStructuredLogEstimator()
	defer cachedEstimator.Close()

	var providerCalls int64
	provider := func(ctx context.Context, container googlecloud.ResourceContainer) (*StructuredLogEstimator, error) {
		atomic.AddInt64(&providerCalls, 1)
		return NewStructuredLogEstimator(&mockMetricLogCountFetcher{
			delay: 50 * time.Millisecond,
			count: 150,
		}, nil, nil), nil
	}

	query := &StructuredLogQuery{
		ResourceTypes: []string{"k8s_cluster"},
		Filters:       []LoggingMonitoringMatcher{ResourceLabel("cluster_name", Exact("cluster-1"))},
	}
	container := googlecloud.Project("test-project")
	now := time.Now()
	startTime := now.Add(-time.Hour)
	endTime := now

	var wg sync.WaitGroup
	var res1, res2 *EstimateResult
	var err1, err2 error

	wg.Add(2)

	go func() {
		defer wg.Done()
		res1, err1 = cachedEstimator.EstimateWithTaskSlot(context.Background(), "task-slot-B", container, query, startTime, endTime, provider)
	}()

	time.Sleep(10 * time.Millisecond)

	go func() {
		defer wg.Done()
		// Same query on same slot -> joins flight, should NOT cancel
		res2, err2 = cachedEstimator.EstimateWithTaskSlot(context.Background(), "task-slot-B", container, query, startTime, endTime, provider)
	}()

	wg.Wait()

	if err1 != nil {
		t.Errorf("call 1 returned unexpected error: %v", err1)
	}
	if err2 != nil {
		t.Errorf("call 2 returned unexpected error: %v", err2)
	}
	if res1 == nil || res1.EstimatedCount != 150 {
		t.Errorf("res1 = %v, want EstimatedCount=150", res1)
	}
	if res2 == nil || res2.EstimatedCount != 150 {
		t.Errorf("res2 = %v, want EstimatedCount=150", res2)
	}
	if calls := atomic.LoadInt64(&providerCalls); calls != 1 {
		t.Errorf("providerCalls = %d, want 1", calls)
	}
}

func TestCachedStructuredLogEstimator_ErrorNotCached(t *testing.T) {
	cachedEstimator := NewCachedStructuredLogEstimator()
	defer cachedEstimator.Close()

	var attempts int64
	provider := func(ctx context.Context, container googlecloud.ResourceContainer) (*StructuredLogEstimator, error) {
		current := atomic.AddInt64(&attempts, 1)
		if current == 1 {
			return nil, errors.New("network failure")
		}
		return NewStructuredLogEstimator(&mockMetricLogCountFetcher{count: 500}, nil, nil), nil
	}

	query := &StructuredLogQuery{
		ResourceTypes: []string{"k8s_cluster"},
	}
	container := googlecloud.Project("test-project")
	now := time.Now()

	// Attempt 1 fails
	_, err := cachedEstimator.EstimateWithTaskSlot(context.Background(), "task-err", container, query, now.Add(-time.Hour), now, provider)
	if err == nil {
		t.Fatalf("first attempt expected error, got nil")
	}

	// Attempt 2 succeeds (retry is allowed)
	res, err := cachedEstimator.EstimateWithTaskSlot(context.Background(), "task-err", container, query, now.Add(-time.Hour), now, provider)
	if err != nil {
		t.Fatalf("second attempt error = %v", err)
	}
	if res.EstimatedCount != 500 {
		t.Errorf("res.EstimatedCount = %d, want 500", res.EstimatedCount)
	}
}

func TestCachedStructuredLogEstimator_Close(t *testing.T) {
	cachedEstimator := NewCachedStructuredLogEstimator()

	cancelled := make(chan struct{})
	provider := func(ctx context.Context, container googlecloud.ResourceContainer) (*StructuredLogEstimator, error) {
		return NewStructuredLogEstimator(&mockMetricLogCountFetcher{
			delay: 500 * time.Millisecond,
			callHook: func(queryCtx context.Context) {
				go func() {
					<-queryCtx.Done()
					close(cancelled)
				}()
			},
			count: 100,
		}, nil, nil), nil
	}

	query := &StructuredLogQuery{
		ResourceTypes: []string{"k8s_cluster"},
	}
	container := googlecloud.Project("test-project")
	now := time.Now()

	go func() {
		_, _ = cachedEstimator.EstimateWithTaskSlot(context.Background(), "task-close", container, query, now.Add(-time.Hour), now, provider)
	}()

	time.Sleep(20 * time.Millisecond)

	// Closing estimator should cancel in-flight tasks and clear cache
	cachedEstimator.Close()

	select {
	case <-cancelled:
		// Successfully cancelled
	case <-time.After(200 * time.Millisecond):
		t.Errorf("expected in-flight task to be cancelled on Close()")
	}
}

func TestCachedStructuredLogEstimator_EstimateWithTaskSlotNonBlocking(t *testing.T) {
	cachedEstimator := NewCachedStructuredLogEstimator()
	defer cachedEstimator.Close()

	started := make(chan struct{})
	provider := func(ctx context.Context, container googlecloud.ResourceContainer) (*StructuredLogEstimator, error) {
		close(started)
		return NewStructuredLogEstimator(&mockMetricLogCountFetcher{
			delay: 50 * time.Millisecond,
			count: 350,
		}, nil, nil), nil
	}

	query := &StructuredLogQuery{
		ResourceTypes: []string{"k8s_cluster"},
	}
	container := googlecloud.Project("test-project")
	now := time.Now()
	startTime := now.Add(-time.Hour)
	endTime := now

	// Call 1: Initiates non-blocking worker, should return pending immediately
	res1, pending1, err1 := cachedEstimator.EstimateWithTaskSlotNonBlocking(context.Background(), "task-nb", container, query, startTime, endTime, provider)
	if err1 != nil {
		t.Fatalf("first EstimateWithTaskSlotNonBlocking unexpected error: %v", err1)
	}
	if !pending1 {
		t.Errorf("first EstimateWithTaskSlotNonBlocking pending = false, want true")
	}
	if res1 != nil {
		t.Errorf("first EstimateWithTaskSlotNonBlocking res = %v, want nil", res1)
	}

	<-started

	// Call 2: While in flight, should also return pending immediately
	res2, pending2, err2 := cachedEstimator.EstimateWithTaskSlotNonBlocking(context.Background(), "task-nb", container, query, startTime, endTime, provider)
	if err2 != nil {
		t.Fatalf("second EstimateWithTaskSlotNonBlocking unexpected error: %v", err2)
	}
	if !pending2 {
		t.Errorf("second EstimateWithTaskSlotNonBlocking pending = false, want true")
	}
	if res2 != nil {
		t.Errorf("second EstimateWithTaskSlotNonBlocking res = %v, want nil", res2)
	}

	// Wait for worker to finish
	time.Sleep(100 * time.Millisecond)

	// Call 3: After completion, should return cached result and pending = false
	res3, pending3, err3 := cachedEstimator.EstimateWithTaskSlotNonBlocking(context.Background(), "task-nb", container, query, startTime, endTime, provider)
	if err3 != nil {
		t.Fatalf("third EstimateWithTaskSlotNonBlocking unexpected error: %v", err3)
	}
	if pending3 {
		t.Errorf("third EstimateWithTaskSlotNonBlocking pending = true, want false")
	}
	if res3 == nil || res3.EstimatedCount != 350 {
		t.Errorf("third EstimateWithTaskSlotNonBlocking res = %v, want count 350", res3)
	}
}

func TestCachedStructuredLogEstimator_Preset(t *testing.T) {
	testCases := []struct {
		name       string
		query      *StructuredLogQuery
		wantResult *EstimateResult
	}{
		{
			name: "preset few returns preset immediately without invoking provider",
			query: &StructuredLogQuery{
				ResourceTypes: []string{"gce_instance"},
				Preset:        EstimatedCountPresetFew,
			},
			wantResult: &EstimateResult{
				MetricCount:       0,
				EstimatedCount:    0,
				CustomFilterRatio: 1.0,
				IsExact:           false,
				Preset:            EstimatedCountPresetFew,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cachedEstimator := NewCachedStructuredLogEstimator()
			defer cachedEstimator.Close()

			providerCalled := false
			provider := func(ctx context.Context, container googlecloud.ResourceContainer) (*StructuredLogEstimator, error) {
				providerCalled = true
				return nil, errors.New("provider should not be called for preset queries")
			}

			container := googlecloud.Project("test-project")
			now := time.Now()

			res, pending, err := cachedEstimator.EstimateWithTaskSlotNonBlocking(context.Background(), "task-preset", container, tc.query, now.Add(-time.Hour), now, provider)
			if err != nil {
				t.Fatalf("EstimateWithTaskSlotNonBlocking unexpected error = %v", err)
			}
			if pending {
				t.Errorf("EstimateWithTaskSlotNonBlocking pending = true, want false")
			}
			if providerCalled {
				t.Errorf("provider was called unexpectedly for preset query")
			}
			if diff := cmp.Diff(tc.wantResult, res); diff != "" {
				t.Errorf("EstimateWithTaskSlotNonBlocking mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestCachedStructuredLogEstimator_ContextValuePropagation verifies caller context values propagate into background estimation while parent cancellation does not cancel the shared in-flight request.
func TestCachedStructuredLogEstimator_ContextValuePropagation(t *testing.T) {
	t.Parallel()
	type testCtxKey struct{}

	synctest.Test(t, func(t *testing.T) {
		cachedEstimator := NewCachedStructuredLogEstimator()
		defer cachedEstimator.Close()
		started := make(chan context.Context, 1)
		release := make(chan struct{})
		provider := func(ctx context.Context, _ googlecloud.ResourceContainer) (*StructuredLogEstimator, error) {
			started <- ctx
			<-release
			return NewStructuredLogEstimator(&mockMetricLogCountFetcher{count: 42}, nil, nil), nil
		}
		query := &StructuredLogQuery{ResourceTypes: []string{"k8s_cluster"}}
		container := googlecloud.Project("test-project")
		now := time.Now()
		parentCtx, cancelParent := context.WithCancel(context.WithValue(context.Background(), testCtxKey{}, "propagated"))
		errCh1 := make(chan error, 1)

		go func() {
			_, err := cachedEstimator.EstimateWithTaskSlot(parentCtx, "slot-1", container, query, now.Add(-time.Hour), now, provider)
			errCh1 <- err
		}()
		workerCtx := <-started
		cancelParent()
		gotErr1 := <-errCh1
		workerErrBeforeRelease := workerCtx.Err()
		close(release)
		gotRes2, gotErr2 := cachedEstimator.EstimateWithTaskSlot(context.Background(), "slot-1", container, query, now.Add(-time.Hour), now, provider)

		if gotVal, _ := workerCtx.Value(testCtxKey{}).(string); gotVal != "propagated" {
			t.Errorf("workerCtx value = %q, want %q", gotVal, "propagated")
		}
		if !errors.Is(gotErr1, context.Canceled) {
			t.Errorf("first caller error = %v, want %v", gotErr1, context.Canceled)
		}
		if workerErrBeforeRelease != nil {
			t.Errorf("workerCtx.Err() after parent cancel = %v, want nil", workerErrBeforeRelease)
		}
		if gotErr2 != nil || gotRes2 == nil || gotRes2.EstimatedCount != 42 {
			t.Errorf("second caller = (%+v, %v), want EstimatedCount=42 and nil error", gotRes2, gotErr2)
		}
	})
}
