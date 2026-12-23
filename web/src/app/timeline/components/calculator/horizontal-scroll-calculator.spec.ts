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
  clipTimeRangeToSpan,
  HorizontalScrollCalculator,
} from 'src/app/timeline/components/calculator/horizontal-scroll-calculator';

const SECOND_NS = 1_000_000_000n;
const DAY_NS = 86_400n * SECOND_NS;

describe('HorizontalScrollCalculator', () => {
  describe('totalRenderWidth', () => {
    // Adds both horizontal overdraw margins to the visible viewport width.
    it('returns viewport width + extra offset width', () => {
      const calculator = new HorizontalScrollCalculator(0n, 1000n, 300);

      expect(calculator.totalRenderWidth(1000)).toBe(1600);
    });
  });

  describe('leftDrawAreaTimeNs', () => {
    // Floors viewportLeftTimeNs minus the overdraw buffer to the nearest tick boundary.
    it('returns aligned time based on tickTimeNs', () => {
      const calculator = new HorizontalScrollCalculator(0n, 1000n, 300);

      expect(calculator.leftDrawAreaTimeNs(550n, 100n, 1)).toBe(200n);
    });

    // Scales the overdraw buffer duration inversely with pixelsPerNs before tick alignment.
    it('returns aligned time based on tickTimeNs with different pixelsPerNs', () => {
      const calculator = new HorizontalScrollCalculator(0n, 1000n, 300);

      expect(calculator.leftDrawAreaTimeNs(155n, 100n, 10)).toBe(100n);
    });
  });

  describe('maxViewportLeftTimeNs and clampViewportLeftTimeNs', () => {
    // Caps viewportLeftTimeNs so the right edge stays within maxScrollableTimeNs.
    it('computes symmetric scrollable bounds around archive min and max times', () => {
      const calculator = new HorizontalScrollCalculator(1000n, 2000n, 300);

      expect(calculator.minScrollableTimeNs(1)).toBe(700n);
      expect(calculator.maxScrollableTimeNs(1)).toBe(2300n);
      expect(calculator.maxViewportLeftTimeNs(1, 500)).toBe(1800n);
      expect(calculator.clampViewportLeftTimeNs(500n, 1, 500)).toBe(700n);
      expect(calculator.clampViewportLeftTimeNs(1200n, 1, 500)).toBe(1200n);
      expect(calculator.clampViewportLeftTimeNs(2500n, 1, 500)).toBe(1800n);
    });

    // Clamps maxViewportLeftTimeNs to minScrollableTimeNs when the viewport is wider than the full scrollable span.
    it('returns minScrollableTimeNs when viewport width exceeds total scrollable duration', () => {
      const calculator = new HorizontalScrollCalculator(1000n, 2000n, 300);

      expect(calculator.maxViewportLeftTimeNs(1, 2000)).toBe(700n);
      expect(calculator.clampViewportLeftTimeNs(1500n, 1, 2000)).toBe(700n);
    });
  });

  describe('leftDrawAreaOffsetPx and timeNsToViewportOffsetPx', () => {
    // Keeps leftDrawAreaOffsetPx within [-extraOffset - tickWidth, 0] even on Day 29 of a 30-day archive zoomed to 27s.
    it('keeps leftDrawAreaOffsetPx small and timeNsToViewportOffsetPx exact on Day 29 of a 30-day archive zoomed to 27s', () => {
      const baseTimeNs = 1_790_000_000n * SECOND_NS;
      const calculator = new HorizontalScrollCalculator(
        baseTimeNs,
        baseTimeNs + 30n * DAY_NS,
        300,
      );
      const viewportWidth = 1944;
      const pixelsPerNs = viewportWidth / Number(27n * SECOND_NS);
      const tickTimeNs = 1n * SECOND_NS;
      const tickWidthPx = Number(tickTimeNs) * pixelsPerNs;
      const day29ViewportLeftNs = baseTimeNs + 29n * DAY_NS + 600n * SECOND_NS;

      const drawOffsetPx = calculator.leftDrawAreaOffsetPx(
        day29ViewportLeftNs,
        tickTimeNs,
        pixelsPerNs,
      );
      const eventOffsetPx = calculator.timeNsToViewportOffsetPx(
        day29ViewportLeftNs + 10n * SECOND_NS,
        day29ViewportLeftNs,
        pixelsPerNs,
      );

      expect(drawOffsetPx).toBeLessThanOrEqual(0);
      expect(drawOffsetPx).toBeGreaterThanOrEqual(-300 - tickWidthPx);
      expect(eventOffsetPx).toBeCloseTo(720, 6);
    });
  });

  describe('clipTimeRangeToSpan', () => {
    // Clips a 30-day active time range down to visible span bounds when zoomed to 27s on Day 29.
    it('clips a multi-day range to span bounds and marks both edges clipped', () => {
      const baseTimeNs = 1_790_000_000n * SECOND_NS;
      const viewportWidth = 1944;
      const pixelsPerNs = viewportWidth / Number(27n * SECOND_NS);
      const day29ViewportLeftNs = baseTimeNs + 29n * DAY_NS + 600n * SECOND_NS;

      const clipped = clipTimeRangeToSpan(
        baseTimeNs,
        baseTimeNs + 30n * DAY_NS,
        day29ViewportLeftNs,
        viewportWidth,
        pixelsPerNs,
      );

      expect(clipped).toEqual({
        left: 0,
        width: 1944,
        clipsStart: true,
        clipsEnd: true,
      });
    });

    // Preserves unclipped coordinates when the time range fits inside the span, and returns null when out of bounds.
    it('handles unclipped, partially clipped, and out-of-span ranges', () => {
      const inside = clipTimeRangeToSpan(1200n, 1500n, 1000n, 1000, 1);
      const partialStart = clipTimeRangeToSpan(500n, 1400n, 1000n, 1000, 1);
      const partialEnd = clipTimeRangeToSpan(1800n, 3000n, 1000n, 1000, 1);
      const offscreenLeft = clipTimeRangeToSpan(100n, 500n, 1000n, 1000, 1);
      const offscreenRight = clipTimeRangeToSpan(2500n, 3000n, 1000n, 1000, 1);

      expect(inside).toEqual({
        left: 200,
        width: 300,
        clipsStart: false,
        clipsEnd: false,
      });
      expect(partialStart).toEqual({
        left: 0,
        width: 400,
        clipsStart: true,
        clipsEnd: false,
      });
      expect(partialEnd).toEqual({
        left: 800,
        width: 200,
        clipsStart: false,
        clipsEnd: true,
      });
      expect(offscreenLeft).toBeNull();
      expect(offscreenRight).toBeNull();
    });

    // Extends clipping bounds by marginPx on both sides while omitting ranges completely outside the margin.
    it('clips and filters ranges against [-marginPx, spanWidthPx + marginPx] when marginPx is non-zero', () => {
      const clippedBoth = clipTimeRangeToSpan(950n, 2050n, 1000n, 1000, 1, 20);
      const insideMargin = clipTimeRangeToSpan(990n, 1010n, 1000n, 1000, 1, 20);
      const outsideLeft = clipTimeRangeToSpan(900n, 970n, 1000n, 1000, 1, 20);
      const outsideRight = clipTimeRangeToSpan(
        2030n,
        2100n,
        1000n,
        1000,
        1,
        20,
      );

      expect(clippedBoth).toEqual({
        left: -20,
        width: 1040,
        clipsStart: true,
        clipsEnd: true,
      });
      expect(insideMargin).toEqual({
        left: -10,
        width: 20,
        clipsStart: false,
        clipsEnd: false,
      });
      expect(outsideLeft).toBeNull();
      expect(outsideRight).toBeNull();
    });
  });

  describe('panViewportLeftTimeNs', () => {
    // Shifts viewportLeftTimeNs by deltaPx in pixels and clamps at archive scrollable boundaries.
    it('pans by pixel delta and clamps to scrollable bounds', () => {
      const calculator = new HorizontalScrollCalculator(1000n, 2000n, 300);

      expect(calculator.panViewportLeftTimeNs(1000n, 150, 1, 500)).toBe(1150n);
      expect(calculator.panViewportLeftTimeNs(1000n, -500, 1, 500)).toBe(700n);
      expect(calculator.panViewportLeftTimeNs(1000n, 2000, 1, 500)).toBe(1800n);
    });
  });

  describe('zoomViewportLeftTimeNs', () => {
    // Keeps the timestamp under the cursor fixed when zooming in without overdraw margin.
    it('keeps mouse timestamp fixed when zooming in without extra offset', () => {
      const calculator = new HorizontalScrollCalculator(1000n, 2000n, 0);

      const nextLeft = calculator.zoomViewportLeftTimeNs(1000n, 1, 2, 100, 500);

      expect(nextLeft).toBe(1050n);
    });

    // Clamps the zoomed left timestamp to minScrollableTimeNs when overdraw shrinks at higher zoom.
    it('clamps to minScrollableTimeNs when zooming in with extra offset', () => {
      const calculator = new HorizontalScrollCalculator(1000n, 2000n, 300);

      const nextLeft = calculator.zoomViewportLeftTimeNs(800n, 1, 2, 100, 500);

      expect(nextLeft).toBe(850n);
    });

    // Preserves the cursor timestamp across arbitrary zoom changes on a 30-day Unix epoch archive.
    it('keeps cursor timestamp constant on Day 29 of a 30-day Unix epoch archive', () => {
      const baseTimeNs = 1_790_000_000n * SECOND_NS;
      const calculator = new HorizontalScrollCalculator(
        baseTimeNs,
        baseTimeNs + 30n * DAY_NS,
        300,
      );
      const viewportWidth = 1944;
      const currentPpn = viewportWidth / Number(27n * SECOND_NS);
      const newPpn = currentPpn * 1.5;
      const mouseX = 640;
      const currentLeftNs = baseTimeNs + 29n * DAY_NS + 600n * SECOND_NS;
      const prevTimeAtMouseNs =
        currentLeftNs + BigInt(Math.round(mouseX / currentPpn));

      const nextLeftNs = calculator.zoomViewportLeftTimeNs(
        currentLeftNs,
        currentPpn,
        newPpn,
        mouseX,
        viewportWidth,
      );
      const newTimeAtMouseNs = nextLeftNs + BigInt(Math.round(mouseX / newPpn));

      expect(
        Math.abs(Number(newTimeAtMouseNs - prevTimeAtMouseNs)),
      ).toBeLessThanOrEqual(1);
    });
  });

  describe('scrollbarMetrics and scrollbarThumbLeftToViewportLeftTimeNs', () => {
    // Reports non-scrollable metrics when the viewport covers the entire scrollable archive.
    it('reports non-scrollable when viewport covers the entire scrollable span', () => {
      const calculator = new HorizontalScrollCalculator(1000n, 2000n, 300);

      const metrics = calculator.scrollbarMetrics(700n, 1, 2000, 1200);

      expect(metrics).toEqual({
        scrollable: false,
        thumbWidthPx: 1200,
        thumbLeftPx: 0,
        maxThumbTravelPx: 0,
        valueRatio: 0,
      });
    });

    // Enforces minimum thumb width and round-trips thumb position accurately on Day 29 of a 30-day archive zoomed to 27s.
    it('enforces minThumbWidthPx and round-trips accurately on a 30-day archive zoomed to 27s', () => {
      const baseTimeNs = 1_790_000_000n * SECOND_NS;
      const calculator = new HorizontalScrollCalculator(
        baseTimeNs,
        baseTimeNs + 30n * DAY_NS,
        300,
      );
      const viewportWidth = 1944;
      const trackWidthPx = 1944;
      const pixelsPerNs = viewportWidth / Number(27n * SECOND_NS);
      const day29LeftNs = baseTimeNs + 29n * DAY_NS + 600n * SECOND_NS;

      const metrics = calculator.scrollbarMetrics(
        day29LeftNs,
        pixelsPerNs,
        viewportWidth,
        trackWidthPx,
        28,
      );
      const roundTrippedLeftNs =
        calculator.scrollbarThumbLeftToViewportLeftTimeNs(
          metrics.thumbLeftPx,
          metrics.maxThumbTravelPx,
          pixelsPerNs,
          viewportWidth,
        );
      const startLeftNs = calculator.scrollbarThumbLeftToViewportLeftTimeNs(
        0,
        metrics.maxThumbTravelPx,
        pixelsPerNs,
        viewportWidth,
      );
      const endLeftNs = calculator.scrollbarThumbLeftToViewportLeftTimeNs(
        metrics.maxThumbTravelPx,
        metrics.maxThumbTravelPx,
        pixelsPerNs,
        viewportWidth,
      );

      expect(metrics.scrollable).toBeTrue();
      expect(metrics.thumbWidthPx).toBe(28);
      expect(metrics.maxThumbTravelPx).toBe(1916);
      expect(metrics.valueRatio).toBeCloseTo(29 / 30, 2);
      expect(Math.abs(Number(roundTrippedLeftNs - day29LeftNs))).toBeLessThan(
        10_000_000,
      );
      expect(startLeftNs).toBe(calculator.minScrollableTimeNs(pixelsPerNs));
      expect(endLeftNs).toBe(
        calculator.maxViewportLeftTimeNs(pixelsPerNs, viewportWidth),
      );
    });
  });
});
