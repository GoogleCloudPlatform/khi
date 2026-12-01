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

package flag

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

var _ slog.Handler = (*recordingSlogHandler)(nil)

type testCtxKey struct{}

type recordedLogEntry struct {
	ctx     context.Context
	level   slog.Level
	message string
}

type recordingSlogHandler struct {
	entries []recordedLogEntry
}

func setCommandlineArguments(t *testing.T, arguments []string) {
	t.Helper()
	origCommandLine := flag.CommandLine
	origArgs := os.Args
	t.Cleanup(func() {
		flag.CommandLine = origCommandLine
		os.Args = origArgs
	})
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	os.Args = append([]string{os.Args[0]}, arguments...)
}

// TestString verifies string flag resolution across command-line arguments, environment variables, and defaults.
func TestString(t *testing.T) {
	testCases := []struct {
		name      string
		cmdArgKey string
		envKey    string
		value     string
		cmdArgs   []string
		before    func()
		after     func()
		want      string
	}{
		{
			name:      "from command line argument",
			cmdArgKey: "foo",
			envKey:    "",
			value:     "bar",
			cmdArgs:   []string{"--foo=baz"},
			before:    func() {},
			after:     func() {},
			want:      "baz",
		},
		{
			name:      "from environment variable",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     "bar",
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "baz")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: "baz",
		},
		{
			name:      "both provided, command line argument is prioritized",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     "bar",
			cmdArgs:   []string{"--foo=baz"},
			before: func() {
				os.Setenv("FOO", "qux")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: "baz",
		},
		{
			name:      "default value",
			cmdArgKey: "foo",
			envKey:    "",
			value:     "bar",
			cmdArgs:   []string{},
			before:    func() {},
			after:     func() {},
			want:      "bar",
		},
		{
			name:      "empty environment variable",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     "bar",
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: "",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tc.before()
			defer tc.after()
			defer Reset()
			setCommandlineArguments(t, tc.cmdArgs)
			gotPointer := String(tc.cmdArgKey, tc.value, "", tc.envKey)

			err := Parse()

			if err != nil {
				t.Fatal(err)
			}
			if *gotPointer != tc.want {
				t.Errorf("unexpected result, got %q, want %q", *gotPointer, tc.want)
			}
		})
	}
}

// TestBool verifies bool flag resolution across command-line arguments, environment variables, and defaults.
func TestBool(t *testing.T) {
	testCases := []struct {
		name      string
		cmdArgKey string
		envKey    string
		value     bool
		cmdArgs   []string
		before    func()
		after     func()
		want      bool
	}{
		{
			name:      "from command line argument",
			cmdArgKey: "foo",
			envKey:    "",
			value:     false,
			cmdArgs:   []string{"--foo"},
			before:    func() {},
			after:     func() {},
			want:      true,
		},
		{
			name:      "from environment variable",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     false,
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "true")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: true,
		},
		{
			name:      "both provided, command line argument is prioritized",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     false,
			cmdArgs:   []string{"--foo"},
			before: func() {
				os.Setenv("FOO", "false")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: true,
		},
		{
			name:      "default value",
			cmdArgKey: "foo",
			envKey:    "",
			value:     true,
			cmdArgs:   []string{},
			before:    func() {},
			after:     func() {},
			want:      true,
		},
		// Treats an empty set environment variable as true, overriding a false default.
		{
			name:      "empty environment variable",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     false,
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: true,
		},
		// Preserves the false default when the configured environment variable is unset.
		{
			name:      "unset environment variable keeps false default",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     false,
			cmdArgs:   []string{},
			before:    func() {},
			after:     func() {},
			want:      false,
		},
		{
			name:      "falsy environment variable",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     true,
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "false")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: false,
		},
		{
			name:      "falsy environment variable with mixed case",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     true,
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "fAlSe")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: false,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("FOO", "")
			if err := os.Unsetenv("FOO"); err != nil {
				t.Fatalf("os.Unsetenv() unexpected error: %v", err)
			}
			tc.before()
			defer tc.after()
			defer Reset()
			setCommandlineArguments(t, tc.cmdArgs)
			gotPointer := Bool(tc.cmdArgKey, tc.value, "", tc.envKey)

			err := Parse()

			if err != nil {
				t.Fatal(err)
			}
			if *gotPointer != tc.want {
				t.Errorf("unexpected result, got %v, want %v", *gotPointer, tc.want)
			}
		})
	}
}

