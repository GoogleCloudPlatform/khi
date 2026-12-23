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
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/net/websocket"
)

type recordedCDPRequest struct {
	Method string
	Params map[string]any
}

type fakeCDPOptions struct {
	staticResult       any
	omitResult         bool
	errMethod          string
	errCode            int
	errMsg             string
	prependNoise       bool
	closeAfterCaptures int
	wantPNG            []byte
	beforeReply        func(method string)
}

type fakeCDPServer struct {
	URL      string
	opts     fakeCDPOptions
	mu       sync.Mutex
	requests []recordedCDPRequest
	captures int
}

type failingReader struct{ err error }

// TestWaitForDevToolsURL verifies DevTools URL extraction from stderr across normal, long-line, EOF, and canceled inputs.
func TestWaitForDevToolsURL(t *testing.T) {
	wantURL := "ws://127.0.0.1:41234/devtools/browser/uuid-123"
	readErr := errors.New("stderr read failure")

	testCases := []struct {
		name      string
		stderr    string
		readErr   error
		canceled  bool
		wantURL   string
		wantError bool
		wantErrIs error
	}{
		// Extracts the DevTools WebSocket URL from standard multiline stderr output.
		{name: "extracts ws URL from stderr output", stderr: "some warning\n" + "DevTools listening on " + wantURL + "\n", wantURL: wantURL},
		// Extracts the DevTools WebSocket URL even when the final line lacks a trailing newline.
		{name: "extracts ws URL without trailing newline", stderr: "DevTools listening on " + wantURL, wantURL: wantURL},
		// Extracts the DevTools WebSocket URL after a stderr line exceeding bufio.Scanner's 64 KiB limit.
		{name: "extracts ws URL after line exceeding 64 KiB", stderr: strings.Repeat("w", 80*1024) + "\n" + "DevTools listening on " + wantURL + "\n", wantURL: wantURL},
		// Returns an error when stderr reaches EOF without printing a DevTools URL.
		{name: "returns error when stderr closes without URL", stderr: "fatal: failed to initialize sandbox\n", wantError: true},
		// Propagates non-EOF read errors from the stderr stream.
		{name: "propagates stderr reader error", readErr: readErr, wantError: true, wantErrIs: readErr},
		// Returns context.Canceled when ctx is canceled before Chrome prints a URL.
		{name: "returns error when context is canceled", canceled: true, wantError: true, wantErrIs: context.Canceled},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			var reader io.Reader = strings.NewReader(tc.stderr)
			if tc.readErr != nil {
				reader = failingReader{err: tc.readErr}
			} else if tc.canceled {
				pr, pw := io.Pipe()
				closeInCleanup(t, pw)
				closeInCleanup(t, pr)
				canceledCtx, cancel := context.WithCancel(ctx)
				cancel()
				ctx, reader = canceledCtx, pr
			}

			gotURL, err := waitForDevToolsURL(ctx, reader)

			if (err != nil) != tc.wantError || (tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs)) {
				t.Fatalf("waitForDevToolsURL() error = %v, wantError=%v wantErrIs=%v", err, tc.wantError, tc.wantErrIs)
			}
			if gotURL != tc.wantURL {
				t.Errorf("waitForDevToolsURL() = %q, want %q", gotURL, tc.wantURL)
			}
		})
	}
}

