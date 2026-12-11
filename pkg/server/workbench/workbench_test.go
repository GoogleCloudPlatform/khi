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
	"errors"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	khifile "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

// The following severity definitions emulate the style chunk of a loaded inspection in the tests of this package.
var (
	testSeverityInfo    = &khifilev6.Severity{Id: proto.Uint32(1), Label: proto.String("INFO"), Order: proto.Int32(1)}
	testSeverityWarning = &khifilev6.Severity{Id: proto.Uint32(2), Label: proto.String("WARNING"), Order: proto.Int32(2)}
	testSeverityError   = &khifilev6.Severity{Id: proto.Uint32(3), Label: proto.String("ERROR"), Order: proto.Int32(3)}
	testSeverityFatal   = &khifilev6.Severity{Id: proto.Uint32(4), Label: proto.String("FATAL"), Order: proto.Int32(4)}
)

// newTestIndexedWorkbench returns a workbench whose search index, style maps, and log-timeline index are built from the given data.
func newTestIndexedWorkbench(logs []cel.LogData, timelines []*cel.TimelineData, severities []*khifilev6.Severity) *Workbench {
	wb := NewWorkbench("wb-test", "test-inspection")
	timelineMap := make(map[uint32]*cel.TimelineData, len(timelines))
	for _, tl := range timelines {
		timelineMap[tl.ID] = tl
	}
	severityRanks := make(map[uint32]uint32, len(severities))
	for _, s := range severities {
		severityRanks[s.GetId()] = uint32(s.GetOrder())
	}
	wb.searchIndex = &SearchIndex{
		InternPool:  wb.internPool,
		Logs:        logs,
		Timelines:   timelines,
		TimelineMap: timelineMap,
		StyleResolver: &cel.SimpleStyleResolver{
			LogTypes:   map[uint32]string{1: "k8s-event"},
			Severities: severityRanks,
		},
		LogTimelineIndex: NewLogTimelineCSRIndex(uint32(len(logs)), timelines),
	}
	wb.styleChunk = &khifilev6.TimelineStyleChunk{
		Severities: severities,
	}
	wb.styles = wb.buildStyleMaps()
	return wb
}

func TestWorkbench_Lifecycle(t *testing.T) {
	wb := NewWorkbench("user-session-1", "inspection-100")

	if got := wb.ID(); got != "user-session-1" {
		t.Errorf("ID() = %q, want %q", got, "user-session-1")
	}

	if got := wb.InspectionID(); got != "inspection-100" {
		t.Errorf("InspectionID() = %q, want %q", got, "inspection-100")
	}

	if wb.IsClosed() {
		t.Errorf("expected new workbench not to be closed")
	}

	// Close marks as closed
	wb.Close()
	if !wb.IsClosed() {
		t.Errorf("expected workbench to be closed after Close()")
	}
}

