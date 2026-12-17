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
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
)

// ResolvedEvidenceRow is a normalized, deterministically sorted evidence entry built from a scene Overlay.
// It is shared between render_timelines summaries and timeline_evidence report embeds.
type ResolvedEvidenceRow struct {
	// ID is the generated element identifier (excerpt ID when merged with a co-anchored marker, otherwise marker ID).
	ID string
	// Badge is the short pin badge text connecting chart markers and evidence cards.
	Badge string
	// Kind classifies the row as "marker", "reference", or an excerpt kind ("diff", "manifest", "log").
	Kind string
	// UTCTime is the formatted UTC timestamp of the anchored log or annotation anchor.
	UTCTime string
	// Resource is the compacted resource path, or "-" when unset.
	Resource string
	// Principal is the acting Kubernetes principal, or "-" when unset.
	Principal string
	// KHIPointer formats the non-zero timelineId, logId, and revisionIndex tuple, or "-" when none are set.
	KHIPointer string
	// TimelineID is the associated timeline ID, if any.
	TimelineID uint32
	// LogID is the associated 1-based log ID, if any.
	LogID uint32
	// RevisionIndex is the anchored 0-based revision index, if any.
	RevisionIndex *int
	// InsertID is the Cloud Logging insertId of the anchored log, if any.
	InsertID string
	// AuditID is the Kubernetes audit log auditID of the anchored log, if any.
	AuditID string
	// Label is the display label (or combined excerpt title and note), or "-" when unset.
	Label string
	// Title is the excerpt card title for excerpt rows, or empty for marker-only rows.
	Title string
	// Note is the raw excerpt note or marker label for detailed evidence rendering.
	Note string
	// Lines holds the sliced excerpt lines for excerpt rows.
	Lines []ExcerptLine
	// IsExcerpt reports whether this row originates from an excerpt card (possibly merged with a co-anchored marker).
	IsExcerpt bool
	timeMs    int64
}

// BuildResolvedEvidenceRows merges co-anchored markers into their excerpt cards and returns all evidence rows
// ordered by timestamp, then non-excerpt before excerpt, then Badge, then ID.
// Returns nil when overlay is nil or contains no markers or excerpts.
func BuildResolvedEvidenceRows(overlay *Overlay) []ResolvedEvidenceRow {
	if overlay == nil {
		return nil
	}
	mergedExcerpts := make([]ResolvedEvidenceRow, len(overlay.Excerpts))
	for i, ex := range overlay.Excerpts {
		mergedExcerpts[i] = newExcerptEvidenceRow(ex)
	}

	rows := make([]ResolvedEvidenceRow, 0, len(overlay.Markers)+len(overlay.Excerpts))
	for _, m := range overlay.Markers {
		if exIdx := findCoAnchoredExcerptIndex(m, overlay.Excerpts); exIdx >= 0 {
			mergedExcerpts[exIdx] = mergeMarkerIntoExcerptRow(m, overlay.Excerpts[exIdx], mergedExcerpts[exIdx])
			continue
		}
		rows = append(rows, newMarkerEvidenceRow(m))
	}
	rows = append(rows, mergedExcerpts...)
	if len(rows) == 0 {
		return nil
	}
	slices.SortStableFunc(rows, compareResolvedEvidenceRows)
	return rows
}

func newExcerptEvidenceRow(ex ResolvedExcerptCard) ResolvedEvidenceRow {
	return ResolvedEvidenceRow{
		ID:            ex.ID,
		Badge:         ex.Badge,
		Kind:          string(ex.Kind),
		UTCTime:       formatEvidenceUTCTime(ex.LogTimestamp, ex.TimeMs),
		Resource:      defaultDash(ex.ResourcePath),
		Principal:     defaultDash(ex.Principal),
		KHIPointer:    formatKHIPointer(ex.TimelineID, ex.LogID, ex.RevisionIndex),
		TimelineID:    ex.TimelineID,
		LogID:         ex.LogID,
		RevisionIndex: ex.RevisionIndex,
		InsertID:      ex.InsertID,
		AuditID:       ex.AuditID,
		Label:         formatExcerptManifestLabel(ex),
		Title:         ex.Title,
		Note:          ex.Note,
		Lines:         ex.Lines,
		IsExcerpt:     true,
		timeMs:        ex.TimeMs,
	}
}

func newMarkerEvidenceRow(m ResolvedMarker) ResolvedEvidenceRow {
	kind := "marker"
	if m.Style == MarkerStyleReference {
		kind = "reference"
	}
	return ResolvedEvidenceRow{
		ID:            m.ID,
		Badge:         m.Badge,
		Kind:          kind,
		UTCTime:       formatEvidenceUTCTime(m.LogTimestamp, m.TimeMs),
		Resource:      defaultDash(m.ResourcePath),
		Principal:     defaultDash(m.Principal),
		KHIPointer:    formatKHIPointer(m.TimelineID, m.LogID, m.RevisionIndex),
		TimelineID:    m.TimelineID,
		LogID:         m.LogID,
		RevisionIndex: m.RevisionIndex,
		InsertID:      m.InsertID,
		AuditID:       m.AuditID,
		Label:         defaultDash(m.Label),
		Note:          m.Label,
		IsExcerpt:     false,
		timeMs:        m.TimeMs,
	}
}

