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

import { clampNumber } from 'src/app/utils/math-util';

const ELBOW_GAP_PX = 8;
const CORNER_RADIUS_PX = 4;
const TOP_PAD_PX = 4;
const BOTTOM_PAD_PX = 4;
const LANE_GAP_PX = 4;
const EDGE_PAD_PX = 2;
const MIN_SIDE_WIDTH_PX = 130;
const MIN_CHIP_WIDTH_PX = 24;
const DEFAULT_CHIP_HEIGHT_PX = 20;
const STEM_CLEARANCE_PX = 3;
const FALLBACK_ROW_GAP_PX = 4;
const FALLBACK_CHIP_GAP_PX = 6;
const HALO_MIN_TOP_Y_PX = 0.5;
const UPPER_WRAPPED_LINE_THRESHOLD_PX = 5.5;
const BASE_26 = 26;
const ASCII_LOWER_A = 97;

/**
 * Connector routing direction chosen for a direct-stem excerpt callout chip.
 */
enum ExcerptCalloutDirection {
  /** Extends an elbow to the right of the anchor stem. */
  RIGHT = 'right',
  /** Extends an elbow to the left of the anchor stem. */
  LEFT = 'left',
  /** Drops a straight vertical stem into the top edge of a centered chip. */
  BELOW = 'below',
}

/**
 * Measured geometry and palette metadata for one labeled callout on an excerpt line.
 */
export interface CalloutLayoutInputItem {
  /** Card-scoped callout identifier ('c1', 'c2', ...). */
  readonly id: string;
  /** Horizontal center of the underlined target span relative to the annotation canvas left edge in CSS pixels. */
  readonly anchorXPx: number;
  /** Vertical start Y coordinate (bottom of the target underline) relative to the annotation canvas top edge in CSS pixels. */
  readonly stemTopYPx: number;
  /** True when the target span ends on an upper wrapped visual line rather than the bottom visual line. */
  readonly isUpperWrapped: boolean;
  /** Unconstrained single-line rendered width of the chip in CSS pixels. */
  readonly naturalWidthPx: number;
  /** Baseline rendered height of the chip in CSS pixels when unconstrained. */
  readonly constrainedHeightPx: number;
  /** Resolved primary palette color used for the SVG connector stem and anchor dot. */
  readonly colorMain: string;
  /** Optional callback returning the wrapped chip height in CSS pixels when constrained to maxWidthPx. */
  readonly measureHeightAtWidth?: (maxWidthPx: number) => number;
}

/**
 * Input bundle describing all labeled callouts and canvas constraints for one annotation band.
 */
interface CalloutLayoutInput {
  /** Labeled callouts on the line in visual left-to-right order. */
  readonly items: readonly CalloutLayoutInputItem[];
  /** Available width of the annotation canvas in CSS pixels. */
  readonly canvasWidthPx: number;
  /** Background color of the annotation band used to draw the stem separation halo. */
  readonly haloColor: string;
}

/**
 * Computed position, width limit, and fallback marker for a single annotation chip.
 */
export interface PlacedCalloutChip {
  /** Card-scoped callout identifier matching CalloutLayoutInputItem.id. */
  readonly id: string;
  /** Left offset relative to the annotation canvas in CSS pixels. */
  readonly leftPx: number;
  /** Top offset relative to the annotation canvas in CSS pixels. */
  readonly topPx: number;
  /** Maximum chip width in CSS pixels so wrapped text stays within the canvas. */
  readonly maxWidthPx: number;
  /** Measured or estimated chip height in CSS pixels. */
  readonly heightPx: number;
  /** True when rendered as an upper-wrapped-line fallback chip without a vertical stem. */
  readonly isFallback: boolean;
  /** Spreadsheet-style base-26 badge ('a', 'b', ..., 'aa') when isFallback is true, or empty string otherwise. */
  readonly fallbackBadge: string;
}

/**
 * Computed SVG geometry for a direct-stem connector linking an underlined span to its annotation chip.
 */
