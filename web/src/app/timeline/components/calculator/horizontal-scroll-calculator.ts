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

import { TimeRangeOverlayStyle } from 'src/app/timeline/components/interaction-model';

const RATIO_SCALE_NUMBER = 1_000_000_000_000;
const RATIO_SCALE_BIGINT = 1_000_000_000_000n;
const HALF_RATIO_SCALE_BIGINT = 500_000_000_000n;
const DEFAULT_MIN_THUMB_WIDTH_PX = 28;
const MIN_TIME_RANGE_OVERLAY_WIDTH_PX = 2;

function floorDiv(a: bigint, b: bigint): bigint {
  const q = a / b;
  const r = a % b;
  return r !== 0n && a < 0n !== b < 0n ? q - 1n : q;
}

/**
 * Clips a time range to the pixel span [-marginPx, spanWidthPx + marginPx] relative to originTimeNs.
 * Returns null when the range is empty, invalid, or lies completely outside the clipped bounds.
 *
 * @param startNs Inclusive start timestamp of the range in nanoseconds.
 * @param endNs Exclusive end timestamp of the range in nanoseconds.
 * @param originTimeNs Timestamp corresponding to 0px of the target span in nanoseconds.
 * @param spanWidthPx Width of the target span in CSS pixels.
 * @param pixelsPerNs The current zoom level in pixels per nanosecond.
 * @param marginPx Optional horizontal bleed margin in CSS pixels outside the span edges. Defaults to 0.
 * @returns The clipped overlay geometry with edge-clipping flags, or null when not visible.
 */
export function clipTimeRangeToSpan(
  startNs: bigint,
  endNs: bigint,
  originTimeNs: bigint,
  spanWidthPx: number,
  pixelsPerNs: number,
  marginPx = 0,
): TimeRangeOverlayStyle | null {
  if (
    endNs <= startNs ||
    pixelsPerNs <= 0 ||
    !Number.isFinite(pixelsPerNs) ||
    spanWidthPx <= 0
  ) {
    return null;
  }
  const minBoundPx = marginPx === 0 ? 0 : -marginPx;
  const maxBoundPx = spanWidthPx + marginPx;
  const rawLeftPx = Number(startNs - originTimeNs) * pixelsPerNs;
  const rawRightPx = Number(endNs - originTimeNs) * pixelsPerNs;
  if (rawRightPx < minBoundPx || rawLeftPx > maxBoundPx) {
    return null;
  }
  const clipsStart = rawLeftPx < minBoundPx;
  const clipsEnd = rawRightPx > maxBoundPx;
  const clippedLeft = clipsStart ? minBoundPx : rawLeftPx;
  const clippedRight = clipsEnd ? maxBoundPx : rawRightPx;
  const spanPx =
    !clipsStart && !clipsEnd
      ? Number(endNs - startNs) * pixelsPerNs
      : clippedRight - clippedLeft;
  return {
    left: clippedLeft,
    width: Math.max(MIN_TIME_RANGE_OVERLAY_WIDTH_PX, spanPx),
    clipsStart,
    clipsEnd,
  };
}

/**
 * Represents horizontal scrollbar track geometry and thumb positioning derived from viewport state.
 */
export interface HorizontalScrollbarMetrics {
  readonly scrollable: boolean;
  readonly thumbWidthPx: number;
  readonly thumbLeftPx: number;
  readonly maxThumbTravelPx: number;
  readonly valueRatio: number;
}

/**
 * Calculates viewport-relative horizontal virtual scrolling coordinates for the timeline.
 * All global timestamp arithmetic runs in bigint nanoseconds before converting local deltas to CSS pixels,
 * keeping DOM transform offsets small and immune to browser LayoutUnit clamping on multi-week archives.
 */