func compareResolvedEvidenceRows(a, b ResolvedEvidenceRow) int {
	if c := cmp.Compare(a.timeMs, b.timeMs); c != 0 {
		return c
	}
	if a.IsExcerpt != b.IsExcerpt {
		if !a.IsExcerpt {
			return -1
		}
		return 1
	}
	if c := cmp.Compare(a.Badge, b.Badge); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

func findCoAnchoredExcerptIndex(m ResolvedMarker, excerpts []ResolvedExcerptCard) int {
	if m.Badge == "" {
		return -1
	}
	for i, ex := range excerpts {
		if ex.Badge == m.Badge && sharesEvidenceAnchor(m, ex) {
			return i
		}
	}
	return -1
}

// sharesEvidenceAnchor matches co-anchored evidence rows without requiring identical TimeMs
// so viewport-pinned manifest excerpts still merge with markers on the same log or revision.
func sharesEvidenceAnchor(m ResolvedMarker, ex ResolvedExcerptCard) bool {
	if m.LogID != 0 && ex.LogID != 0 {
		return m.LogID == ex.LogID
	}
	if m.TimelineID != 0 && m.TimelineID == ex.TimelineID {
		if m.RevisionIndex != nil && ex.RevisionIndex != nil {
			return *m.RevisionIndex == *ex.RevisionIndex
		}
		if m.LogID == 0 && ex.LogID == 0 && m.RevisionIndex == nil && ex.RevisionIndex == nil {
			return m.TimeMs == ex.TimeMs
		}
	}
	return false
}

func mergeMarkerIntoExcerptRow(m ResolvedMarker, ex ResolvedExcerptCard, row ResolvedEvidenceRow) ResolvedEvidenceRow {
	if row.TimelineID == 0 {
		row.TimelineID = m.TimelineID
	}
	if row.LogID == 0 {
		row.LogID = m.LogID
	}
	if row.RevisionIndex == nil {
		row.RevisionIndex = m.RevisionIndex
	}
	row.KHIPointer = formatKHIPointer(row.TimelineID, row.LogID, row.RevisionIndex)
	if row.Resource == "-" && strings.TrimSpace(m.ResourcePath) != "" {
		row.Resource = strings.TrimSpace(m.ResourcePath)
	}
	if row.Principal == "-" && strings.TrimSpace(m.Principal) != "" {
		row.Principal = strings.TrimSpace(m.Principal)
	}
	if row.InsertID == "" && m.InsertID != "" {
		row.InsertID = m.InsertID
	}
	if row.AuditID == "" && m.AuditID != "" {
		row.AuditID = m.AuditID
	}
	if strings.TrimSpace(ex.Note) == "" && strings.TrimSpace(m.Label) != "" {
		row.Note = strings.TrimSpace(m.Label)
		row.Label = combineTitleAndLabel(strings.TrimSpace(ex.Title), row.Note)
	}
	return row
}

func combineTitleAndLabel(title, label string) string {
	if title != "" && title != label {
		return title + " — " + label
	}
	return label
}

func formatEvidenceUTCTime(logTimestamp string, timeMs int64) string {
	if logTimestamp != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, logTimestamp); err == nil {
			return mdtemplate.FormatTime(parsed)
		}
	}
	return mdtemplate.FormatTime(time.UnixMilli(timeMs).UTC())
}

// formatKHIPointer formats non-zero timelineId, logId, and optional revisionIndex (nil omits revisionIndex because 0 is valid).
func formatKHIPointer(timelineID, logID uint32, revisionIndex *int) string {
	var parts []string
	if timelineID != 0 {
		parts = append(parts, fmt.Sprintf("timelineId=%d", timelineID))
	}
	if logID != 0 {
		parts = append(parts, fmt.Sprintf("logId=%d", logID))
	}
	if revisionIndex != nil {
		parts = append(parts, fmt.Sprintf("revisionIndex=%d", *revisionIndex))
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, " / ")
}

func formatExcerptManifestLabel(ex ResolvedExcerptCard) string {
	title := strings.TrimSpace(ex.Title)
	note := strings.TrimSpace(ex.Note)
	switch {
	case title != "" && note != "":
		return title + " — " + note
	case note != "":
		return note
	case title != "":
		return title
	default:
		return "-"
	}
}

func defaultDash(val string) string {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return "-"
	}
	return trimmed
}
