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

import { TimelineRulerViewModel } from '../timeline-ruler.viewmodel';
import { TimelineChartViewModel } from '../timeline-chart.viewmodel';
import { TimelineHighlight, TimelineHighlightType } from '../interaction-model';
import {
  TimelineRulerStyle,
  TimelineChartStyle,
  BASE_ROW_HEIGHT,
  BASE_HORIZONTAL_BORDER_THICKNESS,
  HORIZONTAL_BORDER_THICKNESS_RANGE,
} from 'src/app/timeline/components/style-model';
import { HDRColor4, RendererConvertUtil } from './convertutil';

/**
 * An axis-aligned rectangle painted by the timeline background pass.
 * Colors are straight (non-premultiplied) Display-P3 RGBA, interpolated vertically from the top edge to the bottom edge.
 */
export interface BackgroundRect {
  /** Left edge in logical pixels from the canvas left. */
  readonly x: number;
  /** Top edge in logical pixels from the canvas top. */
  readonly y: number;
  /** Width in logical pixels. */
  readonly width: number;
  /** Height in logical pixels. */
  readonly height: number;
  /** Color at the top edge. */
  readonly topColor: HDRColor4;
  /** Color at the bottom edge. */
  readonly bottomColor: HDRColor4;
}

/**
 * Vertical placement and highlight state of a timeline row used to derive background rectangles.
 */
export interface BackgroundRowLayout {
  /** Top edge in logical pixels from the canvas top. */
  readonly top: number;
  /** Row height in logical pixels. */
  readonly height: number;
  /** Bottom edge in logical pixels from the canvas top. */
  readonly bottom: number;
  /** Hierarchy depth of the timeline (0 for root timelines). */
  readonly layer: number;
  /** Background color of the timeline type in Display-P3. */
  readonly backgroundColor: HDRColor4;
  /** Highlight state assigned to the timeline. */
  readonly highlight: TimelineHighlightType;
  /** Whether the row belongs to the contiguous subtree of the selected timeline. */
  readonly inSelectedSubtree: boolean;
}

/**
 * Inputs needed to lay out the timeline background for one frame.
 */
export interface TimelineBackgroundLayoutParams {
  /** Logical canvas width in pixels. */
  readonly width: number;
  /** Logical canvas height in pixels. */
  readonly height: number;
  /** The time at the left edge of the canvas in nanoseconds. */
  readonly leftEdgeTime: bigint;
  /** The rendering scale in pixels per nanosecond. */
  readonly pixelsPerNs: number;
  /** The chart view model providing visible timelines and the log period. */
  readonly chartViewModel: TimelineChartViewModel;
  /** The chart style providing tint, separator, and dimming colors. */
  readonly chartStyle: TimelineChartStyle;
  /** The ruler view model providing tick importance per grid line. */
  readonly rulerViewModel: TimelineRulerViewModel;
  /** The ruler style providing grid line colors and thicknesses. */
  readonly rulerStyle: TimelineRulerStyle;
  /** Highlight states keyed by timeline ID. */
  readonly timelineHighlights: TimelineHighlight;
}

// The CSS rgba() constants below are sRGB, so they are converted to Display-P3 to match how the browser paints them.
const DEPTH_CUE_RGB = [15, 23, 42] as const;
const GROUP_ENTRY_SHADOW_COLOR = RendererConvertUtil.srgbToDisplayP3(
  ...DEPTH_CUE_RGB,
  0.16,
);
const GROUP_EXIT_CREASE_COLOR = RendererConvertUtil.srgbToDisplayP3(
  ...DEPTH_CUE_RGB,
  0.065,
);
const DEPTH_CUE_TRANSPARENT_COLOR = RendererConvertUtil.srgbToDisplayP3(
  ...DEPTH_CUE_RGB,
  0,
);
// Matches $tint-border-color (Material Green 600) in timeline-index.component.scss.
const SUBTREE_RGB = [67, 160, 71] as const;
const SUBTREE_BORDER_COLOR = RendererConvertUtil.srgbToDisplayP3(
  ...SUBTREE_RGB,
  0.85,
);
const SUBTREE_PARENT_DIVIDER_COLOR = RendererConvertUtil.srgbToDisplayP3(
  ...SUBTREE_RGB,
  0.42,
);
const SUBTREE_CHILD_TINT_COLOR = RendererConvertUtil.srgbToDisplayP3(
  ...SUBTREE_RGB,
  0.08,
);
const HOVER_BORDER_COLOR = RendererConvertUtil.srgbToDisplayP3(
  ...SUBTREE_RGB,
  0.5,
);
const ROW_BASE_COLOR: HDRColor4 = [1, 1, 1, 1];
const SELECTED_TINT_ALPHA_SCALE = 0.52;
const HOVERED_TINT_ALPHA_SCALE = 0.45;

