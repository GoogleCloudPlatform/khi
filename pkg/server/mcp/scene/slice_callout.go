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

package scene

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxCalloutPreviewLines = 6
	maxCalloutCandidates   = 8
)

var validExcerptCalloutSides = []ExcerptCalloutSide{
	ExcerptCalloutSideAdded,
	ExcerptCalloutSideDeleted,
	ExcerptCalloutSideContext,
}

// InvalidExcerptCalloutError reports an invalid callout configuration or overlapping resolved spans on the same line.
type InvalidExcerptCalloutError struct {
	// CalloutIndex is the 0-based index of the invalid callout.
	CalloutIndex int
	// Reason describes why the callout configuration is invalid.
	Reason string
}

// ExcerptCalloutCandidate identifies a rendered excerpt line matching a callout selector for error diagnostics.
type ExcerptCalloutCandidate struct {
	// LineIndex is the 0-based index of the matching rendered line.
	LineIndex int
	// Kind is the rendered line classification.
	Kind ExcerptLineKind
	// OldLineNum is the 1-based line number in the previous revision, when applicable.
	OldLineNum int
	// NewLineNum is the 1-based line number in the target revision or log body, when applicable.
	NewLineNum int
	// Text is the verbatim rendered line text.
	Text string
}

// ExcerptCalloutNotFoundError reports that a callout matched zero rendered spans or requested an out-of-range occurrence.
type ExcerptCalloutNotFoundError struct {
	// CalloutIndex is the 0-based index of the callout that failed to resolve.
	CalloutIndex int
	// Path is the optional JSONPath selector configured on the callout.
	Path string
	// Text is the optional literal substring configured on the callout.
	Text string
	// Side is the optional diff side filter configured on the callout.
	Side ExcerptCalloutSide
	// Occurrence is the requested 1-based occurrence, or 0 when unset.
	Occurrence int
	// MatchCount is the number of matching spans found inside the rendered excerpt.
	MatchCount int
	// Candidates lists matching rendered lines when MatchCount is non-zero.
	Candidates []ExcerptCalloutCandidate
	// Preview holds a compact preview of rendered excerpt lines when MatchCount is zero.
	Preview string
}

// AmbiguousExcerptCalloutError reports that a callout without occurrence matched more than one rendered span.
type AmbiguousExcerptCalloutError struct {
	// CalloutIndex is the 0-based index of the ambiguous callout.
	CalloutIndex int
	// Path is the optional JSONPath selector configured on the callout.
	Path string
	// Text is the optional literal substring configured on the callout.
	Text string
	// Side is the optional diff side filter configured on the callout.
	Side ExcerptCalloutSide
	// Candidates lists up to maxCalloutCandidates matching rendered lines.
	Candidates []ExcerptCalloutCandidate
	// MatchCount is the total number of matching spans found inside the rendered excerpt.
	MatchCount int
	// IsDiff reports whether the target excerpt is a unified diff card.
	IsDiff bool
}

type compiledExcerptCallout struct {
	index      int
	path       *compiledJSONPath
	rawPath    string
	text       string
	side       ExcerptCalloutSide
	occurrence int
	label      string
	paletteID  string
}

type calloutMatch struct {
	lineIndex int
	span      byteSpan
}

type assignedCalloutSpan struct {
	calloutIndex int
	id           string
	lineIndex    int
	span         byteSpan
}

type calloutPathScope struct {
	oldRanges     []lineInterval
	newRanges     []lineInterval
	oldHighlights map[int]bool
	newHighlights map[int]bool
}

type calloutResolverContext struct {
	isDiff      bool
	resolvePath func(path compiledJSONPath) (calloutPathScope, error)
}

type calloutLineMatcher struct {
	callout   compiledExcerptCallout
	pathScope calloutPathScope
	isDiff    bool
}

// Error formats the invalid excerpt callout error message.
func (e *InvalidExcerptCalloutError) Error() string {
	return fmt.Sprintf("invalid excerpt callout %d: %s", e.CalloutIndex, e.Reason)
}

// Error formats the missing excerpt callout error message.
func (e *ExcerptCalloutNotFoundError) Error() string {
	if e.Occurrence > 0 && e.MatchCount > 0 {
		return fmt.Sprintf("excerpt callout %d requested occurrence %d, but only %d matches were found", e.CalloutIndex, e.Occurrence, e.MatchCount)
	}
	return fmt.Sprintf("excerpt callout %d matched no spans in rendered excerpt", e.CalloutIndex)
}

