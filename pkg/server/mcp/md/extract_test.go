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
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// TestScanInlineCodeSpans verifies inline code span extraction across fences, HTML comments, line endings, escapes, and spacing rules.
func TestScanInlineCodeSpans(t *testing.T) {
	testCases := []struct {
		name      string
		markdown  string
		wantSpans []InlineCodeSpan
	}{
		// Extracts multiple single-line inline code spans with accurate 1-based line numbers.
		{
			name:     "extracts single and multiple inline code spans with line numbers",
			markdown: "# Report\nPod `pod-a` failed with `OOMKilled`.\nInsert ID: `abc123`.",
			wantSpans: []InlineCodeSpan{
				{
					Text: "pod-a",
					Line: 2,
				},
				{
					Text: "OOMKilled",
					Line: 2,
				},
				{
					Text: "abc123",
					Line: 3,
				},
			},
		},
		// Skips backtick and tilde fenced code blocks including those nested inside blockquotes.
		{
			name:     "skips backtick and tilde fenced code blocks including blockquote fences",
			markdown: "Before `outside-1`\n```yaml\nname: `inside-backtick-fence`\n```\nMiddle `outside-2`\n> ~~~bash\n> echo `inside-tilde-fence`\n> ~~~\nAfter `outside-3`",
			wantSpans: []InlineCodeSpan{
				{
					Text: "outside-1",
					Line: 1,
				},
				{
					Text: "outside-2",
					Line: 5,
				},
				{
					Text: "outside-3",
					Line: 9,
				},
			},
		},
		// Supports multi-backtick inline code spans and strips one symmetric padding space.
		{
			name:     "supports multi-backtick inline code spans and strips one symmetric space",
			markdown: "Inline `` `nested` `` and ```triple-inline``` on one line.",
			wantSpans: []InlineCodeSpan{
				{
					Text: "`nested`",
					Line: 1,
				},
				{
					Text: "triple-inline",
					Line: 1,
				},
			},
		},
		// Ignores unmatched backticks, escaped backticks, and whitespace-only spans while honoring escaped backslashes.
		{
			name:     "ignores unmatched backticks, escaped backticks, and whitespace-only code spans",
			markdown: "Unmatched `backtick on line 1\nEmpty `   ` span on line 2.\nEscaped \\`not-a-span\\` and \\\\`valid-after-double-backslash` on line 3.",
			wantSpans: []InlineCodeSpan{
				{
					Text: "valid-after-double-backslash",
					Line: 3,
				},
			},
		},
		// Handles CRLF and CR line endings without collapsing consecutive CRs and ignores lines shorter than 3 bytes as fence openers.
		{
			name:     "normalizes CRLF and CR line endings, ignores short or fewer-than-3-backtick lines as fence openers, and extracts inline spans",
			markdown: "a\r\n`on-line-2`\r\r`on-line-4`",
			wantSpans: []InlineCodeSpan{
				{
					Text: "on-line-2",
					Line: 2,
				},
				{
					Text: "on-line-4",
					Line: 4,
				},
			},
		},
		// Enforces minimum closing fence length and skips blank lines inside bare fenced code blocks.
		{
			name:     "handles bare fences, empty lines inside fences, and closing fences shorter than opener",
			markdown: "```\n\n`inside-bare`\n```\n````\n```not-close\n```\n`inside-four`\n````\n`after-fences`",
			wantSpans: []InlineCodeSpan{
				{
					Text: "after-fences",
					Line: 10,
				},
			},
		},
		// Allows inline code spans on lines starting with triple backticks when the info string contains backticks, unlike tilde fences.
		{
			name:     "treats backtick-fence line with backticks in info string as inline span, unlike tilde fence",
			markdown: "```inline-not-fence```\n~~~`tilde-info`\n`inside-tilde`\n~~~\n`after-tilde`",
			wantSpans: []InlineCodeSpan{
				{
					Text: "inline-not-fence",
					Line: 1,
				},
				{
					Text: "after-tilde",
					Line: 5,
				},
			},
		},
		// Ignores an escaped backtick at column zero and preserves single-sided spaces inside inline code spans.
		{
			name:     "ignores column-zero escaped backtick and preserves asymmetric spaces",
			markdown: "\\`escaped-at-col-zero`\n` leading` and `trailing `",
			wantSpans: []InlineCodeSpan{
				{
					Text: " leading",
					Line: 2,
				},
				{
					Text: "trailing ",
					Line: 2,
				},
			},
		},
		// Skips backticks inside block and single-line inline HTML comments while keeping literal comment openings inside inline code spans.
		{
			name: "skips block and same-line inline HTML comments and keeps literal comment in code span",
			markdown: strings.Join([]string{
				"<!-- `block-skip` -->",
				"foo <!-- `inline-skip` --> `keep-1` `<!--` `keep-2`",
				"<!--",
				"`skip-multiline-block`",
				"-->",
			}, "\n"),
			wantSpans: []InlineCodeSpan{
				{
					Text: "keep-1",
					Line: 2,
				},
				{
					Text: "<!--",
					Line: 2,
				},
				{
					Text: "keep-2",
					Line: 2,
				},
			},
		},
	}

	ignoreOffsets := cmpopts.IgnoreFields(InlineCodeSpan{}, "Start", "End")
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Scan(tc.markdown).InlineCodeSpans

			if diff := cmp.Diff(tc.wantSpans, got, ignoreOffsets); diff != "" {
				t.Errorf("Scan().InlineCodeSpans mismatch (-want +got):\n%s", diff)
			}
			for _, sp := range got {
				if !strings.HasPrefix(tc.markdown[sp.Start:sp.End], "`") {
					t.Errorf("span %q at %d does not start with backtick", sp.Text, sp.Start)
				}
				if !strings.HasSuffix(tc.markdown[sp.Start:sp.End], "`") {
					t.Errorf("span %q at %d does not end with backtick", sp.Text, sp.End)
				}
			}
		})
	}
}

