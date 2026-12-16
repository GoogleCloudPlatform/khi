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
	"fmt"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

const testLogBodyYAML = `apiVersion: v1
kind: Event
message: Container nginx was OOMKilled
`

func setupTimelineLogsTestWorkbench(t *testing.T) *Workbench {
	t.Helper()
	wb := setupSearchLogsTestWorkbench()

	pool := khifilev6model.NewTestInternPool(id.NewGenerator())
	for i := range wb.searchIndex.Logs {
		l := &wb.searchIndex.Logs[i]
		l.SummaryStringID = pool.InternString(fmt.Sprintf("summary-%d", l.ID)).ID()
	}
	// Log ID 1 is stored at index 0; Log ID 2 is stored at index 1.
	wb.searchIndex.Logs[0].BodyStructID = internTestYAML(t, pool, `insertId: ins-log-1
severity: INFO
message: Pod scheduled
`)
	wb.searchIndex.Logs[1].BodyStructID = internTestYAML(t, pool, testLogBodyYAML)
	wb.searchIndex.Logs[2].BodyStructID = internTestYAML(t, pool, `insertId: 12345
message: non-string insertId
`)

	wb.internPool = khifilev6model.NewReadonlyInternPool()
	wb.searchIndex.InternPool = wb.internPool
	ingestTestPool(wb, pool)

	// Link log 1 to timeline 4 and log 4 to timeline 3 so the logs on timeline 2 are shared with
	// timeline 4 (logs 1 and 2) more often than with timeline 3 (log 4).
	tl4 := wb.searchIndex.TimelineMap[4]
	tl4.Events = append([]cel.EventInfo{{LogID: 1, Timestamp: 1000}}, tl4.Events...)
	wb.searchIndex.TimelineMap[3].Events = append(wb.searchIndex.TimelineMap[3].Events, cel.EventInfo{
		LogID:     4,
		Timestamp: 4000,
	})
	wb.searchIndex.LogTimelineIndex = NewLogTimelineCSRIndex(uint32(len(wb.searchIndex.Logs)), wb.searchIndex.Timelines)

	return wb
}

// addTimelinesLinkedToLog1 adds count Pod timelines under timeline 1, each linked to log 1, and rebuilds the log-timeline index.
func addTimelinesLinkedToLog1(wb *Workbench, count int) {
	tl1 := wb.searchIndex.TimelineMap[1]
	for i := range count {
		tl := &cel.TimelineData{
			ID:           uint32(100 + i),
			ParentID:     1,
			Name:         fmt.Sprintf("extra-pod-%d", i),
			TimelineType: "Pod",
			Events:       []cel.EventInfo{{LogID: 1, Timestamp: 1000}},
		}
		tl1.ChildrenIDs = append(tl1.ChildrenIDs, tl.ID)
		wb.searchIndex.Timelines = append(wb.searchIndex.Timelines, tl)
		wb.searchIndex.TimelineMap[tl.ID] = tl
	}
	wb.searchIndex.LogTimelineIndex = NewLogTimelineCSRIndex(uint32(len(wb.searchIndex.Logs)), wb.searchIndex.Timelines)
}

var (
	testTimeline2Segments = []TimelineSegment{
		{Type: "Namespace", Name: "default"},
		{Type: "Pod", Name: "pod-a"},
	}
	testTimeline3Segments = []TimelineSegment{
		{Type: "Namespace", Name: "default"},
		{Type: "Pod", Name: "pod-b"},
	}
	testTimeline4Segments = []TimelineSegment{
		{Type: "Namespace", Name: "default"},
		{Type: "Pod", Name: "pod-a"},
		{Type: "Container", Name: "container-a1"},
	}
	testTimelineLog1 = TimelineLogEntry{
		LogID:            1,
		Time:             time.Unix(0, 1000).UTC(),
		Severity:         testSeverityInfo,
		LogType:          "k8s-event",
		Summary:          "summary-1",
		OtherTimelineIDs: []uint32{4},
	}
	testTimelineLog2 = TimelineLogEntry{
		LogID:            2,
		Time:             time.Unix(0, 2000).UTC(),
		Severity:         testSeverityWarning,
		LogType:          "k8s-event",
		Summary:          "summary-2",
		OtherTimelineIDs: []uint32{4},
	}
	testTimelineLog4 = TimelineLogEntry{
		LogID:            4,
		Time:             time.Unix(0, 4000).UTC(),
		Severity:         testSeverityError,
		LogType:          "k8s-event",
		Summary:          "summary-4",
		OtherTimelineIDs: []uint32{3},
	}
)

