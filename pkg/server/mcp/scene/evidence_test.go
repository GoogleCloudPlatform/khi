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
	"time"

	"github.com/google/go-cmp/cmp"
)

// TestBuildResolvedEvidenceRows verifies BuildResolvedEvidenceRows merges co-anchored markers, propagates identifiers and metadata, and applies deterministic ordering.
func TestBuildResolvedEvidenceRows(t *testing.T) {
	revZero := 0
	revTwo := 2
	baseTime := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)

	testCases := []struct {
		name    string
		overlay *Overlay
		want    []ResolvedEvidenceRow
	}{
		// Returns nil when overlay is nil.
		{
			name:    "nil overlay returns nil",
			overlay: nil,
			want:    nil,
		},
		// Returns nil when overlay contains neither markers nor excerpts.
		{
			name:    "empty overlay returns nil",
			overlay: &Overlay{},
			want:    nil,
		},
		// Orders markers and excerpts by TimeMs (markers before excerpts on ties), formats UTCTime from LogTimestamp when present, and falls back to "-" for missing fields.
		{
			name: "formats markers and excerpts with pointers, insertIds, and fallback dashes",
			overlay: &Overlay{
				Markers: []ResolvedMarker{
					{
						Badge:        "E2",
						Label:        "Container OOMKilled",
						Style:        MarkerStylePin,
						TimeMs:       baseTime.Add(25 * time.Minute).UnixMilli(),
						TimelineID:   42,
						ResourcePath: "web-1/app · container",
						LogID:        1089,
						InsertID:     "evt-oom-1089",
					},
					{
						Badge:  "ALERT",
						Label:  "External alert",
						Style:  MarkerStyleReference,
						TimeMs: baseTime.Add(20 * time.Minute).UnixMilli(),
					},
				},
				Excerpts: []ResolvedExcerptCard{
					{
						Kind:          ExcerptKindManifest,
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
						Kind:          ExcerptKindDiff,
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
						Kind:         ExcerptKindLog,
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
			want: []ResolvedEvidenceRow{
				{
					Badge:      "ALERT",
					Kind:       "reference",
					UTCTime:    "2026-10-01T09:20:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "-",
					Label:      "External alert",
					Note:       "External alert",
					IsExcerpt:  false,
					timeMs:     baseTime.Add(20 * time.Minute).UnixMilli(),
				},
				{
					Badge:         "E1",
					Kind:          "manifest",
					UTCTime:       "2026-10-01T09:10:00Z",
					Resource:      "node · gke-node-1",
					Principal:     "system:node:gke-node-1",
					KHIPointer:    "timelineId=10 / logId=100 / revisionIndex=0",
					TimelineID:    10,
					LogID:         100,
					RevisionIndex: &revZero,
					Label:         "Manifest · Resource exists",
					Title:         "Manifest · Resource exists",
					IsExcerpt:     true,
					timeMs:        baseTime.Add(20 * time.Minute).UnixMilli(),
				},
				{
					Badge:         "E2",
					Kind:          "diff",
					UTCTime:       "2026-10-01T09:24:00Z",
					Resource:      "node · gke-node-1",
					Principal:     "system:serviceaccount:kube-system:node-controller",
					KHIPointer:    "timelineId=10 / logId=200 / revisionIndex=2",
					TimelineID:    10,
					LogID:         200,
					RevisionIndex: &revTwo,
					InsertID:      "audit-node-2",
					Label:         "Patch · Condition False — Node Ready flipped to False",
					Title:         "Patch · Condition False",
					Note:          "Node Ready flipped to False",
					IsExcerpt:     true,
					timeMs:        baseTime.Add(24 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "E2",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:25:00Z",
					Resource:   "web-1/app · container",
					Principal:  "-",
					KHIPointer: "timelineId=42 / logId=1089",
					TimelineID: 42,
					LogID:      1089,
					InsertID:   "evt-oom-1089",
					Label:      "Container OOMKilled",
					Note:       "Container OOMKilled",
					IsExcerpt:  false,
					timeMs:     baseTime.Add(25 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "E3",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:25:00Z",
					Resource:   "web-1/app · container",
					Principal:  "-",
					KHIPointer: "timelineId=42 / logId=1089",
					TimelineID: 42,
					LogID:      1089,
					InsertID:   "evt-oom-1089",
					Label:      "Only note provided",
					Note:       "Only note provided",
					IsExcerpt:  true,
					timeMs:     baseTime.Add(25 * time.Minute).UnixMilli(),
				},
			},
		},
		// Deduplicates co-anchored marker and excerpt rows sharing the same badge while merging missing pointer and label details.
		{
			name: "deduplicates co-anchored marker and excerpt with matching badge",
			overlay: &Overlay{
				Markers: []ResolvedMarker{
					{
						Badge:         "E1",
						Label:         "Rollout updates image tag",
						Style:         MarkerStylePin,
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
						Style:        MarkerStylePin,
						TimeMs:       baseTime.Add(12 * time.Minute).UnixMilli(),
						TimelineID:   57,
						ResourcePath: "pod · default/web-0",
						LogID:        900,
						InsertID:     "evt-oom-900",
					},
					{
						Badge:        "1",
						Label:        "Standalone alert marker",
						Style:        MarkerStylePin,
						TimeMs:       baseTime.Add(15 * time.Minute).UnixMilli(),
						TimelineID:   57,
						ResourcePath: "pod · default/web-0",
						LogID:        901,
						InsertID:     "evt-901",
					},
				},
				Excerpts: []ResolvedExcerptCard{
					{
						Kind:          ExcerptKindDiff,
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
						Kind:         ExcerptKindLog,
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
			want: []ResolvedEvidenceRow{
				{
					Badge:         "E1",
					Kind:          "diff",
					UTCTime:       "2026-10-01T09:10:00Z",
					Resource:      "deployment · default/web",
					Principal:     "alice@example.com",
					KHIPointer:    "timelineId=42 / logId=500 / revisionIndex=2",
					TimelineID:    42,
					LogID:         500,
					RevisionIndex: &revTwo,
					InsertID:      "audit-rev-2",
					Label:         "Patch · Resource exists — Rollout updates image tag",
					Title:         "Patch · Resource exists",
					Note:          "Rollout updates image tag",
					IsExcerpt:     true,
					timeMs:        baseTime.Add(10 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "E2",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:12:00Z",
					Resource:   "pod · default/web-0",
					Principal:  "-",
					KHIPointer: "timelineId=57 / logId=900",
					TimelineID: 57,
					LogID:      900,
					InsertID:   "evt-oom-900",
					Label:      "k8s-event · Error — Kernel terminated container at 512Mi limit",
					Title:      "k8s-event · Error",
					Note:       "Kernel terminated container at 512Mi limit",
					IsExcerpt:  true,
					timeMs:     baseTime.Add(12 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "1",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:15:00Z",
					Resource:   "pod · default/web-0",
					Principal:  "-",
					KHIPointer: "timelineId=57 / logId=901",
					TimelineID: 57,
					LogID:      901,
					InsertID:   "evt-901",
					Label:      "Standalone alert marker",
					Note:       "Standalone alert marker",
					IsExcerpt:  false,
					timeMs:     baseTime.Add(15 * time.Minute).UnixMilli(),
				},
			},
		},
		// Covers revision/time-only anchor deduplication, field backfill from marker, empty-badge markers, Badge tie-breaking, and empty excerpt label fallback.
		{
			name: "deduplicates revision and time-only anchors, backfills missing excerpt fields, and breaks timestamp ties by badge",
			overlay: &Overlay{
				Markers: []ResolvedMarker{
					{
						Badge:         "R1",
						Label:         "Revision rollout",
						Style:         MarkerStylePin,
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
						Style:        MarkerStylePin,
						TimeMs:       baseTime.Add(11 * time.Minute).UnixMilli(),
						TimelineID:   12,
						ResourcePath: "node · gke-node-2",
					},
					{
						Badge:      "T1",
						Label:      "Unmatched same-badge marker on other timeline",
						Style:      MarkerStylePin,
						TimeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
						TimelineID: 99,
					},
					{
						Badge:  "",
						Label:  "Unbadged marker at same timestamp",
						Style:  MarkerStyleReference,
						TimeMs: baseTime.Add(11 * time.Minute).UnixMilli(),
					},
					{
						Badge:         "L1",
						Label:         "Log marker backfills timelineId and revisionIndex without overwriting excerpt metadata",
						Style:         MarkerStylePin,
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
						Style:         MarkerStylePin,
						TimeMs:        baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID:    15,
						RevisionIndex: &revZero,
					},
					{
						Badge:      "M2",
						Label:      "Log marker does not merge with logless excerpt",
						Style:      MarkerStylePin,
						TimeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID: 16,
						LogID:      801,
					},
					{
						Badge:      "M3",
						Label:      "Time-only marker does not merge with log excerpt",
						Style:      MarkerStylePin,
						TimeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID: 17,
					},
				},
				Excerpts: []ResolvedExcerptCard{
					{
						Kind:          ExcerptKindDiff,
						Badge:         "R1",
						TimeMs:        baseTime.Add(10 * time.Minute).UnixMilli(),
						TimelineID:    11,
						RevisionIndex: &revZero,
					},
					{
						Kind:       ExcerptKindLog,
						Badge:      "T1",
						TimeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
						TimelineID: 12,
						Title:      "Time-only marker",
					},
					{
						Kind:       ExcerptKindManifest,
						Badge:      "B1",
						TimeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
						TimelineID: 13,
					},
					{
						Kind:         ExcerptKindLog,
						Badge:        "L1",
						TimeMs:       baseTime.Add(12 * time.Minute).UnixMilli(),
						ResourcePath: "pod · default/worker",
						InsertID:     "orig-excerpt-insert",
						LogID:        701,
					},
					{
						Kind:       ExcerptKindManifest,
						Badge:      "M1",
						TimeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID: 15,
						Title:      "Unmatched non-revision excerpt",
					},
					{
						Kind:       ExcerptKindLog,
						Badge:      "M2",
						TimeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID: 16,
						Title:      "Unmatched logless excerpt",
					},
					{
						Kind:       ExcerptKindLog,
						Badge:      "M3",
						TimeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
						TimelineID: 17,
						LogID:      802,
						Title:      "Unmatched log excerpt",
					},
				},
			},
			want: []ResolvedEvidenceRow{
				{
					Badge:         "R1",
					Kind:          "diff",
					UTCTime:       "2026-10-01T09:10:00Z",
					Resource:      "deployment · default/api",
					Principal:     "release-bot@example.com",
					KHIPointer:    "timelineId=11 / logId=700 / revisionIndex=0",
					TimelineID:    11,
					LogID:         700,
					RevisionIndex: &revZero,
					InsertID:      "audit-r1",
					Label:         "Revision rollout",
					Note:          "Revision rollout",
					IsExcerpt:     true,
					timeMs:        baseTime.Add(10 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "",
					Kind:       "reference",
					UTCTime:    "2026-10-01T09:11:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "-",
					Label:      "Unbadged marker at same timestamp",
					Note:       "Unbadged marker at same timestamp",
					IsExcerpt:  false,
					timeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "T1",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:11:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=99",
					TimelineID: 99,
					Label:      "Unmatched same-badge marker on other timeline",
					Note:       "Unmatched same-badge marker on other timeline",
					IsExcerpt:  false,
					timeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "B1",
					Kind:       "manifest",
					UTCTime:    "2026-10-01T09:11:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=13",
					TimelineID: 13,
					Label:      "-",
					IsExcerpt:  true,
					timeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "T1",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:11:00Z",
					Resource:   "node · gke-node-2",
					Principal:  "-",
					KHIPointer: "timelineId=12",
					TimelineID: 12,
					Label:      "Time-only marker",
					Title:      "Time-only marker",
					Note:       "Time-only marker",
					IsExcerpt:  true,
					timeMs:     baseTime.Add(11 * time.Minute).UnixMilli(),
				},
				{
					Badge:         "L1",
					Kind:          "log",
					UTCTime:       "2026-10-01T09:12:00Z",
					Resource:      "pod · default/worker",
					Principal:     "-",
					KHIPointer:    "timelineId=14 / logId=701 / revisionIndex=2",
					TimelineID:    14,
					LogID:         701,
					RevisionIndex: &revTwo,
					InsertID:      "orig-excerpt-insert",
					Label:         "Log marker backfills timelineId and revisionIndex without overwriting excerpt metadata",
					Note:          "Log marker backfills timelineId and revisionIndex without overwriting excerpt metadata",
					IsExcerpt:     true,
					timeMs:        baseTime.Add(12 * time.Minute).UnixMilli(),
				},
				{
					Badge:         "M1",
					Kind:          "marker",
					UTCTime:       "2026-10-01T09:13:00Z",
					Resource:      "-",
					Principal:     "-",
					KHIPointer:    "timelineId=15 / revisionIndex=0",
					TimelineID:    15,
					RevisionIndex: &revZero,
					Label:         "Revision marker does not merge with non-revision excerpt",
					Note:          "Revision marker does not merge with non-revision excerpt",
					IsExcerpt:     false,
					timeMs:        baseTime.Add(13 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "M2",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:13:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=16 / logId=801",
					TimelineID: 16,
					LogID:      801,
					Label:      "Log marker does not merge with logless excerpt",
					Note:       "Log marker does not merge with logless excerpt",
					IsExcerpt:  false,
					timeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "M3",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:13:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=17",
					TimelineID: 17,
					Label:      "Time-only marker does not merge with log excerpt",
					Note:       "Time-only marker does not merge with log excerpt",
					IsExcerpt:  false,
					timeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "M1",
					Kind:       "manifest",
					UTCTime:    "2026-10-01T09:13:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=15",
					TimelineID: 15,
					Label:      "Unmatched non-revision excerpt",
					Title:      "Unmatched non-revision excerpt",
					IsExcerpt:  true,
					timeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "M2",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:13:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=16",
					TimelineID: 16,
					Label:      "Unmatched logless excerpt",
					Title:      "Unmatched logless excerpt",
					IsExcerpt:  true,
					timeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
				},
				{
					Badge:      "M3",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:13:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=17 / logId=802",
					TimelineID: 17,
					LogID:      802,
					Label:      "Unmatched log excerpt",
					Title:      "Unmatched log excerpt",
					IsExcerpt:  true,
					timeMs:     baseTime.Add(13 * time.Minute).UnixMilli(),
				},
			},
		},
		// Propagates AuditID and marker LogTimestamp, backfills AuditID onto a co-anchored excerpt without overwriting an existing one, and breaks identical-badge ties by ID.
		{
			name: "propagates auditID, marker logTimestamp, and breaks ties by ID",
			overlay: &Overlay{
				Markers: []ResolvedMarker{
					{
						ID:           "marker-b",
						Badge:        "A1",
						Label:        "Second marker ID",
						Style:        MarkerStylePin,
						TimeMs:       baseTime.UnixMilli(),
						LogTimestamp: "2026-10-01T09:00:00.123456Z",
						AuditID:      "aud-marker-b",
					},
					{
						ID:      "marker-a",
						Badge:   "A1",
						Label:   "First marker ID",
						Style:   MarkerStylePin,
						TimeMs:  baseTime.UnixMilli(),
						AuditID: "aud-marker-a",
					},
					{
						ID:         "marker-merge",
						Badge:      "E1",
						Label:      "Audit backfill",
						Style:      MarkerStylePin,
						TimeMs:     baseTime.Add(time.Minute).UnixMilli(),
						TimelineID: 1,
						LogID:      10,
						AuditID:    "aud-from-marker",
					},
					{
						ID:         "marker-keep",
						Badge:      "E2",
						Label:      "Audit ignored",
						Style:      MarkerStylePin,
						TimeMs:     baseTime.Add(2 * time.Minute).UnixMilli(),
						TimelineID: 2,
						LogID:      20,
						AuditID:    "aud-ignored",
					},
				},
				Excerpts: []ResolvedExcerptCard{
					{
						ID:         "excerpt-1",
						Kind:       ExcerptKindLog,
						Badge:      "E1",
						TimeMs:     baseTime.Add(time.Minute).UnixMilli(),
						TimelineID: 1,
						LogID:      10,
					},
					{
						ID:         "excerpt-2",
						Kind:       ExcerptKindLog,
						Badge:      "E2",
						TimeMs:     baseTime.Add(2 * time.Minute).UnixMilli(),
						TimelineID: 2,
						LogID:      20,
						AuditID:    "aud-from-excerpt",
					},
				},
			},
			want: []ResolvedEvidenceRow{
				{
					ID:         "marker-a",
					Badge:      "A1",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:00:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "-",
					AuditID:    "aud-marker-a",
					Label:      "First marker ID",
					Note:       "First marker ID",
					IsExcerpt:  false,
					timeMs:     baseTime.UnixMilli(),
				},
				{
					ID:         "marker-b",
					Badge:      "A1",
					Kind:       "marker",
					UTCTime:    "2026-10-01T09:00:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "-",
					AuditID:    "aud-marker-b",
					Label:      "Second marker ID",
					Note:       "Second marker ID",
					IsExcerpt:  false,
					timeMs:     baseTime.UnixMilli(),
				},
				{
					ID:         "excerpt-1",
					Badge:      "E1",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:01:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=1 / logId=10",
					TimelineID: 1,
					LogID:      10,
					AuditID:    "aud-from-marker",
					Label:      "Audit backfill",
					Note:       "Audit backfill",
					IsExcerpt:  true,
					timeMs:     baseTime.Add(time.Minute).UnixMilli(),
				},
				{
					ID:         "excerpt-2",
					Badge:      "E2",
					Kind:       "log",
					UTCTime:    "2026-10-01T09:02:00Z",
					Resource:   "-",
					Principal:  "-",
					KHIPointer: "timelineId=2 / logId=20",
					TimelineID: 2,
					LogID:      20,
					AuditID:    "aud-from-excerpt",
					Label:      "Audit ignored",
					Note:       "Audit ignored",
					IsExcerpt:  true,
					timeMs:     baseTime.Add(2 * time.Minute).UnixMilli(),
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildResolvedEvidenceRows(tc.overlay)

			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(ResolvedEvidenceRow{})); diff != "" {
				t.Errorf("BuildResolvedEvidenceRows() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestCompareResolvedEvidenceRows verifies ordering by timestamp, then non-excerpt before excerpt, then Badge, then ID.
func TestCompareResolvedEvidenceRows(t *testing.T) {
	testCases := []struct {
		name string
		a    ResolvedEvidenceRow
		b    ResolvedEvidenceRow
		want int
	}{
		// Orders earlier timestamp first.
		{
			name: "earlier timestamp sorts first",
			a:    ResolvedEvidenceRow{timeMs: 100},
			b:    ResolvedEvidenceRow{timeMs: 200},
			want: -1,
		},
		// Orders later timestamp second.
		{
			name: "later timestamp sorts second",
			a:    ResolvedEvidenceRow{timeMs: 200},
			b:    ResolvedEvidenceRow{timeMs: 100},
			want: 1,
		},
		// Orders marker before excerpt when timestamps match.
		{
			name: "marker sorts before excerpt on tie",
			a:    ResolvedEvidenceRow{timeMs: 100, IsExcerpt: false},
			b:    ResolvedEvidenceRow{timeMs: 100, IsExcerpt: true},
			want: -1,
		},
		// Orders excerpt after marker when timestamps match.
		{
			name: "excerpt sorts after marker on tie",
			a:    ResolvedEvidenceRow{timeMs: 100, IsExcerpt: true},
			b:    ResolvedEvidenceRow{timeMs: 100, IsExcerpt: false},
			want: 1,
		},
		// Breaks equal timestamp and kind ties by Badge.
		{
			name: "breaks tie by badge",
			a:    ResolvedEvidenceRow{timeMs: 100, Badge: "A"},
			b:    ResolvedEvidenceRow{timeMs: 100, Badge: "B"},
			want: -1,
		},
		// Breaks equal timestamp, kind, and badge ties by ID.
		{
			name: "breaks tie by ID",
			a:    ResolvedEvidenceRow{timeMs: 100, Badge: "A", ID: "id-2"},
			b:    ResolvedEvidenceRow{timeMs: 100, Badge: "A", ID: "id-1"},
			want: 1,
		},
		// Returns zero when all comparison keys match.
		{
			name: "equal timestamp, kind, badge, and ID tie",
			a:    ResolvedEvidenceRow{timeMs: 100, IsExcerpt: true, Badge: "A", ID: "id-1"},
			b:    ResolvedEvidenceRow{timeMs: 100, IsExcerpt: true, Badge: "A", ID: "id-1"},
			want: 0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := compareResolvedEvidenceRows(tc.a, tc.b)

			if got != tc.want {
				t.Errorf("compareResolvedEvidenceRows() = %d, want %d", got, tc.want)
			}
		})
	}
}