func TestResolvePageWebSocketURL(t *testing.T) {
	testCases := []struct {
		name         string
		browserWSURL string
		listBody     string
		wantWSURL    string
		wantError    bool
	}{
		{
			name:      "returns existing page target from /json/list",
			listBody:  `[{"id":"worker-1","type":"service_worker","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/worker/1"},{"id":"page-1","type":"page","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/page/1"}]`,
			wantWSURL: "ws://127.0.0.1:9222/devtools/page/1",
		},
		{
			name:      "returns error when /json/list has no page target",
			listBody:  `[{"id":"worker-1","type":"service_worker","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/worker/1"}]`,
			wantError: true,
		},
		{
			name:         "returns error for malformed browser DevTools URL",
			browserWSURL: "ws://invalid-without-slash",
			wantError:    true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/json/list" {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tc.listBody))
					return
				}
				http.NotFound(w, r)
			}))
			defer srv.Close()

			browserWSURL := tc.browserWSURL
			if browserWSURL == "" {
				browserWSURL = "ws" + strings.TrimPrefix(srv.URL, "http") + "/devtools/browser/123"
			}
			gotURL, err := resolvePageWebSocketURL(context.Background(), browserWSURL)
			if (err != nil) != tc.wantError {
				t.Fatalf("resolvePageWebSocketURL() error = %v, wantError %v", err, tc.wantError)
			}
			if gotURL != tc.wantWSURL {
				t.Errorf("resolvePageWebSocketURL() = %q, want %q", gotURL, tc.wantWSURL)
			}
		})
	}
}

func TestStartBrowser_InvalidChromeBinFailsFast(t *testing.T) {
	t.Setenv("CHROME_BIN", "/nonexistent/chrome-binary-for-test")
	_, err := StartBrowser(context.Background(), BrowserOptions{})
	if err == nil {
		t.Fatal("StartBrowser() expected error when CHROME_BIN does not exist, got nil")
	}
}

func TestBrowserClose_ClearsStateAndRemovesUserDataDir(t *testing.T) {
	profileDir, err := os.MkdirTemp("", "cdp-close-test-*")
	if err != nil {
		t.Fatalf("os.MkdirTemp() error = %v", err)
	}
	b := &Browser{
		pageWSURL:        "ws://127.0.0.1:9222/devtools/page/1",
		devToolsHostPort: "127.0.0.1:9222",
		userDataDir:      profileDir,
	}
	if err := b.Close(); err != nil {
		t.Fatalf("b.Close() unexpected error = %v", err)
	}
	if b.pageWSURL != "" || b.devToolsHostPort != "" || b.userDataDir != "" {
		t.Errorf("b.Close() left non-empty state: pageWSURL=%q host=%q dir=%q", b.pageWSURL, b.devToolsHostPort, b.userDataDir)
	}
	if _, statErr := os.Stat(profileDir); !os.IsNotExist(statErr) {
		t.Errorf("expected profileDir %q to be removed, stat err = %v", profileDir, statErr)
	}
	if _, err := b.DialPage(context.Background()); err == nil {
		t.Error("b.DialPage() after Close() expected error, got nil")
	}
	if _, err := b.Version(context.Background()); err == nil {
		t.Error("b.Version() after Close() expected error, got nil")
	}
}