func otherTimeline(timelineID uint32, segments []TimelineSegment, matchedLogCount int) OtherTimeline {
	return OtherTimeline{
		LinkedTimeline:  LinkedTimeline{TimelineID: timelineID, Segments: segments},
		MatchedLogCount: matchedLogCount,
	}
}

func TestGetTimelineLogs(t *testing.T) {
	testCases := []struct {
		name          string
		timelineID    uint32
		filter        TimelineLogFilter
		want          *TimelineLogsResult
		wantErrTarget error
	}{
		{
			name:       "returns chronological logs and orders other timelines by matched log count",
			timelineID: 2,
			filter:     TimelineLogFilter{},
			want: &TimelineLogsResult{
				TimelineID: 2,
				Segments:   testTimeline2Segments,
				Applied: AppliedFilter{
					TimelineQuery:               `path["namespace"] == "default" && path["pod"] == "pod-a"`,
					StartTime:                   time.Unix(0, 1000).UTC(),
					EndTime:                     time.Unix(0, 5000).UTC(),
					ExcludeTimelinesWithoutLogs: true,
				},
				TotalOtherTimelineCount: 2,
				OtherTimelines: []OtherTimeline{
					otherTimeline(4, testTimeline4Segments, 2),
					otherTimeline(3, testTimeline3Segments, 1),
				},
				Logs: []TimelineLogEntry{testTimelineLog1, testTimelineLog2, testTimelineLog4},
			},
		},
		{
			name:       "filters logs by logQuery and orders tied other timelines by ID",
			timelineID: 2,
			filter: TimelineLogFilter{
				LogQuery: "severity >= WARNING",
			},
			want: &TimelineLogsResult{
				TimelineID: 2,
				Segments:   testTimeline2Segments,
				Applied: AppliedFilter{
					TimelineQuery:               `path["namespace"] == "default" && path["pod"] == "pod-a"`,
					LogQuery:                    "severity >= WARNING",
					StartTime:                   time.Unix(0, 1000).UTC(),
					EndTime:                     time.Unix(0, 5000).UTC(),
					ExcludeTimelinesWithoutLogs: true,
				},
				TotalOtherTimelineCount: 2,
				OtherTimelines: []OtherTimeline{
					otherTimeline(3, testTimeline3Segments, 1),
					otherTimeline(4, testTimeline4Segments, 1),
				},
				Logs: []TimelineLogEntry{testTimelineLog2, testTimelineLog4},
			},
		},
		{
			name:       "filters logs by inclusive start and end time",
			timelineID: 2,
			filter: TimelineLogFilter{
				StartTime: timePtr(time.Unix(0, 2000)),
				EndTime:   timePtr(time.Unix(0, 4000)),
			},
			want: &TimelineLogsResult{
				TimelineID: 2,
				Segments:   testTimeline2Segments,
				Applied: AppliedFilter{
					TimelineQuery:               `path["namespace"] == "default" && path["pod"] == "pod-a"`,
					StartTime:                   time.Unix(0, 2000).UTC(),
					EndTime:                     time.Unix(0, 4000).UTC(),
					ExcludeTimelinesWithoutLogs: true,
				},
				TotalOtherTimelineCount: 2,
				OtherTimelines: []OtherTimeline{
					otherTimeline(3, testTimeline3Segments, 1),
					otherTimeline(4, testTimeline4Segments, 1),
				},
				Logs: []TimelineLogEntry{testTimelineLog2, testTimelineLog4},
			},
		},
		{
			name:       "filters logs by start time only",
			timelineID: 2,
			filter: TimelineLogFilter{
				StartTime: timePtr(time.Unix(0, 2001)),
			},
			want: &TimelineLogsResult{
				TimelineID: 2,
				Segments:   testTimeline2Segments,
				Applied: AppliedFilter{
					TimelineQuery:               `path["namespace"] == "default" && path["pod"] == "pod-a"`,
					StartTime:                   time.Unix(0, 2001).UTC(),
					EndTime:                     time.Unix(0, 5000).UTC(),
					ExcludeTimelinesWithoutLogs: true,
				},
				TotalOtherTimelineCount: 1,
				OtherTimelines: []OtherTimeline{
					otherTimeline(3, testTimeline3Segments, 1),
				},
				Logs: []TimelineLogEntry{testTimelineLog4},
			},
		},
		{
			name:          "non-existent timeline returns ErrTimelineNotFound",
			timelineID:    999,
			wantErrTarget: ErrTimelineNotFound,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			wb := setupTimelineLogsTestWorkbench(t)
			got, err := wb.GetTimelineLogs(context.Background(), tc.timelineID, tc.filter)
			if tc.wantErrTarget != nil {
				if !errors.Is(err, tc.wantErrTarget) {
					t.Fatalf("GetTimelineLogs() err = %v, want %v", err, tc.wantErrTarget)
				}
				return
			}
			if err != nil {
				t.Fatalf("GetTimelineLogs() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.want, got, protocmp.Transform()); diff != "" {
				t.Errorf("GetTimelineLogs() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestGetTimelineLogs_OtherTimelinesLimit(t *testing.T) {
	type wantOtherTimelines struct {
		TotalCount int
		IDs        []uint32
	}

	// Timeline 4 shares 2 matched logs; timeline 3 and every extra timeline share 1, so ties are ordered by ID.
	wantKeptIDs := []uint32{4, 3}
	for id := uint32(100); id <= 117; id++ {
		wantKeptIDs = append(wantKeptIDs, id)
	}

	testCases := []struct {
		name               string
		extraTimelineCount int
		want               wantOtherTimelines
	}{
		{
			name:               "keeps all other timelines at the limit",
			extraTimelineCount: 18,
			want: wantOtherTimelines{
				TotalCount: 20,
				IDs:        wantKeptIDs,
			},
		},
		{
			name:               "keeps timelines with the most matched logs and the smallest IDs when exceeding the limit",
			extraTimelineCount: 21,
			want: wantOtherTimelines{
				TotalCount: 23,
				IDs:        wantKeptIDs,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			wb := setupTimelineLogsTestWorkbench(t)
			addTimelinesLinkedToLog1(wb, tc.extraTimelineCount)

			got, err := wb.GetTimelineLogs(context.Background(), 2, TimelineLogFilter{})
			if err != nil {
				t.Fatalf("GetTimelineLogs() unexpected error = %v", err)
			}
			var gotIDs []uint32
			for _, other := range got.OtherTimelines {
				gotIDs = append(gotIDs, other.TimelineID)
			}
			gotOther := wantOtherTimelines{
				TotalCount: got.TotalOtherTimelineCount,
				IDs:        gotIDs,
			}
			if diff := cmp.Diff(tc.want, gotOther); diff != "" {
				t.Errorf("GetTimelineLogs() other timelines mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestGetLogDetail(t *testing.T) {
	log2LinkedTimelines := []LinkedTimeline{
		{TimelineID: 2, Segments: []TimelineSegment{{Type: "Namespace", Name: "default"}, {Type: "Pod", Name: "pod-a"}}},
		{TimelineID: 4, Segments: testTimeline4Segments},
	}
	testCases := []struct {
		name          string
		logID         uint32
		byteOffset    int
		want          *LogDetail
		wantErrTarget error
	}{
		{
			name:       "returns full log metadata linked timelines and YAML body",
			logID:      2,
			byteOffset: 0,
			want: &LogDetail{
				LogID:           2,
				Time:            time.Unix(0, 2000).UTC(),
				Severity:        testSeverityWarning,
				LogType:         "k8s-event",
				Summary:         "summary-2",
				LinkedTimelines: log2LinkedTimelines,
				Body: BodyChunk{
					Content:    testLogBodyYAML,
					TotalBytes: len(testLogBodyYAML),
				},
			},
		},
		{
			name:       "returns the YAML body from byteOffset",
			logID:      2,
			byteOffset: len("apiVersion: v1\nkind: Event\n"),
			want: &LogDetail{
				LogID:           2,
				Time:            time.Unix(0, 2000).UTC(),
				Severity:        testSeverityWarning,
				LogType:         "k8s-event",
				Summary:         "summary-2",
				LinkedTimelines: log2LinkedTimelines,
				Body: BodyChunk{
					Content:    "message: Container nginx was OOMKilled\n",
					TotalBytes: len(testLogBodyYAML),
				},
			},
		},
		{
			name:          "non-existent log ID returns ErrLogNotFound",
			logID:         999,
			wantErrTarget: ErrLogNotFound,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			wb := setupTimelineLogsTestWorkbench(t)
			got, err := wb.GetLogDetail(tc.logID, tc.byteOffset)
			if tc.wantErrTarget != nil {
				if !errors.Is(err, tc.wantErrTarget) {
					t.Fatalf("GetLogDetail() err = %v, want %v", err, tc.wantErrTarget)
				}
				return
			}
			if err != nil {
				t.Fatalf("GetLogDetail() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.want, got, protocmp.Transform()); diff != "" {
				t.Errorf("GetLogDetail() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestGetLogQueryMetadata(t *testing.T) {
	testCases := []struct {
		name   string
		logID  uint32
		want   LogQueryMetadata
		wantOK bool
	}{
		{
			name:   "returns top-level insertId and UTC timestamp",
			logID:  1,
			want:   LogQueryMetadata{InsertID: "ins-log-1", Time: time.Unix(0, 1000).UTC()},
			wantOK: true,
		},
		{
			name:   "returns empty insertId when log body has no insertId field",
			logID:  2,
			want:   LogQueryMetadata{Time: time.Unix(0, 2000).UTC()},
			wantOK: true,
		},
		{
			name:   "returns empty insertId when insertId field is non-string",
			logID:  3,
			want:   LogQueryMetadata{Time: time.Unix(0, 3000).UTC()},
			wantOK: true,
		},
		{
			name:   "returns empty insertId when log has zero BodyStructID",
			logID:  4,
			want:   LogQueryMetadata{Time: time.Unix(0, 4000).UTC()},
			wantOK: true,
		},
		{
			name:  "returns false for zero logID",
			logID: 0,
		},
		{
			name:  "returns false for non-existent logID",
			logID: 999,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			wb := setupTimelineLogsTestWorkbench(t)
			got, ok := wb.GetLogQueryMetadata(tc.logID)
			if ok != tc.wantOK {
				t.Fatalf("GetLogQueryMetadata(%d) ok = %v, want %v", tc.logID, ok, tc.wantOK)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("GetLogQueryMetadata(%d) mismatch (-want +got):\n%s", tc.logID, diff)
			}
		})
	}
}

// TestGetLogQueryMetadata_ExtendedFields verifies auditID, raw timestamp, stageTimestamp, and logName extraction alongside insertId.
func TestGetLogQueryMetadata_ExtendedFields(t *testing.T) {
	wb := setupSearchLogsTestWorkbench()
	pool := khifilev6model.NewTestInternPool(id.NewGenerator())
	wb.searchIndex.Logs[0].BodyStructID = internTestYAML(t, pool, `insertId: ins-ext-1
auditID: aud-ext-1
timestamp: "2026-10-01T10:00:00.123456789Z"
stageTimestamp: "2026-10-01T10:00:00.200000Z"
logName: projects/demo/logs/cloudaudit.googleapis.com%2Factivity
`)
	wb.internPool = khifilev6model.NewReadonlyInternPool()
	wb.searchIndex.InternPool = wb.internPool
	ingestTestPool(wb, pool)
	want := LogQueryMetadata{
		InsertID:       "ins-ext-1",
		AuditID:        "aud-ext-1",
		RawTimestamp:   "2026-10-01T10:00:00.123456789Z",
		StageTimestamp: "2026-10-01T10:00:00.200000Z",
		LogName:        "projects/demo/logs/cloudaudit.googleapis.com%2Factivity",
		Time:           time.Unix(0, 1000).UTC(),
	}

	got, ok := wb.GetLogQueryMetadata(1)

	if !ok {
		t.Fatalf("GetLogQueryMetadata(1) ok = false, want true")
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("GetLogQueryMetadata(1) mismatch (-want +got):\n%s", diff)
	}
}
