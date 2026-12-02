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

// TestAnalyzeFileAAAPhaseComments verifies that standalone AAA phase labels are flagged only inside Go test function bodies without false positives on explanatory or doc comments.
func TestAnalyzeFileAAAPhaseComments(t *testing.T) {
	testCases := []struct {
		name    string
		relPath string
		src     string
		want    []StyleIssue
	}{
		// Flags standalone line and block phase comments inside Test*, t.Run, and test helper functions including lines after trailing code comments.
		{
			name:    "flags standalone phase labels in test file",
			relPath: "pkg/demo/demo_test.go",
			src: `package demo

import "testing"

func TestSample(t *testing.T) {
	// Arrange.
	x := 1 // setup note
	// Act:
	y := x + 1

	t.Run("sub", func(t *testing.T) {
		/* assert */
		if y != 2 {
			t.Fatal("bad")
		}
	})
}

func checkHelper(t *testing.T) {
	// ASSERT
	t.Helper()
}
`,
			want: []StyleIssue{
				{Rule: rule.RuleAAAPhaseComment, Line: 6, Subject: "TestSample", Reason: rule.AAAPhaseCommentReason},
				{Rule: rule.RuleAAAPhaseComment, Line: 8, Subject: "TestSample", Reason: rule.AAAPhaseCommentReason},
				{Rule: rule.RuleAAAPhaseComment, Line: 12, Subject: "TestSample", Reason: rule.AAAPhaseCommentReason},
				{Rule: rule.RuleAAAPhaseComment, Line: 20, Subject: "checkHelper", Reason: rule.AAAPhaseCommentReason},
			},
		},
		// Ignores doc comments, substantive comments, wrapped multi-line comments, triple-slash, JSDoc blocks, string literals, bodyless decls, and comments after closing braces.
		{
			name:    "ignores explanatory comments doc comments and strings",
			relPath: "pkg/demo/clean_test.go",
			src: `// Arrange.
package demo

import "testing"

// Act.
func externalDecl()

// Assert.
func TestClean(t *testing.T) {
	// Arrange fixture files on disk before starting the server.
	text := "// Arrange."
	_ = text

	// Assert
	// that cancel closes doneCh.
	/// Act
	/** Assert */
	if len(text) == 0 {
		t.Fatal("empty")
	}
} // Assert.
`,
			want: nil,
		},
		// Ignores standalone AAA comments in non-test production Go files.
		{
			name:    "ignores production go file",
			relPath: "pkg/demo/demo.go",
			src: `package demo

func Run() int {
	// Arrange.
	x := 1
	// Act.
	return x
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
			got := filterStyleIssuesByRule(fm.StyleIssues, rule.RuleAAAPhaseComment)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("aaa_phase_comment issues mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestEvaluateAAAPhaseCommentRatchet verifies hard-limit enforcement for new test files and no-worsening ratchet behavior for legacy test files.
func TestEvaluateAAAPhaseCommentRatchet(t *testing.T) {
	const singleIssueSrc = `package demo

import "testing"

func TestLegacy(t *testing.T) {
	// Arrange.
	_ = 1
}
`
	const twoIssuesSrc = `package demo

import "testing"

func TestLegacy(t *testing.T) {
	// Arrange.
	x := 1

	// Act.
	_ = x
}
`
	testCases := []struct {
		name      string
		baseSrc   string
		hasBase   bool
		targetSrc string
		want      []rule.Finding
	}{
		// Allows unchanged legacy count without reporting a finding.
		{
			name:      "legacy unchanged ratcheted",
			baseSrc:   singleIssueSrc,
			hasBase:   true,
			targetSrc: singleIssueSrc,
			want:      nil,
		},
		// Reports RATCHET_REGRESSION with all hotspots when a legacy test file adds another AAA label.
		{
			name:      "legacy worsened reports ratchet regression",
			baseSrc:   singleIssueSrc,
			hasBase:   true,
			targetSrc: twoIssuesSrc,
			want: []rule.Finding{
				{
					Rule:      rule.RuleAAAPhaseComment,
					Kind:      rule.ViolationRatchetRegression,
					File:      "pkg/demo/demo_test.go",
					Line:      6,
					EndLine:   6,
					Subject:   "TestLegacy",
					Before:    1,
					HasBefore: true,
					After:     2,
					Limit:     0,
					Detail:    rule.AAAPhaseCommentReason + " (+1 more occurrence(s) in file)",
					Hotspots: []rule.Hotspot{
						{Line: 6, Delta: 1, Summary: rule.AAAPhaseCommentReason},
						{Line: 9, Delta: 1, Summary: rule.AAAPhaseCommentReason},
					},
				},
			},
		},
		// Reports HARD_LIMIT on a new test file containing a standalone AAA comment.
		{
			name:      "new file reports hard limit",
			hasBase:   false,
			targetSrc: singleIssueSrc,
			want: []rule.Finding{
				{
					Rule:    rule.RuleAAAPhaseComment,
					Kind:    rule.ViolationHardLimit,
					File:    "pkg/demo/demo_test.go",
					Line:    6,
					EndLine: 6,
					Subject: "TestLegacy",
					After:   1,
					Limit:   0,
					Detail:  rule.AAAPhaseCommentReason,
					Hotspots: []rule.Hotspot{
						{Line: 6, Delta: 1, Summary: rule.AAAPhaseCommentReason},
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			relPath := "pkg/demo/demo_test.go"
			res, err := Evaluate(Options{
				Thresholds:             rule.DefaultThresholds(),
				ChangedTestLinesByFile: map[string]map[int]struct{}{relPath: {6: {}}},
				ReadTargetFile:         func(string) ([]byte, error) { return []byte(tc.targetSrc), nil },
				ReadBaseFile:           func(string) ([]byte, bool, error) { return []byte(tc.baseSrc), tc.hasBase, nil },
			})

			if err != nil {
				t.Fatalf("Evaluate() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, res.Findings); diff != "" {
				t.Errorf("Evaluate() findings mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
