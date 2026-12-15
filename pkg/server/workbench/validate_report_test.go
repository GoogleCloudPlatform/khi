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

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/summary"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
	corecontract "github.com/GoogleCloudPlatform/khi/pkg/task/core/contract"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/inspectionserver"
)

type stubValidationRule struct {
	id          string
	description string
	findings    []ValidationFinding
	gotContext  ValidationContext
}

type stubValidationSession struct {
	findings []ValidationFinding
}

type countingResultStore struct {
	underlying inspectioncore.Store
	reads      atomic.Int32
}

var (
	_ ValidationRule       = (*stubValidationRule)(nil)
	_ ValidationSession    = (*stubValidationSession)(nil)
	_ inspectioncore.Store = (*countingResultStore)(nil)
)

func (r *stubValidationRule) ID() string          { return r.id }
func (r *stubValidationRule) Description() string { return r.description }
func (r *stubValidationRule) NewSession(_ string, vctx ValidationContext) ValidationSession {
	r.gotContext = vctx
	return &stubValidationSession{findings: r.findings}
}

func (s *stubValidationSession) Inspect(_ context.Context, _ *LogSource) error {
	return nil
}

func (s *stubValidationSession) HasUnresolved() bool {
	return len(s.findings) > 0
}

func (s *stubValidationSession) CandidateLogs(_ *cel.TrigramIndex) (*roaring.Bitmap, bool) {
	return nil, true
}

