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

import {
  AfterViewInit,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  input,
  model,
  NgZone,
  output,
  OutputEmitterRef,
  signal,
  untracked,
  viewChild,
  viewChildren,
} from '@angular/core';
import { AngularSplitModule } from 'angular-split';
import { TimelineIndexComponent } from './timeline-index.component';
import { VerticalScrollCalculator } from './calculator/vertical-scroll-calculator';
import { RenderingLoopManager } from './canvas/rendering-loop-manager';
import {
  clipTimeRangeToSpan,
  HorizontalScrollCalculator,
} from './calculator/horizontal-scroll-calculator';
import {
  calculateCursorOverlayLayout,
  CursorOverlayLayout,
} from './calculator/cursor-layout-calculator';
import { TimelineRulerComponent } from './timeline-ruler.component';
import {
  TimelineChartComponent,
  TimelineChartMouseEvent,
} from './timeline-chart.component';
import { CaptureShiftKeyDirective } from 'src/app/common/capture-shiftkey.directive';
import { TimelineCornerIndicatorComponent } from './timeline-corner-indicator.component';
import { Timeline } from 'src/app/store/domain/timeline';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import { MatIconModule } from '@angular/material/icon';
import { KHIIconRegistrationModule } from 'src/app/shared/module/icon-registration.module';
import { CommonModule } from '@angular/common';
import { TimelineLegendComponent } from './timeline-legend.component';
import { TimelineHorizontalScrollbarComponent } from './timeline-horizontal-scrollbar.component';
import { Log } from 'src/app/store/domain/log';
import { HistogramCache } from './misc/histogram-cache';
import { IdBitset } from 'src/app/store/domain/filter/id-bitset';
import {
  TimelineHoverOverlay,
  TimelineHoverOverlayComponent,
} from './timeline-hover-overlay.component';
import {
  RulerViewModelBuilder,
  TimelineRulerViewModel,
} from './timeline-ruler.viewmodel';
import { TimelineChartViewModel } from './timeline-chart.viewmodel';
import {
  TimelineHighlight,
  TimelineChartItemHighlight,
  TimelineHighlightType,
  TimelineChartItemHighlightType,
  TimeRangeNs,
  TimeRangeOverlayStyle,
} from './interaction-model';
import {
  TimeRangeFilter,
  ViewportTimeRange,
} from 'src/app/services/view-state.service';
import { StyleStoreLike } from 'src/app/store/domain/style-store';
import {
  BASE_ROW_HEIGHT,
  TimelineChartStyle,
  TimelineRulerStyle,
} from 'src/app/timeline/components/style-model';
import {
  getMinTimeSpanForHistogram,
  getTickTimeNs,
} from './calculator/human-friendly-tick';
import { formatDurationMs } from 'src/app/utils/time-format-util';
import { BigIntTimeUtil } from 'src/app/utils/bigint-time-util';

export interface TimelineHoverOverlayRequest {
  timeNs: bigint;
  timelineId: number;
  overlay: TimelineHoverOverlay;
  isMouseOnTimeline?: boolean;
  isStickyHeaderHover?: boolean;
}

interface HorizontalSmoothScrollState {
  readonly startTimeMs: number;
  readonly durationMs: number;
  readonly fromTimeNs: bigint;
  readonly toTimeNs: bigint;
}

@Component({
  selector: 'khi-timeline-frame',
  templateUrl: './timeline-frame.component.html',
  styleUrls: ['./timeline-frame.component.scss'],
  imports: [
    CommonModule,
    TimelineLegendComponent,
    TimelineHorizontalScrollbarComponent,
    AngularSplitModule,
    TimelineIndexComponent,
    TimelineRulerComponent,
    TimelineChartComponent,
    TimelineCornerIndicatorComponent,
    CaptureShiftKeyDirective,
    MatIconModule,
    KHIIconRegistrationModule,
    TimelineHoverOverlayComponent,
  ],
  providers: [RenderingLoopManager],
})
/**
 * TimelineFrameComponent is the main component for the timeline view.
 * It manages the layout of the timeline, including the index area, ruler, chart area, and sticky headers.
 * It also handles user interactions such as scrolling, zooming, and selection.
 *
 * The layout is managed by CSS Grid with native vertical scrolling and viewport-relative virtual horizontal scrolling
 * driven by bigint viewportLeftTimeNs and pixelsPerNs to avoid browser DOM scrollLeft clamping on long archives.
 */
export class TimelineFrameComponent implements AfterViewInit {
  protected readonly HEADER_HEIGHT = 60;
  protected readonly GUTTER_WIDTH = 8;
  protected readonly MIN_TICK_WIDTH_PX = 10;
  protected readonly MAX_HISTOGRAM_SIZE = 10000;
  protected readonly BASE_SCALE_SENSITIVITY = 0.001;
  protected readonly HORIZONTAL_SCROLLBAR_HEIGHT_PX = 14;
  protected readonly HORIZONTAL_SMOOTH_SCROLL_DURATION_MS = 220;
  protected readonly CURSOR_VISIBILITY_MARGIN_PX = 200;
  private readonly WHEEL_DELTA_LINE_PX = 16;
  /**
   * The detection area margin in pixels to scroll the viewport when the cursor is outside the viewport.
   * If the cursor is very close to the edge of the viewport, the viewport will scroll to keep the cursor in the viewport.
   */
  protected readonly CURSOR_SCROLL_MARGIN_IN_PX = 100;
  /**
   * The margin in pixels to scroll the viewport when the selected timeline is outside the viewport.
   * If the selected timeline is very close to the edge of the viewport, the viewport will scroll to keep the selected timeline in the viewport.
   */
  protected readonly TIMELINE_SELECTION_MARGIN_IN_PX = 100;

  private readonly ngZone = inject(NgZone);
  private readonly destroyRef = inject(DestroyRef);
  private readonly renderingLoopManager = inject(RenderingLoopManager);

  private readonly container = viewChild<ElementRef<HTMLElement>>('container');
  private readonly indexSplitArea =
    viewChild<ElementRef<HTMLElement>>('indexSplitArea');
  private readonly timelineRuler = viewChild(TimelineRulerComponent);
  private readonly timelineCharts = viewChildren(TimelineChartComponent);

  /**
   * Whether to display the floating timeline legend in the bottom-left corner of the chart.
   */
  readonly showLegend = input<boolean>(true);
  /**
   * Whether to display the split pane resizer handle icon.
   */
  readonly showResizerHandle = input<boolean>(true);
  /**
   * Suppresses interactive-only chrome (scroll-mode corner indicator, per-row menus, scrollbars, hover cursors) and clamps ruler edge labels for headless static PNG capture.
   */
  readonly staticExport = input<boolean>(false);
  /**
   * Width of the left resource index pane in CSS pixels.
   */
  readonly indexPaneSize = input<number>(300);

  /**
   * Indicates whether all child timeline charts have initialized their WebGL contexts and are ready to render.
   */
  readonly readyToRender = computed(() => {
    const charts = this.timelineCharts();
    return charts.length > 0 && charts.every((chart) => chart.readyToRender());
  });

