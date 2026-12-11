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

package oauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"
	"golang.org/x/oauth2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/accesstoken"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
)

const (
	testRedirectPath = "/oauth/callback"
	testStateSuffix  = "-test-suffix"
	testClientID     = "test-client-id"
	testClientSecret = "test-client-secret"
	testAuthURL      = "http://localhost/auth"
	testTokenURL     = "http://localhost/token"
)

// mockTokenExchanger is a mock implementation of the tokenExchanger interface for testing.
type mockTokenExchanger struct {
	token *oauth2.Token
	err   error
}

// Exchange implements the tokenExchanger interface.
func (m *mockTokenExchanger) Exchange(ctx context.Context, code string) (*oauth2.Token, error) {
	if m.err != nil {
		return nil, m.err
	}
	if code == "valid-code" {
		return m.token, nil
	}
	return nil, errors.New("invalid code")
}

// newTestOAuthServer creates a new OAuthServer with a mock token exchanger for testing.
func newTestOAuthServer(t *testing.T, exchanger tokenExchanger) (*OAuthServer, *gin.Engine) {
	t.Helper()
	return newTestOAuthServerWithOverride(t, exchanger, nil)
}

// newTestOAuthServerWithOverride creates a new OAuthServer wired with an optional runtime access token override store.
func newTestOAuthServerWithOverride(t *testing.T, exchanger tokenExchanger, overrideStore *accesstoken.Store) (*OAuthServer, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	// Reset the popup status
	popup.Instance = popup.NewPopupManager()
	engine := gin.New()

	conf := &oauth2.Config{
		RedirectURL:  "http://localhost" + testRedirectPath,
		ClientID:     testClientID,
		ClientSecret: testClientSecret,
		Scopes:       []string{"test-scope"},
		Endpoint: oauth2.Endpoint{
			AuthURL:  testAuthURL,
			TokenURL: testTokenURL,
		},
	}

	server := NewOAuthServer(engine, conf, testRedirectPath, testStateSuffix, overrideStore)
	// Inject the mock exchanger for test purposes.
	if exchanger != nil {
		server.tokenExchanger = exchanger
	}

	return server, engine
}

func TestNewOAuthServer(t *testing.T) {
	server, _ := newTestOAuthServer(t, nil)
	if server == nil {
		t.Fatal("NewOAuthServer() returned nil")
	}
	if server.oauthRedirectTargetServingPath != testRedirectPath {
		t.Errorf("got %q, want %q", server.oauthRedirectTargetServingPath, testRedirectPath)
	}
	if server.oauthStateCodeSuffix != testStateSuffix {
		t.Errorf("got %q, want %q", server.oauthStateCodeSuffix, testStateSuffix)
	}
	if server.engine == nil {
		t.Error("server.engine is nil")
	}
	if server.oauthConfig == nil {
		t.Error("server.oauthConfig is nil")
	}
	if server.tokenSource == nil {
		t.Error("server.tokenSource is nil")
	}

	if _, ok := server.tokenExchanger.(*defaultTokenExchanger); !ok {
		t.Error("default token exchanger should be of type defaultTokenExchanger")
	}
}

func TestOAuthCallbackHandler_Success(t *testing.T) {
	wantToken := &oauth2.Token{AccessToken: "test-token", TokenType: "Bearer"}
	mockExchanger := &mockTokenExchanger{token: wantToken}
	server, engine := newTestOAuthServer(t, mockExchanger)

	state, err := server.generateStateCode()
	if err != nil {
		t.Fatalf("generateStateCode() failed: %v", err)
	}
	server.oauthStateCodes[state] = struct{}{}

	wg := sync.WaitGroup{}
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case token := <-server.resolvedToken:
			if diff := cmp.Diff(wantToken.AccessToken, token.AccessToken); diff != "" {
				t.Errorf("resolved token mismatch (-want +got):\n%s", diff)
			}
		case err := <-server.tokenResolutionError:
			t.Errorf("expected token, but got error: %v", err)
		case <-time.After(1 * time.Second):
			t.Error("timed out waiting for token")
		}
	}()

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", fmt.Sprintf("%s?code=valid-code&state=%s", testRedirectPath, state), nil)
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("got status %d, want %d", w.Code, http.StatusOK)
	}
	if !strings.Contains(w.Body.String(), "Authentication successful") {
		t.Errorf("response body does not contain 'Authentication successful'")
	}

	wg.Wait()
}