func (s *stubValidationSession) Finalize() []ValidationFinding {
	return s.findings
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

func registerValidationArchiveWithMetadata(
	t *testing.T,
	server *coreinspection.InspectionTaskServer,
	inspectionID string,
	summaryText string,
	fields map[string]string,
	meta *typedmap.ReadonlyTypedMap,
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
		Summary:   summaryText,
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
	server.RegisterImportedInspection(inspectionID, counting, meta)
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

			validator := NewReportValidator(tc.report, ValidationContext{}, tc.rules...)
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
			report:        "Pods `pod-alpha` (`alpha111`), `pod-beta` (`beta222`), and composite `ns-alpha/pod-beta`.",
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

	t.Run("nil inspectionServer returns error", func(t *testing.T) {
		mgr := &WorkbenchManager{}
		_, err := mgr.ValidateReport(context.Background(), []string{"insp-alpha"}, "Pod `pod-alpha`.")
		if err == nil {
			t.Fatal("ValidateReport() error = nil, want error")
		}
		if !strings.Contains(err.Error(), "inspection server is not available") {
			t.Errorf("ValidateReport() error = %q, want substring %q", err.Error(), "inspection server is not available")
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
			src, err := loadLogSourceFromReader(context.Background(), "insp-filter", bytes.NewReader(archiveBytes), tc.filter)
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
}

// TestWorkbenchManager_ValidateReport_MetadataAndTimeRange verifies ValidationContext extraction from HeaderMetadata, summary collector, and FilterVocabularyMetadata, including zero cold-archive reads when all spans are grounded upfront.
func TestWorkbenchManager_ValidateReport_MetadataAndTimeRange(t *testing.T) {
	server := inspectionserver.NewServer(t)

	formTask := coretask.DefineConstant[any](
		taskid.NewDefaultImplementationID[any]("form-cluster-name"),
		"ok",
		inspectioncore.NewFormTaskLabelOpt("Cluster Name", "Form field"),
	)
	taskGraph := coretask.NewResolvedTaskSet([]coretask.UntypedTask{formTask}, nil, nil)
	collector := summary.NewCollector(taskGraph)
	metaMap := typedmap.NewTypedMap()
	typedmap.Set(metaMap, summary.MetadataKey, collector)
	formCtx := khictx.WithValue(context.Background(), inspectionmetadata.MapContextKey, metaMap.AsReadonly())
	formCtx = khictx.WithValue(formCtx, corecontract.TaskImplementationIDContextKey, formTask.UntypedID())
	summary.SetCoreLabel(formCtx, "clusterName", "prod-cluster-east")
	summary.SetCoreLabel(formCtx, "projectId", "my-gcp-project")
	summary.SetProperty(formCtx, "duration", "2h")

	start := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	header := &inspectionmetadata.HeaderMetadata{
		InspectionName:       "prod-east-incident",
		InspectionType:       "Google Kubernetes Engine",
		SuggestedFileName:    "prod-east-incident.khi",
		StartTimeUnixSeconds: start.Unix(),
		EndTimeUnixSeconds:   end.Unix(),
	}
	typedmap.Set(metaMap, inspectionmetadata.HeaderMetadataKey, header)

	vocab := inspectionmetadata.NewFilterVocabularyMetadata()
	vocab.Set(inspectionmetadata.FilterVocabulary{
		LogTypes: []string{"k8s audit", "gke audit"},
		TimelineTypes: []inspectionmetadata.TimelineTypeVocabulary{
			{
				Label: "Control Plane",
			},
		},
	})
	typedmap.Set(metaMap, inspectionmetadata.FilterVocabularyMetadataKey, vocab)

	// RegisterImportedInspection overwrites SuggestedFileName, so populate it again after registration.
	store := registerValidationArchiveWithMetadata(t, server, "insp-meta", "Pod pod-meta started", map[string]string{
		"pod": "pod-meta",
	}, metaMap.AsReadonly())
	header.SuggestedFileName = "prod-east-incident.khi"

	mgr := newTestManager(t, server, 64*1024*1024)

	testCases := []struct {
		name         string
		report       string
		wantReads    int32
		wantFindings []ValidationFinding
	}{
		// Grounds inspection ID, header fields, summary labels/properties, filter vocabulary, KHI vocabulary, URLs, and in-window timestamps without reading the cold archive.
		{
			name: "grounds metadata vocabulary and in-window timestamps with zero cold reads",
			report: strings.Join([]string{
				"Inspection `insp-meta` (`prod-east-incident`, `Google Kubernetes Engine`, `prod-east-incident.khi`).",
				"Cluster `prod-cluster-east` in `my-gcp-project` duration `2h`, logType `k8s audit`, timeline `Control Plane` (`control plane`).",
				"Window `2026-10-01T10:00:00Z` to `2026-10-01T12:00:00Z`, range `10:15Z–11:45Z`, URL `/session/0?inspectionId=insp-meta` and `khi://inspections/insp-meta`.",
			}, "\n"),
			wantReads:    0,
			wantFindings: nil,
		},
		// Flags unknown inspection IDs, out-of-window timestamps, and ungrounded pod names even when metadata is populated.
		{
			name:      "flags unknown inspection ID and out-of-window timestamp",
			report:    "Valid `insp-meta` and `pod-meta`, invalid `inspection-999` and `2026-10-01T13:00:00Z`.",
			wantReads: 1,
			wantFindings: []ValidationFinding{
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "2026-10-01T13:00:00Z",
					Message: "Not found in inspection logs and outside the checked inspection time range.",
				},
				{
					RuleID:  RuleIDLogExistence,
					Line:    1,
					Target:  "inspection-999",
					Message: "Not found in inspection logs.",
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store.reads.Store(0)

			res, err := mgr.ValidateReport(context.Background(), []string{"insp-meta"}, tc.report)
			if err != nil {
				t.Fatalf("ValidateReport() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.wantFindings, res.Findings); diff != "" {
				t.Errorf("Findings mismatch (-want +got):\n%s", diff)
			}
			if gotReads := store.reads.Load(); gotReads != tc.wantReads {
				t.Errorf("store reads = %d, want %d", gotReads, tc.wantReads)
			}
		})
	}
}

// TestWorkbenchManager_ValidateReport_ValidationContextExtraction verifies metadata term deduplication, blank trimming, nil metadata guards, and strict HeaderMetadata time window boundaries.
func TestWorkbenchManager_ValidateReport_ValidationContextExtraction(t *testing.T) {
	server := inspectionserver.NewServer(t)

	// Metadata map with explicit typed nil pointers exercises nil-value guards on each metadata extractor.
	nilEntriesMap := typedmap.NewTypedMap()
	typedmap.Set(nilEntriesMap, inspectionmetadata.HeaderMetadataKey, (*inspectionmetadata.HeaderMetadata)(nil))
	typedmap.Set(nilEntriesMap, summary.MetadataKey, (*summary.Collector)(nil))
	typedmap.Set(nilEntriesMap, inspectionmetadata.FilterVocabularyMetadataKey, (*inspectionmetadata.FilterVocabularyMetadata)(nil))
	registerValidationArchiveWithMetadata(t, server, "insp-nil-entries", "Pod p1", map[string]string{"pod": "p1"}, nilEntriesMap.AsReadonly())

	// Zero-start header (Start == 0, End > 0) and reversed header (End < Start) must not produce TimeRanges.
	zeroStartMap := typedmap.NewTypedMap()
	zeroStartHeader := &inspectionmetadata.HeaderMetadata{
		InspectionName:       "  shared-name  ",
		InspectionType:       "Google Kubernetes Engine",
		StartTimeUnixSeconds: 0,
		EndTimeUnixSeconds:   1000,
	}
	typedmap.Set(zeroStartMap, inspectionmetadata.HeaderMetadataKey, zeroStartHeader)
	registerValidationArchiveWithMetadata(t, server, "insp-zero-start", "Pod p2", map[string]string{"pod": "p2"}, zeroStartMap.AsReadonly())
	zeroStartHeader.SuggestedFileName = "   "

	reversedMap := typedmap.NewTypedMap()
	reversedHeader := &inspectionmetadata.HeaderMetadata{
		InspectionName:       "shared-name",
		InspectionType:       "",
		StartTimeUnixSeconds: 2000,
		EndTimeUnixSeconds:   1000,
	}
	typedmap.Set(reversedMap, inspectionmetadata.HeaderMetadataKey, reversedHeader)
	registerValidationArchiveWithMetadata(t, server, "insp-reversed", "Pod p3", map[string]string{"pod": "p3"}, reversedMap.AsReadonly())
	reversedHeader.SuggestedFileName = ""

	// Point-in-time window (Start > 0 && End == Start) must produce a valid single-instant TimeRange.
	pointTS := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	pointMap := typedmap.NewTypedMap()
	pointHeader := &inspectionmetadata.HeaderMetadata{
		InspectionName:       "point-insp",
		InspectionType:       "Google Kubernetes Engine",
		StartTimeUnixSeconds: pointTS.Unix(),
		EndTimeUnixSeconds:   pointTS.Unix(),
	}
	typedmap.Set(pointMap, inspectionmetadata.HeaderMetadataKey, pointHeader)
	registerValidationArchiveWithMetadata(t, server, "insp-point", "Pod p4", map[string]string{"pod": "p4"}, pointMap.AsReadonly())
	pointHeader.SuggestedFileName = "point-insp.khi"

	mgr := newTestManager(t, server, 64*1024*1024)
	captureRule := &stubValidationRule{
		id:          "capture-rule",
		description: "Captures ValidationContext.",
	}
	ids := []string{"insp-nil-entries", "insp-zero-start", "insp-reversed", "insp-point"}
	if _, err := mgr.ValidateReport(context.Background(), ids, "Report text.", captureRule); err != nil {
		t.Fatalf("ValidateReport() unexpected error = %v", err)
	}

	wantVctx := ValidationContext{
		InspectionIDs: ids,
		MetadataTerms: []string{
			"shared-name",
			"Google Kubernetes Engine",
			"shared-name(1)",
			"point-insp",
			"point-insp.khi",
		},
		TimeRanges: []TimeRange{
			{
				Start: pointTS,
				End:   pointTS,
			},
		},
	}
	if diff := cmp.Diff(wantVctx, captureRule.gotContext); diff != "" {
		t.Errorf("ValidationContext mismatch (-want +got):\n%s", diff)
	}
}
