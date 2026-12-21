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

import { Meta, StoryObj } from '@storybook/angular';
import {
  TimelineExcerptKind,
  TimelineExcerptLineKind,
} from 'src/app/common/schema/timeline-render-types';
import { TimelineEvidenceDeckComponent } from 'src/app/pages/timeline-render/components/timeline-evidence-deck.component';
import { buildTimelineSceneViewModel } from 'src/app/pages/timeline-render/timeline-render-scene-builder';

const meta: Meta<TimelineEvidenceDeckComponent> = {
  title: 'TimelineRender/TimelineEvidenceDeck',
  component: TimelineEvidenceDeckComponent,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<TimelineEvidenceDeckComponent>;

const mockScene = buildTimelineSceneViewModel({
  indexPaneWidthPx: 420,
  viewportLeftTimeMs: 1_000_000,
  pixelsPerMs: 0.01,
  rows: [
    { id: 1, heightPx: 50 },
    { id: 2, heightPx: 50 },
  ],
  overlay: {
    palette: [
      {
        id: 'victim',
        main: '#d32f2f',
        onMain: '#fafafa',
        soft: 'rgba(211, 47, 47, 0.13)',
        surface: '#fbeaea',
      },
      {
        id: 'trigger',
        main: '#b45309',
        onMain: '#fafafa',
        soft: 'rgba(180, 83, 9, 0.13)',
        surface: '#f8eee6',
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
        principal: 'system:node:gke-pool-1',
        title: 'Patch · Resource exists',
        subtitle: '+2 / -1 · 12 diff lines',
        logTimestamp: '2026-10-01T10:00:15.204918Z',
        insertId: '18f9c2a4e7b01d3f',
        revisionIndex: 3,
        callouts: [
          {
            id: 'c1',
            lineIndex: 4,
            label: 'Readiness flipped',
            paletteId: 'victim',
          },
          { id: 'c2', lineIndex: 6, paletteId: 'trigger' },
        ],
        lines: [
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            oldLineNum: 9,
            newLineNum: 9,
            text: 'status:',
            ancestor: true,
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            oldLineNum: 10,
            newLineNum: 10,
            text: '  conditions:',
            ancestor: true,
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            oldLineNum: 18,
            newLineNum: 18,
            text: '  - type: Ready',
            ancestor: true,
          },
          {
            kind: TimelineExcerptLineKind.DELETED,
            oldLineNum: 19,
            text: '    status: "True"',
          },
          {
            kind: TimelineExcerptLineKind.ADDED,
            newLineNum: 19,
            text: '    status: "False"',
            parts: [
              { text: '    status: ' },
              { text: '"False"', calloutId: 'c1' },
            ],
          },
          {
            kind: TimelineExcerptLineKind.OMITTED,
            text: '6 unchanged lines omitted',
            omitted: 6,
          },
          {
            kind: TimelineExcerptLineKind.ADDED,
            newLineNum: 26,
            text: '    reason: KubeletNotReady',
            parts: [
              { text: '    reason: ' },
              { text: 'KubeletNotReady', calloutId: 'c2' },
            ],
          },
        ],
        note: 'Node readiness flipped to False due to PLEG stall',
      },
      {
        id: 'ex-manifest',
        kind: TimelineExcerptKind.MANIFEST,
        badge: 'E2',
        paletteId: 'trigger',
        timeMs: 1_024_000,
        timeLabel: '10:00:24',
        timelineId: 2,
        resourcePath: 'horizontalpodautoscaler · prod/checkout-hpa',
        principal: 'alice@example.com',
        title: 'Manifest · Resource exists',
        subtitle: '28 lines',
        revisionIndex: 0,
        callouts: [
          {
            id: 'c1',
            lineIndex: 5,
            label: 'Target block',
            paletteId: 'trigger',
          },
        ],
        lines: [
          {
            kind: TimelineExcerptLineKind.OMITTED,
            text: '5 lines omitted',
            omitted: 5,
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 6,
            text: 'spec:',
            ancestor: true,
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 9,
            text: '  metrics:',
            ancestor: true,
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 10,
            text: '  - resource:',
            ancestor: true,
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 11,
            text: '      name: cpu',
            ancestor: true,
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 12,
            text: '      target:',
            parts: [{ text: '      ' }, { text: 'target:', calloutId: 'c1' }],
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 13,
            text: '        averageUtilization: 40',
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 14,
            text: '        type: Utilization',
          },
          {
            kind: TimelineExcerptLineKind.OMITTED,
            text: '14 lines omitted',
            omitted: 14,
          },
        ],
        note: 'Static CPU target threshold remained 40% throughout incident',
      },
      {
        id: 'ex2',
        kind: TimelineExcerptKind.LOG,
        badge: 'E3',
        paletteId: 'trigger',
        timeMs: 1_033_000,
        timeLabel: '10:00:33',
        timelineId: 2,
        resourcePath: 'pod · prod/checkout-7d9c',
        title: 'k8s-event · Warning',
        subtitle: '9 lines',
        logTimestamp: '2026-10-01T10:00:33.008412Z',
        insertId: 'evt-probe-checkout-7d9c',
        logId: 1094,
        callouts: [
          {
            id: 'c1',
            lineIndex: 0,
            label: 'Probe returned 503',
            paletteId: 'victim',
          },
          {
            id: 'c2',
            lineIndex: 1,
            label: 'Event reason',
            paletteId: 'trigger',
          },
        ],
        lines: [
          {
            kind: TimelineExcerptLineKind.SUMMARY,
            text: 'Liveness probe failed: HTTP 503',
            parts: [
              { text: 'Liveness probe failed: ' },
              { text: 'HTTP 503', calloutId: 'c1' },
            ],
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 7,
            text: 'reason: Unhealthy',
            parts: [
              { text: 'reason: ' },
              { text: 'Unhealthy', calloutId: 'c2' },
            ],
          },
        ],
        note: 'Container killed after three consecutive probe failures',
      },
    ],
  },
});