// Error formats the ambiguous excerpt callout error message.
func (e *AmbiguousExcerptCalloutError) Error() string {
	return fmt.Sprintf("excerpt callout %d matched %d spans; specify a narrower selector or occurrence", e.CalloutIndex, e.MatchCount)
}

func (m calloutLineMatcher) acceptsLine(line ExcerptLine) bool {
	if line.Kind == ExcerptLineKindOmitted {
		return false
	}
	if m.callout.path != nil && line.Kind == ExcerptLineKindSummary {
		return false
	}
	if m.isDiff && m.callout.side != "" && line.Kind != ExcerptLineKind(m.callout.side) {
		return false
	}
	return true
}

func (m calloutLineMatcher) appendMatches(matches []calloutMatch, lineIdx int, line ExcerptLine) []calloutMatch {
	if m.callout.path != nil && m.callout.text == "" {
		if !lineMatchesCalloutHighlight(line, m.pathScope, m.isDiff) {
			return matches
		}
		hlLine, span := trimmedContentSpanOnLine([]string{line.Text}, 1)
		if hlLine != 0 && span.end > span.start {
			matches = append(matches, calloutMatch{lineIndex: lineIdx, span: span})
		}
		return matches
	}
	if m.callout.path != nil && !lineInCalloutPathScope(line, m.pathScope, m.isDiff) {
		return matches
	}
	for _, span := range findLiteralSpans(line.Text, m.callout.text) {
		matches = append(matches, calloutMatch{lineIndex: lineIdx, span: span})
	}
	return matches
}

func compileDiffCallouts(callouts []DiffExcerptCallout) ([]compiledExcerptCallout, error) {
	if len(callouts) == 0 {
		return nil, nil
	}
	out := make([]compiledExcerptCallout, len(callouts))
	for i, c := range callouts {
		compiled, err := compileCalloutEntry(i, c)
		if err != nil {
			return nil, err
		}
		out[i] = compiled
	}
	return out, nil
}

func compileExcerptCallouts(callouts []ExcerptCallout) ([]compiledExcerptCallout, error) {
	if len(callouts) == 0 {
		return nil, nil
	}
	out := make([]compiledExcerptCallout, len(callouts))
	for i, c := range callouts {
		compiled, err := compileCalloutEntry(i, DiffExcerptCallout{
			Path:       c.Path,
			Text:       c.Text,
			Occurrence: c.Occurrence,
			Label:      c.Label,
			PaletteID:  c.PaletteID,
		})
		if err != nil {
			return nil, err
		}
		out[i] = compiled
	}
	return out, nil
}

func compileCalloutEntry(index int, c DiffExcerptCallout) (compiledExcerptCallout, error) {
	trimmedPath := strings.TrimSpace(c.Path)
	if trimmedPath == "" && c.Text == "" {
		return compiledExcerptCallout{}, &InvalidExcerptCalloutError{
			CalloutIndex: index,
			Reason:       "specify path, text, or both",
		}
	}
	if c.Side != "" && !slices.Contains(validExcerptCalloutSides, c.Side) {
		return compiledExcerptCallout{}, &InvalidExcerptCalloutError{
			CalloutIndex: index,
			Reason:       fmt.Sprintf("unsupported side %q (use added, deleted, or context)", c.Side),
		}
	}
	if c.Occurrence < 0 {
		return compiledExcerptCallout{}, &InvalidExcerptCalloutError{
			CalloutIndex: index,
			Reason:       "occurrence must be greater than or equal to 0",
		}
	}
	var compiledPath *compiledJSONPath
	if trimmedPath != "" {
		steps, err := parseJSONPathSteps(c.Path, false)
		if err != nil {
			return compiledExcerptCallout{}, &InvalidExcerptCalloutError{
				CalloutIndex: index,
				Reason:       fmt.Sprintf("invalid JSONPath %q: %s", c.Path, err.Error()),
			}
		}
		compiledPath = &compiledJSONPath{
			index: index,
			raw:   c.Path,
			steps: steps,
		}
	}
	return compiledExcerptCallout{
		index:      index,
		path:       compiledPath,
		rawPath:    c.Path,
		text:       c.Text,
		side:       c.Side,
		occurrence: c.Occurrence,
		label:      c.Label,
		paletteID:  c.PaletteID,
	}, nil
}

