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

package cdp

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// TestTransportError verifies Error and Unwrap preserve the underlying error for errors.Is checks.
func TestTransportError(t *testing.T) {
	sentinel := errors.New("socket broken")
	err := &TransportError{Err: fmt.Errorf("wrapped: %w", sentinel)}

	gotMsg := err.Error()
	gotUnwrapped := err.Unwrap()

	wantMsg := "wrapped: socket broken"
	if gotMsg != wantMsg {
		t.Errorf("Error() = %q, want %q", gotMsg, wantMsg)
	}
	if !errors.Is(gotUnwrapped, sentinel) {
		t.Errorf("Unwrap() = %v, want errors.Is(%v)", gotUnwrapped, sentinel)
	}
}

// TestDial_ErrorsAndHandshakeCancel verifies Dial rejects invalid URLs, bad handshakes, and canceled upgrades.
func TestDial_ErrorsAndHandshakeCancel(t *testing.T) {
	testCases := []struct {
		name          string
		mode          string
		wantErrSubstr string
		wantErrIs     error
	}{
		// Fails fast when the WebSocket URL cannot be parsed.
		{
			name:          "invalid WebSocket URL",
			mode:          "bad-url",
			wantErrSubstr: "failed to create websocket config",
		},
		// Fails TCP dial against an already closed listener address.
		{
			name:          "unreachable TCP port",
			mode:          "closed-port",
			wantErrSubstr: "failed to dial CDP tcp endpoint",
		},
		// Fails WebSocket handshake when the server replies with HTTP 200 instead of 101.
		{
			name:          "non-101 HTTP response",
			mode:          "http-200",
			wantErrSubstr: "establish CDP websocket client",
		},
		// Unblocks a stalled WebSocket handshake after receiving the upgrade request when ctx is canceled.
		{
			name:          "canceled context unblocks stalled handshake",
			mode:          "stalled",
			wantErrSubstr: "establish CDP websocket client",
			wantErrIs:     context.Canceled,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, wsURL := setupDialFailure(t, tc.mode)

			client, err := Dial(ctx, wsURL)

			if err == nil {
				t.Fatalf("Dial() expected error, got nil (close=%v)", client.Close())
			}
			if !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("Dial() error = %v, want substring %q", err, tc.wantErrSubstr)
			}
			if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
				t.Errorf("Dial() error = %v, want errors.Is(%v)", err, tc.wantErrIs)
			}
		})
	}
}

// TestClient_Evaluate_AwaitPromiseAndNilOut verifies Evaluate sends awaitPromise=true and succeeds with a nil destination.
func TestClient_Evaluate_AwaitPromiseAndNilOut(t *testing.T) {
	server, client := startFakeCDPClient(t, fakeCDPOptions{})

	err := client.Evaluate(context.Background(), "Promise.resolve()", true, nil)

	if err != nil {
		t.Fatalf("Evaluate() unexpected error = %v", err)
	}
	wantRequests := []recordedCDPRequest{
		{
			Method: "Runtime.evaluate",
			Params: map[string]any{
				"expression":    "Promise.resolve()",
				"awaitPromise":  true,
				"returnByValue": true,
			},
		},
	}
	if diff := cmp.Diff(wantRequests, server.snapshotRequests()); diff != "" {
		t.Errorf("requests mismatch (-want +got):\n%s", diff)
	}
}

// TestClient_Evaluate_UndefinedLeavesOutUntouched verifies Evaluate preserves out when JavaScript returns undefined.
func TestClient_Evaluate_UndefinedLeavesOutUntouched(t *testing.T) {
	opts := fakeCDPOptions{
		staticResult: map[string]any{
			"result": map[string]any{},
		},
	}
	_, client := startFakeCDPClient(t, opts)
	out := 99

	err := client.Evaluate(context.Background(), "undefined", false, &out)

	if err != nil {
		t.Fatalf("Evaluate() unexpected error = %v", err)
	}
	if out != 99 {
		t.Errorf("Evaluate() out = %d, want 99", out)
	}
}

