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

const PRIMARY_PILL_WIDTH_PX = 102;
const SECONDARY_PILL_COMPACT_WIDTH_PX = 136;
const SECONDARY_PILL_WITH_DELTA_WIDTH_PX = 188;
const PILL_EDGE_PADDING_PX = 6;
const PILL_LINE_GAP_PX = 8;
const PILL_COLLISION_GAP_PX = 6;
const BRIDGE_DELTA_MIN_SPAN_PX = 72;
const TIGHT_GAP_THRESHOLD_PX = 165;
const PRIMARY_LABEL_TOP_PX = 5;
const SECONDARY_LABEL_STACKED_TOP_PX = 25;

/**
 * Input coordinates for laying out the selected-log playhead, secondary log-time cursor, and delta bridge.
 */
interface CursorOverlayLayoutInput {
  /** Primary cursor X position relative to the visible chart viewport left edge in CSS pixels. */
  readonly primaryOffsetPx: number;
  /** Secondary cursor X position relative to the visible chart viewport left edge, or null when inactive. */
  readonly secondaryOffsetPx: number | null;
  /** Visible width of the chart viewport in CSS pixels. */
  readonly viewportWidthPx: number;
}

/**
 * Viewport-clipped geometry for the horizontal bridge linking primary changedTime and secondary log.timestamp.
 */
interface CursorDeltaBridgeLayout {
  /** Left edge of the clipped bridge in viewport-relative CSS pixels. */
  readonly leftPx: number;
  /** Width of the clipped bridge in CSS pixels. */
  readonly widthPx: number;
  /** Direction from primary toward secondary (+1 right, -1 left). */
  readonly direction: 1 | -1;
  /** Whether the arrowhead at secondaryOffsetPx lies inside the visible chart viewport. */
  readonly showArrowHead: boolean;
  /** Whether the visible bridge span is wide enough to host the centered delta chip. */
  readonly showDeltaChip: boolean;
  /** Horizontal center of the delta chip relative to leftPx. */
  readonly deltaChipCenterPx: number;
}

/**
 * Computed collision-free header label offsets and delta bridge geometry for timeline cursors.
 */
export interface CursorOverlayLayout {
  /** Horizontal offset of the primary label pill relative to primaryOffsetPx. */
  readonly primaryLabelOffsetPx: number;
  /** Horizontal offset of the secondary label pill relative to secondaryOffsetPx, or 0 when inactive. */
  readonly secondaryLabelOffsetPx: number;
  /** Top offset of the secondary label pill inside the 60px ruler header. */
  readonly secondaryLabelTopPx: number;
  /** Whether the secondary pill displays the inline delta badge instead of the bridge chip. */
  readonly showInlineDeltaInSecondaryLabel: boolean;
  /** Clipped horizontal bridge across the ruler bottom rail, or null when inactive or off-screen. */
  readonly bridge: CursorDeltaBridgeLayout | null;
}

function clampLeftPx(
  leftPx: number,
  pillWidthPx: number,
  viewportWidthPx: number,
): number {
  const maxLeftPx = Math.max(
    PILL_EDGE_PADDING_PX,
    viewportWidthPx - PILL_EDGE_PADDING_PX - pillWidthPx,
  );
  return Math.min(maxLeftPx, Math.max(PILL_EDGE_PADDING_PX, leftPx));
}

function placePillLeftPx(
  anchorPx: number,
  pillWidthPx: number,
  viewportWidthPx: number,
  preferredSide: 'left' | 'right',
): number {
  const rightPos = anchorPx + PILL_LINE_GAP_PX;
  const leftPos = anchorPx - PILL_LINE_GAP_PX - pillWidthPx;
  if (viewportWidthPx <= 0) {
    return preferredSide === 'right' ? rightPos : leftPos;
  }
  if (preferredSide === 'right') {
    if (rightPos + pillWidthPx <= viewportWidthPx - PILL_EDGE_PADDING_PX) {
      return clampLeftPx(rightPos, pillWidthPx, viewportWidthPx);
    }
    return clampLeftPx(leftPos, pillWidthPx, viewportWidthPx);
  }
  if (leftPos >= PILL_EDGE_PADDING_PX) {
    return clampLeftPx(leftPos, pillWidthPx, viewportWidthPx);
  }
  return clampLeftPx(rightPos, pillWidthPx, viewportWidthPx);
}

/**
 * Computes collision-free ruler label offsets and viewport-clipped bridge geometry for primary and secondary timeline cursors.
 */
