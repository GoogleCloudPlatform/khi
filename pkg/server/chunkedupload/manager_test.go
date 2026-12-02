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

package chunkedupload

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/ttlcleaner"
)

type stubTokenGenerator struct {
	tokens []string
	idx    int
}

// TestChunkSessionManager_Lifecycle verifies session creation, sequential chunk writes, finalization, and post-finalize lookup failure.
func TestChunkSessionManager_Lifecycle(t *testing.T) {
	tempDir := t.TempDir()
	manager := NewChunkSessionManager(tempDir, WithSessionTTL(time.Minute))
	defer manager.Close()

	totalSize := int64(10)
	session, err := manager.StartSession("test.log", totalSize)
	if err != nil {
		t.Fatalf("StartSession() failed: %v", err)
	}

	// 1. Write first chunk: bytes [0, 5).
	received, err := manager.WriteChunk(session.Token, 0, []byte("hello"))
	if err != nil {
		t.Fatalf("WriteChunk(0) failed: %v", err)
	}
	if received != 5 {
		t.Errorf("WriteChunk(0) received = %d, want 5", received)
	}

	// 2. Write second chunk: bytes [5, 10).
	received, err = manager.WriteChunk(session.Token, 5, []byte("world"))
	if err != nil {
		t.Fatalf("WriteChunk(5) failed: %v", err)
	}
	if received != 10 {
		t.Errorf("WriteChunk(5) received = %d, want 10", received)
	}

	// 3. Finalize session.
	destPath := filepath.Join(tempDir, "final.log")
	finalPath, err := manager.FinalizeSession(session.Token, destPath)
	if err != nil {
		t.Fatalf("FinalizeSession() failed: %v", err)
	}

	if finalPath != destPath {
		t.Errorf("FinalizeSession() path = %q, want %q", finalPath, destPath)
	}

	content, err := os.ReadFile(destPath)
	if err != nil {
		t.Fatalf("failed to read finalized file: %v", err)
	}
	if string(content) != "helloworld" {
		t.Errorf("finalized content = %q, want %q", string(content), "helloworld")
	}

	// Finalized session should no longer exist.
	_, err = manager.WriteChunk(session.Token, 0, []byte("extra"))
	if !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound after finalization, got %v", err)
	}
}

// TestChunkSessionManager_WriteChunkErrors verifies validation errors returned by WriteChunk.
func TestChunkSessionManager_WriteChunkErrors(t *testing.T) {
	tempDir := t.TempDir()
	manager := NewChunkSessionManager(tempDir, WithMaxChunkSize(10))
	defer manager.Close()

	session, err := manager.StartSession("test.log", 20)
	if err != nil {
		t.Fatalf("StartSession() failed: %v", err)
	}

	testCases := []struct {
		name    string
		token   string
		offset  int64
		data    []byte
		wantErr error
	}{
		// Rejects writes for an unknown session token.
		{
			name:    "unknown session",
			token:   "non-existent-token",
			offset:  0,
			data:    []byte("a"),
			wantErr: ErrSessionNotFound,
		},
		// Rejects a chunk larger than the configured maximum chunk size.
		{
			name:    "chunk too large",
			token:   session.Token,
			offset:  0,
			data:    []byte("12345678901"), // 11 bytes > max 10.
			wantErr: ErrChunkSizeTooLarge,
		},
		// Rejects a negative byte offset.
		{
			name:    "negative offset",
			token:   session.Token,
			offset:  -1,
			data:    []byte("a"),
			wantErr: ErrInvalidOffset,
		},
		// Rejects an empty chunk payload.
		{
			name:    "empty data",
			token:   session.Token,
			offset:  0,
			data:    []byte{},
			wantErr: ErrEmptyChunkData,
		},
		// Rejects an offset past the session total size.
		{
			name:    "offset exceeds total size",
			token:   session.Token,
			offset:  25,
			data:    []byte("a"),
			wantErr: ErrInvalidOffset,
		},
		// Rejects a chunk whose offset plus length crosses total size even when offset < total size.
		{
			name:    "offset plus length exceeds total size",
			token:   session.Token,
			offset:  18,
			data:    []byte("abc"),
			wantErr: ErrInvalidOffset,
		},
		// Rejects an extreme offset near math.MaxInt64 without integer overflow.
		{
			name:    "offset near math.MaxInt64 does not overflow",
			token:   session.Token,
			offset:  math.MaxInt64 - 1,
			data:    []byte("a"),
			wantErr: ErrInvalidOffset,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := manager.WriteChunk(tc.token, tc.offset, tc.data)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("WriteChunk() error mismatch: want error is %v, got %v", tc.wantErr, err)
			}
		})
	}
}

