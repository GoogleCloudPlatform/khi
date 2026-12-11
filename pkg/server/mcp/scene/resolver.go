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
	"unicode/utf8"

	"github.com/RoaringBitmap/roaring/v2"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const (
	maxSceneMarkers    = 12
	maxSceneSpans      = 6
	maxSceneExcerpts   = 6
	maxSceneConnectors = 8
	maxSceneCallouts   = 8
	maxAnnotationRunes = 120
	maxRoleLabelRunes  = 40
)

var (
	validConnectorStyles = []ConnectorStyle{ConnectorStyleCurve, ConnectorStyleStep, ConnectorStyleCaliper}
	validCalloutSides    = []CalloutPlacement{CalloutPlacementAuto, CalloutPlacementLeft, CalloutPlacementRight, CalloutPlacementAbove, CalloutPlacementBelow}
)

type sceneContext struct {
	wb           *workbench.Workbench
	idx          *workbench.SearchIndex
	inspectionID string
	spec         *Spec
	applied      workbench.AppliedFilter
	logMatcher   *workbench.LogQueryMatcher
	paletteReg   *paletteRegistry
	autoInclude  *roaring.Bitmap
	overlay      *Overlay
}

// Resolve validates and resolves all annotations in spec against wb and applied, returning the frontend overlay payload.
// Auto-assigned badges for markers and excerpt cards are back-filled on spec.Annotations.
func Resolve(
	ctx context.Context,
	wb *workbench.Workbench,
	inspectionID string,
	spec *Spec,
	applied workbench.AppliedFilter,
) (*Overlay, *mcpsdk.CallToolResult, error) {
	if spec == nil || spec.Annotations == nil || isAnnotationsEmpty(spec.Annotations) {
		return nil, nil, nil
	}
	rc, errRes, err := newSceneContext(ctx, wb, inspectionID, spec, applied)
	if err != nil || errRes != nil {
		return nil, errRes, err
	}
	if errRes, err := rc.resolveLayers(ctx); err != nil || errRes != nil {
		return nil, errRes, err
	}

	assignInheritedPaletteIDs(rc.overlay, rc.paletteReg)
	if !rc.autoInclude.IsEmpty() {
		rc.overlay.AutoIncludeTimelineIDs = rc.autoInclude.ToArray()
	}
	return rc.overlay, nil, nil
}

func newSceneContext(
	ctx context.Context,
	wb *workbench.Workbench,
	inspectionID string,
	spec *Spec,
	applied workbench.AppliedFilter,
) (*sceneContext, *mcpsdk.CallToolResult, error) {
	ann := spec.Annotations
	paletteReg, errRes := buildPaletteRegistry(ctx, ann.Palette)
	if errRes != nil {
		return nil, errRes, nil
	}
	if errRes := validateAnnotationCounts(ctx, ann); errRes != nil {
		return nil, errRes, nil
	}
	idx := wb.SearchIndex()
	if idx == nil {
		return nil, nil, fmt.Errorf("search index is not ready")
	}
	logMatcher, errRes, err := compileSceneLogQuery(ctx, idx, applied.LogQuery)
	if err != nil || errRes != nil {
		return nil, errRes, err
	}
	return &sceneContext{
		wb:           wb,
		idx:          idx,
		inspectionID: inspectionID,
		spec:         spec,
		applied:      applied,
		logMatcher:   logMatcher,
		paletteReg:   paletteReg,
		autoInclude:  roaring.NewBitmap(),
		overlay: &Overlay{
			DimUnlistedRows: ann.DimUnlistedRows != nil && *ann.DimUnlistedRows,
		},
	}, nil, nil
}

func (rc *sceneContext) resolveLayers(ctx context.Context) (*mcpsdk.CallToolResult, error) {
	pendingMarkers, errRes, err := rc.resolveMarkerAnchors(ctx)
	if err != nil || errRes != nil {
		return errRes, err
	}
	if errRes, err := rc.resolveSpans(ctx); err != nil || errRes != nil {
		return errRes, err
	}
	if errRes, err := rc.resolveRowHighlights(ctx); err != nil || errRes != nil {
		return errRes, err
	}
	if errRes, err := rc.resolveExcerpts(ctx, pendingMarkers); err != nil || errRes != nil {
		return errRes, err
	}
	finalizeMarkers(rc.spec.Annotations, pendingMarkers, rc.overlay)
	connectors, errRes, err := resolveAnnotationSlice(rc.spec.Annotations.Connectors, func(i int, c *ConnectorAnnotation) (ResolvedConnector, *mcpsdk.CallToolResult, error) {
		return rc.resolveConnector(ctx, i, c)
	})
	if err != nil || errRes != nil {
		return errRes, err
	}
	rc.overlay.Connectors = connectors
	callouts, errRes, err := resolveAnnotationSlice(rc.spec.Annotations.Callouts, func(i int, ca *CalloutAnnotation) (ResolvedCallout, *mcpsdk.CallToolResult, error) {
		return rc.resolveCallout(ctx, i, ca)
	})
	if err != nil || errRes != nil {
		return errRes, err
	}
	rc.overlay.Callouts = callouts
	return nil, nil
}

