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
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/RoaringBitmap/roaring/v2"

	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

const (
	// RuleIDLogExistence identifies the validation rule that checks whether inline code spans exist in the inspection logs.
	RuleIDLogExistence  = "log-existence"
	globTokenCharClass  = `[A-Za-z0-9-_./:]*`
	minCompositePartLen = 2
)

var (
	_ ValidationRule    = (*LogExistenceRule)(nil)
	_ ValidationSession = (*logExistenceSession)(nil)
)

// LogExistenceRule verifies that inline code spans in a Markdown report exist in the inspection logs.
type LogExistenceRule struct{}

type compositePart struct {
	label      string
	searchTerm string
	grounded   bool
}

type spanCandidate struct {
	text           string
	grounded       bool
	outOfTimeRange bool
	altTerms       []string
	globPattern    string
	globRegexp     *regexp.Regexp
	isComposite    bool
	compositeParts []compositePart
}

type logExistenceSession struct {
	ruleID          string
	spans           []md.InlineCodeSpan
	candidates      []*spanCandidate
	byText          map[string]*spanCandidate
	unresolvedCount int
}

type trigramLookupResult struct {
	grounded      bool
	unconstrained bool
}

type logTermMatcher struct {
	source     *LogSource
	serializer *khifilev6model.DirectYAMLSerializer
	termCache  map[string]trigramLookupResult
	yamlCache  map[uint32]string
}

// NewLogExistenceRule creates a new LogExistenceRule.
func NewLogExistenceRule() *LogExistenceRule {
	return &LogExistenceRule{}
}

// ID returns the rule identifier.
func (r *LogExistenceRule) ID() string {
	return RuleIDLogExistence
}

// Description returns a short summary of the rule.
func (r *LogExistenceRule) Description() string {
	return "Inline code spans (`...`) must exist in the inspection logs."
}

// NewSession extracts inline code spans from report and prepares reusable state across one or more log sources.
func (r *LogExistenceRule) NewSession(report string, vctx ValidationContext) ValidationSession {
	spans := md.ExtractInlineCodeSpans(report)
	allowlist := newValidationAllowlist(vctx)
	candidates := make([]*spanCandidate, 0, len(spans))
	byText := make(map[string]*spanCandidate, len(spans))
	unresolvedCount := 0
	for _, span := range spans {
		if _, exists := byText[span.Text]; exists {
			continue
		}
		cand := newSpanCandidate(span.Text, allowlist, vctx.TimeRanges)
		candidates = append(candidates, cand)
		byText[span.Text] = cand
		if !cand.grounded {
			unresolvedCount++
		}
	}
	return &logExistenceSession{
		ruleID:          r.ID(),
		spans:           spans,
		candidates:      candidates,
		byText:          byText,
		unresolvedCount: unresolvedCount,
	}
}

func (s *logExistenceSession) Inspect(ctx context.Context, source *LogSource) error {
	if s.unresolvedCount == 0 {
		return nil
	}
	if source.TrigramIndex != nil {
		return s.inspectWithTrigram(ctx, source)
	}
	return s.inspectStreaming(ctx, source)
}

func (s *logExistenceSession) HasUnresolved() bool {
	return s.unresolvedCount > 0
}

func (s *logExistenceSession) CandidateLogs(trigram *cel.TrigramIndex) (*roaring.Bitmap, bool) {
	if s.unresolvedCount == 0 {
		return nil, false
	}
	combined := roaring.New()
	seenPatterns := make(map[string]struct{})
	for _, cand := range s.candidates {
		if cand.grounded {
			continue
		}
		if unionCandidateForSpan(trigram, cand, seenPatterns, combined) {
			return nil, true
		}
	}
	if combined.IsEmpty() {
		return nil, false
	}
	return combined, false
}

