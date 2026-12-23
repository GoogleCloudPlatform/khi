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

import { Meta, StoryObj, componentWrapperDecorator } from '@storybook/angular';
import {
  TimelineCalloutPlacement,
  TimelineConnectorStyle,
  TimelineExcerptKind,
  TimelineExcerptLineKind,
  TimelineMarkerStyle,
  TimelineSpanLabelPlacement,
  TimelineSpanPattern,
} from 'src/app/common/schema/timeline-render-types';
import { TimelineSceneOverlayComponent } from 'src/app/pages/timeline-render/components/timeline-scene-overlay.component';
import { buildTimelineSceneViewModel } from 'src/app/pages/timeline-render/timeline-render-scene-builder';

const meta: Meta<TimelineSceneOverlayComponent> = {
  title: 'TimelineRender/TimelineSceneOverlay',
  component: TimelineSceneOverlayComponent,
  tags: ['autodocs'],
  parameters: {
    layout: 'fullscreen',
  },
};

export default meta;
type Story = StoryObj<TimelineSceneOverlayComponent>;

const mockScene = buildTimelineSceneViewModel({
  indexPaneWidthPx: 420,
  viewportLeftTimeMs: 1_000_000,
  pixelsPerMs: 0.01,
  rows: [
    { id: 1, heightPx: 50 },
    { id: 2, heightPx: 50 },
    { id: 3, heightPx: 50 },
  ],
  overlay: {
    palette: [
      {
        id: 'trigger',
        main: '#b45309',
        onMain: '#fafafa',
        soft: 'rgba(180, 83, 9, 0.13)',
        surface: '#f8eee6',
      },
      {
        id: 'victim',
        main: '#d32f2f',
        onMain: '#fafafa',
        soft: 'rgba(211, 47, 47, 0.13)',
        surface: '#fbeaea',
      },
    ],
    markers: [
      {
        id: 'm1',
        badge: '1',
        label: 'Node NotReady',
        style: TimelineMarkerStyle.PIN,
        paletteId: 'victim',
        timeMs: 1_015_000,
        timeLabel: '10:00:15',
        timelineId: 1,
      },
      {
        id: 'm2',
        badge: 'TICKET',
        label: 'Customer alert reported',
        style: TimelineMarkerStyle.REFERENCE,
        paletteId: 'default-reference',
        timeMs: 1_042_000,
        timeLabel: '10:00:42',
      },
    ],
    spans: [
      {
        id: 'sp1',
        label: 'Missing kubelet logs',
        startTimeMs: 1_015_000,
        endTimeMs: 1_060_000,
        durationLabel: '45s',
        timelineIds: [1, 2],
        pattern: TimelineSpanPattern.HATCHED,
        paletteId: 'trigger',
      },
    ],
    rowHighlights: [
      {
        id: 'rh1',
        roleLabel: 'TRIGGER · Node',
        timelineIds: [1],
        paletteId: 'victim',
      },
    ],
    dimUnlistedRows: true,
    connectors: [
      {
        id: 'c1',
        badge: '1',
        label: '+18s',
        style: TimelineConnectorStyle.CURVE,
        paletteId: 'victim',
        fromTimeMs: 1_015_000,
        fromTimelineId: 1,
        toTimeMs: 1_033_000,
        toTimelineId: 3,
      },
    ],
    callouts: [
      {
        id: 'cal1',
        label: 'Pod evicted after taint',
        placement: TimelineCalloutPlacement.RIGHT,
        paletteId: 'default',
        timeMs: 1_033_000,
        timelineId: 3,
      },
    ],
    excerpts: [
      {
        id: 'ex1',
        kind: TimelineExcerptKind.DIFF,
        badge: 'E1',
        paletteId: 'victim',
        timeMs: 1_015_000,
        timeLabel: '10:00:15',
        timelineId: 1,
        resourcePath: 'node · gke-pool-1',
        title: 'Patch · Resource exists',
        subtitle: '+1 / -1 · 6 diff lines',
        logTimestamp: '2026-10-01T10:00:15Z',
        insertId: 'audit-node-pool-1',
        lines: [
          {
            kind: TimelineExcerptLineKind.ADDED,
            newLineNum: 10,
            text: 'status: False',
          },
        ],
      },
    ],
  },
});

