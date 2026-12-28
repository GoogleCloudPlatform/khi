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

import { Component } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { TimelineFrameComponent } from 'src/app/timeline/components/timeline-frame.component';
import { IdBitset } from 'src/app/store/domain/filter/id-bitset';
import { Timeline, Event } from 'src/app/store/domain/timeline';
import { TimelineStore } from 'src/app/store/domain/timeline-store';
import { Log } from 'src/app/store/domain/log';
import { LogStore } from 'src/app/store/domain/log-store';
import {
  TimelineHighlightType,
  TimelineChartItemHighlightType,
} from 'src/app/timeline/components/interaction-model';
import { TimelineType } from 'src/app/store/domain/style';
import { StyleStoreLike } from 'src/app/store/domain/style-store';
import {
  generateDefaultChartStyle,
  generateDefaultRulerStyle,
} from 'src/app/timeline/components/style-model';
import {
  TimeRangeFilter,
  ViewportTimeRange,
} from 'src/app/services/view-state.service';
import { GLContextManager } from './canvas/glcontextmanager';
import { TimelineChartComponent } from './timeline-chart.component';
import { TimelineRulerComponent } from './timeline-ruler.component';
import { CaptureShiftKeyDirective } from 'src/app/common/capture-shiftkey.directive';
import { TimelineHoverOverlayComponent } from './timeline-hover-overlay.component';

import { ReadonlyDomainElement } from 'src/app/store/domain/types';

const mockTimelineType: TimelineType = {
  id: 0,
  label: 'mock-type',
  description: 'mock type description',
  icon: 'timeline',
  backgroundColor: { r: 0, g: 0, b: 0, a: 1 },
  foregroundColor: { r: 1, g: 1, b: 1, a: 1 },
  typeChipBackgroundColor: { r: 0, g: 0, b: 0, a: 1 },
  typeChipForegroundColor: { r: 1, g: 1, b: 1, a: 1 },
  visible: true,
  sortPriority: 0,
  height: 24,
};

class MockTimeline extends Timeline {
  private mockEvents: Event[] = [];
  private mockParent: ReadonlyDomainElement<Timeline> | null = null;

  constructor(
    id: number,
    parent: ReadonlyDomainElement<Timeline> | null = null,
  ) {
    super(id, null as unknown as TimelineStore);
    this.mockParent = parent;
  }

  public setEvents(events: Event[]): void {
    this.mockEvents = events;
  }

  override get events(): readonly Event[] {
    return this.mockEvents;
  }

  override get revisions(): readonly never[] {
    return [];
  }

  override get type(): ReadonlyDomainElement<TimelineType> {
    return mockTimelineType;
  }

  override get name(): string {
    return `timeline-${this.id}`;
  }

  override get layer(): number {
    return 0;
  }

  override get parent(): ReadonlyDomainElement<Timeline> | null {
    return this.mockParent;
  }

  override get childrenCount(): number {
    return 0;
  }
}

class MockEvent extends Event {
  private readonly mockLogIndex: number;

  constructor(id: number, timelineId: number, logIndex: number) {
    super(id, timelineId, null as unknown as TimelineStore);
    this.mockLogIndex = logIndex;
  }

  override get logIndex(): number {
    return this.mockLogIndex;
  }
}

class MockLog extends Log {
  private readonly _logIndex: number;

  constructor(logIndex: number) {
    super(0, null as unknown as LogStore);
    this._logIndex = logIndex;
  }

  override get logIndex(): number {
    return this._logIndex;
  }
}

@Component({
  selector: 'khi-testing-timeline-frame',
  standalone: true,
  template: '',
})
class TestingTimelineFrameComponent extends TimelineFrameComponent {
  // eslint-disable-next-line @angular-eslint/no-empty-lifecycle-method
  override ngAfterViewInit(): void {}

  public getSelectedLogTimelineExposed(): ReadonlyDomainElement<Timeline> | null {
    return this.selectedLogTimeline();
  }
}

const mockStyleStore: StyleStoreLike = {
  severities: [],
  logTypes: [],
  verbs: [],
  revisionStates: [],
  timelineTypes: [],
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
  getTimelineType: () => undefined as unknown as TimelineType,
  getIconAtlas: () => undefined,
};

describe('TimelineFrameComponent', () => {
  let component: TestingTimelineFrameComponent;
  let fixture: ComponentFixture<TestingTimelineFrameComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [TestingTimelineFrameComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(TestingTimelineFrameComponent);
    component = fixture.componentInstance;

    fixture.componentRef.setInput('chartStyle', generateDefaultChartStyle());
    fixture.componentRef.setInput(
      'rulerStyle',
      generateDefaultRulerStyle(mockStyleStore),
    );
    fixture.componentRef.setInput('styleStore', mockStyleStore);

    const mockLogs: Log[] = [];
    for (let i = 0; i <= 20; i++) {
      mockLogs.push(new MockLog(i));
    }
    fixture.componentRef.setInput('allLogs', mockLogs);

    fixture.detectChanges();
  });

  it('should resolve the first timeline containing the log if no timeline is selected', () => {
    const timelineA = new MockTimeline(1);
    const timelineB = new MockTimeline(2);

    const eventA = new MockEvent(101, 1, 10);
    const eventB = new MockEvent(102, 2, 10);

    timelineA.setEvents([eventA]);
    timelineB.setEvents([eventB]);

    fixture.componentRef.setInput('timelines', [timelineA, timelineB]);
    fixture.componentRef.setInput('timelineChartItemHighlights', {
      10: TimelineChartItemHighlightType.Selected,
    });
    fixture.detectChanges();

    expect(component.getSelectedLogTimelineExposed()).toBe(timelineA);
  });

  it('should prioritize the currently selected timeline if it contains the log', () => {
    const timelineA = new MockTimeline(1);
    const timelineB = new MockTimeline(2);

    const eventA = new MockEvent(101, 1, 10);
    const eventB = new MockEvent(102, 2, 10);

    timelineA.setEvents([eventA]);
    timelineB.setEvents([eventB]);

    fixture.componentRef.setInput('timelines', [timelineA, timelineB]);
    fixture.componentRef.setInput('timelineHighlights', {
      2: TimelineHighlightType.Selected, // Timeline B is selected
    });
    fixture.componentRef.setInput('timelineChartItemHighlights', {
      10: TimelineChartItemHighlightType.Selected,
    });
    fixture.detectChanges();

    expect(component.getSelectedLogTimelineExposed()).toBe(timelineB);
  });

  it('should fall back to the first timeline containing the log if the selected timeline does not contain it', () => {
    const timelineA = new MockTimeline(1);
    const timelineB = new MockTimeline(2);
    const timelineC = new MockTimeline(3); // Unrelated timeline

    const eventA = new MockEvent(101, 1, 10);
    const eventB = new MockEvent(102, 2, 10);

    timelineA.setEvents([eventA]);
    timelineB.setEvents([eventB]);

    fixture.componentRef.setInput('timelines', [
      timelineA,
      timelineB,
      timelineC,
    ]);
    fixture.componentRef.setInput('timelineHighlights', {
      3: TimelineHighlightType.Selected, // Timeline C is selected, does not contain log index 10
    });
    fixture.componentRef.setInput('timelineChartItemHighlights', {
      10: TimelineChartItemHighlightType.Selected,
    });
    fixture.detectChanges();

    expect(component.getSelectedLogTimelineExposed()).toBe(timelineA);
  });
});