export function calculateCursorOverlayLayout(
  input: CursorOverlayLayoutInput,
): CursorOverlayLayout {
  const { primaryOffsetPx, secondaryOffsetPx, viewportWidthPx } = input;

  if (secondaryOffsetPx === null) {
    const primaryLeftPx = placePillLeftPx(
      primaryOffsetPx,
      PRIMARY_PILL_WIDTH_PX,
      viewportWidthPx,
      'right',
    );
    return {
      primaryLabelOffsetPx: primaryLeftPx - primaryOffsetPx,
      secondaryLabelOffsetPx: 0,
      secondaryLabelTopPx: PRIMARY_LABEL_TOP_PX,
      showInlineDeltaInSecondaryLabel: false,
      bridge: null,
    };
  }

  const direction: 1 | -1 = secondaryOffsetPx >= primaryOffsetPx ? 1 : -1;
  const absGapPx = Math.abs(secondaryOffsetPx - primaryOffsetPx);
  const isTight = absGapPx < TIGHT_GAP_THRESHOLD_PX;

  let bridge: CursorDeltaBridgeLayout | null = null;
  if (viewportWidthPx > 0) {
    const rawLeftPx = Math.min(primaryOffsetPx, secondaryOffsetPx);
    const rawRightPx = Math.max(primaryOffsetPx, secondaryOffsetPx);
    const clippedLeftPx = Math.max(0, rawLeftPx);
    const clippedRightPx = Math.min(viewportWidthPx, rawRightPx);
    const widthPx = clippedRightPx - clippedLeftPx;
    if (widthPx > 0) {
      bridge = {
        leftPx: clippedLeftPx,
        widthPx,
        direction,
        showArrowHead:
          secondaryOffsetPx >= 0 && secondaryOffsetPx <= viewportWidthPx,
        showDeltaChip: widthPx >= BRIDGE_DELTA_MIN_SPAN_PX,
        deltaChipCenterPx: widthPx / 2,
      };
    }
  }

  const showInlineDeltaInSecondaryLabel = !(bridge?.showDeltaChip ?? false);
  const secondaryPillWidthPx = showInlineDeltaInSecondaryLabel
    ? SECONDARY_PILL_WITH_DELTA_WIDTH_PX
    : SECONDARY_PILL_COMPACT_WIDTH_PX;

  const primaryPreferredSide: 'left' | 'right' =
    isTight && direction === 1 ? 'left' : 'right';
  const primaryLeftPx = placePillLeftPx(
    primaryOffsetPx,
    PRIMARY_PILL_WIDTH_PX,
    viewportWidthPx,
    primaryPreferredSide,
  );

  const secondaryPreferredSide: 'left' | 'right' =
    isTight && direction === -1 ? 'left' : 'right';
  let secondaryLeftPx = placePillLeftPx(
    secondaryOffsetPx,
    secondaryPillWidthPx,
    viewportWidthPx,
    secondaryPreferredSide,
  );
  let secondaryLabelTopPx = PRIMARY_LABEL_TOP_PX;

  const overlapsPrimary =
    secondaryLeftPx <
      primaryLeftPx + PRIMARY_PILL_WIDTH_PX + PILL_COLLISION_GAP_PX &&
    secondaryLeftPx + secondaryPillWidthPx + PILL_COLLISION_GAP_PX >
      primaryLeftPx;

  if (overlapsPrimary) {
    const rightCandidate =
      primaryLeftPx + PRIMARY_PILL_WIDTH_PX + PILL_COLLISION_GAP_PX;
    const leftCandidate =
      primaryLeftPx - PILL_COLLISION_GAP_PX - secondaryPillWidthPx;
    if (
      viewportWidthPx <= 0 ||
      rightCandidate + secondaryPillWidthPx <=
        viewportWidthPx - PILL_EDGE_PADDING_PX
    ) {
      secondaryLeftPx = rightCandidate;
    } else if (leftCandidate >= PILL_EDGE_PADDING_PX) {
      secondaryLeftPx = leftCandidate;
    } else {
      secondaryLabelTopPx = SECONDARY_LABEL_STACKED_TOP_PX;
    }
  }

  return {
    primaryLabelOffsetPx: primaryLeftPx - primaryOffsetPx,
    secondaryLabelOffsetPx: secondaryLeftPx - secondaryOffsetPx,
    secondaryLabelTopPx,
    showInlineDeltaInSecondaryLabel,
    bridge,
  };
}