func resolveDiffCallouts(
	lines []ExcerptLine,
	callouts []compiledExcerptCallout,
	oldDoc *indexedYAMLDocument,
	newDoc *indexedYAMLDocument,
) ([]ResolvedExcerptCallout, error) {
	return resolveCompiledCallouts(lines, callouts, calloutResolverContext{
		isDiff: true,
		resolvePath: func(path compiledJSONPath) (calloutPathScope, error) {
			oldRanges, oldHL := buildRawSelectionScope(evalCompiledJSONPath(oldDoc, path))
			newRanges, newHL := buildRawSelectionScope(evalCompiledJSONPath(newDoc, path))
			return calloutPathScope{
				oldRanges:     oldRanges,
				newRanges:     newRanges,
				oldHighlights: oldHL,
				newHighlights: newHL,
			}, nil
		},
	})
}

func resolveManifestCallouts(
	lines []ExcerptLine,
	callouts []compiledExcerptCallout,
	doc *indexedYAMLDocument,
) ([]ResolvedExcerptCallout, error) {
	return resolveCompiledCallouts(lines, callouts, calloutResolverContext{
		resolvePath: func(path compiledJSONPath) (calloutPathScope, error) {
			ranges, hl := buildRawSelectionScope(evalCompiledJSONPath(doc, path))
			return calloutPathScope{
				newRanges:     ranges,
				newHighlights: hl,
			}, nil
		},
	})
}

func resolveLogCallouts(
	lines []ExcerptLine,
	callouts []compiledExcerptCallout,
	loadDoc func() (*indexedYAMLDocument, error),
	rawToExpStart []int,
	rawToExpEnd []int,
) ([]ResolvedExcerptCallout, error) {
	return resolveCompiledCallouts(lines, callouts, calloutResolverContext{
		resolvePath: func(path compiledJSONPath) (calloutPathScope, error) {
			if !hasStructuredRenderedLine(lines) {
				return calloutPathScope{}, nil
			}
			doc, err := loadDoc()
			if err != nil {
				return calloutPathScope{}, err
			}
			sels := evalCompiledJSONPath(doc, path)
			ranges := make([]lineInterval, 0, len(sels))
			highlights := make(map[int]bool, len(sels))
			for _, sel := range sels {
				ranges = append(ranges, lineInterval{
					start: rawToExpStart[sel.startLine-1] + 1,
					end:   rawToExpEnd[sel.endLine-1] + 1,
				})
				if sel.highlightLine != 0 {
					highlights[rawToExpStart[sel.highlightLine-1]+1] = true
				}
			}
			return calloutPathScope{
				newRanges:     ranges,
				newHighlights: highlights,
			}, nil
		},
	})
}

func resolveCompiledCallouts(
	lines []ExcerptLine,
	callouts []compiledExcerptCallout,
	rctx calloutResolverContext,
) ([]ResolvedExcerptCallout, error) {
	if len(callouts) == 0 {
		return nil, nil
	}
	resolved := make([]ResolvedExcerptCallout, len(callouts))
	assigned := make([]assignedCalloutSpan, len(callouts))
	for i, c := range callouts {
		matches, err := findCalloutCandidates(lines, c, rctx)
		if err != nil {
			return nil, err
		}
		chosen, err := selectCalloutMatch(lines, c, matches, rctx.isDiff)
		if err != nil {
			return nil, err
		}
		id := fmt.Sprintf("c%d", c.index+1)
		resolved[i] = ResolvedExcerptCallout{
			ID:        id,
			LineIndex: chosen.lineIndex,
			Label:     c.label,
			PaletteID: c.paletteID,
		}
		assigned[i] = assignedCalloutSpan{
			calloutIndex: c.index,
			id:           id,
			lineIndex:    chosen.lineIndex,
			span:         chosen.span,
		}
	}
	if err := applyAssignedCalloutSpans(lines, assigned, rctx.isDiff); err != nil {
		return nil, err
	}
	return resolved, nil
}

