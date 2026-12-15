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
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/RoaringBitmap/roaring/v2"
	"google.golang.org/protobuf/proto"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/summary"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

// ErrInspectionNotReady indicates that an inspection exists in the server but has not produced a readable result yet.
var ErrInspectionNotReady = errors.New("inspection result is not ready")

// InspectionValidationError pairs an inspection lookup or readiness error with the offending inspection ID.
type InspectionValidationError struct {
	// InspectionID identifies the inspection that failed lookup or readiness verification.
	InspectionID string
	// Err is the underlying cause, such as ErrInspectionNotFound or ErrInspectionNotReady.
	Err error
}

// LogSource provides read-only access to an inspection's log entries, intern pool, and optional trigram index for report validation.
type LogSource struct {
	// InspectionID identifies the inspection represented by this log source.
	InspectionID string
	// Logs holds the log entries; densely indexed by 1-based ID-1 when TrigramIndex is non-nil, and sparse/sequential when streamed from a cold archive with TrigramIndex == nil.
	Logs []cel.LogData
	// InternPool resolves log summary strings and structured log bodies.
	InternPool *khifilev6model.ReadonlyInternPool
	// TrigramIndex is an optional trigram index; when nil, validation scans logs directly without waiting for index construction.
	TrigramIndex *cel.TrigramIndex
}

// TimeRange represents an inclusive UTC time window for an inspection.
type TimeRange struct {
	// Start is the inclusive start timestamp of the inspection window.
	Start time.Time
	// End is the inclusive end timestamp of the inspection window.
	End time.Time
}

// ValidationContext provides inspection-level metadata to ValidationRule sessions.
type ValidationContext struct {
	// InspectionIDs lists the identifiers of all checked inspections.
	InspectionIDs []string
	// MetadataTerms lists non-empty metadata terms extracted from the checked inspections.
	MetadataTerms []string
	// TimeRanges lists the valid inclusive time windows of the checked inspections.
	TimeRanges []TimeRange
}

// ValidationFinding represents a single issue detected by a ValidationRule.
type ValidationFinding struct {
	// RuleID identifies the ValidationRule that produced this finding.
	RuleID string
	// Line is the 1-based line number in the Markdown report where the issue was found.
	Line int
	// Target is the specific token or expression that triggered the finding.
	Target string
	// Message explains why the target was flagged.
	Message string
}

// ValidationSession accumulates validation evidence for a single report across one or more log sources.
type ValidationSession interface {
	// Inspect evaluates the report against one log source and updates accumulated evidence.
	Inspect(ctx context.Context, source *LogSource) error
	// HasUnresolved reports whether any potential findings could still be resolved by inspecting additional log sources.
	HasUnresolved() bool
	// CandidateLogs narrows which 1-based log IDs in a cold inspection need verification using an in-memory trigram index.
	// When needsFullScan is false and candidates is empty, the cold inspection can be skipped without reading its archive.
	CandidateLogs(trigram *cel.TrigramIndex) (candidates *roaring.Bitmap, needsFullScan bool)
	// Finalize returns all findings remaining after all target inspections have been evaluated.
	Finalize() []ValidationFinding
}

// ValidationRule defines a modular validation check executed against a Markdown report across one or more inspections.
type ValidationRule interface {
	// ID returns the unique identifier of the validation rule.
	ID() string
	// Description returns a short summary of what the rule checks.
	Description() string
	// NewSession initializes per-report validation state with inspection metadata before inspecting one or more log sources.
	NewSession(report string, vctx ValidationContext) ValidationSession
}

// ValidationRuleSummary describes a validation rule executed during report validation.
type ValidationRuleSummary struct {
	// ID is the unique identifier of the validation rule.
	ID string
	// Description is a short summary of what the rule checks.
	Description string
	// FindingCount is the number of findings produced by this rule.
	FindingCount int
}

// ReportValidationResult contains the aggregated results of running validation rules on a Markdown report.
type ReportValidationResult struct {
	// InspectionIDs lists the identifiers of the inspections checked during validation, in requested order.
	InspectionIDs []string
	// Rules holds the summaries of all validation rules that were executed.
	Rules []ValidationRuleSummary
	// Findings lists all validation issues sorted by line number, rule ID, and target.
	Findings []ValidationFinding
}

// ReportValidator orchestrates one or more ValidationRules across one or more log sources.
type ReportValidator struct {
	rules    []ValidationRule
	sessions []ValidationSession
}

