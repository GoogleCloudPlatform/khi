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
	"slices"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const (
	// AnnotationLayerAll clears all annotation layers on a parent scene.
	AnnotationLayerAll AnnotationLayer = "all"
	// AnnotationLayerPalette clears the named palette entries on a parent scene.
	AnnotationLayerPalette AnnotationLayer = "palette"
	// AnnotationLayerMarkers clears vertical marker annotations on a parent scene.
	AnnotationLayerMarkers AnnotationLayer = "markers"
	// AnnotationLayerSpans clears time-range span annotations on a parent scene.
	AnnotationLayerSpans AnnotationLayer = "spans"
	// AnnotationLayerRowHighlights clears row highlight annotations on a parent scene.
	AnnotationLayerRowHighlights AnnotationLayer = "rowHighlights"
	// AnnotationLayerDiffExcerpts clears resource diff excerpt cards on a parent scene.
	AnnotationLayerDiffExcerpts AnnotationLayer = "diffExcerpts"
	// AnnotationLayerManifestExcerpts clears resource manifest excerpt cards on a parent scene.
	AnnotationLayerManifestExcerpts AnnotationLayer = "manifestExcerpts"
	// AnnotationLayerLogExcerpts clears structured log excerpt cards on a parent scene.
	AnnotationLayerLogExcerpts AnnotationLayer = "logExcerpts"
	// AnnotationLayerConnectors clears connector annotations on a parent scene.
	AnnotationLayerConnectors AnnotationLayer = "connectors"
	// AnnotationLayerCallouts clears inline callout annotations on a parent scene.
	AnnotationLayerCallouts AnnotationLayer = "callouts"
)

const (
	// MarkerStylePin renders a solid stem anchored to a target row circle.
	MarkerStylePin MarkerStyle = "pin"
	// MarkerStyleReference renders a dash-dot full-height external reference line.
	MarkerStyleReference MarkerStyle = "reference"
)

const (
	// SpanPatternSolid renders a solid translucent fill band.
	SpanPatternSolid SpanPattern = "solid"
	// SpanPatternHatched renders diagonal stripes with a dashed border for missing logs.
	SpanPatternHatched SpanPattern = "hatched"
	// SpanPatternOutline renders an unfilled border box.
	SpanPatternOutline SpanPattern = "outline"
)

const (
	// SpanLabelPlacementAuto places the label chip above compact row-scoped spans and inside tall or full-height spans.
	SpanLabelPlacementAuto SpanLabelPlacement = "auto"
	// SpanLabelPlacementAbove places the label chip directly above the top border of the span box.
	SpanLabelPlacementAbove SpanLabelPlacement = "above"
	// SpanLabelPlacementInside places the label chip inside the top edge of the span box.
	SpanLabelPlacementInside SpanLabelPlacement = "inside"
)

const (
	// ConnectorStyleCurve renders a directed causal Bezier curve arrow.
	ConnectorStyleCurve ConnectorStyle = "curve"
	// ConnectorStyleStep renders a directed orthogonal elbow arrow.
	ConnectorStyleStep ConnectorStyle = "step"
	// ConnectorStyleCaliper renders a horizontal duration caliper line.
	ConnectorStyleCaliper ConnectorStyle = "caliper"
)

const (
	// CalloutPlacementAuto automatically selects a collision-free side around the anchor.
	CalloutPlacementAuto CalloutPlacement = "auto"
	// CalloutPlacementLeft places the callout card to the left of the anchor.
	CalloutPlacementLeft CalloutPlacement = "left"
	// CalloutPlacementRight places the callout card to the right of the anchor.
	CalloutPlacementRight CalloutPlacement = "right"
	// CalloutPlacementAbove places the callout card above the anchor.
	CalloutPlacementAbove CalloutPlacement = "above"
	// CalloutPlacementBelow places the callout card below the anchor.
	CalloutPlacementBelow CalloutPlacement = "below"
)

const (
	// RevisionEdgeStart selects the revision's ChangedTime.
	RevisionEdgeStart RevisionEdge = "start"
	// RevisionEdgeEnd selects the next revision's ChangedTime.
	RevisionEdgeEnd RevisionEdge = "end"
)

const (
	// ExcerptKindDiff identifies a resource manifest diff excerpt card.
	ExcerptKindDiff ExcerptKind = "diff"
	// ExcerptKindManifest identifies a static or point-in-time resource manifest excerpt card.
	ExcerptKindManifest ExcerptKind = "manifest"
	// ExcerptKindLog identifies a structured log excerpt card.
	ExcerptKindLog ExcerptKind = "log"
)

const (
	// ExcerptLineKindContext represents an unchanged context line in a unified diff or structured log.
	ExcerptLineKindContext ExcerptLineKind = "context"
	// ExcerptLineKindAdded represents an added line in a unified diff.
	ExcerptLineKindAdded ExcerptLineKind = "added"
	// ExcerptLineKindDeleted represents a deleted line in a unified diff.
	ExcerptLineKindDeleted ExcerptLineKind = "deleted"
	// ExcerptLineKindSummary represents a parser-distilled single-line log summary.
	ExcerptLineKindSummary ExcerptLineKind = "summary"
	// ExcerptLineKindOmitted represents a folded gap of omitted lines.
	ExcerptLineKindOmitted ExcerptLineKind = "omitted"
)

const (
	// ExcerptCalloutSideAdded restricts a diff excerpt callout to added lines.
	ExcerptCalloutSideAdded ExcerptCalloutSide = "added"
	// ExcerptCalloutSideDeleted restricts a diff excerpt callout to deleted lines.
	ExcerptCalloutSideDeleted ExcerptCalloutSide = "deleted"
	// ExcerptCalloutSideContext restricts a diff excerpt callout to unchanged context lines.
	ExcerptCalloutSideContext ExcerptCalloutSide = "context"
)

// AnnotationLayer identifies a named overlay layer in Annotations.ClearLayers.
type AnnotationLayer string

// MarkerStyle defines the visual style of a vertical marker annotation.
type MarkerStyle string

// SpanPattern defines the fill pattern of a time-range span annotation.
type SpanPattern string

// SpanLabelPlacement defines where a time-range span's header chip is positioned relative to its bounding box.
type SpanLabelPlacement string

// ConnectorStyle defines the routing geometry of a connector annotation.
type ConnectorStyle string

// CalloutPlacement defines the preferred side of an inline callout card relative to its anchor.
type CalloutPlacement string