function createStageWrapperDecorator(widthPx: number, heightPx: number) {
  return componentWrapperDecorator(
    (story) => `
      <div style="position: relative; width: ${widthPx}px; height: ${heightPx}px; background: #fafafa; border: 1px solid #e0e0e0;">
        ${story}
      </div>`,
  );
}

export const Default: Story = {
  decorators: [
    createStageWrapperDecorator(
      mockScene.stageWidthPx,
      mockScene.stageHeightPx,
    ),
  ],
  args: {
    scene: mockScene,
    interactiveMode: true,
    hoveredBadge: null,
  },
};

const compactRowAboveSpanScene = buildTimelineSceneViewModel({
  indexPaneWidthPx: 420,
  viewportLeftTimeMs: 1_000_000,
  pixelsPerMs: 0.01,
  rows: [
    { id: 1, heightPx: 25 },
    { id: 2, heightPx: 25 },
    { id: 3, heightPx: 50 },
    { id: 4, heightPx: 50 },
  ],
  overlay: {
    palette: [
      {
        id: 'before',
        main: '#1976d2',
        onMain: '#fafafa',
        soft: 'rgba(25, 118, 210, 0.13)',
        surface: '#e8f1fb',
      },
      {
        id: 'after',
        main: '#b45309',
        onMain: '#fafafa',
        soft: 'rgba(180, 83, 9, 0.13)',
        surface: '#f8eee6',
      },
      {
        id: 'victim',
        main: '#d32f2f',
        onMain: '#fafafa',
        soft: 'rgba(211, 47, 47, 0.13)',
        surface: '#fbeaea',
      },
    ],
    markers: [
      {
        id: 'm-scale-down',
        badge: '1',
        label: 'HPA desiredReplicas scaled down',
        style: TimelineMarkerStyle.PIN,
        paletteId: 'after',
        timeMs: 1_035_000,
        timeLabel: '01:56:00',
        timelineId: 2,
      },
    ],
    spans: [
      {
        id: 'sp-before',
        label: 'averageUtilization: 20 ~ 27%',
        startTimeMs: 1_010_000,
        endTimeMs: 1_032_000,
        durationLabel: '22s',
        timelineIds: [2],
        pattern: TimelineSpanPattern.OUTLINE,
        hideDuration: true,
        paletteId: 'before',
      },
      {
        id: 'sp-after',
        label: 'averageUtilization: 1 ~ 2%',
        startTimeMs: 1_035_000,
        endTimeMs: 1_072_000,
        durationLabel: '37s',
        timelineIds: [2],
        pattern: TimelineSpanPattern.SOLID,
        hideDuration: true,
        paletteId: 'after',
      },
      {
        id: 'sp-tall-inside',
        label: 'Tall subtree span (inside chip + duration)',
        startTimeMs: 1_035_000,
        endTimeMs: 1_085_000,
        durationLabel: '50s',
        timelineIds: [3, 4],
        pattern: TimelineSpanPattern.HATCHED,
        labelPlacement: TimelineSpanLabelPlacement.AUTO,
        paletteId: 'victim',
      },
    ],
  },
});

export const CompactRowAboveSpanLabels: Story = {
  decorators: [
    createStageWrapperDecorator(
      compactRowAboveSpanScene.stageWidthPx,
      compactRowAboveSpanScene.stageHeightPx,
    ),
  ],
  args: {
    scene: compactRowAboveSpanScene,
    interactiveMode: true,
    hoveredBadge: null,
  },
};