func TestOAuthCallbackHandler_InvalidState(t *testing.T) {
	server, engine := newTestOAuthServer(t, nil)

	wg := sync.WaitGroup{}
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case err := <-server.tokenResolutionError:
			if err == nil {
				t.Error("expected an error but got nil")
			}
			if !strings.Contains(err.Error(), "invalid state code received") {
				t.Errorf("error message does not contain 'invalid state code received'")
			}
		case <-server.resolvedToken:
			t.Error("expected error, but got token")
		case <-time.After(1 * time.Second):
			t.Error("timed out waiting for error")
		}
	}()

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", fmt.Sprintf("%s?code=any-code&state=invalid-state", testRedirectPath), nil)
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("got status %d, want %d", w.Code, http.StatusBadRequest)
	}
	if w.Body.String() != "invalid state code" {
		t.Errorf("got body %q, want %q", w.Body.String(), "invalid state code")
	}

	wg.Wait()
}

func TestOAuthCallbackHandler_ExchangeError(t *testing.T) {
	exchangeErr := errors.New("exchange failed")
	mockExchanger := &mockTokenExchanger{err: exchangeErr}
	server, engine := newTestOAuthServer(t, mockExchanger)

	state, err := server.generateStateCode()
	if err != nil {
		t.Fatalf("generateStateCode() failed: %v", err)
	}
	server.oauthStateCodes[state] = struct{}{}

	wg := sync.WaitGroup{}
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case err := <-server.tokenResolutionError:
			if !errors.Is(err, exchangeErr) {
				t.Errorf("expected error %v, got %v", exchangeErr, err)
			}
		case <-server.resolvedToken:
			t.Error("expected error, but got token")
		case <-time.After(1 * time.Second):
			t.Error("timed out waiting for error")
		}
	}()

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", fmt.Sprintf("%s?code=valid-code&state=%s", testRedirectPath, state), nil)
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("got status %d, want %d", w.Code, http.StatusInternalServerError)
	}
	if !strings.Contains(w.Body.String(), "Failed to exchange token: "+exchangeErr.Error()) {
		t.Errorf("response body does not contain the correct error message")
	}

	wg.Wait()
}

func TestRequestToken_Timeout(t *testing.T) {
	server, _ := newTestOAuthServer(t, nil)
	server.oauthRedirectTimeout = 100 * time.Millisecond

	// request the token but user didn't visit the redirected page for long time.
	token, err := server.requestToken()
	if err == nil {
		t.Fatal("expected a timeout error but got nil")
	}
	if token != nil {
		t.Errorf("expected token to be nil, got %v", token)
	}
	if !strings.Contains(err.Error(), "timed out waiting for authentication") {
		t.Errorf("expected timeout error message, got %v", err)
	}
}

func TestOAuthCallbackHandler_RedirectError(t *testing.T) {
	server, engine := newTestOAuthServer(t, nil)

	wg := sync.WaitGroup{}
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case err := <-server.tokenResolutionError:
			if err == nil {
				t.Error("expected an error but got nil")
			}
			if !strings.Contains(err.Error(), "authentication failed with redirect error") {
				t.Errorf("error message does not contain 'authentication failed with redirect error'")
			}
		case <-server.resolvedToken:
			t.Error("expected error, but got token")
		case <-time.After(1 * time.Second):
			t.Error("timed out waiting for error")
		}
	}()

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", fmt.Sprintf("%s?error=access_denied&error_description=user+denied", testRedirectPath), nil)
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("got status %d, want %d", w.Code, http.StatusBadRequest)
	}
	if !strings.Contains(w.Body.String(), "access_denied") {
		t.Errorf("response body does not contain 'access_denied'")
	}
	if !strings.Contains(w.Body.String(), "user denied") {
		t.Errorf("response body does not contain 'user denied'")
	}

	wg.Wait()
}

