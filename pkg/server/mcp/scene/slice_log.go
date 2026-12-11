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
	"fmt"
	"strconv"
	"strings"
	"time"

	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

// LogSliceOptions configures JSONPath and/or substring window slicing of a structured log YAML body.
type LogSliceOptions struct {
	// Windows specifies search spots and context line counts to retain in the log body.
	Windows []SliceWindow
	// IncludeSummary controls whether the parser-distilled summary line is prepended when Windows is non-empty.
	IncludeSummary *bool
}

// LogSliceResult holds the sliced lines and total expanded line count for a log entry.
type LogSliceResult struct {
	// TotalLines is the total line count of the expanded YAML log body.
	TotalLines int
	// Lines contains the sliced excerpt lines including summary and omitted-gap markers.
	Lines []ExcerptLine
}

// LogExcerptSlice combines log metadata and linked timelines with sliced log lines.
type LogExcerptSlice struct {
	// LogID is the unique identifier of the log entry.
	LogID uint32
	// Time is the timestamp of the log entry.
	Time time.Time
	// Severity is the severity level of the log entry.
	Severity *khifilev6.Severity
	// LogType is the KHI log type identifier.
	LogType string
	// Summary is the parser-distilled single-line summary of the log entry.
	Summary string
	// LinkedTimelines lists the timelines associated with this log entry.
	LinkedTimelines []workbench.LinkedTimeline
	// Slice contains the sliced log lines and total line count.
	Slice LogSliceResult
}

type logSlicer struct {
	yamlBody         string
	summary          string
	expanded         []string
	rawToExpStart    []int
	rawToExpEnd      []int
	expToRawLine     []int
	parsedDoc        *indexedYAMLDocument
	docParsed        bool
	docErr           error
	roles            []sliceLineRole
	matchSpansByLine map[int][]byteSpan
}

// SliceLogDetail fetches the untruncated YAML body for logID from wb and slices it according to opts.
func SliceLogDetail(wb *workbench.Workbench, logID uint32, opts LogSliceOptions) (*LogExcerptSlice, error) {
	raw, err := wb.GetRawLogDetail(logID)
	if err != nil {
		return nil, fmt.Errorf("failed to read raw log detail: %w", err)
	}
	sliced, err := SliceLogBody(raw.YAMLBody, raw.Summary, opts)
	if err != nil {
		return nil, err
	}
	return &LogExcerptSlice{
		LogID:           raw.LogID,
		Time:            raw.Time,
		Severity:        raw.Severity,
		LogType:         raw.LogType,
		Summary:         raw.Summary,
		LinkedTimelines: raw.LinkedTimelines,
		Slice:           *sliced,
	}, nil
}

// SliceLogBody expands multiline string scalars in yamlBody and slices matching JSONPath and/or query windows with ancestor context and folding.
func SliceLogBody(yamlBody, summary string, opts LogSliceOptions) (*LogSliceResult, error) {
	includeSummary := opts.IncludeSummary == nil || *opts.IncludeSummary
	windows, err := compileSliceWindows(opts.Windows)
	if err != nil {
		return nil, err
	}

	expanded, rawToExpStart, rawToExpEnd := expandMultilineYAMLLinesWithMap(yamlBody)
	totalLines := len(expanded)
	if len(windows) == 0 {
		if summary != "" {
			return &LogSliceResult{
				TotalLines: totalLines,
				Lines:      []ExcerptLine{{Kind: ExcerptLineKindSummary, Text: summary}},
			}, nil
		}
		return nil, &InvalidSliceWindowError{
			WindowIndex: -1,
			Reason:      "windows must contain at least one path or query selector when log summary is empty",
		}
	}

	slicer := &logSlicer{
		yamlBody:         yamlBody,
		summary:          summary,
		expanded:         expanded,
		rawToExpStart:    rawToExpStart,
		rawToExpEnd:      rawToExpEnd,
		expToRawLine:     buildExpandedToRawLineMap(totalLines, rawToExpStart, rawToExpEnd),
		roles:            make([]sliceLineRole, totalLines),
		matchSpansByLine: make(map[int][]byteSpan),
	}
	for _, w := range windows {
		if err := slicer.applyWindow(w); err != nil {
			return nil, err
		}
	}

	prependedSummary := ""
	if includeSummary && summary != "" {
		prependedSummary = summary
	}
	return &LogSliceResult{
		TotalLines: totalLines,
		Lines:      renderBodyLines(expanded, slicer.roles, slicer.matchSpansByLine, prependedSummary),
	}, nil
}