  /**
   * Synchronizes the viewport state with the target viewportLeftTimeNs and pixelsPerNs,
   * resets vertical scroll to the top, syncs measured container dimensions, and invalidates child canvases.
   */
  public syncViewportAndInvalidate(
    viewportLeftTimeNs = this.viewportLeftTimeNs(),
    pixelsPerNs = this.pixelsPerNs(),
  ): void {
    this.cancelHorizontalSmoothScroll();
    this.pendingVerticalSmoothScrollTop = null;
    this.pendingHorizontalPanDeltaPx = 0;
    this.pendingVerticalDragDeltaY = 0;
    this.viewportLeftTimeNs.set(viewportLeftTimeNs);
    this.pixelsPerNs.set(pixelsPerNs);
    const container = this.container();
    if (container) {
      const el = container.nativeElement;
      const rect = el.getBoundingClientRect();
      if (rect.height > 0 && rect.width > 0) {
        this.viewportHeight.set(rect.height - this.HEADER_HEIGHT);
        this.containerWidth.set(
          el.clientWidth > 0 ? el.clientWidth : rect.width,
        );
        this.verticalScrollbarWidthPx.set(
          Math.max(0, el.offsetWidth - el.clientWidth),
        );
      }
      const indexSplitArea = this.indexSplitArea();
      if (indexSplitArea) {
        const indexRect = indexSplitArea.nativeElement.getBoundingClientRect();
        if (indexRect.width > 0) {
          this.indexAreaWidthPixels.set(indexRect.width);
        }
      }
      el.scrollTop = 0;
      this.viewportScrollTop.set(0);
    }
    this.timelineRuler()?.syncCanvasSize();
    for (const chart of this.timelineCharts()) {
      chart.syncCanvasSize();
      chart.invalidate = true;
    }
  }

  /**
   * Style configuration for the timeline chart area.
   */
  readonly chartStyle = input.required<TimelineChartStyle>();
  /**
   * Style configuration for the timeline ruler.
   */
  readonly rulerStyle = input.required<TimelineRulerStyle>();
  /**
   * The number of pixels to overdraw horizontally outside the viewport.
   * Increasing this value reduces blank areas during fast scrolling but increases rendering cost.
   */
  readonly horizontalOverdrawInPx = input<number>(300);
  /**
   * The number of timelines to overdraw vertically outside the viewport.
   * Increasing this value reduces blank areas during fast scrolling but increases rendering cost.
   */
  readonly verticalOverdrawTimelineCount = input<number>(10);

  /**
   * The list of timelines to display.
   */
  readonly timelines = input<readonly ReadonlyDomainElement<Timeline>[]>([]);

  /**
   * Current set of collapsed timeline IDs.
   */
  readonly collapsedTimelineIds = input<ReadonlySet<number>>(new Set());

  /**
   * The unique ID of the inspection data.
   * This is used to detect when the inspection data has changed to refresh timeline renderer cache.
   */
  readonly inspectionDataUniqueID = input<string>('');
  /**
   * The StyleStore containing all color and layout styling definitions.
   */
  readonly styleStore = input.required<StyleStoreLike>();

  /**
   * The minimum time in nanoseconds for the query range.
   * This is used as the start time for the timeline view.
   */
  readonly minQueryLogTimeNs = input<bigint>(0n);
  /**
   * The maximum time in nanoseconds for the query range.
   * This is used as the end time for the timeline view.
   */
  readonly maxQueryLogTimeNs = input<bigint>(0n);

  /**
   * The list of all logs without filtering.
   * Used for calculating the background histogram.
   */
  readonly allLogs = input<ReadonlyDomainElement<Log>[]>([]);
  /**
   * The bitset of filtered log IDs.
   * Used for showing filtering state on the timeline.
   */
  readonly filteredLogIds = input<IdBitset>(IdBitset.createEmpty());

  /**
   * The bitset of all log IDs.
   */
  protected readonly allLogIds = computed(() => {
    return IdBitset.fromSequential(this.allLogs().length);
  });

  /**
   * Reports whether an active log filter excludes at least one log from matching.
   */
  protected readonly isLogFilterActive = computed(() => {
    return this.filteredLogIds().size < this.allLogs().length;
  });

  /**
   * The minimum time span for a single histogram bucket.
   * Calculated based on the total time range and the maximum number of buckets.
   */
  protected readonly minTimeSpanForHistogram = computed(() => {
    const minQueryTime = this.minQueryLogTimeNs();
    const maxQueryTime = this.maxQueryLogTimeNs();
    return getMinTimeSpanForHistogram(
      this.MAX_HISTOGRAM_SIZE,
      minQueryTime,
      maxQueryTime,
    );
  });

  /**
   * Cache for the histogram of all logs.
   */
  protected readonly allLogsHistogramCache = computed(() => {
    const minTimeSpanForHistogram = this.minTimeSpanForHistogram();
    const minQueryTime = this.minQueryLogTimeNs();
    const maxQueryTime = this.maxQueryLogTimeNs();
    const allLogs = this.allLogs();
    const allLogIds = this.allLogIds();
    return new HistogramCache(
      this.styleStore().severities,
      allLogs,
      allLogIds,
      minTimeSpanForHistogram,
      minQueryTime,
      maxQueryTime,
    );
  });

  /**
   * Cache for the histogram of filtered logs.
   * It shares the same time range and bucket size as the allLogsHistogramCache.
   */
  protected readonly filteredLogsHistogramCache = computed(() => {
    const allLogIds = this.allLogIds();
    const filteredLogIds = this.filteredLogIds();
    // Reuse the full-archive histogram when the filtered log set matches all logs to avoid a redundant full-log scan on large inspections.
    if (
      allLogIds.size > 0 &&
      filteredLogIds.size === allLogIds.size &&
      filteredLogIds.equals(allLogIds)
    ) {
      return this.allLogsHistogramCache();
    }
    const minTimeSpanForHistogram = this.minTimeSpanForHistogram();
    const minQueryTime = this.minQueryLogTimeNs();
    const maxQueryTime = this.maxQueryLogTimeNs();
    const allLogs = this.allLogs();
    return new HistogramCache(
      this.styleStore().severities,
      allLogs,
      filteredLogIds,
      minTimeSpanForHistogram,
      minQueryTime,
      maxQueryTime,
    );
  });

  /**
   * The time at the left edge of the viewport in nanoseconds.
   * This is a two-way bound signal (model).
   */
  readonly viewportLeftTimeNs = model<bigint>(0n);

  /**
   * The scale of the timeline in pixels per nanosecond.
   * This is a two-way bound signal (model).
   */
  readonly pixelsPerNs = model<number>(1e-6);

  /**
   * Whether the initial scale calculation has already been applied.
   * If true, auto-scaling on load is skipped to preserve the current scale.
   */
  readonly initialScaleApplied = model<boolean>(false);

  /**
   * Requested horizontal viewport time range to apply once layout and archive bounds are ready.
   */
  readonly requestedViewportTimeRange = input<ViewportTimeRange | null>(null);

  /**
   * One-shot cursor timestamp for which automatic horizontal panning should be suppressed.
   */
  readonly suppressedCursorAutoPanTimeNs = input<bigint | null>(null);

  /**
   * Emits once a non-null requestedViewportTimeRange has been consumed.
   */
  readonly requestedViewportTimeRangeConsumed = output<void>();

  /**
   * Emits once a pending suppressedCursorAutoPanTimeNs has been consumed or superseded by manual navigation.
   */
  readonly suppressedCursorAutoPanConsumed = output<void>();

  /**
   * Emits the visible horizontal viewport time range after zoom/pan updates, or null when showing the default full-archive view.
   */
  readonly viewportTimeRangeChange = output<ViewportTimeRange | null>();
  /**
   * Highlights for timelines (rows).
   * Key is the timeline ID, value is the highlight type (Hovered, Selected, etc.).
   */
  readonly timelineHighlights = input<TimelineHighlight>({});

  /**
   * Highlights for items within the timeline chart (events, revisions).
   * Key is the log index, value is the highlight type.
   */
  readonly timelineChartItemHighlights = input<TimelineChartItemHighlight>({});

  /**
   * The index of the log that is currently selected, or 0xFFFFFFFF if none.
   */
  readonly selectedLogIndex = input<number>(0xffffffff);

  /**
   * Bitset of highlighted log indices.
   */
  readonly highlightedLogIndexBitset = input<IdBitset>(IdBitset.createEmpty());