interface CalloutConnectorSegment {
  /** Card-scoped callout identifier matching CalloutLayoutInputItem.id. */
  readonly id: string;
  /** Resolved primary palette color for the stem stroke and anchor dot fill. */
  readonly colorMain: string;
  /** Background halo stroke color preventing overlapping stems from blending visually. */
  readonly haloColor: string;
  /** SVG path data for the colored connector stem starting at stemTopYPx. */
  readonly stemPath: string;
  /** SVG path data for the clipped halo starting at max(0.5, stemTopYPx). */
  readonly haloPath: string;
  /** Anchor dot X coordinate kissing the bottom of the target underline. */
  readonly anchorDotXPx: number;
  /** Anchor dot Y coordinate kissing the bottom of the target underline. */
  readonly anchorDotYPx: number;
}

/**
 * Complete positioned layout for a single in-flow excerpt annotation band.
 */
export interface CalloutBandLayout {
  /** Total height of the annotation band canvas in CSS pixels. */
  readonly heightPx: number;
  /** Positioned annotation chips in placement order. */
  readonly chips: readonly PlacedCalloutChip[];
  /** Lookup map from callout ID to its positioned chip. */
  readonly chipsById: ReadonlyMap<string, PlacedCalloutChip>;
  /** Direct-stem SVG connectors (omitted for upper-wrapped fallback callouts). */
  readonly connectors: readonly CalloutConnectorSegment[];
  /** Lookup map from callout ID to its assigned fallback badge for upper-wrapped spans. */
  readonly fallbackBadgesById: ReadonlyMap<string, string>;
}

interface ComputedLaneTops {
  readonly tops: readonly number[];
  readonly nextCursorY: number;
}

interface HorizontalSpan {
  readonly left: number;
  readonly right: number;
}

interface PreparedDirectItem {
  readonly item: CalloutLayoutInputItem;
  readonly anchorX: number;
  readonly direction: ExcerptCalloutDirection;
  readonly left: number;
  readonly right: number;
  readonly maxWidth: number;
  readonly height: number;
  readonly spanLeft: number;
  readonly spanRight: number;
}

/**
 * Formats a zero-based fallback badge index using spreadsheet-style base-26 letters ('a'..'z', 'aa', 'ab', ...).
 */
export function formatCalloutFallbackBadge(index: number): string {
  let n = Math.max(0, Math.floor(index));
  let result = '';
  do {
    result = String.fromCharCode(ASCII_LOWER_A + (n % BASE_26)) + result;
    n = Math.floor(n / BASE_26) - 1;
  } while (n >= 0);
  return result;
}

/**
 * Reports whether a target span's final client rect lies above the bottom visual line of its enclosing code block.
 */
export function isUpperWrappedLine(
  lastRectBottomPx: number,
  codeRectBottomPx: number,
): boolean {
  return lastRectBottomPx < codeRectBottomPx - UPPER_WRAPPED_LINE_THRESHOLD_PX;
}

/**
 * Computes non-crossing lane placement, SVG rounded-elbow connectors, and upper-wrapped fallback rows for one annotation band.
 */
