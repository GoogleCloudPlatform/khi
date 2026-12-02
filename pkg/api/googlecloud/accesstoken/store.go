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

package accesstoken

import (
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/oauth2"
)

var (
	// ErrInvalidAccessToken indicates that a submitted access token is empty or contains whitespace or control characters.
	ErrInvalidAccessToken = errors.New("access token must not be empty or contain whitespace or control characters")

	errNoOverrideToken = errors.New("no runtime override access token is currently set")

	_ oauth2.TokenSource = (*storeTokenSource)(nil)
)

// Status describes the non-secret runtime state of an access token override store.
type Status struct {
	// Overridden reports whether a runtime override access token is currently active.
	Overridden bool
	// UpdatedAt holds the UTC timestamp of the last successful Update call, or zero when not overridden.
	UpdatedAt time.Time
	// Version monotonically increases whenever the active override token is updated or cleared.
	Version uint64
}

// Store holds an optional process-wide Google Cloud OAuth2 access token override in memory.
type Store struct {
	mu        sync.RWMutex
	token     string
	updatedAt time.Time
	version   uint64
	updatedCh chan struct{}
	nowFunc   func() time.Time
}

type storeTokenSource struct {
	store *Store
}

// NewStore creates an empty Store ready to accept runtime access token overrides.
func NewStore() *Store {
	return &Store{
		updatedCh: make(chan struct{}),
		nowFunc:   time.Now,
	}
}

// Update trims surrounding whitespace from rawToken, validates its format, stores it as the active override, and notifies waiters.
func (s *Store) Update(rawToken string) error {
	cleaned, err := sanitizeAndValidate(rawToken)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.token = cleaned
	s.updatedAt = s.nowFunc().UTC()
	s.version++
	close(s.updatedCh)
	s.updatedCh = make(chan struct{})
	return nil
}

// Clear removes the active override token and advances Version when an override was present.
func (s *Store) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.token == "" {
		return
	}
	s.token = ""
	s.updatedAt = time.Time{}
	s.version++
}

// Status returns a snapshot of the current non-secret override state.
func (s *Store) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return Status{
		Overridden: s.token != "",
		UpdatedAt:  s.updatedAt,
		Version:    s.version,
	}
}

// Version returns the monotonic counter incremented on every token update or active clear.
func (s *Store) Version() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.version
}

// Snapshot atomically returns the active override token, whether an override is active, and a channel closed on the next Update.
func (s *Store) Snapshot() (*oauth2.Token, bool, <-chan struct{}) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.token == "" {
		return nil, false, s.updatedCh
	}
	return &oauth2.Token{
		AccessToken: s.token,
		TokenType:   "Bearer",
	}, true, s.updatedCh
}

// TokenSource returns an oauth2.TokenSource that reads the latest override token from s on each call.
func (s *Store) TokenSource() oauth2.TokenSource {
	return &storeTokenSource{store: s}
}

// Token implements oauth2.TokenSource by returning the active override token or an error when cleared.
func (ts *storeTokenSource) Token() (*oauth2.Token, error) {
	tok, overridden, _ := ts.store.Snapshot()
	if !overridden {
		return nil, errNoOverrideToken
	}
	return tok, nil
}

// sanitizeAndValidate trims outer whitespace and rejects empty strings or tokens containing internal whitespace or control characters.
func sanitizeAndValidate(rawToken string) (string, error) {
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" {
		return "", ErrInvalidAccessToken
	}
	for _, r := range trimmed {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", ErrInvalidAccessToken
		}
	}
	return trimmed, nil
}