/**
 * Builds the ordered list of rectangles that make up the timeline background.
 * The order reproduces the former Canvas2D paint order: row backgrounds, hierarchy depth cues, outside-log dimming,
 * ruler grid lines, horizontal separators, and highlight frames.
 */
export function buildTimelineBackgroundRects(
  params: TimelineBackgroundLayoutParams,
): BackgroundRect[] {
  const rows = buildBackgroundRowLayouts(
    params.chartViewModel,
    params.timelineHighlights,
  );
  return [
    ...buildRowBackgroundRects(rows, params.chartStyle, params.width),
    ...buildDepthCueRects(rows, params.width),
    ...buildOutsideLogPeriodRects(params),
    ...buildRulerRects(
      params.rulerViewModel,
      params.rulerStyle,
      params.pixelsPerNs,
      params.height,
    ),
    ...buildSeparatorRects(rows, params.chartStyle, params.width),
    ...buildHighlightFrameRects(rows, params.width),
  ];
}

/**
 * Computes row placement with the same height accumulation as TimelineRenderer, then marks rows in the selected subtree.
 * Hovering a descendant overrides its ChildrenOfSelected state, so hovered rows are re-attached to the subtree when
 * they sit inside it to keep the enclosing subtree visually continuous.
 */
export function buildBackgroundRowLayouts(
  viewModel: TimelineChartViewModel,
  highlights: TimelineHighlight,
): BackgroundRowLayout[] {
  const rows: BackgroundRowLayout[] = [];
  let currentY = 0;
  for (const timeline of viewModel.timelinesInDrawArea) {
    const timelineType =
      viewModel.styleStore?.getTimelineType(timeline.type.id) ?? timeline.type;
    const height = timelineType.height * BASE_ROW_HEIGHT;
    const highlight = highlights[timeline.id] ?? TimelineHighlightType.None;
    const bg = timelineType.backgroundColor;
    rows.push({
      top: currentY,
      height,
      bottom: currentY + height,
      layer: timeline.layer,
      backgroundColor: [bg.r, bg.g, bg.b, bg.a],
      highlight,
      inSelectedSubtree:
        highlight === TimelineHighlightType.Selected ||
        highlight === TimelineHighlightType.ChildrenOfSelected,
    });
    currentY += height;
  }
  if (
    !rows.some((r) => r.highlight === TimelineHighlightType.ChildrenOfSelected)
  ) {
    return rows;
  }
  let activeSelectedLayer: number | null = null;
  for (let i = 0; i < rows.length; i++) {
    const row = rows[i];
    if (activeSelectedLayer !== null && row.layer <= activeSelectedLayer) {
      activeSelectedLayer = null;
    }
    if (row.highlight === TimelineHighlightType.Selected) {
      activeSelectedLayer = row.layer;
    } else if (row.highlight === TimelineHighlightType.Hovered) {
      const prev = i > 0 ? rows[i - 1] : null;
      const next = i + 1 < rows.length ? rows[i + 1] : null;
      const insideVisibleParent = activeSelectedLayer !== null;
      const betweenSubtreeRows =
        (prev?.inSelectedSubtree ?? false) &&
        (next?.inSelectedSubtree ?? false);
      const trailingOffscreenDescendant =
        prev?.highlight === TimelineHighlightType.ChildrenOfSelected &&
        row.layer >= prev.layer;
      if (
        insideVisibleParent ||
        betweenSubtreeRows ||
        trailingOffscreenDescendant
      ) {
        rows[i] = { ...row, inSelectedSubtree: true };
      }
    }
  }
  return rows;
}

/**
 * Composites the source-over layers of a row background (opaque white, timeline type color, selection or subtree
 * tint, hover tint) on the CPU into one opaque full-width rectangle per row.
 * Collapsing the layers avoids several full-width blended draws per row, which matters under software rasterizers.
 */