export class HorizontalScrollCalculator {
  /**
   * Creates a calculator bounded by the archive query time range and horizontal overdraw margin.
   *
   * @param minTimeNs The minimum timestamp (start time) of the log data in nanoseconds.
   * @param maxTimeNs The maximum timestamp (end time) of the log data in nanoseconds.
   * @param extraOffsetWidthInPx Extra width in pixels to render outside the viewport for buffering. Defaults to 300.
   */
  constructor(
    readonly minTimeNs: bigint,
    readonly maxTimeNs: bigint,
    readonly extraOffsetWidthInPx: number = 300,
  ) {}

  /**
   * Calculates the total width to be rendered, including the visible viewport and both side overdraw buffers.
   *
   * @param viewportWidth The width of the visible chart viewport in CSS pixels.
   * @returns Total render width in CSS pixels.
   */
  totalRenderWidth(viewportWidth: number): number {
    return Math.max(0, viewportWidth) + this.extraOffsetWidthInPx * 2;
  }

  /**
   * Calculates the minimum zoom level (pixels per nanosecond) required to fit the entire timeline in the viewport.
   *
   * @param viewportWidth The width of the visible chart viewport in CSS pixels.
   * @returns The minimum pixels per nanosecond, or 0 when the time span or viewport width is non-positive.
   */
  minPixelPerNs(viewportWidth: number): number {
    const logTimeNs = Number(this.maxTimeNs - this.minTimeNs);
    if (logTimeNs <= 0 || viewportWidth <= 0) {
      return 0;
    }
    return viewportWidth / logTimeNs;
  }

  /**
   * Returns the maximum allowed zoom level in pixels per nanosecond.
   *
   * @returns The maximum pixels per nanosecond.
   */
  maxPixelPerNs(): number {
    return 1e-5;
  }

  /**
   * Calculates the time duration corresponding to the extra buffer offset on one side.
   *
   * @param pixelsPerNs The current zoom level in pixels per nanosecond.
   * @returns The buffer duration in nanoseconds.
   */
  extraOffsetTimeNs(pixelsPerNs: number): bigint {
    if (pixelsPerNs <= 0 || !Number.isFinite(pixelsPerNs)) {
      return 0n;
    }
    return BigInt(Math.round(this.extraOffsetWidthInPx / pixelsPerNs));
  }

  /**
   * Calculates the minimum scrollable time (start of the scrollable area), including the left buffer.
   *
   * @param pixelsPerNs The current zoom level in pixels per nanosecond.
   * @returns The minimum scrollable time in nanoseconds.
   */
  minScrollableTimeNs(pixelsPerNs: number): bigint {
    return this.minTimeNs - this.extraOffsetTimeNs(pixelsPerNs);
  }

  /**
   * Calculates the maximum scrollable time (end of the scrollable area), including the right buffer.
   *
   * @param pixelsPerNs The current zoom level in pixels per nanosecond.
   * @returns The maximum scrollable time in nanoseconds.
   */
  maxScrollableTimeNs(pixelsPerNs: number): bigint {
    return this.maxTimeNs + this.extraOffsetTimeNs(pixelsPerNs);
  }

  /**
   * Calculates the maximum valid viewport left timestamp so the right edge stays within maxScrollableTimeNs.
   * Always returns at least minScrollableTimeNs.
   *
   * @param pixelsPerNs The current zoom level in pixels per nanosecond.
   * @param viewportWidth The width of the visible chart viewport in CSS pixels.
   * @returns The maximum valid viewportLeftTimeNs in nanoseconds.
   */
  maxViewportLeftTimeNs(pixelsPerNs: number, viewportWidth: number): bigint {
    const minLeft = this.minScrollableTimeNs(pixelsPerNs);
    if (pixelsPerNs <= 0 || !Number.isFinite(pixelsPerNs)) {
      return minLeft;
    }
    const viewportDurationNs = BigInt(
      Math.round(Math.max(0, viewportWidth) / pixelsPerNs),
    );
    const candidate =
      this.maxScrollableTimeNs(pixelsPerNs) - viewportDurationNs;
    return candidate > minLeft ? candidate : minLeft;
  }

