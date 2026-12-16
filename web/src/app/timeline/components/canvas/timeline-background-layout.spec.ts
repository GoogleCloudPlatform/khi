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

import { Timeline } from 'src/app/store/domain/timeline';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import {
  HDRColor4 as DomainHDRColor4,
  TimelineType,
} from 'src/app/store/domain/style';
import { StyleStoreLike } from 'src/app/store/domain/style-store';
import {
  generateDefaultChartStyle,
  generateDefaultRulerStyle,
  TimelineChartStyle,
  TimelineRulerStyle,
} from 'src/app/timeline/components/style-model';
import { TimelineChartViewModel } from '../timeline-chart.viewmodel';
import {
  TickImportance,
  TimelineRulerViewModel,
} from '../timeline-ruler.viewmodel';
import { TimelineHighlight, TimelineHighlightType } from '../interaction-model';
import { HDRColor4 } from './convertutil';
import {
  BackgroundRect,
  BackgroundRowLayout,
  buildBackgroundRowLayouts,
  buildDepthCueRects,
  buildHighlightFrameRects,
  buildOutsideLogPeriodRects,
  buildRowBackgroundRects,
  buildRulerRects,
  buildSeparatorRects,
  buildTimelineBackgroundRects,
  TimelineBackgroundLayoutParams,
} from './timeline-background-layout';

const BLACK: DomainHDRColor4 = { r: 0, g: 0, b: 0, a: 1 };

// Display-P3 encoding of the sRGB Material Green 600 (rgb(67, 160, 71)) used by the subtree highlight colors.
const SUBTREE_GREEN_P3 = [0.36329, 0.61945, 0.32047] as const;

function fakeTimelineType(
  id: number,
  height: number,
  backgroundColor: DomainHDRColor4 = BLACK,
): TimelineType {
  return {
    id,
    label: `type-${id}`,
    description: '',
    icon: '',
    backgroundColor,
    foregroundColor: BLACK,
    typeChipBackgroundColor: BLACK,
    typeChipForegroundColor: BLACK,
    visible: true,
    sortPriority: 0,
    height,
  };
}

function fakeTimeline(
  id: number,
  layer: number,
  type: TimelineType = fakeTimelineType(1, 1),
): ReadonlyDomainElement<Timeline> {
  return { id, layer, type } as unknown as ReadonlyDomainElement<Timeline>;
}

function fakeStyleStore(overrides: TimelineType[] = []): StyleStoreLike {
  const byId = new Map(overrides.map((t) => [t.id, t]));
  return {
    severities: [],
    logTypes: [],
    verbs: [],
    revisionStates: [],
    timelineTypes: overrides,
    getSeverity: () => {
      throw new Error();
    },
    getLogType: () => {
      throw new Error();
    },
    getVerb: () => {
      throw new Error();
    },
    getRevisionState: () => {
      throw new Error();
    },
    getTimelineType: (id: number) => byId.get(id) as TimelineType,
    getIconAtlas: () => undefined,
  };
}

function fakeChartViewModel(
  timelines: ReadonlyDomainElement<Timeline>[],
  styleStore: StyleStoreLike = fakeStyleStore(),
): TimelineChartViewModel {
  return {
    inspectionDataUniqueID: 'test',
    timelinesInDrawArea: timelines,
    logBeginTime: 1000n,
    logEndTime: 2000n,
    styleStore,
  };
}

function fakeRow(
  top: number,
  height: number,
  layer: number,
  highlight = TimelineHighlightType.None,
  inSelectedSubtree = false,
): BackgroundRowLayout {
  return {
    top,
    height,
    bottom: top + height,
    layer,
    backgroundColor: [0, 0, 0, 1],
    highlight,
    inSelectedSubtree,
  };
}

const CHART_STYLE: TimelineChartStyle = {
  ...generateDefaultChartStyle(),
  timelineTintColorByHighlightType: {
    [TimelineHighlightType.None]: [0, 0, 0, 0],
    [TimelineHighlightType.Selected]: [1, 1, 1, 1],
    [TimelineHighlightType.Hovered]: [1, 1, 1, 1],
    [TimelineHighlightType.ChildrenOfSelected]: [1, 1, 1, 1],
  },
  horizontalLineColor: [0.2, 0.2, 0.2, 1],
  outsideOfLogPeriodColor: [0, 0, 0, 0.5],
};