func (rc *sceneContext) resolveConnector(
	ctx context.Context,
	index int,
	c *ConnectorAnnotation,
) (ResolvedConnector, *mcpsdk.CallToolResult, error) {
	fieldPath := fmt.Sprintf("annotations.connectors[%d]", index)
	if errRes := validateOptionalAnnotationText(ctx, c.Label, fieldPath, "label", maxAnnotationRunes); errRes != nil {
		return ResolvedConnector{}, errRes, nil
	}
	style := c.Style
	if style == "" {
		style = ConnectorStyleCurve
	}
	if !slices.Contains(validConnectorStyles, style) {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("Unsupported `%s.style` `%s` (use `curve`, `step`, or `caliper`).", fieldPath, style))
		return ResolvedConnector{}, res, nil
	}
	paletteID, errRes := validateExplicitPaletteID(ctx, rc.paletteReg, fieldPath, c.PaletteID)
	if errRes != nil {
		return ResolvedConnector{}, errRes, nil
	}

	fromPt, errRes, err := rc.resolveAnchor(ctx, fieldPath+".from", c.From)
	if err != nil || errRes != nil {
		return ResolvedConnector{}, errRes, err
	}
	toPt, errRes, err := rc.resolveAnchor(ctx, fieldPath+".to", c.To)
	if err != nil || errRes != nil {
		return ResolvedConnector{}, errRes, err
	}
	addNonZeroTimelineID(rc.autoInclude, fromPt.timelineID)
	addNonZeroTimelineID(rc.autoInclude, toPt.timelineID)

	label := c.Label
	if label == "" {
		label = formatElapsedDelta(toPt.time.Sub(fromPt.time), style != ConnectorStyleCaliper)
	}
	return ResolvedConnector{
		ID:             fmt.Sprintf("connector-%d", index+1),
		Badge:          c.Badge,
		Label:          label,
		Style:          style,
		PaletteID:      paletteID,
		FromTimeMs:     fromPt.time.UnixMilli(),
		FromTimelineID: fromPt.timelineID,
		ToTimeMs:       toPt.time.UnixMilli(),
		ToTimelineID:   toPt.timelineID,
	}, nil, nil
}

func (rc *sceneContext) resolveCallout(
	ctx context.Context,
	index int,
	ca *CalloutAnnotation,
) (ResolvedCallout, *mcpsdk.CallToolResult, error) {
	fieldPath := fmt.Sprintf("annotations.callouts[%d]", index)
	if strings.TrimSpace(ca.Label) == "" {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("`%s.label` is required.", fieldPath))
		return ResolvedCallout{}, res, nil
	}
	if errRes := validateOptionalAnnotationText(ctx, ca.Label, fieldPath, "label", maxAnnotationRunes); errRes != nil {
		return ResolvedCallout{}, errRes, nil
	}
	placement := ca.Placement
	if placement == "" {
		placement = CalloutPlacementAuto
	}
	if !slices.Contains(validCalloutSides, placement) {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("Unsupported `%s.placement` `%s` (use `auto`, `left`, `right`, `above`, or `below`).", fieldPath, placement))
		return ResolvedCallout{}, res, nil
	}
	paletteID, errRes := validateExplicitPaletteID(ctx, rc.paletteReg, fieldPath, ca.PaletteID)
	if errRes != nil {
		return ResolvedCallout{}, errRes, nil
	}

	pt, errRes, err := rc.resolveAnchor(ctx, fieldPath+".anchor", ca.Anchor)
	if err != nil || errRes != nil {
		return ResolvedCallout{}, errRes, err
	}
	addNonZeroTimelineID(rc.autoInclude, pt.timelineID)

	return ResolvedCallout{
		ID:            fmt.Sprintf("callout-%d", index+1),
		Label:         ca.Label,
		Placement:     placement,
		Dashed:        ca.Dashed,
		PaletteID:     paletteID,
		TimeMs:        pt.time.UnixMilli(),
		TimelineID:    pt.timelineID,
		LogID:         pt.logID,
		RevisionIndex: pt.revisionIndex,
	}, nil, nil
}

