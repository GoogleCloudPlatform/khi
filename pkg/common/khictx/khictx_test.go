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

package khictx_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/khierrors"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
)

var _ slog.Handler = (*recordingLogHandler)(nil)

type recordedLog struct {
	level   slog.Level
	message string
}

type recordingLogHandler struct {
	mu      sync.Mutex
	records []recordedLog
}

// TestGetValue verifies typed retrieval, missing-key errors, type-mismatch errors, and nil interface handling.
func TestGetValue(t *testing.T) {
	stringKey := typedmap.NewTypedKey[string]("string-key")
	intKey := typedmap.NewTypedKey[int]("int-key")
	readerKey := typedmap.NewTypedKey[io.Reader]("reader-key")

	// Returns the stored value with no error when the key exists and matches type T.
	t.Run("value exists and is of correct type", func(t *testing.T) {
		ctx := context.Background()
		ctx = context.WithValue(ctx, stringKey, "test-value")

		got, err := khictx.GetValue(ctx, stringKey)

		if err != nil {
			t.Fatalf("GetValue() unexpected error: %v", err)
		}
		if got != "test-value" {
			t.Errorf("GetValue() = %q, want %q", got, "test-value")
		}
	})

	// Returns an error wrapping khierrors.ErrNotFound when the key is absent from the context.
	t.Run("value does not exist", func(t *testing.T) {
		ctx := context.Background()

		_, err := khictx.GetValue(ctx, stringKey)

		if err == nil {
			t.Fatal("GetValue() error = nil, want non-nil")
		}
		if !errors.Is(err, khierrors.ErrNotFound) {
			t.Errorf("GetValue() error = %v, want errors.Is(_, khierrors.ErrNotFound)", err)
		}
	})

	// Returns an error wrapping khierrors.ErrTypeConversionFailed naming the target concrete type on type mismatch.
	t.Run("value exists but is of wrong type", func(t *testing.T) {
		ctx := context.Background()
		ctx = context.WithValue(ctx, intKey, "not-an-int")

		_, err := khictx.GetValue(ctx, intKey)

		if err == nil {
			t.Fatal("GetValue() error = nil, want non-nil")
		}
		if !errors.Is(err, khierrors.ErrTypeConversionFailed) {
			t.Errorf("GetValue() error = %v, want errors.Is(_, khierrors.ErrTypeConversionFailed)", err)
		}
		if !strings.Contains(err.Error(), "int") {
			t.Errorf("GetValue() error = %q, want substring %q", err.Error(), "int")
		}
	})

	// Returns an error wrapping khierrors.ErrTypeConversionFailed naming the target interface type instead of <nil> on mismatch.
	t.Run("interface key with wrong type", func(t *testing.T) {
		ctx := context.Background()
		ctx = context.WithValue(ctx, readerKey, "not-a-reader")

		_, err := khictx.GetValue(ctx, readerKey)

		if err == nil {
			t.Fatal("GetValue() error = nil, want non-nil")
		}
		if !errors.Is(err, khierrors.ErrTypeConversionFailed) {
			t.Errorf("GetValue() error = %v, want errors.Is(_, khierrors.ErrTypeConversionFailed)", err)
		}
		if !strings.Contains(err.Error(), "io.Reader") {
			t.Errorf("GetValue() error = %q, want substring %q", err.Error(), "io.Reader")
		}
		if strings.Contains(err.Error(), "<nil>") {
			t.Errorf("GetValue() error = %q, must not contain %q", err.Error(), "<nil>")
		}
	})

	// Returns an error wrapping khierrors.ErrNotFound and a nil value when an untyped nil interface is stored.
	t.Run("untyped nil interface value", func(t *testing.T) {
		var nilReader io.Reader
		ctx := context.WithValue(context.Background(), readerKey, nilReader)

		got, err := khictx.GetValue(ctx, readerKey)

		if err == nil {
			t.Fatal("GetValue() error = nil, want non-nil")
		}
		if !errors.Is(err, khierrors.ErrNotFound) {
			t.Errorf("GetValue() error = %v, want errors.Is(_, khierrors.ErrNotFound)", err)
		}
		if got != nil {
			t.Errorf("GetValue() = %v, want nil", got)
		}
	})
}

