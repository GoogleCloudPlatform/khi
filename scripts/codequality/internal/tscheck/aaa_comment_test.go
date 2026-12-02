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

package tscheck

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

// TestDetectTSAAAPhaseCommentLines verifies line detection inside TypeScript blocks while ignoring top-level comments, doc comments, wrapped comments, and string literals.
func TestDetectTSAAAPhaseCommentLines(t *testing.T) {
	testCases := []struct {
		name string
		src  string
		want []int
	}{
		// Flags standalone line, block, inline-trailing, post-trailing, and EOF comments inside nested spec blocks.
		{
			name: "flags standalone phase comments inside spec blocks",
			src: `describe('Demo', () => {
  it('handles input', () => {
    // Arrange.
    const x = 1; // setup note
    // Act:
    const y = x + 1; /* Assert */
    expect(y).toBe(2); // assert
  });
});
`,
			want: []int{3, 5, 6, 7},
		},
		// Clamps brace depth at zero on unmatched closing brace and captures a line comment at EOF without a trailing newline.
		{
			name: "unmatched closing brace and eof line comment without newline",
			src: `}
it('eof', () => {
  // Act`,
			want: []int{3},
		},
		// Ignores top-level comments outside blocks, JSDoc blocks, triple-slash comments, substantive comments, wrapped multi-line comments, and quoted literals.
		{
			name: "ignores non-phase comments doc comments wrapped lines and strings",
			src: `// Arrange.
describe('Clean', () => {
  /** Assert */
  /// Act
  it('keeps substantive comments', () => {
    // Assert set bits return true
    // Arrange fixture files on disk before starting the server.

    // Assert
    // that cancel closes doneCh.

    // Wraps a comment whose continuation line ends with
    // Assert.
    const single = '// Arrange.';
    const double = "// Act.";
    const tmpl = ` + "`\n    // Assert.\n    `" + `;
    expect(single.length + double.length + tmpl.length).toBeGreaterThan(0);
  });
});
// Assert.
`,
			want: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := detectTSAAAPhaseCommentLines([]byte(tc.src))

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("detectTSAAAPhaseCommentLines() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestEvaluateSpecStyle verifies differential filtering, hard-limit vs ratchet findings, missing-file skipping, and read error propagation.
func TestEvaluateSpecStyle(t *testing.T) {
	const specPath = "web/src/app/demo.spec.ts"
	const singleSpec = `it('works', () => {
  // Arrange.
  expect(1).toBe(1);
});
`
	const doubleSpec = `it('works', () => {
  // Arrange.
  const x = 1;

  // Act.
  expect(x).toBe(1);
});
`
	const cleanSpec = `it('works', () => {
  const x = 1;

  expect(x).toBe(1);
});
`
	testCases := []struct {
		name             string
		changed          map[string]map[int]struct{}
		targetSrc        string
		targetErr        error
		baseSrc          string
		hasBase          bool
		baseErr          error
		nilReadBase      bool
		wantTestFiles    int
		wantFindings     []rule.Finding
		wantErrSubstring string
	}{
		// Emits HARD_LIMIT when a new spec file contains a standalone AAA comment.
		{
			name:          "new spec with single AAA comment reports hard limit",
			changed:       map[string]map[int]struct{}{specPath: {2: {}}, "web/src/app/demo.ts": {1: {}}, "web/src/app/generated/gen.spec.ts": {1: {}}},
			targetSrc:     singleSpec,
			wantTestFiles: 1,
			wantFindings: []rule.Finding{
				{
					GlobalIndex: 1,
					Rule:        rule.RuleAAAPhaseComment,
					Kind:        rule.ViolationHardLimit,
					File:        specPath,
					Line:        2,
					EndLine:     2,
					Subject:     "<file>",
					After:       1,
					Limit:       0,
					Detail:      rule.AAAPhaseCommentReason,
					Hotspots:    []rule.Hotspot{{Line: 2, Delta: 1, Summary: rule.AAAPhaseCommentReason}},
				},
			},
		},
		// Emits HARD_LIMIT when ReadBaseFile is nil and target spec contains an AAA comment.
		{
			name:          "nil ReadBaseFile treats file as new",
			changed:       map[string]map[int]struct{}{specPath: {2: {}}},
			targetSrc:     singleSpec,
			nilReadBase:   true,
			wantTestFiles: 1,
			wantFindings: []rule.Finding{
				{
					GlobalIndex: 1,
					Rule:        rule.RuleAAAPhaseComment,
					Kind:        rule.ViolationHardLimit,
					File:        specPath,
					Line:        2,
					EndLine:     2,
					Subject:     "<file>",
					After:       1,
					Limit:       0,
					Detail:      rule.AAAPhaseCommentReason,
					Hotspots:    []rule.Hotspot{{Line: 2, Delta: 1, Summary: rule.AAAPhaseCommentReason}},
				},
			},
		},
		// Suppresses finding when a legacy spec preserves its existing AAA comment count.
		{
			name:          "legacy unchanged spec is ratcheted",
			changed:       map[string]map[int]struct{}{specPath: {2: {}}},
			targetSrc:     singleSpec,
			baseSrc:       singleSpec,
			hasBase:       true,
			wantTestFiles: 1,
			wantFindings:  nil,
		},
		// Emits RATCHET_REGRESSION with plural suffix and hotspots when a legacy spec adds another AAA comment.
		{
			name:          "legacy worsened spec reports ratchet regression",
			changed:       map[string]map[int]struct{}{specPath: {5: {}}},
			targetSrc:     doubleSpec,
			baseSrc:       singleSpec,
			hasBase:       true,
			wantTestFiles: 1,
			wantFindings: []rule.Finding{
				{
					GlobalIndex: 1,
					Rule:        rule.RuleAAAPhaseComment,
					Kind:        rule.ViolationRatchetRegression,
					File:        specPath,
					Line:        2,
					EndLine:     2,
					Subject:     "<file>",
					Before:      1,
					HasBefore:   true,
					After:       2,
					Limit:       0,
					Detail:      rule.AAAPhaseCommentReason + " (+1 more occurrence(s) in file)",
					Hotspots: []rule.Hotspot{
						{Line: 2, Delta: 1, Summary: rule.AAAPhaseCommentReason},
						{Line: 5, Delta: 1, Summary: rule.AAAPhaseCommentReason},
					},
				},
			},
		},
		// Skips reading the base revision and emits no findings for a clean spec file.
		{
			name:          "clean spec produces no findings and skips base read",
			changed:       map[string]map[int]struct{}{specPath: {2: {}}},
			targetSrc:     cleanSpec,
			baseErr:       errors.New("should not read base for clean file"),
			wantTestFiles: 1,
			wantFindings:  nil,
		},
		// Skips deleted target spec files silently when ReadTargetFile returns os.ErrNotExist.
		{
			name:          "deleted spec file is skipped",
			changed:       map[string]map[int]struct{}{specPath: {1: {}}},
			targetErr:     os.ErrNotExist,
			wantTestFiles: 1,
			wantFindings:  nil,
		},
		// Propagates non-ErrNotExist target read errors.
		{
			name:             "target read error propagates",
			changed:          map[string]map[int]struct{}{specPath: {1: {}}},
			targetErr:        errors.New("disk failure"),
			wantErrSubstring: "failed to read " + specPath,
		},
		// Propagates base revision read errors when target contains an AAA comment.
		{
			name:             "base read error propagates",
			changed:          map[string]map[int]struct{}{specPath: {2: {}}},
			targetSrc:        singleSpec,
			baseErr:          errors.New("git show failed"),
			wantErrSubstring: "failed to read base " + specPath,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			opts := SpecStyleOptions{
				BaseLabel:              "origin/main",
				ChangedTestLinesByFile: tc.changed,
				ReadTargetFile: func(string) ([]byte, error) {
					if tc.targetErr != nil {
						return nil, tc.targetErr
					}
					return []byte(tc.targetSrc), nil
				},
			}
			if !tc.nilReadBase {
				opts.ReadBaseFile = func(string) ([]byte, bool, error) {
					if tc.baseErr != nil {
						return nil, false, tc.baseErr
					}
					return []byte(tc.baseSrc), tc.hasBase, nil
				}
			}

			rep, err := EvaluateSpecStyle(opts)

			if tc.wantErrSubstring != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErrSubstring) {
					t.Fatalf("EvaluateSpecStyle() err = %v, want substring %q", err, tc.wantErrSubstring)
				}
				return
			}
			if err != nil {
				t.Fatalf("EvaluateSpecStyle() unexpected error: %v", err)
			}
			if rep.Language != "TypeScript" || !rep.FastMode || rep.Advisory || rep.TestFilesChanged != tc.wantTestFiles {
				t.Errorf("report header = (lang=%q, fast=%v, advisory=%v, testFiles=%d), want (TypeScript, true, false, %d)",
					rep.Language, rep.FastMode, rep.Advisory, rep.TestFilesChanged, tc.wantTestFiles)
			}
			if diff := cmp.Diff(tc.wantFindings, rep.Findings); diff != "" {
				t.Errorf("EvaluateSpecStyle() findings mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
