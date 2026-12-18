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
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/inspectionserver"
)

type stubValidationRule struct {
	id          string
	description string
	findings    []ValidationFinding
}

type stubValidationSession struct {
	findings []ValidationFinding
}

type observingValidationRule struct {
	inner     ValidationRule
	onInspect func(src *LogSource)
}

type observingValidationSession struct {
	inner     ValidationSession
	onInspect func(src *LogSource)
}

type errorSizeResultStore struct {
	inspectioncore.Store
}

type countingResultStore struct {
	underlying inspectioncore.Store
	reads      atomic.Int32
}

var (
	_ ValidationRule       = (*stubValidationRule)(nil)
	_ ValidationSession    = (*stubValidationSession)(nil)
	_ ValidationRule       = (*observingValidationRule)(nil)
	_ ValidationSession    = (*observingValidationSession)(nil)
	_ inspectioncore.Store = (*errorSizeResultStore)(nil)
	_ inspectioncore.Store = (*countingResultStore)(nil)
)

func (r *stubValidationRule) ID() string          { return r.id }
func (r *stubValidationRule) Description() string { return r.description }
func (r *stubValidationRule) NewSession(_ string) ValidationSession {
	return &stubValidationSession{findings: r.findings}
}

func (s *stubValidationSession) Inspect(_ context.Context, _ *LogSource) error {
	return nil
}

func (s *stubValidationSession) HasUnresolved() bool {
	return len(s.findings) > 0
}

func (s *stubValidationSession) CandidateLogs(_ *cel.TrigramIndex, _ int, _ *roaring.Bitmap) (*roaring.Bitmap, bool) {
	return nil, true
}

func (s *stubValidationSession) Finalize() []ValidationFinding {
	return s.findings
}

func (r *observingValidationRule) ID() string          { return r.inner.ID() }
func (r *observingValidationRule) Description() string { return r.inner.Description() }
func (r *observingValidationRule) NewSession(report string) ValidationSession {
	return &observingValidationSession{
		inner:     r.inner.NewSession(report),
		onInspect: r.onInspect,
	}
}

func (s *observingValidationSession) Inspect(ctx context.Context, src *LogSource) error {
	if s.onInspect != nil {
		s.onInspect(src)
	}
	return s.inner.Inspect(ctx, src)
}

func (s *observingValidationSession) HasUnresolved() bool {
	return s.inner.HasUnresolved()
}

func (s *observingValidationSession) CandidateLogs(trigram *cel.TrigramIndex, maxPerPattern int, exclude *roaring.Bitmap) (*roaring.Bitmap, bool) {
	return s.inner.CandidateLogs(trigram, maxPerPattern, exclude)
}

func (s *observingValidationSession) Finalize() []ValidationFinding {
	return s.inner.Finalize()
}

func (s *errorSizeResultStore) GetInspectionResultSizeInBytes() (int, error) {
	return 0, errors.New("size unavailable")
}

func (s *countingResultStore) GetWriter() (io.WriteCloser, error) {
	return s.underlying.GetWriter()
}

func (s *countingResultStore) GetReader() (io.ReadCloser, error) {
	s.reads.Add(1)
	return s.underlying.GetReader()
}

func (s *countingResultStore) GetRangeReader(start, maxLength int64) (io.ReadCloser, error) {
	s.reads.Add(1)
	return s.underlying.GetRangeReader(start, maxLength)
}

func (s *countingResultStore) GetInspectionResultSizeInBytes() (int, error) {
	return s.underlying.GetInspectionResultSizeInBytes()
}

func registerValidationArchive(
	t *testing.T,
	server *coreinspection.InspectionTaskServer,
	inspectionID string,
	summary string,
	fields map[string]string,
) *countingResultStore {
	t.Helper()
	var buf bytes.Buffer
	writer, err := khifilev6model.NewWriter(&buf)
	if err != nil {
		t.Fatalf("NewWriter() unexpected error: %v", err)
	}
	gen := id.NewGenerator()
	builder := khifilev6model.NewBuilder(gen, writer)
	keys := make([]string, 0, len(fields))
	vals := make([]structured.Node, 0, len(fields))
	for k, v := range fields {
		keys = append(keys, k)
		vals = append(vals, structured.NewStandardScalarNode(v))
	}
	bodyNode := structured.NewStandardMap(keys, vals)
	at := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	entryLog := log.NewLogWithTimestamp(gen, structured.NewNodeReader(bodyNode), at)
	if err := builder.LogAccumulator.AddLog(&khifilev6model.StagingLog{
		Log:       entryLog,
		Summary:   summary,
		Timestamp: at,
		Severity:  inspectioncore.SeverityInfo,
		LogType:   k8saudit.LogTypeAudit,
	}); err != nil {
		t.Fatalf("AddLog() unexpected error: %v", err)
	}
	if err := builder.Build(context.Background()); err != nil {
		t.Fatalf("Build() unexpected error: %v", err)
	}

	archivePath := filepath.Join(t.TempDir(), inspectionID+".khi")
	if err := os.WriteFile(archivePath, buf.Bytes(), 0600); err != nil {
		t.Fatalf("os.WriteFile() unexpected error: %v", err)
	}
	baseStore := inspectioncore.NewFileSystemInspectionResultRepository(archivePath)
	counting := &countingResultStore{underlying: baseStore}
	server.RegisterImportedInspection(inspectionID, counting, typedmap.NewTypedMap().AsReadonly())
	return counting
}