func TestBuildChromeArgs(t *testing.T) {
	testCases := []struct {
		name     string
		opts     BrowserOptions
		wantSize string
		wantLast []string
	}{
		{
			name:     "defaults to 1600x900 without extra args",
			opts:     BrowserOptions{},
			wantSize: "--window-size=1600,900",
			wantLast: []string{"--user-data-dir=/tmp/profile", "about:blank"},
		},
		{
			name: "applies custom window size and appends extra args before about:blank",
			opts: BrowserOptions{
				WindowWidth:  1280,
				WindowHeight: 720,
				ExtraArgs:    []string{"--font-render-hinting=none", "--force-color-profile=srgb"},
			},
			wantSize: "--window-size=1280,720",
			wantLast: []string{
				"--user-data-dir=/tmp/profile",
				"--font-render-hinting=none",
				"--force-color-profile=srgb",
				"about:blank",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildChromeArgs("/tmp/profile", tc.opts)
			foundSize := false
			for _, arg := range got {
				if arg == tc.wantSize {
					foundSize = true
					break
				}
			}
			if !foundSize {
				t.Errorf("buildChromeArgs() missing %q in %v", tc.wantSize, got)
			}
			gotTail := got[len(got)-len(tc.wantLast):]
			if diff := cmp.Diff(tc.wantLast, gotTail); diff != "" {
				t.Errorf("buildChromeArgs() tail mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestExtractWebSocketHostPort(t *testing.T) {
	testCases := []struct {
		name      string
		wsURL     string
		want      string
		wantError bool
	}{
		{
			name:  "extracts host and port from full DevTools path",
			wsURL: "ws://127.0.0.1:9222/devtools/page/1",
			want:  "127.0.0.1:9222",
		},
		{
			name:      "rejects non-ws scheme",
			wsURL:     "http://127.0.0.1:9222/devtools/page/1",
			wantError: true,
		},
		{
			name:      "rejects empty host",
			wsURL:     "ws:///devtools/page/1",
			wantError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := extractWebSocketHostPort(tc.wsURL)
			if (err != nil) != tc.wantError {
				t.Fatalf("extractWebSocketHostPort(%q) error = %v, wantError %v", tc.wsURL, err, tc.wantError)
			}
			if got != tc.want {
				t.Errorf("extractWebSocketHostPort(%q) = %q, want %q", tc.wsURL, got, tc.want)
			}
		})
	}
}

func TestBrowserVersion(t *testing.T) {
	testCases := []struct {
		name      string
		body      string
		wsURL     string
		want      BrowserVersion
		wantError bool
	}{
		{
			name: "decodes version metadata from /json/version",
			body: `{"Browser":"HeadlessChrome/136.0.7103.92","Protocol-Version":"1.3","User-Agent":"Mozilla/5.0","V8-Version":"13.6.0"}`,
			want: BrowserVersion{
				Browser:         "HeadlessChrome/136.0.7103.92",
				ProtocolVersion: "1.3",
				UserAgent:       "Mozilla/5.0",
				V8Version:       "13.6.0",
			},
		},
		{
			name:      "returns error on malformed json",
			body:      `not-json`,
			wantError: true,
		},
		{
			name:      "returns error when browser has no DevTools host",
			wsURL:     "invalid",
			wantError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/json/version" {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tc.body))
					return
				}
				http.NotFound(w, r)
			}))
			defer srv.Close()

			wsURL := tc.wsURL
			if wsURL == "" {
				wsURL = "ws" + strings.TrimPrefix(srv.URL, "http") + "/devtools/page/1"
			}
			browser := NewBrowserFromPageWSURL(wsURL)
			got, err := browser.Version(context.Background())
			if (err != nil) != tc.wantError {
				t.Fatalf("browser.Version() error = %v, wantError %v", err, tc.wantError)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("browser.Version() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestClient_HighLevelMethodsAndTransportError verifies CDP wire payloads across high-level Client methods and transport errors after disconnect.
func TestClient_HighLevelMethodsAndTransportError(t *testing.T) {
	wantPNG := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	server := startFakeCDPServer(t, fakeCDPOptions{closeAfterCaptures: 2, wantPNG: wantPNG})
	browser := NewBrowserFromPageWSURL("ws" + strings.TrimPrefix(server.URL, "http"))
	defer browser.Close()

	client, err := browser.DialPage(context.Background())
	if err != nil {
		t.Fatalf("browser.DialPage() unexpected error = %v", err)
	}
	defer client.Close()

	ctx := context.Background()
	steps := []struct {
		name string
		run  func() error
	}{
		{name: "Navigate", run: func() error { return client.Navigate(ctx, "http://127.0.0.1:8080/render/timeline") }},
		{name: "SetViewportSize", run: func() error { return client.SetViewportSize(ctx, 1600, 480, 2) }},
		{name: "SetEmulatedMedia(with features)", run: func() error {
			return client.SetEmulatedMedia(ctx, "screen", []EmulatedMediaFeature{{Name: "prefers-reduced-motion", Value: "reduce"}})
		}},
		{name: "SetEmulatedMedia(without features)", run: func() error { return client.SetEmulatedMedia(ctx, "print", nil) }},
		{name: "SetTimezoneOverride", run: func() error { return client.SetTimezoneOverride(ctx, "UTC") }},
		{name: "SetLocaleOverride", run: func() error { return client.SetLocaleOverride(ctx, "en-US") }},
		{name: "AddScriptToEvaluateOnNewDocument", run: func() error { return client.AddScriptToEvaluateOnNewDocument(ctx, "window.__vrtInit = true;") }},
	}
	for _, step := range steps {
		if err := step.run(); err != nil {
			t.Fatalf("%s unexpected error = %v", step.name, err)
		}
	}

	var got int
	if err := client.Evaluate(ctx, "21 * 2", false, &got); err != nil || got != 42 {
		t.Fatalf("client.Evaluate() = (%d, %v), want (42, nil)", got, err)
	}

	for _, fullPage := range []bool{false, true} {
		gotPNG, err := client.CapturePNGScreenshot(ctx, ScreenshotOptions{FullPage: fullPage})
		if err != nil {
			t.Fatalf("client.CapturePNGScreenshot(fullPage=%v) unexpected error = %v", fullPage, err)
		}
		if diff := cmp.Diff(wantPNG, gotPNG); diff != "" {
			t.Errorf("client.CapturePNGScreenshot(fullPage=%v) mismatch (-want +got):\n%s", fullPage, diff)
		}
	}

	wantRequests := []recordedCDPRequest{
		{Method: "Page.enable"},
		{Method: "Runtime.enable"},
		{Method: "Page.navigate", Params: map[string]any{"url": "http://127.0.0.1:8080/render/timeline"}},
		{Method: "Emulation.setDeviceMetricsOverride", Params: map[string]any{"width": float64(1600), "height": float64(480), "deviceScaleFactor": float64(2), "mobile": false}},
		{Method: "Emulation.setEmulatedMedia", Params: map[string]any{"media": "screen", "features": []any{map[string]any{"name": "prefers-reduced-motion", "value": "reduce"}}}},
		{Method: "Emulation.setEmulatedMedia", Params: map[string]any{"media": "print"}},
		{Method: "Emulation.setTimezoneOverride", Params: map[string]any{"timezoneId": "UTC"}},
		{Method: "Emulation.setLocaleOverride", Params: map[string]any{"locale": "en-US"}},
		{Method: "Page.enable"},
		{Method: "Page.addScriptToEvaluateOnNewDocument", Params: map[string]any{"source": "window.__vrtInit = true;"}},
		{Method: "Runtime.evaluate", Params: map[string]any{"expression": "21 * 2", "returnByValue": true, "awaitPromise": false}},
		{Method: "Page.captureScreenshot", Params: map[string]any{"format": "png"}},
		{Method: "Page.captureScreenshot", Params: map[string]any{"format": "png", "captureBeyondViewport": true}},
	}
	if diff := cmp.Diff(wantRequests, server.snapshotRequests()); diff != "" {
		t.Errorf("dispatched requests mismatch (-want +got):\n%s", diff)
	}

	// Subsequent call after server closed the WebSocket must return a TransportError.
	err = client.Evaluate(ctx, "1 + 1", false, &got)
	var transportErr *TransportError
	if !errors.As(err, &transportErr) {
		t.Errorf("client.Evaluate() after disconnect error = %v, want *TransportError", err)
	}
}

// TestFindChromeBinary verifies CHROME_BIN precedence and PATH candidate fallback.
func TestFindChromeBinary(t *testing.T) {
	testCases := []struct {
		name, chromeBin, pathBin, wantBin string
		wantError                         bool
		wantErrIs                         error
	}{
		// Resolves an existing executable specified via CHROME_BIN.
		{name: "returns CHROME_BIN when executable exists", chromeBin: "custom-chrome", wantBin: "custom-chrome"},
		// Fails fast with exec.ErrNotFound when CHROME_BIN is set to a nonexistent path even if PATH has Chrome.
		{name: "returns ErrNotFound when CHROME_BIN is missing", chromeBin: "missing-chrome", pathBin: "google-chrome", wantError: true, wantErrIs: exec.ErrNotFound},
		// Falls back to PATH candidates when CHROME_BIN is empty.
		{name: "falls back to chromium on PATH", pathBin: "chromium", wantBin: "chromium"},
		// Returns an error when CHROME_BIN is unset and no candidate exists on PATH.
		{name: "returns error when no binary is found", wantError: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			binDir, chromeEnv := t.TempDir(), ""
			if tc.pathBin != "" {
				writeTestExecutable(t, filepath.Join(binDir, tc.pathBin), "#!/bin/sh\n")
			}
			if tc.chromeBin != "" {
				chromeEnv = filepath.Join(binDir, tc.chromeBin)
				if tc.wantBin != "" {
					writeTestExecutable(t, chromeEnv, "#!/bin/sh\n")
				}
			}
			t.Setenv("CHROME_BIN", chromeEnv)
			t.Setenv("PATH", binDir)

			gotPath, err := FindChromeBinary()

			if (err != nil) != tc.wantError || (tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs)) {
				t.Fatalf("FindChromeBinary() error = %v, wantError=%v wantErrIs=%v", err, tc.wantError, tc.wantErrIs)
			}
			if tc.wantBin != "" && gotPath != filepath.Join(binDir, tc.wantBin) {
				t.Errorf("FindChromeBinary() = %q, want %q", gotPath, filepath.Join(binDir, tc.wantBin))
			}
		})
	}
}

// TestStartBrowser_SuccessAndClose verifies full browser startup, Version lookup, and Close unblocking despite a stderr-holding grandchild.
func TestStartBrowser_SuccessAndClose(t *testing.T) {
	wantVersion := BrowserVersion{Browser: "HeadlessChrome/136.0.7103.92", ProtocolVersion: "1.3", UserAgent: "Mozilla/5.0", V8Version: "13.6.0"}
	mux := http.NewServeMux()
	mux.HandleFunc("/json/list", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"p1","type":"page","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/page/p1"}]`))
	})
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"Browser":"HeadlessChrome/136.0.7103.92","Protocol-Version":"1.3","User-Agent":"Mozilla/5.0","V8-Version":"13.6.0"}`))
	})
	httpSrv := httptest.NewServer(mux)
	t.Cleanup(httpSrv.Close)
	tmpDir := t.TempDir()
	pidPath := filepath.Join(tmpDir, "grandchild.pid")
	t.Cleanup(func() {
		data, err := os.ReadFile(pidPath)
		if err != nil {
			return
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			return
		}
		proc, err := os.FindProcess(pid)
		if err != nil {
			return
		}
		if killErr := proc.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			t.Errorf("failed to kill grandchild process %d: %v", pid, killErr)
		}
	})
	scriptPath := filepath.Join(tmpDir, "fake-chrome")
	scriptBody := fmt.Sprintf(`#!/bin/sh
sleep 10 &
echo "$!" > '%s'
echo "DevTools listening on ws%s/devtools/browser/test" >&2
exec sleep 30
`, pidPath, strings.TrimPrefix(httpSrv.URL, "http"))
	writeTestExecutable(t, scriptPath, scriptBody)
	t.Setenv("CHROME_BIN", scriptPath)

	browser, err := StartBrowser(context.Background(), BrowserOptions{})
	if err != nil {
		t.Fatalf("StartBrowser() unexpected error = %v", err)
	}
	profileDir := browser.userDataDir
	gotVersion, verErr := browser.Version(context.Background())
	closeErr1, closeErr2 := browser.Close(), browser.Close()

	if verErr != nil || closeErr1 != nil || closeErr2 != nil {
		t.Errorf("Version/Close errors = (%v, %v, %v), want all nil", verErr, closeErr1, closeErr2)
	}
	if diff := cmp.Diff(wantVersion, gotVersion); diff != "" {
		t.Errorf("browser.Version() mismatch (-want +got):\n%s", diff)
	}
	if _, statErr := os.Stat(profileDir); !os.IsNotExist(statErr) {
		t.Errorf("expected profileDir %q to be removed, stat err = %v", profileDir, statErr)
	}
}

