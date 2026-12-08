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
  componentWrapperDecorator,
  Meta,
  moduleMetadata,
  StoryObj,
} from '@storybook/angular';
import { Component, DestroyRef, inject, NgZone, OnInit } from '@angular/core';
import { RenderingLoopManager } from './canvas/rendering-loop-manager';
import { TimelineRulerComponent } from './timeline-ruler.component';

import {
  RulerViewModelBuilder,
  TimelineRulerViewModel,
} from './timeline-ruler.viewmodel';
import { HistogramCache } from './misc/histogram-cache';
import { Log } from 'src/app/store/domain/log';
import { LogStore } from 'src/app/store/domain/log-store';
import { InternPoolStore } from 'src/app/store/domain/intern-pool-store';
import { StyleStore } from 'src/app/store/domain/style-store';
import { generateDefaultRulerStyle } from 'src/app/timeline/components/style-model';
import { IdBitset } from 'src/app/store/domain/filter/id-bitset';
import { getMinTimeSpanForHistogram } from './calculator/human-friendly-tick';

@Component({
  selector: 'khi-rendering-loop-starter',
  template: `<ng-content></ng-content>`,
  imports: [],
})
class RenderingLoopStarter implements OnInit {
  private readonly renderingLoopManager = inject(RenderingLoopManager);
  private readonly ngZone = inject(NgZone);
  private readonly destroyRef = inject(DestroyRef);

  ngOnInit() {
    this.renderingLoopManager.start(this.ngZone, this.destroyRef);
  }
}

const sharedStyleStore = new StyleStore();
sharedStyleStore.addSeverities([
  {
    id: 0,
    label: 'Unknown',
    shortLabel: 'U',
    backgroundColor: { r: 0, g: 0, b: 0, a: 1 },
    foregroundColor: { r: 0.667, g: 0.667, b: 0.667, a: 1 },
    order: 0,
  },
  {
    id: 1,
    label: 'Info',
    shortLabel: 'I',
    backgroundColor: { r: 0, g: 0, b: 1, a: 1 },
    foregroundColor: { r: 0.118, g: 0.533, b: 0.898, a: 1 },
    order: 1,
  },
  {
    id: 2,
    label: 'Warning',
    shortLabel: 'W',
    backgroundColor: { r: 1, g: 0.667, b: 0.267, a: 1 },
    foregroundColor: { r: 0.992, g: 0.847, b: 0.208, a: 1 },
    order: 2,
  },
  {
    id: 3,
    label: 'Error',
    shortLabel: 'E',
    backgroundColor: { r: 1, g: 0.224, b: 0.208, a: 1 },
    foregroundColor: { r: 1, g: 0.533, b: 0.533, a: 1 },
    order: 3,
  },
  {
    id: 4,
    label: 'Fatal',
    shortLabel: 'F',
    backgroundColor: { r: 0.667, g: 0.4, b: 0.667, a: 1 },
    foregroundColor: { r: 1, g: 0.6, b: 1, a: 1 },
    order: 4,
  },
]);
sharedStyleStore.addLogTypes([
  {
    id: 1,
    label: 'K8sAudit',
    description: 'Kubernetes Audit Log',
    backgroundColor: { r: 0, g: 0, b: 0, a: 1 },
    foregroundColor: { r: 1, g: 1, b: 1, a: 1 },
  },
]);

const meta: Meta<TimelineRulerComponent> = {
  title: 'Timeline/Main/TimelineRuler',
  component: TimelineRulerComponent,
  tags: ['autodocs'],
  decorators: [
    moduleMetadata({
      imports: [RenderingLoopStarter],
      providers: [RenderingLoopManager],
    }),
    componentWrapperDecorator(
      (story) => `
      <khi-rendering-loop-starter>
        <div style="width: 100%; height: 400px;">
          ${story}
        </div>
      </khi-rendering-loop-starter>
    `,
    ),
  ],
  argTypes: {
    viewModel: { control: 'object' },
    timezoneShift: { control: 'number' },
  },
  args: {
    rulerStyle: generateDefaultRulerStyle(sharedStyleStore),
  },
};