  /**
   * Request to show a hover overlay.
   */
  readonly timelineHoverOverlayRequest =
    input<TimelineHoverOverlayRequest | null>(null);
  protected readonly timelineHoverOverlay = computed(() => {
    const request = this.timelineHoverOverlayRequest();
    if (!request) {
      return null;
    }
    if (!request.isMouseOnTimeline) {
      const vpLeftTimeNs = this.viewportLeftTimeNs();
      const vpWidth = this.viewportWidth();
      const pixelsPerNs = this.pixelsPerNs();
      const vpRightTimeNs =
        vpLeftTimeNs + BigInt(Math.round(vpWidth / pixelsPerNs));

      if (request.timeNs < vpLeftTimeNs || request.timeNs > vpRightTimeNs) {
        return null;
      }

      const visible = this.visibleTimelines();
      const sticky = this.stickyTimelines();
      const isVisible =
        visible.some((t) => t.id === request.timelineId) ||
        sticky.some((t) => t.id === request.timelineId);

      if (!isVisible) {
        return null;
      }
    }
    return request.overlay;
  });
  protected readonly timelineHoverOverlayOffsetX = computed(() => {
    const request = this.timelineHoverOverlayRequest();
    if (request === null) {
      return 0;
    }
    const horizontalScrollCalculator = this.horizontalScrollCalculator();
    return horizontalScrollCalculator.timeNsToViewportOffsetPx(
      request.timeNs,
      this.viewportLeftTimeNs(),
      this.pixelsPerNs(),
    );
  });
  protected readonly timelineHoverOverlayOffsetY = computed(() => {
    const request = this.timelineHoverOverlayRequest();
    if (request === null) {
      return 0;
    }
    if (request.isStickyHeaderHover) {
      const stickyTimelines = this.stickyTimelines();
      const stickyIndex = stickyTimelines.findIndex(
        (t) => t.id === request.timelineId,
      );
      if (stickyIndex !== -1) {
        let stickyBottom = 0;
        const styleStore = this.styleStore();
        for (let i = 0; i <= stickyIndex; i++) {
          const tType =
            styleStore?.getTimelineType(stickyTimelines[i].type.id) ??
            stickyTimelines[i].type;
          stickyBottom += tType.height * BASE_ROW_HEIGHT;
        }
        return stickyBottom + this.viewportScrollTop();
      }
    }
    const verticalScrollCalculator = this.verticalScrollCalculator();
    return verticalScrollCalculator.timelineIDToTimelineBottomOffset(
      request.timelineId,
    );
  });

  /**
   * Returns the currently selected timeline based on the timelineHighlights input.
   */
  protected readonly selectedTimeline = computed(() => {
    const highlights = this.timelineHighlights();
    const timelines = this.timelines();
    const selectedHighlight = Object.entries(highlights).find(
      ([, type]) => type === TimelineHighlightType.Selected,
    );
    const selectedTimelineID = selectedHighlight
      ? Number(selectedHighlight[0])
      : null;
    return selectedHighlight
      ? (timelines.find((timeline) => timeline.id === selectedTimelineID) ??
          null)
      : null;
  });

  /**
   * Returns the actual timeline that contains the currently selected log.
   */
  protected readonly selectedLogTimeline = computed(() => {
    let logIndex = this.selectedLogIndex();
    if (logIndex === 0xffffffff || logIndex === undefined || logIndex < 0) {
      const highlights = this.timelineChartItemHighlights();
      const findResult = Object.entries(highlights).find(([, value]) => {
        return value === TimelineChartItemHighlightType.Selected;
      });
      if (findResult === undefined) {
        return null;
      }
      logIndex = Number(findResult[0]);
    }
    const allLogs = this.allLogs();
    const log = allLogs[logIndex];
    if (!log) {
      return null;
    }
    const timelines = this.timelines();

    // If the currently selected timeline already contains the selected log,
    // we should prioritize it to prevent jumping to another timeline that shares the log.
    const currentSelected = this.selectedTimeline();
    if (currentSelected?.hasLog(log)) {
      return currentSelected;
    }

    return timelines.find((timeline) => timeline.hasLog(log)) ?? null;
  });

  /**
   * Current cursor position time in nanoseconds.
   */
  readonly cursorTimeNs = input<bigint>(0n);

  /**
   * Current cursor position offset from the left of the visible chart viewport in pixels.
   */
  protected readonly cursorOffsetLeft = computed<number>(() => {
    const horizontalScrollCalculator = this.horizontalScrollCalculator();
    const cursorTimeNs = this.cursorTimeNs();
    const minQueryLogTimeNs = this.minQueryLogTimeNs();
    const clampedTimeNs =
      cursorTimeNs > 0n && cursorTimeNs < minQueryLogTimeNs
        ? minQueryLogTimeNs
        : cursorTimeNs;
    return horizontalScrollCalculator.timeNsToViewportOffsetPx(
      clampedTimeNs,
      this.viewportLeftTimeNs(),
      this.pixelsPerNs(),
    );
  });

  /**
   * Indicates whether the primary cursor lies near or inside the visible chart viewport.
   */
  protected readonly isCursorVisible = computed<boolean>(() => {
    const offsetPx = this.cursorOffsetLeft();
    const maxOffsetPx =
      Math.max(0, this.viewportWidth()) + this.CURSOR_VISIBILITY_MARGIN_PX;
    return (
      offsetPx >= -this.CURSOR_VISIBILITY_MARGIN_PX && offsetPx <= maxOffsetPx
    );
  });

  /**
   * Full ISO-like timestamp string of the primary cursor for tooltips and accessibility labels.
   */
  protected readonly cursorTimeFullString = computed(() => {
    return this.formatShiftedIsoWithoutZ(this.cursorTimeNs());
  });

  /**
   * Compact HH:MM:SS.mmm time string displayed inside the primary cursor playhead pill.
   */
  protected readonly cursorTimeString = computed(() => {
    return this.cursorTimeFullString().slice(11, 23);
  });

  /**
   * Secondary cursor position time in nanoseconds, representing the log timestamp when it differs from the selected revision's changedTime.
   */
  readonly secondaryCursorTimeNs = input<bigint>(0n);

  /**
   * Whether a secondary log timestamp cursor should be displayed.
   */
  protected readonly hasSecondaryCursor = computed<boolean>(() => {
    const primary = this.cursorTimeNs();
    const secondary = this.secondaryCursorTimeNs();
    return primary > 0n && secondary > 0n && primary !== secondary;
  });

  /**
   * Secondary cursor position offset from the left of the visible chart viewport in pixels.
   */
  protected readonly secondaryCursorOffsetLeft = computed<number>(() => {
    const horizontalScrollCalculator = this.horizontalScrollCalculator();
    const secondaryTimeNs = this.secondaryCursorTimeNs();
    const minQueryLogTimeNs = this.minQueryLogTimeNs();
    const clampedTimeNs =
      secondaryTimeNs > 0n && secondaryTimeNs < minQueryLogTimeNs
        ? minQueryLogTimeNs
        : secondaryTimeNs;
    return horizontalScrollCalculator.timeNsToViewportOffsetPx(
      clampedTimeNs,
      this.viewportLeftTimeNs(),
      this.pixelsPerNs(),
    );
  });

  /**
   * Indicates whether the secondary cursor is active and lies near or inside the visible chart viewport.
   */
  protected readonly isSecondaryCursorVisible = computed<boolean>(() => {
    if (!this.hasSecondaryCursor()) {
      return false;
    }
    const offsetPx = this.secondaryCursorOffsetLeft();
    const maxOffsetPx =
      Math.max(0, this.viewportWidth()) + this.CURSOR_VISIBILITY_MARGIN_PX;
    return (
      offsetPx >= -this.CURSOR_VISIBILITY_MARGIN_PX && offsetPx <= maxOffsetPx
    );
  });

  /**
   * Full ISO-like timestamp string of the secondary cursor for tooltips and accessibility labels.
   */
  protected readonly secondaryCursorTimeFullString = computed(() => {
    return this.formatShiftedIsoWithoutZ(this.secondaryCursorTimeNs());
  });

