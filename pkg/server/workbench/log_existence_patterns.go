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

package workbench

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode/utf8"

	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

const (
	globTokenCharClass  = `[A-Za-z0-9-_./:]*`
	minCompositePartLen = 2
)

var (
	keyValueSpanPattern  = regexp.MustCompile(`^([^\s=<>!~]{2,})=([^\s=<>!~]+)$`)
	slashPairSpanPattern = regexp.MustCompile(`^([^\s/]{2,})/([^\s/]{2,})$`)
)

type spanPatternRule struct {
	name    string
	rewrite func(span string) (string, bool)
}

type compiledSpanPattern struct {
	ruleName string
	pattern  string
	re       *regexp.Regexp
}

// defaultSpanPatternRules returns the ordered registry of span-to-regex rewrite rules.
// Rules are evaluated first-match-wins, so more specific notations must precede broader ones.
// Every rewritten pattern escapes literal segments with regexp.QuoteMeta and is rejected by compileSpanPattern unless it remains constrained by trigrams (at least one 3+ rune literal run).
func defaultSpanPatternRules() []spanPatternRule {
	return []spanPatternRule{
		// Expands glob tokens containing "*" (bytes in [A-Za-z0-9-_./:*]) by collapsing consecutive "*" into `[A-Za-z0-9-_./:]*` (e.g. "frontend-pod-*" -> `frontend-pod-[A-Za-z0-9-_./:]*`, "node-**" -> `node-[A-Za-z0-9-_./:]*`).
		{name: "wildcard-glob", rewrite: rewriteWildcardGlob},
		// Converts single-line key=value spans (key >= 2 runes, value >= 1 rune, excluding whitespace and `=<>!~`) into single-line `key.*value` (e.g. "app=db" -> `app.*db`, "app.kubernetes.io/name=store-web" -> `app\.kubernetes\.io/name.*store-web`). Placed before slash-pair so namespaced label keys stay intact.
		newQuotedTemplateRule("key-value", keyValueSpanPattern, `$1.*$2`),
		// Converts 2-segment "a/b" spans (each segment >= 2 non-whitespace, non-"/" runes) into order-insensitive multiline `(?s)(?:a.*b|b.*a)` (e.g. "default/my-pod" -> `(?s)(?:default.*my-pod|my-pod.*default)`), because Kubernetes YAML commonly serializes name before namespace.
		newQuotedTemplateRule("slash-pair", slashPairSpanPattern, `(?s)(?:$1.*$2|$2.*$1)`),
		// Converts 3+ segment slash-delimited spans without whitespace (each non-empty segment >= 2 runes) into ordered multiline `(?s)a.*b.*c` (e.g. "apps/v1/Deployment" -> `(?s)apps.*v1.*Deployment`).
		{name: "slash-path", rewrite: rewriteSlashPath},
		// Converts dotted YAML/JSON field paths (optional leading "$." and "[N]"/"[*]" subscripts; >= 2 identifier keys, each >= 2 ASCII chars) into ordered multiline `(?s)a:.*b:.*c:` (e.g. "$.spec.containers[0].name" -> `(?s)spec:.*containers:.*name:`).
		{name: "dotted-field-path", rewrite: rewriteDottedFieldPath},
	}
}

// newQuotedTemplateRule creates a rule that extracts capture groups with match and expands $1..$N into template after escaping each capture with regexp.QuoteMeta.
func newQuotedTemplateRule(name string, match *regexp.Regexp, template string) spanPatternRule {
	return spanPatternRule{
		name: name,
		rewrite: func(span string) (string, bool) {
			submatches := match.FindStringSubmatch(span)
			if len(submatches) == 0 {
				return "", false
			}
			return expandQuotedSubmatches(template, submatches), true
		},
	}
}

func expandQuotedSubmatches(template string, submatches []string) string {
	pairs := make([]string, 0, (len(submatches)-1)*2)
	for i := len(submatches) - 1; i >= 1; i-- {
		pairs = append(pairs, fmt.Sprintf("$%d", i), regexp.QuoteMeta(submatches[i]))
	}
	return strings.NewReplacer(pairs...).Replace(template)
}