type validationLogFilter struct {
	restricted bool
	allowed    *roaring.Bitmap
}

// DefaultValidationRules returns the standard set of report validation rules.
func DefaultValidationRules() []ValidationRule {
	return []ValidationRule{
		NewLogExistenceRule(),
	}
}

// NewReportValidator creates a ReportValidator for report and vctx using rules, defaulting to DefaultValidationRules when none are supplied.
func NewReportValidator(report string, vctx ValidationContext, rules ...ValidationRule) *ReportValidator {
	if len(rules) == 0 {
		rules = DefaultValidationRules()
	}
	sessions := make([]ValidationSession, len(rules))
	for i, rule := range rules {
		sessions[i] = rule.NewSession(report, vctx)
	}
	return &ReportValidator{
		rules:    slices.Clone(rules),
		sessions: sessions,
	}
}

// Error returns a human-readable error message containing the inspection ID and underlying error.
func (e *InspectionValidationError) Error() string {
	return fmt.Sprintf("inspection %s: %v", e.InspectionID, e.Err)
}

// Unwrap exposes the underlying error for errors.Is and errors.As matching.
func (e *InspectionValidationError) Unwrap() error {
	return e.Err
}

// InspectLogSource runs every validation rule session against source.
func (v *ReportValidator) InspectLogSource(ctx context.Context, source *LogSource) error {
	for i, rule := range v.rules {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := v.sessions[i].Inspect(ctx, source); err != nil {
			return fmt.Errorf("validation rule %s failed: %w", rule.ID(), err)
		}
	}
	return nil
}

// HasUnresolved reports whether any validation rule session still has unresolved items that additional inspections could ground.
func (v *ReportValidator) HasUnresolved() bool {
	for _, session := range v.sessions {
		if session.HasUnresolved() {
			return true
		}
	}
	return false
}

// CandidateLogs aggregates the candidate log IDs needed across all unresolved rule sessions for a cold inspection using trigram.
func (v *ReportValidator) CandidateLogs(trigram *cel.TrigramIndex) (*roaring.Bitmap, bool) {
	var combined *roaring.Bitmap
	for _, session := range v.sessions {
		if !session.HasUnresolved() {
			continue
		}
		bm, fullScan := session.CandidateLogs(trigram)
		if fullScan {
			return nil, true
		}
		if bm == nil || bm.IsEmpty() {
			continue
		}
		if combined == nil {
			combined = bm.Clone()
		} else {
			combined.Or(bm)
		}
	}
	return combined, false
}

// Finalize aggregates rule summaries and sorted findings across all inspected log sources.
func (v *ReportValidator) Finalize(inspectionIDs []string) *ReportValidationResult {
	summaries := make([]ValidationRuleSummary, 0, len(v.rules))
	var allFindings []ValidationFinding

	for i, rule := range v.rules {
		findings := v.sessions[i].Finalize()
		summaries = append(summaries, ValidationRuleSummary{
			ID:           rule.ID(),
			Description:  rule.Description(),
			FindingCount: len(findings),
		})
		allFindings = append(allFindings, findings...)
	}

	slices.SortFunc(allFindings, func(a, b ValidationFinding) int {
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		if c := cmp.Compare(a.RuleID, b.RuleID); c != 0 {
			return c
		}
		return cmp.Compare(a.Target, b.Target)
	})

	return &ReportValidationResult{
		InspectionIDs: slices.Clone(inspectionIDs),
		Rules:         summaries,
		Findings:      allFindings,
	}
}

// LogSource returns a read-only LogSource backed by this workbench's SearchIndex without blocking on async trigram indexing.
func (w *Workbench) LogSource() (*LogSource, error) {
	index, _, err := w.readyIndex()
	if err != nil {
		return nil, err
	}
	var trigram *cel.TrigramIndex
	if state, _, _, _ := w.IndexStatus(); state == IndexStateReady {
		trigram = index.TrigramIndex
	} else if w.indexManager != nil {
		trigram, _ = w.indexManager.GetCachedTrigramIndex(w.inspectionID)
	} else if state == IndexStateNotStarted {
		// Unit tests populate SearchIndex.TrigramIndex directly without starting async indexing.
		trigram = index.TrigramIndex
	}
	return &LogSource{
		InspectionID: w.inspectionID,
		Logs:         index.Logs,
		InternPool:   index.InternPool,
		TrigramIndex: trigram,
	}, nil
}