// TestStartBrowser_FailureCleansUpResources verifies pre-cancel fast fail and profile directory cleanup across startup failures.
func TestStartBrowser_FailureCleansUpResources(t *testing.T) {
	testCases := []struct {
		name, mode string
		wantErrIs  error
	}{
		// Skips spawning Chrome when the startup context is already canceled.
		{name: "pre-canceled context does not spawn Chrome", mode: "pre-cancel", wantErrIs: context.Canceled},
		// Removes the temporary profile directory when Chrome exits before printing a DevTools URL.
		{name: "chrome exits early without DevTools URL", mode: "early-exit"},
		// Kills Chrome and removes its profile directory when ctx is canceled during /json/list after launch.
		{name: "post-launch cancellation cleans up Chrome", mode: "cancel-after-launch", wantErrIs: context.Canceled},
		// Kills Chrome and removes its profile directory when /json/list returns an HTTP error status.
		{name: "HTTP error on /json/list cleans up Chrome", mode: "http-error"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, markerPath, dirFile := setupFailureChrome(t, tc.mode)

			browser, err := StartBrowser(ctx, BrowserOptions{})

			if err == nil {
				t.Fatalf("StartBrowser() expected error, got nil (close=%v)", browser.Close())
			}
			if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
				t.Errorf("StartBrowser() error = %v, want errors.Is(%v)", err, tc.wantErrIs)
			}
			if markerPath != "" {
				if _, statErr := os.Stat(markerPath); !os.IsNotExist(statErr) {
					t.Errorf("expected Chrome not to be spawned, marker %q stat err = %v", markerPath, statErr)
				}
				return
			}
			data, readErr := os.ReadFile(dirFile)
			if readErr != nil || len(data) == 0 {
				t.Fatalf("expected recorded user-data-dir in %q, got (%q, %v)", dirFile, string(data), readErr)
			}
			if _, statErr := os.Stat(string(data)); !os.IsNotExist(statErr) {
				t.Errorf("expected userDataDir %q to be removed, stat err = %v", string(data), statErr)
			}
		})
	}
}

