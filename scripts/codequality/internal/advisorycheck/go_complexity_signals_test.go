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

package advisorycheck

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

// TestAnalyzeGoClosureSliceIndirection verifies closure_slice_indirection across production and test Go files, threshold boundaries, non-closure idioms, and legacy baselines.
func TestAnalyzeGoClosureSliceIndirection(t *testing.T) {
	testCases := []struct {
		name         string
		targetFiles  map[string]string
		baseFiles    map[string]string
		changedFiles []string
		changedLines map[string]map[int]struct{}
		want         []advisoryCheckSnapshot
	}{
		// Adding a []func() error literal with 4 inline closures in a production Go file triggers closure_slice_indirection.
		{
			name: "production file slice of four inline closures triggers",
			targetFiles: map[string]string{
				"pkg/svc/setup.go": `package svc

func runSteps() error {
	steps := []func() error{
		func() error { return nil },
		func() error { return nil },
		func() error { return nil },
		func() error { return nil },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/setup.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/setup.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/setup.go": {4: {}}},
			want: []advisoryCheckSnapshot{
				{Check: checkClosureSliceIndirection, File: "pkg/svc/setup.go", Symbol: "runSteps"},
			},
		},
		// Adding fixed-size, named-element-type, and keyed closure slices with >=4 inline closures in a test file triggers closure_slice_indirection.
		{
			name: "test file fixed-array named-func-type and keyed closure slices trigger",
			targetFiles: map[string]string{
				"pkg/svc/setup.go": "package svc\n",
				"pkg/svc/setup_test.go": `package svc

import "testing"

type stepFn func() error

func setupFixture(t *testing.T) {
	arr := [4]func(){
		func() {},
		func() {},
		func() {},
		func() {},
	}
	named := []stepFn{
		0: func() error { return nil },
		1: func() error { return nil },
		2: func() error { return nil },
		3: func() error { return nil },
	}
	_, _ = arr, named
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/setup_test.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/setup_test.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/setup_test.go": {8: {}, 14: {}}},
			want: []advisoryCheckSnapshot{
				{Check: checkClosureSliceIndirection, File: "pkg/svc/setup_test.go", Symbol: "setupFixture"},
				{Check: checkClosureSliceIndirection, File: "pkg/svc/setup_test.go", Symbol: "setupFixture"},
			},
		},
		// Slices with <=3 inline closures, declarative []struct tables, named function references, and map dispatch tables produce zero false positives.
		{
			name: "fewer than four closures struct tables named refs and maps do not trigger",
			targetFiles: map[string]string{
				"pkg/svc/clean.go": `package svc

func fnA() error { return nil }

func buildClean() {
	small := []func() error{
		func() error { return nil },
		func() error { return nil },
		func() error { return nil },
	}
	refs := []func() error{fnA, fnA, fnA, fnA}
	table := []struct {
		name string
		run  func() error
	}{
		{name: "a", run: func() error { return nil }},
		{name: "b", run: func() error { return nil }},
		{name: "c", run: func() error { return nil }},
		{name: "d", run: func() error { return nil }},
	}
	dispatch := map[string]func() error{
		"a": func() error { return nil },
		"b": func() error { return nil },
		"c": func() error { return nil },
		"d": func() error { return nil },
	}
	_, _, _, _ = small, refs, table, dispatch
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/clean.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/clean.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/clean.go": {6: {}, 11: {}, 12: {}, 21: {}}},
			want:         nil,
		},
		// Pre-existing closure slice in base is credited so untouched legacy code does not trigger, while adding a new closure slice in another function does.
		{
			name: "legacy closure slice is credited while new function addition triggers",
			targetFiles: map[string]string{
				"pkg/svc/setup.go": `package svc

func legacy() {
	steps := []func(){
		func() {},
		func() {},
		func() {},
		func() {},
	}
	_ = steps
}

func added() {
	steps := []func(){
		func() {},
		func() {},
		func() {},
		func() {},
	}
	_ = steps
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/setup.go": `package svc

func legacy() {
	steps := []func(){
		func() {},
		func() {},
		func() {},
		func() {},
	}
	_ = steps
}
`,
			},
			changedFiles: []string{"pkg/svc/setup.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/setup.go": {14: {}}},
			want: []advisoryCheckSnapshot{
				{Check: checkClosureSliceIndirection, File: "pkg/svc/setup.go", Symbol: "added"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			repoRoot := t.TempDir()
			writeRepoFiles(t, repoRoot, tc.targetFiles)
			req := rule.AdvisoryRequest{
				RepoRoot:     repoRoot,
				ChangedFiles: tc.changedFiles,
				ChangedLines: tc.changedLines,
				ReadBaseFile: func(rel string) ([]byte, bool, error) {
					s, ok := tc.baseFiles[rel]
					return []byte(s), ok, nil
				},
			}

			items, _, err := NewProvider().Evaluate(context.Background(), req)

			if err != nil {
				t.Fatalf("Evaluate() unexpected error: %v", err)
			}
			assertAdvisorySnapshots(t, items, tc.want)
		})
	}
}

// TestAnalyzeGoTestTRunUnwrapped verifies test_trun_unwrapped detection when t.Run closures are unwrapped into Test* bodies and zero false positives on table consolidation or simple deletion.
func TestAnalyzeGoTestTRunUnwrapped(t *testing.T) {
	testCases := []struct {
		name         string
		targetFiles  map[string]string
		baseFiles    map[string]string
		changedFiles []string
		want         []advisoryCheckSnapshot
		wantEvidence map[string]any
	}{
		// Unwrapping a standalone t.Run closure into the enclosing Test* body triggers test_trun_unwrapped with subtest and entry complexity evidence.
		{
			name: "unwrapping standalone t.Run into Test body triggers test_trun_unwrapped",
			targetFiles: map[string]string{
				"pkg/svc/svc.go": "package svc\n",
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestParser(t *testing.T) {
	if got := run(); got != "ok" {
		if got == "" {
			t.Log("empty")
			t.Errorf("empty")
		}
		t.Errorf("got %q", got)
	}
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestParser(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		if got := run(); got != "ok" {
			if got == "" {
				t.Log("empty")
				t.Errorf("empty")
			}
			t.Errorf("got %q", got)
		}
	})
}
`,
			},
			changedFiles: []string{"pkg/svc/svc_test.go"},
			want: []advisoryCheckSnapshot{
				{Check: checkTestCasesReduced, File: "pkg/svc/svc_test.go", Symbol: "TestParser"},
				{Check: checkTestTRunUnwrapped, File: "pkg/svc/svc_test.go", Symbol: "TestParser"},
			},
			wantEvidence: map[string]any{
				"before_subtests":        1,
				"after_subtests":         0,
				"before_entry_cognitive": 0,
				"after_entry_cognitive":  3,
			},
		},
		// Unwrapping t.Run inside a table-driven for loop triggers test_trun_unwrapped while table row count stays constant.
		{
			name: "unwrapping t.Run inside table loop triggers test_trun_unwrapped",
			targetFiles: map[string]string{
				"pkg/svc/svc.go": "package svc\n",
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestTable(t *testing.T) {
	cases := []struct{ name, want string }{{name: "a", want: "a"}, {name: "b", want: "b"}}
	for _, tc := range cases {
		if got := run(tc.name); got != tc.want {
			t.Log(tc.name)
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestTable(t *testing.T) {
	cases := []struct{ name, want string }{{name: "a", want: "a"}, {name: "b", want: "b"}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := run(tc.name); got != tc.want {
				t.Log(tc.name)
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
`,
			},
			changedFiles: []string{"pkg/svc/svc_test.go"},
			want: []advisoryCheckSnapshot{
				{Check: checkTestTRunUnwrapped, File: "pkg/svc/svc_test.go", Symbol: "TestTable"},
			},
			wantEvidence: map[string]any{
				"before_subtests":        1,
				"after_subtests":         0,
				"before_entry_cognitive": 1,
				"after_entry_cognitive":  3,
			},
		},
		// Consolidating standalone t.Run blocks into a table loop that keeps t.Run emits zero test_trun_unwrapped findings.
		{
			name: "consolidating standalone t.Runs into table with t.Run has zero false positives",
			targetFiles: map[string]string{
				"pkg/svc/svc.go": "package svc\n",
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestSeries(t *testing.T) {
	cases := []struct{ name, want string }{{name: "a", want: "a"}, {name: "b", want: "b"}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := run(tc.name); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestSeries(t *testing.T) {
	t.Run("a", func(t *testing.T) {
		if got := run("a"); got != "a" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("b", func(t *testing.T) {
		if got := run("b"); got != "b" {
			t.Errorf("got %q", got)
		}
	})
}
`,
			},
			changedFiles: []string{"pkg/svc/svc_test.go"},
			want:         nil,
		},
		// Deleting a standalone t.Run without moving branching into the Test* body does not emit test_trun_unwrapped.
		{
			name: "deleting t.Run without increasing Test entry complexity does not emit test_trun_unwrapped",
			targetFiles: map[string]string{
				"pkg/svc/svc.go": "package svc\n",
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestDropSub(t *testing.T) {
	t.Run("a", func(t *testing.T) {
		if run("a") != "a" {
			t.Errorf("bad")
		}
	})
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestDropSub(t *testing.T) {
	t.Run("a", func(t *testing.T) {
		if run("a") != "a" {
			t.Errorf("bad")
		}
	})
	t.Run("b", func(t *testing.T) {
		if run("b") != "b" {
			t.Errorf("bad")
		}
	})
}
`,
			},
			changedFiles: []string{"pkg/svc/svc_test.go"},
			want: []advisoryCheckSnapshot{
				{Check: checkTestAssertionWeakened, File: "pkg/svc/svc_test.go", Symbol: "TestDropSub"},
				{Check: checkTestCasesReduced, File: "pkg/svc/svc_test.go", Symbol: "TestDropSub"},
			},
		},
		// Unwrapping t.Run during a cross-file Test* move still triggers test_trun_unwrapped.
		{
			name: "cross-file move unwrapping t.Run still triggers test_trun_unwrapped",
			targetFiles: map[string]string{
				"pkg/svc/svc.go":      "package svc\n",
				"pkg/svc/svc_test.go": "package svc\n",
				"pkg/svc/svc_integration_test.go": `package svc

import "testing"

func TestMoved(t *testing.T) {
	if run("a") != "a" {
		t.Log("mismatch")
		t.Errorf("bad")
	}
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestMoved(t *testing.T) {
	t.Run("a", func(t *testing.T) {
		if run("a") != "a" {
			t.Log("mismatch")
			t.Errorf("bad")
		}
	})
}
`,
			},
			changedFiles: []string{"pkg/svc/svc_test.go", "pkg/svc/svc_integration_test.go"},
			want: []advisoryCheckSnapshot{
				{Check: checkTestCasesReduced, File: "pkg/svc/svc_integration_test.go", Symbol: "TestMoved"},
				{Check: checkTestTRunUnwrapped, File: "pkg/svc/svc_integration_test.go", Symbol: "TestMoved"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			repoRoot := t.TempDir()
			writeRepoFiles(t, repoRoot, tc.targetFiles)
			req := rule.AdvisoryRequest{
				RepoRoot:     repoRoot,
				ChangedFiles: tc.changedFiles,
				ReadBaseFile: func(rel string) ([]byte, bool, error) {
					s, ok := tc.baseFiles[rel]
					return []byte(s), ok, nil
				},
			}

			items, _, err := NewProvider().Evaluate(context.Background(), req)

			if err != nil {
				t.Fatalf("Evaluate() unexpected error: %v", err)
			}
			assertAdvisorySnapshots(t, items, tc.want)
			if tc.wantEvidence != nil {
				assertCheckEvidence(t, items, checkTestTRunUnwrapped, tc.wantEvidence)
			}
		})
	}
}

func assertCheckEvidence(t *testing.T, items []rule.QAItem, check string, want map[string]any) {
	t.Helper()
	for _, item := range items {
		if item.Check == check {
			if diff := cmp.Diff(want, item.Evidence); diff != "" {
				t.Errorf("%s evidence mismatch (-want +got):\n%s", check, diff)
			}
			return
		}
	}
	t.Errorf("missing expected advisory check %q in %+v", check, items)
}

// TestAnalyzeGoTestTRunShellWrapper verifies test_trun_shell_wrapper flags newly added or converted shell Test* functions while ignoring shared-setup, table-driven, helper, and legacy shell tests.
func TestAnalyzeGoTestTRunShellWrapper(t *testing.T) {
	testCases := []struct {
		name         string
		targetFiles  map[string]string
		baseFiles    map[string]string
		changedFiles []string
		changedLines map[string]map[int]struct{}
		want         []advisoryCheckSnapshot
		wantLine     int
	}{
		// Flags a newly added Test* function whose body contains only standalone t.Run calls without shared setup or a table loop.
		{
			name: "multiple standalone t.Run blocks without shared setup trigger",
			targetFiles: map[string]string{
				"pkg/svc/cache.go": "package svc\n",
				"pkg/svc/cache_test.go": `package svc

import "testing"

func TestCache(t *testing.T) {
	t.Run("first", func(t *testing.T) {
		_ = 1
	})
	t.Run("second", func(t *testing.T) {
		_ = 2
	})
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/cache_test.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/cache_test.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/cache_test.go": {5: {}}},
			want: []advisoryCheckSnapshot{
				{Check: checkTestTRunShellWrapper, File: "pkg/svc/cache_test.go", Symbol: "TestCache"},
			},
			wantLine: 5,
		},
		// Flags a shell Test* function that starts with t.Parallel() followed only by a standalone t.Run call.
		{
			name: "leading t.Parallel with single standalone t.Run triggers",
			targetFiles: map[string]string{
				"pkg/svc/cache.go": "package svc\n",
				"pkg/svc/cache_test.go": `package svc

import "testing"

func TestCacheParallel(t *testing.T) {
	t.Parallel()
	t.Run("only", func(t *testing.T) {
		_ = 1
	})
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/cache_test.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/cache_test.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/cache_test.go": {5: {}}},
			want: []advisoryCheckSnapshot{
				{Check: checkTestTRunShellWrapper, File: "pkg/svc/cache_test.go", Symbol: "TestCacheParallel"},
			},
			wantLine: 5,
		},
		// Flags an existing Test* function when removing its shared setup turns it into a shell wrapper.
		{
			name: "removing shared setup converts test into shell wrapper",
			baseFiles: map[string]string{
				"pkg/svc/cache_test.go": `package svc

import "testing"

func TestCache(t *testing.T) {
	dir := t.TempDir()
	t.Run("first", func(t *testing.T) {
		if dir == "" {
			t.Fatal("empty dir")
		}
	})
}
`,
			},
			targetFiles: map[string]string{
				"pkg/svc/cache.go": "package svc\n",
				"pkg/svc/cache_test.go": `package svc

import "testing"

func TestCache(t *testing.T) {
	t.Run("first", func(t *testing.T) {
		if t.TempDir() == "" {
			t.Fatal("empty dir")
		}
	})
}
`,
			},
			changedFiles: []string{"pkg/svc/cache_test.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/cache_test.go": {7: {}}},
			want: []advisoryCheckSnapshot{
				{Check: checkTestTRunShellWrapper, File: "pkg/svc/cache_test.go", Symbol: "TestCache"},
			},
			wantLine: 5,
		},
		// Does not flag a pre-existing legacy shell wrapper when an edit occurs inside one of its subtests.
		{
			name: "pre-existing legacy shell wrapper is credited",
			baseFiles: map[string]string{
				"pkg/svc/cache_test.go": `package svc

import "testing"

func TestLegacyShell(t *testing.T) {
	t.Run("first", func(t *testing.T) {
		_ = 1
	})
}
`,
			},
			targetFiles: map[string]string{
				"pkg/svc/cache.go": "package svc\n",
				"pkg/svc/cache_test.go": `package svc

import "testing"

func TestLegacyShell(t *testing.T) {
	t.Run("first", func(t *testing.T) {
		_ = 2
	})
}
`,
			},
			changedFiles: []string{"pkg/svc/cache_test.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/cache_test.go": {7: {}}},
		},
		// Allows shared-setup tests, table-driven tests, empty or t.Parallel-only tests, helper functions, and non-literal t.Run dispatchers.
		{
			name: "valid test shapes and helpers do not trigger",
			targetFiles: map[string]string{
				"pkg/svc/cache.go": "package svc\n",
				"pkg/svc/cache_test.go": `package svc

import "testing"

type runner struct{}

type parallelWithArg struct{}

var (
	otherRunner runner
	otherArg    parallelWithArg
	sharedCh    chan int
)

func (runner) Run(_ string, _ func()) {}
func (runner) Parallel()              {}
func (parallelWithArg) Parallel(int)  {}

func runShared(t *testing.T) {
	t.Run("inside-helper", func(t *testing.T) {})
}

func TestWithSharedSetup(t *testing.T) {
	dir := t.TempDir()
	t.Run("a", func(t *testing.T) { _ = dir })
	t.Run("b", func(t *testing.T) { _ = dir })
}

func TestTableDriven(t *testing.T) {
	for _, name := range []string{"a", "b"} {
		t.Run(name, func(t *testing.T) {})
	}
}

func TestEmpty(t *testing.T) {}

func TestParallelOnly(t *testing.T) {
	t.Parallel()
}

func TestNonLiteralDispatch(t *testing.T) {
	t.Run("shared", runShared)
}

func TestNonTestingRun(t *testing.T) {
	(runner{}).Run("a", func() {})
}

func TestNonTestingParallelIdent(t *testing.T) {
	otherRunner.Parallel()
	t.Run("a", func(t *testing.T) {})
}

func TestParallelWithArg(t *testing.T) {
	otherArg.Parallel(1)
	t.Run("a", func(t *testing.T) {})
}

func TestNonCallLeadingExpr(t *testing.T) {
	<-sharedCh
	t.Run("a", func(t *testing.T) {})
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/cache_test.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/cache_test.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/cache_test.go": {13: {}, 19: {}, 25: {}, 27: {}, 31: {}, 35: {}}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			repoRoot := t.TempDir()
			writeRepoFiles(t, repoRoot, tc.targetFiles)
			req := rule.AdvisoryRequest{
				RepoRoot:     repoRoot,
				ChangedFiles: tc.changedFiles,
				ChangedLines: tc.changedLines,
				ReadBaseFile: func(rel string) ([]byte, bool, error) {
					s, ok := tc.baseFiles[rel]
					return []byte(s), ok, nil
				},
			}

			items, _, err := NewProvider().Evaluate(context.Background(), req)

			if err != nil {
				t.Fatalf("Evaluate() unexpected error: %v", err)
			}
			assertAdvisorySnapshots(t, items, tc.want)
			if tc.wantLine > 0 && len(items) == 1 {
				if items[0].Line != tc.wantLine {
					t.Errorf("items[0].Line = %d, want %d", items[0].Line, tc.wantLine)
				}
			}
		})
	}
}