export function computeCalloutBandLayout(
  input: CalloutLayoutInput,
): CalloutBandLayout {
  if (input.items.length === 0 || input.canvasWidthPx <= 0) {
    return {
      heightPx: 0,
      chips: [],
      chipsById: new Map(),
      connectors: [],
      fallbackBadgesById: new Map(),
    };
  }

  const directRaw: CalloutLayoutInputItem[] = [];
  const fallbackRaw: CalloutLayoutInputItem[] = [];
  for (const item of input.items) {
    if (item.isUpperWrapped) {
      fallbackRaw.push(item);
    } else {
      directRaw.push(item);
    }
  }

  directRaw.sort((a, b) => {
    if (b.anchorXPx !== a.anchorXPx) {
      return b.anchorXPx - a.anchorXPx;
    }
    return a.id.localeCompare(b.id);
  });

  const prepared = directRaw.map((item) =>
    prepareDirectItem(item, input.canvasWidthPx),
  );
  const laneOf = assignDirectLanes(prepared);
  const laneTops = computeLaneTops(prepared, laneOf);

  const chips: PlacedCalloutChip[] = [];
  const chipsById = new Map<string, PlacedCalloutChip>();
  const connectors: CalloutConnectorSegment[] = [];
  const fallbackBadgesById = new Map<string, string>();

  for (let i = 0; i < prepared.length; i++) {
    const entry = prepared[i];
    const chipTop = laneTops.tops[laneOf[i]];
    const chip: PlacedCalloutChip = {
      id: entry.item.id,
      leftPx: roundTenth(entry.left),
      topPx: roundTenth(chipTop),
      maxWidthPx: roundTenth(entry.maxWidth),
      heightPx: entry.height,
      isFallback: false,
      fallbackBadge: '',
    };
    chips.push(chip);
    chipsById.set(chip.id, chip);
    connectors.push(buildConnectorSegment(entry, chipTop, input.haloColor));
  }

  const totalHeightPx = placeFallbackItems(
    fallbackRaw,
    input.canvasWidthPx,
    laneTops.nextCursorY,
    chips,
    chipsById,
    fallbackBadgesById,
  );

  return {
    heightPx: Math.ceil(totalHeightPx),
    chips,
    chipsById,
    connectors,
    fallbackBadgesById,
  };
}

function prepareDirectItem(
  item: CalloutLayoutInputItem,
  canvasWidthPx: number,
): PreparedDirectItem {
  const maxFullW = Math.max(MIN_CHIP_WIDTH_PX, canvasWidthPx - EDGE_PAD_PX * 2);
  const anchorX = clampNumber(
    item.anchorXPx,
    EDGE_PAD_PX,
    Math.max(EDGE_PAD_PX, canvasWidthPx - EDGE_PAD_PX),
  );
  const spaceRight = Math.max(
    0,
    canvasWidthPx - EDGE_PAD_PX - (anchorX + ELBOW_GAP_PX),
  );
  const spaceLeft = Math.max(0, anchorX - ELBOW_GAP_PX - EDGE_PAD_PX);
  const natW = Math.max(MIN_CHIP_WIDTH_PX, Math.ceil(item.naturalWidthPx));
  const minSide = Math.min(natW, MIN_SIDE_WIDTH_PX);

  let direction: ExcerptCalloutDirection;
  if (spaceRight >= natW) {
    direction = ExcerptCalloutDirection.RIGHT;
  } else if (spaceLeft >= natW) {
    direction = ExcerptCalloutDirection.LEFT;
  } else if (spaceRight >= minSide && spaceRight >= spaceLeft) {
    direction = ExcerptCalloutDirection.RIGHT;
  } else if (spaceLeft >= minSide) {
    direction = ExcerptCalloutDirection.LEFT;
  } else {
    direction = ExcerptCalloutDirection.BELOW;
  }

  let left: number;
  let right: number;
  let maxWidth: number;
  let width: number;
  if (direction === ExcerptCalloutDirection.RIGHT) {
    maxWidth = spaceRight;
    width = Math.min(natW, maxWidth);
    left = anchorX + ELBOW_GAP_PX;
    right = left + width;
  } else if (direction === ExcerptCalloutDirection.LEFT) {
    maxWidth = spaceLeft;
    width = Math.min(natW, maxWidth);
    right = anchorX - ELBOW_GAP_PX;
    left = right - width;
  } else {
    maxWidth = maxFullW;
    width = Math.min(natW, maxWidth);
    const maxLeft = Math.max(EDGE_PAD_PX, canvasWidthPx - EDGE_PAD_PX - width);
    left = clampNumber(anchorX - width / 2, EDGE_PAD_PX, maxLeft);
    right = left + width;
  }

  const measuredHeight =
    width < natW && item.measureHeightAtWidth
      ? item.measureHeightAtWidth(maxWidth)
      : item.constrainedHeightPx;
  const height = Math.max(DEFAULT_CHIP_HEIGHT_PX, Math.ceil(measuredHeight));

  return {
    item,
    anchorX,
    direction,
    left,
    right,
    maxWidth,
    height,
    spanLeft: Math.min(anchorX, left) - STEM_CLEARANCE_PX,
    spanRight: Math.max(anchorX, right) + STEM_CLEARANCE_PX,
  };
}

