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
	"unicode/utf8"
)

const (
	// MaxDirectiveBytes is the maximum allowed raw byte length of a single directive HTML comment, including delimiters.
	MaxDirectiveBytes = 16 * 1024

	// DirectiveSingle represents an unexpanded single HTML comment embed directive.
	DirectiveSingle DirectiveKind = iota
	// DirectivePaired represents an expanded pair of begin and end HTML comment embed directives.
	DirectivePaired

	// ErrCodeMalformedDirective reports a directive whose syntax or closing delimiter is invalid.
	ErrCodeMalformedDirective = "MALFORMED_DIRECTIVE"
	// ErrCodeUnknownDirectiveTag reports an unrecognized subtag under the khi:embed: prefix.
	ErrCodeUnknownDirectiveTag = "UNKNOWN_DIRECTIVE_TAG"
	// ErrCodeForbiddenCommentSequence reports forbidden HTML/XML comment sequences inside a directive.
	ErrCodeForbiddenCommentSequence = "FORBIDDEN_COMMENT_SEQUENCE"
	// ErrCodeDirectiveTooLarge reports a directive comment exceeding MaxDirectiveBytes.
	ErrCodeDirectiveTooLarge = "DIRECTIVE_TOO_LARGE"
	// ErrCodeDirectiveNotTopLevel reports a directive indented or nested inside a blockquote.
	ErrCodeDirectiveNotTopLevel = "DIRECTIVE_NOT_TOP_LEVEL"
	// ErrCodeInlineDirectiveUnsupported reports a directive sharing a line with non-whitespace text or inline YAML.
	ErrCodeInlineDirectiveUnsupported = "INLINE_DIRECTIVE_UNSUPPORTED"
	// ErrCodeNestedDirective reports an embed directive nested inside an open begin/end block.
	ErrCodeNestedDirective = "NESTED_DIRECTIVE"
	// ErrCodeUnmatchedEndDirective reports an end directive without a matching begin directive.
	ErrCodeUnmatchedEndDirective = "UNMATCHED_END_DIRECTIVE"
	// ErrCodeUnclosedBeginDirective reports a begin directive that reaches EOF without a matching end directive.
	ErrCodeUnclosedBeginDirective = "UNCLOSED_BEGIN_DIRECTIVE"
	// ErrCodeUnclosedDirective reports a directive comment that reaches EOF without a closing delimiter.
	ErrCodeUnclosedDirective = "UNCLOSED_DIRECTIVE"

	commentOpen  = "<!--"
	commentClose = "-->"
	tagPrefix    = "khi:embed"
	tagBeginName = "khi:embed:begin"
	tagEndName   = "khi:embed:end"

	stateNormal scanState = iota
	stateFence
	stateHTMLComment

	tagNone directiveTag = iota
	tagEmbed
	tagBegin
	tagEnd
	tagUnknown
)

// DirectiveKind distinguishes single unexpanded directives from paired expanded regions.
type DirectiveKind int

// InlineCodeSpan represents a single-line inline code span extracted from a Markdown document.
type InlineCodeSpan struct {
	// Text is the raw content inside the inline backticks after symmetric single-space stripping.
	Text string
	// Line is the 1-based line number where the inline code span starts.
	Line int
	// Start is the inclusive byte offset of the opening backtick in the original Markdown.
	Start int
	// End is the exclusive byte offset after the closing backtick in the original Markdown.
	End int
	// EmbedIndex is the index of the enclosing paired EmbedRegion, or -1 if outside paired blocks.
	EmbedIndex int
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
	// EmbedIndex is the index of the enclosing paired EmbedRegion, or -1 if outside paired blocks.
	EmbedIndex int
}

// EmbedRegion represents a single or paired KHI embed directive located in a Markdown document.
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
	// Code is a machine-readable UPPER_SNAKE_CASE error identifier.
	Code string
	// Line is the 1-based line number associated with the error.
	Line int
	// Target is a short excerpt identifying the offending directive or line.
	Target string
	// Message is a human-readable explanation of the error.
	Message string
}