func findCalloutCandidates(
	lines []ExcerptLine,
	c compiledExcerptCallout,
	rctx calloutResolverContext,
) ([]calloutMatch, error) {
	var pathScope calloutPathScope
	if c.path != nil {
		var err error
		pathScope, err = rctx.resolvePath(*c.path)
		if err != nil {
			return nil, err
		}
	}

	matcher := calloutLineMatcher{
		callout:   c,
		pathScope: pathScope,
		isDiff:    rctx.isDiff,
	}
	var matches []calloutMatch
	for lineIdx, line := range lines {
		if !matcher.acceptsLine(line) {
			continue
		}
		matches = matcher.appendMatches(matches, lineIdx, line)
	}
	if len(matches) <= 1 {
		return matches, nil
	}
	slices.SortFunc(matches, func(a, b calloutMatch) int {
		if v := cmp.Compare(a.lineIndex, b.lineIndex); v != 0 {
			return v
		}
		if v := cmp.Compare(a.span.start, b.span.start); v != 0 {
			return v
		}
		return cmp.Compare(a.span.end, b.span.end)
	})
	return slices.Compact(matches), nil
}

func selectCalloutMatch(
	lines []ExcerptLine,
	c compiledExcerptCallout,
	matches []calloutMatch,
	isDiff bool,
) (calloutMatch, error) {
	if len(matches) == 0 {
		return calloutMatch{}, &ExcerptCalloutNotFoundError{
			CalloutIndex: c.index,
			Path:         c.rawPath,
			Text:         c.text,
			Side:         c.side,
			Occurrence:   c.occurrence,
			Preview:      buildRenderedLinesPreview(lines, isDiff),
		}
	}
	if c.occurrence == 0 && len(matches) > 1 {
		return calloutMatch{}, &AmbiguousExcerptCalloutError{
			CalloutIndex: c.index,
			Path:         c.rawPath,
			Text:         c.text,
			Side:         c.side,
			Candidates:   buildCalloutCandidates(lines, matches),
			MatchCount:   len(matches),
			IsDiff:       isDiff,
		}
	}
	if c.occurrence > len(matches) {
		return calloutMatch{}, &ExcerptCalloutNotFoundError{
			CalloutIndex: c.index,
			Path:         c.rawPath,
			Text:         c.text,
			Side:         c.side,
			Occurrence:   c.occurrence,
			MatchCount:   len(matches),
			Candidates:   buildCalloutCandidates(lines, matches),
		}
	}
	if c.occurrence > 0 {
		return matches[c.occurrence-1], nil
	}
	return matches[0], nil
}

func applyAssignedCalloutSpans(lines []ExcerptLine, assigned []assignedCalloutSpan, isDiff bool) error {
	sorted := slices.Clone(assigned)
	slices.SortFunc(sorted, func(a, b assignedCalloutSpan) int {
		if v := cmp.Compare(a.lineIndex, b.lineIndex); v != 0 {
			return v
		}
		if v := cmp.Compare(a.span.start, b.span.start); v != 0 {
			return v
		}
		if v := cmp.Compare(a.span.end, b.span.end); v != 0 {
			return v
		}
		return cmp.Compare(a.calloutIndex, b.calloutIndex)
	})

	start := 0
	for start < len(sorted) {
		lineIdx := sorted[start].lineIndex
		end := start + 1
		for end < len(sorted) && sorted[end].lineIndex == lineIdx {
			prev := sorted[end-1]
			curr := sorted[end]
			if prev.span.end > curr.span.start {
				firstIdx := min(prev.calloutIndex, curr.calloutIndex)
				secondIdx := max(prev.calloutIndex, curr.calloutIndex)
				return &InvalidExcerptCalloutError{
					CalloutIndex: secondIdx,
					Reason:       fmt.Sprintf("overlaps with callout %d on %s", firstIdx, formatCalloutLineRef(lines[lineIdx], isDiff)),
				}
			}
			end++
		}
		lines[lineIdx].Parts = buildCalloutLineParts(lines[lineIdx].Text, sorted[start:end])
		start = end
	}
	return nil
}

func buildCalloutLineParts(line string, spans []assignedCalloutSpan) []LinePart {
	if len(spans) == 0 {
		return nil
	}
	var parts []LinePart
	cursor := 0
	for _, s := range spans {
		start := max(cursor, min(len(line), s.span.start))
		end := max(start, min(len(line), s.span.end))
		for start > cursor && start < len(line) && !utf8.RuneStart(line[start]) {
			start--
		}
		for end < len(line) && !utf8.RuneStart(line[end]) {
			end++
		}
		if end <= start {
			continue
		}
		if start > cursor {
			parts = append(parts, LinePart{Text: line[cursor:start]})
		}
		parts = append(parts, LinePart{Text: line[start:end], CalloutID: s.id})
		cursor = end
	}
	if len(parts) == 0 {
		return nil
	}
	if cursor < len(line) {
		parts = append(parts, LinePart{Text: line[cursor:]})
	}
	return parts
}

