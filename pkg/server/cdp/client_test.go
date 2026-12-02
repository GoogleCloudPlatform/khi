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

	if gotMsg, gotUnwrapped := err.Error(), err.Unwrap(); gotMsg != "wrapped: socket broken" || !errors.Is(gotUnwrapped, sentinel) {
		t.Errorf("TransportError = (%q, %v), want (%q, %v)", gotMsg, gotUnwrapped, "wrapped: socket broken", sentinel)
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
		{name: "invalid WebSocket URL", mode: "bad-url", wantErrSubstr: "failed to create websocket config"},
		// Fails TCP dial against an already closed listener address.
		{name: "unreachable TCP port", mode: "closed-port", wantErrSubstr: "failed to dial CDP tcp endpoint"},
		// Fails WebSocket handshake when the server replies with HTTP 200 instead of 101.
		{name: "non-101 HTTP response", mode: "http-200", wantErrSubstr: "establish CDP websocket client"},
		// Unblocks a stalled WebSocket handshake after receiving the upgrade request when ctx is canceled.
		{name: "canceled context unblocks stalled handshake", mode: "stalled", wantErrSubstr: "establish CDP websocket client", wantErrIs: context.Canceled},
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

// TestClient_EvaluateAndProtocolErrors verifies Evaluate edge cases, protocol/decode errors, and frame filtering.
func TestClient_EvaluateAndProtocolErrors(t *testing.T) {
	testCases := []struct {
		name          string
		opts          fakeCDPOptions
		act           func(ctx context.Context, client *Client) (int, error)
		wantOut       int
		wantErrSubstr string
		wantRequests  []recordedCDPRequest
	}{
		// Sends awaitPromise=true and succeeds when out is nil.
		{name: "Evaluate with awaitPromise and nil out", act: func(ctx context.Context, c *Client) (int, error) {
			return 0, c.Evaluate(ctx, "Promise.resolve()", true, nil)
		}, wantRequests: []recordedCDPRequest{{Method: "Runtime.evaluate", Params: map[string]any{"expression": "Promise.resolve()", "awaitPromise": true, "returnByValue": true}}}},
		// Leaves out unchanged without error when JavaScript evaluates to undefined (empty value).
		{name: "Evaluate undefined leaves out untouched", opts: fakeCDPOptions{staticResult: map[string]any{"result": map[string]any{}}}, act: evalIntCall("undefined", 99), wantOut: 99},
		// Leaves non-nil out unchanged without error when the CDP response omits the result field.
		{name: "omitted CDP result leaves out untouched", opts: fakeCDPOptions{omitResult: true}, act: evalIntCall("1", 99), wantOut: 99},
		// Returns an unmarshal error (non-TransportError) when the CDP result field is not a JSON object.
		{name: "non-object CDP result returns unmarshal error", opts: fakeCDPOptions{staticResult: "not-an-object"}, act: evalIntCall("1", 0), wantErrSubstr: "failed to unmarshal CDP result for Runtime.evaluate"},
		// Prefers ExceptionDetails.Exception.Description over Text and does not wrap as TransportError.
		{name: "Evaluate exception prefers description", opts: fakeCDPOptions{staticResult: map[string]any{"exceptionDetails": map[string]any{"text": "Uncaught", "exception": map[string]any{"description": "ReferenceError: missingVar"}}}}, act: func(ctx context.Context, c *Client) (int, error) { return 0, c.Evaluate(ctx, "missingVar", false, nil) }, wantErrSubstr: "ReferenceError: missingVar"},
		// Falls back to ExceptionDetails.Text when Exception.Description is absent.
		{name: "Evaluate exception falls back to text", opts: fakeCDPOptions{staticResult: map[string]any{"exceptionDetails": map[string]any{"text": "SyntaxError: unexpected token"}}}, act: func(ctx context.Context, c *Client) (int, error) { return 0, c.Evaluate(ctx, "{", false, nil) }, wantErrSubstr: "SyntaxError: unexpected token"},
		// Returns a decode error (non-TransportError) when out type mismatches the JSON value.
		{name: "Evaluate decode mismatch", opts: fakeCDPOptions{staticResult: map[string]any{"result": map[string]any{"value": "not-an-int"}}}, act: evalIntCall("'x'", 0), wantErrSubstr: "failed to decode evaluation result"},
		// Skips malformed JSON frames and unmatched-ID events before accepting the matching response.
		{name: "call skips malformed and non-matching frames", opts: fakeCDPOptions{prependNoise: true, staticResult: map[string]any{"result": map[string]any{"value": 7}}}, act: evalIntCall("3+4", 0), wantOut: 7},
		// Surfaces CDP protocol errors as non-TransportError failures.
		{name: "CDP protocol error", opts: fakeCDPOptions{errCode: -32000, errMsg: "target closed"}, act: func(ctx context.Context, c *Client) (int, error) { return 0, c.SetTimezoneOverride(ctx, "UTC") }, wantErrSubstr: "CDP command Emulation.setTimezoneOverride failed (-32000): target closed"},
		// Returns a decode error when screenshot response contains invalid base64.
		{name: "CapturePNGScreenshot invalid base64", opts: fakeCDPOptions{staticResult: map[string]any{"data": "!!!not-base64!!!"}}, act: func(ctx context.Context, c *Client) (int, error) {
			_, err := c.CapturePNGScreenshot(ctx, ScreenshotOptions{})
			return 0, err
		}, wantErrSubstr: "failed to decode screenshot PNG data"},
		// Omits the media key from Emulation.setEmulatedMedia when media is empty.
		{name: "SetEmulatedMedia omits empty media", act: func(ctx context.Context, c *Client) (int, error) {
			return 0, c.SetEmulatedMedia(ctx, "", []EmulatedMediaFeature{{Name: "prefers-color-scheme", Value: "dark"}})
		}, wantRequests: []recordedCDPRequest{{Method: "Emulation.setEmulatedMedia", Params: map[string]any{"features": []any{map[string]any{"name": "prefers-color-scheme", "value": "dark"}}}}}},
		// Stops Navigate immediately when Runtime.enable returns a CDP error.
		{name: "Navigate stops on Runtime.enable error", opts: fakeCDPOptions{errMethod: "Runtime.enable", errCode: -32000, errMsg: "runtime disabled"}, act: func(ctx context.Context, c *Client) (int, error) { return 0, c.Navigate(ctx, "http://127.0.0.1/") }, wantErrSubstr: "runtime disabled", wantRequests: []recordedCDPRequest{{Method: "Page.enable"}, {Method: "Runtime.enable"}}},
		// Stops AddScriptToEvaluateOnNewDocument immediately when Page.enable returns a CDP error.
		{name: "AddScriptToEvaluateOnNewDocument stops on Page.enable error", opts: fakeCDPOptions{errMethod: "Page.enable", errCode: -32000, errMsg: "page disabled"}, act: func(ctx context.Context, c *Client) (int, error) {
			return 0, c.AddScriptToEvaluateOnNewDocument(ctx, "1;")
		}, wantErrSubstr: "page disabled", wantRequests: []recordedCDPRequest{{Method: "Page.enable"}}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, client := startFakeCDPClient(t, tc.opts)

			gotOut, err := tc.act(context.Background(), client)

			if (err != nil) != (tc.wantErrSubstr != "") || (tc.wantErrSubstr != "" && !strings.Contains(err.Error(), tc.wantErrSubstr)) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErrSubstr)
			}
			var transportErr *TransportError
			if errors.As(err, &transportErr) || gotOut != tc.wantOut {
				t.Errorf("gotOut=%d want %d, isTransport=%v want false (err=%v)", gotOut, tc.wantOut, errors.As(err, &transportErr), err)
			}
			if diff := cmp.Diff(tc.wantRequests, server.snapshotRequests()); tc.wantRequests != nil && diff != "" {
				t.Errorf("requests mismatch (-want +got):\n%s", diff)
			}
		})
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
		{name: "pre-canceled before send", preCancel: true, wantRequestCount: 0},
		// Interrupts a blocked Receive immediately when ctx is canceled in flight.
		{name: "canceled while awaiting response", preCancel: false, wantRequestCount: 1},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, client, received := startBlockedCDPClient(t)
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			if tc.preCancel {
				cancel()
			} else {
				go func() { <-received; cancel() }()
			}

			err := client.Evaluate(ctx, "1", false, nil)

			var transportErr *TransportError
			if !errors.As(err, &transportErr) || !errors.Is(err, context.Canceled) || len(server.snapshotRequests()) != tc.wantRequestCount {
				t.Errorf("Evaluate() err=%v reqs=%d, want *TransportError(Canceled) reqs=%d", err, len(server.snapshotRequests()), tc.wantRequestCount)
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

		var first, second int
		err1 := client.Evaluate(ctx, "21 * 2", false, &first)
		err2 := client.Evaluate(context.Background(), "21 * 2", false, &second)

		if err1 != nil || err2 != nil || first != 42 || second != 42 {
			t.Errorf("Evaluate() = ((%d, %v), (%d, %v)), want ((42, nil), (42, nil))", first, err1, second, err2)
		}
	})

	t.Run("in-flight blocked call fails on deadline expiration", func(t *testing.T) {
		for range 5 {
			_, client, _ := startBlockedCDPClient(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			err := client.Evaluate(ctx, "1", false, nil)
			cancel()

			var transportErr *TransportError
			if !errors.As(err, &transportErr) || !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Evaluate() err = %v, want *TransportError wrapping context.DeadlineExceeded", err)
			}
		}
	})
}

