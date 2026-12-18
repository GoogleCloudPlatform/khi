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
	"slices"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

type pendingExcerpt struct {
	kind          ExcerptKind
	itemIndex     int
	fieldPath     string
	explicitBadge bool
	card          ResolvedExcerptCard
}

type resolvedLogMetadata struct {
	logTimestamp string
	insertID     string
	auditID      string
}

type pathExcerptFields struct {
	note            string
	paletteID       string
	rawTimelineID   string
	timelineIDField string
	paths           []string
	fieldPath       string
}

type validatedPathExcerpt struct {
	timelineID uint32
	paletteID  string
}

type validatedDiffExcerpt struct {
	timelineID uint32
	paletteID  string
	callouts   []DiffExcerptCallout
}

type validatedManifestExcerpt struct {
	timelineID uint32
	paletteID  string
	selector   workbench.RevisionSelector
	callouts   []ExcerptCallout
}

type validatedLogExcerpt struct {
	logID              uint32
	explicitTimelineID uint32
	paletteID          string
	callouts           []ExcerptCallout
}

type manifestPinParams struct {
	revTime     time.Time
	nextRevTime *time.Time
	applied     workbench.AppliedFilter
	rawFilter   workbench.Filter
	fieldPath   string
}

func (rc *sceneContext) resolveExcerpts(ctx context.Context, pendingMarkers []pendingMarker) (*mcpsdk.CallToolResult, error) {
	ann := rc.spec.Annotations
	var pending []pendingExcerpt

	for i, de := range ann.DiffExcerpts {
		item, errRes, err := rc.resolveDiffExcerpt(ctx, i, de)
		if err != nil || errRes != nil {
			return errRes, err
		}
		pending = append(pending, item)
	}
	for i, me := range ann.ManifestExcerpts {
		item, errRes, err := rc.resolveManifestExcerpt(ctx, i, me)
		if err != nil || errRes != nil {
			return errRes, err
		}
		pending = append(pending, item)
	}
	for i, le := range ann.LogExcerpts {
		item, errRes, err := rc.resolveLogExcerpt(ctx, i, le)
		if err != nil || errRes != nil {
			return errRes, err
		}
		pending = append(pending, item)
	}

	sortPendingExcerpts(pending)
	if errRes := validateAndSyncExcerptBadges(ctx, ann, pending, pendingMarkers, rc.overlay); errRes != nil {
		return errRes, nil
	}
	return nil, nil
}

func (rc *sceneContext) resolveDiffExcerpt(ctx context.Context, index int, de DiffExcerpt) (pendingExcerpt, *mcpsdk.CallToolResult, error) {
	fieldPath := fmt.Sprintf("annotations.diffExcerpts[%d]", index)
	validated, errRes := rc.validateDiffExcerpt(ctx, de, fieldPath)
	if errRes != nil {
		return pendingExcerpt{}, errRes, nil
	}

	sliced, err := SliceResourceDiff(rc.wb, validated.timelineID, de.Revision.RevisionIndex, DiffSliceOptions{
		Paths:    de.Paths,
		Callouts: validated.callouts,
	})
	if err != nil {
		if errRes, handled := sliceErrorResult(ctx, err, sliceErrorTarget{
			inspectionID: rc.inspectionID,
			timelineID:   validated.timelineID,
			fieldPath:    fieldPath,
		}); handled {
			return pendingExcerpt{}, errRes, nil
		}
		return pendingExcerpt{}, nil, fmt.Errorf("failed to slice resource diff for %s: %w", fieldPath, err)
	}
	if errRes := checkViewportRange(ctx, sliced.Revision.Time, rc.applied, rc.spec.Filter, fieldPath+".revision"); errRes != nil {
		return pendingExcerpt{}, errRes, nil
	}

	rc.autoInclude.Add(validated.timelineID)
	revIdx := de.Revision.RevisionIndex
	subtitle := fmt.Sprintf("+%d / -%d · %d diff lines", sliced.Slice.Changes.Added, sliced.Slice.Changes.Deleted, sliced.Slice.TotalDiffLines)
	logMeta := resolveLogMetadata(rc.wb, sliced.Revision.LogID, sliced.Revision.Time)
	return pendingExcerpt{
		kind:          ExcerptKindDiff,
		itemIndex:     index,
		fieldPath:     fieldPath,
		explicitBadge: de.Badge != "",
		card: ResolvedExcerptCard{
			Kind:          ExcerptKindDiff,
			Badge:         de.Badge,
			PaletteID:     validated.paletteID,
			TimeMs:        sliced.Revision.Time.UnixMilli(),
			TimeLabel:     formatShiftedClock(sliced.Revision.Time, rc.spec.TimezoneShiftHours),
			TimelineID:    validated.timelineID,
			ResourcePath:  compactResourcePath(sliced.Segments),
			Principal:     sliced.Revision.Principal,
			Title:         formatRevisionExcerptTitle(sliced.Revision.Verb, sliced.Revision.State),
			Subtitle:      subtitle,
			Lines:         sliced.Slice.Lines,
			Callouts:      sliced.Slice.Callouts,
			Note:          de.Note,
			LogTimestamp:  logMeta.logTimestamp,
			InsertID:      logMeta.insertID,
			AuditID:       logMeta.auditID,
			LogID:         sliced.Revision.LogID,
			RevisionIndex: &revIdx,
		},
	}, nil, nil
}

