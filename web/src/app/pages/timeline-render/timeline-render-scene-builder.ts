/**
 * Copyright 2026 Google LLC
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

import { unreachable } from 'src/app/common/misc-util';
import {
  TimelineCalloutPlacement,
  TimelineConnectorStyle,
  TimelineExcerptLine,
  TimelineExcerptLineKind,
  TimelineMarkerStyle,
  TimelineResolvedCallout,
  TimelineResolvedConnector,
  TimelineResolvedExcerptCallout,
  TimelineResolvedExcerptCard,
  TimelineResolvedMarker,
  TimelineResolvedPaletteColors,
  TimelineResolvedRowHighlight,
  TimelineResolvedSpan,
  TimelineSceneOverlay,
  TimelineSpanLabelPlacement,
} from 'src/app/common/schema/timeline-render-types';
import {
  EMPTY_TIMELINE_SCENE_LEGEND,
  TimelineSceneLegendViewModel,
} from 'src/app/pages/timeline-render/types/timeline-render-legend.viewmodel';
import {
  CalloutItemViewModel,
  ConnectorItemViewModel,
  ConnectorPathGeometry,
  DimmedRowMaskViewModel,
  ExcerptCalloutViewModel,
  ExcerptCardViewModel,
  ExcerptLinePartViewModel,
  ExcerptLineViewModel,
  ExcerptPinViewModel,
  ExcerptPinsAndDeckResult,
  ExcerptTetherRoutingOptions,
  ExcerptTetherViewModel,
  LocalSpanInterval,
  MarkerItemViewModel,
  PackedMarkerLanes,
  PaletteColorResolver,
  PreliminaryMarkerPlacement,
  RowHighlightBandViewModel,
  RowHighlightBuildResult,
  SceneHorizontalBounds,
  SpanBoxGeometry,
  SpanChipHorizontalBounds,
  SpanHeaderChipLayout,
  SpanItemViewModel,
  SpanVerticalBounds,
  StageTimeProjector,
  TimelineRowMetric,
  TimelineRowStageBounds,
  TimelineSceneLayoutInput,
  TimelineSceneViewModel,
  TimelineSessionJumpTarget,
  TimelineStageRowLayout,
  VerticalStemSegment,
  VisibleTimelineAnnotations,
} from 'src/app/pages/timeline-render/types/timeline-render-scene.viewmodel';
import {
  DECK_GRID_GAP_PX,
  DECK_GRID_PADDING_PX,
  DECK_GRID_ROW_GAP_PX,
  ExcerptDeckGridPreset,
  ExcerptDeckLayoutPlan,
  ROLE_BADGE_RIGHT_INSET_PX,
  TIMELINE_HEADER_HEIGHT_PX,
  TextWidthMeasurer,
  calculateRoleBadgeRowRightInsetPx,
  clampTimelineFrameHeightPx,
  createCanvasTextWidthMeasurer,
  estimateExcerptCardHeightPx,
  getExcerptActionLabel,
  getExcerptKindLabel,
  planExcerptDeckLayout,
  resolveHorizontalStageGeometry,
  resolveTimelineRowHeightPx,
} from 'src/app/pages/timeline-render/types/timeline-render-sizing';
import { StyleStoreLike } from 'src/app/store/domain/style-store';
import { Timeline } from 'src/app/store/domain/timeline';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import {
  BASE_ROW_HEIGHT,
  getEventStyleForHeight,
} from 'src/app/timeline/components/style-model';
import { BigIntTimeUtil } from 'src/app/utils/bigint-time-util';
import { clampNumber } from 'src/app/utils/math-util';
import { parsePrincipal } from 'src/app/utils/principal-util';

const MARKER_LANE_STEP_PX = 30;
const MARKER_PILL_HEIGHT_PX = 24;
const MARKER_BAND_VERTICAL_PADDING_PX = 12;
const MARKER_MAX_PILL_WIDTH_PX = 560;
const MARKER_BADGE_FONT = '700 10px Roboto, sans-serif';
const MARKER_LABEL_FONT = '600 11px Roboto, sans-serif';
const MARKER_TIME_FONT = '400 10px "Google Sans Code", monospace';
const SPAN_CHIP_FONT = '700 11px Roboto, sans-serif';
const CALLOUT_LABEL_FONT = '600 11px Roboto, sans-serif';
const CONNECTOR_BADGE_FONT = '700 10px Roboto, sans-serif';
const CONNECTOR_LABEL_FONT = '600 11px Roboto, sans-serif';
const EXCERPT_PIN_BADGE_FONT = '700 10px "Google Sans Code", monospace';
const EXCERPT_PIN_HEIGHT_PX = 21;
const EXCERPT_PIN_MIN_WIDTH_PX = 28;
const EXCERPT_PIN_EDGE_MARGIN_PX = 4;
const EXCERPT_PIN_PAD_PX = 3;
const RETICLE_MIN_RADIUS_PX = 9.5;
const RETICLE_MAX_RADIUS_PX = 20;
const RETICLE_DIAMOND_GAP_PX = 2.5;
const EVENT_OBSTACLE_BUCKET_PX = 3;
const EVENT_OBSTACLE_PAD_PX = 2;
const FLAG_WEIGHT_HARD_OVERLAP = 10_000;
const FLAG_WEIGHT_LOG_OVERLAP = 400;
const FLAG_WEIGHT_OVERLAY_OVERLAP = 250;
const FLAG_WEIGHT_STEM_CROSSING = 25;
const FLAG_WEIGHT_TARGET_ROW = 15;
const FLAG_WEIGHT_DISTANCE = 0.35;
const FLAG_WEIGHT_PREFERENCE = 0.05;
const ROLE_BADGE_HEIGHT_PX = 18;
const CONNECTOR_CHIP_HEIGHT_PX = 20;
const OVERLAY_OBSTACLE_PAD_PX = 4;
const SPAN_COMPACT_ROW_MAX_HEIGHT_PX = 44;
const SPAN_CHIP_HEIGHT_PX = 19;
const SPAN_ABOVE_CHIP_GAP_PX = 2;
const SPAN_ABOVE_CHIP_OFFSET_PX = SPAN_CHIP_HEIGHT_PX + SPAN_ABOVE_CHIP_GAP_PX;
const SPAN_ABOVE_CHIP_NEIGHBOR_GAP_PX = 6;
const DECK_TETHER_STRIP_HEIGHT_PX = 32;
const VIEWPORT_TIME_EPSILON_MS = 1e-3;
const defaultTextWidthMeasurer = createCanvasTextWidthMeasurer();

interface OverlayRect {
  readonly left: number;
  readonly top: number;
  readonly right: number;
  readonly bottom: number;
}

function rectOverlapArea(a: OverlayRect, b: OverlayRect): number {
  const overlapW = Math.min(a.right, b.right) - Math.max(a.left, b.left);
  if (overlapW <= 0) {
    return 0;
  }
  const overlapH = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
  return overlapH > 0 ? overlapW * overlapH : 0;
}

function totalOverlapArea(
  candidate: OverlayRect,
  obstacles: readonly OverlayRect[],
): number {
  let area = 0;
  for (const obs of obstacles) {
    area += rectOverlapArea(candidate, obs);
  }
  return area;
}

function padOverlayRect(rect: OverlayRect, padPx: number): OverlayRect {
  return {
    left: rect.left - padPx,
    top: rect.top - padPx,
    right: rect.right + padPx,
    bottom: rect.bottom + padPx,
  };
}

/**
 * Built-in fallback palette colors when a scene item uses the default blue palette.
 */
export const DEFAULT_TIMELINE_PALETTE_COLORS: TimelineResolvedPaletteColors = {
  id: 'default',
  main: '#1976d2',
  onMain: '#fafafa',
  soft: 'rgba(25, 118, 210, 0.13)',
  surface: '#e8f1fb',
};

/**
 * Built-in fallback palette colors when an external reference marker omits paletteId.
 */
export const DEFAULT_REFERENCE_PALETTE_COLORS: TimelineResolvedPaletteColors = {
  id: 'default-reference',
  main: '#5e35b1',
  onMain: '#fafafa',
  soft: 'rgba(94, 53, 177, 0.13)',
  surface: '#efebf7',
};

/**
 * Computes the half-size of a rendered KHI 45-degree log event diamond in CSS pixels for a timeline row height.
 */
function resolveEventDiamondHalfSizePx(rowHeightPx: number): number {
  const eventStyle = getEventStyleForHeight(rowHeightPx);
  const diamondSizePx = Math.max(
    8,
    rowHeightPx - 2 * eventStyle.verticalPaddingInPx,
  );
  return diamondSizePx / 2;
}

/**
 * Computes the transparent-center hollow reticle radius in CSS pixels that cleanly frames a timeline event diamond without covering its vertices.
 */
export function resolveTargetReticleRadiusPx(rowHeightPx: number): number {
  const halfDiamondPx = resolveEventDiamondHalfSizePx(rowHeightPx);
  return clampNumber(
    Math.round((halfDiamondPx + RETICLE_DIAMOND_GAP_PX) * 2) / 2,
    RETICLE_MIN_RADIUS_PX,
    RETICLE_MAX_RADIUS_PX,
  );
}

/**
 * Extracts row height metrics in pixels from rendered timeline domain elements.
 */
export function extractTimelineRowMetrics(
  timelines: readonly ReadonlyDomainElement<Timeline>[],
  styleStore: StyleStoreLike,
): TimelineRowMetric[] {
  return timelines.map((timeline) => ({
    id: timeline.id,
    heightPx: resolveTimelineRowHeightPx(timeline, styleStore),
  }));
}

/**
 * Collects pixel-deduplicated visible event timestamps per rendered timeline row for log-aware excerpt flag placement.
 */
export function extractVisibleRowEventTimesMs(
  timelines: readonly ReadonlyDomainElement<Timeline>[],
  viewStartTimeNs: bigint,
  viewEndTimeNs: bigint,
  pixelsPerNs: number,
): ReadonlyMap<number, readonly number[]> {
  const result = new Map<number, number[]>();
  if (timelines.length === 0 || viewEndTimeNs <= viewStartTimeNs) {
    return result;
  }
  const minStepMs =
    Number.isFinite(pixelsPerNs) && pixelsPerNs > 0
      ? Math.max(0.001, EVENT_OBSTACLE_BUCKET_PX / (pixelsPerNs * 1_000_000))
      : 0;

  for (const timeline of timelines) {
    const visibleEvents = timeline.lookupEventsInRangeNs(
      viewStartTimeNs,
      viewEndTimeNs,
    );
    if (visibleEvents.length === 0) {
      continue;
    }
    const timesMs: number[] = [];
    let lastAddedMs: number | undefined;
    for (const event of visibleEvents) {
      if (typeof event.timestamp !== 'bigint') {
        continue;
      }
      const timeMs = BigIntTimeUtil.NsToNumberMs(event.timestamp);
      if (
        lastAddedMs === undefined ||
        minStepMs === 0 ||
        timeMs - lastAddedMs >= minStepMs
      ) {
        timesMs.push(timeMs);
        lastAddedMs = timeMs;
      }
    }
    if (timesMs.length > 0) {
      result.set(timeline.id, timesMs);
    }
  }
  return result;
}

/**
 * Resolves clamped horizontal stage, index pane, gutter boundary, chart viewport, and legend widths in CSS pixels.
 */
export function resolveSceneHorizontalBounds(
  rawIndexPaneWidthPx: number,
  requiredDeckWidthPx = 0,
  legendPaneWidthPx = 0,
): SceneHorizontalBounds {
  return resolveHorizontalStageGeometry(
    rawIndexPaneWidthPx,
    requiredDeckWidthPx,
    legendPaneWidthPx,
  );
}

/**
 * Creates a coordinate projector mapping epoch millisecond timestamps to clamped horizontal stage pixels.
 */
export function createStageTimeProjector(
  viewportLeftTimeMs: number,
  chartLeftPx: number,
  chartViewportWidthPx: number,
  pixelsPerMs: number,
): StageTimeProjector {
  const safePixelsPerMs =
    Number.isFinite(pixelsPerMs) && pixelsPerMs > 0 ? pixelsPerMs : 0;
  return (timeMs: number): number => {
    const rawX = (timeMs - viewportLeftTimeMs) * safePixelsPerMs;
    const clampedX = clampNumber(
      Number.isFinite(rawX) ? rawX : 0,
      0,
      chartViewportWidthPx,
    );
    return Math.round((chartLeftPx + clampedX) * 10) / 10;
  };
}