// TestDevToolsEndpoints_ErrorHandling verifies HTTP status validation, URL validation clauses, and empty target filtering.
func TestDevToolsEndpoints_ErrorHandling(t *testing.T) {
	validPageBody := `[{"id":"p1","type":"page","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/page/p1"}]`
	defaultBrowserURL := func(hostPort string) string { return "ws://" + hostPort + "/devtools/browser/1" }

	testCases := []struct {
		name, body, wantURL, wantErrSubstr string
		buildWSURL                         func(srvHostPort string) string
		status, wantReqs                   int
		version                            bool
	}{
		// Rejects non-ws:// browser DevTools URLs without querying the HTTP endpoint.
		{name: "resolvePageWebSocketURL rejects non-ws scheme", buildWSURL: func(hp string) string { return "http://" + hp + "/devtools/browser/1" }, status: http.StatusOK, body: validPageBody, wantErrSubstr: "invalid browser DevTools URL"},
		// Rejects ws:// browser DevTools URLs without a path separator against a live HTTP 200 endpoint.
		{name: "resolvePageWebSocketURL rejects missing path", buildWSURL: func(hp string) string { return "ws://" + hp }, status: http.StatusOK, body: validPageBody, wantErrSubstr: "invalid browser DevTools URL"},
		// Rejects ws:// browser DevTools URLs with an empty host without querying the HTTP endpoint.
		{name: "resolvePageWebSocketURL rejects empty host", buildWSURL: func(string) string { return "ws:///devtools/browser/1" }, status: http.StatusOK, body: validPageBody, wantErrSubstr: "invalid browser DevTools URL"},
		// Returns an error when /json/list responds with a non-200 HTTP status.
		{name: "resolvePageWebSocketURL rejects non-200 status", buildWSURL: defaultBrowserURL, status: http.StatusInternalServerError, body: `[]`, wantErrSubstr: "unexpected HTTP status 500", wantReqs: 1},
		// Returns an error when /json/list responds with malformed JSON.
		{name: "resolvePageWebSocketURL rejects malformed JSON", buildWSURL: defaultBrowserURL, status: http.StatusOK, body: `not-json`, wantErrSubstr: "failed to decode CDP JSON", wantReqs: 1},
		// Skips page targets with empty webSocketDebuggerUrl and returns the next valid page target.
		{name: "resolvePageWebSocketURL skips page with empty debugger URL", buildWSURL: defaultBrowserURL, status: http.StatusOK, body: `[{"id":"empty","type":"page","webSocketDebuggerUrl":""},{"id":"valid","type":"page","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/page/valid"}]`, wantURL: "ws://127.0.0.1:9222/devtools/page/valid", wantReqs: 1},
		// Returns an error when /json/version responds with a non-200 HTTP status.
		{name: "Browser.Version rejects non-200 status", buildWSURL: defaultBrowserURL, status: http.StatusBadGateway, body: `{}`, version: true, wantErrSubstr: "unexpected HTTP status 502", wantReqs: 1},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var reqCount atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reqCount.Add(1)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(srv.Close)
			wsURL := tc.buildWSURL(strings.TrimPrefix(srv.URL, "http://"))

			gotURL, err := "", error(nil)
			if tc.version {
				_, err = NewBrowserFromPageWSURL(wsURL).Version(context.Background())
			} else {
				gotURL, err = resolvePageWebSocketURL(context.Background(), wsURL)
			}

			if (err != nil) != (tc.wantErrSubstr != "") || (tc.wantErrSubstr != "" && !strings.Contains(err.Error(), tc.wantErrSubstr)) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErrSubstr)
			}
			if gotURL != tc.wantURL || int(reqCount.Load()) != tc.wantReqs {
				t.Errorf("got (%q, reqs=%d), want (%q, reqs=%d)", gotURL, reqCount.Load(), tc.wantURL, tc.wantReqs)
			}
		})
	}
}

