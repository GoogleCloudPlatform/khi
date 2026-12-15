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
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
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
	RuleIDLogExistence   = "log-existence"
	globTokenCharClass   = `[A-Za-z0-9-_./:]*`
	minCompositePartLen  = 2
	minTrigramTermRunes  = 3
	minStandaloneSpanLen = 3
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
	isAnchor   bool
	grounded   bool
}

type spanCandidate struct {
	text           string
	grounded       bool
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

type candidateSampleOptions struct {
	maxPerPattern int
	exclude       *roaring.Bitmap
	seenPatterns  map[string]struct{}
	combined      *roaring.Bitmap
}

type anchorCandidateSet struct {
	term       string
	candidates *roaring.Bitmap
}

type resolvedLogText struct {
	log        *cel.LogData
	summary    string
	yaml       string
	yamlLoaded bool
}

type logTermMatcher struct {
	source     *LogSource
	serializer *khifilev6model.DirectYAMLSerializer
	termCache  map[string]bool
	yamlCache  map[uint32]string
}

type summaryScanState struct {
	remainingCount int
	anchoredBodies map[uint32]map[*spanCandidate]struct{}
}

type parallelBodyMatcher struct {
	targets         []*spanCandidate
	summaryAnchored map[uint32]map[*spanCandidate]struct{}
	candGrounded    []atomic.Bool
	partGrounded    [][]atomic.Bool
	remaining       atomic.Int32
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
func (r *LogExistenceRule) NewSession(report string) ValidationSession {
	rawSpans := md.ExtractInlineCodeSpans(report)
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
		cand := newSpanCandidate(span.Text)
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
	opts := &candidateSampleOptions{
		maxPerPattern: maxPerPattern,
		exclude:       exclude,
		seenPatterns:  make(map[string]struct{}),
		combined:      roaring.New(),
	}
	for _, cand := range s.candidates {
		if cand.grounded {
			continue
		}
		if collectCandidateLogsForSpan(trigram, cand, opts) {
			return nil, true
		}
	}
	if opts.combined.IsEmpty() {
		return nil, false
	}
	return opts.combined, false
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
	var unconstrainedCands []*spanCandidate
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
			unconstrainedCands = append(unconstrainedCands, cand)
		}
	}
	if len(unconstrainedCands) > 0 {
		return s.inspectStreamingCandidates(ctx, source, unconstrainedCands)
	}
	return nil
}

func (s *logExistenceSession) evaluateCandidateWithTrigram(matcher *logTermMatcher, cand *spanCandidate) (grounded bool, unconstrained bool) {
	if matcher.lookupTerm(cand.text) {
		return true, false
	}

	if cand.globRegexp != nil {
		globRes := matcher.lookupCompiledGlob(cand.globPattern, cand.globRegexp)
		if globRes.grounded {
			return true, false
		}
		unconstrained = globRes.unconstrained
	}

	if !cand.isComposite {
		return false, unconstrained
	}

	return evaluateCompositeWithTrigram(matcher, cand), unconstrained
}

func (s *logExistenceSession) inspectStreaming(ctx context.Context, source *LogSource) error {
	targets := make([]*spanCandidate, 0, s.unresolvedCount)
	for _, cand := range s.candidates {
		if !cand.grounded {
			targets = append(targets, cand)
		}
	}
	return s.inspectStreamingCandidates(ctx, source, targets)
}

func (s *logExistenceSession) inspectStreamingCandidates(ctx context.Context, source *LogSource, targets []*spanCandidate) error {
	// Pass 1: check log summaries without YAML serialization.
	remaining, summaryAnchored, err := s.inspectStreamingSummaries(ctx, source, targets)
	if err != nil {
		return err
	}
	if len(remaining) == 0 {
		return nil
	}
	// Pass 2: serialize each unique log body struct once across parallel workers.
	return s.inspectStreamingBodies(ctx, source, remaining, summaryAnchored)
}

