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

import { calculateCursorOverlayLayout } from './cursor-layout-calculator';

describe('calculateCursorOverlayLayout', () => {
  // Places the single primary pill to the right of the playhead with no bridge when secondary cursor is inactive.
  it('places primary pill to the right and omits bridge when secondary cursor is null', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 300,
      secondaryOffsetPx: null,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: 8,
      secondaryLabelOffsetPx: 0,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: false,
      bridge: null,
    });
  });

  // Flips the single primary pill to the left when right-side placement exceeds viewportWidthPx - 6 by 1px.
  it('flips primary pill left near the right viewport edge', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 885,
      secondaryOffsetPx: null,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: -110,
      secondaryLabelOffsetPx: 0,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: false,
      bridge: null,
    });
  });

  // Keeps the single primary pill to the right when right edge sits exactly on viewportWidthPx - 6.
  it('keeps primary pill on the right at the exact right-edge boundary', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 884,
      secondaryOffsetPx: null,
      viewportWidthPx: 1000,
    });

    expect(layout.primaryLabelOffsetPx).toBe(8);
  });

  // Clamps the single primary pill inside the viewport when the cursor sits left of the viewport origin.
  it('clamps primary pill into the left viewport edge when cursor offset is negative', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: -40,
      secondaryOffsetPx: null,
      viewportWidthPx: 1000,
    });

    expect(layout.primaryLabelOffsetPx).toBe(46);
  });

  // Clamps the single primary pill into the right viewport padding when the cursor sits past the right viewport edge.
  it('clamps primary pill into the right viewport edge when cursor offset exceeds viewportWidthPx', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 1200,
      secondaryOffsetPx: null,
      viewportWidthPx: 1000,
    });

    expect(layout.primaryLabelOffsetPx).toBe(-308);
  });

  // Uses unclipped offsets and omits the bridge before viewport width is measured (viewportWidthPx === 0).
  it('returns unclipped offsets and null bridge when viewportWidthPx is zero', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 100,
      secondaryOffsetPx: 200,
      viewportWidthPx: 0,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: -110,
      secondaryLabelOffsetPx: 8,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: true,
      bridge: null,
    });
  });

  // Places primary left and secondary right on opposing sides with a centered bridge delta chip for a tight-but-wide-enough positive gap (72px).
  it('separates primary and secondary pills and shows bridge delta chip at exact 72px positive gap', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 400,
      secondaryOffsetPx: 472,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: -110,
      secondaryLabelOffsetPx: 8,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: false,
      bridge: {
        leftPx: 400,
        widthPx: 72,
        direction: 1,
        showArrowHead: true,
        showDeltaChip: true,
        deltaChipCenterPx: 36,
      },
    });
  });

  // Falls back to the inline delta badge inside the secondary pill when visible bridge width is below 72px (71px).
  it('moves delta into the secondary pill when bridge width is below 72px', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 400,
      secondaryOffsetPx: 471,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: -110,
      secondaryLabelOffsetPx: 8,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: true,
      bridge: {
        leftPx: 400,
        widthPx: 71,
        direction: 1,
        showArrowHead: true,
        showDeltaChip: false,
        deltaChipCenterPx: 35.5,
      },
    });
  });

  // Places both pills on their default right sides once separation reaches the 165px tight-gap threshold.
  it('places primary pill on the right when separation reaches 165px', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 200,
      secondaryOffsetPx: 365,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: 8,
      secondaryLabelOffsetPx: 8,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: false,
      bridge: {
        leftPx: 200,
        widthPx: 165,
        direction: 1,
        showArrowHead: true,
        showDeltaChip: true,
        deltaChipCenterPx: 82.5,
      },
    });
  });

  // Omits the zero-width bridge and separates coincident cursors outward using positive direction.
  it('omits bridge and treats coincident cursors as positive direction', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 300,
      secondaryOffsetPx: 300,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: -110,
      secondaryLabelOffsetPx: 8,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: true,
      bridge: null,
    });
  });

  // Keeps the tight-left primary pill on the left when its left edge lands on the exact 6px viewport padding boundary.
  it('keeps tight-left primary pill on the left at the exact left-edge padding boundary', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 116,
      secondaryOffsetPx: 200,
      viewportWidthPx: 1000,
    });

    expect(layout.primaryLabelOffsetPx).toBe(-110);
    expect(layout.secondaryLabelOffsetPx).toBe(8);
  });

  // Points the bridge left and separates pills outward when secondary precedes primary within the tight-gap range.
  it('handles negative offset with left-pointing bridge and outward pill separation', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 540,
      secondaryOffsetPx: 430,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: 8,
      secondaryLabelOffsetPx: -144,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: false,
      bridge: {
        leftPx: 430,
        widthPx: 110,
        direction: -1,
        showArrowHead: true,
        showDeltaChip: true,
        deltaChipCenterPx: 55,
      },
    });
  });

  // Flips primary right near the left edge and nudges secondary right when the horizontal gap falls inside the 6px collision margin.
  it('prevents pill collision near the left viewport edge by shifting secondary to the right of primary', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 40,
      secondaryOffsetPx: 145,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: 8,
      secondaryLabelOffsetPx: 11,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: false,
      bridge: {
        leftPx: 40,
        widthPx: 105,
        direction: 1,
        showArrowHead: true,
        showDeltaChip: true,
        deltaChipCenterPx: 52.5,
      },
    });
  });

  // Leaves a flipped secondary pill to the left of primary when the spacing equals the exact 6px collision gap.
  it('keeps secondary pill left of primary at the exact 6px collision gap boundary', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 202,
      secondaryOffsetPx: 60,
      viewportWidthPx: 1000,
    });

    expect(layout.primaryLabelOffsetPx).toBe(8);
    expect(layout.secondaryLabelOffsetPx).toBe(8);
    expect(layout.secondaryLabelTopPx).toBe(5);
  });

  // Moves a flipped secondary pill right of primary when its right edge intrudes 1px into the 6px collision margin.
  it('resolves collision when secondary right edge enters the 6px gap left of primary', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 202,
      secondaryOffsetPx: 61,
      viewportWidthPx: 1000,
    });

    expect(layout.primaryLabelOffsetPx).toBe(8);
    expect(layout.secondaryLabelOffsetPx).toBe(257);
    expect(layout.secondaryLabelTopPx).toBe(5);
  });

  // Resolves right-edge collision by moving secondary left of primary when right-side placement exceeds viewportWidthPx - 6 by 1px.
  it('shifts secondary left of primary when both cursors are tightly packed at the right edge', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 809,
      secondaryOffsetPx: 850,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: -110,
      secondaryLabelOffsetPx: -345,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: true,
      bridge: {
        leftPx: 809,
        widthPx: 41,
        direction: 1,
        showArrowHead: true,
        showDeltaChip: false,
        deltaChipCenterPx: 20.5,
      },
    });
  });

  // Resolves right-edge collision by nudging secondary cleanly to the right of primary when exact edge room remains (matching 86%/+72px scenario).
  it('places secondary cleanly to the right of primary near the right edge when room allows', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 860,
      secondaryOffsetPx: 932,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: -110,
      secondaryLabelOffsetPx: -74,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: false,
      bridge: {
        leftPx: 860,
        widthPx: 72,
        direction: 1,
        showArrowHead: true,
        showDeltaChip: true,
        deltaChipCenterPx: 36,
      },
    });
  });

  // Places secondary to the left of primary without vertical stacking when left fallback lands on the exact 6px edge padding.
  it('places secondary left of primary at the exact left-edge fallback boundary', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 258,
      secondaryOffsetPx: 330,
      viewportWidthPx: 390,
    });

    expect(layout.primaryLabelOffsetPx).toBe(-110);
    expect(layout.secondaryLabelOffsetPx).toBe(-324);
    expect(layout.secondaryLabelTopPx).toBe(5);
  });

  // Stacks the secondary pill below the primary pill on an ultra-narrow viewport where both pills cannot fit side-by-side.
  it('stacks secondary pill vertically when viewport is too narrow for side-by-side pills', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 100,
      secondaryOffsetPx: 180,
      viewportWidthPx: 220,
    });

    expect(layout.secondaryLabelTopPx).toBe(25);
  });

  // Keeps the bridge arrowhead visible when secondary lies exactly on the left viewport boundary (0px).
  it('shows bridge arrowhead when secondary cursor sits at the left viewport boundary', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 200,
      secondaryOffsetPx: 0,
      viewportWidthPx: 1000,
    });

    expect(layout.bridge).toEqual({
      leftPx: 0,
      widthPx: 200,
      direction: -1,
      showArrowHead: true,
      showDeltaChip: true,
      deltaChipCenterPx: 100,
    });
  });

  // Keeps the bridge arrowhead visible when secondary lies exactly on the right viewport boundary (viewportWidthPx).
  it('shows bridge arrowhead when secondary cursor sits at the right viewport boundary', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 700,
      secondaryOffsetPx: 1000,
      viewportWidthPx: 1000,
    });

    expect(layout.bridge).toEqual({
      leftPx: 700,
      widthPx: 300,
      direction: 1,
      showArrowHead: true,
      showDeltaChip: true,
      deltaChipCenterPx: 150,
    });
  });

  // Hides the bridge arrowhead when secondary lies beyond the right viewport edge while preserving the clipped bridge rail.
  it('hides bridge arrowhead when secondary cursor lies off-screen right', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 700,
      secondaryOffsetPx: 1400,
      viewportWidthPx: 1000,
    });

    expect(layout.bridge).toEqual({
      leftPx: 700,
      widthPx: 300,
      direction: 1,
      showArrowHead: false,
      showDeltaChip: true,
      deltaChipCenterPx: 150,
    });
  });

  // Hides the bridge arrowhead when secondary lies before the left viewport edge in negative-offset mode.
  it('hides bridge arrowhead when secondary cursor lies off-screen left', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 200,
      secondaryOffsetPx: -50,
      viewportWidthPx: 1000,
    });

    expect(layout.bridge).toEqual({
      leftPx: 0,
      widthPx: 200,
      direction: -1,
      showArrowHead: false,
      showDeltaChip: true,
      deltaChipCenterPx: 100,
    });
  });

  // Omits the bridge entirely when both primary and secondary lie outside the visible viewport.
  it('omits bridge when both cursors are off-screen to the left', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: -400,
      secondaryOffsetPx: -100,
      viewportWidthPx: 1000,
    });

    expect(layout.bridge).toBeNull();
    expect(layout.showInlineDeltaInSecondaryLabel).toBeTrue();
  });

  // Resolves pill overlap to the right without viewport clamping when viewportWidthPx is zero and separation is wide.
  it('resolves right-side pill overlap without clamping when viewportWidthPx is zero', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 370,
      secondaryOffsetPx: 200,
      viewportWidthPx: 0,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: 8,
      secondaryLabelOffsetPx: 286,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: true,
      bridge: null,
    });
  });
});