// RevisionEdge selects either the start or end timestamp of a resource revision interval.
type RevisionEdge string

// ExcerptKind classifies an evidence deck card as a resource diff, resource manifest, or structured log excerpt.
type ExcerptKind string

// ExcerptLineKind classifies a rendered row inside a diff, manifest, or log excerpt card.
type ExcerptLineKind string

// ExcerptCalloutSide restricts a diff excerpt callout to a specific diff line kind.
type ExcerptCalloutSide string

// PaletteEntry binds a reusable semantic role identifier to a curated preset name or #RRGGBB hex color.
type PaletteEntry struct {
	// ID is the semantic role identifier referenced by annotations via PaletteID.
	ID string `json:"id" jsonschema:"Palette entry identifier referenced via paletteId on annotations (e.g. 'trigger', 'victim', 'impact', 'recovery')."`
	// Color is a preset color name or a 6-digit #RRGGBB hex string.
	Color string `json:"color" jsonschema:"Preset color name ('blue', 'amber', 'red', 'green', 'purple', 'teal', 'indigo', 'pink', 'brown', 'slate') or 6-digit hex '#RRGGBB'."`
}

// Annotations groups declarative visual overlays and patch directives for a rendered timeline scene.
type Annotations struct {
	// ClearLayers lists annotation layers to clear from the parent scene before applying additions.
	ClearLayers []AnnotationLayer `json:"clearLayers,omitempty" jsonschema:"Optional layer names to clear from parentSceneId before adding items: 'palette', 'markers', 'spans', 'rowHighlights', 'diffExcerpts', 'manifestExcerpts', 'logExcerpts', 'connectors', 'callouts', or 'all'."`
	// RemoveIDs lists badges, labels, or palette entry IDs to remove from the parent scene.
	RemoveIDs []string `json:"removeIds,omitempty" jsonschema:"Optional badges, labels, or palette entry IDs (e.g. 'E2', 'ALERT', 'trigger') to remove from parentSceneId."`
	// Palette defines named colors shared across annotations and evidence deck cards.
	Palette []PaletteEntry `json:"palette,omitempty" jsonschema:"Named color definitions shared across markers, spans, rowHighlights, connectors, callouts, and evidence deck cards via paletteId (max 16)."`
	// Markers defines vertical indicator lines and top-band callout pills.
	Markers []MarkerAnnotation `json:"markers,omitempty" jsonschema:"Vertical indicator lines with auto-staggered callout pills in the top annotation band (max 12)."`
	// Spans defines full-height or row-scoped time-range bands.
	Spans []SpanAnnotation `json:"spans,omitempty" jsonschema:"Time-range bands across the full chart or scoped via timelineQuery/timelineIds, including hatched missing-log gaps (max 6)."`
	// RowHighlights defines focal resource subtree highlights and left-gutter role badges.
	RowHighlights []RowHighlight `json:"rowHighlights,omitempty" jsonschema:"Highlights focal resource subtrees via timelineQuery or timelineIds with left-gutter role badges."`
	// DimUnlistedRows dims background rows outside RowHighlights when true.
	DimUnlistedRows *bool `json:"dimUnlistedRows,omitempty" jsonschema:"Softly dims background rows outside rowHighlights when true."`
	// DiffExcerpts defines resource YAML diff cards in the bottom evidence deck.
	DiffExcerpts []DiffExcerpt `json:"diffExcerpts,omitempty" jsonschema:"Resource YAML diff cards anchored to a revision and rendered in the bottom evidence deck."`
	// ManifestExcerpts defines static or point-in-time resource YAML manifest cards in the bottom evidence deck.
	ManifestExcerpts []ManifestExcerpt `json:"manifestExcerpts,omitempty" jsonschema:"Resource YAML manifest cards anchored to a revisionIndex or point-in-time timestamp and rendered in the bottom evidence deck."`
	// LogExcerpts defines structured log excerpt cards in the bottom evidence deck.
	LogExcerpts []LogExcerpt `json:"logExcerpts,omitempty" jsonschema:"Structured log excerpt cards anchored to a logId and rendered in the bottom evidence deck."`
	// Connectors defines directed causal arrows or duration calipers between two anchors.
	Connectors []ConnectorAnnotation `json:"connectors,omitempty" jsonschema:"Directed causal arrows across rows or horizontal delta-time calipers between two anchors (max 8)."`
	// Callouts defines compact inline callout cards pinned to row events or revisions.
	Callouts []CalloutAnnotation `json:"callouts,omitempty" jsonschema:"Compact 1-line inline callout cards pinned to a row event or revision (max 8)."`
}

// SliceWindow specifies a JSONPath subtree selector, a literal substring query, or both within a structured log.
type SliceWindow struct {
	// Path is an optional JSONPath selector within the structured log YAML.
	Path string `json:"path,omitempty" jsonschema:"Optional JSONPath selector within the structured log YAML (e.g. '$.protoPayload.status', '$.protoPayload.authenticationInfo.principalEmail'). Specify path, query, or both (when both are set, query searches within the lines selected by path)."`
	// Query is an optional case-sensitive literal substring to match within the log YAML or selected path.
	Query string `json:"query,omitempty" jsonschema:"Optional case-sensitive literal substring to match within the line-expanded log YAML (or within path when path is also set), e.g. for stacktraces inside multiline textPayload."`
	// BeforeLines is the number of context lines retained before each query match.
	BeforeLines int `json:"beforeLines,omitempty" jsonschema:"Number of context lines to retain before each query match (0..5). Applies when query is set."`
	// AfterLines is the number of context lines retained after each query match.
	AfterLines int `json:"afterLines,omitempty" jsonschema:"Number of context lines to retain after each query match (0..5). Applies when query is set."`
}

// RevisionRef identifies a resource revision transition by timeline ID and 0-based revision index.
type RevisionRef struct {
	// TimelineID is the target resource timeline ID string.
	TimelineID string `json:"timelineId" jsonschema:"Target resource timeline ID string from search_timelines (e.g. '42')."`
	// RevisionIndex is the 0-based revision index on the timeline.
	RevisionIndex int `json:"revisionIndex" jsonschema:"0-based revision index from get_resource_revisions."`
}

