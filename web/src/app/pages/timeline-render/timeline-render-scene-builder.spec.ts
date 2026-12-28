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
  TimelineCalloutPlacement,
  TimelineConnectorStyle,
  TimelineExcerptKind,
  TimelineExcerptLineKind,
  TimelineMarkerStyle,
  TimelineResolvedPaletteColors,
  TimelineSpanLabelPlacement,
  TimelineSpanPattern,
} from 'src/app/common/schema/timeline-render-types';
import {
  TimelineRowStageBounds,
  VerticalStemSegment,
} from 'src/app/pages/timeline-render/types/timeline-render-scene.viewmodel';
import {
  EMPTY_TIMELINE_SCENE_LEGEND,
  TimelineLegendColumnLayout,
  TimelineSceneLegendViewModel,
} from 'src/app/pages/timeline-render/types/timeline-render-legend.viewmodel';
import {
  DEFAULT_REFERENCE_PALETTE_COLORS,
  DEFAULT_TIMELINE_PALETTE_COLORS,
  buildCaliperConnectorPath,
  buildConnectorViewModels,
  buildCurveConnectorPath,
  buildExcerptTetherSvgPath,
  buildMarkerViewModels,
  buildSpanViewModels,
  buildStepConnectorPath,
  buildTimelineSceneViewModel,
  collectMarkerVerticalStems,
  computeDeckGutterXs,
  computeStageRowLayout,
  createPaletteColorResolver,
  createStageTimeProjector,
  extractTimelineRowMetrics,
  extractVisibleRowEventTimesMs,
  findStemFreeSpanIntervals,
  layoutSpanHeaderChip,
  packMarkerLanes,
  resolveConnectorPathGeometry,
  resolveSceneHorizontalBounds,
  resolveSpanBoxGeometry,
  resolveSpanIsLabelAbove,
  resolveSpanVerticalBounds,
  resolveTargetReticleRadiusPx,
  selectVisibleAnnotations,
} from 'src/app/pages/timeline-render/timeline-render-scene-builder';
import {
  ExcerptDeckGridPreset,
  MAX_DECK_CARD_WIDTH_PX,
  MAX_FOUR_COL_CARD_WIDTH_PX,
  MAX_STAGE_WIDTH_PX,
  MIN_CHART_VIEWPORT_WIDTH_PX,
  MIN_INDEX_PANE_WIDTH_PX,
  TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
  TIMELINE_GUTTER_WIDTH_PX,
  TIMELINE_HEADER_HEIGHT_PX,
  TextWidthMeasurer,
} from 'src/app/pages/timeline-render/types/timeline-render-sizing';
import { HDRColor4, TimelineType } from 'src/app/store/domain/style';
import { StyleStore } from 'src/app/store/domain/style-store';
import { Timeline } from 'src/app/store/domain/timeline';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import { BASE_ROW_HEIGHT } from 'src/app/timeline/components/style-model';
import { PrincipalType } from 'src/app/utils/principal-util';

describe('extractTimelineRowMetrics', () => {
  const zeroColor: HDRColor4 = { r: 0, g: 0, b: 0, a: 1 };

  const makeTimelineType = (id: number, height: number): TimelineType => ({
    id,
    label: `type-${id}`,
    description: '',
    icon: '',
    backgroundColor: zeroColor,
    foregroundColor: zeroColor,
    typeChipBackgroundColor: zeroColor,
    typeChipForegroundColor: zeroColor,
    visible: true,
    sortPriority: 0,
    height,
  });

  it('uses overridden timeline heights from styleStore and falls back to element type height', () => {
    const styleStore = new StyleStore();
    styleStore.addTimelineTypes([makeTimelineType(1, 2)]);

    const timelines = [
      { id: 100, type: makeTimelineType(1, 1) },
      { id: 200, type: makeTimelineType(99, 1.5) },
    ] as unknown as readonly ReadonlyDomainElement<Timeline>[];

    expect(extractTimelineRowMetrics(timelines, styleStore)).toEqual([
      { id: 100, heightPx: 2 * BASE_ROW_HEIGHT },
      { id: 200, heightPx: 1.5 * BASE_ROW_HEIGHT },
    ]);

    const undefinedReturningStore = {
      severities: [],
      timelineTypes: [],
      getTimelineType: () => undefined,
    } as unknown as StyleStore;
    expect(
      extractTimelineRowMetrics(timelines, undefinedReturningStore),
    ).toEqual([
      { id: 100, heightPx: 1 * BASE_ROW_HEIGHT },
      { id: 200, heightPx: 1.5 * BASE_ROW_HEIGHT },
    ]);
  });
});