func TestValidateReport(t *testing.T) {
	customFinding := ValidationFinding{
		RuleID:  "custom-rule",
		Line:    1,
		Target:  "line-1-target",
		Message: "Custom finding on line 1.",
	}
	testCases := []struct {
		name          string
		report        string
		rules         []ValidationRule
		modify        func(*Workbench)
		wantFindings  []ValidationFinding
		wantErrTarget error
	}{
		{
			name:   "combines findings across multiple validation rules",
			report: "Line 1 `frontend-pod-7f8b9c`\nLine 2 `missing-pod`",
			rules: []ValidationRule{
				NewLogExistenceRule(),
				&stubValidationRule{
					id:          "custom-rule",
					description: "Custom validation rule.",
					findings:    []ValidationFinding{customFinding},
				},
			},
			wantFindings: []ValidationFinding{
				customFinding,
				{
					RuleID:  RuleIDLogExistence,
					Line:    2,
					Target:  "missing-pod",
					Message: "Not found in inspection logs.",
				},
			},
		},
		{
			name:          "closed workbench returns ErrWorkbenchClosed",
			report:        "`frontend-pod-7f8b9c`",
			modify:        func(wb *Workbench) { wb.Close() },
			wantErrTarget: ErrWorkbenchClosed,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			wb := setupValidateReportTestWorkbench(t)
			if tc.modify != nil {
				tc.modify(wb)
			}
			src, err := wb.LogSource()
			if tc.wantErrTarget != nil {
				if !errors.Is(err, tc.wantErrTarget) {
					t.Fatalf("LogSource() error = %v, want %v", err, tc.wantErrTarget)
				}
				return
			}
			if err != nil {
				t.Fatalf("LogSource() unexpected error = %v", err)
			}

			validator := NewReportValidator(tc.report, tc.rules...)
			if err := validator.InspectLogSource(context.Background(), src); err != nil {
				t.Fatalf("InspectLogSource() unexpected error = %v", err)
			}
			res := validator.Finalize([]string{wb.InspectionID()})

			if diff := cmp.Diff(tc.wantFindings, res.Findings); diff != "" {
				t.Errorf("ValidateReport() Findings mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

type validateReportManagerFixture struct {
	mgr         *WorkbenchManager
	alphaWB     *Workbench
	betaStore   *countingResultStore
	unstartedID string
}

func setupValidateReportManagerFixture(t *testing.T, preIndexBeta bool) *validateReportManagerFixture {
	t.Helper()
	server := inspectionserver.NewServer(t)
	if err := server.AddInspectionType(coreinspection.InspectionType{
		Id:   inspectionserver.TypeID,
		Name: "Test Type",
	}); err != nil {
		t.Fatalf("AddInspectionType() unexpected error: %v", err)
	}
	registerValidationArchive(t, server, "insp-alpha", "Pod pod-alpha started in ns-alpha", map[string]string{
		"insertId": "alpha111",
		"pod":      "pod-alpha",
	})
	betaStore := registerValidationArchive(t, server, "insp-beta", "Pod pod-beta started in ns-beta", map[string]string{
		"insertId": "beta222",
		"pod":      "pod-beta",
	})
	unstartedID, err := server.CreateInspection(inspectionserver.TypeID)
	if err != nil {
		t.Fatalf("CreateInspection() unexpected error: %v", err)
	}

	// Use a 1-byte budget to ensure cold validation never evicts the sole hot workbench.
	mgr := newTestManager(t, server, 1)
	if preIndexBeta {
		mgr.indexManager.StartAsyncIndexing(context.Background(), "insp-beta")
		mgr.indexManager.Wait()
		betaStore.reads.Store(0)
	}
	alphaWB, err := mgr.Open(context.Background(), "insp-alpha", AccessorMCP, noopProgress)
	if err != nil {
		t.Fatalf("Open(insp-alpha) unexpected error: %v", err)
	}
	return &validateReportManagerFixture{
		mgr:         mgr,
		alphaWB:     alphaWB,
		betaStore:   betaStore,
		unstartedID: unstartedID,
	}
}

// TestWorkbenchManager_ValidateReport verifies 3-tier hot, warm trigram pruning, and cold archive streaming without evicting or loading workbenches.
func TestWorkbenchManager_ValidateReport(t *testing.T) {
	testCases := []struct {
		name          string
		preIndexBeta  bool
		report        string
		inspectionIDs []string
		wantBetaReads int32
		wantFindings  []ValidationFinding
	}{
		// Combines hot loaded alpha and cold unloaded beta without opening beta as a workbench or evicting alpha.
		{
			name:          "hot loaded and cold unloaded inspections ground cross-inspection spans without eviction",
			report:        "Pods `pod-alpha` (`alpha111`), `pod-beta` (`beta222`), and pairs `ns-alpha/pod-alpha`, `ns-beta/pod-beta`.",
			inspectionIDs: []string{"insp-alpha", "insp-beta"},
			wantBetaReads: 1,
			wantFindings:  nil,
		},
		// Skips reading cold archive completely when all spans are grounded by hot workbenches.
		{
			name:          "skips cold archive when hot workbench grounds all spans",
			report:        "Only `pod-alpha` and `alpha111`.",
			inspectionIDs: []string{"insp-alpha", "insp-beta"},
			wantBetaReads: 0,
			wantFindings:  nil,
		},
		// Uses memory-resident trigram index to prune an absent token from cold beta with zero archive reads.
		{
			name:          "warm trigram index prunes cold archive when no candidate logs match",
			preIndexBeta:  true,
			report:        "Real `pod-alpha` and missing `hallucinated-pod-xyz`.",
			inspectionIDs: []string{"insp-alpha", "insp-beta"},
			wantBetaReads: 0,
			wantFindings: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "hallucinated-pod-xyz",
					Message: "Not found in inspection logs.",
				},
			},
		},
		// Uses memory-resident trigram index to narrow candidates and verifies matching token from cold beta without loading a workbench.
		{
			name:          "warm trigram index narrows candidates and verifies cold archive match",
			preIndexBeta:  true,
			report:        "Cross-cluster `pod-alpha` and `pod-beta`.",
			inspectionIDs: []string{"insp-alpha", "insp-beta"},
			wantBetaReads: 1,
			wantFindings:  nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fx := setupValidateReportManagerFixture(t, tc.preIndexBeta)

			res, err := fx.mgr.ValidateReport(context.Background(), tc.inspectionIDs, tc.report)
			if err != nil {
				t.Fatalf("ValidateReport() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.inspectionIDs, res.InspectionIDs); diff != "" {
				t.Errorf("InspectionIDs mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantFindings, res.Findings); diff != "" {
				t.Errorf("Findings mismatch (-want +got):\n%s", diff)
			}
			if gotReads := fx.betaStore.reads.Load(); gotReads != tc.wantBetaReads {
				t.Errorf("betaStore reads = %d, want %d", gotReads, tc.wantBetaReads)
			}
			if fx.alphaWB.IsClosed() {
				t.Errorf("hot workbench insp-alpha was closed, want open")
			}
			if _, getErr := fx.mgr.Get("insp-beta", AccessorMCP); !errors.Is(getErr, ErrWorkbenchNotFound) {
				t.Errorf("Get(insp-beta) error = %v, want ErrWorkbenchNotFound (cold inspection must not populate WorkbenchManager)", getErr)
			}
		})
	}
}

// TestWorkbenchManager_ValidateReport_Errors verifies fail-fast error classification for unknown and not-yet-ready inspections.
func TestWorkbenchManager_ValidateReport_Errors(t *testing.T) {
	testCases := []struct {
		name          string
		buildIDs      func(fx *validateReportManagerFixture) (ids []string, wantErrID string)
		wantErrTarget error
	}{
		// Fails fast with ErrInspectionNotFound and offending ID when any inspection ID does not exist.
		{
			name: "unknown inspection ID returns ErrInspectionNotFound",
			buildIDs: func(_ *validateReportManagerFixture) ([]string, string) {
				return []string{"insp-alpha", "missing-id"}, "missing-id"
			},
			wantErrTarget: ErrInspectionNotFound,
		},
		// Fails fast with ErrInspectionNotReady when a target inspection has not finished running yet.
		{
			name: "unstarted inspection returns ErrInspectionNotReady",
			buildIDs: func(fx *validateReportManagerFixture) ([]string, string) {
				return []string{"insp-alpha", fx.unstartedID}, fx.unstartedID
			},
			wantErrTarget: ErrInspectionNotReady,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fx := setupValidateReportManagerFixture(t, false)
			ids, wantErrID := tc.buildIDs(fx)

			_, err := fx.mgr.ValidateReport(context.Background(), ids, "Pod `pod-alpha`.")
			if !errors.Is(err, tc.wantErrTarget) {
				t.Fatalf("ValidateReport() error = %v, want %v", err, tc.wantErrTarget)
			}
			var valErr *InspectionValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("ValidateReport() error type = %T, want *InspectionValidationError", err)
			}
			if valErr.InspectionID != wantErrID {
				t.Errorf("InspectionValidationError.InspectionID = %q, want %q", valErr.InspectionID, wantErrID)
			}
			wantPrefix := fmt.Sprintf("inspection %s: %v", wantErrID, tc.wantErrTarget)
			if !strings.HasPrefix(valErr.Error(), wantPrefix) {
				t.Errorf("InspectionValidationError.Error() = %q, want prefix %q", valErr.Error(), wantPrefix)
			}
		})
	}

	t.Run("empty inspectionIDs returns error", func(t *testing.T) {
		fx := setupValidateReportManagerFixture(t, false)
		_, err := fx.mgr.ValidateReport(context.Background(), nil, "Pod `pod-alpha`.")
		if err == nil {
			t.Fatal("ValidateReport(nil) error = nil, want error")
		}
		if !strings.Contains(err.Error(), "at least one inspection ID is required") {
			t.Errorf("ValidateReport(nil) error = %q, want substring %q", err.Error(), "at least one inspection ID is required")
		}
	})
}

// TestWorkbench_LogSource verifies non-blocking TrigramIndex resolution across ready, warm-cached, and test-populated index states.
func TestWorkbench_LogSource(t *testing.T) {
	t.Run("returns ready trigram index after AwaitIndex", func(t *testing.T) {
		fx := setupValidateReportManagerFixture(t, false)
		if err := fx.alphaWB.AwaitIndex(context.Background()); err != nil {
			t.Fatalf("AwaitIndex() unexpected error: %v", err)
		}
		src, err := fx.alphaWB.LogSource()
		if err != nil {
			t.Fatalf("LogSource() unexpected error: %v", err)
		}
		if src.TrigramIndex == nil {
			t.Errorf("LogSource().TrigramIndex = nil after AwaitIndex, want non-nil")
		}
	})

	t.Run("falls back to indexManager cached trigram when workbench index state is not ready", func(t *testing.T) {
		fx := setupValidateReportManagerFixture(t, true)
		wb := NewWorkbench("wb-warm-fallback", "insp-beta")
		wb.indexManager = fx.mgr.indexManager
		wb.searchIndex = &SearchIndex{
			Logs:       []cel.LogData{{ID: 1}},
			InternPool: wb.internPool,
		}
		wb.indexState = IndexStateBuilding

		src, err := wb.LogSource()
		if err != nil {
			t.Fatalf("LogSource() unexpected error: %v", err)
		}
		if src.TrigramIndex == nil {
			t.Errorf("LogSource().TrigramIndex = nil with warm cache, want non-nil")
		}
	})

	t.Run("uses searchIndex trigram directly when no indexManager is attached", func(t *testing.T) {
		wb := setupValidateReportTestWorkbench(t)
		src, err := wb.LogSource()
		if err != nil {
			t.Fatalf("LogSource() unexpected error: %v", err)
		}
		if src.TrigramIndex != wb.searchIndex.TrigramIndex {
			t.Errorf("LogSource().TrigramIndex mismatch with searchIndex.TrigramIndex")
		}
	})
}

// TestLoadLogSourceFromReader_CandidateFilter verifies that cold archive streaming keeps only candidate log IDs when a filter is set.
func TestLoadLogSourceFromReader_CandidateFilter(t *testing.T) {
	var buf bytes.Buffer
	writer, err := khifilev6model.NewWriter(&buf)
	if err != nil {
		t.Fatalf("NewWriter() unexpected error: %v", err)
	}
	gen := id.NewGenerator()
	builder := khifilev6model.NewBuilder(gen, writer)
	at := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	for _, summary := range []string{"Pod pod-first started", "Pod pod-second started"} {
		body := structured.NewStandardMap([]string{"summary"}, []structured.Node{structured.NewStandardScalarNode(summary)})
		entryLog := log.NewLogWithTimestamp(gen, structured.NewNodeReader(body), at)
		if err := builder.LogAccumulator.AddLog(&khifilev6model.StagingLog{
			Log:       entryLog,
			Summary:   summary,
			Timestamp: at,
			Severity:  inspectioncore.SeverityInfo,
			LogType:   k8saudit.LogTypeAudit,
		}); err != nil {
			t.Fatalf("AddLog() unexpected error: %v", err)
		}
	}
	if err := builder.Build(context.Background()); err != nil {
		t.Fatalf("Build() unexpected error: %v", err)
	}
	archiveBytes := buf.Bytes()

	testCases := []struct {
		name    string
		filter  validationLogFilter
		wantIDs []uint32
	}{
		// Unrestricted filter loads every log entry from the archive.
		{
			name:    "unrestricted filter loads all logs",
			filter:  validationLogFilter{},
			wantIDs: []uint32{1, 2},
		},
		// Restricted candidate bitmap loads only matching log IDs while skipping non-candidates.
		{
			name: "restricted filter keeps only candidate log IDs",
			filter: validationLogFilter{
				restricted: true,
				allowed:    roaring.BitmapOf(2),
			},
			wantIDs: []uint32{2},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			src, err := loadLogSourceFromReader(context.Background(), "insp-filter", bytes.NewReader(archiveBytes), coldLoadOptions{
				filter: tc.filter,
			})
			if err != nil {
				t.Fatalf("loadLogSourceFromReader() unexpected error: %v", err)
			}
			var gotIDs []uint32
			for _, l := range src.Logs {
				gotIDs = append(gotIDs, l.ID)
			}
			if diff := cmp.Diff(tc.wantIDs, gotIDs); diff != "" {
				t.Errorf("loaded log IDs mismatch (-want +got):\n%s", diff)
			}
		})
	}

	// Verifies logByID and loadedIDs allocation invariants across trigram and filter combinations.
	t.Run("tracks sparse lookup and loadedIDs according to trigram and filter options", func(t *testing.T) {
		trigram := cel.NewTrigramIndex()
		cases := []struct {
			name          string
			opts          coldLoadOptions
			wantHasLookup bool
			wantLoadedIDs []uint32
		}{
			{
				name:          "unrestricted without trigram omits lookup and loadedIDs",
				opts:          coldLoadOptions{},
				wantHasLookup: false,
				wantLoadedIDs: nil,
			},
			{
				name: "restricted without trigram populates lookup only",
				opts: coldLoadOptions{
					filter: validationLogFilter{restricted: true, allowed: roaring.BitmapOf(2)},
				},
				wantHasLookup: true,
				wantLoadedIDs: nil,
			},
			{
				name: "unrestricted with trigram populates lookup only",
				opts: coldLoadOptions{
					trigram: trigram,
				},
				wantHasLookup: true,
				wantLoadedIDs: nil,
			},
			{
				name: "restricted with trigram populates lookup and loadedIDs",
				opts: coldLoadOptions{
					filter:  validationLogFilter{restricted: true, allowed: roaring.BitmapOf(2)},
					trigram: trigram,
				},
				wantHasLookup: true,
				wantLoadedIDs: []uint32{2},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				src, err := loadLogSourceFromReader(context.Background(), "insp-opts", bytes.NewReader(archiveBytes), tc.opts)
				if err != nil {
					t.Fatalf("loadLogSourceFromReader() unexpected error = %v", err)
				}
				if gotHasLookup := src.logByID != nil; gotHasLookup != tc.wantHasLookup {
					t.Errorf("logByID != nil = %v, want %v", gotHasLookup, tc.wantHasLookup)
				}
				var gotLoaded []uint32
				if src.loadedIDs != nil {
					gotLoaded = src.loadedIDs.ToArray()
				}
				if diff := cmp.Diff(tc.wantLoadedIDs, gotLoaded); diff != "" {
					t.Errorf("loadedIDs mismatch (-want +got):\n%s", diff)
				}
			})
		}
	})

	// Skips remaining LogChunks once the restricted filter is satisfied, skips InternPool chunks when reusing an existing pool, and stops reading early on Pass 2.
	t.Run("skips satisfied log chunks and stops early when reusing InternPool", func(t *testing.T) {
		var multiBuf bytes.Buffer
		multiWriter, err := khifilev6model.NewWriter(&multiBuf)
		if err != nil {
			t.Fatalf("NewWriter() unexpected error: %v", err)
		}
		multiGen := id.NewGenerator()
		multiBuilder := khifilev6model.NewBuilder(multiGen, multiWriter)
		multiBuilder.LogAccumulator.SetChunkSizeLimit(1)
		for i := range 4 {
			summary := fmt.Sprintf("Multi-chunk log %d", i+1)
			body := structured.NewStandardMap([]string{"summary"}, []structured.Node{structured.NewStandardScalarNode(summary)})
			entryLog := log.NewLogWithTimestamp(multiGen, structured.NewNodeReader(body), at)
			if err := multiBuilder.LogAccumulator.AddLog(&khifilev6model.StagingLog{
				Log:       entryLog,
				Summary:   summary,
				Timestamp: at,
				Severity:  inspectioncore.SeverityInfo,
				LogType:   k8saudit.LogTypeAudit,
			}); err != nil {
				t.Fatalf("AddLog(%d) unexpected error: %v", i, err)
			}
		}
		if err := multiBuilder.Build(context.Background()); err != nil {
			t.Fatalf("Build() unexpected error: %v", err)
		}
		multiArchive := multiBuf.Bytes()

		// Corrupt the second ChunkTypeLog payload to prove Pass 1 skips decompressing it once log 1 satisfies the filter.
		corruptedArchive := corruptNthLogChunk(t, multiArchive, 2)
		pass1Src, err := loadLogSourceFromReader(context.Background(), "insp-multi", bytes.NewReader(corruptedArchive), coldLoadOptions{
			filter: validationLogFilter{restricted: true, allowed: roaring.BitmapOf(1)},
		})
		if err != nil {
			t.Fatalf("pass1 loadLogSourceFromReader() unexpected error: %v", err)
		}
		if len(pass1Src.Logs) != 1 || pass1Src.Logs[0].ID != 1 {
			t.Fatalf("pass1 Logs = %v, want single log ID 1", pass1Src.Logs)
		}
		if got := pass1Src.InternPool.ResolveStringFromID(pass1Src.Logs[0].SummaryStringID); got != "Multi-chunk log 1" {
			t.Errorf("pass1 resolved summary = %q, want %q", got, "Multi-chunk log 1")
		}

		// Pass 2 reuses existingPool and stops reading before EOF as soon as log 1 is found.
		pass2Reader := bytes.NewReader(multiArchive)
		pass2Src, err := loadLogSourceFromReader(context.Background(), "insp-multi", pass2Reader, coldLoadOptions{
			filter:       validationLogFilter{restricted: true, allowed: roaring.BitmapOf(1)},
			existingPool: pass1Src.InternPool,
		})
		if err != nil {
			t.Fatalf("pass2 loadLogSourceFromReader() unexpected error: %v", err)
		}
		if pass2Src.InternPool != pass1Src.InternPool {
			t.Errorf("pass2 InternPool pointer = %p, want reused %p", pass2Src.InternPool, pass1Src.InternPool)
		}
		if pass2Reader.Len() == 0 {
			t.Errorf("pass2Reader.Len() = 0, want unread tail bytes proving early stop")
		}
		if got := pass2Src.LookupLog(1); got == nil {
			t.Errorf("LookupLog(1) = nil, want log ID 1")
		}
		if got := pass2Src.LookupLog(2); got != nil {
			t.Errorf("LookupLog(2) = %v, want nil for unloaded log ID", got)
		}

		// Reusing an empty pool while scanning past InternPool chunks skips InternPool ingestion.
		emptyPool := khifilev6model.NewReadonlyInternPool()
		if _, err := loadLogSourceFromReader(context.Background(), "insp-multi", bytes.NewReader(multiArchive), coldLoadOptions{
			filter:       validationLogFilter{restricted: true, allowed: roaring.BitmapOf(999)},
			existingPool: emptyPool,
		}); err != nil {
			t.Fatalf("emptyPool loadLogSourceFromReader() unexpected error: %v", err)
		}
		if got := emptyPool.ResolveStringFromID(pass1Src.Logs[0].SummaryStringID); got != "" {
			t.Errorf("emptyPool resolved string = %q, want empty string because InternPool chunks must be skipped", got)
		}
	})
}