func (rc *sceneContext) validateDiffExcerpt(ctx context.Context, de DiffExcerpt, fieldPath string) (validatedDiffExcerpt, *mcpsdk.CallToolResult) {
	base, errRes := rc.validatePathExcerpt(ctx, pathExcerptFields{
		note:            de.Note,
		paletteID:       de.PaletteID,
		rawTimelineID:   de.Revision.TimelineID,
		timelineIDField: fieldPath + ".revision.timelineId",
		paths:           de.Paths,
		fieldPath:       fieldPath,
	})
	if errRes != nil {
		return validatedDiffExcerpt{}, errRes
	}
	callouts, errRes := rc.validateDiffCallouts(ctx, fieldPath, de.Callouts)
	if errRes != nil {
		return validatedDiffExcerpt{}, errRes
	}
	return validatedDiffExcerpt{
		timelineID: base.timelineID,
		paletteID:  base.paletteID,
		callouts:   callouts,
	}, nil
}

func (rc *sceneContext) validatePathExcerpt(ctx context.Context, in pathExcerptFields) (validatedPathExcerpt, *mcpsdk.CallToolResult) {
	if errRes := validateOptionalAnnotationText(ctx, in.note, in.fieldPath, "note", maxAnnotationRunes); errRes != nil {
		return validatedPathExcerpt{}, errRes
	}
	paletteID, errRes := validateExplicitPaletteID(ctx, rc.paletteReg, in.fieldPath, in.paletteID)
	if errRes != nil {
		return validatedPathExcerpt{}, errRes
	}
	timelineID, errRes := parseRequiredPositiveID(ctx, in.rawTimelineID, in.timelineIDField)
	if errRes != nil {
		return validatedPathExcerpt{}, errRes
	}
	if len(in.paths) == 0 {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("`%s.paths` is required and must contain at least one JSONPath selector.", in.fieldPath))
		return validatedPathExcerpt{}, res
	}
	return validatedPathExcerpt{
		timelineID: timelineID,
		paletteID:  paletteID,
	}, nil
}

