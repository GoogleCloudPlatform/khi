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

  // Flips the single primary pill to the left when placing it on the right would exceed the viewport edge.
  it('flips primary pill left near the right viewport edge', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 920,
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

  // Flips primary left when positive separation is 164px (just under the 165px threshold).
  it('flips primary pill left at 164px positive separation', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 200,
      secondaryOffsetPx: 364,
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

  // Flips primary right near the left viewport edge when tight-left placement would clip, and nudges secondary right to prevent overlap.
  it('prevents pill collision near the left viewport edge by shifting secondary to the right of primary', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 40,
      secondaryOffsetPx: 120,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: 8,
      secondaryLabelOffsetPx: 36,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: false,
      bridge: {
        leftPx: 40,
        widthPx: 80,
        direction: 1,
        showArrowHead: true,
        showDeltaChip: true,
        deltaChipCenterPx: 40,
      },
    });
  });

  // Resolves right-edge collision by clamping secondary to the left of primary when no space remains on the right.
  it('shifts secondary left of primary when both cursors are tightly packed at the right edge', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 920,
      secondaryOffsetPx: 940,
      viewportWidthPx: 1000,
    });

    expect(layout).toEqual({
      primaryLabelOffsetPx: -110,
      secondaryLabelOffsetPx: -324,
      secondaryLabelTopPx: 5,
      showInlineDeltaInSecondaryLabel: true,
      bridge: {
        leftPx: 920,
        widthPx: 20,
        direction: 1,
        showArrowHead: true,
        showDeltaChip: false,
        deltaChipCenterPx: 10,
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

  // Stacks the secondary pill below the primary pill on an ultra-narrow viewport where both pills cannot fit side-by-side.
  it('stacks secondary pill vertically when viewport is too narrow for side-by-side pills', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 100,
      secondaryOffsetPx: 180,
      viewportWidthPx: 220,
    });

    expect(layout.secondaryLabelTopPx).toBe(25);
  });

  // Clips the bridge to the visible viewport when primary is off-screen left while keeping the arrowhead and centered delta chip visible.
  it('clips bridge to viewport when primary is off-screen left and secondary is visible', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: -500,
      secondaryOffsetPx: 180,
      viewportWidthPx: 1000,
    });

    expect(layout.bridge).toEqual({
      leftPx: 0,
      widthPx: 180,
      direction: 1,
      showArrowHead: true,
      showDeltaChip: true,
      deltaChipCenterPx: 90,
    });
    expect(layout.showInlineDeltaInSecondaryLabel).toBeFalse();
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

  // Keeps unclipped right placement for both pills when viewportWidthPx is zero and separation is wide.
  it('uses unclipped right-side offsets when viewportWidthPx is zero and gap is wide', () => {
    const layout = calculateCursorOverlayLayout({
      primaryOffsetPx: 100,
      secondaryOffsetPx: 400,
      viewportWidthPx: 0,
    });

    expect(layout.primaryLabelOffsetPx).toBe(8);
    expect(layout.secondaryLabelOffsetPx).toBe(8);
    expect(layout.bridge).toBeNull();
  });
});