func TestInt(t *testing.T) {
	testCases := []struct {
		name           string
		cmdArgKey      string
		envKey         string
		value          int
		cmdArgs        []string
		before         func()
		after          func()
		want           int
		wantErrOnParse bool
	}{
		{
			name:      "from command line argument",
			cmdArgKey: "foo",
			envKey:    "",
			value:     1,
			cmdArgs:   []string{"--foo=2"},
			before:    func() {},
			after:     func() {},
			want:      2,
		},
		{
			name:      "from environment variable",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     1,
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "2")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: 2,
		},
		{
			name:      "both provided, command line argument is prioritized",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     1,
			cmdArgs:   []string{"--foo=2"},
			before: func() {
				os.Setenv("FOO", "3")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: 2,
		},
		{
			name:      "default value",
			cmdArgKey: "foo",
			envKey:    "",
			value:     1,
			cmdArgs:   []string{},
			before:    func() {},
			after:     func() {},
			want:      1,
		},
		{
			name:      "empty environment variable",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     1,
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want:           1,
			wantErrOnParse: true,
		},
		{
			name:      "invalid environment variable",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     1,
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "invalid")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want:           1,
			wantErrOnParse: true,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tc.before()
			defer tc.after()
			defer Reset()
			setCommandlineArguments(t, tc.cmdArgs)
			gotPointer := Int(tc.cmdArgKey, tc.value, "", tc.envKey)
			err := Parse()
			if tc.wantErrOnParse && err == nil {
				t.Errorf("unexpected error, got nil, want error")
			}
			if !tc.wantErrOnParse && err != nil {
				t.Errorf("unexpected error, got %v, want nil", err)
			}
			if *gotPointer != tc.want {
				t.Errorf("unexpected result, got %v, want %v", *gotPointer, tc.want)
			}
		})
	}
}

func TestFloat64(t *testing.T) {
	testCases := []struct {
		name           string
		cmdArgKey      string
		envKey         string
		value          float64
		cmdArgs        []string
		before         func()
		after          func()
		want           float64
		wantErrOnParse bool
	}{
		{
			name:      "from command line argument",
			cmdArgKey: "foo",
			envKey:    "",
			value:     1.5,
			cmdArgs:   []string{"--foo=2.5"},
			before:    func() {},
			after:     func() {},
			want:      2.5,
		},
		{
			name:      "from environment variable",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     1.5,
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "2.5")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: 2.5,
		},
		{
			name:      "both provided, command line argument is prioritized",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     1.5,
			cmdArgs:   []string{"--foo=2.5"},
			before: func() {
				os.Setenv("FOO", "3.5")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want: 2.5,
		},
		{
			name:      "default value",
			cmdArgKey: "foo",
			envKey:    "",
			value:     1.5,
			cmdArgs:   []string{},
			before:    func() {},
			after:     func() {},
			want:      1.5,
		},
		{
			name:      "empty environment variable",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     1.5,
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want:           1.5,
			wantErrOnParse: true,
		},
		{
			name:      "invalid environment variable",
			cmdArgKey: "foo",
			envKey:    "FOO",
			value:     1.5,
			cmdArgs:   []string{},
			before: func() {
				os.Setenv("FOO", "invalid")
			},
			after: func() {
				os.Unsetenv("FOO")
			},
			want:           1.5,
			wantErrOnParse: true,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tc.before()
			defer tc.after()
			defer Reset()
			setCommandlineArguments(t, tc.cmdArgs)
			gotPointer := Float64(tc.cmdArgKey, tc.value, "", tc.envKey)
			err := Parse()
			if tc.wantErrOnParse && err == nil {
				t.Errorf("unexpected error, got nil, want error")
			}
			if !tc.wantErrOnParse && err != nil {
				t.Errorf("unexpected error, got %v, want nil", err)
			}
			if *gotPointer != tc.want {
				t.Errorf("unexpected result, got %v, want %v", *gotPointer, tc.want)
			}
		})
	}
}