export const Default: Story = {
  args: {
    deck: mockScene.deck,
    stageWidthPx: mockScene.stageWidthPx,
    interactiveMode: true,
    hoveredBadge: null,
  },
};

const wrappedGridScene = buildTimelineSceneViewModel({
  indexPaneWidthPx: 420,
  viewportLeftTimeMs: 1_000_000,
  pixelsPerMs: 0.01,
  rows: [
    { id: 1, heightPx: 50 },
    { id: 2, heightPx: 50 },
  ],
  overlay: {
    palette: [
      {
        id: 'victim',
        main: '#d32f2f',
        onMain: '#fafafa',
        soft: 'rgba(211, 47, 47, 0.13)',
        surface: '#fbeaea',
      },
      {
        id: 'trigger',
        main: '#b45309',
        onMain: '#fafafa',
        soft: 'rgba(180, 83, 9, 0.13)',
        surface: '#f8eee6',
      },
      {
        id: 'exporter',
        main: '#5e35b1',
        onMain: '#fafafa',
        soft: 'rgba(94, 53, 177, 0.13)',
        surface: '#efebf7',
      },
    ],
    excerpts: [
      {
        id: 'ex-grid-1',
        kind: TimelineExcerptKind.DIFF,
        badge: 'E1',
        paletteId: 'trigger',
        timeMs: 1_012_000,
        timeLabel: '10:00:12',
        timelineId: 1,
        resourcePath: 'node · gke-pool-1',
        principal: 'system:node:gke-pool-1',
        title: 'Patch · Resource exists',
        subtitle: '+2 / -2 · 14 diff lines',
        revisionIndex: 2,
        lines: [
          {
            kind: TimelineExcerptLineKind.DELETED,
            oldLineNum: 16,
            text: '  lastHeartbeatTime: "2026-10-01T09:55:12Z"',
          },
          {
            kind: TimelineExcerptLineKind.ADDED,
            newLineNum: 16,
            text: '  lastHeartbeatTime: "2026-10-01T10:00:12Z"',
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            oldLineNum: 17,
            newLineNum: 17,
            text: '  reason: NodeSysctlChange',
          },
        ],
        note: 'Node heartbeat update before HPA conflict',
      },
      {
        id: 'ex-grid-2',
        kind: TimelineExcerptKind.DIFF,
        badge: 'E2',
        paletteId: 'victim',
        timeMs: 1_025_000,
        timeLabel: '10:00:25',
        timelineId: 2,
        resourcePath: 'horizontalpodautoscaler · gke-managed-cim/metrics',
        principal: 'system:serviceaccount:gke-managed-cim:vpa-recommender',
        title: 'Update · Resource exists',
        subtitle: '+1 / -1 · 8 diff lines',
        revisionIndex: 4,
        lines: [
          {
            kind: TimelineExcerptLineKind.DELETED,
            oldLineNum: 13,
            text: '  resourceVersion: "1789351196414191018"',
          },
          {
            kind: TimelineExcerptLineKind.ADDED,
            newLineNum: 13,
            text: '  resourceVersion: "1789351406375103018"',
          },
        ],
        note: 'HPA resourceVersion advanced concurrently',
      },
      {
        id: 'ex-grid-3',
        kind: TimelineExcerptKind.LOG,
        badge: 'E3',
        paletteId: 'victim',
        timeMs: 1_025_050,
        timeLabel: '10:00:25',
        timelineId: 2,
        resourcePath: 'horizontalpodautoscaler · gke-managed-cim/metrics',
        title: 'k8s audit · ERROR',
        subtitle: '183 lines',
        logId: 11601,
        callouts: [
          {
            id: 'c1',
            lineIndex: 1,
            label: 'Optimistic lock conflict',
            paletteId: 'victim',
          },
        ],
        lines: [
          {
            kind: TimelineExcerptLineKind.SUMMARY,
            text: 'Operation cannot be fulfilled on horizontalpodautoscalers.autoscaling "metrics": the object has been modified; please apply your changes to the latest version and try again',
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 166,
            text: '  code: 409',
            parts: [{ text: '  ' }, { text: 'code: 409', calloutId: 'c1' }],
          },
        ],
        note: 'vpa-recommender status update rejected with HTTP 409 Conflict',
      },
      {
        id: 'ex-grid-4',
        kind: TimelineExcerptKind.LOG,
        badge: 'E4',
        paletteId: 'exporter',
        timeMs: 1_090_000,
        timeLabel: '10:01:30',
        timelineId: 2,
        resourcePath: 'pod · kube-system/core-metrics-exporter',
        title: 'container · ERROR',
        subtitle: '21 lines',
        logId: 81953,
        lines: [
          {
            kind: TimelineExcerptLineKind.SUMMARY,
            text: 'Exporting failed: rpc error: code = DeadlineExceeded desc = context deadline exceeded while flushing metric batch to Google Cloud Monitoring',
          },
        ],
        note: 'Exporter RPC deadline exceeded during contention',
      },
    ],
  },
});

