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

import { Timeline } from 'src/app/store/domain/timeline';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import { GLRenderer } from './glcontextmanager';
import {
  TimelineRevisionsRenderer,
  TimelineRevisionsSharedResources,
} from './timeline-revisions-renderer';
import { LRUCache } from 'src/app/common/lru-cache';
import { TimelineRendererSharedResource } from './timeline-shared-resource';
import {
  HitTestResult,
  ScissorRect,
  TimelineHitTestSharedResource,
} from 'src/app/timeline/components/canvas/hittest-shared-resource';
import {
  TimelineEventsRenderer,
  TimelineEventsSharedResources,
} from './timeline-events-renderer';
import { TimelineChartViewModel } from '../timeline-chart.viewmodel';
import { TimelineRulerViewModel } from '../timeline-ruler.viewmodel';
import { TimelineHighlight } from '../interaction-model';
import {
  TimelineChartStyle,
  TimelineRulerStyle,
  BASE_ROW_HEIGHT,
} from 'src/app/timeline/components/style-model';
import { SharedTmpBuffer } from './glutil';
import { IdBitset } from 'src/app/store/domain/filter/id-bitset';
import { TimelineBackgroundRenderer } from './timeline-background-renderer';
import { buildTimelineBackgroundRects } from './timeline-background-layout';

/**
 * Interface for renderers that can be disposed.
 */
export interface IDisposableRenderer {
  dispose(gl: WebGL2RenderingContext): void;
}

export interface TimelineRect {
  dpr: number;
  offsetY: number;
  width: number;
  height: number;
}

interface HitTestRequest {
  x: number;
  y: number;
  resolver: (result: HitTestResult) => void;
}

export interface TimelineRendererRenderArgs {
  leftEdgeTime: bigint;
  pixelsPerNs: number;
  visibleViewportLeftPx: number | null;
  visibleViewportWidthPx: number | null;
}

/**
 * The main renderer for the timeline chart.
 * It manages the WebGL rendering of the timeline background, revisions, and events, handling hit testing and resource management.
 */
export class TimelineRenderer implements GLRenderer<TimelineRendererRenderArgs> {
  /**
   * Maximum number of renderers to keep in cache.
   * This limits the memory usage for rendering resources (VAOs/VBOs).
   */
  private readonly MAX_RENDERER_ROW_COUNT = 400;
  public width = 0;
  public height = 0;
  public dpr = 1;

  chartViewModel: TimelineChartViewModel | null = null;
  chartStyle: TimelineChartStyle | null = null;
  private rulerViewModel: TimelineRulerViewModel | null = null;
  private rulerStyle: TimelineRulerStyle | null = null;
  private timelineHighlights: TimelineHighlight = {};

  private tmpBuffer = new SharedTmpBuffer();

  /**
   * Resources shared across all timeline renderers (view state, common textures).
   */
  private timelineSharedResource: TimelineRendererSharedResource =
    new TimelineRendererSharedResource();

  /**
   * Shared resources specific to revision rendering (shaders, styles).
   */
  private revisionSharedResource: TimelineRevisionsSharedResources =
    new TimelineRevisionsSharedResources(this.timelineSharedResource);

  /**
   * Shared resources specific to event rendering (shaders, styles).
   */
  private eventSharedResource: TimelineEventsSharedResources =
    new TimelineEventsSharedResources();

  /**
   * Shared resources and logic for hit testing.
   */
  private hittestSharedResource: TimelineHitTestSharedResource =
    new TimelineHitTestSharedResource();

  /**
   * Renderer for the background drawn beneath revisions and events.
   */
  private backgroundRenderer: TimelineBackgroundRenderer =
    new TimelineBackgroundRenderer(this.timelineSharedResource);

  /**
   * LRU chache for revision renderers allowing efficient reuse of VAOs/VBOs for timelines.
   */
  private revisionRenderers!: LRUCache<string, TimelineRevisionsRenderer>;

  /**
   * LRU cache for event renderers allowing efficient reuse of VAOs/VBOs for timelines.
   */
  private eventRenderers!: LRUCache<string, TimelineEventsRenderer>;

  /**
   * The unique ID of the current inspection data on cache.
   */
  private cachedInspectionDataUniqueID: string | null = null;