// ValidateReport validates report against one or more inspections using a 3-tier strategy:
// loaded workbenches are inspected first in memory without waiting for trigram construction;
// any remaining unresolved items check resident trigram indexes for negative pruning and candidate narrowing,
// and only stream InternPool and Log chunks from cold archives when needed without opening or evicting workbenches.
func (m *WorkbenchManager) ValidateReport(
	ctx context.Context,
	inspectionIDs []string,
	report string,
	rules ...ValidationRule,
) (*ReportValidationResult, error) {
	if len(inspectionIDs) == 0 {
		return nil, errors.New("at least one inspection ID is required")
	}
	vctx, err := m.prepareValidationContext(inspectionIDs)
	if err != nil {
		return nil, err
	}

	validator := NewReportValidator(report, vctx, rules...)
	coldIDs, err := m.inspectLoadedInspections(ctx, inspectionIDs, validator)
	if err != nil {
		return nil, err
	}

	for _, id := range coldIDs {
		if !validator.HasUnresolved() {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := m.inspectColdInspection(ctx, id, validator); err != nil {
			return nil, err
		}
	}

	return validator.Finalize(inspectionIDs), nil
}

func (m *WorkbenchManager) prepareValidationContext(inspectionIDs []string) (ValidationContext, error) {
	if m.inspectionServer == nil {
		return ValidationContext{}, errors.New("inspection server is not available")
	}
	vctx := ValidationContext{
		InspectionIDs: slices.Clone(inspectionIDs),
	}
	seenTerms := make(map[string]struct{})
	addTerm := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		if _, exists := seenTerms[trimmed]; exists {
			return
		}
		seenTerms[trimmed] = struct{}{}
		vctx.MetadataTerms = append(vctx.MetadataTerms, trimmed)
	}
	for _, id := range inspectionIDs {
		task := m.inspectionServer.GetInspection(id)
		if task == nil {
			return ValidationContext{}, &InspectionValidationError{InspectionID: id, Err: ErrInspectionNotFound}
		}
		if _, err := task.Result(); err != nil {
			return ValidationContext{}, &InspectionValidationError{
				InspectionID: id,
				Err:          fmt.Errorf("%w: %w", ErrInspectionNotReady, err),
			}
		}
		collectInspectionMetadata(task, addTerm, &vctx.TimeRanges)
	}
	return vctx, nil
}

func (m *WorkbenchManager) inspectLoadedInspections(ctx context.Context, inspectionIDs []string, validator *ReportValidator) ([]string, error) {
	var coldIDs []string
	for _, id := range inspectionIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		wb, err := m.Get(id, AccessorMCP)
		if err != nil {
			coldIDs = append(coldIDs, id)
			continue
		}
		src, err := wb.LogSource()
		if err != nil {
			coldIDs = append(coldIDs, id)
			continue
		}
		if err := validator.InspectLogSource(ctx, src); err != nil {
			return nil, err
		}
	}
	return coldIDs, nil
}

func (m *WorkbenchManager) inspectColdInspection(ctx context.Context, inspectionID string, validator *ReportValidator) error {
	var filter validationLogFilter
	if trigram, ok := m.indexManager.GetCachedTrigramIndex(inspectionID); ok {
		candidates, needsFullScan := validator.CandidateLogs(trigram)
		if !needsFullScan {
			if candidates == nil || candidates.IsEmpty() {
				return nil
			}
			filter = validationLogFilter{restricted: true, allowed: candidates}
		}
	}

	reader, _, err := m.loadInspectionData(inspectionID)
	if err != nil {
		return err
	}
	defer reader.Close()

	src, err := loadLogSourceFromReader(ctx, inspectionID, reader, filter)
	if err != nil {
		return err
	}
	return validator.InspectLogSource(ctx, src)
}

func (f validationLogFilter) includes(logID uint32) bool {
	return !f.restricted || f.allowed.Contains(logID)
}

func collectInspectionMetadata(task *coreinspection.InspectionTaskRunner, addTerm func(string), timeRanges *[]TimeRange) {
	meta, err := task.GetCurrentMetadata()
	if err != nil {
		return
	}
	collectHeaderMetadata(meta, addTerm, timeRanges)
	collectSummaryMetadata(meta, addTerm)
	collectFilterVocabularyMetadata(meta, addTerm)
}