// ExcerptCallout highlights a span inside a manifest or log excerpt card with an optional inline annotation label.
type ExcerptCallout struct {
	// Path is an optional JSONPath selector scoping the callout within rendered YAML lines.
	Path string `json:"path,omitempty" jsonschema:"Optional JSONPath selector scoping the callout within rendered YAML lines. Specify path, text, or both (when text is omitted, underlines the matched node line)."`
	// Text is an optional case-sensitive literal substring to underline within rendered lines or the matched path.
	Text string `json:"text,omitempty" jsonschema:"Optional case-sensitive literal substring to underline within rendered lines (or within path when both are set)."`
	// Occurrence selects the 1-based match when multiple spans match; 0 leaves it unset and fails on ambiguity.
	Occurrence int `json:"occurrence,omitempty" jsonschema:"Optional 1-based match index when a selector matches more than once. Omit to require a unique match."`
	// Label is an optional concise annotation rendered beneath the underlined span.
	Label string `json:"label,omitempty" jsonschema:"Optional concise annotation rendered beneath the underlined span (max 120 chars). Omit for underline-only emphasis."`
	// PaletteID references a named entry in Annotations.Palette, inheriting the parent excerpt card palette when omitted.
	PaletteID string `json:"paletteId,omitempty" jsonschema:"Optional palette entry ID from annotations.palette. Inherits the parent excerpt card color when omitted."`
}

// DiffExcerptCallout highlights a span inside a diff excerpt card with an optional side filter and inline annotation label.
type DiffExcerptCallout struct {
	// Path is an optional JSONPath selector scoping the callout within rendered diff YAML lines.
	Path string `json:"path,omitempty" jsonschema:"Optional JSONPath selector scoping the callout within rendered diff YAML lines. Specify path, text, or both (when text is omitted, underlines the matched node line)."`
	// Text is an optional case-sensitive literal substring to underline within rendered diff lines or the matched path.
	Text string `json:"text,omitempty" jsonschema:"Optional case-sensitive literal substring to underline within rendered diff lines (or within path when both are set)."`
	// Side optionally restricts matching to added, deleted, or context diff lines.
	Side ExcerptCalloutSide `json:"side,omitempty" jsonschema:"Optional diff line filter: 'added', 'deleted', or 'context'. Omit to search across all rendered diff lines."`
	// Occurrence selects the 1-based match when multiple spans match; 0 leaves it unset and fails on ambiguity.
	Occurrence int `json:"occurrence,omitempty" jsonschema:"Optional 1-based match index when a selector matches more than once. Omit to require a unique match."`
	// Label is an optional concise annotation rendered beneath the underlined span.
	Label string `json:"label,omitempty" jsonschema:"Optional concise annotation rendered beneath the underlined span (max 120 chars). Omit for underline-only emphasis."`
	// PaletteID references a named entry in Annotations.Palette, inheriting the parent excerpt card palette when omitted.
	PaletteID string `json:"paletteId,omitempty" jsonschema:"Optional palette entry ID from annotations.palette. Inherits the parent excerpt card color when omitted."`
}

// DiffExcerpt slices JSONPath-selected fields (changed or unchanged) from a resource revision transition into a bottom deck card.
type DiffExcerpt struct {
	// Revision identifies the target resource timeline and revision index.
	Revision RevisionRef `json:"revision" jsonschema:"Target resource timelineId and 0-based revisionIndex from get_resource_revisions."`
	// Badge is an optional short pin badge, defaulting to sequential E1..En labels.
	Badge string `json:"badge,omitempty" jsonschema:"Optional short pin badge such as 'E1'. Defaults to 'E1'..'En' ordered by timestamp."`
	// Paths specifies required non-empty JSONPath selectors evaluated against both old and new revisions.
	Paths []string `json:"paths" jsonschema:"Required non-empty JSONPath selectors (e.g. '$.spec.metrics[0].resource.target', '$.status.conditions[?(@.type==\"Ready\")]') evaluated against both old and new managedFields-stripped revisions. Ancestor YAML keys and filter-predicate lines are automatically included for context alongside changed (-/+) and unchanged fields."`
	// Callouts defines optional inline underline-and-annotation callouts targeting rendered diff lines.
	Callouts []DiffExcerptCallout `json:"callouts,omitempty" jsonschema:"Optional inline underline-and-annotation callouts targeting spans inside the rendered diff lines."`
	// Note is an optional one-line summary rendered in the card footer.
	Note string `json:"note,omitempty" jsonschema:"Optional 1-line human summary rendered in the card footer, visually separated from verbatim diff lines (max 120 chars)."`
	// PaletteID references a named entry in Annotations.Palette.
	PaletteID string `json:"paletteId,omitempty" jsonschema:"Optional palette entry ID from annotations.palette. Inherits automatically from a co-anchored item or enclosing rowHighlight when omitted."`
}

// ManifestExcerpt slices JSONPath-selected fields from a static or point-in-time resource manifest into a bottom deck card.
type ManifestExcerpt struct {
	// TimelineID is the target resource timeline ID string.
	TimelineID string `json:"timelineId" jsonschema:"Target resource timeline ID string from search_timelines (e.g. '42')."`
	// RevisionIndex selects the 0-based revision index on TimelineID.
	RevisionIndex *int `json:"revisionIndex,omitempty" jsonschema:"0-based revision index from get_resource_revisions. Specify either revisionIndex or time (never both)."`
	// Time selects the effective revision at a point-in-time RFC3339 timestamp.
	Time *time.Time `json:"time,omitempty" jsonschema:"Point-in-time timestamp in RFC3339 format selecting the effective revision at that moment. Specify either revisionIndex or time (never both). Prefer revisionIndex for revision transitions and use time only when illustrating a steady-state manifest."`
	// Badge is an optional short pin badge, defaulting to sequential E1..En labels.
	Badge string `json:"badge,omitempty" jsonschema:"Optional short pin badge such as 'E1'. Defaults to 'E1'..'En' ordered by timestamp."`
	// Paths specifies required non-empty JSONPath selectors within the resource YAML manifest.
	Paths []string `json:"paths" jsonschema:"Required non-empty JSONPath selectors (e.g. '$.spec.metrics[0].resource.target', '$.status.currentMetrics[0].resource.current') within the managedFields-stripped resource YAML manifest. Ancestor YAML keys and filter-predicate lines are automatically included for context, with disjoint matches joined by 'N lines omitted' bands."`
	// Callouts defines optional inline underline-and-annotation callouts targeting rendered manifest lines.
	Callouts []ExcerptCallout `json:"callouts,omitempty" jsonschema:"Optional inline underline-and-annotation callouts targeting spans inside the rendered manifest lines."`
	// Note is an optional one-line summary rendered in the card footer.
	Note string `json:"note,omitempty" jsonschema:"Optional 1-line human summary rendered in the card footer, visually separated from verbatim manifest lines (max 120 chars)."`
	// PaletteID references a named entry in Annotations.Palette.
	PaletteID string `json:"paletteId,omitempty" jsonschema:"Optional palette entry ID from annotations.palette. Inherits automatically from a co-anchored item or enclosing rowHighlight when omitted."`
}