export function buildRowBackgroundRects(
  rows: readonly BackgroundRowLayout[],
  style: TimelineChartStyle,
  width: number,
): BackgroundRect[] {
  const selectedTint =
    style.timelineTintColorByHighlightType[TimelineHighlightType.Selected];
  const hoveredTint =
    style.timelineTintColorByHighlightType[TimelineHighlightType.Hovered];
  return rows.map((row) => {
    let color = compositeOverOpaque(ROW_BASE_COLOR, row.backgroundColor);
    if (row.highlight === TimelineHighlightType.Selected) {
      color = compositeOverOpaque(
        color,
        scaleAlpha(selectedTint, SELECTED_TINT_ALPHA_SCALE),
      );
    } else if (row.inSelectedSubtree) {
      color = compositeOverOpaque(color, SUBTREE_CHILD_TINT_COLOR);
    }
    if (row.highlight === TimelineHighlightType.Hovered) {
      color = compositeOverOpaque(
        color,
        scaleAlpha(hoveredTint, HOVERED_TINT_ALPHA_SCALE),
      );
    }
    return solidRect(0, row.top, width, row.height, color);
  });
}

/**
 * Builds directional inset gradients where nesting deepens (top of the deeper row) or returns (bottom of the row
 * before a shallower row), replacing costly blurred shadows.
 */
export function buildDepthCueRects(
  rows: readonly BackgroundRowLayout[],
  width: number,
): BackgroundRect[] {
  const rects: BackgroundRect[] = [];
  for (let i = 0; i < rows.length; i++) {
    const row = rows[i];
    const prev = i > 0 ? rows[i - 1] : null;
    const next = i + 1 < rows.length ? rows[i + 1] : null;
    if (prev && row.layer > prev.layer) {
      const shadowHeight = Math.min(5, row.height * 0.4);
      rects.push({
        x: 0,
        y: row.top,
        width,
        height: shadowHeight,
        topColor: GROUP_ENTRY_SHADOW_COLOR,
        bottomColor: DEPTH_CUE_TRANSPARENT_COLOR,
      });
    }
    if (next && next.layer < row.layer) {
      const creaseHeight = Math.min(3, row.height * 0.25);
      rects.push({
        x: 0,
        y: row.bottom - creaseHeight,
        width,
        height: creaseHeight,
        topColor: DEPTH_CUE_TRANSPARENT_COLOR,
        bottomColor: GROUP_EXIT_CREASE_COLOR,
      });
    }
  }
  return rects;
}

/**
 * Builds full-height dimming rectangles for the parts of the canvas before the log begins and after it ends.
 * Both rectangles are clamped to the canvas: the instance buffer stores float32 coordinates, which lose sub-pixel
 * precision once a log boundary lies millions of pixels off screen.
 */
export function buildOutsideLogPeriodRects(
  params: TimelineBackgroundLayoutParams,
): BackgroundRect[] {
  const { chartViewModel, chartStyle, leftEdgeTime, pixelsPerNs } = params;
  const color = chartStyle.outsideOfLogPeriodColor;
  const rects: BackgroundRect[] = [];
  if (leftEdgeTime < chartViewModel.logBeginTime) {
    const beginX =
      Number(chartViewModel.logBeginTime - leftEdgeTime) * pixelsPerNs;
    rects.push(
      solidRect(0, 0, Math.min(beginX, params.width), params.height, color),
    );
  }
  const endX = Number(chartViewModel.logEndTime - leftEdgeTime) * pixelsPerNs;
  if (endX < params.width) {
    const dimLeft = Math.max(endX, 0);
    rects.push(
      solidRect(dimLeft, 0, params.width - dimLeft, params.height, color),
    );
  }
  return rects;
}

/**
 * Builds one full-height vertical grid line per ruler tick, centered on `i * tickWidth` so it lines up with the
 * tick marks drawn by the ruler.
 */
export function buildRulerRects(
  viewModel: TimelineRulerViewModel,
  style: TimelineRulerStyle,
  pixelsPerNs: number,
  height: number,
): BackgroundRect[] {
  const tickWidth = Number(viewModel.tickTimeNs) * pixelsPerNs;
  return viewModel.ticks.map((tick, i) => {
    const thickness =
      style.rulerThicknessByImportance[tick.leftEdgeTimeImportance];
    return solidRect(
      i * tickWidth - thickness / 2,
      0,
      thickness,
      height,
      style.rulerColor,
    );
  });
}