func resolveAnnotationSlice[In, Out any](
	items []In,
	resolveOne func(index int, item *In) (Out, *mcpsdk.CallToolResult, error),
) ([]Out, *mcpsdk.CallToolResult, error) {
	if len(items) == 0 {
		return nil, nil, nil
	}
	out := make([]Out, 0, len(items))
	for i := range items {
		resolved, errRes, err := resolveOne(i, &items[i])
		if err != nil || errRes != nil {
			return nil, errRes, err
		}
		out = append(out, resolved)
	}
	return out, nil, nil
}

func addNonZeroTimelineID(dest *roaring.Bitmap, timelineID uint32) {
	if timelineID != 0 {
		dest.Add(timelineID)
	}
}

func (rc *sceneContext) resolveRowHighlights(ctx context.Context) (*mcpsdk.CallToolResult, error) {
	ann := rc.spec.Annotations
	for i := range ann.RowHighlights {
		rh := &ann.RowHighlights[i]
		fieldPath := fmt.Sprintf("annotations.rowHighlights[%d]", i)
		if rh.TimelineQuery == "" && len(rh.TimelineIDs) == 0 {
			res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("Specify at least one of `timelineQuery` or `timelineIds` in `%s`.", fieldPath))
			return res, nil
		}
		roleLabel := strings.TrimSpace(rh.RoleLabel)
		if errRes := validateOptionalAnnotationText(ctx, roleLabel, fieldPath, "roleLabel", maxRoleLabelRunes); errRes != nil {
			return errRes, nil
		}
		paletteID, errRes := validateExplicitPaletteID(ctx, rc.paletteReg, fieldPath, rh.PaletteID)
		if errRes != nil {
			return errRes, nil
		}

		includeSubtree := rh.IncludeSubtree == nil || *rh.IncludeSubtree
		timelineIDs, errRes, err := resolveScopedTimelineIDs(ctx, rc.wb, scopedTimelineOptions{
			inspectionID:           rc.inspectionID,
			fieldPath:              fieldPath,
			query:                  rh.TimelineQuery,
			timelineExclusionQuery: rc.spec.Filter.TimelineExclusionQuery,
			timelineIDs:            rh.TimelineIDs,
			includeSubtree:         includeSubtree,
		}, rc.autoInclude)
		if err != nil || errRes != nil {
			return errRes, err
		}

		rc.overlay.RowHighlights = append(rc.overlay.RowHighlights, ResolvedRowHighlight{
			ID:          fmt.Sprintf("row-highlight-%d", i+1),
			RoleLabel:   roleLabel,
			TimelineIDs: timelineIDs,
			PaletteID:   paletteID,
		})
	}
	return nil, nil
}

func compileSceneLogQuery(ctx context.Context, idx *workbench.SearchIndex, logQuery string) (*workbench.LogQueryMatcher, *mcpsdk.CallToolResult, error) {
	if strings.TrimSpace(logQuery) == "" {
		return nil, nil, nil
	}
	matcher, err := workbench.NewLogQueryMatcher(idx, logQuery)
	if err != nil {
		res, _, celErr := mdtemplate.CELErrorResult(ctx, "filter.logQuery", logQuery, err)
		return nil, res, celErr
	}
	return matcher, nil, nil
}

func validateOptionalAnnotationText(ctx context.Context, text, fieldPath, fieldName string, maxRunes int) *mcpsdk.CallToolResult {
	if utf8.RuneCountInString(text) > maxRunes {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("`%s.%s` exceeds maximum length of %d characters.", fieldPath, fieldName, maxRunes))
		return res
	}
	return nil
}

func validateAnnotationCounts(ctx context.Context, ann *Annotations) *mcpsdk.CallToolResult {
	if len(ann.Markers) > maxSceneMarkers {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("`annotations.markers` exceeds maximum of %d items (got %d).", maxSceneMarkers, len(ann.Markers)))
		return res
	}
	if len(ann.Spans) > maxSceneSpans {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("`annotations.spans` exceeds maximum of %d items (got %d).", maxSceneSpans, len(ann.Spans)))
		return res
	}
	if totalExcerpts := len(ann.DiffExcerpts) + len(ann.ManifestExcerpts) + len(ann.LogExcerpts); totalExcerpts > maxSceneExcerpts {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("Total `diffExcerpts` + `manifestExcerpts` + `logExcerpts` exceeds maximum of %d cards (got %d).", maxSceneExcerpts, totalExcerpts))
		return res
	}
	if len(ann.Connectors) > maxSceneConnectors {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("`annotations.connectors` exceeds maximum of %d items (got %d).", maxSceneConnectors, len(ann.Connectors)))
		return res
	}
	if len(ann.Callouts) > maxSceneCallouts {
		res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("`annotations.callouts` exceeds maximum of %d items (got %d).", maxSceneCallouts, len(ann.Callouts)))
		return res
	}
	return nil
}
