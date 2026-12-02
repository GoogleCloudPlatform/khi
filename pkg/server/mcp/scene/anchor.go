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
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/RoaringBitmap/roaring/v2"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const defaultHeaderSlack = time.Second

type resolvedAnchorPoint struct {
	time          time.Time
	timelineID    uint32
	logID         uint32
	revisionIndex *int
}

type scopedTimelineOptions struct {
	inspectionID           string
	fieldPath              string
	query                  string
	timelineExclusionQuery string
	timelineIDs            []string
	includeSubtree         bool
}

type revisionAnchorParams struct {
	inspectionID     string
	applied          workbench.AppliedFilter
	fieldPath        string
	anchor           Anchor
	anchorTimelineID uint32
}

func parsePositiveID(raw, fieldPath string) (uint32, *mcpsdk.CallToolResult) {
	trimmed := strings.TrimSpace(raw)
	id, err := strconv.ParseUint(trimmed, 10, 32)
	if err != nil || id == 0 {
		res, _, _ := mdtemplate.ErrorResult(
			"INVALID_ARGUMENT",
			fmt.Sprintf("`%s` must be a positive integer ID string, got %s.", fieldPath, md.Code(raw)),
		)
		return 0, res
	}
	return uint32(id), nil
}

func parseRequiredPositiveID(raw, fieldPath string) (uint32, *mcpsdk.CallToolResult) {
	if strings.TrimSpace(raw) == "" {
		res, _, _ := mdtemplate.ErrorResult("INVALID_ARGUMENT", fmt.Sprintf("`%s` is required.", fieldPath))
		return 0, res
	}
	return parsePositiveID(raw, fieldPath)
}

func parseOptionalPositiveID(raw, fieldPath string) (uint32, *mcpsdk.CallToolResult) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	return parsePositiveID(raw, fieldPath)
}

func resolveAnchor(
	wb *workbench.Workbench,
	inspectionID string,
	applied workbench.AppliedFilter,
	rawFilter workbench.Filter,
	fieldPath string,
	anchor Anchor,
) (resolvedAnchorPoint, *mcpsdk.CallToolResult, error) {
	anchorLogID, errRes := parseOptionalPositiveID(anchor.LogID, fieldPath+".logId")
	if errRes != nil {
		return resolvedAnchorPoint{}, errRes, nil
	}
	anchorTimelineID, errRes := parseOptionalPositiveID(anchor.TimelineID, fieldPath+".timelineId")
	if errRes != nil {
		return resolvedAnchorPoint{}, errRes, nil
	}

	hasLog := anchorLogID != 0
	hasRev := anchor.RevisionIndex != nil
	hasTime := anchor.Time != nil && !anchor.Time.IsZero()
	if !hasLog && !hasRev && !hasTime {
		res, _, _ := mdtemplate.ErrorResult(
			"INVALID_ANCHOR",
			fmt.Sprintf("Specify at least one of `logId`, `revisionIndex`, or `time` in `%s`.", fieldPath),
		)
		return resolvedAnchorPoint{}, res, nil
	}

	idx := wb.SearchIndex()
	if idx == nil {
		return resolvedAnchorPoint{}, nil, fmt.Errorf("search index is not ready")
	}
	var pt resolvedAnchorPoint

	switch {
	case hasLog:
		pt, errRes = resolveLogAnchor(idx, inspectionID, anchorLogID, anchorTimelineID)
		if errRes != nil {
			return resolvedAnchorPoint{}, errRes, nil
		}

	case hasRev:
		var err error
		pt, errRes, err = resolveRevisionAnchor(wb, revisionAnchorParams{
			inspectionID:     inspectionID,
			applied:          applied,
			fieldPath:        fieldPath,
			anchor:           anchor,
			anchorTimelineID: anchorTimelineID,
		})
		if err != nil || errRes != nil {
			return resolvedAnchorPoint{}, errRes, err
		}

	case hasTime:
		pt.time = anchor.Time.UTC()
		if anchorTimelineID != 0 {
			if idx.TimelineMap[anchorTimelineID] == nil {
				res, _, _ := timelineNotFoundResult(inspectionID, anchorTimelineID)
				return resolvedAnchorPoint{}, res, nil
			}
			pt.timelineID = anchorTimelineID
		}
	}

	if errRes := checkViewportRange(pt.time, applied, rawFilter, fieldPath); errRes != nil {
		return resolvedAnchorPoint{}, errRes, nil
	}
	return pt, nil, nil
}

