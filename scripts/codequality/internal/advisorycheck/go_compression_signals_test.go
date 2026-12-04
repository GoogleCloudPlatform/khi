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
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

// TestAnalyzeGoSingleLineCompositeLitThresholds verifies single_line_composite_lit line-length and element-count boundaries, per-line deduplication, package-level literals, and test file coverage.
func TestAnalyzeGoSingleLineCompositeLitThresholds(t *testing.T) {
	line180 := buildThreeEltRecordLine(t, 180, "x")
	line180Runes := buildThreeEltRecordLine(t, 180, "あ")
	line181 := buildThreeEltRecordLine(t, 181, "x")
	line190TwoElts := buildTwoEltRecordLine(t, 190)
	nestedLine := buildNestedTwoOuterThreeInnerLine(t, 195)

	testCases := []struct {
		name          string
		targetFiles   map[string]string
		baseFiles     map[string]string
		changedFiles  []string
		changedLines  map[string]map[int]struct{}
		want          []advisoryCheckSnapshot
		wantFirstLine int
		wantFirstEvid map[string]any
		wantPrompt    string
	}{
		// Reports a 3-element single-line composite literal when trimmed line length reaches 181 characters.
		{
			name: "three elements on 181-character line triggers",
			targetFiles: map[string]string{
				"pkg/svc/lit.go": wrapInRecordFunc(line181),
			},
			baseFiles: map[string]string{
				"pkg/svc/lit.go": "package svc\n",
			},
			changedFiles: []string{"pkg/svc/lit.go"},
			changedLines: map[string]map[int]struct{}{
				"pkg/svc/lit.go": {10: {}},
			},
			want: []advisoryCheckSnapshot{
				{
					Check:  checkSingleLineCompositeLit,
					File:   "pkg/svc/lit.go",
					Symbol: "build",
				},
			},
			wantFirstLine: 10,
			wantFirstEvid: map[string]any{
				"element_count": 3,
				"line_length":   181,
				"before_count":  0,
				"after_count":   1,
			},
			wantPrompt: singleLineCompositeLitPrompt,
		},
		// Deduplicates multiple qualifying inner literals on the same line to a single finding.
		{
			name: "nested single-line literals deduplicate to one finding per line",
			targetFiles: map[string]string{
				"pkg/svc/nested.go": wrapInNestedRecordFunc(nestedLine),
			},
			baseFiles: map[string]string{
				"pkg/svc/nested.go": "package svc\n",
			},
			changedFiles: []string{"pkg/svc/nested.go"},
			changedLines: map[string]map[int]struct{}{
				"pkg/svc/nested.go": {15: {}},
			},
			want: []advisoryCheckSnapshot{
				{
					Check:  checkSingleLineCompositeLit,
					File:   "pkg/svc/nested.go",
					Symbol: "build",
				},
			},
			wantFirstLine: 15,
			wantFirstEvid: map[string]any{
				"element_count": 3,
				"line_length":   195,
				"before_count":  0,
				"after_count":   1,
			},
			wantPrompt: singleLineCompositeLitPrompt,
		},
		// Reports package-level 4-element slice var literals and literals inside *_test.go files.
		{
			name: "package-level var and test file literals trigger",
			targetFiles: map[string]string{
				"pkg/svc/vars.go": `package svc

var entries = []string{"alpha", "beta", "gamma", "` + strings.Repeat("x", 135) + `"}
`,
				"pkg/svc/vars_test.go": wrapInRecordFunc(line181),
			},
			baseFiles: map[string]string{
				"pkg/svc/vars.go":      "package svc\n",
				"pkg/svc/vars_test.go": "package svc\n",
			},
			changedFiles: []string{"pkg/svc/vars.go", "pkg/svc/vars_test.go"},
			changedLines: map[string]map[int]struct{}{
				"pkg/svc/vars.go":      {3: {}},
				"pkg/svc/vars_test.go": {10: {}},
			},
			want: []advisoryCheckSnapshot{
				{
					Check:  checkSingleLineCompositeLit,
					File:   "pkg/svc/vars.go",
					Symbol: "<file>",
				},
				{
					Check:  checkSingleLineCompositeLit,
					File:   "pkg/svc/vars_test.go",
					Symbol: "build",
				},
			},
		},
		// Allows 180-character ASCII lines, 180-rune Unicode lines, 2-element long lines, multi-line literals, and short literals containing closures or nested structs.
		{
			name: "boundary lengths two elements multiline and short closure or nested literals stay clean",
			targetFiles: map[string]string{
				"pkg/svc/clean.go": `package svc

type record struct {
	first  string
	second string
	third  string
}

type holder struct {
	first  string
	nested record
	run    func()
}

func externalDecl()

func clean() {
	` + line180 + `
	_ = entry
	` + strings.Replace(line180Runes, "entry :=", "other :=", 1) + `
	_ = other
	` + strings.Replace(line190TwoElts, "entry :=", "pair :=", 1) + `
	_ = pair
	short := holder{first: "a", nested: record{first: "1", second: "2", third: "3"}, run: func() {}}
	_ = short
	multi := record{
		first:  "a",
		second: "b",
		third:  "` + strings.Repeat("z", 180) + `",
	}
	_ = multi
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/clean.go": "package svc\n",
			},
			changedFiles: []string{"pkg/svc/clean.go"},
			changedLines: map[string]map[int]struct{}{
				"pkg/svc/clean.go": {18: {}, 20: {}, 22: {}, 24: {}, 26: {}},
			},
			want: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			items := evaluateCompressionFixtures(t, tc.targetFiles, tc.baseFiles, tc.changedFiles, tc.changedLines)

			assertAdvisorySnapshots(t, items, tc.want)
			if len(items) == 0 {
				return
			}
			if tc.wantFirstLine != 0 && items[0].Line != tc.wantFirstLine {
				t.Errorf("items[0].Line = %d, want %d", items[0].Line, tc.wantFirstLine)
			}
			if tc.wantFirstEvid != nil {
				if diff := cmp.Diff(tc.wantFirstEvid, items[0].Evidence); diff != "" {
					t.Errorf("items[0].Evidence mismatch (-want +got):\n%s", diff)
				}
			}
			if tc.wantPrompt != "" && items[0].ReviewPrompt != tc.wantPrompt {
				t.Errorf("items[0].ReviewPrompt = %q, want %q", items[0].ReviewPrompt, tc.wantPrompt)
			}
		})
	}
}

// TestAnalyzeGoSingleLineCompositeLitSkippingAndBaselines verifies generated/testdata exclusions and per-function baseline crediting for single_line_composite_lit.
func TestAnalyzeGoSingleLineCompositeLitSkippingAndBaselines(t *testing.T) {
	line181 := buildThreeEltRecordLine(t, 181, "x")
	line181Second := strings.Replace(line181, "entry :=", "second :=", 1)

	testCases := []struct {
		name          string
		targetFiles   map[string]string
		baseFiles     map[string]string
		changedFiles  []string
		changedLines  map[string]map[int]struct{}
		want          []advisoryCheckSnapshot
		wantFirstLine int
	}{
		// Skips pkg/generated, zzz_generated files, root and nested testdata directories, and files with a Code generated header.
		{
			name: "skips generated and testdata files",
			targetFiles: map[string]string{
				"pkg/generated/gen.go":           wrapInRecordFunc(line181),
				"pkg/svc/zzz_generated_items.go": wrapInRecordFunc(line181),
				"pkg/svc/testdata/fixture.go":    wrapInRecordFunc(line181),
				"testdata/root_fixture.go":       wrapInRecordFunc(line181),
				"pkg/svc/header_gen.go":          "// Code generated by tool. DO NOT EDIT.\n" + wrapInRecordFunc(line181),
			},
			changedFiles: []string{
				"pkg/generated/gen.go",
				"pkg/svc/zzz_generated_items.go",
				"pkg/svc/testdata/fixture.go",
				"testdata/root_fixture.go",
				"pkg/svc/header_gen.go",
			},
			want: nil,
		},
		// Credits an untouched legacy literal and flags only a newly added literal in the same function.
		{
			name: "credits untouched legacy literal and flags added literal in same function",
			targetFiles: map[string]string{
				"pkg/svc/lit.go": `package svc

type record struct {
	first  string
	second string
	third  string
}

func build() {
	` + line181 + `
	_ = entry
	` + line181Second + `
	_ = second
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/lit.go": wrapInRecordFunc(line181),
			},
			changedFiles: []string{"pkg/svc/lit.go"},
			changedLines: map[string]map[int]struct{}{
				"pkg/svc/lit.go": {12: {}},
			},
			want: []advisoryCheckSnapshot{
				{
					Check:  checkSingleLineCompositeLit,
					File:   "pkg/svc/lit.go",
					Symbol: "build",
				},
			},
			wantFirstLine: 12,
		},
		// Flags a new literal in funcB even when a legacy literal is removed from funcA.
		{
			name: "removing literal in one function leaves addition in sibling function flagged",
			targetFiles: map[string]string{
				"pkg/svc/lit.go": `package svc

type record struct {
	first  string
	second string
	third  string
}

func funcA() {}

func funcB() {
	` + line181 + `
	_ = entry
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/lit.go": `package svc

type record struct {
	first  string
	second string
	third  string
}

func funcA() {
	` + line181 + `
	_ = entry
}

func funcB() {}
`,
			},
			changedFiles: []string{"pkg/svc/lit.go"},
			changedLines: map[string]map[int]struct{}{
				"pkg/svc/lit.go": {12: {}},
			},
			want: []advisoryCheckSnapshot{
				{
					Check:  checkSingleLineCompositeLit,
					File:   "pkg/svc/lit.go",
					Symbol: "funcB",
				},
			},
			wantFirstLine: 12,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			items := evaluateCompressionFixtures(t, tc.targetFiles, tc.baseFiles, tc.changedFiles, tc.changedLines)

			assertAdvisorySnapshots(t, items, tc.want)
			if len(items) == 0 {
				return
			}
			if tc.wantFirstLine != 0 && items[0].Line != tc.wantFirstLine {
				t.Errorf("items[0].Line = %d, want %d", items[0].Line, tc.wantFirstLine)
			}
		})
	}
}

// TestAnalyzeGoCompoundTestAssert verifies compound_test_assert detection across failure methods, parenthesized and nested assertions, boolean-chain boundaries, production/skipped exclusions, and differential baselines.
func TestAnalyzeGoCompoundTestAssert(t *testing.T) {
	testCases := []struct {
		name          string
		targetFiles   map[string]string
		baseFiles     map[string]string
		changedFiles  []string
		changedLines  map[string]map[int]struct{}
		want          []advisoryCheckSnapshot
		wantFirstLine int
		wantFirstEvid map[string]any
		wantPrompt    string
	}{
		// Reports if statements with >=3 top-level || operators across Error, Errorf, Fatal, Fatalf, parentheses, else-if, and nested body calls.
		{
			name: "flags four or more disjuncts across testing failure methods",
			targetFiles: map[string]string{
				"pkg/svc/svc.go": "package svc\n",
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestCompound(t *testing.T) {
	a, b, c, d, e, strict := false, false, false, false, false, true
	if a || b || c || d {
		t.Error("mismatch")
	}
	if (a || b) || (c || d) {
		t.Errorf("mismatch")
	}
	if a || b || c || d || e {
		t.Fatal("mismatch")
	}
	if strict {
		t.Log("ok")
	} else if a || b || c || d {
		t.Fatalf("mismatch")
	}
	if a || b || c || d {
		if strict {
			t.Errorf("nested mismatch")
		}
	}
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/svc_test.go": "package svc\n",
			},
			changedFiles: []string{"pkg/svc/svc_test.go"},
			changedLines: map[string]map[int]struct{}{
				"pkg/svc/svc_test.go": {7: {}, 10: {}, 13: {}, 18: {}, 21: {}},
			},
			want: []advisoryCheckSnapshot{
				{
					Check:  checkCompoundTestAssert,
					File:   "pkg/svc/svc_test.go",
					Symbol: "TestCompound",
				},
				{
					Check:  checkCompoundTestAssert,
					File:   "pkg/svc/svc_test.go",
					Symbol: "TestCompound",
				},
				{
					Check:  checkCompoundTestAssert,
					File:   "pkg/svc/svc_test.go",
					Symbol: "TestCompound",
				},
				{
					Check:  checkCompoundTestAssert,
					File:   "pkg/svc/svc_test.go",
					Symbol: "TestCompound",
				},
				{
					Check:  checkCompoundTestAssert,
					File:   "pkg/svc/svc_test.go",
					Symbol: "TestCompound",
				},
			},
			wantFirstLine: 7,
			wantFirstEvid: map[string]any{
				"before_count": 0,
				"after_count":  5,
			},
			wantPrompt: compoundTestAssertPrompt,
		},
		// Allows <=2 || operators, top-level && guards, non-failure bodies, non-testing receivers, nested FuncLit assertions, production files, testdata, and generated test files.
		{
			name: "allows three disjuncts top-level and non-failure bodies and non-test or skipped files",
			targetFiles: map[string]string{
				"pkg/svc/svc.go": `package svc

type fakeLogger struct{}

func (fakeLogger) Errorf(string) {}

func check(t fakeLogger, a, b, c, d bool) {
	if a || b || c || d {
		t.Errorf("prod")
	}
}
`,
				"pkg/svc/svc_test.go": `package svc

import "testing"

type logger struct{}

func (logger) Error(string) {}

func TestClean(t *testing.T) {
	a, b, c, d, e, ready := false, false, false, false, false, true
	var log logger
	if a || b || c {
		t.Errorf("three disjuncts")
	}
	if (a || b || c || d) && ready {
		t.Errorf("top-level and")
	}
	if a || (b && (c || d || e)) {
		t.Errorf("nested or inside and")
	}
	if a || b || c || d {
		t.Log("diagnostic only")
	}
	if a || b || c || d {
		log.Error("non-testing receiver")
	}
	if a || b || c || d {
		t.Run("nested", func(t *testing.T) {
			t.Errorf("inside closure")
		})
	}
}
`,
				"pkg/svc/testdata/sample_test.go": `package svc

import "testing"

func TestFixture(t *testing.T) {
	a, b, c, d := false, false, false, false
	if a || b || c || d {
		t.Errorf("testdata")
	}
}
`,
				"pkg/svc/gen_test.go": `// Code generated by tool. DO NOT EDIT.
package svc

import "testing"

func TestGen(t *testing.T) {
	a, b, c, d := false, false, false, false
	if a || b || c || d {
		t.Errorf("generated")
	}
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/svc.go":                  "package svc\n",
				"pkg/svc/svc_test.go":             "package svc\n",
				"pkg/svc/testdata/sample_test.go": "package svc\n",
				"pkg/svc/gen_test.go":             "package svc\n",
			},
			changedFiles: []string{
				"pkg/svc/svc.go",
				"pkg/svc/svc_test.go",
				"pkg/svc/testdata/sample_test.go",
				"pkg/svc/gen_test.go",
			},
			changedLines: map[string]map[int]struct{}{
				"pkg/svc/svc.go":      {8: {}},
				"pkg/svc/svc_test.go": {12: {}, 15: {}, 18: {}, 21: {}, 24: {}, 27: {}},
			},
			want: nil,
		},
		// Credits an untouched legacy compound assertion and reports only the newly added changed line.
		{
			name: "credits legacy assertion and flags newly added line",
			targetFiles: map[string]string{
				"pkg/svc/svc.go": "package svc\n",
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestLegacy(t *testing.T) {
	a, b, c, d := false, false, false, false
	if a || b || c || d {
		t.Errorf("legacy")
	}
	if a || b || c || d {
		t.Errorf("added")
	}
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestLegacy(t *testing.T) {
	a, b, c, d := false, false, false, false
	if a || b || c || d {
		t.Errorf("legacy")
	}
}
`,
			},
			changedFiles: []string{"pkg/svc/svc_test.go"},
			changedLines: map[string]map[int]struct{}{
				"pkg/svc/svc_test.go": {10: {}},
			},
			want: []advisoryCheckSnapshot{
				{
					Check:  checkCompoundTestAssert,
					File:   "pkg/svc/svc_test.go",
					Symbol: "TestLegacy",
				},
			},
			wantFirstLine: 10,
			wantFirstEvid: map[string]any{
				"before_count": 1,
				"after_count":  2,
			},
		},
		// Keeps an untouched legacy compound assertion silent when another line changes.
		{
			name: "untouched legacy compound assertion emits zero findings",
			targetFiles: map[string]string{
				"pkg/svc/svc.go": "package svc\n",
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestLegacy(t *testing.T) {
	a, b, c, d := false, false, false, false
	if a || b || c || d {
		t.Errorf("legacy")
	}
	t.Log("unrelated edit")
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestLegacy(t *testing.T) {
	a, b, c, d := false, false, false, false
	if a || b || c || d {
		t.Errorf("legacy")
	}
}
`,
			},
			changedFiles: []string{"pkg/svc/svc_test.go"},
			changedLines: map[string]map[int]struct{}{
				"pkg/svc/svc_test.go": {10: {}},
			},
			want: nil,
		},
		// Preserves baseline credit when moving a legacy test containing a compound assertion into an integration file.
		{
			name: "cross-file move preserves legacy compound assertion credit",
			targetFiles: map[string]string{
				"pkg/svc/svc.go":      "package svc\n",
				"pkg/svc/svc_test.go": "package svc\n",
				"pkg/svc/svc_integration_test.go": `package svc

import "testing"

func TestMoved(t *testing.T) {
	a, b, c, d := false, false, false, false
	if a || b || c || d {
		t.Errorf("legacy")
	}
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/svc_test.go": `package svc

import "testing"

func TestMoved(t *testing.T) {
	a, b, c, d := false, false, false, false
	if a || b || c || d {
		t.Errorf("legacy")
	}
}
`,
			},
			changedFiles: []string{"pkg/svc/svc_test.go", "pkg/svc/svc_integration_test.go"},
			want:         nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			items := evaluateCompressionFixtures(t, tc.targetFiles, tc.baseFiles, tc.changedFiles, tc.changedLines)

			assertAdvisorySnapshots(t, items, tc.want)
			if len(items) == 0 {
				return
			}
			if tc.wantFirstLine != 0 && items[0].Line != tc.wantFirstLine {
				t.Errorf("items[0].Line = %d, want %d", items[0].Line, tc.wantFirstLine)
			}
			if tc.wantFirstEvid != nil {
				if diff := cmp.Diff(tc.wantFirstEvid, items[0].Evidence); diff != "" {
					t.Errorf("items[0].Evidence mismatch (-want +got):\n%s", diff)
				}
			}
			if tc.wantPrompt != "" && items[0].ReviewPrompt != tc.wantPrompt {
				t.Errorf("items[0].ReviewPrompt = %q, want %q", items[0].ReviewPrompt, tc.wantPrompt)
			}
		})
	}
}

func evaluateCompressionFixtures(
	t *testing.T,
	targetFiles map[string]string,
	baseFiles map[string]string,
	changedFiles []string,
	changedLines map[string]map[int]struct{},
) []rule.QAItem {
	t.Helper()
	repoRoot := t.TempDir()
	writeRepoFiles(t, repoRoot, targetFiles)
	req := rule.AdvisoryRequest{
		RepoRoot:     repoRoot,
		ChangedFiles: changedFiles,
		ChangedLines: changedLines,
		ReadBaseFile: func(rel string) ([]byte, bool, error) {
			src, ok := baseFiles[rel]
			return []byte(src), ok, nil
		},
	}

	items, _, err := NewProvider().Evaluate(context.Background(), req)
	if err != nil {
		t.Fatalf("Evaluate() unexpected error: %v", err)
	}
	return items
}

func buildThreeEltRecordLine(t *testing.T, targetLen int, padChar string) string {
	t.Helper()
	const prefix = `entry := record{first: "a", second: "b", third: "`
	const suffix = `"}`
	padCount := targetLen - utf8.RuneCountInString(prefix) - utf8.RuneCountInString(suffix)
	line := prefix + strings.Repeat(padChar, padCount) + suffix
	if got := utf8.RuneCountInString(strings.TrimSpace(line)); got != targetLen {
		t.Fatalf("built line length = %d, want %d", got, targetLen)
	}
	return line
}

func buildTwoEltRecordLine(t *testing.T, targetLen int) string {
	t.Helper()
	const prefix = `entry := record{first: "a", second: "`
	const suffix = `"}`
	padCount := targetLen - len(prefix) - len(suffix)
	line := prefix + strings.Repeat("x", padCount) + suffix
	if got := len(strings.TrimSpace(line)); got != targetLen {
		t.Fatalf("built line length = %d, want %d", got, targetLen)
	}
	return line
}

func buildNestedTwoOuterThreeInnerLine(t *testing.T, targetLen int) string {
	t.Helper()
	const prefix = `outer := pair{left: record{first: "a", second: "b", third: "`
	const suffix = `"}, right: record{first: "c", second: "d", third: "e"}}`
	padCount := targetLen - len(prefix) - len(suffix)
	line := prefix + strings.Repeat("x", padCount) + suffix
	if got := len(strings.TrimSpace(line)); got != targetLen {
		t.Fatalf("built line length = %d, want %d", got, targetLen)
	}
	return line
}

func wrapInRecordFunc(line string) string {
	return `package svc

type record struct {
	first  string
	second string
	third  string
}

func build() {
	` + line + `
	_ = entry
}
`
}

func wrapInNestedRecordFunc(line string) string {
	return `package svc

type record struct {
	first  string
	second string
	third  string
}

type pair struct {
	left  record
	right record
}

func build() {
	` + line + `
	_ = outer
}
`
}