const RULER_STYLE: TimelineRulerStyle = {
  ...generateDefaultRulerStyle(fakeStyleStore()),
  rulerColor: [0.5, 0.5, 0.5, 1],
};

const RULER_VIEW_MODEL: TimelineRulerViewModel = {
  tickTimeNs: 100n,
  histogramBucketTimeNs: 100n,
  histogramBeginTimeNs: 0n,
  histogramBuckets: [],
  ticks: [
    { leftEdgeTimeImportance: TickImportance.High },
    { leftEdgeTimeImportance: TickImportance.Low },
    { leftEdgeTimeImportance: TickImportance.Middle },
  ],
  timeLabels: [],
};

function layoutParams(
  overrides: Partial<TimelineBackgroundLayoutParams> = {},
): TimelineBackgroundLayoutParams {
  return {
    width: 200,
    height: 100,
    leftEdgeTime: 1000n,
    pixelsPerNs: 0.1,
    chartViewModel: fakeChartViewModel([]),
    chartStyle: CHART_STYLE,
    rulerViewModel: RULER_VIEW_MODEL,
    rulerStyle: RULER_STYLE,
    timelineHighlights: {},
    ...overrides,
  };
}

function expectColorCloseTo(actual: HDRColor4, expected: readonly number[]) {
  expect(actual.length).toBe(4);
  actual.forEach((value, i) => expect(value).toBeCloseTo(expected[i], 4));
}

function geometry(rect: BackgroundRect): number[] {
  return [rect.x, rect.y, rect.width, rect.height];
}

function roundTo6(value: number): number {
  return Math.round(value * 1e6) / 1e6;
}