func resolveLogAnchor(
	idx *workbench.SearchIndex,
	inspectionID string,
	anchorLogID, anchorTimelineID uint32,
) (resolvedAnchorPoint, *mcpsdk.CallToolResult) {
	logEntry := idx.GetLog(anchorLogID)
	if logEntry == nil || logEntry.ID == 0 {
		res, _, _ := mdtemplate.ErrorResult(
			"LOG_NOT_FOUND",
			fmt.Sprintf("No log with ID %d exists in inspection %s.", anchorLogID, md.Code(inspectionID)),
			"Use a log ID from `search_logs` or `get_timeline_logs`.",
		)
		return resolvedAnchorPoint{}, res
	}
	pt := resolvedAnchorPoint{
		logID: anchorLogID,
		time:  time.Unix(0, logEntry.Timestamp).UTC(),
	}
	if anchorTimelineID != 0 {
		if idx.TimelineMap[anchorTimelineID] == nil {
			res, _, _ := timelineNotFoundResult(inspectionID, anchorTimelineID)
			return resolvedAnchorPoint{}, res
		}
		pt.timelineID = anchorTimelineID
		return pt, nil
	}
	pt.timelineID = selectPrimaryTimelineForLog(idx, anchorLogID)
	return pt, nil
}

func resolveRevisionAnchor(
	wb *workbench.Workbench,
	params revisionAnchorParams,
) (resolvedAnchorPoint, *mcpsdk.CallToolResult, error) {
	if params.anchorTimelineID == 0 {
		res, _, _ := mdtemplate.ErrorResult(
			"INVALID_ANCHOR",
			fmt.Sprintf("`%s.timelineId` is required when specifying `revisionIndex`.", params.fieldPath),
		)
		return resolvedAnchorPoint{}, res, nil
	}
	edge := params.anchor.RevisionEdge
	if edge == "" {
		edge = RevisionEdgeStart
	}
	if edge != RevisionEdgeStart && edge != RevisionEdgeEnd {
		res, _, _ := mdtemplate.ErrorResult(
			"INVALID_ANCHOR",
			fmt.Sprintf("Unsupported `%s.revisionEdge` `%s` (use `start` or `end`).", params.fieldPath, edge),
		)
		return resolvedAnchorPoint{}, res, nil
	}
	bounds, err := wb.ResolveRevisionBounds(params.anchorTimelineID, *params.anchor.RevisionIndex)
	if err != nil {
		if errRes, handled := revisionLookupErrorResult(err, params.inspectionID, params.anchorTimelineID); handled {
			return resolvedAnchorPoint{}, errRes, nil
		}
		return resolvedAnchorPoint{}, nil, err
	}
	revIdx := *params.anchor.RevisionIndex
	pt := resolvedAnchorPoint{
		timelineID:    params.anchorTimelineID,
		logID:         bounds.Revision.LogID,
		revisionIndex: &revIdx,
		time:          bounds.Revision.Time,
	}
	if edge == RevisionEdgeEnd {
		if bounds.NextRevisionTime != nil {
			pt.time = *bounds.NextRevisionTime
		} else if !params.applied.EndTime.IsZero() && params.applied.EndTime.After(bounds.Revision.Time) {
			pt.time = params.applied.EndTime
		}
	}
	return pt, nil, nil
}

func checkViewportRange(anchorTime time.Time, applied workbench.AppliedFilter, rawFilter workbench.Filter, fieldPath string) *mcpsdk.CallToolResult {
	if anchorTime.IsZero() {
		return nil
	}
	minBound := applied.StartTime
	if !minBound.IsZero() && rawFilter.StartTime == nil {
		minBound = minBound.Add(-defaultHeaderSlack)
	}
	maxBound := applied.EndTime
	if !maxBound.IsZero() && rawFilter.EndTime == nil {
		maxBound = maxBound.Add(defaultHeaderSlack)
	}

	if (!minBound.IsZero() && anchorTime.Before(minBound)) || (!maxBound.IsZero() && anchorTime.After(maxBound)) {
		res, _, _ := mdtemplate.ErrorResult(
			"ANCHOR_OUT_OF_VIEWPORT",
			fmt.Sprintf("Resolved anchor `%s` at `%s` falls outside the rendered viewport (`%s` to `%s`).",
				fieldPath,
				mdtemplate.FormatTime(anchorTime),
				mdtemplate.FormatTime(applied.StartTime),
				mdtemplate.FormatTime(applied.EndTime),
			),
			"Widen `filter.startTime` / `filter.endTime` (or omit them to render the full inspection duration).",
		)
		return res
	}
	return nil
}

