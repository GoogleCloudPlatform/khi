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
});