export const WrappedTwoByTwoGrid: Story = {
  args: {
    deck: wrappedGridScene.deck,
    stageWidthPx: wrappedGridScene.stageWidthPx,
    interactiveMode: true,
    hoveredBadge: null,
  },
};

const sevenCardScene = buildTimelineSceneViewModel({
  indexPaneWidthPx: 420,
  viewportLeftTimeMs: 1_000_000,
  pixelsPerMs: 0.01,
  rows: [
    { id: 1, heightPx: 50 },
    { id: 2, heightPx: 50 },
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
      {
        id: 'recovery',
        main: '#2e7d32',
        onMain: '#fafafa',
        soft: 'rgba(46, 125, 50, 0.13)',
        surface: '#ebf4ec',
      },
    ],
    excerpts: [
      {
        id: 'ex-7-1',
        kind: TimelineExcerptKind.DIFF,
        badge: 'E1',
        paletteId: 'trigger',
        timeMs: 1_008_000,
        timeLabel: '10:00:08',
        timelineId: 1,
        resourcePath: 'deployment · prod/checkout',
        principal: 'alice@example.com',
        title: 'Patch · Resource exists',
        subtitle: '+1 / -1 · 6 diff lines',
        revisionIndex: 1,
        lines: [
          {
            kind: TimelineExcerptLineKind.DELETED,
            oldLineNum: 12,
            text: '  image: app:v1.2.0',
          },
          {
            kind: TimelineExcerptLineKind.ADDED,
            newLineNum: 12,
            text: '  image: app:v1.3.0',
          },
        ],
        note: 'Operator rolled out v1.3.0',
      },
      {
        id: 'ex-7-2',
        kind: TimelineExcerptKind.DIFF,
        badge: 'E2',
        paletteId: 'trigger',
        timeMs: 1_016_000,
        timeLabel: '10:00:16',
        timelineId: 1,
        resourcePath: 'replicaset · prod/checkout-6f8b',
        principal: 'system:serviceaccount:kube-system:deployment-controller',
        title: 'Create · Resource exists',
        subtitle: '+4 / -0 · 4 diff lines',
        revisionIndex: 0,
        callouts: [
          {
            id: 'c1',
            lineIndex: 5,
            label: 'Target block',
            paletteId: 'trigger',
          },
        ],
        lines: [
          {
            kind: TimelineExcerptLineKind.ADDED,
            newLineNum: 8,
            text: '  replicas: 3',
          },
        ],
      },
      {
        id: 'ex-7-3',
        kind: TimelineExcerptKind.MANIFEST,
        badge: 'E3',
        paletteId: 'trigger',
        timeMs: 1_024_000,
        timeLabel: '10:00:24',
        timelineId: 2,
        resourcePath: 'pod · prod/checkout-6f8b-abc',
        principal: 'system:kube-scheduler',
        title: 'Manifest · Scheduled',
        subtitle: '32 lines',
        revisionIndex: 1,
        lines: [
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 14,
            text: '  nodeName: gke-pool-1',
          },
        ],
      },
      {
        id: 'ex-7-4',
        kind: TimelineExcerptKind.DIFF,
        badge: 'E4',
        paletteId: 'victim',
        timeMs: 1_032_000,
        timeLabel: '10:00:32',
        timelineId: 2,
        resourcePath: 'node · gke-pool-1',
        principal: 'system:node:gke-pool-1',
        title: 'Patch · Condition False',
        subtitle: '+1 / -1 · 4 diff lines',
        revisionIndex: 2,
        lines: [
          {
            kind: TimelineExcerptLineKind.DELETED,
            oldLineNum: 19,
            text: '    status: "True"',
          },
          {
            kind: TimelineExcerptLineKind.ADDED,
            newLineNum: 19,
            text: '    status: "False"',
          },
        ],
      },
      {
        id: 'ex-7-5',
        kind: TimelineExcerptKind.LOG,
        badge: 'E5',
        paletteId: 'victim',
        timeMs: 1_040_000,
        timeLabel: '10:00:40',
        timelineId: 2,
        resourcePath: 'pod · prod/checkout-6f8b-abc',
        title: 'k8s-event · Warning',
        subtitle: '4 lines',
        logId: 501,
        lines: [
          {
            kind: TimelineExcerptLineKind.SUMMARY,
            text: 'OOMKilled: container exceeded 512Mi limit',
          },
        ],
      },
      {
        id: 'ex-7-6',
        kind: TimelineExcerptKind.DIFF,
        badge: 'E6',
        paletteId: 'recovery',
        timeMs: 1_048_000,
        timeLabel: '10:00:48',
        timelineId: 1,
        resourcePath: 'deployment · prod/checkout',
        principal: 'bob@example.com',
        title: 'Patch · Resource exists',
        subtitle: '+1 / -1 · 6 diff lines',
        revisionIndex: 2,
        lines: [
          {
            kind: TimelineExcerptLineKind.DELETED,
            oldLineNum: 12,
            text: '  image: app:v1.3.0',
          },
          {
            kind: TimelineExcerptLineKind.ADDED,
            newLineNum: 12,
            text: '  image: app:v1.2.0',
          },
        ],
        note: 'Rolled back to v1.2.0',
      },
      {
        id: 'ex-7-7',
        kind: TimelineExcerptKind.MANIFEST,
        badge: 'E7',
        paletteId: 'recovery',
        timeMs: 1_056_000,
        timeLabel: '10:00:56',
        timelineId: 2,
        resourcePath: 'pod · prod/checkout-5e4a-xyz',
        principal: 'system:serviceaccount:kube-system:replicaset-controller',
        title: 'Manifest · Running',
        subtitle: '34 lines',
        revisionIndex: 2,
        lines: [
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 21,
            text: '  phase: Running',
          },
        ],
        note: 'Seventh card rendered on row 3 without a 6-card cap',
      },
    ],
  },
});

