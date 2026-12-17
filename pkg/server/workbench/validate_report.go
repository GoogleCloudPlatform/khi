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
	"math"
	"slices"

	"github.com/RoaringBitmap/roaring/v2"
	"google.golang.org/protobuf/proto"

	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

const (
	// ValidationSeverityError classifies a validation finding as a blocking error.
	ValidationSeverityError = "error"
	// ValidationSeverityWarning classifies a validation finding as a non-blocking warning.
	ValidationSeverityWarning = "warning"

	coldSampleLimitPerPattern = 16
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
	// Logs holds the log entries; densely indexed by 1-based ID-1 when loaded from a workbench, and sparse/sequential when streamed from a cold archive.
	Logs []cel.LogData
	// InternPool resolves log summary strings and structured log bodies.
	InternPool *khifilev6model.ReadonlyInternPool
	// TrigramIndex is an optional trigram index; when nil, validation scans logs directly without waiting for index construction.
	TrigramIndex *cel.TrigramIndex
	logByID      map[uint32]int
	loadedIDs    *roaring.Bitmap
	styles       *styleMaps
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
	// Severity classifies the finding as "error" or "warning"; empty defaults to "error" when rendered or summarized.
	Severity string
}

// ValidationSession accumulates validation evidence for a single report across one or more log sources.
type ValidationSession interface {
	// Inspect evaluates the report against one log source and updates accumulated evidence.
	Inspect(ctx context.Context, source *LogSource) error
	// HasUnresolved reports whether any potential findings could still be resolved by inspecting additional log sources.
	HasUnresolved() bool
	// CandidateLogs narrows which 1-based log IDs in a cold inspection need verification using trigram.
	// When maxPerPattern > 0, each unresolved pattern contributes at most maxPerPattern candidate log IDs not present in exclude.
	// When maxPerPattern <= 0, all candidate log IDs not present in exclude are returned.
	// When needsFullScan is false and candidates is empty, no additional log reads are required for this inspection.
	CandidateLogs(trigram *cel.TrigramIndex, maxPerPattern int, exclude *roaring.Bitmap) (candidates *roaring.Bitmap, needsFullScan bool)
	// Finalize returns all findings remaining after all target inspections have been evaluated.
	Finalize() []ValidationFinding
}