func TestWorkbench_ReadStructYAMLs(t *testing.T) {
	str1ID := uint32(1)
	str1Val := "message"
	str2ID := uint32(2)
	str2Val := "hello world"
	str3ID := uint32(3)
	str3Val := "second message"

	fs1ID := uint32(1)
	struct1ID := uint32(1)
	struct2ID := uint32(2)

	chunk := &khifilev6.InterningPoolChunk{
		Strings: []*khifilev6.InternString{
			{Id: &str1ID, Value: &str1Val},
			{Id: &str2ID, Value: &str2Val},
			{Id: &str3ID, Value: &str3Val},
		},
		FieldPathSets: []*khifilev6.InternFieldPathSet{
			{Id: &fs1ID, FieldPathStringIds: []uint32{str1ID}},
		},
		Structs: []*khifile.InternedStruct{
			{
				Id:             &struct1ID,
				FieldPathSetId: &fs1ID,
				Values: []*khifile.InternedValue{
					{Kind: &khifile.InternedValue_StringValue{StringValue: str2ID}},
				},
			},
			{
				Id:             &struct2ID,
				FieldPathSetId: &fs1ID,
				Values: []*khifile.InternedValue{
					{Kind: &khifile.InternedValue_StringValue{StringValue: str3ID}},
				},
			},
		},
	}

	testCases := []struct {
		name      string
		setupWb   func() *Workbench
		structIDs []uint32
		wantErrIs error
		wantYAMLs map[uint32]string
	}{
		{
			name: "successfully decodes multiple structs to YAML",
			setupWb: func() *Workbench {
				wb := NewWorkbench("wb-1", "insp-1")
				wb.internPool.IngestChunk(chunk)
				return wb
			},
			structIDs: []uint32{struct1ID, struct2ID},
			wantYAMLs: map[uint32]string{
				struct1ID: "message: hello world\n",
				struct2ID: "message: second message\n",
			},
		},
		{
			name: "successfully decodes struct with multi-chunk ingestion",
			setupWb: func() *Workbench {
				wb := NewWorkbench("wb-1", "insp-1")
				c1 := &khifilev6.InterningPoolChunk{Strings: chunk.Strings}
				c2 := &khifilev6.InterningPoolChunk{FieldPathSets: chunk.FieldPathSets}
				c3 := &khifilev6.InterningPoolChunk{Structs: chunk.Structs}
				wb.internPool.IngestChunk(c1)
				wb.internPool.IngestChunk(c2)
				wb.internPool.IngestChunk(c3)
				return wb
			},
			structIDs: []uint32{struct1ID},
			wantYAMLs: map[uint32]string{
				struct1ID: "message: hello world\n",
			},
		},
		{
			name: "skips non-existent struct ID gracefully",
			setupWb: func() *Workbench {
				wb := NewWorkbench("wb-1", "insp-1")
				wb.internPool.IngestChunk(chunk)
				return wb
			},
			structIDs: []uint32{struct1ID, 999, 0},
			wantYAMLs: map[uint32]string{
				struct1ID: "message: hello world\n",
			},
		},
		{
			name: "returns empty map when intern pool is empty",
			setupWb: func() *Workbench {
				return NewWorkbench("wb-1", "insp-1")
			},
			structIDs: []uint32{struct1ID},
			wantYAMLs: map[uint32]string{},
		},
		{
			name: "returns ErrWorkbenchClosed when workbench is closed",
			setupWb: func() *Workbench {
				wb := NewWorkbench("wb-1", "insp-1")
				wb.internPool.IngestChunk(chunk)
				wb.Close()
				return wb
			},
			structIDs: []uint32{struct1ID},
			wantErrIs: ErrWorkbenchClosed,
		},
		{
			name: "successfully decodes structs on-demand from intern pool when searchIndex is initialized",
			setupWb: func() *Workbench {
				wb := NewWorkbench("wb-1", "insp-1")
				wb.internPool.IngestChunk(chunk)
				wb.searchIndex = &SearchIndex{
					InternPool: wb.internPool,
				}
				return wb
			},
			structIDs: []uint32{struct1ID},
			wantYAMLs: map[uint32]string{
				struct1ID: "message: hello world\n",
			},
		},
		{
			name: "handles empty structIDs slice",
			setupWb: func() *Workbench {
				return NewWorkbench("wb-1", "insp-1")
			},
			structIDs: []uint32{},
			wantYAMLs: map[uint32]string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			wb := tc.setupWb()
			gotYAMLs, err := wb.ReadStructYAMLs(tc.structIDs)
			if tc.wantErrIs != nil {
				if !errors.Is(err, tc.wantErrIs) {
					t.Fatalf("ReadStructYAMLs(%v) error = %v, want %v", tc.structIDs, err, tc.wantErrIs)
				}
				return
			}
			if err != nil {
				t.Fatalf("ReadStructYAMLs(%v) unexpected error = %v", tc.structIDs, err)
			}
			if diff := cmp.Diff(tc.wantYAMLs, gotYAMLs); diff != "" {
				t.Errorf("ReadStructYAMLs(%v) YAML mismatch (-want +got):\n%s", tc.structIDs, diff)
			}
		})
	}
}