func (s *logExistenceSession) inspectStreamingSummaries(
	ctx context.Context,
	source *LogSource,
	targets []*spanCandidate,
) ([]*spanCandidate, map[uint32]map[*spanCandidate]struct{}, error) {
	state := &summaryScanState{remainingCount: len(targets)}
	for i := range source.Logs {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		l := &source.Logs[i]
		if l.ID == 0 || l.SummaryStringID == 0 {
			continue
		}
		summary := source.InternPool.ResolveStringFromID(l.SummaryStringID)
		s.matchSummaryTargets(targets, summary, l.BodyStructID, state)
		if state.remainingCount == 0 {
			return nil, nil, nil
		}
	}
	remaining := make([]*spanCandidate, 0, state.remainingCount)
	for _, cand := range targets {
		if !cand.grounded {
			remaining = append(remaining, cand)
		}
	}
	return remaining, state.anchoredBodies, nil
}

func (s *logExistenceSession) matchSummaryTargets(
	targets []*spanCandidate,
	summary string,
	bodyStructID uint32,
	state *summaryScanState,
) {
	for _, cand := range targets {
		if cand.grounded {
			continue
		}
		grounded, anchorMatched := matchCandidateInSummary(cand, summary)
		if grounded {
			cand.grounded = true
			s.unresolvedCount--
			state.remainingCount--
			if state.remainingCount == 0 {
				return
			}
			continue
		}
		if anchorMatched && bodyStructID != 0 && cand.hasUngroundedShortPart() {
			state.recordAnchoredBody(bodyStructID, cand)
		}
	}
}

