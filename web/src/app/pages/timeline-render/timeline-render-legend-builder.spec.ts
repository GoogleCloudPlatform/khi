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
  buildTimelineSceneLegendViewModel,
  computePerceptualLuminance,
  estimateLegendCardHeightPx,
} from 'src/app/pages/timeline-render/timeline-render-legend-builder';
import {
  EMPTY_TIMELINE_SCENE_LEGEND,
  TimelineLegendColumnLayout,
  TimelineTypeLegendCardViewModel,
} from 'src/app/pages/timeline-render/types/timeline-render-legend.viewmodel';
import {
  LEGEND_SINGLE_COL_WIDTH_PX,
  LEGEND_TWO_COL_WIDTH_PX,
  TextWidthMeasurer,
} from 'src/app/pages/timeline-render/types/timeline-render-sizing';
import {
  HDRColor4,
  LogType,
  RevisionState,
  RevisionStateStyle,
  Severity,
  TimelineType,
} from 'src/app/store/domain/style';
import { StyleStoreLike } from 'src/app/store/domain/style-store';
import { Event, Revision, Timeline } from 'src/app/store/domain/timeline';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import { RendererConvertUtil } from 'src/app/timeline/components/canvas/convertutil';

const fixedCharWidthMeasurer: TextWidthMeasurer = (text: string) =>
  text.length * 6.5;

function makeColor(r: number, g: number, b: number, a = 1): HDRColor4 {
  return { r, g, b, a };
}

function makeTimelineType(
  id: number,
  label: string,
  icon: string,
  chipBg: HDRColor4,
  chipFg: HDRColor4 = makeColor(1, 1, 1),
): TimelineType {
  return {
    id,
    label,
    description: label,
    icon,
    backgroundColor: chipBg,
    foregroundColor: chipFg,
    typeChipBackgroundColor: chipBg,
    typeChipForegroundColor: chipFg,
    visible: true,
    sortPriority: id,
    height: 1.5,
  };
}

function makeRevisionState(
  id: number,
  label: string,
  color: HDRColor4,
  style: RevisionStateStyle = RevisionStateStyle.NORMAL,
  icon = '',
): RevisionState {
  return {
    id,
    label,
    description: label,
    icon,
    style,
    backgroundColor: color,
  };
}

function makeLogType(id: number, label: string, color: HDRColor4): LogType {
  return {
    id,
    label,
    description: label,
    backgroundColor: color,
    foregroundColor: makeColor(1, 1, 1),
  };
}

function makeSeverity(
  id: number,
  label: string,
  order: number,
  bg: HDRColor4,
  fg: HDRColor4 = makeColor(1, 1, 1),
): Severity {
  return {
    id,
    label,
    shortLabel: label.slice(0, 1),
    order,
    backgroundColor: bg,
    foregroundColor: fg,
  };
}

interface FakeRevisionEntry {
  readonly startTime: bigint;
  readonly endTime: bigint;
  readonly state: RevisionState;
}

interface FakeEventEntry {
  readonly timestamp: bigint;
  readonly logType: LogType;
  readonly severity: Severity;
}

function makeFakeTimeline(
  id: number,
  type: TimelineType,
  revisions: readonly FakeRevisionEntry[] = [],
  events: readonly FakeEventEntry[] = [],
): ReadonlyDomainElement<Timeline> {
  return {
    id,
    name: `tl-${id}`,
    rawName: `tl-${id}`,
    type,
    path: [],
    layer: 1,
    revisions: [],
    events: [],
    parent: null,
    childrenCount: 0,
    lookupRevisionsInRangeNs: (startNs: bigint, endExclusiveNs: bigint) =>
      revisions
        .filter((r) => r.endTime > startNs && r.startTime < endExclusiveNs)
        .map((r) => ({ state: r.state }) as unknown as Revision),
    lookupEventsInRangeNs: (startNs: bigint, endExclusiveNs: bigint) =>
      events
        .filter((e) => e.timestamp >= startNs && e.timestamp < endExclusiveNs)
        .map(
          (e) =>
            ({
              log: {
                logType: e.logType,
                severity: e.severity,
              },
            }) as unknown as Event,
        ),
  } as unknown as ReadonlyDomainElement<Timeline>;
}