func corruptNthLogChunk(t *testing.T, archiveBytes []byte, targetLogChunk int) []byte {
	t.Helper()
	khiReader, err := khifilev6model.NewReader(bytes.NewReader(archiveBytes))
	if err != nil {
		t.Fatalf("NewReader() unexpected error: %v", err)
	}
	var out bytes.Buffer
	khiWriter, err := khifilev6model.NewWriter(&out)
	if err != nil {
		t.Fatalf("NewWriter() unexpected error: %v", err)
	}
	logChunkCount := 0
	for {
		rawChunk, err := khiReader.NextRawChunk()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("NextRawChunk() unexpected error: %v", err)
		}
		if rawChunk.Type == khifilev6model.ChunkTypeLog {
			logChunkCount++
			if logChunkCount == targetLogChunk {
				rawChunk = &khifilev6model.RawChunk{
					Type: khifilev6model.ChunkTypeLog,
					Data: []byte("not-valid-gzip"),
				}
			}
		}
		if err := khiWriter.WriteRawChunk(rawChunk); err != nil {
			t.Fatalf("WriteRawChunk() unexpected error: %v", err)
		}
	}
	if logChunkCount < targetLogChunk {
		t.Fatalf("archive had %d log chunks, want at least %d", logChunkCount, targetLogChunk)
	}
	return out.Bytes()
}

