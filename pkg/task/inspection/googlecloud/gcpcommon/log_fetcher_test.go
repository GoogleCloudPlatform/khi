// Copyright 2025 Google LLC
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

package gcpcommon

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"cloud.google.com/go/logging/apiv2/loggingpb"
	"github.com/google/go-cmp/cmp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
)

// mockLoggingServer serves ListLogEntries with a fixed outcome for FetchLogs tests.
type mockLoggingServer struct {
	loggingpb.UnimplementedLoggingServiceV2Server

	// listEntries is returned as a single page when listErr is nil.
	listEntries []*loggingpb.LogEntry
	// listErr is returned instead of listEntries when it is not nil.
	listErr error
	// onListRequest runs on the server at the start of every ListLogEntries call.
	onListRequest func()
}

// ListLogEntries implements loggingpb.LoggingServiceV2Server.
func (m *mockLoggingServer) ListLogEntries(_ context.Context, _ *loggingpb.ListLogEntriesRequest) (*loggingpb.ListLogEntriesResponse, error) {
	if m.onListRequest != nil {
		m.onListRequest()
	}
	if m.listErr != nil {
		return nil, m.listErr
	}
	return &loggingpb.ListLogEntriesResponse{Entries: m.listEntries}, nil
}

// runFetchLogs runs FetchLogs on a fetcher connected to srv while draining the destination channel.
// It returns the insert IDs of the entries delivered to the channel in order, and the error of FetchLogs.
func runFetchLogs(t *testing.T, ctx context.Context, srv *mockLoggingServer, dialOptions ...grpc.DialOption) ([]string, error) {
	t.Helper()
	factory := setupMockGRPCServer(t, func(grpcServer *grpc.Server) {
		loggingpb.RegisterLoggingServiceV2Server(grpcServer, srv)
	}, dialOptions...)
	fetcher := NewLogFetcher(factory, googlecloud.NewCallOptionInjector(), 1000)
	dest := make(chan *loggingpb.LogEntry)
	var deliveredInsertIDs []string
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		for entry := range dest {
			deliveredInsertIDs = append(deliveredInsertIDs, entry.GetInsertId())
		}
	}()

	err := fetcher.FetchLogs(dest, ctx, "", googlecloud.Project("test-project"), []string{"projects/test-project"})

	<-drained
	return deliveredInsertIDs, err
}

func TestLogFetcherImpl_FetchLogs(t *testing.T) {
	if testutil.SkipCloudLogging() {
		t.Skip()
		return
	}

	cf, err := googlecloud.NewClientFactory()
	if err != nil {
		t.Fatalf("failed to instanciate client factory: %v", err)
	}
	fetcher := logFetcherImpl{
		factory:            cf,
		pageSize:           1,
		orderBy:            "timestamp desc", // just need the latest log. getting oldest log takes longer time.
		callOptionInjector: googlecloud.NewCallOptionInjector(),
	}

	ctx, cancel := context.WithTimeout(t.Context(), 1*time.Minute)
	defer cancel()
	destChan := make(chan *loggingpb.LogEntry)
	wg := sync.WaitGroup{}
	wg.Add(1)

	go func() {
		defer wg.Done()
		defer cancel()
		select {
		case <-ctx.Done():
			t.Errorf("no logs returned before context timeout: %v", ctx.Err())
		case _, ok := <-destChan:
			if !ok {
				t.Errorf("channel closed before receiving any response")
			}
		}
	}()

	err = fetcher.FetchLogs(destChan, ctx, "", googlecloud.Project("kubernetes-history-inspector"), []string{"projects/kubernetes-history-inspector"})
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("failed to fetch logs: %v", err)
	}
	wg.Wait()
}

func TestLogFetcherImpl_FetchLogsIsCancellable(t *testing.T) {
	if testutil.SkipCloudLogging() {
		t.Skip()
		return
	}

	cf, err := googlecloud.NewClientFactory()
	if err != nil {
		t.Fatalf("failed to instanciate client factory: %v", err)
	}
	fetcher := logFetcherImpl{
		factory:            cf,
		pageSize:           1000,
		callOptionInjector: googlecloud.NewCallOptionInjector(),
	}

	fetchLogFinished := make(chan struct{})
	destChan := make(chan *loggingpb.LogEntry)
	ctx, cancel := context.WithCancel(t.Context())

	go func() {
		<-time.After(100 * time.Millisecond)
		cancel()
	}()

	go func() {
		select {
		case <-time.After(500 * time.Millisecond):
			t.Errorf("the request wasn't cancelled after 500ms")
		case <-fetchLogFinished:
			return
		}
	}()

	err = fetcher.FetchLogs(destChan, ctx, "", googlecloud.Project("kubernetes-history-inspector"), []string{"projects/kubernetes-history-inspector"})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the request wasn't ended with canceled but got %v", err)
	}
	close(fetchLogFinished)
}