// LogExcerpt slices structured YAML or multiline payload lines from a log entry into a bottom deck card.
type LogExcerpt struct {
	// LogID is the target log ID string.
	LogID string `json:"logId" jsonschema:"Target log ID string from get_timeline_logs or search_logs (e.g. '1089')."`
	// TimelineID optionally selects the associated timeline ID string when a log is linked to multiple timelines.
	TimelineID string `json:"timelineId,omitempty" jsonschema:"Optional timeline ID string linked to logId when a single log entry is linked to multiple timelines. Must be one of the log's linked timelines; omit to auto-select the most specific linked row."`
	// Badge is an optional short pin badge, defaulting to sequential E1..En labels.
	Badge string `json:"badge,omitempty" jsonschema:"Optional short pin badge such as 'E2'. Defaults to 'E1'..'En' ordered by timestamp."`
	// Windows specifies optional JSONPath and/or substring search windows across structured log YAML.
	Windows []SliceWindow `json:"windows,omitempty" jsonschema:"Optional JSONPath and/or substring search windows across structured log YAML. The parser-distilled Summary is always included."`
	// Callouts defines optional inline underline-and-annotation callouts targeting rendered log lines.
	Callouts []ExcerptCallout `json:"callouts,omitempty" jsonschema:"Optional inline underline-and-annotation callouts targeting spans inside the rendered log lines."`
	// Note is an optional one-line summary rendered in the card footer.
	Note string `json:"note,omitempty" jsonschema:"Optional 1-line human summary rendered in the card footer, visually separated from verbatim log lines (max 120 chars)."`
	// PaletteID references a named entry in Annotations.Palette.
	PaletteID string `json:"paletteId,omitempty" jsonschema:"Optional palette entry ID from annotations.palette. Inherits automatically from a co-anchored item or enclosing rowHighlight when omitted."`
}

// MarkerAnnotation defines a vertical event pin or global reference line.
type MarkerAnnotation struct {
	// Anchor pins the marker to a log event, resource revision, or fallback timestamp.
	Anchor Anchor `json:"anchor" jsonschema:"Target timeline event (timelineId + logId), revision (timelineId + revisionIndex), or fallback RFC3339 time."`
	// Label is the concise callout text shown in the top annotation band.
	Label string `json:"label" jsonschema:"Concise callout text shown in the top annotation band (max 120 chars)."`
	// Badge is an optional short badge text, defaulting to a 1-based sequence number.
	Badge string `json:"badge,omitempty" jsonschema:"Short badge text such as '1', '2', 'ALERT', or 'TICKET'. Defaults to 1-based index."`
	// Style selects between a row-anchored pin and a full-height reference line.
	Style MarkerStyle `json:"style,omitempty" jsonschema:"'pin' (default: solid stem to target row circle; use with logId or revisionIndex) or 'reference' (dash-dot full-height line without timelineId for external or inferred timestamps)."`
	// PaletteID references a named entry in Annotations.Palette.
	PaletteID string `json:"paletteId,omitempty" jsonschema:"Optional palette entry ID from annotations.palette. Inherits automatically from a co-anchored item or enclosing rowHighlight when omitted."`
}

// SpanAnnotation defines a full-height or row-scoped time-range band.
type SpanAnnotation struct {
	// Start is the inclusive start anchor of the time-range band.
	Start Anchor `json:"start" jsonschema:"Inclusive start anchor of the interval."`
	// End is the inclusive end anchor of the time-range band.
	End Anchor `json:"end" jsonschema:"Inclusive end anchor of the interval."`
	// Label is the concise text displayed for the span band.
	Label string `json:"label" jsonschema:"Concise label for the span or region box (max 120 chars)."`
	// TimelineQuery optionally scopes the span vertically using a Timeline CEL query.
	TimelineQuery string `json:"timelineQuery,omitempty" jsonschema:"Optional Timeline CEL query scoping the box vertically to matching rows."`
	// TimelineIDs optionally scopes the span vertically to the specified timeline ID strings.
	TimelineIDs []string `json:"timelineIds,omitempty" jsonschema:"Optional timeline ID strings scoping the box vertically (e.g. ['42']). Omit both for a full-height chart span."`
	// Pattern selects the visual fill style of the span band.
	Pattern SpanPattern `json:"pattern,omitempty" jsonschema:"Fill style: 'solid' (default), 'hatched' (diagonal stripes + dashed border for missing logs), or 'outline'."`
	// LabelPlacement specifies where the span header chip is placed relative to the span box.
	LabelPlacement SpanLabelPlacement `json:"labelPlacement,omitempty" jsonschema:"Header chip placement: 'auto' (default: 'above' for compact row-scoped spans and 'inside' for tall or full-height spans), 'above', or 'inside'."`
	// HideDuration omits the automatic '(duration)' suffix from the span header chip when true.
	HideDuration bool `json:"hideDuration,omitempty" jsonschema:"Omits the automatic '(duration)' suffix from the span header chip when true."`
	// IncludeSubtree controls whether descendants of matched timelines are included when scoped.
	IncludeSubtree *bool `json:"includeSubtree,omitempty" jsonschema:"Defaults to true when scoped to specific timelines; styles already-rendered descendants without forcing excluded descendants back into the scene."`
	// PaletteID references a named entry in Annotations.Palette.
	PaletteID string `json:"paletteId,omitempty" jsonschema:"Optional palette entry ID from annotations.palette. Inherits from an enclosing rowHighlight when scoped to rows, or uses built-in 'default' when omitted."`
}