// TestChunkSessionManager_AbortSession verifies temporary file removal and repeated-abort error handling.
func TestChunkSessionManager_AbortSession(t *testing.T) {
	tempDir := t.TempDir()
	manager := NewChunkSessionManager(tempDir)
	defer manager.Close()

	session, err := manager.StartSession("test.log", 10)
	if err != nil {
		t.Fatalf("StartSession() failed: %v", err)
	}

	tempFile := session.TempFilePath
	if _, err := os.Stat(tempFile); os.IsNotExist(err) {
		t.Fatalf("expected temp file to exist: %s", tempFile)
	}

	err = manager.AbortSession(session.Token)
	if err != nil {
		t.Fatalf("AbortSession() failed: %v", err)
	}

	if _, err := os.Stat(tempFile); !os.IsNotExist(err) {
		t.Errorf("expected temp file to be deleted after abort, but it exists")
	}

	// Aborting again should return ErrSessionNotFound.
	err = manager.AbortSession(session.Token)
	if !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound on second abort, got %v", err)
	}
}

// TestNewChunkSessionManager_OptionsAndDefaults verifies default upload directory fallback and manager options.
func TestNewChunkSessionManager_OptionsAndDefaults(t *testing.T) {
	// Verifies empty uploadDir falls back to os.TempDir.
	t.Run("empty uploadDir defaults to system temp dir", func(t *testing.T) {
		manager := NewChunkSessionManager("")
		defer manager.Close()

		session, err := manager.StartSession("default-dir.log", 10)
		if err != nil {
			t.Fatalf("StartSession() failed: %v", err)
		}

		gotDir := filepath.Dir(session.TempFilePath)
		wantDir := filepath.Clean(os.TempDir())
		if gotDir != wantDir {
			t.Errorf("temp file dir = %q, want %q", gotDir, wantDir)
		}
	})

	// Verifies WithSuggestedChunkSize and WithTokenGenerator configure the manager.
	t.Run("options configure suggested chunk size and token generator", func(t *testing.T) {
		manager := NewChunkSessionManager(
			t.TempDir(),
			WithSuggestedChunkSize(1024),
			WithTokenGenerator(&stubTokenGenerator{tokens: []string{"custom-token"}}),
		)
		defer manager.Close()

		session, err := manager.StartSession("custom.log", 10)
		if err != nil {
			t.Fatalf("StartSession() failed: %v", err)
		}

		if got := manager.SuggestedChunkSize(); got != 1024 {
			t.Errorf("SuggestedChunkSize() = %d, want 1024", got)
		}
		if session.Token != "custom-token" {
			t.Errorf("session.Token = %q, want %q", session.Token, "custom-token")
		}
	})
}

