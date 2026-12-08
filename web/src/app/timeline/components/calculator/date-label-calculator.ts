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

import { DAY_NS } from 'src/app/timeline/components/calculator/human-friendly-tick';
import { BigIntTimeUtil } from 'src/app/utils/bigint-time-util';

const MS_NS = 1_000_000n;
const HOUR_MS = 60 * 60 * 1000;
const MONTHS_PER_YEAR = 12n;
// 1970-01-01 (epoch day 0) was a Thursday, so offset 4 aligns weekly strides to Monday.
const MONDAY_EPOCH_OFFSET_DAYS = 4n;
const MIN_BOUNDARY_DATE_SPACING_PX = 210;
const MIN_SINGLE_DATE_SPACING_PX = 120;
const YEAR_STRIDE_BASES = [1, 2, 5];
// Caps year stepping below ECMAScript Date's ±275,760-year span so extreme zoom-out never overflows to Infinity.
const MAX_YEAR_STRIDE = 100_000;

/** Half width in CSS pixels of a centered paired date-boundary badge, used for edge clipping checks. */
export const BOUNDARY_DATE_LABEL_HALF_WIDTH_PX = 88;

/** Approximate width in CSS pixels of a left-anchored single date badge, used for edge clipping checks. */
export const SINGLE_DATE_LABEL_WIDTH_PX = 90;

/**
 * Visual layout style of a date label anchored to a local midnight boundary on the timeline ruler.
 */
export enum DateLabelKind {
  /** Displays both adjacent dates centered across a local midnight divider. */
  Boundary = 'boundary',
  /** Displays a single date anchored to the local midnight start when days are too narrow for paired badges. */
  Single = 'single',
}

enum DateCadenceUnit {
  Day = 'day',
  Month = 'month',
}

interface DateCadence {
  readonly kind: DateLabelKind;
  readonly unit: DateCadenceUnit;
  readonly stride: number;
  readonly alignmentOffsetDays: bigint;
}

interface SingleDateCadenceRule extends DateCadence {
  readonly minDays: number;
}

// Minimum Gregorian span lengths guarantee adjacent labels stay at least MIN_SINGLE_DATE_SPACING_PX apart,
// even across shorter months such as February in non-leap years.
const SINGLE_DATE_CADENCES: readonly SingleDateCadenceRule[] = [
  {
    kind: DateLabelKind.Single,
    unit: DateCadenceUnit.Day,
    stride: 1,
    minDays: 1,
    alignmentOffsetDays: 0n,
  },
  {
    kind: DateLabelKind.Single,
    unit: DateCadenceUnit.Day,
    stride: 2,
    minDays: 2,
    alignmentOffsetDays: 0n,
  },
  {
    kind: DateLabelKind.Single,
    unit: DateCadenceUnit.Day,
    stride: 3,
    minDays: 3,
    alignmentOffsetDays: 0n,
  },
  {
    kind: DateLabelKind.Single,
    unit: DateCadenceUnit.Day,
    stride: 5,
    minDays: 5,
    alignmentOffsetDays: 0n,
  },
  {
    kind: DateLabelKind.Single,
    unit: DateCadenceUnit.Day,
    stride: 7,
    minDays: 7,
    alignmentOffsetDays: MONDAY_EPOCH_OFFSET_DAYS,
  },
  {
    kind: DateLabelKind.Single,
    unit: DateCadenceUnit.Day,
    stride: 14,
    minDays: 14,
    alignmentOffsetDays: MONDAY_EPOCH_OFFSET_DAYS,
  },
  {
    kind: DateLabelKind.Single,
    unit: DateCadenceUnit.Month,
    stride: 1,
    minDays: 28,
    alignmentOffsetDays: 0n,
  },
  {
    kind: DateLabelKind.Single,
    unit: DateCadenceUnit.Month,
    stride: 2,
    minDays: 59,
    alignmentOffsetDays: 0n,
  },
  {
    kind: DateLabelKind.Single,
    unit: DateCadenceUnit.Month,
    stride: 3,
    minDays: 90,
    alignmentOffsetDays: 0n,
  },
  {
    kind: DateLabelKind.Single,
    unit: DateCadenceUnit.Month,
    stride: 6,
    minDays: 181,
    alignmentOffsetDays: 0n,
  },
];

function floorDiv(a: bigint, b: bigint): bigint {
  const q = a / b;
  const r = a % b;
  return r !== 0n && a < 0n !== b < 0n ? q - 1n : q;
}

