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
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench/cel"
)

// ErrRevisionNotFound indicates that the requested revision does not exist on the timeline.
var ErrRevisionNotFound = errors.New("revision not found")

// ResourceRevision describes a single revision of a resource timeline without its manifest body.
type ResourceRevision struct {
	// Index is the 0-based position of the revision among all revisions of the timeline, oldest first.
	Index int
	// Time is the revision timestamp in UTC.
	Time time.Time
	// Verb is the action verb label for the revision.
	Verb string
	// State is the resource state label for the revision.
	State string
	// Principal is the acting principal string for the revision.
	Principal string
	// LogID is the 1-based identifier of the associated log entry.
	LogID uint32
	// HasBody reports whether a resource manifest body was recorded for this revision.
	HasBody bool
}

// ResourceRevisionSummary is a ResourceRevision with the line change counts from its previous revision.
type ResourceRevisionSummary struct {
	ResourceRevision
	// Changes holds the added and deleted line counts from the previous revision.
	Changes LineChangeCount
}

// ResourceRevisionsQuery selects a window of revisions on a timeline.
type ResourceRevisionsQuery struct {
	// StartTime is the inclusive lower bound of the revision time, or nil for no bound.
	StartTime *time.Time
	// EndTime is the inclusive upper bound of the revision time, or nil for no bound.
	EndTime *time.Time
	// Offset is the number of revisions within the time range to skip.
	Offset int
	// Limit is the maximum number of revisions to return.
	Limit int
}

// ResourceRevisionsResult contains a window of revisions within the requested time range.
type ResourceRevisionsResult struct {
	// TimelineID is the queried timeline identifier.
	TimelineID uint32
	// Segments holds the hierarchical path segments of the timeline.
	Segments []TimelineSegment
	// MatchedCount is the number of revisions within the time range across all windows.
	MatchedCount int
	// Revisions holds the revision summaries in the requested window.
	Revisions []ResourceRevisionSummary
}

// RevisionSelector identifies a revision either by its index or by a point in time.
// Build it with RevisionAtIndex or RevisionAtTime. The zero value selects the revision at index 0.
type RevisionSelector struct {
	// byTime reports whether the selector uses time instead of index.
	byTime bool
	index  int
	time   time.Time
}

// ResourceManifest contains the selected revision and its truncated manifest YAML.
type ResourceManifest struct {
	// TimelineID is the queried timeline identifier.
	TimelineID uint32
	// Segments holds the hierarchical path segments of the timeline.
	Segments []TimelineSegment
	// Revision holds the metadata of the selected revision.
	Revision ResourceRevision
	// Body holds the potentially truncated manifest YAML.
	Body BodyChunk
}

// RawResourceManifest contains the selected revision, optional next revision timestamp, and its untruncated manifest YAML.
type RawResourceManifest struct {
	// TimelineID is the queried timeline identifier.
	TimelineID uint32
	// Segments holds the hierarchical path segments of the timeline.
	Segments []TimelineSegment
	// Revision holds the metadata of the selected revision.
	Revision ResourceRevision
	// NextRevisionTime is the timestamp of the following revision, or nil if none exists.
	NextRevisionTime *time.Time
	// YAMLBody holds the untruncated manifest YAML of the selected revision.
	YAMLBody string
}

// ResourceDiff contains the unified diff between a revision and its previous revision.
type ResourceDiff struct {
	// TimelineID is the queried timeline identifier.
	TimelineID uint32
	// Segments holds the hierarchical path segments of the timeline.
	Segments []TimelineSegment
	// Revision holds the metadata of the target revision.
	Revision ResourceRevision
	// Previous is the revision before Revision, or nil when Revision is the initial revision.
	Previous *ResourceRevision
	// Changes counts the lines over the whole diff, even when Diff is truncated.
	Changes LineChangeCount
	// Diff holds the potentially truncated unified diff text.
	Diff BodyChunk
}