// TestChunkSessionManager_StartSessionErrors verifies invalid totalSize errors in StartSession.
func TestChunkSessionManager_StartSessionErrors(t *testing.T) {
	testCases := []struct {
		name      string
		totalSize int64
		wantErr   error
	}{
		// Rejects zero total size with ErrInvalidTotalSize.
		{
			name:      "zero total size",
			totalSize: 0,
			wantErr:   ErrInvalidTotalSize,
		},
		// Rejects negative total size with ErrInvalidTotalSize.
		{
			name:      "negative total size",
			totalSize: -10,
			wantErr:   ErrInvalidTotalSize,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			manager := NewChunkSessionManager(t.TempDir())
			defer manager.Close()

			_, err := manager.StartSession("test.log", tc.totalSize)

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("StartSession() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

// TestChunkSessionManager_StartSessionDirectoryError verifies StartSession returns an error when uploadDir creation is blocked.
func TestChunkSessionManager_StartSessionDirectoryError(t *testing.T) {
	blockingFile := filepath.Join(t.TempDir(), "blocking-file")
	if err := os.WriteFile(blockingFile, []byte("x"), 0600); err != nil {
		t.Fatalf("failed to create blocking file: %v", err)
	}
	manager := NewChunkSessionManager(blockingFile)
	defer manager.Close()

	_, err := manager.StartSession("test.log", 10)

	if err == nil || !strings.Contains(err.Error(), "failed to create upload directory") {
		t.Errorf("StartSession() error = %v, want substring %q", err, "failed to create upload directory")
	}
}

// TestChunkSessionManager_StartSessionTokenCollision verifies duplicate token generation returns an error without overwriting or leaking temp files.
func TestChunkSessionManager_StartSessionTokenCollision(t *testing.T) {
	uploadDir := t.TempDir()
	manager := NewChunkSessionManager(
		uploadDir,
		WithTokenGenerator(&stubTokenGenerator{tokens: []string{"dup-token", "dup-token"}}),
	)
	defer manager.Close()

	first, err := manager.StartSession("first.log", 10)
	if err != nil {
		t.Fatalf("first StartSession() failed: %v", err)
	}

	second, err := manager.StartSession("second.log", 20)

	if err == nil || !strings.Contains(err.Error(), "collision") {
		t.Errorf("second StartSession() error = %v, want collision error", err)
	}
	if second != nil {
		t.Errorf("second StartSession() returned session %+v, want nil", second)
	}
	entries, err := os.ReadDir(uploadDir)
	if err != nil {
		t.Fatalf("os.ReadDir() failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(first.TempFilePath) {
		t.Errorf("uploadDir entries = %v, want only %q", entries, filepath.Base(first.TempFilePath))
	}
	received, err := manager.WriteChunk(first.Token, 0, []byte("0123456789"))
	if err != nil {
		t.Fatalf("WriteChunk() on first session failed: %v", err)
	}
	if received != 10 {
		t.Errorf("WriteChunk() received = %d, want 10", received)
	}
	finalPath, err := manager.FinalizeSession(first.Token, "")
	if err != nil {
		t.Fatalf("FinalizeSession() on first session failed: %v", err)
	}
	content, err := os.ReadFile(finalPath)
	if err != nil {
		t.Fatalf("os.ReadFile() failed: %v", err)
	}
	if string(content) != "0123456789" {
		t.Errorf("finalized content = %q, want %q", string(content), "0123456789")
	}
}

// TestChunkSessionManager_WriteChunkExactBoundaries verifies chunks matching maxChunkSize up to totalSize assemble cleanly.
func TestChunkSessionManager_WriteChunkExactBoundaries(t *testing.T) {
	tempDir := t.TempDir()
	manager := NewChunkSessionManager(tempDir, WithMaxChunkSize(5))
	defer manager.Close()
	session, err := manager.StartSession("boundary.log", 10)
	if err != nil {
		t.Fatalf("StartSession() failed: %v", err)
	}

	if _, err := manager.WriteChunk(session.Token, 0, []byte("hello")); err != nil {
		t.Fatalf("WriteChunk(0) failed: %v", err)
	}
	if _, err := manager.WriteChunk(session.Token, 5, []byte("world")); err != nil {
		t.Fatalf("WriteChunk(5) failed: %v", err)
	}
	destPath := filepath.Join(tempDir, "assembled.log")
	finalPath, err := manager.FinalizeSession(session.Token, destPath)
	if err != nil {
		t.Fatalf("FinalizeSession() failed: %v", err)
	}

	content, err := os.ReadFile(finalPath)
	if err != nil {
		t.Fatalf("os.ReadFile() failed: %v", err)
	}
	if string(content) != "helloworld" {
		t.Errorf("finalized content = %q, want %q", string(content), "helloworld")
	}
}

// TestChunkSessionManager_WriteChunkOutOfOrder verifies out-of-order chunks reassemble into the expected file content.
func TestChunkSessionManager_WriteChunkOutOfOrder(t *testing.T) {
	tempDir := t.TempDir()
	manager := NewChunkSessionManager(tempDir, WithMaxChunkSize(10))
	defer manager.Close()
	session, err := manager.StartSession("out-of-order.log", 10)
	if err != nil {
		t.Fatalf("StartSession() failed: %v", err)
	}

	if _, err := manager.WriteChunk(session.Token, 5, []byte("world")); err != nil {
		t.Fatalf("WriteChunk(5) failed: %v", err)
	}
	if _, err := manager.WriteChunk(session.Token, 0, []byte("hello")); err != nil {
		t.Fatalf("WriteChunk(0) failed: %v", err)
	}
	destPath := filepath.Join(tempDir, "assembled.log")
	finalPath, err := manager.FinalizeSession(session.Token, destPath)
	if err != nil {
		t.Fatalf("FinalizeSession() failed: %v", err)
	}

	content, err := os.ReadFile(finalPath)
	if err != nil {
		t.Fatalf("os.ReadFile() failed: %v", err)
	}
	if string(content) != "helloworld" {
		t.Errorf("finalized content = %q, want %q", string(content), "helloworld")
	}
}

// TestChunkSessionManager_FinalizeSession_EmptyDestinationPath verifies finalization preserves the temp file and returns its path when destinationPath is empty.
func TestChunkSessionManager_FinalizeSession_EmptyDestinationPath(t *testing.T) {
	manager := NewChunkSessionManager(t.TempDir())
	defer manager.Close()
	session := startSessionWithChunk(t, manager, 5, 0, []byte("hello"))

	gotPath, err := manager.FinalizeSession(session.Token, "")

	if err != nil {
		t.Fatalf("FinalizeSession() failed: %v", err)
	}
	if gotPath != session.TempFilePath {
		t.Errorf("FinalizeSession() path = %q, want %q", gotPath, session.TempFilePath)
	}
	content, err := os.ReadFile(gotPath)
	if err != nil {
		t.Fatalf("os.ReadFile() failed: %v", err)
	}
	if string(content) != "hello" {
		t.Errorf("finalized content = %q, want %q", string(content), "hello")
	}
}

// TestChunkSessionManager_FinalizeSession_NestedDestinationPath verifies finalization creates nested destination directories, moves the temp file, and removes the original temp path.
func TestChunkSessionManager_FinalizeSession_NestedDestinationPath(t *testing.T) {
	tempDir := t.TempDir()
	manager := NewChunkSessionManager(tempDir)
	defer manager.Close()
	session := startSessionWithChunk(t, manager, 5, 0, []byte("hello"))
	destPath := filepath.Join(tempDir, "nested", "dir", "final.log")

	gotPath, err := manager.FinalizeSession(session.Token, destPath)

	if err != nil {
		t.Fatalf("FinalizeSession() failed: %v", err)
	}
	if gotPath != destPath {
		t.Errorf("FinalizeSession() path = %q, want %q", gotPath, destPath)
	}
	if _, err := os.Stat(session.TempFilePath); !os.IsNotExist(err) {
		t.Errorf("expected temp file %q to be moved, stat err = %v", session.TempFilePath, err)
	}
	content, err := os.ReadFile(destPath)
	if err != nil {
		t.Fatalf("os.ReadFile() failed: %v", err)
	}
	if string(content) != "hello" {
		t.Errorf("finalized content = %q, want %q", string(content), "hello")
	}
}

// TestChunkSessionManager_FinalizeSessionNotFound verifies FinalizeSession returns ErrSessionNotFound for an unknown token.
func TestChunkSessionManager_FinalizeSessionNotFound(t *testing.T) {
	tempDir := t.TempDir()
	manager := NewChunkSessionManager(tempDir)
	defer manager.Close()

	gotPath, err := manager.FinalizeSession("missing-token", filepath.Join(tempDir, "out.log"))

	if gotPath != "" {
		t.Errorf("FinalizeSession() path = %q, want empty", gotPath)
	}
	if !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("FinalizeSession() error = %v, want ErrSessionNotFound", err)
	}
}

// TestChunkSessionManager_FinalizeSessionIncompleteRanges verifies FinalizeSession rejects incomplete uploads and cleans up the session and temp file.
func TestChunkSessionManager_FinalizeSessionIncompleteRanges(t *testing.T) {
	tempDir := t.TempDir()
	manager := NewChunkSessionManager(tempDir)
	defer manager.Close()
	session := startSessionWithChunk(t, manager, 10, 0, []byte("hello"))

	assertFinalizeFailureCleansUp(t, manager, session, filepath.Join(tempDir, "out.log"), "incomplete upload")
}

// TestChunkSessionManager_FinalizeSessionDestDirError verifies FinalizeSession cleans up the session and temp file when destination directory creation fails.
func TestChunkSessionManager_FinalizeSessionDestDirError(t *testing.T) {
	tempDir := t.TempDir()
	manager := NewChunkSessionManager(tempDir)
	defer manager.Close()
	session := startSessionWithChunk(t, manager, 5, 0, []byte("hello"))
	blockingFile := filepath.Join(tempDir, "blocking-file")
	if err := os.WriteFile(blockingFile, []byte("x"), 0600); err != nil {
		t.Fatalf("os.WriteFile() failed: %v", err)
	}

	assertFinalizeFailureCleansUp(t, manager, session, filepath.Join(blockingFile, "out.log"), "failed to create destination directory")
}

// TestChunkSessionManager_FinalizeSessionRenameError verifies FinalizeSession cleans up the session and temp file when renaming to destinationPath fails.
func TestChunkSessionManager_FinalizeSessionRenameError(t *testing.T) {
	tempDir := t.TempDir()
	manager := NewChunkSessionManager(tempDir)
	defer manager.Close()
	session := startSessionWithChunk(t, manager, 5, 0, []byte("hello"))
	destDir := filepath.Join(tempDir, "existing-dir")
	if err := os.MkdirAll(destDir, 0755); err != nil {
		t.Fatalf("os.MkdirAll() failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(destDir, "keep"), []byte("y"), 0600); err != nil {
		t.Fatalf("os.WriteFile() failed: %v", err)
	}

	assertFinalizeFailureCleansUp(t, manager, session, destDir, "failed to persist uploaded file")
}

// TestChunkSessionManager_CloseCleansUpActiveSessions verifies Close stops the cleaner, deletes active temp files, and is idempotent.
func TestChunkSessionManager_CloseCleansUpActiveSessions(t *testing.T) {
	manager := NewChunkSessionManager(t.TempDir())
	s1 := startSessionWithChunk(t, manager, 10, 0, []byte("first"))
	s2 := startSessionWithChunk(t, manager, 10, 0, []byte("second"))

	manager.Close()
	manager.Close()

	for _, path := range []string{s1.TempFilePath, s2.TempFilePath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("expected temp file %q to be deleted by Close, stat err = %v", path, err)
		}
	}
	if len(manager.Expirations()) != 0 {
		t.Errorf("Expirations() len = %d, want 0", len(manager.Expirations()))
	}
	if _, err := manager.WriteChunk(s1.Token, 5, []byte("x")); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("WriteChunk after Close error = %v, want ErrSessionNotFound", err)
	}
	if _, err := manager.FinalizeSession(s1.Token, ""); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("FinalizeSession after Close error = %v, want ErrSessionNotFound", err)
	}
	if err := manager.AbortSession(s1.Token); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("AbortSession after Close error = %v, want ErrSessionNotFound", err)
	}
}

// TestChunkSessionManager_Expirations verifies Expirations returns a snapshot of active session tokens and expiration timestamps.
func TestChunkSessionManager_Expirations(t *testing.T) {
	manager := NewChunkSessionManager(t.TempDir(), WithSessionTTL(time.Hour))
	defer manager.Close()
	before := time.Now().Add(time.Hour)
	s1 := startSessionWithChunk(t, manager, 5, 0, []byte("a"))
	s2 := startSessionWithChunk(t, manager, 5, 0, []byte("b"))
	after := time.Now().Add(time.Hour)

	got := manager.Expirations()

	if len(got) != 2 {
		t.Fatalf("Expirations() len = %d, want 2", len(got))
	}
	for _, token := range []string{s1.Token, s2.Token} {
		exp, ok := got[token]
		if !ok {
			t.Fatalf("Expirations() missing token %q", token)
		}
		if exp.Before(before) || exp.After(after) {
			t.Errorf("Expirations()[%q] = %v, want in [%v, %v]", token, exp, before, after)
		}
	}
}

// TestChunkSessionManager_Evict verifies Evict removes active sessions and returns ErrSessionNotFound for already-evicted or unknown tokens.
func TestChunkSessionManager_Evict(t *testing.T) {
	// Evicts an active session, deletes its temporary file, and returns ErrSessionNotFound on a repeated Evict.
	t.Run("Evict removes active session", func(t *testing.T) {
		manager := NewChunkSessionManager(t.TempDir(), WithSessionTTL(time.Hour))
		defer manager.Close()
		session := startSessionWithChunk(t, manager, 5, 0, []byte("a"))

		err := manager.Evict(session.Token)

		if err != nil {
			t.Fatalf("Evict() failed: %v", err)
		}
		if _, err := os.Stat(session.TempFilePath); !os.IsNotExist(err) {
			t.Errorf("expected temp file to be deleted after Evict, stat err = %v", err)
		}
		if len(manager.Expirations()) != 0 {
			t.Errorf("Expirations() len = %d, want 0", len(manager.Expirations()))
		}
		if err := manager.Evict(session.Token); !errors.Is(err, ErrSessionNotFound) {
			t.Errorf("re-Evict() error = %v, want ErrSessionNotFound", err)
		}
	})

	// Returns ErrSessionNotFound when evicting an unknown token.
	t.Run("Evict returns ErrSessionNotFound for unknown token", func(t *testing.T) {
		manager := NewChunkSessionManager(t.TempDir())
		defer manager.Close()

		err := manager.Evict("non-existent-token")

		if !errors.Is(err, ErrSessionNotFound) {
			t.Errorf("Evict() error = %v, want ErrSessionNotFound", err)
		}
	})
}

// TestChunkSessionManager_TTLCleanerSweep verifies TTLCleaner.Sweep evicts expired sessions and removes their temp files.
func TestChunkSessionManager_TTLCleanerSweep(t *testing.T) {
	manager := NewChunkSessionManager(t.TempDir(), WithSessionTTL(time.Minute))
	defer manager.Close()
	session := startSessionWithChunk(t, manager, 5, 0, []byte("a"))
	cleaner := ttlcleaner.NewTTLCleaner[string](manager, time.Hour)

	evicted := cleaner.Sweep(time.Now().Add(2 * time.Minute))

	if diff := cmp.Diff([]string{session.Token}, evicted); diff != "" {
		t.Errorf("Sweep() evicted mismatch (-want +got):\n%s", diff)
	}
	if _, err := os.Stat(session.TempFilePath); !os.IsNotExist(err) {
		t.Errorf("expected temp file to be deleted after Sweep, stat err = %v", err)
	}
	if len(manager.Expirations()) != 0 {
		t.Errorf("Expirations() len = %d, want 0", len(manager.Expirations()))
	}
}

// TestChunkSessionManager_ConcurrentWriteChunk verifies concurrent disjoint chunk writes finalize cleanly under the race detector.
func TestChunkSessionManager_ConcurrentWriteChunk(t *testing.T) {
	numWorkers := 16
	if testing.Short() {
		numWorkers = 4
	}
	const chunkPayload = "abcd"
	chunkSize := len(chunkPayload)
	tempDir := t.TempDir()
	manager := NewChunkSessionManager(tempDir)
	defer manager.Close()

	session, err := manager.StartSession("concurrent.log", int64(numWorkers*chunkSize))
	if err != nil {
		t.Fatalf("StartSession() failed: %v", err)
	}

	var ready, done sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, numWorkers)
	ready.Add(numWorkers)
	done.Add(numWorkers)
	for i := range numWorkers {
		go func(idx int) {
			defer done.Done()
			ready.Done()
			<-start
			_, errs[idx] = manager.WriteChunk(session.Token, int64(idx*chunkSize), []byte(chunkPayload))
		}(i)
	}

	ready.Wait()
	close(start)
	done.Wait()

	for i, writeErr := range errs {
		if writeErr != nil {
			t.Errorf("worker %d WriteChunk() error = %v", i, writeErr)
		}
	}
	finalPath, err := manager.FinalizeSession(session.Token, filepath.Join(tempDir, "out.log"))
	if err != nil {
		t.Fatalf("FinalizeSession() failed: %v", err)
	}
	content, err := os.ReadFile(finalPath)
	if err != nil {
		t.Fatalf("os.ReadFile() failed: %v", err)
	}
	wantContent := bytes.Repeat([]byte(chunkPayload), numWorkers)
	if diff := cmp.Diff(wantContent, content); diff != "" {
		t.Errorf("finalized content mismatch (-want +got):\n%s", diff)
	}
}