/**
 * Filters overlay markers and spans to those intersecting the visible chart viewport time range.
 */
export function selectVisibleAnnotations(
  overlay: TimelineSceneOverlay | null,
  viewportLeftTimeMs: number,
  chartViewportWidthPx: number,
  pixelsPerMs: number,
): VisibleTimelineAnnotations {
  const safePixelsPerMs =
    Number.isFinite(pixelsPerMs) && pixelsPerMs > 0 ? pixelsPerMs : 0;
  if (safePixelsPerMs <= 0) {
    return {
      markers: overlay?.markers ?? [],
      spans: overlay?.spans ?? [],
    };
  }
  const viewportRightTimeMs =
    viewportLeftTimeMs + chartViewportWidthPx / Math.max(safePixelsPerMs, 1e-9);
  const minVisibleTimeMs = viewportLeftTimeMs - VIEWPORT_TIME_EPSILON_MS;
  const maxVisibleTimeMs = viewportRightTimeMs + VIEWPORT_TIME_EPSILON_MS;
  const markers = (overlay?.markers ?? []).filter(
    (m) => m.timeMs >= minVisibleTimeMs && m.timeMs <= maxVisibleTimeMs,
  );
  const spans = (overlay?.spans ?? []).filter(
    (s) =>
      Math.max(s.startTimeMs, s.endTimeMs) >= minVisibleTimeMs &&
      Math.min(s.startTimeMs, s.endTimeMs) <= maxVisibleTimeMs,
  );
  return { markers, spans };
}

/**
 * Packs markers into non-overlapping horizontal lanes to prevent pill collisions above the timeline frame.
 */
export function packMarkerLanes(
  markers: readonly TimelineResolvedMarker[],
  stageWidthPx: number,
  toStageX: StageTimeProjector,
  measureText: TextWidthMeasurer = defaultTextWidthMeasurer,
): PackedMarkerLanes {
  if (markers.length === 0) {
    return { laneCount: 0, items: [] };
  }
  const sorted = [...markers].sort((a, b) => a.timeMs - b.timeMs);
  const laneRightEdges: number[] = [];
  const items: PreliminaryMarkerPlacement[] = [];
  const maxPillWidthPx = Math.max(
    240,
    Math.min(MARKER_MAX_PILL_WIDTH_PX, Math.floor((stageWidthPx - 16) * 0.48)),
  );

  for (const marker of sorted) {
    const stemX = toStageX(marker.timeMs);
    const badgeWidthPx = measureText(marker.badge, MARKER_BADGE_FONT) + 12;
    const labelWidthPx = measureText(marker.label, MARKER_LABEL_FONT);
    const timeWidthPx = marker.timeLabel
      ? measureText(marker.timeLabel, MARKER_TIME_FONT)
      : 0;
    const chromeWidthPx = marker.timeLabel ? 31 : 24;
    const pillWidthPx = clampNumber(
      Math.ceil(badgeWidthPx + labelWidthPx + timeWidthPx + chromeWidthPx),
      96,
      maxPillWidthPx,
    );
    const pillLeftPx = Math.round(
      clampNumber(stemX - pillWidthPx / 2, 8, stageWidthPx - pillWidthPx - 8),
    );
    const pillRightPx = pillLeftPx + pillWidthPx;

    let assignedLane = -1;
    for (let lane = 0; lane < laneRightEdges.length; lane++) {
      if (laneRightEdges[lane] + 8 <= pillLeftPx) {
        assignedLane = lane;
        laneRightEdges[lane] = pillRightPx;
        break;
      }
    }
    if (assignedLane < 0) {
      assignedLane = laneRightEdges.length;
      laneRightEdges.push(pillRightPx);
    }

    items.push({
      marker,
      laneIndex: assignedLane,
      pillLeftPx,
      pillWidthPx,
      stemX,
    });
  }

  return {
    laneCount: laneRightEdges.length,
    items,
  };
}

/**
 * Computes vertical stage dimensions and individual row boundaries from row height metrics.
 */
export function computeStageRowLayout(
  rows: readonly TimelineRowMetric[],
  markerLaneCount: number,
): TimelineStageRowLayout {
  const topBandHeightPx =
    markerLaneCount > 0
      ? markerLaneCount * MARKER_LANE_STEP_PX + MARKER_BAND_VERTICAL_PADDING_PX
      : 0;

  let rowsTotalHeightPx = 0;
  for (const row of rows) {
    rowsTotalHeightPx += row.heightPx;
  }
  const timelineFrameHeightPx = clampTimelineFrameHeightPx(rowsTotalHeightPx);
  const stageHeightPx = topBandHeightPx + timelineFrameHeightPx;

  const rowBoundsList: TimelineRowStageBounds[] = [];
  const rowBoundsById = new Map<number, TimelineRowStageBounds>();
  let cursorY = topBandHeightPx + TIMELINE_HEADER_HEIGHT_PX;
  for (let i = 0; i < rows.length; i++) {
    const row = rows[i];
    const bounds: TimelineRowStageBounds = {
      index: i,
      id: row.id,
      topPx: cursorY,
      bottomPx: cursorY + row.heightPx,
      centerPx: cursorY + row.heightPx / 2,
      heightPx: row.heightPx,
    };
    rowBoundsList.push(bounds);
    rowBoundsById.set(row.id, bounds);
    cursorY += row.heightPx;
  }

  return {
    topBandHeightPx,
    timelineFrameHeightPx,
    stageHeightPx,
    rowBoundsList,
    rowBoundsById,
  };
}

/**
 * Creates a color resolver lookup function from an optional overlay palette definition.
 */
export function createPaletteColorResolver(
  palette: readonly TimelineResolvedPaletteColors[] | undefined,
): PaletteColorResolver {
  const paletteById = new Map<string, TimelineResolvedPaletteColors>();
  for (const entry of palette ?? []) {
    paletteById.set(entry.id, entry);
  }
  return (
    paletteId: string,
    fallback: TimelineResolvedPaletteColors = DEFAULT_TIMELINE_PALETTE_COLORS,
  ): TimelineResolvedPaletteColors => {
    return paletteById.get(paletteId) ?? fallback;
  };
}

/**
 * Builds positioned marker ViewModels including pill coordinates, split top-band and chart drop stems, and hollow target reticles.
 */
export function buildMarkerViewModels(
  placements: readonly PreliminaryMarkerPlacement[],
  topBandHeightPx: number,
  stageHeightPx: number,
  rowBoundsById: ReadonlyMap<number, TimelineRowStageBounds>,
  resolveColors: PaletteColorResolver,
): MarkerItemViewModel[] {
  const chartTopPx = topBandHeightPx + TIMELINE_HEADER_HEIGHT_PX;
  return placements.map((item): MarkerItemViewModel => {
    const pillTopPx = 6 + item.laneIndex * MARKER_LANE_STEP_PX;
    const topBandStemTopPx = pillTopPx + MARKER_PILL_HEIGHT_PX;
    const topBandStemHeightPx = Math.max(0, topBandHeightPx - topBandStemTopPx);
    // Start the chart vertical guide line below the 60px ruler bar so drop-lines never slice through ruler timestamp digits.
    const stemTopPx = chartTopPx;
    const targetRow =
      item.marker.timelineId !== undefined
        ? rowBoundsById.get(item.marker.timelineId)
        : undefined;
    const pinnedTargetRow =
      item.marker.style === TimelineMarkerStyle.PIN ? targetRow : undefined;
    const hasTargetDot = pinnedTargetRow !== undefined;
    const reticleRadiusPx = pinnedTargetRow
      ? resolveTargetReticleRadiusPx(pinnedTargetRow.heightPx)
      : 0;
    // Terminate the drop stem at the reticle rim so the guide line never crosses over the anchored log diamond.
    const stemEndPx = pinnedTargetRow
      ? Math.max(
          stemTopPx,
          roundTenth(pinnedTargetRow.centerPx - reticleRadiusPx),
        )
      : stageHeightPx;
    const fallbackColors =
      item.marker.style === TimelineMarkerStyle.REFERENCE ||
      item.marker.paletteId === DEFAULT_REFERENCE_PALETTE_COLORS.id
        ? DEFAULT_REFERENCE_PALETTE_COLORS
        : DEFAULT_TIMELINE_PALETTE_COLORS;
    return {
      id: item.marker.id,
      badge: item.marker.badge,
      label: item.marker.label,
      timeLabel: item.marker.timeLabel,
      style: item.marker.style,
      paletteId: item.marker.paletteId,
      colors: resolveColors(item.marker.paletteId, fallbackColors),
      pillLeftPx: item.pillLeftPx,
      pillTopPx,
      pillWidthPx: item.pillWidthPx,
      pillHeightPx: MARKER_PILL_HEIGHT_PX,
      stemX: item.stemX,
      topBandStemTopPx,
      topBandStemHeightPx,
      stemTopPx,
      stemHeightPx: Math.max(0, roundTenth(stemEndPx - stemTopPx)),
      hasTargetDot,
      dotY: pinnedTargetRow ? pinnedTargetRow.centerPx : stemEndPx,
      reticleRadiusPx,
      jumpTarget: buildJumpTarget(
        item.marker.timelineId,
        item.marker.revisionIndex,
        item.marker.logId,
      ),
    };
  });
}

/**
 * Collects vertical stem segments from positioned markers for span label obstacle avoidance.
 */
export function collectMarkerVerticalStems(
  markers: readonly MarkerItemViewModel[],
): VerticalStemSegment[] {
  const stems: VerticalStemSegment[] = [];
  for (const marker of markers) {
    if (marker.stemHeightPx > 0) {
      stems.push({
        x: marker.stemX,
        topPx: marker.stemTopPx,
        bottomPx: marker.stemTopPx + marker.stemHeightPx,
      });
    }
  }
  return stems;
}

/**
 * Collects non-zero vertical drop stem segments from resolved excerpt anchors for span chip obstacle avoidance.
 */
function collectExcerptAnchorVerticalStems(
  anchors: readonly PreliminaryExcerptAnchor[],
): VerticalStemSegment[] {
  const stems: VerticalStemSegment[] = [];
  for (const anchor of anchors) {
    if (anchor.stemHeightPx > 0) {
      stems.push({
        x: anchor.anchorX,
        topPx: anchor.stemTopPx,
        bottomPx: anchor.stemTopPx + anchor.stemHeightPx,
      });
    }
  }
  return stems;
}

/**
 * Computes top and bottom vertical boundaries and row-scoping flag for a timeline span.
 */
export function resolveSpanVerticalBounds(
  span: TimelineResolvedSpan,
  chartTopPx: number,
  stageHeightPx: number,
  rowBoundsById: ReadonlyMap<number, TimelineRowStageBounds>,
): SpanVerticalBounds | null {
  if (!span.timelineIds || span.timelineIds.length === 0) {
    return {
      topPx: chartTopPx,
      bottomPx: stageHeightPx,
      heightPx: Math.max(16, stageHeightPx - chartTopPx),
      isRowScoped: false,
    };
  }

  let minTop = Number.POSITIVE_INFINITY;
  let maxBottom = Number.NEGATIVE_INFINITY;
  for (const tid of span.timelineIds) {
    const bounds = rowBoundsById.get(tid);
    if (bounds) {
      minTop = Math.min(minTop, bounds.topPx);
      maxBottom = Math.max(maxBottom, bounds.bottomPx);
    }
  }
  if (!Number.isFinite(minTop) || !Number.isFinite(maxBottom)) {
    return null;
  }
  const rawSpanHeight = maxBottom - minTop;
  const verticalInsetPx = rawSpanHeight >= 20 ? 2 : 0;
  const topPx = minTop + verticalInsetPx;
  const bottomPx = maxBottom - verticalInsetPx;
  return {
    topPx,
    bottomPx,
    heightPx: Math.max(16, bottomPx - topPx),
    isRowScoped: true,
  };
}

/**
 * Computes horizontal boundaries, clamped width, and boundary stem coincidence for a span band.
 */