func (r failingReader) Read(_ []byte) (int, error) { return 0, r.err }

func setupFailureChrome(t *testing.T, mode string) (context.Context, string, string) {
	t.Helper()
	tmpDir := t.TempDir()
	markerPath, dirFile := "", filepath.Join(tmpDir, "user-data-dir.txt")
	recordArgs := fmt.Sprintf(`for arg in "$@"; do
  case "$arg" in
    --user-data-dir=*) printf '%%s' "${arg#--user-data-dir=}" > '%s' ;;
  esac
done
`, dirFile)
	scriptBody, ctx := "#!/bin/sh\n"+recordArgs+"exec sleep 30\n", context.Background()
	switch mode {
	case "pre-cancel":
		markerPath, dirFile = filepath.Join(tmpDir, "spawned"), ""
		scriptBody = fmt.Sprintf(`#!/bin/sh
touch %q
`, markerPath)
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		ctx = cctx
	case "early-exit":
		scriptBody = "#!/bin/sh\n" + recordArgs + "exit 1\n"
	case "cancel-after-launch":
		cctx, cancel := context.WithCancel(ctx)
		t.Cleanup(cancel)
		ctx = cctx
		srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			cancel()
			<-r.Context().Done()
		}))
		t.Cleanup(srv.Close)
		scriptBody = fmt.Sprintf(`#!/bin/sh
%secho "DevTools listening on ws%s/devtools/browser/test" >&2
exec sleep 30
`, recordArgs, strings.TrimPrefix(srv.URL, "http"))
	case "http-error":
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) }))
		t.Cleanup(srv.Close)
		scriptBody = fmt.Sprintf(`#!/bin/sh
%secho "DevTools listening on ws%s/devtools/browser/test" >&2
exec sleep 30
`, recordArgs, strings.TrimPrefix(srv.URL, "http"))
	}
	scriptPath := filepath.Join(tmpDir, "fake-chrome")
	writeTestExecutable(t, scriptPath, scriptBody)
	t.Setenv("CHROME_BIN", scriptPath)
	return ctx, markerPath, dirFile
}

