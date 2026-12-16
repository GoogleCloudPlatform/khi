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
	"unicode/utf8"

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
		// Extracts multiple single-line inline code spans with accurate 1-based line numbers outside paired blocks.
		{
			name:     "extracts single and multiple inline code spans with line numbers",
			markdown: "# Report\nPod `pod-a` failed with `OOMKilled`.\nInsert ID: `abc123`.",
			wantSpans: []InlineCodeSpan{
				{
					Text:       "pod-a",
					Line:       2,
					EmbedIndex: -1,
				},
				{
					Text:       "OOMKilled",
					Line:       2,
					EmbedIndex: -1,
				},
				{
					Text:       "abc123",
					Line:       3,
					EmbedIndex: -1,
				},
			},
		},
		// Skips backtick and tilde fenced code blocks including those nested inside blockquotes.
		{
			name:     "skips backtick and tilde fenced code blocks including blockquote fences",
			markdown: "Before `outside-1`\n```yaml\nname: `inside-backtick-fence`\n```\nMiddle `outside-2`\n> ~~~bash\n> echo `inside-tilde-fence`\n> ~~~\nAfter `outside-3`",
			wantSpans: []InlineCodeSpan{
				{
					Text:       "outside-1",
					Line:       1,
					EmbedIndex: -1,
				},
				{
					Text:       "outside-2",
					Line:       5,
					EmbedIndex: -1,
				},
				{
					Text:       "outside-3",
					Line:       9,
					EmbedIndex: -1,
				},
			},
		},
		// Supports multi-backtick inline code spans and strips one symmetric padding space.
		{
			name:     "supports multi-backtick inline code spans and strips one symmetric space",
			markdown: "Inline `` `nested` `` and ```triple-inline``` on one line.",
			wantSpans: []InlineCodeSpan{
				{
					Text:       "`nested`",
					Line:       1,
					EmbedIndex: -1,
				},
				{
					Text:       "triple-inline",
					Line:       1,
					EmbedIndex: -1,
				},
			},
		},
		// Ignores unmatched backticks, escaped backticks, and whitespace-only spans while honoring escaped backslashes.
		{
			name:     "ignores unmatched backticks, escaped backticks, and whitespace-only code spans",
			markdown: "Unmatched `backtick on line 1\nEmpty `   ` span on line 2.\nEscaped \\`not-a-span\\` and \\\\`valid-after-double-backslash` on line 3.",
			wantSpans: []InlineCodeSpan{
				{
					Text:       "valid-after-double-backslash",
					Line:       3,
					EmbedIndex: -1,
				},
			},
		},
		// Handles CRLF and CR line endings without collapsing consecutive CRs and ignores lines shorter than 3 bytes as fence openers.
		{
			name:     "normalizes CRLF and CR line endings, ignores short or fewer-than-3-backtick lines as fence openers, and extracts inline spans",
			markdown: "a\r\n`on-line-2`\r\r`on-line-4`",
			wantSpans: []InlineCodeSpan{
				{
					Text:       "on-line-2",
					Line:       2,
					EmbedIndex: -1,
				},
				{
					Text:       "on-line-4",
					Line:       4,
					EmbedIndex: -1,
				},
			},
		},
		// Enforces minimum closing fence length and skips blank lines inside bare fenced code blocks.
		{
			name:     "handles bare fences, empty lines inside fences, and closing fences shorter than opener",
			markdown: "```\n\n`inside-bare`\n```\n````\n```not-close\n```\n`inside-four`\n````\n`after-fences`",
			wantSpans: []InlineCodeSpan{
				{
					Text:       "after-fences",
					Line:       10,
					EmbedIndex: -1,
				},
			},
		},
		// Allows inline code spans on lines starting with triple backticks when the info string contains backticks, unlike tilde fences.
		{
			name:     "treats backtick-fence line with backticks in info string as inline span, unlike tilde fence",
			markdown: "```inline-not-fence```\n~~~`tilde-info`\n`inside-tilde`\n~~~\n`after-tilde`",
			wantSpans: []InlineCodeSpan{
				{
					Text:       "inline-not-fence",
					Line:       1,
					EmbedIndex: -1,
				},
				{
					Text:       "after-tilde",
					Line:       5,
					EmbedIndex: -1,
				},
			},
		},
		// Ignores an escaped backtick at column zero and preserves single-sided spaces inside inline code spans.
		{
			name:     "ignores column-zero escaped backtick and preserves asymmetric spaces",
			markdown: "\\`escaped-at-col-zero`\n` leading` and `trailing `",
			wantSpans: []InlineCodeSpan{
				{
					Text:       " leading",
					Line:       2,
					EmbedIndex: -1,
				},
				{
					Text:       "trailing ",
					Line:       2,
					EmbedIndex: -1,
				},
			},
		},
		// Skips backticks inside inline and multi-line HTML comments while keeping comment openings inside inline code spans intact.
		{
			name: "skips inline and multiline HTML comments and keeps literal comment in code span",
			markdown: strings.Join([]string{
				"<!-- `block-skip` -->",
				"foo <!-- `inline-skip` --> `keep-1` `<!--` `keep-2`",
				"bar <!-- multi",
				"`skip-multi` --> `keep-3`",
				"<!--",
				"`skip-multiline-block`",
				"-->",
			}, "\n"),
			wantSpans: []InlineCodeSpan{
				{
					Text:       "keep-1",
					Line:       2,
					EmbedIndex: -1,
				},
				{
					Text:       "<!--",
					Line:       2,
					EmbedIndex: -1,
				},
				{
					Text:       "keep-2",
					Line:       2,
					EmbedIndex: -1,
				},
				{
					Text:       "keep-3",
					Line:       4,
					EmbedIndex: -1,
				},
			},
		},
	}

	ignoreOffsets := cmpopts.IgnoreFields(InlineCodeSpan{}, "Start", "End")
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res := Scan(tc.markdown)
			assertScanInvariants(t, tc.markdown, res)
			got := res.InlineCodeSpans
			if diff := cmp.Diff(tc.wantSpans, got, ignoreOffsets); diff != "" {
				t.Errorf("Scan().InlineCodeSpans mismatch (-want +got):\n%s", diff)
			}
			for _, sp := range got {
				if !strings.HasPrefix(tc.markdown[sp.Start:sp.End], "`") || !strings.HasSuffix(tc.markdown[sp.Start:sp.End], "`") {
					t.Errorf("span %q slice %q is not bounded by backticks", sp.Text, tc.markdown[sp.Start:sp.End])
				}
			}
		})
	}
}