export function resolveSpanBoxGeometry(
  span: TimelineResolvedSpan,
  chartLeftPx: number,
  stageWidthPx: number,
  vertical: SpanVerticalBounds,
  toStageX: StageTimeProjector,
  verticalStems: readonly VerticalStemSegment[],
): SpanBoxGeometry {
  const x1 = toStageX(span.startTimeMs);
  const x2 = toStageX(span.endTimeMs);
  const widthPx = Math.max(4, Math.abs(x2 - x1));
  const leftPx = clampNumber(
    Math.min(x1, x2),
    chartLeftPx,
    stageWidthPx - widthPx,
  );
  const showCornerBrackets = widthPx >= 20;
  const rightEdgePx = leftPx + widthPx;
  const coincidentLeft =
    widthPx >= 24 &&
    verticalStems.some(
      (stem) =>
        stem.bottomPx >= vertical.topPx &&
        stem.topPx <= vertical.bottomPx &&
        Math.abs(stem.x - leftPx) <= 3,
    );
  const coincidentRight =
    widthPx >= 24 &&
    verticalStems.some(
      (stem) =>
        stem.bottomPx >= vertical.topPx &&
        stem.topPx <= vertical.bottomPx &&
        Math.abs(stem.x - rightEdgePx) <= 3,
    );

  return {
    leftPx,
    widthPx,
    showCornerBrackets,
    coincidentLeft,
    coincidentRight,
  };
}

/**
 * Finds local horizontal sub-intervals within a span header band that avoid intersecting vertical stems.
 */
export function findStemFreeSpanIntervals(
  verticalStems: readonly VerticalStemSegment[],
  leftPx: number,
  topPx: number,
  headerBottomPx: number,
  minLocalLeft: number,
  maxLocalRight: number,
): LocalSpanInterval[] {
  const interiorStemXs = verticalStems
    .filter(
      (stem) =>
        stem.bottomPx >= topPx &&
        stem.topPx <= headerBottomPx &&
        stem.x - leftPx > minLocalLeft - 4 &&
        stem.x - leftPx < maxLocalRight + 4,
    )
    .map((stem) => stem.x - leftPx)
    .sort((a, b) => a - b);

  const candidateIntervals: LocalSpanInterval[] = [];
  let cursor = minLocalLeft;
  for (const sx of interiorStemXs) {
    const gapEnd = sx - 6;
    if (gapEnd > cursor) {
      candidateIntervals.push({ start: cursor, end: gapEnd });
    }
    cursor = Math.max(cursor, sx + 6);
  }
  if (maxLocalRight > cursor) {
    candidateIntervals.push({ start: cursor, end: maxLocalRight });
  }

  return candidateIntervals;
}

interface PreparedSpanCandidate {
  readonly index: number;
  readonly span: TimelineResolvedSpan;
  readonly vertical: SpanVerticalBounds;
  readonly box: SpanBoxGeometry;
  readonly isLabelAbove: boolean;
  readonly aboveBandTopPx: number;
  readonly alignedAboveLeftPx: number;
}

interface PlacedAboveSpanChip {
  readonly aboveBandTopPx: number;
  readonly chipStageLeftPx: number;
}

interface SpanChipTextSpec {
  readonly headerText: string;
  readonly estimatedChipWidthPx: number;
}

function computeAboveChipStageTopPx(verticalTopPx: number): number {
  return Math.max(2, verticalTopPx - SPAN_ABOVE_CHIP_OFFSET_PX);
}

function clampAboveChipStageLeftPx(
  stageX: number,
  chartLeftPx: number,
  stageWidthPx: number,
): number {
  const minStageLeftPx = chartLeftPx + 2;
  const maxStageLeftPx = Math.max(minStageLeftPx, stageWidthPx - 8);
  return clampNumber(stageX, minStageLeftPx, maxStageLeftPx);
}

function selectSpanChipLocalOffsetPx(
  intervals: readonly LocalSpanInterval[],
  maxLocalRight: number,
  estimatedChipWidthPx: number,
  fallbackOffsetPx: number,
): number {
  const fullFit = intervals.find(
    (seg) => seg.end - seg.start >= estimatedChipWidthPx,
  );
  if (fullFit) {
    return Math.round(fullFit.start);
  }
  const unclippedStarts = intervals.filter(
    (seg) => maxLocalRight - seg.start >= estimatedChipWidthPx,
  );
  if (unclippedStarts.length > 0) {
    return Math.round(unclippedStarts[unclippedStarts.length - 1].start);
  }
  return fallbackOffsetPx;
}

function buildSpanChipTextSpec(
  span: TimelineResolvedSpan,
  measureText: TextWidthMeasurer,
): SpanChipTextSpec {
  const showDuration = !span.hideDuration && Boolean(span.durationLabel);
  const headerText = showDuration
    ? `${span.label} (${span.durationLabel})`
    : span.label;
  // Measures horizontal chip width for 11px bold typography plus 1px borders and 6px horizontal padding (14px total).
  const estimatedChipWidthPx = Math.ceil(
    measureText(headerText, SPAN_CHIP_FONT) + 14,
  );
  return { headerText, estimatedChipWidthPx };
}

function layoutAboveSpanHeaderChip(
  textSpec: SpanChipTextSpec,
  box: SpanBoxGeometry,
  vertical: SpanVerticalBounds,
  verticalStems: readonly VerticalStemSegment[],
  bounds: SpanChipHorizontalBounds,
): SpanHeaderChipLayout {
  const chipStageTopPx = computeAboveChipStageTopPx(vertical.topPx);
  const chipBottomPx = chipStageTopPx + SPAN_CHIP_HEIGHT_PX;
  const alignedStageLeftPx = clampAboveChipStageLeftPx(
    box.leftPx,
    bounds.chartLeftPx,
    bounds.stageWidthPx,
  );
  const defaultRightCeilingPx = bounds.stageWidthPx - 6;
  const stageRightCeilingPx =
    bounds.maxAboveRightStagePx !== undefined
      ? Math.min(defaultRightCeilingPx, bounds.maxAboveRightStagePx)
      : defaultRightCeilingPx;
  const minLocalLeft = 0;
  const maxLocalRight = Math.max(
    minLocalLeft,
    stageRightCeilingPx - alignedStageLeftPx,
  );
  const maxAnchorLocalLeft = Math.min(
    maxLocalRight,
    Math.max(16, box.widthPx - 12),
  );

  const candidateIntervals = findStemFreeSpanIntervals(
    verticalStems,
    alignedStageLeftPx,
    chipStageTopPx,
    chipBottomPx,
    minLocalLeft,
    maxLocalRight,
  );
  const anchoredCandidates = candidateIntervals.filter(
    (seg) => seg.start <= maxAnchorLocalLeft,
  );
  const fallbackOffsetPx =
    anchoredCandidates.length > 0
      ? Math.round(anchoredCandidates[0].start)
      : minLocalLeft;
  const localOffsetPx = selectSpanChipLocalOffsetPx(
    anchoredCandidates,
    maxLocalRight,
    textSpec.estimatedChipWidthPx,
    fallbackOffsetPx,
  );

  const chipStageLeftPx =
    Math.round(
      clampAboveChipStageLeftPx(
        alignedStageLeftPx + localOffsetPx,
        bounds.chartLeftPx,
        bounds.stageWidthPx,
      ) * 10,
    ) / 10;
  const labelLeftPx = Math.round((chipStageLeftPx - box.leftPx) * 10) / 10;
  const chipMaxWidthPx = Math.max(
    12,
    Math.round(stageRightCeilingPx - chipStageLeftPx),
  );

  return {
    headerText: textSpec.headerText,
    isLabelAbove: true,
    labelLeftPx,
    chipStageLeftPx,
    chipStageTopPx,
    chipMaxWidthPx,
  };
}

function layoutInsideSpanHeaderChip(
  textSpec: SpanChipTextSpec,
  box: SpanBoxGeometry,
  vertical: SpanVerticalBounds,
  verticalStems: readonly VerticalStemSegment[],
): SpanHeaderChipLayout {
  const headerBottomPx = vertical.topPx + Math.min(vertical.heightPx, 26);
  const hasLeftHeaderStem =
    box.widthPx >= 48 &&
    (box.coincidentLeft ||
      verticalStems.some(
        (stem) =>
          stem.bottomPx >= vertical.topPx &&
          stem.topPx <= headerBottomPx &&
          stem.x >= box.leftPx - 3 &&
          stem.x <= box.leftPx + 14,
      ));
  const minLocalLeft = hasLeftHeaderStem ? 14 : 6;
  const rightPaddingPx = box.widthPx >= 48 && box.coincidentRight ? 10 : 6;
  const maxLocalRight = Math.max(minLocalLeft, box.widthPx - rightPaddingPx);

  const candidateIntervals = findStemFreeSpanIntervals(
    verticalStems,
    box.leftPx,
    vertical.topPx,
    headerBottomPx,
    minLocalLeft,
    maxLocalRight,
  );
  const labelLeftPx =
    box.widthPx >= 48
      ? selectSpanChipLocalOffsetPx(
          candidateIntervals,
          maxLocalRight,
          textSpec.estimatedChipWidthPx,
          minLocalLeft,
        )
      : minLocalLeft;

  const chipStageLeftPx = Math.round((box.leftPx + labelLeftPx) * 10) / 10;
  const chipStageTopPx =
    vertical.topPx +
    Math.min(4, Math.max(1, Math.floor((vertical.heightPx - 18) / 2)));
  const chipMaxWidthPx = Math.max(12, Math.round(maxLocalRight - labelLeftPx));

  return {
    headerText: textSpec.headerText,
    isLabelAbove: false,
    labelLeftPx,
    chipStageLeftPx,
    chipStageTopPx,
    chipMaxWidthPx,
  };
}

function findNearestRightAboveChipLeftPx(
  placedAboveChips: readonly PlacedAboveSpanChip[],
  curr: PreparedSpanCandidate,
): number | undefined {
  const rightNeighborLefts = placedAboveChips
    .filter(
      (placed) =>
        Math.abs(placed.aboveBandTopPx - curr.aboveBandTopPx) <
          SPAN_CHIP_HEIGHT_PX &&
        placed.chipStageLeftPx > curr.alignedAboveLeftPx,
    )
    .map((placed) => placed.chipStageLeftPx)
    .sort((a, b) => a - b);
  return rightNeighborLefts[0];
}

/**
 * Resolves whether a span's header chip should be positioned above its bounding box rather than inside it.
 */
export function resolveSpanIsLabelAbove(
  span: TimelineResolvedSpan,
  vertical: SpanVerticalBounds,
): boolean {
  if (span.labelPlacement === TimelineSpanLabelPlacement.ABOVE) {
    return true;
  }
  if (span.labelPlacement === TimelineSpanLabelPlacement.INSIDE) {
    return false;
  }
  return (
    vertical.isRowScoped &&
    vertical.heightPx < SPAN_COMPACT_ROW_MAX_HEIGHT_PX &&
    vertical.topPx >= SPAN_ABOVE_CHIP_OFFSET_PX + 2
  );
}

/**
 * Computes header text formatting and obstacle-avoiding chip placement for a timeline span.
 */
export function layoutSpanHeaderChip(
  span: TimelineResolvedSpan,
  box: SpanBoxGeometry,
  vertical: SpanVerticalBounds,
  verticalStems: readonly VerticalStemSegment[],
  bounds: SpanChipHorizontalBounds,
  measureText: TextWidthMeasurer = defaultTextWidthMeasurer,
): SpanHeaderChipLayout {
  const textSpec = buildSpanChipTextSpec(span, measureText);
  if (resolveSpanIsLabelAbove(span, vertical)) {
    return layoutAboveSpanHeaderChip(
      textSpec,
      box,
      vertical,
      verticalStems,
      bounds,
    );
  }
  return layoutInsideSpanHeaderChip(textSpec, box, vertical, verticalStems);
}

/**
 * Builds positioned time-range span ViewModels including vertical bounds, box geometry, and header chips.
 */
