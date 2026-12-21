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
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

func TestBuildPaletteRegistry_PresetsAndHex(t *testing.T) {
	testCases := []struct {
		name  string
		entry PaletteEntry
		want  ResolvedPaletteColors
	}{
		{
			name:  "preset blue",
			entry: PaletteEntry{ID: "info", Color: "blue"},
			want: ResolvedPaletteColors{
				ID:      "info",
				Main:    "#1976d2",
				OnMain:  "#fafafa",
				Soft:    "rgba(25, 118, 210, 0.13)",
				Surface: "#e8f1fb",
			},
		},
		{
			name:  "preset amber",
			entry: PaletteEntry{ID: "trigger", Color: "amber"},
			want: ResolvedPaletteColors{
				ID:      "trigger",
				Main:    "#b45309",
				OnMain:  "#fafafa",
				Soft:    "rgba(180, 83, 9, 0.13)",
				Surface: "#f8eee6",
			},
		},
		{
			name:  "preset red",
			entry: PaletteEntry{ID: "victim", Color: "red"},
			want: ResolvedPaletteColors{
				ID:      "victim",
				Main:    "#d32f2f",
				OnMain:  "#fafafa",
				Soft:    "rgba(211, 47, 47, 0.13)",
				Surface: "#fbeaea",
			},
		},
		{
			name:  "preset green",
			entry: PaletteEntry{ID: "recovery", Color: "green"},
			want: ResolvedPaletteColors{
				ID:      "recovery",
				Main:    "#2e7d32",
				OnMain:  "#fafafa",
				Soft:    "rgba(46, 125, 50, 0.13)",
				Surface: "#eaf2eb",
			},
		},
		{
			name:  "preset purple",
			entry: PaletteEntry{ID: "external", Color: "purple"},
			want: ResolvedPaletteColors{
				ID:      "external",
				Main:    "#5e35b1",
				OnMain:  "#fafafa",
				Soft:    "rgba(94, 53, 177, 0.13)",
				Surface: "#efebf7",
			},
		},
		{
			name:  "preset teal",
			entry: PaletteEntry{ID: "net", Color: "teal"},
			want: ResolvedPaletteColors{
				ID:      "net",
				Main:    "#00796b",
				OnMain:  "#fafafa",
				Soft:    "rgba(0, 121, 107, 0.13)",
				Surface: "#e6f2f0",
			},
		},
		{
			name:  "preset indigo",
			entry: PaletteEntry{ID: "ctrl", Color: "indigo"},
			want: ResolvedPaletteColors{
				ID:      "ctrl",
				Main:    "#3949ab",
				OnMain:  "#fafafa",
				Soft:    "rgba(57, 73, 171, 0.13)",
				Surface: "#ebedf7",
			},
		},
		{
			name:  "preset pink",
			entry: PaletteEntry{ID: "oom", Color: "pink"},
			want: ResolvedPaletteColors{
				ID:      "oom",
				Main:    "#c2185b",
				OnMain:  "#fafafa",
				Soft:    "rgba(194, 24, 91, 0.13)",
				Surface: "#f9e8ef",
			},
		},
		{
			name:  "preset brown",
			entry: PaletteEntry{ID: "disk", Color: "brown"},
			want: ResolvedPaletteColors{
				ID:      "disk",
				Main:    "#5d4037",
				OnMain:  "#fafafa",
				Soft:    "rgba(93, 64, 55, 0.13)",
				Surface: "#efeceb",
			},
		},
		{
			name:  "preset slate",
			entry: PaletteEntry{ID: "bg", Color: "slate"},
			want: ResolvedPaletteColors{
				ID:      "bg",
				Main:    "#546e7a",
				OnMain:  "#fafafa",
				Soft:    "rgba(84, 110, 122, 0.13)",
				Surface: "#eef1f2",
			},
		},
		{
			name:  "uppercase bright yellow hex selects dark onMain for WCAG contrast",
			entry: PaletteEntry{ID: "highlight", Color: "#FFEB3B"},
			want: ResolvedPaletteColors{
				ID:      "highlight",
				Main:    "#ffeb3b",
				OnMain:  "#212121",
				Soft:    "rgba(255, 235, 59, 0.13)",
				Surface: "#fffdeb",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reg, errRes := buildPaletteRegistry(context.Background(), []PaletteEntry{tc.entry})
			if errRes != nil {
				t.Fatalf("buildPaletteRegistry() unexpected error = %+v", errRes)
			}
			if len(reg.ordered) != 1 {
				t.Fatalf("len(reg.ordered) = %d, want 1", len(reg.ordered))
			}
			if diff := cmp.Diff(tc.want, reg.ordered[0]); diff != "" {
				t.Errorf("resolved palette colors mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestBuildPaletteRegistry_ValidationErrors(t *testing.T) {
	tooMany := make([]PaletteEntry, maxScenePaletteEntries+1)
	for i := range tooMany {
		tooMany[i] = PaletteEntry{ID: fmt.Sprintf("p-%d", i), Color: "blue"}
	}

	testCases := []struct {
		name           string
		entries        []PaletteEntry
		wantErrSubstrs []string
	}{
		{
			name:           "empty id",
			entries:        []PaletteEntry{{ID: "   ", Color: "red"}},
			wantErrSubstrs: []string{"Error: INVALID_ARGUMENT", "`annotations.palette[0].id` is required."},
		},
		{
			name: "id exceeds max length",
			entries: []PaletteEntry{{
				ID:    strings.Repeat("a", maxPaletteIDRunes+1),
				Color: "red",
			}},
			wantErrSubstrs: []string{"Error: INVALID_ARGUMENT", "exceeds maximum length"},
		},
		{
			name: "duplicate id",
			entries: []PaletteEntry{
				{ID: "victim", Color: "red"},
				{ID: "victim", Color: "amber"},
			},
			wantErrSubstrs: []string{"Error: INVALID_ARGUMENT", "Duplicate palette ID `victim`"},
		},
		{
			name:           "unsupported color name",
			entries:        []PaletteEntry{{ID: "victim", Color: "chartreuse"}},
			wantErrSubstrs: []string{"Error: INVALID_ARGUMENT", "Unsupported color `chartreuse`"},
		},
		{
			name:           "short hex #RGB rejected",
			entries:        []PaletteEntry{{ID: "victim", Color: "#f00"}},
			wantErrSubstrs: []string{"Error: INVALID_ARGUMENT", "Unsupported color `#f00`"},
		},
		{
			name:           "non-hex #GGGGGG rejected",
			entries:        []PaletteEntry{{ID: "victim", Color: "#GGGGGG"}},
			wantErrSubstrs: []string{"Error: INVALID_ARGUMENT", "Unsupported color `#GGGGGG`"},
		},
		{
			name:           "exceeds maxScenePaletteEntries",
			entries:        tooMany,
			wantErrSubstrs: []string{"Error: INVALID_ARGUMENT", "exceeds maximum of 16 entries"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, errRes := buildPaletteRegistry(context.Background(), tc.entries)
			if errRes == nil || !errRes.IsError || len(errRes.Content) == 0 {
				t.Fatalf("buildPaletteRegistry() errRes = %+v, want error", errRes)
			}
			gotText := errRes.Content[0].(*mcpsdk.TextContent).Text
			for _, sub := range tc.wantErrSubstrs {
				if !strings.Contains(gotText, sub) {
					t.Errorf("error text = %q, missing substring %q", gotText, sub)
				}
			}
		})
	}
}

func TestValidateExplicitPaletteID(t *testing.T) {
	emptyReg, _ := buildPaletteRegistry(context.Background(), nil)
	populatedReg, _ := buildPaletteRegistry(context.Background(), []PaletteEntry{
		{ID: "trigger", Color: "amber"},
		{ID: "victim", Color: "red"},
	})

	t.Run("empty paletteId returns empty string without error", func(t *testing.T) {
		got, errRes := validateExplicitPaletteID(context.Background(), emptyReg, "annotations.markers[0]", "  ")
		if errRes != nil || got != "" {
			t.Fatalf("validateExplicitPaletteID() = (%q, %+v), want (\"\", nil)", got, errRes)
		}
	})

	t.Run("unknown paletteId with empty registry explains how to register", func(t *testing.T) {
		_, errRes := validateExplicitPaletteID(context.Background(), emptyReg, "annotations.markers[0]", "victim")
		if errRes == nil || !errRes.IsError {
			t.Fatalf("expected UNKNOWN_PALETTE_ID error, got %+v", errRes)
		}
		gotText := errRes.Content[0].(*mcpsdk.TextContent).Text
		if !strings.HasPrefix(gotText, "Error: UNKNOWN_PALETTE_ID") || !strings.Contains(gotText, "`annotations.palette` is empty") {
			t.Errorf("unexpected error text:\n%s", gotText)
		}
	})

	t.Run("unknown paletteId with populated registry lists registered IDs", func(t *testing.T) {
		_, errRes := validateExplicitPaletteID(context.Background(), populatedReg, "annotations.spans[1]", "typo-id")
		if errRes == nil || !errRes.IsError {
			t.Fatalf("expected UNKNOWN_PALETTE_ID error, got %+v", errRes)
		}
		gotText := errRes.Content[0].(*mcpsdk.TextContent).Text
		if !strings.HasPrefix(gotText, "Error: UNKNOWN_PALETTE_ID") || !strings.Contains(gotText, "Registered palette IDs: `trigger`, `victim`") {
			t.Errorf("unexpected error text:\n%s", gotText)
		}
	})
}

func TestSpec_Clone_DeepCopiesMutableFields(t *testing.T) {
	start := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	excludeNoLogs := true
	dim := true
	includeSubtree := true
	revIdx := 2
	orig := Spec{
		InspectionID: "insp-1",
		Filter: workbench.Filter{
			TimelineQuery:               "kind == 'pod'",
			StartTime:                   &start,
			ExcludeTimelinesWithoutLogs: &excludeNoLogs,
		},
		TimelineIDs: []uint32{10, 20},
		Annotations: &Annotations{
			ClearLayers:     []AnnotationLayer{AnnotationLayerMarkers},
			RemoveIDs:       []string{"M1"},
			Palette:         []PaletteEntry{{ID: "victim", Color: "red"}},
			DimUnlistedRows: &dim,
			Markers: []MarkerAnnotation{
				{
					Anchor: Anchor{TimelineID: "10", RevisionIndex: &revIdx, RevisionEdge: RevisionEdgeStart},
					Label:  "Revision transition",
				},
			},
			Spans: []SpanAnnotation{
				{
					Start:          Anchor{TimelineID: "10", Time: &start},
					End:            Anchor{TimelineID: "10", Time: &end},
					Label:          "Outage",
					TimelineIDs:    []string{"10", "20"},
					IncludeSubtree: &includeSubtree,
				},
			},
			RowHighlights: []RowHighlight{
				{
					RoleLabel:      "VICTIM",
					TimelineIDs:    []string{"10"},
					IncludeSubtree: &includeSubtree,
				},
			},
			DiffExcerpts: []DiffExcerpt{
				{
					Revision: RevisionRef{TimelineID: "10", RevisionIndex: 2},
					Paths:    []string{"$.spec.containers[0].image"},
					Callouts: []DiffExcerptCallout{{Text: "image", Side: ExcerptCalloutSideAdded, Label: "Updated"}},
				},
			},
			ManifestExcerpts: []ManifestExcerpt{
				{
					TimelineID:    "10",
					RevisionIndex: &revIdx,
					Time:          &start,
					Paths:         []string{"$.spec.replicas"},
					Callouts:      []ExcerptCallout{{Text: "replicas", Label: "Desired"}},
				},
			},
			LogExcerpts: []LogExcerpt{
				{
					LogID:    "42",
					Windows:  []SliceWindow{{Query: "OOM"}},
					Callouts: []ExcerptCallout{{Text: "OOM", Label: "Killed"}},
				},
			},
			Connectors: []ConnectorAnnotation{
				{
					From:  Anchor{TimelineID: "10", Time: &start},
					To:    Anchor{TimelineID: "20", Time: &end},
					Label: "Caused",
				},
			},
			Callouts: []CalloutAnnotation{
				{
					Anchor: Anchor{TimelineID: "10", Time: &start},
					Label:  "Note",
				},
			},
		},
	}

	wantStart := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	wantEnd := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	wantExclude := true
	wantDim := true
	wantSubtree := true
	wantRevIdx := 2
	wantOrig := Spec{
		InspectionID: "insp-1",
		Filter: workbench.Filter{
			TimelineQuery:               "kind == 'pod'",
			StartTime:                   &wantStart,
			ExcludeTimelinesWithoutLogs: &wantExclude,
		},
		TimelineIDs: []uint32{10, 20},
		Annotations: &Annotations{
			ClearLayers:     []AnnotationLayer{AnnotationLayerMarkers},
			RemoveIDs:       []string{"M1"},
			Palette:         []PaletteEntry{{ID: "victim", Color: "red"}},
			DimUnlistedRows: &wantDim,
			Markers: []MarkerAnnotation{
				{
					Anchor: Anchor{TimelineID: "10", RevisionIndex: &wantRevIdx, RevisionEdge: RevisionEdgeStart},
					Label:  "Revision transition",
				},
			},
			Spans: []SpanAnnotation{
				{
					Start:          Anchor{TimelineID: "10", Time: &wantStart},
					End:            Anchor{TimelineID: "10", Time: &wantEnd},
					Label:          "Outage",
					TimelineIDs:    []string{"10", "20"},
					IncludeSubtree: &wantSubtree,
				},
			},
			RowHighlights: []RowHighlight{
				{
					RoleLabel:      "VICTIM",
					TimelineIDs:    []string{"10"},
					IncludeSubtree: &wantSubtree,
				},
			},
			DiffExcerpts: []DiffExcerpt{
				{
					Revision: RevisionRef{TimelineID: "10", RevisionIndex: 2},
					Paths:    []string{"$.spec.containers[0].image"},
					Callouts: []DiffExcerptCallout{{Text: "image", Side: ExcerptCalloutSideAdded, Label: "Updated"}},
				},
			},
			ManifestExcerpts: []ManifestExcerpt{
				{
					TimelineID:    "10",
					RevisionIndex: &wantRevIdx,
					Time:          &wantStart,
					Paths:         []string{"$.spec.replicas"},
					Callouts:      []ExcerptCallout{{Text: "replicas", Label: "Desired"}},
				},
			},
			LogExcerpts: []LogExcerpt{
				{
					LogID:    "42",
					Windows:  []SliceWindow{{Query: "OOM"}},
					Callouts: []ExcerptCallout{{Text: "OOM", Label: "Killed"}},
				},
			},
			Connectors: []ConnectorAnnotation{
				{
					From:  Anchor{TimelineID: "10", Time: &wantStart},
					To:    Anchor{TimelineID: "20", Time: &wantEnd},
					Label: "Caused",
				},
			},
			Callouts: []CalloutAnnotation{
				{
					Anchor: Anchor{TimelineID: "10", Time: &wantStart},
					Label:  "Note",
				},
			},
		},
	}

	cloned := orig.Clone()
	cloned.TimelineIDs[0] = 99
	*cloned.Filter.ExcludeTimelinesWithoutLogs = false
	cloned.Annotations.ClearLayers[0] = AnnotationLayerAll
	cloned.Annotations.RemoveIDs[0] = "MUTATED"
	cloned.Annotations.Palette[0].Color = "blue"
	*cloned.Annotations.DimUnlistedRows = false
	*cloned.Annotations.Markers[0].Anchor.RevisionIndex = 99
	*cloned.Annotations.Spans[0].Start.Time = wantStart.Add(time.Minute)
	*cloned.Annotations.Spans[0].End.Time = wantEnd.Add(time.Minute)
	cloned.Annotations.Spans[0].TimelineIDs[0] = "99"
	*cloned.Annotations.Spans[0].IncludeSubtree = false
	cloned.Annotations.RowHighlights[0].TimelineIDs[0] = "99"
	*cloned.Annotations.RowHighlights[0].IncludeSubtree = false
	cloned.Annotations.DiffExcerpts[0].Paths[0] = "$.mutated"
	cloned.Annotations.DiffExcerpts[0].Callouts[0].Label = "MUTATED"
	*cloned.Annotations.ManifestExcerpts[0].RevisionIndex = 77
	*cloned.Annotations.ManifestExcerpts[0].Time = wantStart.Add(5 * time.Minute)
	cloned.Annotations.ManifestExcerpts[0].Paths[0] = "$.mutated"
	cloned.Annotations.ManifestExcerpts[0].Callouts[0].Label = "MUTATED"
	cloned.Annotations.LogExcerpts[0].Windows[0].Query = "MUTATED"
	cloned.Annotations.LogExcerpts[0].Callouts[0].Label = "MUTATED"
	*cloned.Annotations.Connectors[0].From.Time = wantStart.Add(2 * time.Minute)
	*cloned.Annotations.Connectors[0].To.Time = wantEnd.Add(2 * time.Minute)
	*cloned.Annotations.Callouts[0].Anchor.Time = wantStart.Add(3 * time.Minute)

	if diff := cmp.Diff(wantOrig, orig); diff != "" {
		t.Errorf("orig mutated after Clone() edits (-want +got):\n%s", diff)
	}
}

// Verifies rowHighlights with an empty paletteId default to the built-in default palette while keeping explicit highlights unchanged.
func TestAssignInheritedPaletteIDs_RowHighlightDefaultPalette(t *testing.T) {
	reg, errRes := buildPaletteRegistry(context.Background(), []PaletteEntry{{ID: "trigger", Color: "amber"}})
	if errRes != nil {
		t.Fatalf("buildPaletteRegistry() unexpected error = %+v", errRes)
	}
	overlay := &Overlay{
		RowHighlights: []ResolvedRowHighlight{
			{ID: "row-highlight-1", RoleLabel: "DEFAULT", TimelineIDs: []uint32{10}},
			{ID: "row-highlight-2", RoleLabel: "TRIGGER", TimelineIDs: []uint32{20}, PaletteID: "trigger"},
		},
	}

	assignInheritedPaletteIDs(overlay, reg)

	wantHighlights := []ResolvedRowHighlight{
		{ID: "row-highlight-1", RoleLabel: "DEFAULT", TimelineIDs: []uint32{10}, PaletteID: "default"},
		{ID: "row-highlight-2", RoleLabel: "TRIGGER", TimelineIDs: []uint32{20}, PaletteID: "trigger"},
	}
	wantPalette := []ResolvedPaletteColors{
		{ID: "trigger", Main: "#b45309", OnMain: "#fafafa", Soft: "rgba(180, 83, 9, 0.13)", Surface: "#f8eee6"},
		{ID: "default", Main: "#1976d2", OnMain: "#fafafa", Soft: "rgba(25, 118, 210, 0.13)", Surface: "#e8f1fb"},
	}
	if diff := cmp.Diff(wantHighlights, overlay.RowHighlights); diff != "" {
		t.Errorf("RowHighlights mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantPalette, overlay.Palette); diff != "" {
		t.Errorf("Palette mismatch (-want +got):\n%s", diff)
	}
}

// Verifies spans and connectors inherit the narrowest (and later on ties) enclosing row highlight palette and fall back to default otherwise.
func TestAssignInheritedPaletteIDs_SpansAndConnectors(t *testing.T) {
	reg, errRes := buildPaletteRegistry(context.Background(), []PaletteEntry{
		{ID: "trigger", Color: "amber"},
		{ID: "victim", Color: "red"},
		{ID: "control", Color: "green"},
	})
	if errRes != nil {
		t.Fatalf("buildPaletteRegistry() unexpected error = %+v", errRes)
	}
	overlay := &Overlay{
		RowHighlights: []ResolvedRowHighlight{
			{ID: "row-highlight-1", RoleLabel: "TRIGGER", TimelineIDs: []uint32{10, 11}, PaletteID: "trigger"},
			{ID: "row-highlight-broad", RoleLabel: "CONTROL", TimelineIDs: []uint32{10, 11, 12}, PaletteID: "control"},
			{ID: "row-highlight-tie-1", RoleLabel: "TRIGGER", TimelineIDs: []uint32{20}, PaletteID: "trigger"},
			{ID: "row-highlight-2", RoleLabel: "VICTIM", TimelineIDs: []uint32{20}, PaletteID: "victim"},
		},
		Spans: []ResolvedSpan{
			{ID: "span-shared", TimelineIDs: []uint32{10, 11}},
			{ID: "span-mixed", TimelineIDs: []uint32{10, 20}},
			{ID: "span-unhighlighted", TimelineIDs: []uint32{30}},
		},
		Connectors: []ResolvedConnector{
			{ID: "conn-from-trigger", FromTimelineID: 10, ToTimelineID: 30},
			{ID: "conn-to-victim", FromTimelineID: 30, ToTimelineID: 20},
			{ID: "conn-default", FromTimelineID: 30, ToTimelineID: 31},
		},
	}

	assignInheritedPaletteIDs(overlay, reg)

	wantSpans := []ResolvedSpan{
		{ID: "span-shared", TimelineIDs: []uint32{10, 11}, PaletteID: "trigger"},
		{ID: "span-mixed", TimelineIDs: []uint32{10, 20}, PaletteID: "default"},
		{ID: "span-unhighlighted", TimelineIDs: []uint32{30}, PaletteID: "default"},
	}
	wantConnectors := []ResolvedConnector{
		{ID: "conn-from-trigger", FromTimelineID: 10, ToTimelineID: 30, PaletteID: "trigger"},
		{ID: "conn-to-victim", FromTimelineID: 30, ToTimelineID: 20, PaletteID: "victim"},
		{ID: "conn-default", FromTimelineID: 30, ToTimelineID: 31, PaletteID: "default"},
	}
	if diff := cmp.Diff(wantSpans, overlay.Spans); diff != "" {
		t.Errorf("Spans mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantConnectors, overlay.Connectors); diff != "" {
		t.Errorf("Connectors mismatch (-want +got):\n%s", diff)
	}
}

// TestAssignInheritedPaletteIDs_ExcerptCallouts verifies excerpt callouts inherit their parent card's finalized palette, preserve explicit overrides, and emit default palette when needed.
func TestAssignInheritedPaletteIDs_ExcerptCallouts(t *testing.T) {
	reg, errRes := buildPaletteRegistry(context.Background(), []PaletteEntry{
		{ID: "trigger", Color: "amber"},
		{ID: "victim", Color: "red"},
	})
	if errRes != nil {
		t.Fatalf("buildPaletteRegistry() unexpected error = %+v", errRes)
	}
	overlay := &Overlay{
		RowHighlights: []ResolvedRowHighlight{
			{ID: "rh-1", TimelineIDs: []uint32{10}, PaletteID: "victim"},
		},
		Excerpts: []ResolvedExcerptCard{
			{
				ID:         "ex-1",
				TimelineID: 10,
				Callouts: []ResolvedExcerptCallout{
					{ID: "c1", LineIndex: 0, Label: "Inherited"},
					{ID: "c2", LineIndex: 1, Label: "Overridden", PaletteID: "trigger"},
				},
			},
			{
				ID:         "ex-2",
				TimelineID: 99,
				Callouts: []ResolvedExcerptCallout{
					{ID: "c1", LineIndex: 0, Label: "Defaulted"},
				},
			},
		},
	}

	assignInheritedPaletteIDs(overlay, reg)

	wantExcerpts := []ResolvedExcerptCard{
		{
			ID:         "ex-1",
			TimelineID: 10,
			PaletteID:  "victim",
			Callouts: []ResolvedExcerptCallout{
				{ID: "c1", LineIndex: 0, Label: "Inherited", PaletteID: "victim"},
				{ID: "c2", LineIndex: 1, Label: "Overridden", PaletteID: "trigger"},
			},
		},
		{
			ID:         "ex-2",
			TimelineID: 99,
			PaletteID:  "default",
			Callouts: []ResolvedExcerptCallout{
				{ID: "c1", LineIndex: 0, Label: "Defaulted", PaletteID: "default"},
			},
		},
	}
	if diff := cmp.Diff(wantExcerpts, overlay.Excerpts); diff != "" {
		t.Errorf("Excerpts mismatch (-want +got):\n%s", diff)
	}
	wantPaletteIDs := []string{"trigger", "victim", "default"}
	gotPaletteIDs := make([]string, len(overlay.Palette))
	for i, p := range overlay.Palette {
		gotPaletteIDs[i] = p.ID
	}
	if diff := cmp.Diff(wantPaletteIDs, gotPaletteIDs); diff != "" {
		t.Errorf("Palette IDs mismatch (-want +got):\n%s", diff)
	}
}