func (s *logExistenceSession) inspectStreamingBodies(
	ctx context.Context,
	source *LogSource,
	targets []*spanCandidate,
	summaryAnchored map[uint32]map[*spanCandidate]struct{},
) error {
	structIDs := collectUniqueBodyStructIDs(source.Logs)
	if len(structIDs) == 0 {
		return nil
	}

	matcher := newParallelBodyMatcher(targets, summaryAnchored)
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
				matcher.matchBody(structID, yamlStr)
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

func (c *spanCandidate) ungroundedMessage() string {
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

func (c *spanCandidate) hasUngroundedShortPart() bool {
	for _, part := range c.compositeParts {
		if !part.isAnchor && !part.grounded {
			return true
		}
	}
	return false
}

func (c *spanCandidate) allPartsGrounded() bool {
	for _, part := range c.compositeParts {
		if !part.grounded {
			return false
		}
	}
	return true
}

func newLogTermMatcher(source *LogSource) *logTermMatcher {
	return &logTermMatcher{
		source:     source,
		serializer: khifilev6model.NewDirectYAMLSerializer(),
		termCache:  make(map[string]bool),
		yamlCache:  make(map[uint32]string),
	}
}

func (m *logTermMatcher) lookupTerm(term string) bool {
	if cached, ok := m.termCache[term]; ok {
		return cached
	}
	candidates := m.candidateBitmap(regexp.QuoteMeta(term))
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
	m.termCache[term] = found
	return found
}

func (m *logTermMatcher) lookupCompiledGlob(pattern string, re *regexp.Regexp) trigramLookupResult {
	candidates := m.candidateBitmap(pattern)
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

func (m *logTermMatcher) candidateBitmap(pattern string) *roaring.Bitmap {
	candidates := m.source.TrigramIndex.FindCandidateLogs(pattern)
	if candidates == nil || candidates.IsEmpty() || m.source.loadedIDs == nil {
		return candidates
	}
	return roaring.And(candidates, m.source.loadedIDs)
}

func (m *logTermMatcher) groundShortCompositeParts(cand *spanCandidate) {
	anchors := make([]anchorCandidateSet, 0, len(cand.compositeParts))
	for _, part := range cand.compositeParts {
		if !part.isAnchor {
			continue
		}
		bm := m.candidateBitmap(regexp.QuoteMeta(part.searchTerm))
		if bm.IsEmpty() {
			continue
		}
		anchors = append(anchors, anchorCandidateSet{
			term:       part.searchTerm,
			candidates: bm,
		})
	}
	if len(anchors) == 0 {
		return
	}
	slices.SortFunc(anchors, func(a, b anchorCandidateSet) int {
		return cmp.Compare(a.candidates.GetCardinality(), b.candidates.GetCardinality())
	})

	for _, anchor := range anchors {
		it := anchor.candidates.Iterator()
		for it.HasNext() {
			if m.matchAnchoredShortPartsInLog(it.Next(), anchor.term, cand) {
				return
			}
		}
	}
}

func (m *logTermMatcher) matchAnchoredShortPartsInLog(logID uint32, anchorTerm string, cand *spanCandidate) bool {
	l := m.source.lookupLog(logID)
	if l == nil || l.ID == 0 {
		return false
	}
	entry := &resolvedLogText{
		log:     l,
		summary: m.resolveLogSummary(l),
	}
	if !m.logContainsTerm(entry, anchorTerm) {
		return false
	}

	allShortGrounded := true
	for i := range cand.compositeParts {
		part := &cand.compositeParts[i]
		if part.isAnchor || part.grounded {
			continue
		}
		if m.logContainsTerm(entry, part.searchTerm) {
			part.grounded = true
		} else {
			allShortGrounded = false
		}
	}
	return allShortGrounded
}

func (m *logTermMatcher) resolveLogSummary(l *cel.LogData) string {
	if l.SummaryStringID == 0 {
		return ""
	}
	return m.source.InternPool.ResolveStringFromID(l.SummaryStringID)
}

func (m *logTermMatcher) logContainsTerm(entry *resolvedLogText, term string) bool {
	if entry.summary != "" && strings.Contains(entry.summary, term) {
		return true
	}
	if !entry.yamlLoaded && entry.log.BodyStructID != 0 {
		entry.yaml, entry.yamlLoaded = m.resolveStructYAML(entry.log.BodyStructID)
	}
	return entry.yamlLoaded && strings.Contains(entry.yaml, term)
}

func (m *logTermMatcher) logMatches(logID uint32, match func(string) bool) bool {
	l := m.source.lookupLog(logID)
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

func newParallelBodyMatcher(
	targets []*spanCandidate,
	summaryAnchored map[uint32]map[*spanCandidate]struct{},
) *parallelBodyMatcher {
	partGrounded := make([][]atomic.Bool, len(targets))
	for ti, cand := range targets {
		if !cand.isComposite {
			continue
		}
		partGrounded[ti] = make([]atomic.Bool, len(cand.compositeParts))
		for pi, part := range cand.compositeParts {
			if part.grounded {
				partGrounded[ti][pi].Store(true)
			}
		}
	}
	m := &parallelBodyMatcher{
		targets:         targets,
		summaryAnchored: summaryAnchored,
		candGrounded:    make([]atomic.Bool, len(targets)),
		partGrounded:    partGrounded,
	}
	m.remaining.Store(int32(len(targets)))
	return m
}

func (m *parallelBodyMatcher) isDone() bool {
	return m.remaining.Load() == 0
}

func (m *parallelBodyMatcher) markGrounded(ti int) {
	if m.candGrounded[ti].CompareAndSwap(false, true) {
		m.remaining.Add(-1)
	}
}

func (m *parallelBodyMatcher) matchBody(structID uint32, yamlStr string) {
	for ti, cand := range m.targets {
		if m.candGrounded[ti].Load() {
			continue
		}
		m.matchTarget(ti, cand, structID, yamlStr)
		if m.isDone() {
			return
		}
	}
}

func (m *parallelBodyMatcher) matchTarget(ti int, cand *spanCandidate, structID uint32, yamlStr string) {
	if strings.Contains(yamlStr, cand.text) {
		m.markGrounded(ti)
		return
	}
	if cand.globRegexp != nil && cand.globRegexp.MatchString(yamlStr) {
		m.markGrounded(ti)
		return
	}
	if !cand.isComposite {
		return
	}
	m.matchCompositeTarget(ti, cand, structID, yamlStr)
}

func (m *parallelBodyMatcher) matchCompositeTarget(ti int, cand *spanCandidate, structID uint32, yamlStr string) {
	needsShort := m.hasUngroundedShortPart(ti, cand)
	anchorMatched := m.isSummaryAnchored(structID, cand)
	if m.matchCompositeAnchors(ti, cand, yamlStr, needsShort && !anchorMatched) {
		anchorMatched = true
	}
	if needsShort && anchorMatched {
		m.matchCompositeShorts(ti, cand, yamlStr)
	}
	if m.allPartsGrounded(ti) {
		m.markGrounded(ti)
	}
}

func (m *parallelBodyMatcher) matchCompositeAnchors(ti int, cand *spanCandidate, yamlStr string, checkGroundedAnchors bool) bool {
	anchorMatched := false
	for pi, part := range cand.compositeParts {
		if !part.isAnchor {
			continue
		}
		alreadyGrounded := m.partGrounded[ti][pi].Load()
		if alreadyGrounded && (!checkGroundedAnchors || anchorMatched) {
			continue
		}
		if strings.Contains(yamlStr, part.searchTerm) {
			anchorMatched = true
			if !alreadyGrounded {
				m.partGrounded[ti][pi].Store(true)
			}
		}
	}
	return anchorMatched
}

func (m *parallelBodyMatcher) matchCompositeShorts(ti int, cand *spanCandidate, yamlStr string) {
	for pi, part := range cand.compositeParts {
		if part.isAnchor || m.partGrounded[ti][pi].Load() {
			continue
		}
		if strings.Contains(yamlStr, part.searchTerm) {
			m.partGrounded[ti][pi].Store(true)
		}
	}
}

func (m *parallelBodyMatcher) isSummaryAnchored(structID uint32, cand *spanCandidate) bool {
	if len(m.summaryAnchored) == 0 {
		return false
	}
	_, ok := m.summaryAnchored[structID][cand]
	return ok
}

func (m *parallelBodyMatcher) hasUngroundedShortPart(ti int, cand *spanCandidate) bool {
	for pi, part := range cand.compositeParts {
		if !part.isAnchor && !m.partGrounded[ti][pi].Load() {
			return true
		}
	}
	return false
}

func (m *parallelBodyMatcher) allPartsGrounded(ti int) bool {
	for pi := range m.partGrounded[ti] {
		if !m.partGrounded[ti][pi].Load() {
			return false
		}
	}
	return true
}

func (m *parallelBodyMatcher) applyToSession(s *logExistenceSession) {
	for ti, cand := range m.targets {
		if m.candGrounded[ti].Load() {
			cand.grounded = true
			s.unresolvedCount--
			continue
		}
		if !cand.isComposite {
			continue
		}
		for pi := range cand.compositeParts {
			if m.partGrounded[ti][pi].Load() {
				cand.compositeParts[pi].grounded = true
			}
		}
	}
}

func (s *summaryScanState) recordAnchoredBody(bodyStructID uint32, cand *spanCandidate) {
	if s.anchoredBodies == nil {
		s.anchoredBodies = make(map[uint32]map[*spanCandidate]struct{})
	}
	cands, exists := s.anchoredBodies[bodyStructID]
	if !exists {
		cands = make(map[*spanCandidate]struct{})
		s.anchoredBodies[bodyStructID] = cands
	}
	cands[cand] = struct{}{}
}

func evaluateCompositeWithTrigram(matcher *logTermMatcher, cand *spanCandidate) bool {
	hasUngroundedShort := false
	for i := range cand.compositeParts {
		part := &cand.compositeParts[i]
		if part.grounded {
			continue
		}
		if !part.isAnchor {
			hasUngroundedShort = true
			continue
		}
		if matcher.lookupTerm(part.searchTerm) {
			part.grounded = true
		}
	}
	if hasUngroundedShort {
		matcher.groundShortCompositeParts(cand)
	}
	return cand.allPartsGrounded()
}

func newSpanCandidate(text string) *spanCandidate {
	cand := &spanCandidate{
		text: text,
	}
	if pattern, re, ok := compileWildcardGlob(text); ok {
		cand.globPattern = pattern
		cand.globRegexp = re
	}
	if parts, ok := parseCompositeSpanParts(text); ok {
		cand.isComposite = true
		cand.compositeParts = parts
	}
	return cand
}

func parseCompositeSpanParts(text string) ([]compositePart, bool) {
	if strings.ContainsAny(text, " \t\r\n") {
		return nil, false
	}
	switch {
	case strings.Contains(text, "/"):
		return buildCompositeParts(splitNonEmpty(text, "/"), "")
	case strings.Count(text, "=") == 1 && !strings.ContainsAny(text, "<>!~"):
		k, v, _ := strings.Cut(text, "=")
		return buildCompositeParts([]string{k, v}, "")
	case strings.Contains(text, "."):
		keys, ok := parseDottedFieldPath(text)
		if !ok {
			return nil, false
		}
		return buildCompositeParts(keys, ":")
	default:
		return nil, false
	}
}

func buildCompositeParts(raw []string, termSuffix string) ([]compositePart, bool) {
	if len(raw) < 2 {
		return nil, false
	}
	parts := make([]compositePart, len(raw))
	hasAnchor := false
	for i, p := range raw {
		if utf8.RuneCountInString(p) < minCompositePartLen {
			return nil, false
		}
		searchTerm := p + termSuffix
		isAnchor := utf8.RuneCountInString(searchTerm) >= minTrigramTermRunes
		if isAnchor {
			hasAnchor = true
		}
		parts[i] = compositePart{
			label:      p,
			searchTerm: searchTerm,
			isAnchor:   isAnchor,
		}
	}
	if !hasAnchor {
		return nil, false
	}
	return parts, true
}

func matchCandidateInSummary(cand *spanCandidate, text string) (grounded bool, anchorMatched bool) {
	if strings.Contains(text, cand.text) {
		return true, false
	}
	if cand.globRegexp != nil && cand.globRegexp.MatchString(text) {
		return true, false
	}
	if !cand.isComposite {
		return false, false
	}
	return matchCompositeInSummary(cand, text)
}

func matchCompositeInSummary(cand *spanCandidate, text string) (grounded bool, anchorMatched bool) {
	needsShort := cand.hasUngroundedShortPart()
	anchorMatched = groundCompositeAnchorsInText(cand, text, needsShort)
	if needsShort && anchorMatched {
		groundCompositeShortsInText(cand, text)
	}
	return cand.allPartsGrounded(), anchorMatched
}

func groundCompositeAnchorsInText(cand *spanCandidate, text string, checkGroundedAnchors bool) bool {
	anchorMatched := false
	for i := range cand.compositeParts {
		part := &cand.compositeParts[i]
		if !part.isAnchor {
			continue
		}
		if part.grounded && (!checkGroundedAnchors || anchorMatched) {
			continue
		}
		if strings.Contains(text, part.searchTerm) {
			anchorMatched = true
			part.grounded = true
		}
	}
	return anchorMatched
}

func groundCompositeShortsInText(cand *spanCandidate, text string) {
	for i := range cand.compositeParts {
		part := &cand.compositeParts[i]
		if part.isAnchor || part.grounded {
			continue
		}
		if strings.Contains(text, part.searchTerm) {
			part.grounded = true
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

func collectCandidateLogsForSpan(trigram *cel.TrigramIndex, cand *spanCandidate, opts *candidateSampleOptions) bool {
	collectLiteralPatternCandidates(trigram, cand.text, opts)
	if cand.globRegexp != nil && collectGlobPatternCandidates(trigram, cand.globPattern, opts) {
		return true
	}
	if !cand.isComposite {
		return false
	}
	needsShortVerification := cand.hasUngroundedShortPart()
	for _, part := range cand.compositeParts {
		if !part.isAnchor {
			continue
		}
		if part.grounded && !needsShortVerification {
			continue
		}
		collectLiteralPatternCandidates(trigram, part.searchTerm, opts)
	}
	return false
}

func collectLiteralPatternCandidates(trigram *cel.TrigramIndex, literal string, opts *candidateSampleOptions) {
	pattern := regexp.QuoteMeta(literal)
	if _, seen := opts.seenPatterns[pattern]; seen {
		return
	}
	opts.seenPatterns[pattern] = struct{}{}
	addCandidateSample(trigram.FindCandidateLogs(pattern), opts)
}

func collectGlobPatternCandidates(trigram *cel.TrigramIndex, pattern string, opts *candidateSampleOptions) bool {
	if _, seen := opts.seenPatterns[pattern]; seen {
		return false
	}
	opts.seenPatterns[pattern] = struct{}{}
	bm := trigram.FindCandidateLogs(pattern)
	if bm == nil {
		return true
	}
	addCandidateSample(bm, opts)
	return false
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
