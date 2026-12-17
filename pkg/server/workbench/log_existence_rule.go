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
	"regexp"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/RoaringBitmap/roaring/v2"

	"github.com/GoogleCloudPlatform/khi/pkg/common/worker"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

const (
	// RuleIDLogExistence identifies the validation rule that checks whether inline code spans exist in the inspection logs.
	RuleIDLogExistence     = "log-existence"
	minStandaloneSpanLen   = 3
	notFoundFindingMessage = "Not found in inspection logs."
)

var (
	_ ValidationRule    = (*LogExistenceRule)(nil)
	_ ValidationSession = (*logExistenceSession)(nil)
)

// LogExistenceRule verifies that inline code spans in a Markdown report exist in the inspection logs.
type LogExistenceRule struct {
	rules    []spanPatternRule
	spans    []md.InlineCodeSpan
	hasSpans bool
}

// LogTermMatcher checks whether literal strings or regex patterns occur in a trigram-indexed LogSource while caching serialized YAML bodies.
type LogTermMatcher struct {
	source     *LogSource
	serializer *khifilev6model.DirectYAMLSerializer
	yamlCache  map[uint32]string
}

type spanCandidate struct {
	text     string
	grounded bool
	pattern  string
	re       *regexp.Regexp
}

type logExistenceSession struct {
	ruleID          string
	spans           []md.InlineCodeSpan
	candidates      []*spanCandidate
	byText          map[string]*spanCandidate
	unresolvedCount int
}

type candidateSampleOptions struct {
	maxPerPattern int
	exclude       *roaring.Bitmap
	seenPatterns  map[string]struct{}
	combined      *roaring.Bitmap
}

type parallelBodyMatcher struct {
	targets      []*spanCandidate
	candGrounded []atomic.Bool
	remaining    atomic.Int32
}

// NewLogExistenceRule creates a LogExistenceRule configured with the default span pattern rewrite rules.
func NewLogExistenceRule() *LogExistenceRule {
	return &LogExistenceRule{
		rules: defaultSpanPatternRules(),
	}
}

// NewLogExistenceRuleForSpans creates a LogExistenceRule that evaluates pre-scanned spans instead of re-scanning report text.
func NewLogExistenceRuleForSpans(spans []md.InlineCodeSpan) *LogExistenceRule {
	return &LogExistenceRule{
		rules:    defaultSpanPatternRules(),
		spans:    spans,
		hasSpans: true,
	}
}

// NewLogTermMatcher creates a LogTermMatcher for source. Callers must ensure source.TrigramIndex is non-nil before calling match methods.
func NewLogTermMatcher(source *LogSource) *LogTermMatcher {
	return &LogTermMatcher{
		source:     source,
		serializer: khifilev6model.NewDirectYAMLSerializer(),
		yamlCache:  make(map[uint32]string),
	}
}