// RowHighlight highlights resource subtrees selected by Timeline CEL or explicit timeline IDs.
type RowHighlight struct {
	// TimelineQuery is an optional Timeline CEL query selecting resource subtrees to highlight.
	TimelineQuery string `json:"timelineQuery,omitempty" jsonschema:"Optional Timeline CEL query selecting the resource subtree(s) to highlight."`
	// TimelineIDs lists explicit root timeline ID strings of resource subtrees to highlight.
	TimelineIDs []string `json:"timelineIds,omitempty" jsonschema:"Optional root timeline ID strings of the resource subtree(s) to highlight (e.g. ['42'])."`
	// RoleLabel is a concise role badge rendered in the left gutter.
	RoleLabel string `json:"roleLabel,omitempty" jsonschema:"Concise role badge shown in the left margin (max 40 chars), e.g. 'TRIGGER · Node', 'VICTIM · Pod-1'."`
	// IncludeSubtree controls whether descendant rows under matched timelines are highlighted.
	IncludeSubtree *bool `json:"includeSubtree,omitempty" jsonschema:"Defaults to true, highlighting rendered child rows under matched timelines without forcing excluded descendants back into the scene."`
	// PaletteID references a named entry in Annotations.Palette.
	PaletteID string `json:"paletteId,omitempty" jsonschema:"Optional palette entry ID from annotations.palette. Uses built-in 'default' when omitted."`
}

// ConnectorAnnotation defines a directed causal arrow or horizontal duration caliper between two anchors.
type ConnectorAnnotation struct {
	// From is the origin anchor of the connector.
	From Anchor `json:"from" jsonschema:"Origin anchor (cause event/revision or interval start)."`
	// To is the destination anchor of the connector.
	To Anchor `json:"to" jsonschema:"Destination anchor (effect event/revision or interval end)."`
	// Label is an optional label shown on the connector pill, defaulting to elapsed duration.
	Label string `json:"label,omitempty" jsonschema:"Optional concise label on the connector pill (max 120 chars). Defaults to formatted elapsed delta."`
	// Badge is an optional step badge shown on causal arrows.
	Badge string `json:"badge,omitempty" jsonschema:"Optional step number badge on causal arrows such as '1', '2'."`
	// Style selects the connector geometry (curve, step, or caliper).
	Style ConnectorStyle `json:"style,omitempty" jsonschema:"'curve' (default causal Bezier arrow), 'step' (orthogonal elbow arrow), or 'caliper' (horizontal duration line)."`
	// PaletteID references a named entry in Annotations.Palette.
	PaletteID string `json:"paletteId,omitempty" jsonschema:"Optional palette entry ID from annotations.palette. Inherits from an enclosing rowHighlight when omitted."`
}

// CalloutAnnotation places a compact single-line card near the target point on the chart body.
type CalloutAnnotation struct {
	// Anchor pins the callout leader line to a timeline event, revision, or fallback timestamp.
	Anchor Anchor `json:"anchor" jsonschema:"Target timeline event (timelineId + logId), revision (timelineId + revisionIndex), or fallback (time + timelineId) to point the leader line at."`
	// Label is the concise text rendered inside the callout card.
	Label string `json:"label" jsonschema:"Concise annotation text shown inside the card (max 120 chars)."`
	// Placement specifies the preferred card placement relative to Anchor.
	Placement CalloutPlacement `json:"placement,omitempty" jsonschema:"Preferred side relative to anchor: 'auto' (default), 'left', 'right', 'above', or 'below'."`
	// Dashed renders a dashed border and leader line when true.
	Dashed bool `json:"dashed,omitempty" jsonschema:"Renders a dashed border and leader line for secondary/non-causal context when true."`
	// PaletteID references a named entry in Annotations.Palette.
	PaletteID string `json:"paletteId,omitempty" jsonschema:"Optional palette entry ID from annotations.palette. Inherits automatically from a co-anchored item or enclosing rowHighlight when omitted."`
}

// Anchor pins an annotation to a timeline event (TimelineID + LogID), a resource revision (TimelineID + RevisionIndex), or a fallback timestamp.
type Anchor struct {
	// TimelineID is the target timeline ID string, required for revisionIndex and optional for logId or time.
	TimelineID string `json:"timelineId,omitempty" jsonschema:"Target timeline ID string from search_timelines or search_logs (e.g. '42'). Required when specifying revisionIndex; when specifying logId, must be one of the timelines linked to that logId (omit to auto-select the most specific linked row)."`
	// LogID anchors to a specific log entry timestamp.
	LogID string `json:"logId,omitempty" jsonschema:"Log ID string on timelineId from get_timeline_logs or search_logs (e.g. '1089'). Preferred for event anchors to avoid timestamp hallucination."`
	// RevisionIndex anchors to a 0-based resource revision on TimelineID.
	RevisionIndex *int `json:"revisionIndex,omitempty" jsonschema:"0-based revision index on timelineId from get_resource_revisions. Preferred for revision anchors to avoid timestamp hallucination."`
	// RevisionEdge selects the start or end timestamp of the revision specified by RevisionIndex.
	RevisionEdge RevisionEdge `json:"revisionEdge,omitempty" jsonschema:"Revision boundary when revisionIndex is set: 'start' (default, revision ChangedTime) or 'end' (next revision ChangedTime)."`
	// Time provides a fallback RFC3339 timestamp when no log or revision anchor applies.
	Time *time.Time `json:"time,omitempty" jsonschema:"Fallback RFC3339 timestamp only when no log or revision exists on the timeline. Prefer timelineId + logId or timelineId + revisionIndex whenever possible to reduce timestamp hallucinations."`
}

// Spec captures the canonical, immutable scene parameters so child scenes can inherit and patch them.
type Spec struct {
	// InspectionID is the unique identifier of the target inspection.
	InspectionID string
	// Filter holds the resolved timeline and log filter parameters.
	Filter workbench.Filter
	// TimelineIDs lists explicit timeline IDs to include in the rendered scene.
	TimelineIDs []uint32
	// MaxDepth limits the rendered timeline tree depth.
	MaxDepth int
	// MaxNodes caps the number of rendered timeline rows.
	MaxNodes int
	// TimezoneShiftHours specifies the UTC offset in hours for the timeline ruler.
	TimezoneShiftHours float64
	// Annotations holds the declarative visual overlay and evidence card specifications.
	Annotations *Annotations
}

// LinePart represents a contiguous substring of an excerpt line and its optional attached callout ID.
type LinePart struct {
	// Text is the substring content of this line segment.
	Text string `json:"text"`
	// CalloutID references the ResolvedExcerptCallout.ID attached to this segment, or is empty for plain text.
	CalloutID string `json:"calloutId,omitempty"`
}