// TestClient_Evaluate_Exceptions verifies JavaScript exception formatting prefers description over text without wrapping as TransportError.
func TestClient_Evaluate_Exceptions(t *testing.T) {
	testCases := []struct {
		name          string
		expression    string
		staticResult  map[string]any
		wantErrSubstr string
	}{
		// Prefers ExceptionDetails.Exception.Description over Text and does not wrap as TransportError.
		{
			name:       "prefers exception description",
			expression: "missingVar",
			staticResult: map[string]any{
				"exceptionDetails": map[string]any{
					"text": "Uncaught",
					"exception": map[string]any{
						"description": "ReferenceError: missingVar",
					},
				},
			},
			wantErrSubstr: "ReferenceError: missingVar",
		},
		// Falls back to ExceptionDetails.Text when Exception.Description is absent.
		{
			name:       "falls back to exception text",
			expression: "{",
			staticResult: map[string]any{
				"exceptionDetails": map[string]any{
					"text": "SyntaxError: unexpected token",
				},
			},
			wantErrSubstr: "SyntaxError: unexpected token",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, client := startFakeCDPClient(t, fakeCDPOptions{staticResult: tc.staticResult})

			err := client.Evaluate(context.Background(), tc.expression, false, nil)

			assertNonTransportError(t, err, tc.wantErrSubstr)
		})
	}
}

// TestClient_Evaluate_DecodeMismatch verifies Evaluate returns a non-TransportError when out does not match the JSON value type.
func TestClient_Evaluate_DecodeMismatch(t *testing.T) {
	opts := fakeCDPOptions{
		staticResult: map[string]any{
			"result": map[string]any{
				"value": "not-an-int",
			},
		},
	}
	_, client := startFakeCDPClient(t, opts)
	out := 0

	err := client.Evaluate(context.Background(), "'x'", false, &out)

	assertNonTransportError(t, err, "failed to decode evaluation result")
	if out != 0 {
		t.Errorf("Evaluate() out = %d, want 0", out)
	}
}

// TestClient_Call_FrameFilteringAndOmittedResult verifies call skips noisy frames and leaves out unchanged when result is omitted.
func TestClient_Call_FrameFilteringAndOmittedResult(t *testing.T) {
	testCases := []struct {
		name       string
		opts       fakeCDPOptions
		expression string
		initOut    int
		wantOut    int
	}{
		// Leaves non-nil out unchanged without error when the CDP response omits the result field.
		{
			name:       "omitted CDP result leaves out untouched",
			opts:       fakeCDPOptions{omitResult: true},
			expression: "1",
			initOut:    99,
			wantOut:    99,
		},
		// Skips malformed JSON frames and unmatched-ID events before accepting the matching response.
		{
			name: "skips malformed and non-matching frames",
			opts: fakeCDPOptions{
				prependNoise: true,
				staticResult: map[string]any{
					"result": map[string]any{
						"value": 7,
					},
				},
			},
			expression: "3+4",
			initOut:    0,
			wantOut:    7,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, client := startFakeCDPClient(t, tc.opts)
			out := tc.initOut

			err := client.Evaluate(context.Background(), tc.expression, false, &out)

			if err != nil {
				t.Fatalf("Evaluate() unexpected error = %v", err)
			}
			if out != tc.wantOut {
				t.Errorf("Evaluate() out = %d, want %d", out, tc.wantOut)
			}
		})
	}
}

// TestClient_Call_NonObjectResult verifies call returns a non-TransportError unmarshal failure when result is not a JSON object.
func TestClient_Call_NonObjectResult(t *testing.T) {
	_, client := startFakeCDPClient(t, fakeCDPOptions{staticResult: "not-an-object"})
	out := 0

	err := client.Evaluate(context.Background(), "1", false, &out)

	assertNonTransportError(t, err, "failed to unmarshal CDP result for Runtime.evaluate")
	if out != 0 {
		t.Errorf("Evaluate() out = %d, want 0", out)
	}
}

// TestClient_Call_ProtocolError verifies CDP protocol errors surface with code and message as non-TransportError failures.
func TestClient_Call_ProtocolError(t *testing.T) {
	opts := fakeCDPOptions{
		errCode: -32000,
		errMsg:  "target closed",
	}
	_, client := startFakeCDPClient(t, opts)

	err := client.SetTimezoneOverride(context.Background(), "UTC")

	assertNonTransportError(t, err, "CDP command Emulation.setTimezoneOverride failed (-32000): target closed")
}

