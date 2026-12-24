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
  TimelineExcerptKind,
  TimelineExcerptLineKind,
  TimelineResolvedExcerptCard,
  TimelineSceneOverlay,
} from 'src/app/common/schema/timeline-render-types';
import {
  ExcerptDeckGridPreset,
  ExcerptDeckLayoutPlan,
  LEGEND_SINGLE_COL_WIDTH_PX,
  LEGEND_TWO_COL_WIDTH_PX,
  LeftGutterHighlightRun,
  MAX_DECK_CARD_WIDTH_PX,
  MAX_FOUR_COL_CARD_WIDTH_PX,
  MAX_INDEX_PANE_WIDTH_PX,
  MAX_STAGE_WIDTH_PX,
  MIN_CHART_VIEWPORT_WIDTH_PX,
  MIN_CLAMPED_CHART_VIEWPORT_WIDTH_PX,
  MIN_INDEX_PANE_WIDTH_PX,
  TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
  TIMELINE_GUTTER_WIDTH_PX,
  TIMELINE_HEADER_HEIGHT_PX,
  TextWidthMeasurer,
  TimelineStageDimensions,
  calculateTimelineStageDimensions,
  createCanvasTextWidthMeasurer,
  estimateExcerptCardHeightPx,
  getExcerptActionLabel,
  getExcerptKindLabel,
  planExcerptDeckLayout,
  planLeftGutterLayout,
  resolveHorizontalStageGeometry,
} from 'src/app/pages/timeline-render/types/timeline-render-sizing';
import { TimelineType } from 'src/app/store/domain/style';
import { StyleStoreLike } from 'src/app/store/domain/style-store';
import { Timeline } from 'src/app/store/domain/timeline';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import { BASE_ROW_HEIGHT } from 'src/app/timeline/components/style-model';

const podTimelineType: TimelineType = {
  id: 1,
  label: 'Resource',
  description: 'Kubernetes resource',
  icon: 'pod',
  backgroundColor: { r: 0, g: 0, b: 0, a: 1 },
  foregroundColor: { r: 1, g: 1, b: 1, a: 1 },
  typeChipBackgroundColor: { r: 0, g: 0, b: 0, a: 1 },
  typeChipForegroundColor: { r: 1, g: 1, b: 1, a: 1 },
  visible: true,
  sortPriority: 0,
  height: 2,
};

function makeTimeline(
  id: number,
  name: string,
  layer: number,
  type: TimelineType = podTimelineType,
): ReadonlyDomainElement<Timeline> {
  return {
    id,
    name,
    rawName: name,
    type,
    path: [],
    layer,
    revisions: [],
    events: [],
    parent: null,
    childrenCount: 0,
  } as unknown as ReadonlyDomainElement<Timeline>;
}

const fixedCharWidthMeasurer: TextWidthMeasurer = (text: string) =>
  text.length * 7;

const defaultStyleStore: StyleStoreLike = {
  severities: [],
  timelineTypes: [podTimelineType],
  getTimelineType: () => podTimelineType,
} as unknown as StyleStoreLike;

function makeExcerptCard(
  id: string,
  kind: TimelineExcerptKind,
  lineText: string,
  note?: string,
): TimelineResolvedExcerptCard {
  return {
    id,
    kind,
    badge: 'E1',
    paletteId: 'default',
    timeMs: 1_000_000,
    timeLabel: '00:16:40',
    timelineId: 1,
    resourcePath: 'pod/test-pod',
    title: 'Event',
    subtitle: '',
    lines: [{ kind: TimelineExcerptLineKind.CONTEXT, text: lineText }],
    note,
  };
}