  /**
   * Queue of renderers that need to be disposed (GPU resources freed) when evicted from cache.
   */
  private disposeQueue: IDisposableRenderer[] = [];

  /**
   * Queue of pending hit test requests causing by user interaction.
   */
  private hitTestRequests: HitTestRequest[] = [];

  /**
   * Index of the currently selected log, or 0xFFFFFFFF if none.
   */
  private selectedLogIndex = 0xffffffff;

  /**
   * Bitset of highlighted log indices.
   */
  private highlightedLogIndices: IdBitset = IdBitset.createEmpty();

  /**
   * Current filter state of log elements.
   * When filteredLogIds does not include a log ID, then the log must be shown as disabled.
   */
  private filteredLogIds: IdBitset = IdBitset.createEmpty();

  /**
   * Whether events should be hidden from rendering and hit testing (e.g., while holding Alt).
   */
  private hideEvents = false;

  /**
   * Whether an active log filter excludes at least one log from matching.
   */
  private isLogFilterActive = false;

  private filterBitsetUpdated = true;
  private highlightBitsetUpdated = true;

  /**
   * Sets up the WebGL resources for the renderer.
   * Initializes shared resources and clears renderers cache.
   *
   * @param gl The WebGL2 rendering context.
   */
  async setup(gl: WebGL2RenderingContext): Promise<void> {
    await this.timelineSharedResource.setup(gl, this.tmpBuffer);
    await this.revisionSharedResource.setup(gl);
    await this.eventSharedResource.setup(gl);
    await this.backgroundRenderer.setup(gl);
    this.hittestSharedResource.setup(gl);
    this.revisionRenderers = new LRUCache(
      this.MAX_RENDERER_ROW_COUNT,
      (renderer) => this.disposeQueue.push(renderer),
    ); // This must be reinitialized in setup() to restore resources after context lost
    this.eventRenderers = new LRUCache(
      this.MAX_RENDERER_ROW_COUNT,
      (renderer) => this.disposeQueue.push(renderer),
    ); // This must be reinitialized in setup() to restore resources after context lost
  }

  /**
   * Renders the timeline chart including the background, revisions, and events.
   * Also processes pending hit test requests.
   *
   * @param gl The WebGL2 rendering context.
   * @param args Rendering arguments including time range and zoom level.
   */
  render(gl: WebGL2RenderingContext, args: TimelineRendererRenderArgs): void {
    if (
      !this.chartViewModel ||
      !this.chartStyle ||
      !this.rulerViewModel ||
      !this.rulerStyle
    ) {
      return;
    }
    this.timelineSharedResource.updateIconAtlas(
      gl,
      this.chartViewModel.styleStore,
    );
    if (
      this.chartViewModel.inspectionDataUniqueID !==
      this.cachedInspectionDataUniqueID
    ) {
      this.revisionRenderers.clear();
      this.eventRenderers.clear();
      this.cachedInspectionDataUniqueID =
        this.chartViewModel.inspectionDataUniqueID;
    }
    if (this.filterBitsetUpdated) {
      this.timelineSharedResource.updateFilterBitset(gl, this.filteredLogIds);
      this.filterBitsetUpdated = false;
    }
    if (this.highlightBitsetUpdated) {
      this.timelineSharedResource.updateHighlightBitset(
        gl,
        this.highlightedLogIndices,
      );
      this.highlightBitsetUpdated = false;
    }
    gl.viewport(0, 0, this.width, this.height);
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
    const hasExplicitViewport =
      args.visibleViewportLeftPx !== null &&
      args.visibleViewportWidthPx !== null;
    const rawViewportLeftPx = hasExplicitViewport
      ? args.visibleViewportLeftPx!
      : 0;
    const clampedWidthPx = hasExplicitViewport
      ? Math.max(0, args.visibleViewportWidthPx!)
      : this.width;
    const visibleViewportLeftPx = Math.min(
      this.width,
      Math.max(0, rawViewportLeftPx),
    );
    const visibleViewportRightPx = hasExplicitViewport
      ? Math.min(
          this.width,
          Math.max(visibleViewportLeftPx, rawViewportLeftPx + clampedWidthPx),
        )
      : this.width;
    this.timelineSharedResource.beforeRender(gl, {
      width: this.width,
      height: this.height,
      devicePixelRatio: this.dpr,
      pixelsPerNs: args.pixelsPerNs,
      leftEdgeTime: args.leftEdgeTime,
      selectedLogIndex: this.selectedLogIndex,
      isLogFilterActive: this.isLogFilterActive,
      visibleViewportLeftPx,
      visibleViewportRightPx,
    });
    this.backgroundRenderer.render(
      gl,
      buildTimelineBackgroundRects({
        width: this.width,
        height: this.height,
        leftEdgeTime: args.leftEdgeTime,
        pixelsPerNs: args.pixelsPerNs,
        chartViewModel: this.chartViewModel,
        chartStyle: this.chartStyle,
        rulerViewModel: this.rulerViewModel,
        rulerStyle: this.rulerStyle,
        timelineHighlights: this.timelineHighlights,
      }),
      this.tmpBuffer,
      { width: this.width, height: this.height, dpr: this.dpr },
    );
    this.revisionSharedResource.beforeRender(
      gl,
      this.tmpBuffer,
      this.chartViewModel.styleStore,
    );
    this.eventSharedResource.beforeRender(
      gl,
      this.tmpBuffer,
      this.chartViewModel.styleStore,
    );
    this.iterateRevisionRenderers(gl, (r, rect) => r.renderColor(gl, rect));
    if (!this.hideEvents) {
      this.iterateEventRenderers(gl, (r, rect) => r.renderColor(gl, rect));
    }

    if (this.hitTestRequests.length > 0) {
      this.processHitTestRequest(gl);
    }
  }