interface MockTrackRow {
  readonly label: string;
  readonly chip: string;
  readonly heightPx: number;
  readonly barColor: string;
  readonly barLeftPct: number;
  readonly barWidthPct: number;
}

function createMockTimelineBackdropDecorator(
  widthPx: number,
  heightPx: number,
  leftGutterWidthPx: number,
  indexPaneWidthPx: number,
  topBandHeightPx: number,
  rows: readonly MockTrackRow[],
) {
  const chartLeftPx = leftGutterWidthPx + indexPaneWidthPx + 8;
  const chartWidthPx = widthPx - chartLeftPx;
  let cursorY = topBandHeightPx + 60;
  const rowMarkup = rows
    .map((row) => {
      const top = cursorY;
      cursorY += row.heightPx;
      const barPad = row.heightPx < 38 ? 4 : 10;
      const barHeight = row.heightPx - barPad * 2;
      return `
        <div style="position: absolute; left: ${leftGutterWidthPx}px; top: ${top}px; width: ${indexPaneWidthPx}px; height: ${row.heightPx}px; box-sizing: border-box; border-bottom: 1px solid #d0d0d0; display: grid; grid-template-columns: 1fr auto; align-items: center; padding: 0 8px 0 14px; font-family: Roboto, sans-serif; font-size: ${row.heightPx < 38 ? 11 : 13}px; color: #212121; background: #ffffff;">
          <span style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">${row.label}</span>
          <span style="margin-left: 8px; padding: 1px 5px; border-radius: 3px; font-size: 9px; font-weight: 500; background: #37474f; color: #fafafa;">${row.chip}</span>
        </div>
        <div style="position: absolute; left: ${chartLeftPx}px; top: ${top}px; width: ${chartWidthPx}px; height: ${row.heightPx}px; box-sizing: border-box; border-bottom: 1px solid #e0e0e0; background: #ffffff;">
          <div style="position: absolute; left: ${row.barLeftPct}%; top: ${barPad}px; width: ${row.barWidthPct}%; height: ${barHeight}px; border-radius: 2px; background: ${row.barColor};"></div>
        </div>`;
    })
    .join('');

  return componentWrapperDecorator(
    (story) => `
      <div style="position: relative; width: ${widthPx}px; height: ${heightPx}px; background: #fafafa; border: 1px solid #e0e0e0; overflow: hidden;">
        <div style="position: absolute; left: ${leftGutterWidthPx}px; top: ${topBandHeightPx}px; width: ${indexPaneWidthPx}px; height: 60px; box-sizing: border-box; background: #ffffff; border-bottom: 1px solid #bdbdbd; display: flex; align-items: center; padding: 0 12px; font-family: Roboto, sans-serif; font-size: 12px; font-weight: 600; letter-spacing: 0.04em; text-transform: uppercase; color: #616161;">Resources</div>
        <div style="position: absolute; left: ${leftGutterWidthPx + indexPaneWidthPx}px; top: ${topBandHeightPx}px; width: 8px; height: ${heightPx - topBandHeightPx}px; background: #3949ab;"></div>
        <div style="position: absolute; left: ${chartLeftPx}px; top: ${topBandHeightPx}px; width: ${chartWidthPx}px; height: 60px; box-sizing: border-box; background: #ffffff; border-bottom: 1px solid #bdbdbd;"></div>
        ${rowMarkup}
        <div style="position: absolute; inset: 0;">${story}</div>
      </div>`,
  );
}