// TestScanDirectivesAndFences verifies single and paired YAML embed directives, byte offsets, EOL preservation, fences, and unclosed markers.
func TestScanDirectivesAndFences(t *testing.T) {
	// Parses a single YAML directive with exact byte offsets and leaves unrelated HTML comments untouched.
	t.Run("single directive and unrelated comments", func(t *testing.T) {
		doc := `<!-- TODO -->
<!-- khi-codequality-report -->
<!--embed log: ID=1-->
<!-- khi:embed
type: log
args:
  logId: "1089"
-->   
` + "`after`"
		res := Scan(doc)
		assertScanInvariants(t, doc, res)
		if len(res.Errors) != 0 {
			t.Fatalf("unexpected errors: %+v", res.Errors)
		}
		if res.DominantEOL != "\n" {
			t.Errorf("DominantEOL = %q, want LF", res.DominantEOL)
		}
		if len(res.Embeds) != 1 {
			t.Fatalf("len(Embeds) = %d, want 1", len(res.Embeds))
		}
		e := res.Embeds[0]
		wantYAML := `type: log
args:
  logId: "1089"
`
		if e.Kind != DirectiveSingle || e.RawYAML != wantYAML || e.StartLine != 4 || e.EndLine != 8 {
			t.Errorf("unexpected embed: %+v", e)
		}
		wantSlice := "<!-- khi:embed\n" + wantYAML + "-->   "
		if doc[e.Start:e.End] != wantSlice {
			t.Errorf("doc[Start:End] = %q, want %q", doc[e.Start:e.End], wantSlice)
		}
	})

	// Parses a paired begin/end directive, records EmbedIndex on enclosed spans and fences, and ignores end markers inside fences.
	t.Run("paired directive with fenced end marker", func(t *testing.T) {
		doc := "<!--khi:embed:begin\r\ntype: log\r\n-->\r\n\r\n```yaml\r\n<!-- khi:embed:end -->\r\n```\r\n`inside`\r\n\r\n<!--khi:embed:end-->\r\n`outside`"
		res := Scan(doc)
		if len(res.Errors) != 0 {
			t.Fatalf("unexpected errors: %+v", res.Errors)
		}
		if res.DominantEOL != "\r\n" {
			t.Errorf("DominantEOL = %q, want CRLF", res.DominantEOL)
		}
		if len(res.Embeds) != 1 || res.Embeds[0].Kind != DirectivePaired {
			t.Fatalf("unexpected embeds: %+v", res.Embeds)
		}
		e := res.Embeds[0]
		wantBody := "\r\n\r\n```yaml\r\n<!-- khi:embed:end -->\r\n```\r\n`inside`\r\n\r\n"
		if doc[e.BodyStart:e.BodyEnd] != wantBody {
			t.Errorf("doc[BodyStart:BodyEnd] = %q, want %q", doc[e.BodyStart:e.BodyEnd], wantBody)
		}
		if len(res.FencedCodeBlocks) != 1 || res.FencedCodeBlocks[0].EmbedIndex != 0 {
			t.Errorf("unexpected fenced blocks: %+v", res.FencedCodeBlocks)
		}
		if len(res.InlineCodeSpans) != 2 || res.InlineCodeSpans[0].EmbedIndex != 0 || res.InlineCodeSpans[1].EmbedIndex != -1 {
			t.Errorf("unexpected inline spans: %+v", res.InlineCodeSpans)
		}
	})

	// Closes a blockquote fence when the blockquote depth drops and strips enclosing blockquote prefixes from Body.
	t.Run("blockquote fence closes on depth drop", func(t *testing.T) {
		doc := strings.Join([]string{
			"> ```yaml",
			"> a: 1",
			"> b: 2",
			"plain `after`",
		}, "\n")
		res := Scan(doc)
		assertScanInvariants(t, doc, res)
		if len(res.FencedCodeBlocks) != 1 {
			t.Fatalf("len(FencedCodeBlocks) = %d, want 1", len(res.FencedCodeBlocks))
		}
		fb := res.FencedCodeBlocks[0]
		wantBody := `a: 1
b: 2`
		if fb.Info != "yaml" || fb.Body != wantBody || fb.StartLine != 1 || fb.EndLine != 3 {
			t.Errorf("unexpected fence: %+v", fb)
		}
		if len(res.InlineCodeSpans) != 1 || res.InlineCodeSpans[0].Text != "after" {
			t.Errorf("unexpected spans: %+v", res.InlineCodeSpans)
		}
	})

	// Reports HasUnclosedFence and HasUnclosedHTMLComment on unclosed non-directive constructs without swallowing subsequent paragraphs.
	t.Run("unclosed non-directive constructs and stray inline comment", func(t *testing.T) {
		resFence := Scan(strings.Join([]string{"```yaml", "unclosed"}, "\n"))
		if !resFence.HasUnclosedFence || len(resFence.Errors) != 0 {
			t.Errorf("expected HasUnclosedFence without directive errors: %+v", resFence)
		}
		resBlock := Scan(`<!-- unclosed comment
line 2`)
		if !resBlock.HasUnclosedHTMLComment || len(resBlock.Errors) != 0 {
			t.Errorf("expected HasUnclosedHTMLComment without directive errors: %+v", resBlock)
		}
		resStray := Scan(`foo <!-- stray

` + "`still-scanned`")
		if !resStray.HasUnclosedHTMLComment || len(resStray.InlineCodeSpans) != 1 || resStray.InlineCodeSpans[0].Text != "still-scanned" {
			t.Errorf("stray inline comment should stop at blank line: %+v", resStray)
		}
	})

	// Returns default LF DominantEOL on empty input and ignores directive-like text inside inline code spans.
	t.Run("empty input and inline code directive literal", func(t *testing.T) {
		empty := Scan("")
		if empty.DominantEOL != "\n" || len(empty.Embeds) != 0 || len(empty.Errors) != 0 {
			t.Errorf("unexpected empty result: %+v", empty)
		}
		lit := Scan("Example: `<!-- khi:embed:end -->`")
		if len(lit.Errors) != 0 || len(lit.Embeds) != 0 || len(lit.InlineCodeSpans) != 1 {
			t.Errorf("inline code directive should be ignored: %+v", lit)
		}
	})
}