type testLogEntry struct {
	summary string
	fields  map[string]string
}

func registerMultiLogValidationArchive(
	tb testing.TB,
	server *coreinspection.InspectionTaskServer,
	inspectionID string,
	entries []testLogEntry,
) *countingResultStore {
	tb.Helper()
	var buf bytes.Buffer
	writer, err := khifilev6model.NewWriter(&buf)
	if err != nil {
		tb.Fatalf("NewWriter() unexpected error: %v", err)
	}
	gen := id.NewGenerator()
	builder := khifilev6model.NewBuilder(gen, writer)
	baseTime := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	for i, entry := range entries {
		keys := make([]string, 0, len(entry.fields))
		vals := make([]structured.Node, 0, len(entry.fields))
		for k, v := range entry.fields {
			keys = append(keys, k)
			vals = append(vals, structured.NewStandardScalarNode(v))
		}
		at := baseTime.Add(time.Duration(i) * time.Second)
		entryLog := log.NewLogWithTimestamp(gen, structured.NewNodeReader(structured.NewStandardMap(keys, vals)), at)
		if err := builder.LogAccumulator.AddLog(&khifilev6model.StagingLog{
			Log:       entryLog,
			Summary:   entry.summary,
			Timestamp: at,
			Severity:  inspectioncore.SeverityInfo,
			LogType:   k8saudit.LogTypeAudit,
		}); err != nil {
			tb.Fatalf("AddLog(%d) unexpected error: %v", i, err)
		}
	}
	if err := builder.Build(context.Background()); err != nil {
		tb.Fatalf("Build() unexpected error: %v", err)
	}

	archivePath := filepath.Join(tb.TempDir(), inspectionID+".khi")
	if err := os.WriteFile(archivePath, buf.Bytes(), 0600); err != nil {
		tb.Fatalf("os.WriteFile() unexpected error: %v", err)
	}
	baseStore := inspectioncore.NewFileSystemInspectionResultRepository(archivePath)
	counting := &countingResultStore{underlying: baseStore}
	server.RegisterImportedInspection(inspectionID, counting, typedmap.NewTypedMap().AsReadonly())
	return counting
}

