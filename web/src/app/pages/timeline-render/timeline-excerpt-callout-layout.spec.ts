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
  computeCalloutBandLayout,
  formatCalloutFallbackBadge,
  isUpperWrappedLine,
} from 'src/app/pages/timeline-render/timeline-excerpt-callout-layout';

describe('timeline-excerpt-callout-layout', () => {
  // Formats zero-based indices as spreadsheet-style base-26 labels without modulo-26 collisions.
  it('formats base-26 fallback badges across single, double, and triple letters', () => {
    const got = [0, 1, 25, 26, 27, 51, 52, 701, 702].map(
      formatCalloutFallbackBadge,
    );

    expect(got).toEqual(['a', 'b', 'z', 'aa', 'ab', 'az', 'ba', 'zz', 'aaa']);
  });

  // Detects when a span ends strictly above the bottom visual line using the 5.5px tolerance.
  it('classifies upper wrapped lines with the 5.5px threshold', () => {
    expect(isUpperWrappedLine(100, 100)).toBeFalse();
    expect(isUpperWrappedLine(95, 100)).toBeFalse();
    expect(isUpperWrappedLine(94.5, 100)).toBeFalse();
    expect(isUpperWrappedLine(94.4, 100)).toBeTrue();
  });

  // Returns an empty zero-height layout when given no items or a non-positive canvas width.
  it('returns an empty layout for empty inputs or non-positive width', () => {
    const empty = computeCalloutBandLayout({
      items: [],
      canvasWidthPx: 400,
      haloColor: '#fafafa',
    });
    const narrow = computeCalloutBandLayout({
      items: [
        {
          id: 'c1',
          anchorXPx: 20,
          stemTopYPx: -1,
          isUpperWrapped: false,
          naturalWidthPx: 80,
          constrainedHeightPx: 20,
          colorMain: '#d32f2f',
        },
      ],
      canvasWidthPx: 0,
      haloColor: '#fafafa',
    });

    expect(empty.heightPx).toBe(0);
    expect(empty.chips).toEqual([]);
    expect(empty.connectors).toEqual([]);
    expect(narrow.heightPx).toBe(0);
  });

  // Places the rightmost callout in the upper lane so a left callout extending right never crosses the right callout's stem.
  it('packs right-to-left callouts without stem-chip crossings', () => {
    const layout = computeCalloutBandLayout({
      canvasWidthPx: 400,
      haloColor: '#fafafa',
      items: [
        {
          id: 'c1',
          anchorXPx: 30,
          stemTopYPx: -1,
          isUpperWrapped: false,
          naturalWidthPx: 140,
          constrainedHeightPx: 20,
          colorMain: '#b45309',
        },
        {
          id: 'c2',
          anchorXPx: 110,
          stemTopYPx: -1,
          isUpperWrapped: false,
          naturalWidthPx: 100,
          constrainedHeightPx: 20,
          colorMain: '#d32f2f',
        },
      ],
    });

    const chip1 = layout.chipsById.get('c1')!;
    const chip2 = layout.chipsById.get('c2')!;
    expect(chip2.topPx).toBe(4);
    expect(chip1.topPx).toBe(28);
    expect(chip2.leftPx).toBe(118);
    expect(chip1.leftPx).toBe(38);
    expect(layout.connectors.length).toBe(2);
    expect(layout.heightPx).toBe(52);
  });

  // Flips a callout near the right edge to point left using a rounded elbow.
  it('flips elbow direction left when insufficient space remains on the right', () => {
    const layout = computeCalloutBandLayout({
      canvasWidthPx: 300,
      haloColor: '#fafafa',
      items: [
        {
          id: 'c1',
          anchorXPx: 260,
          stemTopYPx: -2,
          isUpperWrapped: false,
          naturalWidthPx: 120,
          constrainedHeightPx: 20,
          colorMain: '#1976d2',
        },
      ],
    });

    const chip = layout.chipsById.get('c1')!;
    const conn = layout.connectors[0];
    expect(chip.leftPx).toBe(132);
    expect(conn.stemPath).toBe('M 260 -2 V 10 Q 260 14 256 14 H 252');
    expect(conn.haloPath).toBe('M 260 0.5 V 10 Q 260 14 256 14 H 252');
    expect(conn.anchorDotXPx).toBe(260);
    expect(conn.anchorDotYPx).toBe(-2);
  });

  // Drops a straight vertical stem into a centered chip when neither side can fit the 130px minimum side width.
  it('uses straight below placement in a narrow card when centered', () => {
    const layout = computeCalloutBandLayout({
      canvasWidthPx: 200,
      haloColor: '#fafafa',
      items: [
        {
          id: 'c1',
          anchorXPx: 100,
          stemTopYPx: -1,
          isUpperWrapped: false,
          naturalWidthPx: 160,
          constrainedHeightPx: 20,
          colorMain: '#5e35b1',
        },
      ],
    });

    const chip = layout.chipsById.get('c1')!;
    const conn = layout.connectors[0];
    expect(chip.leftPx).toBe(20);
    expect(chip.topPx).toBe(4);
    expect(conn.stemPath).toBe('M 100 -1 V 4');
    expect(conn.haloPath).toBe('M 100 0.5 V 4');
  });

  // Places upper-wrapped spans as badged fallback chips after direct-stem lanes without emitting SVG stems for them.
  it('routes upper-wrapped spans to badged fallback chips below direct lanes', () => {
    const layout = computeCalloutBandLayout({
      canvasWidthPx: 320,
      haloColor: '#fafafa',
      items: [
        {
          id: 'c-upper-1',
          anchorXPx: 40,
          stemTopYPx: -18,
          isUpperWrapped: true,
          naturalWidthPx: 90,
          constrainedHeightPx: 20,
          colorMain: '#b45309',
        },
        {
          id: 'c-upper-2',
          anchorXPx: 180,
          stemTopYPx: -18,
          isUpperWrapped: true,
          naturalWidthPx: 90,
          constrainedHeightPx: 20,
          colorMain: '#00796b',
        },
        {
          id: 'c-direct',
          anchorXPx: 60,
          stemTopYPx: -1,
          isUpperWrapped: false,
          naturalWidthPx: 80,
          constrainedHeightPx: 20,
          colorMain: '#d32f2f',
        },
      ],
    });

    expect(layout.connectors.map((c) => c.id)).toEqual(['c-direct']);
    expect(layout.fallbackBadgesById.get('c-upper-1')).toBe('a');
    expect(layout.fallbackBadgesById.get('c-upper-2')).toBe('b');
    expect(layout.chipsById.get('c-direct')!.topPx).toBe(4);
    expect(layout.chipsById.get('c-upper-1')!.topPx).toBe(28);
    expect(layout.chipsById.get('c-upper-1')!.isFallback).toBeTrue();
    expect(layout.chipsById.get('c-upper-2')!.topPx).toBe(28);
    expect(layout.chipsById.get('c-upper-2')!.leftPx).toBe(98);
  });

  // Breaks a mutual stem-crossing cycle without looping forever and places both chips on distinct lanes.
  it('relaxes mutual dependency cycles into distinct lanes', () => {
    const layout = computeCalloutBandLayout({
      canvasWidthPx: 300,
      haloColor: '#fafafa',
      items: [
        {
          id: 'c-left',
          anchorXPx: 40,
          stemTopYPx: -1,
          isUpperWrapped: false,
          naturalWidthPx: 200,
          constrainedHeightPx: 20,
          colorMain: '#b45309',
        },
        {
          id: 'c-right',
          anchorXPx: 200,
          stemTopYPx: -1,
          isUpperWrapped: false,
          naturalWidthPx: 180,
          constrainedHeightPx: 20,
          colorMain: '#d32f2f',
        },
      ],
    });

    const leftChip = layout.chipsById.get('c-left')!;
    const rightChip = layout.chipsById.get('c-right')!;
    expect(leftChip.topPx).not.toBe(rightChip.topPx);
    expect(layout.connectors.length).toBe(2);
  });

  // Clamps halo start Y at 0.5 only when stemTopYPx is below 0.5, preserving larger positive values.
  it('clamps negative stemTopYPx halos to 0.5 while preserving positive stemTopYPx', () => {
    const layout = computeCalloutBandLayout({
      canvasWidthPx: 300,
      haloColor: '#f1f2f8',
      items: [
        {
          id: 'c1',
          anchorXPx: 30,
          stemTopYPx: 2,
          isUpperWrapped: false,
          naturalWidthPx: 80,
          constrainedHeightPx: 20,
          colorMain: '#3949ab',
        },
      ],
    });

    const conn = layout.connectors[0];
    expect(conn.stemPath).toMatch(/^M 30 2 /);
    expect(conn.haloPath).toMatch(/^M 30 2 /);
    expect(conn.haloColor).toBe('#f1f2f8');
  });
});
