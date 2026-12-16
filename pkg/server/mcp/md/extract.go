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

import "strings"

const (
	// MaxDirectiveBytes is the maximum allowed raw byte length of a single directive HTML comment, including delimiters.
	MaxDirectiveBytes = 16 * 1024

	// DirectiveSingle represents an unexpanded single HTML comment embed directive.
	DirectiveSingle DirectiveKind = iota
	// DirectivePaired represents an expanded pair of begin and end HTML comment embed directives.
	DirectivePaired

	commentOpen  = "<!--"
	commentClose = "-->"
	tagEmbed     = "khi:embed"
	tagBegin     = "khi:embed:begin"
	tagEnd       = "khi:embed:end"
	tagUnknown   = "unknown"
)

// DirectiveKind distinguishes single unexpanded directives from paired expanded regions.
type DirectiveKind int

// InlineCodeSpan represents a single-line inline code span extracted from a Markdown document.
type InlineCodeSpan struct {
	// Text is the content inside the inline backticks after symmetric single-space stripping.
	Text string
	// Line is the 1-based line number where the span starts.
	Line int
	// Start is the inclusive byte offset of the opening backtick in the original Markdown.
	Start int
	// End is the exclusive byte offset after the closing backtick in the original Markdown.
	End int
}

// FencedCodeBlock represents a fenced code block extracted from a Markdown document.
type FencedCodeBlock struct {
	// Info is the trimmed info string following the opening fence delimiter.
	Info string
	// Body is the block body with enclosing blockquote markers removed and lines joined by LF.
	Body string
	// StartLine is the 1-based line number of the opening fence.
	StartLine int
	// EndLine is the 1-based line number of the closing fence, or the last scanned line if unclosed.
	EndLine int
	// Start is the inclusive byte offset of the opening fence line in the original Markdown.
	Start int
	// End is the exclusive byte offset immediately before the closing line's terminator.
	End int
}

// EmbedRegion represents a single or paired KHI YAML embed directive located in a Markdown document.
type EmbedRegion struct {
	// Kind indicates whether this region is a single directive or a paired begin/end block.
	Kind DirectiveKind
	// RawYAML is the verbatim YAML payload slice between the opening line terminator and the closing delimiter line.
	RawYAML string
	// StartLine is the 1-based line number where the directive starts.
	StartLine int
	// EndLine is the 1-based line number where the directive or its matching end marker closes.
	EndLine int
	// Start is the inclusive byte offset of the opening line in the original Markdown.
	Start int
	// End is the exclusive byte offset immediately before the closing line's terminator, including trailing horizontal whitespace.
	End int
	// BodyStart is the inclusive byte offset of the expanded body for paired regions (equal to begin.End).
	BodyStart int
	// BodyEnd is the exclusive byte offset of the expanded body for paired regions (equal to end.Start).
	BodyEnd int
}

// DirectiveError describes a syntax, placement, or pairing error found while scanning embed directives.
type DirectiveError struct {
	// Line is the 1-based line number associated with the error.
	Line int
	// Message is a human-readable explanation of the error.
	Message string
}

// ScanResult holds all structural elements and directive diagnostics produced by Scan.
type ScanResult struct {
	// InlineCodeSpans lists single-line, non-whitespace inline code spans outside fences and single-line HTML comments.
	InlineCodeSpans []InlineCodeSpan
	// FencedCodeBlocks lists fenced code blocks encountered during scanning.
	FencedCodeBlocks []FencedCodeBlock
	// Embeds lists valid single and paired embed directive regions in document order.
	Embeds []EmbedRegion
	// Errors lists all directive syntax, placement, and pairing errors collected in a single pass.
	Errors []DirectiveError
	// HasUnclosedFence reports whether a fenced code block remained open at EOF.
	HasUnclosedFence bool
	// HasUnclosedHTMLComment reports whether a non-directive HTML comment was left unclosed.
	HasUnclosedHTMLComment bool
	// DominantEOL is "\r\n" if the first line terminator in the input is CRLF, and "\n" otherwise.
	DominantEOL string
}

type lineSpan struct {
	start      int
	contentEnd int
	end        int
}

type fenceOpener struct {
	char   byte
	length int
	info   string
}

type commentSpan struct {
	tag       string
	openLine  int
	closeLine int
	lineStart int
	openAbs   int
	openEnd   int
	closeHead int
	closeAbs  int
	closeEnd  int
	topLevel  bool
}