  /**
   * Resizes the renderer surface.
   *
   * @param width The width of the canvas in pixels.
   * @param height The height of the canvas in pixels.
   * @param devicePixelRatio The device pixel ratio.
   */
  resize(width: number, height: number, devicePixelRatio: number): void {
    this.width = width;
    this.height = height;
    this.dpr = devicePixelRatio;
    this.hittestSharedResource.resize(width, height);
  }

  /**
   * Updates the view models, styles, and highlight state, triggering a re-render/highlight update.
   *
   * @param chartViewModel The new view model to render.
   * @param chartStyle The visual style configuration.
   * @param rulerViewModel The ruler view model providing the grid line ticks.
   * @param rulerStyle The ruler style providing grid line colors and thicknesses.
   * @param timelineHighlights The highlight states of timeline rows.
   * @param selectedLogIndex The index of the selected log, or 0xFFFFFFFF if none.
   * @param highlightedLogIndices The bitset of highlighted log indices.
   * @param filteredLogIds The bitset of filtered log IDs.
   * @param hideEvents Whether events should be excluded from rendering and hit testing.
   * @param isLogFilterActive Whether an active log filter excludes at least one log.
   */
  update(
    chartViewModel: TimelineChartViewModel,
    chartStyle: TimelineChartStyle,
    rulerViewModel: TimelineRulerViewModel,
    rulerStyle: TimelineRulerStyle,
    timelineHighlights: TimelineHighlight,
    selectedLogIndex: number,
    highlightedLogIndices: IdBitset,
    filteredLogIds: IdBitset,
    hideEvents = false,
    isLogFilterActive = false,
  ) {
    this.chartViewModel = chartViewModel;
    this.chartStyle = chartStyle;
    this.rulerViewModel = rulerViewModel;
    this.rulerStyle = rulerStyle;
    this.timelineHighlights = timelineHighlights;
    this.revisionSharedResource.updateChartStyle(chartStyle);
    this.eventSharedResource.updateChartStyle(chartStyle);
    this.selectedLogIndex = selectedLogIndex;
    this.hideEvents = hideEvents;
    this.isLogFilterActive = isLogFilterActive;
    if (this.highlightedLogIndices !== highlightedLogIndices) {
      this.highlightedLogIndices = highlightedLogIndices;
      this.highlightBitsetUpdated = true;
    }
    if (this.filteredLogIds !== filteredLogIds) {
      this.filteredLogIds = filteredLogIds;
      this.filterBitsetUpdated = true;
    }
  }

  /**
   * Invalidates cached styles, forcing UBOs to rebuild on next frame.
   */
  public invalidateStyles() {
    this.revisionSharedResource.invalidateStyles();
    this.eventSharedResource.invalidateStyles();
  }

