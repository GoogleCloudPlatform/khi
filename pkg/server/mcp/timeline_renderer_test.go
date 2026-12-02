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

package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/net/websocket"

	"github.com/GoogleCloudPlatform/khi/pkg/server/cdp"
)

type mockCDPRequest struct {
	ID     int            `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}

type recordedViewport struct {
	Width             float64
	Height            float64
	DeviceScaleFactor float64
}

// fakeBridgePollStep defines one scripted outcome for a bridge readiness poll.
//
// Evaluates disconnect first, then protocolErrCode/protocolErrMessage, and finally ready.
type fakeBridgePollStep struct {
	ready              bool
	protocolErrCode    int
	protocolErrMessage string
	disconnect         bool
}

// fakeApplyStep defines one scripted outcome for an applyAndMeasure evaluation.
//
// Evaluates disconnect first, then exceptionText, and finally measure.
type fakeApplyStep struct {
	measure       timelineMeasurePayload
	exceptionText string
	disconnect    bool
}

// fakeTimelineCDPConfig configures scripted step queues for fakeTimelineCDPServer.
//
// Once bridgePolls is exhausted, readiness checks default to ready=true; once applySteps is exhausted, extra applyAndMeasure calls fail the test.
type fakeTimelineCDPConfig struct {
	bridgePolls      []fakeBridgePollStep
	bridgeNeverReady bool
	applySteps       []fakeApplyStep
	screenshotPNG    []byte
}

type fakeCDPSessionSnapshot struct {
	NavigatedURLs        []string
	BridgePollCount      int
	Viewports            []recordedViewport
	RemainingBridgePolls int
	RemainingApplySteps  int
}

// fakeTimelineCDPServer simulates the /render/mcp-timeline CDP protocol from declarative step queues.
type fakeTimelineCDPServer struct {
	t                *testing.T
	mu               sync.Mutex
	bridgePolls      []fakeBridgePollStep
	bridgeNeverReady bool
	applySteps       []fakeApplyStep
	screenshotPNG    []byte
	navigatedURLs    []string
	bridgePollCount  int
	viewports        []recordedViewport
	renderer         *ChromeTimelineImageRenderer
}

func newFakeTimelineCDPServer(t *testing.T, cfg fakeTimelineCDPConfig) *fakeTimelineCDPServer {
	t.Helper()
	srv := &fakeTimelineCDPServer{
		t:                t,
		bridgePolls:      slices.Clone(cfg.bridgePolls),
		bridgeNeverReady: cfg.bridgeNeverReady,
		applySteps:       slices.Clone(cfg.applySteps),
		screenshotPNG:    slices.Clone(cfg.screenshotPNG),
	}
	wsServer := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) {
		for {
			var raw string
			if err := websocket.Message.Receive(ws, &raw); err != nil {
				return
			}
			var req mockCDPRequest
			if err := json.Unmarshal([]byte(raw), &req); err != nil {
				srv.t.Errorf("failed to unmarshal CDP request %q: %v", raw, err)
				return
			}
			resp, keepOpen := srv.handleRequest(req)
			if !keepOpen {
				_ = ws.Close()
				return
			}
			respBytes, _ := json.Marshal(resp)
			_ = websocket.Message.Send(ws, string(respBytes))
		}
	}))
	wsURL := "ws" + strings.TrimPrefix(wsServer.URL, "http")
	browser := cdp.NewBrowserFromPageWSURL(wsURL)
	srv.renderer = NewChromeTimelineImageRenderer(browser, "http://127.0.0.1:8080")
	t.Cleanup(func() {
		_ = srv.renderer.Close()
		_ = browser.Close()
		wsServer.Close()
	})
	return srv
}

func (s *fakeTimelineCDPServer) snapshot() fakeCDPSessionSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fakeCDPSessionSnapshot{
		NavigatedURLs:        slices.Clone(s.navigatedURLs),
		BridgePollCount:      s.bridgePollCount,
		Viewports:            slices.Clone(s.viewports),
		RemainingBridgePolls: len(s.bridgePolls),
		RemainingApplySteps:  len(s.applySteps),
	}
}

func (s *fakeTimelineCDPServer) handleRequest(req mockCDPRequest) (map[string]any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch req.Method {
	case "Page.enable", "Runtime.enable":
		return cdpResultResponse(req.ID, map[string]any{}), true
	case "Page.navigate":
		if u, ok := req.Params["url"].(string); ok {
			s.navigatedURLs = append(s.navigatedURLs, u)
		}
		return cdpResultResponse(req.ID, map[string]any{"frameId": "frame-1"}), true
	case "Emulation.setDeviceMetricsOverride":
		w, _ := req.Params["width"].(float64)
		h, _ := req.Params["height"].(float64)
		dsf, _ := req.Params["deviceScaleFactor"].(float64)
		s.viewports = append(s.viewports, recordedViewport{
			Width:             w,
			Height:            h,
			DeviceScaleFactor: dsf,
		})
		return cdpResultResponse(req.ID, map[string]any{}), true
	case "Page.captureScreenshot":
		return cdpResultResponse(req.ID, map[string]any{
			"data": base64.StdEncoding.EncodeToString(s.screenshotPNG),
		}), true
	case "Runtime.evaluate":
		return s.handleEvaluateLocked(req)
	default:
		s.t.Errorf("unexpected CDP method %q", req.Method)
		return cdpErrorResponse(req.ID, -32601, "unexpected CDP method: "+req.Method), true
	}
}

func (s *fakeTimelineCDPServer) handleEvaluateLocked(req mockCDPRequest) (map[string]any, bool) {
	expr, _ := req.Params["expression"].(string)
	switch {
	case expr == "typeof window.__khiCDPBridge?.timelineRenderer !== 'undefined'":
		return s.handleBridgePollLocked(req)
	case strings.HasPrefix(expr, "window.__khiCDPBridge.timelineRenderer.applyAndMeasure("):
		if len(s.applySteps) == 0 {
			s.t.Errorf("unexpected applyAndMeasure call with no remaining fakeApplyStep")
			return cdpErrorResponse(req.ID, -32000, "unexpected applyAndMeasure call with no remaining fakeApplyStep"), true
		}
		step := s.applySteps[0]
		s.applySteps = s.applySteps[1:]
		if step.disconnect {
			return nil, false
		}
		if step.exceptionText != "" {
			return cdpResultResponse(req.ID, map[string]any{
				"result":           map[string]any{"type": "object"},
				"exceptionDetails": map[string]any{"text": step.exceptionText},
			}), true
		}
		return cdpEvalValueResponse(req.ID, "object", step.measure), true
	case expr == "window.__khiCDPBridge.timelineRenderer.waitForStableFrame()":
		return cdpResultResponse(req.ID, map[string]any{
			"result": map[string]any{"type": "undefined"},
		}), true
	default:
		s.t.Errorf("unexpected Runtime.evaluate expression %q", expr)
		return cdpErrorResponse(req.ID, -32601, "unexpected Runtime.evaluate expression: "+expr), true
	}
}

func (s *fakeTimelineCDPServer) handleBridgePollLocked(req mockCDPRequest) (map[string]any, bool) {
	s.bridgePollCount++
	if s.bridgeNeverReady {
		return cdpEvalValueResponse(req.ID, "boolean", false), true
	}
	if len(s.bridgePolls) == 0 {
		return cdpEvalValueResponse(req.ID, "boolean", true), true
	}
	step := s.bridgePolls[0]
	s.bridgePolls = s.bridgePolls[1:]
	if step.disconnect {
		return nil, false
	}
	if step.protocolErrCode != 0 || step.protocolErrMessage != "" {
		return cdpErrorResponse(req.ID, step.protocolErrCode, step.protocolErrMessage), true
	}
	return cdpEvalValueResponse(req.ID, "boolean", step.ready), true
}

func cdpResultResponse(id int, result any) map[string]any {
	return map[string]any{"id": id, "result": result}
}

func cdpEvalValueResponse(id int, jsType string, value any) map[string]any {
	return cdpResultResponse(id, map[string]any{
		"result": map[string]any{"type": jsType, "value": value},
	})
}

func cdpErrorResponse(id int, code int, message string) map[string]any {
	return map[string]any{
		"id":    id,
		"error": map[string]any{"code": code, "message": message},
	}
}

func TestTimelineDeviceScaleFactor(t *testing.T) {
	type dims struct {
		width  int
		height int
	}
	testCases := []struct {
		name   string
		inputs []dims
		want   int
	}{
		// Uses 2x Retina scale at standard dimensions and exact 4096 CSS height / 16M physical pixel area boundaries.
		{
			name: "within 8192px dimension and 16M physical pixel area boundaries uses 2x Retina scale",
			inputs: []dims{
				{width: 1600, height: 460},
				{width: 900, height: 4096},
				{width: 2000, height: 2000},
			},
			want: 2,
		},
		// Falls back to 1x when CSS height 4097 exceeds the 8192 physical pixel dimension cap.
		{
			name:   "height 4097 exceeding 8192 physical pixels falls back to 1x",
			inputs: []dims{{width: 900, height: 4097}},
			want:   1,
		},
		// Falls back to 1x when CSS width 4097 exceeds the 8192 physical pixel dimension cap.
		{
			name:   "width 4097 exceeding 8192 physical pixels falls back to 1x",
			inputs: []dims{{width: 4097, height: 900}},
			want:   1,
		},
		// Falls back to 1x when total 2x physical pixel area exceeds 16M pixels (2001x2000 at 2x = 16.008M pixels).
		{
			name:   "area exceeding 16M physical pixels falls back to 1x",
			inputs: []dims{{width: 2001, height: 2000}},
			want:   1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			for _, in := range tc.inputs {
				got := timelineDeviceScaleFactor(in.width, in.height)
				if got != tc.want {
					t.Errorf("timelineDeviceScaleFactor(%d, %d) = %d, want %d", in.width, in.height, got, tc.want)
				}
			}
		})
	}
}

func TestChromeTimelineImageRenderer_RenderTimelineWithMockCDP(t *testing.T) {
	wantPNG := []byte{0x89, 0x50, 0x4E, 0x47, 0x01, 0x02, 0x03, 0x04}

	type renderCallOutcome struct {
		Result         *TimelineRenderResult
		HasErr         bool
		IsTransportErr bool
	}

	standardMeasure := timelineMeasurePayload{
		Width:           1600,
		Height:          360,
		RenderedCount:   6,
		TotalMatched:    10,
		HasMore:         true,
		ViewStartTimeMs: 1700000000000,
		ViewEndTimeMs:   1700003600000,
	}
	oversizedMeasure := standardMeasure
	oversizedMeasure.Width = 2600
	oversizedMeasure.Height = 2000

	standardResult := &TimelineRenderResult{
		PNGBytes:        wantPNG,
		RenderedCount:   6,
		TotalMatched:    10,
		HasMore:         true,
		ViewStartTimeMs: 1700000000000,
		ViewEndTimeMs:   1700003600000,
	}
	oversizedResult := &TimelineRenderResult{
		PNGBytes:        wantPNG,
		RenderedCount:   6,
		TotalMatched:    10,
		HasMore:         true,
		ViewStartTimeMs: 1700000000000,
		ViewEndTimeMs:   1700003600000,
	}

	testCases := []struct {
		name           string
		cdpConfig      fakeTimelineCDPConfig
		calls          []TimelineRenderRequest
		maxElapsed     time.Duration
		wantOutcomes   []renderCallOutcome
		wantErrSubstrs []string
		wantSession    fakeCDPSessionSnapshot
	}{
		{
			name: "reuses warm page session across JS exception and falls back to 1x scale on oversized height",
			cdpConfig: fakeTimelineCDPConfig{
				screenshotPNG: wantPNG,
				applySteps: []fakeApplyStep{
					{measure: standardMeasure},
					{exceptionText: "Uncaught Error: Failed to load inspection data"},
					{measure: standardMeasure},
					{measure: oversizedMeasure},
				},
			},
			calls: []TimelineRenderRequest{
				{InspectionID: "insp-1", MaxNodes: 50},
				{InspectionID: "insp-fail", MaxNodes: 50},
				{InspectionID: "insp-1", MaxNodes: 25},
				{InspectionID: "insp-1", MaxNodes: 150},
			},
			wantOutcomes: []renderCallOutcome{
				{Result: standardResult},
				{HasErr: true},
				{Result: standardResult},
				{Result: oversizedResult},
			},
			wantSession: fakeCDPSessionSnapshot{
				NavigatedURLs:   []string{"http://127.0.0.1:8080/render/mcp-timeline"},
				BridgePollCount: 1,
				Viewports: []recordedViewport{
					{Width: 1600, Height: 360, DeviceScaleFactor: 2},
					{Width: 1600, Height: 360, DeviceScaleFactor: 2},
					{Width: 2600, Height: 2000, DeviceScaleFactor: 1},
				},
			},
		},
		// Reconnects on transport error, reuses the already-loaded page without navigating when the bridge probe succeeds, and keeps pageReady true for subsequent calls.
		{
			name: "reconnects after transport error and skips reload when bridge is still ready",
			cdpConfig: fakeTimelineCDPConfig{
				screenshotPNG: wantPNG,
				bridgePolls: []fakeBridgePollStep{
					{ready: true},
					{ready: true},
				},
				applySteps: []fakeApplyStep{
					{disconnect: true},
					{measure: standardMeasure},
					{measure: standardMeasure},
				},
			},
			calls: []TimelineRenderRequest{
				{InspectionID: "insp-1", MaxNodes: 50},
				{InspectionID: "insp-1", MaxNodes: 50},
				{InspectionID: "insp-1", MaxNodes: 25},
			},
			wantOutcomes: []renderCallOutcome{
				{HasErr: true, IsTransportErr: true},
				{Result: standardResult},
				{Result: standardResult},
			},
			wantSession: fakeCDPSessionSnapshot{
				NavigatedURLs:   []string{"http://127.0.0.1:8080/render/mcp-timeline"},
				BridgePollCount: 2,
				Viewports: []recordedViewport{
					{Width: 1600, Height: 360, DeviceScaleFactor: 2},
					{Width: 1600, Height: 360, DeviceScaleFactor: 2},
				},
			},
		},
		// Re-navigates after transport error when the reconnect bridge probe reports the page was reset.
		{
			name: "reconnects after transport error and reloads page when bridge is not ready",
			cdpConfig: fakeTimelineCDPConfig{
				screenshotPNG: wantPNG,
				bridgePolls: []fakeBridgePollStep{
					{ready: true},
					{ready: false},
					{ready: true},
				},
				applySteps: []fakeApplyStep{
					{disconnect: true},
					{measure: standardMeasure},
				},
			},
			calls: []TimelineRenderRequest{
				{InspectionID: "insp-1", MaxNodes: 50},
				{InspectionID: "insp-1", MaxNodes: 50},
			},
			wantOutcomes: []renderCallOutcome{
				{HasErr: true, IsTransportErr: true},
				{Result: standardResult},
			},
			wantSession: fakeCDPSessionSnapshot{
				NavigatedURLs: []string{
					"http://127.0.0.1:8080/render/mcp-timeline",
					"http://127.0.0.1:8080/render/mcp-timeline",
				},
				BridgePollCount: 3,
				Viewports: []recordedViewport{
					{Width: 1600, Height: 360, DeviceScaleFactor: 2},
				},
			},
		},
		// Falls back to re-navigation when the reconnect bridge probe returns a non-transport protocol error.
		{
			name: "reloads page when reconnect bridge probe returns protocol error",
			cdpConfig: fakeTimelineCDPConfig{
				screenshotPNG: wantPNG,
				bridgePolls: []fakeBridgePollStep{
					{ready: true},
					{protocolErrCode: -32000, protocolErrMessage: "Execution context was destroyed"},
					{ready: true},
				},
				applySteps: []fakeApplyStep{
					{disconnect: true},
					{measure: standardMeasure},
				},
			},
			calls: []TimelineRenderRequest{
				{InspectionID: "insp-1", MaxNodes: 50},
				{InspectionID: "insp-1", MaxNodes: 50},
			},
			wantOutcomes: []renderCallOutcome{
				{HasErr: true, IsTransportErr: true},
				{Result: standardResult},
			},
			wantSession: fakeCDPSessionSnapshot{
				NavigatedURLs: []string{
					"http://127.0.0.1:8080/render/mcp-timeline",
					"http://127.0.0.1:8080/render/mcp-timeline",
				},
				BridgePollCount: 3,
				Viewports: []recordedViewport{
					{Width: 1600, Height: 360, DeviceScaleFactor: 2},
				},
			},
		},
		// Fails fast when the WebSocket disconnects during the reconnect bridge probe.
		{
			name: "fails fast when reconnect bridge probe disconnects",
			cdpConfig: fakeTimelineCDPConfig{
				bridgePolls: []fakeBridgePollStep{
					{ready: true},
					{disconnect: true},
				},
				applySteps: []fakeApplyStep{
					{disconnect: true},
				},
			},
			calls: []TimelineRenderRequest{
				{InspectionID: "insp-1", MaxNodes: 50},
				{InspectionID: "insp-1", MaxNodes: 50},
			},
			maxElapsed: 2 * time.Second,
			wantOutcomes: []renderCallOutcome{
				{HasErr: true, IsTransportErr: true},
				{HasErr: true, IsTransportErr: true},
			},
			wantErrSubstrs: []string{"", "while probing /render/mcp-timeline bridge"},
			wantSession: fakeCDPSessionSnapshot{
				NavigatedURLs:   []string{"http://127.0.0.1:8080/render/mcp-timeline"},
				BridgePollCount: 2,
			},
		},
		// Skips viewport resize and screenshot capture when applyAndMeasure reports zero rendered timelines.
		{
			name: "returns zero rendered count without resizing viewport or capturing screenshot",
			cdpConfig: fakeTimelineCDPConfig{
				screenshotPNG: wantPNG,
				applySteps: []fakeApplyStep{
					{
						measure: timelineMeasurePayload{
							Width:           1588,
							Height:          110,
							RenderedCount:   0,
							TotalMatched:    0,
							HasMore:         false,
							ViewStartTimeMs: 1700000000000,
							ViewEndTimeMs:   1700003600000,
						},
					},
				},
			},
			calls: []TimelineRenderRequest{
				{InspectionID: "insp-empty", MaxNodes: 50},
			},
			wantOutcomes: []renderCallOutcome{
				{
					Result: &TimelineRenderResult{
						RenderedCount:   0,
						TotalMatched:    0,
						HasMore:         false,
						ViewStartTimeMs: 1700000000000,
						ViewEndTimeMs:   1700003600000,
					},
				},
			},
			wantSession: fakeCDPSessionSnapshot{
				NavigatedURLs:   []string{"http://127.0.0.1:8080/render/mcp-timeline"},
				BridgePollCount: 1,
			},
		},
		{
			name: "fails fast on WebSocket disconnect after transient bridge poll error",
			cdpConfig: fakeTimelineCDPConfig{
				bridgePolls: []fakeBridgePollStep{
					{
						protocolErrCode:    -32000,
						protocolErrMessage: "Cannot find context with specified id",
					},
					{disconnect: true},
				},
			},
			calls: []TimelineRenderRequest{
				{InspectionID: "insp-crash", MaxNodes: 50},
			},
			maxElapsed: 2 * time.Second,
			wantOutcomes: []renderCallOutcome{
				{HasErr: true, IsTransportErr: true},
			},
			wantSession: fakeCDPSessionSnapshot{
				NavigatedURLs:   []string{"http://127.0.0.1:8080/render/mcp-timeline"},
				BridgePollCount: 2,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeTimelineCDPServer(t, tc.cdpConfig)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			start := time.Now()
			gotOutcomes := make([]renderCallOutcome, 0, len(tc.calls))
			for i, call := range tc.calls {
				res, err := fake.renderer.RenderTimeline(ctx, call)
				if err != nil {
					t.Logf("call[%d] returned error: %v", i, err)
				}
				assertCallErrorSubstr(t, i, err, tc.wantErrSubstrs)
				var transportErr *cdp.TransportError
				gotOutcomes = append(gotOutcomes, renderCallOutcome{
					Result:         res,
					HasErr:         err != nil,
					IsTransportErr: errors.As(err, &transportErr),
				})
			}
			elapsed := time.Since(start)

			if tc.maxElapsed > 0 && elapsed >= tc.maxElapsed {
				t.Errorf("RenderTimeline() took %v, want fast failure (<%v)", elapsed, tc.maxElapsed)
			}
			if diff := cmp.Diff(tc.wantOutcomes, gotOutcomes); diff != "" {
				t.Errorf("RenderTimeline() outcomes mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantSession, fake.snapshot()); diff != "" {
				t.Errorf("CDP session snapshot mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func assertCallErrorSubstr(t *testing.T, idx int, err error, wantSubstrs []string) {
	t.Helper()
	if idx >= len(wantSubstrs) || wantSubstrs[idx] == "" {
		return
	}
	if err == nil || !strings.Contains(err.Error(), wantSubstrs[idx]) {
		t.Errorf("call[%d] error = %v, want substring %q", idx, err, wantSubstrs[idx])
	}
}

// Verifies RenderTimeline returns a timeout error when the /render/mcp-timeline bridge never initializes before context expiry.
func TestChromeTimelineImageRenderer_BridgeInitTimeout(t *testing.T) {
	fake := newFakeTimelineCDPServer(t, fakeTimelineCDPConfig{bridgeNeverReady: true})
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()

	res, err := fake.renderer.RenderTimeline(ctx, TimelineRenderRequest{InspectionID: "insp-timeout", MaxNodes: 50})
	if res != nil {
		t.Errorf("RenderTimeline() result = %+v, want nil", res)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("RenderTimeline() error = %v, want context.DeadlineExceeded", err)
	}
	gotSession := fake.snapshot()
	if gotSession.BridgePollCount < 1 {
		t.Errorf("BridgePollCount = %d, want >= 1", gotSession.BridgePollCount)
	}
	if diff := cmp.Diff([]string{"http://127.0.0.1:8080/render/mcp-timeline"}, gotSession.NavigatedURLs); diff != "" {
		t.Errorf("NavigatedURLs mismatch (-want +got):\n%s", diff)
	}
}

// Verifies Close resets navigation state so a subsequent render navigates again, and exercises default render timeout when no deadline is set.
func TestChromeTimelineImageRenderer_CloseResetsNavigationState(t *testing.T) {
	wantPNG := []byte("\x89PNG\r\n\x1a\nclose-reset")
	measure := timelineMeasurePayload{
		Width:           1588,
		Height:          310,
		RenderedCount:   3,
		TotalMatched:    3,
		ViewStartTimeMs: 1700000000000,
		ViewEndTimeMs:   1700003600000,
	}
	fake := newFakeTimelineCDPServer(t, fakeTimelineCDPConfig{
		screenshotPNG: wantPNG,
		applySteps: []fakeApplyStep{
			{measure: measure},
			{measure: measure},
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Omit context deadline on the first call to verify RenderTimeline applies defaultTimelineRenderTimeout.
	if _, err := fake.renderer.RenderTimeline(context.Background(), TimelineRenderRequest{InspectionID: "insp-1", MaxNodes: 50}); err != nil {
		t.Fatalf("first RenderTimeline() unexpected error = %v", err)
	}
	if err := fake.renderer.Close(); err != nil {
		t.Fatalf("Close() unexpected error = %v", err)
	}
	if _, err := fake.renderer.RenderTimeline(ctx, TimelineRenderRequest{InspectionID: "insp-1", MaxNodes: 50}); err != nil {
		t.Fatalf("second RenderTimeline() unexpected error = %v", err)
	}

	wantSession := fakeCDPSessionSnapshot{
		NavigatedURLs: []string{
			"http://127.0.0.1:8080/render/mcp-timeline",
			"http://127.0.0.1:8080/render/mcp-timeline",
		},
		BridgePollCount: 2,
		Viewports: []recordedViewport{
			{Width: 1588, Height: 310, DeviceScaleFactor: 2},
			{Width: 1588, Height: 310, DeviceScaleFactor: 2},
		},
	}
	if diff := cmp.Diff(wantSession, fake.snapshot()); diff != "" {
		t.Errorf("CDP session snapshot mismatch (-want +got):\n%s", diff)
	}
}
