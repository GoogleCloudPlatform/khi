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
  NgZone,
  output,
  OutputEmitterRef,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { GLContextManager } from './canvas/glcontextmanager';
import { TimelineBackgroundRenderer } from './canvas/timeline-background-renderer';
import {
  TimelineRenderer,
  TimelineRendererRenderArgs,
} from './canvas/timeline-renderer';
import { HitTestResult } from './canvas/hittest-shared-resource';
import { RenderingLoopManager } from './canvas/rendering-loop-manager';
import { TimelineRulerViewModel } from './timeline-ruler.viewmodel';
import { TimelineChartViewModel } from './timeline-chart.viewmodel';
import { TimelineHighlight } from './interaction-model';
import {
  TimelineRulerStyle,
  TimelineChartStyle,
} from 'src/app/timeline/components/style-model';
import { MatProgressSpinner } from '@angular/material/progress-spinner';
import { IdBitset } from 'src/app/store/domain/filter/id-bitset';

/**
 * Represents a mouse event that occurred on the timeline chart, including hit test results.
 */
export interface TimelineChartMouseEvent extends HitTestResult {
  /**
   * The original DOM MouseEvent.
   */
  event: MouseEvent;
  /**
   * The time in nanoseconds corresponding to the mouse position.
   */
  timeNs: bigint;
}

/**
 * The `TimelineChartComponent` renders the main timeline visualization, including the background grid,
 * timeline rows, events, and revisions. It uses a hybrid rendering approach with 2D Canvas for the background
 * and WebGL for the high-performance timeline content.
 */
@Component({
  selector: 'khi-timeline-chart',
  templateUrl: './timeline-chart.component.html',
  styleUrls: ['./timeline-chart.component.scss'],
  imports: [MatProgressSpinner],
})
export class TimelineChartComponent implements AfterViewInit {
  private readonly container =
    viewChild<ElementRef<HTMLDivElement>>('container');
  private readonly background2dCanvas =
    viewChild<ElementRef<HTMLCanvasElement>>('background2dCanvas');
  private readonly glCanvas =
    viewChild<ElementRef<HTMLCanvasElement>>('glCanvas');

  private readonly ngZone = inject(NgZone);

  private readonly renderingLoopManager = inject(RenderingLoopManager);

  private readonly destroyRef = inject(DestroyRef);

  private readonly timelineRenderer = new TimelineRenderer();

  /**
   * Configuration for the timeline ruler style.
   */
  readonly rulerStyle = input.required<TimelineRulerStyle>();

  /**
   * The view model data for the timeline ruler, containing ticks and labels.
   */
  readonly rulerViewModel = input<TimelineRulerViewModel>();

  /**
   * Configuration for the timeline chart style.
   */
  readonly chartStyle = input.required<TimelineChartStyle>();

  /**
   * The view model data for the timeline chart, containing timeline rows and items.
   */
  readonly chartViewModel = input<TimelineChartViewModel>();

  /**
   * Highlights for specific time ranges or timeline rows.
   */
  readonly timelineHighlights = input<TimelineHighlight>({});

  /**
   * The current time at the left edge of the rendered canvas in nanoseconds (including horizontal overdraw).
   */
  readonly leftEdgeTime = input<bigint>(0n);

  /**
   * Left edge of the visible chart viewport in canvas logical pixels, or null to treat the full canvas width as visible.
   */
  readonly visibleViewportLeftPx = input<number | null>(null);

  /**
   * Width of the visible chart viewport in canvas logical pixels, or null to treat the full canvas width as visible.
   */
  readonly visibleViewportWidthPx = input<number | null>(null);

  /**
   * The current zoom level in pixels per nanosecond.
   */
  readonly pixelsPerNs = input<number>(1e-6);

  /**
   * The index of the selected log, or 0xFFFFFFFF if none.
   */
  readonly selectedLogIndex = input<number>(0xffffffff);

  /**
   * Bitset of highlighted log indices.
   */
  readonly highlightedLogIndexBitset = input<IdBitset>(IdBitset.createEmpty());