func startFakeCDPServer(t *testing.T, opts fakeCDPOptions) *fakeCDPServer {
	t.Helper()
	server := &fakeCDPServer{opts: opts}
	httpSrv := httptest.NewServer(websocket.Handler(server.handleConn))
	t.Cleanup(httpSrv.Close)
	server.URL = httpSrv.URL
	return server
}

func (s *fakeCDPServer) handleConn(ws *websocket.Conn) {
	for {
		var raw string
		var req request
		if websocket.Message.Receive(ws, &raw) != nil || json.Unmarshal([]byte(raw), &req) != nil {
			return
		}
		s.mu.Lock()
		s.requests = append(s.requests, recordedCDPRequest{Method: req.Method, Params: req.Params})
		s.mu.Unlock()
		if !s.respondTo(ws, req) {
			return
		}
	}
}

func (s *fakeCDPServer) respondTo(ws *websocket.Conn, req request) bool {
	if s.opts.beforeReply != nil {
		s.opts.beforeReply(req.Method)
	}
	if s.shouldReturnError(req.Method) {
		return sendWSFrames(ws, map[string]any{"id": req.ID, "error": map[string]any{"code": s.opts.errCode, "message": s.opts.errMsg}})
	}
	if s.opts.prependNoise && !sendWSFrames(ws, "not-json", map[string]any{"id": req.ID + 99, "result": map[string]any{}}) {
		return false
	}
	payload := map[string]any{"id": req.ID}
	if !s.opts.omitResult {
		res := s.opts.staticResult
		if res == nil {
			res = defaultCDPResult(req.Method, s.opts.wantPNG)
		}
		payload["result"] = res
	}
	if !sendWSFrames(ws, payload) {
		return false
	}
	if s.opts.closeAfterCaptures > 0 && req.Method == "Page.captureScreenshot" {
		s.captures++
		if s.captures >= s.opts.closeAfterCaptures {
			if err := ws.Close(); err != nil {
				return false
			}
			return false
		}
	}
	return true
}

