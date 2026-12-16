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

// Code encloses s in markdown backticks, handling embedded backticks per CommonMark.
func Code(s string) string {
	if !strings.Contains(s, "`") {
		return "`" + s + "`"
	}
	delim := strings.Repeat("`", maxBacktickRun(s)+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		return delim + " " + s + " " + delim
	}
	return delim + s + delim
}

// InlineText replaces line breaks with single spaces so untrusted text stays on one Markdown line.
func InlineText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.ReplaceAll(s, "\n", " ")
}

// EscapeHTMLCommentOpen neutralizes HTML comment openings in plain non-code Markdown text so untrusted strings cannot inject directives.
func EscapeHTMLCommentOpen(s string) string {
	return strings.ReplaceAll(s, "<!--", "&lt;!--")
}

// Cell escapes pipes and converts newlines to spaces for markdown table cells.
func Cell(s string) string {
	return InlineText(strings.ReplaceAll(s, "|", `\|`))
}

// Fence wraps body in a markdown fenced code block with the given sanitized language.
func Fence(lang, body string) string {
	fence := strings.Repeat("`", max(3, maxBacktickRun(body)+1))
	trimmedBody := strings.TrimSuffix(strings.TrimSuffix(body, "\n"), "\r")
	return fence + sanitizeFenceLang(lang) + "\n" + trimmedBody + "\n" + fence
}

func maxBacktickRun(s string) int {
	maxRun := 0
	currentRun := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			currentRun++
			if currentRun > maxRun {
				maxRun = currentRun
			}
			continue
		}
		currentRun = 0
	}
	return maxRun
}

func sanitizeFenceLang(lang string) string {
	var b strings.Builder
	b.Grow(len(lang))
	for i := 0; i < len(lang); i++ {
		ch := lang[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '+' || ch == '-' {
			b.WriteByte(ch)
		}
	}
	return b.String()
}