function createYearCadence(yearStride: number): DateCadence {
  return {
    kind: DateLabelKind.Single,
    unit: DateCadenceUnit.Month,
    stride: yearStride * Number(MONTHS_PER_YEAR),
    alignmentOffsetDays: 0n,
  };
}

function selectDateCadence(dayWidthPx: number): DateCadence {
  if (dayWidthPx >= MIN_BOUNDARY_DATE_SPACING_PX) {
    return {
      kind: DateLabelKind.Boundary,
      unit: DateCadenceUnit.Day,
      stride: 1,
      alignmentOffsetDays: 0n,
    };
  }
  const matched = SINGLE_DATE_CADENCES.find(
    (cadence) => cadence.minDays * dayWidthPx >= MIN_SINGLE_DATE_SPACING_PX,
  );
  if (matched) {
    return matched;
  }
  const minYears = MIN_SINGLE_DATE_SPACING_PX / (365 * dayWidthPx);
  let magnitude = 1;
  while (magnitude < MAX_YEAR_STRIDE) {
    for (const base of YEAR_STRIDE_BASES) {
      const yearStride = base * magnitude;
      if (yearStride >= minYears) {
        return createYearCadence(yearStride);
      }
    }
    magnitude *= 10;
  }
  return createYearCadence(MAX_YEAR_STRIDE);
}

function createDateLabel(
  kind: DateLabelKind,
  boundaryTimeNs: bigint,
  leftEdgeTimeNs: bigint,
  pixelsPerNs: number,
  timezoneShiftInNs: bigint,
): DateLabel {
  return {
    kind,
    offsetX: Number(boundaryTimeNs - leftEdgeTimeNs) * pixelsPerNs,
    labelLeft:
      kind === DateLabelKind.Boundary
        ? toDateLabel(boundaryTimeNs - MS_NS, timezoneShiftInNs)
        : '',
    labelRight: toDateLabel(boundaryTimeNs, timezoneShiftInNs),
  };
}

function calculateDayDateLabels(
  cadence: DateCadence,
  leftEdgeTimeNs: bigint,
  rightEdgeTimeNs: bigint,
  pixelsPerNs: number,
  timezoneShiftInNs: bigint,
): DateLabel[] {
  const labels: DateLabel[] = [];
  const strideDays = BigInt(cadence.stride);
  const localLeftDayIndex = floorDiv(
    leftEdgeTimeNs + timezoneShiftInNs,
    DAY_NS,
  );
  // Start on the aligned boundary at or before leftEdgeTimeNs so labels straddling the edge remain stable while panning.
  let alignedDayIndex =
    floorDiv(localLeftDayIndex - cadence.alignmentOffsetDays, strideDays) *
      strideDays +
    cadence.alignmentOffsetDays;

  while (true) {
    const boundaryTimeNs = alignedDayIndex * DAY_NS - timezoneShiftInNs;
    if (boundaryTimeNs > rightEdgeTimeNs) {
      break;
    }
    labels.push(
      createDateLabel(
        cadence.kind,
        boundaryTimeNs,
        leftEdgeTimeNs,
        pixelsPerNs,
        timezoneShiftInNs,
      ),
    );
    alignedDayIndex += strideDays;
  }
  return labels;
}

function monthStartUtcMs(totalMonthIndex: bigint): number {
  const year = Number(floorDiv(totalMonthIndex, MONTHS_PER_YEAR));
  const monthIndex = Number(totalMonthIndex - BigInt(year) * MONTHS_PER_YEAR);
  // setUTCFullYear avoids the Date.UTC legacy behavior that maps years 0-99 to 1900-1999.
  const date = new Date(0);
  date.setUTCFullYear(year, monthIndex, 1);
  return date.getTime();
}

function calculateMonthDateLabels(
  cadence: DateCadence,
  leftEdgeTimeNs: bigint,
  rightEdgeTimeNs: bigint,
  pixelsPerNs: number,
  timezoneShiftInNs: bigint,
): DateLabel[] {
  const localStartDate = new Date(
    BigIntTimeUtil.NsToNumberMs(leftEdgeTimeNs + timezoneShiftInNs),
  );
  if (!Number.isFinite(localStartDate.getTime())) {
    return [];
  }
  const labels: DateLabel[] = [];
  const strideMonths = BigInt(cadence.stride);
  const localStartTotalMonths =
    BigInt(localStartDate.getUTCFullYear()) * MONTHS_PER_YEAR +
    BigInt(localStartDate.getUTCMonth());
  let alignedTotalMonths =
    floorDiv(localStartTotalMonths, strideMonths) * strideMonths;

  while (true) {
    const localMidnightMs = monthStartUtcMs(alignedTotalMonths);
    if (!Number.isFinite(localMidnightMs)) {
      break;
    }
    const boundaryTimeNs = BigInt(localMidnightMs) * MS_NS - timezoneShiftInNs;
    if (boundaryTimeNs > rightEdgeTimeNs) {
      break;
    }
    labels.push(
      createDateLabel(
        cadence.kind,
        boundaryTimeNs,
        leftEdgeTimeNs,
        pixelsPerNs,
        timezoneShiftInNs,
      ),
    );
    alignedTotalMonths += strideMonths;
  }
  return labels;
}