func (s *logSlicer) doc() (*indexedYAMLDocument, error) {
	if s.docParsed {
		return s.parsedDoc, s.docErr
	}
	s.docParsed = true
	doc, err := parseIndexedYAMLDocument(s.yamlBody)
	if err != nil {
		s.docErr = err
		return nil, err
	}
	s.parsedDoc = doc
	return doc, nil
}

func (s *logSlicer) applyWindow(w compiledWindow) error {
	if w.path == nil {
		intervals, err := s.findQueryIntervalsInScopes(w, []lineInterval{{start: 0, end: len(s.expanded)}}, "")
		if err != nil {
			return err
		}
		_, _ = s.doc()
		s.markIntervalsWithAncestors(intervals)
		return nil
	}
	return s.applyPathWindow(w)
}

func (s *logSlicer) applyPathWindow(w compiledWindow) error {
	doc, err := s.doc()
	if err != nil {
		return err
	}
	selections := evalCompiledJSONPath(doc, *w.path)
	if len(selections) == 0 {
		matchedPrefix, availableKeys := diagnoseUnmatchedJSONPath(*w.path, doc)
		return &SliceQueryNotFoundError{
			WindowIndex:   w.index,
			Path:          w.path.raw,
			MatchedPrefix: matchedPrefix,
			AvailableKeys: availableKeys,
			TopLevelKeys:  extractTopLevelYAMLKeys(s.yamlBody),
			Summary:       s.summary,
		}
	}
	if w.query == "" {
		s.applyPathOnlySelections(selections)
		return nil
	}
	return s.applyPathQueryWindow(w, selections)
}

func (s *logSlicer) applyPathOnlySelections(selections []yamlLineSelection) {
	for _, sel := range selections {
		expStart := s.rawToExpStart[sel.startLine-1]
		expEnd := s.rawToExpEnd[sel.endLine-1]
		for expIdx := expStart; expIdx < expEnd; expIdx++ {
			s.roles[expIdx] = lineRoleSelected
		}
		s.markSelectionAncestors(sel)
		s.recordSelectionHighlight(sel)
	}
}

func (s *logSlicer) recordSelectionHighlight(sel yamlLineSelection) {
	if sel.highlightLine == 0 {
		return
	}
	expHL := s.rawToExpStart[sel.highlightLine-1]
	hlLine, hlSpan := trimmedContentSpanOnLine(s.expanded, expHL+1)
	if hlLine != 0 {
		s.matchSpansByLine[expHL] = append(s.matchSpansByLine[expHL], hlSpan)
	}
}

func (s *logSlicer) applyPathQueryWindow(w compiledWindow, selections []yamlLineSelection) error {
	scopedIntervals := make([]lineInterval, len(selections))
	for i, sel := range selections {
		scopedIntervals[i] = lineInterval{
			start: s.rawToExpStart[sel.startLine-1],
			end:   s.rawToExpEnd[sel.endLine-1],
		}
	}
	intervals, err := s.findQueryIntervalsInScopes(w, mergeIntervals(scopedIntervals), w.path.raw)
	if err != nil {
		return err
	}
	s.markIntervalsWithAncestors(intervals)
	for i, sel := range selections {
		if intervalOverlapsAny(scopedIntervals[i], intervals) {
			s.markSelectionAncestors(sel)
		}
	}
	return nil
}

func (s *logSlicer) markSelectionAncestors(sel yamlLineSelection) {
	s.markRawLinesWithRole(sel.leadingAncestorLines, lineRoleLeadingAncestor)
	s.markRawLinesWithRole(sel.trailingAncestorLines, lineRoleTrailingAncestor)
}