// TestChunkSessionManager_ConcurrentWriteAndTerminate verifies concurrent WriteChunk calls racing session termination never fail with os.ErrClosed.
func TestChunkSessionManager_ConcurrentWriteAndTerminate(t *testing.T) {
	iterations, writers := 10, 12
	if testing.Short() {
		iterations, writers = 3, 4
	}

	testCases := []struct {
		name         string
		allowTermErr bool
		terminate    func(manager *ChunkSessionManager, token string) error
	}{
		// Concurrent WriteChunk racing AbortSession returns nil or ErrSessionNotFound.
		{
			name: "race with AbortSession",
			terminate: func(manager *ChunkSessionManager, token string) error {
				return manager.AbortSession(token)
			},
		},
		// Concurrent WriteChunk racing FinalizeSession returns nil or ErrSessionNotFound.
		{
			name:         "race with FinalizeSession",
			allowTermErr: true,
			terminate: func(manager *ChunkSessionManager, token string) error {
				_, err := manager.FinalizeSession(token, "")
				return err
			},
		},
		// Concurrent WriteChunk racing Close returns nil or ErrSessionNotFound.
		{
			name: "race with Close",
			terminate: func(manager *ChunkSessionManager, token string) error {
				manager.Close()
				return nil
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			runWriteTerminateRace(t, iterations, writers, tc.allowTermErr, tc.terminate)
		})
	}
}