  /**
   * A bitset of log IDs that are filtered (e.g., matching a filter).
   * Filtered-out logs may be rendered differently (e.g., dimmed).
   */
  readonly filteredLogIds = input<IdBitset>(IdBitset.createEmpty());

  /**
   * Whether events should be hidden from rendering and hit testing (e.g., while holding Alt).
   */
  readonly hideEvents = input<boolean>(false);

  /**
   * Emitted when the mouse moves over a timeline item.
   */
  readonly mouseMoveOnTimelineItem = output<TimelineChartMouseEvent>();

  /**
   * Emitted when a timeline item is clicked.
   */
  readonly clickOnTimelineItem = output<TimelineChartMouseEvent>();

  /**
   * Flag to indicate that the timeline needs to be redrawn.
   */
  invalidate = true;

  private resizeObserver: ResizeObserver | null = null;

  private contextManager!: GLContextManager<TimelineRendererRenderArgs>;

  /**
   * Flag to force the timeline to be not ready to render.
   * This is used for testing on Storybook.
   */
  readonly forceNotReadyToRender = input(false);

  /**
   * Flag to indicate that the timeline is ready to render.
   */
  readonly readyToRender = signal(false);

  /**
   * Flag to indicate that the loading screen should be shown.
   */
  protected readonly showLoadingScreen = computed(() => {
    return !this.readyToRender() || this.forceNotReadyToRender();
  });

  private backgroundRenderer!: TimelineBackgroundRenderer;

  private lastMouseEvent: MouseEvent | null = null;

  constructor() {
    effect(() => {
      const chartViewModel = this.chartViewModel();
      if (chartViewModel) {
        chartViewModel.styleStore.stylesUpdated?.();
        this.timelineRenderer.invalidateStyles();
      }
      this.leftEdgeTime();
      this.visibleViewportLeftPx();
      this.visibleViewportWidthPx();
      this.pixelsPerNs();
      this.filteredLogIds();
      this.selectedLogIndex();
      this.highlightedLogIndexBitset();
      this.timelineHighlights();
      this.hideEvents();
      this.invalidate = true;
      this.updateRendererParams();
    });

    effect(() => {
      this.hideEvents();
      untracked(() => {
        if (this.lastMouseEvent && this.readyToRender()) {
          this.onMouseEvent(this.lastMouseEvent, this.mouseMoveOnTimelineItem);
        }
      });
    });
  }

  async ngAfterViewInit(): Promise<void> {
    const bgCanvas = this.background2dCanvas()!.nativeElement;
    const bgContext = bgCanvas.getContext('2d', { colorSpace: 'display-p3' });
    if (!bgContext) {
      throw new Error('Failed to get 2D context');
    }
    this.backgroundRenderer = new TimelineBackgroundRenderer(bgContext);

    this.resizeObserver = new ResizeObserver(() => {
      this.ngZone.runOutsideAngular(() => {
        this.handleResize();
      });
    });
    this.resizeObserver.observe(this.container()!.nativeElement);
    this.destroyRef.onDestroy(() => {
      this.resizeObserver?.disconnect();
    });

    this.handleResize();

    this.contextManager = new GLContextManager<TimelineRendererRenderArgs>(
      this.glCanvas()!.nativeElement,
      this.timelineRenderer,
      (readyToRender: boolean) => {
        this.readyToRender.set(readyToRender);
      },
    );
    await this.contextManager.setup();
    this.destroyRef.onDestroy(() => {
      this.contextManager.dispose();
    });

    this.updateRendererParams();
    this.renderingLoopManager.registerRenderHandler(this.destroyRef, () => {
      if (!this.invalidate || !this.readyToRender()) {
        return;
      }
      this.contextManager.render({
        leftEdgeTime: this.leftEdgeTime(),
        pixelsPerNs: this.pixelsPerNs(),
        visibleViewportLeftPx: this.visibleViewportLeftPx(),
        visibleViewportWidthPx: this.visibleViewportWidthPx(),
      });
      this.backgroundRenderer.render(this.leftEdgeTime(), this.pixelsPerNs());
      this.invalidate = false;
    });
  }