// TestScanDirectiveErrors verifies every directive error code, fail-all accumulation, and error recovery behavior.
func TestScanDirectiveErrors(t *testing.T) {
	oversized := `<!-- khi:embed
type: log
pad: ` + strings.Repeat("a", MaxDirectiveBytes) + `
-->`
	testCases := []struct {
		name      string
		markdown  string
		wantCodes []string
	}{
		// Rejects an unknown subtag under khi:embed:.
		{
			name:      "unknown subtag",
			markdown:  `<!-- khi:embed:start -->`,
			wantCodes: []string{ErrCodeUnknownDirectiveTag},
		},
		// Rejects a directive containing double hyphen inside YAML.
		{
			name: "forbidden double hyphen",
			markdown: `<!-- khi:embed
type: log
note: a--b
-->`,
			wantCodes: []string{ErrCodeForbiddenCommentSequence},
		},
		// Rejects a directive ending with a trailing hyphen before the closing delimiter.
		{
			name:      "forbidden trailing hyphen",
			markdown:  `<!-- khi:embed:end --->`,
			wantCodes: []string{ErrCodeForbiddenCommentSequence},
		},
		// Rejects a directive exceeding MaxDirectiveBytes.
		{
			name:      "directive too large",
			markdown:  oversized,
			wantCodes: []string{ErrCodeDirectiveTooLarge},
		},
		// Rejects indented and blockquote-nested directives.
		{
			name: "not top level",
			markdown: `  <!-- khi:embed
type: log
-->
> <!-- khi:embed:end -->`,
			wantCodes: []string{ErrCodeDirectiveNotTopLevel, ErrCodeDirectiveNotTopLevel},
		},
		// Rejects single-line inline YAML, list-prefixed directives, and trailing text after closing delimiters.
		{
			name: "inline directive unsupported",
			markdown: `<!-- khi:embed {type: log} -->
- <!-- khi:embed:end -->
<!-- khi:embed
type: log
--> tail`,
			wantCodes: []string{ErrCodeInlineDirectiveUnsupported, ErrCodeInlineDirectiveUnsupported, ErrCodeInlineDirectiveUnsupported},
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
			wantCodes: []string{ErrCodeMalformedDirective, ErrCodeMalformedDirective, ErrCodeMalformedDirective, ErrCodeMalformedDirective, ErrCodeMalformedDirective},
		},
		// Rejects nested single and begin directives and unmatched end directives.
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
			wantCodes: []string{ErrCodeNestedDirective, ErrCodeUnmatchedEndDirective},
		},
		// Reports unclosed begin directives at EOF and resets enclosed span EmbedIndex.
		{
			name: "unclosed begin at EOF",
			markdown: `<!-- khi:embed:begin
type: log
-->
` + "`inside`",
			wantCodes: []string{ErrCodeUnclosedBeginDirective},
		},
		// Reports unclosed directive comments reaching EOF without closing delimiter.
		{
			name: "unclosed directive comment at EOF",
			markdown: `<!-- khi:embed
type: log`,
			wantCodes: []string{ErrCodeUnclosedDirective},
		},
		// Suppresses spurious unmatched end error when a column-0 begin directive has a forbidden sequence.
		{
			name: "malformed column-0 begin suppresses unmatched end",
			markdown: `<!-- khi:embed:begin
note: a--b
-->
body
<!-- khi:embed:end -->`,
			wantCodes: []string{ErrCodeForbiddenCommentSequence},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res := Scan(tc.markdown)
			assertScanInvariants(t, tc.markdown, res)
			gotCodes := make([]string, 0, len(res.Errors))
			for _, err := range res.Errors {
				gotCodes = append(gotCodes, err.Code)
			}
			if diff := cmp.Diff(tc.wantCodes, gotCodes); diff != "" {
				t.Errorf("error codes mismatch (-want +got):\n%s\nfull errors: %+v", diff, res.Errors)
			}
		})
	}
}