// compileSpanPattern applies rules in order and compiles the first matching RE2 pattern that remains constrained by trigrams.
func compileSpanPattern(span string, rules []spanPatternRule) (compiledSpanPattern, bool) {
	for _, rule := range rules {
		pattern, ok := rule.rewrite(span)
		if !ok {
			continue
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return compiledSpanPattern{}, false
		}
		if !isTrigramConstrained(pattern) {
			return compiledSpanPattern{}, false
		}
		return compiledSpanPattern{
			ruleName: rule.name,
			pattern:  pattern,
			re:       re,
		}, true
	}
	return compiledSpanPattern{}, false
}

// isTrigramConstrained reports whether pattern compiles to a non-universal TrigramQuery so it never forces an unbounded full scan.
func isTrigramConstrained(pattern string) bool {
	syn, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return false
	}
	_, unconstrained := cel.RegexToTrigramQuery(syn.Simplify()).Simplify().(*cel.AllQuery)
	return !unconstrained
}

func rewriteWildcardGlob(span string) (string, bool) {
	if !isValidGlobToken(span) {
		return "", false
	}
	rawParts := strings.Split(span, "*")
	var builder strings.Builder
	for i, part := range rawParts {
		if part != "" {
			builder.WriteString(regexp.QuoteMeta(part))
		}
		if i < len(rawParts)-1 && (i == 0 || part != "") {
			builder.WriteString(globTokenCharClass)
		}
	}
	return builder.String(), true
}

func isValidGlobToken(text string) bool {
	if !strings.Contains(text, "*") {
		return false
	}
	for i := 0; i < len(text); i++ {
		if !isGlobChar(text[i]) {
			return false
		}
	}
	return true
}

func isGlobChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
		c == '-' || c == '_' || c == '.' || c == '/' || c == ':' || c == '*'
}

// rewriteSlashPath converts a 3+ segment slash-delimited path without whitespace into an ordered multiline regex.
func rewriteSlashPath(span string) (string, bool) {
	if strings.ContainsAny(span, " \t\r\n") {
		return "", false
	}
	parts := splitNonEmpty(span, "/")
	if len(parts) < 3 {
		return "", false
	}
	quoted := make([]string, len(parts))
	for i, part := range parts {
		if utf8.RuneCountInString(part) < minCompositePartLen {
			return "", false
		}
		quoted[i] = regexp.QuoteMeta(part)
	}
	return "(?s)" + strings.Join(quoted, ".*"), true
}

func rewriteDottedFieldPath(span string) (string, bool) {
	keys, ok := parseDottedFieldPath(span)
	if !ok {
		return "", false
	}
	quoted := make([]string, len(keys))
	for i, key := range keys {
		quoted[i] = regexp.QuoteMeta(key) + ":"
	}
	return "(?s)" + strings.Join(quoted, ".*"), true
}

// parseDottedFieldPath splits a dotted YAML/JSON field path (with optional leading `$.` and array subscripts like `[0]` or `[*]`) into identifier keys.
func parseDottedFieldPath(text string) ([]string, bool) {
	trimmed := strings.TrimPrefix(text, "$.")
	rawParts := strings.Split(trimmed, ".")
	if len(rawParts) < 2 {
		return nil, false
	}
	keys := make([]string, 0, len(rawParts))
	for _, seg := range rawParts {
		key, ok := stripFieldSubscripts(seg)
		if !ok || !isValidFieldKey(key) {
			return nil, false
		}
		keys = append(keys, key)
	}
	return keys, true
}

func stripFieldSubscripts(seg string) (string, bool) {
	idx := strings.IndexByte(seg, '[')
	if idx < 0 {
		return seg, true
	}
	key := seg[:idx]
	rest := seg[idx:]
	for rest != "" {
		if rest[0] != '[' {
			return "", false
		}
		closeIdx := strings.IndexByte(rest, ']')
		if closeIdx <= 1 {
			return "", false
		}
		sub := rest[1:closeIdx]
		if sub != "*" && !isASCIIDigits(sub) {
			return "", false
		}
		rest = rest[closeIdx+1:]
	}
	return key, true
}

func isValidFieldKey(key string) bool {
	if len(key) < minCompositePartLen {
		return false
	}
	first := key[0]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || first == '_') {
		return false
	}
	for i := 1; i < len(key); i++ {
		c := key[i]
		isValid := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
		if !isValid {
			return false
		}
	}
	return true
}

func isASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func splitNonEmpty(s, sep string) []string {
	raw := strings.Split(s, sep)
	parts := make([]string, 0, len(raw))
	for _, p := range raw {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}
