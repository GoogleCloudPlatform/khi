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
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// TestPollSnapshot verifies unary snapshot polling responses and error translation.
func TestPollSnapshot(t *testing.T) {
	wantSnapshotLen := 5
	testCases := []struct {
		name        string
		snapshot    SnapshotProvider[string]
		mapResponse func(string) *int
		wantMsg     *int
		wantCode    connect.Code
	}{
		// Returns a wrapped response mapped from the snapshot value.
		{
			name: "successful snapshot",
			snapshot: func(ctx context.Context) (string, error) {
				return "hello", nil
			},
			mapResponse: func(s string) *int {
				v := len(s)
				return &v
			},
			wantMsg: &wantSnapshotLen,
		},
		// Translates snapshot provider errors to connect.CodeInternal.
		{
			name: "error snapshot",
			snapshot: func(ctx context.Context) (string, error) {
				return "", errors.New("snapshot failure")
			},
			mapResponse: func(s string) *int {
				v := len(s)
				return &v
			},
			wantCode: connect.CodeInternal,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := PollSnapshot(context.Background(), tc.snapshot, tc.mapResponse)

			if (err != nil) != (tc.wantCode != 0) {
				t.Fatalf("PollSnapshot() error = %v, want code %v", err, tc.wantCode)
			}
			if tc.wantCode != 0 && connect.CodeOf(err) != tc.wantCode {
				t.Fatalf("PollSnapshot() code = %v, want %v (err=%v)", connect.CodeOf(err), tc.wantCode, err)
			}
			var gotMsg *int
			if resp != nil {
				gotMsg = resp.Msg
			}
			if diff := cmp.Diff(tc.wantMsg, gotMsg); diff != "" {
				t.Errorf("PollSnapshot() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestStreamWatch_Subscription verifies subscription termination on context expiration and cycle timer expiry.
func TestStreamWatch_Subscription(t *testing.T) {
	testCases := []struct {
		name          string
		ctxTimeout    time.Duration
		cycleDuration time.Duration
		wantErr       error
	}{
		// Returns context.DeadlineExceeded when the request context expires before cycleDuration.
		{
			name:          "context expires before cycle completes",
			ctxTimeout:    50 * time.Millisecond,
			cycleDuration: 100 * time.Millisecond,
			wantErr:       context.DeadlineExceeded,
		},
		// Exits cleanly with nil error when cycleDuration elapses first.
		{
			name:          "timer finishes cycle cleanly",
			cycleDuration: 100 * time.Millisecond,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := context.Background()
				if tc.ctxTimeout > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, tc.ctxTimeout)
					defer cancel()
				}
				snapshot := func(ctx context.Context) (string, error) {
					return "initial", nil
				}
				eventCh := make(chan string, 1)
				subscribe := func(ctx context.Context) (<-chan string, func()) {
					return eventCh, func() {}
				}

				err := StreamWatch[string, string](
					ctx,
					nil, // Verify nil stream safety when mapResponse returns false.
					tc.cycleDuration,
					10*time.Millisecond,
					snapshot,
					subscribe,
					func(s string) (*string, bool) {
						return nil, false
					},
				)

				if !errors.Is(err, tc.wantErr) {
					t.Errorf("StreamWatch() error = %v, want %v", err, tc.wantErr)
				}
			})
		})
	}
}

// TestStreamWatch_EndToEnd verifies StreamWatch over a real Connect server stream.
func TestStreamWatch_EndToEnd(t *testing.T) {
	mappedEvents := map[string]*wrapperspb.StringValue{
		"init":     wrapperspb.String("init"),
		"ev-1":     wrapperspb.String("ev-1"),
		"skip-nil": nil,
	}
	testCases := []struct {
		name             string
		events           []string
		snapshotErr      error
		mapResponse      func(string) (*wrapperspb.StringValue, bool)
		wantSent         []string
		wantCode         connect.Code
		wantUnsubscribed bool
	}{
		// Streams the initial snapshot and valid subscription events while skipping unmapped or nil values.
		{
			name:   "streams initial and subscription events with filtering",
			events: []string{"skip-unmapped", "skip-nil", "ev-1"},
			mapResponse: func(s string) (*wrapperspb.StringValue, bool) {
				resp, ok := mappedEvents[s]
				return resp, ok
			},
			wantSent:         []string{"init", "ev-1"},
			wantUnsubscribed: true,
		},
		// Translates initial snapshot failure to connect.CodeInternal without streaming messages or subscribing.
		{
			name:        "initial snapshot error",
			snapshotErr: errors.New("boom"),
			mapResponse: func(s string) (*wrapperspb.StringValue, bool) {
				return wrapperspb.String(s), true
			},
			wantCode: connect.CodeInternal,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			eventCh := newStringEventChannel(tc.events, true)
			unsubscribed := false

			got, err := runStringServerStream(t, context.Background(), func(ctx context.Context, stream *connect.ServerStream[wrapperspb.StringValue]) error {
				return StreamWatch(
					ctx,
					stream,
					time.Second,
					0,
					func(ctx context.Context) (string, error) {
						return "init", tc.snapshotErr
					},
					func(ctx context.Context) (<-chan string, func()) {
						return eventCh, func() { unsubscribed = true }
					},
					tc.mapResponse,
				)
			})

			if (err != nil) != (tc.wantCode != 0) {
				t.Fatalf("StreamWatch() error = %v, want code %v", err, tc.wantCode)
			}
			if tc.wantCode != 0 && connect.CodeOf(err) != tc.wantCode {
				t.Fatalf("StreamWatch() code = %v, want %v (err=%v)", connect.CodeOf(err), tc.wantCode, err)
			}
			if diff := cmp.Diff(tc.wantSent, got); diff != "" {
				t.Errorf("StreamWatch() sent mismatch (-want +got):\n%s", diff)
			}
			if unsubscribed != tc.wantUnsubscribed {
				t.Errorf("unsubscribed = %v, want %v", unsubscribed, tc.wantUnsubscribed)
			}
		})
	}
}