  /**
   * Compact HH:MM:SS.mmm time string displayed inside the secondary cursor pill.
   */
  protected readonly secondaryCursorTimeString = computed(() => {
    return this.secondaryCursorTimeFullString().slice(11, 23);
  });

  /**
   * Signed duration string between the secondary log timestamp and the primary cursor time (e.g., "+3.5s", "-180ms").
   */
  protected readonly secondaryCursorDeltaString = computed(() => {
    const deltaMs = BigIntTimeUtil.NsToNumberMs(
      this.secondaryCursorTimeNs() - this.cursorTimeNs(),
    );
    const sign = deltaMs >= 0 ? '+' : '-';
    return `${sign}${formatDurationMs(Math.abs(deltaMs))}`;
  });

  /**
   * Collision-aware header pill offsets and clipped delta bridge layout for the active cursors.
   */
  protected readonly cursorOverlayLayout = computed<CursorOverlayLayout>(() => {
    return calculateCursorOverlayLayout({
      primaryOffsetPx: this.cursorOffsetLeft(),
      secondaryOffsetPx: this.hasSecondaryCursor()
        ? this.secondaryCursorOffsetLeft()
        : null,
      viewportWidthPx: this.viewportWidth(),
    });
  });

  private formatShiftedIsoWithoutZ(timeNs: bigint): string {
    const timeMs = BigIntTimeUtil.NsToNumberMs(timeNs);
    const shiftedDate = new Date(
      timeMs + this.timezoneShiftHours() * 60 * 60 * 1000,
    );
    return shiftedDate.toISOString().slice(0, 23);
  }

  /**
   * Emitted when the user hovers over a timeline (row).
   */
  readonly hoverOnTimeline = output<Timeline>();
  /**
   * Emitted when the user clicks on a timeline (row).
   */
  readonly clickOnTimeline = output<Timeline>();
  /**
   * Emitted when requesting to toggle collapse state for a timeline.
   */
  readonly toggleCollapseTimeline = output<Timeline>();
  /**
   * Emitted when requesting to expand children timelines for a timeline.
   */
  readonly expandChildren = output<Timeline>();
  /**
   * Emitted when requesting to collapse children timelines for a timeline.
   */
  readonly collapseChildren = output<Timeline>();
  /**
   * Emitted when toggling timeline registration in the CEL debugger.
   */
  readonly toggleDebugTimeline = output<Timeline>();
  /**
   * Emitted when requesting to exclude a specific timeline.
   */
  readonly excludeTimeline = output<Timeline>();
  /**
   * Emitted when requesting to exclude all timelines of a specific type.
   */
  readonly excludeTimelineType = output<string>();

  /**
   * Emitted when the user hovers over an item (event or revision) in the chart.
   */
  readonly hoverOnTimelineItem = output<TimelineChartMouseEvent>();
  /**
   * Emitted when the user clicks on an item (event or revision) in the chart.
   */
  readonly clickOnTimelineItem = output<TimelineChartMouseEvent>();

  /**
   * Emitted when the mouse enters the chart area.
   */
  readonly mouseEnterChart = output<void>();
  /**
   * Emitted when the mouse leaves the chart area.
   */
  readonly mouseLeaveChart = output<void>();

  /**
   * Emitted when the mouse enters the sticky header area.
   */
  readonly mouseEnterStickyHeader = output<void>();
  /**
   * Emitted when the mouse leaves the sticky header area.
   */
  readonly mouseLeaveStickyHeader = output<void>();

  /**
   * Active time range filter from ViewStateService.
   */
  readonly timeRangeFilter = input<TimeRangeFilter | null>(null);

  /**
   * Emitted when the user selects a time range by dragging on the ruler.
   */
  readonly timeRangeSelected = output<TimeRangeFilter>();

  /**
   * Emitted when the user clears the active time range filter from the ruler.
   */
  readonly timeRangeCleared = output<void>();

  protected readonly activeTimeRangeNs = computed<TimeRangeNs | null>(() => {
    const filter = this.timeRangeFilter();
    if (!filter) return null;
    return {
      startNs: filter.startTime,
      endNs: filter.endTime,
    };
  });

  protected readonly previewTimeRangeNs = signal<TimeRangeNs | null>(null);

  protected readonly activeRangeBodyStyle =
    computed<TimeRangeOverlayStyle | null>(() => {
      const range = this.activeTimeRangeNs();
      if (!range) return null;
      return clipTimeRangeToSpan(
        range.startNs,
        range.endNs,
        this.viewportLeftTimeNs(),
        this.viewportWidth(),
        this.pixelsPerNs(),
      );
    });

  protected readonly previewRangeBodyStyle =
    computed<TimeRangeOverlayStyle | null>(() => {
      const range = this.previewTimeRangeNs();
      if (!range) return null;
      return clipTimeRangeToSpan(
        range.startNs,
        range.endNs,
        this.viewportLeftTimeNs(),
        this.viewportWidth(),
        this.pixelsPerNs(),
      );
    });

  protected onRulerTimeRangeSelected(range: TimeRangeNs): void {
    let startNs = range.startNs > 0n ? range.startNs : 0n;
    let endNs = range.endNs > startNs ? range.endNs : startNs;
    const minLogNs = this.minQueryLogTimeNs();
    const maxLogNs = this.maxQueryLogTimeNs();
    if (maxLogNs > minLogNs) {
      if (startNs < minLogNs) startNs = minLogNs;
      if (startNs > maxLogNs) startNs = maxLogNs;
      if (endNs < startNs) endNs = startNs;
      if (endNs > maxLogNs) endNs = maxLogNs;
    }
    if (endNs > startNs) {
      this.timeRangeSelected.emit({
        startTime: startNs,
        endTime: endNs,
      });
    }
  }

  /**
   * The timezone shift in hours from UTC.
   */
  readonly timezoneShiftHours = input<number>(0);
  protected readonly timezoneShiftLabel = computed(() => {
    if (this.timezoneShiftHours() >= 0) {
      return `UTC +${this.timezoneShiftHours()}`;
    } else {
      return `UTC -${this.timezoneShiftHours()}`;
    }
  });

  /**
   * Sensitivity factor for mouse wheel zooming.
   */
  readonly scrollSensitivity = input<number>(20);
  /**
   * Sensitivity factor for trackpad pinch zooming (or Ctrl + Wheel).
   */
  readonly spreadGestureSensitivity = input<number>(5);

  /**
   * ViewModel for the timeline chart area.
   * Contains only the timelines and logs that are currently visible (or within the overdraw margin).
   */
  protected readonly chartViewModel = computed<TimelineChartViewModel>(() => {
    return {
      inspectionDataUniqueID: this.inspectionDataUniqueID(),
      timelinesInDrawArea: this.visibleTimelines(),
      logBeginTime: this.minQueryLogTimeNs(),
      logEndTime: this.maxQueryLogTimeNs(),
      styleStore: this.styleStore(),
    };
  });

  /**
   * ViewModel for the sticky headers in the chart area.
   */
  protected readonly stickyChartViewModel = computed<TimelineChartViewModel>(
    () => {
      return {
        inspectionDataUniqueID: this.inspectionDataUniqueID(),
        timelinesInDrawArea: this.stickyTimelines(),
        logBeginTime: this.minQueryLogTimeNs(),
        logEndTime: this.maxQueryLogTimeNs(),
        styleStore: this.styleStore(),
      };
    },
  );

  /**
   * Interval of ticks in nanoseconds for the ruler.
   */
  protected readonly tickTimeNs = computed(() => {
    return getTickTimeNs(this.pixelsPerNs(), this.MIN_TICK_WIDTH_PX);
  });