export function buildSpanViewModels(
  spans: readonly TimelineResolvedSpan[],
  chartLeftPx: number,
  stageWidthPx: number,
  topBandHeightPx: number,
  stageHeightPx: number,
  rowBoundsById: ReadonlyMap<number, TimelineRowStageBounds>,
  toStageX: StageTimeProjector,
  resolveColors: PaletteColorResolver,
  verticalStems: readonly VerticalStemSegment[],
  measureText: TextWidthMeasurer = defaultTextWidthMeasurer,
): SpanItemViewModel[] {
  const chartTopPx = topBandHeightPx + TIMELINE_HEADER_HEIGHT_PX;
  const candidates: PreparedSpanCandidate[] = [];

  for (const span of spans) {
    const vertical = resolveSpanVerticalBounds(
      span,
      chartTopPx,
      stageHeightPx,
      rowBoundsById,
    );
    if (!vertical) {
      continue;
    }

    const box = resolveSpanBoxGeometry(
      span,
      chartLeftPx,
      stageWidthPx,
      vertical,
      toStageX,
      verticalStems,
    );
    candidates.push({
      index: candidates.length,
      span,
      vertical,
      box,
      isLabelAbove: resolveSpanIsLabelAbove(span, vertical),
      aboveBandTopPx: computeAboveChipStageTopPx(vertical.topPx),
      alignedAboveLeftPx: clampAboveChipStageLeftPx(
        box.leftPx,
        chartLeftPx,
        stageWidthPx,
      ),
    });
  }

  const chipLayouts = new Array<SpanHeaderChipLayout>(candidates.length);
  const aboveCandidates: PreparedSpanCandidate[] = [];

  for (const candidate of candidates) {
    if (candidate.isLabelAbove) {
      aboveCandidates.push(candidate);
    } else {
      chipLayouts[candidate.index] = layoutSpanHeaderChip(
        candidate.span,
        candidate.box,
        candidate.vertical,
        verticalStems,
        { chartLeftPx, stageWidthPx },
        measureText,
      );
    }
  }

  // Resolves above-box chips from rightmost to leftmost so adjacent chips in the same vertical band never overlap.
  aboveCandidates.sort((a, b) => a.alignedAboveLeftPx - b.alignedAboveLeftPx);
  const placedAboveChips: PlacedAboveSpanChip[] = [];
  for (let i = aboveCandidates.length - 1; i >= 0; i--) {
    const curr = aboveCandidates[i];
    const minRightNeighborLeftPx = findNearestRightAboveChipLeftPx(
      placedAboveChips,
      curr,
    );
    const maxAboveRightStagePx =
      minRightNeighborLeftPx !== undefined
        ? minRightNeighborLeftPx - SPAN_ABOVE_CHIP_NEIGHBOR_GAP_PX
        : undefined;
    const chip = layoutSpanHeaderChip(
      curr.span,
      curr.box,
      curr.vertical,
      verticalStems,
      {
        chartLeftPx,
        stageWidthPx,
        maxAboveRightStagePx,
      },
      measureText,
    );
    chipLayouts[curr.index] = chip;
    placedAboveChips.push({
      aboveBandTopPx: curr.aboveBandTopPx,
      chipStageLeftPx: chip.chipStageLeftPx,
    });
  }

  return candidates.map((candidate): SpanItemViewModel => {
    const chip = chipLayouts[candidate.index];
    return {
      id: candidate.span.id,
      headerText: chip.headerText,
      pattern: candidate.span.pattern,
      paletteId: candidate.span.paletteId,
      colors: resolveColors(candidate.span.paletteId),
      isRowScoped: candidate.vertical.isRowScoped,
      isLabelAbove: chip.isLabelAbove,
      showCornerBrackets: candidate.box.showCornerBrackets,
      coincidentLeft: candidate.box.coincidentLeft,
      coincidentRight: candidate.box.coincidentRight,
      labelLeftPx: chip.labelLeftPx,
      chipStageLeftPx: chip.chipStageLeftPx,
      chipStageTopPx: chip.chipStageTopPx,
      chipMaxWidthPx: chip.chipMaxWidthPx,
      leftPx: candidate.box.leftPx,
      topPx: candidate.vertical.topPx,
      widthPx: candidate.box.widthPx,
      heightPx: candidate.vertical.heightPx,
    };
  });
}

/**
 * Computes the complete geometry and layout ViewModel for all timeline annotations, right-side legend, and deck cards.
 */
export function buildTimelineSceneViewModel(
  input: TimelineSceneLayoutInput,
): TimelineSceneViewModel {
  const measureText = input.measureText ?? defaultTextWidthMeasurer;
  const legend: TimelineSceneLegendViewModel =
    input.legend ?? EMPTY_TIMELINE_SCENE_LEGEND;
  const deckPlan =
    input.deckPlan ??
    planExcerptDeckLayout(input.overlay?.excerpts ?? [], measureText);
  const {
    indexPaneWidthPx,
    chartLeftPx,
    chartViewportWidthPx,
    timelineStageWidthPx,
    legendPaneWidthPx,
    stageWidthPx,
  } = resolveSceneHorizontalBounds(
    input.indexPaneWidthPx,
    deckPlan.requiredDeckWidthPx,
    legend.paneWidthPx,
  );
  const toStageX = createStageTimeProjector(
    input.viewportLeftTimeMs,
    chartLeftPx,
    chartViewportWidthPx,
    input.pixelsPerMs,
  );
  const { markers: visibleMarkers, spans: visibleSpans } =
    selectVisibleAnnotations(
      input.overlay,
      input.viewportLeftTimeMs,
      chartViewportWidthPx,
      input.pixelsPerMs,
    );
  const markerPlacements = packMarkerLanes(
    visibleMarkers,
    timelineStageWidthPx,
    toStageX,
    measureText,
  );
  const {
    topBandHeightPx,
    timelineFrameHeightPx,
    stageHeightPx: timelineStageHeightPx,
    rowBoundsList,
    rowBoundsById,
  } = computeStageRowLayout(input.rows, markerPlacements.laneCount);
  const effectiveLegendHeightPx =
    legendPaneWidthPx > 0
      ? Math.max(legend.estimatedHeightPx, input.measuredLegendHeightPx ?? 0)
      : 0;
  const stageHeightPx = Math.max(
    timelineStageHeightPx,
    topBandHeightPx + effectiveLegendHeightPx,
  );
  const resolveColors = createPaletteColorResolver(input.overlay?.palette);

  const markers = buildMarkerViewModels(
    markerPlacements.items,
    topBandHeightPx,
    timelineStageHeightPx,
    rowBoundsById,
    resolveColors,
  );

  const excerpts = input.overlay?.excerpts ?? [];
  const fallbackPinY = topBandHeightPx + TIMELINE_HEADER_HEIGHT_PX + 20;
  const excerptAnchors = buildPreliminaryExcerptAnchors(
    excerpts,
    fallbackPinY,
    stageHeightPx,
    rowBoundsById,
    toStageX,
    measureText,
  );

  const verticalStems: VerticalStemSegment[] = [
    ...collectMarkerVerticalStems(markers),
    ...collectExcerptAnchorVerticalStems(excerptAnchors),
  ];

  const spans = buildSpanViewModels(
    visibleSpans,
    chartLeftPx,
    timelineStageWidthPx,
    topBandHeightPx,
    timelineStageHeightPx,
    rowBoundsById,
    toStageX,
    resolveColors,
    verticalStems,
    measureText,
  );

  const spanChipObstacles = collectSpanChipObstacleRects(spans, measureText);
  const logEventObstacles = collectRowEventObstacleRects(
    input.rowEventTimesMs,
    rowBoundsById,
    toStageX,
  );
  const markerReticleObstacles = collectMarkerReticleObstacleRects(markers);

  const excerptResult = buildExcerptPinsAndDeck(
    excerpts,
    excerptAnchors,
    deckPlan,
    chartLeftPx,
    timelineStageWidthPx,
    stageWidthPx,
    topBandHeightPx,
    timelineStageHeightPx,
    stageHeightPx,
    resolveColors,
    measureText,
    {
      logEventObstacles,
      spanChipObstacles,
      markerReticleObstacles,
      verticalStems,
    },
  );

  const rowHighlightResult = buildRowHighlightViewModels(
    input.overlay?.rowHighlights ?? [],
    Boolean(input.overlay?.dimUnlistedRows),
    indexPaneWidthPx,
    rowBoundsList,
    rowBoundsById,
    resolveColors,
    measureText,
  );

  const overlayObstacles: OverlayRect[] = [
    ...collectExcerptPinObstacleRects(excerptResult.pins),
    ...markerReticleObstacles,
    ...spanChipObstacles,
  ];

  const connectors = buildConnectorViewModels(
    input.overlay?.connectors ?? [],
    topBandHeightPx,
    rowBoundsById,
    toStageX,
    resolveColors,
    chartLeftPx,
    timelineStageWidthPx,
    timelineStageHeightPx,
    measureText,
    overlayObstacles,
  );

  const callouts = buildCalloutViewModels(
    input.overlay?.callouts ?? [],
    chartLeftPx,
    timelineStageWidthPx,
    topBandHeightPx,
    timelineStageHeightPx,
    rowBoundsById,
    toStageX,
    resolveColors,
    measureText,
    overlayObstacles,
  );

  const hasOverlayItems =
    markers.length > 0 ||
    spans.length > 0 ||
    rowHighlightResult.highlights.length > 0 ||
    rowHighlightResult.dimmedMasks.length > 0 ||
    connectors.length > 0 ||
    callouts.length > 0 ||
    excerptResult.pins.length > 0;

  return {
    indexPaneWidthPx,
    chartLeftPx,
    chartViewportWidthPx,
    timelineStageWidthPx,
    legendPaneWidthPx,
    stageWidthPx,
    topBandHeightPx,
    timelineFrameHeightPx,
    timelineStageHeightPx,
    stageHeightPx,
    estimatedTotalHeightPx:
      stageHeightPx + excerptResult.deck.estimatedHeightPx,
    hasOverlayItems,
    markers,
    spans,
    rowHighlights: rowHighlightResult.highlights,
    rowRightInsetsByTimelineId: rowHighlightResult.rowRightInsetsByTimelineId,
    dimmedRowMasks: rowHighlightResult.dimmedMasks,
    connectors,
    callouts,
    excerptPins: excerptResult.pins,
    legend,
    deck: excerptResult.deck,
  };
}

function collectExcerptPinObstacleRects(
  pins: readonly ExcerptPinViewModel[],
): OverlayRect[] {
  const rects: OverlayRect[] = [];
  for (const pin of pins) {
    rects.push(
      padOverlayRect(
        {
          left: pin.pinX - pin.badgeWidthPx / 2,
          top: pin.pinY - pin.badgeHeightPx / 2,
          right: pin.pinX + pin.badgeWidthPx / 2,
          bottom: pin.pinY + pin.badgeHeightPx / 2,
        },
        OVERLAY_OBSTACLE_PAD_PX,
      ),
    );
    rects.push(
      padOverlayRect(
        {
          left: pin.anchorX - pin.reticleRadiusPx,
          top: pin.anchorY - pin.reticleRadiusPx,
          right: pin.anchorX + pin.reticleRadiusPx,
          bottom: pin.anchorY + pin.reticleRadiusPx,
        },
        OVERLAY_OBSTACLE_PAD_PX,
      ),
    );
  }
  return rects;
}

function collectMarkerReticleObstacleRects(
  markers: readonly MarkerItemViewModel[],
): OverlayRect[] {
  const rects: OverlayRect[] = [];
  for (const marker of markers) {
    if (!marker.hasTargetDot) {
      continue;
    }
    rects.push(
      padOverlayRect(
        {
          left: marker.stemX - marker.reticleRadiusPx,
          top: marker.dotY - marker.reticleRadiusPx,
          right: marker.stemX + marker.reticleRadiusPx,
          bottom: marker.dotY + marker.reticleRadiusPx,
        },
        EXCERPT_PIN_PAD_PX,
      ),
    );
  }
  return rects;
}

function collectRowEventObstacleRects(
  rowEventTimesMs: ReadonlyMap<number, readonly number[]> | undefined,
  rowBoundsById: ReadonlyMap<number, TimelineRowStageBounds>,
  toStageX: StageTimeProjector,
): OverlayRect[] {
  if (!rowEventTimesMs || rowEventTimesMs.size === 0) {
    return [];
  }
  const rects: OverlayRect[] = [];
  for (const [timelineId, timesMs] of rowEventTimesMs) {
    const row = rowBoundsById.get(timelineId);
    if (!row || timesMs.length === 0) {
      continue;
    }
    const halfPx =
      resolveEventDiamondHalfSizePx(row.heightPx) + EVENT_OBSTACLE_PAD_PX;
    for (const timeMs of timesMs) {
      const eventX = toStageX(timeMs);
      rects.push({
        left: eventX - halfPx,
        top: row.centerPx - halfPx,
        right: eventX + halfPx,
        bottom: row.centerPx + halfPx,
      });
    }
  }
  return rects;
}

function collectSpanChipObstacleRects(
  spans: readonly SpanItemViewModel[],
  measureText: TextWidthMeasurer,
): OverlayRect[] {
  return spans.map((span) => {
    const measuredWidthPx = Math.min(
      span.chipMaxWidthPx,
      Math.ceil(measureText(span.headerText, SPAN_CHIP_FONT) + 14),
    );
    return padOverlayRect(
      {
        left: span.chipStageLeftPx,
        top: span.chipStageTopPx,
        right: span.chipStageLeftPx + measuredWidthPx,
        bottom: span.chipStageTopPx + SPAN_CHIP_HEIGHT_PX,
      },
      OVERLAY_OBSTACLE_PAD_PX,
    );
  });
}