func (s *logSlicer) markRawLinesWithRole(rawLines []int, role sliceLineRole) {
	for _, rawLine := range rawLines {
		expIdx := s.rawToExpStart[rawLine-1]
		s.roles[expIdx] = max(s.roles[expIdx], role)
	}
}

func (s *logSlicer) markIntervalsWithAncestors(intervals []lineInterval) {
	for _, iv := range intervals {
		for expIdx := iv.start; expIdx < iv.end; expIdx++ {
			s.roles[expIdx] = lineRoleSelected
			s.markExpandedLineAncestors(expIdx)
		}
	}
}

func (s *logSlicer) markExpandedLineAncestors(expIdx int) {
	rawLine := s.expToRawLine[expIdx]
	headerExpIdx := s.rawToExpStart[rawLine-1]
	if expIdx > headerExpIdx {
		s.roles[headerExpIdx] = max(s.roles[headerExpIdx], lineRoleLeadingAncestor)
	}
	if s.parsedDoc == nil {
		return
	}
	s.markRawLinesWithRole(collectLineAncestorLines(s.parsedDoc, rawLine), lineRoleLeadingAncestor)
}

func (s *logSlicer) findQueryIntervalsInScopes(w compiledWindow, scopes []lineInterval, pathRaw string) ([]lineInterval, error) {
	var intervals []lineInterval
	matchedCount := 0
	for _, scope := range scopes {
		for lineIdx := scope.start; lineIdx < scope.end; lineIdx++ {
			spans := findQuerySpans(s.expanded[lineIdx], w)
			if len(spans) == 0 {
				continue
			}
			s.matchSpansByLine[lineIdx] = append(s.matchSpansByLine[lineIdx], spans...)
			intervals = append(intervals, lineInterval{
				start: max(scope.start, lineIdx-w.before),
				end:   min(scope.end, lineIdx+w.after+1),
			})
			matchedCount++
			if matchedCount == w.maxMatches {
				return intervals, nil
			}
		}
	}
	if matchedCount == 0 {
		return nil, &SliceQueryNotFoundError{
			WindowIndex:  w.index,
			Path:         pathRaw,
			Query:        w.query,
			TopLevelKeys: extractTopLevelYAMLKeys(s.yamlBody),
			Summary:      s.summary,
		}
	}
	return intervals, nil
}

func renderBodyLines(
	lines []string,
	roles []sliceLineRole,
	matchSpansByLine map[int][]byteSpan,
	prependedSummary string,
) []ExcerptLine {
	var out []ExcerptLine
	if prependedSummary != "" {
		out = append(out, ExcerptLine{
			Kind: ExcerptLineKindSummary,
			Text: prependedSummary,
		})
	}

	firstIdx := firstActiveRoleIndex(roles)
	if firstIdx < 0 {
		return out
	}
	if firstIdx > 0 {
		out = append(out, makeLogOmittedLine(firstIdx))
	}

	prevIdx := -1
	for lineIdx, role := range roles {
		if role == lineRoleNone {
			continue
		}
		if prevIdx >= 0 && lineIdx > prevIdx+1 && shouldEmitExcerptGap(roles[prevIdx], role) {
			out = append(out, makeLogOmittedLine(lineIdx-prevIdx-1))
		}
		text := lines[lineIdx]
		out = append(out, ExcerptLine{
			Kind:       ExcerptLineKindContext,
			NewLineNum: lineIdx + 1,
			Text:       text,
			Parts:      buildLineParts(text, matchSpansByLine[lineIdx]),
			Ancestor:   role != lineRoleSelected,
		})
		prevIdx = lineIdx
	}

	if trailing := len(lines) - 1 - prevIdx; trailing > 0 {
		out = append(out, makeLogOmittedLine(trailing))
	}
	return out
}