// ExcerptLine represents one display row in a diff or log excerpt card.
type ExcerptLine struct {
	// Kind classifies the row as context, added, deleted, summary, or omitted.
	Kind ExcerptLineKind `json:"kind"`
	// OldLineNum is the 1-based line number in the previous revision, when applicable.
	OldLineNum int `json:"oldLineNum,omitempty"`
	// NewLineNum is the 1-based line number in the target revision or log body, when applicable.
	NewLineNum int `json:"newLineNum,omitempty"`
	// Text is the full text of the line.
	Text string `json:"text"`
	// Parts splits Text into plain and callout-annotated segments when at least one callout targets this line.
	Parts []LinePart `json:"parts,omitempty"`
	// Omitted is the number of folded lines when Kind is ExcerptLineKindOmitted.
	Omitted int `json:"omitted,omitempty"`
	// Ancestor reports whether this line is a structural YAML ancestor or filter context line rather than a directly selected target line.
	Ancestor bool `json:"ancestor,omitempty"`
}

// ResolvedPaletteColors holds derived foreground, badge text, soft fill, and surface tint CSS colors for a palette entry.
type ResolvedPaletteColors struct {
	// ID is the palette entry identifier.
	ID string `json:"id"`
	// Main is the primary #RRGGBB foreground and accent color.
	Main string `json:"main"`
	// OnMain is the high-contrast text color (#fafafa or #212121) placed over Main.
	OnMain string `json:"onMain"`
	// Soft is a translucent rgba fill derived from Main.
	Soft string `json:"soft"`
	// Surface is a light-tinted #RRGGBB surface background derived from Main.
	Surface string `json:"surface"`
}

// Overlay holds the resolved coordinates, matched timeline IDs, and sliced evidence cards for frontend rendering.
type Overlay struct {
	// AutoIncludeTimelineIDs lists timeline IDs referenced by annotations to include automatically.
	AutoIncludeTimelineIDs []uint32 `json:"autoIncludeTimelineIds,omitempty"`
	// Palette holds the resolved CSS color entries used by annotations in this overlay.
	Palette []ResolvedPaletteColors `json:"palette,omitempty"`
	// Markers holds the resolved vertical marker annotations.
	Markers []ResolvedMarker `json:"markers,omitempty"`
	// Spans holds the resolved time-range span annotations.
	Spans []ResolvedSpan `json:"spans,omitempty"`
	// RowHighlights holds the resolved row subtree highlights.
	RowHighlights []ResolvedRowHighlight `json:"rowHighlights,omitempty"`
	// DimUnlistedRows dims background rows outside RowHighlights when true.
	DimUnlistedRows bool `json:"dimUnlistedRows,omitempty"`
	// Excerpts holds the resolved diff and log excerpt cards sorted chronologically.
	Excerpts []ResolvedExcerptCard `json:"excerpts,omitempty"`
	// Connectors holds the resolved causal arrows and duration calipers.
	Connectors []ResolvedConnector `json:"connectors,omitempty"`
	// Callouts holds the resolved inline callout cards.
	Callouts []ResolvedCallout `json:"callouts,omitempty"`
}

// ResolvedMarker represents a resolved vertical event pin or global reference line.
type ResolvedMarker struct {
	// ID is the generated marker element identifier.
	ID string `json:"id"`
	// Badge is the short badge text rendered on the marker pill.
	Badge string `json:"badge"`
	// Label is the callout label displayed in the top annotation band.
	Label string `json:"label"`
	// Style is the resolved marker style (pin or reference).
	Style MarkerStyle `json:"style"`
	// PaletteID is the resolved palette entry ID coloring this marker.
	PaletteID string `json:"paletteId"`
	// TimeMs is the resolved marker timestamp in Unix milliseconds.
	TimeMs int64 `json:"timeMs"`
	// TimeLabel is the formatted clock string rendered on the marker pill.
	TimeLabel string `json:"timeLabel"`
	// TimelineID is the associated timeline ID, if any.
	TimelineID uint32 `json:"timelineId,omitempty"`
	// ResourcePath is the compacted resource path of TimelineID, if any.
	ResourcePath string `json:"resourcePath,omitempty"`
	// Principal is the acting Kubernetes principal for revision-anchored markers, if any.
	Principal string `json:"principal,omitempty"`
	// LogID is the anchored log ID, if any.
	LogID uint32 `json:"logId,omitempty"`
	// LogTimestamp is the RFC3339Nano timestamp of the anchored log, if any.
	LogTimestamp string `json:"logTimestamp,omitempty"`
	// InsertID is the Cloud Logging insertId of the anchored log, if any.
	InsertID string `json:"insertId,omitempty"`
	// AuditID is the Kubernetes audit log auditID of the anchored log, if any.
	AuditID string `json:"auditId,omitempty"`
	// RevisionIndex is the anchored 0-based revision index, if any.
	RevisionIndex *int `json:"revisionIndex,omitempty"`
}

// ResolvedSpan represents a resolved full-height or row-scoped interval band.
type ResolvedSpan struct {
	// ID is the generated span element identifier.
	ID string `json:"id"`
	// Label is the text label displayed for the span band.
	Label string `json:"label"`
	// StartTimeMs is the inclusive start timestamp in Unix milliseconds.
	StartTimeMs int64 `json:"startTimeMs"`
	// EndTimeMs is the inclusive end timestamp in Unix milliseconds.
	EndTimeMs int64 `json:"endTimeMs"`
	// DurationLabel is the formatted elapsed duration between StartTimeMs and EndTimeMs.
	DurationLabel string `json:"durationLabel"`
	// TimelineIDs restricts the span vertically to these timelines when non-empty.
	TimelineIDs []uint32 `json:"timelineIds,omitempty"`
	// Pattern is the resolved fill pattern of the span band.
	Pattern SpanPattern `json:"pattern"`
	// LabelPlacement specifies where the span header chip is placed relative to the span box.
	LabelPlacement SpanLabelPlacement `json:"labelPlacement,omitempty"`
	// HideDuration omits the automatic duration suffix from the span header chip when true.
	HideDuration bool `json:"hideDuration,omitempty"`
	// PaletteID is the resolved palette entry ID coloring this span.
	PaletteID string `json:"paletteId"`
}

// ResolvedRowHighlight represents a resolved focal subtree highlight and left-gutter role badge.
type ResolvedRowHighlight struct {
	// ID is the generated row highlight identifier.
	ID string `json:"id"`
	// RoleLabel is the optional role badge shown in the left margin.
	RoleLabel string `json:"roleLabel,omitempty"`
	// TimelineIDs lists the resolved timeline IDs included in the highlight.
	TimelineIDs []uint32 `json:"timelineIds"`
	// PaletteID is the resolved palette entry ID coloring this highlight.
	PaletteID string `json:"paletteId"`
}

