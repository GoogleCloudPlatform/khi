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
  Meta,
  moduleMetadata,
  StoryObj,
  componentWrapperDecorator,
} from '@storybook/angular';
import { TimelineChartComponent } from './timeline-chart.component';
import {
  Component,
  DestroyRef,
  inject,
  NgZone,
  OnInit,
  computed,
  resource,
  input,
} from '@angular/core';
import { RenderingLoopManager } from './canvas/rendering-loop-manager';
import {
  generateDefaultChartStyle,
  generateDefaultRulerStyle,
  TimelineChartStyle,
  TimelineRulerStyle,
} from 'src/app/timeline/components/style-model';
import { createMockInspectionData } from 'src/app/store/mock/inspection-data.mock';
import { HistogramCache } from 'src/app/timeline/components/misc/histogram-cache';
import { getMinTimeSpanForHistogram } from 'src/app/timeline/components/calculator/human-friendly-tick';
import {
  RulerViewModelBuilder,
  TimelineRulerViewModel,
} from 'src/app/timeline/components/timeline-ruler.viewmodel';
import { IdBitset } from 'src/app/store/domain/filter/id-bitset';
import { TimelineChartViewModel } from 'src/app/timeline/components/timeline-chart.viewmodel';
import {
  TimelineHighlight,
  TimelineHighlightType,
} from 'src/app/timeline/components/interaction-model';

interface TimelineChartStoryViewModelNotReady {
  readonly ready: false;
}

interface TimelineChartStoryViewModelReady {
  readonly ready: true;
  readonly chartViewModel: TimelineChartViewModel;
  readonly rulerViewModel: TimelineRulerViewModel;
  readonly filteredLogIds: IdBitset;
  readonly leftEdgeTime: bigint;
  readonly pixelsPerNs: number;
  readonly rulerStyle: TimelineRulerStyle;
  readonly chartStyle: TimelineChartStyle;
  readonly timelineHighlights: TimelineHighlight;
}

/**
 * Highlight states applied by the WithTimelineHighlights story, keyed by the row index in the mock timeline list.
 * The Namespace row at index 6 is selected; its nested Resource rows are children of the selection, and the
 * SubResource row between them is hovered to exercise subtree continuity. The worker row at index 2 is hovered
 * outside of any selection to show a standalone hover frame.
 */
const STORY_HIGHLIGHT_TYPE_BY_ROW_INDEX: ReadonlyMap<
  number,
  TimelineHighlightType
> = new Map([
  [2, TimelineHighlightType.Hovered],
  [6, TimelineHighlightType.Selected],
  [7, TimelineHighlightType.ChildrenOfSelected],
  [8, TimelineHighlightType.Hovered],
  [9, TimelineHighlightType.ChildrenOfSelected],
]);

type TimelineChartStoryViewModel =
  TimelineChartStoryViewModelNotReady | TimelineChartStoryViewModelReady;

@Component({
  selector: 'khi-rendering-loop-starter',
  template: `<ng-content></ng-content>`,
  standalone: true,
})
class RenderingLoopStarter implements OnInit {
  private readonly renderingLoopManager = inject(RenderingLoopManager);
  private readonly ngZone = inject(NgZone);
  private readonly destroyRef = inject(DestroyRef);

  ngOnInit() {
    this.renderingLoopManager.start(this.ngZone, this.destroyRef);
  }
}

// Storybook binds story args to inputs only when the component has a selector.
@Component({
  selector: 'khi-timeline-chart-stories',
  template: `
    @let vm = viewModel();
    @if (vm.ready) {
      <div style="height: 100vh; width: 100vw; display: grid;">
        <khi-timeline-chart
          [chartViewModel]="vm.chartViewModel"
          [rulerViewModel]="vm.rulerViewModel"
          [filteredLogIds]="vm.filteredLogIds"
          [isLogFilterActive]="filterToErrorLogs()"
          [leftEdgeTime]="vm.leftEdgeTime"
          [pixelsPerNs]="vm.pixelsPerNs"
          [rulerStyle]="vm.rulerStyle"
          [chartStyle]="vm.chartStyle"
          [timelineHighlights]="vm.timelineHighlights"
          [forceNotReadyToRender]="forceNotReadyToRender()"
        ></khi-timeline-chart>
      </div>
    }
  `,
  imports: [TimelineChartComponent],
})
class TimelineChartStoriesComponent {
  readonly forceNotReadyToRender = input(false);

  readonly showTimelineHighlights = input(false);

  readonly filterToErrorLogs = input(false);

  readonly khiInspectionData = resource({
    loader: async () => {
      return await createMockInspectionData();
    },
  });