describe('buildTimelineSceneViewModel', () => {
  const defaultChartLeftPx = MIN_INDEX_PANE_WIDTH_PX + TIMELINE_GUTTER_WIDTH_PX;
  const defaultStageWidthPx = defaultChartLeftPx + MIN_CHART_VIEWPORT_WIDTH_PX;

  const sampleRows = [
    { id: 10, heightPx: 50 },
    { id: 20, heightPx: 50 },
    { id: 30, heightPx: 50 },
    { id: 40, heightPx: 50 },
  ];

  const triggerPalette: TimelineResolvedPaletteColors = {
    id: 'trigger',
    main: '#b45309',
    onMain: '#fafafa',
    soft: 'rgba(180, 83, 9, 0.13)',
    surface: '#f8eee6',
  };

  const victimPalette: TimelineResolvedPaletteColors = {
    id: 'victim',
    main: '#d32f2f',
    onMain: '#fafafa',
    soft: 'rgba(211, 47, 47, 0.13)',
    surface: '#fbeaea',
  };

  it('computes zero topBandHeightPx, baseline minimum width, and empty deck when overlay is null', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      overlay: null,
    });

    expect({
      indexPaneWidthPx: vm.indexPaneWidthPx,
      chartLeftPx: vm.chartLeftPx,
      chartViewportWidthPx: vm.chartViewportWidthPx,
      stageWidthPx: vm.stageWidthPx,
      topBandHeightPx: vm.topBandHeightPx,
      timelineFrameHeightPx: vm.timelineFrameHeightPx,
      stageHeightPx: vm.stageHeightPx,
      estimatedTotalHeightPx: vm.estimatedTotalHeightPx,
      hasOverlayItems: vm.hasOverlayItems,
      deckPreset: vm.deck.gridPreset,
    }).toEqual({
      indexPaneWidthPx: 300,
      chartLeftPx: 308,
      chartViewportWidthPx: 1280,
      stageWidthPx: defaultStageWidthPx,
      topBandHeightPx: 0,
      timelineFrameHeightPx: 260 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      stageHeightPx: 260 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      estimatedTotalHeightPx: 260 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
      hasOverlayItems: false,
      deckPreset: ExcerptDeckGridPreset.EMPTY,
    });
  });

  it('expands stage width horizontally with indexPaneWidthPx while preserving minimum chart viewport width', () => {
    interface WidthCase {
      readonly desc: string;
      readonly indexPaneWidthPx: number;
      readonly wantIndexPaneWidthPx: number;
      readonly wantChartLeftPx: number;
      readonly wantStageWidthPx: number;
    }

    const widthCases: readonly WidthCase[] = [
      {
        desc: 'clamps narrow index pane up to 300px minimum',
        indexPaneWidthPx: 180,
        wantIndexPaneWidthPx: 300,
        wantChartLeftPx: 308,
        wantStageWidthPx: 1588,
      },
      {
        desc: 'grows stage horizontally for wide index labels without shrinking 1280px chart viewport',
        indexPaneWidthPx: 480,
        wantIndexPaneWidthPx: 480,
        wantChartLeftPx: 488,
        wantStageWidthPx: 1768,
      },
      {
        desc: 'caps pathological index pane width at 1200px',
        indexPaneWidthPx: 1600,
        wantIndexPaneWidthPx: 1200,
        wantChartLeftPx: 1208,
        wantStageWidthPx: 2488,
      },
    ];

    for (const tc of widthCases) {
      const vm = buildTimelineSceneViewModel({
        indexPaneWidthPx: tc.indexPaneWidthPx,
        viewportLeftTimeMs: 1_000_000,
        pixelsPerMs: 0.01,
        rows: sampleRows,
        overlay: {
          markers: [
            {
              id: 'm1',
              badge: '1',
              label: 'Event',
              style: TimelineMarkerStyle.PIN,
              paletteId: 'default',
              timeMs: 1_020_000,
              timeLabel: '00:17:00',
              timelineId: 10,
            },
          ],
        },
      });

      expect({
        indexPaneWidthPx: vm.indexPaneWidthPx,
        chartLeftPx: vm.chartLeftPx,
        chartViewportWidthPx: vm.chartViewportWidthPx,
        stageWidthPx: vm.stageWidthPx,
        stemX: vm.markers[0].stemX,
      })
        .withContext(tc.desc)
        .toEqual({
          indexPaneWidthPx: tc.wantIndexPaneWidthPx,
          chartLeftPx: tc.wantChartLeftPx,
          chartViewportWidthPx: 1280,
          stageWidthPx: tc.wantStageWidthPx,
          stemX: tc.wantChartLeftPx + 200,
        });
    }
  });

  it('staggers overlapping marker pills into separate top-band lanes and resolves named and default-reference palettes', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      overlay: {
        palette: [victimPalette],
        markers: [
          {
            id: 'm1',
            badge: '1',
            label: 'Node NotReady transition',
            style: TimelineMarkerStyle.PIN,
            paletteId: 'victim',
            timeMs: 1_020_000,
            timeLabel: '00:17:00',
            timelineId: 20,
            revisionIndex: 1,
          },
          {
            id: 'm2',
            badge: 'ALERT',
            label: 'External alert fired',
            style: TimelineMarkerStyle.REFERENCE,
            paletteId: 'default-reference',
            timeMs: 1_021_000,
            timeLabel: '00:17:01',
          },
        ],
      },
    });

    // Two nearby markers overlap horizontally and pack into 2 lanes -> 2 * 30 + 12 = 72px topBandHeightPx.
    expect(vm.topBandHeightPx).toBe(72);
    expect(vm.markers.length).toBe(2);
    expect(vm.markers[0].pillTopPx).toBe(6);
    expect(vm.markers[0].colors).toEqual(victimPalette);
    expect(vm.markers[1].pillTopPx).toBe(36);
    expect(vm.markers[1].colors).toEqual(DEFAULT_REFERENCE_PALETTE_COLORS);
    // Row 20 starts at 72 (band) + 60 (header) + 50 (row 10) = 182, center = 207.
    expect(vm.markers[0].hasTargetDot).toBe(true);
    expect(vm.markers[0].dotY).toBe(207);
    expect(vm.markers[0].stemX).toBe(defaultChartLeftPx + 200);
    // Reference marker extends to full stageHeightPx (72 + 260 = 332).
    expect(vm.markers[1].hasTargetDot).toBe(false);
    expect(vm.markers[1].stemTopPx + vm.markers[1].stemHeightPx).toBe(
      vm.stageHeightPx,
    );
  });

  it('scopes spans vertically to target rows, skips unrendered row-scoped spans, and clamps right-edge minimum width', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      overlay: {
        palette: [triggerPalette],
        spans: [
          {
            id: 'sp-scoped',
            label: 'Silent kubelet gap',
            startTimeMs: 1_010_000,
            endTimeMs: 1_040_000,
            durationLabel: '30s',
            timelineIds: [20, 30],
            pattern: TimelineSpanPattern.HATCHED,
            paletteId: 'trigger',
          },
          {
            id: 'sp-unrendered',
            label: 'Hidden row span',
            startTimeMs: 1_010_000,
            endTimeMs: 1_040_000,
            durationLabel: '30s',
            timelineIds: [999],
            pattern: TimelineSpanPattern.SOLID,
            paletteId: 'trigger',
          },
          {
            id: 'sp-right-edge',
            label: 'Edge spike',
            startTimeMs: 1_128_000,
            endTimeMs: 1_128_100,
            durationLabel: '100ms',
            pattern: TimelineSpanPattern.SOLID,
            paletteId: 'trigger',
          },
        ],
      },
    });

    expect(vm.spans.length).toBe(2);
    expect(vm.spans[0]).toEqual({
      id: 'sp-scoped',
      headerText: 'Silent kubelet gap (30s)',
      pattern: TimelineSpanPattern.HATCHED,
      paletteId: 'trigger',
      colors: triggerPalette,
      isRowScoped: true,
      isLabelAbove: false,
      showCornerBrackets: true,
      coincidentLeft: false,
      coincidentRight: false,
      labelLeftPx: 6,
      chipStageLeftPx: defaultChartLeftPx + 106,
      chipStageTopPx: TIMELINE_HEADER_HEIGHT_PX + 56,
      chipMaxWidthPx: 288,
      leftPx: defaultChartLeftPx + 100,
      topPx: TIMELINE_HEADER_HEIGHT_PX + 52,
      widthPx: 300,
      heightPx: 96,
    });
    expect(vm.spans[1].id).toBe('sp-right-edge');
    expect(vm.spans[1].leftPx).toBe(defaultStageWidthPx - 4);
    expect(vm.spans[1].widthPx).toBe(4);
  });

  // Merges contiguous highlights, deduplicates IDs, splits labels into the left gutter, and emits dimmed background row masks.
  it('merges contiguous row highlights, deduplicates repeated IDs, and emits dimmed background row masks', () => {
    const fixedMeasurer: TextWidthMeasurer = (text: string) => text.length * 7;
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      measureText: fixedMeasurer,
      overlay: {
        palette: [victimPalette],
        rowHighlights: [
          {
            id: 'rh-1',
            roleLabel: 'VICTIM · Pod',
            timelineIds: [20, 20, 30],
            paletteId: 'victim',
          },
        ],
        dimUnlistedRows: true,
      },
    });

    expect(vm.leftGutterWidthPx).toBe(91);
    expect(vm.showLeftGutterHeaderLabel).toBe(true);
    expect(vm.indexPaneWidthPx).toBe(300);
    expect(vm.chartLeftPx).toBe(399);
    expect(vm.rowHighlights).toEqual([
      {
        id: 'rh-1-run-0',
        roleLabel: 'VICTIM · Pod',
        labelTitle: 'VICTIM',
        labelSubtitle: 'Pod',
        paletteId: 'victim',
        colors: victimPalette,
        topPx: 110,
        heightPx: 100,
        isCompact: false,
        bracketDepth: 0,
        bracketLeftPx: 79,
        bracketWidthPx: 10,
        cardColumnIndex: 0,
        cardLeftPx: 6,
        cardTopPx: 144,
        cardWidthPx: 67,
        cardHeightPx: 32,
        stemLeftPx: 73,
        stemTopPx: 159,
        stemWidthPx: 6,
        indexBandLeftPx: 91,
        indexBandWidthPx: 300,
      },
    ]);
    expect(vm.dimmedRowMasks).toEqual([
      { id: 'dim-mask-0', topPx: 60, heightPx: 50 },
      { id: 'dim-mask-1', topPx: 210, heightPx: 50 },
    ]);
  });

  // Emits a narrow rail-only highlight with zeroed card and stem stage coordinates when roleLabel contains only whitespace.
  it('emits rail-only row highlights with zeroed card and stem coordinates for whitespace role labels', () => {
    const fixedMeasurer: TextWidthMeasurer = (text: string) => text.length * 7;

    const whitespaceVm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      measureText: fixedMeasurer,
      overlay: {
        rowHighlights: [
          {
            id: 'rh-blank',
            roleLabel: '   ',
            timelineIds: [10],
            paletteId: 'default',
          },
        ],
      },
    });

    expect(whitespaceVm.leftGutterWidthPx).toBe(18);
    expect(whitespaceVm.showLeftGutterHeaderLabel).toBe(false);
    expect(whitespaceVm.rowHighlights).toEqual([
      {
        id: 'rh-blank-run-0',
        roleLabel: '',
        labelTitle: '',
        labelSubtitle: '',
        paletteId: 'default',
        colors: DEFAULT_TIMELINE_PALETTE_COLORS,
        topPx: 60,
        heightPx: 50,
        isCompact: false,
        bracketDepth: 0,
        bracketLeftPx: 6,
        bracketWidthPx: 10,
        cardColumnIndex: -1,
        cardLeftPx: 0,
        cardTopPx: 0,
        cardWidthPx: 0,
        cardHeightPx: 0,
        stemLeftPx: 0,
        stemTopPx: 0,
        stemWidthPx: 0,
        indexBandLeftPx: 18,
        indexBandWidthPx: 300,
      },
    ]);
    expect(whitespaceVm.dimmedRowMasks).toEqual([]);
  });

  // Handles multi-lane nesting, non-contiguous unlabeled secondary runs, dimUnlistedRows: false, and shifts all chart coordinates by leftGutterWidthPx.
  it('supports multi-lane stacking, non-contiguous runs, opt-out dimming, and shifted chartLeftPx alignment across overlays', () => {
    const fixedMeasurer: TextWidthMeasurer = (text: string) => text.length * 7;
    const baseOverlay = {
      palette: [triggerPalette, victimPalette],
      markers: [
        {
          id: 'm1',
          badge: '1',
          label: 'Trigger',
          style: TimelineMarkerStyle.PIN,
          paletteId: 'trigger',
          timeMs: 1_020_000,
          timeLabel: '00:17:00',
          timelineId: 20,
        },
      ],
      spans: [
        {
          id: 'sp1',
          label: 'Window',
          startTimeMs: 1_010_000,
          endTimeMs: 1_040_000,
          durationLabel: '30s',
          timelineIds: [20],
          pattern: TimelineSpanPattern.SOLID,
          paletteId: 'trigger',
        },
      ],
      connectors: [
        {
          id: 'c1',
          style: TimelineConnectorStyle.STEP,
          paletteId: 'victim',
          fromTimeMs: 1_020_000,
          fromTimelineId: 20,
          toTimeMs: 1_040_000,
          toTimelineId: 40,
        },
      ],
      callouts: [
        {
          id: 'cal1',
          label: 'Impact',
          placement: TimelineCalloutPlacement.RIGHT,
          paletteId: 'victim',
          timeMs: 1_040_000,
          timelineId: 40,
        },
      ],
      excerpts: [
        {
          id: 'ex1',
          kind: TimelineExcerptKind.LOG,
          badge: 'E1',
          paletteId: 'trigger',
          timeMs: 1_020_000,
          timeLabel: '00:17:00',
          timelineId: 20,
          resourcePath: 'pod/default/a',
          title: 'Log',
          subtitle: '',
          lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'fail' }],
        },
      ],
    };

    const baseVm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      measureText: fixedMeasurer,
      overlay: baseOverlay,
    });
    const shiftedVm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      measureText: fixedMeasurer,
      overlay: {
        ...baseOverlay,
        dimUnlistedRows: false,
        rowHighlights: [
          {
            id: 'outer',
            roleLabel: 'GROUP · All',
            timelineIds: [10, 20, 30],
            paletteId: 'trigger',
          },
          {
            id: 'split',
            roleLabel: 'SPLIT · Pod',
            timelineIds: [20, 40],
            paletteId: 'victim',
          },
        ],
      },
    });

    const shiftPx = shiftedVm.leftGutterWidthPx;
    expect(shiftPx).toBe(93);
    expect(shiftedVm.dimmedRowMasks).toEqual([]);
    expect(
      shiftedVm.rowHighlights.map((rh) => ({
        id: rh.id,
        bracketDepth: rh.bracketDepth,
        cardColumnIndex: rh.cardColumnIndex,
        labelTitle: rh.labelTitle,
        labelSubtitle: rh.labelSubtitle,
      })),
    ).toEqual([
      {
        id: 'outer-run-0',
        bracketDepth: 1,
        cardColumnIndex: 0,
        labelTitle: 'GROUP',
        labelSubtitle: 'All',
      },
      {
        id: 'split-run-0',
        bracketDepth: 0,
        cardColumnIndex: 0,
        labelTitle: 'SPLIT',
        labelSubtitle: 'Pod',
      },
      {
        id: 'split-run-1',
        bracketDepth: 0,
        cardColumnIndex: 0,
        labelTitle: 'SPLIT',
        labelSubtitle: 'Pod',
      },
    ]);
    expect(shiftedVm.chartLeftPx - baseVm.chartLeftPx).toBe(shiftPx);
    expect(shiftedVm.markers[0].stemX - baseVm.markers[0].stemX).toBe(shiftPx);
    expect(shiftedVm.spans[0].leftPx - baseVm.spans[0].leftPx).toBe(shiftPx);
    expect(
      shiftedVm.connectors[0].labelCenterX - baseVm.connectors[0].labelCenterX,
    ).toBe(shiftPx);
    expect(shiftedVm.callouts[0].anchorX - baseVm.callouts[0].anchorX).toBe(
      shiftPx,
    );
    expect(
      shiftedVm.excerptPins[0].anchorX - baseVm.excerptPins[0].anchorX,
    ).toBe(shiftPx);
  });

  it('flips auto callouts, skips unrendered targets, orients vertical step arrows, and synchronizes deck cards', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      overlay: {
        palette: [triggerPalette, victimPalette],
        callouts: [
          {
            id: 'cal-right-edge',
            label: 'Container killed near right border',
            placement: TimelineCalloutPlacement.AUTO,
            dashed: true,
            paletteId: 'trigger',
            timeMs: 1_125_000,
            timelineId: 30,
          },
          {
            id: 'cal-unrendered',
            label: 'Hidden target',
            placement: TimelineCalloutPlacement.RIGHT,
            paletteId: 'trigger',
            timeMs: 1_020_000,
            timelineId: 999,
          },
        ],
        connectors: [
          {
            id: 'conn-curve',
            badge: '1',
            label: '+10s',
            style: TimelineConnectorStyle.CURVE,
            paletteId: 'victim',
            fromTimeMs: 1_010_000,
            fromTimelineId: 10,
            toTimeMs: 1_020_000,
            toTimelineId: 30,
          },
          {
            id: 'conn-caliper',
            label: '15s',
            style: TimelineConnectorStyle.CALIPER,
            paletteId: 'trigger',
            fromTimeMs: 1_020_000,
            fromTimelineId: 20,
            toTimeMs: 1_035_000,
            toTimelineId: 20,
          },
          {
            id: 'conn-step-vertical',
            style: TimelineConnectorStyle.STEP,
            paletteId: 'victim',
            fromTimeMs: 1_025_000,
            fromTimelineId: 10,
            toTimeMs: 1_025_000,
            toTimelineId: 30,
          },
          {
            id: 'conn-zero',
            style: TimelineConnectorStyle.CURVE,
            paletteId: 'victim',
            fromTimeMs: 1_025_000,
            fromTimelineId: 10,
            toTimeMs: 1_025_000,
            toTimelineId: 10,
          },
          {
            id: 'conn-unrendered',
            style: TimelineConnectorStyle.CURVE,
            paletteId: 'victim',
            fromTimeMs: 1_010_000,
            fromTimelineId: 10,
            toTimeMs: 1_020_000,
            toTimelineId: 999,
          },
        ],
        excerpts: [
          {
            id: 'ex-1',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'victim',
            timeMs: 1_010_000,
            timeLabel: '00:16:50',
            timelineId: 10,
            resourcePath: 'node · test-node-1',
            title: 'Patch · Resource exists',
            subtitle: '+1 / -1 · 2 diff lines',
            logTimestamp: '2026-10-01T00:16:50.123456789Z',
            insertId: 'audit-node-1-rev2',
            revisionIndex: 2,
            lines: [
              {
                kind: TimelineExcerptLineKind.DELETED,
                oldLineNum: 12,
                text: 'status: True',
              },
              {
                kind: TimelineExcerptLineKind.ADDED,
                newLineNum: 12,
                text: 'status: False',
                parts: [
                  { text: 'status: ' },
                  { text: 'False', calloutId: 'c1' },
                ],
              },
            ],
            note: 'Node readiness flipped to False',
          },
          {
            id: 'ex-2',
            kind: TimelineExcerptKind.LOG,
            badge: 'E2',
            paletteId: 'trigger',
            timeMs: 1_030_000,
            timeLabel: '00:17:10',
            timelineId: 30,
            resourcePath: 'pod · default/test-pod-0',
            title: 'k8s-event · Warning',
            subtitle: '5 lines',
            logTimestamp: '2026-10-01T00:17:10Z',
            logId: 42,
            lines: [
              {
                kind: TimelineExcerptLineKind.OMITTED,
                text: '5 lines omitted',
                omitted: 5,
              },
            ],
          },
        ],
      },
    });

    expect(vm.callouts.length).toBe(1);
    expect(vm.callouts[0].cardLeftPx + vm.callouts[0].cardWidthPx).toBeLessThan(
      vm.callouts[0].anchorX,
    );
    expect(vm.connectors.map((c) => c.hasArrowHead)).toEqual([
      true,
      false,
      true,
      false,
    ]);
    // Vertical downward STEP arrow tip is at y=185 (row 30 center), with base points above at y=177.
    expect(vm.connectors[2].arrowHeadPoints).toBe(
      '558,185 553.5,177 562.5,177',
    );
    expect(vm.deck.gridPreset).toBe(ExcerptDeckGridPreset.COLS_2);
    expect(vm.deck.tethers[0].cardAnchorX).toBeLessThan(
      vm.deck.tethers[1].cardAnchorX,
    );
    expect(vm.excerptPins[0].colors).toEqual(victimPalette);
    expect(vm.deck.cards[0].colors).toEqual(victimPalette);
    expect(vm.deck.cards[0].hasQueryMetadata).toBe(true);
    expect(vm.deck.cards[0].logTimestamp).toBe(
      '2026-10-01T00:16:50.123456789Z',
    );
    expect(vm.deck.cards[0].insertId).toBe('audit-node-1-rev2');
    expect(vm.deck.cards[1].colors).toEqual(triggerPalette);
    expect(vm.deck.cards[1].insertId).toBe('');
    expect(vm.deck.cards.map((c) => c.actionLabel)).toEqual([
      'Open Diff',
      'Open Log',
    ]);
    expect(vm.deck.cards.map((c) => c.kindLabel)).toEqual(['DIFF', 'LOG']);
    expect(vm.estimatedTotalHeightPx).toBeGreaterThan(vm.stageHeightPx);
  });

  it('builds manifest excerpt cards with MANIFEST kindLabel, Open Manifest actionLabel, and 1-based YAML line numbers', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      overlay: {
        excerpts: [
          {
            id: 'ex-manifest',
            kind: TimelineExcerptKind.MANIFEST,
            badge: 'SPEC',
            paletteId: 'default',
            timeMs: 1_020_000,
            timeLabel: '00:17:00',
            timelineId: 20,
            resourcePath: 'horizontalpodautoscaler · default/frontend-hpa',
            title: 'Manifest · Resource exists',
            subtitle: '29 lines',
            revisionIndex: 0,
            logId: 7,
            lines: [
              {
                kind: TimelineExcerptLineKind.CONTEXT,
                newLineNum: 13,
                text: '        averageUtilization: 40',
                parts: [
                  { text: '        ' },
                  { text: 'averageUtilization: 40', calloutId: 'c1' },
                ],
              },
            ],
            note: 'Static target utilization threshold',
          },
        ],
      },
    });

    expect(vm.deck.cards.length).toBe(1);
    expect(vm.deck.cards[0].kind).toBe(TimelineExcerptKind.MANIFEST);
    expect(vm.deck.cards[0].kindLabel).toBe('MANIFEST');
    expect(vm.deck.cards[0].actionLabel).toBe('Open Manifest');
    expect(vm.deck.cards[0].lines[0].gutterNew).toBe('13');
    expect(vm.deck.cards[0].jumpTarget).toEqual({
      timelineId: 20,
      revisionIndex: 0,
      logId: 7,
    });
  });

  // Maps optional backend ancestor flags onto ExcerptLineViewModel.isAncestor while defaulting omitted flags to false.
  it('propagates ancestor flag onto formatted excerpt line view models', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      overlay: {
        excerpts: [
          {
            id: 'ex-ancestor',
            kind: TimelineExcerptKind.MANIFEST,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_020_000,
            timeLabel: '00:17:00',
            timelineId: 20,
            resourcePath: 'pod · default/web-1',
            title: 'Manifest · Resource exists',
            subtitle: '12 lines',
            lines: [
              {
                kind: TimelineExcerptLineKind.CONTEXT,
                newLineNum: 6,
                text: 'spec:',
                ancestor: true,
              },
              {
                kind: TimelineExcerptLineKind.CONTEXT,
                newLineNum: 7,
                text: '  nodeName: gke-node-1',
                parts: [
                  { text: '  ' },
                  { text: 'nodeName: gke-node-1', calloutId: 'c1' },
                ],
              },
            ],
          },
        ],
      },
    });

    expect(vm.deck.cards[0].lines.map((l) => l.isAncestor)).toEqual([
      true,
      false,
    ]);
  });

  // Attaches underline-only callouts to line parts while excluding them from labeledCallouts, and resolves overridden callout palette colors.
  it('maps excerpt callouts onto line parts and excludes underline-only callouts from labeledCallouts', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      overlay: {
        palette: [victimPalette, triggerPalette],
        excerpts: [
          {
            id: 'ex-callouts',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'victim',
            timeMs: 1_020_000,
            timeLabel: '00:17:00',
            timelineId: 20,
            resourcePath: 'deployment · default/web',
            title: 'Patch · Resource exists',
            subtitle: '+1 / -1 · 2 diff lines',
            callouts: [
              {
                id: 'c1',
                lineIndex: 0,
                label: 'Scaled up',
                paletteId: 'trigger',
              },
              {
                id: 'c2',
                lineIndex: 0,
                paletteId: 'victim',
              },
            ],
            lines: [
              {
                kind: TimelineExcerptLineKind.ADDED,
                newLineNum: 12,
                text: '  replicas: 5',
                parts: [
                  { text: '  ' },
                  { text: 'replicas', calloutId: 'c2' },
                  { text: ': ' },
                  { text: '5', calloutId: 'c1' },
                ],
              },
            ],
          },
        ],
      },
    });

    const line = vm.deck.cards[0].lines[0];
    expect(line.parts[0].callout).toBeNull();
    expect(line.parts[1].callout?.id).toBe('c2');
    expect(line.parts[1].callout?.colors).toEqual(victimPalette);
    expect(line.parts[3].callout?.id).toBe('c1');
    expect(line.parts[3].callout?.colors).toEqual(triggerPalette);
    expect(line.labeledCallouts).toEqual([
      {
        id: 'c1',
        label: 'Scaled up',
        paletteId: 'trigger',
        colors: triggerPalette,
      },
    ]);
  });

  // Renders all 7 excerpt cards across 3 rows under GRID_3_COLS and routes row-2 and row-3 tethers through vertical gutters.
  it('renders all 7 deck cards across 3 rows under the 3-column grid preset without a 6-card cap', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      overlay: {
        excerpts: Array.from({ length: 7 }, (_, i) => ({
          id: `ex-${i}`,
          kind: TimelineExcerptKind.LOG,
          badge: `E${i + 1}`,
          paletteId: 'default',
          timeMs: 1_005_000 + i * 5_000,
          timeLabel: '00:16:45',
          timelineId: 10,
          resourcePath: 'pod · p',
          title: 'log',
          subtitle: '1 line',
          lines: [{ kind: TimelineExcerptLineKind.CONTEXT, text: 'err' }],
        })),
      },
    });

    expect(vm.deck.gridPreset).toBe(ExcerptDeckGridPreset.GRID_3_COLS);
    expect(vm.deck.cards.length).toBe(7);
    expect(vm.excerptPins.length).toBe(7);
    expect(vm.deck.tethers.slice(0, 3).map((t) => t.cardAnchorY)).toEqual([
      32, 32, 32,
    ]);
    for (const secondRowTether of vm.deck.tethers.slice(3, 6)) {
      expect(secondRowTether.cardAnchorY).toBeGreaterThan(32);
      expect(secondRowTether.jointCenterY).toBe(
        secondRowTether.cardAnchorY - 2,
      );
      expect(
        secondRowTether.svgPath.endsWith(
          `${secondRowTether.cardAnchorX} ${secondRowTether.cardAnchorY}`,
        ),
      ).toBe(true);
    }
    const thirdRowTether = vm.deck.tethers[6];
    expect(thirdRowTether.gridRowIndex).toBe(2);
    expect(thirdRowTether.cardAnchorY).toBeGreaterThan(
      vm.deck.tethers[3].cardAnchorY,
    );
    expect(thirdRowTether.jointCenterY).toBe(thirdRowTether.cardAnchorY - 2);
    expect(
      thirdRowTether.svgPath.endsWith(
        `${thirdRowTether.cardAnchorX} ${thirdRowTether.cardAnchorY}`,
      ),
    ).toBe(true);
  });

  // Parses non-empty principal strings onto excerpt card ViewModels and returns null for empty or omitted principals.
  it('parses principal metadata on diff and manifest cards while leaving empty principals null', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      overlay: {
        excerpts: [
          {
            id: 'ex-diff',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_010_000,
            timeLabel: '00:16:50',
            timelineId: 10,
            resourcePath: 'node · gke-node-1',
            principal: 'system:node:gke-node-1',
            title: 'Patch · Resource exists',
            subtitle: '+1 / -1 · 2 diff lines',
            lines: [{ kind: TimelineExcerptLineKind.ADDED, text: 'a: 1' }],
          },
          {
            id: 'ex-manifest',
            kind: TimelineExcerptKind.MANIFEST,
            badge: 'E2',
            paletteId: 'default',
            timeMs: 1_015_000,
            timeLabel: '00:16:55',
            timelineId: 10,
            resourcePath: 'deployment · default/web',
            principal: 'alice@example.com',
            title: 'Manifest · Resource exists',
            subtitle: '10 lines',
            lines: [{ kind: TimelineExcerptLineKind.CONTEXT, text: 'a: 1' }],
          },
          {
            id: 'ex-log',
            kind: TimelineExcerptKind.LOG,
            badge: 'E3',
            paletteId: 'default',
            timeMs: 1_020_000,
            timeLabel: '00:17:00',
            timelineId: 10,
            resourcePath: 'pod · default/web-0',
            principal: '   ',
            title: 'k8s-event · Warning',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'OOM' }],
          },
        ],
      },
    });

    expect(vm.deck.cards.map((c) => c.principal)).toEqual([
      {
        type: PrincipalType.Node,
        full: 'system:node:gke-node-1',
        short: 'gke-node-1',
      },
      {
        type: PrincipalType.User,
        full: 'alice@example.com',
        short: 'alice@example.com',
      },
      null,
    ]);
  });

  // Returns an empty deck and no pins when a precomputed deckPlan reports zero columns despite non-empty excerpts.
  it('returns an empty deck when deckPlan has zero columns', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: 300,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      deckPlan: {
        preset: ExcerptDeckGridPreset.EMPTY,
        columns: 0,
        requiredDeckWidthPx: 0,
      },
      overlay: {
        excerpts: [
          {
            id: 'ex-ignored',
            kind: TimelineExcerptKind.LOG,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_010_000,
            timeLabel: '00:16:50',
            timelineId: 10,
            resourcePath: 'pod · default/web-0',
            title: 'k8s-event · Warning',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'OOM' }],
          },
        ],
      },
    });

    expect(vm.excerptPins).toEqual([]);
    expect(vm.deck).toEqual({
      gridPreset: ExcerptDeckGridPreset.EMPTY,
      columns: 0,
      tetherStripHeightPx: 0,
      estimatedHeightPx: 0,
      tethers: [],
      cards: [],
    });
  });

  it('expands stage width horizontally for wide evidence deck cards and falls back to 2x2 when 4 columns exceed 4096px', () => {
    const fixedMeasurer: TextWidthMeasurer = (text: string) => text.length * 7;
    const makeLogCard = (id: string, index: number, lineText: string) => ({
      id,
      kind: TimelineExcerptKind.LOG,
      badge: `E${index + 1}`,
      paletteId: 'default',
      timeMs: 1_010_000 + index * 5_000,
      timeLabel: '00:16:50',
      timelineId: 10,
      resourcePath: 'pod · test-pod-0',
      title: 'container-log',
      subtitle: '1 line',
      lines: [{ kind: TimelineExcerptLineKind.CONTEXT, text: lineText }],
    });

    // 4 cards (even with long lines) stay on a single unobstructed COLS_4 horizontal row capped at MAX_FOUR_COL_CARD_WIDTH_PX per card.
    const wantFourColWidth = 24 + 4 * MAX_FOUR_COL_CARD_WIDTH_PX + 36;
    const fourColVm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      measureText: fixedMeasurer,
      overlay: {
        excerpts: [
          makeLogCard('e1', 0, 'a'.repeat(100)),
          makeLogCard('e2', 1, 'ok'),
          makeLogCard('e3', 2, 'ok'),
          makeLogCard('e4', 3, 'ok'),
        ],
      },
    });
    expect({
      gridPreset: fourColVm.deck.gridPreset,
      columns: fourColVm.deck.columns,
      indexPaneWidthPx: fourColVm.indexPaneWidthPx,
      stageWidthPx: fourColVm.stageWidthPx,
      chartViewportWidthPx: fourColVm.chartViewportWidthPx,
    }).toEqual({
      gridPreset: ExcerptDeckGridPreset.COLS_4,
      columns: 4,
      indexPaneWidthPx: 300,
      stageWidthPx: wantFourColWidth,
      chartViewportWidthPx: wantFourColWidth - 308,
    });
    expect(fourColVm.deck.tethers.every((t) => t.cardAnchorY === 32)).toBe(
      true,
    );

    // 5 wide cards wrap to GRID_3_COLS (3 columns x multi-row) and route wrapped-row tethers through vertical inter-card gutters.
    const threeColWrappedVm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      measureText: fixedMeasurer,
      overlay: {
        excerpts: [
          makeLogCard('e1', 0, 'w'.repeat(200)),
          makeLogCard('e2', 1, 'ok'),
          makeLogCard('e3', 2, 'ok'),
          makeLogCard('e4', 3, 'ok'),
          makeLogCard('e5', 4, 'ok'),
        ],
      },
    });
    const wantThreeColWrappedWidth = 24 + 3 * MAX_DECK_CARD_WIDTH_PX + 24;
    expect({
      gridPreset: threeColWrappedVm.deck.gridPreset,
      columns: threeColWrappedVm.deck.columns,
      stageWidthPx: threeColWrappedVm.stageWidthPx,
      chartViewportWidthPx: threeColWrappedVm.chartViewportWidthPx,
    }).toEqual({
      gridPreset: ExcerptDeckGridPreset.GRID_3_COLS,
      columns: 3,
      stageWidthPx: wantThreeColWrappedWidth,
      chartViewportWidthPx: wantThreeColWrappedWidth - 308,
    });
    expect(threeColWrappedVm.stageWidthPx).toBeLessThanOrEqual(
      MAX_STAGE_WIDTH_PX,
    );
    expect(threeColWrappedVm.deck.tethers[0].cardAnchorY).toBe(32);
    expect(threeColWrappedVm.deck.tethers[1].cardAnchorY).toBe(32);
    expect(threeColWrappedVm.deck.tethers[2].cardAnchorY).toBe(32);
    expect(threeColWrappedVm.deck.tethers[3].cardAnchorY).toBeGreaterThan(32);
    expect(threeColWrappedVm.deck.tethers[4].cardAnchorY).toBe(
      threeColWrappedVm.deck.tethers[3].cardAnchorY,
    );
    expect(threeColWrappedVm.deck.tethers[3].svgPath).toContain(' Q ');
    expect(threeColWrappedVm.deck.tethers[4].svgPath).toContain(' Q ');
  });

  it('disambiguates coinciding span boundaries, slides labels into stem-free sub-intervals, and suppresses brackets on narrow spans', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      overlay: {
        palette: [triggerPalette, victimPalette],
        markers: [
          {
            id: 'm-start',
            badge: '1',
            label: 'Outage began',
            style: TimelineMarkerStyle.PIN,
            paletteId: 'victim',
            timeMs: 1_010_000,
            timeLabel: '00:16:50',
            timelineId: 30,
          },
          {
            id: 'm-mid',
            badge: '2',
            label: 'Mid-span alert',
            style: TimelineMarkerStyle.REFERENCE,
            paletteId: 'trigger',
            timeMs: 1_018_000,
            timeLabel: '00:16:58',
          },
          {
            id: 'm-end',
            badge: '3',
            label: 'Recovered',
            style: TimelineMarkerStyle.PIN,
            paletteId: 'trigger',
            timeMs: 1_040_000,
            timeLabel: '00:17:20',
            timelineId: 30,
          },
        ],
        spans: [
          {
            id: 'sp-coinciding',
            label: 'Outage window',
            startTimeMs: 1_010_000,
            endTimeMs: 1_040_000,
            durationLabel: '30s',
            timelineIds: [20, 30],
            pattern: TimelineSpanPattern.SOLID,
            paletteId: 'victim',
          },
          {
            id: 'sp-clear',
            label: 'Recovery window',
            startTimeMs: 1_050_000,
            endTimeMs: 1_080_000,
            durationLabel: '30s',
            pattern: TimelineSpanPattern.OUTLINE,
            paletteId: 'trigger',
          },
          {
            id: 'sp-narrow',
            label: 'Tiny spike',
            startTimeMs: 1_090_000,
            endTimeMs: 1_091_000,
            durationLabel: '1s',
            pattern: TimelineSpanPattern.SOLID,
            paletteId: 'trigger',
          },
        ],
      },
    });

    // sp-coinciding starts at m-start (local 0), crosses m-mid (local 80), and ends at m-end (local 300).
    // Label slides past m-mid to local 86 so no vertical stem crosses the text.
    expect(vm.spans[0].showCornerBrackets).toBe(true);
    expect(vm.spans[0].coincidentLeft).toBe(true);
    expect(vm.spans[0].coincidentRight).toBe(true);
    expect(vm.spans[0].labelLeftPx).toBe(86);
    expect(vm.spans[0].chipStageLeftPx).toBe(vm.spans[0].leftPx + 86);
    expect(vm.spans[0].chipMaxWidthPx).toBe(204);

    // sp-clear has no coinciding or crossing stems -> labelLeftPx stays at 6.
    expect(vm.spans[1].showCornerBrackets).toBe(true);
    expect(vm.spans[1].coincidentLeft).toBe(false);
    expect(vm.spans[1].coincidentRight).toBe(false);
    expect(vm.spans[1].labelLeftPx).toBe(6);
    expect(vm.spans[1].chipMaxWidthPx).toBe(288);

    // sp-narrow has width 10px (< 20px) -> corner brackets are suppressed.
    expect(vm.spans[2].widthPx).toBe(10);
    expect(vm.spans[2].showCornerBrackets).toBe(false);
    expect(vm.spans[2].labelLeftPx).toBe(6);
  });

  it('places compact single-row span labels above the box without overlapping side-by-side chips or stems and omits duration when hideDuration is true', () => {
    const compactRows = [
      { id: 100, heightPx: 25 },
      { id: 200, heightPx: 25 },
    ];
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: compactRows,
      overlay: {
        palette: [triggerPalette, victimPalette],
        markers: [
          {
            id: 'm-transition',
            badge: '1',
            label: 'HPA target dropped',
            style: TimelineMarkerStyle.PIN,
            paletteId: 'victim',
            timeMs: 1_016_000,
            timeLabel: '01:56:00',
            timelineId: 100,
          },
        ],
        spans: [
          // Passed in reverse chronological order to verify right-to-left neighbor clamping preserves input order.
          {
            id: 'sp-after',
            label: 'averageUtilization: 1 ~ 2%',
            startTimeMs: 1_016_000,
            endTimeMs: 1_040_000,
            durationLabel: '24s',
            timelineIds: [100],
            pattern: TimelineSpanPattern.SOLID,
            hideDuration: true,
            paletteId: 'victim',
          },
          {
            id: 'sp-before',
            label: 'averageUtilization: 20 ~ 27%',
            startTimeMs: 1_004_000,
            endTimeMs: 1_015_000,
            durationLabel: '11s',
            timelineIds: [100],
            pattern: TimelineSpanPattern.OUTLINE,
            hideDuration: true,
            paletteId: 'trigger',
          },
          {
            id: 'sp-other-row-inside',
            label: 'Explicit inside override',
            startTimeMs: 1_004_000,
            endTimeMs: 1_040_000,
            durationLabel: '36s',
            timelineIds: [200],
            pattern: TimelineSpanPattern.OUTLINE,
            labelPlacement: TimelineSpanLabelPlacement.INSIDE,
            paletteId: 'trigger',
          },
        ],
      },
    });

    expect(vm.spans.map((s) => s.id)).toEqual([
      'sp-after',
      'sp-before',
      'sp-other-row-inside',
    ]);
    const [afterSpan, beforeSpan, insideSpan] = vm.spans;

    // Both single-row spans (heightPx = 21 < 44) auto-resolve to above-box placement and omit (duration).
    expect(beforeSpan.isLabelAbove).toBe(true);
    expect(beforeSpan.headerText).toBe('averageUtilization: 20 ~ 27%');
    expect(beforeSpan.chipStageTopPx).toBe(beforeSpan.topPx - 21);
    // Even on row index 0, chipStageTopPx sits below topBandHeightPx + 36 (ruler timestamp pills).
    expect(beforeSpan.chipStageTopPx).toBeGreaterThanOrEqual(
      vm.topBandHeightPx + 36,
    );

    // afterSpan starts at marker m-transition (1_016_000 -> stemX = defaultChartLeftPx + 160), so its above-chip shifts +6px past the stem.
    expect(afterSpan.isLabelAbove).toBe(true);
    expect(afterSpan.headerText).toBe('averageUtilization: 1 ~ 2%');
    expect(afterSpan.labelLeftPx).toBe(6);
    expect(afterSpan.chipStageLeftPx).toBe(afterSpan.leftPx + 6);

    // beforeSpan clamps its chipMaxWidthPx against afterSpan.chipStageLeftPx - 6 so the two adjacent chips never collide.
    expect(beforeSpan.labelLeftPx).toBe(0);
    expect(beforeSpan.chipStageLeftPx).toBe(beforeSpan.leftPx);
    expect(
      beforeSpan.chipStageLeftPx + beforeSpan.chipMaxWidthPx,
    ).toBeLessThanOrEqual(afterSpan.chipStageLeftPx - 6);

    // Explicit inside placement keeps the chip inside row 200 and preserves duration suffix when hideDuration is omitted.
    expect(insideSpan.isLabelAbove).toBe(false);
    expect(insideSpan.headerText).toBe('Explicit inside override (36s)');
    expect(insideSpan.chipStageTopPx).toBeGreaterThan(insideSpan.topPx);
  });

  it('excludes markers and spans strictly outside the visible viewport time range', () => {
    const marker = (id: string, timeMs: number) => ({
      id,
      badge: '1',
      label: id,
      style: TimelineMarkerStyle.PIN,
      paletteId: 'default',
      timeMs,
      timeLabel: '00:16:39',
    });
    const span = (id: string, startTimeMs: number, endTimeMs: number) => ({
      id,
      label: id,
      startTimeMs,
      endTimeMs,
      durationLabel: '1s',
      pattern: TimelineSpanPattern.SOLID,
      paletteId: 'default',
    });
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: sampleRows,
      overlay: {
        markers: [marker('m-before', 999_999), marker('m-after', 1_128_001)],
        spans: [
          span('sp-before', 950_000, 999_000),
          span('sp-after', 1_128_001, 1_140_000),
        ],
      },
    });

    expect(vm.markers).toEqual([]);
    expect(vm.spans).toEqual([]);
    expect(vm.topBandHeightPx).toBe(0);
    expect(vm.hasOverlayItems).toBe(false);
  });

  it('retains boundary markers at exact viewEndTimeMs under non-power-of-two pixelsPerMs rounding', () => {
    const startTimeMs = 1_000_000;
    const durationMs = 49_000;
    const endTimeMs = startTimeMs + durationMs;
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: startTimeMs,
      pixelsPerMs: MIN_CHART_VIEWPORT_WIDTH_PX / durationMs,
      rows: sampleRows,
      overlay: {
        markers: [
          {
            id: 'm-right-boundary',
            badge: '1',
            label: 'Exact right boundary',
            style: TimelineMarkerStyle.PIN,
            paletteId: 'default',
            timeMs: endTimeMs,
            timeLabel: '00:17:29',
            timelineId: 10,
          },
        ],
      },
    });

    expect(vm.markers.map((m) => m.id)).toEqual(['m-right-boundary']);
    expect(vm.markers[0].stemX).toBe(defaultStageWidthPx);
  });

  it('increases estimated deck height when clamped card columns wrap long log lines', () => {
    const fixedMeasurer: TextWidthMeasurer = (text: string) => text.length * 7;
    const buildWithLine = (lineText: string) =>
      buildTimelineSceneViewModel({
        indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
        viewportLeftTimeMs: 1_000_000,
        pixelsPerMs: 0.01,
        rows: sampleRows,
        measureText: fixedMeasurer,
        overlay: {
          excerpts: [
            {
              id: 'e1',
              kind: TimelineExcerptKind.LOG,
              badge: 'E1',
              paletteId: 'default',
              timeMs: 1_010_000,
              timeLabel: '00:16:50',
              timelineId: 10,
              resourcePath: 'pod · test-pod-0',
              title: 'container-log',
              subtitle: '1 line',
              lines: [
                { kind: TimelineExcerptLineKind.CONTEXT, text: lineText },
              ],
            },
            {
              id: 'e2',
              kind: TimelineExcerptKind.LOG,
              badge: 'E2',
              paletteId: 'default',
              timeMs: 1_020_000,
              timeLabel: '00:17:00',
              timelineId: 10,
              resourcePath: 'pod · test-pod-0',
              title: 'container-log',
              subtitle: '1 line',
              lines: [{ kind: TimelineExcerptLineKind.CONTEXT, text: 'ok' }],
            },
          ],
        },
      });

    const singleLineVm = buildWithLine('short line');
    const wrappedLineVm = buildWithLine('w'.repeat(200));
    expect(wrappedLineVm.deck.estimatedHeightPx).toBeGreaterThan(
      singleLineVm.deck.estimatedHeightPx,
    );
  });

  // Constrains overlays to timelineStageWidthPx, extends excerpt drop stems to match a taller right-side legend, and ignores measuredLegendHeightPx when the legend is hidden.
  it('isolates markers, spans, and callouts strictly within timelineStageWidthPx and extends excerpt drop stems when a short timeline has a taller right-side legend', () => {
    const tallTwoColLegend: TimelineSceneLegendViewModel = {
      columnLayout: TimelineLegendColumnLayout.TWO_COLUMN,
      paneWidthPx: 464,
      estimatedHeightPx: 320,
      hasEvents: true,
      severities: [],
      filterMatchKey: null,
      cards: [],
      leftColumnCards: [],
      rightColumnCards: [],
    };

    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 50 }],
      legend: tallTwoColLegend,
      measuredLegendHeightPx: 360,
      overlay: {
        markers: [
          {
            id: 'm-ref-right',
            badge: 'R',
            label: 'Right edge reference marker',
            style: TimelineMarkerStyle.REFERENCE,
            paletteId: 'default-reference',
            timeMs: 1_128_000,
            timeLabel: '00:18:48',
          },
        ],
        spans: [
          {
            id: 'sp-full-right',
            label: 'Edge span',
            startTimeMs: 1_127_900,
            endTimeMs: 1_128_000,
            durationLabel: '100ms',
            pattern: TimelineSpanPattern.SOLID,
            paletteId: 'default',
          },
        ],
        callouts: [
          {
            id: 'cal-right',
            label: 'Right edge callout that must not bleed into legend',
            placement: TimelineCalloutPlacement.RIGHT,
            paletteId: 'default',
            timeMs: 1_127_500,
            timelineId: 10,
          },
        ],
        excerpts: [
          {
            id: 'ex-short',
            kind: TimelineExcerptKind.LOG,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_050_000,
            timeLabel: '00:17:30',
            timelineId: 10,
            resourcePath: 'pod/default/short-pod',
            title: 'k8s_event',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.CONTEXT, text: 'Started' }],
          },
        ],
      },
    });
    const hiddenLegendVm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 50 }],
      legend: EMPTY_TIMELINE_SCENE_LEGEND,
      measuredLegendHeightPx: 400,
      overlay: null,
    });

    expect(vm.timelineStageWidthPx).toBe(1588);
    expect(vm.legendPaneWidthPx).toBe(464);
    expect(vm.stageWidthPx).toBe(1588 + 464);

    // Marker pill, span box, and callout card all stay inside timelineStageWidthPx (1588px).
    expect(
      vm.markers[0].pillLeftPx + vm.markers[0].pillWidthPx,
    ).toBeLessThanOrEqual(vm.timelineStageWidthPx);
    expect(vm.spans[0].leftPx + vm.spans[0].widthPx).toBeLessThanOrEqual(
      vm.timelineStageWidthPx,
    );
    expect(
      vm.callouts[0].cardLeftPx + vm.callouts[0].cardWidthPx,
    ).toBeLessThanOrEqual(vm.timelineStageWidthPx);

    // 1 marker lane -> topBandHeightPx = 42, 1 row (50px) -> timelineFrameHeightPx = 110 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX -> timelineStageHeightPx = 164.
    // Measured legend height is 360 -> stageHeightPx = 42 + 360 = 402.
    expect(vm.timelineStageHeightPx).toBe(
      42 + 110 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
    );
    expect(vm.stageHeightPx).toBe(42 + 360);
    // Reference marker and full-stage span stay scoped to timelineStageHeightPx (164), while excerpt drop stem reaches stageHeightPx (402).
    expect(vm.markers[0].dotY).toBe(vm.timelineStageHeightPx);
    expect(vm.spans[0].topPx + vm.spans[0].heightPx).toBe(
      vm.timelineStageHeightPx,
    );
    expect(vm.excerptPins[0].stemTopPx + vm.excerptPins[0].stemHeightPx).toBe(
      vm.stageHeightPx,
    );

    // Ignores stale measuredLegendHeightPx when the legend panel is hidden (legendPaneWidthPx === 0).
    expect(hiddenLegendVm.legendPaneWidthPx).toBe(0);
    expect(hiddenLegendVm.stageHeightPx).toBe(
      hiddenLegendVm.timelineStageHeightPx,
    );
  });
});