// ResolvedExcerptCallout represents a resolved inline underline callout attached to a rendered excerpt line.
type ResolvedExcerptCallout struct {
	// ID is the card-scoped callout identifier ('c1', 'c2', ...) referenced by LinePart.CalloutID.
	ID string `json:"id"`
	// LineIndex is the 0-based index into ResolvedExcerptCard.Lines containing this callout.
	LineIndex int `json:"lineIndex"`
	// Label is the optional annotation text rendered beneath the line, or empty for underline-only callouts.
	Label string `json:"label,omitempty"`
	// PaletteID is the resolved palette entry ID coloring this callout.
	PaletteID string `json:"paletteId"`
}

// ResolvedExcerptCard represents a resolved diff card or log card in the bottom evidence deck.
type ResolvedExcerptCard struct {
	// ID is the generated excerpt card identifier.
	ID string `json:"id"`
	// Kind classifies the card as a diff or log excerpt.
	Kind ExcerptKind `json:"kind"`
	// Badge is the short pin badge connecting the card to chart markers.
	Badge string `json:"badge"`
	// PaletteID is the resolved palette entry ID coloring this card.
	PaletteID string `json:"paletteId"`
	// TimeMs is the card anchor timestamp in Unix milliseconds.
	TimeMs int64 `json:"timeMs"`
	// TimeLabel is the formatted clock string rendered in the card header.
	TimeLabel string `json:"timeLabel"`
	// TimelineID is the associated timeline ID.
	TimelineID uint32 `json:"timelineId"`
	// ResourcePath is the compacted resource path displayed in the card header.
	ResourcePath string `json:"resourcePath"`
	// Principal is the acting Kubernetes principal for revision-backed diff and manifest cards, if any.
	Principal string `json:"principal,omitempty"`
	// Title is the primary header title of the excerpt card.
	Title string `json:"title"`
	// Subtitle summarizes line or diff change counts for the excerpt card.
	Subtitle string `json:"subtitle"`
	// Lines holds the sliced diff or log lines rendered in the card body.
	Lines []ExcerptLine `json:"lines"`
	// Callouts holds the resolved inline underline callouts targeting Lines.
	Callouts []ResolvedExcerptCallout `json:"callouts,omitempty"`
	// Note is the optional footer summary note.
	Note string `json:"note,omitempty"`
	// LogTimestamp is the RFC3339Nano timestamp used for Cloud Logging deep links.
	LogTimestamp string `json:"logTimestamp,omitempty"`
	// InsertID is the Cloud Logging insertId used for deep links.
	InsertID string `json:"insertId,omitempty"`
	// AuditID is the Kubernetes audit log auditID of the anchored log, if any.
	AuditID string `json:"auditId,omitempty"`
	// LogID is the associated log ID, if any.
	LogID uint32 `json:"logId,omitempty"`
	// RevisionIndex is the anchored 0-based revision index, if any.
	RevisionIndex *int `json:"revisionIndex,omitempty"`
}

// ResolvedConnector represents a resolved causal arrow or horizontal duration caliper.
type ResolvedConnector struct {
	// ID is the generated connector element identifier.
	ID string `json:"id"`
	// Badge is the optional step badge displayed on the connector.
	Badge string `json:"badge,omitempty"`
	// Label is the label rendered on the connector pill.
	Label string `json:"label,omitempty"`
	// Style is the resolved connector routing style.
	Style ConnectorStyle `json:"style"`
	// PaletteID is the resolved palette entry ID coloring this connector.
	PaletteID string `json:"paletteId"`
	// FromTimeMs is the origin timestamp in Unix milliseconds.
	FromTimeMs int64 `json:"fromTimeMs"`
	// FromTimelineID is the origin timeline ID, if any.
	FromTimelineID uint32 `json:"fromTimelineId,omitempty"`
	// ToTimeMs is the destination timestamp in Unix milliseconds.
	ToTimeMs int64 `json:"toTimeMs"`
	// ToTimelineID is the destination timeline ID, if any.
	ToTimelineID uint32 `json:"toTimelineId,omitempty"`
}

// ResolvedCallout represents a resolved compact single-line callout card.
type ResolvedCallout struct {
	// ID is the generated callout element identifier.
	ID string `json:"id"`
	// Label is the text rendered inside the callout card.
	Label string `json:"label"`
	// Placement is the resolved preferred side relative to the anchor.
	Placement CalloutPlacement `json:"placement"`
	// Dashed renders a dashed border and leader line when true.
	Dashed bool `json:"dashed,omitempty"`
	// PaletteID is the resolved palette entry ID coloring this callout.
	PaletteID string `json:"paletteId"`
	// TimeMs is the anchor timestamp in Unix milliseconds.
	TimeMs int64 `json:"timeMs"`
	// TimelineID is the anchored timeline ID, if any.
	TimelineID uint32 `json:"timelineId,omitempty"`
	// LogID is the anchored log ID, if any.
	LogID uint32 `json:"logId,omitempty"`
	// RevisionIndex is the anchored 0-based revision index, if any.
	RevisionIndex *int `json:"revisionIndex,omitempty"`
}