const multiGroupRows: readonly MockTrackRow[] = [
  {
    label: 'gke-prod-pool-a1b2',
    chip: 'Node',
    heightPx: 50,
    barColor: '#2e7d32',
    barLeftPct: 4,
    barWidthPct: 86,
  },
  {
    label: 'MemoryPressure',
    chip: 'Condition',
    heightPx: 25,
    barColor: '#ef6c00',
    barLeftPct: 30,
    barWidthPct: 32,
  },
  {
    label: 'kube-dns-5b7c8d',
    chip: 'Pod',
    heightPx: 50,
    barColor: '#00897b',
    barLeftPct: 4,
    barWidthPct: 90,
  },
  {
    label: 'checkout-api-6d8f9b',
    chip: 'Pod',
    heightPx: 50,
    barColor: '#c62828',
    barLeftPct: 28,
    barWidthPct: 42,
  },
  {
    label: 'app (container)',
    chip: 'Container',
    heightPx: 25,
    barColor: '#d32f2f',
    barLeftPct: 30,
    barWidthPct: 36,
  },
  {
    label: 'worker-batch-9a2e1f',
    chip: 'Pod',
    heightPx: 50,
    barColor: '#1565c0',
    barLeftPct: 8,
    barWidthPct: 78,
  },
  {
    label: 'metrics-server-4c1d',
    chip: 'Pod',
    heightPx: 50,
    barColor: '#6a1b9a',
    barLeftPct: 2,
    barWidthPct: 92,
  },
  {
    label: 'checkout-api-7c9a4d',
    chip: 'Pod',
    heightPx: 50,
    barColor: '#2e7d32',
    barLeftPct: 58,
    barWidthPct: 36,
  },
];

const leftGutterMultiGroupScene = buildTimelineSceneViewModel({
  indexPaneWidthPx: 340,
  viewportLeftTimeMs: 1_000_000,
  pixelsPerMs: 0.01,
  rows: multiGroupRows.map((row, index) => ({
    id: index + 1,
    heightPx: row.heightPx,
  })),
  overlay: {
    palette: [
      {
        id: 'trigger',
        main: '#b45309',
        onMain: '#fafafa',
        soft: 'rgba(180, 83, 9, 0.13)',
        surface: '#f8eee6',
      },
      {
        id: 'victim',
        main: '#d32f2f',
        onMain: '#fafafa',
        soft: 'rgba(211, 47, 47, 0.13)',
        surface: '#fbeaea',
      },
      {
        id: 'cascade',
        main: '#6a1b9a',
        onMain: '#fafafa',
        soft: 'rgba(106, 27, 154, 0.13)',
        surface: '#f3e5f5',
      },
      {
        id: 'recovery',
        main: '#2e7d32',
        onMain: '#fafafa',
        soft: 'rgba(46, 125, 50, 0.13)',
        surface: '#e8f5e9',
      },
    ],
    rowHighlights: [
      {
        id: 'rh-trigger',
        roleLabel: 'TRIGGER · Node',
        timelineIds: [1],
        paletteId: 'trigger',
      },
      {
        id: 'rh-cond',
        roleLabel: 'SIGNAL · Compact',
        timelineIds: [2],
        paletteId: 'cascade',
      },
      {
        id: 'rh-victim',
        roleLabel: 'VICTIM · Pod Subtree',
        timelineIds: [4, 5],
        paletteId: 'victim',
      },
      {
        id: 'rh-recovery',
        roleLabel: 'RECOVERY · Replacement',
        timelineIds: [8],
        paletteId: 'recovery',
      },
    ],
    dimUnlistedRows: true,
  },
});

export const LeftGutterMultiGroupComparison: Story = {
  decorators: [
    createMockTimelineBackdropDecorator(
      leftGutterMultiGroupScene.stageWidthPx,
      leftGutterMultiGroupScene.stageHeightPx,
      leftGutterMultiGroupScene.leftGutterWidthPx,
      leftGutterMultiGroupScene.indexPaneWidthPx,
      leftGutterMultiGroupScene.topBandHeightPx,
      multiGroupRows,
    ),
  ],
  args: {
    scene: leftGutterMultiGroupScene,
    interactiveMode: false,
    hoveredBadge: null,
  },
};

