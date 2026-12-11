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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/RoaringBitmap/roaring/v2"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const (
	defaultHeaderSlack     = time.Second
	maxLinkedTimelineHints = 10
)

type resolvedAnchorPoint struct {
	time          time.Time
	timelineID    uint32
	logID         uint32
	revisionIndex *int
	principal     string
}

type scopedTimelineOptions struct {
	inspectionID           string
	fieldPath              string
	query                  string
	timelineExclusionQuery string
	timelineIDs            []string
	includeSubtree         bool
}

type parsedAnchorIDs struct {
	logID      uint32
	timelineID uint32
}

type revisionAnchorParams struct {
	inspectionID     string
	applied          workbench.AppliedFilter
	fieldPath        string
	anchor           Anchor
	anchorTimelineID uint32
}

func (rc *sceneContext) resolveAnchor(
	ctx context.Context,
	fieldPath string,
	anchor Anchor,
) (resolvedAnchorPoint, *mcpsdk.CallToolResult, error) {
	ids, errRes := parseAnchorIDs(ctx, fieldPath, anchor)
	if errRes != nil {
		return resolvedAnchorPoint{}, errRes, nil
	}

	pt, errRes, err := rc.resolveAnchorPoint(ctx, fieldPath, anchor, ids)
	if err != nil || errRes != nil {
		return resolvedAnchorPoint{}, errRes, err
	}
	if errRes := checkViewportRange(ctx, pt.time, rc.applied, rc.spec.Filter, fieldPath); errRes != nil {
		return resolvedAnchorPoint{}, errRes, nil
	}
	if ids.logID != 0 {
		if errRes, err := rc.checkLogQueryMatch(ctx, fieldPath+".logId", ids.logID); err != nil || errRes != nil {
			return resolvedAnchorPoint{}, errRes, err
		}
	}
	return pt, nil, nil
}

func (rc *sceneContext) resolveAnchorPoint(
	ctx context.Context,
	fieldPath string,
	anchor Anchor,
	ids parsedAnchorIDs,
) (resolvedAnchorPoint, *mcpsdk.CallToolResult, error) {
	switch {
	case ids.logID != 0:
		pt, errRes := rc.resolveLogAnchor(ctx, fieldPath, ids.logID, ids.timelineID)
		return pt, errRes, nil
	case anchor.RevisionIndex != nil:
		return resolveRevisionAnchor(ctx, rc.wb, revisionAnchorParams{
			inspectionID:     rc.inspectionID,
			applied:          rc.applied,
			fieldPath:        fieldPath,
			anchor:           anchor,
			anchorTimelineID: ids.timelineID,
		})
	default:
		pt, errRes := rc.resolveTimeAnchor(ctx, anchor.Time.UTC(), ids.timelineID)
		return pt, errRes, nil
	}
}

func (rc *sceneContext) resolveTimeAnchor(
	ctx context.Context,
	anchorTime time.Time,
	anchorTimelineID uint32,
) (resolvedAnchorPoint, *mcpsdk.CallToolResult) {
	pt := resolvedAnchorPoint{time: anchorTime}
	if anchorTimelineID == 0 {
		return pt, nil
	}
	if rc.idx.TimelineMap[anchorTimelineID] == nil {
		res, _, _ := timelineNotFoundResult(ctx, rc.inspectionID, anchorTimelineID)
		return resolvedAnchorPoint{}, res
	}
	pt.timelineID = anchorTimelineID
	return pt, nil
}

func (rc *sceneContext) resolveLogAnchor(
	ctx context.Context,
	fieldPath string,
	anchorLogID, anchorTimelineID uint32,
) (resolvedAnchorPoint, *mcpsdk.CallToolResult) {
	logEntry := rc.idx.GetLog(anchorLogID)
	if logEntry == nil || logEntry.ID == 0 {
		res, _, _ := mdtemplate.ErrorResult(
			ctx,
			"LOG_NOT_FOUND",
			fmt.Sprintf("No log with ID %d exists in inspection %s.", anchorLogID, md.Code(rc.inspectionID)),
			"Use a log ID from `search_logs` or `get_timeline_logs`.",
		)
		return resolvedAnchorPoint{}, res
	}
	timelineID, errRes := rc.resolveTimelineForLog(ctx, fieldPath, anchorLogID, anchorTimelineID)
	if errRes != nil {
		return resolvedAnchorPoint{}, errRes
	}
	return resolvedAnchorPoint{
		logID:      anchorLogID,
		timelineID: timelineID,
		time:       time.Unix(0, logEntry.Timestamp).UTC(),
	}, nil
}

