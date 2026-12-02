// Copyright 2024 Google LLC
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

package token

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"
)

// TestNewMultiTokenStoreRefresher verifies that NewMultiTokenStoreRefresher initializes the rotation index to zero.
func TestNewMultiTokenStoreRefresher(t *testing.T) {
	refresher := NewMultiTokenStoreRefresher(NewBasicTokenStore("foo", NewSpyTokenResolver()), NewBasicTokenStore("bar", NewSpyTokenResolver()))

	if refresher.nextStoreIndexToRefresh != 0 {
		t.Errorf("got %d, want %d", refresher.nextStoreIndexToRefresh, 0)
	}
}

// TestMultiTokenStoreRefresher_Refresh verifies round-robin token store refresh, skipping stores with assured validity, and error reporting when no store can be refreshed.
func TestMultiTokenStoreRefresher_Refresh(t *testing.T) {
	expireOnFuture := time.Date(2300, time.January, 1, 0, 0, 0, 0, time.UTC)
	testCases := []struct {
		name                         string
		stores                       []TokenStore
		nextStoreIndexToRefreshFirst int
		wantNextStoreIndex           int
		wantRawTokens                []string
		wantErr                      string
	}{
		// Refreshes the first store when starting at index 0 and advances the next index to 1.
		{
			name: "refreshing the first token",
			stores: []TokenStore{
				NewBasicTokenStore("store1", NewSpyTokenResolver(New("foo"), New("bar"))),
				NewBasicTokenStore("store2", NewSpyTokenResolver(New("foo"), New("bar"))),
			},
			nextStoreIndexToRefreshFirst: 0,
			wantNextStoreIndex:           1,
			wantRawTokens: []string{
				"bar", "foo",
			},
		},
		// Refreshes the last store when starting at index 1 and wraps the next index to 0.
		{
			name: "refreshing the last token",
			stores: []TokenStore{
				NewBasicTokenStore("store1", NewSpyTokenResolver(New("foo"), New("bar"))),
				NewBasicTokenStore("store2", NewSpyTokenResolver(New("foo"), New("bar"))),
			},
			nextStoreIndexToRefreshFirst: 1,
			wantNextStoreIndex:           0,
			wantRawTokens: []string{
				"foo", "bar",
			},
		},
		// Skips the first store whose validity is assured and refreshes the second store instead.
		{
			name: "refreshing the last token because the first token is not yet expired",
			stores: []TokenStore{
				NewBasicTokenStore("store1", NewSpyTokenResolver(NewWithExpiry("foo", expireOnFuture), New("bar"))),
				NewBasicTokenStore("store2", NewSpyTokenResolver(New("foo"), New("bar"))),
			},
			nextStoreIndexToRefreshFirst: 0,
			wantNextStoreIndex:           0,
			wantRawTokens: []string{
				"foo", "bar",
			},
		},
		// Returns an error when all stores hold tokens with assured validity.
		{
			name: "return error when all store has valid tokens",
			stores: []TokenStore{
				NewBasicTokenStore("store1", NewSpyTokenResolver(NewWithExpiry("foo", expireOnFuture))),
				NewBasicTokenStore("store2", NewSpyTokenResolver(NewWithExpiry("foo", expireOnFuture))),
			},
			wantErr:                      "no token store available to refresh",
			nextStoreIndexToRefreshFirst: 0,
			wantNextStoreIndex:           0,
			wantRawTokens:                []string{"foo", "foo"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			refresher := NewMultiTokenStoreRefresher(tc.stores...)
			refresher.nextStoreIndexToRefresh = tc.nextStoreIndexToRefreshFirst
			collectRawTokens(t, tc.stores)

			err := refresher.Refresh(context.Background())

			var gotErr string
			if err != nil {
				gotErr = err.Error()
			}
			if gotErr != tc.wantErr {
				t.Fatalf("Refresh() error = %q, want %q", gotErr, tc.wantErr)
			}
			if refresher.nextStoreIndexToRefresh != tc.wantNextStoreIndex {
				t.Errorf("nextStoreIndexToRefresh = %d, want %d", refresher.nextStoreIndexToRefresh, tc.wantNextStoreIndex)
			}
			gotRawTokens := collectRawTokens(t, tc.stores)
			if diff := cmp.Diff(tc.wantRawTokens, gotRawTokens); diff != "" {
				t.Errorf("refreshed tokens mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestMultiTokenStoreRefresher_RefreshFallbackAndLogs verifies that a failing rotated store logs its own tokenType and falls back to the next healthy store.
func TestMultiTokenStoreRefresher_RefreshFallbackAndLogs(t *testing.T) {
	stores := []TokenStore{
		NewBasicTokenStore("primary", NewSpyTokenResolver(New("initial-0"), New("refreshed-0"))),
		NewBasicTokenStore("secondary", NewSpyTokenResolver(New("initial-1"))),
	}
	refresher := NewMultiTokenStoreRefresher(stores...)
	refresher.nextStoreIndexToRefresh = 1
	collectRawTokens(t, stores)

	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() {
		slog.SetDefault(prevLogger)
	})

	err := refresher.Refresh(context.Background())

	if err != nil {
		t.Fatalf("Refresh() unexpected error: %v", err)
	}
	if refresher.nextStoreIndexToRefresh != 1 {
		t.Errorf("nextStoreIndexToRefresh = %d, want 1", refresher.nextStoreIndexToRefresh)
	}
	tok, err := stores[0].GetToken(context.Background())
	if err != nil {
		t.Fatalf("stores[0].GetToken() unexpected error: %v", err)
	}
	if tok.RawToken != "refreshed-0" {
		t.Errorf("stores[0].GetToken().RawToken = %q, want %q", tok.RawToken, "refreshed-0")
	}
	if !strings.Contains(logBuf.String(), `msg="Failed to refresh token store; skipping" tokenType=secondary`) {
		t.Errorf("debug logs = %q, want failure record for tokenType=secondary", logBuf.String())
	}
}

// TestMultiTokenStoreRefresher_RefreshAllFail verifies that Refresh invokes each store once and joins all store errors when every refresh fails.
func TestMultiTokenStoreRefresher_RefreshAllFail(t *testing.T) {
	errFirst := errors.New("first store failed")
	errSecond := errors.New("second store failed")
	var firstCalls, secondCalls int
	refresher := NewMultiTokenStoreRefresher(
		NewBasicTokenStore("store1", &funcTokenResolver{
			resolve: func(context.Context) (*Token, error) {
				firstCalls++
				return nil, errFirst
			},
		}),
		NewBasicTokenStore("store2", &funcTokenResolver{
			resolve: func(context.Context) (*Token, error) {
				secondCalls++
				return nil, errSecond
			},
		}),
	)

	err := refresher.Refresh(context.Background())

	assertWrappedErrors(t, err, []error{errFirst, errSecond})
	if firstCalls != 1 {
		t.Errorf("first store calls = %d, want 1", firstCalls)
	}
	if secondCalls != 1 {
		t.Errorf("second store calls = %d, want 1", secondCalls)
	}
}

// TestMultiTokenStoreRefresher_RefreshEmpty verifies that Refresh returns an error cleanly when no token stores are configured.
func TestMultiTokenStoreRefresher_RefreshEmpty(t *testing.T) {
	refresher := NewMultiTokenStoreRefresher()

	err := refresher.Refresh(context.Background())

	var gotErr string
	if err != nil {
		gotErr = err.Error()
	}
	if gotErr != "no token store available to refresh" {
		t.Errorf("Refresh() on empty refresher error = %q, want %q", gotErr, "no token store available to refresh")
	}
}

// TestMultiTokenStoreRefresher_RefreshContextCanceled verifies that Refresh returns ctx.Err() without invoking any store when ctx is pre-canceled.
func TestMultiTokenStoreRefresher_RefreshContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	firstCalls, secondCalls := 0, 0
	refresher := NewMultiTokenStoreRefresher(
		NewBasicTokenStore("store1", &funcTokenResolver{
			resolve: func(context.Context) (*Token, error) {
				firstCalls++
				return nil, errors.New("first failed")
			},
		}),
		NewBasicTokenStore("store2", &funcTokenResolver{
			resolve: func(context.Context) (*Token, error) {
				secondCalls++
				return New("unused"), nil
			},
		}),
	)

	err := refresher.Refresh(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Refresh() error = %v, want context.Canceled", err)
	}
	if firstCalls != 0 {
		t.Errorf("first store calls = %d, want 0", firstCalls)
	}
	if secondCalls != 0 {
		t.Errorf("second store calls = %d, want 0", secondCalls)
	}
	if refresher.nextStoreIndexToRefresh != 0 {
		t.Errorf("nextStoreIndexToRefresh = %d, want 0", refresher.nextStoreIndexToRefresh)
	}
}

// TestMultiTokenStoreRefresher_RefreshCanceledAfterFirstFailure verifies that Refresh stops without invoking subsequent stores when ctx becomes canceled after a failure.
func TestMultiTokenStoreRefresher_RefreshCanceledAfterFirstFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	firstCalls, secondCalls := 0, 0
	refresher := NewMultiTokenStoreRefresher(
		NewBasicTokenStore("store1", &funcTokenResolver{
			resolve: func(context.Context) (*Token, error) {
				firstCalls++
				cancel()
				return nil, errors.New("first failed")
			},
		}),
		NewBasicTokenStore("store2", &funcTokenResolver{
			resolve: func(context.Context) (*Token, error) {
				secondCalls++
				return New("unused"), nil
			},
		}),
	)

	err := refresher.Refresh(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Refresh() error = %v, want context.Canceled", err)
	}
	if firstCalls != 1 {
		t.Errorf("first store calls = %d, want 1", firstCalls)
	}
	if secondCalls != 0 {
		t.Errorf("second store calls = %d, want 0", secondCalls)
	}
	if refresher.nextStoreIndexToRefresh != 1 {
		t.Errorf("nextStoreIndexToRefresh = %d, want 1", refresher.nextStoreIndexToRefresh)
	}
}

// TestMultiTokenStoreRefresher_RefreshConcurrent verifies that concurrent Refresh calls rotate across independent stores without blocking one another.
func TestMultiTokenStoreRefresher_RefreshConcurrent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		resolver0 := &blockingTokenResolver{started: make(chan struct{}), release: make(chan struct{}), token: New("tok-0")}
		resolver1 := &blockingTokenResolver{started: make(chan struct{}), release: make(chan struct{}), token: New("tok-1")}
		refresher := NewMultiTokenStoreRefresher(
			NewBasicTokenStore("store0", resolver0),
			NewBasicTokenStore("store1", resolver1),
		)

		errCh := make(chan error, 2)
		go func() { errCh <- refresher.Refresh(t.Context()) }()
		go func() { errCh <- refresher.Refresh(t.Context()) }()

		<-resolver0.started
		<-resolver1.started
		synctest.Wait()

		close(resolver0.release)
		close(resolver1.release)
		for range 2 {
			if err := <-errCh; err != nil {
				t.Errorf("concurrent Refresh() unexpected error: %v", err)
			}
		}
	})
}