export default meta;
type Story = StoryObj<TimelineRulerComponent>;

enum MockSeverity {
  Unknown = 0,
  Info = 1,
  Warning = 2,
  Error = 3,
  Fatal = 4,
}

const START_TIME_NS = BigInt(Date.parse('2025-12-31T23:30:00Z')) * 1_000_000n;
const DURATION_NS = 60n * 60n * 24n * 1_000_000_000n; // 24 hour
const VIEWPORT_WIDTH = window.innerWidth;

function createSeededRandom(seed: number): () => number {
  let state = seed >>> 0;
  return () => {
    state = (state + 0x6d2b79f5) | 0;
    let t = Math.imul(state ^ (state >>> 15), 1 | state);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function generateMockLogs(
  count: number,
  severityRatio: { [severity in MockSeverity]?: number },
  seed = 1,
  durationNs: bigint = DURATION_NS,
): Log[] {
  const random = createSeededRandom(seed);
  const internPool = InternPoolStore.create();

  const culmativeRatios: number[] = [];
  const severitiesList = [
    MockSeverity.Unknown,
    MockSeverity.Info,
    MockSeverity.Warning,
    MockSeverity.Error,
    MockSeverity.Fatal,
  ];
  for (const severity of severitiesList) {
    const lastRatio: number = culmativeRatios[culmativeRatios.length - 1] || 0;
    culmativeRatios.push(lastRatio + (severityRatio[severity] || 0));
  }

  const logDataList = [];
  for (let i = 0; i < count; i++) {
    const offsetNs = BigInt(Math.floor(random() * Number(durationNs)));
    const timeNs = START_TIME_NS + offsetNs;
    const rand = random();
    let severity: MockSeverity = MockSeverity.Info;
    for (let j = 0; j < culmativeRatios.length; j++) {
      if (
        rand <
        culmativeRatios[j] / culmativeRatios[culmativeRatios.length - 1]
      ) {
        severity = severitiesList[j];
        break;
      }
    }
    logDataList.push({
      id: i + 1,
      ts: timeNs,
      logTypeId: 1,
      severityTypeId: severity,
      summaryStringId: 0,
      body: undefined,
    });
  }
  logDataList.sort((a, b) => Number(a.ts - b.ts));
  const logStore = LogStore.create(internPool, sharedStyleStore, count);
  logStore.addLogs(logDataList);
  logStore.shrinkToFit();
  return Array.from(logStore.logs()) as Log[];
}

function generateViewModel(
  logs: Log[],
  filterLogIds: IdBitset = IdBitset.fromAll(logs.map((l) => l.id)),
  durationNs: bigint = DURATION_NS,
  timezoneShiftHours = 0,
): TimelineRulerViewModel {
  const calculator = new RulerViewModelBuilder();
  const allLogIds = IdBitset.fromAll(logs.map((l) => l.id));
  const minBucketTimeNs =
    durationNs === DURATION_NS
      ? 1_000_000_000n
      : getMinTimeSpanForHistogram(
          10000,
          START_TIME_NS,
          START_TIME_NS + durationNs,
        );
  const allLogsCache = new HistogramCache(
    sharedStyleStore.severities,
    logs,
    allLogIds,
    minBucketTimeNs,
    START_TIME_NS,
    START_TIME_NS + durationNs,
  );
  const filteredLogsCache = new HistogramCache(
    sharedStyleStore.severities,
    logs,
    filterLogIds,
    minBucketTimeNs,
    START_TIME_NS,
    START_TIME_NS + durationNs,
  );

  return calculator.generateRulerViewModel(
    START_TIME_NS,
    VIEWPORT_WIDTH / Number(durationNs), // pixelsPerNs
    VIEWPORT_WIDTH, // viewportWidth
    timezoneShiftHours,
    allLogsCache,
    filteredLogsCache,
  );
}

function createLongRangeStory(days: number, timezoneShiftHours = 0): Story {
  const durationNs = DURATION_NS * BigInt(days);
  const logs = generateMockLogs(
    4000,
    {
      [MockSeverity.Unknown]: 1,
      [MockSeverity.Info]: 4,
      [MockSeverity.Warning]: 2,
      [MockSeverity.Error]: 1,
      [MockSeverity.Fatal]: 1,
    },
    days,
    durationNs,
  );
  return {
    args: {
      viewModel: generateViewModel(
        logs,
        undefined,
        durationNs,
        timezoneShiftHours,
      ),
      leftEdgeTime: START_TIME_NS,
      pixelsPerNs: VIEWPORT_WIDTH / Number(durationNs),
      timezoneShift: timezoneShiftHours,
    },
  };
}

function filterLogs(
  logs: Log[],
  rate: number,
  seed = 42,
): {
  allLogs: Log[];
  filteredLogIds: IdBitset;
} {
  const random = createSeededRandom(seed);
  const allLogs = logs;
  const filteredIds = logs
    .filter(() => {
      return random() < rate;
    })
    .map((l) => l.id);
  return { allLogs, filteredLogIds: IdBitset.fromAll(filteredIds) };
}

export const Default: Story = {
  args: {
    viewModel: generateViewModel(
      generateMockLogs(10000, {
        [MockSeverity.Unknown]: 1,
        [MockSeverity.Info]: 1,
        [MockSeverity.Warning]: 1,
        [MockSeverity.Error]: 1,
        [MockSeverity.Fatal]: 1,
      }),
    ),
    leftEdgeTime: START_TIME_NS,
    pixelsPerNs: VIEWPORT_WIDTH / Number(DURATION_NS),
  },
};

export const NoLogs: Story = {
  args: {
    viewModel: generateViewModel([]),
    leftEdgeTime: START_TIME_NS,
    pixelsPerNs: VIEWPORT_WIDTH / Number(DURATION_NS),
  },
};

export const HighError: Story = {
  args: {
    viewModel: generateViewModel(
      generateMockLogs(10000, {
        [MockSeverity.Unknown]: 1,
        [MockSeverity.Info]: 1,
        [MockSeverity.Warning]: 1,
        [MockSeverity.Error]: 5,
        [MockSeverity.Fatal]: 1,
      }),
    ),
    leftEdgeTime: START_TIME_NS,
    pixelsPerNs: VIEWPORT_WIDTH / Number(DURATION_NS),
  },
};

const filtered = filterLogs(
  generateMockLogs(10000, {
    [MockSeverity.Unknown]: 1,
    [MockSeverity.Info]: 30,
    [MockSeverity.Warning]: 10,
    [MockSeverity.Error]: 5,
    [MockSeverity.Fatal]: 1,
  }),
  0.3,
);
export const Filtered: Story = {
  args: {
    viewModel: generateViewModel(filtered.allLogs, filtered.filteredLogIds),
    leftEdgeTime: START_TIME_NS,
    pixelsPerNs: VIEWPORT_WIDTH / Number(DURATION_NS),
  },
};

export const WithTimezoneshift: Story = {
  args: {
    viewModel: generateViewModel(
      generateMockLogs(10000, {
        [MockSeverity.Unknown]: 1,
        [MockSeverity.Info]: 1,
        [MockSeverity.Warning]: 1,
        [MockSeverity.Error]: 1,
        [MockSeverity.Fatal]: 1,
      }),
    ),
    leftEdgeTime: START_TIME_NS,
    pixelsPerNs: VIEWPORT_WIDTH / Number(DURATION_NS),
    timezoneShift: 5.5,
  },
};

export const WithActiveTimeRange: Story = {
  args: {
    ...Default.args,
    activeTimeRangeNs: {
      startNs: START_TIME_NS + DURATION_NS / 4n,
      endNs: START_TIME_NS + DURATION_NS / 2n,
    },
  },
};

export const ThreeDays: Story = createLongRangeStory(3);

export const SevenDays: Story = createLongRangeStory(7);

export const FourteenDays: Story = createLongRangeStory(14);

export const ThirtyDays: Story = createLongRangeStory(30);

export const ThirtyDaysJST: Story = createLongRangeStory(30, 9);

export const NinetyDays: Story = createLongRangeStory(90);

export const OneYear: Story = createLongRangeStory(365);