func TestRequestToken_Success(t *testing.T) {
	server, _ := newTestOAuthServer(t, nil)
	wantToken := &oauth2.Token{AccessToken: "success"}
	wg := sync.WaitGroup{}
	wg.Add(1)

	go func() {
		time.Sleep(10 * time.Millisecond)
		currentPopup := popup.Instance.GetCurrentPopup()
		if currentPopup == nil {
			t.Error("popup was not shown")
		}

		if len(server.oauthStateCodes) != 1 {
			t.Errorf("expected 1 state code, got %d", len(server.oauthStateCodes))
		}

		var currentState string
		for state := range server.oauthStateCodes {
			currentState = state
		}

		wantPopupForm := &apiv1.PopupForm{
			Id:          currentPopup.Id,
			Title:       proto.String("OAuth Token"),
			Description: proto.String("Please login to your Google account to get the access token."),
			Payload: &apiv1.PopupForm_OauthLogin{
				OauthLogin: &apiv1.OAuthLoginPopupPayload{
					AuthUrl: proto.String(fmt.Sprintf("http://localhost/auth?client_id=test-client-id&redirect_uri=http%%3A%%2F%%2Flocalhost%%2Foauth%%2Fcallback&response_type=code&scope=test-scope&state=%s", currentState)),
				},
			},
		}
		if diff := cmp.Diff(wantPopupForm, currentPopup, protocmp.Transform()); diff != "" {
			t.Errorf("popup metadata mismatch (-want +got):\n%s", diff)
		}

		server.resolvedToken <- wantToken
		wg.Done()
	}()

	token, err := server.requestToken()
	if err != nil {
		t.Fatalf("requestToken() failed: %v", err)
	}
	if diff := cmp.Diff(wantToken.AccessToken, token.AccessToken); diff != "" {
		t.Errorf("token mismatch (-want +got):\n%s", diff)
	}
	wg.Wait()
}

func TestRequestToken_Error(t *testing.T) {
	server, _ := newTestOAuthServer(t, nil)
	wantErr := errors.New("auth error")

	go func() {
		time.Sleep(10 * time.Millisecond)
		server.tokenResolutionError <- wantErr
	}()

	token, err := server.requestToken()
	if err == nil {
		t.Fatal("expected an error but got nil")
	}
	if token != nil {
		t.Errorf("expected token to be nil, got %v", token)
	}
	if !errors.Is(err, wantErr) {
		t.Errorf("expected error %v to wrap %v", err, wantErr)
	}
}

func TestGenerateStateCode(t *testing.T) {
	server, _ := newTestOAuthServer(t, nil)
	state, err := server.generateStateCode()
	if err != nil {
		t.Fatalf("generateStateCode() failed: %v", err)
	}
	if state == "" {
		t.Error("generated state is empty")
	}
	if !strings.HasSuffix(state, testStateSuffix) {
		t.Errorf("generated state does not have the correct suffix")
	}

	state2, err := server.generateStateCode()
	if err != nil {
		t.Fatalf("generateStateCode() failed on second call: %v", err)
	}
	if state == state2 {
		t.Error("generated states are not random")
	}
}