describe('TimelineFrameComponent - time range selection', () => {
  let frameFixture: ComponentFixture<TimelineFrameComponent>;
  let frameComponent: TimelineFrameComponent;

  beforeEach(async () => {
    spyOn(GLContextManager.prototype, 'setup').and.resolveTo();
    spyOn(GLContextManager.prototype, 'dispose').and.stub();
    spyOn(TimelineChartComponent.prototype, 'ngAfterViewInit').and.stub();
    spyOn(TimelineRulerComponent.prototype, 'ngAfterViewInit').and.stub();
    TestBed.configureTestingModule({
      imports: [TimelineFrameComponent],
    });
    TestBed.overrideComponent(TimelineChartComponent, {
      set: { template: '' },
    });
    TestBed.overrideComponent(TimelineRulerComponent, {
      set: {
        template: '<div #container><canvas #backgroundCanvas></canvas></div>',
      },
    });
    await TestBed.compileComponents();

    frameFixture = TestBed.createComponent(TimelineFrameComponent);
    frameComponent = frameFixture.componentInstance;

    frameFixture.componentRef.setInput(
      'chartStyle',
      generateDefaultChartStyle(),
    );
    frameFixture.componentRef.setInput(
      'rulerStyle',
      generateDefaultRulerStyle(mockStyleStore),
    );
    frameFixture.componentRef.setInput('styleStore', mockStyleStore);
    frameFixture.componentRef.setInput('allLogs', []);
    frameFixture.detectChanges();
  });

  it('should render .time-range-body-overlay.active-range when timeRangeFilter input is provided', () => {
    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput(
      'viewportLeftTimeNs',
      1_000_000_000_000n,
    );
    frameFixture.componentRef.setInput('pixelsPerNs', 1e-9);
    frameFixture.componentRef.setInput('timeRangeFilter', {
      startTime: 1000000000000n,
      endTime: 2000000000000n,
    });
    frameFixture.detectChanges();

    const overlay = frameFixture.nativeElement.querySelector(
      '.time-range-body-overlay.active-range',
    );
    expect(overlay).not.toBeNull();
  });

  it('should render .time-range-body-overlay.preview-range when previewTimeRangeNs is updated from ruler', () => {
    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', 1_000_000_000n);
    frameFixture.componentRef.setInput('pixelsPerNs', 1e-7);
    const rulerDebugEl = frameFixture.debugElement.query(
      (el) => el.componentInstance instanceof TimelineRulerComponent,
    );
    rulerDebugEl.componentInstance.previewTimeRangeNs.set({
      startNs: 1_000_000_000n,
      endNs: 2_000_000_000n,
    });
    frameFixture.detectChanges();

    const overlay = frameFixture.nativeElement.querySelector(
      '.time-range-body-overlay.preview-range',
    );
    expect(overlay).not.toBeNull();

    rulerDebugEl.componentInstance.previewTimeRangeNs.set(null);
    frameFixture.detectChanges();

    expect(
      frameFixture.nativeElement.querySelector(
        '.time-range-body-overlay.preview-range',
      ),
    ).toBeNull();
  });

  it('should convert ruler time range selection to nanosecond TimeRangeFilter and emit timeRangeSelected', () => {
    let emittedRange: TimeRangeFilter | undefined;
    frameComponent.timeRangeSelected.subscribe((range) => {
      emittedRange = range;
    });

    const rulerDebugEl = frameFixture.debugElement.query(
      (el) => el.componentInstance instanceof TimelineRulerComponent,
    );
    rulerDebugEl.componentInstance.timeRangeSelected.emit({
      startNs: 1_500_000_000n,
      endNs: 3_500_000_000n,
    });
    frameFixture.detectChanges();

    expect(emittedRange).toEqual({
      startTime: 1500000000n,
      endTime: 3500000000n,
    });
  });

  it('should clamp selected time range to minQueryLogTimeNs and maxQueryLogTimeNs when inspection bounds are set', () => {
    frameFixture.componentRef.setInput('minQueryLogTimeNs', 2000000000n);
    frameFixture.componentRef.setInput('maxQueryLogTimeNs', 5000000000n);
    frameFixture.detectChanges();

    let emittedRange: TimeRangeFilter | undefined;
    frameComponent.timeRangeSelected.subscribe((range) => {
      emittedRange = range;
    });

    const rulerDebugEl = frameFixture.debugElement.query(
      (el) => el.componentInstance instanceof TimelineRulerComponent,
    );
    rulerDebugEl.componentInstance.timeRangeSelected.emit({
      startNs: 1_000_000_000n,
      endNs: 6_000_000_000n,
    });
    frameFixture.detectChanges();

    expect(emittedRange).toEqual({
      startTime: 2000000000n,
      endTime: 5000000000n,
    });
  });

  it('should propagate timeRangeCleared from child ruler component', () => {
    let clearedEmitted = false;
    frameComponent.timeRangeCleared.subscribe(() => {
      clearedEmitted = true;
    });

    const rulerDebugEl = frameFixture.debugElement.query(
      (el) => el.componentInstance instanceof TimelineRulerComponent,
    );
    rulerDebugEl.componentInstance.timeRangeCleared.emit();
    frameFixture.detectChanges();

    expect(clearedEmitted).toBeTrue();
  });

  function queryCharts(): TimelineChartComponent[] {
    return frameFixture.debugElement
      .queryAll(By.directive(TimelineChartComponent))
      .map((el) => el.componentInstance as TimelineChartComponent);
  }

  it('should hide legend and resizer handle when showLegend and showResizerHandle are false', () => {
    expect(frameFixture.nativeElement.querySelector('.legend')).not.toBeNull();
    expect(
      frameFixture.nativeElement.querySelector('.gutter-hint'),
    ).not.toBeNull();

    frameFixture.componentRef.setInput('showLegend', false);
    frameFixture.componentRef.setInput('showResizerHandle', false);
    frameFixture.detectChanges();

    expect(frameFixture.nativeElement.querySelector('.legend')).toBeNull();
    expect(frameFixture.nativeElement.querySelector('.gutter-hint')).toBeNull();
  });

  it('should compute readyToRender only when all child charts are ready', () => {
    const charts = queryCharts();
    for (const tc of [
      { ready: [false, false], want: false },
      { ready: [true, false], want: false },
      { ready: [true, true], want: true },
    ]) {
      expect(charts.length).toBe(tc.ready.length);
      charts.forEach((chart, i) => chart.readyToRender.set(tc.ready[i]));
      frameFixture.detectChanges();

      expect(frameComponent.readyToRender()).toBe(tc.want);
    }
  });

  it('should update viewport models and invalidate all child charts in syncViewportAndInvalidate', () => {
    const charts = queryCharts();
    const ruler = frameFixture.debugElement.query(
      By.directive(TimelineRulerComponent),
    ).componentInstance as TimelineRulerComponent;
    const rulerSyncSpy = spyOn(ruler, 'syncCanvasSize').and.callThrough();
    charts.forEach((chart) => {
      chart.invalidate = false;
    });

    frameComponent.syncViewportAndInvalidate(2_000_000_000n, 2e-6);

    expect({
      viewportLeftTimeNs: frameComponent.viewportLeftTimeNs(),
      pixelsPerNs: frameComponent.pixelsPerNs(),
      rulerSynced: rulerSyncSpy.calls.count(),
      invalidated: charts.map((chart) => chart.invalidate),
    }).toEqual({
      viewportLeftTimeNs: 2_000_000_000n,
      pixelsPerNs: 2e-6,
      rulerSynced: 1,
      invalidated: charts.map(() => true),
    });
  });

  it('should propagate Alt key status to child charts and hover overlay as hideEvents without enabling scaleMode', () => {
    const timelineA = new MockTimeline(1);
    frameFixture.componentRef.setInput('timelines', [timelineA]);
    frameFixture.componentRef.setInput('timelineHoverOverlayRequest', {
      timeNs: 1_000_000_000n,
      timelineId: 1,
      isMouseOnTimeline: true,
      overlay: {
        timeline: timelineA,
        revisions: [],
        events: [],
        initialRevision: null,
        cursorTime: 1000000000n,
      },
    });
    frameFixture.detectChanges();

    const shiftDirective = frameFixture.debugElement
      .query(By.directive(CaptureShiftKeyDirective))
      .injector.get(CaptureShiftKeyDirective);
    const emittedAltStatuses: boolean[] = [];
    frameComponent.altStatusChange.subscribe((status) => {
      emittedAltStatuses.push(status);
    });

    const charts = queryCharts();
    const hoverOverlay = frameFixture.debugElement.query(
      By.directive(TimelineHoverOverlayComponent),
    ).componentInstance as TimelineHoverOverlayComponent;

    expect(charts.map((chart) => chart.hideEvents())).toEqual([false, false]);
    expect(hoverOverlay.hideEvents()).toBeFalse();
    expect(frameComponent['scaleMode']()).toBeFalse();

    shiftDirective.altStatusChange.emit(true);
    frameFixture.detectChanges();

    expect(emittedAltStatuses).toEqual([true]);
    expect(charts.map((chart) => chart.hideEvents())).toEqual([true, true]);
    expect(hoverOverlay.hideEvents()).toBeTrue();
    expect(frameComponent['scaleMode']()).toBeFalse();

    shiftDirective.altStatusChange.emit(false);
    frameFixture.detectChanges();

    expect(emittedAltStatuses).toEqual([true, false]);
    expect(charts.map((chart) => chart.hideEvents())).toEqual([false, false]);
    expect(hoverOverlay.hideEvents()).toBeFalse();
  });

  it('should clamp cursorOffsetLeft to minQueryLogTimeNs when cursorTimeNs precedes the query start time', () => {
    frameFixture.componentRef.setInput('minQueryLogTimeNs', 2000000000n);
    frameFixture.componentRef.setInput('maxQueryLogTimeNs', 5000000000n);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', 2_000_000_000n);
    frameFixture.componentRef.setInput('pixelsPerNs', 1e-6);
    frameFixture.componentRef.setInput('cursorTimeNs', 1000000000n);
    frameFixture.detectChanges();

    const offsetAtMinQueryTime = frameComponent[
      'horizontalScrollCalculator'
    ]().timeNsToViewportOffsetPx(
      2_000_000_000n,
      frameComponent.viewportLeftTimeNs(),
      1e-6,
    );
    expect(frameComponent['cursorOffsetLeft']()).toBe(offsetAtMinQueryTime);
  });

  // Keeps the secondary cursor and delta bridge hidden while secondaryCursorTimeNs is 0n, then renders the dashed line, compact 00:00:14.400 pill, and +4.4s bridge chip once set to 14.4s.
  it('should render secondary cursor line and delta label only when secondaryCursorTimeNs differs from cursorTimeNs', () => {
    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', 10_000_000_000n);
    frameFixture.componentRef.setInput('pixelsPerNs', 1e-7);
    frameFixture.componentRef.setInput('cursorTimeNs', 10000000000n);
    frameFixture.componentRef.setInput('secondaryCursorTimeNs', 0n);
    frameFixture.detectChanges();

    const initialSecondaryContainer = frameFixture.nativeElement.querySelector(
      '.secondary-cursor-time-label-container',
    );
    const initialBridgeContainer = frameFixture.nativeElement.querySelector(
      '.cursor-delta-bridge-container',
    );

    frameFixture.componentRef.setInput('secondaryCursorTimeNs', 14400000000n);
    frameFixture.detectChanges();

    const labelEl = frameFixture.nativeElement.querySelector(
      '.secondary-cursor-time-label',
    ) as HTMLElement | null;
    const bridgeLabelEl = frameFixture.nativeElement.querySelector(
      '.cursor-delta-bridge-label',
    ) as HTMLElement | null;
    expect(initialSecondaryContainer).toBeNull();
    expect(initialBridgeContainer).toBeNull();
    expect(labelEl).not.toBeNull();
    expect(labelEl?.textContent).toContain('00:00:14.400');
    expect(bridgeLabelEl).not.toBeNull();
    expect(bridgeLabelEl?.textContent).toContain('+4.4s');
    expect(
      frameFixture.nativeElement.querySelector(
        '.secondary-cursor-vertical-line-body',
      ),
    ).not.toBeNull();
  });

  // Omits the secondary cursor and delta bridge when secondaryCursorTimeNs is 0n even if 0n falls inside the visible viewport.
  it('should omit secondary cursor and delta bridge when secondaryCursorTimeNs is unset inside a 0n-based viewport', () => {
    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', 0n);
    frameFixture.componentRef.setInput('pixelsPerNs', 1e-7);
    frameFixture.componentRef.setInput('cursorTimeNs', 2_000_000_000n);
    frameFixture.componentRef.setInput('secondaryCursorTimeNs', 0n);

    frameFixture.detectChanges();

    expect(
      frameFixture.nativeElement.querySelector(
        '.cursor-delta-bridge-container',
      ),
    ).toBeNull();
    expect(
      frameFixture.nativeElement.querySelector(
        '.secondary-cursor-time-label-container',
      ),
    ).toBeNull();
  });

  // Displays the inline delta badge inside the secondary pill when the horizontal gap between cursors is narrower than the bridge chip minimum.
  it('should render inline delta inside secondary cursor label for tight cursor offsets', () => {
    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', 10_000_000_000n);
    frameFixture.componentRef.setInput('pixelsPerNs', 1e-7);
    frameFixture.componentRef.setInput('cursorTimeNs', 12_000_000_000n);
    frameFixture.componentRef.setInput(
      'secondaryCursorTimeNs',
      12_200_000_000n,
    );

    frameFixture.detectChanges();

    const inlineDeltaEl = frameFixture.nativeElement.querySelector(
      '.secondary-cursor-inline-delta',
    ) as HTMLElement | null;
    const bridgeLabelEl = frameFixture.nativeElement.querySelector(
      '.cursor-delta-bridge-label',
    );
    expect(inlineDeltaEl?.textContent?.trim()).toBe('+200ms');
    expect(bridgeLabelEl).toBeNull();
  });

  // Displays a left-pointing bridge arrow and negative delta when secondaryCursorTimeNs precedes cursorTimeNs.
  it('should render left-pointing delta bridge when secondary cursor precedes primary cursor', () => {
    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', 10_000_000_000n);
    frameFixture.componentRef.setInput('pixelsPerNs', 1e-7);
    frameFixture.componentRef.setInput('cursorTimeNs', 14_000_000_000n);
    frameFixture.componentRef.setInput(
      'secondaryCursorTimeNs',
      11_500_000_000n,
    );

    frameFixture.detectChanges();

    const bridgeLabelEl = frameFixture.nativeElement.querySelector(
      '.cursor-delta-bridge-label',
    ) as HTMLElement | null;
    const leftArrowEl = frameFixture.nativeElement.querySelector(
      '.cursor-delta-bridge-arrow.direction-left',
    );
    expect(bridgeLabelEl?.textContent).toContain('←');
    expect(bridgeLabelEl?.textContent).toContain('-2.5s');
    expect(leftArrowEl).not.toBeNull();
  });

  // Formats the primary cursor playhead pill with compact HH:MM:SS.mmm time and full ISO tooltip shifted by timezoneShiftHours.
  it('should format primary cursor label with timezone-shifted time and full ISO title', () => {
    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('timezoneShiftHours', 9);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', 10_000_000_000n);
    frameFixture.componentRef.setInput('pixelsPerNs', 1e-7);
    frameFixture.componentRef.setInput('cursorTimeNs', 12_345_000_000n);

    frameFixture.detectChanges();

    const labelEl = frameFixture.nativeElement.querySelector(
      '.cursor-time-label',
    ) as HTMLElement | null;
    expect(labelEl?.textContent?.trim()).toBe('09:00:12.345');
    expect(labelEl?.getAttribute('title')).toBe('1970-01-01T09:00:12.345');
  });

  it('should scroll vertically to selected timeline once viewport and initial scale are ready, accounting for sticky ancestors', async () => {
    const containerEl = frameFixture.nativeElement.querySelector(
      '.virtual-scroll-container',
    ) as HTMLElement;
    containerEl.style.height = '460px';
    containerEl.style.width = '1000px';

    const rootTimeline = new MockTimeline(1);
    const namespaceTimeline = new MockTimeline(2, rootTimeline);
    const targetTimeline = new MockTimeline(3, namespaceTimeline);
    const timelines: MockTimeline[] = [
      rootTimeline,
      namespaceTimeline,
      targetTimeline,
    ];
    for (let id = 4; id <= 10; id++) {
      timelines.push(new MockTimeline(id));
    }

    const scrollToSpy = spyOn(containerEl, 'scrollTo');

    // Selection arrives before timelines, viewport dimensions, and initialScaleApplied are ready.
    frameFixture.componentRef.setInput('timelineHighlights', {
      3: TimelineHighlightType.Selected,
    });
    frameFixture.detectChanges();
    await new Promise(requestAnimationFrame);
    expect(scrollToSpy).not.toHaveBeenCalled();

    // Timelines, viewport dimensions, and initial scale become ready.
    frameFixture.componentRef.setInput('timelines', timelines);
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameComponent['viewportHeight'].set(400);
    frameComponent['containerWidth'].set(1000);
    frameFixture.detectChanges();
    await new Promise(requestAnimationFrame);

    // Each MockTimeline has height 24 * BASE_ROW_HEIGHT (25) = 600px.
    // targetTimeline (index 2) topOffset = 1200px, ancestorStickyHeight = 1200px,
    // topMargin = min(1300, 400 / 2) = 200px -> target top = 1000px.
    expect(scrollToSpy).toHaveBeenCalledTimes(1);
    const firstArgs = scrollToSpy.calls.mostRecent()
      .args[0] as unknown as ScrollToOptions;
    expect(firstArgs).toEqual({
      top: 1000,
      behavior: 'smooth',
    });

    // Subsequent viewport height changes for the same selection must not snap scroll back.
    scrollToSpy.calls.reset();
    frameComponent['viewportHeight'].set(420);
    frameFixture.detectChanges();
    await new Promise(requestAnimationFrame);
    expect(scrollToSpy).not.toHaveBeenCalled();
  });

  // Animates viewportLeftTimeNs horizontally in bigint and scrolls vertically via DOM scrollTo without writing scrollLeft.
  it('should animate horizontal cursor scroll via viewportLeftTimeNs and scroll vertically via scrollTo', async () => {
    const containerEl = frameFixture.nativeElement.querySelector(
      '.virtual-scroll-container',
    ) as HTMLElement;
    containerEl.style.height = '460px';
    containerEl.style.width = '1000px';

    const timelines: MockTimeline[] = [];
    for (let id = 1; id <= 6; id++) {
      timelines.push(new MockTimeline(id));
    }

    frameFixture.componentRef.setInput('minQueryLogTimeNs', 1_000_000_000n);
    frameFixture.componentRef.setInput('maxQueryLogTimeNs', 10_000_000_000n);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', 1_000_000_000n);
    frameFixture.componentRef.setInput('pixelsPerNs', 1e-6);
    frameFixture.componentRef.setInput('timelines', timelines);
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameComponent['viewportHeight'].set(400);
    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.detectChanges();
    await new Promise(requestAnimationFrame);

    const scrollToSpy = spyOn(containerEl, 'scrollTo');
    let fakeNowMs = 1000;
    spyOn(performance, 'now').and.callFake(() => fakeNowMs);

    // Select timeline 4 (topOffset = 1800) and move cursor outside current horizontal viewport (5s -> 4000px).
    frameFixture.componentRef.setInput('timelineHighlights', {
      4: TimelineHighlightType.Selected,
    });
    frameFixture.componentRef.setInput('cursorTimeNs', 5_000_000_000n);
    frameFixture.detectChanges();

    fakeNowMs = 1110;
    await new Promise(requestAnimationFrame);

    expect(scrollToSpy).toHaveBeenCalledTimes(1);
    const args = scrollToSpy.calls.mostRecent()
      .args[0] as unknown as ScrollToOptions;
    expect(args).toEqual({ top: 1700, behavior: 'smooth' });
    expect(frameComponent.viewportLeftTimeNs() > 1_000_000_000n).toBeTrue();
    expect(frameComponent.viewportLeftTimeNs() < 4_900_000_000n).toBeTrue();

    fakeNowMs = 1300;
    await new Promise(requestAnimationFrame);

    expect(frameComponent.viewportLeftTimeNs()).toBe(4_900_000_000n);
  });

  it('should hide interactive chrome and apply static-export styling when staticExport is true', () => {
    const timelines = [new MockTimeline(1), new MockTimeline(2)];
    frameFixture.componentRef.setInput('timelines', timelines);
    frameFixture.componentRef.setInput('staticExport', false);
    frameFixture.detectChanges();

    expect(
      frameFixture.nativeElement.querySelector('khi-timeline-corner-indicator'),
    ).not.toBeNull();
    expect(
      frameFixture.nativeElement.querySelector('.static-corner-header'),
    ).toBeNull();
    expect(
      frameFixture.nativeElement.querySelector('.cursor-time-label-container'),
    ).not.toBeNull();

    frameFixture.componentRef.setInput('staticExport', true);
    frameFixture.detectChanges();

    const rootContainer = frameFixture.nativeElement.querySelector(
      '.container',
    ) as HTMLElement;
    expect(rootContainer.classList.contains('static-export')).toBeTrue();
    expect(
      frameFixture.nativeElement.querySelector('khi-timeline-corner-indicator'),
    ).toBeNull();
    expect(
      frameFixture.nativeElement.querySelector('.static-corner-header'),
    ).not.toBeNull();
    expect(
      frameFixture.nativeElement.querySelector('.cursor-time-label-container'),
    ).toBeNull();
    expect(
      frameFixture.nativeElement.querySelectorAll('.menu-trigger-btn').length,
    ).toBe(0);
  });

  // Keeps viewport-relative horizontal offset small and clips multi-day overlays on Day 29 of a 30-day archive zoomed to 27s.
  it('should keep contentHorizontalOffset bounded and clip time-range overlays under extreme zoom on a 30-day archive', () => {
    const secondNs = 1_000_000_000n;
    const dayNs = 86_400n * secondNs;
    const baseTimeNs = 1_790_000_000n * secondNs;
    const day29LeftNs = baseTimeNs + 29n * dayNs + 600n * secondNs;
    const viewportWidth = 1280;
    const pixelsPerNs = viewportWidth / Number(27n * secondNs);

    frameComponent['containerWidth'].set(viewportWidth + 308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameComponent['viewportHeight'].set(400);
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 30n * dayNs,
    );
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', day29LeftNs);
    frameFixture.componentRef.setInput('pixelsPerNs', pixelsPerNs);
    frameFixture.componentRef.setInput('timeRangeFilter', {
      startTime: baseTimeNs,
      endTime: baseTimeNs + 30n * dayNs,
    });
    frameFixture.detectChanges();

    const offsetPx = frameComponent['contentHorizontalOffset']();
    const tickWidthPx = Number(frameComponent['tickTimeNs']()) * pixelsPerNs;
    const containerEl = frameFixture.nativeElement.querySelector(
      '.virtual-scroll-container',
    ) as HTMLElement;
    const rangeOverlay = frameFixture.nativeElement.querySelector(
      '.time-range-body-overlay.active-range',
    ) as HTMLElement;

    expect(offsetPx).toBeLessThanOrEqual(0);
    expect(offsetPx).toBeGreaterThanOrEqual(-300 - tickWidthPx);
    expect(frameComponent['visibleViewportLeftPx']()).toBe(-offsetPx);
    expect(containerEl.scrollLeft).toBe(0);
    expect(rangeOverlay).not.toBeNull();
    expect(rangeOverlay.style.getPropertyValue('--range-left')).toBe('0px');
    expect(rangeOverlay.style.getPropertyValue('--range-width')).toBe('1280px');
    expect(rangeOverlay.classList.contains('clips-start')).toBeTrue();
    expect(rangeOverlay.classList.contains('clips-end')).toBeTrue();
  });

  // Pans viewportLeftTimeNs horizontally on wheel deltaX events over the chart area and prevents default on pure horizontal gestures.
  it('should pan horizontally on wheel deltaX events in pixel and line modes', async () => {
    const containerEl = frameFixture.nativeElement.querySelector(
      '.virtual-scroll-container',
    ) as HTMLElement;
    const indexEl = frameFixture.nativeElement.querySelector(
      '.split-dummy-area',
    ) as HTMLElement;
    spyOn(containerEl, 'getBoundingClientRect').and.returnValue({
      left: 0,
      top: 0,
      width: 1000,
      height: 500,
      right: 1000,
      bottom: 500,
    } as DOMRect);
    spyOn(indexEl, 'getBoundingClientRect').and.returnValue({
      left: 0,
      top: 0,
      width: 300,
      height: 500,
      right: 300,
      bottom: 500,
    } as DOMRect);

    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('minQueryLogTimeNs', 0n);
    frameFixture.componentRef.setInput('maxQueryLogTimeNs', 10_000n);
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', 1000n);
    frameFixture.componentRef.setInput('pixelsPerNs', 1);
    frameFixture.detectChanges();

    const pureHorizontalEvent = new WheelEvent('wheel', {
      clientX: 500,
      deltaX: 120,
      deltaY: 0,
      deltaMode: WheelEvent.DOM_DELTA_PIXEL,
      cancelable: true,
    });
    containerEl.dispatchEvent(pureHorizontalEvent);
    await new Promise(requestAnimationFrame);

    expect(pureHorizontalEvent.defaultPrevented).toBeTrue();
    expect(frameComponent.viewportLeftTimeNs()).toBe(1120n);

    const diagonalLineEvent = new WheelEvent('wheel', {
      clientX: 500,
      deltaX: 5,
      deltaY: 10,
      deltaMode: WheelEvent.DOM_DELTA_LINE,
      cancelable: true,
    });
    containerEl.dispatchEvent(diagonalLineEvent);
    await new Promise(requestAnimationFrame);

    // Line mode multiplies deltaX by 16px (5 * 16 = 80px -> +80ns); diagonal scroll leaves vertical default unprevented.
    expect(diagonalLineEvent.defaultPrevented).toBeFalse();
    expect(frameComponent.viewportLeftTimeNs()).toBe(1200n);
  });

  // Pans viewportLeftTimeNs horizontally and calls scrollBy vertically on chart mouse drag without writing scrollLeft.
  it('should pan horizontally via viewportLeftTimeNs and vertically via scrollBy on chart drag', async () => {
    const containerEl = frameFixture.nativeElement.querySelector(
      '.virtual-scroll-container',
    ) as HTMLElement;
    const indexEl = frameFixture.nativeElement.querySelector(
      '.split-dummy-area',
    ) as HTMLElement;
    spyOn(indexEl, 'getBoundingClientRect').and.returnValue({
      left: 0,
      top: 0,
      width: 300,
      height: 500,
      right: 300,
      bottom: 500,
    } as DOMRect);
    const scrollBySpy = spyOn(containerEl, 'scrollBy');

    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('minQueryLogTimeNs', 0n);
    frameFixture.componentRef.setInput('maxQueryLogTimeNs', 10_000n);
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', 2000n);
    frameFixture.componentRef.setInput('pixelsPerNs', 1);
    frameFixture.detectChanges();

    frameComponent.handleMouseDown(
      new MouseEvent('mousedown', { clientX: 500, clientY: 200 }),
    );
    window.dispatchEvent(
      new MouseEvent('mousemove', { clientX: 440, clientY: 170 }),
    );
    await new Promise(requestAnimationFrame);
    frameComponent.handleMouseUp();

    // Dragging mouse left by -60px pans viewport rightward by +60ns; dragging up by -30px scrolls vertically by +30px.
    expect(frameComponent.viewportLeftTimeNs()).toBe(2060n);
    expect(scrollBySpy).toHaveBeenCalledTimes(1);
    const scrollByArgs = scrollBySpy.calls.mostRecent()
      .args[0] as unknown as ScrollToOptions;
    expect(scrollByArgs).toEqual({ top: 30 });
  });

  // Anchors zoom around the cursor timestamp in bigint without relying on DOM scrollLeft.
  it('should zoom around the cursor position in onWheelForScaling', async () => {
    const containerEl = frameFixture.nativeElement.querySelector(
      '.virtual-scroll-container',
    ) as HTMLElement;
    const indexEl = frameFixture.nativeElement.querySelector(
      '.split-dummy-area',
    ) as HTMLElement;
    spyOn(containerEl, 'getBoundingClientRect').and.returnValue({
      left: 0,
      top: 0,
      width: 1000,
      height: 500,
      right: 1000,
      bottom: 500,
    } as DOMRect);
    spyOn(indexEl, 'getBoundingClientRect').and.returnValue({
      left: 0,
      top: 0,
      width: 300,
      height: 500,
      right: 300,
      bottom: 500,
    } as DOMRect);

    const baseTimeNs = 1_790_000_000_000_000_000n;
    const initialPpn = 1e-6;
    const mouseClientX = 608; // 608 - 0 - 300 - 8 = 300px from chart left.
    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 10_000_000_000n,
    );
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameFixture.componentRef.setInput(
      'viewportLeftTimeNs',
      baseTimeNs + 2_000_000_000n,
    );
    frameFixture.componentRef.setInput('pixelsPerNs', initialPpn);
    frameFixture.detectChanges();

    const timeAtCursorBeforeNs =
      frameComponent.viewportLeftTimeNs() +
      BigInt(Math.round(300 / initialPpn));

    frameComponent.onWheelForScaling(
      new WheelEvent('wheel', {
        clientX: mouseClientX,
        deltaY: -100,
      }),
    );
    await new Promise(requestAnimationFrame);

    const newPpn = frameComponent.pixelsPerNs();
    const timeAtCursorAfterNs =
      frameComponent.viewportLeftTimeNs() + BigInt(Math.round(300 / newPpn));

    expect(newPpn).toBeGreaterThan(initialPpn);
    expect(
      Math.abs(Number(timeAtCursorAfterNs - timeAtCursorBeforeNs)),
    ).toBeLessThanOrEqual(1);
  });

  // Shows the custom horizontal scrollbar only in interactive mode when the archive exceeds the viewport width.
  it('should toggle custom horizontal scrollbar based on scrollability and staticExport', () => {
    frameComponent['containerWidth'].set(1000);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('minQueryLogTimeNs', 0n);
    frameFixture.componentRef.setInput('maxQueryLogTimeNs', 10_000n);
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameFixture.componentRef.setInput('viewportLeftTimeNs', 0n);
    frameFixture.componentRef.setInput('pixelsPerNs', 1);
    frameFixture.componentRef.setInput('staticExport', false);
    frameFixture.detectChanges();

    expect(
      frameFixture.nativeElement.querySelector(
        'khi-timeline-horizontal-scrollbar',
      ),
    ).not.toBeNull();

    frameFixture.componentRef.setInput('staticExport', true);
    frameFixture.detectChanges();

    expect(
      frameFixture.nativeElement.querySelector(
        'khi-timeline-horizontal-scrollbar',
      ),
    ).toBeNull();
    expect(frameComponent['scrollbarClearancePx']()).toBe(0);

    // Zoomed out so the entire scrollable span (content + 600px overdraw) fits inside the 692px viewport hides the scrollbar even in interactive mode.
    frameFixture.componentRef.setInput('staticExport', false);
    frameFixture.componentRef.setInput('pixelsPerNs', 0.005);
    frameFixture.detectChanges();

    expect(
      frameFixture.nativeElement.querySelector(
        'khi-timeline-horizontal-scrollbar',
      ),
    ).toBeNull();
  });

  // Applies a requested horizontal viewport range on initial layout, emits the resolved range, and signals consumption.
  it('should apply requestedViewportTimeRange on load and emit viewportTimeRangeChange and consumed events', () => {
    const baseTimeNs = 1_700_000_000_000_000_000n;
    const emittedRanges: (ViewportTimeRange | null)[] = [];
    let consumedCount = 0;
    frameComponent.viewportTimeRangeChange.subscribe((range) => {
      emittedRanges.push(range);
    });
    frameComponent.requestedViewportTimeRangeConsumed.subscribe(() => {
      consumedCount++;
    });

    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('inspectionDataUniqueID', 'data-zoom-1');
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.componentRef.setInput('requestedViewportTimeRange', {
      startTime: baseTimeNs + 200_000_000_000n,
      endTime: baseTimeNs + 400_000_000_000n,
    });
    frameFixture.detectChanges();

    expect(consumedCount).toBe(1);
    expect(frameComponent.initialScaleApplied()).toBeTrue();
    expect(frameComponent.viewportLeftTimeNs()).toBe(
      1_700_000_200_000_000_000n,
    );
    expect(frameComponent.pixelsPerNs()).toBeCloseTo(5e-9, 15);
    expect(emittedRanges[emittedRanges.length - 1]).toEqual({
      startTime: 1_700_000_200_000_000_000n,
      endTime: 1_700_000_400_000_000_000n,
    });
  });

  // Applies a late requestedViewportTimeRange after initial auto-fit, clamping an ultra-narrow 1ms span to maxPixelPerNs and centering it.
  it('should apply late requestedViewportTimeRange after initialScaleApplied and clamp ultra-narrow ranges', () => {
    const baseTimeNs = 1_700_000_000_000_000_000n;
    let consumedCount = 0;
    frameComponent.requestedViewportTimeRangeConsumed.subscribe(() => {
      consumedCount++;
    });
    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('inspectionDataUniqueID', 'data-zoom-2');
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.detectChanges();

    frameFixture.componentRef.setInput('requestedViewportTimeRange', {
      startTime: 1_700_000_499_999_500_000n,
      endTime: 1_700_000_500_000_500_000n,
    });
    frameFixture.detectChanges();

    expect(consumedCount).toBe(1);
    expect(frameComponent.pixelsPerNs()).toBe(1e-5);
    expect(frameComponent.viewportLeftTimeNs()).toBe(
      1_700_000_499_950_000_000n,
    );
  });

  // Consumes a zero-width requestedViewportTimeRange without zooming and falls back to default auto-fit.
  it('should ignore zero-width requestedViewportTimeRange and fall back to default auto-fit', () => {
    const baseTimeNs = 1_700_000_000_000_000_000n;
    const emittedRanges: (ViewportTimeRange | null)[] = [];
    let consumedCount = 0;
    frameComponent.viewportTimeRangeChange.subscribe((range) => {
      emittedRanges.push(range);
    });
    frameComponent.requestedViewportTimeRangeConsumed.subscribe(() => {
      consumedCount++;
    });

    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput(
      'inspectionDataUniqueID',
      'data-invalid-zoom',
    );
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.componentRef.setInput('requestedViewportTimeRange', {
      startTime: baseTimeNs + 400_000_000_000n,
      endTime: baseTimeNs + 400_000_000_000n,
    });
    frameFixture.detectChanges();

    expect(consumedCount).toBe(1);
    expect(frameComponent.initialScaleApplied()).toBeTrue();
    expect(emittedRanges).toEqual([null]);
  });

  // Emits null for untouched default auto-fit so default full-archive loads do not populate viewport URL parameters.
  it('should emit null on default auto-fit without custom viewport activation', () => {
    const baseTimeNs = 1_700_000_000_000_000_000n;
    const emittedRanges: (ViewportTimeRange | null)[] = [];
    frameComponent.viewportTimeRangeChange.subscribe((range) => {
      emittedRanges.push(range);
    });

    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('inspectionDataUniqueID', 'data-fit-1');
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.detectChanges();

    expect(emittedRanges).toEqual([null]);
  });

  // Resets custom viewport tracking when a new inspection auto-fits so subsequent container resizes do not emit custom zoom ranges.
  it('should deactivate custom viewport tracking after a new inspection auto-fits', () => {
    const baseTimeNs = 1_700_000_000_000_000_000n;
    const emittedRanges: (ViewportTimeRange | null)[] = [];
    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('inspectionDataUniqueID', 'data-old');
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.componentRef.setInput('requestedViewportTimeRange', {
      startTime: baseTimeNs + 100_000_000_000n,
      endTime: baseTimeNs + 300_000_000_000n,
    });
    frameFixture.detectChanges();
    frameFixture.componentRef.setInput('requestedViewportTimeRange', null);
    frameFixture.detectChanges();
    frameComponent.viewportTimeRangeChange.subscribe((range) => {
      emittedRanges.push(range);
    });

    frameFixture.componentRef.setInput('initialScaleApplied', false);
    frameFixture.componentRef.setInput('inspectionDataUniqueID', 'data-new');
    frameFixture.detectChanges();
    frameComponent['containerWidth'].set(1208);
    frameFixture.detectChanges();

    expect(emittedRanges).toEqual([null]);
  });

  // Emits the updated horizontal viewport range and clears pending cursor auto-pan suppression after scrollbar panning.
  it('should emit updated viewport range and clear cursor suppression on horizontal scrollbar pan', () => {
    const baseTimeNs = 1_700_000_000_000_000_000n;
    const emittedRanges: (ViewportTimeRange | null)[] = [];
    let suppressedConsumedCount = 0;
    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('inspectionDataUniqueID', 'data-sb-1');
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameFixture.componentRef.setInput(
      'viewportLeftTimeNs',
      baseTimeNs + 100_000_000_000n,
    );
    frameFixture.componentRef.setInput('pixelsPerNs', 5e-9);
    frameFixture.componentRef.setInput(
      'suppressedCursorAutoPanTimeNs',
      baseTimeNs + 800_000_000_000n,
    );
    frameFixture.detectChanges();
    frameComponent.viewportTimeRangeChange.subscribe((range) => {
      emittedRanges.push(range);
    });
    frameComponent.suppressedCursorAutoPanConsumed.subscribe(() => {
      suppressedConsumedCount++;
    });

    frameComponent['onHorizontalScrollbarViewportChange'](
      baseTimeNs + 400_000_000_000n,
    );
    frameFixture.detectChanges();

    expect(suppressedConsumedCount).toBe(1);
    expect(emittedRanges).toEqual([
      {
        startTime: 1_700_000_400_000_000_000n,
        endTime: 1_700_000_600_000_000_000n,
      },
    ]);
  });

  // Emits null when a requested viewport range covers the entire archive span within one-pixel rounding tolerance.
  it('should emit null when requested viewport range covers the entire archive within rounding tolerance', () => {
    const baseTimeNs = 1_700_000_000_000_000_000n;
    const emittedRanges: (ViewportTimeRange | null)[] = [];
    frameComponent.viewportTimeRangeChange.subscribe((range) => {
      emittedRanges.push(range);
    });

    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('inspectionDataUniqueID', 'data-full-1');
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    // 1000px across 1000s means 1px = 1s; inset of 0.5s on each end falls inside the 1px full-archive tolerance.
    frameFixture.componentRef.setInput('requestedViewportTimeRange', {
      startTime: baseTimeNs + 500_000_000n,
      endTime: baseTimeNs + 999_500_000_000n,
    });
    frameFixture.detectChanges();

    expect(emittedRanges.length).toBeGreaterThan(0);
    expect(emittedRanges[emittedRanges.length - 1]).toBeNull();
  });

  // Emits null when zooming back out to the full-archive minimum scale even if viewportLeftTimeNs is offset into overscroll margins.
  it('should emit null when full-archive minimum scale is offset into overscroll margin', () => {
    const baseTimeNs = 1_700_000_000_000_000_000n;
    const emittedRanges: (ViewportTimeRange | null)[] = [];
    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('inspectionDataUniqueID', 'data-full-2');
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameFixture.componentRef.setInput(
      'viewportLeftTimeNs',
      baseTimeNs + 200_000_000_000n,
    );
    frameFixture.componentRef.setInput('pixelsPerNs', 5e-9);
    frameFixture.detectChanges();
    frameComponent.viewportTimeRangeChange.subscribe((range) => {
      emittedRanges.push(range);
    });

    // Pan at minimum full-archive scale (1000px / 1000s = 1e-9 px/ns) offset +50s into the right overscroll margin.
    frameComponent.pixelsPerNs.set(1e-9);
    frameComponent['onHorizontalScrollbarViewportChange'](
      baseTimeNs + 50_000_000_000n,
    );
    frameFixture.detectChanges();

    expect(emittedRanges).toEqual([null]);
  });

  // Skips emitting viewportTimeRangeChange when the chart viewport width collapses to zero while custom zoom is active.
  it('should skip viewportTimeRangeChange emission when chart viewportWidth collapses to zero', () => {
    const baseTimeNs = 1_700_000_000_000_000_000n;
    const emittedRanges: (ViewportTimeRange | null)[] = [];
    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('inspectionDataUniqueID', 'data-zero-w');
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.componentRef.setInput('requestedViewportTimeRange', {
      startTime: baseTimeNs + 100_000_000_000n,
      endTime: baseTimeNs + 300_000_000_000n,
    });
    frameFixture.detectChanges();
    frameFixture.componentRef.setInput('requestedViewportTimeRange', null);
    frameFixture.detectChanges();
    frameComponent.viewportTimeRangeChange.subscribe((range) => {
      emittedRanges.push(range);
    });

    frameComponent['containerWidth'].set(308);
    frameFixture.detectChanges();

    expect(emittedRanges).toEqual([]);
  });

  // Emits active viewport range after wheel scaling and clears pending cursor auto-pan suppression.
  it('should emit active viewport range and clear cursor suppression on wheel scaling', async () => {
    const containerEl = frameFixture.nativeElement.querySelector(
      '.virtual-scroll-container',
    ) as HTMLElement;
    const indexEl = frameFixture.nativeElement.querySelector(
      '.split-dummy-area',
    ) as HTMLElement;
    spyOn(containerEl, 'getBoundingClientRect').and.returnValue({
      left: 0,
      top: 0,
      width: 1308,
      height: 500,
      right: 1308,
      bottom: 500,
    } as DOMRect);
    spyOn(indexEl, 'getBoundingClientRect').and.returnValue({
      left: 0,
      top: 0,
      width: 300,
      height: 500,
      right: 300,
      bottom: 500,
    } as DOMRect);
    const baseTimeNs = 1_700_000_000_000_000_000n;
    const emittedRanges: (ViewportTimeRange | null)[] = [];
    let suppressedConsumedCount = 0;
    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameFixture.componentRef.setInput(
      'viewportLeftTimeNs',
      baseTimeNs + 100_000_000_000n,
    );
    frameFixture.componentRef.setInput('pixelsPerNs', 5e-9);
    frameFixture.componentRef.setInput(
      'suppressedCursorAutoPanTimeNs',
      baseTimeNs + 800_000_000_000n,
    );
    frameFixture.detectChanges();
    frameComponent.viewportTimeRangeChange.subscribe((range) => {
      emittedRanges.push(range);
    });
    frameComponent.suppressedCursorAutoPanConsumed.subscribe(() => {
      suppressedConsumedCount++;
    });

    frameComponent.onWheelForScaling(
      new WheelEvent('wheel', {
        clientX: 608,
        deltaY: -100,
      }),
    );
    await new Promise(requestAnimationFrame);
    frameFixture.detectChanges();

    expect(suppressedConsumedCount).toBe(1);
    expect(emittedRanges.length).toBe(1);
    expect(emittedRanges[0]).not.toBeNull();
  });

  // Emits active viewport range after horizontal wheel panning.
  it('should emit active viewport range on horizontal wheel pan', async () => {
    const containerEl = frameFixture.nativeElement.querySelector(
      '.virtual-scroll-container',
    ) as HTMLElement;
    const indexEl = frameFixture.nativeElement.querySelector(
      '.split-dummy-area',
    ) as HTMLElement;
    spyOn(containerEl, 'getBoundingClientRect').and.returnValue({
      left: 0,
      top: 0,
      width: 1308,
      height: 500,
      right: 1308,
      bottom: 500,
    } as DOMRect);
    spyOn(indexEl, 'getBoundingClientRect').and.returnValue({
      left: 0,
      top: 0,
      width: 300,
      height: 500,
      right: 300,
      bottom: 500,
    } as DOMRect);
    const baseTimeNs = 1_700_000_000_000_000_000n;
    const emittedRanges: (ViewportTimeRange | null)[] = [];
    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameFixture.componentRef.setInput(
      'viewportLeftTimeNs',
      baseTimeNs + 100_000_000_000n,
    );
    frameFixture.componentRef.setInput('pixelsPerNs', 5e-9);
    frameFixture.detectChanges();
    frameComponent.viewportTimeRangeChange.subscribe((range) => {
      emittedRanges.push(range);
    });

    containerEl.dispatchEvent(
      new WheelEvent('wheel', {
        clientX: 600,
        deltaX: 100,
        deltaY: 0,
        deltaMode: WheelEvent.DOM_DELTA_PIXEL,
        cancelable: true,
      }),
    );
    await new Promise(requestAnimationFrame);
    frameFixture.detectChanges();

    expect(emittedRanges).toEqual([
      {
        startTime: 1_700_000_120_000_000_000n,
        endTime: 1_700_000_320_000_000_000n,
      },
    ]);
  });

  // Suppresses cursor auto-pan when cursorTimeNs matches suppressedCursorAutoPanTimeNs and emits consumption.
  it('should suppress one-shot cursor auto-pan when cursorTimeNs matches suppressedCursorAutoPanTimeNs', async () => {
    const baseTimeNs = 1_700_000_000_000_000_000n;
    let suppressedConsumedCount = 0;
    frameComponent.suppressedCursorAutoPanConsumed.subscribe(() => {
      suppressedConsumedCount++;
    });
    frameComponent['viewportHeight'].set(400);
    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('inspectionDataUniqueID', 'data-pan-1');
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameFixture.componentRef.setInput(
      'viewportLeftTimeNs',
      baseTimeNs + 100_000_000_000n,
    );
    frameFixture.componentRef.setInput('pixelsPerNs', 5e-9);
    frameFixture.componentRef.setInput(
      'suppressedCursorAutoPanTimeNs',
      baseTimeNs + 800_000_000_000n,
    );

    frameFixture.componentRef.setInput(
      'cursorTimeNs',
      baseTimeNs + 800_000_000_000n,
    );
    frameFixture.detectChanges();
    await new Promise(requestAnimationFrame);

    expect(suppressedConsumedCount).toBe(1);
    expect(frameComponent.viewportLeftTimeNs()).toBe(
      1_700_000_100_000_000_000n,
    );
  });

  // Auto-pans horizontally and emits the updated viewport range when cursorTimeNs does not match suppressedCursorAutoPanTimeNs.
  it('should auto-pan and emit active viewport range when cursorTimeNs differs from suppressedCursorAutoPanTimeNs', async () => {
    const baseTimeNs = 1_700_000_000_000_000_000n;
    const emittedRanges: (ViewportTimeRange | null)[] = [];
    let suppressedConsumedCount = 0;
    let fakeNowMs = 2000;
    spyOn(performance, 'now').and.callFake(() => fakeNowMs);
    frameComponent['viewportHeight'].set(400);
    frameComponent['containerWidth'].set(1308);
    frameComponent['indexAreaWidthPixels'].set(300);
    frameFixture.componentRef.setInput('inspectionDataUniqueID', 'data-pan-2');
    frameFixture.componentRef.setInput('minQueryLogTimeNs', baseTimeNs);
    frameFixture.componentRef.setInput(
      'maxQueryLogTimeNs',
      baseTimeNs + 1_000_000_000_000n,
    );
    frameFixture.componentRef.setInput('initialScaleApplied', true);
    frameFixture.componentRef.setInput(
      'viewportLeftTimeNs',
      baseTimeNs + 100_000_000_000n,
    );
    frameFixture.componentRef.setInput('pixelsPerNs', 5e-9);
    frameFixture.componentRef.setInput(
      'suppressedCursorAutoPanTimeNs',
      baseTimeNs + 800_000_000_000n,
    );
    frameFixture.detectChanges();
    frameComponent.suppressedCursorAutoPanConsumed.subscribe(() => {
      suppressedConsumedCount++;
      frameFixture.componentRef.setInput('suppressedCursorAutoPanTimeNs', null);
    });
    frameComponent.viewportTimeRangeChange.subscribe((range) => {
      emittedRanges.push(range);
    });

    frameFixture.componentRef.setInput(
      'cursorTimeNs',
      baseTimeNs + 700_000_000_000n,
    );
    frameFixture.detectChanges();
    fakeNowMs = 2400;
    await new Promise(requestAnimationFrame);
    frameFixture.detectChanges();

    expect(suppressedConsumedCount).toBe(1);
    expect(frameComponent.viewportLeftTimeNs()).toBe(
      1_700_000_680_000_000_000n,
    );
    expect(emittedRanges[emittedRanges.length - 1]).toEqual({
      startTime: 1_700_000_680_000_000_000n,
      endTime: 1_700_000_880_000_000_000n,
    });
  });
});