func (g *stubTokenGenerator) Generate() string {
	token := g.tokens[g.idx]
	g.idx++
	return token
}

func startSessionWithChunk(t *testing.T, manager *ChunkSessionManager, totalSize, offset int64, data []byte) *ChunkSession {
	t.Helper()
	session, err := manager.StartSession("test.log", totalSize)
	if err != nil {
		t.Fatalf("StartSession() failed: %v", err)
	}
	if _, err := manager.WriteChunk(session.Token, offset, data); err != nil {
		t.Fatalf("WriteChunk() failed: %v", err)
	}
	return session
}

func assertFinalizeFailureCleansUp(t *testing.T, manager *ChunkSessionManager, session *ChunkSession, destPath, wantErrSubstr string) {
	t.Helper()

	gotPath, err := manager.FinalizeSession(session.Token, destPath)

	if gotPath != "" {
		t.Errorf("FinalizeSession() path = %q, want empty", gotPath)
	}
	if err == nil || !strings.Contains(err.Error(), wantErrSubstr) {
		t.Errorf("FinalizeSession() error = %v, want substring %q", err, wantErrSubstr)
	}
	if _, statErr := os.Stat(session.TempFilePath); !os.IsNotExist(statErr) {
		t.Errorf("expected temp file %q to be deleted, stat err = %v", session.TempFilePath, statErr)
	}
	if len(manager.Expirations()) != 0 {
		t.Errorf("expected active sessions to be empty, got %d", len(manager.Expirations()))
	}
}

