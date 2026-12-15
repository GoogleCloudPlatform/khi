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

package mcp

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/inspectionserver"
)

type evidenceManifestFixture struct {
	handler      *WorkbenchHandler
	inspectionID string
	podID        string
	revLogID     string
	evtLogID     string
}

// Verifies buildResolvedEvidenceRows orders markers and excerpts chronologically with pointers, insertIds, and formatted labels.
func TestBuildResolvedEvidenceRows(t *testing.T) {
	revZero := 0
	revTwo := 2
	baseTime := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)

	testCases := []struct {
		name    string
		overlay *scene.Overlay
		want    []resolvedEvidenceRow
	}{
		// Returns nil when overlay is nil or empty.
		{
			name:    "nil overlay returns nil",
			overlay: nil,
			want:    nil,
		},
		{
			name:    "empty overlay returns nil",
			overlay: &scene.Overlay{},
			want:    nil,
		},
		// Formats reference markers, anchored pin markers, and diff/manifest/log excerpts chronologically.
		{
			name: "formats markers and excerpts with pointers, insertIds, and fallback dashes",
			overlay: &scene.Overlay{
				Markers: []scene.ResolvedMarker{
					{
						Badge:        "E2",
						Label:        "Container OOMKilled",
						Style:        scene.MarkerStylePin,
						TimeMs:       baseTime.Add(25 * time.Minute).UnixMilli(),
						TimelineID:   42,
						ResourcePath: "web-1/app · container",
						LogID:        1089,
						InsertID:     "evt-oom-1089",
					},
					{
						Badge:  "ALERT",
						Label:  "External alert",
						Style:  scene.MarkerStyleReference,
						TimeMs: baseTime.Add(20 * time.Minute).UnixMilli(),
					},
				},
				Excerpts: []scene.ResolvedExcerptCard{
					{
						Kind:          scene.ExcerptKindManifest,
						Badge:         "E1",
						TimeMs:        baseTime.Add(20 * time.Minute).UnixMilli(),
						LogTimestamp:  "2026-10-01T09:10:00Z",
						TimelineID:    10,
						ResourcePath:  "node · gke-node-1",
						Principal:     "system:node:gke-node-1",
						Title:         "Manifest · Resource exists",
						LogID:         100,
						RevisionIndex: &revZero,
					},
					{
						Kind:          scene.ExcerptKindDiff,
						Badge:         "E2",
						TimeMs:        baseTime.Add(24 * time.Minute).UnixMilli(),
						LogTimestamp:  "2026-10-01T09:24:00Z",
						TimelineID:    10,
						ResourcePath:  "node · gke-node-1",
						Principal:     "system:serviceaccount:kube-system:node-controller",
						Title:         "Patch · Condition False",
						Note:          "Node Ready flipped to False",
						InsertID:      "audit-node-2",
						LogID:         200,
						RevisionIndex: &revTwo,
					},
					{
						Kind:         scene.ExcerptKindLog,
						Badge:        "E3",
						TimeMs:       baseTime.Add(25 * time.Minute).UnixMilli(),
						TimelineID:   42,
						ResourcePath: "web-1/app · container",
						Note:         "Only note provided",
						InsertID:     "evt-oom-1089",
						LogID:        1089,
					},
				},
			},
			want: []resolvedEvidenceRow{
				{
					Badge:      "ALERT",
					Kind:       "reference",
					UTCTime:    "2026-10-01T09:20:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "-",
					Label:      "External alert",
					timeMs:     baseTime.Add(20 * time.Minute).UnixMilli(),
					isExcerpt:  false,
				},
				{
					Badge:      "E1",
					Kind:       "manifest",
					UTCTime:    "2026-10-01T09:10:00Z",
					Resource:   "node · gke-node-1",
					Principal:  "system:node:gke-node-1",
					KHIPointer: "timelineId=10 / logId=100 / revisionIndex=0",
					Label:      "Manifest · Resource exists",
					timeMs:     baseTime.Add(20 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
				{
					Badge:      "E2",
					Kind:       "diff",
					UTCTime:    "2026-10-01T09:24:00Z",
					Resource:   "node · gke-node-1",
					Principal:  "system:serviceaccount:kube-system:node-controller",
					KHIPointer: "timelineId=10 / logId=200 / revisionIndex=2",
					InsertID:   "audit-node-2",
					Label:      "Patch · Condition False — Node Ready flipped to False",
					timeMs:     baseTime.Add(24 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
				{
					Badge:      "E2",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:25:00Z",
					Resource:   "web-1/app · container",
					Principal:  "-",
					KHIPointer: "timelineId=42 / logId=1089",
					InsertID:   "evt-oom-1089",
					Label:      "Container OOMKilled",
					timeMs:     baseTime.Add(25 * time.Minute).UnixMilli(),
					isExcerpt:  false,
				},
				{
					Badge:      "E3",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:25:00Z",
					Resource:   "web-1/app · container",
					Principal:  "-",
					KHIPointer: "timelineId=42 / logId=1089",
					InsertID:   "evt-oom-1089",
					Label:      "Only note provided",
					timeMs:     baseTime.Add(25 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
			},
		},
		// Deduplicates co-anchored marker and excerpt rows sharing the same badge while merging missing pointer and label details.
		{
			name: "deduplicates co-anchored marker and excerpt with matching badge",
			overlay: &scene.Overlay{
				Markers: []scene.ResolvedMarker{
					{
						Badge:         "E1",
						Label:         "Rollout updates image tag",
						Style:         scene.MarkerStylePin,
						TimeMs:        baseTime.Add(10 * time.Minute).UnixMilli(),
						TimelineID:    42,
						ResourcePath:  "deployment · default/web",
						Principal:     "alice@example.com",
						LogID:         500,
						RevisionIndex: &revTwo,
						InsertID:      "audit-rev-2",
					},
					{
						Badge:        "E2",
						Label:        "Container OOMKilled",
						Style:        scene.MarkerStylePin,
						TimeMs:       baseTime.Add(12 * time.Minute).UnixMilli(),
						TimelineID:   57,
						ResourcePath: "pod · default/web-0",
						LogID:        900,
						InsertID:     "evt-oom-900",
					},
					{
						Badge:        "1",
						Label:        "Standalone alert marker",
						Style:        scene.MarkerStylePin,
						TimeMs:       baseTime.Add(15 * time.Minute).UnixMilli(),
						TimelineID:   57,
						ResourcePath: "pod · default/web-0",
						LogID:        901,
						InsertID:     "evt-901",
					},
				},
				Excerpts: []scene.ResolvedExcerptCard{
					{
						Kind:          scene.ExcerptKindDiff,
						Badge:         "E1",
						TimeMs:        baseTime.Add(10 * time.Minute).UnixMilli(),
						LogTimestamp:  "2026-10-01T09:10:00Z",
						TimelineID:    42,
						ResourcePath:  "deployment · default/web",
						Title:         "Patch · Resource exists",
						LogID:         500,
						RevisionIndex: &revTwo,
						InsertID:      "audit-rev-2",
					},
					{
						Kind:         scene.ExcerptKindLog,
						Badge:        "E2",
						TimeMs:       baseTime.Add(12 * time.Minute).UnixMilli(),
						LogTimestamp: "2026-10-01T09:12:00Z",
						TimelineID:   57,
						ResourcePath: "pod · default/web-0",
						Title:        "k8s-event · Error",
						Note:         "Kernel terminated container at 512Mi limit",
						LogID:        900,
						InsertID:     "evt-oom-900",
					},
				},
			},
			want: []resolvedEvidenceRow{
				{
					Badge:      "E1",
					Kind:       "diff",
					UTCTime:    "2026-10-01T09:10:00Z",
					Resource:   "deployment · default/web",
					Principal:  "alice@example.com",
					KHIPointer: "timelineId=42 / logId=500 / revisionIndex=2",
					InsertID:   "audit-rev-2",
					Label:      "Patch · Resource exists — Rollout updates image tag",
					timeMs:     baseTime.Add(10 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
				{
					Badge:      "E2",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:12:00Z",
					Resource:   "pod · default/web-0",
					Principal:  "-",
					KHIPointer: "timelineId=57 / logId=900",
					InsertID:   "evt-oom-900",
					Label:      "k8s-event · Error — Kernel terminated container at 512Mi limit",
					timeMs:     baseTime.Add(12 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
				{
					Badge:      "1",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:15:00Z",
					Resource:   "pod · default/web-0",
					Principal:  "-",
					KHIPointer: "timelineId=57 / logId=901",
					InsertID:   "evt-901",
					Label:      "Standalone alert marker",
					timeMs:     baseTime.Add(15 * time.Minute).UnixMilli(),
					isExcerpt:  false,
				},
			},
		},
		// Covers revision/time-only anchor deduplication, field backfill from marker, empty-badge markers, same-timestamp tie-breaking, and empty excerpt label fallback.
		{
			name: "deduplicates revision and time-only anchors, backfills missing excerpt fields, and breaks timestamp ties",
			overlay: &scene.Overlay{
				Markers: []scene.ResolvedMarker{
					{
						Badge:         "R1",
						Label:         "Revision rollout",
						Style:         scene.MarkerStylePin,
						TimeMs:        baseTime.Add(10 * time.Minute).UnixMilli(),
						TimelineID:    11,
						ResourcePath:  "deployment · default/api",
						Principal:     "release-bot@example.com",
						LogID:         700,
						RevisionIndex: &revZero,
						InsertID:      "audit-r1",
					},
					{
						Badge:        "T1",
						Label:        "Time-only marker",
						Style:        scene.MarkerStylePin,
						TimeMs:       baseTime.Add(11 * time.Minute).UnixMilli(),
						TimelineID:   12,
						ResourcePath: "node · gke-node-2",
					},
					{
						Badge:      "T1",
						Label:      "Unmatched same-badge marker on other timeline",
						Style:      scene.MarkerStylePin,
						TimeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
						TimelineID: 99,
					},
					{
						Badge:  "",
						Label:  "Unbadged marker at same timestamp",
						Style:  scene.MarkerStyleReference,
						TimeMs: baseTime.Add(11 * time.Minute).UnixMilli(),
					},
					{
						Badge:         "L1",
						Label:         "Log marker backfills timelineId and revisionIndex without overwriting excerpt metadata",
						Style:         scene.MarkerStylePin,
						TimeMs:        baseTime.Add(12 * time.Minute).UnixMilli(),
						TimelineID:    14,
						ResourcePath:  "pod · default/marker-only",
						LogID:         701,
						RevisionIndex: &revTwo,
						InsertID:      "marker-insert-ignored",
					},
					{
						Badge:         "M1",
						Label:         "Revision marker does not merge with non-revision excerpt",
						Style:         scene.MarkerStylePin,
						TimeMs:        baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID:    15,
						RevisionIndex: &revZero,
					},
					{
						Badge:      "M2",
						Label:      "Log marker does not merge with logless excerpt",
						Style:      scene.MarkerStylePin,
						TimeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID: 16,
						LogID:      801,
					},
					{
						Badge:      "M3",
						Label:      "Time-only marker does not merge with log excerpt",
						Style:      scene.MarkerStylePin,
						TimeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID: 17,
					},
				},
				Excerpts: []scene.ResolvedExcerptCard{
					{
						Kind:          scene.ExcerptKindDiff,
						Badge:         "R1",
						TimeMs:        baseTime.Add(10 * time.Minute).UnixMilli(),
						TimelineID:    11,
						RevisionIndex: &revZero,
					},
					{
						Kind:       scene.ExcerptKindLog,
						Badge:      "T1",
						TimeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
						TimelineID: 12,
						Title:      "Time-only marker",
					},
					{
						Kind:       scene.ExcerptKindManifest,
						Badge:      "B1",
						TimeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
						TimelineID: 13,
					},
					{
						Kind:         scene.ExcerptKindLog,
						Badge:        "L1",
						TimeMs:       baseTime.Add(12 * time.Minute).UnixMilli(),
						ResourcePath: "pod · default/worker",
						InsertID:     "orig-excerpt-insert",
						LogID:        701,
					},
					{
						Kind:       scene.ExcerptKindManifest,
						Badge:      "M1",
						TimeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID: 15,
						Title:      "Unmatched non-revision excerpt",
					},
					{
						Kind:       scene.ExcerptKindLog,
						Badge:      "M2",
						TimeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID: 16,
						Title:      "Unmatched logless excerpt",
					},
					{
						Kind:       scene.ExcerptKindLog,
						Badge:      "M3",
						TimeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID: 17,
						LogID:      802,
						Title:      "Unmatched log excerpt",
					},
				},
			},
			want: []resolvedEvidenceRow{
				{
					Badge:      "R1",
					Kind:       "diff",
					UTCTime:    "2026-10-01T09:10:00Z",
					Resource:   "deployment · default/api",
					Principal:  "release-bot@example.com",
					KHIPointer: "timelineId=11 / logId=700 / revisionIndex=0",
					InsertID:   "audit-r1",
					Label:      "Revision rollout",
					timeMs:     baseTime.Add(10 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
				{
					Badge:      "T1",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:11:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=99",
					Label:      "Unmatched same-badge marker on other timeline",
					timeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
					isExcerpt:  false,
				},
				{
					Badge:      "",
					Kind:       "reference",
					UTCTime:    "2026-10-01T09:11:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "-",
					Label:      "Unbadged marker at same timestamp",
					timeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
					isExcerpt:  false,
				},
				{
					Badge:      "T1",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:11:00Z",
					Resource:   "node · gke-node-2",
					Principal:  "-",
					KHIPointer: "timelineId=12",
					Label:      "Time-only marker",
					timeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
				{
					Badge:      "B1",
					Kind:       "manifest",
					UTCTime:    "2026-10-01T09:11:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=13",
					Label:      "-",
					timeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
				{
					Badge:      "L1",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:12:00Z",
					Resource:   "pod · default/worker",
					Principal:  "-",
					KHIPointer: "timelineId=14 / logId=701 / revisionIndex=2",
					InsertID:   "orig-excerpt-insert",
					Label:      "Log marker backfills timelineId and revisionIndex without overwriting excerpt metadata",
					timeMs:     baseTime.Add(12 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
				{
					Badge:      "M1",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:13:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=15 / revisionIndex=0",
					Label:      "Revision marker does not merge with non-revision excerpt",
					timeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
					isExcerpt:  false,
				},
				{
					Badge:      "M2",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:13:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=16 / logId=801",
					Label:      "Log marker does not merge with logless excerpt",
					timeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
					isExcerpt:  false,
				},
				{
					Badge:      "M3",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:13:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=17",
					Label:      "Time-only marker does not merge with log excerpt",
					timeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
					isExcerpt:  false,
				},
				{
					Badge:      "M1",
					Kind:       "manifest",
					UTCTime:    "2026-10-01T09:13:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=15",
					Label:      "Unmatched non-revision excerpt",
					timeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
				{
					Badge:      "M2",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:13:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=16",
					Label:      "Unmatched logless excerpt",
					timeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
				{
					Badge:      "M3",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:13:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=17 / logId=802",
					Label:      "Unmatched log excerpt",
					timeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
					isExcerpt:  true,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildResolvedEvidenceRows(tc.overlay)
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(resolvedEvidenceRow{})); diff != "" {
				t.Errorf("buildResolvedEvidenceRows() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// Verifies compareResolvedEvidenceRows enforces antisymmetric ordering by timestamp with markers before excerpts on ties.
func TestCompareResolvedEvidenceRows(t *testing.T) {
	cases := []struct {
		name string
		a    resolvedEvidenceRow
		b    resolvedEvidenceRow
		want int
	}{
		{name: "earlier timestamp sorts first", a: resolvedEvidenceRow{timeMs: 100}, b: resolvedEvidenceRow{timeMs: 200}, want: -1},
		{name: "later timestamp sorts second", a: resolvedEvidenceRow{timeMs: 200}, b: resolvedEvidenceRow{timeMs: 100}, want: 1},
		{name: "equal timestamp and kind tie", a: resolvedEvidenceRow{timeMs: 100, isExcerpt: true}, b: resolvedEvidenceRow{timeMs: 100, isExcerpt: true}, want: 0},
		{name: "marker sorts before excerpt on tie", a: resolvedEvidenceRow{timeMs: 100, isExcerpt: false}, b: resolvedEvidenceRow{timeMs: 100, isExcerpt: true}, want: -1},
		{name: "excerpt sorts after marker on tie", a: resolvedEvidenceRow{timeMs: 100, isExcerpt: true}, b: resolvedEvidenceRow{timeMs: 100, isExcerpt: false}, want: 1},
	}
	for _, tc := range cases {
		if got := compareResolvedEvidenceRows(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: compareResolvedEvidenceRows() = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// TestWorkbenchHandler_HandleRenderTimelines_ResolvedEvidenceManifest verifies handleRenderTimelines resolves revision and log insertIds into the Markdown evidence manifest table and clamps expiry to scene TTL.
func TestWorkbenchHandler_HandleRenderTimelines_ResolvedEvidenceManifest(t *testing.T) {
	baseTime := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	fx := setupEvidenceManifestFixture(t, baseTime)
	beforeRender := time.Now().UTC().Truncate(time.Second)
	revZero := 0

	res, _, err := fx.handler.handleRenderTimelines(context.Background(), nil, RenderTimelinesInput{
		InspectionID: fx.inspectionID,
		TimelineIDs:  []string{fx.podID},
		Annotations: &scene.Annotations{
			Markers: []scene.MarkerAnnotation{
				{
					Anchor: scene.Anchor{TimelineID: fx.podID, RevisionIndex: &revZero},
					Label:  "Spec patched",
				},
			},
			DiffExcerpts: []scene.DiffExcerpt{
				{
					Revision: scene.RevisionRef{TimelineID: fx.podID, RevisionIndex: 0},
					Paths:    []string{"$.spec.image"},
					Note:     "Image bumped to v2",
				},
			},
			LogExcerpts: []scene.LogExcerpt{
				{
					LogID:      fx.evtLogID,
					TimelineID: fx.podID,
					Note:       "OOM termination",
				},
			},
		},
	})

	if err != nil || res.IsError {
		t.Fatalf("handleRenderTimelines() failed: err=%v res=%+v", err, res)
	}
	gotText := res.Content[1].(*mcpsdk.TextContent).Text
	_, afterHeading, ok := strings.Cut(gotText, "## Resolved evidence")
	if !ok {
		t.Fatalf("render_timelines output missing ## Resolved evidence section:\n%s", gotText)
	}
	tableBlock, _, _ := strings.Cut(afterHeading, "## Applied filter")
	gotTable := strings.TrimSpace(tableBlock)
	wantTable := strings.Join([]string{
		"| Badge | Kind | UTC Time | Resource | Principal | KHI Pointer (timelineId / logId / revisionIndex) | Cloud Logging insertId | Label |",
		"| --- | --- | --- | --- | --- | --- | --- | --- |",
		"| E1 | diff | 2026-10-01T09:10:00Z | pod · default/web-1 | ci-bot | timelineId=" + fx.podID + " / logId=" + fx.revLogID + " / revisionIndex=0 | `audit-rev-001` | Patch · Resource exists — Image bumped to v2 |",
		"| E2 | log | 2026-10-01T09:15:00Z | pod · default/web-1 | - | timelineId=" + fx.podID + " / logId=" + fx.evtLogID + " | `evt-crash-002` | k8s event · ERROR — OOM termination |",
	}, "\n")
	if diff := cmp.Diff(wantTable, gotTable); diff != "" {
		t.Errorf("resolved evidence table mismatch (-want +got):\n%s", diff)
	}
	_, _, _, expiresAtStr := extractRenderedSceneMetadata(t, gotText)
	expiresAt, parseErr := time.Parse(time.RFC3339, expiresAtStr)
	if parseErr != nil {
		t.Fatalf("Expires at %q failed RFC3339 parse: %v", expiresAtStr, parseErr)
	}
	if expiresAt.After(beforeRender.Add(10 * time.Minute)) {
		t.Errorf("Expires at = %v, want clamped to shorter 5m scene TTL (<= %v)", expiresAt, beforeRender.Add(10*time.Minute))
	}
}

func setupEvidenceManifestFixture(t *testing.T, baseTime time.Time) evidenceManifestFixture {
	t.Helper()
	srv, inspectionID := inspectionserver.NewServerWithInspection(t, newEvidenceManifestPopulateTask(baseTime))
	indexMgr := workbench.NewInspectionIndexManager(srv, t.TempDir())
	mgr := workbench.NewWorkbenchManager(srv, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)

	fakePNG := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	renderer := &fakeTimelineImageRenderer{
		result: &TimelineRenderResult{
			PNGBytes:        fakePNG,
			RenderedCount:   4,
			TotalMatched:    4,
			ViewStartTimeMs: baseTime.UnixMilli(),
			ViewEndTimeMs:   baseTime.Add(1 * time.Hour).UnixMilli(),
		},
	}
	handler := NewWorkbenchHandler(WorkbenchHandlerConfig{
		Manager:    mgr,
		Renderer:   renderer,
		AssetStore: NewAssetStore(testAssetBaseURL, DefaultAssetTTL),
		SceneStore: scene.NewStore(5 * time.Minute),
		BaseURL:    testServerBaseURL,
	})

	wb, toolRes, err := handler.acquireWorkbench(context.Background(), inspectionID)
	if err != nil || toolRes != nil {
		t.Fatalf("acquireWorkbench() failed: err=%v toolRes=%v", err, toolRes)
	}
	var podID uint32
	for tlID, tl := range wb.SearchIndex().TimelineMap {
		if tl != nil && tl.Name == "web-1" {
			podID = tlID
			break
		}
	}
	var evtLogID uint32
	for i := range wb.SearchIndex().Logs {
		if wb.SearchIndex().InternPool.ResolveStringFromID(wb.SearchIndex().Logs[i].SummaryStringID) == "Container OOMKilled" {
			evtLogID = wb.SearchIndex().Logs[i].ID
			break
		}
	}
	revBounds, err := wb.ResolveRevisionBounds(podID, 0)
	if err != nil {
		t.Fatalf("ResolveRevisionBounds() failed: %v", err)
	}
	return evidenceManifestFixture{
		handler:      handler,
		inspectionID: inspectionID,
		podID:        strconv.FormatUint(uint64(podID), 10),
		revLogID:     strconv.FormatUint(uint64(revBounds.Revision.LogID), 10),
		evtLogID:     strconv.FormatUint(uint64(evtLogID), 10),
	}
}

func newEvidenceManifestPopulateTask(baseTime time.Time) coretask.UntypedTask {
	populateTaskID := taskid.NewDefaultImplementationID[struct{}]("populate-render-evidence-manifest")
	return inspectiontaskbase.DefineInspectionTask(
		populateTaskID,
		func(_ *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[struct{}] {
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (struct{}, error) {
				if taskMode == inspectioncore.TaskModeDryRun {
					return struct{}{}, nil
				}
				return struct{}{}, populateEvidenceManifestInspection(ctx, baseTime)
			}
		},
		coretask.ProvidesTag(inspectiontaskbase.TagTimelineMapper),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, true),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionFeatureFlag, true),
	)
}

func populateEvidenceManifestInspection(ctx context.Context, baseTime time.Time) error {
	metadataSet := khictx.MustGetValue(ctx, inspectionmetadata.MapContextKey)
	if header, found := typedmap.Get(metadataSet, inspectionmetadata.HeaderMetadataKey); found && header != nil {
		header.StartTimeUnixSeconds = baseTime.Unix()
		header.EndTimeUnixSeconds = baseTime.Add(1 * time.Hour).Unix()
	}
	idGen := khictx.MustGetValue(ctx, inspectioncore.IDGenerator)
	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	tlAcc := builder.TimelineAccumulator
	podPath := tlAcc.GetPath(nil,
		khifilev6.PathSegment{Name: "core/v1", Type: inspectioncore.TimelineTypeAPIVersion},
		khifilev6.PathSegment{Name: "pod", Type: inspectioncore.TimelineTypeKind},
		khifilev6.PathSegment{Name: "default", Type: inspectioncore.TimelineTypeNamespace},
		khifilev6.PathSegment{Name: "web-1", Type: inspectioncore.TimelineTypeResource},
	)

	revTS := baseTime.Add(10 * time.Minute)
	revLog, auditBody, err := flushEvidenceFixtureLog(builder, idGen, revTS, `insertId: audit-rev-001
spec:
  image: v2
`, inspectioncore.SeverityInfo, k8saudit.LogTypeAudit, "Pod spec updated")
	if err != nil {
		return err
	}
	revTLCS := khifilev6.NewTimelineChangeSet(revLog)
	defer revTLCS.Release()
	revTLCS.AddRevision(podPath, &khifilev6.StagingRevision{
		ChangedTime:  revTS,
		ResourceBody: auditBody,
		Principal:    "ci-bot",
		VerbType:     k8saudit.VerbPatch,
		StateType:    k8saudit.RevisionStateK8sResourceExisting,
	})
	if err := revTLCS.Flush(tlAcc, builder.LogAccumulator); err != nil {
		return err
	}

	evtTS := baseTime.Add(15 * time.Minute)
	evtLog, _, err := flushEvidenceFixtureLog(builder, idGen, evtTS, `insertId: evt-crash-002
message: OOMKilled
`, inspectioncore.SeverityError, k8saudit.LogTypeEvent, "Container OOMKilled")
	if err != nil {
		return err
	}
	evtTLCS := khifilev6.NewTimelineChangeSet(evtLog)
	defer evtTLCS.Release()
	evtTLCS.AddEvent(podPath)
	return evtTLCS.Flush(tlAcc, builder.LogAccumulator)
}

func flushEvidenceFixtureLog(
	builder *khifilev6.Builder,
	idGen *id.Generator,
	ts time.Time,
	yamlBody string,
	severity *pb.Severity,
	logType *pb.LogType,
	summary string,
) (*log.Log, structured.Node, error) {
	body, err := structured.FromYAML(yamlBody)
	if err != nil {
		return nil, nil, err
	}
	entry := log.NewLogWithTimestamp(idGen, structured.NewNodeReader(body), ts)
	logCS, err := khifilev6.NewLogChangeSet(entry)
	if err != nil {
		return nil, nil, err
	}
	logCS.SetTimestamp(ts)
	logCS.SetSeverity(severity)
	logCS.SetLogType(logType)
	logCS.SetSummary(summary)
	if err := logCS.Flush(builder.LogAccumulator); err != nil {
		return nil, nil, err
	}
	return entry, body, nil
}