func resolveScopedTimelineIDs(
	ctx context.Context,
	wb *workbench.Workbench,
	opts scopedTimelineOptions,
	autoInclude *roaring.Bitmap,
) ([]uint32, *mcpsdk.CallToolResult, error) {
	idx := wb.SearchIndex()
	if idx == nil {
		return nil, nil, fmt.Errorf("search index is not ready")
	}

	matched := roaring.NewBitmap()
	if opts.query != "" {
		if errRes, err := resolveQueryScopedTimelines(ctx, idx, opts, matched, autoInclude); err != nil || errRes != nil {
			return nil, errRes, err
		}
	}

	for i, rawID := range opts.timelineIDs {
		tid, errRes := parsePositiveID(rawID, fmt.Sprintf("%s.timelineIds[%d]", opts.fieldPath, i))
		if errRes != nil {
			return nil, errRes, nil
		}
		if idx.TimelineMap[tid] == nil {
			res, _, _ := timelineNotFoundResult(opts.inspectionID, tid)
			return nil, res, nil
		}
		// Auto-include only explicitly targeted root IDs; descendants are styled only when already rendered.
		autoInclude.Add(tid)
		matched.Add(tid)
		if opts.includeSubtree {
			addDescendants(idx, tid, matched)
		}
	}

	return matched.ToArray(), nil, nil
}

func resolveQueryScopedTimelines(
	ctx context.Context,
	idx *workbench.SearchIndex,
	opts scopedTimelineOptions,
	matched *roaring.Bitmap,
	autoInclude *roaring.Bitmap,
) (*mcpsdk.CallToolResult, error) {
	if _, err := workbench.ValidateFilter(workbench.Filter{TimelineQuery: opts.query}); err != nil {
		res, _, celErr := mdtemplate.CELErrorResult(opts.fieldPath+".timelineQuery", opts.query, err)
		return res, celErr
	}
	directCtx, err := workbench.NewPipeline(workbench.NewTimelineCELFilter(opts.query)).ExecuteToFilterContext(ctx, idx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to evaluate scoped timelineQuery: %w", err)
	}
	matched.Or(directCtx.TimelineIDs)

	// Respect the scene's timelineExclusionQuery and auto-include only matched roots so excluded sub-rows are never resurrected.
	autoCandidates := directCtx.TimelineIDs
	if opts.timelineExclusionQuery != "" {
		exCtx, err := workbench.NewPipeline(
			workbench.NewTimelineCELFilter(opts.query),
			workbench.NewTimelineCELExclusionFilter(opts.timelineExclusionQuery),
		).ExecuteToFilterContext(ctx, idx, nil)
		if err != nil {
			return nil, fmt.Errorf("failed to evaluate scoped timelineExclusionQuery: %w", err)
		}
		autoCandidates = exCtx.TimelineIDs
	}
	addRootTimelineIDs(idx, autoCandidates, autoInclude)

	if opts.includeSubtree {
		it := directCtx.TimelineIDs.Iterator()
		for it.HasNext() {
			addDescendants(idx, it.Next(), matched)
		}
	}
	return nil, nil
}

func addRootTimelineIDs(idx *workbench.SearchIndex, candidates, dest *roaring.Bitmap) {
	it := candidates.Iterator()
	for it.HasNext() {
		tid := it.Next()
		if !hasAncestorInBitmap(idx, tid, candidates) {
			dest.Add(tid)
		}
	}
}

func hasAncestorInBitmap(idx *workbench.SearchIndex, timelineID uint32, set *roaring.Bitmap) bool {
	tl := idx.TimelineMap[timelineID]
	for tl != nil && tl.ParentID != 0 {
		if set.Contains(tl.ParentID) {
			return true
		}
		tl = idx.TimelineMap[tl.ParentID]
	}
	return false
}