type scanner struct {
	src            string
	inFence        bool
	fence          fenceOpener
	fenceBQDepth   int
	fenceOpenLine  int
	fenceOpenStart int
	fenceBody      strings.Builder
	fenceHasLines  bool
	openBegin      *EmbedRegion
	prevLine       int
	prevContentEnd int
	res            ScanResult
}

// Scan performs a single-pass, byte-offset-preserving scan of a Markdown document for inline code spans, fenced code blocks, and KHI YAML embed directives.
func Scan(markdown string) ScanResult {
	s := scanner{
		src: markdown,
		res: ScanResult{DominantEOL: detectDominantEOL(markdown)},
	}
	pos := 0
	lineNum := 1
	for pos < len(markdown) {
		ln := lineAt(markdown, pos)
		nextPos, nextLine := s.stepLine(ln, lineNum)
		s.prevLine = lineNum
		s.prevContentEnd = ln.contentEnd
		pos = nextPos
		lineNum = nextLine
	}
	if s.inFence {
		s.res.HasUnclosedFence = true
		s.closeFence(s.prevLine, s.prevContentEnd)
	}
	if s.openBegin != nil {
		s.addErr(s.openBegin.StartLine, "unclosed begin directive")
	}
	return s.res
}

func (s *scanner) stepLine(ln lineSpan, lineNum int) (int, int) {
	rawLine := s.src[ln.start:ln.contentEnd]
	bqDepth, restOffset := scanLinePrefix(rawLine)
	rest := rawLine[restOffset:]

	if s.inFence {
		if bqDepth >= s.fenceBQDepth && isClosingFence(rest, s.fence.char, s.fence.length) {
			s.closeFence(lineNum, ln.contentEnd)
			return ln.end, lineNum + 1
		}
		if bqDepth >= s.fenceBQDepth {
			if s.fenceHasLines {
				s.fenceBody.WriteByte('\n')
			}
			s.fenceBody.WriteString(stripBlockquoteLevels(rawLine, s.fenceBQDepth))
			s.fenceHasLines = true
			return ln.end, lineNum + 1
		}
		s.closeFence(s.prevLine, s.prevContentEnd)
	}
	if opener, ok := parseOpeningFence(rest); ok {
		s.inFence = true
		s.fence = opener
		s.fenceBQDepth = bqDepth
		s.fenceOpenLine = lineNum
		s.fenceOpenStart = ln.start
		return ln.end, lineNum + 1
	}
	if strings.HasPrefix(rest, commentOpen) {
		return s.consumeBlockComment(ln, lineNum, restOffset)
	}
	s.scanInline(ln.start, rawLine, lineNum)
	return ln.end, lineNum + 1
}

func (s *scanner) closeFence(endLine, endOffset int) {
	s.res.FencedCodeBlocks = append(s.res.FencedCodeBlocks, FencedCodeBlock{
		Info:      s.fence.info,
		Body:      s.fenceBody.String(),
		StartLine: s.fenceOpenLine,
		EndLine:   endLine,
		Start:     s.fenceOpenStart,
		End:       endOffset,
	})
	s.inFence = false
	s.fenceBody.Reset()
	s.fenceHasLines = false
}

func (s *scanner) consumeBlockComment(ln lineSpan, lineNum, restOffset int) (int, int) {
	openAbs := ln.start + restOffset
	tag := classifyTag(s.src[openAbs+len(commentOpen) : ln.contentEnd])
	closeRel := strings.Index(s.src[openAbs+len(commentOpen):], commentClose)
	if closeRel < 0 {
		if tag == "" {
			s.res.HasUnclosedHTMLComment = true
		} else {
			s.addErr(lineNum, "unclosed directive comment")
		}
		return len(s.src), lineNum
	}
	closeAbs := openAbs + len(commentOpen) + closeRel
	closeHead := strings.LastIndexAny(s.src[:closeAbs], "\r\n") + 1
	closeLn := lineAt(s.src, closeHead)
	between := s.src[ln.start:closeHead]
	closeLineNum := lineNum + strings.Count(between, "\n") + strings.Count(between, "\r") - strings.Count(between, "\r\n")
	if tag != "" {
		s.handleDirective(commentSpan{
			tag:       tag,
			openLine:  lineNum,
			closeLine: closeLineNum,
			lineStart: ln.start,
			openAbs:   openAbs,
			openEnd:   ln.end,
			closeHead: closeHead,
			closeAbs:  closeAbs,
			closeEnd:  closeLn.contentEnd,
			topLevel:  restOffset == 0,
		})
	}
	return closeLn.end, closeLineNum + 1
}