const fallbackStyleStore: StyleStoreLike = {
  severities: [],
  timelineTypes: [],
  getTimelineType: () => {
    throw new Error('use element fallback');
  },
  getRevisionState: () => {
    throw new Error('use element fallback');
  },
  getLogType: () => {
    throw new Error('use element fallback');
  },
  getSeverity: () => {
    throw new Error('use element fallback');
  },
} as unknown as StyleStoreLike;

describe('timeline-render-legend-builder', () => {
  const groupingType = makeTimelineType(
    1,
    'Namespace',
    'folder',
    makeColor(0.2, 0.2, 0.2),
  );
  const resourceType = makeTimelineType(
    2,
    'Resource',
    'deployed_code',
    makeColor(0.95, 0.95, 0.96),
    makeColor(0.1, 0.1, 0.1),
  );
  const containerType = makeTimelineType(
    3,
    'container',
    'view_in_ar',
    makeColor(0.12, 0.45, 0.8),
  );
  const statusType = makeTimelineType(
    4,
    'status',
    'Fact_Check',
    makeColor(0.3, 0.2, 0.65),
  );

  const auditReadyState = makeRevisionState(
    10,
    'Resource may be ready',
    makeColor(0.2, 0.7, 0.3),
    RevisionStateStyle.NORMAL,
    'check',
  );
  const duplicateContainerReadyState = makeRevisionState(
    11,
    'Resource may be ready',
    makeColor(0.2, 0.7, 0.3),
    RevisionStateStyle.NORMAL,
    'check',
  );
  const deletedState = makeRevisionState(
    12,
    'Resource is deleted',
    makeColor(0.8, 0.15, 0.15),
    RevisionStateStyle.DELETED,
    'delete',
  );
  const partialInferredState = makeRevisionState(
    13,
    'Exist (inferred)',
    makeColor(0.9, 0.65, 0.1),
    RevisionStateStyle.PARTIAL_INFO,
  );

  const auditLogType = makeLogType(20, 'k8s_audit', makeColor(0.1, 0.5, 0.85));
  const eventLogType = makeLogType(21, 'k8s_event', makeColor(0.2, 0.7, 0.4));

  const infoSeverity = makeSeverity(
    30,
    'INFO',
    10,
    makeColor(0.92, 0.95, 0.98),
    makeColor(0.1, 0.2, 0.3),
  );
  const errorSeverity = makeSeverity(
    31,
    'ERROR',
    30,
    makeColor(0.82, 0.15, 0.15),
  );
  const warningSeverity = makeSeverity(
    32,
    'WARNING',
    20,
    makeColor(0.95, 0.65, 0.05),
    makeColor(0.1, 0.1, 0.1),
  );

  it('returns EMPTY_TIMELINE_SCENE_LEGEND when timelines are empty or contain only grouping rows with 0 observed items', () => {
    expect(
      buildTimelineSceneLegendViewModel({
        timelines: [],
        styleStore: fallbackStyleStore,
        viewStartTimeNs: 1000n,
        viewEndTimeNs: 2000n,
        timelineFrameHeightPx: 200,
        measureText: fixedCharWidthMeasurer,
      }),
    ).toBe(EMPTY_TIMELINE_SCENE_LEGEND);

    const groupingOnly = buildTimelineSceneLegendViewModel({
      timelines: [
        makeFakeTimeline(1, groupingType),
        makeFakeTimeline(2, groupingType),
      ],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 200,
      measureText: fixedCharWidthMeasurer,
    });
    expect(groupingOnly).toEqual(EMPTY_TIMELINE_SCENE_LEGEND);
    expect(groupingOnly.columnLayout).toBe(TimelineLegendColumnLayout.HIDDEN);
    expect(groupingOnly.paneWidthPx).toBe(0);
  });

  it('filters strictly to [viewStartTimeNs, viewEndTimeNs], omits empty grouping types, deduplicates states, and sorts severities by order', () => {
    const timelines = [
      makeFakeTimeline(1, groupingType),
      makeFakeTimeline(
        2,
        resourceType,
        [
          // Prior revision overlapping [1000n, 2000n]: included.
          { startTime: 500n, endTime: 1200n, state: auditReadyState },
          // Duplicate label + color + style from another parser: deduplicated.
          {
            startTime: 1200n,
            endTime: 1800n,
            state: duplicateContainerReadyState,
          },
          // Strictly before window: excluded.
          { startTime: 100n, endTime: 900n, state: deletedState },
          // Strictly after window: excluded.
          { startTime: 2500n, endTime: 3000n, state: partialInferredState },
        ],
        [
          // Exact right boundary timestamp 2000n: included.
          {
            timestamp: 2000n,
            logType: auditLogType,
            severity: errorSeverity,
          },
          // Duplicate logType at earlier timestamp with lower severity: logType deduplicated, severity added.
          {
            timestamp: 1000n,
            logType: auditLogType,
            severity: infoSeverity,
          },
          // Outside window: excluded.
          {
            timestamp: 2001n,
            logType: eventLogType,
            severity: warningSeverity,
          },
        ],
      ),
      makeFakeTimeline(3, resourceType, [
        { startTime: 1500n, endTime: 1900n, state: partialInferredState },
      ]),
    ];

    const vm = buildTimelineSceneLegendViewModel({
      timelines,
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 240,
      measureText: fixedCharWidthMeasurer,
    });

    expect(vm.columnLayout).toBe(TimelineLegendColumnLayout.SINGLE_COLUMN);
    expect(vm.paneWidthPx).toBe(LEGEND_SINGLE_COL_WIDTH_PX);
    expect(vm.hasEvents).toBeTrue();
    expect(vm.severities.map((s) => s.label)).toEqual(['INFO', 'ERROR']);
    expect(vm.severities[0].hasLightBackground).toBeTrue();
    expect(vm.severities[1].hasLightBackground).toBeFalse();

    expect(vm.cards.length).toBe(1);
    const card = vm.cards[0];
    expect(card.typeLabel).toBe('Resource');
    expect(card.rowCount).toBe(2);
    expect(card.rowCountLabel).toBe('2 rows');
    expect(card.hasLightChipBackground).toBeTrue();
    expect(card.revisions.map((r) => r.label)).toEqual([
      'Resource may be ready',
      'Exist (inferred)',
    ]);
    expect(card.revisions.map((r) => r.style)).toEqual([
      RevisionStateStyle.NORMAL,
      RevisionStateStyle.PARTIAL_INFO,
    ]);
    expect(card.events.map((e) => e.label)).toEqual(['k8s_audit']);
  });

  it('sets hasEvents to false when only revisions are observed in the visible window', () => {
    const vm = buildTimelineSceneLegendViewModel({
      timelines: [
        makeFakeTimeline(1, containerType, [
          { startTime: 1000n, endTime: 1500n, state: deletedState },
        ]),
      ],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 120,
      measureText: fixedCharWidthMeasurer,
    });

    expect(vm.columnLayout).toBe(TimelineLegendColumnLayout.SINGLE_COLUMN);
    expect(vm.hasEvents).toBeFalse();
    expect(vm.severities).toEqual([]);
    expect(vm.cards[0].rowCountLabel).toBe('1 row');
    expect(vm.cards[0].revisions[0].style).toBe(RevisionStateStyle.DELETED);
  });

  it('switches adaptively from SINGLE_COLUMN to TWO_COLUMN when 2 cards exceed a short timelineFrameHeightPx or >= 3 cards exist', () => {
    const twoTypeTimelines = [
      makeFakeTimeline(
        1,
        resourceType,
        [
          { startTime: 1000n, endTime: 1500n, state: auditReadyState },
          { startTime: 1500n, endTime: 2000n, state: deletedState },
        ],
        [{ timestamp: 1200n, logType: auditLogType, severity: infoSeverity }],
      ),
      makeFakeTimeline(
        2,
        containerType,
        [{ startTime: 1000n, endTime: 2000n, state: partialInferredState }],
        [
          {
            timestamp: 1300n,
            logType: eventLogType,
            severity: warningSeverity,
          },
        ],
      ),
    ];

    const tallFrameVm = buildTimelineSceneLegendViewModel({
      timelines: twoTypeTimelines,
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 600,
      measureText: fixedCharWidthMeasurer,
    });
    expect(tallFrameVm.columnLayout).toBe(
      TimelineLegendColumnLayout.SINGLE_COLUMN,
    );
    expect(tallFrameVm.paneWidthPx).toBe(LEGEND_SINGLE_COL_WIDTH_PX);
    expect(tallFrameVm.rightColumnCards).toEqual([]);

    const shortFrameVm = buildTimelineSceneLegendViewModel({
      timelines: twoTypeTimelines,
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 110,
      measureText: fixedCharWidthMeasurer,
    });
    expect(shortFrameVm.columnLayout).toBe(
      TimelineLegendColumnLayout.TWO_COLUMN,
    );
    expect(shortFrameVm.paneWidthPx).toBe(LEGEND_TWO_COL_WIDTH_PX);
    expect(shortFrameVm.leftColumnCards.length).toBe(1);
    expect(shortFrameVm.rightColumnCards.length).toBe(1);

    const threeTypeVm = buildTimelineSceneLegendViewModel({
      timelines: [
        ...twoTypeTimelines,
        makeFakeTimeline(3, statusType, [
          { startTime: 1000n, endTime: 2000n, state: auditReadyState },
        ]),
      ],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 800,
      measureText: fixedCharWidthMeasurer,
    });
    expect(threeTypeVm.columnLayout).toBe(
      TimelineLegendColumnLayout.TWO_COLUMN,
    );
    expect(threeTypeVm.paneWidthPx).toBe(LEGEND_TWO_COL_WIDTH_PX);
    expect(
      threeTypeVm.leftColumnCards.length + threeTypeVm.rightColumnCards.length,
    ).toBe(3);
  });

  it('computes perceptual luminance and grows estimated card height when long revision labels wrap', () => {
    expect(computePerceptualLuminance(makeColor(1, 1, 1))).toBeCloseTo(1, 5);
    expect(computePerceptualLuminance(makeColor(0, 0, 0))).toBe(0);

    const shortVm = buildTimelineSceneLegendViewModel({
      timelines: [
        makeFakeTimeline(1, containerType, [
          { startTime: 1000n, endTime: 2000n, state: auditReadyState },
        ]),
      ],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 200,
      measureText: fixedCharWidthMeasurer,
    });
    const longState = makeRevisionState(
      99,
      'Container waiting for image pull backoff with very descriptive state label',
      makeColor(0.8, 0.2, 0.2),
    );
    const wrappedVm = buildTimelineSceneLegendViewModel({
      timelines: [
        makeFakeTimeline(1, containerType, [
          { startTime: 1000n, endTime: 2000n, state: longState },
        ]),
      ],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 200,
      measureText: fixedCharWidthMeasurer,
    });

    expect(
      estimateLegendCardHeightPx(
        wrappedVm.cards[0],
        220,
        fixedCharWidthMeasurer,
      ),
    ).toBeGreaterThan(
      estimateLegendCardHeightPx(shortVm.cards[0], 220, fixedCharWidthMeasurer),
    );
  });

  // Verifies exact analytical card heights across revision wrapping, event row wrapping, section gaps, and the default text measurer.
  it('calculates exact legend card heights for revisions-only, events-only wrapping, combined sections, and default measurer', () => {
    const baseCard: TimelineTypeLegendCardViewModel = {
      typeId: 1,
      typeLabel: 'Resource',
      icon: '',
      chipBackgroundColorCss: 'rgb(0, 0, 0)',
      chipForegroundColorCss: 'rgb(255, 255, 255)',
      hasLightChipBackground: false,
      rowCount: 1,
      rowCountLabel: '1 row',
      revisions: [],
      events: [],
    };
    const makeRevItem = (label: string) => ({
      key: label,
      label,
      icon: '',
      style: RevisionStateStyle.NORMAL,
      baseColorCss: 'rgb(0, 0, 0)',
      fillColorCss: 'rgba(0, 0, 0, 0.4)',
      stripeAltFillColorCss: 'rgba(0, 0, 0, 0.2)',
      iconColorCss: 'rgb(0, 0, 0)',
    });
    const makeEventItem = (label: string) => ({
      key: label,
      label,
      colorCss: 'rgb(0, 0, 0)',
    });

    // Revisions only at width 140 (available = 96): 'short' (32.5px -> 16px) + gap (3px) + 20-char (130px -> 2 lines = 28px) => 26 + 12 + 16 + 16 + 3 + 28 = 101.
    const revisionsOnlyCard: TimelineTypeLegendCardViewModel = {
      ...baseCard,
      revisions: [makeRevItem('short'), makeRevItem('a'.repeat(20))],
    };
    expect(
      estimateLegendCardHeightPx(
        revisionsOnlyCard,
        140,
        fixedCharWidthMeasurer,
      ),
    ).toBe(101);
    expect(estimateLegendCardHeightPx(revisionsOnlyCard, 260)).toBeGreaterThan(
      0,
    );

    // Events-only wrapping at width 120 (available = 104, chrome = 18, gap = 10) with 1px/char measurer:
    const onePxCharMeasurer: TextWidthMeasurer = (text: string) => text.length;
    // Exact boundary fit: 48px + 10px gap + 46px = 104px stays on 1 row => 54 + 16 = 70.
    expect(
      estimateLegendCardHeightPx(
        {
          ...baseCard,
          events: [
            makeEventItem('a'.repeat(30)),
            makeEventItem('b'.repeat(28)),
          ],
        },
        120,
        onePxCharMeasurer,
      ),
    ).toBe(70);
    // 1px past boundary: 48px + 10px gap + 47px = 105px > 104px wraps to 2 rows (while < 136px cardWidth+16 and <= 104px without gap) => 54 + 32 = 86.
    expect(
      estimateLegendCardHeightPx(
        {
          ...baseCard,
          events: [
            makeEventItem('a'.repeat(30)),
            makeEventItem('b'.repeat(29)),
          ],
        },
        120,
        onePxCharMeasurer,
      ),
    ).toBe(86);
    // Wrapping resets cursorX to the wrapped item's width + gap: 80px -> cursor 90, 20px wraps -> cursor 30, 40px fits (70 <= 104) => 2 rows (86).
    expect(
      estimateLegendCardHeightPx(
        {
          ...baseCard,
          events: [
            makeEventItem('a'.repeat(62)),
            makeEventItem('b'.repeat(2)),
            makeEventItem('c'.repeat(22)),
          ],
        },
        120,
        onePxCharMeasurer,
      ),
    ).toBe(86);
    // Wrapped row cursorX includes LEGEND_EVENT_COLUMN_GAP_PX: 60px -> cursor 70, 50px wraps -> cursor 60, 50px wraps again (110 > 104, vs 100 without gap) => 3 rows (102).
    expect(
      estimateLegendCardHeightPx(
        {
          ...baseCard,
          events: [
            makeEventItem('a'.repeat(42)),
            makeEventItem('b'.repeat(32)),
            makeEventItem('c'.repeat(32)),
          ],
        },
        120,
        onePxCharMeasurer,
      ),
    ).toBe(102);

    // Single oversized event at cursorX === 0 stays on row 1 without wrapping to row 2 => 26 + 12 + 16 + 16 = 70.
    const singleWideEventCard: TimelineTypeLegendCardViewModel = {
      ...baseCard,
      events: [makeEventItem('very-long-event-name')],
    };
    expect(
      estimateLegendCardHeightPx(
        singleWideEventCard,
        88,
        fixedCharWidthMeasurer,
      ),
    ).toBe(70);

    // Both revisions and events add LEGEND_SECTION_GAP_PX (6): 26 + 12 + (16 + 16) + 6 + (16 + 16) = 108.
    const combinedCard: TimelineTypeLegendCardViewModel = {
      ...baseCard,
      revisions: [makeRevItem('ok')],
      events: [makeEventItem('ev')],
    };
    expect(
      estimateLegendCardHeightPx(combinedCard, 260, fixedCharWidthMeasurer),
    ).toBe(108);
  });

  // Verifies exact single-column boundary, balanced 2-column masonry heights, severity tie-breaks, icon darkening, luminance thresholds, and styleStore overrides.
  it('enforces exact single/two-column height boundaries, masonry balancing, severity tie-break order, light-color thresholds, and style overrides', () => {
    const shortRev = makeRevisionState(
      100,
      'ok',
      makeColor(0.2, 0.7, 0.3),
      RevisionStateStyle.NORMAL,
      'check',
    );
    const secondShortRev = makeRevisionState(
      101,
      'err',
      makeColor(0.8, 0.2, 0.2),
      RevisionStateStyle.DELETED,
    );
    // 27 chars * 6.5 = 175.5px: fits 1 line at 260px single-col (avail 216), wraps to 2 lines at 218px two-col (avail 174), and would fit 1 line if two-col width inflated to 226px (avail 182).
    const twoColBoundaryRev = makeRevisionState(
      102,
      'x'.repeat(27),
      makeColor(0.2, 0.5, 0.8),
    );
    // 34 chars * 6.5 = 221px: wraps to 2 lines at 260px single-col (avail 216), but would fit 1 line if single-col width inflated to 300px (avail 256).
    const singleColBoundaryRev = makeRevisionState(
      103,
      'y'.repeat(34),
      makeColor(0.2, 0.5, 0.8),
    );

    const typeA = makeTimelineType(10, 'typeA', '', makeColor(0, 0, 0, 0.5));
    const typeB = makeTimelineType(11, 'typeB', '', makeColor(0, 0, 0, 0.49));
    const typeC = makeTimelineType(
      12,
      'typeC',
      '',
      makeColor(0.72, 0.72, 0.72, 1),
    );
    const typeD = makeTimelineType(13, 'typeD', '', makeColor(0.1, 0.1, 0.1));
    const typeE = makeTimelineType(14, 'typeE', '', makeColor(0.1, 0.1, 0.1));

    // Exact 2-card single-column boundary: two 70px cards => 60 + 16 + (70 + 8 + 70) = 224.
    const twoCardsTimelines = [
      makeFakeTimeline(1, typeA, [
        { startTime: 1000n, endTime: 2000n, state: shortRev },
      ]),
      makeFakeTimeline(2, typeB, [
        { startTime: 1000n, endTime: 2000n, state: shortRev },
      ]),
    ];
    const atBoundaryVm = buildTimelineSceneLegendViewModel({
      timelines: twoCardsTimelines,
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 224,
      measureText: fixedCharWidthMeasurer,
    });
    expect(atBoundaryVm.columnLayout).toBe(
      TimelineLegendColumnLayout.SINGLE_COLUMN,
    );
    expect(atBoundaryVm.estimatedHeightPx).toBe(224);
    expect(atBoundaryVm.cards[0].hasLightChipBackground).toBeFalse();
    expect(atBoundaryVm.cards[1].hasLightChipBackground).toBeTrue();
    expect(atBoundaryVm.cards[0].revisions[0].iconColorCss).toBe(
      RendererConvertUtil.hdrColorToCSSColor([
        0.2 * 0.6,
        0.7 * 0.6,
        0.3 * 0.6,
        1,
      ]),
    );

    const belowBoundaryVm = buildTimelineSceneLegendViewModel({
      timelines: twoCardsTimelines,
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 223,
      measureText: fixedCharWidthMeasurer,
    });
    expect(belowBoundaryVm.columnLayout).toBe(
      TimelineLegendColumnLayout.TWO_COLUMN,
    );

    // Single-column wrapping at 260px: 26 + 12 + 16 + 28 = 82 card height => 60 + 16 + 82 = 158.
    const singleWrapVm = buildTimelineSceneLegendViewModel({
      timelines: [
        makeFakeTimeline(1, typeA, [
          { startTime: 1000n, endTime: 2000n, state: singleColBoundaryRev },
        ]),
      ],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 200,
      measureText: fixedCharWidthMeasurer,
    });
    expect(singleWrapVm.estimatedHeightPx).toBe(158);
    // Custom measurer must override defaultLegendTextMeasurer.
    const wideMeasureVm = buildTimelineSceneLegendViewModel({
      timelines: [
        makeFakeTimeline(1, typeA, [
          { startTime: 1000n, endTime: 2000n, state: shortRev },
        ]),
      ],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 200,
      measureText: () => 500,
    });
    expect(wideMeasureVm.estimatedHeightPx).toBeGreaterThan(
      buildTimelineSceneLegendViewModel({
        timelines: [
          makeFakeTimeline(1, typeA, [
            { startTime: 1000n, endTime: 2000n, state: shortRev },
          ]),
        ],
        styleStore: fallbackStyleStore,
        viewStartTimeNs: 1000n,
        viewEndTimeNs: 2000n,
        timelineFrameHeightPx: 200,
      }).estimatedHeightPx,
    );

    // 5-card two-column masonry without events:
    // A(70)->L(70), B(70)->R(70), C(89: 2 short revs)->L(70+8+89=167), D(82: twoColBoundaryRev wraps)->R(70+8+82=160), E(70)->R(160+8+70=238).
    // Total estimatedHeightPx = 60 + 16 + max(167, 238) = 314.
    const fiveCardVm = buildTimelineSceneLegendViewModel({
      timelines: [
        makeFakeTimeline(1, typeA, [
          { startTime: 1000n, endTime: 2000n, state: shortRev },
        ]),
        makeFakeTimeline(2, typeB, [
          { startTime: 1000n, endTime: 2000n, state: shortRev },
        ]),
        makeFakeTimeline(3, typeC, [
          { startTime: 1000n, endTime: 1500n, state: shortRev },
          { startTime: 1500n, endTime: 2000n, state: secondShortRev },
        ]),
        makeFakeTimeline(4, typeD, [
          { startTime: 1000n, endTime: 2000n, state: twoColBoundaryRev },
        ]),
        makeFakeTimeline(5, typeE, [
          { startTime: 1000n, endTime: 2000n, state: shortRev },
        ]),
      ],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 600,
      measureText: fixedCharWidthMeasurer,
    });
    expect(fiveCardVm.columnLayout).toBe(TimelineLegendColumnLayout.TWO_COLUMN);
    expect(fiveCardVm.hasEvents).toBeFalse();
    expect(fiveCardVm.leftColumnCards.map((c) => c.typeLabel)).toEqual([
      'typeA',
      'typeC',
    ]);
    expect(fiveCardVm.rightColumnCards.map((c) => c.typeLabel)).toEqual([
      'typeB',
      'typeD',
      'typeE',
    ]);
    expect(fiveCardVm.estimatedHeightPx).toBe(314);
    expect(fiveCardVm.cards[2].hasLightChipBackground).toBeTrue();

    // Reversed & zero-width time ranges, same-order severity tie-break by id, and styleStore timelineType override.
    const sameOrderHighId = makeSeverity(
      40,
      'SEV_HIGH_ID',
      10,
      makeColor(0.2, 0.2, 0.2),
    );
    const sameOrderLowId = makeSeverity(
      35,
      'SEV_LOW_ID',
      10,
      makeColor(0.2, 0.2, 0.2),
    );
    const overriddenType = makeTimelineType(
      10,
      'OverriddenType',
      'star',
      makeColor(0.2, 0.2, 0.2),
    );
    const overrideStyleStore: StyleStoreLike = {
      ...fallbackStyleStore,
      getTimelineType: (id: number) =>
        id === 10 ? overriddenType : fallbackStyleStore.getTimelineType(id),
    } as unknown as StyleStoreLike;

    const pointEventTimeline = makeFakeTimeline(
      1,
      typeA,
      [],
      [
        { timestamp: 1000n, logType: auditLogType, severity: sameOrderHighId },
        { timestamp: 1000n, logType: eventLogType, severity: sameOrderLowId },
      ],
    );
    const exactPointVm = buildTimelineSceneLegendViewModel({
      timelines: [pointEventTimeline],
      styleStore: overrideStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 1000n,
      timelineFrameHeightPx: 200,
      measureText: fixedCharWidthMeasurer,
    });
    expect(exactPointVm.cards[0].typeLabel).toBe('OverriddenType');
    expect(exactPointVm.severities.map((s) => s.id)).toEqual([35, 40]);

    const reversedRangeVm = buildTimelineSceneLegendViewModel({
      timelines: [pointEventTimeline],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 500n,
      timelineFrameHeightPx: 200,
      measureText: fixedCharWidthMeasurer,
    });
    expect(reversedRangeVm.cards.length).toBe(1);
    expect(reversedRangeVm.hasEvents).toBeTrue();
  });

  // Omits filterMatchKey when logQuery contains only whitespace.
  it('sets filterMatchKey to null when logQuery is whitespace-only', () => {
    const revAndEventTimeline = makeFakeTimeline(
      1,
      resourceType,
      [{ startTime: 1000n, endTime: 2000n, state: auditReadyState }],
      [{ timestamp: 1500n, logType: auditLogType, severity: errorSeverity }],
    );

    const vm = buildTimelineSceneLegendViewModel({
      timelines: [revAndEventTimeline],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 300,
      logQuery: '   ',
      measureText: fixedCharWidthMeasurer,
    });

    expect(vm.filterMatchKey).toBeNull();
    expect(vm.estimatedHeightPx).toBe(184);
  });

  // Trims logQuery, marks hasEvents true when events are present, and adds exact wrapped filter-key height plus row gap in single-column layout.
  it('populates filterMatchKey with trimmed wrapped query and exact height in single-column layout', () => {
    const revAndEventTimeline = makeFakeTimeline(
      1,
      resourceType,
      [{ startTime: 1000n, endTime: 2000n, state: auditReadyState }],
      [{ timestamp: 1500n, logType: auditLogType, severity: errorSeverity }],
    );

    const vm = buildTimelineSceneLegendViewModel({
      timelines: [revAndEventTimeline],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 300,
      logQuery: '  severity >= WARNING && body("OOMKilled")  ',
      measureText: fixedCharWidthMeasurer,
    });

    expect(vm.columnLayout).toBe(TimelineLegendColumnLayout.SINGLE_COLUMN);
    expect(vm.filterMatchKey).toEqual({
      queryText: 'severity >= WARNING && body("OOMKilled")',
      hasEvents: true,
    });
    expect(vm.estimatedHeightPx).toBe(278);
  });

  // Marks filterMatchKey hasEvents false when visible timelines contain revisions only.
  it('sets filterMatchKey hasEvents to false for revision-only timelines', () => {
    const revOnlyTimeline = makeFakeTimeline(2, containerType, [
      { startTime: 1000n, endTime: 2000n, state: auditReadyState },
    ]);

    const vm = buildTimelineSceneLegendViewModel({
      timelines: [revOnlyTimeline],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 300,
      logQuery: 'body("OOMKilled")',
      measureText: fixedCharWidthMeasurer,
    });

    expect(vm.filterMatchKey).toEqual({
      queryText: 'body("OOMKilled")',
      hasEvents: false,
    });
  });

  // Adds exact full-width filter match key height plus row gap above the two-column masonry cards.
  it('adds exact filter match key height and row gap in two-column layout', () => {
    const revAndEventTimeline = makeFakeTimeline(
      1,
      resourceType,
      [{ startTime: 1000n, endTime: 2000n, state: auditReadyState }],
      [{ timestamp: 1500n, logType: auditLogType, severity: errorSeverity }],
    );
    const revOnlyTimeline = makeFakeTimeline(2, containerType, [
      { startTime: 1000n, endTime: 2000n, state: auditReadyState },
    ]);
    const deletedTimeline = makeFakeTimeline(3, statusType, [
      { startTime: 1000n, endTime: 2000n, state: deletedState },
    ]);

    const vm = buildTimelineSceneLegendViewModel({
      timelines: [revAndEventTimeline, revOnlyTimeline, deletedTimeline],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 600,
      logQuery: 'severity >= ERROR',
      measureText: fixedCharWidthMeasurer,
    });

    expect(vm.columnLayout).toBe(TimelineLegendColumnLayout.TWO_COLUMN);
    expect(vm.filterMatchKey).toEqual({
      queryText: 'severity >= ERROR',
      hasEvents: true,
    });
    expect(vm.estimatedHeightPx).toBe(304);
  });

  // Falls back to the default canvas text measurer when measureText is omitted with an active logQuery.
  it('estimates filter match key height with the default text measurer when measureText is omitted', () => {
    const revOnlyTimeline = makeFakeTimeline(2, containerType, [
      { startTime: 1000n, endTime: 2000n, state: auditReadyState },
    ]);

    const vm = buildTimelineSceneLegendViewModel({
      timelines: [revOnlyTimeline],
      styleStore: fallbackStyleStore,
      viewStartTimeNs: 1000n,
      viewEndTimeNs: 2000n,
      timelineFrameHeightPx: 300,
      logQuery: 'severity >= WARNING',
    });

    expect(vm.filterMatchKey).toEqual({
      queryText: 'severity >= WARNING',
      hasEvents: false,
    });
    expect(vm.estimatedHeightPx).toBeGreaterThan(200);
  });
});