// TestScan verifies full ScanResult fields for directives, fences, comments, offsets, and dominant EOL detection.
func TestScan(t *testing.T) {
	exactPayload := strings.Repeat("a", 16362)
	exactLimitDoc := strings.Join([]string{
		"x",
		"<!-- khi:embed",
		"a: " + exactPayload,
		"-->",
	}, "\n")

	testCases := []struct {
		name     string
		markdown string
		want     ScanResult
	}{
		// Parses a single YAML directive with exact offsets and ignores empty, unrelated, and prefix-similar HTML comments.
		{
			name: "single directive and unrelated comments",
			markdown: `<!-- TODO -->
<!---->
<!-- khi:embedded -->
<!--embed log: ID=1-->
<!-- khi:embed
type: log
args:
  logId: "1089"
-->   
` + "`after`",
			want: ScanResult{
				InlineCodeSpans: []InlineCodeSpan{
					{
						Text:  "after",
						Line:  10,
						Start: 121,
						End:   128,
					},
				},
				Embeds: []EmbedRegion{
					{
						Kind: DirectiveSingle,
						RawYAML: `type: log
args:
  logId: "1089"
`,
						StartLine: 5,
						EndLine:   9,
						Start:     67,
						End:       120,
					},
				},
				DominantEOL: "\n",
			},
		},
		// Parses a paired begin/end directive with CRLF line endings and ignores end markers inside fenced code blocks.
		{
			name: "paired directive with CRLF and fenced end marker",
			markdown: strings.Join([]string{
				"<!--khi:embed:begin",
				"type: log",
				"-->",
				"",
				"```yaml",
				"<!-- khi:embed:end -->",
				"```",
				"`inside`",
				"",
				"<!--khi:embed:end-->",
				"`outside`",
			}, "\r\n"),
			want: ScanResult{
				InlineCodeSpans: []InlineCodeSpan{
					{
						Text:  "inside",
						Line:  8,
						Start: 77,
						End:   85,
					},
					{
						Text:  "outside",
						Line:  11,
						Start: 111,
						End:   120,
					},
				},
				FencedCodeBlocks: []FencedCodeBlock{
					{
						Info:      "yaml",
						Body:      "<!-- khi:embed:end -->",
						StartLine: 5,
						EndLine:   7,
						Start:     39,
						End:       75,
					},
				},
				Embeds: []EmbedRegion{
					{
						Kind:      DirectivePaired,
						RawYAML:   "type: log\r\n",
						StartLine: 1,
						EndLine:   10,
						Start:     0,
						End:       109,
						BodyStart: 35,
						BodyEnd:   89,
					},
				},
				DominantEOL: "\r\n",
			},
		},
		// Resets per-fence line tracking and records accurate Start offsets across consecutive fenced code blocks.
		{
			name: "consecutive fenced code blocks",
			markdown: strings.Join([]string{
				"before",
				"```yaml",
				"a: 1",
				"```",
				"```json",
				"b",
				"```",
			}, "\n"),
			want: ScanResult{
				FencedCodeBlocks: []FencedCodeBlock{
					{
						Info:      "yaml",
						Body:      "a: 1",
						StartLine: 2,
						EndLine:   4,
						Start:     7,
						End:       23,
					},
					{
						Info:      "json",
						Body:      "b",
						StartLine: 5,
						EndLine:   7,
						Start:     24,
						End:       37,
					},
				},
				DominantEOL: "\n",
			},
		},
		// Closes a blockquote fence when blockquote depth drops and trims indentation before stripped '>' markers.
		{
			name: "indented blockquote fence closes on depth drop",
			markdown: strings.Join([]string{
				"> ```yaml",
				"  > a: 1",
				"> b: 2",
				"plain `after`",
			}, "\n"),
			want: ScanResult{
				InlineCodeSpans: []InlineCodeSpan{
					{
						Text:  "after",
						Line:  4,
						Start: 32,
						End:   39,
					},
				},
				FencedCodeBlocks: []FencedCodeBlock{
					{
						Info: "yaml",
						Body: `a: 1
b: 2`,
						StartLine: 1,
						EndLine:   3,
						Start:     0,
						End:       25,
					},
				},
				DominantEOL: "\n",
			},
		},
		// Keeps a fenced code block open when a same-length fence line contains trailing non-whitespace text.
		{
			name: "closing fence line with trailing text stays inside fence",
			markdown: strings.Join([]string{
				"```",
				"``` extra",
				"```",
			}, "\n"),
			want: ScanResult{
				FencedCodeBlocks: []FencedCodeBlock{
					{
						Info:      "",
						Body:      "``` extra",
						StartLine: 1,
						EndLine:   3,
						Start:     0,
						End:       17,
					},
				},
				DominantEOL: "\n",
			},
		},
		// Sets HasUnclosedFence when a fenced code block reaches EOF without a closing delimiter.
		{
			name:     "unclosed fenced code block",
			markdown: strings.Join([]string{"```yaml", "unclosed"}, "\n"),
			want: ScanResult{
				FencedCodeBlocks: []FencedCodeBlock{
					{
						Info:      "yaml",
						Body:      "unclosed",
						StartLine: 1,
						EndLine:   2,
						Start:     0,
						End:       16,
					},
				},
				HasUnclosedFence: true,
				DominantEOL:      "\n",
			},
		},
		// Sets HasUnclosedHTMLComment when a non-directive block HTML comment reaches EOF unclosed.
		{
			name: "unclosed block HTML comment",
			markdown: `<!-- unclosed comment
line 2`,
			want: ScanResult{
				HasUnclosedHTMLComment: true,
				DominantEOL:            "\n",
			},
		},
		// Marks an unclosed inline HTML comment without swallowing inline code spans on the next line.
		{
			name: "stray unclosed inline HTML comment",
			markdown: `foo <!-- stray
` + "`still-scanned`",
			want: ScanResult{
				InlineCodeSpans: []InlineCodeSpan{
					{
						Text:  "still-scanned",
						Line:  2,
						Start: 15,
						End:   30,
					},
				},
				HasUnclosedHTMLComment: true,
				DominantEOL:            "\n",
			},
		},
		// Treats an empty inline HTML comment as closed without setting HasUnclosedHTMLComment.
		{
			name:     "empty inline HTML comment",
			markdown: "foo <!----> `after`",
			want: ScanResult{
				InlineCodeSpans: []InlineCodeSpan{
					{
						Text:  "after",
						Line:  1,
						Start: 12,
						End:   19,
					},
				},
				DominantEOL: "\n",
			},
		},
		// Detects CRLF as DominantEOL when the very first byte pair of the document is CRLF.
		{
			name:     "leading CRLF sets dominant EOL",
			markdown: "\r\na",
			want: ScanResult{
				DominantEOL: "\r\n",
			},
		},
		// Returns default LF DominantEOL on empty input.
		{
			name:     "empty input",
			markdown: "",
			want: ScanResult{
				DominantEOL: "\n",
			},
		},
		// Ignores directive-like text placed inside an inline code span.
		{
			name:     "directive literal inside inline code span",
			markdown: "Example: `<!-- khi:embed:end -->`",
			want: ScanResult{
				InlineCodeSpans: []InlineCodeSpan{
					{
						Text:  "<!-- khi:embed:end -->",
						Line:  1,
						Start: 9,
						End:   33,
					},
				},
				DominantEOL: "\n",
			},
		},
		// Accepts a non-zero-offset directive whose total raw byte length equals MaxDirectiveBytes (16384).
		{
			name:     "directive at exact MaxDirectiveBytes limit",
			markdown: exactLimitDoc,
			want: ScanResult{
				Embeds: []EmbedRegion{
					{
						Kind:      DirectiveSingle,
						RawYAML:   "a: " + exactPayload + "\n",
						StartLine: 2,
						EndLine:   4,
						Start:     2,
						End:       16386,
					},
				},
				DominantEOL: "\n",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Scan(tc.markdown)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Scan() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestScanDirectiveErrors verifies fail-all directive validation across syntax, placement, size, and pairing errors.
func TestScanDirectiveErrors(t *testing.T) {
	overLimitDoc := strings.Join([]string{
		"x",
		"<!-- khi:embed",
		"a: " + strings.Repeat("a", 16363),
		"-->",
	}, "\n")

	testCases := []struct {
		name       string
		markdown   string
		wantErrors []DirectiveError
	}{
		// Rejects an unknown subtag under khi:embed:.
		{
			name:     "unknown subtag",
			markdown: `<!-- khi:embed:start -->`,
			wantErrors: []DirectiveError{
				{
					Line:    1,
					Message: "unknown khi:embed subtag",
				},
			},
		},
		// Rejects double hyphen and trailing hyphen inside directives.
		{
			name: "forbidden comment sequences",
			markdown: `<!-- khi:embed
note: a--b
-->
<!-- khi:embed:end --->`,
			wantErrors: []DirectiveError{
				{
					Line:    1,
					Message: "directive must not contain '--' or end with '-'",
				},
				{
					Line:    4,
					Message: "directive must not contain '--' or end with '-'",
				},
			},
		},
		// Rejects a directive whose raw byte length is MaxDirectiveBytes + 1 (16385).
		{
			name:     "directive exceeds MaxDirectiveBytes",
			markdown: overLimitDoc,
			wantErrors: []DirectiveError{
				{
					Line:    2,
					Message: "directive exceeds 16 KiB limit",
				},
			},
		},
		// Rejects indented and blockquote-nested directives.
		{
			name: "not top level",
			markdown: `  <!-- khi:embed
type: log
-->
> <!-- khi:embed:end -->`,
			wantErrors: []DirectiveError{
				{
					Line:    1,
					Message: "directive must start at column 0",
				},
				{
					Line:    4,
					Message: "directive must start at column 0",
				},
			},
		},
		// Rejects inline YAML, opening-line tokens, list-prefixed directives, unclosed inline directives, and trailing text.
		{
			name: "inline directive unsupported",
			markdown: `<!-- khi:embed {type: log} -->
<!-- khi:embed extra
type: log
-->
- <!-- khi:embed:end -->
foo <!-- khi:embed
<!-- khi:embed
type: log
--> tail`,
			wantErrors: []DirectiveError{
				{
					Line:    1,
					Message: "inline directive is not supported; place YAML on subsequent lines",
				},
				{
					Line:    2,
					Message: "opening directive line must not contain inline tokens",
				},
				{
					Line:    5,
					Message: "inline directive is not supported",
				},
				{
					Line:    6,
					Message: "inline directive is not supported",
				},
				{
					Line:    9,
					Message: "directive must appear on its own line",
				},
			},
		},
		// Rejects empty single-line directives, empty YAML bodies, extra end tokens, multi-line end, and non-standalone closing lines.
		{
			name: "malformed directives",
			markdown: `<!-- khi:embed -->
<!-- khi:embed
   
-->
<!-- khi:embed:end extra -->
<!-- khi:embed:end
-->
<!-- khi:embed
type: log -->`,
			wantErrors: []DirectiveError{
				{
					Line:    1,
					Message: "directive requires a YAML body on subsequent lines",
				},
				{
					Line:    2,
					Message: "directive requires a non-empty YAML body",
				},
				{
					Line:    5,
					Message: "end directive must be standalone on one line",
				},
				{
					Line:    6,
					Message: "end directive must be standalone on one line",
				},
				{
					Line:    9,
					Message: "closing '-->' must appear on its own line",
				},
			},
		},
		// Rejects nested directives and unmatched end directives.
		{
			name: "nested and unmatched end",
			markdown: `<!-- khi:embed:begin
type: log
-->
<!-- khi:embed
type: log
-->
<!-- khi:embed:end -->
<!-- khi:embed:end -->`,
			wantErrors: []DirectiveError{
				{
					Line:    4,
					Message: "nested directive is not allowed",
				},
				{
					Line:    8,
					Message: "unmatched end directive",
				},
			},
		},
		// Reports unclosed begin directives at EOF.
		{
			name: "unclosed begin at EOF",
			markdown: `<!-- khi:embed:begin
type: log
-->
body`,
			wantErrors: []DirectiveError{
				{
					Line:    1,
					Message: "unclosed begin directive",
				},
			},
		},
		// Reports unclosed directive comments reaching EOF without a closing delimiter.
		{
			name: "unclosed directive comment at EOF",
			markdown: `<!-- khi:embed
type: log`,
			wantErrors: []DirectiveError{
				{
					Line:    1,
					Message: "unclosed directive comment",
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Scan(tc.markdown).Errors

			if diff := cmp.Diff(tc.wantErrors, got); diff != "" {
				t.Errorf("Scan().Errors mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// FuzzScan verifies that Scan never panics and always maintains valid byte offsets and EOL values.
func FuzzScan(f *testing.F) {
	f.Add("")
	f.Add(`<!-- khi:embed
type: log
-->`)
	f.Add(strings.Join([]string{"<!-- khi:embed:begin", "type: log", "-->", "```yaml", "<!-- khi:embed:end -->", "```", "<!-- khi:embed:end -->"}, "\n"))
	f.Add("foo <!-- `a` --> `b`\r\n> ~~~\r\n> x\r\nplain")
	f.Add(`<!-- khi:embed:end --->`)

	f.Fuzz(func(t *testing.T, src string) {
		res := Scan(src)

		if res.DominantEOL != "\n" && res.DominantEOL != "\r\n" {
			t.Fatalf("invalid DominantEOL: %q", res.DominantEOL)
		}
		for _, sp := range res.InlineCodeSpans {
			if sp.Start < 0 {
				t.Fatalf("negative span start %d", sp.Start)
			}
			if sp.End < sp.Start {
				t.Fatalf("inverted span bounds [%d:%d]", sp.Start, sp.End)
			}
			if sp.End > len(src) {
				t.Fatalf("span end %d exceeds length %d", sp.End, len(src))
			}
		}
		for _, fb := range res.FencedCodeBlocks {
			if fb.Start < 0 {
				t.Fatalf("negative fence start %d", fb.Start)
			}
			if fb.End < fb.Start {
				t.Fatalf("inverted fence bounds [%d:%d]", fb.Start, fb.End)
			}
			if fb.End > len(src) {
				t.Fatalf("fence end %d exceeds length %d", fb.End, len(src))
			}
		}
		for _, emb := range res.Embeds {
			if emb.Start < 0 {
				t.Fatalf("negative embed start %d", emb.Start)
			}
			if emb.End < emb.Start {
				t.Fatalf("inverted embed bounds [%d:%d]", emb.Start, emb.End)
			}
			if emb.End > len(src) {
				t.Fatalf("embed end %d exceeds length %d", emb.End, len(src))
			}
			if emb.BodyStart < 0 {
				t.Fatalf("negative embed body start %d", emb.BodyStart)
			}
			if emb.BodyEnd < emb.BodyStart {
				t.Fatalf("inverted embed body bounds [%d:%d]", emb.BodyStart, emb.BodyEnd)
			}
			if emb.BodyEnd > len(src) {
				t.Fatalf("embed body end %d exceeds length %d", emb.BodyEnd, len(src))
			}
		}
	})
}