  /**
   * Clamps a candidate viewport left timestamp into [minScrollableTimeNs, maxViewportLeftTimeNs].
   *
   * @param viewportLeftTimeNs Candidate timestamp at the left edge of the visible viewport in nanoseconds.
   * @param pixelsPerNs The current zoom level in pixels per nanosecond.
   * @param viewportWidth The width of the visible chart viewport in CSS pixels.
   * @returns The clamped viewport left timestamp in nanoseconds.
   */
  clampViewportLeftTimeNs(
    viewportLeftTimeNs: bigint,
    pixelsPerNs: number,
    viewportWidth: number,
  ): bigint {
    const minLeft = this.minScrollableTimeNs(pixelsPerNs);
    const maxLeft = this.maxViewportLeftTimeNs(pixelsPerNs, viewportWidth);
    if (viewportLeftTimeNs < minLeft) {
      return minLeft;
    }
    if (viewportLeftTimeNs > maxLeft) {
      return maxLeft;
    }
    return viewportLeftTimeNs;
  }

  /**
   * Calculates the tick-aligned starting timestamp for the rendered canvas area including left overdraw.
   *
   * @param viewportLeftTimeNs The timestamp at the left edge of the visible viewport in nanoseconds.
   * @param tickTimeNs The current ruler tick interval in nanoseconds.
   * @param pixelsPerNs The current zoom level in pixels per nanosecond.
   * @returns The aligned start timestamp in nanoseconds for rendering.
   */
  leftDrawAreaTimeNs(
    viewportLeftTimeNs: bigint,
    tickTimeNs: bigint,
    pixelsPerNs: number,
  ): bigint {
    return (
      floorDiv(
        viewportLeftTimeNs - this.extraOffsetTimeNs(pixelsPerNs),
        tickTimeNs,
      ) * tickTimeNs
    );
  }

  /**
   * Calculates the viewport-relative CSS translateX offset in pixels for the rendered canvas area.
   * Because the offset is measured relative to viewportLeftTimeNs rather than the archive origin,
   * the result always remains within [-extraOffsetWidthInPx - tickWidthPx, 0].
   *
   * @param viewportLeftTimeNs The timestamp at the left edge of the visible viewport in nanoseconds.
   * @param tickTimeNs The current ruler tick interval in nanoseconds.
   * @param pixelsPerNs The current zoom level in pixels per nanosecond.
   * @returns The small non-positive CSS pixel offset for the rendered canvas left edge.
   */
  leftDrawAreaOffsetPx(
    viewportLeftTimeNs: bigint,
    tickTimeNs: bigint,
    pixelsPerNs: number,
  ): number {
    const leftDrawTimeNs = this.leftDrawAreaTimeNs(
      viewportLeftTimeNs,
      tickTimeNs,
      pixelsPerNs,
    );
    return Number(leftDrawTimeNs - viewportLeftTimeNs) * pixelsPerNs;
  }

  /**
   * Converts a timestamp to its horizontal offset in CSS pixels relative to viewportLeftTimeNs.
   * Subtracts in bigint before converting to Number to preserve precision on 64-bit epoch timestamps.
   *
   * @param timeNs The timestamp to project in nanoseconds.
   * @param viewportLeftTimeNs The timestamp at the left edge of the visible viewport in nanoseconds.
   * @param pixelsPerNs The current zoom level in pixels per nanosecond.
   * @returns The horizontal offset in CSS pixels relative to the viewport left edge.
   */
  timeNsToViewportOffsetPx(
    timeNs: bigint,
    viewportLeftTimeNs: bigint,
    pixelsPerNs: number,
  ): number {
    return Number(timeNs - viewportLeftTimeNs) * pixelsPerNs;
  }