// TestWithValue verifies context storage and nil-value error logging for concrete and interface keys.
func TestWithValue(t *testing.T) {
	stringKey := typedmap.NewTypedKey[string]("string-key")
	pointerKey := typedmap.NewTypedKey[*string]("pointer-key")
	readerKey := typedmap.NewTypedKey[io.Reader]("reader-key")

	// Stores a non-pointer value and retrieves it without emitting any error logs.
	t.Run("normal value storage", func(t *testing.T) {
		handler := installRecordingLogger(t)
		ctx := context.Background()

		ctx = khictx.WithValue(ctx, stringKey, "test-value")

		got, err := khictx.GetValue(ctx, stringKey)
		if err != nil {
			t.Fatalf("GetValue() unexpected error: %v", err)
		}
		if got != "test-value" {
			t.Errorf("GetValue() = %q, want %q", got, "test-value")
		}
		if logs := handler.logs(); len(logs) != 0 {
			t.Errorf("WithValue() logged %d records, want 0: %+v", len(logs), logs)
		}
	})

	// Logs an error when storing a nil pointer and still stores the typed nil pointer in the context.
	t.Run("nil pointer value", func(t *testing.T) {
		handler := installRecordingLogger(t)
		var nilPointer *string

		ctx := khictx.WithValue(context.Background(), pointerKey, nilPointer)

		got, err := khictx.GetValue(ctx, pointerKey)
		if err != nil {
			t.Fatalf("GetValue() unexpected error: %v", err)
		}
		if got != nil {
			t.Errorf("GetValue() = %v, want nil", got)
		}
		logs := handler.logs()
		if len(logs) != 1 {
			t.Fatalf("WithValue() logged %d records, want 1: %+v", len(logs), logs)
		}
		if logs[0].level != slog.LevelError {
			t.Errorf("WithValue() log level = %v, want %v", logs[0].level, slog.LevelError)
		}
		if !strings.Contains(logs[0].message, "pointer-key") || !strings.Contains(logs[0].message, "*string") {
			t.Errorf("WithValue() log message = %q, want substrings %q and %q", logs[0].message, "pointer-key", "*string")
		}
	})

	// Stores a non-nil pointer and retrieves it without emitting any error logs.
	t.Run("non-nil pointer value", func(t *testing.T) {
		handler := installRecordingLogger(t)
		nonNilValue := "test-value"

		ctx := khictx.WithValue(context.Background(), pointerKey, &nonNilValue)

		got, err := khictx.GetValue(ctx, pointerKey)
		if err != nil {
			t.Fatalf("GetValue() unexpected error: %v", err)
		}
		if got != &nonNilValue {
			t.Errorf("GetValue() = %p, want %p", got, &nonNilValue)
		}
		if logs := handler.logs(); len(logs) != 0 {
			t.Errorf("WithValue() logged %d records, want 0: %+v", len(logs), logs)
		}
	})

	// Logs an error naming the interface type instead of <nil> when storing a typed nil pointer as an interface value.
	t.Run("typed nil pointer as interface value", func(t *testing.T) {
		handler := installRecordingLogger(t)
		var typedNil io.Reader = (*bytes.Buffer)(nil)

		ctx := khictx.WithValue(context.Background(), readerKey, typedNil)

		got, err := khictx.GetValue(ctx, readerKey)
		if err != nil {
			t.Fatalf("GetValue() unexpected error: %v", err)
		}
		if got != typedNil {
			t.Errorf("GetValue() = %v, want %v", got, typedNil)
		}
		logs := handler.logs()
		if len(logs) != 1 {
			t.Fatalf("WithValue() logged %d records, want 1: %+v", len(logs), logs)
		}
		if logs[0].level != slog.LevelError {
			t.Errorf("WithValue() log level = %v, want %v", logs[0].level, slog.LevelError)
		}
		if !strings.Contains(logs[0].message, "reader-key") || !strings.Contains(logs[0].message, "io.Reader") {
			t.Errorf("WithValue() log message = %q, want substrings %q and %q", logs[0].message, "reader-key", "io.Reader")
		}
		if strings.Contains(logs[0].message, "<nil>") {
			t.Errorf("WithValue() log message = %q, must not contain %q", logs[0].message, "<nil>")
		}
	})

	// Logs an error naming the interface type when storing an untyped nil interface value and leaves GetValue returning khierrors.ErrNotFound.
	t.Run("untyped nil interface value", func(t *testing.T) {
		handler := installRecordingLogger(t)
		var nilReader io.Reader

		ctx := khictx.WithValue(context.Background(), readerKey, nilReader)

		got, err := khictx.GetValue(ctx, readerKey)
		if err == nil {
			t.Fatal("GetValue() error = nil, want non-nil")
		}
		if !errors.Is(err, khierrors.ErrNotFound) {
			t.Errorf("GetValue() error = %v, want errors.Is(_, khierrors.ErrNotFound)", err)
		}
		if got != nil {
			t.Errorf("GetValue() = %v, want nil", got)
		}
		logs := handler.logs()
		if len(logs) != 1 {
			t.Fatalf("WithValue() logged %d records, want 1: %+v", len(logs), logs)
		}
		if logs[0].level != slog.LevelError {
			t.Errorf("WithValue() log level = %v, want %v", logs[0].level, slog.LevelError)
		}
		if !strings.Contains(logs[0].message, "reader-key") || !strings.Contains(logs[0].message, "io.Reader") {
			t.Errorf("WithValue() log message = %q, want substrings %q and %q", logs[0].message, "reader-key", "io.Reader")
		}
		if strings.Contains(logs[0].message, "<nil>") {
			t.Errorf("WithValue() log message = %q, must not contain %q", logs[0].message, "<nil>")
		}
	})
}