func buildColdSamplingTestEntries() []testLogEntry {
	const totalLogs = 520
	entries := make([]testLogEntry, totalLogs)
	for i := range totalLogs {
		fields := map[string]string{
			"pod":       "high-freq-pod",
			"namespace": "default",
			"seq":       fmt.Sprintf("seq-%04d", i+1),
		}
		summary := fmt.Sprintf("Event high-freq-pod seq-%04d", i+1)
		switch {
		case i < coldSampleLimitPerPattern+4:
			// Lowercase false-positive trigrams for case-sensitive TargetToken in Pass 1.
			fields["marker"] = "targettoken"
			if i < 5 {
				fields["rare"] = "raretoken"
			}
		case i == coldSampleLimitPerPattern+4:
			// True case-sensitive match beyond Pass 1 sample boundary triggers targeted Pass 2.
			fields["marker"] = "TargetToken"
			fields["apiVersion"] = "v1"
		}
		entries[i] = testLogEntry{
			summary: summary,
			fields:  fields,
		}
	}
	return entries
}

// TestWorkbenchManager_ValidateReport_BoundedColdSampling verifies two-pass bounded cold sampling, TrigramIndex preservation on sparse cold sources, and targeted residual fallback.
func TestWorkbenchManager_ValidateReport_BoundedColdSampling(t *testing.T) {
	server := inspectionserver.NewServer(t)
	store := registerMultiLogValidationArchive(t, server, "insp-cold-sample", buildColdSamplingTestEntries())
	mgr := newTestManager(t, server, 64*1024*1024)
	mgr.indexManager.StartAsyncIndexing(context.Background(), "insp-cold-sample")
	mgr.indexManager.Wait()

	type observedPass struct {
		LogCount   int
		HasTrigram bool
	}

	testCases := []struct {
		name         string
		report       string
		wantReads    int32
		wantPasses   []observedPass
		wantFindings []ValidationFinding
	}{
		// Samples at most coldSampleLimitPerPattern logs for a 520-log token, preserves TrigramIndex, and skips Pass 2 when a nonexistent token remains.
		{
			name:      "high-frequency token plus nonexistent token runs bounded Pass 1 without Pass 2",
			report:    "Common `high-freq-pod` and missing `hallucinated-pod-xyz`.",
			wantReads: 1,
			wantPasses: []observedPass{
				{LogCount: coldSampleLimitPerPattern, HasTrigram: true},
			},
			wantFindings: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "hallucinated-pod-xyz",
					Message: "Not found in inspection logs.",
				},
			},
		},
		// Runs targeted Pass 2 only for TargetToken's unchecked residual log IDs after Pass 1 hits case-mismatch trigram false positives.
		{
			name:      "trigram false positive in Pass 1 triggers targeted Pass 2 and grounds token",
			report:    "Common `high-freq-pod` and case-sensitive `TargetToken`.",
			wantReads: 2,
			wantPasses: []observedPass{
				{LogCount: coldSampleLimitPerPattern, HasTrigram: true},
				{LogCount: 5, HasTrigram: true},
			},
			wantFindings: nil,
		},
		// Skips Pass 2 when all candidate logs for a false-positive token were already checked in Pass 1.
		{
			name:      "bounded false positive within Pass 1 limit does not trigger Pass 2",
			report:    "Rare `RareToken`.",
			wantReads: 1,
			wantPasses: []observedPass{
				{LogCount: 5, HasTrigram: true},
			},
			wantFindings: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "RareToken",
					Message: "Not found in inspection logs.",
				},
			},
		},
		// Grounds an anchored composite whose 2-rune part appears beyond Pass 1's anchor sample via Pass 2 residual anchor logs.
		{
			name:      "anchored composite with short part beyond Pass 1 sample grounds in Pass 2",
			report:    "Anchored `default/v1`.",
			wantReads: 2,
			wantPasses: []observedPass{
				{LogCount: coldSampleLimitPerPattern, HasTrigram: true},
				{LogCount: 520 - coldSampleLimitPerPattern, HasTrigram: true},
			},
			wantFindings: nil,
		},
		// Rejects an unconstrained glob without reading the cold archive when its verbatim form is absent from the trigram index.
		{
			name:       "unconstrained glob skips cold archive when absent verbatim",
			report:     "Glob `hi*od` and absent `hallucinated-pod-xyz`.",
			wantReads:  0,
			wantPasses: nil,
			wantFindings: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "hallucinated-pod-xyz",
					Message: notFoundFindingMessage,
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "hi*od",
					Message: notFoundFindingMessage,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store.reads.Store(0)
			var gotPasses []observedPass
			spyRule := &observingValidationRule{
				inner: NewLogExistenceRule(),
				onInspect: func(src *LogSource) {
					gotPasses = append(gotPasses, observedPass{
						LogCount:   len(src.Logs),
						HasTrigram: src.TrigramIndex != nil,
					})
				},
			}

			res, err := mgr.ValidateReport(context.Background(), []string{"insp-cold-sample"}, tc.report, spyRule)
			if err != nil {
				t.Fatalf("ValidateReport() unexpected error = %v", err)
			}
			if gotReads := store.reads.Load(); gotReads != tc.wantReads {
				t.Errorf("store reads = %d, want %d", gotReads, tc.wantReads)
			}
			if diff := cmp.Diff(tc.wantPasses, gotPasses); diff != "" {
				t.Errorf("observed cold passes mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantFindings, res.Findings); diff != "" {
				t.Errorf("Findings mismatch (-want +got):\n%s", diff)
			}
		})
	}

	// Performs a single full pass with TrigramIndex preserved when a custom rule requests a full scan.
	t.Run("custom rule requesting full scan loads all logs once with TrigramIndex preserved", func(t *testing.T) {
		store.reads.Store(0)
		var gotPasses []observedPass
		stubFinding := ValidationFinding{
			RuleID:  "full-scan-stub",
			Line:    1,
			Target:  "stub",
			Message: "stub finding",
		}
		spyRule := &observingValidationRule{
			inner: &stubValidationRule{
				id:       "full-scan-stub",
				findings: []ValidationFinding{stubFinding},
			},
			onInspect: func(src *LogSource) {
				gotPasses = append(gotPasses, observedPass{
					LogCount:   len(src.Logs),
					HasTrigram: src.TrigramIndex != nil,
				})
			},
		}

		res, err := mgr.ValidateReport(context.Background(), []string{"insp-cold-sample"}, "Stub report.", spyRule)
		if err != nil {
			t.Fatalf("ValidateReport() unexpected error = %v", err)
		}
		if gotReads := store.reads.Load(); gotReads != 1 {
			t.Errorf("store reads = %d, want 1", gotReads)
		}
		wantPasses := []observedPass{{LogCount: 520, HasTrigram: true}}
		if diff := cmp.Diff(wantPasses, gotPasses); diff != "" {
			t.Errorf("observed cold passes mismatch (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff([]ValidationFinding{stubFinding}, res.Findings); diff != "" {
			t.Errorf("Findings mismatch (-want +got):\n%s", diff)
		}
	})
}