func (rc *sceneContext) resolveTimelineForLog(
	ctx context.Context,
	fieldPath string,
	logID, explicitTimelineID uint32,
) (uint32, *mcpsdk.CallToolResult) {
	if explicitTimelineID == 0 {
		return selectPrimaryTimelineForLog(rc.idx, logID), nil
	}
	if rc.idx.TimelineMap[explicitTimelineID] == nil {
		res, _, _ := timelineNotFoundResult(ctx, rc.inspectionID, explicitTimelineID)
		return 0, res
	}
	if slices.Contains(rc.idx.GetTimelineIDsForLog(logID), explicitTimelineID) {
		return explicitTimelineID, nil
	}
	return 0, logTimelineMismatchResult(ctx, rc.idx, fieldPath, logID, explicitTimelineID)
}

func (rc *sceneContext) checkLogQueryMatch(
	ctx context.Context,
	fieldPath string,
	logID uint32,
) (*mcpsdk.CallToolResult, error) {
	if rc.logMatcher == nil {
		return nil, nil
	}
	matched, err := rc.logMatcher.Matches(ctx, logID)
	if err != nil {
		return nil, fmt.Errorf("failed to evaluate filter.logQuery for %s: %w", fieldPath, err)
	}
	if matched {
		return nil, nil
	}
	res, _, _ := mdtemplate.ErrorResult(
		ctx,
		"ANCHOR_FILTERED_OUT",
		fmt.Sprintf("Log %d referenced by `%s` does not match `filter.logQuery` (%s) and would not be rendered on the timeline.", logID, fieldPath, md.Code(rc.applied.LogQuery)),
		"Relax or remove `filter.logQuery` so anchored logs remain visible, and use `filter.timelineQuery`, `filter.timelineExclusionQuery`, or `timelineIds` to narrow rows instead.",
	)
	return res, nil
}

func parseAnchorIDs(ctx context.Context, fieldPath string, anchor Anchor) (parsedAnchorIDs, *mcpsdk.CallToolResult) {
	anchorLogID, errRes := parseOptionalPositiveID(ctx, anchor.LogID, fieldPath+".logId")
	if errRes != nil {
		return parsedAnchorIDs{}, errRes
	}
	anchorTimelineID, errRes := parseOptionalPositiveID(ctx, anchor.TimelineID, fieldPath+".timelineId")
	if errRes != nil {
		return parsedAnchorIDs{}, errRes
	}
	hasTime := anchor.Time != nil && !anchor.Time.IsZero()
	if anchorLogID == 0 && anchor.RevisionIndex == nil && !hasTime {
		res, _, _ := mdtemplate.ErrorResult(
			ctx,
			"INVALID_ANCHOR",
			fmt.Sprintf("Specify at least one of `logId`, `revisionIndex`, or `time` in `%s`.", fieldPath),
		)
		return parsedAnchorIDs{}, res
	}
	return parsedAnchorIDs{
		logID:      anchorLogID,
		timelineID: anchorTimelineID,
	}, nil
}

func parsePositiveID(ctx context.Context, raw, fieldPath string) (uint32, *mcpsdk.CallToolResult) {
	trimmed := strings.TrimSpace(raw)
	id, err := strconv.ParseUint(trimmed, 10, 32)
	if err != nil || id == 0 {
		res, _, _ := mdtemplate.ErrorResult(
			ctx,
			"INVALID_ARGUMENT",
			fmt.Sprintf("`%s` must be a positive integer ID string, got %s.", fieldPath, md.Code(raw)),
		)
		return 0, res
	}
	return uint32(id), nil
}

func parseRequiredPositiveID(ctx context.Context, raw, fieldPath string) (uint32, *mcpsdk.CallToolResult) {
	if strings.TrimSpace(raw) == "" {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("`%s` is required.", fieldPath))
		return 0, res
	}
	return parsePositiveID(ctx, raw, fieldPath)
}

func parseOptionalPositiveID(ctx context.Context, raw, fieldPath string) (uint32, *mcpsdk.CallToolResult) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	return parsePositiveID(ctx, raw, fieldPath)
}