describe('TimelineFrameComponent - log filter active state', () => {
  let frameFixture: ComponentFixture<TimelineFrameComponent>;

  beforeEach(async () => {
    spyOn(GLContextManager.prototype, 'setup').and.resolveTo();
    spyOn(GLContextManager.prototype, 'dispose').and.stub();
    spyOn(TimelineChartComponent.prototype, 'ngAfterViewInit').and.stub();
    spyOn(TimelineRulerComponent.prototype, 'ngAfterViewInit').and.stub();
    TestBed.configureTestingModule({
      imports: [TimelineFrameComponent],
    });
    TestBed.overrideComponent(TimelineChartComponent, {
      set: { template: '' },
    });
    TestBed.overrideComponent(TimelineRulerComponent, {
      set: {
        template: '<div #container><canvas #backgroundCanvas></canvas></div>',
      },
    });
    await TestBed.compileComponents();

    frameFixture = TestBed.createComponent(TimelineFrameComponent);
    frameFixture.componentRef.setInput(
      'chartStyle',
      generateDefaultChartStyle(),
    );
    frameFixture.componentRef.setInput(
      'rulerStyle',
      generateDefaultRulerStyle(mockStyleStore),
    );
    frameFixture.componentRef.setInput('styleStore', mockStyleStore);
  });

  // Keeps isLogFilterActive false on child charts when the archive has no logs.
  it('passes isLogFilterActive false when allLogs is empty', () => {
    frameFixture.componentRef.setInput('allLogs', []);
    frameFixture.componentRef.setInput(
      'filteredLogIds',
      IdBitset.createEmpty(),
    );

    frameFixture.detectChanges();

    const charts = frameFixture.debugElement
      .queryAll(By.directive(TimelineChartComponent))
      .map((el) => el.componentInstance as TimelineChartComponent);
    expect(charts.map((c) => c.isLogFilterActive())).toEqual([false, false]);
  });

  // Keeps isLogFilterActive false when every log matches the active filter bitset.
  it('passes isLogFilterActive false when every log matches filteredLogIds', () => {
    const logs = [new MockLog(0), new MockLog(1), new MockLog(2)];
    frameFixture.componentRef.setInput('allLogs', logs);
    frameFixture.componentRef.setInput(
      'filteredLogIds',
      IdBitset.fromSequential(3),
    );

    frameFixture.detectChanges();

    const charts = frameFixture.debugElement
      .queryAll(By.directive(TimelineChartComponent))
      .map((el) => el.componentInstance as TimelineChartComponent);
    expect(charts.map((c) => c.isLogFilterActive())).toEqual([false, false]);
  });

  // Propagates isLogFilterActive true to child charts when filteredLogIds excludes at least one log.
  it('passes isLogFilterActive true when filteredLogIds excludes at least one log', () => {
    const logs = [new MockLog(0), new MockLog(1), new MockLog(2)];
    frameFixture.componentRef.setInput('allLogs', logs);
    frameFixture.componentRef.setInput(
      'filteredLogIds',
      IdBitset.fromSequential(2),
    );

    frameFixture.detectChanges();

    const charts = frameFixture.debugElement
      .queryAll(By.directive(TimelineChartComponent))
      .map((el) => el.componentInstance as TimelineChartComponent);
    expect(charts.map((c) => c.isLogFilterActive())).toEqual([true, true]);
  });
});