// TestClient_CloseUnblocksInFlightCall verifies concurrent Close unblocks a waiting call without deadlocking and is idempotent.
func TestClient_CloseUnblocksInFlightCall(t *testing.T) {
	_, client, inFlight := startBlockedCDPClient(t)
	callErrCh := make(chan error, 1)

	go func() { callErrCh <- client.Evaluate(context.Background(), "1", false, nil) }()
	<-inFlight
	closeErr1, callErr, closeErr2 := client.Close(), <-callErrCh, client.Close()

	var transportErr *TransportError
	if closeErr1 != nil || closeErr2 != nil || !errors.As(callErr, &transportErr) {
		t.Errorf("Close/Evaluate = (%v, %v, %v), want (nil, nil, *TransportError)", closeErr1, closeErr2, callErr)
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
	go func() { callErrCh <- client.Evaluate(context.Background(), payload, false, nil) }()

	<-sendStarted
	closeErr1, callErr, closeErr2 := client.Close(), <-callErrCh, client.Close()

	var transportErr *TransportError
	if closeErr1 != nil || closeErr2 != nil || !errors.As(callErr, &transportErr) || !strings.Contains(callErr.Error(), "send CDP command") {
		t.Errorf("Close/Evaluate = (%v, %v, %v), want (nil, nil, *TransportError during send)", closeErr1, closeErr2, callErr)
	}
}

func runCancelRaceReuseTest(t *testing.T) {
	iterations := 40
	if testing.Short() {
		iterations = 10
	}
	gates := make(chan [2]chan struct{}, 1)
	_, client := startFakeCDPClient(t, fakeCDPOptions{beforeReply: func(string) {
		select {
		case pair := <-gates:
			close(pair[0])
			<-pair[1]
		default:
		}
	}})

	for i := 0; i < iterations; i++ {
		seen, release := make(chan struct{}), make(chan struct{})
		gates <- [2]chan struct{}{seen, release}
		ctx, cancel := context.WithCancel(context.Background())
		go func() { <-seen; close(release); cancel() }()
		if err := client.Evaluate(ctx, "1", false, nil); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("raced Evaluate() unexpected error = %v", err)
		}
	}

	var got int
	if err := client.Evaluate(context.Background(), "21 * 2", false, &got); err != nil || got != 42 {
		t.Fatalf("subsequent Evaluate() = (%d, %v), want (42, nil)", got, err)
	}
}

func evalIntCall(expr string, init int) func(context.Context, *Client) (int, error) {
	return func(ctx context.Context, c *Client) (int, error) {
		out := init
		err := c.Evaluate(ctx, expr, false, &out)
		return out, err
	}
}

func startBlockedCDPClient(t *testing.T) (*fakeCDPServer, *Client, <-chan struct{}) {
	t.Helper()
	received, release := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(release) })
	var once sync.Once
	server, client := startFakeCDPClient(t, fakeCDPOptions{beforeReply: func(string) { once.Do(func() { close(received) }); <-release }})
	return server, client, received
}

func setupDialFailure(t *testing.T, mode string) (context.Context, string) {
	t.Helper()
	if mode == "bad-url" {
		return context.Background(), "://bad-url"
	}
	if mode == "http-200" {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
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
		if conn, err := ln.Accept(); err == nil {
			closeInCleanup(t, conn)
			var buf [1]byte
			_, _ = conn.Read(buf[:])
			cancel()
		}
	}()
	return ctx, "ws://" + ln.Addr().String() + "/devtools/page/1"
}

func startStalledSendWebSocketServer(t *testing.T) (string, <-chan struct{}) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen() error = %v", err)
	}
	sendStarted, done := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { <-done })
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