describe('timeline-render-sizing', () => {
  interface SizingCase {
    readonly desc: string;
    readonly timelines: readonly ReadonlyDomainElement<Timeline>[];
    readonly styleStore: StyleStoreLike;
    readonly overlay?: TimelineSceneOverlay | null;
    readonly legendPaneWidthPx?: number;
    readonly want: Omit<TimelineStageDimensions, 'deckPlan'>;
  }

  const cases: readonly SizingCase[] = [
    {
      desc: 'returns baseline minimum stage and frame dimensions including bottom clearance when no timelines are rendered',
      timelines: [],
      styleStore: defaultStyleStore,
      want: {
        leftGutterWidthPx: 0,
        indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
        chartViewportWidthPx: MIN_CHART_VIEWPORT_WIDTH_PX,
        timelineStageWidthPx:
          MIN_INDEX_PANE_WIDTH_PX +
          TIMELINE_GUTTER_WIDTH_PX +
          MIN_CHART_VIEWPORT_WIDTH_PX,
        legendPaneWidthPx: 0,
        stageWidthPx:
          MIN_INDEX_PANE_WIDTH_PX +
          TIMELINE_GUTTER_WIDTH_PX +
          MIN_CHART_VIEWPORT_WIDTH_PX,
        timelineFrameHeightPx:
          TIMELINE_HEADER_HEIGHT_PX +
          BASE_ROW_HEIGHT +
          TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      },
    },
    {
      desc: 'keeps 300px index width when short labels fit within the minimum pane size',
      timelines: [makeTimeline(1, 'core/v1', 0), makeTimeline(2, 'pod', 1)],
      styleStore: defaultStyleStore,
      want: {
        leftGutterWidthPx: 0,
        indexPaneWidthPx: 300,
        chartViewportWidthPx: 1280,
        timelineStageWidthPx: 1588,
        legendPaneWidthPx: 0,
        stageWidthPx: 1588,
        timelineFrameHeightPx: 160 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      },
    },
    {
      desc: 'expands index pane and stage width horizontally for long nested names without shrinking chart width',
      // layer 4 -> leftPadding = 4 + 3*4 = 16; rowHeight = 50 -> icon = 18;
      // name length 40 * 7 = 280; chip 'Resource' (8 chars) -> text = 56 + 4 = 60 -> block = 8 + 60 + 12 = 80;
      // total = 5 + 16 + 54 + 12 + 280 + 80 + 8 + 4 = 459.
      timelines: [makeTimeline(1, 'a'.repeat(40), 4)],
      styleStore: defaultStyleStore,
      want: {
        leftGutterWidthPx: 0,
        indexPaneWidthPx: 459,
        chartViewportWidthPx: 1280,
        timelineStageWidthPx: 459 + 8 + 1280,
        legendPaneWidthPx: 0,
        stageWidthPx: 459 + 8 + 1280,
        timelineFrameHeightPx: 110 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      },
    },
    {
      desc: 'caps pathological label width at MAX_INDEX_PANE_WIDTH_PX while preserving minimum chart width',
      timelines: [makeTimeline(1, 'x'.repeat(400), 5)],
      styleStore: defaultStyleStore,
      want: {
        leftGutterWidthPx: 0,
        indexPaneWidthPx: MAX_INDEX_PANE_WIDTH_PX,
        chartViewportWidthPx: MIN_CHART_VIEWPORT_WIDTH_PX,
        timelineStageWidthPx:
          MAX_INDEX_PANE_WIDTH_PX +
          TIMELINE_GUTTER_WIDTH_PX +
          MIN_CHART_VIEWPORT_WIDTH_PX,
        legendPaneWidthPx: 0,
        stageWidthPx:
          MAX_INDEX_PANE_WIDTH_PX +
          TIMELINE_GUTTER_WIDTH_PX +
          MIN_CHART_VIEWPORT_WIDTH_PX,
        timelineFrameHeightPx: 110 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      },
    },
    {
      desc: 'falls back to timeline.type height when styleStore throws for an unknown type ID',
      timelines: [makeTimeline(1, 'short', 1)],
      styleStore: {
        severities: [],
        timelineTypes: [],
        getTimelineType: () => {
          throw new Error('unknown timeline type');
        },
      } as unknown as StyleStoreLike,
      want: {
        leftGutterWidthPx: 0,
        indexPaneWidthPx: 300,
        chartViewportWidthPx: 1280,
        timelineStageWidthPx: 1588,
        legendPaneWidthPx: 0,
        stageWidthPx: 1588,
        timelineFrameHeightPx: 110 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      },
    },
    {
      desc: 'expands left gutter and stage width for a row highlight without widening the 300px index pane',
      // Row heights total 100px (tall); 'VICTIM · Pod' splits into 'VICTIM' (6 chars) and 'Pod' (3 chars).
      // Card width = 67px, left gutter width = 91px; index pane stays 300px.
      timelines: [
        makeTimeline(1, 'test-pod-alpha-01', 2),
        makeTimeline(2, 'container', 3),
      ],
      styleStore: defaultStyleStore,
      overlay: {
        rowHighlights: [
          {
            id: 'rh-victim',
            roleLabel: 'VICTIM · Pod',
            timelineIds: [1, 2],
            paletteId: 'default',
          },
        ],
      },
      want: {
        leftGutterWidthPx: 91,
        indexPaneWidthPx: 300,
        chartViewportWidthPx: 1280,
        timelineStageWidthPx: 1679,
        legendPaneWidthPx: 0,
        stageWidthPx: 1679,
        timelineFrameHeightPx: 172,
      },
    },
    {
      desc: 'keeps index pane at 300px regardless of which row in a highlight group carries the widest name',
      // Unordered timelineIds [2, 1] still form one contiguous tall run in the 91px left gutter.
      timelines: [
        makeTimeline(1, 'test-pod', 1),
        makeTimeline(2, 'test-pod-alpha-01', 2),
      ],
      styleStore: defaultStyleStore,
      overlay: {
        rowHighlights: [
          {
            id: 'rh-top-only',
            roleLabel: 'VICTIM · Pod',
            timelineIds: [2, 1],
            paletteId: 'default',
          },
        ],
      },
      want: {
        leftGutterWidthPx: 91,
        indexPaneWidthPx: 300,
        chartViewportWidthPx: 1280,
        timelineStageWidthPx: 1679,
        legendPaneWidthPx: 0,
        stageWidthPx: 1679,
        timelineFrameHeightPx: 172,
      },
    },
    {
      desc: 'expands stage and chart viewport horizontally when 3 wide diff cards exceed minimum timeline width',
      // 80-char diff line: 80 * 7 + 106 + 4 = 670px per card -> 24 + 3 * 670 + 24 = 2058px stage width.
      timelines: [makeTimeline(1, 'pod', 1)],
      styleStore: defaultStyleStore,
      overlay: {
        excerpts: [
          makeExcerptCard('e1', TimelineExcerptKind.DIFF, 'x'.repeat(80)),
          makeExcerptCard('e2', TimelineExcerptKind.DIFF, 'short'),
          makeExcerptCard('e3', TimelineExcerptKind.LOG, 'short'),
        ],
      },
      want: {
        leftGutterWidthPx: 0,
        indexPaneWidthPx: 300,
        chartViewportWidthPx: 2058 - 308,
        timelineStageWidthPx: 2058,
        legendPaneWidthPx: 0,
        stageWidthPx: 2058,
        timelineFrameHeightPx: 110 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      },
    },
    {
      desc: 'clamps pathological deck line widths at MAX_DECK_CARD_WIDTH_PX and keeps stage within MAX_STAGE_WIDTH_PX',
      timelines: [makeTimeline(1, 'pod', 1)],
      styleStore: defaultStyleStore,
      overlay: {
        excerpts: [
          makeExcerptCard('e1', TimelineExcerptKind.LOG, 'm'.repeat(1000)),
          makeExcerptCard('e2', TimelineExcerptKind.LOG, 'm'.repeat(1000)),
          makeExcerptCard('e3', TimelineExcerptKind.LOG, 'm'.repeat(1000)),
        ],
      },
      want: {
        leftGutterWidthPx: 0,
        indexPaneWidthPx: 300,
        chartViewportWidthPx: 24 + 3 * MAX_DECK_CARD_WIDTH_PX + 24 - 308,
        timelineStageWidthPx: 24 + 3 * MAX_DECK_CARD_WIDTH_PX + 24,
        legendPaneWidthPx: 0,
        stageWidthPx: 24 + 3 * MAX_DECK_CARD_WIDTH_PX + 24,
        timelineFrameHeightPx: 110 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      },
    },
    {
      desc: 'expands total stage width by LEGEND_SINGLE_COL_WIDTH_PX without shrinking 1280px chart viewport',
      timelines: [makeTimeline(1, 'pod', 1)],
      styleStore: defaultStyleStore,
      legendPaneWidthPx: LEGEND_SINGLE_COL_WIDTH_PX,
      want: {
        leftGutterWidthPx: 0,
        indexPaneWidthPx: 300,
        chartViewportWidthPx: 1280,
        timelineStageWidthPx: 1588,
        legendPaneWidthPx: 280,
        stageWidthPx: 1868,
        timelineFrameHeightPx: 110 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      },
    },
    {
      desc: 'expands total stage width by LEGEND_TWO_COL_WIDTH_PX and coordinates with wider evidence deck',
      // 3 wide diff cards require 2226px total stage width (88-char diff line -> 88*7+106+4 = 726 -> 24+3*726+24 = 2226).
      timelines: [makeTimeline(1, 'pod', 1)],
      styleStore: defaultStyleStore,
      overlay: {
        excerpts: [
          makeExcerptCard('e1', TimelineExcerptKind.DIFF, 'x'.repeat(88)),
          makeExcerptCard('e2', TimelineExcerptKind.DIFF, 'short'),
          makeExcerptCard('e3', TimelineExcerptKind.LOG, 'short'),
        ],
      },
      legendPaneWidthPx: LEGEND_TWO_COL_WIDTH_PX,
      want: {
        leftGutterWidthPx: 0,
        indexPaneWidthPx: 300,
        chartViewportWidthPx: 2226 - 464 - 308,
        timelineStageWidthPx: 2226 - 464,
        legendPaneWidthPx: 464,
        stageWidthPx: 2226,
        timelineFrameHeightPx: 110 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      },
    },
  ];

  for (const tc of cases) {
    it(`should ${tc.desc}`, () => {
      const got = calculateTimelineStageDimensions(
        tc.timelines,
        tc.styleStore,
        fixedCharWidthMeasurer,
        tc.overlay,
        tc.legendPaneWidthPx,
      );
      expect({
        leftGutterWidthPx: got.leftGutterWidthPx,
        indexPaneWidthPx: got.indexPaneWidthPx,
        chartViewportWidthPx: got.chartViewportWidthPx,
        timelineStageWidthPx: got.timelineStageWidthPx,
        legendPaneWidthPx: got.legendPaneWidthPx,
        stageWidthPx: got.stageWidthPx,
        timelineFrameHeightPx: got.timelineFrameHeightPx,
      }).toEqual(tc.want);
    });
  }

  it('should clamp chartViewportWidthPx down toward MIN_CLAMPED_CHART_VIEWPORT_WIDTH_PX when index plus legend exceed MAX_STAGE_WIDTH_PX', () => {
    const clamped = resolveHorizontalStageGeometry(
      MAX_INDEX_PANE_WIDTH_PX,
      0,
      1900,
    );
    expect(clamped.chartLeftPx).toBe(
      MAX_INDEX_PANE_WIDTH_PX + TIMELINE_GUTTER_WIDTH_PX,
    );
    expect(clamped.chartViewportWidthPx).toBe(
      MAX_STAGE_WIDTH_PX -
        1900 -
        (MAX_INDEX_PANE_WIDTH_PX + TIMELINE_GUTTER_WIDTH_PX),
    );
    expect(clamped.chartViewportWidthPx).toBeGreaterThanOrEqual(
      MIN_CLAMPED_CHART_VIEWPORT_WIDTH_PX,
    );
    expect(clamped.stageWidthPx).toBe(MAX_STAGE_WIDTH_PX);
  });

  // Defaults omitted, negative, and non-finite legend widths to 0px and clamps oversized legend widths after reserving minimum chart viewport width.
  it('should sanitize invalid legend widths to zero and clamp legendPaneWidthPx when chart hits MIN_CLAMPED_CHART_VIEWPORT_WIDTH_PX', () => {
    const omittedLegend = resolveHorizontalStageGeometry(300, 0);
    const negativeLegend = resolveHorizontalStageGeometry(300, 0, -50);
    const nanLegend = resolveHorizontalStageGeometry(300, 0, Number.NaN);
    const infiniteLegend = resolveHorizontalStageGeometry(
      300,
      0,
      Number.POSITIVE_INFINITY,
    );
    const oversizedLegend = resolveHorizontalStageGeometry(
      MAX_INDEX_PANE_WIDTH_PX,
      0,
      2500,
    );

    expect(omittedLegend).toEqual({
      leftGutterWidthPx: 0,
      indexPaneWidthPx: 300,
      chartLeftPx: 308,
      chartViewportWidthPx: 1280,
      timelineStageWidthPx: 1588,
      legendPaneWidthPx: 0,
      stageWidthPx: 1588,
    });
    expect(negativeLegend.legendPaneWidthPx).toBe(0);
    expect(nanLegend.legendPaneWidthPx).toBe(0);
    expect(infiniteLegend.legendPaneWidthPx).toBe(0);
    expect(oversizedLegend).toEqual({
      leftGutterWidthPx: 0,
      indexPaneWidthPx: MAX_INDEX_PANE_WIDTH_PX,
      chartLeftPx: MAX_INDEX_PANE_WIDTH_PX + TIMELINE_GUTTER_WIDTH_PX,
      chartViewportWidthPx: MIN_CLAMPED_CHART_VIEWPORT_WIDTH_PX,
      timelineStageWidthPx: 2168,
      legendPaneWidthPx: 1928,
      stageWidthPx: MAX_STAGE_WIDTH_PX,
    });
  });

  // Shifts chartLeftPx and timelineStageWidthPx upward by the ceiling of a positive leftGutterWidthPx.
  it('should include positive leftGutterWidthPx in chartLeftPx and timelineStageWidthPx', () => {
    const shifted = resolveHorizontalStageGeometry(300, 0, 280, 120.2);

    expect(shifted).toEqual({
      leftGutterWidthPx: 121,
      indexPaneWidthPx: 300,
      chartLeftPx: 429,
      chartViewportWidthPx: 1280,
      timelineStageWidthPx: 1709,
      legendPaneWidthPx: 280,
      stageWidthPx: 1989,
    });
  });

  // Sanitizes negative and non-finite leftGutterWidthPx inputs to zero.
  it('should sanitize negative and non-finite leftGutterWidthPx values to zero', () => {
    const negativeGutter = resolveHorizontalStageGeometry(300, 0, 0, -12);
    const nanGutter = resolveHorizontalStageGeometry(300, 0, 0, Number.NaN);
    const infiniteGutter = resolveHorizontalStageGeometry(
      300,
      0,
      0,
      Number.POSITIVE_INFINITY,
    );

    expect(negativeGutter.leftGutterWidthPx).toBe(0);
    expect(nanGutter.leftGutterWidthPx).toBe(0);
    expect(infiniteGutter.leftGutterWidthPx).toBe(0);
  });

  interface DeckPlanCase {
    readonly desc: string;
    readonly excerpts: readonly TimelineResolvedExcerptCard[];
    readonly want: ExcerptDeckLayoutPlan;
  }

  const deckPlanCases: readonly DeckPlanCase[] = [
    {
      desc: 'return empty plan with zero required width when no excerpts exist',
      excerpts: [],
      want: {
        preset: ExcerptDeckGridPreset.EMPTY,
        columns: 0,
        requiredDeckWidthPx: 0,
      },
    },
    {
      desc: 'use 4 horizontal columns when 4 diff cards fit below MAX_FOUR_COL_CARD_WIDTH_PX',
      // 70-char diff line -> 70 * 7 + 106 + 4 = 600px -> 24 + 4 * 600 + 36 = 2460.
      excerpts: [
        makeExcerptCard('e1', TimelineExcerptKind.DIFF, 'a'.repeat(70)),
        makeExcerptCard('e2', TimelineExcerptKind.DIFF, 'short'),
        makeExcerptCard('e3', TimelineExcerptKind.DIFF, 'short'),
        makeExcerptCard('e4', TimelineExcerptKind.DIFF, 'short'),
      ],
      want: {
        preset: ExcerptDeckGridPreset.COLS_4,
        columns: 4,
        requiredDeckWidthPx: 2460,
      },
    },
    {
      desc: 'keep 4 wide cards on a single COLS_4 horizontal row capped at MAX_FOUR_COL_CARD_WIDTH_PX instead of wrapping to 2x2',
      // 130-char diff line -> clamped to MAX_FOUR_COL_CARD_WIDTH_PX per card so 4 cards never suffer row-2 leader occlusion.
      excerpts: [
        makeExcerptCard('e1', TimelineExcerptKind.DIFF, 'a'.repeat(130)),
        makeExcerptCard('e2', TimelineExcerptKind.DIFF, 'short'),
        makeExcerptCard('e3', TimelineExcerptKind.DIFF, 'short'),
        makeExcerptCard('e4', TimelineExcerptKind.DIFF, 'short'),
      ],
      want: {
        preset: ExcerptDeckGridPreset.COLS_4,
        columns: 4,
        requiredDeckWidthPx: 24 + 4 * MAX_FOUR_COL_CARD_WIDTH_PX + 36,
      },
    },
    {
      desc: 'use GRID_3_COLS for 5 evidence cards',
      excerpts: [
        makeExcerptCard('e1', TimelineExcerptKind.LOG, 'short'),
        makeExcerptCard('e2', TimelineExcerptKind.LOG, 'short'),
        makeExcerptCard('e3', TimelineExcerptKind.LOG, 'short'),
        makeExcerptCard('e4', TimelineExcerptKind.LOG, 'short'),
        makeExcerptCard('e5', TimelineExcerptKind.LOG, 'short'),
      ],
      want: {
        preset: ExcerptDeckGridPreset.GRID_3_COLS,
        columns: 3,
        requiredDeckWidthPx: 24 + 3 * 380 + 24,
      },
    },
    {
      desc: 'include cards beyond 6 when measuring GRID_3_COLS deck width',
      // 7th card carries a 90-char log line -> 90 * 7 + 44 + 4 = 678px -> 24 + 3 * 678 + 24 = 2082px.
      excerpts: [
        makeExcerptCard('e1', TimelineExcerptKind.LOG, 'short'),
        makeExcerptCard('e2', TimelineExcerptKind.LOG, 'short'),
        makeExcerptCard('e3', TimelineExcerptKind.LOG, 'short'),
        makeExcerptCard('e4', TimelineExcerptKind.LOG, 'short'),
        makeExcerptCard('e5', TimelineExcerptKind.LOG, 'short'),
        makeExcerptCard('e6', TimelineExcerptKind.LOG, 'short'),
        makeExcerptCard('e7', TimelineExcerptKind.LOG, 'x'.repeat(90)),
      ],
      want: {
        preset: ExcerptDeckGridPreset.GRID_3_COLS,
        columns: 3,
        requiredDeckWidthPx: 24 + 3 * 678 + 24,
      },
    },
    {
      desc: 'expand card width to fit long shortened principal names cleanly',
      // 'by'(14) + 'SA'(14) + 70-char short SA name(490) + 18 + 26 + 4 = 566px -> 24 + 566 = 590px.
      excerpts: [
        {
          ...makeExcerptCard('e1', TimelineExcerptKind.DIFF, 'a: 1'),
          principal: `system:serviceaccount:${'s'.repeat(70)}`,
        },
      ],
      want: {
        preset: ExcerptDeckGridPreset.COLS_1,
        columns: 1,
        requiredDeckWidthPx: 590,
      },
    },
    {
      desc: 'expand card width to fit long footer notes cleanly',
      // 90-char note -> 46 + 90 * 7 + 26 + 4 = 706px for a single COLS_1 card -> 24 + 706 = 730px.
      excerpts: [
        makeExcerptCard('e1', TimelineExcerptKind.LOG, 'ok', 'n'.repeat(90)),
      ],
      want: {
        preset: ExcerptDeckGridPreset.COLS_1,
        columns: 1,
        requiredDeckWidthPx: 730,
      },
    },
  ];

  // Returns zero gutter width and empty runs when rows are empty, highlights are empty, or highlights match no rendered rows.
  it('should return an empty left-gutter plan when no highlights match rendered rows', () => {
    const rows = [{ id: 1, heightPx: 50 }];
    const sampleHighlights = [
      {
        id: 'rh-miss',
        roleLabel: 'TRIGGER',
        timelineIds: [999],
        paletteId: 'default',
      },
    ];

    const emptyRowsPlan = planLeftGutterLayout(
      [],
      sampleHighlights,
      fixedCharWidthMeasurer,
    );
    const emptyPlan = planLeftGutterLayout(rows, [], fixedCharWidthMeasurer);
    const unmatchedPlan = planLeftGutterLayout(
      rows,
      sampleHighlights,
      fixedCharWidthMeasurer,
    );

    const expectedEmpty = {
      leftGutterWidthPx: 0,
      showLeftGutterHeaderLabel: false,
      runs: [],
      highlightedRowIndices: new Set<number>(),
    };
    expect(emptyRowsPlan).toEqual(expectedEmpty);
    expect(emptyPlan).toEqual(expectedEmpty);
    expect(unmatchedPlan).toEqual(expectedEmpty);
  });

  // Keeps compact single-row runs under 38px on one line with a 156px card cap and 8px depth-0 bracket arm.
  it('should plan compact single-row runs without splitting on the middle-dot separator and cap width at 156px', () => {
    const rows = [{ id: 1, heightPx: 25 }];

    const shortPlan = planLeftGutterLayout(
      rows,
      [
        {
          id: 'rh-short',
          roleLabel: 'TRIGGER · Pod',
          timelineIds: [1],
          paletteId: 'p1',
        },
      ],
      fixedCharWidthMeasurer,
    );
    const longPlan = planLeftGutterLayout(
      rows,
      [
        {
          id: 'rh-long',
          roleLabel: 'A'.repeat(60),
          timelineIds: [1],
          paletteId: 'p1',
        },
      ],
      fixedCharWidthMeasurer,
    );

    expect(shortPlan.leftGutterWidthPx).toBe(137);
    expect(shortPlan.showLeftGutterHeaderLabel).toBe(true);
    expect(shortPlan.runs).toEqual([
      {
        id: 'rh-short-run-0',
        highlightOrder: 0,
        runIndex: 0,
        paletteId: 'p1',
        startIndex: 0,
        endIndex: 0,
        rowSpan: 1,
        roleLabel: 'TRIGGER · Pod',
        labelTitle: 'TRIGGER · Pod',
        labelSubtitle: '',
        isCompact: true,
        bracketDepth: 0,
        bracketLeftPx: 127,
        bracketWidthPx: 8,
        cardColumnIndex: 0,
        cardLeftPx: 6,
        cardWidthPx: 115,
        cardRelTopPx: 3,
        cardHeightPx: 19,
        stemLeftPx: 121,
        stemWidthPx: 6,
        stemRelTopPx: 11.5,
      },
    ]);
    expect(longPlan.leftGutterWidthPx).toBe(178);
    expect(longPlan.runs[0].cardWidthPx).toBe(156);
  });

  // Splits tall labels on the last middle-dot separator and keeps plain long tall labels unsplit and capped at 140px.
  it('should split tall labels on the last middle-dot separator and cap plain tall wrapped cards at 140px', () => {
    const rows = [{ id: 1, heightPx: 50 }];
    const plainLongLabel =
      'A very long plain label that wraps across two lines inside the card';

    const splitPlan = planLeftGutterLayout(
      rows,
      [
        {
          id: 'rh-split',
          roleLabel: 'A · AFFECTED · a1b2',
          timelineIds: [1],
          paletteId: 'p1',
        },
      ],
      fixedCharWidthMeasurer,
    );
    const plainPlan = planLeftGutterLayout(
      rows,
      [
        {
          id: 'rh-plain',
          roleLabel: plainLongLabel,
          timelineIds: [1],
          paletteId: 'p1',
        },
      ],
      fixedCharWidthMeasurer,
    );

    expect(splitPlan.leftGutterWidthPx).toBe(134);
    expect(splitPlan.runs[0].isCompact).toBe(false);
    expect(splitPlan.runs[0].labelTitle).toBe('A · AFFECTED');
    expect(splitPlan.runs[0].labelSubtitle).toBe('a1b2');
    expect(plainPlan.leftGutterWidthPx).toBe(164);
    expect(plainPlan.runs[0].labelTitle).toBe(plainLongLabel);
    expect(plainPlan.runs[0].labelSubtitle).toBe('');
    expect(plainPlan.runs[0].cardWidthPx).toBe(140);
    expect(plainPlan.runs[0].cardHeightPx).toBe(32);
  });

  // Sizes empty or whitespace-only role labels as narrow rail-only brackets and hides the ROLE header label below 56px.
  it('should emit narrow rail-only gutters without the ROLE header label for empty or whitespace labels', () => {
    const tallPlan = planLeftGutterLayout(
      [{ id: 1, heightPx: 50 }],
      [{ id: 'rh-tall', roleLabel: '   ', timelineIds: [1], paletteId: 'p1' }],
      fixedCharWidthMeasurer,
    );
    const compactPlan = planLeftGutterLayout(
      [{ id: 1, heightPx: 25 }],
      [{ id: 'rh-compact', timelineIds: [1], paletteId: 'p1' }],
      fixedCharWidthMeasurer,
    );

    expect(tallPlan.leftGutterWidthPx).toBe(18);
    expect(tallPlan.showLeftGutterHeaderLabel).toBe(false);
    expect(tallPlan.runs[0].labelTitle).toBe('');
    expect(tallPlan.runs[0].cardColumnIndex).toBe(-1);
    expect(compactPlan.leftGutterWidthPx).toBe(16);
    expect(compactPlan.showLeftGutterHeaderLabel).toBe(false);
    expect(compactPlan.runs[0].labelTitle).toBe('');
    expect(compactPlan.runs[0].cardColumnIndex).toBe(-1);
  });

  // Repeats the role label on every disjoint contiguous run so non-contiguous highlights remain self-explanatory.
  it('should repeat the role label on every contiguous run when a highlight spans non-contiguous rows', () => {
    const rows = [
      { id: 10, heightPx: 50 },
      { id: 20, heightPx: 50 },
      { id: 30, heightPx: 50 },
    ];

    const plan = planLeftGutterLayout(
      rows,
      [
        {
          id: 'rh-gap',
          roleLabel: 'ROOT · Node',
          timelineIds: [30, 10, 10],
          paletteId: 'p1',
        },
      ],
      fixedCharWidthMeasurer,
    );

    expect(plan.leftGutterWidthPx).toBe(76);
    expect(plan.highlightedRowIndices).toEqual(new Set<number>([0, 2]));
    expect(
      plan.runs.map((run: LeftGutterHighlightRun) => ({
        id: run.id,
        roleLabel: run.roleLabel,
        labelTitle: run.labelTitle,
        labelSubtitle: run.labelSubtitle,
        bracketDepth: run.bracketDepth,
        cardColumnIndex: run.cardColumnIndex,
        cardLeftPx: run.cardLeftPx,
        cardWidthPx: run.cardWidthPx,
      })),
    ).toEqual([
      {
        id: 'rh-gap-run-0',
        roleLabel: 'ROOT · Node',
        labelTitle: 'ROOT',
        labelSubtitle: 'Node',
        bracketDepth: 0,
        cardColumnIndex: 0,
        cardLeftPx: 6,
        cardWidthPx: 52,
      },
      {
        id: 'rh-gap-run-1',
        roleLabel: 'ROOT · Node',
        labelTitle: 'ROOT',
        labelSubtitle: 'Node',
        bracketDepth: 0,
        cardColumnIndex: 0,
        cardLeftPx: 6,
        cardWidthPx: 52,
      },
    ]);
  });

  // Nests bracket rails tightly (+10px per depth) while sliding enclosing cards vertically inside one shared card column.
  it('should nest overlapping bracket rails tightly while sharing card column 0 via vertical collision sliding', () => {
    const rows = [
      { id: 10, heightPx: 50 },
      { id: 20, heightPx: 50 },
      { id: 30, heightPx: 50 },
      { id: 40, heightPx: 50 },
    ];

    const plan = planLeftGutterLayout(
      rows,
      [
        {
          id: 'outer',
          roleLabel: 'GROUP · Outer',
          timelineIds: [10, 20, 30, 40],
          paletteId: 'p-outer',
        },
        {
          id: 'inner',
          roleLabel: 'IN · Pod',
          timelineIds: [20, 30],
          paletteId: 'p-inner',
        },
        { id: 'leaf', timelineIds: [20], paletteId: 'p-leaf' },
      ],
      fixedCharWidthMeasurer,
    );

    expect(plan.leftGutterWidthPx).toBe(103);
    expect(
      plan.runs.map((run) => ({
        id: run.id,
        bracketDepth: run.bracketDepth,
        bracketLeftPx: run.bracketLeftPx,
        bracketWidthPx: run.bracketWidthPx,
        cardColumnIndex: run.cardColumnIndex,
        cardRelTopPx: run.cardRelTopPx,
        stemWidthPx: run.stemWidthPx,
      })),
    ).toEqual([
      {
        id: 'outer-run-0',
        bracketDepth: 2,
        bracketLeftPx: 71,
        bracketWidthPx: 30,
        cardColumnIndex: 0,
        cardRelTopPx: 24.5,
        stemWidthPx: 6,
      },
      {
        id: 'inner-run-0',
        bracketDepth: 1,
        bracketLeftPx: 81,
        bracketWidthPx: 20,
        cardColumnIndex: 0,
        cardRelTopPx: 84,
        stemWidthPx: 16,
      },
      {
        id: 'leaf-run-0',
        bracketDepth: 0,
        bracketLeftPx: 91,
        bracketWidthPx: 10,
        cardColumnIndex: -1,
        cardRelTopPx: 0,
        stemWidthPx: 0,
      },
    ]);
  });

  // Switches from compact to tall at exactly 38px (including summed multi-row runs), resets secondary run height, and shows ROLE at exactly 56px.
  it('should enforce exact compact-height and header-label visibility thresholds across contiguous and split runs', () => {
    const compactMeasurer: TextWidthMeasurer = (text: string) =>
      text.length * 6;
    const at37 = planLeftGutterLayout(
      [{ id: 1, heightPx: 37 }],
      [{ id: 'rh-37', roleLabel: 'A', timelineIds: [1], paletteId: 'p1' }],
      compactMeasurer,
    );
    const at38 = planLeftGutterLayout(
      [{ id: 1, heightPx: 38 }],
      [{ id: 'rh-38', roleLabel: 'A', timelineIds: [1], paletteId: 'p1' }],
      compactMeasurer,
    );
    const summedTall = planLeftGutterLayout(
      [
        { id: 1, heightPx: 20 },
        { id: 2, heightPx: 18 },
      ],
      [
        {
          id: 'rh-sum',
          roleLabel: 'A · B',
          timelineIds: [1, 2],
          paletteId: 'p1',
        },
      ],
      compactMeasurer,
    );
    const mixedRuns = planLeftGutterLayout(
      [
        { id: 1, heightPx: 50 },
        { id: 2, heightPx: 50 },
        { id: 3, heightPx: 25 },
        { id: 4, heightPx: 10 },
      ],
      [
        {
          id: 'rh-mix',
          roleLabel: 'TOP',
          timelineIds: [1, 3, 4],
          paletteId: 'p1',
        },
      ],
      compactMeasurer,
    );
    const headerAt56 = planLeftGutterLayout(
      [{ id: 1, heightPx: 50 }],
      [{ id: 'rh-56', roleLabel: 'A', timelineIds: [1], paletteId: 'p1' }],
      () => 8,
    );
    const headerBelow56 = planLeftGutterLayout(
      [{ id: 1, heightPx: 50 }],
      [{ id: 'rh-54', roleLabel: 'A', timelineIds: [1], paletteId: 'p1' }],
      compactMeasurer,
    );

    expect(at37.runs[0].isCompact).toBe(true);
    expect(at38.runs[0].isCompact).toBe(false);
    expect(summedTall.runs[0].isCompact).toBe(false);
    expect(
      mixedRuns.runs.map((run) => ({
        id: run.id,
        startIndex: run.startIndex,
        endIndex: run.endIndex,
        isCompact: run.isCompact,
        labelTitle: run.labelTitle,
      })),
    ).toEqual([
      {
        id: 'rh-mix-run-1',
        startIndex: 2,
        endIndex: 3,
        isCompact: true,
        labelTitle: 'TOP',
      },
      {
        id: 'rh-mix-run-0',
        startIndex: 0,
        endIndex: 0,
        isCompact: false,
        labelTitle: 'TOP',
      },
    ]);
    expect(headerAt56.leftGutterWidthPx).toBe(56);
    expect(headerAt56.showLeftGutterHeaderLabel).toBe(true);
    expect(headerBelow56.leftGutterWidthPx).toBe(54);
    expect(headerBelow56.showLeftGutterHeaderLabel).toBe(false);
  });

  // Treats single shared boundary rows as overlapping and orders equal-span ties deterministically.
  it('should separate boundary-touching brackets and order equal-span runs deterministically', () => {
    const rows = [
      { id: 1, heightPx: 50 },
      { id: 2, heightPx: 50 },
      { id: 3, heightPx: 50 },
    ];

    const plan = planLeftGutterLayout(
      rows,
      [
        {
          id: 'touch-early',
          roleLabel: 'E',
          timelineIds: [1, 2],
          paletteId: 'p1',
        },
        { id: 'same-a', roleLabel: 'A', timelineIds: [2, 3], paletteId: 'p2' },
        { id: 'same-b', roleLabel: 'B', timelineIds: [2, 3], paletteId: 'p3' },
        { id: 'late-leaf', roleLabel: 'L', timelineIds: [3], paletteId: 'p4' },
        { id: 'mid-leaf', roleLabel: 'M', timelineIds: [2], paletteId: 'p5' },
      ],
      fixedCharWidthMeasurer,
    );

    expect(
      plan.runs.map((run) => ({
        id: run.id,
        bracketDepth: run.bracketDepth,
      })),
    ).toEqual([
      { id: 'touch-early-run-0', bracketDepth: 1 },
      { id: 'same-a-run-0', bracketDepth: 2 },
      { id: 'same-b-run-0', bracketDepth: 3 },
      { id: 'mid-leaf-run-0', bracketDepth: 0 },
      { id: 'late-leaf-run-0', bracketDepth: 0 },
    ]);
  });

  // Spills colliding identical single-row cards into card column 1 and computes exact multi-column gutter and stem coordinates.
  it('should fall back to card column 1 with exact multi-column horizontal geometry on identical single-row collisions', () => {
    const sameRowCollision = planLeftGutterLayout(
      [{ id: 1, heightPx: 25 }],
      [
        { id: 'c1', roleLabel: 'FIRST', timelineIds: [1], paletteId: 'p1' },
        { id: 'c2', roleLabel: 'SECOND', timelineIds: [1], paletteId: 'p2' },
      ],
      fixedCharWidthMeasurer,
    );

    expect(sameRowCollision.leftGutterWidthPx).toBe(162);
    expect(sameRowCollision.runs).toEqual([
      {
        id: 'c1-run-0',
        highlightOrder: 0,
        runIndex: 0,
        paletteId: 'p1',
        startIndex: 0,
        endIndex: 0,
        rowSpan: 1,
        roleLabel: 'FIRST',
        labelTitle: 'FIRST',
        labelSubtitle: '',
        isCompact: true,
        bracketDepth: 0,
        bracketLeftPx: 152,
        bracketWidthPx: 8,
        cardColumnIndex: 0,
        cardLeftPx: 77,
        cardWidthPx: 57,
        cardRelTopPx: 3,
        cardHeightPx: 19,
        stemLeftPx: 134,
        stemWidthPx: 18,
        stemRelTopPx: 11.5,
      },
      {
        id: 'c2-run-0',
        highlightOrder: 1,
        runIndex: 0,
        paletteId: 'p2',
        startIndex: 0,
        endIndex: 0,
        rowSpan: 1,
        roleLabel: 'SECOND',
        labelTitle: 'SECOND',
        labelSubtitle: '',
        isCompact: true,
        bracketDepth: 1,
        bracketLeftPx: 140,
        bracketWidthPx: 20,
        cardColumnIndex: 1,
        cardLeftPx: 6,
        cardWidthPx: 65,
        cardRelTopPx: 3,
        cardHeightPx: 19,
        stemLeftPx: 71,
        stemWidthPx: 69,
        stemRelTopPx: 11.5,
      },
    ]);
  });

  // Keeps real 25+15+15+15px nested pod subtree cards in column 0 via bounded overhang while keeping the stem inside the bracket spine.
  it('should keep compact nested pod subtree cards in column 0 via small overhang while keeping stems inside brackets', () => {
    const compactNestedSubtree = planLeftGutterLayout(
      [
        { id: 1, heightPx: 25 },
        { id: 2, heightPx: 15 },
        { id: 3, heightPx: 15 },
        { id: 4, heightPx: 15 },
      ],
      [
        {
          id: 'pod',
          roleLabel: 'Victim Pod Subtree Wrapping Two Lines',
          timelineIds: [1, 2, 3, 4],
          paletteId: 'p1',
        },
        {
          id: 'app',
          roleLabel: 'OOM · app',
          timelineIds: [2],
          paletteId: 'p2',
        },
      ],
      fixedCharWidthMeasurer,
    );

    expect(compactNestedSubtree.leftGutterWidthPx).toBe(174);
    expect(
      compactNestedSubtree.runs.map((run) => ({
        id: run.id,
        cardColumnIndex: run.cardColumnIndex,
        cardRelTopPx: run.cardRelTopPx,
        stemRelTopPx: run.stemRelTopPx,
      })),
    ).toEqual([
      {
        id: 'pod-run-0',
        cardColumnIndex: 0,
        cardRelTopPx: 45,
        stemRelTopPx: 60,
      },
      {
        id: 'app-run-0',
        cardColumnIndex: 0,
        cardRelTopPx: 23,
        stemRelTopPx: 31.5,
      },
    ]);
  });

  // Accepts zero-width exact 3px clearance slots at the top or bottom edge of a bracket span without spilling to column 1.
  it('should place cards into exact 3px boundary slots at both edges of a bracket span', () => {
    const exactTopSlotPlan = planLeftGutterLayout(
      [
        { id: 1, heightPx: 75 },
        { id: 2, heightPx: 25 },
        { id: 3, heightPx: 20 },
        { id: 4, heightPx: 25 },
      ],
      [
        { id: 'above', roleLabel: 'UP', timelineIds: [2], paletteId: 'p1' },
        { id: 'below', roleLabel: 'DN', timelineIds: [4], paletteId: 'p2' },
        {
          id: 'slot',
          roleLabel: 'FIT',
          timelineIds: [3, 4],
          paletteId: 'p3',
        },
      ],
      fixedCharWidthMeasurer,
    );
    const exactBottomSlotPlan = planLeftGutterLayout(
      [
        { id: 1, heightPx: 100 },
        { id: 2, heightPx: 21 },
        { id: 3, heightPx: 22 },
        { id: 4, heightPx: 25 },
      ],
      [
        { id: 'above', roleLabel: 'UP', timelineIds: [2], paletteId: 'p1' },
        { id: 'below', roleLabel: 'DN', timelineIds: [4], paletteId: 'p2' },
        {
          id: 'slot',
          roleLabel: 'FIT',
          timelineIds: [2, 3],
          paletteId: 'p3',
        },
      ],
      fixedCharWidthMeasurer,
    );

    expect(exactTopSlotPlan.runs[0].cardColumnIndex).toBe(0);
    expect(exactTopSlotPlan.runs[0].cardRelTopPx).toBe(100);
    expect(exactBottomSlotPlan.runs[0].cardColumnIndex).toBe(0);
    expect(exactBottomSlotPlan.runs[0].cardRelTopPx).toBe(123);
  });

  for (const tc of deckPlanCases) {
    it(`should ${tc.desc}`, () => {
      const got = planExcerptDeckLayout(tc.excerpts, fixedCharWidthMeasurer);
      expect(got).toEqual(tc.want);
      expect(got.requiredDeckWidthPx).toBeLessThanOrEqual(MAX_STAGE_WIDTH_PX);
    });
  }

  it('should return matching kind tags and interactive action labels for DIFF, MANIFEST, and LOG excerpts', () => {
    expect({
      diffKind: getExcerptKindLabel(TimelineExcerptKind.DIFF),
      manifestKind: getExcerptKindLabel(TimelineExcerptKind.MANIFEST),
      logKind: getExcerptKindLabel(TimelineExcerptKind.LOG),
      diffAction: getExcerptActionLabel(TimelineExcerptKind.DIFF),
      manifestAction: getExcerptActionLabel(TimelineExcerptKind.MANIFEST),
      logAction: getExcerptActionLabel(TimelineExcerptKind.LOG),
    }).toEqual({
      diffKind: 'DIFF',
      manifestKind: 'MANIFEST',
      logKind: 'LOG',
      diffAction: 'Open Diff',
      manifestAction: 'Open Manifest',
      logAction: 'Open Log',
    });

    const manifestPlan = planExcerptDeckLayout(
      [
        makeExcerptCard(
          'm1',
          TimelineExcerptKind.MANIFEST,
          'averageUtilization: 40',
        ),
      ],
      fixedCharWidthMeasurer,
    );
    expect(manifestPlan).toEqual({
      preset: ExcerptDeckGridPreset.COLS_1,
      columns: 1,
      requiredDeckWidthPx: 419,
    });
  });

  it('should measure monotonic widths with createCanvasTextWidthMeasurer', () => {
    const measure = createCanvasTextWidthMeasurer();
    expect(measure('', '400 13px Roboto, sans-serif')).toBe(0);
    const shortWidth = measure('pod', '400 13px Roboto, sans-serif');
    const longWidth = measure(
      'gke-test-cluster-default-pool-12345678-abcd',
      '400 13px Roboto, sans-serif',
    );
    expect(shortWidth).toBeGreaterThan(0);
    expect(longWidth).toBeGreaterThan(shortWidth);
  });

  // Computes exact card heights across query metadata, multi-line bodies, notes, and single/wrapped principal rows.
  it('should compute exact heights including single-line and boundary-wrapped principal rows in estimateExcerptCardHeightPx', () => {
    const baseCard = makeExcerptCard('h1', TimelineExcerptKind.DIFF, 'a: 1');
    const fullCard: TimelineResolvedExcerptCard = {
      ...baseCard,
      principal: 'system:node:gke-node-1',
      lines: [
        { kind: TimelineExcerptLineKind.DELETED, text: 'a: 1' },
        { kind: TimelineExcerptLineKind.ADDED, text: 'a: 2' },
      ],
      note: 'short note',
    };
    const boundaryWrappedPrincipalCard: TimelineResolvedExcerptCard = {
      ...baseCard,
      // 'by'(14) + 'System'(42) + 18 + 26 = 100px prefix -> 200px available at colWidth=300px;
      // 30-char short name (210px) wraps to 2 rows only when all prefix chrome terms are subtracted.
      principal: `system:${'a'.repeat(30)}`,
    };

    expect(
      estimateExcerptCardHeightPx(baseCard, 300, false, fixedCharWidthMeasurer),
    ).toBe(88);
    expect(
      estimateExcerptCardHeightPx(fullCard, 300, true, fixedCharWidthMeasurer),
    ).toBe(178);
    expect(
      estimateExcerptCardHeightPx(
        boundaryWrappedPrincipalCard,
        300,
        false,
        fixedCharWidthMeasurer,
      ),
    ).toBe(124);
  });

  // Adds 24px per labeled callout plus 6px band padding per annotated line while ignoring underline-only callouts.
  it('should account only for labeled callouts in estimateExcerptCardHeightPx', () => {
    const baseCard = makeExcerptCard('h2', TimelineExcerptKind.LOG, 'msg: ok');
    const annotatedCard: TimelineResolvedExcerptCard = {
      ...baseCard,
      callouts: [
        { id: 'c1', lineIndex: 0, label: 'First', paletteId: 'default' },
        { id: 'c2', lineIndex: 0, label: 'Second', paletteId: 'default' },
        { id: 'c3', lineIndex: 0, paletteId: 'default' },
        { id: 'c4', lineIndex: 1, label: 'Other line', paletteId: 'default' },
      ],
    };

    const baseHeight = estimateExcerptCardHeightPx(
      baseCard,
      300,
      false,
      fixedCharWidthMeasurer,
    );
    const annotatedHeight = estimateExcerptCardHeightPx(
      annotatedCard,
      300,
      false,
      fixedCharWidthMeasurer,
    );

    expect(annotatedHeight - baseHeight).toBe(3 * 24 + 2 * 6);
  });
});