func addDescendants(idx *workbench.SearchIndex, timelineID uint32, dest *roaring.Bitmap) {
	tl := idx.TimelineMap[timelineID]
	if tl == nil {
		return
	}
	for _, childID := range tl.ChildrenIDs {
		if dest.Contains(childID) {
			continue
		}
		dest.Add(childID)
		addDescendants(idx, childID, dest)
	}
}

func selectPrimaryTimelineForLog(idx *workbench.SearchIndex, logID uint32) uint32 {
	if idx == nil {
		return 0
	}
	linked := idx.GetTimelineIDsForLog(logID)
	if len(linked) == 0 {
		return 0
	}
	bestID := linked[0]
	bestDepth := timelineDepth(idx, bestID)
	for _, candidateID := range linked[1:] {
		d := timelineDepth(idx, candidateID)
		if d > bestDepth || (d == bestDepth && candidateID < bestID) {
			bestID = candidateID
			bestDepth = d
		}
	}
	return bestID
}

func timelineDepth(idx *workbench.SearchIndex, timelineID uint32) int {
	segments, ok := idx.TimelineSegments(timelineID)
	if !ok {
		return 0
	}
	return len(segments)
}

func revisionLookupErrorResult(err error, inspectionID string, timelineID uint32) (*mcpsdk.CallToolResult, bool) {
	switch {
	case errors.Is(err, workbench.ErrTimelineNotFound):
		res, _, _ := timelineNotFoundResult(inspectionID, timelineID)
		return res, true
	case errors.Is(err, workbench.ErrRevisionNotFound):
		res, _, _ := mdtemplate.ErrorResult("REVISION_NOT_FOUND",
			fmt.Sprintf("Timeline %d has no matching revision: %s.", timelineID, err.Error()),
			"Use a revision index from `get_resource_revisions`.",
		)
		return res, true
	default:
		return nil, false
	}
}

func timelineNotFoundResult(inspectionID string, timelineID uint32) (*mcpsdk.CallToolResult, any, error) {
	return mdtemplate.ErrorResult("TIMELINE_NOT_FOUND",
		fmt.Sprintf("No timeline with ID %d exists in inspection %s.", timelineID, md.Code(inspectionID)),
		"Use a timeline ID from `search_timelines` or `search_logs`.",
	)
}

func formatShiftedClock(t time.Time, shiftHours float64) string {
	if t.IsZero() {
		return ""
	}
	offsetSec := int(math.Round(shiftHours * 3600))
	shifted := t.In(time.FixedZone("shifted", offsetSec))
	if offsetSec == 0 {
		return shifted.Format("15:04:05Z")
	}
	sign := "+"
	absSec := offsetSec
	if absSec < 0 {
		sign = "-"
		absSec = -absSec
	}
	h := absSec / 3600
	m := (absSec % 3600) / 60
	if m == 0 {
		return fmt.Sprintf("%s (UTC%s%d)", shifted.Format("15:04:05"), sign, h)
	}
	return fmt.Sprintf("%s (UTC%s%d:%02d)", shifted.Format("15:04:05"), sign, h, m)
}

func formatElapsedDelta(d time.Duration, signed bool) string {
	neg := d < 0
	if neg {
		d = -d
	}
	prefix := ""
	if signed {
		if neg {
			prefix = "-"
		} else {
			prefix = "+"
		}
	}
	if d == 0 {
		return prefix + "0s"
	}
	if d < time.Second {
		return fmt.Sprintf("%s%dms", prefix, d.Milliseconds())
	}
	totalSec := int64(math.Round(d.Seconds()))
	if totalSec < 60 {
		return fmt.Sprintf("%s%ds", prefix, totalSec)
	}
	mins := totalSec / 60
	secs := totalSec % 60
	if mins < 60 {
		if secs == 0 {
			return fmt.Sprintf("%s%dm", prefix, mins)
		}
		return fmt.Sprintf("%s%dm %ds", prefix, mins, secs)
	}
	hours := mins / 60
	remMins := mins % 60
	if remMins == 0 {
		return fmt.Sprintf("%s%dh", prefix, hours)
	}
	return fmt.Sprintf("%s%dh %dm", prefix, hours, remMins)
}