// RevisionPair holds the untruncated manifest YAMLs and metadata of a revision and its predecessor.
type RevisionPair struct {
	// TimelineID is the queried timeline identifier.
	TimelineID uint32
	// Segments holds the hierarchical path segments of the timeline.
	Segments []TimelineSegment
	// Revision holds the metadata of the target revision.
	Revision ResourceRevision
	// Previous holds the metadata of the preceding revision, or nil for the initial revision.
	Previous *ResourceRevision
	// NextRevisionTime is the timestamp of the following revision, or nil if none exists.
	NextRevisionTime *time.Time
	// PreviousBody is the untruncated manifest YAML of the preceding revision.
	PreviousBody string
	// Body is the untruncated manifest YAML of the target revision.
	Body string
}

// RevisionBounds holds the metadata of a revision, its timeline path segments, and the next revision's timestamp when one exists.
type RevisionBounds struct {
	// TimelineID is the queried timeline identifier.
	TimelineID uint32
	// Segments holds the hierarchical path segments of the timeline.
	Segments []TimelineSegment
	// Revision holds the metadata of the target revision.
	Revision ResourceRevision
	// NextRevisionTime is the timestamp of the following revision, or nil if none exists.
	NextRevisionTime *time.Time
}

// resolvedRevision holds a ready index, timeline, path segments, and resolved revision index.
type resolvedRevision struct {
	index    *SearchIndex
	timeline *cel.TimelineData
	segments []TimelineSegment
	revIdx   int
}

// RevisionAtIndex returns a selector for the revision at the 0-based index among all revisions of the timeline.
func RevisionAtIndex(index int) RevisionSelector {
	return RevisionSelector{index: index}
}

// RevisionAtTime returns a selector for the revision effective at t, i.e. the latest revision changed at or before t.
func RevisionAtTime(t time.Time) RevisionSelector {
	return RevisionSelector{byTime: true, time: t}
}

// StripManagedFields removes every metadata.managedFields mapping entry across all nesting levels
// of a YAML document, dropping any metadata mapping that becomes empty as a result while preserving
// managedFields keys outside metadata (such as spec.managedFields) and scalar string contents.
// Returns yamlStr unchanged when no metadata.managedFields entry is removed or yamlStr cannot be parsed as YAML.
func StripManagedFields(yamlStr string) string {
	if !strings.Contains(yamlStr, "managedFields") {
		return yamlStr
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(yamlStr), &doc); err != nil || len(doc.Content) == 0 {
		return yamlStr
	}
	if !removeNestedManagedFields(doc.Content[0]) {
		return yamlStr
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return yamlStr
	}
	if err := enc.Close(); err != nil {
		return yamlStr
	}
	return buf.String()
}

// GetResourceRevisions returns the revisions of a timeline within the query time range, oldest first,
// together with the line change counts from each previous revision.
// Bodies are read only for the returned window so that long revision histories stay cheap to page through.
func (w *Workbench) GetResourceRevisions(timelineID uint32, query ResourceRevisionsQuery) (*ResourceRevisionsResult, error) {
	index, _, err := w.readyIndex()
	if err != nil {
		return nil, err
	}
	tl, segments, err := lookupTimeline(index, timelineID)
	if err != nil {
		return nil, err
	}

	matchedStart, matchedEnd := revisionIndexRange(tl.Revisions, query.StartTime, query.EndTime)
	matchedCount := matchedEnd - matchedStart
	windowStart := matchedStart + min(max(query.Offset, 0), matchedCount)
	windowEnd := min(windowStart+max(query.Limit, 0), matchedEnd)

	result := &ResourceRevisionsResult{
		TimelineID:   timelineID,
		Segments:     segments,
		MatchedCount: matchedCount,
	}
	if windowStart == windowEnd {
		return result, nil
	}

	bodies, err := w.readRevisionBodies(tl.Revisions[max(windowStart-1, 0):windowEnd])
	if err != nil {
		return nil, err
	}
	result.Revisions = make([]ResourceRevisionSummary, 0, windowEnd-windowStart)
	for i := windowStart; i < windowEnd; i++ {
		var prevBody string
		if i > 0 {
			prevBody = bodies[tl.Revisions[i-1].ResourceBodyStructID]
		}
		body := bodies[tl.Revisions[i].ResourceBodyStructID]
		result.Revisions = append(result.Revisions, ResourceRevisionSummary{
			ResourceRevision: toResourceRevision(index, tl.Revisions, i, body != ""),
			Changes:          countLineChanges(prevBody, body),
		})
	}
	return result, nil
}