func collectHeaderMetadata(meta *typedmap.ReadonlyTypedMap, addTerm func(string), timeRanges *[]TimeRange) {
	header, found := typedmap.Get(meta, inspectionmetadata.HeaderMetadataKey)
	if !found || header == nil {
		return
	}
	addTerm(header.InspectionName)
	addTerm(header.InspectionType)
	addTerm(header.SuggestedFileName)
	if header.StartTimeUnixSeconds > 0 && header.EndTimeUnixSeconds >= header.StartTimeUnixSeconds {
		*timeRanges = append(*timeRanges, TimeRange{
			Start: time.Unix(header.StartTimeUnixSeconds, 0).UTC(),
			End:   time.Unix(header.EndTimeUnixSeconds, 0).UTC(),
		})
	}
}

func collectSummaryMetadata(meta *typedmap.ReadonlyTypedMap, addTerm func(string)) {
	collector, found := typedmap.Get(meta, summary.MetadataKey)
	if !found || collector == nil {
		return
	}
	snap := collector.Snapshot()
	for _, kv := range snap.CoreLabels {
		addTerm(kv.Value)
	}
	for _, kv := range snap.CommonProperties {
		addTerm(kv.Value)
	}
}

func collectFilterVocabularyMetadata(meta *typedmap.ReadonlyTypedMap, addTerm func(string)) {
	vocabMeta, found := typedmap.Get(meta, inspectionmetadata.FilterVocabularyMetadataKey)
	if !found || vocabMeta == nil {
		return
	}
	vocab := vocabMeta.Get()
	for _, logType := range vocab.LogTypes {
		addTerm(logType)
	}
	for _, tt := range vocab.TimelineTypes {
		addTerm(tt.Label)
		addTerm(tt.PathKey())
	}
}

func loadLogSourceFromReader(
	ctx context.Context,
	inspectionID string,
	reader io.Reader,
	filter validationLogFilter,
) (*LogSource, error) {
	khiReader, err := khifilev6model.NewReader(reader)
	if err != nil {
		return nil, fmt.Errorf("failed to create KHI file reader: %w", err)
	}

	pool := khifilev6model.NewReadonlyInternPool()
	var logs []cel.LogData

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rawChunk, err := khiReader.NextRawChunk()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read next chunk: %w", err)
		}
		if err := ingestValidationChunk(rawChunk, pool, filter, &logs); err != nil {
			return nil, err
		}
	}

	return &LogSource{
		InspectionID: inspectionID,
		Logs:         logs,
		InternPool:   pool,
	}, nil
}

func ingestValidationChunk(
	rawChunk *khifilev6model.RawChunk,
	pool *khifilev6model.ReadonlyInternPool,
	filter validationLogFilter,
	logs *[]cel.LogData,
) error {
	switch rawChunk.Type {
	case khifilev6model.ChunkTypeInternPool, khifilev6model.ChunkTypeServerInternPool:
		return rawChunk.DecompressWith(func(uncompressed []byte) error {
			var poolChunk khifilev6.InterningPoolChunk
			if err := proto.Unmarshal(uncompressed, &poolChunk); err != nil {
				return fmt.Errorf("failed to unmarshal intern pool chunk: %w", err)
			}
			pool.IngestChunk(&poolChunk)
			return nil
		})
	case khifilev6model.ChunkTypeLog:
		return rawChunk.DecompressWith(func(uncompressed []byte) error {
			var logChunk khifilev6.LogChunk
			if err := proto.Unmarshal(uncompressed, &logChunk); err != nil {
				return fmt.Errorf("failed to unmarshal log chunk: %w", err)
			}
			appendValidationLogs(logChunk.Logs, filter, logs)
			return nil
		})
	default:
		// Skip Metadata, TimelineStyle, and Timeline chunks without decompressing.
		return nil
	}
}

func appendValidationLogs(rawLogs []*khifilev6.Log, filter validationLogFilter, logs *[]cel.LogData) {
	for _, l := range rawLogs {
		logID := l.GetId()
		if logID == 0 || !filter.includes(logID) {
			continue
		}
		*logs = append(*logs, cel.LogData{
			ID:              logID,
			SummaryStringID: l.GetSummaryStringId(),
			BodyStructID:    l.GetBodyStructId(),
		})
	}
}