func (s *scanner) handleDirective(c commentSpan) {
	inner := s.src[c.openAbs+len(commentOpen) : c.closeAbs]
	if (c.closeAbs+len(commentClose))-c.openAbs > MaxDirectiveBytes {
		s.addErr(c.openLine, "directive exceeds 16 KiB limit")
		return
	}
	if strings.Trim(s.src[c.closeAbs+len(commentClose):c.closeEnd], " \t") != "" {
		s.addErr(c.closeLine, "directive must appear on its own line")
		return
	}
	if !c.topLevel {
		s.addErr(c.openLine, "directive must start at column 0")
		return
	}
	if c.tag == tagUnknown {
		s.addErr(c.openLine, "unknown khi:embed subtag")
		return
	}
	// Rejecting "--" covers nested "<!--" and "--!>"; checking trailing "-" rejects "--->".
	if strings.Contains(inner, "--") || strings.HasSuffix(inner, "-") {
		s.addErr(c.openLine, "directive must not contain '--' or end with '-'")
		return
	}
	if c.tag == tagEnd {
		s.handleEndDirective(c, inner)
		return
	}
	s.handleOpenDirective(c, inner)
}

func (s *scanner) handleEndDirective(c commentSpan, inner string) {
	extra := strings.Trim(strings.TrimPrefix(strings.TrimLeft(inner, " \t"), tagEnd), " \t")
	if c.closeLine != c.openLine || extra != "" {
		s.addErr(c.openLine, "end directive must be standalone on one line")
		return
	}
	if s.openBegin == nil {
		s.addErr(c.openLine, "unmatched end directive")
		return
	}
	s.openBegin.EndLine = c.closeLine
	s.openBegin.End = c.closeEnd
	s.openBegin.BodyEnd = c.closeHead
	s.res.Embeds = append(s.res.Embeds, *s.openBegin)
	s.openBegin = nil
}

func (s *scanner) handleOpenDirective(c commentSpan, inner string) {
	if c.closeLine == c.openLine {
		if strings.Trim(strings.TrimPrefix(strings.TrimLeft(inner, " \t"), c.tag), " \t") != "" {
			s.addErr(c.openLine, "inline directive is not supported; place YAML on subsequent lines")
			return
		}
		s.addErr(c.openLine, "directive requires a YAML body on subsequent lines")
		return
	}
	openLn := lineAt(s.src, c.lineStart)
	openExtra := strings.Trim(strings.TrimPrefix(strings.TrimLeft(s.src[c.openAbs+len(commentOpen):openLn.contentEnd], " \t"), c.tag), " \t")
	if openExtra != "" {
		s.addErr(c.openLine, "opening directive line must not contain inline tokens")
		return
	}
	if strings.Trim(s.src[c.closeHead:c.closeAbs], " \t") != "" {
		s.addErr(c.closeLine, "closing '-->' must appear on its own line")
		return
	}
	rawYAML := s.src[c.openEnd:c.closeHead]
	if strings.TrimSpace(rawYAML) == "" {
		s.addErr(c.openLine, "directive requires a non-empty YAML body")
		return
	}
	if s.openBegin != nil {
		s.addErr(c.openLine, "nested directive is not allowed")
		return
	}
	if c.tag == tagEmbed {
		s.res.Embeds = append(s.res.Embeds, EmbedRegion{
			Kind:      DirectiveSingle,
			RawYAML:   rawYAML,
			StartLine: c.openLine,
			EndLine:   c.closeLine,
			Start:     c.lineStart,
			End:       c.closeEnd,
		})
		return
	}
	s.openBegin = &EmbedRegion{
		Kind:      DirectivePaired,
		RawYAML:   rawYAML,
		StartLine: c.openLine,
		Start:     c.lineStart,
		BodyStart: c.closeEnd,
	}
}

func (s *scanner) scanInline(lineStart int, rawLine string, lineNum int) {
	for i := 0; i < len(rawLine); {
		if rawLine[i] == '`' {
			i = s.consumeBacktick(lineStart, rawLine, lineNum, i)
			continue
		}
		if !strings.HasPrefix(rawLine[i:], commentOpen) {
			i++
			continue
		}
		after := rawLine[i+len(commentOpen):]
		closeRel := strings.Index(after, commentClose)
		if closeRel < 0 {
			if classifyTag(after) != "" {
				s.addErr(lineNum, "inline directive is not supported")
			} else {
				s.res.HasUnclosedHTMLComment = true
			}
			i += len(commentOpen)
			continue
		}
		if classifyTag(after[:closeRel]) != "" {
			s.addErr(lineNum, "inline directive is not supported")
		}
		i += len(commentOpen) + closeRel + len(commentClose)
	}
}