describe('resolveSceneHorizontalBounds', () => {
  it('clamps indexPaneWidthPx below minimum up to MIN_INDEX_PANE_WIDTH_PX', () => {
    const bounds = resolveSceneHorizontalBounds(150);
    expect(bounds.indexPaneWidthPx).toBe(MIN_INDEX_PANE_WIDTH_PX);
    expect(bounds.chartLeftPx).toBe(
      MIN_INDEX_PANE_WIDTH_PX + TIMELINE_GUTTER_WIDTH_PX,
    );
    expect(bounds.chartViewportWidthPx).toBe(MIN_CHART_VIEWPORT_WIDTH_PX);
    expect(bounds.stageWidthPx).toBe(
      MIN_INDEX_PANE_WIDTH_PX +
        TIMELINE_GUTTER_WIDTH_PX +
        MIN_CHART_VIEWPORT_WIDTH_PX,
    );
  });

  it('clamps indexPaneWidthPx above 1200 down to 1200', () => {
    const bounds = resolveSceneHorizontalBounds(2000);
    expect(bounds.indexPaneWidthPx).toBe(1200);
    expect(bounds.chartLeftPx).toBe(1200 + TIMELINE_GUTTER_WIDTH_PX);
  });

  it('handles non-finite values by defaulting to MIN_INDEX_PANE_WIDTH_PX', () => {
    const bounds = resolveSceneHorizontalBounds(Number.NaN);
    expect(bounds.indexPaneWidthPx).toBe(MIN_INDEX_PANE_WIDTH_PX);
  });

  it('caps total stageWidthPx at MAX_STAGE_WIDTH_PX', () => {
    const bounds = resolveSceneHorizontalBounds(1200);
    expect(bounds.stageWidthPx).toBeLessThanOrEqual(MAX_STAGE_WIDTH_PX);
  });

  // Adds leftGutterWidthPx to chartLeftPx and preserves indexPaneWidthPx.
  it('shifts chartLeftPx when leftGutterWidthPx is positive', () => {
    const bounds = resolveSceneHorizontalBounds(300, 0, 0, 96);

    expect(bounds.leftGutterWidthPx).toBe(96);
    expect(bounds.indexPaneWidthPx).toBe(300);
    expect(bounds.chartLeftPx).toBe(404);
  });
});

