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

package rule

import "testing"

// TestIsStandaloneAAAPhaseComment verifies matching of standalone phase-label comments and rejection of explanatory or doc comments.
func TestIsStandaloneAAAPhaseComment(t *testing.T) {
	testCases := []struct {
		name       string
		rawComment string
		want       bool
	}{
		// Matches bare Arrange line comment.
		{name: "bare arrange", rawComment: "// Arrange", want: true},
		// Matches Arrange line comment with trailing period.
		{name: "arrange with period", rawComment: "// Arrange.", want: true},
		// Matches Act line comment with trailing colon and mixed case.
		{name: "act with colon lowercase", rawComment: "// act:", want: true},
		// Matches Assert line comment with surrounding whitespace and carriage return.
		{name: "assert uppercase with whitespace and cr", rawComment: "//   ASSERT . \r", want: true},
		// Matches single-line block comment containing only a phase label.
		{name: "single-line block comment", rawComment: "/* Arrange. */", want: true},
		// Ignores substantive explanatory comment starting with Assert.
		{name: "substantive assert comment", rawComment: "// Assert that cancel closes doneCh.", want: false},
		// Ignores substantive explanatory comment starting with Arrange.
		{name: "substantive arrange comment", rawComment: "// Arrange fixture files on disk before starting the server.", want: false},
		// Ignores words that only share a prefix with Act.
		{name: "word prefix action", rawComment: "// Action", want: false},
		// Ignores repeated trailing punctuation beyond a single period or colon.
		{name: "double period", rawComment: "// Arrange..", want: false},
		// Ignores triple-slash comments.
		{name: "triple slash comment", rawComment: "/// Arrange", want: false},
		// Ignores JSDoc-style block comments.
		{name: "jsdoc block comment", rawComment: "/** Assert */", want: false},
		// Ignores multi-line block comments.
		{
			name: "multiline block comment",
			rawComment: `/*
Arrange
*/`,
			want: false,
		},
		// Ignores unclosed block comment syntax.
		{name: "unclosed block comment", rawComment: "/* Act", want: false},
		// Ignores plain text without comment delimiters.
		{name: "plain text without delimiter", rawComment: "Arrange", want: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := IsStandaloneAAAPhaseComment(tc.rawComment)

			if got != tc.want {
				t.Errorf("IsStandaloneAAAPhaseComment(%q) = %v, want %v", tc.rawComment, got, tc.want)
			}
		})
	}
}