func logTimelineMismatchResult(
	ctx context.Context,
	idx *workbench.SearchIndex,
	fieldPath string,
	logID, requestedTimelineID uint32,
) *mcpsdk.CallToolResult {
	requestedLabel := formatTimelineHint(idx, requestedTimelineID)
	linked := idx.GetTimelineIDsForLog(logID)
	bullets := []string{
		fmt.Sprintf("Log %d is not linked to timeline %s in `%s`.", logID, requestedLabel, fieldPath),
	}
	if len(linked) == 0 {
		bullets = append(bullets,
			fmt.Sprintf("Log %d is not linked to any timeline in this inspection.", logID),
			"Omit `timelineId` on this anchor, or anchor to a log or revision on the target row and use `connectors` to show cross-row causality.",
		)
	} else {
		bullets = append(bullets,
			fmt.Sprintf("Timelines linked to log %d: %s.", logID, formatLinkedTimelineHints(idx, linked)),
			"Use one of the linked timeline IDs above, omit `timelineId` to auto-select the most specific linked row, or pin the log on a linked row and use `connectors` to point to another row.",
		)
	}
	res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ANCHOR", bullets...)
	return res
}

func formatLinkedTimelineHints(idx *workbench.SearchIndex, linkedTimelineIDs []uint32) string {
	sorted := slices.Clone(linkedTimelineIDs)
	slices.Sort(sorted)
	hints := make([]string, 0, min(len(sorted), maxLinkedTimelineHints))
	for _, tid := range sorted {
		if len(hints) == maxLinkedTimelineHints {
			return fmt.Sprintf("%s (and %d more)", strings.Join(hints, ", "), len(sorted)-maxLinkedTimelineHints)
		}
		hints = append(hints, formatTimelineHint(idx, tid))
	}
	return strings.Join(hints, ", ")
}

func formatTimelineHint(idx *workbench.SearchIndex, timelineID uint32) string {
	idCode := md.Code(strconv.FormatUint(uint64(timelineID), 10))
	segments, ok := idx.TimelineSegments(timelineID)
	if !ok {
		return idCode
	}
	return fmt.Sprintf("%s (%s)", idCode, workbench.FormatTimelinePath(segments))
}

func resolveRevisionAnchor(
	ctx context.Context,
	wb *workbench.Workbench,
	params revisionAnchorParams,
) (resolvedAnchorPoint, *mcpsdk.CallToolResult, error) {
	if params.anchorTimelineID == 0 {
		res, _, _ := mdtemplate.ErrorResult(
			ctx,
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
			ctx,
			"INVALID_ANCHOR",
			fmt.Sprintf("Unsupported `%s.revisionEdge` `%s` (use `start` or `end`).", params.fieldPath, edge),
		)
		return resolvedAnchorPoint{}, res, nil
	}
	bounds, err := wb.ResolveRevisionBounds(params.anchorTimelineID, *params.anchor.RevisionIndex)
	if err != nil {
		if errRes, handled := revisionLookupErrorResult(ctx, err, params.inspectionID, params.anchorTimelineID); handled {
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
		principal:     bounds.Revision.Principal,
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

func checkViewportRange(ctx context.Context, anchorTime time.Time, applied workbench.AppliedFilter, rawFilter workbench.Filter, fieldPath string) *mcpsdk.CallToolResult {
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
			ctx,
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
		tid, errRes := parsePositiveID(ctx, rawID, fmt.Sprintf("%s.timelineIds[%d]", opts.fieldPath, i))
		if errRes != nil {
			return nil, errRes, nil
		}
		if idx.TimelineMap[tid] == nil {
			res, _, _ := timelineNotFoundResult(ctx, opts.inspectionID, tid)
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
		res, _, celErr := mdtemplate.CELErrorResult(ctx, opts.fieldPath+".timelineQuery", opts.query, err)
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

func revisionLookupErrorResult(ctx context.Context, err error, inspectionID string, timelineID uint32) (*mcpsdk.CallToolResult, bool) {
	switch {
	case errors.Is(err, workbench.ErrTimelineNotFound):
		res, _, _ := timelineNotFoundResult(ctx, inspectionID, timelineID)
		return res, true
	case errors.Is(err, workbench.ErrRevisionNotFound):
		res, _, _ := mdtemplate.ErrorResult(ctx, "REVISION_NOT_FOUND",
			fmt.Sprintf("Timeline %d has no matching revision: %s.", timelineID, err.Error()),
			"Use a revision index from `get_resource_revisions`.",
		)
		return res, true
	default:
		return nil, false
	}
}

func timelineNotFoundResult(ctx context.Context, inspectionID string, timelineID uint32) (*mcpsdk.CallToolResult, any, error) {
	return mdtemplate.ErrorResult(ctx, "TIMELINE_NOT_FOUND",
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