describe('timeline-background-layout', () => {
  describe('buildBackgroundRowLayouts', () => {
    // Accumulates row tops from timeline type heights, preferring the style store's timeline type over the timeline's own.
    it('places rows using the style store timeline type height', () => {
      const viewModel = fakeChartViewModel(
        [
          fakeTimeline(1, 0, fakeTimelineType(1, 1)),
          fakeTimeline(2, 1, fakeTimelineType(2, 1)),
          fakeTimeline(3, 1, fakeTimelineType(1, 1)),
        ],
        fakeStyleStore([fakeTimelineType(1, 2)]),
      );

      const rows = buildBackgroundRowLayouts(viewModel, {});

      expect(rows.map((r) => [r.top, r.height, r.bottom, r.layer])).toEqual([
        [0, 50, 50, 0],
        [50, 25, 75, 1],
        [75, 50, 125, 1],
      ]);
    });

    // Reports None for rows without a highlight entry and marks only the selected row as part of the subtree.
    it('defaults rows without a highlight entry to None', () => {
      const viewModel = fakeChartViewModel([
        fakeTimeline(1, 0),
        fakeTimeline(2, 0),
      ]);

      const rows = buildBackgroundRowLayouts(viewModel, {
        2: TimelineHighlightType.Selected,
      });

      expect(rows.map((r) => [r.highlight, r.inSelectedSubtree])).toEqual([
        [TimelineHighlightType.None, false],
        [TimelineHighlightType.Selected, true],
      ]);
    });

    // Re-attaches a hovered descendant to the selected subtree so the subtree stays continuous around it.
    it('keeps a hovered descendant inside the selected subtree', () => {
      const viewModel = fakeChartViewModel([
        fakeTimeline(1, 1),
        fakeTimeline(2, 2),
        fakeTimeline(3, 2),
        fakeTimeline(4, 2),
        fakeTimeline(5, 1),
      ]);
      const highlights: TimelineHighlight = {
        1: TimelineHighlightType.Selected,
        2: TimelineHighlightType.ChildrenOfSelected,
        3: TimelineHighlightType.Hovered,
        4: TimelineHighlightType.ChildrenOfSelected,
      };

      const rows = buildBackgroundRowLayouts(viewModel, highlights);

      expect(rows.map((r) => r.inSelectedSubtree)).toEqual([
        true,
        true,
        true,
        true,
        false,
      ]);
    });

    // Treats a hovered row after the last visible descendant as a trailing descendant when its parent is off screen.
    it('keeps a trailing hovered descendant inside the subtree without a visible parent', () => {
      const viewModel = fakeChartViewModel([
        fakeTimeline(1, 2),
        fakeTimeline(2, 2),
        fakeTimeline(3, 0),
      ]);
      const highlights: TimelineHighlight = {
        1: TimelineHighlightType.ChildrenOfSelected,
        2: TimelineHighlightType.Hovered,
      };

      const rows = buildBackgroundRowLayouts(viewModel, highlights);

      expect(rows.map((r) => r.inSelectedSubtree)).toEqual([true, true, false]);
    });

    // Leaves a hovered row outside the subtree when no ChildrenOfSelected row is visible.
    it('does not attach a hovered row when no children of the selection are visible', () => {
      const viewModel = fakeChartViewModel([
        fakeTimeline(1, 0),
        fakeTimeline(2, 1),
      ]);
      const highlights: TimelineHighlight = {
        1: TimelineHighlightType.Selected,
        2: TimelineHighlightType.Hovered,
      };

      const rows = buildBackgroundRowLayouts(viewModel, highlights);

      expect(rows.map((r) => r.inSelectedSubtree)).toEqual([true, false]);
    });

    // Attaches a hovered descendant that follows a deeper row and precedes an unrelated row, relying only on the
    // visible selected ancestor.
    it('keeps a hovered descendant inside the subtree of a visible selected ancestor', () => {
      const viewModel = fakeChartViewModel([
        fakeTimeline(1, 1),
        fakeTimeline(2, 2),
        fakeTimeline(3, 3),
        fakeTimeline(4, 2),
        fakeTimeline(5, 1),
      ]);
      const highlights: TimelineHighlight = {
        1: TimelineHighlightType.Selected,
        2: TimelineHighlightType.ChildrenOfSelected,
        3: TimelineHighlightType.ChildrenOfSelected,
        4: TimelineHighlightType.Hovered,
      };

      const rows = buildBackgroundRowLayouts(viewModel, highlights);

      expect(rows.map((r) => r.inSelectedSubtree)).toEqual([
        true,
        true,
        true,
        true,
        false,
      ]);
    });

    // Stops treating rows as descendants once a row at the selected row's own depth ends the selected subtree.
    it('does not attach a hovered row under a sibling of the selected row', () => {
      const viewModel = fakeChartViewModel([
        fakeTimeline(1, 1),
        fakeTimeline(2, 2),
        fakeTimeline(3, 1),
        fakeTimeline(4, 2),
        fakeTimeline(5, 1),
      ]);
      const highlights: TimelineHighlight = {
        1: TimelineHighlightType.Selected,
        2: TimelineHighlightType.ChildrenOfSelected,
        4: TimelineHighlightType.Hovered,
      };

      const rows = buildBackgroundRowLayouts(viewModel, highlights);

      expect(rows.map((r) => r.inSelectedSubtree)).toEqual([
        true,
        true,
        false,
        false,
        false,
      ]);
    });

    // Attaches a hovered row that sits between two subtree rows even when the selected row is off screen and the
    // hovered row is shallower than the row before it.
    it('keeps a hovered row between subtree rows inside the subtree without a visible parent', () => {
      const viewModel = fakeChartViewModel([
        fakeTimeline(1, 3),
        fakeTimeline(2, 2),
        fakeTimeline(3, 3),
        fakeTimeline(4, 0),
      ]);
      const highlights: TimelineHighlight = {
        1: TimelineHighlightType.ChildrenOfSelected,
        2: TimelineHighlightType.Hovered,
        3: TimelineHighlightType.ChildrenOfSelected,
      };

      const rows = buildBackgroundRowLayouts(viewModel, highlights);

      expect(rows.map((r) => r.inSelectedSubtree)).toEqual([
        true,
        true,
        true,
        false,
      ]);
    });

    // Leaves a shallower hovered row outside the subtree when only the row before it belongs to the subtree.
    it('does not attach a shallower hovered row that follows the last visible descendant', () => {
      const viewModel = fakeChartViewModel([
        fakeTimeline(1, 2),
        fakeTimeline(2, 1),
        fakeTimeline(3, 1),
      ]);
      const highlights: TimelineHighlight = {
        1: TimelineHighlightType.ChildrenOfSelected,
        2: TimelineHighlightType.Hovered,
      };

      const rows = buildBackgroundRowLayouts(viewModel, highlights);

      expect(rows.map((r) => r.inSelectedSubtree)).toEqual([
        true,
        false,
        false,
      ]);
    });

    // Leaves a hovered first row outside the subtree because no row precedes it.
    it('does not attach a hovered first row above the selected subtree', () => {
      const viewModel = fakeChartViewModel([
        fakeTimeline(1, 0),
        fakeTimeline(2, 0),
        fakeTimeline(3, 1),
      ]);
      const highlights: TimelineHighlight = {
        1: TimelineHighlightType.Hovered,
        2: TimelineHighlightType.Selected,
        3: TimelineHighlightType.ChildrenOfSelected,
      };

      const rows = buildBackgroundRowLayouts(viewModel, highlights);

      expect(rows.map((r) => r.inSelectedSubtree)).toEqual([false, true, true]);
    });

    // Attaches a hovered descendant that is the last visible row, where no following row exists.
    it('keeps a hovered last row inside the selected subtree', () => {
      const viewModel = fakeChartViewModel([
        fakeTimeline(1, 0),
        fakeTimeline(2, 1),
        fakeTimeline(3, 1),
      ]);
      const highlights: TimelineHighlight = {
        1: TimelineHighlightType.Selected,
        2: TimelineHighlightType.ChildrenOfSelected,
        3: TimelineHighlightType.Hovered,
      };

      const rows = buildBackgroundRowLayouts(viewModel, highlights);

      expect(rows.map((r) => r.inSelectedSubtree)).toEqual([true, true, true]);
    });
  });

  describe('buildRowBackgroundRects', () => {
    // Composites a translucent timeline type color over the opaque white base into one opaque rectangle.
    it('composites the timeline type color over white', () => {
      const rows = [
        { ...fakeRow(10, 25, 0), backgroundColor: [0.2, 0.4, 0.6, 0.5] },
      ] as BackgroundRowLayout[];

      const rects = buildRowBackgroundRects(rows, CHART_STYLE, 200);

      expect(rects.map(geometry)).toEqual([[0, 10, 200, 25]]);
      expectColorCloseTo(rects[0].topColor, [0.6, 0.7, 0.8, 1]);
      expect(rects[0].bottomColor).toEqual(rects[0].topColor);
    });

    // Blends the selected tint over the timeline type color using 52% of the tint's own alpha.
    it('applies the selected tint scaled by its alpha', () => {
      const style: TimelineChartStyle = {
        ...CHART_STYLE,
        timelineTintColorByHighlightType: {
          ...CHART_STYLE.timelineTintColorByHighlightType,
          [TimelineHighlightType.Selected]: [1, 0.5, 0, 0.5],
        },
      };
      const rows = [fakeRow(0, 25, 0, TimelineHighlightType.Selected, true)];

      const rects = buildRowBackgroundRects(rows, style, 200);

      expectColorCloseTo(rects[0].topColor, [0.26, 0.13, 0, 1]);
    });

    // Applies the 8% sRGB green subtree tint, converted to Display-P3, to non-selected rows in the subtree.
    // The expected color is 8% of the Display-P3 green (0.36329, 0.61945, 0.32047) over the opaque black row color.
    it('applies the subtree tint to children of the selection', () => {
      const rows = [
        fakeRow(0, 25, 1, TimelineHighlightType.ChildrenOfSelected, true),
      ];

      const rects = buildRowBackgroundRects(rows, CHART_STYLE, 200);

      expectColorCloseTo(rects[0].topColor, [0.02906, 0.04956, 0.02564, 1]);
    });

    // Blends the hovered tint, using 45% of the tint's own alpha, on top of the subtree tint for a hovered subtree row.
    // The expected color is the hovered tint at 22.5% opacity over the subtree-tinted row (0.02906, 0.04956, 0.02564).
    it('applies the hovered tint above the subtree tint', () => {
      const style: TimelineChartStyle = {
        ...CHART_STYLE,
        timelineTintColorByHighlightType: {
          ...CHART_STYLE.timelineTintColorByHighlightType,
          [TimelineHighlightType.Hovered]: [0, 0.5, 1, 0.5],
        },
      };
      const rows = [fakeRow(0, 25, 1, TimelineHighlightType.Hovered, true)];

      const rects = buildRowBackgroundRects(rows, style, 200);

      expectColorCloseTo(rects[0].topColor, [0.02252, 0.15091, 0.24487, 1]);
    });
  });

  describe('buildDepthCueRects', () => {
    // Adds a top-down shadow where nesting deepens and a bottom crease before nesting returns, and adds neither
    // between siblings at the same depth.
    it('adds entry shadows and exit creases only at depth changes', () => {
      const rows = [
        fakeRow(0, 25, 0),
        fakeRow(25, 25, 1),
        fakeRow(50, 25, 1),
        fakeRow(75, 5, 0),
      ];

      const rects = buildDepthCueRects(rows, 200);

      expect(rects.map(geometry)).toEqual([
        [0, 25, 200, 5],
        [0, 72, 200, 3],
      ]);
      expect(rects[0].topColor[3]).toBeCloseTo(0.16, 6);
      expect(rects[0].bottomColor[3]).toBe(0);
      expect(rects[1].topColor[3]).toBe(0);
      expect(rects[1].bottomColor[3]).toBeCloseTo(0.065, 6);
    });

    // Limits the cue height relative to short rows (40% for shadows, 25% for creases).
    it('scales cue heights for short rows', () => {
      const rows = [fakeRow(0, 25, 0), fakeRow(25, 4, 1), fakeRow(29, 25, 0)];

      const rects = buildDepthCueRects(rows, 200);

      expect(rects.map(geometry)).toEqual([
        [0, 25, 200, 1.6],
        [0, 28, 200, 1],
      ]);
    });
  });

  describe('buildOutsideLogPeriodRects', () => {
    // Dims the full canvas height before the log begins and after it ends.
    it('dims both sides outside the log period', () => {
      const params = layoutParams({ leftEdgeTime: 500n, pixelsPerNs: 0.1 });

      const rects = buildOutsideLogPeriodRects(params);

      expect(rects.map(geometry)).toEqual([
        [0, 0, 50, 100],
        [150, 0, 50, 100],
      ]);
      expect(rects[0].topColor).toEqual([0, 0, 0, 0.5]);
    });

    // Emits nothing when the log period covers the whole canvas.
    it('emits no rectangles when the log covers the canvas', () => {
      const params = layoutParams({ leftEdgeTime: 1000n, pixelsPerNs: 0.2 });

      const rects = buildOutsideLogPeriodRects(params);

      expect(rects).toEqual([]);
    });

    // Clamps the leading rectangle to the canvas when the log begins far beyond the right edge.
    it('dims exactly the canvas when the log begins beyond the right edge', () => {
      const params = layoutParams({
        leftEdgeTime: -1_000_000_000n,
        pixelsPerNs: 0.1,
      });

      const rects = buildOutsideLogPeriodRects(params);

      expect(rects.map(geometry)).toEqual([[0, 0, 200, 100]]);
    });

    // Clamps the trailing rectangle to the canvas when the log ended far before the left edge.
    it('dims exactly the canvas when the log ended before the left edge', () => {
      const params = layoutParams({
        leftEdgeTime: 1_000_000_000n,
        pixelsPerNs: 0.1,
      });

      const rects = buildOutsideLogPeriodRects(params);

      expect(rects.map(geometry)).toEqual([[0, 0, 200, 100]]);
    });
  });

  describe('buildRulerRects', () => {
    // Centers one full-height line per tick at i * tickWidth with a thickness chosen by tick importance.
    it('places grid lines at tick positions', () => {
      const rects = buildRulerRects(RULER_VIEW_MODEL, RULER_STYLE, 0.1, 100);

      expect(rects.map(geometry)).toEqual([
        [-0.5, 0, 1, 100],
        [9.875, 0, 0.25, 100],
        [19.75, 0, 0.5, 100],
      ]);
      expect(rects[0].topColor).toEqual([0.5, 0.5, 0.5, 1]);
    });
  });

  describe('buildSeparatorRects', () => {
    // Centers separators on row tops. Thickness and opacity grow with the depth drop when nesting returns, stay
    // quiet between nested siblings, and are capped for large drops.
    it('derives thickness and alpha from nesting changes', () => {
      const rows = [
        fakeRow(0, 25, 0),
        fakeRow(25, 25, 1),
        fakeRow(50, 25, 1),
        fakeRow(75, 25, 3),
        fakeRow(100, 25, 1),
        fakeRow(125, 25, 5),
        fakeRow(150, 25, 0),
      ];

      const rects = buildSeparatorRects(rows, CHART_STYLE, 200);

      expect(rects.map(geometry)).toEqual([
        [0, -0.5, 200, 1],
        [0, 24.5, 200, 1],
        [0, 49.75, 200, 0.5],
        [0, 74.5, 200, 1],
        [0, 99.25, 200, 1.5],
        [0, 124.5, 200, 1],
        [0, 149, 200, 2],
      ]);
      expect(rects.map((r) => roundTo6(r.topColor[3]))).toEqual([
        0.4, 0.34, 0.2, 0.34, 0.69, 0.34, 0.85,
      ]);
    });
  });

  describe('buildHighlightFrameRects', () => {
    // Draws 1 px hover borders, then 2 px rails and a parent divider around the contiguous selected subtree.
    it('draws hover borders and subtree rails', () => {
      const rows = [
        fakeRow(0, 25, 0, TimelineHighlightType.Hovered),
        fakeRow(25, 25, 0, TimelineHighlightType.Selected, true),
        fakeRow(50, 25, 1, TimelineHighlightType.ChildrenOfSelected, true),
        fakeRow(75, 25, 0),
      ];

      const rects = buildHighlightFrameRects(rows, 200);

      expect(rects.map(geometry)).toEqual([
        [0, 0, 200, 1],
        [0, 24, 200, 1],
        [0, 25, 200, 2],
        [0, 49, 200, 1],
        [0, 73, 200, 2],
      ]);
      expectColorCloseTo(rects[0].topColor, [...SUBTREE_GREEN_P3, 0.5]);
      expectColorCloseTo(rects[2].topColor, [...SUBTREE_GREEN_P3, 0.85]);
      expectColorCloseTo(rects[3].topColor, [...SUBTREE_GREEN_P3, 0.42]);
    });

    // Omits the top rail and divider when the subtree's selected parent is scrolled out of view.
    it('draws only the bottom rail when the selected row is not visible', () => {
      const rows = [
        fakeRow(0, 25, 1, TimelineHighlightType.ChildrenOfSelected, true),
        fakeRow(25, 25, 0),
      ];

      const rects = buildHighlightFrameRects(rows, 200);

      expect(rects.map(geometry)).toEqual([[0, 23, 200, 2]]);
    });

    // Closes the frame on the last row when the selected subtree continues past the end of the visible rows.
    it('draws the bottom rail on the last row when the subtree reaches the end of the rows', () => {
      const rows = [
        fakeRow(0, 25, 0),
        fakeRow(25, 25, 0, TimelineHighlightType.Selected, true),
        fakeRow(50, 25, 1, TimelineHighlightType.ChildrenOfSelected, true),
      ];

      const rects = buildHighlightFrameRects(rows, 200);

      expect(rects.map(geometry)).toEqual([
        [0, 25, 200, 2],
        [0, 49, 200, 1],
        [0, 73, 200, 2],
      ]);
    });
  });

  describe('buildTimelineBackgroundRects', () => {
    // Orders layers as row backgrounds, depth cues, dimming, rulers, separators, and frames.
    it('emits background layers in the Canvas2D paint order', () => {
      const params = layoutParams({
        leftEdgeTime: 500n,
        chartViewModel: fakeChartViewModel([
          fakeTimeline(1, 0),
          fakeTimeline(2, 1),
        ]),
        timelineHighlights: { 2: TimelineHighlightType.Hovered },
      });

      const rects = buildTimelineBackgroundRects(params);

      expect(rects.map(geometry)).toEqual([
        [0, 0, 200, 25],
        [0, 25, 200, 25],
        [0, 25, 200, 5],
        [0, 0, 50, 100],
        [150, 0, 50, 100],
        [-0.5, 0, 1, 100],
        [9.875, 0, 0.25, 100],
        [19.75, 0, 0.5, 100],
        [0, -0.5, 200, 1],
        [0, 24.5, 200, 1],
        [0, 25, 200, 1],
        [0, 49, 200, 1],
      ]);
    });
  });
});