export const MultiRowSevenCards: Story = {
  args: {
    deck: sevenCardScene.deck,
    stageWidthPx: sevenCardScene.stageWidthPx,
    interactiveMode: true,
    hoveredBadge: null,
  },
};

const inlineCalloutsScene = buildTimelineSceneViewModel({
  indexPaneWidthPx: 420,
  viewportLeftTimeMs: 1_000_000,
  pixelsPerMs: 0.01,
  rows: [{ id: 1, heightPx: 50 }],
  overlay: {
    palette: [
      {
        id: 'victim',
        main: '#d32f2f',
        onMain: '#fafafa',
        soft: 'rgba(211, 47, 47, 0.13)',
        surface: '#fbeaea',
      },
      {
        id: 'trigger',
        main: '#b45309',
        onMain: '#fafafa',
        soft: 'rgba(180, 83, 9, 0.13)',
        surface: '#f8eee6',
      },
      {
        id: 'info',
        main: '#1976d2',
        onMain: '#fafafa',
        soft: 'rgba(25, 118, 210, 0.13)',
        surface: '#e8f1fb',
      },
    ],
    excerpts: [
      {
        id: 'ex-multi-callout',
        kind: TimelineExcerptKind.DIFF,
        badge: 'E1',
        paletteId: 'victim',
        timeMs: 1_010_000,
        timeLabel: '10:00:10',
        timelineId: 1,
        resourcePath: 'deployment · prod/api',
        title: 'Patch · Resource exists',
        subtitle: '+1 / -1 · 2 diff lines',
        revisionIndex: 5,
        callouts: [
          { id: 'c1', lineIndex: 1, label: 'Repository', paletteId: 'info' },
          {
            id: 'c2',
            lineIndex: 1,
            label: 'New rollout tag',
            paletteId: 'trigger',
          },
          { id: 'c3', lineIndex: 0, paletteId: 'victim' },
        ],
        lines: [
          {
            kind: TimelineExcerptLineKind.DELETED,
            oldLineNum: 22,
            text: '  image: gcr.io/prod/api:v1.4.0',
            parts: [
              { text: '  image: gcr.io/prod/api:' },
              { text: 'v1.4.0', calloutId: 'c3' },
            ],
          },
          {
            kind: TimelineExcerptLineKind.ADDED,
            newLineNum: 22,
            text: '  image: gcr.io/prod/api:v1.5.0',
            parts: [
              { text: '  image: ' },
              { text: 'gcr.io/prod/api', calloutId: 'c1' },
              { text: ':' },
              { text: 'v1.5.0', calloutId: 'c2' },
            ],
          },
        ],
      },
      {
        id: 'ex-wrapped-callout',
        kind: TimelineExcerptKind.LOG,
        badge: 'E2',
        paletteId: 'trigger',
        timeMs: 1_020_000,
        timeLabel: '10:00:20',
        timelineId: 1,
        resourcePath: 'pod · prod/api-7d9c',
        title: 'container · ERROR',
        subtitle: '2 lines',
        logId: 2048,
        callouts: [
          { id: 'c1', lineIndex: 0, label: 'OOM status', paletteId: 'victim' },
          {
            id: 'c2',
            lineIndex: 1,
            label: 'Upper wrapped line fallback',
            paletteId: 'info',
          },
        ],
        lines: [
          {
            kind: TimelineExcerptLineKind.SUMMARY,
            text: 'Container terminated with OOMKilled (exit 137)',
            parts: [
              { text: 'Container terminated with ' },
              { text: 'OOMKilled', calloutId: 'c1' },
              { text: ' (exit 137)' },
            ],
          },
          {
            kind: TimelineExcerptLineKind.CONTEXT,
            newLineNum: 12,
            text: '  message: fatal error out of memory while allocating buffer for upstream response payload in handler_stream_read_next_chunk_with_long_identifier_for_wrapping_verification',
            parts: [
              { text: '  message: ' },
              { text: 'fatal error', calloutId: 'c2' },
              {
                text: ' out of memory while allocating buffer for upstream response payload in handler_stream_read_next_chunk_with_long_identifier_for_wrapping_verification',
              },
            ],
          },
        ],
      },
    ],
  },
});

export const InlineCallouts: Story = {
  args: {
    deck: inlineCalloutsScene.deck,
    stageWidthPx: 960,
    interactiveMode: false,
    hoveredBadge: null,
  },
};