func (s *scanner) consumeBacktick(lineStart int, rawLine string, lineNum, i int) int {
	slashes := 0
	for k := i - 1; k >= 0 && rawLine[k] == '\\'; k-- {
		slashes++
	}
	if slashes%2 != 0 {
		return i + 1
	}
	openLen := countLeadingByte(rawLine[i:], '`')
	closeStart := findClosingBacktickRun(rawLine, i+openLen, openLen)
	if closeStart < 0 {
		return i + openLen
	}
	content := normalizeInlineCodeContent(rawLine[i+openLen : closeStart])
	if strings.TrimSpace(content) != "" {
		s.res.InlineCodeSpans = append(s.res.InlineCodeSpans, InlineCodeSpan{
			Text:  content,
			Line:  lineNum,
			Start: lineStart + i,
			End:   lineStart + closeStart + openLen,
		})
	}
	return closeStart + openLen
}

func (s *scanner) addErr(line int, message string) {
	s.res.Errors = append(s.res.Errors, DirectiveError{
		Line:    line,
		Message: message,
	})
}

func detectDominantEOL(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 && strings.HasPrefix(s[i:], "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func lineAt(src string, pos int) lineSpan {
	i := len(src)
	if rel := strings.IndexAny(src[pos:], "\r\n"); rel >= 0 {
		i = pos + rel
	}
	end := i
	if i < len(src) {
		end++
		if strings.HasPrefix(src[i:], "\r\n") {
			end++
		}
	}
	return lineSpan{
		start:      pos,
		contentEnd: i,
		end:        end,
	}
}

func scanLinePrefix(line string) (int, int) {
	bqDepth := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ', '\t':
		case '>':
			bqDepth++
		default:
			return bqDepth, i
		}
	}
	return bqDepth, len(line)
}

func stripBlockquoteLevels(line string, levels int) string {
	remaining := line
	for range levels {
		remaining = strings.TrimLeft(remaining, " \t")
		remaining = strings.TrimPrefix(strings.TrimPrefix(remaining, ">"), " ")
	}
	return remaining
}

func classifyTag(afterOpen string) string {
	trimmed := strings.TrimLeft(afterOpen, " \t")
	for _, kw := range []string{tagBegin, tagEnd, tagEmbed} {
		rem, ok := strings.CutPrefix(trimmed, kw)
		if ok && (rem == "" || rem[0] == ' ' || rem[0] == '\t' || strings.HasPrefix(rem, commentClose)) {
			return kw
		}
	}
	if strings.HasPrefix(trimmed, tagEmbed+":") {
		return tagUnknown
	}
	return ""
}

func parseOpeningFence(stripped string) (fenceOpener, bool) {
	if len(stripped) < 3 || (stripped[0] != '`' && stripped[0] != '~') {
		return fenceOpener{}, false
	}
	count := countLeadingByte(stripped, stripped[0])
	info := stripped[count:]
	// Per CommonMark spec, a backtick fence info string cannot contain backtick characters.
	if count < 3 || (stripped[0] == '`' && strings.IndexByte(info, '`') >= 0) {
		return fenceOpener{}, false
	}
	return fenceOpener{
		char:   stripped[0],
		length: count,
		info:   strings.TrimSpace(info),
	}, true
}

func isClosingFence(stripped string, fenceChar byte, minLen int) bool {
	if len(stripped) < minLen || stripped[0] != fenceChar {
		return false
	}
	count := countLeadingByte(stripped, fenceChar)
	return count >= minLen && strings.TrimSpace(stripped[count:]) == ""
}

func countLeadingByte(s string, b byte) int {
	i := 0
	for i < len(s) && s[i] == b {
		i++
	}
	return i
}

func findClosingBacktickRun(line string, start, targetLen int) int {
	for j := start; j < len(line); {
		if line[j] != '`' {
			j++
			continue
		}
		runLen := countLeadingByte(line[j:], '`')
		if runLen == targetLen {
			return j
		}
		j += runLen
	}
	return -1
}

func normalizeInlineCodeContent(s string) string {
	if len(s) >= 2 && s[0] == ' ' && s[len(s)-1] == ' ' && strings.Trim(s, " ") != "" {
		return s[1 : len(s)-1]
	}
	return s
}
