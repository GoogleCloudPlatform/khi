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

package astcheck

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

// TestAnalyzeFileSameLineStatements verifies that same_line_statements reports at most one issue per line in ascending order across production and test files while ignoring compliant single-statement blocks and headers.
func TestAnalyzeFileSameLineStatements(t *testing.T) {
	testCases := []struct {
		name    string
		relPath string
		src     string
		want    []StyleIssue
	}{
		// Reports same-line statements in functions, deduplicates three statements and nested blocks on one line, sorts out-of-order blocks, handles tight braces, and labels package-level closures as <file>.
		{
			name:    "flags and deduplicates same-line statements in production file",
			relPath: "pkg/demo/demo.go",
			src: `package demo

var pkgFn = func() { a := 1; _ = a }

func Run(ok bool) {
	x := 1; _ = x
	fn := func() { a := 1; b := 2; _, _ = a, b }
	_ = fn
	if ok { y := 1; _ = y }; _ = ok
	if ok {
		innerA := 1; _ = innerA
	}
	afterA := 1; afterB := 2
	_, _ = afterA, afterB
}

func tight() {a:=1;_=a}
`,
			want: []StyleIssue{
				{
					Rule:    rule.RuleSameLineStatements,
					Line:    3,
					Subject: "<file>",
					Reason:  sameLineStatementsReason,
				},
				{
					Rule:    rule.RuleSameLineStatements,
					Line:    6,
					Subject: "Run",
					Reason:  sameLineStatementsReason,
				},
				{
					Rule:    rule.RuleSameLineStatements,
					Line:    7,
					Subject: "Run",
					Reason:  sameLineStatementsReason,
				},
				{
					Rule:    rule.RuleSameLineStatements,
					Line:    9,
					Subject: "Run",
					Reason:  sameLineStatementsReason,
				},
				{
					Rule:    rule.RuleSameLineStatements,
					Line:    11,
					Subject: "Run",
					Reason:  sameLineStatementsReason,
				},
				{
					Rule:    rule.RuleSameLineStatements,
					Line:    13,
					Subject: "Run",
					Reason:  sameLineStatementsReason,
				},
				{
					Rule:    rule.RuleSameLineStatements,
					Line:    17,
					Subject: "tight",
					Reason:  sameLineStatementsReason,
				},
			},
		},
		// Reports same-line statements inside test functions and nested t.Run subtests.
		{
			name:    "flags same-line statements in test file",
			relPath: "pkg/demo/demo_test.go",
			src: `package demo

import "testing"

func TestSample(t *testing.T) {
	first := 1; _ = first
	t.Run("sub", func(t *testing.T) {
		second := 2; _ = second
	})
}
`,
			want: []StyleIssue{
				{
					Rule:    rule.RuleSameLineStatements,
					Line:    6,
					Subject: "TestSample",
					Reason:  sameLineStatementsReason,
				},
				{
					Rule:    rule.RuleSameLineStatements,
					Line:    8,
					Subject: "TestSample",
					Reason:  sameLineStatementsReason,
				},
			},
		},
		// Keeps compliant multi-line blocks, single-statement closures, if/for headers, and multi-value assignments free of issues.
		{
			name:    "allows compliant blocks and control headers",
			relPath: "pkg/demo/clean.go",
			src: `package demo

func helper() int { return 1 }

func Clean() int {
	a, b := 1, 2
	fn := func() int { return a + b }
	if v := helper(); v > 0 {
		return v + fn()
	}
	for i := 0; i < 3; i++ {
		_ = i
	}
	return 0
}
`,
			want: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fm, err := AnalyzeFile(tc.relPath, []byte(tc.src))

			if err != nil {
				t.Fatalf("AnalyzeFile() unexpected error: %v", err)
			}
			got := filterStyleIssuesByRule(fm.StyleIssues, rule.RuleSameLineStatements)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("same_line_statements issues mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestEvaluateSameLineStatementsRatchet verifies hard-limit reporting on new files and no-worsening ratchet enforcement on legacy production and test files.
func TestEvaluateSameLineStatementsRatchet(t *testing.T) {
	const singleProdSrc = `package demo

func Legacy() {
	x := 1; _ = x
}
`
	const twoProdSrc = `package demo

func Legacy() {
	x := 1; _ = x
	y := 2; _ = y
}
`
	const singleTestSrc = `package demo

import "testing"

func TestLegacy(t *testing.T) {
	x := 1; _ = x
}
`
	testCases := []struct {
		name      string
		relPath   string
		isTest    bool
		baseSrc   string
		hasBase   bool
		targetSrc string
		want      []rule.Finding
	}{
		// Keeps an unchanged legacy production file passing under the ratchet.
		{
			name:      "legacy production unchanged ratcheted",
			relPath:   "pkg/demo/demo.go",
			baseSrc:   singleProdSrc,
			hasBase:   true,
			targetSrc: singleProdSrc,
			want:      nil,
		},
		// Reports RATCHET_REGRESSION with all hotspots when a legacy production file adds another same-line statement pair.
		{
			name:      "legacy production worsened reports ratchet regression",
			relPath:   "pkg/demo/demo.go",
			baseSrc:   singleProdSrc,
			hasBase:   true,
			targetSrc: twoProdSrc,
			want: []rule.Finding{
				{
					Rule:      rule.RuleSameLineStatements,
					Kind:      rule.ViolationRatchetRegression,
					File:      "pkg/demo/demo.go",
					Line:      4,
					EndLine:   4,
					Subject:   "Legacy",
					Before:    1,
					HasBefore: true,
					After:     2,
					Limit:     0,
					Detail:    sameLineStatementsReason + " (+1 more occurrence(s) in file)",
					Hotspots: []rule.Hotspot{
						{
							Line:    4,
							Delta:   1,
							Summary: sameLineStatementsReason,
						},
						{
							Line:    5,
							Delta:   1,
							Summary: sameLineStatementsReason,
						},
					},
				},
			},
		},
		// Reports HARD_LIMIT on a new production file containing multiple statements on one line.
		{
			name:      "new production file reports hard limit",
			relPath:   "pkg/demo/demo.go",
			hasBase:   false,
			targetSrc: singleProdSrc,
			want: []rule.Finding{
				{
					Rule:    rule.RuleSameLineStatements,
					Kind:    rule.ViolationHardLimit,
					File:    "pkg/demo/demo.go",
					Line:    4,
					EndLine: 4,
					Subject: "Legacy",
					After:   1,
					Limit:   0,
					Detail:  sameLineStatementsReason,
					Hotspots: []rule.Hotspot{
						{
							Line:    4,
							Delta:   1,
							Summary: sameLineStatementsReason,
						},
					},
				},
			},
		},
		// Reports HARD_LIMIT on a new test file containing multiple statements on one line.
		{
			name:      "new test file reports hard limit",
			relPath:   "pkg/demo/demo_test.go",
			isTest:    true,
			hasBase:   false,
			targetSrc: singleTestSrc,
			want: []rule.Finding{
				{
					Rule:    rule.RuleSameLineStatements,
					Kind:    rule.ViolationHardLimit,
					File:    "pkg/demo/demo_test.go",
					Line:    6,
					EndLine: 6,
					Subject: "TestLegacy",
					After:   1,
					Limit:   0,
					Detail:  sameLineStatementsReason,
					Hotspots: []rule.Hotspot{
						{
							Line:    6,
							Delta:   1,
							Summary: sameLineStatementsReason,
						},
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			opts := Options{
				Thresholds: rule.DefaultThresholds(),
				ReadTargetFile: func(string) ([]byte, error) {
					return []byte(tc.targetSrc), nil
				},
				ReadBaseFile: func(string) ([]byte, bool, error) {
					return []byte(tc.baseSrc), tc.hasBase, nil
				},
			}
			changedLines := map[string]map[int]struct{}{
				tc.relPath: {4: {}},
			}
			if tc.isTest {
				opts.ChangedTestLinesByFile = changedLines
			} else {
				opts.ChangedProdLinesByFile = changedLines
			}

			res, err := Evaluate(opts)

			if err != nil {
				t.Fatalf("Evaluate() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, res.Findings); diff != "" {
				t.Errorf("Evaluate() findings mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