// TestParsed verifies that Parsed reports whether Parse completed without error since startup or the last Reset.
func TestParsed(t *testing.T) {
	testCases := []struct {
		name      string
		setupFunc func(t *testing.T)
		want      bool
	}{
		// Reports false before Parse has been called after Reset.
		{
			name:      "before parse",
			setupFunc: func(t *testing.T) {},
			want:      false,
		},
		// Reports true after Parse completes without error.
		{
			name: "after successful parse",
			setupFunc: func(t *testing.T) {
				setCommandlineArguments(t, []string{})
				String("foo", "bar", "", "")
				if err := Parse(); err != nil {
					t.Fatalf("Parse() unexpected error: %v", err)
				}
			},
			want: true,
		},
		// Reports false when Parse fails due to an invalid environment variable.
		{
			name: "after failed parse",
			setupFunc: func(t *testing.T) {
				t.Setenv("FOO_INT", "not-an-int")
				setCommandlineArguments(t, []string{})
				Int("foo", 1, "", "FOO_INT")
				if err := Parse(); err == nil {
					t.Fatal("Parse() error = nil, want non-nil error")
				}
			},
			want: false,
		},
		// Reports false after Reset clears a previously completed Parse.
		{
			name: "after parse and reset",
			setupFunc: func(t *testing.T) {
				setCommandlineArguments(t, []string{})
				String("foo", "bar", "", "")
				if err := Parse(); err != nil {
					t.Fatalf("Parse() unexpected error: %v", err)
				}
				Reset()
			},
			want: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			Reset()
			defer Reset()
			tc.setupFunc(t)

			got := Parsed()

			if got != tc.want {
				t.Errorf("Parsed() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestReset verifies that Reset clears previously registered flag parsers and value dumpers.
func TestReset(t *testing.T) {
	// Verifies Reset drops prior parsers so a subsequent Parse does not apply stale env overrides.
	t.Run("clears previously registered parsers", func(t *testing.T) {
		Reset()
		defer Reset()
		t.Setenv("OLD_ENV", "updated")
		setCommandlineArguments(t, []string{})
		oldPtr := String("old", "initial", "", "OLD_ENV")
		Reset()
		setCommandlineArguments(t, []string{})
		newPtr := String("new", "fresh", "", "")

		err := Parse()

		if err != nil {
			t.Fatalf("Parse() unexpected error: %v", err)
		}
		if *oldPtr != "initial" {
			t.Errorf("old flag = %q, want %q", *oldPtr, "initial")
		}
		if *newPtr != "fresh" {
			t.Errorf("new flag = %q, want %q", *newPtr, "fresh")
		}
	})

	// Verifies Reset drops prior value dumpers so DumpAll logs only flags registered after Reset.
	t.Run("clears previously registered value dumpers", func(t *testing.T) {
		Reset()
		defer Reset()
		handler := installRecordingSlogHandler(t)
		setCommandlineArguments(t, []string{})
		String("old", "initial", "", "")
		Reset()
		setCommandlineArguments(t, []string{})
		String("new", "fresh", "", "")
		if err := Parse(); err != nil {
			t.Fatalf("Parse() unexpected error: %v", err)
		}

		DumpAll(context.Background())

		if len(handler.entries) != 1 {
			t.Fatalf("logged %d entries, want 1", len(handler.entries))
		}
		if diff := cmp.Diff("new: fresh\n", handler.entries[0].message); diff != "" {
			t.Errorf("DumpAll() message mismatch (-want +got):\n%s", diff)
		}
	})
}

// TestDumpAll verifies that DumpAll logs registered flag values at Info level in registration order.
func TestDumpAll(t *testing.T) {
	testCases := []struct {
		name      string
		setupFunc func(t *testing.T)
		want      string
	}{
		// Logs an empty message when no flags are registered.
		{
			name:      "no flags registered",
			setupFunc: func(t *testing.T) {},
			want:      "",
		},
		// Logs all four flag types in registration order after parsing.
		{
			name: "all flag types in registration order",
			setupFunc: func(t *testing.T) {
				setCommandlineArguments(t, []string{"--str=hello", "--enabled", "--count=42", "--ratio=3.5"})
				String("str", "default", "", "")
				Bool("enabled", false, "", "")
				Int("count", 0, "", "")
				Float64("ratio", 0.0, "", "")
				if err := Parse(); err != nil {
					t.Fatalf("Parse() unexpected error: %v", err)
				}
			},
			want: `str: hello
enabled: true
count: 42
ratio: 3.5
`,
		},
		// Reflects post-Parse pointer mutations when dumping flag values.
		{
			name: "reflects post-parse pointer mutation",
			setupFunc: func(t *testing.T) {
				setCommandlineArguments(t, []string{})
				strPtr := String("str", "initial", "", "")
				if err := Parse(); err != nil {
					t.Fatalf("Parse() unexpected error: %v", err)
				}
				*strPtr = "mutated"
			},
			want: "str: mutated\n",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			Reset()
			defer Reset()
			handler := installRecordingSlogHandler(t)
			tc.setupFunc(t)
			ctx := context.WithValue(context.Background(), testCtxKey{}, "dump-all")

			DumpAll(ctx)

			if len(handler.entries) != 1 {
				t.Fatalf("logged %d entries, want 1", len(handler.entries))
			}
			if handler.entries[0].ctx.Value(testCtxKey{}) != "dump-all" {
				t.Errorf("log ctx value = %v, want %q", handler.entries[0].ctx.Value(testCtxKey{}), "dump-all")
			}
			if handler.entries[0].level != slog.LevelInfo {
				t.Errorf("log level = %v, want %v", handler.entries[0].level, slog.LevelInfo)
			}
			if diff := cmp.Diff(tc.want, handler.entries[0].message); diff != "" {
				t.Errorf("DumpAll() message mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestPrintDefaults verifies that PrintDefaults formats usage defaults with and without environment variable keys.
func TestPrintDefaults(t *testing.T) {
	testCases := []struct {
		name      string
		setupFunc func()
		want      string
	}{
		// Includes the environment variable key suffix for all flag types when envKey is non-empty.
		{
			name: "with environment variable keys",
			setupFunc: func() {
				String("str_flag", "abc", "string usage", "STR_ENV")
				Bool("bool_flag", true, "bool usage", "BOOL_ENV")
				Int("int_flag", 10, "int usage", "INT_ENV")
				Float64("float_flag", 1.5, "float usage", "FLOAT_ENV")
			},
			want: `  -bool_flag
    	bool usage [environment variable key: "BOOL_ENV"] (default true)
  -float_flag float
    	float usage [environment variable key: "FLOAT_ENV"] (default 1.5)
  -int_flag int
    	int usage [environment variable key: "INT_ENV"] (default 10)
  -str_flag string
    	string usage [environment variable key: "STR_ENV"] (default "abc")
`,
		},
		// Omits the environment variable key suffix for all flag types when envKey is empty.
		{
			name: "without environment variable keys",
			setupFunc: func() {
				String("str_flag", "abc", "string usage", "")
				Bool("bool_flag", true, "bool usage", "")
				Int("int_flag", 10, "int usage", "")
				Float64("float_flag", 1.5, "float usage", "")
			},
			want: `  -bool_flag
    	bool usage (default true)
  -float_flag float
    	float usage (default 1.5)
  -int_flag int
    	int usage (default 10)
  -str_flag string
    	string usage (default "abc")
`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			Reset()
			defer Reset()
			setCommandlineArguments(t, []string{})
			var buf bytes.Buffer
			flag.CommandLine.SetOutput(&buf)
			tc.setupFunc()

			PrintDefaults()

			if diff := cmp.Diff(tc.want, buf.String()); diff != "" {
				t.Errorf("PrintDefaults() output mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestParseEnvErrors verifies wrapped parse errors, default preservation, fail-fast stopping, and Parsed state.
func TestParseEnvErrors(t *testing.T) {
	testCases := []struct {
		name             string
		flagName         string
		envKey           string
		setupFlag        func(t *testing.T) func() string
		wantErr          error
		wantFailingValue string
	}{
		// Wraps strconv.ErrSyntax with flag and env context for invalid Int env values and stops parsing.
		{
			name:     "int syntax error",
			flagName: "count",
			envKey:   "COUNT_ENV",
			setupFlag: func(t *testing.T) func() string {
				t.Setenv("COUNT_ENV", "not-an-int")
				ptr := Int("count", 7, "", "COUNT_ENV")
				return func() string { return fmt.Sprint(*ptr) }
			},
			wantErr:          strconv.ErrSyntax,
			wantFailingValue: "7",
		},
		// Wraps strconv.ErrRange with flag and env context for overflowing Int env values and stops parsing.
		{
			name:     "int overflow error",
			flagName: "count",
			envKey:   "COUNT_ENV",
			setupFlag: func(t *testing.T) func() string {
				t.Setenv("COUNT_ENV", "99999999999999999999999999999")
				ptr := Int("count", 7, "", "COUNT_ENV")
				return func() string { return fmt.Sprint(*ptr) }
			},
			wantErr:          strconv.ErrRange,
			wantFailingValue: "7",
		},
		// Wraps strconv.ErrSyntax with flag and env context for invalid Float64 env values and stops parsing.
		{
			name:     "float64 syntax error",
			flagName: "ratio",
			envKey:   "RATIO_ENV",
			setupFlag: func(t *testing.T) func() string {
				t.Setenv("RATIO_ENV", "not-a-float")
				ptr := Float64("ratio", 1.25, "", "RATIO_ENV")
				return func() string { return fmt.Sprint(*ptr) }
			},
			wantErr:          strconv.ErrSyntax,
			wantFailingValue: "1.25",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			Reset()
			defer Reset()
			setCommandlineArguments(t, []string{})
			readFailingValue := tc.setupFlag(t)
			t.Setenv("AFTER_ENV", "updated-after")
			afterPtr := String("after", "default-after", "", "AFTER_ENV")

			err := Parse()

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Parse() error = %v, want %v", err, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.flagName) {
				t.Errorf("Parse() error %q does not contain flag name %q", err.Error(), tc.flagName)
			}
			if !strings.Contains(err.Error(), tc.envKey) {
				t.Errorf("Parse() error %q does not contain env key %q", err.Error(), tc.envKey)
			}
			if got := readFailingValue(); got != tc.wantFailingValue {
				t.Errorf("failing flag value = %q, want %q", got, tc.wantFailingValue)
			}
			if got := *afterPtr; got != "default-after" {
				t.Errorf("subsequent flag value = %q, want %q", got, "default-after")
			}
			if Parsed() {
				t.Error("Parsed() = true, want false")
			}
		})
	}
}

func installRecordingSlogHandler(t *testing.T) *recordingSlogHandler {
	t.Helper()
	origLogger := slog.Default()
	handler := &recordingSlogHandler{}
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() {
		slog.SetDefault(origLogger)
	})
	return handler
}

func (h *recordingSlogHandler) Enabled(_ context.Context, _ slog.Level) bool {
	return true
}

func (h *recordingSlogHandler) Handle(ctx context.Context, record slog.Record) error {
	h.entries = append(h.entries, recordedLogEntry{
		ctx:     ctx,
		level:   record.Level,
		message: record.Message,
	})
	return nil
}

func (h *recordingSlogHandler) WithAttrs(_ []slog.Attr) slog.Handler {
	return h
}

func (h *recordingSlogHandler) WithGroup(_ string) slog.Handler {
	return h
}