// TestWorkbenchManager_ValidateReport_DiskTrigramReuse loads a persisted .trigram index from disk when RAM cache is empty and prunes absent tokens with zero archive reads.
func TestWorkbenchManager_ValidateReport_DiskTrigramReuse(t *testing.T) {
	server := inspectionserver.NewServer(t)
	store := registerValidationArchive(t, server, "insp-disk-tri", "Pod disk-pod-1 started", map[string]string{
		"pod": "disk-pod-1",
	})
	indexDir := t.TempDir()

	builderIndexMgr := NewInspectionIndexManager(server, indexDir)
	builderIndexMgr.StartAsyncIndexing(context.Background(), "insp-disk-tri")
	builderIndexMgr.Wait()
	store.reads.Store(0)

	coldIndexMgr := NewInspectionIndexManager(server, indexDir)
	t.Cleanup(coldIndexMgr.Wait)
	if _, cached := coldIndexMgr.GetCachedTrigramIndex("insp-disk-tri"); cached {
		t.Fatalf("GetCachedTrigramIndex() = true before disk load, want false")
	}
	coldMgr := NewWorkbenchManager(server, coldIndexMgr, 64*1024*1024)

	res, err := coldMgr.ValidateReport(context.Background(), []string{"insp-disk-tri"}, "Missing `hallucinated-disk-pod`.")
	if err != nil {
		t.Fatalf("ValidateReport() unexpected error = %v", err)
	}
	if gotReads := store.reads.Load(); gotReads != 0 {
		t.Errorf("store reads = %d, want 0 when disk .trigram prunes cold archive", gotReads)
	}
	wantFindings := []ValidationFinding{
		{
			RuleID:  RuleIDLogExistence,
			Line:    1,
			Target:  "hallucinated-disk-pod",
			Message: "Not found in inspection logs.",
		},
	}
	if diff := cmp.Diff(wantFindings, res.Findings); diff != "" {
		t.Errorf("Findings mismatch (-want +got):\n%s", diff)
	}
}

// TestWorkbenchManager_ValidateReport_NilIndexManagerFallback falls back to cold streaming when WorkbenchManager.indexManager is nil.
func TestWorkbenchManager_ValidateReport_NilIndexManagerFallback(t *testing.T) {
	server := inspectionserver.NewServer(t)
	store := registerValidationArchive(t, server, "insp-nil-idx", "Pod nil-idx-pod started", map[string]string{
		"pod": "nil-idx-pod",
	})
	mgr := &WorkbenchManager{
		entries:          make(map[string]*entry),
		inspectionServer: server,
		now:              time.Now,
	}

	res, err := mgr.ValidateReport(context.Background(), []string{"insp-nil-idx"}, "Found `nil-idx-pod`.")
	if err != nil {
		t.Fatalf("ValidateReport() unexpected error = %v", err)
	}
	if gotReads := store.reads.Load(); gotReads != 1 {
		t.Errorf("store reads = %d, want 1", gotReads)
	}
	if diff := cmp.Diff([]ValidationFinding(nil), res.Findings); diff != "" {
		t.Errorf("Findings mismatch (-want +got):\n%s", diff)
	}
}