func runWriteTerminateRace(t *testing.T, iterations, writers int, allowTermErr bool, terminate func(*ChunkSessionManager, string) error) {
	t.Helper()
	for range iterations {
		manager := NewChunkSessionManager(t.TempDir())
		session, err := manager.StartSession("race.log", int64(writers*4))
		if err != nil {
			manager.Close()
			t.Fatalf("StartSession() failed: %v", err)
		}

		var ready, done sync.WaitGroup
		start := make(chan struct{})
		writeErrs := make([]error, writers)
		var termErr error
		ready.Add(writers + 1)
		done.Add(writers + 1)

		for i := range writers {
			go func(idx int) {
				defer done.Done()
				ready.Done()
				<-start
				_, writeErrs[idx] = manager.WriteChunk(session.Token, int64(idx*4), []byte("abcd"))
			}(i)
		}
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			termErr = terminate(manager, session.Token)
		}()

		ready.Wait()
		close(start)
		done.Wait()
		manager.Close()

		if !allowTermErr && termErr != nil {
			t.Errorf("terminator error = %v, want nil", termErr)
		}
		for _, writeErr := range writeErrs {
			if writeErr != nil && !errors.Is(writeErr, ErrSessionNotFound) {
				t.Errorf("WriteChunk() error = %v, want nil or ErrSessionNotFound", writeErr)
			}
		}
	}
}