func TestWorkbench_GetTimelineIDsForLogs(t *testing.T) {
	testCases := []struct {
		name      string
		setupWb   func() *Workbench
		logIDs    []uint32
		wantMap   map[uint32][]uint32
		wantErrIs error
	}{
		{
			name: "returns ErrWorkbenchClosed when workbench is closed",
			setupWb: func() *Workbench {
				wb := NewWorkbench("wb-closed", "insp-1")
				wb.Close()
				return wb
			},
			logIDs:    []uint32{1, 2},
			wantErrIs: ErrWorkbenchClosed,
		},
		{
			name: "returns empty map when searchIndex is not set",
			setupWb: func() *Workbench {
				return NewWorkbench("wb-1", "insp-1")
			},
			logIDs: []uint32{1, 2},
			wantMap: map[uint32][]uint32{
				1: {},
				2: {},
			},
		},
		{
			name: "returns timeline IDs from search index CSR",
			setupWb: func() *Workbench {
				wb := NewWorkbench("wb-1", "insp-1")
				csr := NewLogTimelineCSRIndex(10, []*cel.TimelineData{
					{
						ID:     100,
						Events: []cel.EventInfo{{LogID: 1}, {LogID: 2}},
					},
					{
						ID:     200,
						Events: []cel.EventInfo{{LogID: 2}},
					},
				})
				wb.searchIndex = &SearchIndex{
					LogTimelineIndex: csr,
				}
				return wb
			},
			logIDs: []uint32{1, 2, 3, 0},
			wantMap: map[uint32][]uint32{
				1: {100},
				2: {100, 200},
				3: {},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			wb := tc.setupWb()
			gotMap, err := wb.GetTimelineIDsForLogs(tc.logIDs)
			if tc.wantErrIs != nil {
				if !errors.Is(err, tc.wantErrIs) {
					t.Fatalf("GetTimelineIDsForLogs(%v) error = %v, want %v", tc.logIDs, err, tc.wantErrIs)
				}
				return
			}
			if err != nil {
				t.Fatalf("GetTimelineIDsForLogs(%v) unexpected error = %v", tc.logIDs, err)
			}
			if diff := cmp.Diff(tc.wantMap, gotMap); diff != "" {
				t.Errorf("GetTimelineIDsForLogs(%v) mismatch (-want +got):\n%s", tc.logIDs, diff)
			}
		})
	}
}

// TestWorkbench_EstimatedMemoryBytes verifies that EstimatedMemoryBytes accurately totals indexed logs, timelines, CSR index, style and metadata chunks, caches the value, and resets to 0 on Close.
func TestWorkbench_EstimatedMemoryBytes(t *testing.T) {
	testCases := []struct {
		name    string
		buildWb func(t *testing.T) (*Workbench, int64, bool)
	}{
		// Reports zero bytes for an empty workbench without ingested data.
		{
			name: "empty workbench reports zero bytes",
			buildWb: func(_ *testing.T) (*Workbench, int64, bool) {
				return NewWorkbench("wb-empty", "insp-empty"), 0, false
			},
		},
		// Totals logs, timelines, events, revisions, child IDs, CSR index, style chunk, and metadata chunks accurately.
		{
			name: "indexed workbench reports exact memory footprint",
			buildWb: func(_ *testing.T) (*Workbench, int64, bool) {
				logs := []cel.LogData{
					{ID: 1, Timestamp: 1000},
					{ID: 2, Timestamp: 2000},
				}
				tl := &cel.TimelineData{
					ID:           1,
					Name:         "default/pod-a",
					TimelineType: "pod",
					Events:       []cel.EventInfo{{LogID: 1, Timestamp: 1000}},
					Revisions:    []cel.RevisionInfo{{LogID: 2, ChangedTime: 2000}},
					ChildrenIDs:  []uint32{2, 3},
				}
				wb := newTestIndexedWorkbench(logs, []*cel.TimelineData{tl}, []*khifilev6.Severity{testSeverityInfo})
				metaChunk := &khifilev6.MetadataChunk{
					Metadata: []*khifilev6.MetadataItem{
						{
							Payload: &khifilev6.MetadataItem_Header{
								Header: &khifilev6.HeaderMetadata{InspectionName: proto.String("cluster-a")},
							},
						},
					},
				}
				wb.metadataChunks = []*khifilev6.MetadataChunk{metaChunk}

				csr := wb.searchIndex.LogTimelineIndex
				wantSearch := int64(cap(logs))*int64(unsafe.Sizeof(cel.LogData{})) +
					int64(cap(wb.searchIndex.Timelines))*8 +
					int64(len(wb.searchIndex.TimelineMap))*32 +
					int64(unsafe.Sizeof(cel.TimelineData{})) +
					int64(len(tl.Name)) +
					int64(len(tl.TimelineType)) +
					int64(cap(tl.Events))*int64(unsafe.Sizeof(cel.EventInfo{})) +
					int64(cap(tl.Revisions))*int64(unsafe.Sizeof(cel.RevisionInfo{})) +
					int64(cap(tl.ChildrenIDs))*4 +
					int64(cap(csr.offsets)+cap(csr.timelineIDs))*4
				want := wantSearch + int64(proto.Size(wb.styleChunk)) + int64(proto.Size(metaChunk))
				return wb, want, false
			},
		},
		// Clears cached memory estimate and reports zero bytes once Close releases all in-memory references.
		{
			name: "closed workbench clears cached estimate and reports zero bytes",
			buildWb: func(t *testing.T) (*Workbench, int64, bool) {
				wb := newTestIndexedWorkbench(
					[]cel.LogData{{ID: 1, Timestamp: 1000}},
					[]*cel.TimelineData{{ID: 1, Name: "default/pod-a"}},
					[]*khifilev6.Severity{testSeverityInfo},
				)
				if before := wb.EstimatedMemoryBytes(); before <= 0 {
					t.Fatalf("EstimatedMemoryBytes() before Close = %d, want > 0", before)
				}
				wb.Close()
				return wb, 0, true
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			wb, want, wantClosedZeroCache := tc.buildWb(t)

			got := wb.EstimatedMemoryBytes()

			if got != want {
				t.Errorf("EstimatedMemoryBytes() = %d, want %d", got, want)
			}
			if wantClosedZeroCache && wb.estimatedMemoryBytes != 0 {
				t.Errorf("wb.estimatedMemoryBytes after Close = %d, want 0", wb.estimatedMemoryBytes)
			}
		})
	}
}

