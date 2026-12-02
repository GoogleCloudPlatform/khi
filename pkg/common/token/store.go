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
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

var (
	_ TokenStore = (*BasicTokenStore)(nil)

	errTokenRefreshAborted = errors.New("token refresh aborted")
)

// TokenStore manages caching and refreshing of authentication tokens.
type TokenStore interface {
	// GetType returns the token type identifier.
	GetType() string
	// GetToken returns the current token. It can come from cache or newly resolved from TokenResolver.
	GetToken(ctx context.Context) (*Token, error)
	// IsTokenValidityAssured reports whether the cached token is assured to be valid now.
	// Refreshers skip stores whose validity is assured and only refresh tokens that are expired or lack an expiration time.
	IsTokenValidityAssured(ctx context.Context) bool
	// RefreshToken refreshes the token returned from GetToken().
	RefreshToken(ctx context.Context) error
}

// BasicTokenStore manages caching and refreshing of tokens from a TokenResolver.
// It caches the latest resolved token and coalesces concurrent refreshes.
type BasicTokenStore struct {
	tokenType string
	resolver  TokenResolver
	tokenLock sync.RWMutex
	lastToken *Token

	refreshMu       sync.Mutex
	inFlightRefresh *refreshFlight
}

type refreshFlight struct {
	done  chan struct{}
	token *Token
	err   error
}

// NewBasicTokenStore creates a BasicTokenStore for the given tokenType and resolver.
func NewBasicTokenStore(tokenType string, resolver TokenResolver) *BasicTokenStore {
	return &BasicTokenStore{
		tokenType: tokenType,
		resolver:  resolver,
	}
}

// GetType implements TokenStore.
func (b *BasicTokenStore) GetType() string {
	return b.tokenType
}

// GetToken implements TokenStore.
func (b *BasicTokenStore) GetToken(ctx context.Context) (*Token, error) {
	if tok := b.cachedToken(); tok != nil {
		return tok, nil
	}
	return b.resolveToken(ctx, true)
}

// IsTokenValidityAssured implements TokenStore.
func (b *BasicTokenStore) IsTokenValidityAssured(ctx context.Context) bool {
	tok := b.cachedToken()
	return tok != nil && tok.ValidAtLeastUntil.After(time.Now())
}

// RefreshToken implements TokenStore.
// Concurrent RefreshToken calls share a single in-flight resolver call using the initiating caller's context and wait until it completes or ctx is canceled.
func (b *BasicTokenStore) RefreshToken(ctx context.Context) error {
	_, err := b.resolveToken(ctx, false)
	return err
}

func (b *BasicTokenStore) cachedToken() *Token {
	b.tokenLock.RLock()
	defer b.tokenLock.RUnlock()
	return b.lastToken
}

func (b *BasicTokenStore) resolveToken(ctx context.Context, onlyIfMissing bool) (*Token, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.refreshMu.Lock()
	if onlyIfMissing {
		if tok := b.cachedToken(); tok != nil {
			b.refreshMu.Unlock()
			return tok, nil
		}
	}
	if flight := b.inFlightRefresh; flight != nil {
		b.refreshMu.Unlock()
		return waitForRefreshFlight(ctx, flight)
	}
	flight := &refreshFlight{
		done: make(chan struct{}),
		err:  errTokenRefreshAborted,
	}
	b.inFlightRefresh = flight
	b.refreshMu.Unlock()

	defer func() {
		b.refreshMu.Lock()
		b.inFlightRefresh = nil
		close(flight.done)
		b.refreshMu.Unlock()
	}()

	flight.token, flight.err = b.resolveAndStoreToken(ctx)
	return flight.token, flight.err
}

func (b *BasicTokenStore) resolveAndStoreToken(ctx context.Context) (*Token, error) {
	slog.DebugContext(ctx, "Resolving a new token", slog.String("tokenType", b.tokenType))
	tok, err := b.resolver.Resolve(ctx)
	b.tokenLock.Lock()
	defer b.tokenLock.Unlock()
	if err != nil {
		b.lastToken = nil
		return nil, err
	}
	b.lastToken = tok
	return tok, nil
}

func waitForRefreshFlight(ctx context.Context, flight *refreshFlight) (*Token, error) {
	select {
	case <-flight.done:
		return flight.token, flight.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