func TestHandleErrorRedirect(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	var capturedErr error
	r.GET("/test", func(c *gin.Context) {
		if handleErrorRedirect(c) {
			capturedErr = errors.New("redirect error handled")
		}
	})

	t.Run("No error", func(t *testing.T) {
		capturedErr = nil
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", "/test", nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("got status %d, want %d", w.Code, http.StatusOK)
		}
		if capturedErr != nil {
			t.Errorf("capturedErr should be nil, got %v", capturedErr)
		}
	})

	t.Run("With error", func(t *testing.T) {
		capturedErr = nil
		w := httptest.NewRecorder()
		req, _ := http.NewRequest("GET", "/test?error=some_error&error_description=details&error_uri=http://example.com", nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("got status %d, want %d", w.Code, http.StatusBadRequest)
		}
		if capturedErr == nil {
			t.Fatal("capturedErr should not be nil")
		}
		body := w.Body.String()
		if !strings.Contains(body, "some_error") {
			t.Errorf("body does not contain 'some_error'")
		}
		if !strings.Contains(body, "Description: details") {
			t.Errorf("body does not contain 'Description: details'")
		}
		if !strings.Contains(body, "URI: http://example.com") {
			t.Errorf("body does not contain 'URI: http://example.com'")
		}
	})
}

func TestStatusOkWithCloseHTML(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/test", statusOkWithCloseHTML)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/test", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("got status %d, want %d", w.Code, http.StatusOK)
	}
	body := w.Body.String()
	if !strings.Contains(body, "<html>") {
		t.Errorf("body does not contain '<html>'")
	}
	if !strings.Contains(body, "window.close()") {
		t.Errorf("body does not contain 'window.close()'")
	}
	if !strings.Contains(body, "Authentication successful") {
		t.Errorf("body does not contain 'Authentication successful'")
	}
}

// TestOAuthServer_AccessTokenOverride verifies that a runtime override bypasses interactive OAuth and cached OAuth tokens, and Clear restores OAuth.
func TestOAuthServer_AccessTokenOverride(t *testing.T) {
	// Returns the override token immediately without opening an OAuth popup when set beforehand.
	t.Run("override set before token fetch skips popup", func(t *testing.T) {
		store := accesstoken.NewStore()
		if err := store.Update("override-first"); err != nil {
			t.Fatalf("store.Update() unexpected error: %v", err)
		}
		server, _ := newTestOAuthServerWithOverride(t, nil, store)

		tok, err := server.TokenSource().Token()

		if err != nil {
			t.Fatalf("TokenSource().Token() unexpected error: %v", err)
		}
		if tok.AccessToken != "override-first" {
			t.Errorf("AccessToken = %q, want %q", tok.AccessToken, "override-first")
		}
		if cp := popup.Instance.GetCurrentPopup(); cp != nil {
			t.Errorf("GetCurrentPopup() = %v, want nil", cp)
		}
	})

	// Aborts requestToken immediately without opening a popup if an override becomes active before requestToken runs.
	t.Run("requestToken aborts immediately when override is already set", func(t *testing.T) {
		store := accesstoken.NewStore()
		if err := store.Update("override-race"); err != nil {
			t.Fatalf("store.Update() unexpected error: %v", err)
		}
		server, _ := newTestOAuthServerWithOverride(t, nil, store)

		tok, err := server.requestToken()

		if tok != nil || !errors.Is(err, errOverriddenByAccessToken) {
			t.Errorf("requestToken() = (%v, %v), want (nil, %v)", tok, err, errOverriddenByAccessToken)
		}
		if cp := popup.Instance.GetCurrentPopup(); cp != nil {
			t.Errorf("GetCurrentPopup() = %v, want nil", cp)
		}
	})

	// Overrides a previously cached OAuth token and restores the cached OAuth token after Clear.
	t.Run("override supersedes cached oauth token and clear restores oauth", func(t *testing.T) {
		store := accesstoken.NewStore()
		server, _ := newTestOAuthServerWithOverride(t, nil, store)
		oauthToken := &oauth2.Token{
			AccessToken: "cached-oauth-token",
			TokenType:   "Bearer",
			Expiry:      time.Now().Add(time.Hour),
		}
		events, unsubscribe := popup.Instance.Subscribe()
		defer unsubscribe()
		<-events

		tokenCh := make(chan *oauth2.Token, 1)
		errCh := make(chan error, 1)
		go func() {
			tok, err := server.TokenSource().Token()
			if err != nil {
				errCh <- err
				return
			}
			tokenCh <- tok
		}()

		ev := <-events
		if ev.Type != popup.PopupEventTypeOpened {
			t.Fatalf("event type = %v, want %v", ev.Type, popup.PopupEventTypeOpened)
		}
		server.resolvedToken <- oauthToken

		select {
		case err := <-errCh:
			t.Fatalf("initial OAuth Token() error: %v", err)
		case got := <-tokenCh:
			if got.AccessToken != "cached-oauth-token" {
				t.Fatalf("initial AccessToken = %q, want %q", got.AccessToken, "cached-oauth-token")
			}
		}

		if err := store.Update("override-second"); err != nil {
			t.Fatalf("store.Update() unexpected error: %v", err)
		}
		gotOverride, err := server.TokenSource().Token()
		if err != nil {
			t.Fatalf("Token() while overridden error: %v", err)
		}
		if gotOverride.AccessToken != "override-second" {
			t.Errorf("overridden AccessToken = %q, want %q", gotOverride.AccessToken, "override-second")
		}

		store.Clear()
		gotRestored, err := server.TokenSource().Token()
		if err != nil {
			t.Fatalf("Token() after Clear() error: %v", err)
		}
		if gotRestored.AccessToken != "cached-oauth-token" {
			t.Errorf("restored AccessToken = %q, want %q", gotRestored.AccessToken, "cached-oauth-token")
		}
	})
}

