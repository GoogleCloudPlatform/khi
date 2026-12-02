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
	"fmt"
	"log/slog"
	"sync"
)

var _ TokenRefresher = (*MultiTokenStoreRefresher)(nil)

// TokenRefresher refreshes expired or invalid authentication tokens.
type TokenRefresher interface {
	// Refresh attempts to obtain a new valid token.
	Refresh(ctx context.Context) error
}

// MultiTokenStoreRefresher implements TokenRefresher by rotating refresh attempts across multiple stores.
// It skips stores whose current token validity is assured and coordinates index rotation safely across concurrent calls.
type MultiTokenStoreRefresher struct {
	mu                      sync.Mutex
	tokenStores             []TokenStore
	nextStoreIndexToRefresh int
}

// NewMultiTokenStoreRefresher creates a MultiTokenStoreRefresher rotating across tokenStores.
func NewMultiTokenStoreRefresher(tokenStores ...TokenStore) *MultiTokenStoreRefresher {
	return &MultiTokenStoreRefresher{
		tokenStores: tokenStores,
	}
}

// Refresh implements TokenRefresher.
// It rotates across stores starting from the next unvisited index, skipping stores whose token validity is assured,
// and returns early with ctx.Err() if ctx is canceled before entry or after a failed refresh.
func (m *MultiTokenStoreRefresher) Refresh(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(m.tokenStores) == 0 {
		return errors.New("no token store available to refresh")
	}

	start := m.claimStartIndex()
	var refreshErrs []error
	for offset := range len(m.tokenStores) {
		idx := (start + offset) % len(m.tokenStores)
		if idx != start {
			m.advanceNextIndex(idx)
		}
		store := m.tokenStores[idx]
		if store.IsTokenValidityAssured(ctx) {
			slog.DebugContext(ctx, "Token is still valid; skipping refresh", slog.String("tokenType", store.GetType()))
			continue
		}
		err := store.RefreshToken(ctx)
		if err == nil {
			return nil
		}
		slog.DebugContext(ctx, "Failed to refresh token store; skipping", slog.String("tokenType", store.GetType()), slog.Any("error", err))
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		refreshErrs = append(refreshErrs, err)
	}
	if len(refreshErrs) > 0 {
		return fmt.Errorf("failed to refresh any token store: %w", errors.Join(refreshErrs...))
	}
	return errors.New("no token store available to refresh")
}

func (m *MultiTokenStoreRefresher) claimStartIndex() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	start := m.nextStoreIndexToRefresh
	m.nextStoreIndexToRefresh = (start + 1) % len(m.tokenStores)
	return start
}

func (m *MultiTokenStoreRefresher) advanceNextIndex(visited int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextStoreIndexToRefresh = (visited + 1) % len(m.tokenStores)
}
