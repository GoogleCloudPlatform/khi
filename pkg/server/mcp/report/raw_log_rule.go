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

package report

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/RoaringBitmap/roaring/v2"

	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

const (
	// RuleIDEmbedSyntax identifies the validation rule reporting khi:embed scanner syntax errors.
	RuleIDEmbedSyntax = "embed-syntax"
	// RuleIDEmbedDirective identifies the validation rule checking khi:embed directive semantics and final-mode equality.
	RuleIDEmbedDirective = "embed-directive"
	// RuleIDRawLogEmbed identifies the warning rule flagging raw log or LQL fenced blocks outside expanded embeds.
	RuleIDRawLogEmbed = "raw-log-embed"

	maxInsertIDCandidatesPerBlock = 16
	minLogLangLines               = 3
	minStructuredLogLines         = 4
	minStructuredLogKeys          = 2
)

var (
	_ workbench.ValidationRule    = (*rawLogEmbedRule)(nil)
	_ workbench.ValidationSession = (*rawLogEmbedSession)(nil)

	excludedFenceLangs = map[string]struct{}{
		"bash":    {},
		"sh":      {},
		"shell":   {},
		"zsh":     {},
		"mermaid": {},
		"go":      {},
		"python":  {},
		"sql":     {},
		"diff":    {},
	}
	logFenceLangs = map[string]struct{}{
		"log":    {},
		"lql":    {},
		"jsonl":  {},
		"ndjson": {},
	}
	structuredFenceLangs = map[string]struct{}{
		"yaml": {},
		"yml":  {},
		"json": {},
		"":     {},
	}
	logIndicatorTokens = []string{
		"insertId",
		"timestamp",
		"logName",
		"auditID",
	}
	structuredLogKeys = []string{
		"insertId",
		"logName",
		"protoPayload",
		"receiveTimestamp",
		"managedFields",
		"auditID",
		"stageTimestamp",
		"resource.labels",
	}
	insertIDCandidatePattern = regexp.MustCompile(`insertId["']?\s*[:=]\s*["']?([^"'\s,}]{4,128})["']?`)
	lqlInsertIDPattern       = regexp.MustCompile(`insertId\s*=\s*"`)
	lqlLogNamePattern        = regexp.MustCompile(`logName\s*=\s*"`)
)

type rawLogEmbedRule struct {
	blocks        []md.FencedCodeBlock
	skippedRanges [][2]int
}

type rawLogBlockState struct {
	line               int
	lang               string
	insertIDCandidates []string
	matchedInsertID    string
	staticPriority     int
	staticMessage      string
}

type rawLogEmbedSession struct {
	blocks []*rawLogBlockState
}

// NewRawLogEmbedRule returns a workbench.ValidationRule that warns on fenced blocks containing raw logs or LQL queries
// outside skippedRanges, aggregating multiple heuristic matches per block in priority order (4 -> 3 -> 1 -> 2).
func NewRawLogEmbedRule(blocks []md.FencedCodeBlock, skippedRanges [][2]int) workbench.ValidationRule {
	return &rawLogEmbedRule{
		blocks:        blocks,
		skippedRanges: skippedRanges,
	}
}

// IsInsideAnyRange reports whether [start, end] lies completely within at least one range in ranges.
func IsInsideAnyRange(start int, end int, ranges [][2]int) bool {
	for _, r := range ranges {
		if start >= r[0] && end <= r[1] {
			return true
		}
	}
	return false
}

func (r *rawLogEmbedRule) ID() string {
	return RuleIDRawLogEmbed
}

func (r *rawLogEmbedRule) Description() string {
	return "Fenced code blocks outside expanded embeds should use khi:embed directives instead of raw logs or LQL."
}

func (r *rawLogEmbedRule) NewSession(_ string) workbench.ValidationSession {
	var states []*rawLogBlockState
	for _, b := range r.blocks {
		if IsInsideAnyRange(b.Start, b.End, r.skippedRanges) {
			continue
		}
		lang := primaryFenceLang(b.Info)
		if _, excluded := excludedFenceLangs[lang]; excluded {
			continue
		}
		candidates := extractInsertIDCandidates(b.Body)
		priority, msg := classifyStaticRawLog(lang, b.Body)
		if len(candidates) == 0 && priority == 0 {
			continue
		}
		states = append(states, &rawLogBlockState{
			line:               b.StartLine,
			lang:               lang,
			insertIDCandidates: candidates,
			staticPriority:     priority,
			staticMessage:      msg,
		})
	}
	return &rawLogEmbedSession{
		blocks: states,
	}
}

func (s *rawLogEmbedSession) HasUnresolved() bool {
	for _, b := range s.blocks {
		if len(b.insertIDCandidates) > 0 && b.matchedInsertID == "" {
			return true
		}
	}
	return false
}

func (s *rawLogEmbedSession) CandidateLogs(trigram *cel.TrigramIndex, maxPerPattern int, exclude *roaring.Bitmap) (*roaring.Bitmap, bool) {
	var patterns []string
	for _, b := range s.blocks {
		if b.matchedInsertID != "" {
			continue
		}
		for _, cand := range b.insertIDCandidates {
			patterns = append(patterns, regexp.QuoteMeta(cand))
		}
	}
	if len(patterns) == 0 {
		return nil, false
	}
	return workbench.SamplePatternCandidates(trigram, patterns, maxPerPattern, exclude), false
}