  /**
   * Requests a hit test at the specified coordinates.
   *
   * @param x The x-coordinate for the hit test.
   * @param y The y-coordinate for the hit test.
   * @returns A promise that resolves to the hit test result.
   */
  hittest(x: number, y: number): Promise<HitTestResult> {
    return new Promise((resolve) => {
      this.hitTestRequests.push({
        x: x,
        y: y,
        resolver: resolve,
      });
    });
  }

  /**
   * processHitTestRequest draws IDs map texture and processes hit test requests.
   * It renders a simplified version of the scene to a texture where colors represent IDs,
   * then reads back pixel data to identify intersected objects.
   *
   * @param gl The WebGL2 rendering context.
   */
  private processHitTestRequest(gl: WebGL2RenderingContext) {
    if (
      !this.chartViewModel ||
      !this.chartStyle ||
      this.hitTestRequests.length === 0
    ) {
      return;
    }
    const minX = Math.max(
      0,
      Math.floor(Math.min(...this.hitTestRequests.map((r) => r.x))),
    );
    const maxX = Math.min(
      this.width - 1,
      Math.ceil(Math.max(...this.hitTestRequests.map((r) => r.x))),
    );
    const minY = Math.max(
      0,
      Math.floor(Math.min(...this.hitTestRequests.map((r) => r.y))),
    );
    const maxY = Math.min(
      this.height - 1,
      Math.ceil(Math.max(...this.hitTestRequests.map((r) => r.y))),
    );

    const scissor = this.calculateHitTestScissorRect(minX, maxX, minY, maxY);

    this.hittestSharedResource.beforeRender(gl, scissor);
    this.renderIntersectingItems(minY, maxY, (t, rect) => {
      rect.dpr = 1.0; // hit test buffer is rendered without considering dpr
      if (t.revisions.length > 0) {
        const revisionRenderer = this.ensureRevisionRenderer(gl, t);
        revisionRenderer.renderHittest(gl, rect);
      }
      if (!this.hideEvents && t.events.length > 0) {
        const eventRenderer = this.ensureEventRenderer(gl, t);
        eventRenderer.renderHittest(gl, rect);
      }
    });
    this.hittestSharedResource.afterRender(gl);
    for (const request of this.hitTestRequests) {
      let offsetY = 0;
      let hit = false;
      for (let i = 0; i < this.chartViewModel.timelinesInDrawArea.length; i++) {
        const tl = this.chartViewModel.timelinesInDrawArea[i];
        const tlType =
          this.chartViewModel.styleStore?.getTimelineType(tl.type.id) ??
          tl.type;
        const height = tlType.height * BASE_ROW_HEIGHT;
        if (request.y < offsetY + height) {
          const result = this.hittestSharedResource.hittest(
            gl,
            request.x,
            request.y,
            tl,
          );
          request.resolver(result);
          hit = true;
          break;
        }
        offsetY += height;
      }
      if (!hit) {
        request.resolver({
          timeline: null,
          clientX: request.x,
          clientY: request.y,
        });
      }
    }
    this.hitTestRequests = [];
  }

  /**
   * Iterates through visible timelines whose vertical span intersects [minDomY, maxDomY] and executes a callback.
   *
   * @param minDomY The minimum DOM Y coordinate.
   * @param maxDomY The maximum DOM Y coordinate.
   * @param onRender Callback to execute for each intersecting timeline.
   */
  private renderIntersectingItems(
    minDomY: number,
    maxDomY: number,
    onRender: (t: ReadonlyDomainElement<Timeline>, rect: TimelineRect) => void,
  ) {
    if (!this.chartViewModel || !this.chartStyle) return;
    const drawRect: TimelineRect = {
      dpr: this.dpr,
      offsetY: this.height,
      width: this.width,
      height: 0,
    };
    let domOffsetY = 0;
    for (const t of this.chartViewModel.timelinesInDrawArea) {
      const tType =
        this.chartViewModel.styleStore?.getTimelineType(t.type.id) ?? t.type;
      const rowHeight = tType.height * BASE_ROW_HEIGHT;
      drawRect.height = rowHeight;
      drawRect.offsetY -= rowHeight;
      if (domOffsetY + rowHeight >= minDomY && domOffsetY <= maxDomY) {
        onRender(t, drawRect);
      }
      domOffsetY += rowHeight;
    }
  }