// GetRawResourceManifest returns the untruncated manifest YAML and active interval bounds of the selected revision.
// It always omits metadata.managedFields from the manifest.
func (w *Workbench) GetRawResourceManifest(timelineID uint32, selector RevisionSelector) (*RawResourceManifest, error) {
	raw, err := w.loadRawResourceManifest(timelineID, selector)
	if err != nil {
		return nil, err
	}
	raw.YAMLBody = StripManagedFields(raw.YAMLBody)
	return raw, nil
}

// GetResourceManifest returns the manifest YAML of the selected revision, sliced from byteOffset.
// When includeManagedFields is false, metadata.managedFields is omitted from the manifest.
func (w *Workbench) GetResourceManifest(timelineID uint32, selector RevisionSelector, byteOffset int, includeManagedFields bool) (*ResourceManifest, error) {
	raw, err := w.loadRawResourceManifest(timelineID, selector)
	if err != nil {
		return nil, err
	}
	return &ResourceManifest{
		TimelineID: raw.TimelineID,
		Segments:   raw.Segments,
		Revision:   raw.Revision,
		Body:       truncateBody(resolveManifestBody(raw.YAMLBody, includeManagedFields), byteOffset, bodyByteLimit),
	}, nil
}

// GetRevisionPair returns the untruncated manifest YAMLs and metadata for revisionIndex and its previous revision.
//
// When includeManagedFields is false, metadata.managedFields is omitted from both revisions.
func (w *Workbench) GetRevisionPair(timelineID uint32, revisionIndex int, includeManagedFields bool) (*RevisionPair, error) {
	resolved, err := w.resolveTimelineRevision(timelineID, RevisionAtIndex(revisionIndex))
	if err != nil {
		return nil, err
	}

	revs := resolved.timeline.Revisions
	bodies, err := w.readRevisionBodies(revs[max(revisionIndex-1, 0) : revisionIndex+1])
	if err != nil {
		return nil, err
	}
	rawBody := bodies[revs[revisionIndex].ResourceBodyStructID]
	pair := &RevisionPair{
		TimelineID:       timelineID,
		Segments:         resolved.segments,
		Revision:         toResourceRevision(resolved.index, revs, revisionIndex, rawBody != ""),
		NextRevisionTime: nextRevisionChangedTime(revs, revisionIndex),
		Body:             resolveManifestBody(rawBody, includeManagedFields),
	}
	if revisionIndex > 0 {
		rawPrevBody := bodies[revs[revisionIndex-1].ResourceBodyStructID]
		prev := toResourceRevision(resolved.index, revs, revisionIndex-1, rawPrevBody != "")
		pair.Previous = &prev
		pair.PreviousBody = resolveManifestBody(rawPrevBody, includeManagedFields)
	}
	return pair, nil
}

// GetResourceDiff returns the unified diff from the previous revision to the revision at revisionIndex, sliced from byteOffset.
// The initial revision is compared against an empty manifest, so all of its lines are reported as added.
// When includeManagedFields is false, metadata.managedFields is omitted from both revisions before computing the diff.
func (w *Workbench) GetResourceDiff(timelineID uint32, revisionIndex, byteOffset int, includeManagedFields bool) (*ResourceDiff, error) {
	pair, err := w.GetRevisionPair(timelineID, revisionIndex, includeManagedFields)
	if err != nil {
		return nil, err
	}
	prevLabel := "none"
	if pair.Previous != nil {
		prevLabel = revisionLabel(pair.Previous.Index)
	}
	diff := computeUnifiedDiff(pair.PreviousBody, pair.Body, prevLabel, revisionLabel(revisionIndex))
	return &ResourceDiff{
		TimelineID: pair.TimelineID,
		Segments:   pair.Segments,
		Revision:   pair.Revision,
		Previous:   pair.Previous,
		Changes:    diff.Changes,
		Diff:       truncateBody(diff.Text, byteOffset, bodyByteLimit),
	}, nil
}

