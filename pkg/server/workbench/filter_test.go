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
	"testing"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/google/go-cmp/cmp"
)

func bitmapToSlice(bm *roaring.Bitmap) []uint32 {
	if bm == nil {
		return nil
	}
	return bm.ToArray()
}

func TestTimelineCELFilter(t *testing.T) {
	wb := createSampleWorkbench()
	testCases := []struct {
		name          string
		query         string
		wantTimelines []uint32
		wantErr       bool
	}{
		{
			name:          "empty query matches all timelines",
			query:         "",
			wantTimelines: []uint32{1, 2, 3, 4},
		},
		{
			name:          "matching name",
			query:         `name == "pod-a"`,
			wantTimelines: []uint32{2},
		},
		{
			name:    "invalid syntax",
			query:   `name ==`,
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := NewTimelineCELFilter(tc.query)
			filterCtx := NewFilterContext()
			err := f.Process(context.Background(), filterCtx, wb.searchIndex, nil)
			if (err != nil) != tc.wantErr {
				t.Fatalf("Process() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			got := bitmapToSlice(filterCtx.TimelineIDs)
			if diff := cmp.Diff(tc.wantTimelines, got); diff != "" {
				t.Errorf("TimelineCELFilter mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestIncludeDescendantsFilter(t *testing.T) {
	wb := createSampleWorkbench()
	testCases := []struct {
		name          string
		initialIDs    []uint32
		wantTimelines []uint32
	}{
		{
			name:          "include descendants of root",
			initialIDs:    []uint32{1},
			wantTimelines: []uint32{1, 2, 3, 4},
		},
		{
			name:          "include descendants of pod-b",
			initialIDs:    []uint32{3},
			wantTimelines: []uint32{3, 4},
		},
		{
			name:          "leaf node has no new descendants",
			initialIDs:    []uint32{2},
			wantTimelines: []uint32{2},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := NewIncludeDescendantsFilter()
			filterCtx := NewFilterContext()
			filterCtx.TimelineIDs.AddMany(tc.initialIDs)
			err := f.Process(context.Background(), filterCtx, wb.searchIndex, nil)
			if err != nil {
				t.Fatalf("Process() unexpected error: %v", err)
			}
			got := bitmapToSlice(filterCtx.TimelineIDs)
			if diff := cmp.Diff(tc.wantTimelines, got); diff != "" {
				t.Errorf("IncludeDescendantsFilter mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestTimelineCELExclusionFilter(t *testing.T) {
	wb := createSampleWorkbench()
	testCases := []struct {
		name          string
		initialIDs    []uint32
		query         string
		wantTimelines []uint32
		wantErr       bool
	}{
		{
			name:          "empty exclusion does nothing",
			initialIDs:    []uint32{1, 2, 3, 4},
			query:         "",
			wantTimelines: []uint32{1, 2, 3, 4},
		},
		{
			name:          "exclude pod-b removes pod-b and its container descendant",
			initialIDs:    []uint32{1, 2, 3, 4},
			query:         `name == "pod-b"`,
			wantTimelines: []uint32{1, 2},
		},
		{
			name:       "invalid syntax",
			initialIDs: []uint32{1, 2},
			query:      `== invalid`,
			wantErr:    true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := NewTimelineCELExclusionFilter(tc.query)
			filterCtx := NewFilterContext()
			filterCtx.TimelineIDs.AddMany(tc.initialIDs)
			err := f.Process(context.Background(), filterCtx, wb.searchIndex, nil)
			if (err != nil) != tc.wantErr {
				t.Fatalf("Process() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			got := bitmapToSlice(filterCtx.TimelineIDs)
			if diff := cmp.Diff(tc.wantTimelines, got); diff != "" {
				t.Errorf("TimelineCELExclusionFilter mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestLogCELFilter(t *testing.T) {
	wb := createSampleWorkbench()
	testCases := []struct {
		name               string
		initialTimelineIDs []uint32
		query              string
		wantLogs           []uint32
		wantErr            bool
	}{
		{
			name:               "match all candidate logs on Pod A",
			initialTimelineIDs: []uint32{2},
			query:              "",
			wantLogs:           []uint32{1, 2},
		},
		{
			name:               "filter logs by severity ERROR",
			initialTimelineIDs: []uint32{1, 2, 3, 4},
			query:              `severity >= ERROR`,
			wantLogs:           []uint32{2},
		},
		{
			name:               "deduplicate logs across multiple matching timelines",
			initialTimelineIDs: []uint32{3, 4},
			query:              `severity >= INFO`,
			wantLogs:           []uint32{3},
		},
		{
			name:               "invalid log query syntax",
			initialTimelineIDs: []uint32{2},
			query:              `severity ==`,
			wantErr:            true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := NewLogCELFilter(tc.query)
			filterCtx := NewFilterContext()
			filterCtx.TimelineIDs.AddMany(tc.initialTimelineIDs)
			err := f.Process(context.Background(), filterCtx, wb.searchIndex, nil)
			if (err != nil) != tc.wantErr {
				t.Fatalf("Process() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			got := bitmapToSlice(filterCtx.LogIDs)
			if diff := cmp.Diff(tc.wantLogs, got); diff != "" {
				t.Errorf("LogCELFilter mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestLogQueryMatcher verifies NewLogQueryMatcher compiles log CEL queries and evaluates individual indexed log IDs.
func TestLogQueryMatcher(t *testing.T) {
	wb := createSampleWorkbench()

	testCases := []struct {
		name           string
		query          string
		logIDs         []uint32
		wantCompileErr bool
		wantMatches    []bool
	}{
		// Matches a log whose severity satisfies the compiled log CEL predicate.
		{
			name:        "matches log satisfying severity predicate",
			query:       `severity >= ERROR`,
			logIDs:      []uint32{2},
			wantMatches: []bool{true},
		},
		// Rejects a log whose severity does not satisfy the compiled log CEL predicate.
		{
			name:        "does not match log excluded by severity predicate",
			query:       `severity >= ERROR`,
			logIDs:      []uint32{1},
			wantMatches: []bool{false},
		},
		// Matches existing logs when the log CEL expression is empty.
		{
			name:        "empty query matches existing log",
			query:       "",
			logIDs:      []uint32{1},
			wantMatches: []bool{true},
		},
		// Returns false when the requested log ID is zero or missing from the search index.
		{
			name:        "missing or zero log IDs return false",
			query:       `severity >= INFO`,
			logIDs:      []uint32{0, 999},
			wantMatches: []bool{false, false},
		},
		// Fails compilation when the log CEL expression has invalid syntax.
		{
			name:           "invalid query returns compile error",
			query:          `severity ==`,
			wantCompileErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			matcher, err := NewLogQueryMatcher(wb.searchIndex, tc.query)

			if (err != nil) != tc.wantCompileErr {
				t.Fatalf("NewLogQueryMatcher() error = %v, wantCompileErr = %v", err, tc.wantCompileErr)
			}
			if tc.wantCompileErr {
				return
			}

			got := make([]bool, len(tc.logIDs))
			for i, logID := range tc.logIDs {
				matched, evalErr := matcher.Matches(context.Background(), logID)
				if evalErr != nil {
					t.Fatalf("Matches(%d) unexpected error: %v", logID, evalErr)
				}
				got[i] = matched
			}

			if diff := cmp.Diff(tc.wantMatches, got); diff != "" {
				t.Errorf("Matches(%v) mismatch (-want +got):\n%s", tc.logIDs, diff)
			}
		})
	}
}

func TestIncludeAncestorsFilter(t *testing.T) {
	wb := createSampleWorkbench()
	testCases := []struct {
		name          string
		initialIDs    []uint32
		wantTimelines []uint32
	}{
		{
			name:          "include ancestors of container-b (4 -> 3 -> 1)",
			initialIDs:    []uint32{4},
			wantTimelines: []uint32{1, 3, 4},
		},
		{
			name:          "root node has no parent",
			initialIDs:    []uint32{1},
			wantTimelines: []uint32{1},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := NewIncludeAncestorsFilter()
			filterCtx := NewFilterContext()
			filterCtx.TimelineIDs.AddMany(tc.initialIDs)
			err := f.Process(context.Background(), filterCtx, wb.searchIndex, nil)
			if err != nil {
				t.Fatalf("Process() unexpected error: %v", err)
			}
			got := bitmapToSlice(filterCtx.TimelineIDs)
			if diff := cmp.Diff(tc.wantTimelines, got); diff != "" {
				t.Errorf("IncludeAncestorsFilter mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestExcludeNoLogsFilter(t *testing.T) {
	wb := createSampleWorkbench()
	testCases := []struct {
		name               string
		enabled            bool
		initialTimelineIDs []uint32
		initialLogIDs      []uint32
		wantTimelines      []uint32
	}{
		{
			name:               "disabled preserves all timelines",
			enabled:            false,
			initialTimelineIDs: []uint32{1, 2, 3, 4},
			initialLogIDs:      []uint32{2},
			wantTimelines:      []uint32{1, 2, 3, 4},
		},
		{
			name:               "enabled retains only timelines with matching logs",
			enabled:            true,
			initialTimelineIDs: []uint32{1, 2, 3, 4},
			initialLogIDs:      []uint32{2},
			wantTimelines:      []uint32{2},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f := NewExcludeNoLogsFilter(tc.enabled)
			filterCtx := NewFilterContext()
			filterCtx.TimelineIDs.AddMany(tc.initialTimelineIDs)
			filterCtx.LogIDs.AddMany(tc.initialLogIDs)
			err := f.Process(context.Background(), filterCtx, wb.searchIndex, nil)
			if err != nil {
				t.Fatalf("Process() unexpected error: %v", err)
			}
			got := bitmapToSlice(filterCtx.TimelineIDs)
			if diff := cmp.Diff(tc.wantTimelines, got); diff != "" {
				t.Errorf("ExcludeNoLogsFilter mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