// TestClient_CapturePNGScreenshot_InvalidBase64 verifies CapturePNGScreenshot returns a non-TransportError on invalid base64 data.
func TestClient_CapturePNGScreenshot_InvalidBase64(t *testing.T) {
	opts := fakeCDPOptions{
		staticResult: map[string]any{
			"data": "!!!not-base64!!!",
		},
	}
	_, client := startFakeCDPClient(t, opts)

	_, err := client.CapturePNGScreenshot(context.Background(), ScreenshotOptions{})

	assertNonTransportError(t, err, "failed to decode screenshot PNG data")
}

// TestClient_SetEmulatedMedia_OmitsEmptyMedia verifies SetEmulatedMedia omits the media key when media is empty.
func TestClient_SetEmulatedMedia_OmitsEmptyMedia(t *testing.T) {
	server, client := startFakeCDPClient(t, fakeCDPOptions{})
	features := []EmulatedMediaFeature{
		{
			Name:  "prefers-color-scheme",
			Value: "dark",
		},
	}

	err := client.SetEmulatedMedia(context.Background(), "", features)

	if err != nil {
		t.Fatalf("SetEmulatedMedia() unexpected error = %v", err)
	}
	wantRequests := []recordedCDPRequest{
		{
			Method: "Emulation.setEmulatedMedia",
			Params: map[string]any{
				"features": []any{
					map[string]any{
						"name":  "prefers-color-scheme",
						"value": "dark",
					},
				},
			},
		},
	}
	if diff := cmp.Diff(wantRequests, server.snapshotRequests()); diff != "" {
		t.Errorf("requests mismatch (-want +got):\n%s", diff)
	}
}

// TestClient_Navigate_StopsOnRuntimeEnableError verifies Navigate stops before Page.navigate when Runtime.enable fails.
func TestClient_Navigate_StopsOnRuntimeEnableError(t *testing.T) {
	opts := fakeCDPOptions{
		errMethod: "Runtime.enable",
		errCode:   -32000,
		errMsg:    "runtime disabled",
	}
	server, client := startFakeCDPClient(t, opts)

	err := client.Navigate(context.Background(), "http://127.0.0.1/")

	assertNonTransportError(t, err, "runtime disabled")
	wantRequests := []recordedCDPRequest{
		{Method: "Page.enable"},
		{Method: "Runtime.enable"},
	}
	if diff := cmp.Diff(wantRequests, server.snapshotRequests()); diff != "" {
		t.Errorf("requests mismatch (-want +got):\n%s", diff)
	}
}

// TestClient_AddScriptToEvaluateOnNewDocument_StopsOnPageEnableError verifies AddScriptToEvaluateOnNewDocument stops when Page.enable fails.
func TestClient_AddScriptToEvaluateOnNewDocument_StopsOnPageEnableError(t *testing.T) {
	opts := fakeCDPOptions{
		errMethod: "Page.enable",
		errCode:   -32000,
		errMsg:    "page disabled",
	}
	server, client := startFakeCDPClient(t, opts)

	err := client.AddScriptToEvaluateOnNewDocument(context.Background(), "1;")

	assertNonTransportError(t, err, "page disabled")
	wantRequests := []recordedCDPRequest{
		{Method: "Page.enable"},
	}
	if diff := cmp.Diff(wantRequests, server.snapshotRequests()); diff != "" {
		t.Errorf("requests mismatch (-want +got):\n%s", diff)
	}
}

// TestClient_ContextCancelAndSubsequentReuse verifies pre-send/in-flight cancellation and race-free socket reuse.
func TestClient_ContextCancelAndSubsequentReuse(t *testing.T) {
	testCases := []struct {
		name             string
		preCancel        bool
		wantRequestCount int
	}{
		// Rejects a pre-canceled context before sending any WebSocket frame.
		{
			name:             "pre-canceled before send",
			preCancel:        true,
			wantRequestCount: 0,
		},
		// Interrupts a blocked Receive immediately when ctx is canceled in flight.
		{
			name:             "canceled while awaiting response",
			preCancel:        false,
			wantRequestCount: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, client, received := startBlockedCDPClient(t)
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			if tc.preCancel {
				cancel()
			} else {
				go func() {
					<-received
					cancel()
				}()
			}

			err := client.Evaluate(ctx, "1", false, nil)

			var transportErr *TransportError
			if !errors.As(err, &transportErr) {
				t.Errorf("Evaluate() error = %v, want *TransportError", err)
			}
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Evaluate() error = %v, want errors.Is(context.Canceled)", err)
			}
			if gotRequests := len(server.snapshotRequests()); gotRequests != tc.wantRequestCount {
				t.Errorf("recorded request count = %d, want %d", gotRequests, tc.wantRequestCount)
			}
		})
	}

	t.Run("cancel race does not poison subsequent calls", runCancelRaceReuseTest)
}