// ResolveRevisionBounds returns metadata for the revision at revisionIndex together with the next revision's timestamp when one exists.
func (w *Workbench) ResolveRevisionBounds(timelineID uint32, revisionIndex int) (*RevisionBounds, error) {
	resolved, err := w.resolveTimelineRevision(timelineID, RevisionAtIndex(revisionIndex))
	if err != nil {
		return nil, err
	}
	revs := resolved.timeline.Revisions
	rev := toResourceRevision(resolved.index, revs, revisionIndex, revs[revisionIndex].ResourceBodyStructID != 0)
	return &RevisionBounds{
		TimelineID:       timelineID,
		Segments:         resolved.segments,
		Revision:         rev,
		NextRevisionTime: nextRevisionChangedTime(revs, revisionIndex),
	}, nil
}

// loadRawResourceManifest resolves the selected revision and returns its unstripped manifest YAML and interval bounds.
func (w *Workbench) loadRawResourceManifest(timelineID uint32, selector RevisionSelector) (*RawResourceManifest, error) {
	resolved, err := w.resolveTimelineRevision(timelineID, selector)
	if err != nil {
		return nil, err
	}
	revs := resolved.timeline.Revisions
	bodies, err := w.readRevisionBodies(revs[resolved.revIdx : resolved.revIdx+1])
	if err != nil {
		return nil, err
	}
	body := bodies[revs[resolved.revIdx].ResourceBodyStructID]
	return &RawResourceManifest{
		TimelineID:       timelineID,
		Segments:         resolved.segments,
		Revision:         toResourceRevision(resolved.index, revs, resolved.revIdx, body != ""),
		NextRevisionTime: nextRevisionChangedTime(revs, resolved.revIdx),
		YAMLBody:         body,
	}, nil
}

// resolveTimelineRevision resolves timelineID and selector against the ready index.
func (w *Workbench) resolveTimelineRevision(timelineID uint32, selector RevisionSelector) (resolvedRevision, error) {
	index, _, err := w.readyIndex()
	if err != nil {
		return resolvedRevision{}, err
	}
	tl, segments, err := lookupTimeline(index, timelineID)
	if err != nil {
		return resolvedRevision{}, err
	}
	revIdx, err := selectRevision(tl.Revisions, selector)
	if err != nil {
		return resolvedRevision{}, err
	}
	return resolvedRevision{
		index:    index,
		timeline: tl,
		segments: segments,
		revIdx:   revIdx,
	}, nil
}

// readRevisionBodies returns the manifest YAMLs of revs keyed by their resource body struct IDs.
func (w *Workbench) readRevisionBodies(revs []cel.RevisionInfo) (map[uint32]string, error) {
	structIDs := make([]uint32, len(revs))
	for i, rev := range revs {
		structIDs[i] = rev.ResourceBodyStructID
	}
	return w.ReadStructYAMLs(structIDs)
}

// nextRevisionChangedTime returns the UTC timestamp of the revision after revIdx when one exists with a positive timestamp.
func nextRevisionChangedTime(revs []cel.RevisionInfo, revIdx int) *time.Time {
	if revIdx+1 < len(revs) && revs[revIdx+1].ChangedTime > 0 {
		t := time.Unix(0, revs[revIdx+1].ChangedTime).UTC()
		return &t
	}
	return nil
}