/**
 * Builds positioned focal subtree highlight bands and dimmed background row masks.
 */
function buildRowHighlightViewModels(
  rowHighlights: readonly TimelineResolvedRowHighlight[],
  dimUnlistedRows: boolean,
  indexPaneWidthPx: number,
  rowBoundsList: readonly TimelineRowStageBounds[],
  rowBoundsById: ReadonlyMap<number, TimelineRowStageBounds>,
  resolveColors: (paletteId: string) => TimelineResolvedPaletteColors,
  measureText: TextWidthMeasurer,
): RowHighlightBuildResult {
  const highlights: RowHighlightBandViewModel[] = [];
  const highlightedRowIndices = new Set<number>();
  const rowRightInsetsByTimelineId = new Map<number, number>();

  for (const rh of rowHighlights) {
    const matchedRows: TimelineRowStageBounds[] = [];
    const seenIndices = new Set<number>();
    for (const tid of rh.timelineIds) {
      const bounds = rowBoundsById.get(tid);
      if (bounds && !seenIndices.has(bounds.index)) {
        seenIndices.add(bounds.index);
        matchedRows.push(bounds);
        highlightedRowIndices.add(bounds.index);
      }
    }
    if (matchedRows.length === 0) {
      continue;
    }
    matchedRows.sort((a, b) => a.index - b.index);

    let runStart = matchedRows[0];
    let runEnd = matchedRows[0];
    let runCount = 0;
    const colors = resolveColors(rh.paletteId);

    const flushRun = (): void => {
      const roleLabel = runCount === 0 ? (rh.roleLabel?.trim() ?? '') : '';
      const badgeTopPx = Math.max(
        1,
        Math.round((runStart.heightPx - ROLE_BADGE_HEIGHT_PX) / 2),
      );
      if (roleLabel) {
        const insetPx = calculateRoleBadgeRowRightInsetPx(
          roleLabel,
          measureText,
        );
        rowRightInsetsByTimelineId.set(
          runStart.id,
          Math.max(rowRightInsetsByTimelineId.get(runStart.id) ?? 0, insetPx),
        );
      }
      highlights.push({
        id: `${rh.id}-run-${runCount}`,
        roleLabel,
        paletteId: rh.paletteId,
        colors,
        topPx: runStart.topPx,
        heightPx: runEnd.bottomPx - runStart.topPx,
        badgeTopPx,
        badgeRightX: indexPaneWidthPx - ROLE_BADGE_RIGHT_INSET_PX,
      });
      runCount++;
    };

    for (let i = 1; i < matchedRows.length; i++) {
      const curr = matchedRows[i];
      if (curr.index === runEnd.index + 1) {
        runEnd = curr;
      } else if (curr.index > runEnd.index + 1) {
        flushRun();
        runStart = curr;
        runEnd = curr;
      }
    }
    flushRun();
  }

  const dimmedMasks: DimmedRowMaskViewModel[] = [];
  if (dimUnlistedRows && highlightedRowIndices.size > 0) {
    let maskStart: TimelineRowStageBounds | null = null;
    let maskEnd: TimelineRowStageBounds | null = null;
    let maskCount = 0;

    for (const bounds of rowBoundsList) {
      if (!highlightedRowIndices.has(bounds.index)) {
        if (!maskStart) {
          maskStart = bounds;
        }
        maskEnd = bounds;
      } else if (maskStart && maskEnd) {
        dimmedMasks.push({
          id: `dim-mask-${maskCount++}`,
          topPx: maskStart.topPx,
          heightPx: maskEnd.bottomPx - maskStart.topPx,
        });
        maskStart = null;
        maskEnd = null;
      }
    }
    if (maskStart && maskEnd) {
      dimmedMasks.push({
        id: `dim-mask-${maskCount}`,
        topPx: maskStart.topPx,
        heightPx: maskEnd.bottomPx - maskStart.topPx,
      });
    }
  }

  return { highlights, dimmedMasks, rowRightInsetsByTimelineId };
}

function formatConnectorArrowHead(
  toX: number,
  toY: number,
  angleRad: number,
): string {
  const baseCenterX = toX - Math.cos(angleRad) * 8;
  const baseCenterY = toY - Math.sin(angleRad) * 8;
  const perpX = -Math.sin(angleRad) * 4.5;
  const perpY = Math.cos(angleRad) * 4.5;
  const p1X = Math.round((baseCenterX + perpX) * 10) / 10;
  const p1Y = Math.round((baseCenterY + perpY) * 10) / 10;
  const p2X = Math.round((baseCenterX - perpX) * 10) / 10;
  const p2Y = Math.round((baseCenterY - perpY) * 10) / 10;
  return `${toX},${toY} ${p1X},${p1Y} ${p2X},${p2Y}`;
}

/**
 * Computes SVG cubic Bezier curve geometry and arrowhead for curved connectors.
 */
export function buildCurveConnectorPath(
  fromX: number,
  fromY: number,
  toX: number,
  toY: number,
): ConnectorPathGeometry {
  const midX = (fromX + toX) / 2;
  const svgPath = `M ${fromX} ${fromY} C ${midX} ${fromY}, ${midX} ${toY}, ${toX} ${toY}`;
  const hasArrowHead = fromX !== toX || fromY !== toY;
  let arrowHeadPoints = '';
  if (hasArrowHead) {
    // Evaluates cubic Bezier chord direction near t = 0.85 so wide S-curves and vertical curves orient smoothly.
    const angleRad = Math.atan2((toY - fromY) * 0.312, toX - fromX);
    arrowHeadPoints = formatConnectorArrowHead(toX, toY, angleRad);
  }
  return {
    svgPath,
    hasArrowHead,
    arrowHeadPoints,
    labelCenterX: midX,
    labelCenterY: (fromY + toY) / 2,
  };
}

/**
 * Computes SVG orthogonal stepped line geometry and arrowhead for stepped connectors.
 */
export function buildStepConnectorPath(
  fromX: number,
  fromY: number,
  toX: number,
  toY: number,
): ConnectorPathGeometry {
  const midX = (fromX + toX) / 2;
  const svgPath = `M ${fromX} ${fromY} L ${midX} ${fromY} L ${midX} ${toY} L ${toX} ${toY}`;
  const hasArrowHead = fromX !== toX || fromY !== toY;
  let arrowHeadPoints = '';
  if (hasArrowHead) {
    const angleRad =
      midX !== toX ? Math.atan2(0, toX - midX) : Math.atan2(toY - fromY, 0);
    arrowHeadPoints = formatConnectorArrowHead(toX, toY, angleRad);
  }
  return {
    svgPath,
    hasArrowHead,
    arrowHeadPoints,
    labelCenterX: midX,
    labelCenterY: (fromY + toY) / 2,
  };
}

/**
 * Computes SVG horizontal bar and boundary tick mark geometry for duration caliper connectors.
 */
export function buildCaliperConnectorPath(
  fromX: number,
  fromY: number,
  toX: number,
  toY: number,
  chartTopPx: number,
): ConnectorPathGeometry {
  const midX = (fromX + toX) / 2;
  const caliperY = Math.max(chartTopPx + 10, Math.min(fromY, toY) - 12);
  const svgPath = `M ${fromX} ${caliperY - 5} L ${fromX} ${caliperY + 5} M ${toX} ${caliperY - 5} L ${toX} ${caliperY + 5} M ${fromX} ${caliperY} L ${toX} ${caliperY}`;
  return {
    svgPath,
    hasArrowHead: false,
    arrowHeadPoints: '',
    labelCenterX: midX,
    labelCenterY: caliperY - 12,
  };
}

/**
 * Dispatches connector geometry calculation by style and returns positioned path data.
 */
export function resolveConnectorPathGeometry(
  style: TimelineConnectorStyle,
  fromX: number,
  fromY: number,
  toX: number,
  toY: number,
  chartTopPx: number,
): ConnectorPathGeometry {
  switch (style) {
    case TimelineConnectorStyle.CURVE:
      return buildCurveConnectorPath(fromX, fromY, toX, toY);
    case TimelineConnectorStyle.STEP:
      return buildStepConnectorPath(fromX, fromY, toX, toY);
    case TimelineConnectorStyle.CALIPER:
      return buildCaliperConnectorPath(fromX, fromY, toX, toY, chartTopPx);
    default:
      return unreachable(style);
  }
}

function measureConnectorChipWidthPx(
  badge: string,
  label: string,
  measureText: TextWidthMeasurer,
): number {
  const badgeWidthPx = badge
    ? measureText(badge, CONNECTOR_BADGE_FONT) + 10
    : 0;
  const labelWidthPx = label ? measureText(label, CONNECTOR_LABEL_FONT) : 0;
  const gapPx = badge && label ? 4 : 0;
  return Math.ceil(badgeWidthPx + labelWidthPx + gapPx + 16);
}

function resolveConnectorChipCenter(
  preferredX: number,
  preferredY: number,
  chipWidthPx: number,
  chartLeftPx: number,
  stageWidthPx: number,
  chartTopPx: number,
  stageHeightPx: number,
  obstacles: readonly OverlayRect[],
): { centerX: number; centerY: number; rect: OverlayRect } {
  const halfW = chipWidthPx / 2;
  const halfH = CONNECTOR_CHIP_HEIGHT_PX / 2;
  const minX = chartLeftPx + halfW + 4;
  const maxX = Math.max(minX, stageWidthPx - halfW - 4);
  const minY = chartTopPx + halfH + 2;
  const maxY = Math.max(minY, stageHeightPx - halfH - 2);
  const offsets: readonly (readonly [number, number])[] = [
    [0, 0],
    [0, -22],
    [0, 22],
    [0, -44],
    [0, 44],
    [-36, -22],
    [36, -22],
    [-36, 22],
    [36, 22],
    [0, -66],
    [0, 66],
  ];

  let bestX = clampNumber(preferredX, minX, maxX);
  let bestY = clampNumber(preferredY, minY, maxY);
  let bestRect: OverlayRect = {
    left: bestX - halfW,
    top: bestY - halfH,
    right: bestX + halfW,
    bottom: bestY + halfH,
  };
  let bestOverlap = Number.POSITIVE_INFINITY;

  for (const [dx, dy] of offsets) {
    const cx = Math.round(clampNumber(preferredX + dx, minX, maxX) * 10) / 10;
    const cy = Math.round(clampNumber(preferredY + dy, minY, maxY) * 10) / 10;
    const rect: OverlayRect = {
      left: cx - halfW,
      top: cy - halfH,
      right: cx + halfW,
      bottom: cy + halfH,
    };
    const overlap = totalOverlapArea(rect, obstacles);
    if (overlap < bestOverlap) {
      bestOverlap = overlap;
      bestX = cx;
      bestY = cy;
      bestRect = rect;
      if (overlap === 0) {
        break;
      }
    }
  }

  return { centerX: bestX, centerY: bestY, rect: bestRect };
}

/**
 * Builds positioned connector and duration caliper ViewModels for causal relationship lines.
 */
