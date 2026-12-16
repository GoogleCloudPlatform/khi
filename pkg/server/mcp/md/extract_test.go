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
				{Text: "pod-a", Line: 2},
				{Text: "OOMKilled", Line: 2},
				{Text: "abc123", Line: 3},
			},
		},
		// Skips backtick and tilde fenced code blocks including those nested inside blockquotes.
		{
			name:     "skips backtick and tilde fenced code blocks including blockquote fences",
			markdown: "Before `outside-1`\n```yaml\nname: `inside-backtick-fence`\n```\nMiddle `outside-2`\n> ~~~bash\n> echo `inside-tilde-fence`\n> ~~~\nAfter `outside-3`",
			wantSpans: []InlineCodeSpan{
				{Text: "outside-1", Line: 1},
				{Text: "outside-2", Line: 5},
				{Text: "outside-3", Line: 9},
			},
		},
		// Supports multi-backtick inline code spans and strips one symmetric padding space.
		{
			name:     "supports multi-backtick inline code spans and strips one symmetric space",
			markdown: "Inline `` `nested` `` and ```triple-inline``` on one line.",
			wantSpans: []InlineCodeSpan{
				{Text: "`nested`", Line: 1},
				{Text: "triple-inline", Line: 1},
			},
		},
		// Ignores unmatched backticks, escaped backticks, and whitespace-only spans while honoring escaped backslashes.
		{
			name:      "ignores unmatched backticks, escaped backticks, and whitespace-only code spans",
			markdown:  "Unmatched `backtick on line 1\nEmpty `   ` span on line 2.\nEscaped \\`not-a-span\\` and \\\\`valid-after-double-backslash` on line 3.",
			wantSpans: []InlineCodeSpan{{Text: "valid-after-double-backslash", Line: 3}},
		},
		// Handles CRLF and CR line endings without collapsing consecutive CRs and ignores lines shorter than 3 bytes as fence openers.
		{
			name:     "normalizes CRLF and CR line endings, ignores short or fewer-than-3-backtick lines as fence openers, and extracts inline spans",
			markdown: "a\r\n`on-line-2`\r\r`on-line-4`",
			wantSpans: []InlineCodeSpan{
				{Text: "on-line-2", Line: 2},
				{Text: "on-line-4", Line: 4},
			},
		},
		// Enforces minimum closing fence length and skips blank lines inside bare fenced code blocks.
		{
			name:      "handles bare fences, empty lines inside fences, and closing fences shorter than opener",
			markdown:  "```\n\n`inside-bare`\n```\n````\n```not-close\n```\n`inside-four`\n````\n`after-fences`",
			wantSpans: []InlineCodeSpan{{Text: "after-fences", Line: 10}},
		},
		// Allows inline code spans on lines starting with triple backticks when the info string contains backticks, unlike tilde fences.
		{
			name:     "treats backtick-fence line with backticks in info string as inline span, unlike tilde fence",
			markdown: "```inline-not-fence```\n~~~`tilde-info`\n`inside-tilde`\n~~~\n`after-tilde`",
			wantSpans: []InlineCodeSpan{
				{Text: "inline-not-fence", Line: 1},
				{Text: "after-tilde", Line: 5},
			},
		},
		// Ignores an escaped backtick at column zero and preserves single-sided spaces inside inline code spans.
		{
			name:     "ignores column-zero escaped backtick and preserves asymmetric spaces",
			markdown: "\\`escaped-at-col-zero`\n` leading` and `trailing `",
			wantSpans: []InlineCodeSpan{
				{Text: " leading", Line: 2},
				{Text: "trailing ", Line: 2},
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
				{Text: "keep-1", Line: 2},
				{Text: "<!--", Line: 2},
				{Text: "keep-2", Line: 2},
			},
		},
	}

	ignoreOffsets := cmpopts.IgnoreFields(InlineCodeSpan{}, "Start", "End")
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res := Scan(tc.markdown)
			assertScanBounds(t, tc.markdown, res)
			if diff := cmp.Diff(tc.wantSpans, res.InlineCodeSpans, ignoreOffsets); diff != "" {
				t.Errorf("Scan().InlineCodeSpans mismatch (-want +got):\n%s", diff)
			}
			for _, sp := range res.InlineCodeSpans {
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
		assertScanBounds(t, doc, res)
		if len(res.Errors) != 0 || res.DominantEOL != "\n" || len(res.Embeds) != 1 {
			t.Fatalf("unexpected scan result: %+v", res)
		}
		e := res.Embeds[0]
		wantYAML := `type: log
args:
  logId: "1089"
`
		if e.Kind != DirectiveSingle || e.RawYAML != wantYAML || e.StartLine != 4 || e.EndLine != 8 {
			t.Errorf("unexpected embed: %+v", e)
		}
		if got := doc[e.Start:e.End]; got != "<!-- khi:embed\n"+wantYAML+"-->   " {
			t.Errorf("doc[Start:End] = %q", got)
		}
	})

	// Parses a paired begin/end directive with CRLF and ignores end markers inside fenced code blocks.
	t.Run("paired directive with fenced end marker", func(t *testing.T) {
		doc := "<!--khi:embed:begin\r\ntype: log\r\n-->\r\n\r\n```yaml\r\n<!-- khi:embed:end -->\r\n```\r\n`inside`\r\n\r\n<!--khi:embed:end-->\r\n`outside`"
		res := Scan(doc)
		assertScanBounds(t, doc, res)
		if len(res.Errors) != 0 || res.DominantEOL != "\r\n" || len(res.Embeds) != 1 {
			t.Fatalf("unexpected scan result: %+v", res)
		}
		e := res.Embeds[0]
		wantBody := "\r\n\r\n```yaml\r\n<!-- khi:embed:end -->\r\n```\r\n`inside`\r\n\r\n"
		if e.Kind != DirectivePaired || doc[e.BodyStart:e.BodyEnd] != wantBody {
			t.Errorf("unexpected paired embed: %+v body=%q", e, doc[e.BodyStart:e.BodyEnd])
		}
		if len(res.FencedCodeBlocks) != 1 || len(res.InlineCodeSpans) != 2 {
			t.Errorf("unexpected blocks/spans: fences=%d spans=%d", len(res.FencedCodeBlocks), len(res.InlineCodeSpans))
		}
	})

	// Closes a blockquote fence when the blockquote depth drops and strips enclosing blockquote prefixes from Body.
	t.Run("blockquote fence closes on depth drop", func(t *testing.T) {
		doc := strings.Join([]string{"> ```yaml", "> a: 1", "> b: 2", "plain `after`"}, "\n")
		res := Scan(doc)
		assertScanBounds(t, doc, res)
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

	// Reports HasUnclosedFence and HasUnclosedHTMLComment on unclosed non-directive constructs without swallowing subsequent lines.
	t.Run("unclosed non-directive constructs and stray inline comment", func(t *testing.T) {
		resFence := Scan(strings.Join([]string{"```yaml", "unclosed"}, "\n"))
		if !resFence.HasUnclosedFence || len(resFence.Errors) != 0 {
			t.Errorf("expected HasUnclosedFence: %+v", resFence)
		}
		resBlock := Scan(`<!-- unclosed comment
line 2`)
		if !resBlock.HasUnclosedHTMLComment || len(resBlock.Errors) != 0 {
			t.Errorf("expected HasUnclosedHTMLComment: %+v", resBlock)
		}
		resStray := Scan("foo <!-- stray\n" + "`still-scanned`")
		if !resStray.HasUnclosedHTMLComment || len(resStray.InlineCodeSpans) != 1 || resStray.InlineCodeSpans[0].Text != "still-scanned" {
			t.Errorf("stray inline comment should not swallow next line: %+v", resStray)
		}
	})

	// Returns default LF DominantEOL on empty input and ignores directive-like text inside inline code spans.
	t.Run("empty input and inline code directive literal", func(t *testing.T) {
		if empty := Scan(""); empty.DominantEOL != "\n" || len(empty.Embeds) != 0 || len(empty.Errors) != 0 {
			t.Errorf("unexpected empty result: %+v", empty)
		}
		if lit := Scan("Example: `<!-- khi:embed:end -->`"); len(lit.Errors) != 0 || len(lit.Embeds) != 0 || len(lit.InlineCodeSpans) != 1 {
			t.Errorf("inline code directive should be ignored: %+v", lit)
		}
	})
}

// TestScanDirectiveErrors verifies fail-all directive validation across syntax, placement, size, and pairing errors.
func TestScanDirectiveErrors(t *testing.T) {
	oversized := `<!-- khi:embed
type: log
pad: ` + strings.Repeat("a", MaxDirectiveBytes) + `
-->`
	testCases := []struct {
		name     string
		markdown string
		wantSubs []string
	}{
		// Rejects an unknown subtag under khi:embed:.
		{name: "unknown subtag", markdown: `<!-- khi:embed:start -->`, wantSubs: []string{"unknown khi:embed subtag"}},
		// Rejects double hyphen and trailing hyphen inside directives.
		{
			name: "forbidden comment sequences",
			markdown: `<!-- khi:embed
note: a--b
-->
<!-- khi:embed:end --->`,
			wantSubs: []string{"'--'", "'--'"},
		},
		// Rejects a directive exceeding MaxDirectiveBytes.
		{name: "directive too large", markdown: oversized, wantSubs: []string{"16 KiB"}},
		// Rejects indented and blockquote-nested directives.
		{
			name: "not top level",
			markdown: `  <!-- khi:embed
type: log
-->
> <!-- khi:embed:end -->`,
			wantSubs: []string{"column 0", "column 0"},
		},
		// Rejects single-line inline YAML, opening-line tokens, list-prefixed directives, and trailing text after closing delimiters.
		{
			name: "inline directive unsupported",
			markdown: `<!-- khi:embed {type: log} -->
<!-- khi:embed extra
type: log
-->
- <!-- khi:embed:end -->
<!-- khi:embed
type: log
--> tail`,
			wantSubs: []string{"inline directive", "opening directive line", "inline directive", "own line"},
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
			wantSubs: []string{"subsequent lines", "non-empty YAML", "standalone", "standalone", "own line"},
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
			wantSubs: []string{"nested directive", "unmatched end"},
		},
		// Reports unclosed begin directives at EOF.
		{
			name: "unclosed begin at EOF",
			markdown: `<!-- khi:embed:begin
type: log
-->
body`,
			wantSubs: []string{"unclosed begin"},
		},
		// Reports unclosed directive comments reaching EOF without a closing delimiter.
		{
			name: "unclosed directive comment at EOF",
			markdown: `<!-- khi:embed
type: log`,
			wantSubs: []string{"unclosed directive comment"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res := Scan(tc.markdown)
			assertScanBounds(t, tc.markdown, res)
			if len(res.Errors) != len(tc.wantSubs) {
				t.Fatalf("got %d errors %+v, want %d matching %q", len(res.Errors), res.Errors, len(tc.wantSubs), tc.wantSubs)
			}
			for i, sub := range tc.wantSubs {
				if !strings.Contains(res.Errors[i].Message, sub) {
					t.Errorf("error[%d] = %q, want substring %q", i, res.Errors[i].Message, sub)
				}
			}
		})
	}
}

// FuzzScan verifies that Scan never panics and always maintains valid byte offsets and EOL values.
func FuzzScan(f *testing.F) {
	seeds := []string{
		"",
		`<!-- khi:embed
type: log
-->`,
		strings.Join([]string{"<!-- khi:embed:begin", "type: log", "-->", "```yaml", "<!-- khi:embed:end -->", "```", "<!-- khi:embed:end -->"}, "\n"),
		"foo <!-- `a` --> `b`\r\n> ~~~\r\n> x\r\nplain",
		`<!-- khi:embed:end --->`,
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		assertScanBounds(t, src, Scan(src))
	})
}

func assertScanBounds(t *testing.T, src string, res ScanResult) {
	t.Helper()
	if res.DominantEOL != "\n" && res.DominantEOL != "\r\n" {
		t.Fatalf("invalid DominantEOL: %q", res.DominantEOL)
	}
	for _, sp := range res.InlineCodeSpans {
		checkRange(t, len(src), sp.Start, sp.End)
	}
	for _, fb := range res.FencedCodeBlocks {
		checkRange(t, len(src), fb.Start, fb.End)
	}
	for _, emb := range res.Embeds {
		checkRange(t, len(src), emb.Start, emb.End)
		if emb.Kind == DirectivePaired {
			checkRange(t, len(src), emb.BodyStart, emb.BodyEnd)
		}
	}
}

func checkRange(t *testing.T, total, start, end int) {
	t.Helper()
	if start < 0 || end < start || end > total {
		t.Fatalf("invalid bounds [%d:%d] for length %d", start, end, total)
	}
}