describe('createStageTimeProjector', () => {
  it('maps viewportLeftTimeMs to chartLeftPx and clamps sub-viewport times', () => {
    const project = createStageTimeProjector(10_000, 308, 1000, 0.5);
    expect(project(10_000)).toBe(308);
    expect(project(10_100)).toBe(358);
    // Before viewportLeftTimeMs: clamps to chartLeftPx.
    expect(project(9_000)).toBe(308);
    // Far past viewport right: clamps to chartLeftPx + chartViewportWidthPx.
    expect(project(20_000)).toBe(1308);
  });

  it('falls back to 0 pixelsPerMs when non-finite or non-positive value is supplied', () => {
    const project = createStageTimeProjector(10_000, 308, 1000, -1);
    expect(project(15_000)).toBe(308);
  });
});

describe('selectVisibleAnnotations', () => {
  const testMarker = (id: string, timeMs: number) => ({
    id,
    badge: 'M',
    label: id,
    style: TimelineMarkerStyle.PIN,
    paletteId: 'default',
    timeMs,
    timeLabel: '00:00:00',
  });
  const testSpan = (id: string, startMs: number, endMs: number) => ({
    id,
    label: id,
    startTimeMs: startMs,
    endTimeMs: endMs,
    durationLabel: '',
    pattern: TimelineSpanPattern.SOLID,
    paletteId: 'default',
  });

  it('filters annotations to those intersecting the visible chart viewport', () => {
    const overlay = {
      markers: [
        testMarker('m-before', 5_000),
        testMarker('m-inside', 15_000),
        testMarker('m-after', 30_000),
      ],
      spans: [
        testSpan('sp-before', 1_000, 5_000),
        testSpan('sp-straddle', 8_000, 12_000),
        testSpan('sp-inside', 14_000, 16_000),
        testSpan('sp-after', 25_000, 28_000),
      ],
    };
    const visible = selectVisibleAnnotations(overlay, 10_000, 1000, 0.1);
    // Viewport: [10_000, 10_000 + 1000 / 0.1 = 20_000].
    expect(visible.markers.map((m) => m.id)).toEqual(['m-inside']);
    expect(visible.spans.map((s) => s.id)).toEqual([
      'sp-straddle',
      'sp-inside',
    ]);
  });

  it('returns all annotations when pixelsPerMs is zero or non-positive', () => {
    const overlay = {
      markers: [testMarker('m1', 100)],
      spans: [testSpan('sp1', 50, 150)],
    };
    const visible = selectVisibleAnnotations(overlay, 10_000, 1000, 0);
    expect(visible.markers.length).toBe(1);
    expect(visible.spans.length).toBe(1);
  });
});