const edgeCaseRows: readonly MockTrackRow[] = [
  {
    label: 'frontend-deployment',
    chip: 'Deployment',
    heightPx: 50,
    barColor: '#1976d2',
    barLeftPct: 5,
    barWidthPct: 88,
  },
  {
    label: 'frontend-pod-a',
    chip: 'Pod',
    heightPx: 50,
    barColor: '#c62828',
    barLeftPct: 12,
    barWidthPct: 72,
  },
  {
    label: 'frontend-container-a',
    chip: 'Container',
    heightPx: 25,
    barColor: '#ef6c00',
    barLeftPct: 14,
    barWidthPct: 68,
  },
  {
    label: 'frontend-pod-b',
    chip: 'Pod',
    heightPx: 50,
    barColor: '#2e7d32',
    barLeftPct: 20,
    barWidthPct: 64,
  },
  {
    label: 'ingress-controller',
    chip: 'Pod',
    heightPx: 50,
    barColor: '#00838f',
    barLeftPct: 8,
    barWidthPct: 84,
  },
  {
    label: 'backend-pod-c',
    chip: 'Pod',
    heightPx: 50,
    barColor: '#6a1b9a',
    barLeftPct: 25,
    barWidthPct: 62,
  },
  {
    label: 'unhighlighted-row',
    chip: 'Pod',
    heightPx: 50,
    barColor: '#546e7a',
    barLeftPct: 10,
    barWidthPct: 80,
  },
];

const leftGutterEdgeCasesScene = buildTimelineSceneViewModel({
  indexPaneWidthPx: 340,
  viewportLeftTimeMs: 1_000_000,
  pixelsPerMs: 0.01,
  rows: edgeCaseRows.map((row, index) => ({
    id: index + 1,
    heightPx: row.heightPx,
  })),
  overlay: {
    palette: [
      {
        id: 'outer',
        main: '#1565c0',
        onMain: '#fafafa',
        soft: 'rgba(21, 101, 192, 0.13)',
        surface: '#e3f2fd',
      },
      {
        id: 'inner',
        main: '#d32f2f',
        onMain: '#fafafa',
        soft: 'rgba(211, 47, 47, 0.13)',
        surface: '#ffebee',
      },
      {
        id: 'rail',
        main: '#00695c',
        onMain: '#fafafa',
        soft: 'rgba(0, 105, 92, 0.13)',
        surface: '#e0f2f1',
      },
      {
        id: 'wrap',
        main: '#6a1b9a',
        onMain: '#fafafa',
        soft: 'rgba(106, 27, 154, 0.13)',
        surface: '#f3e5f5',
      },
    ],
    rowHighlights: [
      {
        id: 'rh-outer',
        roleLabel: 'Plain multi-word label wrapping cleanly onto two lines',
        timelineIds: [1, 2, 3, 4],
        paletteId: 'outer',
      },
      {
        id: 'rh-inner',
        roleLabel: 'A · AFFECTED · a1b2',
        timelineIds: [2, 3],
        paletteId: 'inner',
      },
      { id: 'rh-rail', roleLabel: '   ', timelineIds: [3], paletteId: 'rail' },
      {
        id: 'rh-noncontig',
        roleLabel: 'SHARED · NonContiguous',
        timelineIds: [4, 6],
        paletteId: 'wrap',
      },
    ],
    dimUnlistedRows: false,
  },
});

export const LeftGutterEdgeCases: Story = {
  decorators: [
    createMockTimelineBackdropDecorator(
      leftGutterEdgeCasesScene.stageWidthPx,
      leftGutterEdgeCasesScene.stageHeightPx,
      leftGutterEdgeCasesScene.leftGutterWidthPx,
      leftGutterEdgeCasesScene.indexPaneWidthPx,
      leftGutterEdgeCasesScene.topBandHeightPx,
      edgeCaseRows,
    ),
  ],
  args: {
    scene: leftGutterEdgeCasesScene,
    interactiveMode: false,
    hoveredBadge: null,
  },
};