export function buildConnectorViewModels(
  connectors: readonly TimelineResolvedConnector[],
  topBandHeightPx: number,
  rowBoundsById: ReadonlyMap<number, TimelineRowStageBounds>,
  toStageX: (timeMs: number) => number,
  resolveColors: (paletteId: string) => TimelineResolvedPaletteColors,
  chartLeftPx = 0,
  stageWidthPx = Number.POSITIVE_INFINITY,
  stageHeightPx = Number.POSITIVE_INFINITY,
  measureText: TextWidthMeasurer = defaultTextWidthMeasurer,
  obstacles: OverlayRect[] = [],
): ConnectorItemViewModel[] {
  const chartTopPx = topBandHeightPx + TIMELINE_HEADER_HEIGHT_PX;
  const defaultY = chartTopPx + 24;
  const result: ConnectorItemViewModel[] = [];

  for (const conn of connectors) {
    if (
      (conn.fromTimelineId !== undefined &&
        !rowBoundsById.has(conn.fromTimelineId)) ||
      (conn.toTimelineId !== undefined && !rowBoundsById.has(conn.toTimelineId))
    ) {
      continue;
    }

    const fromX = toStageX(conn.fromTimeMs);
    const toX = toStageX(conn.toTimeMs);
    const fromY =
      conn.fromTimelineId !== undefined
        ? (rowBoundsById.get(conn.fromTimelineId)?.centerPx ?? defaultY)
        : defaultY;
    const toY =
      conn.toTimelineId !== undefined
        ? (rowBoundsById.get(conn.toTimelineId)?.centerPx ?? fromY)
        : fromY;

    const geometry = resolveConnectorPathGeometry(
      conn.style,
      fromX,
      fromY,
      toX,
      toY,
      chartTopPx,
    );

    const badge = conn.badge ?? '';
    const label = conn.label ?? '';
    let labelCenterX = geometry.labelCenterX;
    let labelCenterY = geometry.labelCenterY;

    if (
      (badge || label) &&
      Number.isFinite(stageWidthPx) &&
      Number.isFinite(stageHeightPx)
    ) {
      const chipWidthPx = measureConnectorChipWidthPx(
        badge,
        label,
        measureText,
      );
      const placed = resolveConnectorChipCenter(
        labelCenterX,
        labelCenterY,
        chipWidthPx,
        chartLeftPx,
        stageWidthPx,
        chartTopPx,
        stageHeightPx,
        obstacles,
      );
      labelCenterX = placed.centerX;
      labelCenterY = placed.centerY;
      obstacles.push(padOverlayRect(placed.rect, OVERLAY_OBSTACLE_PAD_PX));
    }

    result.push({
      id: conn.id,
      badge,
      label,
      style: conn.style,
      paletteId: conn.paletteId,
      colors: resolveColors(conn.paletteId),
      svgPath: geometry.svgPath,
      hasArrowHead: geometry.hasArrowHead,
      arrowHeadPoints: geometry.arrowHeadPoints,
      labelCenterX,
      labelCenterY,
    });
  }

  return result;
}

type ConcreteCalloutPlacement = Exclude<
  TimelineCalloutPlacement,
  TimelineCalloutPlacement.AUTO
>;

interface CalloutCandidateLayout {
  readonly cardLeftPx: number;
  readonly cardTopPx: number;
  readonly attachX: number;
  readonly attachY: number;
  readonly rect: OverlayRect;
}

function computeCalloutCandidate(
  placement: ConcreteCalloutPlacement,
  verticalOffsetPx: number,
  anchorX: number,
  anchorY: number,
  cardWidthPx: number,
  cardHeightPx: number,
  leaderGapPx: number,
  minLeft: number,
  maxLeft: number,
  minTop: number,
  maxTop: number,
): CalloutCandidateLayout {
  let cardLeftPx: number;
  let cardTopPx: number;
  let attachX: number;
  let attachY: number;

  switch (placement) {
    case TimelineCalloutPlacement.LEFT:
    case TimelineCalloutPlacement.RIGHT: {
      const desiredLeft =
        placement === TimelineCalloutPlacement.LEFT
          ? anchorX - leaderGapPx - cardWidthPx
          : anchorX + leaderGapPx;
      cardLeftPx = Math.round(clampNumber(desiredLeft, minLeft, maxLeft));
      cardTopPx = Math.round(
        clampNumber(
          anchorY - cardHeightPx / 2 + verticalOffsetPx,
          minTop,
          maxTop,
        ),
      );
      attachX = clampNumber(anchorX, cardLeftPx, cardLeftPx + cardWidthPx);
      attachY = cardTopPx + cardHeightPx / 2;
      break;
    }
    case TimelineCalloutPlacement.ABOVE:
    case TimelineCalloutPlacement.BELOW: {
      const desiredTop =
        placement === TimelineCalloutPlacement.ABOVE
          ? anchorY - leaderGapPx - cardHeightPx + verticalOffsetPx
          : anchorY + leaderGapPx + verticalOffsetPx;
      cardLeftPx = Math.round(
        clampNumber(anchorX - cardWidthPx / 2, minLeft, maxLeft),
      );
      cardTopPx = Math.round(clampNumber(desiredTop, minTop, maxTop));
      attachX = clampNumber(
        anchorX,
        cardLeftPx + 8,
        cardLeftPx + cardWidthPx - 8,
      );
      attachY =
        placement === TimelineCalloutPlacement.ABOVE
          ? cardTopPx + cardHeightPx
          : cardTopPx;
      break;
    }
    default:
      return unreachable(placement);
  }

  return {
    cardLeftPx,
    cardTopPx,
    attachX,
    attachY,
    rect: {
      left: cardLeftPx,
      top: cardTopPx,
      right: cardLeftPx + cardWidthPx,
      bottom: cardTopPx + cardHeightPx,
    },
  };
}

function buildCalloutPlacementOrder(
  requested: TimelineCalloutPlacement,
  anchorX: number,
  cardWidthPx: number,
  leaderGapPx: number,
  chartLeftPx: number,
  stageWidthPx: number,
): readonly (readonly [ConcreteCalloutPlacement, number])[] {
  if (requested !== TimelineCalloutPlacement.AUTO) {
    const opposite: ConcreteCalloutPlacement =
      requested === TimelineCalloutPlacement.RIGHT
        ? TimelineCalloutPlacement.LEFT
        : requested === TimelineCalloutPlacement.LEFT
          ? TimelineCalloutPlacement.RIGHT
          : requested === TimelineCalloutPlacement.ABOVE
            ? TimelineCalloutPlacement.BELOW
            : TimelineCalloutPlacement.ABOVE;
    return [
      [requested, 0],
      [requested, -28],
      [requested, 28],
      [requested, -56],
      [requested, 56],
      [opposite, 0],
      [opposite, -28],
      [opposite, 28],
    ];
  }

  const fitsRight = anchorX + leaderGapPx + cardWidthPx <= stageWidthPx - 10;
  const fitsLeft = anchorX - leaderGapPx - cardWidthPx >= chartLeftPx + 10;
  const primary: ConcreteCalloutPlacement = fitsRight
    ? TimelineCalloutPlacement.RIGHT
    : fitsLeft
      ? TimelineCalloutPlacement.LEFT
      : TimelineCalloutPlacement.ABOVE;
  const secondary: ConcreteCalloutPlacement =
    primary === TimelineCalloutPlacement.RIGHT
      ? TimelineCalloutPlacement.LEFT
      : TimelineCalloutPlacement.RIGHT;

  return [
    [primary, 0],
    [secondary, 0],
    [TimelineCalloutPlacement.ABOVE, 0],
    [TimelineCalloutPlacement.BELOW, 0],
    [primary, -28],
    [primary, 28],
    [secondary, -28],
    [secondary, 28],
    [primary, -56],
    [primary, 56],
    [TimelineCalloutPlacement.ABOVE, -28],
    [TimelineCalloutPlacement.BELOW, 28],
  ];
}

/**
 * Builds positioned inline callout cards and leader lines for pinned events with collision avoidance.
 */
function buildCalloutViewModels(
  callouts: readonly TimelineResolvedCallout[],
  chartLeftPx: number,
  stageWidthPx: number,
  topBandHeightPx: number,
  stageHeightPx: number,
  rowBoundsById: ReadonlyMap<number, TimelineRowStageBounds>,
  toStageX: (timeMs: number) => number,
  resolveColors: (paletteId: string) => TimelineResolvedPaletteColors,
  measureText: TextWidthMeasurer,
  obstacles: OverlayRect[],
): CalloutItemViewModel[] {
  const chartTopPx = topBandHeightPx + TIMELINE_HEADER_HEIGHT_PX;
  const cardHeightPx = 24;
  const leaderGapPx = 18;
  const minTop = chartTopPx + 4;
  const maxTop = Math.max(minTop, stageHeightPx - cardHeightPx - 4);
  const maxCalloutWidthPx = Math.min(
    440,
    Math.max(160, Math.floor((stageWidthPx - chartLeftPx) * 0.45)),
  );
  const result: CalloutItemViewModel[] = [];

  for (const callout of callouts) {
    if (
      callout.timelineId !== undefined &&
      !rowBoundsById.has(callout.timelineId)
    ) {
      continue;
    }

    const anchorX = toStageX(callout.timeMs);
    const anchorY =
      callout.timelineId !== undefined
        ? (rowBoundsById.get(callout.timelineId)?.centerPx ?? chartTopPx + 24)
        : chartTopPx + 24;
    const cardWidthPx = clampNumber(
      Math.ceil(measureText(callout.label, CALLOUT_LABEL_FONT) + 22),
      88,
      maxCalloutWidthPx,
    );
    const minLeft = chartLeftPx + 6;
    const maxLeft = Math.max(minLeft, stageWidthPx - cardWidthPx - 8);

    const candidates = buildCalloutPlacementOrder(
      callout.placement,
      anchorX,
      cardWidthPx,
      leaderGapPx,
      chartLeftPx,
      stageWidthPx,
    );

    let chosen: CalloutCandidateLayout | null = null;
    let bestOverlap = Number.POSITIVE_INFINITY;
    for (const [placement, dy] of candidates) {
      const candidate = computeCalloutCandidate(
        placement,
        dy,
        anchorX,
        anchorY,
        cardWidthPx,
        cardHeightPx,
        leaderGapPx,
        minLeft,
        maxLeft,
        minTop,
        maxTop,
      );
      const overlap = totalOverlapArea(candidate.rect, obstacles);
      if (overlap < bestOverlap) {
        bestOverlap = overlap;
        chosen = candidate;
        if (overlap === 0) {
          break;
        }
      }
    }

    const placed = chosen!;
    obstacles.push(padOverlayRect(placed.rect, OVERLAY_OBSTACLE_PAD_PX));

    result.push({
      id: callout.id,
      label: callout.label,
      dashed: Boolean(callout.dashed),
      paletteId: callout.paletteId,
      colors: resolveColors(callout.paletteId),
      anchorX,
      anchorY,
      leaderPath: `M ${anchorX} ${anchorY} L ${placed.attachX} ${placed.attachY}`,
      cardLeftPx: placed.cardLeftPx,
      cardTopPx: placed.cardTopPx,
      cardWidthPx,
      cardHeightPx,
      jumpTarget: buildJumpTarget(
        callout.timelineId,
        callout.revisionIndex,
        callout.logId,
      ),
    });
  }

  return result;
}

interface PreliminaryExcerptTether {
  readonly cardId: string;
  readonly badge: string;
  readonly paletteId: string;
  readonly colors: TimelineResolvedPaletteColors;
  readonly pinX: number;
  readonly colIndex: number;
  readonly gridRowIndex: number;
}

interface PreliminaryExcerptAnchor {
  readonly index: number;
  readonly excerpt: TimelineResolvedExcerptCard;
  readonly anchorX: number;
  readonly anchorY: number;
  readonly rowTopPx: number;
  readonly rowBottomPx: number;
  readonly reticleRadiusPx: number;
  readonly widthPx: number;
  readonly stemTopPx: number;
  readonly stemHeightPx: number;
}

interface PreliminaryExcerptPin extends PreliminaryExcerptAnchor {
  pinX: number;
  pinY: number;
}

interface ExcerptFlagPlacementContext {
  readonly logEventObstacles: readonly OverlayRect[];
  readonly spanChipObstacles: readonly OverlayRect[];
  readonly markerReticleObstacles: readonly OverlayRect[];
  readonly verticalStems: readonly VerticalStemSegment[];
}

function measureExcerptPinWidthPx(
  badge: string,
  measureText: TextWidthMeasurer,
): number {
  return Math.max(
    EXCERPT_PIN_MIN_WIDTH_PX,
    Math.ceil(measureText(badge, EXCERPT_PIN_BADGE_FONT) + 14),
  );
}

function roundTenth(value: number): number {
  return Math.round(value * 10) / 10;
}

/**
 * Computes true anchor coordinates, hollow reticle radii, and vertical drop stems for visible excerpt pins before flag offset placement.
 */
function buildPreliminaryExcerptAnchors(
  excerpts: readonly TimelineResolvedExcerptCard[],
  fallbackPinY: number,
  stageHeightPx: number,
  rowBoundsById: ReadonlyMap<number, TimelineRowStageBounds>,
  toStageX: (timeMs: number) => number,
  measureText: TextWidthMeasurer,
): PreliminaryExcerptAnchor[] {
  return excerpts.map((excerpt, index) => {
    const row = rowBoundsById.get(excerpt.timelineId);
    const anchorX = toStageX(excerpt.timeMs);
    const anchorY = row?.centerPx ?? fallbackPinY;
    const rowHeightPx = row?.heightPx ?? BASE_ROW_HEIGHT;
    const rowTopPx = row?.topPx ?? anchorY - rowHeightPx / 2;
    const rowBottomPx = row?.bottomPx ?? anchorY + rowHeightPx / 2;
    const reticleRadiusPx = resolveTargetReticleRadiusPx(rowHeightPx);
    const widthPx = measureExcerptPinWidthPx(excerpt.badge, measureText);
    const stemTopPx = Math.min(
      stageHeightPx,
      roundTenth(anchorY + reticleRadiusPx),
    );
    const stemHeightPx = Math.max(0, roundTenth(stageHeightPx - stemTopPx));
    return {
      index,
      excerpt,
      anchorX,
      anchorY,
      rowTopPx,
      rowBottomPx,
      reticleRadiusPx,
      widthPx,
      stemTopPx,
      stemHeightPx,
    };
  });
}

