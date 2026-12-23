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
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  NgZone,
  computed,
  inject,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import {
  HorizontalScrollCalculator,
  HorizontalScrollbarMetrics,
} from 'src/app/timeline/components/calculator/horizontal-scroll-calculator';

/**
 * Renders a viewport-relative horizontal scrollbar for TimelineFrameComponent without relying on native DOM scrollWidth.
 * Maps pointer drags and track clicks directly to bigint nanosecond timestamps via HorizontalScrollCalculator.
 */
@Component({
  selector: 'khi-timeline-horizontal-scrollbar',
  templateUrl: './timeline-horizontal-scrollbar.component.html',
  styleUrl: './timeline-horizontal-scrollbar.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TimelineHorizontalScrollbarComponent {
  private readonly ngZone = inject(NgZone);
  private readonly destroyRef = inject(DestroyRef);
  private readonly trackRef = viewChild<ElementRef<HTMLDivElement>>('track');

  /**
   * Calculator defining scrollable time bounds and thumb-to-time mappings.
   */
  readonly calculator = input.required<HorizontalScrollCalculator>();

  /**
   * Precomputed thumb geometry, travel bounds, and scroll ratio for the current viewport state.
   */
  readonly metrics = input.required<HorizontalScrollbarMetrics>();

  /**
   * Current horizontal zoom scale in pixels per nanosecond.
   */
  readonly pixelsPerNs = input.required<number>();

  /**
   * Visible chart viewport width in CSS pixels.
   */
  readonly viewportWidth = input.required<number>();

  /**
   * Emits the updated viewportLeftTimeNs when the user drags the thumb or clicks the track.
   */
  readonly viewportLeftTimeNsChange = output<bigint>();

  /**
   * Indicates whether the user is actively dragging the scrollbar thumb.
   */
  protected readonly isDragging = signal(false);

  private removeDragListeners: (() => void) | null = null;

  /**
   * Integer percentage in [0, 100] reflecting the current horizontal scroll progress for ARIA reporting.
   */
  protected readonly ariaValueNow = computed(() => {
    return Math.round(this.metrics().valueRatio * 100);
  });

  constructor() {
    this.destroyRef.onDestroy(() => this.cleanupDragListeners());
  }

  /**
   * Stops mouse down events from bubbling up to TimelineFrameComponent's drag-to-pan handler.
   */
  protected onMouseDownStopPropagation(event: MouseEvent): void {
    event.stopPropagation();
  }

  /**
   * Jumps and centers the thumb to the clicked horizontal track position when clicking outside the thumb.
   */
  protected onTrackPointerDown(event: PointerEvent): void {
    event.stopPropagation();
    if (event.button !== 0) {
      return;
    }
    event.preventDefault();
    const trackEl = this.trackRef()?.nativeElement;
    if (!trackEl) {
      return;
    }

    const currentMetrics = this.metrics();
    if (!currentMetrics.scrollable || currentMetrics.maxThumbTravelPx <= 0) {
      return;
    }
    const trackRect = trackEl.getBoundingClientRect();
    const clickX = event.clientX - trackRect.left;
    const targetThumbLeftPx = clickX - currentMetrics.thumbWidthPx / 2;
    const nextLeftNs = this.calculator().scrollbarThumbLeftToViewportLeftTimeNs(
      targetThumbLeftPx,
      currentMetrics.maxThumbTravelPx,
      this.pixelsPerNs(),
      this.viewportWidth(),
    );
    this.viewportLeftTimeNsChange.emit(nextLeftNs);
  }

  /**
   * Starts dragging the scrollbar thumb across the track using window pointer listeners cleaned up on release or destroy.
   */
  protected onThumbPointerDown(event: PointerEvent): void {
    event.stopPropagation();
    if (event.button !== 0) {
      return;
    }
    event.preventDefault();

    const initialMetrics = this.metrics();
    if (!initialMetrics.scrollable || initialMetrics.maxThumbTravelPx <= 0) {
      return;
    }

    this.cleanupDragListeners();
    this.isDragging.set(true);

    const startClientX = event.clientX;
    const startThumbLeftPx = initialMetrics.thumbLeftPx;

    this.ngZone.runOutsideAngular(() => {
      const onPointerMove = (moveEvent: PointerEvent) => {
        const currentMetrics = this.metrics();
        if (
          !currentMetrics.scrollable ||
          currentMetrics.maxThumbTravelPx <= 0
        ) {
          return;
        }
        const deltaPx = moveEvent.clientX - startClientX;
        const targetThumbLeftPx = startThumbLeftPx + deltaPx;
        const nextLeftNs =
          this.calculator().scrollbarThumbLeftToViewportLeftTimeNs(
            targetThumbLeftPx,
            currentMetrics.maxThumbTravelPx,
            this.pixelsPerNs(),
            this.viewportWidth(),
          );
        this.ngZone.run(() => {
          this.viewportLeftTimeNsChange.emit(nextLeftNs);
        });
      };

      const onPointerEnd = () => {
        this.cleanupDragListeners();
        this.ngZone.run(() => {
          this.isDragging.set(false);
        });
      };

      window.addEventListener('pointermove', onPointerMove);
      window.addEventListener('pointerup', onPointerEnd);
      window.addEventListener('pointercancel', onPointerEnd);

      this.removeDragListeners = () => {
        window.removeEventListener('pointermove', onPointerMove);
        window.removeEventListener('pointerup', onPointerEnd);
        window.removeEventListener('pointercancel', onPointerEnd);
      };
    });
  }

  private cleanupDragListeners(): void {
    if (this.removeDragListeners) {
      this.removeDragListeners();
      this.removeDragListeners = null;
    }
  }
}