// TestWorkbenchManager_ValidateReport_ColdSizeOrder reads the smaller cold archive first, preserves caller InspectionIDs order, and skips the larger archive once all spans resolve.
func TestWorkbenchManager_ValidateReport_ColdSizeOrder(t *testing.T) {
	server := inspectionserver.NewServer(t)
	largeEntries := make([]testLogEntry, 80)
	for i := range largeEntries {
		largeEntries[i] = testLogEntry{
			summary: fmt.Sprintf("Large archive filler event %03d with payload %s", i, strings.Repeat("x", 120)),
			fields: map[string]string{
				"pod":    fmt.Sprintf("large-pod-%03d", i),
				"detail": strings.Repeat(fmt.Sprintf("chunk-%03d-", i), 10),
			},
		}
	}
	largeStore := registerMultiLogValidationArchive(t, server, "insp-large", largeEntries)
	smallStore := registerValidationArchive(t, server, "insp-small", "Pod small-pod-1 started", map[string]string{
		"pod": "small-pod-1",
	})

	largeSize, err := largeStore.GetInspectionResultSizeInBytes()
	if err != nil {
		t.Fatalf("largeStore size error = %v", err)
	}
	smallSize, err := smallStore.GetInspectionResultSizeInBytes()
	if err != nil {
		t.Fatalf("smallStore size error = %v", err)
	}
	if smallSize >= largeSize {
		t.Fatalf("expected smallSize (%d) < largeSize (%d)", smallSize, largeSize)
	}

	mgr := newTestManager(t, server, 64*1024*1024)
	requestedIDs := []string{"insp-large", "insp-small"}
	res, err := mgr.ValidateReport(context.Background(), requestedIDs, "Observed `small-pod-1`.")
	if err != nil {
		t.Fatalf("ValidateReport() unexpected error = %v", err)
	}
	if diff := cmp.Diff(requestedIDs, res.InspectionIDs); diff != "" {
		t.Errorf("InspectionIDs mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]ValidationFinding(nil), res.Findings); diff != "" {
		t.Errorf("Findings mismatch (-want +got):\n%s", diff)
	}
	if gotSmallReads := smallStore.reads.Load(); gotSmallReads != 1 {
		t.Errorf("smallStore reads = %d, want 1", gotSmallReads)
	}
	if gotLargeReads := largeStore.reads.Load(); gotLargeReads != 0 {
		t.Errorf("largeStore reads = %d, want 0 (large archive should not be read)", gotLargeReads)
	}
}

// TestWorkbenchManager_ValidateReport_UnavailableColdSizeOrderedLast orders archives whose size lookup fails after archives with known sizes while preserving stable tie order.
func TestWorkbenchManager_ValidateReport_UnavailableColdSizeOrderedLast(t *testing.T) {
	server := inspectionserver.NewServer(t)
	knownStore := registerValidationArchive(t, server, "insp-known", "Pod known-pod", map[string]string{"pod": "known-pod"})
	errCountingStore := &countingResultStore{underlying: knownStore.underlying}
	server.RegisterImportedInspection("insp-err-size", &errorSizeResultStore{Store: errCountingStore}, typedmap.NewTypedMap().AsReadonly())

	mgr := newTestManager(t, server, 64*1024*1024)
	requestedIDs := []string{"insp-err-size", "insp-known"}
	res, err := mgr.ValidateReport(context.Background(), requestedIDs, "Observed `known-pod`.")
	if err != nil {
		t.Fatalf("ValidateReport() unexpected error: %v", err)
	}
	if diff := cmp.Diff(requestedIDs, res.InspectionIDs); diff != "" {
		t.Errorf("InspectionIDs mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]ValidationFinding(nil), res.Findings); diff != "" {
		t.Errorf("Findings mismatch (-want +got):\n%s", diff)
	}
	if gotKnownReads := knownStore.reads.Load(); gotKnownReads != 1 {
		t.Errorf("knownStore reads = %d, want 1", gotKnownReads)
	}
	if gotErrReads := errCountingStore.reads.Load(); gotErrReads != 0 {
		t.Errorf("errCountingStore reads = %d, want 0", gotErrReads)
	}

	ids := []string{"insp-missing-a", "insp-missing-b", "insp-known"}
	sortColdInspectionsBySize(ids, map[string]int{"insp-known": 100})
	want := []string{"insp-known", "insp-missing-a", "insp-missing-b"}
	if diff := cmp.Diff(want, ids); diff != "" {
		t.Errorf("sortColdInspectionsBySize() mismatch (-want +got):\n%s", diff)
	}
}

// TestWorkbenchManager_LoadLogs_ColdAndLoaded verifies LoadLogs loads only requested cold logs with styles and query metadata, omits missing IDs without error, skips archive reads on empty sets, and serves loaded workbenches without re-reading.
func TestWorkbenchManager_LoadLogs_ColdAndLoaded(t *testing.T) {
	server := inspectionserver.NewServer(t)
	store := registerMultiLogValidationArchive(t, server, "insp-cold", []testLogEntry{
		{
			summary: "first summary",
			fields: map[string]string{
				"insertId":  "ins-1",
				"timestamp": "2026-10-01T10:00:00Z",
			},
		},
		{
			summary: "second summary",
			fields: map[string]string{
				"auditID": "aud-2",
			},
		},
	})
	mgr := newTestManager(t, server, 64*1024*1024)

	emptySrc, emptyErr := mgr.LoadLogs(context.Background(), "insp-cold", roaring.New())
	readsAfterEmpty := store.reads.Load()
	coldSrc, coldErr := mgr.LoadLogs(context.Background(), "insp-cold", roaring.BitmapOf(2, 999))
	readsAfterCold := store.reads.Load()
	_, missingInspErr := mgr.LoadLogs(context.Background(), "insp-missing", roaring.BitmapOf(1))
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, canceledErr := mgr.LoadLogs(canceledCtx, "insp-cold", roaring.BitmapOf(1))
	wbLoaded := setupTimelineLogsTestWorkbench(t)
	loadedHandle := newLoadHandle()
	loadedHandle.finish(wbLoaded, nil)
	mgr.entries["insp-loaded"] = &entry{
		load: loadedHandle,
	}
	loadedSrc, loadedErr := mgr.LoadLogs(context.Background(), "insp-loaded", roaring.BitmapOf(1))

	if emptyErr != nil {
		t.Fatalf("empty LoadLogs() unexpected error = %v", emptyErr)
	}
	if readsAfterEmpty != 0 {
		t.Errorf("reads after empty LoadLogs() = %d, want 0", readsAfterEmpty)
	}
	if emptySrc.LookupLog(1) != nil {
		t.Errorf("empty LoadLogs() LookupLog(1) = %v, want nil", emptySrc.LookupLog(1))
	}
	if coldErr != nil {
		t.Fatalf("cold LoadLogs() unexpected error = %v", coldErr)
	}
	if readsAfterCold != 1 {
		t.Errorf("reads after cold LoadLogs() = %d, want 1", readsAfterCold)
	}
	if coldSrc.LookupLog(1) != nil {
		t.Errorf("cold LoadLogs() LookupLog(1) = %v, want nil for unrequested log", coldSrc.LookupLog(1))
	}
	if coldSrc.LookupLog(999) != nil {
		t.Errorf("cold LoadLogs() LookupLog(999) = %v, want nil for missing log", coldSrc.LookupLog(999))
	}
	if coldSrc.LoadedIDs() != nil {
		t.Errorf("cold LoadLogs() LoadedIDs() = %v, want nil without trigram", coldSrc.LoadedIDs())
	}
	gotMeta, gotMetaOK := coldSrc.LogQueryMetadata(2)
	wantMeta := LogQueryMetadata{
		AuditID: "aud-2",
		Time:    time.Date(2026, 10, 1, 10, 0, 1, 0, time.UTC),
	}
	if !gotMetaOK {
		t.Fatalf("coldSrc.LogQueryMetadata(2) ok = false, want true")
	}
	if diff := cmp.Diff(wantMeta, gotMeta); diff != "" {
		t.Errorf("coldSrc.LogQueryMetadata(2) mismatch (-want +got):\n%s", diff)
	}
	gotDetail, detailErr := coldSrc.RawLogDetail(2)
	if detailErr != nil {
		t.Fatalf("coldSrc.RawLogDetail(2) unexpected error = %v", detailErr)
	}
	if gotDetail.Summary != "second summary" {
		t.Errorf("RawLogDetail(2).Summary = %q, want %q", gotDetail.Summary, "second summary")
	}
	if gotDetail.LogType == "" {
		t.Errorf("RawLogDetail(2).LogType is empty, want resolved style log type")
	}
	if gotDetail.Severity == nil {
		t.Errorf("RawLogDetail(2).Severity = nil, want resolved severity")
	}
	if !strings.Contains(gotDetail.YAMLBody, "aud-2") {
		t.Errorf("RawLogDetail(2).YAMLBody = %q, want aud-2", gotDetail.YAMLBody)
	}
	if _, err := coldSrc.RawLogDetail(999); !errors.Is(err, ErrLogNotFound) {
		t.Errorf("coldSrc.RawLogDetail(999) err = %v, want ErrLogNotFound", err)
	}
	if _, ok := coldSrc.LogQueryMetadata(999); ok {
		t.Errorf("coldSrc.LogQueryMetadata(999) ok = true, want false")
	}
	zeroSlotSrc := &LogSource{
		Logs: []cel.LogData{{}},
	}
	if _, ok := zeroSlotSrc.LogQueryMetadata(1); ok {
		t.Errorf("zeroSlotSrc.LogQueryMetadata(1) ok = true, want false")
	}
	if !errors.Is(missingInspErr, ErrInspectionNotFound) {
		t.Errorf("missing inspection LoadLogs() err = %v, want ErrInspectionNotFound", missingInspErr)
	}
	if !errors.Is(canceledErr, context.Canceled) {
		t.Errorf("canceled LoadLogs() err = %v, want context.Canceled", canceledErr)
	}
	if loadedErr != nil {
		t.Fatalf("loaded LoadLogs() unexpected error = %v", loadedErr)
	}
	if loadedSrc.LookupLog(1) == nil {
		t.Errorf("loaded LoadLogs() LookupLog(1) = nil, want log 1")
	}
}

func BenchmarkValidateReportColdTrigram(b *testing.B) {
	server := inspectionserver.NewServer(b)
	const totalLogs = 2000
	entries := make([]testLogEntry, totalLogs)
	for i := range totalLogs {
		entries[i] = testLogEntry{
			summary: fmt.Sprintf("Pod common-frontend-pod reconciled iteration-%04d in default", i),
			fields: map[string]string{
				"namespace": "default",
				"pod":       "common-frontend-pod",
				"insertId":  fmt.Sprintf("bench-insert-%04d", i),
				"message":   fmt.Sprintf("reconciled workload state %04d", i),
			},
		}
	}
	registerMultiLogValidationArchive(b, server, "insp-bench", entries)
	indexMgr := NewInspectionIndexManager(server, b.TempDir())
	b.Cleanup(indexMgr.Wait)
	indexMgr.StartAsyncIndexing(context.Background(), "insp-bench")
	indexMgr.Wait()

	mgr := NewWorkbenchManager(server, indexMgr, 64*1024*1024)
	report := strings.Join([]string{
		"Observed `common-frontend-pod` in `default` (`bench-insert-0005`, `bench-insert-1999`).",
		"Short spans `0`, `2`, `OK`, `v1` and absent `hallucinated-pod-alpha`, `hallucinated-pod-beta`.",
	}, "\n")

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		res, err := mgr.ValidateReport(context.Background(), []string{"insp-bench"}, report)
		if err != nil {
			b.Fatalf("ValidateReport() unexpected error = %v", err)
		}
		if len(res.Findings) != 2 {
			b.Fatalf("len(Findings) = %d, want 2", len(res.Findings))
		}
	}
}

// TestReportValidationResult_SeverityCounts verifies ErrorCount treats empty severity as error while WarningCount counts only warning findings.
func TestReportValidationResult_SeverityCounts(t *testing.T) {
	res := &ReportValidationResult{
		Findings: []ValidationFinding{
			{
				RuleID: "r1",
			},
			{
				RuleID:   "r2",
				Severity: ValidationSeverityError,
			},
			{
				RuleID:   "r3",
				Severity: ValidationSeverityWarning,
			},
		},
	}

	gotErrors := res.ErrorCount()
	gotWarnings := res.WarningCount()

	if gotErrors != 2 {
		t.Errorf("ErrorCount() = %d, want 2", gotErrors)
	}
	if gotWarnings != 1 {
		t.Errorf("WarningCount() = %d, want 1", gotWarnings)
	}
}