// TestOAuthServer_AccessTokenOverrideInterruptsPendingPopup verifies that updating the override token dismisses an active OAuth popup and proceeds without caching the override in OAuthServer.
func TestOAuthServer_AccessTokenOverrideInterruptsPendingPopup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := accesstoken.NewStore()
		server, _ := newTestOAuthServerWithOverride(t, nil, store)

		events, unsubscribe := popup.Instance.Subscribe()
		defer unsubscribe()
		<-events

		firstResultCh := startAsyncTokenFetch(server.TokenSource())
		expectPopupEvent(t, events, popup.PopupEventTypeOpened)

		if err := store.Update("override-unblocks-popup"); err != nil {
			t.Fatalf("store.Update() unexpected error: %v", err)
		}
		expectPopupEvent(t, events, popup.PopupEventTypeDismissed)
		expectAsyncToken(t, firstResultCh, "override-unblocks-popup")
		if cp := popup.Instance.GetCurrentPopup(); cp != nil {
			t.Errorf("GetCurrentPopup() = %v, want nil after override", cp)
		}

		// Clearing the override must revert to interactive OAuth because the override token was not cached by ReuseTokenSource.
		store.Clear()
		secondResultCh := startAsyncTokenFetch(server.TokenSource())
		expectPopupEvent(t, events, popup.PopupEventTypeOpened)
		server.resolvedToken <- &oauth2.Token{AccessToken: "fresh-oauth-token", TokenType: "Bearer"}
		expectPopupEvent(t, events, popup.PopupEventTypeDismissed)
		expectAsyncToken(t, secondResultCh, "fresh-oauth-token")
	})
}

type asyncTokenResult struct {
	tok *oauth2.Token
	err error
}

// startAsyncTokenFetch invokes ts.Token() in a goroutine and delivers the outcome on a buffered channel.
func startAsyncTokenFetch(ts oauth2.TokenSource) <-chan asyncTokenResult {
	ch := make(chan asyncTokenResult, 1)
	go func() {
		tok, err := ts.Token()
		ch <- asyncTokenResult{tok: tok, err: err}
	}()
	return ch
}

// expectPopupEvent receives the next popup event and fails the test if its type differs from wantType.
func expectPopupEvent(t *testing.T, events <-chan popup.PopupEvent, wantType popup.PopupEventType) {
	t.Helper()
	ev := <-events
	if ev.Type != wantType {
		t.Fatalf("popup event type = %v, want %v", ev.Type, wantType)
	}
}