// FuzzScan verifies that Scan never panics and always maintains valid byte offsets, embed indices, and UTF-8 targets.
func FuzzScan(f *testing.F) {
	seeds := []string{
		"",
		`<!-- khi:embed
type: log
-->`,
		strings.Join([]string{
			"<!-- khi:embed:begin",
			"type: log",
			"-->",
			"```yaml",
			"<!-- khi:embed:end -->",
			"```",
			"<!-- khi:embed:end -->",
		}, "\n"),
		"foo <!-- `a` --> `b`\r\n> ~~~\r\n> x\r\nplain",
		`<!-- khi:embed:end --->`,
		`<!-- khi:embed
multibyte ` + strings.Repeat("あ", 20) + "\n",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		assertScanInvariants(t, src, Scan(src))
	})
}

func assertScanInvariants(t *testing.T, src string, res ScanResult) {
	t.Helper()
	if res.DominantEOL != "\n" && res.DominantEOL != "\r\n" {
		t.Fatalf("invalid DominantEOL: %q", res.DominantEOL)
	}
	validUTF8 := utf8.ValidString(src)
	for _, sp := range res.InlineCodeSpans {
		assertSpanBounds(t, len(src), sp.Start, sp.End)
		assertEmbedIndex(t, len(res.Embeds), sp.EmbedIndex)
	}
	for _, fb := range res.FencedCodeBlocks {
		assertSpanBounds(t, len(src), fb.Start, fb.End)
		assertEmbedIndex(t, len(res.Embeds), fb.EmbedIndex)
	}
	for _, emb := range res.Embeds {
		assertSpanBounds(t, len(src), emb.Start, emb.End)
		if emb.Kind == DirectivePaired {
			assertSpanBounds(t, len(src), emb.BodyStart, emb.BodyEnd)
		}
	}
	for _, err := range res.Errors {
		if validUTF8 && !utf8.ValidString(err.Target) {
			t.Fatalf("error Target split UTF-8 rune: %q", err.Target)
		}
	}
}

func assertSpanBounds(t *testing.T, total, start, end int) {
	t.Helper()
	if start < 0 || end < start || end > total {
		t.Fatalf("invalid bounds [%d:%d] for length %d", start, end, total)
	}
}

func assertEmbedIndex(t *testing.T, embedCount, idx int) {
	t.Helper()
	if idx < -1 || idx >= embedCount {
		t.Fatalf("invalid EmbedIndex %d for %d embeds", idx, embedCount)
	}
}