// TestStreamWatch_SubscriptionEdgeCases verifies nil unsubscribe safety and send error propagation.
func TestStreamWatch_SubscriptionEdgeCases(t *testing.T) {
	errSend := errors.New("send failed")
	testCases := []struct {
		name               string
		unsubscribe        func()
		failAtSend         int
		events             []string
		wantSent           []string
		wantErr            error
		wantSubscribeCalls int
	}{
		// Completes cycle cleanly when subscribe returns a nil unsubscribe function.
		{
			name:               "nil unsubscribe callback",
			wantSent:           []string{"init"},
			wantSubscribeCalls: 1,
		},
		// Propagates send error on the initial snapshot immediately without subscribing.
		{
			name:               "initial send error",
			unsubscribe:        func() {},
			failAtSend:         1,
			wantErr:            errSend,
			wantSubscribeCalls: 0,
		},
		// Propagates send error triggered while forwarding a subscription event.
		{
			name:               "event send error",
			unsubscribe:        func() {},
			failAtSend:         2,
			events:             []string{"ev-1"},
			wantSent:           []string{"init"},
			wantErr:            errSend,
			wantSubscribeCalls: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var sent []string
			var err error
			subscribeCalls := 0
			sendCount := 0
			send := func(resp *string) error {
				sendCount++
				if sendCount == tc.failAtSend {
					return errSend
				}
				sent = append(sent, *resp)
				return nil
			}

			synctest.Test(t, func(t *testing.T) {
				// Create eventCh inside the bubble so receiving from it is durably blocking.
				eventCh := newStringEventChannel(tc.events, false)
				err = streamWatchWith(context.Background(), watchParams[string, string]{
					cycleDuration: 50 * time.Millisecond,
					snapshot:      func(ctx context.Context) (string, error) { return "init", nil },
					subscribe: func(ctx context.Context) (<-chan string, func()) {
						subscribeCalls++
						return eventCh, tc.unsubscribe
					},
					mapResponse: func(s string) (*string, bool) { return &s, true },
					send:        send,
				})
			})

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("streamWatchWith() error = %v, want %v", err, tc.wantErr)
			}
			if diff := cmp.Diff(tc.wantSent, sent); diff != "" {
				t.Errorf("streamWatchWith() sent mismatch (-want +got):\n%s", diff)
			}
			if subscribeCalls != tc.wantSubscribeCalls {
				t.Errorf("subscribeCalls = %d, want %d", subscribeCalls, tc.wantSubscribeCalls)
			}
		})
	}
}

// TestStreamWatch_Polling verifies periodic snapshot polling, cycle exit, and pollInterval validation.
func TestStreamWatch_Polling(t *testing.T) {
	testCases := []struct {
		name              string
		pollInterval      time.Duration
		cycleDuration     time.Duration
		ctxTimeout        time.Duration
		skipTick          string
		wantSent          []string
		wantCode          connect.Code
		wantErr           error
		wantSnapshotCalls int
	}{
		// Rejects non-positive pollInterval when subscribe is nil without calling snapshot.
		{
			name:              "non-positive pollInterval",
			pollInterval:      0,
			ctxTimeout:        time.Hour,
			wantCode:          connect.CodeInvalidArgument,
			wantSnapshotCalls: 0,
		},
		// Polls initial snapshot and periodic ticks while skipping unmapped responses until cycleDuration.
		{
			name:              "periodic polling with skipped tick",
			pollInterval:      20 * time.Millisecond,
			cycleDuration:     55 * time.Millisecond,
			ctxTimeout:        time.Hour,
			skipTick:          "tick-3",
			wantSent:          []string{"tick-1", "tick-2"},
			wantSnapshotCalls: 3,
		},
		// Exits with context.DeadlineExceeded when the caller context expires during polling.
		{
			name:              "context canceled during polling",
			pollInterval:      20 * time.Millisecond,
			cycleDuration:     100 * time.Millisecond,
			ctxTimeout:        30 * time.Millisecond,
			wantSent:          []string{"tick-1", "tick-2"},
			wantErr:           context.DeadlineExceeded,
			wantSnapshotCalls: 2,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			callIndex := 0
			var sent []string
			var err error

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), tc.ctxTimeout)
				defer cancel()

				err = streamWatchWith(ctx, watchParams[string, string]{
					cycleDuration: tc.cycleDuration,
					pollInterval:  tc.pollInterval,
					snapshot: func(ctx context.Context) (string, error) {
						callIndex++
						return "tick-" + string(rune('0'+callIndex)), nil
					},
					mapResponse: func(s string) (*string, bool) {
						return &s, s != tc.skipTick
					},
					send: func(resp *string) error {
						sent = append(sent, *resp)
						return nil
					},
				})
			})

			if tc.wantCode != 0 && connect.CodeOf(err) != tc.wantCode {
				t.Fatalf("streamWatchWith() code = %v, want %v (err=%v)", connect.CodeOf(err), tc.wantCode, err)
			}
			if tc.wantCode == 0 && !errors.Is(err, tc.wantErr) {
				t.Fatalf("streamWatchWith() error = %v, want %v", err, tc.wantErr)
			}
			if diff := cmp.Diff(tc.wantSent, sent); diff != "" {
				t.Errorf("streamWatchWith() sent mismatch (-want +got):\n%s", diff)
			}
			if callIndex != tc.wantSnapshotCalls {
				t.Errorf("snapshot calls = %d, want %d", callIndex, tc.wantSnapshotCalls)
			}
		})
	}
}