func buildExpandedToRawLineMap(expandedLen int, rawToExpStart, rawToExpEnd []int) []int {
	expToRaw := make([]int, expandedLen)
	for rawIdx, start := range rawToExpStart {
		for expIdx := start; expIdx < rawToExpEnd[rawIdx]; expIdx++ {
			expToRaw[expIdx] = rawIdx + 1
		}
	}
	return expToRaw
}

func intervalOverlapsAny(target lineInterval, intervals []lineInterval) bool {
	for _, iv := range intervals {
		if target.start < iv.end && iv.start < target.end {
			return true
		}
	}
	return false
}

func makeLogOmittedLine(count int) ExcerptLine {
	unit := "lines"
	if count == 1 {
		unit = "line"
	}
	return ExcerptLine{
		Kind:    ExcerptLineKindOmitted,
		Omitted: count,
		Text:    fmt.Sprintf("%d %s omitted", count, unit),
	}
}

func expandMultilineYAMLLinesWithMap(yamlBody string) ([]string, []int, []int) {
	rawLines := workbench.SplitLines(yamlBody)
	if len(rawLines) == 0 {
		return nil, nil, nil
	}
	expanded := make([]string, 0, len(rawLines))
	rawToExpStart := make([]int, len(rawLines))
	rawToExpEnd := make([]int, len(rawLines))

	for rawIdx, line := range rawLines {
		rawToExpStart[rawIdx] = len(expanded)
		expanded = appendExpandedYAMLStringLine(expanded, line)
		rawToExpEnd[rawIdx] = len(expanded)
	}
	return expanded, rawToExpStart, rawToExpEnd
}

func appendExpandedYAMLStringLine(expanded []string, line string) []string {
	prefix, quoted, indent, ok := splitYAMLQuotedScalarLine(line)
	if !ok {
		return append(expanded, line)
	}
	unescaped, ok := unescapeYAMLQuotedString(quoted)
	if !ok || !strings.Contains(unescaped, "\n") {
		return append(expanded, line)
	}
	expanded = append(expanded, prefix+"|")
	childIndent := indent + "  "
	subLines := strings.Split(strings.TrimSuffix(unescaped, "\n"), "\n")
	for _, sub := range subLines {
		expanded = append(expanded, childIndent+sub)
	}
	return expanded
}

func splitYAMLQuotedScalarLine(line string) (prefix string, quoted string, indent string, ok bool) {
	trimmedLeft := strings.TrimLeft(line, " ")
	indent = line[:len(line)-len(trimmedLeft)]
	if strings.HasPrefix(trimmedLeft, `- "`) && strings.HasSuffix(trimmedLeft, `"`) && len(trimmedLeft) >= 4 {
		return indent + "- ", trimmedLeft[2:], indent, true
	}
	colonIdx := findYAMLKeyDelimiter(trimmedLeft)
	if colonIdx < 0 {
		return "", "", "", false
	}
	val := trimmedLeft[colonIdx+2:]
	if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
		return indent + trimmedLeft[:colonIdx+2], val, indent, true
	}
	return "", "", "", false
}

func unescapeYAMLQuotedString(quoted string) (string, bool) {
	if len(quoted) < 2 || quoted[0] != '"' || quoted[len(quoted)-1] != '"' {
		return "", false
	}
	inner := quoted[1 : len(quoted)-1]
	var sb strings.Builder
	sb.Grow(len(inner))
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if c != '\\' {
			sb.WriteByte(c)
			continue
		}
		i++
		if i >= len(inner) {
			return "", false
		}
		switch inner[i] {
		case '"':
			sb.WriteByte('"')
		case '\\':
			sb.WriteByte('\\')
		case 'n':
			sb.WriteByte('\n')
		case 'r':
			sb.WriteByte('\r')
		case 't':
			sb.WriteByte('\t')
		case 'x':
			if i+2 >= len(inner) {
				return "", false
			}
			v, err := strconv.ParseUint(inner[i+1:i+3], 16, 8)
			if err != nil {
				return "", false
			}
			sb.WriteByte(byte(v))
			i += 2
		default:
			return "", false
		}
	}
	return sb.String(), true
}