func (s *fakeCDPServer) shouldReturnError(method string) bool {
	return s.opts.errMsg != "" && (s.opts.errMethod == "" || method == s.opts.errMethod)
}

func (s *fakeCDPServer) snapshotRequests() []recordedCDPRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedCDPRequest(nil), s.requests...)
}

func sendWSFrames(ws *websocket.Conn, msgs ...any) bool {
	for _, msg := range msgs {
		encoded, err := json.Marshal(msg)
		if err != nil || websocket.Message.Send(ws, string(encoded)) != nil {
			return false
		}
	}
	return true
}

func defaultCDPResult(method string, wantPNG []byte) any {
	if method == "Page.captureScreenshot" {
		return map[string]any{"data": base64.StdEncoding.EncodeToString(wantPNG)}
	}
	if res, ok := map[string]any{"Page.navigate": map[string]any{"frameId": "f1"}, "Runtime.evaluate": map[string]any{"result": map[string]any{"value": 42}}}[method]; ok {
		return res
	}
	return map[string]any{}
}

func startFakeCDPClient(t *testing.T, opts fakeCDPOptions) (*fakeCDPServer, *Client) {
	t.Helper()
	server := startFakeCDPServer(t, opts)
	client, err := Dial(context.Background(), "ws"+strings.TrimPrefix(server.URL, "http"))
	if err != nil {
		t.Fatalf("Dial(%q) unexpected error = %v", server.URL, err)
	}
	closeInCleanup(t, client)
	return server, client
}

func writeTestExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("os.WriteFile(%q) error = %v", path, err)
	}
}

func closeInCleanup(t *testing.T, closer io.Closer) {
	t.Helper()
	t.Cleanup(func() {
		if err := closer.Close(); err != nil && !errors.Is(err, os.ErrClosed) && !errors.Is(err, net.ErrClosed) {
			t.Errorf("cleanup Close() error = %v", err)
		}
	})
}