function assignDirectLanes(items: readonly PreparedDirectItem[]): number[] {
  const count = items.length;
  const laneOf = new Array<number>(count).fill(-1);
  const laneIntervals: HorizontalSpan[][] = [];
  let placedCount = 0;

  while (placedCount < count) {
    const nextIdx = pickNextDirectItemIndex(items, laneOf);
    const entry = items[nextIdx];

    let minLane = 0;
    for (let j = 0; j < count; j++) {
      if (laneOf[j] >= 0 && stemCrossesSpan(items[j].anchorX, entry)) {
        minLane = Math.max(minLane, laneOf[j] + 1);
      }
    }

    let chosenLane = minLane;
    while (
      chosenLane < laneIntervals.length &&
      hasHorizontalOverlap(laneIntervals[chosenLane], entry)
    ) {
      chosenLane++;
    }
    while (laneIntervals.length <= chosenLane) {
      laneIntervals.push([]);
    }
    laneIntervals[chosenLane].push({
      left: entry.spanLeft,
      right: entry.spanRight,
    });
    laneOf[nextIdx] = chosenLane;
    placedCount++;
  }

  return laneOf;
}

function pickNextDirectItemIndex(
  items: readonly PreparedDirectItem[],
  laneOf: readonly number[],
): number {
  let bestFallbackIdx = -1;
  let bestBlockerCount = Number.POSITIVE_INFINITY;

  for (let i = 0; i < items.length; i++) {
    if (laneOf[i] >= 0) {
      continue;
    }
    let blockers = 0;
    for (let j = 0; j < items.length; j++) {
      if (
        i !== j &&
        laneOf[j] < 0 &&
        stemCrossesSpan(items[j].anchorX, items[i])
      ) {
        blockers++;
      }
    }
    if (blockers === 0) {
      return i;
    }
    if (blockers < bestBlockerCount) {
      bestBlockerCount = blockers;
      bestFallbackIdx = i;
    }
  }
  return bestFallbackIdx;
}

function stemCrossesSpan(stemX: number, target: PreparedDirectItem): boolean {
  return stemX >= target.spanLeft && stemX <= target.spanRight;
}

function hasHorizontalOverlap(
  intervals: readonly HorizontalSpan[],
  target: PreparedDirectItem,
): boolean {
  for (const iv of intervals) {
    if (target.spanLeft < iv.right && iv.left < target.spanRight) {
      return true;
    }
  }
  return false;
}

function computeLaneTops(
  items: readonly PreparedDirectItem[],
  laneOf: readonly number[],
): ComputedLaneTops {
  const laneHeights: number[] = [];
  for (let i = 0; i < items.length; i++) {
    const lane = laneOf[i];
    laneHeights[lane] = Math.max(laneHeights[lane] ?? 0, items[i].height);
  }
  const tops: number[] = [];
  let cursorY = TOP_PAD_PX;
  for (const h of laneHeights) {
    tops.push(cursorY);
    cursorY += h + LANE_GAP_PX;
  }
  return { tops, nextCursorY: cursorY };
}

function buildConnectorSegment(
  entry: PreparedDirectItem,
  chipTopPx: number,
  haloColor: string,
): CalloutConnectorSegment {
  const ax = roundTenth(entry.anchorX);
  const stemTopY = roundTenth(entry.item.stemTopYPx);
  const haloTopY = roundTenth(
    Math.max(HALO_MIN_TOP_Y_PX, entry.item.stemTopYPx),
  );
  const midY = roundTenth(chipTopPx + entry.height / 2);

  return {
    id: entry.item.id,
    colorMain: entry.item.colorMain,
    haloColor,
    stemPath: buildRoutedPath(entry, ax, stemTopY, chipTopPx, midY),
    haloPath: buildRoutedPath(entry, ax, haloTopY, chipTopPx, midY),
    anchorDotXPx: ax,
    anchorDotYPx: stemTopY,
  };
}