// TestStreamWatch_PollingErrors verifies error handling for snapshot and send failures during polling ticks.
func TestStreamWatch_PollingErrors(t *testing.T) {
	errSnapshot := errors.New("tick snapshot failed")
	errSend := errors.New("tick send failed")
	testCases := []struct {
		name        string
		snapshotErr error
		sendErr     error
		wantSent    []string
		wantCode    connect.Code
		wantErr     error
	}{
		// Translates a snapshot failure on a polling tick to connect.CodeInternal while wrapping the cause.
		{
			name:        "tick snapshot error",
			snapshotErr: errSnapshot,
			wantSent:    []string{"ok"},
			wantCode:    connect.CodeInternal,
			wantErr:     errSnapshot,
		},
		// Propagates send errors returned while sending a polling tick response after sending the initial snapshot.
		{
			name:     "tick send error",
			sendErr:  errSend,
			wantSent: []string{"ok"},
			wantCode: connect.CodeUnknown,
			wantErr:  errSend,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var sent []string
			var err error
			calls := 0
			snapshotResults := []string{"ok", "tick-2"}
			snapshotErrs := []error{nil, tc.snapshotErr}
			sendErrs := []error{nil, tc.sendErr}
			send := func(resp *string) error {
				if sendErr := sendErrs[calls-1]; sendErr != nil {
					return sendErr
				}
				sent = append(sent, *resp)
				return nil
			}

			synctest.Test(t, func(t *testing.T) {
				err = streamWatchWith(context.Background(), watchParams[string, string]{
					cycleDuration: 50 * time.Millisecond,
					pollInterval:  20 * time.Millisecond,
					snapshot: func(ctx context.Context) (string, error) {
						idx := calls
						calls++
						return snapshotResults[idx], snapshotErrs[idx]
					},
					mapResponse: func(s string) (*string, bool) { return &s, true },
					send:        send,
				})
			})

			if connect.CodeOf(err) != tc.wantCode {
				t.Fatalf("streamWatchWith() code = %v, want %v (err=%v)", connect.CodeOf(err), tc.wantCode, err)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("streamWatchWith() error = %v, want %v", err, tc.wantErr)
			}
			if diff := cmp.Diff(tc.wantSent, sent); diff != "" {
				t.Errorf("streamWatchWith() sent mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func newStringEventChannel(events []string, closeChannel bool) chan string {
	eventCh := make(chan string, len(events))
	for _, ev := range events {
		eventCh <- ev
	}
	if closeChannel {
		close(eventCh)
	}
	return eventCh
}

func runStringServerStream(
	t *testing.T,
	ctx context.Context,
	handler func(context.Context, *connect.ServerStream[wrapperspb.StringValue]) error,
	opts ...connect.HandlerOption,
) ([]string, error) {
	t.Helper()

	const procedure = "/streamingutil.test.StreamService/Watch"
	mux := http.NewServeMux()
	mux.Handle(procedure, connect.NewServerStreamHandler(
		procedure,
		func(reqCtx context.Context, _ *connect.Request[wrapperspb.StringValue], stream *connect.ServerStream[wrapperspb.StringValue]) error {
			return handler(reqCtx, stream)
		},
		opts...,
	))

	server := httptest.NewServer(mux)
	defer server.Close()

	client := connect.NewClient[wrapperspb.StringValue, wrapperspb.StringValue](server.Client(), server.URL+procedure)
	stream, err := client.CallServerStream(ctx, connect.NewRequest(&wrapperspb.StringValue{}))
	if err != nil {
		return nil, err
	}

	var received []string
	for stream.Receive() {
		received = append(received, stream.Msg().GetValue())
	}
	streamErr := stream.Err()
	if closeErr := stream.Close(); closeErr != nil && streamErr == nil {
		return received, closeErr
	}
	return received, streamErr
}
