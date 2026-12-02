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

import "bytes"

const (
	tsModeCode tsScanMode = iota
	tsModeLineComment
	tsModeBlockComment
	tsModeSingleQuote
	tsModeDoubleQuote
	tsModeTemplate
)

type tsScanMode int

type tsScannedComment struct {
	line          int
	text          string
	braceDepth    int
	isLine        bool
	hasCodeBefore bool
}

type tsTokenScanner struct {
	src            []byte
	numLines       int
	mode           tsScanMode
	line           int
	pos            int
	braceDepth     int
	lineHasCode    bool
	commentStart   int
	commentLine    int
	commentDepth   int
	commentHasCode bool
	hasToken       []bool
	comments       []tsScannedComment
}

func classifyExecutableTSLines(src []byte, numLines int) []bool {
	sc := &tsTokenScanner{
		src:      src,
		numLines: numLines,
		mode:     tsModeCode,
		line:     1,
		hasToken: make([]bool, numLines+1),
	}
	sc.scanAll()
	return sc.hasToken
}

func scanTSComments(src []byte) []tsScannedComment {
	numLines := bytes.Count(src, []byte{'\n'}) + 1
	sc := &tsTokenScanner{
		src:      src,
		numLines: numLines,
		mode:     tsModeCode,
		line:     1,
		hasToken: make([]bool, numLines+1),
	}
	sc.scanAll()
	return sc.comments
}

func (s *tsTokenScanner) scanAll() {
	for s.pos < len(s.src) && s.line <= s.numLines {
		ch := s.src[s.pos]
		if ch == '\n' {
			s.onNewline()
			s.pos++
			continue
		}
		s.stepNonNewline(ch)
		s.pos++
	}
	if s.mode == tsModeLineComment {
		s.recordComment(s.pos, true)
	}
}

func (s *tsTokenScanner) onNewline() {
	if s.mode == tsModeLineComment {
		s.recordComment(s.pos, true)
		s.mode = tsModeCode
	} else if s.mode == tsModeSingleQuote || s.mode == tsModeDoubleQuote {
		s.mode = tsModeCode
	}
	s.lineHasCode = false
	s.line++
}

func (s *tsTokenScanner) stepNonNewline(ch byte) {
	switch s.mode {
	case tsModeLineComment:
	case tsModeBlockComment:
		if ch == '*' && s.peekNext() == '/' {
			s.recordComment(s.pos+2, false)
			s.mode = tsModeCode
			s.pos++
		}
	case tsModeSingleQuote:
		s.scanQuoteChar(ch, '\'')
	case tsModeDoubleQuote:
		s.scanQuoteChar(ch, '"')
	case tsModeTemplate:
		s.scanTemplateChar(ch)
	case tsModeCode:
		s.scanCodeChar(ch)
	}
}

func (s *tsTokenScanner) scanQuoteChar(ch byte, quote byte) {
	if ch == '\\' && s.peekNext() != '\n' {
		s.pos++
		return
	}
	if ch == quote {
		s.mode = tsModeCode
	}
}

func (s *tsTokenScanner) scanTemplateChar(ch byte) {
	if ch != ' ' && ch != '\t' && ch != '\r' {
		s.hasToken[s.line] = true
	}
	if ch == '\\' && s.peekNext() != '\n' {
		s.pos++
		return
	}
	if ch == '`' {
		s.mode = tsModeCode
	}
}

func (s *tsTokenScanner) scanCodeChar(ch byte) {
	if ch == ' ' || ch == '\t' || ch == '\r' {
		return
	}
	if ch == '/' && (s.peekNext() == '/' || s.peekNext() == '*') {
		s.startComment(s.peekNext() == '/')
		return
	}
	s.lineHasCode = true
	switch ch {
	case '\'':
		s.mode = tsModeSingleQuote
		s.hasToken[s.line] = true
	case '"':
		s.mode = tsModeDoubleQuote
		s.hasToken[s.line] = true
	case '`':
		s.mode = tsModeTemplate
		s.hasToken[s.line] = true
	case '{':
		s.braceDepth++
		s.hasToken[s.line] = true
	case '}':
		if s.braceDepth > 0 {
			s.braceDepth--
		}
	case ')', ']', ';', ',':
	default:
		s.hasToken[s.line] = true
	}
}

func (s *tsTokenScanner) startComment(isLine bool) {
	s.commentStart = s.pos
	s.commentLine = s.line
	s.commentDepth = s.braceDepth
	s.commentHasCode = s.lineHasCode
	if isLine {
		s.mode = tsModeLineComment
	} else {
		s.mode = tsModeBlockComment
	}
	s.pos++
}

func (s *tsTokenScanner) recordComment(end int, isLine bool) {
	s.comments = append(s.comments, tsScannedComment{
		line:          s.commentLine,
		text:          string(s.src[s.commentStart:end]),
		braceDepth:    s.commentDepth,
		isLine:        isLine,
		hasCodeBefore: s.commentHasCode,
	})
}

func (s *tsTokenScanner) peekNext() byte {
	if s.pos+1 < len(s.src) {
		return s.src[s.pos+1]
	}
	return 0
}