function buildRoutedPath(
  entry: PreparedDirectItem,
  ax: number,
  startY: number,
  chipTopPx: number,
  midY: number,
): string {
  if (entry.direction === ExcerptCalloutDirection.BELOW) {
    const topY = roundTenth(chipTopPx);
    const minEntry = entry.left + 2;
    const maxEntry = Math.max(minEntry, entry.right - 2);
    const entryX = roundTenth(clampNumber(ax, minEntry, maxEntry));
    if (Math.abs(entryX - ax) <= 0.5) {
      return `M ${ax} ${startY} V ${topY}`;
    }
    const jogY = roundTenth(startY + Math.max(0, topY - startY) / 2);
    return `M ${ax} ${startY} V ${jogY} H ${entryX} V ${topY}`;
  }

  const targetX = roundTenth(
    entry.direction === ExcerptCalloutDirection.RIGHT
      ? entry.left
      : entry.right,
  );
  const dx = Math.abs(targetX - ax);
  const dy = Math.max(0, midY - startY);
  const radius = Math.min(CORNER_RADIUS_PX, dx, dy);
  if (radius <= 0) {
    return `M ${ax} ${startY} V ${midY} H ${targetX}`;
  }
  const bendEndX = roundTenth(
    entry.direction === ExcerptCalloutDirection.RIGHT
      ? ax + radius
      : ax - radius,
  );
  const bendStartY = roundTenth(midY - radius);
  return `M ${ax} ${startY} V ${bendStartY} Q ${ax} ${midY} ${bendEndX} ${midY} H ${targetX}`;
}

function placeFallbackItems(
  fallbackItems: readonly CalloutLayoutInputItem[],
  canvasWidthPx: number,
  startCursorY: number,
  chips: PlacedCalloutChip[],
  chipsById: Map<string, PlacedCalloutChip>,
  fallbackBadgesById: Map<string, string>,
): number {
  if (fallbackItems.length === 0) {
    return Math.max(TOP_PAD_PX, startCursorY - LANE_GAP_PX) + BOTTOM_PAD_PX;
  }

  const maxRowW = Math.max(MIN_CHIP_WIDTH_PX, canvasWidthPx - EDGE_PAD_PX * 2);
  let cursorY = startCursorY;
  let rowX = EDGE_PAD_PX;
  let rowHeight = 0;

  for (let i = 0; i < fallbackItems.length; i++) {
    const item = fallbackItems[i];
    const badge = formatCalloutFallbackBadge(i);
    fallbackBadgesById.set(item.id, badge);

    const natW = Math.max(MIN_CHIP_WIDTH_PX, Math.ceil(item.naturalWidthPx));
    const width = Math.min(natW, maxRowW);
    const measuredHeight =
      width < natW && item.measureHeightAtWidth
        ? item.measureHeightAtWidth(maxRowW)
        : item.constrainedHeightPx;
    const height = Math.max(DEFAULT_CHIP_HEIGHT_PX, Math.ceil(measuredHeight));

    if (rowX > EDGE_PAD_PX && rowX + width > canvasWidthPx - EDGE_PAD_PX) {
      cursorY += rowHeight + FALLBACK_ROW_GAP_PX;
      rowX = EDGE_PAD_PX;
      rowHeight = 0;
    }

    const chip: PlacedCalloutChip = {
      id: item.id,
      leftPx: roundTenth(rowX),
      topPx: roundTenth(cursorY),
      maxWidthPx: roundTenth(maxRowW),
      heightPx: height,
      isFallback: true,
      fallbackBadge: badge,
    };
    chips.push(chip);
    chipsById.set(chip.id, chip);

    rowX += width + FALLBACK_CHIP_GAP_PX;
    rowHeight = Math.max(rowHeight, height);
  }

  return cursorY + rowHeight + BOTTOM_PAD_PX;
}

function roundTenth(value: number): number {
  return Math.round(value * 10) / 10;
}