  /**
   * Shifts viewportLeftTimeNs by deltaPx CSS pixels (positive moves rightward toward later timestamps)
   * and clamps the result to valid scrollable bounds.
   *
   * @param viewportLeftTimeNs Current timestamp at the left edge of the visible viewport in nanoseconds.
   * @param deltaPx Horizontal pan distance in CSS pixels.
   * @param pixelsPerNs The current zoom level in pixels per nanosecond.
   * @param viewportWidth The width of the visible chart viewport in CSS pixels.
   * @returns The panned and clamped viewportLeftTimeNs in nanoseconds.
   */
  panViewportLeftTimeNs(
    viewportLeftTimeNs: bigint,
    deltaPx: number,
    pixelsPerNs: number,
    viewportWidth: number,
  ): bigint {
    if (
      deltaPx === 0 ||
      pixelsPerNs <= 0 ||
      !Number.isFinite(pixelsPerNs) ||
      !Number.isFinite(deltaPx)
    ) {
      return this.clampViewportLeftTimeNs(
        viewportLeftTimeNs,
        pixelsPerNs,
        viewportWidth,
      );
    }
    const deltaNs = BigInt(Math.round(deltaPx / pixelsPerNs));
    return this.clampViewportLeftTimeNs(
      viewportLeftTimeNs + deltaNs,
      pixelsPerNs,
      viewportWidth,
    );
  }

  /**
   * Computes the new viewportLeftTimeNs after zooming while keeping the timestamp under
   * viewportRelativeMouseX fixed in bigint precision, then clamps to valid scrollable bounds.
   *
   * @param viewportLeftTimeNs Current timestamp at the left edge of the visible viewport in nanoseconds.
   * @param currentPixelsPerNs Current zoom level in pixels per nanosecond.
   * @param newPixelsPerNs Target zoom level in pixels per nanosecond.
   * @param viewportRelativeMouseX Cursor X coordinate relative to the left edge of the chart viewport in CSS pixels.
   * @param viewportWidth The width of the visible chart viewport in CSS pixels.
   * @returns The zoomed and clamped viewportLeftTimeNs in nanoseconds.
   */
  zoomViewportLeftTimeNs(
    viewportLeftTimeNs: bigint,
    currentPixelsPerNs: number,
    newPixelsPerNs: number,
    viewportRelativeMouseX: number,
    viewportWidth: number,
  ): bigint {
    if (
      currentPixelsPerNs <= 0 ||
      newPixelsPerNs <= 0 ||
      !Number.isFinite(currentPixelsPerNs) ||
      !Number.isFinite(newPixelsPerNs)
    ) {
      return this.clampViewportLeftTimeNs(
        viewportLeftTimeNs,
        newPixelsPerNs,
        viewportWidth,
      );
    }
    const offsetDeltaNs = BigInt(
      Math.round(
        viewportRelativeMouseX / currentPixelsPerNs -
          viewportRelativeMouseX / newPixelsPerNs,
      ),
    );
    return this.clampViewportLeftTimeNs(
      viewportLeftTimeNs + offsetDeltaNs,
      newPixelsPerNs,
      viewportWidth,
    );
  }