func (s *rawLogEmbedSession) Inspect(ctx context.Context, source *workbench.LogSource) error {
	if !s.HasUnresolved() {
		return nil
	}
	if source.TrigramIndex != nil {
		return s.inspectWithTrigram(ctx, source)
	}
	return s.inspectLinearly(ctx, source)
}

func (s *rawLogEmbedSession) Finalize() []workbench.ValidationFinding {
	var findings []workbench.ValidationFinding
	for _, b := range s.blocks {
		msg := b.staticMessage
		if b.matchedInsertID != "" {
			msg = fmt.Sprintf("Fenced block references insertId %q found in inspection logs; replace with a khi:embed log or log_query directive.", b.matchedInsertID)
		}
		if msg == "" {
			continue
		}
		target := "fenced block"
		if b.lang != "" {
			target = b.lang + " fenced block"
		}
		findings = append(findings, workbench.ValidationFinding{
			RuleID:   RuleIDRawLogEmbed,
			Line:     b.line,
			Target:   target,
			Message:  msg,
			Severity: workbench.ValidationSeverityWarning,
		})
	}
	return findings
}

func (s *rawLogEmbedSession) inspectWithTrigram(ctx context.Context, source *workbench.LogSource) error {
	matcher := workbench.NewLogTermMatcher(source)
	for _, b := range s.blocks {
		if b.matchedInsertID != "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		for _, cand := range b.insertIDCandidates {
			if matcher.MatchesLiteral(cand) {
				b.matchedInsertID = cand
				break
			}
		}
	}
	return nil
}

func (s *rawLogEmbedSession) inspectLinearly(ctx context.Context, source *workbench.LogSource) error {
	if source.InternPool == nil {
		return nil
	}
	serializer := khifilev6model.NewDirectYAMLSerializer()
	yamlCache := make(map[uint32]string)
	for _, entry := range source.Logs {
		if entry.ID == 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		summary := source.InternPool.ResolveStringFromID(entry.SummaryStringID)
		body := resolveCachedBody(serializer, source.InternPool, entry.BodyStructID, yamlCache)
		s.matchBlocksAgainstText(summary, body)
		if !s.HasUnresolved() {
			return nil
		}
	}
	return nil
}

func (s *rawLogEmbedSession) matchBlocksAgainstText(summary string, body string) {
	for _, b := range s.blocks {
		if b.matchedInsertID != "" {
			continue
		}
		for _, cand := range b.insertIDCandidates {
			if strings.Contains(summary, cand) || strings.Contains(body, cand) {
				b.matchedInsertID = cand
				break
			}
		}
	}
}

func primaryFenceLang(info string) string {
	fields := strings.Fields(info)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(fields[0])
}

func extractInsertIDCandidates(body string) []string {
	matches := insertIDCandidatePattern.FindAllStringSubmatch(body, maxInsertIDCandidatesPerBlock*2)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, min(len(matches), maxInsertIDCandidatesPerBlock))
	for _, m := range matches {
		cand := m[1]
		if _, dup := seen[cand]; dup {
			continue
		}
		seen[cand] = struct{}{}
		out = append(out, cand)
		if len(out) == maxInsertIDCandidatesPerBlock {
			break
		}
	}
	return out
}

func classifyStaticRawLog(lang string, body string) (int, string) {
	if (lqlInsertIDPattern.MatchString(body) && strings.Contains(body, "timestamp")) || lqlLogNamePattern.MatchString(body) {
		return 3, "Fenced block looks like a hand-written Cloud Logging query; prefer a khi:embed log_query directive."
	}
	lines := workbench.SplitLines(body)
	if _, isLogLang := logFenceLangs[lang]; isLogLang && len(lines) >= minLogLangLines && hasLogIndicator(body, lines) {
		return 1, "Fenced log block appears to embed raw log lines; prefer a khi:embed log directive."
	}
	if _, isStructLang := structuredFenceLangs[lang]; isStructLang && len(lines) >= minStructuredLogLines && countStructuredLogKeys(body) >= minStructuredLogKeys {
		return 2, "Fenced block appears to embed a raw structured log payload; prefer a khi:embed log directive."
	}
	return 0, ""
}

func hasLogIndicator(body string, lines []string) bool {
	for _, tok := range logIndicatorTokens {
		if strings.Contains(body, tok) {
			return true
		}
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
			return true
		}
	}
	return false
}

func countStructuredLogKeys(body string) int {
	count := 0
	for _, key := range structuredLogKeys {
		if strings.Contains(body, key) {
			count++
		}
	}
	return count
}

func resolveCachedBody(serializer *khifilev6model.DirectYAMLSerializer, pool *khifilev6model.ReadonlyInternPool, structID uint32, cache map[uint32]string) string {
	if structID == 0 {
		return ""
	}
	if cached, ok := cache[structID]; ok {
		return cached
	}
	rendered, err := serializer.SerializeFlatStruct(structID, pool)
	if err != nil {
		rendered = ""
	}
	cache[structID] = rendered
	return rendered
}