// TestMultiTokenStoreRefresher_RefreshConcurrentFallback verifies race-free fallback across failing and healthy stores under concurrent Refresh calls.
func TestMultiTokenStoreRefresher_RefreshConcurrentFallback(t *testing.T) {
	concurrency, iterations := 16, 10
	if testing.Short() {
		concurrency, iterations = 4, 3
	}
	refresher := NewMultiTokenStoreRefresher(
		NewBasicTokenStore("failing", &funcTokenResolver{
			resolve: func(context.Context) (*Token, error) { return nil, errors.New("always fails") },
		}),
		NewBasicTokenStore("healthy", &funcTokenResolver{
			resolve: func(context.Context) (*Token, error) { return New("ok"), nil },
		}),
	)

	errCh := make(chan error, concurrency*iterations)
	var wg sync.WaitGroup
	for range concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range iterations {
				errCh <- refresher.Refresh(context.Background())
			}
		}()
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			t.Errorf("concurrent Refresh() with healthy fallback unexpected error: %v", err)
		}
	}
}

func collectRawTokens(t *testing.T, stores []TokenStore) []string {
	t.Helper()
	tokens := make([]string, len(stores))
	for i, s := range stores {
		tok, err := s.GetToken(context.Background())
		if err != nil {
			t.Fatalf("stores[%d].GetToken() unexpected error: %v", i, err)
		}
		tokens[i] = tok.RawToken
	}
	return tokens
}
