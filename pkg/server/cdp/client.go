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
	"fmt"
	"net"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

// TransportError wraps WebSocket send and receive failures so callers can distinguish
// unrecoverable connection errors from transient CDP protocol or JavaScript evaluation errors.
type TransportError struct {
	// Err is the underlying WebSocket transport error.
	Err error
}

// EmulatedMediaFeature represents a CSS media feature override for Emulation.setEmulatedMedia.
type EmulatedMediaFeature struct {
	// Name is the CSS media feature name (e.g., "prefers-reduced-motion").
	Name string `json:"name"`
	// Value is the CSS media feature value (e.g., "reduce").
	Value string `json:"value"`
}

// ScreenshotOptions configures PNG screenshot capture behavior.
type ScreenshotOptions struct {
	// FullPage captures the full scrollable page beyond the current viewport when true.
	FullPage bool
}

// Client manages a single Chrome DevTools Protocol WebSocket connection.
type Client struct {
	mu        sync.Mutex
	ws        *websocket.Conn
	rawConn   net.Conn
	nextID    int
	closeOnce sync.Once
	closeErr  error
}

type request struct {
	ID     int            `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}

type protocolError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *protocolError  `json:"error"`
}

type evaluateResult struct {
	Result struct {
		Value json.RawMessage `json:"value"`
	} `json:"result"`
	ExceptionDetails *struct {
		Text      string `json:"text"`
		Exception *struct {
			Description string `json:"description"`
		} `json:"exception"`
	} `json:"exceptionDetails"`
}

// Error returns the string representation of the underlying transport error.
func (e *TransportError) Error() string {
	return e.Err.Error()
}

// Unwrap returns the underlying transport error for errors.Is and errors.As checks.
func (e *TransportError) Unwrap() error {
	return e.Err
}

// Dial establishes a new Chrome DevTools Protocol WebSocket client connection to wsURL.
func Dial(ctx context.Context, wsURL string) (*Client, error) {
	cfg, err := websocket.NewConfig(wsURL, "http://127.0.0.1")
	if err != nil {
		return nil, fmt.Errorf("failed to create websocket config: %w", err)
	}
	var dialer net.Dialer
	rawConn, err := dialer.DialContext(ctx, "tcp", cfg.Location.Host)
	if err != nil {
		return nil, fmt.Errorf("failed to dial CDP tcp endpoint: %w", err)
	}
	if err := ctx.Err(); err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("failed to establish CDP websocket client: %w", err)
	}
	unbindDeadline := bindConnContextDeadline(ctx, rawConn)
	conn, err := websocket.NewClient(cfg, rawConn)
	unbindDeadline()
	if err != nil {
		_ = rawConn.Close()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("failed to establish CDP websocket client: %w (%w)", ctxErr, err)
		}
		return nil, fmt.Errorf("failed to establish CDP websocket client: %w", err)
	}
	return &Client{ws: conn, rawConn: rawConn}, nil
}

// Navigate enables the Page and Runtime domains and navigates the page to url.
func (c *Client) Navigate(ctx context.Context, url string) error {
	if err := c.call(ctx, "Page.enable", nil, nil); err != nil {
		return err
	}
	if err := c.call(ctx, "Runtime.enable", nil, nil); err != nil {
		return err
	}
	return c.call(ctx, "Page.navigate", map[string]any{"url": url}, nil)
}

// Evaluate executes a JavaScript expression via Runtime.evaluate and decodes the returned value into out.
func (c *Client) Evaluate(ctx context.Context, expression string, awaitPromise bool, out any) error {
	var evalRes evaluateResult
	err := c.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"awaitPromise":  awaitPromise,
		"returnByValue": true,
	}, &evalRes)
	if err != nil {
		return err
	}
	if evalRes.ExceptionDetails != nil {
		msg := evalRes.ExceptionDetails.Text
		if evalRes.ExceptionDetails.Exception != nil && evalRes.ExceptionDetails.Exception.Description != "" {
			msg = evalRes.ExceptionDetails.Exception.Description
		}
		return fmt.Errorf("javascript evaluation error: %s", msg)
	}
	if out != nil && len(evalRes.Result.Value) > 0 {
		if err := json.Unmarshal(evalRes.Result.Value, out); err != nil {
			return fmt.Errorf("failed to decode evaluation result: %w", err)
		}
	}
	return nil
}

// SetViewportSize overrides the browser device metrics with the specified viewport dimensions and scale factor.
func (c *Client) SetViewportSize(ctx context.Context, width, height int, deviceScaleFactor float64) error {
	return c.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             width,
		"height":            height,
		"deviceScaleFactor": deviceScaleFactor,
		"mobile":            false,
	}, nil)
}

// SetEmulatedMedia overrides the CSS media type and media features on the page.
func (c *Client) SetEmulatedMedia(ctx context.Context, media string, features []EmulatedMediaFeature) error {
	params := map[string]any{}
	if media != "" {
		params["media"] = media
	}
	if len(features) > 0 {
		params["features"] = features
	}
	return c.call(ctx, "Emulation.setEmulatedMedia", params, nil)
}

// SetTimezoneOverride overrides the browser timezone (e.g., "UTC") for deterministic date formatting.
func (c *Client) SetTimezoneOverride(ctx context.Context, timezoneID string) error {
	return c.call(ctx, "Emulation.setTimezoneOverride", map[string]any{
		"timezoneId": timezoneID,
	}, nil)
}

// SetLocaleOverride overrides the browser ICU locale (e.g., "en-US") for deterministic Intl formatting.
func (c *Client) SetLocaleOverride(ctx context.Context, locale string) error {
	return c.call(ctx, "Emulation.setLocaleOverride", map[string]any{
		"locale": locale,
	}, nil)
}

// AddScriptToEvaluateOnNewDocument registers a JavaScript snippet executed before page scripts on every navigation.
func (c *Client) AddScriptToEvaluateOnNewDocument(ctx context.Context, source string) error {
	if err := c.call(ctx, "Page.enable", nil, nil); err != nil {
		return err
	}
	return c.call(ctx, "Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": source,
	}, nil)
}

// CapturePNGScreenshot captures a PNG screenshot of the current page and returns the decoded PNG bytes.
func (c *Client) CapturePNGScreenshot(ctx context.Context, opts ScreenshotOptions) ([]byte, error) {
	params := map[string]any{
		"format": "png",
	}
	if opts.FullPage {
		params["captureBeyondViewport"] = true
	}
	var screenshotRes struct {
		Data string `json:"data"`
	}
	if err := c.call(ctx, "Page.captureScreenshot", params, &screenshotRes); err != nil {
		return nil, err
	}
	pngBytes, err := base64.StdEncoding.DecodeString(screenshotRes.Data)
	if err != nil {
		return nil, fmt.Errorf("failed to decode screenshot PNG data: %w", err)
	}
	return pngBytes, nil
}

// Close closes the underlying WebSocket connection and unblocks any in-flight call.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		if c.mu.TryLock() {
			defer c.mu.Unlock()
			c.closeErr = c.ws.Close()
			return
		}
		// Close rawConn directly when c.mu is held so Close unblocks a stalled Send without waiting on ws.wio.Lock.
		c.closeErr = c.rawConn.Close()
	})
	return c.closeErr
}

func (c *Client) call(ctx context.Context, method string, params map[string]any, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return &TransportError{Err: fmt.Errorf("CDP command %s canceled before send: %w", method, err)}
	}

	c.nextID++
	reqID := c.nextID

	unbindDeadline := bindConnContextDeadline(ctx, c.ws)
	defer unbindDeadline()

	if err := websocket.JSON.Send(c.ws, request{
		ID:     reqID,
		Method: method,
		Params: params,
	}); err != nil {
		return wrapTransportError(ctx, "send CDP command", method, err)
	}

	resp, err := c.receiveResponseLocked(ctx, method, reqID)
	if err != nil {
		return err
	}
	return decodeCallResponse(method, resp, out)
}

func (c *Client) receiveResponseLocked(ctx context.Context, method string, reqID int) (response, error) {
	for {
		var raw string
		if err := websocket.Message.Receive(c.ws, &raw); err != nil {
			return response{}, wrapTransportError(ctx, "receive CDP response for", method, err)
		}
		var resp response
		if err := json.Unmarshal([]byte(raw), &resp); err != nil {
			continue
		}
		if resp.ID != reqID {
			continue
		}
		return resp, nil
	}
}

func bindConnContextDeadline(ctx context.Context, conn interface{ SetDeadline(time.Time) error }) func() {
	afterDone := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(afterDone)
		_ = conn.SetDeadline(time.Now())
	})
	return func() {
		// Wait for AfterFunc and clear the deadline only when ctx fired, ensuring ctx.Err() happens-before SetDeadline and skipping syscalls on uncanceled calls.
		if !stop() {
			<-afterDone
			_ = conn.SetDeadline(time.Time{})
		}
	}
}

func wrapTransportError(ctx context.Context, action string, method string, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return &TransportError{Err: fmt.Errorf("failed to %s %s: %w (%w)", action, method, ctxErr, err)}
	}
	return &TransportError{Err: fmt.Errorf("failed to %s %s: %w", action, method, err)}
}

func decodeCallResponse(method string, resp response, out any) error {
	if resp.Error != nil {
		return fmt.Errorf("CDP command %s failed (%d): %s", method, resp.Error.Code, resp.Error.Message)
	}
	if out != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("failed to unmarshal CDP result for %s: %w", method, err)
		}
	}
	return nil
}
