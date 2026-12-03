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
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/oauth2"
)

// TestStore_InitialState verifies that a newly created Store reports no active override and initializes its update channel.
func TestStore_InitialState(t *testing.T) {
	store := NewStore()

	gotStatus := store.Status()
	gotToken, gotOverridden, gotCh := store.Snapshot()

	wantStatus := Status{
		Overridden: false,
		UpdatedAt:  time.Time{},
		Version:    0,
	}
	if diff := cmp.Diff(wantStatus, gotStatus); diff != "" {
		t.Errorf("Status() mismatch (-want +got):\n%s", diff)
	}
	if store.Version() != 0 {
		t.Errorf("Version() = %d, want 0", store.Version())
	}
	if gotOverridden || gotToken != nil {
		t.Errorf("Snapshot() = (%v, %v), want (nil, false)", gotToken, gotOverridden)
	}
	if gotCh == nil {
		t.Error("Snapshot() returned nil update channel, want non-nil")
	}
}

// TestStore_UpdateValid verifies that Update trims outer whitespace, stores valid tokens, advances Version, and closes the update channel.
func TestStore_UpdateValid(t *testing.T) {
	fixedTime := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

	type validOutcome struct {
		Status     Status
		Token      *oauth2.Token
		Overridden bool
	}

	testCases := []struct {
		name     string
		rawToken string
		want     validOutcome
	}{
		// Stores a plain token verbatim and marks the store overridden with version 1.
		{
			name:     "valid plain token",
			rawToken: "ya29.valid-token-value",
			want: validOutcome{
				Status: Status{
					Overridden: true,
					UpdatedAt:  fixedTime,
					Version:    1,
				},
				Token: &oauth2.Token{
					AccessToken: "ya29.valid-token-value",
					TokenType:   "Bearer",
				},
				Overridden: true,
			},
		},
		// Trims leading spaces and trailing newline as produced by gcloud auth print-access-token.
		{
			name:     "trims leading and trailing whitespace and newline",
			rawToken: "  ya29.trimmed-token\r\n",
			want: validOutcome{
				Status: Status{
					Overridden: true,
					UpdatedAt:  fixedTime,
					Version:    1,
				},
				Token: &oauth2.Token{
					AccessToken: "ya29.trimmed-token",
					TokenType:   "Bearer",
				},
				Overridden: true,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := NewStore()
			store.nowFunc = func() time.Time { return fixedTime }
			_, _, chBefore := store.Snapshot()

			err := store.Update(tc.rawToken)

			if err != nil {
				t.Fatalf("Update() unexpected error: %v", err)
			}
			select {
			case <-chBefore:
			default:
				t.Error("Update() did not close previous update channel")
			}
			tok, overridden, _ := store.Snapshot()
			got := validOutcome{
				Status:     store.Status(),
				Token:      tok,
				Overridden: overridden,
			}
			if diff := cmp.Diff(tc.want, got, cmpopts.IgnoreUnexported(oauth2.Token{})); diff != "" {
				t.Errorf("Store state mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestStore_UpdateInvalid verifies that Update rejects empty or malformed tokens without modifying state, notifying waiters, or leaking secrets.
func TestStore_UpdateInvalid(t *testing.T) {
	testCases := []struct {
		name     string
		rawToken string
	}{
		// Rejects an empty string without changing store state or version.
		{
			name:     "empty token",
			rawToken: "",
		},
		// Rejects a whitespace-only token without changing store state or version.
		{
			name:     "whitespace-only token",
			rawToken: " \t\r\n ",
		},
		// Rejects a token containing embedded spaces without echoing the secret value in the error.
		{
			name:     "token with internal space",
			rawToken: "secret-part-one secret-part-two",
		},
		// Rejects a token containing ASCII control characters.
		{
			name:     "token with control character",
			rawToken: "secret-prefix\x00secret-suffix",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := NewStore()
			_, _, chBefore := store.Snapshot()

			err := store.Update(tc.rawToken)

			if !errors.Is(err, ErrInvalidAccessToken) {
				t.Fatalf("Update() error = %v, want %v", err, ErrInvalidAccessToken)
			}
			if trimmed := strings.TrimSpace(tc.rawToken); trimmed != "" && strings.Contains(err.Error(), trimmed) {
				t.Errorf("Update() error leaked raw token content: %q", err.Error())
			}
			select {
			case <-chBefore:
				t.Error("Update() closed update channel on validation failure")
			default:
			}
			if diff := cmp.Diff(Status{}, store.Status()); diff != "" {
				t.Errorf("Status() changed after invalid Update (-want +got):\n%s", diff)
			}
		})
	}
}

// TestStore_OverwriteAndClear verifies token replacement, version advancement, Clear idempotency, and Snapshot behavior.
func TestStore_OverwriteAndClear(t *testing.T) {
	t1 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(5 * time.Minute)
	currentTime := t1

	store := NewStore()
	store.nowFunc = func() time.Time { return currentTime }

	// Clearing an already-empty store is a no-op and does not bump Version.
	store.Clear()
	if store.Version() != 0 {
		t.Fatalf("Version() after empty Clear() = %d, want 0", store.Version())
	}

	if err := store.Update("tok-1"); err != nil {
		t.Fatalf("Update(tok-1) unexpected error: %v", err)
	}
	tok1, overridden1, chBeforeSecond := store.Snapshot()
	if !overridden1 {
		t.Fatal("Snapshot() overridden = false after first update, want true")
	}
	if diff := cmp.Diff(&oauth2.Token{AccessToken: "tok-1", TokenType: "Bearer"}, tok1, cmpopts.IgnoreUnexported(oauth2.Token{})); diff != "" {
		t.Errorf("first token mismatch (-want +got):\n%s", diff)
	}

	// Overwriting replaces the token, updates UpdatedAt, and advances Version.
	currentTime = t2
	if err := store.Update("tok-2"); err != nil {
		t.Fatalf("Update(tok-2) unexpected error: %v", err)
	}
	select {
	case <-chBeforeSecond:
	default:
		t.Error("second Update() did not close previous update channel")
	}
	tok2, overridden2, _ := store.Snapshot()
	if !overridden2 {
		t.Fatal("Snapshot() overridden = false after second update, want true")
	}
	if diff := cmp.Diff(&oauth2.Token{AccessToken: "tok-2", TokenType: "Bearer"}, tok2, cmpopts.IgnoreUnexported(oauth2.Token{})); diff != "" {
		t.Errorf("second token mismatch (-want +got):\n%s", diff)
	}
	wantOverwrittenStatus := Status{Overridden: true, UpdatedAt: t2, Version: 2}
	if diff := cmp.Diff(wantOverwrittenStatus, store.Status()); diff != "" {
		t.Errorf("Status() after overwrite mismatch (-want +got):\n%s", diff)
	}

	// Invalid update must preserve existing override token and version.
	if err := store.Update("bad token"); !errors.Is(err, ErrInvalidAccessToken) {
		t.Fatalf("Update(bad token) error = %v, want %v", err, ErrInvalidAccessToken)
	}
	if diff := cmp.Diff(wantOverwrittenStatus, store.Status()); diff != "" {
		t.Errorf("Status() changed after invalid Update (-want +got):\n%s", diff)
	}

	// Clear removes override, resets UpdatedAt, increments Version, and clears Snapshot.
	store.Clear()
	wantClearedStatus := Status{Overridden: false, UpdatedAt: time.Time{}, Version: 3}
	if diff := cmp.Diff(wantClearedStatus, store.Status()); diff != "" {
		t.Errorf("Status() after Clear() mismatch (-want +got):\n%s", diff)
	}
	if tok, overridden, _ := store.Snapshot(); overridden || tok != nil {
		t.Errorf("Snapshot() after Clear() = (%v, %v), want (nil, false)", tok, overridden)
	}

	// Repeated Clear is idempotent and does not advance Version further.
	store.Clear()
	if store.Version() != 3 {
		t.Errorf("Version() after repeated Clear() = %d, want 3", store.Version())
	}
}

// TestStore_ConcurrentAccess verifies race-free concurrent Update, Clear, Status, Version, and Snapshot invariants.
func TestStore_ConcurrentAccess(t *testing.T) {
	iterations, workers := 200, 16
	if testing.Short() {
		iterations, workers = 20, 8
	}

	store := NewStore()
	var wg sync.WaitGroup

	for w := range workers {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			runConcurrentStoreWorker(t, store, workerID, iterations)
		}(w)
	}

	wg.Wait()

	updatesPerWorker := (iterations + 2) / 3
	clearsPerWorker := (iterations + 1) / 3
	minVersion := uint64(workers * updatesPerWorker)
	maxVersion := uint64(workers * (updatesPerWorker + clearsPerWorker))

	finalStatus := store.Status()
	finalVersion := store.Version()
	if finalStatus.Version != finalVersion {
		t.Errorf("Status().Version = %d, Version() = %d, want equal after workers stop", finalStatus.Version, finalVersion)
	}
	if finalVersion < minVersion || finalVersion > maxVersion {
		t.Errorf("Version() = %d, want in [%d, %d]", finalVersion, minVersion, maxVersion)
	}
	tok, overridden, ch := store.Snapshot()
	if ch == nil || overridden != finalStatus.Overridden || overridden != (tok != nil) || finalStatus.Overridden == finalStatus.UpdatedAt.IsZero() {
		t.Errorf("final state inconsistent: Status()=%+v, Snapshot()=(tok=%v, overridden=%v, chNil=%v)", finalStatus, tok, overridden, ch == nil)
	}
}

// runConcurrentStoreWorker exercises Store mutations and reads while asserting per-goroutine monotonicity and snapshot consistency.
func runConcurrentStoreWorker(t *testing.T, store *Store, workerID, iterations int) {
	t.Helper()
	var prevVersion uint64
	for i := range iterations {
		switch i % 3 {
		case 0:
			if err := store.Update(fmt.Sprintf("tok-%d-%d", workerID, i)); err != nil {
				t.Errorf("Update() unexpected error: %v", err)
			}
		case 1:
			store.Clear()
		}

		st := store.Status()
		if st.Overridden == st.UpdatedAt.IsZero() {
			t.Errorf("inconsistent Status() = %+v: Overridden must match non-zero UpdatedAt", st)
		}
		if st.Version < prevVersion {
			t.Errorf("Status().Version regressed: %d < %d", st.Version, prevVersion)
		}
		prevVersion = st.Version

		v := store.Version()
		if v < prevVersion {
			t.Errorf("Version() regressed: %d < %d", v, prevVersion)
		}
		prevVersion = v

		assertValidStoreSnapshot(t, store)
	}
}

// assertValidStoreSnapshot verifies internal consistency of a single Store.Snapshot return value.
func assertValidStoreSnapshot(t *testing.T, store *Store) {
	t.Helper()
	tok, overridden, ch := store.Snapshot()
	if ch == nil {
		t.Error("Snapshot() returned nil update channel")
	}
	if overridden != (tok != nil) {
		t.Errorf("Snapshot() inconsistent: overridden=%v, token=%v", overridden, tok)
		return
	}
	if overridden && (!strings.HasPrefix(tok.AccessToken, "tok-") || tok.TokenType != "Bearer") {
		t.Errorf("Snapshot() returned unexpected token: %+v", tok)
	}
}