describe('packMarkerLanes', () => {
  it('returns zero lanes and empty list when markers array is empty', () => {
    const packed = packMarkerLanes([], 1500, (t) => t);
    expect(packed.laneCount).toBe(0);
    expect(packed.items).toEqual([]);
  });

  it('packs distant markers into lane 0 and overlapping markers into lane 1', () => {
    const markers = [
      {
        id: 'm1',
        badge: '1',
        label: 'First',
        style: TimelineMarkerStyle.PIN,
        paletteId: 'default',
        timeMs: 100,
        timeLabel: '00:01',
      },
      {
        id: 'm2',
        badge: '2',
        label: 'Second Overlapping',
        style: TimelineMarkerStyle.PIN,
        paletteId: 'default',
        timeMs: 110,
        timeLabel: '00:02',
      },
      {
        id: 'm3',
        badge: '3',
        label: 'Third Far',
        style: TimelineMarkerStyle.PIN,
        paletteId: 'default',
        timeMs: 2000,
        timeLabel: '00:30',
      },
    ];
    // Projector spreads timeMs directly to x coordinate.
    const packed = packMarkerLanes(markers, 3000, (t) => t);
    expect(packed.items.length).toBe(3);
    expect(packed.items[0].laneIndex).toBe(0);
    expect(packed.items[1].laneIndex).toBe(1);
    expect(packed.items[2].laneIndex).toBe(0);
    expect(packed.laneCount).toBe(2);
  });
});

describe('computeStageRowLayout', () => {
  it('computes layout geometry and row bounds with zero topBandHeightPx when laneCount is 0', () => {
    const rows = [
      { id: 1, heightPx: 40 },
      { id: 2, heightPx: 60 },
    ];
    const layout = computeStageRowLayout(rows, 0);
    expect(layout.topBandHeightPx).toBe(0);
    expect(layout.timelineFrameHeightPx).toBe(
      TIMELINE_HEADER_HEIGHT_PX + 40 + 60 + TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
    );
    expect(layout.stageHeightPx).toBe(layout.timelineFrameHeightPx);
    expect(layout.rowBoundsList.length).toBe(2);
    expect(layout.rowBoundsById.get(1)).toEqual({
      index: 0,
      id: 1,
      topPx: TIMELINE_HEADER_HEIGHT_PX,
      bottomPx: TIMELINE_HEADER_HEIGHT_PX + 40,
      centerPx: TIMELINE_HEADER_HEIGHT_PX + 20,
      heightPx: 40,
    });
    expect(layout.rowBoundsById.get(2)).toEqual({
      index: 1,
      id: 2,
      topPx: TIMELINE_HEADER_HEIGHT_PX + 40,
      bottomPx: TIMELINE_HEADER_HEIGHT_PX + 100,
      centerPx: TIMELINE_HEADER_HEIGHT_PX + 70,
      heightPx: 60,
    });
  });

  it('allocates 30px per marker lane plus 12px padding when laneCount is positive', () => {
    const rows = [{ id: 1, heightPx: 50 }];
    const layout = computeStageRowLayout(rows, 3);
    // 3 * 30 + 12 = 102px.
    expect(layout.topBandHeightPx).toBe(102);
    expect(layout.rowBoundsById.get(1)?.topPx).toBe(
      102 + TIMELINE_HEADER_HEIGHT_PX,
    );
  });
});

describe('createPaletteColorResolver', () => {
  it('resolves color from provided palette or returns fallback', () => {
    const customPalette: TimelineResolvedPaletteColors = {
      id: 'custom',
      main: '#ff0000',
      onMain: '#ffffff',
      soft: 'rgba(255,0,0,0.1)',
      surface: '#fff0f0',
    };
    const resolver = createPaletteColorResolver([customPalette]);
    expect(resolver('custom')).toBe(customPalette);
    expect(resolver('unknown')).toBe(DEFAULT_TIMELINE_PALETTE_COLORS);
    expect(resolver('unknown', DEFAULT_REFERENCE_PALETTE_COLORS)).toBe(
      DEFAULT_REFERENCE_PALETTE_COLORS,
    );
  });
});

describe('buildMarkerViewModels', () => {
  const rowBoundsMap = new Map<number, TimelineRowStageBounds>([
    [
      10,
      {
        index: 0,
        id: 10,
        topPx: 100,
        bottomPx: 150,
        centerPx: 125,
        heightPx: 50,
      },
    ],
  ]);
  const defaultColors = DEFAULT_TIMELINE_PALETTE_COLORS;
  const resolver = () => defaultColors;

  // Constructs a PIN marker with a continuous drop stem from the pill bottom to the target reticle rim.
  it('constructs PIN marker with target dot at target row center', () => {
    const placements = [
      {
        marker: {
          id: 'm-pin',
          badge: '1',
          label: 'Pin Event',
          timeLabel: '00:01',
          style: TimelineMarkerStyle.PIN,
          paletteId: 'default',
          timeMs: 1000,
          timelineId: 10,
        },
        laneIndex: 0,
        pillLeftPx: 50,
        pillWidthPx: 120,
        stemX: 110,
      },
    ];

    const markers = buildMarkerViewModels(
      placements,
      500,
      rowBoundsMap,
      resolver,
    );

    expect(markers.length).toBe(1);
    expect(markers[0].hasTargetDot).toBe(true);
    expect(markers[0].dotY).toBe(125);
    expect(markers[0].reticleRadiusPx).toBe(17.5);
    expect(markers[0].stemTopPx).toBe(30);
    expect(markers[0].stemHeightPx).toBe(77.5);
    expect(markers[0].jumpTarget).toEqual({
      timelineId: 10,
      revisionIndex: undefined,
      logId: undefined,
    });
  });

  // Constructs a REFERENCE marker with a continuous drop stem from the lane-1 pill bottom to the stage bottom.
  it('constructs REFERENCE marker with stem extending to full stage height', () => {
    const placements = [
      {
        marker: {
          id: 'm-ref',
          badge: 'REF',
          label: 'Alert',
          timeLabel: '00:02',
          style: TimelineMarkerStyle.REFERENCE,
          paletteId: 'default-reference',
          timeMs: 1000,
        },
        laneIndex: 1,
        pillLeftPx: 50,
        pillWidthPx: 120,
        stemX: 110,
      },
    ];

    const markers = buildMarkerViewModels(
      placements,
      500,
      rowBoundsMap,
      resolver,
    );

    expect(markers.length).toBe(1);
    expect(markers[0].hasTargetDot).toBe(false);
    expect(markers[0].dotY).toBe(500);
    expect(markers[0].stemTopPx).toBe(60);
    expect(markers[0].stemHeightPx).toBe(440);
    expect(markers[0].jumpTarget).toBeNull();
  });
});

describe('collectMarkerVerticalStems', () => {
  it('extracts vertical segments for markers with positive stemHeightPx', () => {
    const markers = [
      {
        id: 'm1',
        badge: '1',
        label: 'A',
        timeLabel: '00:01',
        style: TimelineMarkerStyle.PIN,
        paletteId: 'default',
        colors: DEFAULT_TIMELINE_PALETTE_COLORS,
        pillLeftPx: 10,
        pillTopPx: 6,
        pillWidthPx: 100,
        pillHeightPx: 24,
        stemX: 60,
        stemTopPx: 30,
        stemHeightPx: 150,
        hasTargetDot: true,
        dotY: 180,
        reticleRadiusPx: 12,
        jumpTarget: null,
      },
      {
        id: 'm2',
        badge: '2',
        label: 'B',
        timeLabel: '00:02',
        style: TimelineMarkerStyle.PIN,
        paletteId: 'default',
        colors: DEFAULT_TIMELINE_PALETTE_COLORS,
        pillLeftPx: 120,
        pillTopPx: 6,
        pillWidthPx: 100,
        pillHeightPx: 24,
        stemX: 170,
        stemTopPx: 30,
        stemHeightPx: 0,
        hasTargetDot: false,
        dotY: 30,
        reticleRadiusPx: 0,
        jumpTarget: null,
      },
    ];
    const stems = collectMarkerVerticalStems(markers);
    expect(stems).toEqual([{ x: 60, topPx: 30, bottomPx: 180 }]);
  });
});

describe('resolveSpanVerticalBounds', () => {
  const rowBoundsMap = new Map<number, TimelineRowStageBounds>([
    [
      10,
      {
        index: 0,
        id: 10,
        topPx: 100,
        bottomPx: 140,
        centerPx: 120,
        heightPx: 40,
      },
    ],
    [
      20,
      {
        index: 1,
        id: 20,
        topPx: 140,
        bottomPx: 170,
        centerPx: 155,
        heightPx: 30,
      },
    ],
  ]);

  it('spans full stage when timelineIds is omitted', () => {
    const span = {
      id: 'sp1',
      label: 'Full',
      startTimeMs: 100,
      endTimeMs: 200,
      durationLabel: '',
      pattern: TimelineSpanPattern.SOLID,
      paletteId: 'default',
    };
    const bounds = resolveSpanVerticalBounds(span, 60, 400, rowBoundsMap);
    expect(bounds).toEqual({
      topPx: 60,
      bottomPx: 400,
      heightPx: 340,
      isRowScoped: false,
    });
  });

  it('applies 2px inset when union of target rows has raw height >= 20', () => {
    const span = {
      id: 'sp2',
      label: 'Scoped',
      startTimeMs: 100,
      endTimeMs: 200,
      durationLabel: '100ms',
      timelineIds: [10, 20],
      pattern: TimelineSpanPattern.SOLID,
      paletteId: 'default',
    };
    // minTop: 100, maxBottom: 170 -> rawHeight: 70 >= 20 -> 2px inset.
    const bounds = resolveSpanVerticalBounds(span, 60, 400, rowBoundsMap);
    expect(bounds).toEqual({
      topPx: 102,
      bottomPx: 168,
      heightPx: 66,
      isRowScoped: true,
    });
  });

  it('returns null when target row IDs are unmapped in rowBoundsMap', () => {
    const span = {
      id: 'sp-missing',
      label: 'Missing',
      startTimeMs: 100,
      endTimeMs: 200,
      durationLabel: '',
      timelineIds: [999],
      pattern: TimelineSpanPattern.SOLID,
      paletteId: 'default',
    };
    expect(resolveSpanVerticalBounds(span, 60, 400, rowBoundsMap)).toBeNull();
  });
});

describe('resolveSpanBoxGeometry', () => {
  const vertical = {
    topPx: 100,
    bottomPx: 200,
    heightPx: 100,
    isRowScoped: true,
  };
  const toStageX = (t: number) => t;

  it('computes left and width, setting showCornerBrackets when width >= 20', () => {
    const span = {
      id: 'sp1',
      label: 'Wide',
      startTimeMs: 300,
      endTimeMs: 350,
      durationLabel: '50ms',
      pattern: TimelineSpanPattern.SOLID,
      paletteId: 'default',
    };
    const box = resolveSpanBoxGeometry(span, 100, 1000, vertical, toStageX, []);
    expect(box.leftPx).toBe(300);
    expect(box.widthPx).toBe(50);
    expect(box.showCornerBrackets).toBe(true);
    expect(box.coincidentLeft).toBe(false);
    expect(box.coincidentRight).toBe(false);
  });

  it('detects coincidentLeft and coincidentRight when vertical stem matches edge within 3px', () => {
    const span = {
      id: 'sp2',
      label: 'Coincident',
      startTimeMs: 300,
      endTimeMs: 400,
      durationLabel: '100ms',
      pattern: TimelineSpanPattern.SOLID,
      paletteId: 'default',
    };
    const stems: readonly VerticalStemSegment[] = [
      { x: 302, topPx: 50, bottomPx: 250 },
      { x: 399, topPx: 50, bottomPx: 250 },
    ];
    const box = resolveSpanBoxGeometry(
      span,
      100,
      1000,
      vertical,
      toStageX,
      stems,
    );
    expect(box.coincidentLeft).toBe(true);
    expect(box.coincidentRight).toBe(true);
  });
});

describe('findStemFreeSpanIntervals', () => {
  it('sorts local stem Xs ascending and splits intervals around clearance gaps', () => {
    // Unsorted stems at local +50 and +20.
    const stems: readonly VerticalStemSegment[] = [
      { x: 150, topPx: 10, bottomPx: 50 },
      { x: 120, topPx: 10, bottomPx: 50 },
    ];
    // Span starts at leftPx = 100.
    // minLocalLeft = 6, maxLocalRight = 100.
    // Stems at local X = 20 and local X = 50.
    // Stem 20 creates exclusion [14, 26].
    // Stem 50 creates exclusion [44, 56].
    // Intervals: [6, 14], [26, 44], [56, 100].
    const intervals = findStemFreeSpanIntervals(stems, 100, 0, 60, 6, 100);
    expect(intervals).toEqual([
      { start: 6, end: 14 },
      { start: 26, end: 44 },
      { start: 56, end: 100 },
    ]);
  });
});

describe('resolveSpanIsLabelAbove', () => {
  const baseSpan = {
    id: 'sp',
    label: 'Metric',
    startTimeMs: 100,
    endTimeMs: 200,
    durationLabel: '100ms',
    pattern: TimelineSpanPattern.OUTLINE,
    paletteId: 'default',
  };

  it('resolves auto to above for compact row-scoped spans with headroom and inside for tall or full-height spans', () => {
    expect(
      resolveSpanIsLabelAbove(baseSpan, {
        topPx: 62,
        bottomPx: 83,
        heightPx: 21,
        isRowScoped: true,
      }),
    ).toBe(true);

    expect(
      resolveSpanIsLabelAbove(baseSpan, {
        topPx: 62,
        bottomPx: 108,
        heightPx: 46,
        isRowScoped: true,
      }),
    ).toBe(false);

    expect(
      resolveSpanIsLabelAbove(baseSpan, {
        topPx: 60,
        bottomPx: 260,
        heightPx: 200,
        isRowScoped: false,
      }),
    ).toBe(false);

    // Falls back to inside under auto if synthetic topPx has insufficient stage clearance above.
    expect(
      resolveSpanIsLabelAbove(baseSpan, {
        topPx: 12,
        bottomPx: 33,
        heightPx: 21,
        isRowScoped: true,
      }),
    ).toBe(false);
  });

  it('respects explicit above and inside overrides and height/headroom boundaries under auto', () => {
    expect(
      resolveSpanIsLabelAbove(
        { ...baseSpan, labelPlacement: TimelineSpanLabelPlacement.ABOVE },
        { topPx: 60, bottomPx: 260, heightPx: 200, isRowScoped: false },
      ),
    ).toBe(true);

    expect(
      resolveSpanIsLabelAbove(
        { ...baseSpan, labelPlacement: TimelineSpanLabelPlacement.INSIDE },
        { topPx: 62, bottomPx: 83, heightPx: 21, isRowScoped: true },
      ),
    ).toBe(false);

    // 44px hits the compact threshold ceiling and stays inside; 43px with 23px top clearance goes above; 22px falls back inside.
    expect(
      resolveSpanIsLabelAbove(baseSpan, {
        topPx: 62,
        bottomPx: 106,
        heightPx: 44,
        isRowScoped: true,
      }),
    ).toBe(false);
    expect(
      resolveSpanIsLabelAbove(baseSpan, {
        topPx: 23,
        bottomPx: 66,
        heightPx: 43,
        isRowScoped: true,
      }),
    ).toBe(true);
    expect(
      resolveSpanIsLabelAbove(baseSpan, {
        topPx: 22,
        bottomPx: 65,
        heightPx: 43,
        isRowScoped: true,
      }),
    ).toBe(false);
  });
});