function buildExcerptFlagCandidateOffsets(
  reticleRadiusPx: number,
  badgeWidthPx: number,
  badgeHeightPx: number,
): readonly (readonly [number, number])[] {
  const halfW = badgeWidthPx / 2;
  const halfH = badgeHeightPx / 2;
  const dxNear = Math.round(reticleRadiusPx + halfW + 6);
  const dyNear = Math.round(reticleRadiusPx + halfH + 4);
  const dxMid = dxNear + 24;
  const dxFar = dxNear + 48;
  const dyFar = dyNear + 22;
  const dyVertical = Math.round(reticleRadiusPx + halfH + 7);
  const dxSameRow = Math.round(reticleRadiusPx + halfW + 10);

  return [
    // Ring 1: tight diagonal quadrants around the reticle (NE, NW, SE, SW).
    [dxNear, -dyNear],
    [-dxNear, -dyNear],
    [dxNear, dyNear],
    [-dxNear, dyNear],
    // Ring 2: horizontally shifted upper/lower positions to dodge adjacent-row log diamonds.
    [dxMid, -dyNear],
    [-dxMid, -dyNear],
    [dxMid, dyNear],
    [-dxMid, dyNear],
    // Ring 3: pure vertical above/below positions aligned to the timestamp column.
    [0, -dyVertical],
    [0, dyVertical],
    // Ring 4: stepped one vertical band further when immediate neighboring rows are packed.
    [dxNear, -dyFar],
    [-dxNear, -dyFar],
    [dxNear, dyFar],
    [-dxNear, dyFar],
    // Ring 5: extended horizontal fan for tightly co-located multi-pin clusters.
    [dxFar, -dyNear],
    [-dxFar, -dyNear],
    [dxFar, dyNear],
    [-dxFar, dyNear],
    [dxMid, -dyFar],
    [-dxMid, -dyFar],
    [dxMid, dyFar],
    [-dxMid, dyFar],
    // Ring 6: same-row horizontal fallbacks for single-row charts with tight vertical clamping.
    [dxSameRow, 0],
    [-dxSameRow, 0],
    [dxSameRow + 36, 0],
    [-(dxSameRow + 36), 0],
  ];
}

function countStemCrossings(
  rect: OverlayRect,
  verticalStems: readonly VerticalStemSegment[],
): number {
  let count = 0;
  for (const stem of verticalStems) {
    if (
      stem.x >= rect.left &&
      stem.x <= rect.right &&
      stem.bottomPx >= rect.top &&
      stem.topPx <= rect.bottom
    ) {
      count++;
    }
  }
  return count;
}

/**
 * Places compact offset flag badges around each excerpt's hollow reticle while avoiding log diamonds, reticles, span chips, and sibling badges.
 */
function resolveExcerptPinPositions(
  anchors: readonly PreliminaryExcerptAnchor[],
  chartLeftPx: number,
  timelineStageWidthPx: number,
  chartTopPx: number,
  timelineStageHeightPx: number,
  context: ExcerptFlagPlacementContext,
): PreliminaryExcerptPin[] {
  const entries: PreliminaryExcerptPin[] = anchors.map((anchor) => ({
    ...anchor,
    pinX: anchor.anchorX,
    pinY: anchor.anchorY,
  }));

  const reticleObstacles: OverlayRect[] = [
    ...context.markerReticleObstacles,
    ...entries.map((entry) =>
      padOverlayRect(
        {
          left: entry.anchorX - entry.reticleRadiusPx,
          top: entry.anchorY - entry.reticleRadiusPx,
          right: entry.anchorX + entry.reticleRadiusPx,
          bottom: entry.anchorY + entry.reticleRadiusPx,
        },
        EXCERPT_PIN_PAD_PX,
      ),
    ),
  ];

  const placedBadgeObstacles: OverlayRect[] = [];
  const ordered = [...entries].sort(
    (a, b) =>
      a.anchorX - b.anchorX || a.anchorY - b.anchorY || a.index - b.index,
  );

  const halfH = EXCERPT_PIN_HEIGHT_PX / 2;
  const minCenterY = chartTopPx + halfH + 2;
  const maxCenterY = Math.max(minCenterY, timelineStageHeightPx - halfH - 2);

  for (const entry of ordered) {
    const halfW = entry.widthPx / 2;
    const minCenterX = chartLeftPx + halfW + EXCERPT_PIN_EDGE_MARGIN_PX;
    const maxCenterX = Math.max(
      minCenterX,
      timelineStageWidthPx - halfW - EXCERPT_PIN_EDGE_MARGIN_PX,
    );
    const targetRowBand: OverlayRect = {
      left: chartLeftPx,
      top: entry.rowTopPx,
      right: timelineStageWidthPx,
      bottom: entry.rowBottomPx,
    };
    const candidates = buildExcerptFlagCandidateOffsets(
      entry.reticleRadiusPx,
      entry.widthPx,
      EXCERPT_PIN_HEIGHT_PX,
    );

    let bestX = 0;
    let bestY = 0;
    let bestRect: OverlayRect = { left: 0, top: 0, right: 0, bottom: 0 };
    let bestScore = Number.POSITIVE_INFINITY;

    for (let cIdx = 0; cIdx < candidates.length; cIdx++) {
      const [dx, dy] = candidates[cIdx];
      const cx = roundTenth(
        clampNumber(entry.anchorX + dx, minCenterX, maxCenterX),
      );
      const cy = roundTenth(
        clampNumber(entry.anchorY + dy, minCenterY, maxCenterY),
      );
      const rect: OverlayRect = {
        left: cx - halfW,
        top: cy - halfH,
        right: cx + halfW,
        bottom: cy + halfH,
      };
      const hardOverlap =
        totalOverlapArea(rect, reticleObstacles) +
        totalOverlapArea(rect, placedBadgeObstacles);
      const logOverlap = totalOverlapArea(rect, context.logEventObstacles);
      const spanOverlap = totalOverlapArea(rect, context.spanChipObstacles);
      const stemCrossings = countStemCrossings(rect, context.verticalStems);
      const targetRowOverlap = rectOverlapArea(rect, targetRowBand);
      const dist = Math.hypot(cx - entry.anchorX, cy - entry.anchorY);

      const score =
        hardOverlap * FLAG_WEIGHT_HARD_OVERLAP +
        logOverlap * FLAG_WEIGHT_LOG_OVERLAP +
        spanOverlap * FLAG_WEIGHT_OVERLAY_OVERLAP +
        stemCrossings * FLAG_WEIGHT_STEM_CROSSING +
        targetRowOverlap * FLAG_WEIGHT_TARGET_ROW +
        dist * FLAG_WEIGHT_DISTANCE +
        cIdx * FLAG_WEIGHT_PREFERENCE;

      if (score < bestScore) {
        bestScore = score;
        bestX = cx;
        bestY = cy;
        bestRect = rect;
      }
    }

    entry.pinX = bestX;
    entry.pinY = bestY;
    placedBadgeObstacles.push(padOverlayRect(bestRect, EXCERPT_PIN_PAD_PX));
  }

  return entries;
}

/**
 * Builds the SVG leader path from the hollow reticle outer perimeter to the offset flag badge center so the reticle interior remains clear.
 */
function buildExcerptLeaderPath(
  anchorX: number,
  anchorY: number,
  reticleRadiusPx: number,
  pinX: number,
  pinY: number,
): string {
  const dx = pinX - anchorX;
  const dy = pinY - anchorY;
  const dist = Math.hypot(dx, dy);
  const rimOffset = Math.min(reticleRadiusPx, dist);
  const startX = roundTenth(anchorX + (dx / dist) * rimOffset);
  const startY = roundTenth(anchorY + (dy / dist) * rimOffset);
  return `M ${startX} ${startY} L ${pinX} ${pinY}`;
}

interface PathPoint2D {
  readonly x: number;
  readonly y: number;
}

function buildRoundedOrthogonalPath(
  rawPoints: readonly PathPoint2D[],
  cornerRadiusPx: number,
): string {
  const points: PathPoint2D[] = [];
  for (const pt of rawPoints) {
    const prev = points[points.length - 1];
    if (
      !prev ||
      Math.abs(prev.x - pt.x) > 0.2 ||
      Math.abs(prev.y - pt.y) > 0.2
    ) {
      points.push(pt);
    }
  }
  if (points.length === 0) {
    return '';
  }
  if (points.length === 1) {
    return `M ${roundTenth(points[0].x)} ${roundTenth(points[0].y)}`;
  }

  const cmds: string[] = [
    `M ${roundTenth(points[0].x)} ${roundTenth(points[0].y)}`,
  ];
  for (let i = 1; i < points.length - 1; i++) {
    const prev = points[i - 1];
    const curr = points[i];
    const next = points[i + 1];
    const dx1 = curr.x - prev.x;
    const dy1 = curr.y - prev.y;
    const dx2 = next.x - curr.x;
    const dy2 = next.y - curr.y;
    const len1 = Math.hypot(dx1, dy1);
    const len2 = Math.hypot(dx2, dy2);
    if (len1 < 0.5 || len2 < 0.5) {
      continue;
    }
    const radius = Math.min(cornerRadiusPx, len1 / 2, len2 / 2);
    const enterX = curr.x - (dx1 / len1) * radius;
    const enterY = curr.y - (dy1 / len1) * radius;
    const exitX = curr.x + (dx2 / len2) * radius;
    const exitY = curr.y + (dy2 / len2) * radius;
    cmds.push(`L ${roundTenth(enterX)} ${roundTenth(enterY)}`);
    cmds.push(
      `Q ${roundTenth(curr.x)} ${roundTenth(curr.y)}, ${roundTenth(exitX)} ${roundTenth(exitY)}`,
    );
  }
  const last = points[points.length - 1];
  cmds.push(`L ${roundTenth(last.x)} ${roundTenth(last.y)}`);
  return cmds.join(' ');
}

/**
 * Computes planned vertical gutter X coordinates (outer edges and inter-column gaps) for multi-row evidence decks.
 */
export function computeDeckGutterXs(
  columns: number,
  stageWidthPx: number,
): number[] {
  if (columns <= 0) {
    return [];
  }
  const usableWidthPx =
    stageWidthPx - DECK_GRID_PADDING_PX * 2 - (columns - 1) * DECK_GRID_GAP_PX;
  const colWidthPx = usableWidthPx / columns;
  const gutters: number[] = [roundTenth(DECK_GRID_PADDING_PX / 2)];
  for (let c = 0; c < columns - 1; c++) {
    const gapCenterX =
      DECK_GRID_PADDING_PX +
      (c + 1) * colWidthPx +
      c * DECK_GRID_GAP_PX +
      DECK_GRID_GAP_PX / 2;
    gutters.push(roundTenth(gapCenterX));
  }
  gutters.push(roundTenth(stageWidthPx - DECK_GRID_PADDING_PX / 2));
  return gutters;
}

/**
 * Computes an SVG tether path connecting a timeline drop-stem X coordinate to a deck card's top-center anchor,
 * routing row-2+ cards through inter-card vertical gutters and the horizontal row gap so leaders never dead-end behind row-1 cards.
 */