// TestMustGetValue verifies value retrieval and panic behavior on missing or mismatched keys.
func TestMustGetValue(t *testing.T) {
	stringKey := typedmap.NewTypedKey[string]("string-key")
	intKey := typedmap.NewTypedKey[int]("int-key")

	// Returns the stored value without panicking when the key exists with matching type.
	t.Run("successful retrieval", func(t *testing.T) {
		ctx := khictx.WithValue(context.Background(), stringKey, "test-value")

		got := khictx.MustGetValue(ctx, stringKey)

		if got != "test-value" {
			t.Errorf("MustGetValue() = %q, want %q", got, "test-value")
		}
	})

	// Panics with a message containing khierrors.ErrNotFound when the key is missing.
	t.Run("panic on missing value", func(t *testing.T) {
		ctx := context.Background()

		_, returned, recovered := recoverMustGetValue(ctx, stringKey)

		if returned {
			t.Fatal("MustGetValue() returned normally, want panic")
		}
		if recovered == nil {
			t.Fatal("MustGetValue() recovered = nil, want non-nil")
		}
		panicText := fmt.Sprint(recovered)
		if !strings.Contains(panicText, "MustGetValue failed:") || !strings.Contains(panicText, khierrors.ErrNotFound.Error()) {
			t.Errorf("MustGetValue() panic = %q, want substrings %q and %q", panicText, "MustGetValue failed:", khierrors.ErrNotFound.Error())
		}
	})

	// Panics with a message containing khierrors.ErrTypeConversionFailed when the stored value has the wrong type.
	t.Run("panic on wrong type", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), intKey, "not-an-int")

		_, returned, recovered := recoverMustGetValue(ctx, intKey)

		if returned {
			t.Fatal("MustGetValue() returned normally, want panic")
		}
		if recovered == nil {
			t.Fatal("MustGetValue() recovered = nil, want non-nil")
		}
		panicText := fmt.Sprint(recovered)
		if !strings.Contains(panicText, "MustGetValue failed:") || !strings.Contains(panicText, khierrors.ErrTypeConversionFailed.Error()) {
			t.Errorf("MustGetValue() panic = %q, want substrings %q and %q", panicText, "MustGetValue failed:", khierrors.ErrTypeConversionFailed.Error())
		}
	})
}

// Enabled reports that all log levels are recorded by the test handler.
func (h *recordingLogHandler) Enabled(_ context.Context, _ slog.Level) bool {
	return true
}

// Handle appends the record level and message to the handler's slice.
func (h *recordingLogHandler) Handle(_ context.Context, record slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, recordedLog{
		level:   record.Level,
		message: record.Message,
	})
	return nil
}

// WithAttrs returns the same handler because attribute scoping is unused in these tests.
func (h *recordingLogHandler) WithAttrs(_ []slog.Attr) slog.Handler {
	return h
}

// WithGroup returns the same handler because group scoping is unused in these tests.
func (h *recordingLogHandler) WithGroup(_ string) slog.Handler {
	return h
}

func (h *recordingLogHandler) logs() []recordedLog {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.records)
}

func installRecordingLogger(t *testing.T) *recordingLogHandler {
	t.Helper()
	handler := &recordingLogHandler{}
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() {
		slog.SetDefault(previousLogger)
	})
	return handler
}

func recoverMustGetValue[T any](ctx context.Context, key typedmap.TypedKey[T]) (got T, returned bool, recovered any) {
	defer func() {
		recovered = recover()
	}()
	got = khictx.MustGetValue(ctx, key)
	return got, true, nil
}
