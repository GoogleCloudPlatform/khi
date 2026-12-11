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
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

// TestBuildSelectedLineRoles verifies selection ranges, ancestor role precedence, clamping, and highlight span mapping.
func TestBuildSelectedLineRoles(t *testing.T) {
	testCases := []struct {
		name           string
		totalLines     int
		sels           []yamlLineSelection
		wantRoles      []sliceLineRole
		wantHighlights map[int][]byteSpan
	}{
		// Returns nil roles when selections are empty.
		{
			name:           "empty selections returns nil",
			totalLines:     3,
			wantHighlights: map[int][]byteSpan{},
		},
		// Marks selected line without recording highlights when highlightLine is zero.
		{
			name:       "single line and zero highlightLine skips highlight map",
			totalLines: 3,
			sels: []yamlLineSelection{
				{startLine: 2, endLine: 2, highlightLine: 0},
			},
			wantRoles:      []sliceLineRole{lineRoleNone, lineRoleSelected, lineRoleNone},
			wantHighlights: map[int][]byteSpan{},
		},
		// Records selected range, leading/trailing ancestors, and highlight span while preserving selected precedence over ancestors.
		{
			name:       "records 0-based line range, ancestors, and highlight span",
			totalLines: 5,
			sels: []yamlLineSelection{
				{
					startLine:             2,
					endLine:               3,
					highlightLine:         2,
					highlightSpan:         byteSpan{start: 2, end: 7},
					leadingAncestorLines:  []int{1, 2},
					trailingAncestorLines: []int{5},
				},
			},
			wantRoles: []sliceLineRole{
				lineRoleLeadingAncestor,
				lineRoleSelected,
				lineRoleSelected,
				lineRoleNone,
				lineRoleTrailingAncestor,
			},
			wantHighlights: map[int][]byteSpan{
				1: {{start: 2, end: 7}},
			},
		},
		// Clamps out-of-range startLine and endLine to totalLines-1.
		{
			name:       "clamps out-of-range startLine and endLine to totalLines-1",
			totalLines: 3,
			sels: []yamlLineSelection{
				{startLine: 4, endLine: 5},
			},
			wantRoles:      []sliceLineRole{lineRoleNone, lineRoleNone, lineRoleSelected},
			wantHighlights: map[int][]byteSpan{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			highlights := make(map[int][]byteSpan)
			got := buildSelectedLineRoles(tc.totalLines, tc.sels, highlights)
			if diff := cmp.Diff(tc.wantRoles, got); diff != "" {
				t.Errorf("roles mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantHighlights, highlights, cmp.AllowUnexported(byteSpan{})); diff != "" {
				t.Errorf("highlights mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestCollectSelectedRuns verifies contiguous non-empty role runs are extracted across selected and ancestor lines.
func TestCollectSelectedRuns(t *testing.T) {
	testCases := []struct {
		name  string
		roles []sliceLineRole
		lo    int
		hi    int
		want  []lineInterval
	}{
		// Returns a single run spanning the full slice when every line is retained.
		{
			name:  "run starting at zero and spanning to end",
			roles: []sliceLineRole{lineRoleLeadingAncestor, lineRoleSelected, lineRoleTrailingAncestor},
			lo:    0,
			hi:    3,
			want:  []lineInterval{{start: 0, end: 3}},
		},
		// Splits disjoint retained runs separated by lineRoleNone.
		{
			name:  "run starting at zero and closing before end",
			roles: []sliceLineRole{lineRoleSelected, lineRoleNone, lineRoleSelected},
			lo:    0,
			hi:    3,
			want:  []lineInterval{{start: 0, end: 1}, {start: 2, end: 3}},
		},
		// Returns nil when no lines in the range are retained.
		{
			name:  "no selected elements returns nil",
			roles: []sliceLineRole{lineRoleNone, lineRoleNone},
			lo:    0,
			hi:    2,
			want:  nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := collectSelectedRuns(tc.roles, tc.lo, tc.hi)
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(lineInterval{})); diff != "" {
				t.Errorf("collectSelectedRuns() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestGroupSelectedReplacementPairs verifies replacement block reordering preserves original order on unselected or mismatched blocks.
func TestGroupSelectedReplacementPairs(t *testing.T) {
	del := func(pos int, line string) workbench.DiffOp {
		return workbench.DiffOp{Kind: workbench.DiffOpDelete, OldPos: pos, Line: line}
	}
	ins := func(pos int, line string) workbench.DiffOp {
		return workbench.DiffOp{Kind: workbench.DiffOpInsert, NewPos: pos, Line: line}
	}

	type groupedResult struct {
		Ops   []workbench.DiffOp
		Roles []sliceLineRole
	}

	testCases := []struct {
		name  string
		ops   []workbench.DiffOp
		roles []sliceLineRole
		want  groupedResult
	}{
		// Keeps an unselected replacement block in original delete-then-insert order.
		{
			name:  "leaves unselected replacement block in original order",
			ops:   []workbench.DiffOp{del(0, "a"), ins(0, "b")},
			roles: []sliceLineRole{lineRoleNone, lineRoleNone},
			want: groupedResult{
				Ops:   []workbench.DiffOp{del(0, "a"), ins(0, "b")},
				Roles: []sliceLineRole{lineRoleNone, lineRoleNone},
			},
		},
		// Keeps a replacement block in original order when delete and insert run counts differ.
		{
			name:  "leaves mismatched run counts in original order",
			ops:   []workbench.DiffOp{del(0, "a"), del(1, "b"), ins(0, "x"), ins(1, "y")},
			roles: []sliceLineRole{lineRoleSelected, lineRoleNone, lineRoleNone, lineRoleNone},
			want: groupedResult{
				Ops:   []workbench.DiffOp{del(0, "a"), del(1, "b"), ins(0, "x"), ins(1, "y")},
				Roles: []sliceLineRole{lineRoleSelected, lineRoleNone, lineRoleNone, lineRoleNone},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gotOps, gotRoles := groupSelectedReplacementPairs(tc.ops, tc.roles)
			got := groupedResult{Ops: gotOps, Roles: gotRoles}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("groupSelectedReplacementPairs() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