describe('layoutSpanHeaderChip', () => {
  const vertical = {
    topPx: 100,
    bottomPx: 200,
    heightPx: 100,
    isRowScoped: true,
  };
  const compactVertical = {
    topPx: 100,
    bottomPx: 121,
    heightPx: 21,
    isRowScoped: true,
  };
  const defaultBounds = {
    chartLeftPx: 100,
    stageWidthPx: 1000,
  };

  it('formats headerText with durationLabel and places chip at minLocalLeft when clear', () => {
    const span = {
      id: 'sp1',
      label: 'Gap',
      durationLabel: '10s',
      startTimeMs: 100,
      endTimeMs: 300,
      pattern: TimelineSpanPattern.SOLID,
      paletteId: 'default',
    };
    const box = {
      leftPx: 200,
      widthPx: 150,
      showCornerBrackets: true,
      coincidentLeft: false,
      coincidentRight: false,
    };
    const chip = layoutSpanHeaderChip(span, box, vertical, [], defaultBounds);
    expect(chip.headerText).toBe('Gap (10s)');
    expect(chip.isLabelAbove).toBe(false);
    expect(chip.labelLeftPx).toBe(6);
    expect(chip.chipStageLeftPx).toBe(206);
    expect(chip.chipStageTopPx).toBe(104);
  });

  it('shifts label past coincident left edge stem to avoid overlapping line', () => {
    const span = {
      id: 'sp2',
      label: 'Coincident Gap',
      startTimeMs: 100,
      endTimeMs: 300,
      durationLabel: '',
      pattern: TimelineSpanPattern.SOLID,
      paletteId: 'default',
    };
    const box = {
      leftPx: 200,
      widthPx: 150,
      showCornerBrackets: true,
      coincidentLeft: true,
      coincidentRight: false,
    };
    const chip = layoutSpanHeaderChip(span, box, vertical, [], defaultBounds);
    expect(chip.labelLeftPx).toBe(14);
    expect(chip.chipStageLeftPx).toBe(214);
  });

  it('uses measured chip width (+14 chrome) and 48px box-width threshold when shifting inside chips', () => {
    const chipMeasurer: TextWidthMeasurer = (text) => text.length * 5.4;
    // 10-char label -> measuredChipWidthPx = ceil(10 * 5.4 + 14) = 68.
    // Stem at local +70 leaves [6, 64] (width 58) and [76, 144] (width 68), so chip must jump to +76.
    const span = {
      id: 'sp-est',
      label: '0123456789',
      durationLabel: '',
      startTimeMs: 200,
      endTimeMs: 350,
      pattern: TimelineSpanPattern.SOLID,
      paletteId: 'default',
    };
    const box = {
      leftPx: 200,
      widthPx: 150,
      showCornerBrackets: true,
      coincidentLeft: false,
      coincidentRight: false,
    };
    const stemAt70: readonly VerticalStemSegment[] = [
      { x: 270, topPx: 50, bottomPx: 200 },
    ];
    expect(
      layoutSpanHeaderChip(
        span,
        box,
        vertical,
        stemAt70,
        defaultBounds,
        chipMeasurer,
      ).labelLeftPx,
    ).toBe(76);

    // First interval [6, 74] matches measuredChipWidthPx (68) exactly while later intervals [86, 194] and [206, 294] remain unclipped.
    const exactEarlierFitStems: readonly VerticalStemSegment[] = [
      { x: 280, topPx: 50, bottomPx: 200 },
      { x: 400, topPx: 50, bottomPx: 200 },
    ];
    expect(
      layoutSpanHeaderChip(
        span,
        { ...box, widthPx: 300 },
        vertical,
        exactEarlierFitStems,
        defaultBounds,
        chipMeasurer,
      ).labelLeftPx,
    ).toBe(6);

    // Box width 47 stays at minLocalLeft (6), whereas width 48 enables both coincidentLeft indentation (14) and interior stem jumping (+21 for 'A').
    const shortSpan = { ...span, label: 'A' };
    const stemAt215: readonly VerticalStemSegment[] = [
      { x: 215, topPx: 50, bottomPx: 200 },
    ];
    expect(
      layoutSpanHeaderChip(
        shortSpan,
        { ...box, widthPx: 47, coincidentLeft: true },
        vertical,
        [],
        defaultBounds,
        chipMeasurer,
      ).labelLeftPx,
    ).toBe(6);
    expect(
      layoutSpanHeaderChip(
        shortSpan,
        { ...box, widthPx: 48, coincidentLeft: true },
        vertical,
        [],
        defaultBounds,
        chipMeasurer,
      ).labelLeftPx,
    ).toBe(14);
    expect(
      layoutSpanHeaderChip(
        shortSpan,
        { ...box, widthPx: 47 },
        vertical,
        stemAt215,
        defaultBounds,
        chipMeasurer,
      ).labelLeftPx,
    ).toBe(6);
    expect(
      layoutSpanHeaderChip(
        shortSpan,
        { ...box, widthPx: 48 },
        vertical,
        stemAt215,
        defaultBounds,
        chipMeasurer,
      ).labelLeftPx,
    ).toBe(21);
  });

  it('places above-box chip directly above narrow box, extends maxWidth into open right space, and slides past stems in the above band', () => {
    const span = {
      id: 'sp-above',
      label: 'averageUtilization: 20 ~ 27%',
      durationLabel: '3m',
      hideDuration: true,
      startTimeMs: 200,
      endTimeMs: 260,
      timelineIds: [10],
      pattern: TimelineSpanPattern.OUTLINE,
      paletteId: 'default',
    };
    const narrowBox = {
      leftPx: 200,
      widthPx: 60,
      showCornerBrackets: true,
      coincidentLeft: false,
      coincidentRight: false,
    };
    // Stem crosses the external above-band [79, 98] at x = 220 (local +20), while open space extends to 1000.
    const stems: readonly VerticalStemSegment[] = [
      { x: 220, topPx: 30, bottomPx: 120 },
    ];
    const chip = layoutSpanHeaderChip(
      span,
      narrowBox,
      compactVertical,
      stems,
      defaultBounds,
    );
    expect(chip.headerText).toBe('averageUtilization: 20 ~ 27%');
    expect(chip.isLabelAbove).toBe(true);
    expect(chip.chipStageTopPx).toBe(79);
    // Slides to local +26 (stage 226) to clear stem at 220 while remaining anchored over [200, 260].
    expect(chip.labelLeftPx).toBe(26);
    expect(chip.chipStageLeftPx).toBe(226);
    expect(chip.chipMaxWidthPx).toBe(1000 - 6 - 226);

    // Stem starting in the lower half of the above-band [79, 98] (topPx=90) must still deflect the chip.
    const lowAboveBandStem: readonly VerticalStemSegment[] = [
      { x: 220, topPx: 90, bottomPx: 120 },
    ];
    expect(
      layoutSpanHeaderChip(
        span,
        narrowBox,
        compactVertical,
        lowAboveBandStem,
        defaultBounds,
      ).labelLeftPx,
    ).toBe(26);
  });

  it('clamps above-box chips to horizontal stage bounds, respects maxAnchorLocalLeft, and handles tight ceilings', () => {
    const span = {
      id: 'sp-edge',
      label: '01234567890123', // 14 chars -> estimatedChipWidthPx = 89.
      durationLabel: '',
      startTimeMs: 100,
      endTimeMs: 160,
      timelineIds: [10],
      pattern: TimelineSpanPattern.OUTLINE,
      paletteId: 'default',
    };

    // Clamps left edge at chartLeftPx + 2 and right edge at stageWidthPx - 8.
    const leftEdgeChip = layoutSpanHeaderChip(
      span,
      {
        leftPx: 100,
        widthPx: 40,
        showCornerBrackets: true,
        coincidentLeft: false,
        coincidentRight: false,
      },
      compactVertical,
      [],
      defaultBounds,
    );
    expect(leftEdgeChip.chipStageLeftPx).toBe(102);

    const rightEdgeChip = layoutSpanHeaderChip(
      span,
      {
        leftPx: 996,
        widthPx: 4,
        showCornerBrackets: false,
        coincidentLeft: false,
        coincidentRight: false,
      },
      compactVertical,
      [],
      defaultBounds,
    );
    expect(rightEdgeChip.chipStageLeftPx).toBe(992);
    expect(rightEdgeChip.chipMaxWidthPx).toBe(12);

    // Anchor limit on widthPx=60 is maxAnchorLocalLeft = 48: stem clearing to +48 fits, whereas +56 is beyond anchor limit and falls back to 0.
    const anchorBoundaryStems: readonly VerticalStemSegment[] = [
      { x: 200, topPx: 30, bottomPx: 120 },
      { x: 242, topPx: 30, bottomPx: 120 }, // exclusion [36, 48] -> next interval starts at 48.
    ];
    expect(
      layoutSpanHeaderChip(
        span,
        {
          leftPx: 200,
          widthPx: 60,
          showCornerBrackets: true,
          coincidentLeft: false,
          coincidentRight: false,
        },
        compactVertical,
        anchorBoundaryStems,
        defaultBounds,
      ).labelLeftPx,
    ).toBe(48);

    const blockedAnchorStems: readonly VerticalStemSegment[] = [
      { x: 205, topPx: 30, bottomPx: 120 },
      { x: 217, topPx: 30, bottomPx: 120 },
      { x: 229, topPx: 30, bottomPx: 120 },
      { x: 241, topPx: 30, bottomPx: 120 },
      { x: 253, topPx: 30, bottomPx: 120 }, // blocks continuously through +59 (> 48), leaving no anchored candidate.
    ];
    expect(
      layoutSpanHeaderChip(
        span,
        {
          leftPx: 200,
          widthPx: 60,
          showCornerBrackets: true,
          coincidentLeft: false,
          coincidentRight: false,
        },
        compactVertical,
        blockedAnchorStems,
        defaultBounds,
      ).labelLeftPx,
    ).toBe(0);

    // Tight ceiling with no fullFit or unclippedStarts falls back to first anchored stem-free start (+6), while widening ceiling to allow unclipped start selects +56.
    const unclippedFallbackStems: readonly VerticalStemSegment[] = [
      { x: 200, topPx: 30, bottomPx: 120 },
      { x: 250, topPx: 30, bottomPx: 120 },
      { x: 300, topPx: 30, bottomPx: 120 },
    ];
    const wideBox = {
      leftPx: 200,
      widthPx: 80,
      showCornerBrackets: true,
      coincidentLeft: false,
      coincidentRight: false,
    };
    const chipMeasurer: TextWidthMeasurer = (text) => text.length * 5;
    const tightCeilingChip = layoutSpanHeaderChip(
      span,
      wideBox,
      compactVertical,
      unclippedFallbackStems,
      { chartLeftPx: 100, stageWidthPx: 1000, maxAboveRightStagePx: 290 },
      chipMeasurer,
    );
    expect(tightCeilingChip.labelLeftPx).toBe(6);
    expect(tightCeilingChip.chipMaxWidthPx).toBe(290 - 206);

    const unclippedStartChip = layoutSpanHeaderChip(
      span,
      wideBox,
      compactVertical,
      unclippedFallbackStems,
      { chartLeftPx: 100, stageWidthPx: 1000, maxAboveRightStagePx: 345 },
      chipMeasurer,
    );
    expect(unclippedStartChip.labelLeftPx).toBe(56);
  });
});

describe('buildSpanViewModels', () => {
  const rowBoundsMap = new Map<number, TimelineRowStageBounds>([
    [
      10,
      {
        index: 0,
        id: 10,
        topPx: 100,
        bottomPx: 150,
        centerPx: 125,
        heightPx: 50,
      },
    ],
    [
      20,
      {
        index: 1,
        id: 20,
        topPx: 150,
        bottomPx: 169,
        centerPx: 159.5,
        heightPx: 19,
      },
    ],
    [
      30,
      {
        index: 2,
        id: 30,
        topPx: 169,
        bottomPx: 188,
        centerPx: 178.5,
        heightPx: 19,
      },
    ],
  ]);
  const defaultColors = DEFAULT_TIMELINE_PALETTE_COLORS;
  const resolver = () => defaultColors;

  it('skips spans with unmapped rows and constructs valid SpanItemViewModel', () => {
    const spans = [
      {
        id: 'sp-valid',
        label: 'Valid',
        startTimeMs: 100,
        endTimeMs: 200,
        durationLabel: '100ms',
        timelineIds: [10],
        pattern: TimelineSpanPattern.SOLID,
        paletteId: 'default',
      },
      {
        id: 'sp-invalid',
        label: 'Invalid',
        startTimeMs: 100,
        endTimeMs: 200,
        durationLabel: '',
        timelineIds: [999],
        pattern: TimelineSpanPattern.SOLID,
        paletteId: 'default',
      },
    ];
    const result = buildSpanViewModels(
      spans,
      50,
      1000,
      0,
      400,
      rowBoundsMap,
      (t) => t,
      resolver,
      [],
    );
    expect(result.length).toBe(1);
    expect(result[0].id).toBe('sp-valid');
    expect(result[0].colors).toBe(defaultColors);
  });

  it('clamps above-box chips against the closest same-band right neighbor while ignoring co-starting and other-band chips', () => {
    const spans = [
      {
        id: 'sp-left',
        label: 'Left span',
        startTimeMs: 200,
        endTimeMs: 240,
        durationLabel: '',
        timelineIds: [20],
        pattern: TimelineSpanPattern.OUTLINE,
        paletteId: 'default',
      },
      {
        id: 'sp-co-start',
        label: 'Co-start span',
        startTimeMs: 200,
        endTimeMs: 260,
        durationLabel: '',
        timelineIds: [20],
        pattern: TimelineSpanPattern.OUTLINE,
        paletteId: 'default',
      },
      {
        id: 'sp-right-far',
        label: 'Far right span',
        startTimeMs: 500,
        endTimeMs: 560,
        durationLabel: '',
        timelineIds: [20],
        pattern: TimelineSpanPattern.OUTLINE,
        paletteId: 'default',
      },
      {
        id: 'sp-mid',
        label: 'Middle span',
        startTimeMs: 320,
        endTimeMs: 380,
        durationLabel: '',
        timelineIds: [20],
        pattern: TimelineSpanPattern.OUTLINE,
        paletteId: 'default',
      },
      {
        id: 'sp-other-band',
        label: 'Other row span',
        startTimeMs: 260,
        endTimeMs: 300,
        durationLabel: '',
        timelineIds: [30],
        pattern: TimelineSpanPattern.OUTLINE,
        paletteId: 'default',
      },
      {
        id: 'sp-inside-right',
        label: 'Inside right span',
        startTimeMs: 260,
        endTimeMs: 300,
        durationLabel: '',
        timelineIds: [20],
        pattern: TimelineSpanPattern.OUTLINE,
        labelPlacement: TimelineSpanLabelPlacement.INSIDE,
        paletteId: 'default',
      },
    ];
    const result = buildSpanViewModels(
      spans,
      50,
      1000,
      0,
      400,
      rowBoundsMap,
      (t) => t,
      resolver,
      [],
    );
    const byId = new Map(result.map((s) => [s.id, s]));
    // sp-left clamps against closest same-band neighbor sp-mid (320 - 6 - 200 = 114), ignoring sp-co-start (x=200), sp-other-band (band diff 19 >= 19), and inside-placed sp-inside-right.
    expect(byId.get('sp-left')?.chipMaxWidthPx).toBe(114);
    expect(byId.get('sp-co-start')?.chipMaxWidthPx).toBe(114);
    expect(byId.get('sp-mid')?.chipMaxWidthPx).toBe(500 - 6 - 320);
    expect(byId.get('sp-other-band')?.chipMaxWidthPx).toBe(1000 - 6 - 260);
    expect(byId.get('sp-inside-right')?.isLabelAbove).toBe(false);
  });
});