// TestLogFetcherImpl_FetchLogsDeliversEntries verifies that FetchLogs delivers every listed entry in order and
// returns nil once the listing is exhausted.
func TestLogFetcherImpl_FetchLogsDeliversEntries(t *testing.T) {
	srv := &mockLoggingServer{
		listEntries: []*loggingpb.LogEntry{
			{InsertId: "entry-1"},
			{InsertId: "entry-2"},
		},
	}

	gotInsertIDs, err := runFetchLogs(t, t.Context(), srv)

	if err != nil {
		t.Fatalf("FetchLogs() unexpected error: %v", err)
	}
	if diff := cmp.Diff([]string{"entry-1", "entry-2"}, gotInsertIDs); diff != "" {
		t.Errorf("delivered insert IDs mismatch (-want +got):\n%s", diff)
	}
}

// TestLogFetcherImpl_FetchLogsReturnsAPIError verifies that FetchLogs returns the error reported by Cloud Logging,
// including when the context is canceled at the moment the request fails.
func TestLogFetcherImpl_FetchLogsReturnsAPIError(t *testing.T) {
	testCases := []struct {
		name           string
		cancelAfterRPC bool
		wantCode       codes.Code
	}{
		// Returns the InvalidArgument error of a rejected filter while the context stays active.
		{
			name:     "returns the API error",
			wantCode: codes.InvalidArgument,
		},
		// Returns the InvalidArgument error instead of context.Canceled when the context is canceled as the request
		// fails, so the cancellation does not hide why the request failed.
		{
			name:           "keeps the API error when canceled as the request fails",
			cancelAfterRPC: true,
			wantCode:       codes.InvalidArgument,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var dialOptions []grpc.DialOption
			if tc.cancelAfterRPC {
				dialOptions = append(dialOptions, cancelAfterUnaryRPC(cancel))
			}
			srv := &mockLoggingServer{listErr: status.Error(codes.InvalidArgument, "invalid filter")}

			_, err := runFetchLogs(t, ctx, srv, dialOptions...)

			if gotCode := status.Code(err); gotCode != tc.wantCode {
				t.Errorf("FetchLogs() error = %v with code %v, want code %v", err, gotCode, tc.wantCode)
			}
		})
	}
}

// TestLogFetcherImpl_FetchLogsStopsOnCancellation verifies that FetchLogs returns context.Canceled and delivers no
// entry once the context is canceled around a request.
func TestLogFetcherImpl_FetchLogsStopsOnCancellation(t *testing.T) {
	testCases := []struct {
		name           string
		cancelOnRPC    bool
		cancelAfterRPC bool
	}{
		// Returns context.Canceled when the context is canceled while the server handles the request, whether the
		// request is aborted or still returns its entry.
		{
			name:        "canceled during the request",
			cancelOnRPC: true,
		},
		// Returns context.Canceled without delivering the entry of a request that succeeded right before the
		// cancellation.
		{
			name:           "canceled as the request succeeds",
			cancelAfterRPC: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			srv := &mockLoggingServer{listEntries: []*loggingpb.LogEntry{{InsertId: "entry-1"}}}
			if tc.cancelOnRPC {
				srv.onListRequest = cancel
			}
			var dialOptions []grpc.DialOption
			if tc.cancelAfterRPC {
				dialOptions = append(dialOptions, cancelAfterUnaryRPC(cancel))
			}

			gotInsertIDs, err := runFetchLogs(t, ctx, srv, dialOptions...)

			if !errors.Is(err, context.Canceled) {
				t.Errorf("FetchLogs() error = %v, want context.Canceled", err)
			}
			if len(gotInsertIDs) != 0 {
				t.Errorf("delivered insert IDs = %v, want none", gotInsertIDs)
			}
		})
	}
}

func TestDefaultLogPermissionTarget(t *testing.T) {
	t.Parallel()

	type targetOutcome struct {
		Resource   string
		Permission string
	}

	testCases := []struct {
		name               string
		container          googlecloud.ResourceContainer
		resourceContainers []string
		want               targetOutcome
	}{
		{
			name:               "single project resource container",
			container:          googlecloud.Project("test-project"),
			resourceContainers: []string{"projects/test-project"},
			want: targetOutcome{
				Resource:   "projects/test-project",
				Permission: "logging.logEntries.list",
			},
		},
		{
			name:               "single custom log view resource container",
			container:          googlecloud.Project("test-project"),
			resourceContainers: []string{"projects/test-project/locations/global/buckets/my-bucket/views/my-view"},
			want: targetOutcome{
				Resource:   "projects/test-project/locations/global/buckets/my-bucket/views/my-view",
				Permission: "logging.views.access",
			},
		},
		{
			name:               "multiple resource containers fall back to billing container",
			container:          googlecloud.Project("test-project"),
			resourceContainers: []string{"projects/test-project/locations/global/buckets/my-bucket/views/my-view", "projects/test-project"},
			want: targetOutcome{
				Resource:   "projects/test-project",
				Permission: "logging.logEntries.list",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotResource, gotPerm := defaultLogPermissionTarget(tc.container, tc.resourceContainers)
			got := targetOutcome{Resource: gotResource, Permission: gotPerm}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("defaultLogPermissionTarget() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