/**
 * Builds the horizontal separator centered on each row's top edge.
 * Width and opacity grow when nesting returns to a shallower depth so group boundaries stand out.
 */
export function buildSeparatorRects(
  rows: readonly BackgroundRowLayout[],
  style: TimelineChartStyle,
  width: number,
): BackgroundRect[] {
  return rows.map((row, i) => {
    const prev = i > 0 ? rows[i - 1] : null;
    let rawThickness: number;
    let alphaScale: number;
    if (prev && row.layer < prev.layer) {
      const depthDrop = prev.layer - row.layer;
      rawThickness =
        BASE_HORIZONTAL_BORDER_THICKNESS + Math.min(1.0, 0.25 * depthDrop);
      alphaScale = Math.min(0.85, 0.45 + 0.12 * depthDrop);
    } else if (prev && row.layer > prev.layer) {
      rawThickness = BASE_HORIZONTAL_BORDER_THICKNESS;
      alphaScale = 0.34;
    } else if (row.layer === 0) {
      rawThickness = BASE_HORIZONTAL_BORDER_THICKNESS;
      alphaScale = 0.4;
    } else {
      // Keep separators between same-depth nested siblings quiet so group boundaries stand out.
      rawThickness = 0.5;
      alphaScale = 0.2;
    }
    const thickness = Math.min(
      HORIZONTAL_BORDER_THICKNESS_RANGE[1],
      Math.max(HORIZONTAL_BORDER_THICKNESS_RANGE[0], rawThickness),
    );
    return solidRect(
      0,
      row.top - thickness / 2,
      width,
      thickness,
      scaleAlpha(style.horizontalLineColor, alphaScale),
    );
  });
}

/**
 * Builds 1 px hover borders, then encloses each contiguous selected subtree with full-width horizontal rails so
 * grouping stays clear under horizontal overscan.
 */
export function buildHighlightFrameRects(
  rows: readonly BackgroundRowLayout[],
  width: number,
): BackgroundRect[] {
  const rects: BackgroundRect[] = [];
  for (const row of rows) {
    if (row.highlight === TimelineHighlightType.Hovered) {
      rects.push(solidRect(0, row.top, width, 1, HOVER_BORDER_COLOR));
      rects.push(solidRect(0, row.bottom - 1, width, 1, HOVER_BORDER_COLOR));
    }
  }
  let i = 0;
  while (i < rows.length) {
    if (!rows[i].inSelectedSubtree) {
      i++;
      continue;
    }
    const start = i;
    while (i + 1 < rows.length && rows[i + 1].inSelectedSubtree) {
      i++;
    }
    const end = i;
    const topRow = rows[start];
    const bottomRow = rows[end];
    if (topRow.highlight === TimelineHighlightType.Selected) {
      rects.push(solidRect(0, topRow.top, width, 2, SUBTREE_BORDER_COLOR));
      if (end > start) {
        rects.push(
          solidRect(
            0,
            topRow.bottom - 1,
            width,
            1,
            SUBTREE_PARENT_DIVIDER_COLOR,
          ),
        );
      }
    }
    rects.push(
      solidRect(0, bottomRow.bottom - 2, width, 2, SUBTREE_BORDER_COLOR),
    );
    i++;
  }
  return rects;
}

/**
 * Creates a rectangle with a uniform color.
 */
function solidRect(
  x: number,
  y: number,
  width: number,
  height: number,
  color: HDRColor4,
): BackgroundRect {
  return { x, y, width, height, topColor: color, bottomColor: color };
}

/**
 * Returns the color with its alpha multiplied by the given factor.
 */
function scaleAlpha(color: HDRColor4, factor: number): HDRColor4 {
  return [color[0], color[1], color[2], color[3] * factor];
}

/**
 * Composites a straight-alpha source color over an opaque destination color (Porter-Duff source-over).
 * The destination alpha is ignored because every row background starts from the opaque white base, so the result
 * is always opaque.
 */
function compositeOverOpaque(dst: HDRColor4, src: HDRColor4): HDRColor4 {
  const channel = (i: number) => src[i] * src[3] + dst[i] * (1 - src[3]);
  return [channel(0), channel(1), channel(2), 1];
}
