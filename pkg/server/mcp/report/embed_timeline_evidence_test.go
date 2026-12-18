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

package report

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
)

// TestTimelineEvidenceEmbedder_Render verifies table output, escaping, empty scenes, badge filtering, and details output with excerpts and queries.
func TestTimelineEvidenceEmbedder_Render(t *testing.T) {
	base := time.Date(2026, 1, 15, 10, 12, 0, 0, time.UTC)
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary: "diff log",
				at:      base.Add(4 * time.Second),
				yamlBody: `insertId: "abc-123"
timestamp: "2026-01-15T10:12:04Z"
`,
			},
		},
	})
	store := scene.NewStore(time.Hour)
	rev := 3
	richScene := issueTestScene(t, store, "insp-1", &scene.Overlay{
		Markers: []scene.ResolvedMarker{
			{
				ID:           "m-2",
				Badge:        "E2",
				Label:        "Audit | <!-- x -->",
				Style:        scene.MarkerStylePin,
				TimeMs:       base.Add(10 * time.Second).UnixMilli(),
				LogTimestamp: "2026-01-15T10:12:10Z",
				AuditID:      "aud-9",
			},
		},
		Excerpts: []scene.ResolvedExcerptCard{
			{
				ID:            "ex-1",
				Kind:          scene.ExcerptKindDiff,
				Badge:         "E1",
				TimeMs:        base.Add(4 * time.Second).UnixMilli(),
				LogTimestamp:  "2026-01-15T10:12:04Z",
				TimelineID:    42,
				LogID:         1,
				RevisionIndex: &rev,
				ResourcePath:  "pod/default/api",
				Principal:     "system:sa",
				InsertID:      "abc-123",
				Title:         "Image updated",
				Note:          "Rollout triggered",
				Lines: []scene.ExcerptLine{
					{
						Kind: scene.ExcerptLineKindDeleted,
						Text: "image: v1",
					},
					{
						Kind: scene.ExcerptLineKindAdded,
						Text: "image: v2",
					},
					{
						Kind: scene.ExcerptLineKindOmitted,
						Text: "2 diff lines omitted",
					},
				},
			},
		},
	})
	emptyScene := issueTestScene(t, store, "insp-1", &scene.Overlay{})

	testCases := []struct {
		name      string
		sceneID   string
		extraYAML string
		want      string
	}{
		// Renders an empty-scene placeholder when no resolved evidence rows exist.
		{
			name:    "empty scene",
			sceneID: emptyScene.SceneID,
			want:    "_No resolved evidence._",
		},
		// Renders the default table escaping pipes and HTML comment openers while wrapping insertId and auditID in code spans.
		{
			name:    "default table escapes plain cells",
			sceneID: richScene.SceneID,
			want: strings.Join([]string{
				"| Badge | Kind | UTC Time | Resource | Principal | KHI Pointer | External ID | Label |",
				"| --- | --- | --- | --- | --- | --- | --- | --- |",
				"| E1 | diff | 2026-01-15T10:12:04Z | pod/default/api | system:sa | timelineId=42 / logId=1 / revisionIndex=3 | `abc-123` | Image updated — Rollout triggered |",
				`| E2 | marker | 2026-01-15T10:12:10Z | - | - | - | ` + "`aud-9`" + ` | Audit \| &lt;!-- x --> |`,
			}, "\n"),
		},
		// Filters deduplicated badges in chronological order and renders details with custom heading level, excerpts, and queries.
		{
			name:    "details with badges, excerpts, and queries",
			sceneID: richScene.SceneID,
			extraYAML: `  style: "details"
  headingLevel: 3
  includeQueries: true
  badges:
    - "E2"
    - "E1"
    - "E1"
`,
			want: strings.Join([]string{
				"### [E1] Image updated",
				"",
				"- UTC Time: 2026-01-15T10:12:04Z",
				"- Kind: diff",
				"- Resource: pod/default/api",
				"- Principal: system:sa",
				"- KHI Pointer: timelineId=42 / logId=1 / revisionIndex=3",
				"- External ID: `abc-123`",
				"- Note: Rollout triggered",
				"",
				"```yaml",
				"- image: v1",
				"+ image: v2",
				"# ... (2 diff lines omitted)",
				"```",
				"",
				"```log",
				`insertId="abc-123"`,
				`timestamp="2026-01-15T10:12:04Z"`,
				"```",
				"",
				"### [E2] Audit | &lt;!-- x -->",
				"",
				"- UTC Time: 2026-01-15T10:12:10Z",
				"- Kind: marker",
				"- Resource: -",
				"- Principal: -",
				"- KHI Pointer: -",
				"- External ID: `aud-9`",
				"- Query: unavailable",
			}, "\n"),
		},
		// Filters down to a single badge and omits excerpts and queries when disabled.
		{
			name:    "details single badge without excerpts or queries",
			sceneID: richScene.SceneID,
			extraYAML: `  style: "details"
  includeExcerpts: false
  includeQueries: false
  badges:
    - "E1"
`,
			want: strings.Join([]string{
				"#### [E1] Image updated",
				"",
				"- UTC Time: 2026-01-15T10:12:04Z",
				"- Kind: diff",
				"- Resource: pod/default/api",
				"- Principal: system:sa",
				"- KHI Pointer: timelineId=42 / logId=1 / revisionIndex=3",
				"- External ID: `abc-123`",
				"- Note: Rollout triggered",
			}, "\n"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			eng := NewEngine(NewDefaultRegistry())
			ectx := NewEmbedContext([]string{
				"insp-1",
			}, loader, store)
			directive := `<!-- khi:embed
type: timeline_evidence
args:
  sceneId: "` + tc.sceneID + `"
` + tc.extraYAML + "-->"

			res, diags, err := eng.Render(context.Background(), ectx, directive)

			if err != nil {
				t.Fatalf("Render() unexpected error: %v", err)
			}
			if len(diags) != 0 {
				t.Fatalf("Render() unexpected diagnostics: %+v", diags)
			}
			if diff := cmp.Diff(wrapTestEmbed(directive, tc.want), res.Markdown); diff != "" {
				t.Errorf("Render() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestTimelineEvidenceEmbedder_Validate verifies style/option constraints, expired/missing scenes, scope checks, and missing badges.
func TestTimelineEvidenceEmbedder_Validate(t *testing.T) {
	activeStore := scene.NewStore(time.Hour)
	inScope := issueTestScene(t, activeStore, "insp-1", &scene.Overlay{
		Markers: []scene.ResolvedMarker{
			{
				ID:    "m-1",
				Badge: "E1",
			},
		},
	})
	outOfScope := issueTestScene(t, activeStore, "insp-other", nil)
	expiredStore := scene.NewStore(0)
	expired := issueTestScene(t, expiredStore, "insp-1", nil)

	testCases := []struct {
		name      string
		store     *scene.Store
		argsYAML  string
		wantCodes []string
	}{
		// Rejects details-only options when style defaults to table.
		{
			name:  "details options rejected on table style",
			store: activeStore,
			argsYAML: `  sceneId: "` + inScope.SceneID + `"
  includeExcerpts: false
  includeQueries: true
  headingLevel: 3
`,
			wantCodes: []string{
				CodeInvalidArgument,
				CodeInvalidArgument,
				CodeInvalidArgument,
			},
		},
		// Rejects headingLevel outside 2..6.
		{
			name:  "headingLevel out of range",
			store: activeStore,
			argsYAML: `  sceneId: "` + inScope.SceneID + `"
  style: "details"
  headingLevel: 7
`,
			wantCodes: []string{
				CodeInvalidArgument,
			},
		},
		// Rejects missing sceneId and unsupported style values.
		{
			name:  "missing sceneId and invalid style",
			store: activeStore,
			argsYAML: `  style: "cards"
  headingLevel: 1
`,
			wantCodes: []string{
				CodeInvalidArgument,
				CodeInvalidArgument,
				CodeInvalidArgument,
			},
		},
		// Reports SCENE_UNAVAILABLE when the scene TTL has elapsed.
		{
			name:  "expired scene",
			store: expiredStore,
			argsYAML: `  sceneId: "` + expired.SceneID + `"
`,
			wantCodes: []string{
				CodeSceneUnavailable,
			},
		},
		// Reports SCENE_UNAVAILABLE when the scene ID does not exist.
		{
			name:  "missing scene",
			store: activeStore,
			argsYAML: `  sceneId: "scn_missing"
`,
			wantCodes: []string{
				CodeSceneUnavailable,
			},
		},
		// Reports INVALID_ARGUMENT when the scene belongs to another inspection.
		{
			name:  "out of scope scene",
			store: activeStore,
			argsYAML: `  sceneId: "` + outOfScope.SceneID + `"
`,
			wantCodes: []string{
				CodeInvalidArgument,
			},
		},
		// Reports EMBED_TARGET_NOT_FOUND once per deduplicated missing badge.
		{
			name:  "missing badge deduplicated",
			store: activeStore,
			argsYAML: `  sceneId: "` + inScope.SceneID + `"
  badges:
    - "E1"
    - "NOPE"
    - "NOPE"
`,
			wantCodes: []string{
				CodeTargetNotFound,
			},
		},
		// Accepts headingLevel at the inclusive lower bound of 2.
		{
			name:  "headingLevel lower bound 2",
			store: activeStore,
			argsYAML: `  sceneId: "` + inScope.SceneID + `"
  style: "details"
  headingLevel: 2
`,
			wantCodes: []string{},
		},
		// Accepts headingLevel at the inclusive upper bound of 6.
		{
			name:  "headingLevel upper bound 6",
			store: activeStore,
			argsYAML: `  sceneId: "` + inScope.SceneID + `"
  style: "details"
  headingLevel: 6
`,
			wantCodes: []string{},
		},
		// Reports INVALID_ARGUMENT when headingLevel is not an integer.
		{
			name:  "non-integer headingLevel",
			store: activeStore,
			argsYAML: `  sceneId: "` + inScope.SceneID + `"
  headingLevel: "bad"
`,
			wantCodes: []string{
				CodeInvalidArgument,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			eng := NewEngine(NewDefaultRegistry())
			ectx := NewEmbedContext([]string{
				"insp-1",
			}, newTestLogLoader(t, nil), tc.store)
			directive := `<!-- khi:embed
type: timeline_evidence
args:
` + tc.argsYAML + "-->"

			_, diags, err := eng.Render(context.Background(), ectx, directive)

			if err != nil {
				t.Fatalf("Render() unexpected error: %v", err)
			}
			gotCodes := make([]string, len(diags))
			for i, d := range diags {
				gotCodes[i] = d.Code
			}
			if diff := cmp.Diff(tc.wantCodes, gotCodes); diff != "" {
				t.Errorf("codes mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestTimelineEvidenceEmbedder_CollectRefs verifies RefScene is emitted without includeQueries and RefSceneWithLogs when enabled.
func TestTimelineEvidenceEmbedder_CollectRefs(t *testing.T) {
	emb := &timelineEvidenceEmbedder{}

	noQueryRefs, err1 := emb.CollectRefs(EmbedRequest{
		RawYAML: `type: timeline_evidence
args:
  sceneId: "scn_1"
`,
	})
	withQueryRefs, err2 := emb.CollectRefs(EmbedRequest{
		RawYAML: `type: timeline_evidence
args:
  sceneId: "scn_1"
  style: "details"
  includeQueries: true
`,
	})
	emptyRefs, err3 := emb.CollectRefs(EmbedRequest{
		RawYAML: "type: timeline_evidence\n",
	})

	if err1 != nil || err2 != nil || err3 != nil {
		t.Fatalf("CollectRefs() unexpected errors: %v / %v / %v", err1, err2, err3)
	}
	wantNoQuery := []EmbedRef{
		{
			Kind:    RefScene,
			SceneID: "scn_1",
		},
	}
	wantWithQuery := []EmbedRef{
		{
			Kind:    RefSceneWithLogs,
			SceneID: "scn_1",
		},
	}
	if diff := cmp.Diff(wantNoQuery, noQueryRefs); diff != "" {
		t.Errorf("noQueryRefs mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantWithQuery, withQueryRefs); diff != "" {
		t.Errorf("withQueryRefs mismatch (-want +got):\n%s", diff)
	}
	if len(emptyRefs) != 0 {
		t.Errorf("emptyRefs = %+v, want empty", emptyRefs)
	}
}

// TestTimelineEvidenceEmbedder_DetailsFallbacks verifies unchanged diff lines, plain excerpt lines, missing external ID dash, and missing log query unavailability.
func TestTimelineEvidenceEmbedder_DetailsFallbacks(t *testing.T) {
	base := time.Date(2026, 1, 15, 10, 12, 0, 0, time.UTC)
	store := scene.NewStore(time.Hour)
	stored := issueTestScene(t, store, "insp-1", &scene.Overlay{
		Excerpts: []scene.ResolvedExcerptCard{
			{
				ID:           "ex-plain",
				Kind:         scene.ExcerptKindLog,
				Badge:        "E1",
				TimeMs:       base.UnixMilli(),
				LogTimestamp: "2026-01-15T10:12:00Z",
				LogID:        99,
				Title:        "Plain log",
				Lines: []scene.ExcerptLine{
					{
						Text: "level: info",
					},
				},
			},
		},
	})
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-1": {
			{
				summary:  "other log",
				yamlBody: `insertId: "other-1"`,
			},
		},
	})
	eng := NewEngine(NewDefaultRegistry())
	ectx := NewEmbedContext([]string{
		"insp-1",
	}, loader, store)

	directive := `<!-- khi:embed
type: timeline_evidence
args:
  sceneId: "` + stored.SceneID + `"
  style: "details"
  includeQueries: true
-->`
	res, diags, err := eng.Render(context.Background(), ectx, directive)
	diffLines := formatExcerptLines(string(scene.ExcerptKindDiff), []scene.ExcerptLine{
		{
			Text: "same: 1",
		},
	})

	if err != nil {
		t.Fatalf("Render() unexpected error: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("Render() unexpected diagnostics: %+v", diags)
	}
	want := strings.Join([]string{
		"#### [E1] Plain log",
		"",
		"- UTC Time: 2026-01-15T10:12:00Z",
		"- Kind: log",
		"- Resource: -",
		"- Principal: -",
		"- KHI Pointer: logId=99",
		"- External ID: -",
		"- Query: unavailable",
		"",
		"```yaml",
		"level: info",
		"```",
	}, "\n")
	if diff := cmp.Diff(wrapTestEmbed(directive, want), res.Markdown); diff != "" {
		t.Errorf("Render() mismatch (-want +got):\n%s", diff)
	}
	if diffLines != "  same: 1" {
		t.Errorf("formatExcerptLines(diff context) = %q, want \"  same: 1\"", diffLines)
	}
}
