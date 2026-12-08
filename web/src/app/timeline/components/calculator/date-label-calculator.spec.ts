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

import { calculateDateLabels, DateLabelKind } from './date-label-calculator';

describe('calculateDateLabels', () => {
  const DAY_NS = 24n * 60n * 60n * 1_000_000_000n;

  it('should calculate correct basic UTC day boundaries', () => {
    const leftEdgeTimeNs =
      BigInt(new Date('2026-03-11T12:00:00Z').getTime()) * 1_000_000n;
    const visibleDurationNs = DAY_NS * 2n; // 2 days visible
    const pixelsPerNs = 1 / 1_000_000_000 / 60; // 1 pixel per minute

    const labels = calculateDateLabels(
      leftEdgeTimeNs,
      visibleDurationNs,
      pixelsPerNs,
      0,
    );

    expect(labels.length).toBe(3);

    // Boundary 1: 2026-03-11T00:00:00Z (before left edge)
    expect(labels[0].labelLeft).toBe('2026/03/10');
    expect(labels[0].labelRight).toBe('2026/03/11');
    expect(labels[0].offsetX).toBeCloseTo(-720);

    // Boundary 2: 2026-03-12T00:00:00Z
    expect(labels[1].labelLeft).toBe('2026/03/11');
    expect(labels[1].labelRight).toBe('2026/03/12');
    expect(labels[1].offsetX).toBeCloseTo(720);

    // Boundary 3: 2026-03-13T00:00:00Z
    expect(labels[2].labelLeft).toBe('2026/03/12');
    expect(labels[2].labelRight).toBe('2026/03/13');
  });

  it('should calculate correct day boundaries with +9 hours timezone shift', () => {
    // 2026-03-12T00:00:00+09:00 is 2026-03-11T15:00:00Z
    const leftEdgeTimeNs =
      BigInt(new Date('2026-03-11T12:00:00Z').getTime()) * 1_000_000n; // 21:00:00+09:00
    const visibleDurationNs = DAY_NS * 2n;
    const pixelsPerNs = 1e-6;

    // Boundary 1: 2026-03-11T00:00:00+09:00 (2026-03-10T15:00:00Z)
    // Boundary 2: 2026-03-12T00:00:00+09:00 (2026-03-11T15:00:00Z)
    const expectedOffsetTimeNs =
      BigInt(new Date('2026-03-11T15:00:00Z').getTime()) * 1_000_000n -
      leftEdgeTimeNs;

    const labels = calculateDateLabels(
      leftEdgeTimeNs,
      visibleDurationNs,
      pixelsPerNs,
      9,
    );

    expect(labels[1].labelLeft).toBe('2026/03/11');
    expect(labels[1].labelRight).toBe('2026/03/12');
    expect(labels[1].offsetX).toBe(Number(expectedOffsetTimeNs) * pixelsPerNs);
  });

  it('should calculate correct day boundaries with negative timezone shift (-8 hours)', () => {
    // 2026-03-12T00:00:00-08:00 is 2026-03-12T08:00:00Z
    const leftEdgeTimeNs =
      BigInt(new Date('2026-03-12T04:00:00Z').getTime()) * 1_000_000n; // 20:00:00-08:00
    const visibleDurationNs = DAY_NS * 2n;
    const pixelsPerNs = 1e-6;

    // Boundary 1: 2026-03-11T00:00:00-08:00 (2026-03-11T08:00:00Z)
    // Boundary 2: 2026-03-12T00:00:00-08:00 (2026-03-12T08:00:00Z)
    const expectedOffsetTimeNs =
      BigInt(new Date('2026-03-12T08:00:00Z').getTime()) * 1_000_000n -
      leftEdgeTimeNs;

    const labels = calculateDateLabels(
      leftEdgeTimeNs,
      visibleDurationNs,
      pixelsPerNs,
      -8,
    );

    expect(labels[1].labelLeft).toBe('2026/03/11');
    expect(labels[1].labelRight).toBe('2026/03/12');
    expect(labels[1].offsetX).toBe(Number(expectedOffsetTimeNs) * pixelsPerNs);
  });

  // Switches from paired boundary labels to single daily labels when one day fits a single badge but not a pair.
  it('should emit single daily labels when day width is between 120px and 210px', () => {
    const leftEdgeTimeNs =
      BigInt(Date.parse('2026-01-01T00:00:00Z')) * 1_000_000n;
    const pixelsPerNs = 160 / Number(DAY_NS);

    const labels = calculateDateLabels(
      leftEdgeTimeNs,
      DAY_NS * 3n,
      pixelsPerNs,
      0,
    );

    expect(labels.map((label) => label.kind)).toEqual([
      DateLabelKind.Single,
      DateLabelKind.Single,
      DateLabelKind.Single,
      DateLabelKind.Single,
    ]);
    expect(labels.map((label) => label.labelLeft)).toEqual(['', '', '', '']);
    expect(labels.map((label) => label.labelRight)).toEqual([
      '2026/01/01',
      '2026/01/02',
      '2026/01/03',
      '2026/01/04',
    ]);
  });

  // Decimates labels across multi-week and multi-month spans so consecutive dates keep at least 120px spacing.
  it('should space single labels by at least 120px across long durations', () => {
    const leftEdgeTimeNs =
      BigInt(Date.parse('2026-01-01T00:00:00Z')) * 1_000_000n;
    const spansInDays = [7, 14, 30, 90, 180, 365, 1825];

    for (const days of spansInDays) {
      const durationNs = DAY_NS * BigInt(days);
      const pixelsPerNs = 1200 / Number(durationNs);
      const labels = calculateDateLabels(
        leftEdgeTimeNs,
        durationNs,
        pixelsPerNs,
        0,
      );

      expect(labels.length).toBeGreaterThan(1);
      for (let i = 1; i < labels.length; i++) {
        expect(
          labels[i].offsetX - labels[i - 1].offsetX,
        ).toBeGreaterThanOrEqual(119.9);
      }
    }
  });

  // Aligns 7-day cadence markers to local Monday midnights independent of the viewport start day.
  it('should align weekly labels to Monday boundaries', () => {
    const leftEdgeTimeNs =
      BigInt(Date.parse('2026-01-01T00:00:00Z')) * 1_000_000n;
    const pixelsPerNs = 20 / Number(DAY_NS);

    const labels = calculateDateLabels(
      leftEdgeTimeNs,
      DAY_NS * 21n,
      pixelsPerNs,
      0,
    );

    expect(labels.map((label) => label.labelRight)).toEqual([
      '2025/12/29',
      '2026/01/05',
      '2026/01/12',
      '2026/01/19',
    ]);
  });

  // Aligns annual-scale ranges to two-month calendar boundaries starting on the first of the month.
  it('should select calendar month boundaries on year-long spans with timezone offset', () => {
    const leftEdgeTimeNs =
      BigInt(Date.parse('2026-01-01T00:00:00Z')) * 1_000_000n;
    const pixelsPerNs = 1248 / Number(DAY_NS * 365n);
    const jstShiftHours = 9;

    const labels = calculateDateLabels(
      leftEdgeTimeNs,
      DAY_NS * 180n,
      pixelsPerNs,
      jstShiftHours,
    );

    expect(labels.map((label) => label.labelRight)).toEqual([
      '2026/01/01',
      '2026/03/01',
      '2026/05/01',
    ]);
    const expectedMarchMidnightNs =
      BigInt(Date.parse('2026-02-28T15:00:00Z')) * 1_000_000n;
    expect(labels[1].offsetX).toBeCloseTo(
      Number(expectedMarchMidnightNs - leftEdgeTimeNs) * pixelsPerNs,
    );
  });

  // Keeps chosen boundary dates identical when panning within the same zoom scale.
  it('should anchor decimated dates globally while panning horizontally', () => {
    const baseLeftNs = BigInt(Date.parse('2026-01-01T00:00:00Z')) * 1_000_000n;
    const shiftedLeftNs = baseLeftNs + DAY_NS + DAY_NS / 3n;
    const pixelsPerNs = 40 / Number(DAY_NS);

    const initialDates = calculateDateLabels(
      baseLeftNs,
      DAY_NS * 12n,
      pixelsPerNs,
      0,
    ).map((label) => label.labelRight);
    const shiftedDates = calculateDateLabels(
      shiftedLeftNs,
      DAY_NS * 12n,
      pixelsPerNs,
      0,
    ).map((label) => label.labelRight);

    const sharedInitial = initialDates.filter((date) =>
      shiftedDates.includes(date),
    );
    expect(sharedInitial.length).toBeGreaterThanOrEqual(4);
    expect(shiftedDates.slice(0, sharedInitial.length)).toEqual(sharedInitial);
  });

  // Returns an empty array instead of looping when zoom scale or duration is invalid, while allowing zero duration.
  it('should return an empty list for degenerate scale or negative duration', () => {
    const leftEdgeTimeNs =
      BigInt(Date.parse('2026-01-01T00:00:00Z')) * 1_000_000n;

    expect(calculateDateLabels(leftEdgeTimeNs, DAY_NS, 0, 0)).toEqual([]);
    expect(calculateDateLabels(leftEdgeTimeNs, DAY_NS, -1, 0)).toEqual([]);
    expect(
      calculateDateLabels(leftEdgeTimeNs, DAY_NS, Number.MAX_VALUE, 0),
    ).toEqual([]);
    expect(calculateDateLabels(leftEdgeTimeNs, -1n, 1e-6, 0)).toEqual([]);
    expect(
      calculateDateLabels(leftEdgeTimeNs, 0n, 1e-6, 0).map(
        (label) => label.labelRight,
      ),
    ).toEqual(['2026/01/01']);
  });

  // Transitions from single to paired boundary labels across the 210px-per-day threshold (adjacent IEEE-754 floats straddle 210).
  it('should switch to paired boundary labels right across the 210px-per-day threshold', () => {
    const leftEdgeTimeNs =
      BigInt(Date.parse('2026-01-01T00:00:00Z')) * 1_000_000n;
    const justBelow210Px = 2.4305555555555554e-12;
    const justAbove210Px = 2.4305555555555558e-12;

    const belowLabels = calculateDateLabels(
      leftEdgeTimeNs,
      DAY_NS,
      justBelow210Px,
      0,
    );
    const aboveLabels = calculateDateLabels(
      leftEdgeTimeNs,
      DAY_NS,
      justAbove210Px,
      0,
    );

    expect(belowLabels.map((label) => label.kind)).toEqual([
      DateLabelKind.Single,
      DateLabelKind.Single,
    ]);
    expect(aboveLabels.map((label) => label.kind)).toEqual([
      DateLabelKind.Boundary,
      DateLabelKind.Boundary,
    ]);
  });

  // Starts monthly labels from the shifted local month and includes a boundary landing exactly on the right edge.
  it('should align non-January monthly labels using local timezone offset and inclusive right edge', () => {
    const leftEdgeTimeNs =
      BigInt(Date.parse('2026-06-30T18:00:00Z')) * 1_000_000n; // 2026-07-01T03:00:00+09:00
    const rightEdgeTimeNs =
      BigInt(Date.parse('2026-08-31T15:00:00Z')) * 1_000_000n; // 2026-09-01T00:00:00+09:00
    const pixelsPerNs = 1248 / Number(DAY_NS * 365n);

    const labels = calculateDateLabels(
      leftEdgeTimeNs,
      rightEdgeTimeNs - leftEdgeTimeNs,
      pixelsPerNs,
      9,
    );

    expect(labels.map((label) => label.labelRight)).toEqual([
      '2026/07/01',
      '2026/09/01',
    ]);
  });

  // Scales decade cadences using base * 10^n multiples at the exact 50-year float64 threshold.
  it('should pick a 50-year stride at the exact multi-decade spacing threshold', () => {
    const leftEdgeTimeNs =
      BigInt(Date.parse('2026-01-01T00:00:00Z')) * 1_000_000n;
    const rightEdgeTimeNs =
      BigInt(Date.parse('2060-01-01T00:00:00Z')) * 1_000_000n;
    // Yields 120 / (365 * (Number(DAY_NS) * pixelsPerNs)) === 50 exactly in IEEE-754 float64.
    const pixelsPerNs = 7.6103500761035e-17;

    const labels = calculateDateLabels(
      leftEdgeTimeNs,
      rightEdgeTimeNs - leftEdgeTimeNs,
      pixelsPerNs,
      0,
    );

    expect(labels.map((label) => label.labelRight)).toEqual([
      '2000/01/01',
      '2050/01/01',
    ]);
  });

  // Caps year stepping to avoid Infinity-to-BigInt overflow at ultra-small zoom scales and handles out-of-range Date timestamps.
  it('should cap year cadence and terminate safely for extreme zoom-out and timestamps beyond Date bounds', () => {
    const year100kDate = new Date(0);
    year100kDate.setUTCFullYear(100_000, 0, 1);
    const year100kNs = BigInt(year100kDate.getTime()) * 1_000_000n;
    const beyondCapPixelsPerNs = 120 / (365 * 200_000) / Number(DAY_NS);

    const cappedLabels = calculateDateLabels(
      year100kNs,
      DAY_NS * 365n * 200_000n,
      beyondCapPixelsPerNs,
      0,
    );
    const subnormalLabels = calculateDateLabels(
      year100kNs,
      DAY_NS,
      Number.MIN_VALUE,
      0,
    );
    const outOfRangeDateLabels = calculateDateLabels(
      10n ** 22n,
      DAY_NS * 365n,
      1248 / Number(DAY_NS * 365n),
      0,
    );

    expect(cappedLabels.map((label) => label.labelRight)).toEqual([
      '100000/01/01',
      '200000/01/01',
    ]);
    expect(subnormalLabels.map((label) => label.labelRight)).toEqual([
      '100000/01/01',
    ]);
    expect(outOfRangeDateLabels).toEqual([]);
  });
});