func (rc *sceneContext) resolveManifestExcerpt(ctx context.Context, index int, me ManifestExcerpt) (pendingExcerpt, *mcpsdk.CallToolResult, error) {
	fieldPath := fmt.Sprintf("annotations.manifestExcerpts[%d]", index)
	validated, errRes := rc.validateManifestExcerpt(ctx, me, fieldPath)
	if errRes != nil {
		return pendingExcerpt{}, errRes, nil
	}

	sliced, err := SliceResourceManifest(rc.wb, validated.timelineID, validated.selector, ManifestSliceOptions{
		Paths:    me.Paths,
		Callouts: validated.callouts,
	})
	if err != nil {
		if errRes, handled := sliceErrorResult(ctx, err, sliceErrorTarget{
			inspectionID: rc.inspectionID,
			timelineID:   validated.timelineID,
			fieldPath:    fieldPath,
		}); handled {
			return pendingExcerpt{}, errRes, nil
		}
		return pendingExcerpt{}, nil, fmt.Errorf("failed to slice resource manifest for %s: %w", fieldPath, err)
	}

	pinTime, errRes := rc.resolveManifestPinTime(ctx, me, sliced, fieldPath)
	if errRes != nil {
		return pendingExcerpt{}, errRes, nil
	}

	rc.autoInclude.Add(validated.timelineID)
	revIdx := sliced.Revision.Index
	logMeta := resolveLogMetadata(rc.wb, sliced.Revision.LogID, sliced.Revision.Time)
	return pendingExcerpt{
		kind:          ExcerptKindManifest,
		itemIndex:     index,
		fieldPath:     fieldPath,
		explicitBadge: me.Badge != "",
		card: ResolvedExcerptCard{
			Kind:          ExcerptKindManifest,
			Badge:         me.Badge,
			PaletteID:     validated.paletteID,
			TimeMs:        pinTime.UnixMilli(),
			TimeLabel:     formatShiftedClock(pinTime, rc.spec.TimezoneShiftHours),
			TimelineID:    validated.timelineID,
			ResourcePath:  compactResourcePath(sliced.Segments),
			Principal:     sliced.Revision.Principal,
			Title:         formatManifestExcerptTitle(sliced.Revision.State),
			Subtitle:      formatLineCountSubtitle(sliced.Slice.TotalLines),
			Lines:         sliced.Slice.Lines,
			Callouts:      sliced.Slice.Callouts,
			Note:          me.Note,
			LogTimestamp:  logMeta.logTimestamp,
			InsertID:      logMeta.insertID,
			AuditID:       logMeta.auditID,
			LogID:         sliced.Revision.LogID,
			RevisionIndex: &revIdx,
		},
	}, nil, nil
}

func (rc *sceneContext) validateManifestExcerpt(ctx context.Context, me ManifestExcerpt, fieldPath string) (validatedManifestExcerpt, *mcpsdk.CallToolResult) {
	base, errRes := rc.validatePathExcerpt(ctx, pathExcerptFields{
		note:            me.Note,
		paletteID:       me.PaletteID,
		rawTimelineID:   me.TimelineID,
		timelineIDField: fieldPath + ".timelineId",
		paths:           me.Paths,
		fieldPath:       fieldPath,
	})
	if errRes != nil {
		return validatedManifestExcerpt{}, errRes
	}
	selector, errRes := rc.buildManifestSelector(ctx, base.timelineID, me, fieldPath)
	if errRes != nil {
		return validatedManifestExcerpt{}, errRes
	}
	callouts, errRes := rc.validateExcerptCallouts(ctx, fieldPath, me.Callouts)
	if errRes != nil {
		return validatedManifestExcerpt{}, errRes
	}
	return validatedManifestExcerpt{
		timelineID: base.timelineID,
		paletteID:  base.paletteID,
		selector:   selector,
		callouts:   callouts,
	}, nil
}