  /**
   * Computes horizontal scrollbar track and thumb geometry for the current viewport state.
   *
   * @param viewportLeftTimeNs Current timestamp at the left edge of the visible viewport in nanoseconds.
   * @param pixelsPerNs The current zoom level in pixels per nanosecond.
   * @param viewportWidth The width of the visible chart viewport in CSS pixels.
   * @param trackWidthPx The available scrollbar track width in CSS pixels.
   * @param minThumbWidthPx Minimum thumb width in CSS pixels so the thumb stays grabbable at extreme zoom. Defaults to 28.
   * @returns Computed scrollbar metrics.
   */
  scrollbarMetrics(
    viewportLeftTimeNs: bigint,
    pixelsPerNs: number,
    viewportWidth: number,
    trackWidthPx: number,
    minThumbWidthPx = DEFAULT_MIN_THUMB_WIDTH_PX,
  ): HorizontalScrollbarMetrics {
    const safeTrackWidth = Math.max(0, trackWidthPx);
    const minLeft = this.minScrollableTimeNs(pixelsPerNs);
    const maxLeft = this.maxViewportLeftTimeNs(pixelsPerNs, viewportWidth);
    const scrollableSpanNs = maxLeft - minLeft;
    if (
      scrollableSpanNs <= 0n ||
      viewportWidth <= 0 ||
      safeTrackWidth <= 0 ||
      pixelsPerNs <= 0 ||
      !Number.isFinite(pixelsPerNs)
    ) {
      return {
        scrollable: false,
        thumbWidthPx: safeTrackWidth,
        thumbLeftPx: 0,
        maxThumbTravelPx: 0,
        valueRatio: 0,
      };
    }
    const totalSpanNs = this.maxScrollableTimeNs(pixelsPerNs) - minLeft;
    const viewportSpanNs = BigInt(Math.round(viewportWidth / pixelsPerNs));
    const effectiveMinThumb = Math.min(minThumbWidthPx, safeTrackWidth);
    const rawThumbWidth =
      totalSpanNs > 0n
        ? (Number(viewportSpanNs) / Number(totalSpanNs)) * safeTrackWidth
        : safeTrackWidth;
    const thumbWidthPx = Math.min(
      safeTrackWidth,
      Math.max(effectiveMinThumb, rawThumbWidth),
    );
    const maxThumbTravelPx = Math.max(0, safeTrackWidth - thumbWidthPx);
    const clampedLeft = this.clampViewportLeftTimeNs(
      viewportLeftTimeNs,
      pixelsPerNs,
      viewportWidth,
    );
    const offsetNs = clampedLeft - minLeft;
    const valueRatio = Math.min(
      1,
      Math.max(0, Number(offsetNs) / Number(scrollableSpanNs)),
    );
    return {
      scrollable: true,
      thumbWidthPx,
      thumbLeftPx: valueRatio * maxThumbTravelPx,
      maxThumbTravelPx,
      valueRatio,
    };
  }

  /**
   * Maps a scrollbar thumb left offset back to a bigint viewportLeftTimeNs across the scrollable archive.
   *
   * @param thumbLeftPx Desired thumb left position in CSS pixels within [0, maxThumbTravelPx].
   * @param maxThumbTravelPx Maximum travel distance of the thumb along the track in CSS pixels.
   * @param pixelsPerNs The current zoom level in pixels per nanosecond.
   * @param viewportWidth The width of the visible chart viewport in CSS pixels.
   * @returns The corresponding clamped viewportLeftTimeNs in nanoseconds.
   */
  scrollbarThumbLeftToViewportLeftTimeNs(
    thumbLeftPx: number,
    maxThumbTravelPx: number,
    pixelsPerNs: number,
    viewportWidth: number,
  ): bigint {
    const minLeft = this.minScrollableTimeNs(pixelsPerNs);
    const maxLeft = this.maxViewportLeftTimeNs(pixelsPerNs, viewportWidth);
    const scrollableSpanNs = maxLeft - minLeft;
    if (
      scrollableSpanNs <= 0n ||
      maxThumbTravelPx <= 0 ||
      !Number.isFinite(thumbLeftPx)
    ) {
      return minLeft;
    }
    const clampedThumbLeft = Math.min(
      maxThumbTravelPx,
      Math.max(0, thumbLeftPx),
    );
    if (clampedThumbLeft <= 0) {
      return minLeft;
    }
    if (clampedThumbLeft >= maxThumbTravelPx) {
      return maxLeft;
    }
    const ratio = clampedThumbLeft / maxThumbTravelPx;
    const scaledRatio = BigInt(Math.round(ratio * RATIO_SCALE_NUMBER));
    const offsetNs =
      (scrollableSpanNs * scaledRatio + HALF_RATIO_SCALE_BIGINT) /
      RATIO_SCALE_BIGINT;
    return this.clampViewportLeftTimeNs(
      minLeft + offsetNs,
      pixelsPerNs,
      viewportWidth,
    );
  }
}
