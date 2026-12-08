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
import { RendererConvertUtil } from './convertutil';

interface RowLayout {
  readonly top: number;
  readonly height: number;
  readonly bottom: number;
  readonly layer: number;
  readonly backgroundColor: readonly [number, number, number, number];
  readonly highlight: TimelineHighlightType;
  inSelectedSubtree: boolean;
}

const GROUP_ENTRY_SHADOW_COLOR = 'rgba(15, 23, 42, 0.16)';
const GROUP_EXIT_CREASE_COLOR = 'rgba(15, 23, 42, 0.065)';
// Matches $tint-border-color (Material Green 600) in timeline-index.component.scss.
const SUBTREE_BORDER_COLOR = 'rgba(67, 160, 71, 0.85)';
const SUBTREE_PARENT_DIVIDER_COLOR = 'rgba(67, 160, 71, 0.42)';
const SUBTREE_CHILD_TINT_COLOR = 'rgba(67, 160, 71, 0.08)';
const HOVER_BORDER_COLOR = 'rgba(67, 160, 71, 0.5)';

/**
 * Renderer for the timeline background.
 *
 * This class is responsible for rendering:
 * - The background color of each timeline.
 * - The grid lines (rulers) and horizontal separators.
 * - The "outside log period" dimming effect.
 * - Timeline highlights.
 */
export class TimelineBackgroundRenderer {
  private width = 0;
  private height = 0;
  private dpr = 1;

  private rulerStyle: TimelineRulerStyle | null = null;
  private chartStyle: TimelineChartStyle | null = null;

  private rulerViewModel: TimelineRulerViewModel | null = null;
  private chartViewModel: TimelineChartViewModel | null = null;

  private timelineHighlights: TimelineHighlight | null = null;

  constructor(private ctx: CanvasRenderingContext2D) {}

  /**
   * Resize the canvas and update the internal state.
   *
   * @param width - The logical width of the canvas.
   * @param height - The logical height of the canvas.
   * @param dpr - The device pixel ratio.
   */
  resize(width: number, height: number, dpr: number) {
    this.width = width;
    this.height = height;
    this.dpr = dpr;
  }

  /**
   * Render the background of the timeline.
   *
   * @param leftEdgeTime - The time at the left edge of the viewport in nanoseconds.
   * @param pixelsPerNs - The rendering scale in pixels per nanosecond.
   */
  render(leftEdgeTime: bigint, pixelsPerNs: number) {
    if (
      this.rulerStyle === null ||
      this.rulerViewModel === null ||
      this.chartStyle === null ||
      this.chartViewModel === null
    ) {
      return;
    }
    this.ctx.setTransform(1, 0, 0, 1, 0, 0);
    this.ctx.clearRect(0, 0, this.width * this.dpr, this.height * this.dpr);
    this.ctx.scale(this.dpr, this.dpr);

    const rows = this.buildRowLayouts(this.chartViewModel);
    if (this.timelineHighlights !== null) {
      this.drawTimelineBackgrounds(rows, this.chartStyle);
      this.drawHierarchyDepthCues(rows);
    }
    this.drawOutsideLogPeriod(
      this.chartViewModel,
      this.chartStyle,
      leftEdgeTime,
      pixelsPerNs,
    );
    this.drawRulers(this.rulerViewModel, this.rulerStyle, pixelsPerNs);
    this.drawHorizontalLines(rows, this.chartStyle);
    if (this.timelineHighlights !== null) {
      this.drawHighlightFrames(rows);
    }
  }

  /**
   * Update the internal state with the new view models and styles.
   *
   * @param rulerViewModel - The view model for the ruler.
   * @param chartViewModel - The view model for the chart.
   * @param rulerStyle - The style configuration for the ruler.
   * @param chartStyle - The style configuration for the chart.
   * @param timelineHighlights - The highlight configuration for timelines.
   */
  update(
    rulerViewModel: TimelineRulerViewModel,
    chartViewModel: TimelineChartViewModel,
    rulerStyle: TimelineRulerStyle,
    chartStyle: TimelineChartStyle,
    timelineHighlights: TimelineHighlight,
  ) {
    this.rulerViewModel = rulerViewModel;
    this.rulerStyle = rulerStyle;
    this.chartViewModel = chartViewModel;
    this.chartStyle = chartStyle;
    this.timelineHighlights = timelineHighlights;
  }