func (rc *sceneContext) buildManifestSelector(ctx context.Context, timelineID uint32, me ManifestExcerpt, fieldPath string) (workbench.RevisionSelector, *mcpsdk.CallToolResult) {
	hasRev := me.RevisionIndex != nil
	hasTime := me.Time != nil && !me.Time.IsZero()
	if (hasRev && me.Time != nil) || (!hasRev && !hasTime) {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("Specify exactly one of `revisionIndex` or `time` in `%s`.", fieldPath))
		return workbench.RevisionSelector{}, res
	}
	if !hasTime {
		return workbench.RevisionAtIndex(*me.RevisionIndex), nil
	}
	idx := rc.wb.SearchIndex()
	if idx.TimelineMap[timelineID] == nil {
		res, _, _ := timelineNotFoundResult(ctx, rc.inspectionID, timelineID)
		return workbench.RevisionSelector{}, res
	}
	queryTime := me.Time.UTC()
	if errRes := checkViewportRange(ctx, queryTime, rc.applied, rc.spec.Filter, fieldPath+".time"); errRes != nil {
		return workbench.RevisionSelector{}, errRes
	}
	return workbench.RevisionAtTime(queryTime), nil
}

func (rc *sceneContext) resolveManifestPinTime(
	ctx context.Context,
	me ManifestExcerpt,
	sliced *ResourceManifestSlice,
	fieldPath string,
) (time.Time, *mcpsdk.CallToolResult) {
	if me.Time != nil {
		return me.Time.UTC(), nil
	}
	return resolveManifestRevisionViewportPinTime(ctx, manifestPinParams{
		revTime:     sliced.Revision.Time,
		nextRevTime: sliced.NextRevisionTime,
		applied:     rc.applied,
		rawFilter:   rc.spec.Filter,
		fieldPath:   fieldPath + ".revisionIndex",
	})
}

func (rc *sceneContext) resolveLogExcerpt(ctx context.Context, index int, le LogExcerpt) (pendingExcerpt, *mcpsdk.CallToolResult, error) {
	fieldPath := fmt.Sprintf("annotations.logExcerpts[%d]", index)
	validated, errRes := rc.validateLogExcerpt(ctx, le, fieldPath)
	if errRes != nil {
		return pendingExcerpt{}, errRes, nil
	}

	sliced, err := SliceLogDetail(rc.wb, validated.logID, LogSliceOptions{
		Windows:  le.Windows,
		Callouts: validated.callouts,
	})
	if err != nil {
		if errRes, handled := sliceErrorResult(ctx, err, sliceErrorTarget{
			inspectionID: rc.inspectionID,
			logID:        validated.logID,
			fieldPath:    fieldPath,
		}); handled {
			return pendingExcerpt{}, errRes, nil
		}
		return pendingExcerpt{}, nil, fmt.Errorf("failed to slice log detail for %s: %w", fieldPath, err)
	}
	if errRes := checkViewportRange(ctx, sliced.Time, rc.applied, rc.spec.Filter, fieldPath+".logId"); errRes != nil {
		return pendingExcerpt{}, errRes, nil
	}

	tid, errRes := rc.resolveTimelineForLog(ctx, fieldPath, validated.logID, validated.explicitTimelineID)
	if errRes != nil {
		return pendingExcerpt{}, errRes, nil
	}
	if errRes, err := rc.checkLogQueryMatch(ctx, fieldPath+".logId", validated.logID); err != nil || errRes != nil {
		return pendingExcerpt{}, errRes, err
	}

	segments := rc.includeTimelineSegments(tid)
	logMeta := resolveLogMetadata(rc.wb, validated.logID, sliced.Time)
	return pendingExcerpt{
		kind:          ExcerptKindLog,
		itemIndex:     index,
		fieldPath:     fieldPath,
		explicitBadge: le.Badge != "",
		card: ResolvedExcerptCard{
			Kind:         ExcerptKindLog,
			Badge:        le.Badge,
			PaletteID:    validated.paletteID,
			TimeMs:       sliced.Time.UnixMilli(),
			TimeLabel:    formatShiftedClock(sliced.Time, rc.spec.TimezoneShiftHours),
			TimelineID:   tid,
			ResourcePath: compactResourcePath(segments),
			Title:        formatLogExcerptTitle(sliced.LogType, sliced.Severity),
			Subtitle:     formatLineCountSubtitle(sliced.Slice.TotalLines),
			Lines:        sliced.Slice.Lines,
			Callouts:     sliced.Slice.Callouts,
			Note:         le.Note,
			LogTimestamp: logMeta.logTimestamp,
			InsertID:     logMeta.insertID,
			AuditID:      logMeta.auditID,
			LogID:        validated.logID,
		},
	}, nil, nil
}

