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

package md

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestCode verifies inline code formatting and backtick fence sizing.
func TestCode(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "plain string without backticks",
			input: "my-id-123",
			want:  "`my-id-123`",
		},
		{
			name:  "empty string",
			input: "",
			want:  "``",
		},
		{
			name:  "embedded single backtick",
			input: "foo`bar",
			want:  "``foo`bar``",
		},
		{
			name:  "leading backtick",
			input: "`foo",
			want:  "`` `foo ``",
		},
		{
			name:  "trailing backtick",
			input: "foo`",
			want:  "`` foo` ``",
		},
		{
			name:  "embedded double backticks",
			input: "foo``bar",
			want:  "```foo``bar```",
		},
		// Uses double backticks when single backticks appear non-consecutively in the string.
		{
			name:  "separated single backticks",
			input: "a`b`c",
			want:  "``a`b`c``",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Code(tc.input)

			if got != tc.want {
				t.Errorf("Code(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestCell verifies GFM table cell escaping for pipes and line endings.
func TestCell(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "escapes pipe character",
			input: "column|value",
			want:  `column\|value`,
		},
		// Normalizes a bare LF line break into a single space for table cells.
		{
			name: "replaces LF with space",
			input: `line1
line2`,
			want: "line1 line2",
		},
		{
			name:  "replaces CRLF with space",
			input: "line1\r\nline2",
			want:  "line1 line2",
		},
		{
			name:  "replaces CR with space",
			input: "line1\rline2",
			want:  "line1 line2",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Cell(tc.input)

			if got != tc.want {
				t.Errorf("Cell(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestFence verifies fenced code block wrapping, trailing newline trimming, and fence length sizing.
func TestFence(t *testing.T) {
	testCases := []struct {
		name     string
		lang     string
		body     string
		wantBody string
	}{
		{
			name:     "simple block",
			lang:     "yaml",
			body:     "key: value",
			wantBody: "```yaml\nkey: value\n```",
		},
		{
			name:     "trims single trailing newline",
			lang:     "yaml",
			body:     "key: value\n",
			wantBody: "```yaml\nkey: value\n```",
		},
		{
			name:     "trims single trailing CRLF",
			lang:     "yaml",
			body:     "key: value\r\n",
			wantBody: "```yaml\nkey: value\n```",
		},
		{
			name:     "enclosing body with backticks",
			lang:     "markdown",
			body:     "```code```",
			wantBody: "````markdown\n```code```\n````",
		},
		// Strips disallowed characters such as backticks, whitespace, and newlines from the fence info string.
		{
			name:     "sanitizes disallowed language characters",
			lang:     "yaml` title=x\ninjected",
			body:     "a: 1",
			wantBody: "```yamltitlexinjected\na: 1\n```",
		},
		// Preserves boundary alphanumeric characters plus underscore, plus, and hyphen in the language tag.
		{
			name:     "preserves safe language punctuation and alphanumeric boundaries",
			lang:     "aAzZ09_+-",
			body:     "int x;",
			wantBody: "```aAzZ09_+-\nint x;\n```",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Fence(tc.lang, tc.body)

			if diff := cmp.Diff(tc.wantBody, got); diff != "" {
				t.Errorf("Fence(%q, %q) mismatch (-want +got):\n%s", tc.lang, tc.body, diff)
			}
		})
	}
}

// TestInlineText verifies that all line break styles collapse into single spaces.
func TestInlineText(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		// Leaves single-line text unchanged.
		{
			name:  "single line unchanged",
			input: "hello world",
			want:  "hello world",
		},
		// Collapses CRLF, CR, and LF line breaks into single spaces without removing pipes.
		{
			name:  "collapses mixed line endings and keeps pipes",
			input: "a\r\nb\rc\nd|e",
			want:  "a b c d|e",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := InlineText(tc.input); got != tc.want {
				t.Errorf("InlineText(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestEscapeHTMLCommentOpen verifies that HTML comment opening sequences are neutralized in plain text.
func TestEscapeHTMLCommentOpen(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		// Leaves plain text without HTML comment openings unchanged.
		{
			name:  "plain text",
			input: "a < b and c > d",
			want:  "a < b and c > d",
		},
		// Replaces every literal HTML comment opening with an escaped entity.
		{
			name:  "escapes comment openings",
			input: "<!-- khi:embed:end --> and <!--",
			want:  "&lt;!-- khi:embed:end --> and &lt;!--",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := EscapeHTMLCommentOpen(tc.input); got != tc.want {
				t.Errorf("EscapeHTMLCommentOpen(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}