  private drawRulers(
    viewModel: TimelineRulerViewModel,
    style: TimelineRulerStyle,
    pixelsPerNs: number,
  ) {
    let currentX = 0;
    const windowWidth = Number(viewModel.tickTimeNs) * pixelsPerNs;
    for (const tick of viewModel.ticks) {
      const t = style.rulerThicknessByImportance[tick.leftEdgeTimeImportance];
      this.ctx.lineWidth = t;
      this.ctx.strokeStyle = RendererConvertUtil.hdrColorToCSSColor(
        style.rulerColor,
      );
      this.ctx.beginPath();
      this.ctx.moveTo(currentX, 0);
      this.ctx.lineTo(currentX, this.height);
      this.ctx.stroke();
      currentX += windowWidth;
    }
  }

  private buildRowLayouts(viewModel: TimelineChartViewModel): RowLayout[] {
    const highlights = this.timelineHighlights ?? {};
    const rows: RowLayout[] = [];
    let currentY = 0;
    let hasChildrenOfSelected = false;
    for (const timeline of viewModel.timelinesInDrawArea) {
      const timelineType =
        viewModel.styleStore?.getTimelineType(timeline.type.id) ??
        timeline.type;
      const height = timelineType.height * BASE_ROW_HEIGHT;
      const highlight = highlights[timeline.id] ?? TimelineHighlightType.None;
      if (highlight === TimelineHighlightType.ChildrenOfSelected) {
        hasChildrenOfSelected = true;
      }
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
    if (!hasChildrenOfSelected) {
      return rows;
    }
    // Keep the enclosing subtree continuous when hovering overrides a descendant's highlight state.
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
          row.inSelectedSubtree = true;
        }
      }
    }
    return rows;
  }

  private drawHorizontalLines(rows: RowLayout[], style: TimelineChartStyle) {
    const [r, g, b, a] = style.horizontalLineColor;
    for (let i = 0; i < rows.length; i++) {
      const row = rows[i];
      const prev = i > 0 ? rows[i - 1] : null;
      let rawWidth: number;
      let alphaScale: number;
      if (prev && row.layer < prev.layer) {
        const depthDrop = prev.layer - row.layer;
        rawWidth =
          BASE_HORIZONTAL_BORDER_THICKNESS + Math.min(1.0, 0.25 * depthDrop);
        alphaScale = Math.min(0.85, 0.45 + 0.12 * depthDrop);
      } else if (prev && row.layer > prev.layer) {
        rawWidth = BASE_HORIZONTAL_BORDER_THICKNESS;
        alphaScale = 0.34;
      } else if (row.layer === 0) {
        rawWidth = BASE_HORIZONTAL_BORDER_THICKNESS;
        alphaScale = 0.4;
      } else {
        // Keep separators between same-depth nested siblings quiet so group boundaries stand out.
        rawWidth = 0.5;
        alphaScale = 0.2;
      }
      this.ctx.lineWidth = Math.min(
        HORIZONTAL_BORDER_THICKNESS_RANGE[1],
        Math.max(HORIZONTAL_BORDER_THICKNESS_RANGE[0], rawWidth),
      );
      this.ctx.strokeStyle = RendererConvertUtil.hdrColorToCSSColor([
        r,
        g,
        b,
        a * alphaScale,
      ]);
      this.ctx.beginPath();
      this.ctx.moveTo(0, row.top);
      this.ctx.lineTo(this.width, row.top);
      this.ctx.stroke();
    }
  }

  private drawOutsideLogPeriod(
    viewModel: TimelineChartViewModel,
    style: TimelineChartStyle,
    leftEdgeTime: bigint,
    pixelsPerNs: number,
  ) {
    this.ctx.fillStyle = RendererConvertUtil.hdrColorToCSSColor(
      style.outsideOfLogPeriodColor,
    );
    if (leftEdgeTime < viewModel.logBeginTime) {
      this.ctx.fillRect(
        0,
        0,
        Number(viewModel.logBeginTime - leftEdgeTime) * pixelsPerNs,
        this.height,
      );
    }
    const rightEdgeX =
      Number(viewModel.logEndTime - leftEdgeTime) * pixelsPerNs;
    if (rightEdgeX < this.width) {
      this.ctx.fillRect(rightEdgeX, 0, this.width - rightEdgeX, this.height);
    }
  }

  private drawTimelineBackgrounds(
    rows: RowLayout[],
    style: TimelineChartStyle,
  ) {
    const selectedTint =
      style.timelineTintColorByHighlightType[TimelineHighlightType.Selected];
    const hoveredTint =
      style.timelineTintColorByHighlightType[TimelineHighlightType.Hovered];
    const selectedFill = RendererConvertUtil.hdrColorToCSSColor([
      selectedTint[0],
      selectedTint[1],
      selectedTint[2],
      selectedTint[3] * 0.52,
    ]);
    const hoveredFill = RendererConvertUtil.hdrColorToCSSColor([
      hoveredTint[0],
      hoveredTint[1],
      hoveredTint[2],
      hoveredTint[3] * 0.45,
    ]);
    for (const row of rows) {
      // Paint an opaque white base before compositing translucent timeline type tints.
      this.ctx.fillStyle = 'white';
      this.ctx.fillRect(0, row.top, this.width, row.height);

      const [r, g, b, a] = row.backgroundColor;
      this.ctx.fillStyle = RendererConvertUtil.hdrColorToCSSColor([r, g, b, a]);
      this.ctx.fillRect(0, row.top, this.width, row.height);

      if (row.highlight === TimelineHighlightType.Selected) {
        this.ctx.fillStyle = selectedFill;
        this.ctx.fillRect(0, row.top, this.width, row.height);
      } else if (row.inSelectedSubtree) {
        this.ctx.fillStyle = SUBTREE_CHILD_TINT_COLOR;
        this.ctx.fillRect(0, row.top, this.width, row.height);
      }
      if (row.highlight === TimelineHighlightType.Hovered) {
        this.ctx.fillStyle = hoveredFill;
        this.ctx.fillRect(0, row.top, this.width, row.height);
      }
    }
  }

  // Draws directional inset gradients where nesting deepens or returns to replace costly shadowBlur passes.
  private drawHierarchyDepthCues(rows: RowLayout[]) {
    for (let i = 0; i < rows.length; i++) {
      const row = rows[i];
      const prev = i > 0 ? rows[i - 1] : null;
      const next = i + 1 < rows.length ? rows[i + 1] : null;
      if (prev && row.layer > prev.layer) {
        const shadowHeight = Math.min(5, row.height * 0.4);
        const gradient = this.ctx.createLinearGradient(
          0,
          row.top,
          0,
          row.top + shadowHeight,
        );
        gradient.addColorStop(0, GROUP_ENTRY_SHADOW_COLOR);
        gradient.addColorStop(1, 'rgba(15, 23, 42, 0)');
        this.ctx.fillStyle = gradient;
        this.ctx.fillRect(0, row.top, this.width, shadowHeight);
      }
      if (next && next.layer < row.layer) {
        const creaseHeight = Math.min(3, row.height * 0.25);
        const gradient = this.ctx.createLinearGradient(
          0,
          row.bottom - creaseHeight,
          0,
          row.bottom,
        );
        gradient.addColorStop(0, 'rgba(15, 23, 42, 0)');
        gradient.addColorStop(1, GROUP_EXIT_CREASE_COLOR);
        this.ctx.fillStyle = gradient;
        this.ctx.fillRect(
          0,
          row.bottom - creaseHeight,
          this.width,
          creaseHeight,
        );
      }
    }
  }

  // Encloses each contiguous selected subtree with full-width horizontal rails so grouping stays clear under horizontal overscan.
  private drawHighlightFrames(rows: RowLayout[]) {
    for (let i = 0; i < rows.length; i++) {
      const row = rows[i];
      if (row.highlight === TimelineHighlightType.Hovered) {
        this.ctx.fillStyle = HOVER_BORDER_COLOR;
        this.ctx.fillRect(0, row.top, this.width, 1);
        this.ctx.fillRect(0, row.bottom - 1, this.width, 1);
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
        this.ctx.fillStyle = SUBTREE_BORDER_COLOR;
        this.ctx.fillRect(0, topRow.top, this.width, 2);
        if (end > start) {
          this.ctx.fillStyle = SUBTREE_PARENT_DIVIDER_COLOR;
          this.ctx.fillRect(0, topRow.bottom - 1, this.width, 1);
        }
      }
      this.ctx.fillStyle = SUBTREE_BORDER_COLOR;
      this.ctx.fillRect(0, bottomRow.bottom - 2, this.width, 2);
      i++;
    }
  }
}
