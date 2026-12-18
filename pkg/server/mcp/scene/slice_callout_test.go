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
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestSliceUnifiedDiff_Callouts verifies diff callout resolution across added, deleted, context, path-only, path+text, occurrence, underline-only, and UTF-8 spans.
func TestSliceUnifiedDiff_Callouts(t *testing.T) {
	oldYAML := `spec:
  replicas: 1
  image: app:v1
  note: 状態良好
`
	newYAML := `spec:
  replicas: 3
  image: app:v1
  note: 状態異常
`

	type calloutOutcome struct {
		Lines    []ExcerptLine
		Callouts []ResolvedExcerptCallout
	}

	testCases := []struct {
		name     string
		paths    []string
		callouts []DiffExcerptCallout
		want     calloutOutcome
	}{
		// Resolves added and deleted side-filtered path callouts on a replaced scalar field.
		{
			name:  "side filters disambiguate replaced scalar",
			paths: []string{"$.spec.replicas"},
			callouts: []DiffExcerptCallout{
				{Path: "$.spec.replicas", Side: ExcerptCalloutSideDeleted, Label: "Previous"},
				{Path: "$.spec.replicas", Side: ExcerptCalloutSideAdded, Text: "3", Label: "Scaled up", PaletteID: "trigger"},
			},
			want: calloutOutcome{
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindContext, OldLineNum: 1, NewLineNum: 1, Text: "spec:", Ancestor: true},
					{
						Kind:       ExcerptLineKindDeleted,
						OldLineNum: 2,
						Text:       "  replicas: 1",
						Parts:      []LinePart{{Text: "  "}, {Text: "replicas: 1", CalloutID: "c1"}},
					},
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 2,
						Text:       "  replicas: 3",
						Parts:      []LinePart{{Text: "  replicas: "}, {Text: "3", CalloutID: "c2"}},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 3, Text: "3 diff lines omitted"},
				},
				Callouts: []ResolvedExcerptCallout{
					{ID: "c1", LineIndex: 1, Label: "Previous"},
					{ID: "c2", LineIndex: 2, Label: "Scaled up", PaletteID: "trigger"},
				},
			},
		},
		// Deduplicates an unchanged context line matching both old and new documents when path-only is used.
		{
			name:  "deduplicates unchanged context line",
			paths: []string{"$.spec.image"},
			callouts: []DiffExcerptCallout{
				{Path: "$.spec.image", Label: "Unchanged"},
			},
			want: calloutOutcome{
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindContext, OldLineNum: 1, NewLineNum: 1, Text: "spec:", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
					{
						Kind:       ExcerptLineKindContext,
						OldLineNum: 3,
						NewLineNum: 3,
						Text:       "  image: app:v1",
						Parts:      []LinePart{{Text: "  "}, {Text: "image: app:v1", CalloutID: "c1"}},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
				},
				Callouts: []ResolvedExcerptCallout{
					{ID: "c1", LineIndex: 2, Label: "Unchanged"},
				},
			},
		},
		// Selects the second occurrence across deleted and added lines and supports underline-only UTF-8 spans.
		{
			name:  "occurrence selection and UTF-8 underline-only callout",
			paths: []string{"$.spec.replicas", "$.spec.note"},
			callouts: []DiffExcerptCallout{
				{Path: "$.spec.replicas", Occurrence: 2, Label: "Second match"},
				{Path: "$.spec.note", Side: ExcerptCalloutSideAdded, Text: "異常"},
			},
			want: calloutOutcome{
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindContext, OldLineNum: 1, NewLineNum: 1, Text: "spec:", Ancestor: true},
					{Kind: ExcerptLineKindDeleted, OldLineNum: 2, Text: "  replicas: 1"},
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 2,
						Text:       "  replicas: 3",
						Parts:      []LinePart{{Text: "  "}, {Text: "replicas: 3", CalloutID: "c1"}},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 1, Text: "1 unchanged line omitted"},
					{Kind: ExcerptLineKindDeleted, OldLineNum: 4, Text: "  note: 状態良好"},
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 4,
						Text:       "  note: 状態異常",
						Parts:      []LinePart{{Text: "  note: 状態"}, {Text: "異常", CalloutID: "c2"}},
					},
				},
				Callouts: []ResolvedExcerptCallout{
					{ID: "c1", LineIndex: 2, Label: "Second match"},
					{ID: "c2", LineIndex: 5},
				},
			},
		},
		// Allows two adjacent non-overlapping callouts on the same rendered line.
		{
			name:  "adjacent spans on same line succeed",
			paths: []string{"$.spec.image"},
			callouts: []DiffExcerptCallout{
				{Side: ExcerptCalloutSideContext, Text: "app", Label: "Repo"},
				{Side: ExcerptCalloutSideContext, Text: ":v1", Label: "Tag"},
			},
			want: calloutOutcome{
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindContext, OldLineNum: 1, NewLineNum: 1, Text: "spec:", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
					{
						Kind:       ExcerptLineKindContext,
						OldLineNum: 3,
						NewLineNum: 3,
						Text:       "  image: app:v1",
						Parts: []LinePart{
							{Text: "  image: "},
							{Text: "app", CalloutID: "c1"},
							{Text: ":v1", CalloutID: "c2"},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
				},
				Callouts: []ResolvedExcerptCallout{
					{ID: "c1", LineIndex: 2, Label: "Repo"},
					{ID: "c2", LineIndex: 2, Label: "Tag"},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SliceUnifiedDiff(oldYAML, newYAML, false, DiffSliceOptions{
				Paths:    tc.paths,
				Callouts: tc.callouts,
			})

			if err != nil {
				t.Fatalf("SliceUnifiedDiff() unexpected error = %v", err)
			}
			actual := calloutOutcome{Lines: got.Lines, Callouts: got.Callouts}
			if diff := cmp.Diff(tc.want, actual); diff != "" {
				t.Errorf("SliceUnifiedDiff() callouts mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestSliceManifestBody_Callouts verifies manifest callout resolution for scalar, mapping key, and path+text selectors.
func TestSliceManifestBody_Callouts(t *testing.T) {
	manifestYAML := `spec:
  target:
    type: Utilization
    averageUtilization: 40
  other:
    averageUtilization: 40
`

	got, err := SliceManifestBody(manifestYAML, ManifestSliceOptions{
		Paths: []string{"$.spec"},
		Callouts: []ExcerptCallout{
			{Path: "$.spec.target", Label: "Target section"},
			{Path: "$.spec.target.averageUtilization", Text: "40", Label: "Threshold"},
		},
	})

	if err != nil {
		t.Fatalf("SliceManifestBody() unexpected error = %v", err)
	}
	wantLines := []ExcerptLine{
		{Kind: ExcerptLineKindContext, NewLineNum: 1, Text: "spec:"},
		{
			Kind:       ExcerptLineKindContext,
			NewLineNum: 2,
			Text:       "  target:",
			Parts:      []LinePart{{Text: "  "}, {Text: "target:", CalloutID: "c1"}},
		},
		{Kind: ExcerptLineKindContext, NewLineNum: 3, Text: "    type: Utilization"},
		{
			Kind:       ExcerptLineKindContext,
			NewLineNum: 4,
			Text:       "    averageUtilization: 40",
			Parts:      []LinePart{{Text: "    averageUtilization: "}, {Text: "40", CalloutID: "c2"}},
		},
		{Kind: ExcerptLineKindContext, NewLineNum: 5, Text: "  other:"},
		{Kind: ExcerptLineKindContext, NewLineNum: 6, Text: "    averageUtilization: 40"},
	}
	wantCallouts := []ResolvedExcerptCallout{
		{ID: "c1", LineIndex: 1, Label: "Target section"},
		{ID: "c2", LineIndex: 3, Label: "Threshold"},
	}
	if diff := cmp.Diff(wantLines, got.Lines); diff != "" {
		t.Errorf("Lines mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantCallouts, got.Callouts); diff != "" {
		t.Errorf("Callouts mismatch (-want +got):\n%s", diff)
	}
}

// TestSliceLogBody_Callouts verifies log callouts across SUMMARY-only, expanded multiline textPayload, and path-scoped selectors excluding SUMMARY.
func TestSliceLogBody_Callouts(t *testing.T) {
	logYAML := `severity: ERROR
textPayload: "line1: panic\nline2: OOMKilled"
`
	summary := "Container OOMKilled"

	testCases := []struct {
		name     string
		opts     LogSliceOptions
		want     []ResolvedExcerptCallout
		wantPart map[int][]LinePart
	}{
		// Matches SUMMARY when no windows are provided and path is omitted.
		{
			name: "summary-only log matches text-only callout",
			opts: LogSliceOptions{
				Callouts: []ExcerptCallout{{Text: "OOMKilled", Label: "Exit 137"}},
			},
			want: []ResolvedExcerptCallout{{ID: "c1", LineIndex: 0, Label: "Exit 137"}},
			wantPart: map[int][]LinePart{
				0: {{Text: "Container "}, {Text: "OOMKilled", CalloutID: "c1"}},
			},
		},
		// Excludes SUMMARY when path is specified and resolves path-only and path+text on expanded multiline textPayload.
		{
			name: "path excludes summary and maps expanded multiline lines",
			opts: LogSliceOptions{
				Windows: []SliceWindow{{Path: "$.textPayload"}},
				Callouts: []ExcerptCallout{
					{Path: "$.textPayload", Label: "Payload header"},
					{Path: "$.textPayload", Text: "OOMKilled", Label: "Inside payload"},
				},
			},
			want: []ResolvedExcerptCallout{
				{ID: "c1", LineIndex: 2, Label: "Payload header"},
				{ID: "c2", LineIndex: 4, Label: "Inside payload"},
			},
			wantPart: map[int][]LinePart{
				2: {{Text: "textPayload: |", CalloutID: "c1"}},
				4: {{Text: "  line2: "}, {Text: "OOMKilled", CalloutID: "c2"}},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SliceLogBody(logYAML, summary, tc.opts)

			if err != nil {
				t.Fatalf("SliceLogBody() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.want, got.Callouts); diff != "" {
				t.Errorf("Callouts mismatch (-want +got):\n%s", diff)
			}
			for idx, wantParts := range tc.wantPart {
				if diff := cmp.Diff(wantParts, got.Lines[idx].Parts); diff != "" {
					t.Errorf("Lines[%d].Parts mismatch (-want +got):\n%s", idx, diff)
				}
			}
		})
	}
}

// TestSliceCallout_InvalidErrors verifies invalid callout selectors and overlapping spans return InvalidExcerptCalloutError.
func TestSliceCallout_InvalidErrors(t *testing.T) {
	oldYAML := `spec:
  replicas: 1
`
	newYAML := `spec:
  replicas: 3
`

	testCases := []struct {
		name     string
		callouts []DiffExcerptCallout
		want     *InvalidExcerptCalloutError
	}{
		// Rejects a callout with neither path nor text.
		{
			name:     "empty path and text",
			callouts: []DiffExcerptCallout{{Path: "   ", Label: "Empty"}},
			want:     &InvalidExcerptCalloutError{CalloutIndex: 0, Reason: "specify path, text, or both"},
		},
		// Rejects an invalid JSONPath expression on a callout.
		{
			name:     "invalid JSONPath",
			callouts: []DiffExcerptCallout{{Path: "$.spec["}},
			want:     &InvalidExcerptCalloutError{CalloutIndex: 0, Reason: `invalid JSONPath "$.spec[": unclosed '[' in JSONPath`},
		},
		// Rejects an unsupported diff side value.
		{
			name:     "invalid diff side",
			callouts: []DiffExcerptCallout{{Text: "3", Side: "both"}},
			want:     &InvalidExcerptCalloutError{CalloutIndex: 0, Reason: `unsupported side "both" (use added, deleted, or context)`},
		},
		// Rejects a negative occurrence index.
		{
			name:     "negative occurrence",
			callouts: []DiffExcerptCallout{{Text: "3", Occurrence: -1}},
			want:     &InvalidExcerptCalloutError{CalloutIndex: 0, Reason: "occurrence must be greater than or equal to 0"},
		},
		// Rejects two callouts whose resolved spans overlap on the same line.
		{
			name: "overlapping spans on same line",
			callouts: []DiffExcerptCallout{
				{Side: ExcerptCalloutSideAdded, Text: "replicas: 3"},
				{Side: ExcerptCalloutSideAdded, Text: "licas"},
			},
			want: &InvalidExcerptCalloutError{CalloutIndex: 1, Reason: "overlaps with callout 0 on +2"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := SliceUnifiedDiff(oldYAML, newYAML, false, DiffSliceOptions{
				Paths:    []string{"$.spec.replicas"},
				Callouts: tc.callouts,
			})

			var got *InvalidExcerptCalloutError
			if !errors.As(err, &got) {
				t.Fatalf("err = %T (%v), want *InvalidExcerptCalloutError", err, err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("InvalidExcerptCalloutError mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestSliceCallout_NotFoundAndAmbiguousErrors verifies out-of-slice paths, summary-only log path selectors, out-of-range occurrence, and ambiguous diff matches.
func TestSliceCallout_NotFoundAndAmbiguousErrors(t *testing.T) {
	oldYAML := `spec:
  replicas: 1
  hidden: secret
`
	newYAML := `spec:
  replicas: 3
  hidden: secret
`

	_, outsideErr := SliceManifestBody(newYAML, ManifestSliceOptions{
		Paths:    []string{"$.spec.replicas"},
		Callouts: []ExcerptCallout{{Path: "$.spec.hidden"}},
	})
	var outsideTarget *ExcerptCalloutNotFoundError
	if !errors.As(outsideErr, &outsideTarget) {
		t.Fatalf("outside-slice err = %T (%v), want *ExcerptCalloutNotFoundError", outsideErr, outsideErr)
	}
	if outsideTarget.MatchCount != 0 {
		t.Errorf("outside-slice MatchCount = %d, want 0", outsideTarget.MatchCount)
	}

	_, summaryPathErr := SliceLogBody("msg: ok\n", "ok", LogSliceOptions{
		Callouts: []ExcerptCallout{{Path: "$.msg"}},
	})
	var summaryTarget *ExcerptCalloutNotFoundError
	if !errors.As(summaryPathErr, &summaryTarget) {
		t.Fatalf("summary-only path err = %T (%v), want *ExcerptCalloutNotFoundError", summaryPathErr, summaryPathErr)
	}

	_, occErr := SliceUnifiedDiff(oldYAML, newYAML, false, DiffSliceOptions{
		Paths:    []string{"$.spec.replicas"},
		Callouts: []DiffExcerptCallout{{Text: "replicas", Occurrence: 3}},
	})
	var occTarget *ExcerptCalloutNotFoundError
	if !errors.As(occErr, &occTarget) {
		t.Fatalf("occurrence err = %T (%v), want *ExcerptCalloutNotFoundError", occErr, occErr)
	}
	if occTarget.MatchCount != 2 {
		t.Errorf("occurrence MatchCount = %d, want 2", occTarget.MatchCount)
	}
	if occTarget.Occurrence != 3 {
		t.Errorf("occurrence Occurrence = %d, want 3", occTarget.Occurrence)
	}

	_, ambErr := SliceUnifiedDiff(oldYAML, newYAML, false, DiffSliceOptions{
		Paths:    []string{"$.spec.replicas"},
		Callouts: []DiffExcerptCallout{{Path: "$.spec.replicas"}},
	})
	var ambTarget *AmbiguousExcerptCalloutError
	if !errors.As(ambErr, &ambTarget) {
		t.Fatalf("ambiguous err = %T (%v), want *AmbiguousExcerptCalloutError", ambErr, ambErr)
	}
	if ambTarget.MatchCount != 2 {
		t.Errorf("ambiguous MatchCount = %d, want 2", ambTarget.MatchCount)
	}
	if !ambTarget.IsDiff {
		t.Errorf("ambiguous IsDiff = false, want true")
	}
}

// TestResolve_ExcerptCalloutMetadataValidation verifies Resolve rejects overlong callout labels and unknown paletteIds, and resolves inherited/overridden callout palettes end-to-end.
func TestResolve_ExcerptCalloutMetadataValidation(t *testing.T) {
	fx := setupResolverFixture(t)
	ctx := context.Background()
	revOne := 1
	tooLongLabel := strings.Repeat("x", maxAnnotationRunes+1)

	testCases := []struct {
		name         string
		spec         Spec
		wantErrRes   *mcpsdk.CallToolResult
		wantCallouts []ResolvedExcerptCallout
	}{
		// Rejects a callout label longer than maxAnnotationRunes.
		{
			name: "label exceeds max runes",
			spec: Spec{
				InspectionID: fx.inspectionID,
				Annotations: &Annotations{
					DiffExcerpts: []DiffExcerpt{
						{
							Revision: RevisionRef{TimelineID: idStr(fx.nodeTimelineID), RevisionIndex: 1},
							Paths:    []string{"$.status.reason"},
							Callouts: []DiffExcerptCallout{{Text: "KubeletNotReady", Label: tooLongLabel}},
						},
					},
				},
			},
			wantErrRes: wantErrorResult("INVALID_ARGUMENT", "`annotations.diffExcerpts[0].callouts[0].label` exceeds maximum length of 120 characters."),
		},
		// Rejects an unregistered callout paletteId.
		{
			name: "unknown paletteId",
			spec: Spec{
				InspectionID: fx.inspectionID,
				Annotations: &Annotations{
					ManifestExcerpts: []ManifestExcerpt{
						{
							TimelineID:    idStr(fx.nodeTimelineID),
							RevisionIndex: &revOne,
							Paths:         []string{"$.status.reason"},
							Callouts:      []ExcerptCallout{{Text: "KubeletNotReady", PaletteID: "missing"}},
						},
					},
				},
			},
			wantErrRes: wantErrorResult(
				"UNKNOWN_PALETTE_ID",
				"`annotations.manifestExcerpts[0].callouts[0].paletteId` references unregistered palette ID `missing` (`annotations.palette` is empty).",
				"Register `{ id, color }` in `annotations.palette` (presets: `blue`, `amber`, `red`, `green`, `purple`, `teal`, `indigo`, `pink`, `brown`, `slate`, or `#RRGGBB`), or omit `paletteId` to inherit automatically.",
			),
		},
		// Inherits the card palette onto omitted callout paletteId while keeping explicit callout overrides.
		{
			name: "inherits card palette and preserves explicit override",
			spec: Spec{
				InspectionID: fx.inspectionID,
				Annotations: &Annotations{
					Palette: []PaletteEntry{
						{ID: "victim", Color: "red"},
						{ID: "trigger", Color: "amber"},
					},
					DiffExcerpts: []DiffExcerpt{
						{
							Revision:  RevisionRef{TimelineID: idStr(fx.nodeTimelineID), RevisionIndex: 1},
							Paths:     []string{"$.status.reason"},
							PaletteID: "victim",
							Callouts: []DiffExcerptCallout{
								{Side: ExcerptCalloutSideDeleted, Text: "KubeletReady", Label: "Before"},
								{Side: ExcerptCalloutSideAdded, Text: "KubeletNotReady", Label: "After", PaletteID: " trigger "},
							},
						},
					},
				},
			},
			wantCallouts: []ResolvedExcerptCallout{
				{ID: "c1", LineIndex: 2, Label: "Before", PaletteID: "victim"},
				{ID: "c2", LineIndex: 3, Label: "After", PaletteID: "trigger"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			specCopy := tc.spec.Clone()
			applied := fx.wb.ResolveFilter(specCopy.Filter)

			overlay, errRes, err := Resolve(ctx, fx.wb, fx.inspectionID, &specCopy, applied)

			if err != nil {
				t.Fatalf("Resolve() unexpected error = %v", err)
			}
			if tc.wantErrRes != nil {
				if diff := cmp.Diff(tc.wantErrRes, errRes, ignoreMCPUnexported); diff != "" {
					t.Errorf("Resolve() error result mismatch (-want +got):\n%s", diff)
				}
				return
			}
			if errRes != nil {
				t.Fatalf("Resolve() unexpected errRes = %+v", errRes)
			}
			if diff := cmp.Diff(tc.wantCallouts, overlay.Excerpts[0].Callouts); diff != "" {
				t.Errorf("Excerpts[0].Callouts mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