func (s *logExistenceSession) Finalize() []ValidationFinding {
	if s.unresolvedCount == 0 {
		return nil
	}
	var findings []ValidationFinding
	for _, span := range s.spans {
		cand := s.byText[span.Text]
		if cand.grounded {
			continue
		}
		findings = append(findings, ValidationFinding{
			RuleID:  s.ruleID,
			Line:    span.Line,
			Target:  span.Text,
			Message: cand.ungroundedMessage(),
		})
	}
	return findings
}

func (s *logExistenceSession) inspectWithTrigram(ctx context.Context, source *LogSource) error {
	matcher := newLogTermMatcher(source)
	needsStreamingFallback := false
	for _, cand := range s.candidates {
		if cand.grounded {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		grounded, unconstrained := s.evaluateCandidateWithTrigram(matcher, cand)
		if grounded {
			cand.grounded = true
			s.unresolvedCount--
			if s.unresolvedCount == 0 {
				return nil
			}
			continue
		}
		if unconstrained {
			needsStreamingFallback = true
		}
	}
	if needsStreamingFallback && s.unresolvedCount > 0 {
		return s.inspectStreaming(ctx, source)
	}
	return nil
}

func (s *logExistenceSession) evaluateCandidateWithTrigram(matcher *logTermMatcher, cand *spanCandidate) (grounded bool, unconstrained bool) {
	exactRes := matcher.lookupTerm(cand.text)
	if exactRes.grounded {
		return true, false
	}
	unconstrained = exactRes.unconstrained

	if lookupAltTerms(matcher, cand.altTerms) {
		return true, false
	}

	if cand.globRegexp != nil {
		globRes := matcher.lookupCompiledGlob(cand.globPattern, cand.globRegexp)
		if globRes.grounded {
			return true, false
		}
		unconstrained = unconstrained || globRes.unconstrained
	}

	if !cand.isComposite {
		return false, unconstrained
	}

	allGrounded, compUnconstrained := evaluateCompositePartsWithTrigram(matcher, cand.compositeParts)
	return allGrounded, unconstrained || compUnconstrained
}

func (s *logExistenceSession) inspectStreaming(ctx context.Context, source *LogSource) error {
	// Pass 1: check log summaries without YAML serialization.
	if err := s.inspectStreamingSummaries(ctx, source); err != nil {
		return err
	}
	if s.unresolvedCount == 0 {
		return nil
	}
	// Pass 2: serialize each unique log body struct once using a single reused buffer.
	return s.inspectStreamingBodies(ctx, source)
}

func (s *logExistenceSession) inspectStreamingSummaries(ctx context.Context, source *LogSource) error {
	for i := range source.Logs {
		if err := ctx.Err(); err != nil {
			return err
		}
		l := &source.Logs[i]
		if l.ID == 0 || l.SummaryStringID == 0 {
			continue
		}
		s.matchText(source.InternPool.ResolveStringFromID(l.SummaryStringID))
		if s.unresolvedCount == 0 {
			return nil
		}
	}
	return nil
}

func (s *logExistenceSession) inspectStreamingBodies(ctx context.Context, source *LogSource) error {
	seenStructs := make(map[uint32]struct{})
	serializer := khifilev6model.NewDirectYAMLSerializer()
	for i := range source.Logs {
		if err := ctx.Err(); err != nil {
			return err
		}
		l := &source.Logs[i]
		if l.ID == 0 || l.BodyStructID == 0 {
			continue
		}
		if _, seen := seenStructs[l.BodyStructID]; seen {
			continue
		}
		seenStructs[l.BodyStructID] = struct{}{}
		yamlStr, err := serializer.SerializeFlatStruct(l.BodyStructID, source.InternPool)
		if err != nil {
			continue
		}
		s.matchText(yamlStr)
		if s.unresolvedCount == 0 {
			return nil
		}
	}
	return nil
}

func (s *logExistenceSession) matchText(text string) {
	for _, cand := range s.candidates {
		if cand.grounded {
			continue
		}
		if matchCandidateInText(cand, text) {
			cand.grounded = true
			s.unresolvedCount--
			if s.unresolvedCount == 0 {
				return
			}
		}
	}
}

func (c *spanCandidate) ungroundedMessage() string {
	if c.outOfTimeRange {
		return "Not found in inspection logs and outside the checked inspection time range."
	}
	if !c.isComposite {
		return "Not found in inspection logs."
	}
	var missing []string
	for _, p := range c.compositeParts {
		if !p.grounded {
			missing = append(missing, p.label)
		}
	}
	return formatCompositeMissingMessage(missing)
}

func newLogTermMatcher(source *LogSource) *logTermMatcher {
	return &logTermMatcher{
		source:     source,
		serializer: khifilev6model.NewDirectYAMLSerializer(),
		termCache:  make(map[string]trigramLookupResult),
		yamlCache:  make(map[uint32]string),
	}
}

func (m *logTermMatcher) lookupTerm(term string) trigramLookupResult {
	if cached, ok := m.termCache[term]; ok {
		return cached
	}
	candidates := m.source.TrigramIndex.FindCandidateLogs(regexp.QuoteMeta(term))
	if candidates == nil {
		res := trigramLookupResult{unconstrained: true}
		m.termCache[term] = res
		return res
	}
	found := false
	it := candidates.Iterator()
	for it.HasNext() {
		if m.logMatches(it.Next(), func(text string) bool {
			return strings.Contains(text, term)
		}) {
			found = true
			break
		}
	}
	res := trigramLookupResult{grounded: found}
	m.termCache[term] = res
	return res
}

func (m *logTermMatcher) lookupCompiledGlob(pattern string, re *regexp.Regexp) trigramLookupResult {
	candidates := m.source.TrigramIndex.FindCandidateLogs(pattern)
	if candidates == nil {
		return trigramLookupResult{unconstrained: true}
	}
	it := candidates.Iterator()
	for it.HasNext() {
		if m.logMatches(it.Next(), re.MatchString) {
			return trigramLookupResult{grounded: true}
		}
	}
	return trigramLookupResult{}
}

func (m *logTermMatcher) logMatches(logID uint32, match func(string) bool) bool {
	l := lookupLogByID(m.source.Logs, logID)
	if l == nil || l.ID == 0 {
		return false
	}
	if l.SummaryStringID != 0 {
		if match(m.source.InternPool.ResolveStringFromID(l.SummaryStringID)) {
			return true
		}
	}
	if l.BodyStructID != 0 {
		if yamlStr, ok := m.resolveStructYAML(l.BodyStructID); ok && match(yamlStr) {
			return true
		}
	}
	return false
}

func (m *logTermMatcher) resolveStructYAML(structID uint32) (string, bool) {
	if cached, ok := m.yamlCache[structID]; ok {
		return cached, cached != ""
	}
	yamlStr, err := m.serializer.SerializeFlatStruct(structID, m.source.InternPool)
	if err != nil {
		m.yamlCache[structID] = ""
		return "", false
	}
	m.yamlCache[structID] = yamlStr
	return yamlStr, true
}

func lookupAltTerms(matcher *logTermMatcher, altTerms []string) bool {
	for _, alt := range altTerms {
		if matcher.lookupTerm(alt).grounded {
			return true
		}
	}
	return false
}

func evaluateCompositePartsWithTrigram(matcher *logTermMatcher, parts []compositePart) (allGrounded bool, unconstrained bool) {
	allGrounded = true
	for i := range parts {
		if parts[i].grounded {
			continue
		}
		partRes := matcher.lookupTerm(parts[i].searchTerm)
		if partRes.grounded {
			parts[i].grounded = true
			continue
		}
		allGrounded = false
		unconstrained = unconstrained || partRes.unconstrained
	}
	return allGrounded, unconstrained
}

func newSpanCandidate(text string, allowlist *validationAllowlist, timeRanges []TimeRange) *spanCandidate {
	cand := &spanCandidate{
		text: text,
	}
	if allowlist.allows(text) {
		cand.grounded = true
		return cand
	}
	if applyTimeSpan(cand, timeRanges) {
		return cand
	}
	if pattern, re, ok := compileWildcardGlob(text); ok {
		cand.globPattern = pattern
		cand.globRegexp = re
	}
	if key, val, ok := parseYAMLKeyValue(text); ok {
		if utf8.RuneCountInString(val) < minCompositePartLen {
			cand.altTerms = buildShortYAMLKeyValueAlts(text, key, val)
			return cand
		}
		cand.isComposite = true
		cand.compositeParts = []compositePart{
			{
				label:      key,
				searchTerm: key + ":",
			},
			{
				label:      val,
				searchTerm: val,
			},
		}
		return cand
	}
	if parts, ok := parseCompositeSpanParts(text); ok {
		cand.isComposite = true
		cand.compositeParts = parts
	}
	return cand
}

func applyTimeSpan(cand *spanCandidate, timeRanges []TimeRange) bool {
	if ts, ok := parseTimestamp(cand.text); ok {
		if len(timeRanges) == 0 {
			return false
		}
		if inAnyTimeRange(ts, timeRanges) {
			cand.grounded = true
		} else {
			cand.outOfTimeRange = true
		}
		return true
	}
	leftTS, rightTS, ok := parseTimeRange(cand.text)
	if !ok {
		return false
	}
	if len(timeRanges) == 0 {
		return true
	}
	if leftTS.isFull && rightTS.isFull && rightTS.full.Before(leftTS.full) {
		cand.outOfTimeRange = true
		return true
	}
	if inAnyTimeRange(leftTS, timeRanges) && inAnyTimeRange(rightTS, timeRanges) {
		cand.grounded = true
	} else {
		cand.outOfTimeRange = true
	}
	return true
}

func buildShortYAMLKeyValueAlts(text, key, val string) []string {
	forms := []string{
		key + ": " + val,
		key + `: "` + val + `"`,
		key + ": '" + val + "'",
		key + "=" + val,
	}
	alts := make([]string, 0, len(forms))
	for _, form := range forms {
		if form != text {
			alts = append(alts, form)
		}
	}
	return alts
}

func parseYAMLKeyValue(text string) (string, string, bool) {
	if strings.Count(text, ": ") != 1 {
		return "", "", false
	}
	key, rawVal, _ := strings.Cut(text, ": ")
	if !isValidFieldKey(key) {
		return "", "", false
	}
	val, _ := unwrapMatchingQuotes(rawVal)
	if val == "" || strings.ContainsAny(val, " \t\r\n") {
		return "", "", false
	}
	return key, val, true
}

func parseCompositeSpanParts(text string) ([]compositePart, bool) {
	if strings.ContainsAny(text, " \t\r\n") {
		return nil, false
	}
	if strings.Contains(text, "/") {
		return buildCompositeParts(splitNonEmpty(text, "/"), "")
	}
	if strings.Count(text, "=") == 1 && !strings.ContainsAny(text, "<>!~") {
		k, v, _ := strings.Cut(text, "=")
		return buildCompositeParts([]string{k, v}, "")
	}
	if left, right, ok := splitSingleRange(text); ok {
		return buildCompositeParts([]string{left, right}, "")
	}
	if keys, ok := parseDottedFieldPath(text); ok {
		return buildCompositeParts(keys, ":")
	}
	return nil, false
}

func buildCompositeParts(raw []string, termSuffix string) ([]compositePart, bool) {
	if len(raw) < 2 {
		return nil, false
	}
	parts := make([]compositePart, len(raw))
	for i, p := range raw {
		if utf8.RuneCountInString(p) < minCompositePartLen {
			return nil, false
		}
		parts[i] = compositePart{
			label:      p,
			searchTerm: p + termSuffix,
		}
	}
	return parts, true
}

func matchCandidateInText(cand *spanCandidate, text string) bool {
	if strings.Contains(text, cand.text) {
		return true
	}
	for _, alt := range cand.altTerms {
		if strings.Contains(text, alt) {
			return true
		}
	}
	if cand.globRegexp != nil && cand.globRegexp.MatchString(text) {
		return true
	}
	if !cand.isComposite {
		return false
	}
	allGrounded := true
	for i := range cand.compositeParts {
		if cand.compositeParts[i].grounded {
			continue
		}
		if strings.Contains(text, cand.compositeParts[i].searchTerm) {
			cand.compositeParts[i].grounded = true
		} else {
			allGrounded = false
		}
	}
	return allGrounded
}

func unionCandidateForSpan(
	trigram *cel.TrigramIndex,
	cand *spanCandidate,
	seenPatterns map[string]struct{},
	combined *roaring.Bitmap,
) bool {
	if unionPatternCandidates(trigram, regexp.QuoteMeta(cand.text), seenPatterns, combined) {
		return true
	}
	for _, alt := range cand.altTerms {
		// Every short YAML key: value alternate form has length >= 4 (len(key) >= 2), so trigrams always constrain it.
		unionPatternCandidates(trigram, regexp.QuoteMeta(alt), seenPatterns, combined)
	}
	if cand.globRegexp != nil && unionPatternCandidates(trigram, cand.globPattern, seenPatterns, combined) {
		return true
	}
	if !cand.isComposite {
		return false
	}
	for _, part := range cand.compositeParts {
		if part.grounded {
			continue
		}
		if unionPatternCandidates(trigram, regexp.QuoteMeta(part.searchTerm), seenPatterns, combined) {
			return true
		}
	}
	return false
}

func unionPatternCandidates(
	trigram *cel.TrigramIndex,
	pattern string,
	seenPatterns map[string]struct{},
	combined *roaring.Bitmap,
) bool {
	if _, seen := seenPatterns[pattern]; seen {
		return false
	}
	seenPatterns[pattern] = struct{}{}
	bm := trigram.FindCandidateLogs(pattern)
	if bm == nil {
		return true
	}
	if !bm.IsEmpty() {
		combined.Or(bm)
	}
	return false
}

func compileWildcardGlob(text string) (string, *regexp.Regexp, bool) {
	if !isValidGlobToken(text) {
		return "", nil, false
	}
	pattern, ok := buildWildcardGlobPattern(text)
	if !ok {
		return "", nil, false
	}
	return pattern, regexp.MustCompile(pattern), true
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

func buildWildcardGlobPattern(text string) (string, bool) {
	rawParts := strings.Split(text, "*")
	hasMinLiteral := false
	var patternBuilder strings.Builder
	for i, part := range rawParts {
		if part != "" {
			if len(part) >= minCompositePartLen {
				hasMinLiteral = true
			}
			patternBuilder.WriteString(regexp.QuoteMeta(part))
		}
		if i < len(rawParts)-1 && (i == 0 || part != "") {
			patternBuilder.WriteString(globTokenCharClass)
		}
	}
	if !hasMinLiteral {
		return "", false
	}
	return patternBuilder.String(), true
}

func isGlobChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
		c == '-' || c == '_' || c == '.' || c == '/' || c == ':' || c == '*'
}

// parseDottedFieldPath splits a dotted YAML/JSON field path (with optional leading `$.` and array subscripts like `[0]` or `[*]`)
// into individual identifier keys for log-grounded YAML key verification.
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

func formatCompositeMissingMessage(missing []string) string {
	if len(missing) == 1 {
		return fmt.Sprintf("Not found in inspection logs (unmatched component: `%s`).", missing[0])
	}
	quoted := make([]string, len(missing))
	for i, item := range missing {
		quoted[i] = "`" + item + "`"
	}
	return fmt.Sprintf("Not found in inspection logs (unmatched components: %s).", strings.Join(quoted, ", "))
}