describe('buildCurveConnectorPath', () => {
  it('computes cubic Bezier SVG path and directional arrowhead', () => {
    const geom = buildCurveConnectorPath(100, 50, 300, 150);
    expect(geom.svgPath).toBe('M 100 50 C 200 50, 200 150, 300 150');
    expect(geom.hasArrowHead).toBe(true);
    expect(geom.arrowHeadPoints.length).toBeGreaterThan(0);
    expect(geom.labelCenterX).toBe(200);
    expect(geom.labelCenterY).toBe(100);
  });

  it('omits arrowhead when endpoints coincide', () => {
    const geom = buildCurveConnectorPath(100, 50, 100, 50);
    expect(geom.svgPath).toBe('M 100 50 C 100 50, 100 50, 100 50');
    expect(geom.hasArrowHead).toBe(false);
    expect(geom.arrowHeadPoints).toBe('');
    expect(geom.labelCenterX).toBe(100);
    expect(geom.labelCenterY).toBe(50);
  });
});

describe('buildStepConnectorPath', () => {
  it('computes orthogonal stepped SVG path and horizontal arrowhead', () => {
    const geom = buildStepConnectorPath(100, 50, 300, 150);
    expect(geom.svgPath).toBe('M 100 50 L 200 50 L 200 150 L 300 150');
    expect(geom.hasArrowHead).toBe(true);
    expect(geom.labelCenterX).toBe(200);
    expect(geom.labelCenterY).toBe(100);
  });

  it('orients vertical arrowhead when endpoints share X coordinate', () => {
    const geom = buildStepConnectorPath(100, 50, 100, 150);
    expect(geom.svgPath).toBe('M 100 50 L 100 50 L 100 150 L 100 150');
    expect(geom.hasArrowHead).toBe(true);
    expect(geom.arrowHeadPoints).toBe('100,150 95.5,142 104.5,142');
  });

  it('omits arrowhead when endpoints coincide', () => {
    const geom = buildStepConnectorPath(100, 50, 100, 50);
    expect(geom.hasArrowHead).toBe(false);
    expect(geom.arrowHeadPoints).toBe('');
  });
});

describe('buildCaliperConnectorPath', () => {
  it('computes tick marks and horizontal bar above min Y', () => {
    const geom = buildCaliperConnectorPath(100, 100, 300, 200, 20);
    const wantCaliperY = 100 - 12; // 88, which is > 20 + 10 = 30
    expect(geom.svgPath).toBe(
      `M 100 ${wantCaliperY - 5} L 100 ${wantCaliperY + 5} M 300 ${wantCaliperY - 5} L 300 ${wantCaliperY + 5} M 100 ${wantCaliperY} L 300 ${wantCaliperY}`,
    );
    expect(geom.hasArrowHead).toBe(false);
    expect(geom.arrowHeadPoints).toBe('');
    expect(geom.labelCenterX).toBe(200);
    expect(geom.labelCenterY).toBe(wantCaliperY - 12);
  });

  it('clamps caliper Y to chartTopPx + 10 when rows are near top', () => {
    const geom = buildCaliperConnectorPath(100, 30, 300, 30, 25);
    // min(30, 30) - 12 = 18 < 25 + 10 = 35 -> clamped to 35
    expect(geom.labelCenterY).toBe(35 - 12);
  });
});

describe('resolveConnectorPathGeometry', () => {
  it('delegates to specific geometry builder according to connector style', () => {
    const curve = resolveConnectorPathGeometry(
      TimelineConnectorStyle.CURVE,
      100,
      50,
      200,
      50,
      0,
    );
    const step = resolveConnectorPathGeometry(
      TimelineConnectorStyle.STEP,
      100,
      50,
      200,
      50,
      0,
    );
    const caliper = resolveConnectorPathGeometry(
      TimelineConnectorStyle.CALIPER,
      100,
      50,
      200,
      50,
      0,
    );
    expect(curve.svgPath).toContain('C');
    expect(step.svgPath).toContain('L');
    expect(caliper.svgPath).toContain('M 200');
  });
});

describe('buildConnectorViewModels', () => {
  const rowBoundsMap = new Map<number, TimelineRowStageBounds>([
    [
      10,
      {
        index: 0,
        id: 10,
        topPx: 40,
        bottomPx: 80,
        centerPx: 60,
        heightPx: 40,
      },
    ],
    [
      20,
      {
        index: 1,
        id: 20,
        topPx: 80,
        bottomPx: 120,
        centerPx: 100,
        heightPx: 40,
      },
    ],
  ]);

  it('skips connectors with unrendered target rows and applies resolved palette colors', () => {
    const connectors = [
      {
        id: 'conn-valid',
        style: TimelineConnectorStyle.CURVE,
        paletteId: 'default',
        fromTimeMs: 1000,
        fromTimelineId: 10,
        toTimeMs: 2000,
        toTimelineId: 20,
      },
      {
        id: 'conn-missing-from',
        style: TimelineConnectorStyle.CURVE,
        paletteId: 'default',
        fromTimeMs: 1000,
        fromTimelineId: 999,
        toTimeMs: 2000,
        toTimelineId: 20,
      },
      {
        id: 'conn-missing-to',
        style: TimelineConnectorStyle.CURVE,
        paletteId: 'default',
        fromTimeMs: 1000,
        fromTimelineId: 10,
        toTimeMs: 2000,
        toTimelineId: 999,
      },
    ];

    const vms = buildConnectorViewModels(
      connectors,
      0,
      rowBoundsMap,
      (t) => t / 10,
      () => DEFAULT_TIMELINE_PALETTE_COLORS,
    );

    expect(vms.length).toBe(1);
    expect(vms[0].id).toBe('conn-valid');
    expect(vms[0].colors).toEqual(DEFAULT_TIMELINE_PALETTE_COLORS);
    expect(vms[0].labelCenterY).toBe(80);
  });
});