func buildRawSelectionScope(sels []yamlLineSelection) ([]lineInterval, map[int]bool) {
	if len(sels) == 0 {
		return nil, nil
	}
	ranges := make([]lineInterval, len(sels))
	highlights := make(map[int]bool, len(sels))
	for i, sel := range sels {
		ranges[i] = lineInterval{start: sel.startLine, end: sel.endLine + 1}
		if sel.highlightLine != 0 {
			highlights[sel.highlightLine] = true
		}
	}
	return ranges, highlights
}

func hasStructuredRenderedLine(lines []ExcerptLine) bool {
	for _, line := range lines {
		if line.Kind != ExcerptLineKindOmitted && line.Kind != ExcerptLineKindSummary {
			return true
		}
	}
	return false
}

func lineInCalloutPathScope(line ExcerptLine, scope calloutPathScope, isDiff bool) bool {
	if !isDiff {
		return lineInIntervals(line.NewLineNum, scope.newRanges)
	}
	switch line.Kind {
	case ExcerptLineKindDeleted:
		return lineInIntervals(line.OldLineNum, scope.oldRanges)
	case ExcerptLineKindAdded:
		return lineInIntervals(line.NewLineNum, scope.newRanges)
	case ExcerptLineKindContext:
		return lineInIntervals(line.NewLineNum, scope.newRanges) || lineInIntervals(line.OldLineNum, scope.oldRanges)
	default:
		return false
	}
}

func lineMatchesCalloutHighlight(line ExcerptLine, scope calloutPathScope, isDiff bool) bool {
	if !isDiff {
		return scope.newHighlights[line.NewLineNum]
	}
	switch line.Kind {
	case ExcerptLineKindDeleted:
		return scope.oldHighlights[line.OldLineNum]
	case ExcerptLineKindAdded:
		return scope.newHighlights[line.NewLineNum]
	case ExcerptLineKindContext:
		return scope.newHighlights[line.NewLineNum] || scope.oldHighlights[line.OldLineNum]
	default:
		return false
	}
}

func lineInIntervals(lineNum int, intervals []lineInterval) bool {
	for _, iv := range intervals {
		if lineNum >= iv.start && lineNum < iv.end {
			return true
		}
	}
	return false
}

func buildCalloutCandidates(lines []ExcerptLine, matches []calloutMatch) []ExcerptCalloutCandidate {
	limit := min(len(matches), maxCalloutCandidates)
	out := make([]ExcerptCalloutCandidate, limit)
	for i := range limit {
		m := matches[i]
		line := lines[m.lineIndex]
		out[i] = ExcerptCalloutCandidate{
			LineIndex:  m.lineIndex,
			Kind:       line.Kind,
			OldLineNum: line.OldLineNum,
			NewLineNum: line.NewLineNum,
			Text:       line.Text,
		}
	}
	return out
}

func buildRenderedLinesPreview(lines []ExcerptLine, isDiff bool) string {
	var out []string
	for _, line := range lines {
		if line.Kind == ExcerptLineKindOmitted {
			continue
		}
		out = append(out, fmt.Sprintf("%s: %s", formatCalloutLineRef(line, isDiff), line.Text))
		if len(out) >= maxCalloutPreviewLines {
			break
		}
	}
	return strings.Join(out, "\n")
}

func formatCalloutLineRef(line ExcerptLine, isDiff bool) string {
	switch line.Kind {
	case ExcerptLineKindSummary:
		return "SUMMARY"
	case ExcerptLineKindDeleted:
		return fmt.Sprintf("-%d", line.OldLineNum)
	case ExcerptLineKindAdded:
		return fmt.Sprintf("+%d", line.NewLineNum)
	default:
		if isDiff && line.OldLineNum != 0 && line.OldLineNum != line.NewLineNum {
			return fmt.Sprintf("L%d->%d", line.OldLineNum, line.NewLineNum)
		}
		return fmt.Sprintf("L%d", line.NewLineNum)
	}
}