  /**
   * ViewModel for the ruler.
   */
  protected readonly rulerViewModel = computed<TimelineRulerViewModel>(() => {
    return this.rulerViewModelCalculator().generateRulerViewModel(
      this.contentLeftTime(),
      this.pixelsPerNs(),
      this.viewportWidth(),
      this.timezoneShiftHours(),
      this.allLogsHistogramCache(),
      this.filteredLogsHistogramCache(),
    );
  });

  /**
   * Calculator for vertical scrolling and layout of rows.
   */
  protected readonly verticalScrollCalculator = computed(() => {
    this.styleStore()?.stylesUpdated?.();
    return new VerticalScrollCalculator(
      this.timelines(),
      this.verticalOverdrawTimelineCount(),
      this.styleStore(),
    );
  });

  /**
   * Calculator for horizontal scrolling and time-to-pixel conversion.
   */
  protected readonly horizontalScrollCalculator = computed(() => {
    return new HorizontalScrollCalculator(
      this.minQueryLogTimeNs(),
      this.maxQueryLogTimeNs(),
      this.horizontalOverdrawInPx(),
    );
  });

  private readonly rulerViewModelCalculator = computed(() => {
    return new RulerViewModelBuilder(this.horizontalOverdrawInPx());
  });

  /**
   * The width of the index area in pixels. Updated by ResizeObserver.
   */
  protected readonly indexAreaWidthPixels = signal<number>(0);
  /**
   * The total width of the container in pixels. Updated by ResizeObserver.
   */
  protected readonly containerWidth = signal(0);
  /**
   * The width of the viewport (chart area) in pixels.
   */
  protected readonly viewportWidth = computed(() => {
    return (
      this.containerWidth() - this.indexAreaWidthPixels() - this.GUTTER_WIDTH
    );
  });
  /**
   * The height of the viewport in pixels. Updated by ResizeObserver.
   */
  protected readonly viewportHeight = signal(0);
  /**
   * Width of the native vertical scrollbar on the scroll container in CSS pixels, used to inset the custom horizontal scrollbar.
   */
  protected readonly verticalScrollbarWidthPx = signal(0);
  /**
   * The current vertical scroll position of the viewport. Updated by scroll event listener.
   */
  protected readonly viewportScrollTop = signal(0);
  /**
   * Indicates whether the Shift key is currently pressed.
   * Used for switching between scrolling and zooming (when Shift is held).
   */
  protected readonly shiftStatus = signal(false);

  /**
   * Indicates whether the Alt key is currently pressed.
   * Used for hiding events on the timeline while Alt is held.
   */
  protected readonly altStatus = signal(false);

  /**
   * Emitted when the Alt key hold state changes.
   */
  readonly altStatusChange = output<boolean>();

  /**
   * Updates the internal Alt key state and notifies parent components.
   *
   * @param status Whether the Alt key is currently held.
   */
  protected onAltStatusChange(status: boolean): void {
    this.altStatus.set(status);
    this.altStatusChange.emit(status);
  }

  /**
   * Indicates whether the scale mode is enabled from the ruler.
   */
  protected readonly scaleModeFromRuler = signal(false);

  /**
   * The current scale mode.
   */
  protected readonly scaleMode = computed(() => {
    return this.scaleModeFromRuler() || this.shiftStatus();
  });

  /**
   * The list of timelines that are currently visible in the vertically scrollable viewport.
   */
  protected readonly visibleTimelines = computed(() => {
    const scrollY = this.viewportScrollTop();
    const visibleHeight = this.viewportHeight();
    return this.verticalScrollCalculator().timelinesInDrawArea(
      scrollY,
      visibleHeight,
    );
  });

  /**
   * The list of timelines that should be sticky at the top of the viewport.
   */
  protected readonly stickyTimelines = computed(() => {
    return this.verticalScrollCalculator().stickyTimelines(
      this.viewportScrollTop(),
    );
  });

  /**
   * The total height of the sticky timelines in pixels.
   */
  protected readonly stickyHeaderHeight = computed(() => {
    const stickyTimelines = this.stickyTimelines();
    const styleStore = this.styleStore();
    let height = 0;
    for (const t of stickyTimelines) {
      let tType = t.type;
      if (styleStore) {
        try {
          tType = styleStore.getTimelineType(t.type.id) ?? t.type;
        } catch {
          tType = t.type;
        }
      }
      height += tType.height * BASE_ROW_HEIGHT;
    }
    return height;
  });

  /**
   * The maximum possible height of the sticky header in pixels.
   */
  protected readonly maxStickyHeaderHeight = signal(500); // TODO: calculate the maximum possible value based on the actual style included in the data.

  /**
   * The total height of all timelines content in pixels.
   */
  protected readonly totalContentHeight = computed(() => {
    return this.verticalScrollCalculator().totalHeight;
  });

  /**
   * The vertical offset of the visible content from the top of the container.
   * This is used to implement virtual scrolling by translating the content container.
   */
  protected readonly contentVerticalOffset = computed(() => {
    return this.verticalScrollCalculator().topDrawAreaOffset(
      this.viewportScrollTop(),
    );
  });

  /**
   * The total height of the rendered content (visible subset) in pixels.
   */
  protected readonly totalContentRenderHeight = computed(() => {
    return this.verticalScrollCalculator().totalRenderHeight(
      this.viewportHeight(),
    );
  });

  /**
   * The width of the rendered content (horizontal subset) in pixels.
   */
  protected readonly totalRenderContentWidth = computed(() => {
    return this.horizontalScrollCalculator().totalRenderWidth(
      this.viewportWidth(),
    );
  });

  /**
   * Metrics describing thumb geometry and scrollability for the custom horizontal scrollbar.
   */
  protected readonly horizontalScrollbarMetrics = computed(() => {
    const vpWidth = this.viewportWidth();
    return this.horizontalScrollCalculator().scrollbarMetrics(
      this.viewportLeftTimeNs(),
      this.pixelsPerNs(),
      vpWidth,
      vpWidth,
    );
  });

  /**
   * Indicates whether the custom horizontal scrollbar should be rendered in interactive mode.
   */
  protected readonly showHorizontalScrollbar = computed(() => {
    return !this.staticExport() && this.horizontalScrollbarMetrics().scrollable;
  });

  /**
   * Extra bottom scroll clearance reserved when the horizontal scrollbar is visible so the bottom row is not obscured.
   */
  protected readonly scrollbarClearancePx = computed(() => {
    return this.showHorizontalScrollbar()
      ? this.HORIZONTAL_SCROLLBAR_HEIGHT_PX
      : 0;
  });

  /**
   * Left edge of the visible chart viewport in rendered canvas logical pixels.
   */
  protected readonly visibleViewportLeftPx = computed(() => {
    return -this.contentHorizontalOffset();
  });

  /**
   * Non-negative visible width of the chart viewport in logical pixels.
   */
  protected readonly visibleViewportWidthPx = computed(() => {
    return Math.max(0, this.viewportWidth());
  });

  /**
   * The viewport-relative horizontal translateX offset of the rendered canvas area in pixels.
   * Always stays within [-extraOffsetWidthInPx - tickWidthPx, 0].
   */
  protected readonly contentHorizontalOffset = computed(() => {
    return this.horizontalScrollCalculator().leftDrawAreaOffsetPx(
      this.viewportLeftTimeNs(),
      this.tickTimeNs(),
      this.pixelsPerNs(),
    );
  });

  /**
   * The time corresponding to the left edge of the rendered content area in nanoseconds.
   */
  protected readonly contentLeftTime = computed(() => {
    return this.horizontalScrollCalculator().leftDrawAreaTimeNs(
      this.viewportLeftTimeNs(),
      this.tickTimeNs(),
      this.pixelsPerNs(),
    );
  });

  /**
   * Whether the user is currently grabbing the chart or not.
   */
  private readonly isGrabbing = signal(false);

  /**
   * Whether the user is currently grabbing and moving the chart or not.
   * This is needed in addition to isGrabbing not to prevent click event by applying pointer-events: none to the chart area just by mouse down event.
   */
  protected readonly isGrabbingAndMoving = signal(false);