// expectAsyncToken receives a token result and verifies it succeeded with wantAccessToken.
func expectAsyncToken(t *testing.T, ch <-chan asyncTokenResult, wantAccessToken string) {
	t.Helper()
	res := <-ch
	if res.err != nil {
		t.Fatalf("TokenSource().Token() unexpected error: %v", res.err)
	}
	if res.tok.AccessToken != wantAccessToken {
		t.Errorf("AccessToken = %q, want %q", res.tok.AccessToken, wantAccessToken)
	}
}

// TestWaitForPopupOpen verifies that waiting for the OAuth popup handles early termination and ignores unrelated events.
func TestWaitForPopupOpen(t *testing.T) {
	const wantURL = "https://accounts.google.com/o/oauth2/auth?state=target"

	testCases := []struct {
		name   string
		setup  func(events chan popup.PopupEvent, popupDone chan struct{})
		wantID string
	}{
		// Ignores non-open events even with matching URL and open events for other URLs before returning the matching popup ID.
		{
			name: "returns popup ID after ignoring dismissed and other-URL events",
			setup: func(events chan popup.PopupEvent, _ chan struct{}) {
				events <- popup.PopupEvent{
					Type: popup.PopupEventTypeDismissed,
					Form: newoauthTokenPopup(wantURL).BuildProtoForm("popup-dismissed"),
				}
				events <- popup.PopupEvent{
					Type: popup.PopupEventTypeOpened,
					Form: newoauthTokenPopup("https://accounts.google.com/o/oauth2/auth?state=other").BuildProtoForm("popup-other"),
				}
				events <- popup.PopupEvent{
					Type: popup.PopupEventTypeOpened,
					Form: newoauthTokenPopup(wantURL).BuildProtoForm("popup-target"),
				}
			},
			wantID: "popup-target",
		},
		// Exits cleanly without blocking when ShowPopup returns early and closes popupDone.
		{
			name: "returns empty string when popupDone closes early",
			setup: func(_ chan popup.PopupEvent, popupDone chan struct{}) {
				close(popupDone)
			},
			wantID: "",
		},
		// Exits cleanly when the popup event subscriber stream closes before any matching popup opens.
		{
			name: "returns empty string when events channel closes",
			setup: func(events chan popup.PopupEvent, _ chan struct{}) {
				close(events)
			},
			wantID: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			events := make(chan popup.PopupEvent, 4)
			popupDone := make(chan struct{})
			tc.setup(events, popupDone)

			gotID := waitForPopupOpen(events, popupDone, wantURL)
			if gotID != tc.wantID {
				t.Errorf("waitForPopupOpen() = %q, want %q", gotID, tc.wantID)
			}
		})
	}
}

// TestOAuthServer_Scopes verifies Scopes returns a defensive copy of configured scopes and handles nil oauthConfig safely.
func TestOAuthServer_Scopes(t *testing.T) {
	testCases := []struct {
		name        string
		oauthConfig *oauth2.Config
		want        []string
	}{
		// Returns a copy of all configured scopes when oauthConfig is populated.
		{
			name: "returns configured scopes",
			oauthConfig: &oauth2.Config{
				Scopes: []string{
					"https://www.googleapis.com/auth/cloud-platform",
					"https://www.googleapis.com/auth/drive.readonly",
				},
			},
			want: []string{
				"https://www.googleapis.com/auth/cloud-platform",
				"https://www.googleapis.com/auth/drive.readonly",
			},
		},
		// Returns nil safely when oauthConfig is nil.
		{
			name:        "returns nil when oauthConfig is nil",
			oauthConfig: nil,
			want:        nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			server := &OAuthServer{oauthConfig: tc.oauthConfig}

			got := server.Scopes()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Scopes() mismatch (-want +got):\n%s", diff)
			}
			if len(got) > 0 {
				got[0] = "mutated-scope"
				if diff := cmp.Diff(tc.want, server.Scopes()); diff != "" {
					t.Errorf("Scopes() did not return a defensive copy (-want +got):\n%s", diff)
				}
			}
		})
	}
}