export function buildExcerptTetherSvgPath(
  pinX: number,
  cardAnchorX: number,
  cardAnchorY: number,
  routing?: ExcerptTetherRoutingOptions,
): string {
  const safeAnchorY = Math.max(DECK_TETHER_STRIP_HEIGHT_PX, cardAnchorY);
  if (
    safeAnchorY > DECK_TETHER_STRIP_HEIGHT_PX + 12 &&
    routing &&
    routing.gutterXs.length > 0
  ) {
    const targetMidX = (pinX + cardAnchorX) / 2;
    let bestGutterX = routing.gutterXs[0];
    let bestDist = Math.abs(bestGutterX - targetMidX);
    for (let i = 1; i < routing.gutterXs.length; i++) {
      const dist = Math.abs(routing.gutterXs[i] - targetMidX);
      if (dist < bestDist) {
        bestDist = dist;
        bestGutterX = routing.gutterXs[i];
      }
    }
    const laneIndex = routing.laneIndex ?? 0;
    const gutterOffsetPx = ((laneIndex % 3) - 1) * 3;
    const routedGutterX = roundTenth(bestGutterX + gutterOffsetPx);
    const topChannelY = clampNumber(
      10 + (laneIndex % 3) * 6,
      8,
      DECK_TETHER_STRIP_HEIGHT_PX - 6,
    );
    const corridorY =
      routing.rowGapCorridorY ??
      roundTenth(safeAnchorY - DECK_GRID_ROW_GAP_PX / 2);

    return buildRoundedOrthogonalPath(
      [
        { x: pinX, y: 0 },
        { x: pinX, y: topChannelY },
        { x: routedGutterX, y: topChannelY },
        { x: routedGutterX, y: corridorY },
        { x: cardAnchorX, y: corridorY },
        { x: cardAnchorX, y: safeAnchorY },
      ],
      6,
    );
  }

  const ctrlOffset = Math.min(28, Math.round(safeAnchorY * 0.56));
  const ctrlY1 = ctrlOffset;
  const ctrlY2 =
    safeAnchorY <= DECK_TETHER_STRIP_HEIGHT_PX
      ? Math.round(safeAnchorY * 0.44)
      : Math.round((safeAnchorY - ctrlOffset) * 10) / 10;
  return `M ${pinX} 0 C ${pinX} ${ctrlY1}, ${cardAnchorX} ${ctrlY2}, ${cardAnchorX} ${safeAnchorY}`;
}

/**
 * Builds synchronized bottom evidence deck cards, S-curve or gutter-routed tethers, hollow target reticles, and log-aware offset flag pins.
 */
function buildExcerptPinsAndDeck(
  excerpts: readonly TimelineResolvedExcerptCard[],
  excerptAnchors: readonly PreliminaryExcerptAnchor[],
  deckPlan: ExcerptDeckLayoutPlan,
  chartLeftPx: number,
  timelineStageWidthPx: number,
  stageWidthPx: number,
  topBandHeightPx: number,
  timelineStageHeightPx: number,
  stageHeightPx: number,
  resolveColors: (paletteId: string) => TimelineResolvedPaletteColors,
  measureText: TextWidthMeasurer,
  placementContext: ExcerptFlagPlacementContext,
): ExcerptPinsAndDeckResult {
  if (excerpts.length === 0 || deckPlan.columns === 0) {
    return {
      pins: [],
      deck: {
        gridPreset: ExcerptDeckGridPreset.EMPTY,
        columns: 0,
        tetherStripHeightPx: 0,
        estimatedHeightPx: 0,
        tethers: [],
        cards: [],
      },
    };
  }

  const columns = deckPlan.columns;
  const usableWidthPx =
    stageWidthPx - DECK_GRID_PADDING_PX * 2 - (columns - 1) * DECK_GRID_GAP_PX;
  const colWidthPx = usableWidthPx / columns;

  const pins: ExcerptPinViewModel[] = [];
  const preliminaryTethers: PreliminaryExcerptTether[] = [];
  const cards: ExcerptCardViewModel[] = [];
  const cardRowHeights: number[] = [];

  const chartTopPx = topBandHeightPx + TIMELINE_HEADER_HEIGHT_PX;
  const positionedPins = resolveExcerptPinPositions(
    excerptAnchors,
    chartLeftPx,
    timelineStageWidthPx,
    chartTopPx,
    timelineStageHeightPx,
    placementContext,
  );

  for (let i = 0; i < excerpts.length; i++) {
    const excerpt = excerpts[i];
    const placedPin = positionedPins[i];
    const colors = resolveColors(excerpt.paletteId);
    const pinX = placedPin.pinX;
    const pinY = placedPin.pinY;
    const anchorX = placedPin.anchorX;
    const anchorY = placedPin.anchorY;
    const reticleRadiusPx = placedPin.reticleRadiusPx;
    const isDisplaced =
      Math.abs(pinX - anchorX) > 0.5 || Math.abs(pinY - anchorY) > 0.5;
    const anchorStemPath = isDisplaced
      ? buildExcerptLeaderPath(anchorX, anchorY, reticleRadiusPx, pinX, pinY)
      : '';
    const jumpTarget: TimelineSessionJumpTarget = {
      timelineId: excerpt.timelineId,
      revisionIndex: excerpt.revisionIndex,
      logId: excerpt.logId,
    };

    pins.push({
      id: excerpt.id,
      badge: excerpt.badge,
      kind: excerpt.kind,
      paletteId: excerpt.paletteId,
      colors,
      pinX,
      pinY,
      badgeWidthPx: placedPin.widthPx,
      badgeHeightPx: EXCERPT_PIN_HEIGHT_PX,
      anchorX,
      anchorY,
      reticleRadiusPx,
      isDisplaced,
      anchorStemPath,
      stemTopPx: placedPin.stemTopPx,
      stemHeightPx: Math.max(
        0,
        roundTenth(stageHeightPx - placedPin.stemTopPx),
      ),
      jumpTarget,
    });

    const colIndex = i % columns;
    const gridRowIndex = Math.floor(i / columns);
    preliminaryTethers.push({
      cardId: excerpt.id,
      badge: excerpt.badge,
      paletteId: excerpt.paletteId,
      colors,
      pinX: anchorX,
      colIndex,
      gridRowIndex,
    });

    const indexedCallouts = indexExcerptCallouts(
      excerpt.callouts ?? [],
      resolveColors,
    );
    const formattedLines = excerpt.lines.map((line, lineIdx) =>
      formatExcerptLine(
        line,
        lineIdx,
        indexedCallouts.byId,
        indexedCallouts.labeledByLine.get(lineIdx) ?? [],
      ),
    );
    const logTimestamp = excerpt.logTimestamp ?? '';
    const insertId = excerpt.insertId ?? '';
    const hasQueryMetadata = logTimestamp !== '' || insertId !== '';
    const trimmedPrincipal = excerpt.principal?.trim() ?? '';
    const principal =
      trimmedPrincipal !== '' ? parsePrincipal(trimmedPrincipal) : null;
    cards.push({
      id: excerpt.id,
      badge: excerpt.badge,
      kind: excerpt.kind,
      kindLabel: getExcerptKindLabel(excerpt.kind),
      paletteId: excerpt.paletteId,
      colors,
      timeLabel: excerpt.timeLabel,
      resourcePath: excerpt.resourcePath,
      principal,
      title: excerpt.title,
      subtitle: excerpt.subtitle,
      logTimestamp,
      insertId,
      hasQueryMetadata,
      lines: formattedLines,
      note: excerpt.note ?? '',
      actionLabel: getExcerptActionLabel(excerpt.kind),
      jumpTarget,
    });

    const cardEstimatedHeightPx = estimateExcerptCardHeightPx(
      excerpt,
      colWidthPx,
      hasQueryMetadata,
      measureText,
    );
    cardRowHeights[gridRowIndex] = Math.max(
      cardRowHeights[gridRowIndex] ?? 0,
      cardEstimatedHeightPx,
    );
  }

  const rowTopYByRowIndex: number[] = [];
  let rowCursorY = DECK_TETHER_STRIP_HEIGHT_PX;
  let cardsGridHeightPx = DECK_GRID_PADDING_PX;
  for (let r = 0; r < cardRowHeights.length; r++) {
    rowTopYByRowIndex[r] = rowCursorY;
    rowCursorY += cardRowHeights[r] + DECK_GRID_ROW_GAP_PX;
    cardsGridHeightPx += cardRowHeights[r];
    if (r > 0) {
      cardsGridHeightPx += DECK_GRID_ROW_GAP_PX;
    }
  }

  const gutterXs = computeDeckGutterXs(columns, stageWidthPx);
  let wrappedRowLaneCounter = 0;
  const tethers: ExcerptTetherViewModel[] = preliminaryTethers.map((item) => {
    const cardAnchorX =
      Math.round(
        (DECK_GRID_PADDING_PX +
          item.colIndex * (colWidthPx + DECK_GRID_GAP_PX) +
          colWidthPx / 2) *
          10,
      ) / 10;
    const cardAnchorY =
      Math.round(
        (rowTopYByRowIndex[item.gridRowIndex] ?? DECK_TETHER_STRIP_HEIGHT_PX) *
          10,
      ) / 10;
    const routing: ExcerptTetherRoutingOptions | undefined =
      item.gridRowIndex > 0
        ? {
            gutterXs,
            rowGapCorridorY: roundTenth(cardAnchorY - DECK_GRID_ROW_GAP_PX / 2),
            laneIndex: wrappedRowLaneCounter++,
          }
        : undefined;
    return {
      id: `tether-${item.cardId}`,
      cardId: item.cardId,
      badge: item.badge,
      paletteId: item.paletteId,
      colors: item.colors,
      svgPath: buildExcerptTetherSvgPath(
        item.pinX,
        cardAnchorX,
        cardAnchorY,
        routing,
      ),
      pinX: item.pinX,
      cardAnchorX,
      cardAnchorY,
      jointCenterY: Math.round((cardAnchorY - 2) * 10) / 10,
      gridRowIndex: item.gridRowIndex,
    };
  });

  return {
    pins,
    deck: {
      gridPreset: deckPlan.preset,
      columns,
      tetherStripHeightPx: DECK_TETHER_STRIP_HEIGHT_PX,
      estimatedHeightPx: DECK_TETHER_STRIP_HEIGHT_PX + cardsGridHeightPx,
      tethers,
      cards,
    },
  };
}

interface IndexedExcerptCallouts {
  readonly byId: ReadonlyMap<string, ExcerptCalloutViewModel>;
  readonly labeledByLine: ReadonlyMap<
    number,
    readonly ExcerptCalloutViewModel[]
  >;
}

function indexExcerptCallouts(
  callouts: readonly TimelineResolvedExcerptCallout[],
  resolveColors: (paletteId: string) => TimelineResolvedPaletteColors,
): IndexedExcerptCallouts {
  const byId = new Map<string, ExcerptCalloutViewModel>();
  const labeledByLine = new Map<number, ExcerptCalloutViewModel[]>();
  for (const callout of callouts) {
    const vm: ExcerptCalloutViewModel = {
      id: callout.id,
      label: callout.label ?? '',
      paletteId: callout.paletteId,
      colors: resolveColors(callout.paletteId),
    };
    byId.set(callout.id, vm);
    if (vm.label !== '') {
      const existing = labeledByLine.get(callout.lineIndex);
      if (existing) {
        existing.push(vm);
      } else {
        labeledByLine.set(callout.lineIndex, [vm]);
      }
    }
  }
  return { byId, labeledByLine };
}

function formatExcerptLine(
  line: TimelineExcerptLine,
  index: number,
  calloutsById: ReadonlyMap<string, ExcerptCalloutViewModel>,
  labeledCallouts: readonly ExcerptCalloutViewModel[],
): ExcerptLineViewModel {
  const parts: readonly ExcerptLinePartViewModel[] =
    line.parts && line.parts.length > 0
      ? line.parts.map((part) => ({
          text: part.text,
          callout:
            part.calloutId !== undefined
              ? (calloutsById.get(part.calloutId) ?? null)
              : null,
        }))
      : [{ text: line.text, callout: null }];

  let prefixSymbol = '';
  if (line.kind === TimelineExcerptLineKind.ADDED) {
    prefixSymbol = '+';
  } else if (line.kind === TimelineExcerptLineKind.DELETED) {
    prefixSymbol = '-';
  } else if (line.kind === TimelineExcerptLineKind.CONTEXT) {
    prefixSymbol = ' ';
  }

  return {
    index,
    kind: line.kind,
    isAncestor: Boolean(line.ancestor),
    gutterOld:
      line.oldLineNum !== undefined && line.oldLineNum > 0
        ? String(line.oldLineNum)
        : '',
    gutterNew:
      line.newLineNum !== undefined && line.newLineNum > 0
        ? String(line.newLineNum)
        : '',
    prefixSymbol,
    text: line.text,
    parts,
    labeledCallouts,
  };
}

function buildJumpTarget(
  timelineId?: number,
  revisionIndex?: number,
  logId?: number,
): TimelineSessionJumpTarget | null {
  if (
    timelineId === undefined &&
    revisionIndex === undefined &&
    logId === undefined
  ) {
    return null;
  }
  return {
    timelineId,
    revisionIndex,
    logId,
  };
}