// SamplePatternCandidates collects candidate 1-based log IDs matching any deduplicated regex pattern in trigram,
// capping each pattern to maxPerPattern IDs when maxPerPattern > 0 and skipping IDs in exclude.
// Returns nil when no candidate log IDs match.
func SamplePatternCandidates(trigram *cel.TrigramIndex, patterns []string, maxPerPattern int, exclude *roaring.Bitmap) *roaring.Bitmap {
	opts := &candidateSampleOptions{
		maxPerPattern: maxPerPattern,
		exclude:       exclude,
		seenPatterns:  make(map[string]struct{}, len(patterns)),
		combined:      roaring.New(),
	}
	for _, pattern := range patterns {
		collectPatternCandidates(trigram, pattern, opts)
	}
	if opts.combined.IsEmpty() {
		return nil
	}
	return opts.combined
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
func (r *LogExistenceRule) NewSession(report string) ValidationSession {
	rawSpans := r.spans
	if !r.hasSpans {
		rawSpans = md.Scan(report).InlineCodeSpans
	}
	spans := make([]md.InlineCodeSpan, 0, len(rawSpans))
	candidates := make([]*spanCandidate, 0, len(rawSpans))
	byText := make(map[string]*spanCandidate, len(rawSpans))
	for _, span := range rawSpans {
		if utf8.RuneCountInString(span.Text) < minStandaloneSpanLen {
			continue
		}
		spans = append(spans, span)
		if _, exists := byText[span.Text]; exists {
			continue
		}
		cand := newSpanCandidate(span.Text, r.rules)
		candidates = append(candidates, cand)
		byText[span.Text] = cand
	}
	return &logExistenceSession{
		ruleID:          r.ID(),
		spans:           spans,
		candidates:      candidates,
		byText:          byText,
		unresolvedCount: len(candidates),
	}
}

// MatchesLiteral reports whether any candidate log in the source contains text as a substring in its summary or YAML body.
func (m *LogTermMatcher) MatchesLiteral(text string) bool {
	return m.MatchesPattern(regexp.QuoteMeta(text), func(candidate string) bool {
		return strings.Contains(candidate, text)
	})
}

// MatchesPattern reports whether any trigram candidate log matching pattern satisfies match on its summary or YAML body.
func (m *LogTermMatcher) MatchesPattern(pattern string, match func(string) bool) bool {
	candidates := m.candidateBitmap(pattern)
	it := candidates.Iterator()
	for it.HasNext() {
		if m.logMatches(it.Next(), match) {
			return true
		}
	}
	return false
}

func (m *LogTermMatcher) matchesCandidate(cand *spanCandidate) bool {
	if m.MatchesLiteral(cand.text) {
		return true
	}
	return cand.re != nil && m.MatchesPattern(cand.pattern, cand.re.MatchString)
}

func (m *LogTermMatcher) candidateBitmap(pattern string) *roaring.Bitmap {
	candidates := m.source.TrigramIndex.FindCandidateLogs(pattern)
	if candidates.IsEmpty() || m.source.loadedIDs == nil {
		return candidates
	}
	return roaring.And(candidates, m.source.loadedIDs)
}

func (m *LogTermMatcher) logMatches(logID uint32, match func(string) bool) bool {
	l := m.source.LookupLog(logID)
	if l == nil || l.ID == 0 {
		return false
	}
	if l.SummaryStringID != 0 && match(m.source.InternPool.ResolveStringFromID(l.SummaryStringID)) {
		return true
	}
	if l.BodyStructID != 0 {
		if yamlStr, ok := m.resolveStructYAML(l.BodyStructID); ok && match(yamlStr) {
			return true
		}
	}
	return false
}

func (m *LogTermMatcher) resolveStructYAML(structID uint32) (string, bool) {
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

func (s *logExistenceSession) CandidateLogs(trigram *cel.TrigramIndex, maxPerPattern int, exclude *roaring.Bitmap) (*roaring.Bitmap, bool) {
	if s.unresolvedCount == 0 {
		return nil, false
	}
	patterns := make([]string, 0, s.unresolvedCount*2)
	for _, cand := range s.candidates {
		if cand.grounded {
			continue
		}
		patterns = append(patterns, regexp.QuoteMeta(cand.text))
		if cand.re != nil {
			patterns = append(patterns, cand.pattern)
		}
	}
	return SamplePatternCandidates(trigram, patterns, maxPerPattern, exclude), false
}

func (s *logExistenceSession) Finalize() []ValidationFinding {
	if s.unresolvedCount == 0 {
		return nil
	}
	var findings []ValidationFinding
	for _, span := range s.spans {
		if s.byText[span.Text].grounded {
			continue
		}
		findings = append(findings, ValidationFinding{
			RuleID:  s.ruleID,
			Line:    span.Line,
			Target:  span.Text,
			Message: notFoundFindingMessage,
		})
	}
	return findings
}

func (s *logExistenceSession) inspectWithTrigram(ctx context.Context, source *LogSource) error {
	matcher := NewLogTermMatcher(source)
	for _, cand := range s.candidates {
		if cand.grounded {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if matcher.matchesCandidate(cand) {
			cand.grounded = true
			s.unresolvedCount--
			if s.unresolvedCount == 0 {
				return nil
			}
		}
	}
	return nil
}

func (s *logExistenceSession) inspectStreaming(ctx context.Context, source *LogSource) error {
	// Pass 1: check log summaries without YAML serialization.
	if err := s.inspectStreamingSummaries(ctx, source); err != nil {
		return err
	}
	if s.unresolvedCount == 0 {
		return nil
	}
	// Pass 2: serialize each unique log body struct once across parallel workers.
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
		summary := source.InternPool.ResolveStringFromID(l.SummaryStringID)
		s.matchSummary(summary)
		if s.unresolvedCount == 0 {
			return nil
		}
	}
	return nil
}

func (s *logExistenceSession) matchSummary(summary string) {
	for _, cand := range s.candidates {
		if cand.grounded {
			continue
		}
		if cand.matchesText(summary) {
			cand.grounded = true
			s.unresolvedCount--
			if s.unresolvedCount == 0 {
				return
			}
		}
	}
}

func (s *logExistenceSession) inspectStreamingBodies(ctx context.Context, source *LogSource) error {
	structIDs := collectUniqueBodyStructIDs(source.Logs)
	if len(structIDs) == 0 {
		return nil
	}

	targets := make([]*spanCandidate, 0, s.unresolvedCount)
	for _, cand := range s.candidates {
		if !cand.grounded {
			targets = append(targets, cand)
		}
	}

	matcher := newParallelBodyMatcher(targets)
	_, err := worker.ParallelChunkMap(
		ctx,
		structIDs,
		func(workerCtx context.Context, _ int, chunk []uint32, _ func(int)) (struct{}, error) {
			serializer := khifilev6model.NewDirectYAMLSerializer()
			for _, structID := range chunk {
				if matcher.isDone() {
					return struct{}{}, nil
				}
				if err := workerCtx.Err(); err != nil {
					return struct{}{}, err
				}
				yamlStr, err := serializer.SerializeFlatStruct(structID, source.InternPool)
				if err != nil {
					continue
				}
				matcher.matchBody(yamlStr)
			}
			return struct{}{}, nil
		},
		nil,
		worker.ProgressOptions{},
	)
	if err != nil {
		return err
	}

	matcher.applyToSession(s)
	return nil
}

func (c *spanCandidate) matchesText(text string) bool {
	if strings.Contains(text, c.text) {
		return true
	}
	return c.re != nil && c.re.MatchString(text)
}

func newSpanCandidate(text string, rules []spanPatternRule) *spanCandidate {
	cand := &spanCandidate{text: text}
	if compiled, ok := compileSpanPattern(text, rules); ok {
		cand.pattern = compiled.pattern
		cand.re = compiled.re
	}
	return cand
}

func newParallelBodyMatcher(targets []*spanCandidate) *parallelBodyMatcher {
	m := &parallelBodyMatcher{
		targets:      targets,
		candGrounded: make([]atomic.Bool, len(targets)),
	}
	m.remaining.Store(int32(len(targets)))
	return m
}

func (m *parallelBodyMatcher) isDone() bool {
	return m.remaining.Load() == 0
}

func (m *parallelBodyMatcher) matchBody(yamlStr string) {
	for ti, cand := range m.targets {
		if m.candGrounded[ti].Load() {
			continue
		}
		if cand.matchesText(yamlStr) {
			if m.candGrounded[ti].CompareAndSwap(false, true) {
				m.remaining.Add(-1)
			}
			if m.isDone() {
				return
			}
		}
	}
}

func (m *parallelBodyMatcher) applyToSession(s *logExistenceSession) {
	for ti, cand := range m.targets {
		if m.candGrounded[ti].Load() {
			cand.grounded = true
			s.unresolvedCount--
		}
	}
}

func collectUniqueBodyStructIDs(logs []cel.LogData) []uint32 {
	seenStructs := make(map[uint32]struct{})
	structIDs := make([]uint32, 0)
	for i := range logs {
		l := &logs[i]
		if l.ID == 0 || l.BodyStructID == 0 {
			continue
		}
		if _, seen := seenStructs[l.BodyStructID]; seen {
			continue
		}
		seenStructs[l.BodyStructID] = struct{}{}
		structIDs = append(structIDs, l.BodyStructID)
	}
	return structIDs
}

func collectPatternCandidates(trigram *cel.TrigramIndex, pattern string, opts *candidateSampleOptions) {
	if _, seen := opts.seenPatterns[pattern]; seen {
		return
	}
	opts.seenPatterns[pattern] = struct{}{}
	addCandidateSample(trigram.FindCandidateLogs(pattern), opts)
}

func addCandidateSample(bm *roaring.Bitmap, opts *candidateSampleOptions) {
	if bm.IsEmpty() {
		return
	}
	if opts.maxPerPattern <= 0 {
		if opts.exclude == nil || opts.exclude.IsEmpty() {
			opts.combined.Or(bm)
		} else {
			opts.combined.Or(roaring.AndNot(bm, opts.exclude))
		}
		return
	}
	it := bm.Iterator()
	added := 0
	for it.HasNext() && added < opts.maxPerPattern {
		logID := it.Next()
		if opts.exclude != nil && opts.exclude.Contains(logID) {
			continue
		}
		opts.combined.Add(logID)
		added++
	}
}