// Document is the self-contained JSON payload served at /api/v1/mcp-scenes/:sceneId for interactive viewing.
type Document struct {
	// SceneID is the unique identifier of this scene document.
	SceneID string `json:"sceneId"`
	// ParentSceneID is the parent scene ID from which this scene was derived, if any.
	ParentSceneID string `json:"parentSceneId,omitempty"`
	// ExpiresAt is the UTC timestamp after which this scene document expires.
	ExpiresAt time.Time `json:"expiresAt"`
	// InspectionID is the target inspection ID.
	InspectionID string `json:"inspectionId"`
	// TimelineQuery is the Timeline CEL filter expression.
	TimelineQuery string `json:"timelineQuery,omitempty"`
	// TimelineExclusionQuery is the Timeline CEL exclusion filter expression.
	TimelineExclusionQuery string `json:"timelineExclusionQuery,omitempty"`
	// LogQuery is the Log CEL filter expression.
	LogQuery string `json:"logQuery,omitempty"`
	// ExcludeNoLogs controls whether timelines without matching logs are omitted.
	ExcludeNoLogs bool `json:"excludeNoLogs,omitempty"`
	// FilterStartTimeNs is the inclusive filter start timestamp in Unix nanoseconds as a string.
	FilterStartTimeNs string `json:"filterStartTimeNs,omitempty"`
	// FilterEndTimeNs is the inclusive filter end timestamp in Unix nanoseconds as a string.
	FilterEndTimeNs string `json:"filterEndTimeNs,omitempty"`
	// ViewStartTimeMs is the optional viewport start timestamp in Unix milliseconds.
	ViewStartTimeMs *int64 `json:"viewStartTimeMs,omitempty"`
	// ViewEndTimeMs is the optional viewport end timestamp in Unix milliseconds.
	ViewEndTimeMs *int64 `json:"viewEndTimeMs,omitempty"`
	// TimelineIDs restricts rendering to these timelines and their ancestors when non-empty.
	TimelineIDs []uint32 `json:"timelineIds,omitempty"`
	// MaxDepth limits the rendered timeline tree depth.
	MaxDepth int `json:"maxDepth,omitempty"`
	// MaxNodes caps the number of rendered timeline rows.
	MaxNodes int `json:"maxNodes,omitempty"`
	// TimezoneShiftHours specifies the UTC offset in hours for the timeline ruler.
	TimezoneShiftHours float64 `json:"timezoneShiftHours,omitempty"`
	// Overlay holds the resolved visual annotations and evidence deck cards.
	Overlay *Overlay `json:"overlay,omitempty"`
}

// Clone returns a deep copy of Spec so caller mutations never alter stored scene history.
func (s Spec) Clone() Spec {
	cloned := s
	cloned.Filter = cloneFilter(s.Filter)
	cloned.TimelineIDs = slices.Clone(s.TimelineIDs)
	cloned.Annotations = cloneAnnotations(s.Annotations)
	return cloned
}

func isAnnotationsEmpty(a *Annotations) bool {
	if a == nil {
		return true
	}
	return len(a.ClearLayers) == 0 &&
		len(a.RemoveIDs) == 0 &&
		len(a.Palette) == 0 &&
		len(a.Markers) == 0 &&
		len(a.Spans) == 0 &&
		len(a.RowHighlights) == 0 &&
		a.DimUnlistedRows == nil &&
		len(a.DiffExcerpts) == 0 &&
		len(a.ManifestExcerpts) == 0 &&
		len(a.LogExcerpts) == 0 &&
		len(a.Connectors) == 0 &&
		len(a.Callouts) == 0
}

func cloneFilter(f workbench.Filter) workbench.Filter {
	out := f
	if f.StartTime != nil {
		t := f.StartTime.UTC()
		out.StartTime = &t
	}
	if f.EndTime != nil {
		t := f.EndTime.UTC()
		out.EndTime = &t
	}
	if f.ExcludeTimelinesWithoutLogs != nil {
		v := *f.ExcludeTimelinesWithoutLogs
		out.ExcludeTimelinesWithoutLogs = &v
	}
	return out
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneAnchor(a Anchor) Anchor {
	a.RevisionIndex = clonePtr(a.RevisionIndex)
	a.Time = clonePtr(a.Time)
	return a
}

func cloneAnnotations(a *Annotations) *Annotations {
	if a == nil {
		return nil
	}
	out := *a
	out.ClearLayers = slices.Clone(a.ClearLayers)
	out.RemoveIDs = slices.Clone(a.RemoveIDs)
	out.Palette = slices.Clone(a.Palette)
	out.DimUnlistedRows = clonePtr(a.DimUnlistedRows)
	out.Markers = slices.Clone(a.Markers)
	for i := range out.Markers {
		out.Markers[i].Anchor = cloneAnchor(out.Markers[i].Anchor)
	}
	out.Spans = slices.Clone(a.Spans)
	for i := range out.Spans {
		out.Spans[i].Start = cloneAnchor(out.Spans[i].Start)
		out.Spans[i].End = cloneAnchor(out.Spans[i].End)
		out.Spans[i].TimelineIDs = slices.Clone(out.Spans[i].TimelineIDs)
		out.Spans[i].IncludeSubtree = clonePtr(out.Spans[i].IncludeSubtree)
	}
	out.RowHighlights = slices.Clone(a.RowHighlights)
	for i := range out.RowHighlights {
		out.RowHighlights[i].TimelineIDs = slices.Clone(out.RowHighlights[i].TimelineIDs)
		out.RowHighlights[i].IncludeSubtree = clonePtr(out.RowHighlights[i].IncludeSubtree)
	}
	cloneAnnotationExcerpts(&out, a)
	out.Connectors = slices.Clone(a.Connectors)
	for i := range out.Connectors {
		out.Connectors[i].From = cloneAnchor(out.Connectors[i].From)
		out.Connectors[i].To = cloneAnchor(out.Connectors[i].To)
	}
	out.Callouts = slices.Clone(a.Callouts)
	for i := range out.Callouts {
		out.Callouts[i].Anchor = cloneAnchor(out.Callouts[i].Anchor)
	}
	return &out
}

func cloneAnnotationExcerpts(out, src *Annotations) {
	out.DiffExcerpts = slices.Clone(src.DiffExcerpts)
	for i := range out.DiffExcerpts {
		out.DiffExcerpts[i].Paths = slices.Clone(out.DiffExcerpts[i].Paths)
		out.DiffExcerpts[i].Callouts = slices.Clone(out.DiffExcerpts[i].Callouts)
	}
	out.ManifestExcerpts = slices.Clone(src.ManifestExcerpts)
	for i := range out.ManifestExcerpts {
		out.ManifestExcerpts[i].RevisionIndex = clonePtr(out.ManifestExcerpts[i].RevisionIndex)
		out.ManifestExcerpts[i].Time = clonePtr(out.ManifestExcerpts[i].Time)
		out.ManifestExcerpts[i].Paths = slices.Clone(out.ManifestExcerpts[i].Paths)
		out.ManifestExcerpts[i].Callouts = slices.Clone(out.ManifestExcerpts[i].Callouts)
	}
	out.LogExcerpts = slices.Clone(src.LogExcerpts)
	for i := range out.LogExcerpts {
		out.LogExcerpts[i].Windows = slices.Clone(out.LogExcerpts[i].Windows)
		out.LogExcerpts[i].Callouts = slices.Clone(out.LogExcerpts[i].Callouts)
	}
}