  /**
   * Iterates over all timelines in the current drawing area and executes a callback for each.
   * It calculates the drawing rectangle for each timeline layer.
   *
   * @param onRender Callback to execute for each visible timeline.
   */
  private renderItems(
    onRender: (t: ReadonlyDomainElement<Timeline>, rect: TimelineRect) => void,
  ) {
    if (!this.chartViewModel || !this.chartStyle) return;
    const drawRect: TimelineRect = {
      dpr: this.dpr,
      offsetY: this.height,
      width: this.width,
      height: 0,
    };
    for (const t of this.chartViewModel.timelinesInDrawArea) {
      const tType =
        this.chartViewModel.styleStore?.getTimelineType(t.type.id) ?? t.type;
      drawRect.height = tType.height * BASE_ROW_HEIGHT;
      drawRect.offsetY -= drawRect.height;
      onRender(t, drawRect);
    }
  }

  /**
   * Iterates through visible timelines and renders their revisions.
   *
   * @param gl The WebGL2 rendering context.
   * @param render Callback to perform the actual rendering.
   */
  private iterateRevisionRenderers(
    gl: WebGL2RenderingContext,
    render: (r: TimelineRevisionsRenderer, rect: TimelineRect) => void,
  ) {
    this.renderItems((t, rect) => {
      if (t.revisions.length === 0) return;
      const revisionRenderer = this.ensureRevisionRenderer(gl, t);
      render(revisionRenderer, rect);
    });
  }

  /**
   * Iterates through visible timelines and renders their events.
   *
   * @param gl The WebGL2 rendering context.
   * @param render Callback to perform the actual rendering.
   */
  private iterateEventRenderers(
    gl: WebGL2RenderingContext,
    render: (r: TimelineEventsRenderer, rect: TimelineRect) => void,
  ) {
    this.renderItems((t, rect) => {
      if (t.events.length === 0) return;
      const eventRenderer = this.ensureEventRenderer(gl, t);
      render(eventRenderer, rect);
    });
  }

  /**
   * Retrieves or creates a revision renderer for a specific timeline.
   *
   * @param gl The WebGL2 rendering context.
   * @param t The resource timeline.
   * @returns The revision renderer instance.
   */
  private ensureRevisionRenderer(
    gl: WebGL2RenderingContext,
    t: ReadonlyDomainElement<Timeline>,
  ): TimelineRevisionsRenderer {
    let renderer = this.revisionRenderers.get(t.id.toString());
    if (renderer) {
      return renderer;
    }
    renderer = new TimelineRevisionsRenderer(
      t,
      this.revisionSharedResource,
      this.timelineSharedResource,
    );
    renderer.setup(gl, this.tmpBuffer, this.chartViewModel!.logEndTime);
    this.revisionRenderers.put(t.id.toString(), renderer);
    return renderer;
  }

  /**
   * Retrieves or creates an event renderer for a specific timeline.
   *
   * @param gl The WebGL2 rendering context.
   * @param t The resource timeline.
   * @returns The event renderer instance.
   */
  private ensureEventRenderer(
    gl: WebGL2RenderingContext,
    t: ReadonlyDomainElement<Timeline>,
  ): TimelineEventsRenderer {
    let renderer = this.eventRenderers.get(t.id.toString());
    if (renderer) {
      return renderer;
    }
    renderer = new TimelineEventsRenderer(
      t,
      this.eventSharedResource,
      this.timelineSharedResource,
    );
    renderer.setup(gl, this.tmpBuffer);
    this.eventRenderers.put(t.id.toString(), renderer);
    return renderer;
  }

  /**
   * Calculates the scissor rectangle for hit testing from bounding coordinates.
   */
  private calculateHitTestScissorRect(
    minX: number,
    maxX: number,
    minY: number,
    maxY: number,
  ): ScissorRect {
    const scissorX = minX;
    const scissorY = Math.max(0, Math.floor(this.height - maxY - 1));
    const scissorW = Math.min(
      this.width - scissorX,
      Math.max(1, maxX - minX + 1),
    );
    const scissorH = Math.min(
      this.height - scissorY,
      Math.max(1, maxY - minY + 1),
    );
    return {
      x: scissorX,
      y: scissorY,
      width: scissorW,
      height: scissorH,
    };
  }
}