// TestClient_ContextDeadlineAndReset verifies socket deadline binding, expiration errors, and deadline clearing across calls.
func TestClient_ContextDeadlineAndReset(t *testing.T) {
	t.Run("future deadline succeeds and clears deadline for subsequent call", func(t *testing.T) {
		_, client := startFakeCDPClient(t, fakeCDPOptions{})
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(time.Minute))
		t.Cleanup(cancel)

		var first int
		err1 := client.Evaluate(ctx, "21 * 2", false, &first)

		if err1 != nil {
			t.Fatalf("first Evaluate() unexpected error = %v", err1)
		}
		if first != 42 {
			t.Errorf("first Evaluate() = %d, want 42", first)
		}

		var second int
		err2 := client.Evaluate(context.Background(), "21 * 2", false, &second)

		if err2 != nil {
			t.Fatalf("second Evaluate() unexpected error = %v", err2)
		}
		if second != 42 {
			t.Errorf("second Evaluate() = %d, want 42", second)
		}
	})

	t.Run("in-flight blocked call fails on deadline expiration", func(t *testing.T) {
		for range 5 {
			_, client, _ := startBlockedCDPClient(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			err := client.Evaluate(ctx, "1", false, nil)
			cancel()

			var transportErr *TransportError
			if !errors.As(err, &transportErr) {
				t.Fatalf("Evaluate() error = %v, want *TransportError", err)
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Evaluate() error = %v, want errors.Is(context.DeadlineExceeded)", err)
			}
		}
	})
}

// TestClient_CloseUnblocksInFlightCall verifies concurrent Close unblocks a waiting call without deadlocking and is idempotent.
func TestClient_CloseUnblocksInFlightCall(t *testing.T) {
	_, client, inFlight := startBlockedCDPClient(t)
	callErrCh := make(chan error, 1)

	go func() {
		callErrCh <- client.Evaluate(context.Background(), "1", false, nil)
	}()
	<-inFlight
	closeErr1 := client.Close()
	callErr := <-callErrCh
	closeErr2 := client.Close()

	if closeErr1 != nil {
		t.Errorf("first Close() unexpected error = %v", closeErr1)
	}
	if closeErr2 != nil {
		t.Errorf("second Close() unexpected error = %v", closeErr2)
	}
	var transportErr *TransportError
	if !errors.As(callErr, &transportErr) {
		t.Errorf("Evaluate() error = %v, want *TransportError", callErr)
	}
}

// TestClient_CloseUnblocksBlockedSend verifies Close unblocks an in-flight JSON.Send stalled on a full TCP buffer.
func TestClient_CloseUnblocksBlockedSend(t *testing.T) {
	wsURL, sendStarted := startStalledSendWebSocketServer(t)
	client, err := Dial(context.Background(), wsURL)
	if err != nil {
		t.Fatalf("Dial() unexpected error = %v", err)
	}
	closeInCleanup(t, client)

	callErrCh := make(chan error, 1)
	payload := strings.Repeat("A", 16*1024*1024)
	go func() {
		callErrCh <- client.Evaluate(context.Background(), payload, false, nil)
	}()

	<-sendStarted
	closeErr1 := client.Close()
	callErr := <-callErrCh
	closeErr2 := client.Close()

	if closeErr1 != nil {
		t.Errorf("first Close() unexpected error = %v", closeErr1)
	}
	if closeErr2 != nil {
		t.Errorf("second Close() unexpected error = %v", closeErr2)
	}
	var transportErr *TransportError
	if !errors.As(callErr, &transportErr) {
		t.Fatalf("Evaluate() error = %v, want *TransportError", callErr)
	}
	if !strings.Contains(callErr.Error(), "send CDP command") {
		t.Errorf("Evaluate() error = %v, want substring %q", callErr, "send CDP command")
	}
}