  /**
   * The position of the last mouse down event.
   */
  private readonly lastMouseDownPosition: { x: number; y: number } = {
    x: 0,
    y: 0,
  };

  /**
   * Guards wheel zoom calculations so at most one zoom update runs per render frame.
   */
  private isScaling = false;
  private pendingHorizontalPanDeltaPx = 0;
  private horizontalPanScheduled = false;
  private pendingVerticalDragDeltaY = 0;
  private verticalDragScheduled = false;
  private horizontalSmoothScroll: HorizontalSmoothScrollState | null = null;
  private pendingVerticalSmoothScrollTop: number | null = null;
  private readonly isViewportReady = computed(
    () =>
      this.initialScaleApplied() &&
      this.viewportHeight() > 0 &&
      this.viewportWidth() > 0,
  );
  // Tracks whether the current viewport deviates from default auto-fit so untouched initial loads do not write zoom params to the URL.
  private readonly customViewportActive = signal(false);

  constructor() {
    // Applies a requested horizontal viewport range or default auto-fit once inspection data and viewport width are ready.
    effect(() => {
      const dataID = this.inspectionDataUniqueID();
      const minTimeNs = this.minQueryLogTimeNs();
      const maxTimeNs = this.maxQueryLogTimeNs();
      const viewportWidth = this.viewportWidth();
      const requestedRange = this.requestedViewportTimeRange();

      if (!dataID || viewportWidth <= 0 || maxTimeNs <= minTimeNs) {
        return;
      }

      if (requestedRange !== null) {
        if (requestedRange.endTime > requestedRange.startTime) {
          this.applyRequestedViewportRange(
            requestedRange,
            minTimeNs,
            maxTimeNs,
            viewportWidth,
          );
          this.requestedViewportTimeRangeConsumed.emit();
          return;
        }
        this.requestedViewportTimeRangeConsumed.emit();
      }

      if (untracked(this.initialScaleApplied)) {
        return;
      }
      this.initialScaleApplied.set(true);
      this.customViewportActive.set(false);

      const overdrawX = untracked(this.horizontalOverdrawInPx);
      const drawMargin = overdrawX * 0.1; // Scroll and scale to match viewport to show 10% of margin area.
      const pixelsPerNs =
        Math.max(1, viewportWidth + 2 * drawMargin) /
        Math.max(1, Number(maxTimeNs - minTimeNs));
      const viewportLeftTimeNs =
        minTimeNs - BigInt(Math.round(drawMargin / pixelsPerNs));

      this.pixelsPerNs.set(pixelsPerNs);
      this.viewportLeftTimeNs.set(viewportLeftTimeNs);
      this.viewportTimeRangeChange.emit(null);
    });

    // Emits the visible horizontal viewport range whenever a custom zoom or pan updates the viewport.
    effect(() => {
      if (!this.customViewportActive() || !this.initialScaleApplied()) {
        return;
      }
      const viewportWidth = this.viewportWidth();
      if (viewportWidth <= 0) {
        return;
      }
      const range = this.computeActiveViewportRange(
        this.viewportLeftTimeNs(),
        this.pixelsPerNs(),
        viewportWidth,
        this.minQueryLogTimeNs(),
        this.maxQueryLogTimeNs(),
      );
      this.viewportTimeRangeChange.emit(range);
    });

    // Smoothly pans viewportLeftTimeNs when the selected cursor moves outside the visible horizontal viewport.
    effect(() => {
      const rawCursorTimeNs = this.cursorTimeNs();
      if (rawCursorTimeNs === 0n || !this.isViewportReady()) {
        // Do not scroll when there is no active log selection or before initial layout and scale are ready.
        return;
      }
      const suppressedTimeNs = untracked(this.suppressedCursorAutoPanTimeNs);
      if (suppressedTimeNs !== null) {
        this.suppressedCursorAutoPanConsumed.emit();
        if (rawCursorTimeNs === suppressedTimeNs) {
          // Preserves the URL-restored zoom window instead of panning to the restored cursor.
          return;
        }
      }
      const logMinTimeNs = untracked(this.minQueryLogTimeNs);
      if (rawCursorTimeNs <= logMinTimeNs) {
        // Do not force-scroll to the query start boundary when selecting a pre-existing initial revision.
        return;
      }
      const viewportLeftTimeNs = untracked(this.viewportLeftTimeNs);
      const viewportWidth = untracked(this.viewportWidth);
      const pixelsPerNs = untracked(this.pixelsPerNs);
      const effectiveMarginPx = Math.min(
        this.CURSOR_SCROLL_MARGIN_IN_PX,
        Math.max(0, viewportWidth / 2),
      );
      const marginNs = BigInt(Math.round(effectiveMarginPx / pixelsPerNs));
      const minCursorTimeNs = viewportLeftTimeNs + marginNs;
      const maxCursorTimeNs =
        viewportLeftTimeNs +
        BigInt(Math.round((viewportWidth - effectiveMarginPx) / pixelsPerNs));

      if (
        rawCursorTimeNs < minCursorTimeNs ||
        rawCursorTimeNs > maxCursorTimeNs
      ) {
        this.startHorizontalSmoothScroll(rawCursorTimeNs - marginNs);
      }
    });
    effect(() => {
      this.selectedLogIndex(); // Trigger effect when the selected log index changes on the same timeline.
      const logTimeline = this.selectedLogTimeline();
      const selectedTimeline = logTimeline ?? this.selectedTimeline();
      if (!selectedTimeline || !this.isViewportReady()) {
        return;
      }

      const verticalCalculator = untracked(this.verticalScrollCalculator);
      const viewportHeight = untracked(this.viewportHeight);
      const scrollbarClearance = untracked(this.scrollbarClearancePx);
      const container = this.container();
      if (!container) {
        return;
      }

      const timelineTopOffset =
        verticalCalculator.timelineIDToTimelineTopOffset(selectedTimeline.id);
      const timelineBottomOffset =
        verticalCalculator.timelineIDToTimelineBottomOffset(
          selectedTimeline.id,
        );
      const ancestorStickyHeight =
        verticalCalculator.ancestorStickyHeight(selectedTimeline);
      const topMargin = Math.min(
        ancestorStickyHeight + this.TIMELINE_SELECTION_MARGIN_IN_PX,
        viewportHeight / 2,
      );
      const bottomMargin = Math.min(
        this.TIMELINE_SELECTION_MARGIN_IN_PX,
        viewportHeight / 2,
      );
      const maxAllowedScrollTop = Math.max(
        0,
        verticalCalculator.totalHeight + scrollbarClearance - viewportHeight,
      );
      const maxScrollTop = Math.min(
        maxAllowedScrollTop,
        Math.max(0, timelineTopOffset - topMargin),
      );
      const minScrollTop = Math.min(
        maxScrollTop,
        Math.max(0, timelineBottomOffset - viewportHeight + bottomMargin),
      );
      const currentScrollTop = container.nativeElement.scrollTop;
      if (currentScrollTop < minScrollTop || currentScrollTop > maxScrollTop) {
        this.scrollVerticallySmoothly(maxScrollTop);
      }
    });
    effect(() => {
      const verticalCalculator = this.verticalScrollCalculator();
      const scrollbarClearance = this.scrollbarClearancePx();
      const container = this.container();
      if (!container) {
        return;
      }
      const maxScrollTop = Math.max(
        0,
        verticalCalculator.totalHeight +
          scrollbarClearance -
          this.viewportHeight(),
      );
      const currentOrPendingTop =
        this.pendingVerticalSmoothScrollTop ??
        container.nativeElement.scrollTop;
      if (currentOrPendingTop > maxScrollTop) {
        this.scrollVerticallySmoothly(maxScrollTop);
      }
    });
  }