  /**
   * Synchronizes canvas dimensions and renderer parameters with the current container bounding box.
   */
  public syncCanvasSize(): void {
    this.handleResize();
    this.updateRendererParams();
  }

  /**
   * Handles mouse move events on the timeline container and caches the last mouse position.
   *
   * @param e The native MouseEvent.
   */
  protected onMouseMove(e: MouseEvent) {
    this.lastMouseEvent = e;
    this.onMouseEvent(e, this.mouseMoveOnTimelineItem);
  }

  /**
   * Clears the cached mouse event when the cursor leaves the timeline container.
   */
  protected onMouseLeave() {
    this.lastMouseEvent = null;
  }

  /**
   * Handles mouse events on the timeline container.
   * Performs hit testing against the WebGL content and emits corresponding events.
   *
   * @param e The native MouseEvent.
   * @param event The output emitter to emit the result to.
   */
  protected onMouseEvent(
    e: MouseEvent,
    event: OutputEmitterRef<TimelineChartMouseEvent>,
  ) {
    const container = this.container()!.nativeElement;
    const rect = container.getBoundingClientRect();
    const x = e.clientX - rect.left;
    const y = e.clientY - rect.top;
    const timeNs =
      this.leftEdgeTime() + BigInt(Math.round(x / this.pixelsPerNs()));
    this.timelineRenderer.hittest(x, y).then((result) => {
      event.emit({
        event: e,
        ...result,
        timeNs,
      });
    });
    this.invalidate = true; // hittest needs redraw
  }

  private handleResize() {
    const container = this.container()?.nativeElement;
    const canvas = this.background2dCanvas()?.nativeElement;
    const glCanvas = this.glCanvas()?.nativeElement;
    if (!container || !canvas || !glCanvas || !this.backgroundRenderer) {
      return;
    }
    const rect = container.getBoundingClientRect();
    const dpr = window.devicePixelRatio || 1;

    canvas.style.width = `${rect.width}px`;
    canvas.style.height = `${rect.height}px`;
    glCanvas.style.width = `${rect.width}px`;
    glCanvas.style.height = `${rect.height}px`;

    // Changing actual canvas size or renderer size may clear the current canvas and cause flickering effect.
    // Delay changing the actual size until the next render.
    this.renderingLoopManager.registerOnceBeforeRenderHandler(() => {
      canvas.width = rect.width * dpr;
      canvas.height = rect.height * dpr;
      glCanvas.width = rect.width * dpr;
      glCanvas.height = rect.height * dpr;
      this.backgroundRenderer.resize(rect.width, rect.height, dpr);
      this.timelineRenderer.resize(rect.width, rect.height, dpr);
      this.invalidate = true;
    });
  }

  private updateRendererParams() {
    const rulerViewModel = this.rulerViewModel();
    const rulerStyle = this.rulerStyle();
    const chartViewModel = this.chartViewModel();
    const chartStyle = this.chartStyle();
    const timelineHighlights = this.timelineHighlights();
    const selectedLogIndex = this.selectedLogIndex();
    const highlightedLogIndexBitset = this.highlightedLogIndexBitset();
    const filteredLogIds = this.filteredLogIds();
    const hideEvents = this.hideEvents();
    this.invalidate = true;
    if (
      rulerViewModel === undefined ||
      rulerStyle === undefined ||
      chartViewModel === undefined ||
      chartStyle === undefined ||
      this.backgroundRenderer === undefined
    ) {
      return;
    }
    this.backgroundRenderer.update(
      rulerViewModel,
      chartViewModel,
      rulerStyle,
      chartStyle,
      timelineHighlights,
    );
    this.timelineRenderer.update(
      chartViewModel,
      chartStyle,
      selectedLogIndex,
      highlightedLogIndexBitset,
      filteredLogIds,
      hideEvents,
    );
  }
}