// resolveManifestBody returns yamlBody verbatim when includeManagedFields is true, or with metadata.managedFields removed otherwise.
func resolveManifestBody(yamlBody string, includeManagedFields bool) string {
	if includeManagedFields {
		return yamlBody
	}
	return StripManagedFields(yamlBody)
}

// revisionIndexRange returns the half-open index range [startIdx, endIdx) of revisions whose ChangedTime falls in [start, end].
func revisionIndexRange(revs []cel.RevisionInfo, start, end *time.Time) (int, int) {
	startIdx := 0
	if start != nil {
		startNs := start.UnixNano()
		startIdx = sort.Search(len(revs), func(i int) bool { return revs[i].ChangedTime >= startNs })
	}
	endIdx := len(revs)
	if end != nil {
		endNs := end.UnixNano()
		endIdx = sort.Search(len(revs), func(i int) bool { return revs[i].ChangedTime > endNs })
	}
	return startIdx, max(startIdx, endIdx)
}

// selectRevision resolves selector to a revision index in revs, which must be sorted by ChangedTime.
func selectRevision(revs []cel.RevisionInfo, selector RevisionSelector) (int, error) {
	if !selector.byTime {
		idx := selector.index
		if idx < 0 || idx >= len(revs) {
			return 0, fmt.Errorf("%w: index %d", ErrRevisionNotFound, idx)
		}
		return idx, nil
	}
	tNs := selector.time.UnixNano()
	// The first revision changed after t is one past the revision effective at t.
	idx := sort.Search(len(revs), func(i int) bool { return revs[i].ChangedTime > tNs }) - 1
	if idx < 0 {
		return 0, fmt.Errorf("%w: no revision at or before %s", ErrRevisionNotFound, selector.time.UTC().Format(time.RFC3339))
	}
	return idx, nil
}

func toResourceRevision(index *SearchIndex, revs []cel.RevisionInfo, i int, hasBody bool) ResourceRevision {
	rev := revs[i]
	var changedTime time.Time
	if rev.ChangedTime > 0 {
		changedTime = time.Unix(0, rev.ChangedTime).UTC()
	}
	return ResourceRevision{
		Index:     i,
		Time:      changedTime,
		Verb:      rev.Verb,
		State:     rev.State,
		Principal: index.InternPool.ResolveStringFromID(rev.PrincipalStringID),
		LogID:     rev.LogID,
		HasBody:   hasBody,
	}
}

func revisionLabel(i int) string {
	return "revision " + strconv.Itoa(i)
}

func removeNestedManagedFields(node *yaml.Node) bool {
	switch node.Kind {
	case yaml.MappingNode:
		return removeManagedFieldsFromMapping(node)
	case yaml.SequenceNode:
		removed := false
		for _, item := range node.Content {
			if removeNestedManagedFields(item) {
				removed = true
			}
		}
		return removed
	default:
		return false
	}
}

func removeManagedFieldsFromMapping(node *yaml.Node) bool {
	removed := false
	kept := node.Content[:0]
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i]
		val := node.Content[i+1]
		entryRemoved, dropEntry := stripMappingEntry(key, val)
		if entryRemoved {
			removed = true
		}
		if !dropEntry {
			kept = append(kept, key, val)
		}
	}
	node.Content = kept
	return removed
}

func stripMappingEntry(key, val *yaml.Node) (bool, bool) {
	if key.Kind != yaml.ScalarNode || key.Value != "metadata" || val.Kind != yaml.MappingNode {
		return removeNestedManagedFields(val), false
	}
	strippedHere := deleteMappingKey(val, "managedFields")
	strippedNested := removeNestedManagedFields(val)
	return strippedHere || strippedNested, strippedHere && len(val.Content) == 0
}

func deleteMappingKey(mapping *yaml.Node, target string) bool {
	removed := false
	kept := mapping.Content[:0]
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		key := mapping.Content[i]
		val := mapping.Content[i+1]
		if key.Kind == yaml.ScalarNode && key.Value == target {
			removed = true
			continue
		}
		kept = append(kept, key, val)
	}
	mapping.Content = kept
	return removed
}