  /**
   * Applies horizontal viewport updates emitted by the custom horizontal scrollbar component.
   */
  protected onHorizontalScrollbarViewportChange(
    nextViewportLeftTimeNs: bigint,
  ): void {
    this.cancelHorizontalSmoothScroll();
    this.clearSuppressedCursorAutoPan();
    this.customViewportActive.set(true);
    this.viewportLeftTimeNs.set(nextViewportLeftTimeNs);
  }

  private applyRequestedViewportRange(
    requestedRange: ViewportTimeRange,
    minTimeNs: bigint,
    maxTimeNs: bigint,
    viewportWidth: number,
  ): void {
    const calculator = untracked(this.horizontalScrollCalculator);
    const requestedSpanNs = Number(
      requestedRange.endTime - requestedRange.startTime,
    );
    const minPpn = calculator.minPixelPerNs(viewportWidth);
    const maxPpn = calculator.maxPixelPerNs();
    const rawPpn = viewportWidth / Math.max(1, requestedSpanNs);
    const clampedPpn = Math.min(maxPpn, Math.max(minPpn, rawPpn));

    let targetLeftNs = requestedRange.startTime;
    if (clampedPpn !== rawPpn) {
      // Centers the requested span when scale clamping widens or narrows the visible window.
      const centerNs =
        requestedRange.startTime +
        (requestedRange.endTime - requestedRange.startTime) / 2n;
      const visibleSpanNs = BigInt(Math.round(viewportWidth / clampedPpn));
      targetLeftNs = centerNs - visibleSpanNs / 2n;
    }

    const clampedLeftNs = calculator.clampViewportLeftTimeNs(
      targetLeftNs,
      clampedPpn,
      viewportWidth,
    );
    this.cancelHorizontalSmoothScroll();
    this.pendingHorizontalPanDeltaPx = 0;
    this.initialScaleApplied.set(true);
    this.customViewportActive.set(true);
    this.pixelsPerNs.set(clampedPpn);
    this.viewportLeftTimeNs.set(clampedLeftNs);
    // Publishes the resolved range before consuming the request so URL sync never sees an empty transition gap.
    this.viewportTimeRangeChange.emit(
      this.computeActiveViewportRange(
        clampedLeftNs,
        clampedPpn,
        viewportWidth,
        minTimeNs,
        maxTimeNs,
      ),
    );
  }

  private computeActiveViewportRange(
    viewportLeftTimeNs: bigint,
    pixelsPerNs: number,
    viewportWidth: number,
    minTimeNs: bigint,
    maxTimeNs: bigint,
  ): ViewportTimeRange | null {
    if (
      pixelsPerNs <= 0 ||
      !Number.isFinite(pixelsPerNs) ||
      maxTimeNs <= minTimeNs
    ) {
      return null;
    }
    const visibleSpanNs = BigInt(Math.round(viewportWidth / pixelsPerNs));
    const archiveSpanNs = maxTimeNs - minTimeNs;
    // Treats views spanning the entire archive duration within a 1px-per-side rounding margin as the default unzoomed view, even if cursor-anchored zoom-out lands slightly offset in overscroll margins.
    const toleranceNs = BigInt(Math.max(1, Math.round(1 / pixelsPerNs)));
    if (visibleSpanNs >= archiveSpanNs - 2n * toleranceNs) {
      return null;
    }
    return {
      startTime: viewportLeftTimeNs,
      endTime: viewportLeftTimeNs + visibleSpanNs,
    };
  }

  private clearSuppressedCursorAutoPan(): void {
    if (untracked(this.suppressedCursorAutoPanTimeNs) !== null) {
      this.suppressedCursorAutoPanConsumed.emit();
    }
  }

  handleTimelineEventForIndex(
    e: Timeline,
    outputRef: OutputEmitterRef<Timeline>,
  ) {
    outputRef.emit(e);
  }

  handleTimelineChartItemEvent(
    e: TimelineChartMouseEvent,
    outputRef: OutputEmitterRef<TimelineChartMouseEvent>,
  ) {
    outputRef.emit(e);
  }

  handleMouseDown(e: MouseEvent) {
    const indexArea = this.indexSplitArea()?.nativeElement;
    if (!indexArea) {
      return;
    }
    const indexAreaRect = indexArea.getBoundingClientRect();
    const isChartArea = e.clientX > indexAreaRect.right + this.GUTTER_WIDTH;
    if (isChartArea) {
      this.cancelHorizontalSmoothScroll();
      this.pendingVerticalSmoothScrollTop = null;
      this.isGrabbing.set(true);
      this.lastMouseDownPosition.x = e.clientX;
      this.lastMouseDownPosition.y = e.clientY;
    }
  }

  handleMouseUp() {
    this.isGrabbing.set(false);
    this.isGrabbingAndMoving.set(false);
  }

  handleMouseLeave() {
    this.isGrabbing.set(false);
    this.isGrabbingAndMoving.set(false);
  }

  ngAfterViewInit(): void {
    // Run outside of Angular zone to avoid unnecessary change detection on high-frequency pointer, wheel, scroll, and resize events.
    this.ngZone.runOutsideAngular(() => {
      const container = this.container();
      if (!container) {
        throw new Error('failed to lookup container');
      }
      const indexSplitArea = this.indexSplitArea();
      if (!indexSplitArea) {
        throw new Error('failed to lookup index split area');
      }
      const resizeObserver = new ResizeObserver((entries) => {
        for (const entry of entries) {
          this.renderingLoopManager.registerOnceBeforeRenderHandler(() => {
            this.indexAreaWidthPixels.set(entry.contentRect.width);
          });
        }
      });
      resizeObserver.observe(indexSplitArea.nativeElement);

      const containerResizeObserver = new ResizeObserver((entries) => {
        for (const entry of entries) {
          this.renderingLoopManager.registerOnceBeforeRenderHandler(() => {
            const el = container.nativeElement;
            this.viewportHeight.set(
              entry.contentRect.height - this.HEADER_HEIGHT,
            );
            this.containerWidth.set(entry.contentRect.width);
            this.verticalScrollbarWidthPx.set(
              Math.max(0, el.offsetWidth - el.clientWidth),
            );
          });
        }
      });
      containerResizeObserver.observe(container.nativeElement);

      const onContainerWheel = (event: WheelEvent) => {
        const containerBox = container.nativeElement.getBoundingClientRect();
        const indexAreaBox =
          indexSplitArea.nativeElement.getBoundingClientRect();
        const x = event.clientX - containerBox.left;
        // Ignore events over the left index pane and gutter.
        if (x < indexAreaBox.width + this.GUTTER_WIDTH) {
          return;
        }
        if (this.shiftStatus() || event.ctrlKey) {
          event.preventDefault();
          this.onWheelForScaling(event);
          return;
        }
        if (event.deltaX !== 0) {
          if (event.deltaY === 0) {
            event.preventDefault();
          }
          const normalizedDeltaX = this.normalizeWheelDeltaX(event);
          this.cancelHorizontalSmoothScroll();
          this.scheduleHorizontalPan(normalizedDeltaX);
        }
      };
      container.nativeElement.addEventListener('wheel', onContainerWheel, {
        passive: false,
      });

      const onContainerScroll = () => {
        this.renderingLoopManager.registerOnceBeforeRenderHandler(() => {
          this.viewportScrollTop.set(container.nativeElement.scrollTop);
        });
      };
      container.nativeElement.addEventListener('scroll', onContainerScroll, {
        passive: true,
      });

      const onMouseMove = (e: MouseEvent) => {
        if (!this.isGrabbing()) {
          return;
        }
        const dx = e.clientX - this.lastMouseDownPosition.x;
        const dy = e.clientY - this.lastMouseDownPosition.y;
        this.lastMouseDownPosition.x = e.clientX;
        this.lastMouseDownPosition.y = e.clientY;
        this.isGrabbingAndMoving.set(true);
        this.cancelHorizontalSmoothScroll();
        if (dx !== 0) {
          this.scheduleHorizontalPan(-dx);
        }
        if (dy !== 0) {
          this.pendingVerticalDragDeltaY += dy;
          if (!this.verticalDragScheduled) {
            this.verticalDragScheduled = true;
            this.renderingLoopManager.registerOnceBeforeRenderHandler(() => {
              this.verticalDragScheduled = false;
              const totalDy = this.pendingVerticalDragDeltaY;
              this.pendingVerticalDragDeltaY = 0;
              if (totalDy !== 0) {
                container.nativeElement.scrollBy({
                  top: -totalDy,
                });
              }
            });
          }
        }
      };
      window.addEventListener('mousemove', onMouseMove, { passive: true });

      this.destroyRef.onDestroy(() => {
        this.cancelHorizontalSmoothScroll();
        resizeObserver.disconnect();
        containerResizeObserver.disconnect();
        container.nativeElement.removeEventListener('wheel', onContainerWheel);
        container.nativeElement.removeEventListener(
          'scroll',
          onContainerScroll,
        );
        window.removeEventListener('mousemove', onMouseMove);
      });
    });

    this.renderingLoopManager.start(this.ngZone, this.destroyRef);
  }