describe('Iteration 3 visual clarity layout', () => {
  const fixedMeasurer: TextWidthMeasurer = (text) => text.length * 7;

  // Verifies co-located excerpt pins offset into distinct non-overlapping flag badges around their hollow reticles with perimeter leader stems.
  it('staggers co-located excerpt pins horizontally with short anchor stems back to the true timestamp', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 40 }],
      measureText: fixedMeasurer,
      overlay: {
        excerpts: [
          {
            id: 'ex-1',
            kind: TimelineExcerptKind.LOG,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_040_000,
            timeLabel: '00:17:20',
            timelineId: 10,
            resourcePath: 'pod · api-0',
            title: 'Log 1',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'A' }],
          },
          {
            id: 'ex-2',
            kind: TimelineExcerptKind.LOG,
            badge: 'E2',
            paletteId: 'default',
            timeMs: 1_040_000,
            timeLabel: '00:17:20',
            timelineId: 10,
            resourcePath: 'pod · api-0',
            title: 'Log 2',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'B' }],
          },
          {
            id: 'ex-3',
            kind: TimelineExcerptKind.LOG,
            badge: 'E3',
            paletteId: 'default',
            timeMs: 1_040_200,
            timeLabel: '00:17:20',
            timelineId: 10,
            resourcePath: 'pod · api-0',
            title: 'Log 3',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'C' }],
          },
        ],
      },
    });

    expect(vm.excerptPins.length).toBe(3);
    for (const pin of vm.excerptPins) {
      expect(pin.isDisplaced).toBeTrue();
      expect(pin.reticleRadiusPx).toBe(resolveTargetReticleRadiusPx(40));
      expect(pin.anchorStemPath).toMatch(/^M [\d.]+ [\d.]+ L [\d.]+ [\d.]+$/);
      const [, sxStr, syStr, exStr, eyStr] =
        /^M ([\d.]+) ([\d.]+) L ([\d.]+) ([\d.]+)$/.exec(pin.anchorStemPath)!;
      const rimDist = Math.hypot(
        Number(sxStr) - pin.anchorX,
        Number(syStr) - pin.anchorY,
      );
      expect(rimDist).toBeCloseTo(pin.reticleRadiusPx, 0);
      expect(Number(exStr)).toBe(pin.pinX);
      expect(Number(eyStr)).toBe(pin.pinY);
      expect(pin.stemTopPx).toBe(
        Math.round((pin.anchorY + pin.reticleRadiusPx) * 10) / 10,
      );
    }

    // All three flag badge bounding boxes must be pairwise non-overlapping and clear of every anchor reticle.
    for (let i = 0; i < vm.excerptPins.length; i++) {
      const a = vm.excerptPins[i];
      for (let j = i + 1; j < vm.excerptPins.length; j++) {
        const b = vm.excerptPins[j];
        const overlaps =
          Math.min(a.pinX + a.badgeWidthPx / 2, b.pinX + b.badgeWidthPx / 2) >
            Math.max(
              a.pinX - a.badgeWidthPx / 2,
              b.pinX - b.badgeWidthPx / 2,
            ) &&
          Math.min(a.pinY + a.badgeHeightPx / 2, b.pinY + b.badgeHeightPx / 2) >
            Math.max(
              a.pinY - a.badgeHeightPx / 2,
              b.pinY - b.badgeHeightPx / 2,
            );
        expect(overlaps).toBeFalse();
      }
    }
    expect(vm.deck.tethers.map((t) => t.pinX)).toEqual(
      vm.excerptPins.map((p) => p.anchorX),
    );
  });

  // Verifies resolveTargetReticleRadiusPx frames standard KHI diamond sizes across 25px, 30px, and 50px rows.
  it('computes hollow reticle radii matching KHI diamond sizes across row heights', () => {
    expect(resolveTargetReticleRadiusPx(25)).toBe(10);
    expect(resolveTargetReticleRadiusPx(30)).toBe(11);
    expect(resolveTargetReticleRadiusPx(50)).toBe(17.5);
  });

  // Verifies an offset excerpt flag avoids visible log diamonds on neighboring rows by selecting an unobstructed quadrant.
  it('routes offset excerpt flags away from visible log diamonds on adjacent rows', () => {
    const baseInput = {
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [
        { id: 10, heightPx: 25 },
        { id: 20, heightPx: 25 },
        { id: 30, heightPx: 25 },
      ],
      measureText: fixedMeasurer,
      overlay: {
        excerpts: [
          {
            id: 'ex-log',
            kind: TimelineExcerptKind.LOG,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_040_000,
            timeLabel: '00:17:20',
            timelineId: 20,
            resourcePath: 'pod · api-0',
            title: 'Log',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'Err' }],
          },
        ],
      },
    };

    // Without adjacent-row logs, the flag lifts directly above row 20 onto row 10 with zero reticle overlap.
    const openVm = buildTimelineSceneViewModel(baseInput);
    const openPin = openVm.excerptPins[0];
    expect(openPin.isDisplaced).toBeTrue();
    expect(openPin.pinY).toBeLessThan(openPin.anchorY);

    // Placing dense logs across row 10 right above and upper-right of the anchor forces the flag to dodge every log diamond.
    const row10LogTimesMs = [
      1_039_000, 1_040_000, 1_041_000, 1_042_500, 1_043_500,
    ];
    const crowdedVm = buildTimelineSceneViewModel({
      ...baseInput,
      rowEventTimesMs: new Map<number, readonly number[]>([
        [10, row10LogTimesMs],
        [20, [1_038_000, 1_040_000, 1_042_000]],
      ]),
    });
    const crowdedPin = crowdedVm.excerptPins[0];
    expect(
      Math.hypot(
        crowdedPin.pinX - openPin.pinX,
        crowdedPin.pinY - openPin.pinY,
      ),
    ).toBeGreaterThan(10);
    // Flag bounding box must not intersect any rendered log diamond on row 10 (centerY = 60 + 12.5 = 72.5).
    const row10CenterY = TIMELINE_HEADER_HEIGHT_PX + 12.5;
    const diamondHalfPx = 7.5;
    for (const timeMs of row10LogTimesMs) {
      const eventX = crowdedVm.chartLeftPx + (timeMs - 1_000_000) * 0.01;
      const overlapsLog =
        Math.min(
          crowdedPin.pinX + crowdedPin.badgeWidthPx / 2,
          eventX + diamondHalfPx,
        ) >
          Math.max(
            crowdedPin.pinX - crowdedPin.badgeWidthPx / 2,
            eventX - diamondHalfPx,
          ) &&
        Math.min(
          crowdedPin.pinY + crowdedPin.badgeHeightPx / 2,
          row10CenterY + diamondHalfPx,
        ) >
          Math.max(
            crowdedPin.pinY - crowdedPin.badgeHeightPx / 2,
            row10CenterY - diamondHalfPx,
          );
      expect(overlapsLog).toBeFalse();
    }
  });

  // Verifies extractVisibleRowEventTimesMs enforces viewport bounds, pixel bucket deduplication, and empty/non-bigint guards.
  it('extracts pixel-deduplicated visible event timestamps per row', () => {
    const timeline = {
      id: 7,
      lookupEventsInRangeNs: () => [
        { timestamp: 1_000_000_000_000n },
        { timestamp: 1_000_299_000_000n }, // 2.99px away (< 3px bucket) -> deduplicated.
        { timestamp: 1_000_300_000_000n }, // Exactly 3px away (== minStepMs) -> retained.
        { timestamp: undefined }, // Mock without timestamp -> skipped safely.
      ],
    } as unknown as ReadonlyDomainElement<Timeline>;
    const invalidOnlyTimeline = {
      id: 8,
      lookupEventsInRangeNs: () => [{ timestamp: undefined }],
    } as unknown as ReadonlyDomainElement<Timeline>;

    const map = extractVisibleRowEventTimesMs(
      [timeline, invalidOnlyTimeline],
      1_000_000_000_000n,
      1_010_000_000_000n,
      0.01 / 1_000_000,
    );
    expect(Array.from(map.entries())).toEqual([[7, [1_000_000, 1_000_300]]]);

    // Empty timeline list or zero-length range returns an empty map immediately.
    expect(
      extractVisibleRowEventTimesMs(
        [],
        1_000_000_000_000n,
        1_010_000_000_000n,
        0.01 / 1_000_000,
      ).size,
    ).toBe(0);
    expect(
      extractVisibleRowEventTimesMs(
        [timeline],
        1_000_000_000_000n,
        1_000_000_000_000n,
        0.01 / 1_000_000,
      ).size,
    ).toBe(0);

    // Zero or non-finite pixelsPerNs disables deduplication (minStepMs = 0) so every valid timestamp is kept.
    expect(
      extractVisibleRowEventTimesMs(
        [timeline],
        1_000_000_000_000n,
        1_010_000_000_000n,
        0,
      ).get(7),
    ).toEqual([1_000_000, 1_000_299, 1_000_300]);
    expect(
      extractVisibleRowEventTimesMs(
        [timeline],
        1_000_000_000_000n,
        1_010_000_000_000n,
        Number.NaN,
      ).get(7),
    ).toEqual([1_000_000, 1_000_299, 1_000_300]);
  });

  // Verifies excerpt flag placement avoids marker reticles, vertical stems, and span chips, clamps to chart bounds, and skips unknown/empty event rows.
  it('routes excerpt flags clear of marker reticles, vertical stems, span chips, and chart edges while ignoring missing event rows', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [
        { id: 10, heightPx: 25 },
        { id: 20, heightPx: 25 },
        { id: 30, heightPx: 25 },
      ],
      measureText: fixedMeasurer,
      rowEventTimesMs: new Map<number, readonly number[]>([
        [999, [1_040_000]],
        [30, []],
      ]),
      overlay: {
        markers: [
          {
            id: 'm-pin',
            badge: '1',
            label: 'Upper pin',
            style: TimelineMarkerStyle.PIN,
            paletteId: 'default',
            timeMs: 1_040_000,
            timeLabel: '00:17:20',
            timelineId: 10,
          },
          {
            id: 'm-ref',
            badge: 'REF',
            label: 'Reference stem',
            style: TimelineMarkerStyle.REFERENCE,
            paletteId: 'default-reference',
            timeMs: 1_037_000,
            timeLabel: '00:17:17',
          },
        ],
        spans: [
          {
            id: 'sp-lower',
            label: 'Lower span chip',
            startTimeMs: 1_040_000,
            endTimeMs: 1_070_000,
            durationLabel: '30s',
            timelineIds: [30],
            pattern: TimelineSpanPattern.SOLID,
            labelPlacement: TimelineSpanLabelPlacement.INSIDE,
            paletteId: 'default',
          },
        ],
        excerpts: [
          {
            id: 'ex-center',
            kind: TimelineExcerptKind.LOG,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_040_000,
            timeLabel: '00:17:20',
            timelineId: 20,
            resourcePath: 'pod · api-0',
            title: 'Center log',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'A' }],
          },
          {
            id: 'ex-top-left',
            kind: TimelineExcerptKind.LOG,
            badge: 'E2',
            paletteId: 'default',
            timeMs: 1_000_000,
            timeLabel: '00:16:40',
            timelineId: 10,
            resourcePath: 'pod · api-0',
            title: 'Top-left log',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'B' }],
          },
          {
            id: 'ex-bottom-right',
            kind: TimelineExcerptKind.LOG,
            badge: 'E3',
            paletteId: 'default',
            timeMs: 1_120_000,
            timeLabel: '00:18:40',
            timelineId: 30,
            resourcePath: 'pod · api-0',
            title: 'Bottom-right log',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'C' }],
          },
        ],
      },
    });

    const centerPin = vm.excerptPins.find((p) => p.id === 'ex-center')!;
    const pinMarker = vm.markers.find((m) => m.id === 'm-pin')!;
    const refMarker = vm.markers.find((m) => m.id === 'm-ref')!;
    const lowerSpan = vm.spans[0];
    const chartTopPx = vm.topBandHeightPx + TIMELINE_HEADER_HEIGHT_PX;
    const timelineStageBottomPx = chartTopPx + 75;

    // Center excerpt flag must stay clear of the upper pin reticle and the reference marker drop stem.
    const overlapsPinReticle =
      Math.min(
        centerPin.pinX + centerPin.badgeWidthPx / 2,
        pinMarker.stemX + pinMarker.reticleRadiusPx,
      ) >
        Math.max(
          centerPin.pinX - centerPin.badgeWidthPx / 2,
          pinMarker.stemX - pinMarker.reticleRadiusPx,
        ) &&
      Math.min(
        centerPin.pinY + centerPin.badgeHeightPx / 2,
        pinMarker.dotY + pinMarker.reticleRadiusPx,
      ) >
        Math.max(
          centerPin.pinY - centerPin.badgeHeightPx / 2,
          pinMarker.dotY - pinMarker.reticleRadiusPx,
        );
    expect(overlapsPinReticle).toBeFalse();

    const crossesRefStem =
      refMarker.stemX >= centerPin.pinX - centerPin.badgeWidthPx / 2 &&
      refMarker.stemX <= centerPin.pinX + centerPin.badgeWidthPx / 2 &&
      refMarker.stemTopPx + refMarker.stemHeightPx >=
        centerPin.pinY - centerPin.badgeHeightPx / 2 &&
      refMarker.stemTopPx <= centerPin.pinY + centerPin.badgeHeightPx / 2;
    expect(crossesRefStem).toBeFalse();

    const overlapsSpanChip =
      Math.min(
        centerPin.pinX + centerPin.badgeWidthPx / 2,
        lowerSpan.chipStageLeftPx + 80,
      ) >
        Math.max(
          centerPin.pinX - centerPin.badgeWidthPx / 2,
          lowerSpan.chipStageLeftPx,
        ) &&
      Math.min(
        centerPin.pinY + centerPin.badgeHeightPx / 2,
        lowerSpan.chipStageTopPx + 18,
      ) >
        Math.max(
          centerPin.pinY - centerPin.badgeHeightPx / 2,
          lowerSpan.chipStageTopPx,
        );
    expect(overlapsSpanChip).toBeFalse();

    // Every flag badge must remain clamped inside the timeline chart viewport and point its leader away from the anchor.
    for (const pin of vm.excerptPins) {
      expect(pin.pinX - pin.badgeWidthPx / 2).toBeGreaterThanOrEqual(
        vm.chartLeftPx + 4 - 0.1,
      );
      expect(pin.pinX + pin.badgeWidthPx / 2).toBeLessThanOrEqual(
        vm.timelineStageWidthPx - 4 + 0.1,
      );
      expect(pin.pinY - pin.badgeHeightPx / 2).toBeGreaterThanOrEqual(
        chartTopPx + 2 - 0.1,
      );
      expect(pin.pinY + pin.badgeHeightPx / 2).toBeLessThanOrEqual(
        timelineStageBottomPx - 2 + 0.1,
      );
      const [, sxStr, syStr] = /^M ([\d.]+) ([\d.]+) L /.exec(
        pin.anchorStemPath,
      )!;
      const startDot =
        (Number(sxStr) - pin.anchorX) * (pin.pinX - pin.anchorX) +
        (Number(syStr) - pin.anchorY) * (pin.pinY - pin.anchorY);
      expect(startDot).toBeGreaterThan(0);
    }
  });

  // Verifies excerpt drop stems deflect lower span chips, excerpt flags/reticles deflect callouts, and missing-row excerpts use fallback anchor geometry.
  it('registers excerpt drop stems, flag badges, reticles, and missing-row fallbacks for span and callout avoidance', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [
        { id: 10, heightPx: 30 },
        { id: 20, heightPx: 40 },
        { id: 30, heightPx: 40 },
      ],
      measureText: fixedMeasurer,
      overlay: {
        spans: [
          {
            id: 'sp-cross',
            label: 'Crossed span',
            startTimeMs: 1_039_000,
            endTimeMs: 1_080_000,
            durationLabel: '41s',
            timelineIds: [20, 30],
            pattern: TimelineSpanPattern.SOLID,
            labelPlacement: TimelineSpanLabelPlacement.INSIDE,
            paletteId: 'default',
          },
        ],
        excerpts: [
          {
            id: 'ex-upper',
            kind: TimelineExcerptKind.LOG,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_040_000,
            timeLabel: '00:17:20',
            timelineId: 10,
            resourcePath: 'pod · api-0',
            title: 'Upper log',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'A' }],
          },
          {
            id: 'ex-missing-row',
            kind: TimelineExcerptKind.LOG,
            badge: 'E2',
            paletteId: 'default',
            timeMs: 1_070_000,
            timeLabel: '00:17:50',
            timelineId: 999,
            resourcePath: 'pod · ghost',
            title: 'Missing row log',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'B' }],
          },
        ],
        callouts: [
          {
            id: 'co-near-flag',
            label: 'Near excerpt flag',
            placement: TimelineCalloutPlacement.AUTO,
            paletteId: 'default',
            timeMs: 1_040_000,
            timelineId: 10,
          },
        ],
      },
    });

    const upperPin = vm.excerptPins.find((p) => p.id === 'ex-upper')!;
    const missingRowPin = vm.excerptPins.find(
      (p) => p.id === 'ex-missing-row',
    )!;
    const crossedSpan = vm.spans[0];
    const callout = vm.callouts[0];

    // Upper excerpt's vertical drop stem at x=anchorX sits near the left edge of the lower span and pushes its header chip right.
    expect(crossedSpan.chipStageLeftPx).toBeGreaterThan(upperPin.anchorX);

    // Callout box anchored at the same point must avoid overlapping the excerpt flag badge.
    const overlapsFlag =
      Math.min(
        callout.cardLeftPx + callout.cardWidthPx,
        upperPin.pinX + upperPin.badgeWidthPx / 2,
      ) >
        Math.max(
          callout.cardLeftPx,
          upperPin.pinX - upperPin.badgeWidthPx / 2,
        ) &&
      Math.min(
        callout.cardTopPx + callout.cardHeightPx,
        upperPin.pinY + upperPin.badgeHeightPx / 2,
      ) >
        Math.max(callout.cardTopPx, upperPin.pinY - upperPin.badgeHeightPx / 2);
    expect(overlapsFlag).toBeFalse();

    // Missing-row excerpt falls back to chartTop + 20 and BASE_ROW_HEIGHT reticle sizing.
    expect(missingRowPin.anchorY).toBe(
      vm.topBandHeightPx + TIMELINE_HEADER_HEIGHT_PX + 20,
    );
    expect(missingRowPin.reticleRadiusPx).toBe(
      resolveTargetReticleRadiusPx(BASE_ROW_HEIGHT),
    );
  });

  it('uses measureText in packMarkerLanes and allows wide marker pills without premature truncation when lane space exists', () => {
    const longLabel =
      'ReplicaSet rolled out new payment-worker container image';
    const packed = packMarkerLanes(
      [
        {
          id: 'm-long',
          badge: '1',
          label: longLabel,
          timeLabel: '07:15:00',
          style: TimelineMarkerStyle.PIN,
          paletteId: 'default',
          timeMs: 1_000,
        },
      ],
      2000,
      () => 1000,
      fixedMeasurer,
    );

    expect(packed.laneCount).toBe(1);
    expect(packed.items[0].pillWidthPx).toBeGreaterThan(360);
    expect(packed.items[0].pillWidthPx).toBeLessThanOrEqual(560);
  });

  it('routes row-2 deck tethers through vertical inter-card gutters instead of straight across row-1 cards', () => {
    const gutters = computeDeckGutterXs(3, 1800);
    expect(gutters.length).toBe(4);
    const path = buildExcerptTetherSvgPath(650, 900, 260, {
      gutterXs: gutters,
      rowGapCorridorY: 248,
      laneIndex: 0,
    });
    expect(path).toContain('M 650 0');
    expect(path).toContain(' Q ');
    expect(path).toContain('L 900 260');
  });

  it('separates colliding callout boxes, connector midpoint chips, and excerpt pins', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: MIN_INDEX_PANE_WIDTH_PX,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [
        { id: 10, heightPx: 40 },
        { id: 20, heightPx: 40 },
        { id: 30, heightPx: 40 },
        { id: 40, heightPx: 40 },
      ],
      measureText: fixedMeasurer,
      overlay: {
        excerpts: [
          {
            id: 'ex-obs',
            kind: TimelineExcerptKind.LOG,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_040_000,
            timeLabel: '00:17:20',
            timelineId: 20,
            resourcePath: 'pod · api-0',
            title: 'Event',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'Err' }],
          },
        ],
        connectors: [
          {
            id: 'conn-1',
            label: 'Triggers OOM',
            style: TimelineConnectorStyle.CURVE,
            paletteId: 'default',
            fromTimeMs: 1_030_000,
            fromTimelineId: 20,
            toTimeMs: 1_050_000,
            toTimelineId: 20,
          },
        ],
        callouts: [
          {
            id: 'co-1',
            label: 'First callout on row 20',
            placement: TimelineCalloutPlacement.AUTO,
            paletteId: 'default',
            timeMs: 1_040_000,
            timelineId: 20,
          },
          {
            id: 'co-2',
            label: 'Second callout on row 20',
            placement: TimelineCalloutPlacement.AUTO,
            paletteId: 'default',
            timeMs: 1_040_000,
            timelineId: 20,
          },
        ],
      },
    });

    const pin = vm.excerptPins[0];
    const conn = vm.connectors[0];
    const [co1, co2] = vm.callouts;

    // Connector midpoint chip at x=708, y=row20 collided with pin E1's reticle and must shift off row20 center.
    expect(Math.abs(conn.labelCenterY - pin.anchorY)).toBeGreaterThanOrEqual(
      20,
    );

    // Two callouts at identical anchor must not occupy identical bounding boxes.
    const boxesOverlap =
      Math.min(
        co1.cardLeftPx + co1.cardWidthPx,
        co2.cardLeftPx + co2.cardWidthPx,
      ) > Math.max(co1.cardLeftPx, co2.cardLeftPx) &&
      Math.min(
        co1.cardTopPx + co1.cardHeightPx,
        co2.cardTopPx + co2.cardHeightPx,
      ) > Math.max(co1.cardTopPx, co2.cardTopPx);
    expect(boxesOverlap).toBeFalse();
  });
});