// TestWorkbench_JobManagers_TimeoutsAndSupersede verifies filter and masked-export job managers retain 15s abandonTimeout, 1m retentionTTL, and supersede mode.
func TestWorkbench_JobManagers_TimeoutsAndSupersede(t *testing.T) {
	var start time.Time
	var filterActiveExp, filterDoneExp, maskActiveExp, maskDoneExp time.Time
	var filterCanceled, maskCanceled bool

	synctest.Test(t, func(t *testing.T) {
		wb := NewWorkbench("wb-jobs", "insp-jobs")
		defer wb.Close()
		start = time.Now()

		filter1, err := wb.FilterJobManager().Poll(context.Background(), "", 0, func(ctx context.Context, _ func(*apiv1.FilterProgress) error) (*apiv1.FilterResult, error) {
			<-ctx.Done()
			filterCanceled = true
			return nil, ctx.Err()
		})
		if err != nil {
			t.Fatalf("FilterJobManager().Poll(1) failed: %v", err)
		}
		filterActiveExp = wb.FilterJobManager().Expirations()[filter1.JobID]
		filter2, err := wb.FilterJobManager().Poll(context.Background(), "", time.Second, func(ctx context.Context, _ func(*apiv1.FilterProgress) error) (*apiv1.FilterResult, error) {
			return &apiv1.FilterResult{}, nil
		})
		if err != nil {
			t.Fatalf("FilterJobManager().Poll(2) failed: %v", err)
		}
		filterDoneExp = wb.FilterJobManager().Expirations()[filter2.JobID]

		mask1, err := wb.MaskedExportJobManager().Poll(context.Background(), "", 0, func(ctx context.Context, _ func(*apiv1.MaskedInspectionProgress) error) (*apiv1.MaskedInspectionResult, error) {
			<-ctx.Done()
			maskCanceled = true
			return nil, ctx.Err()
		})
		if err != nil {
			t.Fatalf("MaskedExportJobManager().Poll(1) failed: %v", err)
		}
		maskActiveExp = wb.MaskedExportJobManager().Expirations()[mask1.JobID]
		mask2, err := wb.MaskedExportJobManager().Poll(context.Background(), "", time.Second, func(ctx context.Context, _ func(*apiv1.MaskedInspectionProgress) error) (*apiv1.MaskedInspectionResult, error) {
			return &apiv1.MaskedInspectionResult{}, nil
		})
		if err != nil {
			t.Fatalf("MaskedExportJobManager().Poll(2) failed: %v", err)
		}
		maskDoneExp = wb.MaskedExportJobManager().Expirations()[mask2.JobID]
		synctest.Wait()
	})

	want := [2]struct {
		Active   time.Time
		Done     time.Time
		Canceled bool
	}{
		{Active: start.Add(15 * time.Second).Add(time.Minute), Done: start.Add(time.Minute), Canceled: true},
		{Active: start.Add(15 * time.Second).Add(time.Minute), Done: start.Add(time.Minute), Canceled: true},
	}
	got := [2]struct {
		Active   time.Time
		Done     time.Time
		Canceled bool
	}{
		{Active: filterActiveExp, Done: filterDoneExp, Canceled: filterCanceled},
		{Active: maskActiveExp, Done: maskDoneExp, Canceled: maskCanceled},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("workbench job managers mismatch (-want +got):\n%s", diff)
	}
}