func assertNonTransportError(t *testing.T, err error, wantSubstr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q, got nil", wantSubstr)
	}
	if !strings.Contains(err.Error(), wantSubstr) {
		t.Errorf("error = %v, want substring %q", err, wantSubstr)
	}
	var transportErr *TransportError
	if errors.As(err, &transportErr) {
		t.Errorf("error = %v (%T), want non-TransportError", err, err)
	}
}

func runCancelRaceReuseTest(t *testing.T) {
	iterations := 40
	if testing.Short() {
		iterations = 10
	}
	gates := make(chan [2]chan struct{}, 1)
	opts := fakeCDPOptions{
		beforeReply: func(string) {
			select {
			case pair := <-gates:
				close(pair[0])
				<-pair[1]
			default:
			}
		},
	}
	_, client := startFakeCDPClient(t, opts)

	for range iterations {
		seen := make(chan struct{})
		release := make(chan struct{})
		gates <- [2]chan struct{}{seen, release}
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			<-seen
			close(release)
			cancel()
		}()
		if err := client.Evaluate(ctx, "1", false, nil); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("raced Evaluate() unexpected error = %v", err)
		}
	}

	var got int
	if err := client.Evaluate(context.Background(), "21 * 2", false, &got); err != nil {
		t.Fatalf("subsequent Evaluate() unexpected error = %v", err)
	}
	if got != 42 {
		t.Fatalf("subsequent Evaluate() = %d, want 42", got)
	}
}

func startBlockedCDPClient(t *testing.T) (*fakeCDPServer, *Client, <-chan struct{}) {
	t.Helper()
	received := make(chan struct{})
	release := make(chan struct{})
	t.Cleanup(func() {
		close(release)
	})
	var once sync.Once
	opts := fakeCDPOptions{
		beforeReply: func(string) {
			once.Do(func() {
				close(received)
			})
			<-release
		},
	}
	server, client := startFakeCDPClient(t, opts)
	return server, client, received
}

func setupDialFailure(t *testing.T, mode string) (context.Context, string) {
	t.Helper()
	if mode == "bad-url" {
		return context.Background(), "://bad-url"
	}
	if mode == "http-200" {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(srv.Close)
		return context.Background(), "ws" + strings.TrimPrefix(srv.URL, "http") + "/devtools/page/1"
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen() error = %v", err)
	}
	if mode == "closed-port" {
		if err := ln.Close(); err != nil {
			t.Fatalf("ln.Close() error = %v", err)
		}
		return context.Background(), "ws://" + ln.Addr().String() + "/devtools/page/1"
	}
	closeInCleanup(t, ln)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		closeInCleanup(t, conn)
		var buf [1]byte
		_, _ = conn.Read(buf[:])
		cancel()
	}()
	return ctx, "ws://" + ln.Addr().String() + "/devtools/page/1"
}

func startStalledSendWebSocketServer(t *testing.T) (string, <-chan struct{}) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen() error = %v", err)
	}
	sendStarted := make(chan struct{})
	done := make(chan struct{})
	t.Cleanup(func() {
		<-done
	})
	closeInCleanup(t, ln)

	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		closeInCleanup(t, conn)
		if tcpConn, ok := conn.(*net.TCPConn); ok {
			if err := tcpConn.SetReadBuffer(4096); err != nil {
				t.Errorf("SetReadBuffer() error = %v", err)
			}
		}
		if err := acceptWebSocketUpgrade(conn); err != nil {
			return
		}
		// Read one byte to prove JSON.Send acquired ws.wio.Lock() and started writing, then stop reading so the remaining payload fills the TCP buffer.
		var firstByte [1]byte
		if _, err := conn.Read(firstByte[:]); err == nil {
			close(sendStarted)
		}
	}()

	return "ws://" + ln.Addr().String() + "/devtools/page/1", sendStarted
}

func acceptWebSocketUpgrade(conn net.Conn) error {
	req, err := http.ReadRequest(bufio.NewReader(conn))
	if err != nil {
		return err
	}
	if err := req.Body.Close(); err != nil {
		return err
	}
	const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	sum := sha1.Sum([]byte(req.Header.Get("Sec-WebSocket-Key") + wsGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	_, err = io.WriteString(conn, resp)
	return err
}
