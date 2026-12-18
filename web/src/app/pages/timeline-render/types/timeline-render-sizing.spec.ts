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
  calculateRoleBadgeRowRightInsetPx,
  calculateTimelineStageDimensions,
  createCanvasTextWidthMeasurer,
  estimateExcerptCardHeightPx,
  getExcerptActionLabel,
  getExcerptKindLabel,
  planExcerptDeckLayout,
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
        indexPaneWidthPx: 300,
        chartViewportWidthPx: 1280,
        timelineStageWidthPx: 1588,
        legendPaneWidthPx: 0,
        stageWidthPx: 1588,
        timelineFrameHeightPx: 110 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      },
    },
    {
      desc: 'widens index pane so a primary row highlight role badge does not overlap the resource label',
      // Row 1 ('test-pod-alpha-01', layer 2): leftContent = 5 + 8 + 54 + 12 + 119 + 80 = 278 (fits 300px without badge).
      // Role badge 'VICTIM · Pod' (12 chars): pillWidth = ceil(84 + 3 + 18) = 105 -> rightAllowance = 10 + 105 + 6 = 121.
      // Required index width = 278 + 121 + 4 = 403.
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
        indexPaneWidthPx: 403,
        chartViewportWidthPx: 1280,
        timelineStageWidthPx: 403 + 8 + 1280,
        legendPaneWidthPx: 0,
        stageWidthPx: 403 + 8 + 1280,
        timelineFrameHeightPx: 160 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      },
    },
    {
      desc: 'charge role badge width only to the topmost matched row of a highlight group',
      // Row 1 ('test-pod', layer 1) receives the badge: leftContent (5+4+54+12+56+80 = 211) + 121 + 4 = 336.
      // Row 2 ('test-pod-alpha-01', layer 2) has no badge: 278 + 8 + 4 = 290 <= 336 (would be 403 if charged).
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
        indexPaneWidthPx: 336,
        chartViewportWidthPx: 1280,
        timelineStageWidthPx: 336 + 8 + 1280,
        legendPaneWidthPx: 0,
        stageWidthPx: 336 + 8 + 1280,
        timelineFrameHeightPx: 160 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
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
    expect(resolveHorizontalStageGeometry(300, 0)).toEqual({
      indexPaneWidthPx: 300,
      chartLeftPx: 308,
      chartViewportWidthPx: 1280,
      timelineStageWidthPx: 1588,
      legendPaneWidthPx: 0,
      stageWidthPx: 1588,
    });
    expect(resolveHorizontalStageGeometry(300, 0, -50).legendPaneWidthPx).toBe(
      0,
    );
    expect(
      resolveHorizontalStageGeometry(300, 0, Number.NaN).legendPaneWidthPx,
    ).toBe(0);
    expect(
      resolveHorizontalStageGeometry(300, 0, Number.POSITIVE_INFINITY)
        .legendPaneWidthPx,
    ).toBe(0);

    const oversizedLegend = resolveHorizontalStageGeometry(
      MAX_INDEX_PANE_WIDTH_PX,
      0,
      2500,
    );
    const expectedTimelineStageWidthPx =
      MAX_INDEX_PANE_WIDTH_PX +
      TIMELINE_GUTTER_WIDTH_PX +
      MIN_CLAMPED_CHART_VIEWPORT_WIDTH_PX;
    expect(oversizedLegend).toEqual({
      indexPaneWidthPx: MAX_INDEX_PANE_WIDTH_PX,
      chartLeftPx: MAX_INDEX_PANE_WIDTH_PX + TIMELINE_GUTTER_WIDTH_PX,
      chartViewportWidthPx: MIN_CLAMPED_CHART_VIEWPORT_WIDTH_PX,
      timelineStageWidthPx: expectedTimelineStageWidthPx,
      legendPaneWidthPx: MAX_STAGE_WIDTH_PX - expectedTimelineStageWidthPx,
      stageWidthPx: MAX_STAGE_WIDTH_PX,
    });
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

  it('should compute non-overlapping right inset clearance for role badges and zero for empty labels', () => {
    expect(
      calculateRoleBadgeRowRightInsetPx('   ', fixedCharWidthMeasurer),
    ).toBe(0);
    expect(
      calculateRoleBadgeRowRightInsetPx('VICTIM · Pod', fixedCharWidthMeasurer),
    ).toBe(121);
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