// ValidationRule defines a modular validation check executed against a Markdown report across one or more inspections.
type ValidationRule interface {
	// ID returns the unique identifier of the validation rule.
	ID() string
	// Description returns a short summary of what the rule checks.
	Description() string
	// NewSession initializes per-report validation state before inspecting one or more log sources.
	NewSession(report string) ValidationSession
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

type coldLoadOptions struct {
	filter        validationLogFilter
	trigram       *cel.TrigramIndex
	existingPool  *khifilev6model.ReadonlyInternPool
	includeStyles bool
}

type coldLogAccumulator struct {
	pool          *khifilev6model.ReadonlyInternPool
	filter        validationLogFilter
	reusePool     bool
	includeStyles bool
	styleChunk    *khifilev6.TimelineStyleChunk
	logs          []cel.LogData
	logByID       map[uint32]int
	loadedIDs     *roaring.Bitmap
}

// DefaultValidationRules returns the standard set of report validation rules.
func DefaultValidationRules() []ValidationRule {
	return []ValidationRule{
		NewLogExistenceRule(),
	}
}

// NewReportValidator creates a ReportValidator for report using rules, defaulting to DefaultValidationRules when none are supplied.
func NewReportValidator(report string, rules ...ValidationRule) *ReportValidator {
	if len(rules) == 0 {
		rules = DefaultValidationRules()
	}
	sessions := make([]ValidationSession, len(rules))
	for i, rule := range rules {
		sessions[i] = rule.NewSession(report)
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

// ErrorCount returns the number of findings whose severity is not ValidationSeverityWarning.
func (r *ReportValidationResult) ErrorCount() int {
	count := 0
	for _, f := range r.Findings {
		if f.Severity != ValidationSeverityWarning {
			count++
		}
	}
	return count
}

// WarningCount returns the number of findings with ValidationSeverityWarning.
func (r *ReportValidationResult) WarningCount() int {
	count := 0
	for _, f := range r.Findings {
		if f.Severity == ValidationSeverityWarning {
			count++
		}
	}
	return count
}

// LookupLog returns the log entry matching the 1-based logID, or nil when absent from this source.
func (s *LogSource) LookupLog(logID uint32) *cel.LogData {
	if s.logByID != nil {
		idx, ok := s.logByID[logID]
		if !ok {
			return nil
		}
		return &s.Logs[idx]
	}
	return lookupLogByID(s.Logs, logID)
}

// LoadedIDs returns the bitmap of 1-based log IDs loaded into a sparse trigram-backed source, or nil when unrestricted.
func (s *LogSource) LoadedIDs() *roaring.Bitmap {
	return s.loadedIDs
}

// LogQueryMetadata returns zero-YAML identifiers and timestamp metadata for logID without serializing its YAML body.
func (s *LogSource) LogQueryMetadata(logID uint32) (LogQueryMetadata, bool) {
	l := s.LookupLog(logID)
	if l == nil || l.ID == 0 {
		return LogQueryMetadata{}, false
	}
	return resolveLogQueryMetadata(s.InternPool, l), true
}

// RawLogDetail resolves metadata and the untruncated YAML body for logID.
// LinkedTimelines is omitted because batch and cold loads skip timeline chunks.
// Returns ErrLogNotFound when logID is absent from this source.
func (s *LogSource) RawLogDetail(logID uint32) (*RawLogDetail, error) {
	l := s.LookupLog(logID)
	if l == nil || l.ID == 0 {
		return nil, fmt.Errorf("%w: %d", ErrLogNotFound, logID)
	}
	var severity *khifilev6.Severity
	var logType string
	if s.styles != nil {
		severity = s.styles.severityMap[l.SeverityTypeID]
		logType = s.styles.ResolveLogType(l.LogTypeID)
	}
	var summary string
	var yamlBody string
	if s.InternPool != nil {
		summary = s.InternPool.ResolveStringFromID(l.SummaryStringID)
		if l.BodyStructID != 0 {
			serializer := khifilev6model.NewDirectYAMLSerializer()
			var err error
			yamlBody, err = serializer.SerializeFlatStruct(l.BodyStructID, s.InternPool)
			if err != nil {
				return nil, fmt.Errorf("failed to serialize log %d body: %w", logID, err)
			}
		}
	}
	return &RawLogDetail{
		LogID:    l.ID,
		Time:     logTime(l),
		Severity: severity,
		LogType:  logType,
		Summary:  summary,
		YAMLBody: yamlBody,
	}, nil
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
// When maxPerPattern > 0, each unresolved pattern contributes at most maxPerPattern candidate log IDs not present in exclude.
func (v *ReportValidator) CandidateLogs(trigram *cel.TrigramIndex, maxPerPattern int, exclude *roaring.Bitmap) (*roaring.Bitmap, bool) {
	var combined *roaring.Bitmap
	for _, session := range v.sessions {
		if !session.HasUnresolved() {
			continue
		}
		bm, fullScan := session.CandidateLogs(trigram, maxPerPattern, exclude)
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
	index, styles, err := w.readyIndex()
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
		styles:       styles,
	}, nil
}

// LoadLogs returns a LogSource holding the requested 1-based log IDs for inspectionID without opening or
// evicting workbenches or waiting for async trigram indexing. Callers must pass a non-nil logIDs bitmap;
// an empty bitmap returns an empty LogSource without reading a cold archive, and missing log IDs are omitted
// so callers can report all unresolved IDs together.
func (m *WorkbenchManager) LoadLogs(ctx context.Context, inspectionID string, logIDs *roaring.Bitmap) (*LogSource, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if wb, err := m.Get(inspectionID, AccessorMCP); err == nil {
		if src, srcErr := wb.LogSource(); srcErr == nil {
			return src, nil
		}
	}
	if _, err := m.verifyInspectionsReady([]string{inspectionID}); err != nil {
		return nil, err
	}
	if logIDs.IsEmpty() {
		return &LogSource{
			InspectionID: inspectionID,
			logByID:      make(map[uint32]int),
		}, nil
	}
	return m.loadColdLogSource(ctx, inspectionID, coldLoadOptions{
		filter: validationLogFilter{
			restricted: true,
			allowed:    logIDs,
		},
		includeStyles: true,
	})
}

// ValidateReport validates report against one or more inspections using a 3-tier strategy:
// loaded workbenches are inspected first in memory without waiting for trigram construction;
// remaining cold inspections are ordered by ascending archive size and reuse in-memory or persisted disk trigram indexes without starting new builds;
// when a trigram index is available, cold verification uses bounded two-pass candidate sampling while preserving the trigram index on sparse log sources without opening or evicting workbenches.
func (m *WorkbenchManager) ValidateReport(
	ctx context.Context,
	inspectionIDs []string,
	report string,
	rules ...ValidationRule,
) (*ReportValidationResult, error) {
	if len(inspectionIDs) == 0 {
		return nil, errors.New("at least one inspection ID is required")
	}
	archiveSizes, err := m.verifyInspectionsReady(inspectionIDs)
	if err != nil {
		return nil, err
	}

	validator := NewReportValidator(report, rules...)
	coldIDs, err := m.inspectLoadedInspections(ctx, inspectionIDs, validator)
	if err != nil {
		return nil, err
	}

	sortColdInspectionsBySize(coldIDs, archiveSizes)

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

func (m *WorkbenchManager) verifyInspectionsReady(inspectionIDs []string) (map[string]int, error) {
	if m.inspectionServer == nil {
		return nil, errors.New("inspection server is not available")
	}
	archiveSizes := make(map[string]int, len(inspectionIDs))
	for _, id := range inspectionIDs {
		task := m.inspectionServer.GetInspection(id)
		if task == nil {
			return nil, &InspectionValidationError{InspectionID: id, Err: ErrInspectionNotFound}
		}
		result, err := task.Result()
		if err != nil {
			return nil, &InspectionValidationError{
				InspectionID: id,
				Err:          fmt.Errorf("%w: %w", ErrInspectionNotReady, err),
			}
		}
		if size, err := result.ResultStore.GetInspectionResultSizeInBytes(); err == nil {
			archiveSizes[id] = size
		}
	}
	return archiveSizes, nil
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
	var trigram *cel.TrigramIndex
	if m.indexManager != nil {
		trigram, _ = m.indexManager.GetTrigramIndex(inspectionID)
	}
	if trigram == nil {
		return m.inspectColdWithOptions(ctx, inspectionID, coldLoadOptions{}, validator)
	}

	sample, needsFullScan := validator.CandidateLogs(trigram, coldSampleLimitPerPattern, nil)
	if needsFullScan {
		return m.inspectColdWithOptions(ctx, inspectionID, coldLoadOptions{trigram: trigram}, validator)
	}
	if sample == nil || sample.IsEmpty() {
		return nil
	}

	pass1Src, err := m.loadColdLogSource(ctx, inspectionID, coldLoadOptions{
		filter:  validationLogFilter{restricted: true, allowed: sample},
		trigram: trigram,
	})
	if err != nil {
		return err
	}
	if err := validator.InspectLogSource(ctx, pass1Src); err != nil {
		return err
	}
	if !validator.HasUnresolved() {
		return nil
	}

	residual, residualFullScan := validator.CandidateLogs(trigram, 0, sample)
	if !residualFullScan && (residual == nil || residual.IsEmpty()) {
		return nil
	}
	return m.inspectColdWithOptions(ctx, inspectionID, coldLoadOptions{
		filter:       validationLogFilter{restricted: !residualFullScan, allowed: residual},
		trigram:      trigram,
		existingPool: pass1Src.InternPool,
	}, validator)
}

func (m *WorkbenchManager) inspectColdWithOptions(
	ctx context.Context,
	inspectionID string,
	opts coldLoadOptions,
	validator *ReportValidator,
) error {
	src, err := m.loadColdLogSource(ctx, inspectionID, opts)
	if err != nil {
		return err
	}
	return validator.InspectLogSource(ctx, src)
}

func (m *WorkbenchManager) loadColdLogSource(
	ctx context.Context,
	inspectionID string,
	opts coldLoadOptions,
) (*LogSource, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reader, _, err := m.loadInspectionData(inspectionID)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return loadLogSourceFromReader(ctx, inspectionID, reader, opts)
}

func (f validationLogFilter) includes(logID uint32) bool {
	return !f.restricted || f.allowed.Contains(logID)
}

func sortColdInspectionsBySize(coldIDs []string, archiveSizes map[string]int) {
	if len(coldIDs) <= 1 {
		return
	}
	slices.SortStableFunc(coldIDs, func(a, b string) int {
		return cmp.Compare(archiveSizeOrMax(archiveSizes, a), archiveSizeOrMax(archiveSizes, b))
	})
}

func archiveSizeOrMax(archiveSizes map[string]int, id string) int {
	if size, ok := archiveSizes[id]; ok {
		return size
	}
	return math.MaxInt
}
func newColdLogAccumulator(opts coldLoadOptions) *coldLogAccumulator {
	pool := opts.existingPool
	reusePool := pool != nil
	if pool == nil {
		pool = khifilev6model.NewReadonlyInternPool()
	}
	var logByID map[uint32]int
	if opts.trigram != nil || opts.filter.restricted {
		logByID = make(map[uint32]int)
	}
	var loadedIDs *roaring.Bitmap
	if opts.trigram != nil && opts.filter.restricted {
		loadedIDs = roaring.New()
	}
	return &coldLogAccumulator{
		pool:          pool,
		filter:        opts.filter,
		reusePool:     reusePool,
		includeStyles: opts.includeStyles,
		logByID:       logByID,
		loadedIDs:     loadedIDs,
	}
}

func (a *coldLogAccumulator) isLogFilterSatisfied() bool {
	return a.filter.restricted && uint64(len(a.logByID)) >= a.filter.allowed.GetCardinality()
}

func (a *coldLogAccumulator) canStopReading() bool {
	return a.reusePool && a.isLogFilterSatisfied()
}

func (a *coldLogAccumulator) ingestChunk(rawChunk *khifilev6model.RawChunk) error {
	switch rawChunk.Type {
	case khifilev6model.ChunkTypeInternPool, khifilev6model.ChunkTypeServerInternPool:
		if a.reusePool {
			return nil
		}
		return rawChunk.DecompressWith(func(uncompressed []byte) error {
			var poolChunk khifilev6.InterningPoolChunk
			if err := proto.Unmarshal(uncompressed, &poolChunk); err != nil {
				return fmt.Errorf("failed to unmarshal intern pool chunk: %w", err)
			}
			a.pool.IngestChunk(&poolChunk)
			return nil
		})
	case khifilev6model.ChunkTypeLog:
		if a.isLogFilterSatisfied() {
			return nil
		}
		return rawChunk.DecompressWith(func(uncompressed []byte) error {
			var logChunk khifilev6.LogChunk
			if err := proto.Unmarshal(uncompressed, &logChunk); err != nil {
				return fmt.Errorf("failed to unmarshal log chunk: %w", err)
			}
			a.appendLogs(logChunk.Logs)
			return nil
		})
	case khifilev6model.ChunkTypeTimelineStyle:
		if !a.includeStyles {
			return nil
		}
		return rawChunk.DecompressWith(func(uncompressed []byte) error {
			// TimelineStyleChunk embeds raw bytes in IconAtlas; copy to avoid aliasing the recycled decompression buffer.
			styleBytes := make([]byte, len(uncompressed))
			copy(styleBytes, uncompressed)
			var style khifilev6.TimelineStyleChunk
			if err := proto.Unmarshal(styleBytes, &style); err != nil {
				return fmt.Errorf("failed to unmarshal timeline style chunk: %w", err)
			}
			a.styleChunk = &style
			return nil
		})
	default:
		// Skip Metadata and Timeline chunks without decompressing.
		return nil
	}
}

func (a *coldLogAccumulator) appendLogs(rawLogs []*khifilev6.Log) {
	for _, l := range rawLogs {
		logID := l.GetId()
		if logID == 0 || !a.filter.includes(logID) {
			continue
		}
		if a.logByID != nil {
			a.logByID[logID] = len(a.logs)
		}
		if a.loadedIDs != nil {
			a.loadedIDs.Add(logID)
		}
		var ts int64
		if l.GetTs() != nil {
			ts = l.GetTs().AsTime().UnixNano()
		}
		a.logs = append(a.logs, cel.LogData{
			ID:              logID,
			Timestamp:       ts,
			LogTypeID:       l.GetLogTypeId(),
			SeverityTypeID:  l.GetSeverityTypeId(),
			SummaryStringID: l.GetSummaryStringId(),
			BodyStructID:    l.GetBodyStructId(),
		})
	}
}

func loadLogSourceFromReader(
	ctx context.Context,
	inspectionID string,
	reader io.Reader,
	opts coldLoadOptions,
) (*LogSource, error) {
	khiReader, err := khifilev6model.NewReader(reader)
	if err != nil {
		return nil, fmt.Errorf("failed to create KHI file reader: %w", err)
	}

	acc := newColdLogAccumulator(opts)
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
		if err := acc.ingestChunk(rawChunk); err != nil {
			return nil, err
		}
		if acc.canStopReading() {
			break
		}
	}

	var styles *styleMaps
	if acc.styleChunk != nil {
		styles = buildStyleMaps(acc.styleChunk)
	}

	return &LogSource{
		InspectionID: inspectionID,
		Logs:         acc.logs,
		InternPool:   acc.pool,
		TrigramIndex: opts.trigram,
		logByID:      acc.logByID,
		loadedIDs:    acc.loadedIDs,
		styles:       styles,
	}, nil
}