func (rc *sceneContext) validateLogExcerpt(ctx context.Context, le LogExcerpt, fieldPath string) (validatedLogExcerpt, *mcpsdk.CallToolResult) {
	if errRes := validateOptionalAnnotationText(ctx, le.Note, fieldPath, "note", maxAnnotationRunes); errRes != nil {
		return validatedLogExcerpt{}, errRes
	}
	paletteID, errRes := validateExplicitPaletteID(ctx, rc.paletteReg, fieldPath, le.PaletteID)
	if errRes != nil {
		return validatedLogExcerpt{}, errRes
	}
	logID, errRes := parseRequiredPositiveID(ctx, le.LogID, fieldPath+".logId")
	if errRes != nil {
		return validatedLogExcerpt{}, errRes
	}
	explicitTimelineID, errRes := parseOptionalPositiveID(ctx, le.TimelineID, fieldPath+".timelineId")
	if errRes != nil {
		return validatedLogExcerpt{}, errRes
	}
	callouts, errRes := rc.validateExcerptCallouts(ctx, fieldPath, le.Callouts)
	if errRes != nil {
		return validatedLogExcerpt{}, errRes
	}
	return validatedLogExcerpt{
		logID:              logID,
		explicitTimelineID: explicitTimelineID,
		paletteID:          paletteID,
		callouts:           callouts,
	}, nil
}

func (rc *sceneContext) validateDiffCallouts(ctx context.Context, fieldPath string, callouts []DiffExcerptCallout) ([]DiffExcerptCallout, *mcpsdk.CallToolResult) {
	if len(callouts) == 0 {
		return nil, nil
	}
	out := slices.Clone(callouts)
	for i := range out {
		pid, errRes := rc.validateCalloutMetadata(ctx, fmt.Sprintf("%s.callouts[%d]", fieldPath, i), out[i].Label, out[i].PaletteID)
		if errRes != nil {
			return nil, errRes
		}
		out[i].PaletteID = pid
	}
	return out, nil
}

func (rc *sceneContext) validateExcerptCallouts(ctx context.Context, fieldPath string, callouts []ExcerptCallout) ([]ExcerptCallout, *mcpsdk.CallToolResult) {
	if len(callouts) == 0 {
		return nil, nil
	}
	out := slices.Clone(callouts)
	for i := range out {
		pid, errRes := rc.validateCalloutMetadata(ctx, fmt.Sprintf("%s.callouts[%d]", fieldPath, i), out[i].Label, out[i].PaletteID)
		if errRes != nil {
			return nil, errRes
		}
		out[i].PaletteID = pid
	}
	return out, nil
}

func (rc *sceneContext) includeTimelineSegments(tid uint32) []workbench.TimelineSegment {
	if tid == 0 {
		return nil
	}
	rc.autoInclude.Add(tid)
	segments, _ := rc.idx.TimelineSegments(tid)
	return segments
}

func (rc *sceneContext) validateCalloutMetadata(ctx context.Context, calloutFieldPath, label, paletteID string) (string, *mcpsdk.CallToolResult) {
	if errRes := validateOptionalAnnotationText(ctx, label, calloutFieldPath, "label", maxAnnotationRunes); errRes != nil {
		return "", errRes
	}
	return validateExplicitPaletteID(ctx, rc.paletteReg, calloutFieldPath, paletteID)
}