  viewModel = computed<TimelineChartStoryViewModel>(() => {
    const mockData = this.khiInspectionData.value();
    if (!mockData) {
      return {
        ready: false,
      };
    }
    const startTimeNs =
      BigInt(mockData.metadata!.header!.startTimeUnixSeconds) * 1_000_000_000n;
    const endTimeNs =
      BigInt(mockData.metadata!.header!.endTimeUnixSeconds) * 1_000_000_000n;
    const durationNs = endTimeNs - startTimeNs;

    const timelines = mockData.timelineStore.timelines.slice(0, 50);
    const logsList = Array.from(mockData.logStore.logs());

    const chartViewModel = {
      inspectionDataUniqueID: 'mock-unique-id',
      timelinesInDrawArea: timelines,
      logBeginTime: startTimeNs,
      logEndTime: endTimeNs,
      styleStore: mockData.styleStore,
    };

    const allLogIds = IdBitset.fromAll(logsList.map((log) => log.id));
    const allLogsCache = new HistogramCache(
      mockData.styleStore.severities,
      logsList,
      allLogIds,
      getMinTimeSpanForHistogram(10000, startTimeNs, endTimeNs),
      startTimeNs,
      endTimeNs,
    );
    const matchedLogs = this.filterToErrorLogs()
      ? logsList.filter((log) => log.severity.order >= 3)
      : logsList;
    const filteredLogIds = IdBitset.fromAll(matchedLogs.map((log) => log.id));
    const filteredLogsCache = new HistogramCache(
      mockData.styleStore.severities,
      logsList,
      filteredLogIds,
      getMinTimeSpanForHistogram(10000, startTimeNs, endTimeNs),
      startTimeNs,
      endTimeNs,
    );

    const rulerViewModelBuilder = new RulerViewModelBuilder();
    const rulerViewModel = rulerViewModelBuilder.generateRulerViewModel(
      startTimeNs,
      window.innerWidth / (Number(durationNs) || 1),
      window.innerWidth,
      0,
      allLogsCache,
      filteredLogsCache,
    );

    const timelineHighlights: TimelineHighlight = {};
    if (this.showTimelineHighlights()) {
      for (const [rowIndex, type] of STORY_HIGHLIGHT_TYPE_BY_ROW_INDEX) {
        timelineHighlights[timelines[rowIndex].id] = type;
      }
    }

    return {
      ready: true,
      chartViewModel,
      rulerViewModel,
      filteredLogIds,
      leftEdgeTime: startTimeNs - 5_000_000_000n,
      pixelsPerNs: window.innerWidth / (Number(durationNs) + 10_000_000_000),
      rulerStyle: generateDefaultRulerStyle(mockData.styleStore),
      chartStyle: generateDefaultChartStyle(),
      timelineHighlights,
    };
  });
}

const meta: Meta<TimelineChartStoriesComponent> = {
  title: 'Timeline/Main/TimelineChart',
  component: TimelineChartStoriesComponent,
  tags: ['autodocs'],
  decorators: [
    moduleMetadata({
      imports: [RenderingLoopStarter],
    }),
    componentWrapperDecorator(
      (story) => `
      <khi-rendering-loop-starter style="height: 100vh; display: grid;">
          ${story}
      </khi-rendering-loop-starter>`,
    ),
  ],
  parameters: {
    layout: 'fullscreen',
  },
  argTypes: {
    forceNotReadyToRender: {
      control: 'boolean',
    },
    showTimelineHighlights: {
      control: 'boolean',
    },
    filterToErrorLogs: {
      control: 'boolean',
    },
  },
};

export default meta;
type Story = StoryObj<TimelineChartStoriesComponent>;

export const Default: Story = {
  args: {},
  parameters: {
    vrt: {
      readySelector: 'khi-timeline-chart canvas.gl-canvas',
      waitForHiddenSelector: 'khi-timeline-chart .overlay',
    },
  },
};

export const WithTimelineHighlights: Story = {
  args: {
    showTimelineHighlights: true,
  },
  parameters: {
    vrt: {
      readySelector: 'khi-timeline-chart canvas.gl-canvas',
      waitForHiddenSelector: 'khi-timeline-chart .overlay',
    },
  },
};

export const WithLogFilter: Story = {
  args: {
    filterToErrorLogs: true,
  },
  parameters: {
    vrt: {
      readySelector: 'khi-timeline-chart canvas.gl-canvas',
      waitForHiddenSelector: 'khi-timeline-chart .overlay',
    },
  },
};

export const NotReady: Story = {
  args: {
    forceNotReadyToRender: true,
  },
  parameters: {
    vrt: {
      readySelector: 'khi-timeline-chart .overlay',
    },
  },
};