  onWheelForScaling(event: WheelEvent) {
    if (this.isScaling) {
      return;
    }
    this.cancelHorizontalSmoothScroll();
    this.pendingVerticalSmoothScrollTop = null;
    this.isScaling = true;
    this.renderingLoopManager.registerOnceBeforeRenderHandler(() => {
      const container = this.container();
      const indexArea = this.indexSplitArea();
      if (!container || !indexArea) {
        this.isScaling = false;
        return;
      }
      const containerBox = container.nativeElement.getBoundingClientRect();
      const indexAreaBox = indexArea.nativeElement.getBoundingClientRect();
      const viewportRelativeMousePosition =
        event.clientX -
        containerBox.left -
        indexAreaBox.width -
        this.GUTTER_WIDTH;
      this.isScaling = false;
      const calculator = this.horizontalScrollCalculator();

      const currentPixelsPerNs = this.pixelsPerNs();
      const vpWidth = this.viewportWidth();
      let scaleSensitivity =
        this.BASE_SCALE_SENSITIVITY * this.scrollSensitivity();
      if (event.ctrlKey) {
        scaleSensitivity *= this.spreadGestureSensitivity();
      }
      const newPixelsPerNs = Math.min(
        calculator.maxPixelPerNs(),
        Math.max(
          calculator.minPixelPerNs(vpWidth),
          currentPixelsPerNs *
            Math.pow(1 + scaleSensitivity, -Math.sign(event.deltaY)), // Only checks the sign of deltaY because the magnitude varies widely across platforms.
        ),
      );
      const newViewportLeftTimeNs = calculator.zoomViewportLeftTimeNs(
        this.viewportLeftTimeNs(),
        currentPixelsPerNs,
        newPixelsPerNs,
        viewportRelativeMousePosition,
        vpWidth,
      );
      this.viewportScrollTop.set(container.nativeElement.scrollTop);
      this.clearSuppressedCursorAutoPan();
      this.customViewportActive.set(true);
      this.viewportLeftTimeNs.set(newViewportLeftTimeNs);
      this.pixelsPerNs.set(newPixelsPerNs);
    });
  }

  private normalizeWheelDeltaX(event: WheelEvent): number {
    if (event.deltaMode === WheelEvent.DOM_DELTA_LINE) {
      return event.deltaX * this.WHEEL_DELTA_LINE_PX;
    }
    if (event.deltaMode === WheelEvent.DOM_DELTA_PAGE) {
      return event.deltaX * Math.max(1, this.viewportWidth());
    }
    return event.deltaX;
  }

  // Coalesces high-frequency wheel and drag horizontal pan deltas onto a single viewport update per render frame.
  private scheduleHorizontalPan(deltaPx: number): void {
    if (deltaPx === 0) {
      return;
    }
    this.pendingHorizontalPanDeltaPx += deltaPx;
    if (this.horizontalPanScheduled) {
      return;
    }
    this.horizontalPanScheduled = true;
    this.renderingLoopManager.registerOnceBeforeRenderHandler(() => {
      this.horizontalPanScheduled = false;
      const totalDeltaPx = this.pendingHorizontalPanDeltaPx;
      this.pendingHorizontalPanDeltaPx = 0;
      if (totalDeltaPx === 0) {
        return;
      }
      const calculator = this.horizontalScrollCalculator();
      const nextLeftNs = calculator.panViewportLeftTimeNs(
        this.viewportLeftTimeNs(),
        totalDeltaPx,
        this.pixelsPerNs(),
        this.viewportWidth(),
      );
      this.clearSuppressedCursorAutoPan();
      this.customViewportActive.set(true);
      this.viewportLeftTimeNs.set(nextLeftNs);
    });
  }

  private startHorizontalSmoothScroll(targetViewportLeftTimeNs: bigint): void {
    const calculator = this.horizontalScrollCalculator();
    const clampedTargetNs = calculator.clampViewportLeftTimeNs(
      targetViewportLeftTimeNs,
      this.pixelsPerNs(),
      this.viewportWidth(),
    );
    const fromTimeNs = this.viewportLeftTimeNs();
    if (clampedTargetNs === fromTimeNs) {
      this.horizontalSmoothScroll = null;
      return;
    }
    this.customViewportActive.set(true);
    const alreadyScheduled = this.horizontalSmoothScroll !== null;
    this.horizontalSmoothScroll = {
      startTimeMs: performance.now(),
      durationMs: this.HORIZONTAL_SMOOTH_SCROLL_DURATION_MS,
      fromTimeNs,
      toTimeNs: clampedTargetNs,
    };
    if (!alreadyScheduled) {
      this.scheduleHorizontalSmoothScrollStep();
    }
  }

  private cancelHorizontalSmoothScroll(): void {
    this.horizontalSmoothScroll = null;
  }

  private scheduleHorizontalSmoothScrollStep(): void {
    this.renderingLoopManager.registerOnceBeforeRenderHandler(() => {
      const anim = this.horizontalSmoothScroll;
      if (!anim) {
        return;
      }
      const elapsedMs = performance.now() - anim.startTimeMs;
      const progress =
        anim.durationMs > 0
          ? Math.min(1, Math.max(0, elapsedMs / anim.durationMs))
          : 1;
      if (progress >= 1) {
        this.horizontalSmoothScroll = null;
        this.viewportLeftTimeNs.set(anim.toTimeNs);
        return;
      }
      // Cubic ease-out: 1 - (1 - t)^3.
      const eased = 1 - Math.pow(1 - progress, 3);
      const deltaNs = anim.toTimeNs - anim.fromTimeNs;
      const scaledEased = BigInt(Math.round(eased * 1_000_000));
      const nextLeftNs = anim.fromTimeNs + (deltaNs * scaledEased) / 1_000_000n;
      this.viewportLeftTimeNs.set(nextLeftNs);
      this.scheduleHorizontalSmoothScrollStep();
    });
  }

  // Coalesces vertical smooth scroll requests from effects in the same tick onto the next render frame.
  private scrollVerticallySmoothly(top: number): void {
    const isScheduled = this.pendingVerticalSmoothScrollTop !== null;
    this.pendingVerticalSmoothScrollTop = top;
    if (isScheduled) {
      return;
    }
    this.renderingLoopManager.registerOnceBeforeRenderHandler(() => {
      const targetTop = this.pendingVerticalSmoothScrollTop;
      this.pendingVerticalSmoothScrollTop = null;
      const el = this.container()?.nativeElement;
      if (targetTop === null || !el) {
        return;
      }
      el.scrollTo({
        top: targetTop,
        behavior: 'smooth',
      });
    });
  }
}