func resolveManifestRevisionViewportPinTime(ctx context.Context, params manifestPinParams) (time.Time, *mcpsdk.CallToolResult) {
	if params.revTime.IsZero() {
		return params.revTime, nil
	}
	minBound, maxBound := excerptViewportBounds(params.applied, params.rawFilter)
	if !maxBound.IsZero() && params.revTime.After(maxBound) {
		return time.Time{}, checkViewportRange(ctx, params.revTime, params.applied, params.rawFilter, params.fieldPath)
	}
	if !minBound.IsZero() && params.revTime.Before(minBound) && params.nextRevTime != nil && !params.nextRevTime.After(minBound) {
		return time.Time{}, checkViewportRange(ctx, params.revTime, params.applied, params.rawFilter, params.fieldPath)
	}

	pinTime := params.revTime
	if !params.applied.StartTime.IsZero() && pinTime.Before(params.applied.StartTime) {
		pinTime = params.applied.StartTime
	}
	return pinTime, nil
}

func excerptViewportBounds(applied workbench.AppliedFilter, rawFilter workbench.Filter) (time.Time, time.Time) {
	minBound := applied.StartTime
	if !minBound.IsZero() && rawFilter.StartTime == nil {
		minBound = minBound.Add(-defaultHeaderSlack)
	}
	maxBound := applied.EndTime
	if !maxBound.IsZero() && rawFilter.EndTime == nil {
		maxBound = maxBound.Add(defaultHeaderSlack)
	}
	return minBound, maxBound
}

func compactResourcePath(segments []workbench.TimelineSegment) string {
	if len(segments) == 0 {
		return ""
	}
	var kindName, nsName, resName string
	for _, seg := range segments {
		switch strings.ToLower(seg.Type) {
		case "kind":
			kindName = seg.Name
		case "namespace":
			nsName = seg.Name
		case "resource":
			resName = seg.Name
		}
	}
	last := segments[len(segments)-1]
	if strings.EqualFold(last.Type, "resource") && kindName != "" {
		if nsName != "" && nsName != "cluster-scope" {
			return fmt.Sprintf("%s · %s/%s", kindName, nsName, last.Name)
		}
		return fmt.Sprintf("%s · %s", kindName, last.Name)
	}
	if resName != "" && resName != last.Name {
		return fmt.Sprintf("%s/%s · %s", resName, last.Name, last.Type)
	}
	if len(segments) == 1 {
		return fmt.Sprintf("%s / %s", last.Type, last.Name)
	}
	prev := segments[len(segments)-2]
	return fmt.Sprintf("%s/%s · %s", prev.Name, last.Name, last.Type)
}

func formatRevisionExcerptTitle(verb, state string) string {
	v := strings.TrimSpace(verb)
	s := strings.TrimSpace(state)
	switch {
	case v != "" && s != "":
		return fmt.Sprintf("%s · %s", v, s)
	case v != "":
		return v
	case s != "":
		return s
	default:
		return "Resource diff"
	}
}

func formatManifestExcerptTitle(state string) string {
	s := strings.TrimSpace(state)
	if s != "" {
		return fmt.Sprintf("Manifest · %s", s)
	}
	return "Manifest"
}

func formatLogExcerptTitle(logType string, severity *khifilev6.Severity) string {
	label := severity.GetLabel()
	if label == "" {
		label = "INFO"
	}
	return fmt.Sprintf("%s · %s", defaultString(logType, "log"), label)
}

func formatLineCountSubtitle(totalLines int) string {
	if totalLines == 1 {
		return "1 line"
	}
	return fmt.Sprintf("%d lines", totalLines)
}

func defaultString(val, fallback string) string {
	if strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}

func resolveLogMetadata(wb *workbench.Workbench, logID uint32, fallbackTime time.Time) resolvedLogMetadata {
	var out resolvedLogMetadata
	if !fallbackTime.IsZero() {
		out.logTimestamp = fallbackTime.UTC().Format(time.RFC3339Nano)
	}
	if meta, found := wb.GetLogQueryMetadata(logID); found {
		out.insertID = meta.InsertID
		out.auditID = meta.AuditID
		if !meta.Time.IsZero() {
			out.logTimestamp = meta.Time.UTC().Format(time.RFC3339Nano)
		}
	}
	return out
}