/**
 * Represents a date label anchored at a local midnight boundary on the timeline ruler.
 *
 * In {@link DateLabelKind.Boundary} mode, `labelLeft` is the day immediately before the boundary
 * (e.g., '2026/03/11') and `labelRight` is the day starting at the boundary ('2026/03/12').
 * In {@link DateLabelKind.Single} mode, `labelLeft` is empty and `labelRight` is the date starting at the boundary.
 */
interface DateLabel {
  /** Layout mode selected for the current horizontal zoom scale. */
  readonly kind: DateLabelKind;
  /** Horizontal offset from the left edge of the timeline in CSS pixels representing the local midnight boundary. */
  readonly offsetX: number;
  /** Date string (YYYY/MM/DD) immediately before the boundary, or empty in {@link DateLabelKind.Single} mode. */
  readonly labelLeft: string;
  /** Date string (YYYY/MM/DD) starting exactly at the boundary. */
  readonly labelRight: string;
}

/**
 * Calculates non-overlapping positions and formatted text for date labels across the visible timeline span.
 *
 * When a single day is wide enough for paired boundary badges, returns {@link DateLabelKind.Boundary} labels at every
 * local midnight. At wider multi-day zoom scales, switches to globally anchored {@link DateLabelKind.Single} labels on
 * fixed day, Monday-aligned weekly, calendar month, or year intervals so labels stay legible and stable while panning.
 *
 * @param leftEdgeTimeNs Timestamp (in UTC nanoseconds) at the left edge of the rendered ruler area.
 * @param visibleDurationNs Total duration (in nanoseconds) spanned by the rendered ruler area.
 * @param pixelsPerNs Current horizontal zoom level in CSS pixels per nanosecond.
 * @param timezoneShiftHours Timezone offset in hours applied to local midnight alignment and formatting.
 * @returns An array of non-overlapping `DateLabel` entries anchored to local midnight boundaries.
 */
export function calculateDateLabels(
  leftEdgeTimeNs: bigint,
  visibleDurationNs: bigint,
  pixelsPerNs: number,
  timezoneShiftHours: number,
): DateLabel[] {
  if (
    !Number.isFinite(pixelsPerNs) ||
    pixelsPerNs <= 0 ||
    visibleDurationNs < 0n
  ) {
    return [];
  }
  const dayWidthPx = Number(DAY_NS) * pixelsPerNs;
  // Number(DAY_NS) > 1, so a positive finite pixelsPerNs can only overflow to Infinity here.
  if (!Number.isFinite(dayWidthPx)) {
    return [];
  }
  const cadence = selectDateCadence(dayWidthPx);
  const timezoneShiftInNs =
    BigInt(Math.round(timezoneShiftHours * HOUR_MS)) * MS_NS;
  const rightEdgeTimeNs = leftEdgeTimeNs + visibleDurationNs;

  if (cadence.unit === DateCadenceUnit.Day) {
    return calculateDayDateLabels(
      cadence,
      leftEdgeTimeNs,
      rightEdgeTimeNs,
      pixelsPerNs,
      timezoneShiftInNs,
    );
  }
  return calculateMonthDateLabels(
    cadence,
    leftEdgeTimeNs,
    rightEdgeTimeNs,
    pixelsPerNs,
    timezoneShiftInNs,
  );
}

/**
 * Formats a given timestamp into a date string (YYYY/MM/DD) according to the configured timezone shift.
 *
 * @param timeNs The timestamp in nanoseconds to format.
 * @param timezoneShiftInNs The timezone offset in nanoseconds applied to the formatting.
 * @returns The formatted date string.
 */
function toDateLabel(timeNs: bigint, timezoneShiftInNs: bigint): string {
  const date = new Date(
    BigIntTimeUtil.NsToNumberMs(timeNs + timezoneShiftInNs),
  );
  const year = date.getUTCFullYear();
  const month = ('' + (date.getUTCMonth() + 1)).padStart(2, '0');
  const day = ('' + date.getUTCDate()).padStart(2, '0');
  return `${year}/${month}/${day}`;
}