// ScanResult holds all structural elements and directive diagnostics produced by Scan.
type ScanResult struct {
	// InlineCodeSpans lists single-line, non-whitespace inline code spans outside fences and HTML comments.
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

type scanState int

type directiveTag int

type textLine struct {
	num        int
	start      int
	contentEnd int
	end        int
	eol        string
}

type linePrefix struct {
	bqDepth    int
	indent     int
	rest       string
	restOffset int
}

type fenceOpener struct {
	char   byte
	length int
	info   string
}

type fenceState struct {
	char       byte
	length     int
	bqDepth    int
	info       string
	openLine   int
	openStart  int
	embedIndex int
	body       strings.Builder
	hasLines   bool
}

type commentState struct {
	tag          directiveTag
	startLine    int
	lineStart    int
	openAbs      int
	bodyStart    int
	topLevel     bool
	openingExtra string
	target       string
}

type pendingBegin struct {
	rawYAML    string
	startLine  int
	start      int
	end        int
	embedIndex int
}

type scanner struct {
	src                string
	state              scanState
	fence              fenceState
	comment            commentState
	embedDepth         int
	activeBegin        *pendingBegin
	sawEOL             bool
	inlineSkipUntilAbs int
	prevLineNum        int
	prevContentEnd     int
	result             ScanResult
}

// Scan performs a single-pass, byte-offset-preserving scan of a Markdown document for inline code spans, fenced code blocks, and KHI YAML embed directives.
func Scan(markdown string) ScanResult {
	s := scanner{
		src: markdown,
		result: ScanResult{
			DominantEOL: "\n",
		},
	}
	s.run()
	return s.result
}

func (p linePrefix) isTopLevel() bool {
	return p.bqDepth == 0 && p.indent == 0
}

func (s *scanner) run() {
	pos := 0
	lineNum := 0
	for {
		ln, ok := nextLine(s.src, pos, lineNum+1)
		if !ok {
			break
		}
		if !s.sawEOL && ln.eol != "" {
			s.sawEOL = true
			if ln.eol == "\r\n" {
				s.result.DominantEOL = "\r\n"
			}
		}
		s.processLine(ln)
		s.prevLineNum = ln.num
		s.prevContentEnd = ln.contentEnd
		pos = ln.end
		lineNum = ln.num
	}
	s.finalize()
}

func (s *scanner) processLine(ln textLine) {
	rawLine := s.src[ln.start:ln.contentEnd]
	pref := inspectLinePrefix(rawLine)

	switch s.state {
	case stateFence:
		if s.processFenceLine(ln, rawLine, pref) {
			return
		}
		s.processNormalLine(ln, rawLine, pref)
	case stateHTMLComment:
		s.processCommentLine(ln, rawLine)
	default:
		s.processNormalLine(ln, rawLine, pref)
	}
}

func (s *scanner) processFenceLine(ln textLine, rawLine string, pref linePrefix) bool {
	if pref.bqDepth < s.fence.bqDepth {
		s.closeFence(s.prevLineNum, s.prevContentEnd)
		return false
	}
	if isClosingFence(pref.rest, s.fence.char, s.fence.length) {
		s.closeFence(ln.num, ln.contentEnd)
		return true
	}
	if s.fence.hasLines {
		s.fence.body.WriteByte('\n')
	}
	s.fence.body.WriteString(stripBlockquoteLevels(rawLine, s.fence.bqDepth))
	s.fence.hasLines = true
	return true
}

func (s *scanner) closeFence(endLine, endOffset int) {
	s.result.FencedCodeBlocks = append(s.result.FencedCodeBlocks, FencedCodeBlock{
		Info:       s.fence.info,
		Body:       s.fence.body.String(),
		StartLine:  s.fence.openLine,
		EndLine:    endLine,
		Start:      s.fence.openStart,
		End:        endOffset,
		EmbedIndex: s.fence.embedIndex,
	})
	s.fence = fenceState{}
	s.state = stateNormal
}

func (s *scanner) processNormalLine(ln textLine, rawLine string, pref linePrefix) {
	if s.inlineSkipUntilAbs > ln.start {
		if s.inlineSkipUntilAbs >= ln.contentEnd {
			return
		}
		s.scanInlineFrom(ln, rawLine, s.inlineSkipUntilAbs-ln.start)
		return
	}
	if opener, ok := parseOpeningFence(pref.rest); ok {
		s.state = stateFence
		s.fence = fenceState{
			char:       opener.char,
			length:     opener.length,
			bqDepth:    pref.bqDepth,
			info:       opener.info,
			openLine:   ln.num,
			openStart:  ln.start,
			embedIndex: s.currentEmbedIndex(),
		}
		return
	}
	if strings.HasPrefix(pref.rest, commentOpen) {
		s.processBlockCommentStart(ln, pref)
		return
	}
	s.scanInlineFrom(ln, rawLine, 0)
}

func (s *scanner) processBlockCommentStart(ln textLine, pref linePrefix) {
	openAbs := ln.start + pref.restOffset
	afterOpen := pref.rest[len(commentOpen):]
	tag, rem := classifyDirectiveTag(afterOpen)
	if closeRel := strings.Index(afterOpen, commentClose); closeRel >= 0 {
		s.processSingleLineBlockComment(ln, pref, closeRel, tag)
		return
	}
	s.state = stateHTMLComment
	s.comment = commentState{
		tag:          tag,
		startLine:    ln.num,
		lineStart:    ln.start,
		openAbs:      openAbs,
		bodyStart:    ln.end,
		topLevel:     pref.isTopLevel(),
		openingExtra: strings.Trim(rem, " \t"),
		target:       summarizeTarget(pref.rest),
	}
}

func (s *scanner) processSingleLineBlockComment(ln textLine, pref linePrefix, closeRel int, tag directiveTag) {
	if tag == tagNone {
		return
	}
	c := commentState{
		tag:       tag,
		startLine: ln.num,
		lineStart: ln.start,
		openAbs:   ln.start + pref.restOffset,
		topLevel:  pref.isTopLevel(),
		target:    summarizeTarget(pref.rest[:len(commentOpen)+closeRel+len(commentClose)]),
	}
	closeAbs := c.openAbs + len(commentOpen) + closeRel
	if !s.validateCommonComment(c, ln, closeAbs) {
		return
	}
	inner := s.src[c.openAbs+len(commentOpen) : closeAbs]
	if tag == tagEnd {
		if directiveTrailingPayload(inner, tagEndName) != "" {
			s.addError(ErrCodeMalformedDirective, ln.num, c.target, "End directive must not contain trailing tokens.")
			return
		}
		s.handleEnd(ln, c.target)
		return
	}
	keyword := tagPrefix
	if tag == tagBegin {
		keyword = tagBeginName
	}
	if directiveTrailingPayload(inner, keyword) != "" {
		s.addError(ErrCodeInlineDirectiveUnsupported, ln.num, c.target, "Single-line inline YAML directives are not supported; place YAML on subsequent lines.")
	} else {
		s.addError(ErrCodeMalformedDirective, ln.num, c.target, "Embed directive requires a YAML body on subsequent lines.")
	}
	s.pushMalformedBegin(tag, true, true)
}

func (s *scanner) processCommentLine(ln textLine, rawLine string) {
	closeRel := strings.Index(rawLine, commentClose)
	if closeRel < 0 {
		return
	}
	c := s.comment
	s.comment = commentState{}
	s.state = stateNormal
	if c.tag == tagNone {
		return
	}
	closeAbs := ln.start + closeRel
	if !s.validateCommonComment(c, ln, closeAbs) {
		return
	}
	if !s.validateMultiLineLayout(c, ln, rawLine[:closeRel]) {
		return
	}
	rawYAML := s.src[c.bodyStart:ln.start]
	if strings.TrimSpace(rawYAML) == "" {
		s.addError(ErrCodeMalformedDirective, c.startLine, c.target, "Embed directive requires a non-empty YAML body.")
		s.pushMalformedBegin(c.tag, true, true)
		return
	}
	s.handleValidDirective(c, ln, rawYAML)
}

func (s *scanner) validateCommonComment(c commentState, closeLine textLine, closeAbs int) bool {
	trailing := strings.Trim(s.src[closeAbs+len(commentClose):closeLine.contentEnd], " \t")
	if (closeAbs+len(commentClose))-c.openAbs > MaxDirectiveBytes {
		s.addError(ErrCodeDirectiveTooLarge, c.startLine, c.target, "Directive comment exceeds 16 KiB limit.")
		s.pushMalformedBegin(c.tag, c.topLevel, trailing == "")
		return false
	}
	if trailing != "" {
		s.addError(ErrCodeInlineDirectiveUnsupported, closeLine.num, c.target, "Directive closing delimiter must not be followed by non-whitespace text.")
		return false
	}
	if !c.topLevel {
		s.addError(ErrCodeDirectiveNotTopLevel, c.startLine, c.target, "Embed directive must start at column 0 outside lists and blockquotes.")
		return false
	}
	if c.tag == tagUnknown {
		s.addError(ErrCodeUnknownDirectiveTag, c.startLine, c.target, "Unknown khi:embed directive subtag.")
		return false
	}
	inner := s.src[c.openAbs+len(commentOpen) : closeAbs]
	if hasForbiddenCommentSequence(inner) {
		s.addError(ErrCodeForbiddenCommentSequence, c.startLine, c.target, "Directive must not contain '--' or end with '-'.")
		s.pushMalformedBegin(c.tag, true, true)
		return false
	}
	return true
}

func (s *scanner) validateMultiLineLayout(c commentState, closeLine textLine, beforeClose string) bool {
	if c.tag == tagEnd {
		s.addError(ErrCodeMalformedDirective, c.startLine, c.target, "End directive must close on a single line.")
		return false
	}
	if c.openingExtra != "" {
		s.addError(ErrCodeInlineDirectiveUnsupported, c.startLine, c.target, "Opening directive line must not contain inline tokens; place YAML on subsequent lines.")
		s.pushMalformedBegin(c.tag, true, true)
		return false
	}
	if strings.Trim(beforeClose, " \t") != "" {
		s.addError(ErrCodeMalformedDirective, closeLine.num, c.target, "Closing directive delimiter '-->' must appear on its own line.")
		s.pushMalformedBegin(c.tag, true, true)
		return false
	}
	return true
}

func (s *scanner) handleValidDirective(c commentState, closeLine textLine, rawYAML string) {
	if c.tag == tagEmbed {
		if s.embedDepth > 0 {
			s.addError(ErrCodeNestedDirective, c.startLine, c.target, "Embed directives cannot be nested inside an open begin/end block.")
			return
		}
		s.result.Embeds = append(s.result.Embeds, EmbedRegion{
			Kind:      DirectiveSingle,
			RawYAML:   rawYAML,
			StartLine: c.startLine,
			EndLine:   closeLine.num,
			Start:     c.lineStart,
			End:       closeLine.contentEnd,
		})
		return
	}
	if s.embedDepth > 0 {
		s.addError(ErrCodeNestedDirective, c.startLine, c.target, "Begin directives cannot be nested inside an open begin/end block.")
		s.embedDepth++
		return
	}
	s.embedDepth = 1
	s.activeBegin = &pendingBegin{
		rawYAML:    rawYAML,
		startLine:  c.startLine,
		start:      c.lineStart,
		end:        closeLine.contentEnd,
		embedIndex: len(s.result.Embeds),
	}
}

func (s *scanner) handleEnd(ln textLine, target string) {
	if s.embedDepth == 0 {
		s.addError(ErrCodeUnmatchedEndDirective, ln.num, target, "End directive has no matching begin directive.")
		return
	}
	s.embedDepth--
	if s.embedDepth > 0 || s.activeBegin == nil {
		return
	}
	b := s.activeBegin
	s.activeBegin = nil
	s.result.Embeds = append(s.result.Embeds, EmbedRegion{
		Kind:      DirectivePaired,
		RawYAML:   b.rawYAML,
		StartLine: b.startLine,
		EndLine:   ln.num,
		Start:     b.start,
		End:       ln.contentEnd,
		BodyStart: b.end,
		BodyEnd:   ln.start,
	})
}

func (s *scanner) pushMalformedBegin(tag directiveTag, topLevel, standaloneClose bool) {
	// Track column-0 malformed begin directives so their matching end does not report a spurious unmatched error.
	if tag == tagBegin && topLevel && standaloneClose {
		s.embedDepth++
	}
}

func (s *scanner) scanInlineFrom(ln textLine, rawLine string, startIdx int) {
	i := startIdx
	n := len(rawLine)
	for i < n {
		if rawLine[i] == '`' {
			i = s.consumeInlineBacktick(ln, rawLine, i)
			continue
		}
		if strings.HasPrefix(rawLine[i:], commentOpen) {
			nextIdx, stopLine := s.consumeInlineComment(ln, rawLine, i)
			if stopLine {
				return
			}
			i = nextIdx
			continue
		}
		i++
	}
}

func (s *scanner) consumeInlineBacktick(ln textLine, rawLine string, i int) int {
	if countPrecedingBackslashes(rawLine, i)%2 != 0 {
		return i + 1
	}
	openLen := countLeadingByte(rawLine[i:], '`')
	contentStart := i + openLen
	closeStart := findClosingBacktickRun(rawLine, contentStart, openLen)
	if closeStart < 0 {
		return contentStart
	}
	content := normalizeInlineCodeContent(rawLine[contentStart:closeStart])
	if strings.TrimSpace(content) != "" {
		s.result.InlineCodeSpans = append(s.result.InlineCodeSpans, InlineCodeSpan{
			Text:       content,
			Line:       ln.num,
			Start:      ln.start + i,
			End:        ln.start + closeStart + openLen,
			EmbedIndex: s.currentEmbedIndex(),
		})
	}
	return closeStart + openLen
}

func (s *scanner) consumeInlineComment(ln textLine, rawLine string, i int) (int, bool) {
	afterOpen := rawLine[i+len(commentOpen):]
	tag, _ := classifyDirectiveTag(afterOpen)
	if closeRel := strings.Index(afterOpen, commentClose); closeRel >= 0 {
		if tag != tagNone {
			target := summarizeTarget(rawLine[i : i+len(commentOpen)+closeRel+len(commentClose)])
			s.addError(ErrCodeInlineDirectiveUnsupported, ln.num, target, "Inline embed directives are not supported.")
		}
		return i + len(commentOpen) + closeRel + len(commentClose), false
	}
	if tag != tagNone {
		s.addError(ErrCodeInlineDirectiveUnsupported, ln.num, summarizeTarget(rawLine[i:]), "Inline embed directives are not supported.")
		return i + len(commentOpen), false
	}
	if closeAbs, ok := findInlineCommentClose(s.src, ln.end); ok {
		s.inlineSkipUntilAbs = closeAbs + len(commentClose)
		return 0, true
	}
	// Avoid swallowing the remainder of the document on a stray inline comment opening.
	s.result.HasUnclosedHTMLComment = true
	return i + len(commentOpen), false
}

func (s *scanner) finalize() {
	if s.state == stateFence {
		s.result.HasUnclosedFence = true
		s.closeFence(s.prevLineNum, s.prevContentEnd)
	} else if s.state == stateHTMLComment {
		if s.comment.tag != tagNone {
			s.addError(ErrCodeUnclosedDirective, s.comment.startLine, s.comment.target, "Directive comment reached EOF without closing '-->'.")
		} else {
			s.result.HasUnclosedHTMLComment = true
		}
		s.comment = commentState{}
		s.state = stateNormal
	}
	if s.activeBegin != nil {
		idx := s.activeBegin.embedIndex
		s.addError(ErrCodeUnclosedBeginDirective, s.activeBegin.startLine, tagBeginName, "Begin directive reached EOF without matching end directive.")
		s.clearEmbedIndex(idx)
		s.activeBegin = nil
		s.embedDepth = 0
	}
}

func (s *scanner) clearEmbedIndex(idx int) {
	for i := range s.result.InlineCodeSpans {
		if s.result.InlineCodeSpans[i].EmbedIndex == idx {
			s.result.InlineCodeSpans[i].EmbedIndex = -1
		}
	}
	for i := range s.result.FencedCodeBlocks {
		if s.result.FencedCodeBlocks[i].EmbedIndex == idx {
			s.result.FencedCodeBlocks[i].EmbedIndex = -1
		}
	}
}

func (s *scanner) currentEmbedIndex() int {
	if s.activeBegin == nil {
		return -1
	}
	return s.activeBegin.embedIndex
}

func (s *scanner) addError(code string, line int, target, message string) {
	s.result.Errors = append(s.result.Errors, DirectiveError{
		Code:    code,
		Line:    line,
		Target:  target,
		Message: message,
	})
}

func nextLine(src string, pos, lineNum int) (textLine, bool) {
	if pos >= len(src) {
		return textLine{}, false
	}
	i := pos
	for i < len(src) && src[i] != '\n' && src[i] != '\r' {
		i++
	}
	eol := ""
	end := i
	if i < len(src) {
		if src[i] == '\r' && i+1 < len(src) && src[i+1] == '\n' {
			eol = "\r\n"
			end = i + 2
		} else {
			eol = src[i : i+1]
			end = i + 1
		}
	}
	return textLine{
		num:        lineNum,
		start:      pos,
		contentEnd: i,
		end:        end,
		eol:        eol,
	}, true
}

func inspectLinePrefix(line string) linePrefix {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	indent := i
	bqDepth := 0
	for i < len(line) && line[i] == '>' {
		bqDepth++
		i++
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
	}
	return linePrefix{
		bqDepth:    bqDepth,
		indent:     indent,
		rest:       line[i:],
		restOffset: i,
	}
}

func stripBlockquoteLevels(line string, levels int) string {
	remaining := line
	for range levels {
		remaining = strings.TrimLeft(remaining, " \t")
		if !strings.HasPrefix(remaining, ">") {
			break
		}
		remaining = strings.TrimPrefix(remaining[1:], " ")
	}
	return remaining
}

func classifyDirectiveTag(afterOpen string) (directiveTag, string) {
	trimmed := strings.TrimLeft(afterOpen, " \t")
	if !strings.HasPrefix(trimmed, tagPrefix) {
		return tagNone, ""
	}
	if rem, ok := cutDirectiveKeyword(trimmed, tagBeginName); ok {
		return tagBegin, rem
	}
	if rem, ok := cutDirectiveKeyword(trimmed, tagEndName); ok {
		return tagEnd, rem
	}
	if rem, ok := cutDirectiveKeyword(trimmed, tagPrefix); ok {
		return tagEmbed, rem
	}
	if strings.HasPrefix(trimmed, tagPrefix+":") {
		return tagUnknown, trimmed
	}
	return tagNone, ""
}

func cutDirectiveKeyword(s, keyword string) (string, bool) {
	if !strings.HasPrefix(s, keyword) {
		return "", false
	}
	rem := s[len(keyword):]
	if rem == "" || rem[0] == ' ' || rem[0] == '\t' || strings.HasPrefix(rem, commentClose) {
		return rem, true
	}
	return "", false
}

func directiveTrailingPayload(inner, keyword string) string {
	trimmed := strings.TrimLeft(inner, " \t")
	return strings.Trim(strings.TrimPrefix(trimmed, keyword), " \t")
}

func hasForbiddenCommentSequence(inner string) bool {
	// Rejecting "--" also covers nested "<!--" and "--!>" inside inner; checking trailing "-" rejects "--->".
	return strings.Contains(inner, "--") || strings.HasSuffix(inner, "-")
}

func findInlineCommentClose(src string, startPos int) (int, bool) {
	pos := startPos
	for pos < len(src) {
		ln, ok := nextLine(src, pos, 0)
		if !ok {
			return 0, false
		}
		rawLine := src[ln.start:ln.contentEnd]
		if strings.TrimSpace(rawLine) == "" {
			return 0, false
		}
		pref := inspectLinePrefix(rawLine)
		if _, isFence := parseOpeningFence(pref.rest); isFence {
			return 0, false
		}
		if rel := strings.Index(rawLine, commentClose); rel >= 0 {
			return ln.start + rel, true
		}
		pos = ln.end
	}
	return 0, false
}

func summarizeTarget(s string) string {
	const maxLen = 48
	trimmed := strings.TrimSpace(s)
	if len(trimmed) <= maxLen {
		return trimmed
	}
	end := maxLen
	for end > 0 && !utf8.RuneStart(trimmed[end]) {
		end--
	}
	return trimmed[:end]
}

// parseOpeningFence checks whether a line begins a CommonMark fenced code block of at least 3 backticks or tildes.
func parseOpeningFence(stripped string) (fenceOpener, bool) {
	if len(stripped) < 3 {
		return fenceOpener{}, false
	}
	ch := stripped[0]
	if ch != '`' && ch != '~' {
		return fenceOpener{}, false
	}
	count := countLeadingByte(stripped, ch)
	if count < 3 {
		return fenceOpener{}, false
	}
	info := stripped[count:]
	// Per CommonMark spec, a backtick fence info string cannot contain backtick characters.
	if ch == '`' && strings.IndexByte(info, '`') >= 0 {
		return fenceOpener{}, false
	}
	return fenceOpener{
		char:   ch,
		length: count,
		info:   strings.TrimSpace(info),
	}, true
}

// isClosingFence checks whether a line closes an active fenced code block.
func isClosingFence(stripped string, fenceChar byte, minLen int) bool {
	if len(stripped) < minLen || stripped[0] != fenceChar {
		return false
	}
	count := countLeadingByte(stripped, fenceChar)
	if count < minLen {
		return false
	}
	return strings.TrimSpace(stripped[count:]) == ""
}

func countLeadingByte(s string, b byte) int {
	i := 0
	for i < len(s) && s[i] == b {
		i++
	}
	return i
}

func countPrecedingBackslashes(line string, idx int) int {
	count := 0
	for k := idx - 1; k >= 0 && line[k] == '\\'; k-- {
		count++
	}
	return count
}

// findClosingBacktickRun finds the index of the next backtick run of exact length targetLen starting at or after start.
func findClosingBacktickRun(line string, start, targetLen int) int {
	j := start
	n := len(line)
	for j < n {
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

// normalizeInlineCodeContent strips a single leading and trailing space if both are present and the span is not all spaces, matching CommonMark code span normalization.
func normalizeInlineCodeContent(s string) string {
	if len(s) >= 2 && s[0] == ' ' && s[len(s)-1] == ' ' && strings.Trim(s, " ") != "" {
		return s[1 : len(s)-1]
	}
	return s
}
