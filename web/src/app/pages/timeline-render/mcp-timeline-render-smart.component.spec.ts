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

import { provideHttpClient, withXhr } from '@angular/common/http';
import {
  HttpTestingController,
  provideHttpClientTesting,
} from '@angular/common/http/testing';
import { Component, WritableSignal, input, model, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { ActivatedRoute, convertToParamMap } from '@angular/router';
import {
  TimelineExcerptKind,
  TimelineExcerptLineKind,
  TimelineMarkerStyle,
} from 'src/app/common/schema/timeline-render-types';
import { TimelineEvidenceDeckComponent } from 'src/app/pages/timeline-render/components/timeline-evidence-deck.component';
import { TimelineRenderLayoutComponent } from 'src/app/pages/timeline-render/components/timeline-render-layout.component';
import { TimelineSceneLegendComponent } from 'src/app/pages/timeline-render/components/timeline-scene-legend.component';
import { TimelineSceneOverlayComponent } from 'src/app/pages/timeline-render/components/timeline-scene-overlay.component';
import {
  McpTimelineRenderSmartComponent,
  TIMELINE_SESSION_URL_OPENER,
} from 'src/app/pages/timeline-render/mcp-timeline-render-smart.component';
import {
  LEGEND_SINGLE_COL_WIDTH_PX,
  LEGEND_TWO_COL_WIDTH_PX,
  TIMELINE_TEXT_WIDTH_MEASURER,
} from 'src/app/pages/timeline-render/types/timeline-render-sizing';
import { WorkbenchClientService } from 'src/app/services/api/workbench/workbench-client.service';
import { InspectionDataLoaderService } from 'src/app/services/data-loader.service';
import { InspectionDataStore } from 'src/app/services/inspection-data-store.service';
import { StyleOverrideService } from 'src/app/services/style-override.service';
import { TimelineFrameComponent } from 'src/app/timeline/components/timeline-frame.component';
import {
  Event,
  Revision,
  Timeline,
  TimelinePathNode,
} from 'src/app/store/domain/timeline';
import {
  LogType,
  RevisionState,
  RevisionStateStyle,
  Severity,
  TimelineType,
} from 'src/app/store/domain/style';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import { IdBitset } from 'src/app/store/domain/filter/id-bitset';
import { BackendFilterParams } from 'src/app/store/domain/filter/backend-filter';
import { InspectionData } from 'src/app/store/domain/inspection-data';
import { TimelineView } from 'src/app/store/domain/timeline-view';

@Component({
  selector: 'khi-timeline-frame',
  standalone: true,
  template: '',
  providers: [
    {
      provide: TimelineFrameComponent,
      useExisting: StubTimelineFrameComponent,
    },
  ],
})
class StubTimelineFrameComponent {
  readonly inspectionDataUniqueID = input<unknown>();
  readonly styleStore = input<unknown>();
  readonly chartStyle = input<unknown>();
  readonly rulerStyle = input<unknown>();
  readonly timelines = input<readonly ReadonlyDomainElement<Timeline>[]>([]);
  readonly collapsedTimelineIds = input<unknown>();
  readonly timezoneShiftHours = input<unknown>();
  readonly minQueryLogTimeNs = input<unknown>();
  readonly maxQueryLogTimeNs = input<unknown>();
  readonly initialScaleApplied = input<unknown>();
  readonly allLogs = input<unknown>();
  readonly filteredLogIds = input<unknown>();
  readonly indexPaneSize = input<number>(300);
  readonly horizontalOverdrawInPx = input<number>(300);
  readonly showLegend = input<unknown>();
  readonly showResizerHandle = input<unknown>();
  readonly staticExport = input<boolean>(false);
  readonly readyToRender = signal(true);
  readonly pixelsPerNs = model<number>(1e-6);
  readonly viewportLeftTimeNs = model<bigint>(0n);
  public readonly syncViewportAndInvalidate = jasmine.createSpy(
    'syncViewportAndInvalidate',
  );
}

const mockTimelineType: TimelineType = {
  id: 1,
  label: 'Pod',
  description: 'Pod resource',
  icon: 'pod',
  backgroundColor: { r: 0, g: 0, b: 0, a: 1 },
  foregroundColor: { r: 1, g: 1, b: 1, a: 1 },
  typeChipBackgroundColor: { r: 0, g: 0, b: 0, a: 1 },
  typeChipForegroundColor: { r: 1, g: 1, b: 1, a: 1 },
  visible: true,
  sortPriority: 0,
  height: 2,
};

interface FakeRevisionSpec {
  readonly startTimeNs: bigint;
  readonly endTimeNs: bigint;
  readonly state: RevisionState;
}

interface FakeEventSpec {
  readonly timestampNs: bigint;
  readonly logType: LogType;
  readonly severity: Severity;
}

function createFakeTimeline(
  id: number,
  pathIds: number[],
  name = `node-${id}`,
  type: TimelineType = mockTimelineType,
  revisions: readonly FakeRevisionSpec[] = [],
  events: readonly FakeEventSpec[] = [],
): ReadonlyDomainElement<Timeline> {
  const pathNodes: TimelinePathNode[] = pathIds.map((nodeId) => ({
    id: nodeId,
    type,
    label: `node-${nodeId}`,
    rawLabel: `node-${nodeId}`,
  }));
  return {
    id,
    name,
    rawName: name,
    type,
    path: pathNodes,
    layer: pathNodes.length - 1,
    revisions: [],
    events: [],
    parent: null,
    childrenCount: 0,
    lookupRevisionsInRangeNs: (startNs: bigint, endExclusiveNs: bigint) =>
      revisions
        .filter((r) => r.endTimeNs > startNs && r.startTimeNs < endExclusiveNs)
        .map((r) => ({ state: r.state }) as unknown as Revision),
    lookupEventsInRangeNs: (startNs: bigint, endExclusiveNs: bigint) =>
      events
        .filter(
          (e) => e.timestampNs >= startNs && e.timestampNs < endExclusiveNs,
        )
        .map(
          (e) =>
            ({
              timestamp: e.timestampNs,
              log: { logType: e.logType, severity: e.severity },
            }) as unknown as Event,
        ),
  } as unknown as ReadonlyDomainElement<Timeline>;
}

describe('McpTimelineRenderSmartComponent', () => {
  let component: McpTimelineRenderSmartComponent;
  let fixture: ComponentFixture<McpTimelineRenderSmartComponent>;
  let stubFrame: StubTimelineFrameComponent;
  let mockLoader: jasmine.SpyObj<InspectionDataLoaderService>;
  let mockWorkbenchClient: jasmine.SpyObj<WorkbenchClientService>;
  let setNewInspectionDataSpy: jasmine.Spy<
    (data: InspectionData, inspectionId: string) => void
  >;
  let sessionUrlOpenerSpy: jasmine.Spy<(url: string) => void>;
  let inspectionDataSignal: WritableSignal<InspectionData | null>;
  let timelineViewSignal: WritableSignal<TimelineView | null>;
  let filteredTimelinesSignal: WritableSignal<
    ReadonlyDomainElement<Timeline>[]
  >;
  let updateFilterParamsSpy: jasmine.Spy<(params: BackendFilterParams) => void>;
  let expandAllSpy: jasmine.Spy<() => void>;
  let timelineQuerySignal: WritableSignal<string>;
  let timelineExclusionQuerySignal: WritableSignal<string>;
  let logQuerySignal: WritableSignal<string>;
  let excludeNoLogsSignal: WritableSignal<boolean>;
  let filterStartTimeSignal: WritableSignal<bigint | null>;
  let filterEndTimeSignal: WritableSignal<bigint | null>;

  const rootTimeline = createFakeTimeline(1, [1]);
  const namespaceTimeline = createFakeTimeline(2, [1, 2]);
  const podTimelineA = createFakeTimeline(3, [1, 2, 3]);
  const containerTimelineA = createFakeTimeline(4, [1, 2, 3, 4]);
  const podTimelineB = createFakeTimeline(5, [1, 2, 5]);
  const allFakeTimelines = [
    rootTimeline,
    namespaceTimeline,
    podTimelineA,
    containerTimelineA,
    podTimelineB,
  ];

  const createFakeInspectionData = (): InspectionData =>
    ({
      metadata: {
        header: {
          startTimeUnixSeconds: 1000,
          endTimeUnixSeconds: 2000,
        },
      },
      logStore: {
        logs: () => [],
      },
      timelineStore: {
        timelines: allFakeTimelines,
      },
    }) as unknown as InspectionData;

  beforeEach(async () => {
    filteredTimelinesSignal =
      signal<ReadonlyDomainElement<Timeline>[]>(allFakeTimelines);
    timelineQuerySignal = signal<string>('');
    timelineExclusionQuerySignal = signal<string>('');
    logQuerySignal = signal<string>('');
    excludeNoLogsSignal = signal<boolean>(false);
    filterStartTimeSignal = signal<bigint | null>(null);
    filterEndTimeSignal = signal<bigint | null>(null);
    updateFilterParamsSpy = jasmine
      .createSpy('updateFilterParams')
      .and.callFake((params: BackendFilterParams) => {
        if (params.timelineQuery !== undefined) {
          timelineQuerySignal.set(params.timelineQuery);
        }
        if (params.timelineExclusionQuery !== undefined) {
          timelineExclusionQuerySignal.set(params.timelineExclusionQuery);
        }
        if (params.logQuery !== undefined) {
          logQuerySignal.set(params.logQuery);
        }
        if (params.excludeNoLogs !== undefined) {
          excludeNoLogsSignal.set(params.excludeNoLogs);
        }
        if (params.filterStartTime !== undefined) {
          filterStartTimeSignal.set(params.filterStartTime);
        }
        if (params.filterEndTime !== undefined) {
          filterEndTimeSignal.set(params.filterEndTime);
        }
      });
    expandAllSpy = jasmine.createSpy('expandAllTimelines');
    sessionUrlOpenerSpy = jasmine.createSpy('sessionUrlOpener');

    const fakeTimelineView = {
      expandAllTimelines: expandAllSpy,
      isFiltering: signal(false),
      filteredTimelines: filteredTimelinesSignal,
      filteredLogIds: signal(IdBitset.createEmpty()),
      timelineQuery: timelineQuerySignal,
      timelineExclusionQuery: timelineExclusionQuerySignal,
      logQuery: logQuerySignal,
      excludeNoLogs: excludeNoLogsSignal,
      filterStartTime: filterStartTimeSignal,
      filterEndTime: filterEndTimeSignal,
      backendFilter: {
        updateFilterParams: updateFilterParamsSpy,
      },
    } as unknown as TimelineView;

    inspectionDataSignal = signal<InspectionData | null>(null);
    timelineViewSignal = signal<TimelineView | null>(null);

    mockLoader = jasmine.createSpyObj('InspectionDataLoaderService', [
      'loadInspectionDataFromBackend',
    ]);
    mockLoader.loadInspectionDataFromBackend.and.callFake(async () => {
      inspectionDataSignal.set(createFakeInspectionData());
      timelineViewSignal.set(fakeTimelineView);
    });

    mockWorkbenchClient = jasmine.createSpyObj('WorkbenchClientService', [
      'openWorkbench',
    ]);
    mockWorkbenchClient.openWorkbench.and.resolveTo('wb-1');

    setNewInspectionDataSpy = jasmine
      .createSpy('setNewInspectionData')
      .and.callFake((data: InspectionData) => {
        inspectionDataSignal.set(data);
        timelineViewSignal.set(fakeTimelineView);
      });

    const mockInspectionDataStore = {
      inspectionData: inspectionDataSignal,
      timelineView: timelineViewSignal,
      setNewInspectionData: setNewInspectionDataSpy,
    };

    const mockStyleOverrideService = {
      severities: [],
      timelineTypes: [mockTimelineType],
      getTimelineType: (id: number) =>
        id === mockTimelineType.id ? mockTimelineType : undefined,
    };

    await TestBed.configureTestingModule({
      imports: [McpTimelineRenderSmartComponent],
      providers: [
        provideHttpClient(withXhr()),
        provideHttpClientTesting(),
        {
          provide: ActivatedRoute,
          useValue: {
            snapshot: {
              queryParamMap: convertToParamMap({}),
            },
          },
        },
        { provide: InspectionDataStore, useValue: mockInspectionDataStore },
        { provide: WorkbenchClientService, useValue: mockWorkbenchClient },
        { provide: StyleOverrideService, useValue: mockStyleOverrideService },
        {
          provide: TIMELINE_TEXT_WIDTH_MEASURER,
          useValue: (text: string) => text.length * 7,
        },
        {
          provide: TIMELINE_SESSION_URL_OPENER,
          useValue: sessionUrlOpenerSpy,
        },
      ],
    })
      .overrideComponent(McpTimelineRenderSmartComponent, {
        set: {
          imports: [TimelineRenderLayoutComponent],
          providers: [
            { provide: InspectionDataLoaderService, useValue: mockLoader },
          ],
        },
      })
      .overrideComponent(TimelineRenderLayoutComponent, {
        set: {
          imports: [
            StubTimelineFrameComponent,
            TimelineSceneOverlayComponent,
            TimelineSceneLegendComponent,
            TimelineEvidenceDeckComponent,
          ],
        },
      })
      .compileComponents();

    fixture = TestBed.createComponent(McpTimelineRenderSmartComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
    stubFrame = fixture.debugElement.query(
      By.directive(StubTimelineFrameComponent),
    ).componentInstance as StubTimelineFrameComponent;
  });

  afterEach(() => {
    fixture.destroy();
  });

  it('should register and clean up window.__khiCDPBridge.timelineRenderer on lifecycle', () => {
    expect(window.__khiCDPBridge?.timelineRenderer).toBeDefined();
    fixture.destroy();
    expect(window.__khiCDPBridge?.timelineRenderer).toBeUndefined();
  });

  it('should load inspection data once and reuse it on subsequent calls for the same inspectionId', async () => {
    const firstResult = await component.applyAndMeasure({
      inspectionId: 'insp-1',
      timelineQuery: 'name == "pod-a"',
    });

    expect(mockLoader.loadInspectionDataFromBackend).toHaveBeenCalledTimes(1);
    expect(mockLoader.loadInspectionDataFromBackend).toHaveBeenCalledWith(
      'insp-1',
    );
    expect(expandAllSpy).toHaveBeenCalled();
    expect(updateFilterParamsSpy).toHaveBeenCalledWith({
      timelineQuery: 'name == "pod-a"',
      timelineExclusionQuery: '',
      logQuery: '',
      excludeNoLogs: false,
      filterStartTime: null,
      filterEndTime: null,
    });
    // MIN_INDEX_PANE_WIDTH_PX (300) + GUTTER_WIDTH (8) + MIN_CHART_VIEWPORT_WIDTH_PX (1280) = 1588.
    // HEADER_HEIGHT (60) + 5 rows * (height 2 * BASE_ROW_HEIGHT 25 = 50) + BOTTOM_CLEARANCE (12) = 322.
    expect(firstResult).toEqual({
      width: 1588,
      height: 322,
      renderedCount: 5,
      totalMatched: 5,
      hasMore: false,
      viewStartTimeMs: 1_000_000,
      viewEndTimeMs: 2_000_000,
    });
    expect(stubFrame.indexPaneSize()).toBe(300);

    await component.applyAndMeasure({
      inspectionId: 'insp-1',
      timelineQuery: 'name == "pod-b"',
    });
    expect(mockLoader.loadInspectionDataFromBackend).toHaveBeenCalledTimes(1);
  });

  const selectionCases = [
    {
      desc: 'includes ancestor timelines when filtering by timelineIds',
      params: { timelineIds: [4] },
      wantIds: [1, 2, 3, 4],
      wantResult: {
        width: 1588,
        height: 272,
        totalMatched: 4,
        renderedCount: 4,
        hasMore: false,
        viewStartTimeMs: 1_000_000,
        viewEndTimeMs: 2_000_000,
      },
    },
    {
      desc: 'excludes timelines deeper than maxDepth',
      params: { timelineIds: [4], maxDepth: 2 },
      wantIds: [1, 2, 3],
      wantResult: {
        width: 1588,
        height: 222,
        totalMatched: 3,
        renderedCount: 3,
        hasMore: false,
        viewStartTimeMs: 1_000_000,
        viewEndTimeMs: 2_000_000,
      },
    },
    {
      desc: 'truncates rendered timelines to maxNodes and sets hasMore',
      params: { timelineIds: [4], maxDepth: 2, maxNodes: 2 },
      wantIds: [1, 2],
      wantResult: {
        width: 1588,
        height: 172,
        totalMatched: 3,
        renderedCount: 2,
        hasMore: true,
        viewStartTimeMs: 1_000_000,
        viewEndTimeMs: 2_000_000,
      },
    },
  ];

  for (const tc of selectionCases) {
    it(`should ${tc.desc}`, async () => {
      const res = await component.applyAndMeasure({
        inspectionId: 'insp-1',
        ...tc.params,
      });
      fixture.detectChanges();
      expect(res).toEqual(tc.wantResult);
      expect(stubFrame.timelines().map((t) => t.id)).toEqual(tc.wantIds);
    });
  }

  it('should zoom horizontal viewport to requested viewStartTimeMs and viewEndTimeMs', async () => {
    const res = await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1200_000,
      viewEndTimeMs: 1400_000,
    });
    fixture.detectChanges();

    expect(res).toEqual({
      width: 1588,
      height: 322,
      renderedCount: 5,
      totalMatched: 5,
      hasMore: false,
      viewStartTimeMs: 1_200_000,
      viewEndTimeMs: 1_400_000,
    });
    expect({
      viewportLeftTimeNs: stubFrame.viewportLeftTimeNs(),
      pixelsPerNs: stubFrame.pixelsPerNs(),
    }).toEqual({
      viewportLeftTimeNs: 1_200_000_000_000n,
      pixelsPerNs: 6.4e-9,
    });
  });

  it('should expand indexPaneSize and stage width horizontally when rendered timeline names are wide while keeping minimum chart viewport width', async () => {
    const widePod = createFakeTimeline(
      6,
      [1, 2, 3, 6],
      'gke-test-cluster-e2-standard-8-pool-node-12345678-abcd',
    );
    filteredTimelinesSignal.set([
      rootTimeline,
      namespaceTimeline,
      podTimelineA,
      widePod,
    ]);

    const res = await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1200_000,
      viewEndTimeMs: 1400_000,
    });
    fixture.detectChanges();

    const indexPaneSize = stubFrame.indexPaneSize();
    expect(indexPaneSize).toBeGreaterThan(300);
    expect(res.width).toBe(indexPaneSize + 8 + 1280);
    expect(stubFrame.pixelsPerNs()).toBe(6.4e-9);
  });

  it('should wait for frame readiness and restore viewport signals in waitForStableFrame', async () => {
    await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1200_000,
      viewEndTimeMs: 1400_000,
    });
    fixture.detectChanges();

    stubFrame.readyToRender.set(false);
    stubFrame.viewportLeftTimeNs.set(999_000_000_000n);
    fixture.detectChanges();

    let rafCount = 0;
    spyOn(window, 'requestAnimationFrame').and.callFake(
      (cb: FrameRequestCallback): number => {
        rafCount++;
        if (rafCount >= 2) {
          stubFrame.readyToRender.set(true);
        }
        cb(performance.now());
        return rafCount;
      },
    );

    await component.waitForStableFrame();
    fixture.detectChanges();

    expect({
      viewportLeftTimeNs: stubFrame.viewportLeftTimeNs(),
      pixelsPerNs: stubFrame.pixelsPerNs(),
    }).toEqual({
      viewportLeftTimeNs: 1_200_000_000_000n,
      pixelsPerNs: 6.4e-9,
    });
    expect(stubFrame.syncViewportAndInvalidate.calls.allArgs()).toEqual([
      [1_200_000_000_000n, 6.4e-9],
    ]);
  });

  it('should throw when loading a different inspection fails on a warm page', async () => {
    await component.applyAndMeasure({
      inspectionId: 'insp-1',
    });

    mockLoader.loadInspectionDataFromBackend.and.callFake(async () => {
      // Store remains set to insp-1's data.
    });

    await expectAsync(
      component.applyAndMeasure({
        inspectionId: 'insp-2',
      }),
    ).toBeRejectedWithError(
      /Failed to load inspection data for inspectionId=insp-2/,
    );
  });

  // Reuses cached inspection data and reopens the backend workbench when switching back to a previously loaded inspection.
  it('should reuse cached inspection data without reloading from backend when switching inspections', async () => {
    await component.applyAndMeasure({ inspectionId: 'insp-1' });
    const cachedInsp1Data = inspectionDataSignal()!;
    await component.applyAndMeasure({ inspectionId: 'insp-2' });
    mockLoader.loadInspectionDataFromBackend.calls.reset();

    await component.applyAndMeasure({ inspectionId: 'insp-1' });

    expect(mockLoader.loadInspectionDataFromBackend).not.toHaveBeenCalled();
    expect(mockWorkbenchClient.openWorkbench).toHaveBeenCalledOnceWith(
      '0',
      'insp-1',
    );
    expect(setNewInspectionDataSpy).toHaveBeenCalledOnceWith(
      cachedInsp1Data,
      'insp-1',
    );
    expect(inspectionDataSignal()).toBe(cachedInsp1Data);
  });

  // Rejects and clears loadedInspectionId when reopening the backend workbench fails on a cache hit.
  it('should reject without updating the store when openWorkbench returns empty on a cache hit', async () => {
    await component.applyAndMeasure({ inspectionId: 'insp-1' });
    await component.applyAndMeasure({ inspectionId: 'insp-2' });
    mockWorkbenchClient.openWorkbench.and.resolveTo(undefined);

    await expectAsync(
      component.applyAndMeasure({ inspectionId: 'insp-1' }),
    ).toBeRejectedWithError(
      /Failed to open workbench session for inspectionId=insp-1/,
    );

    expect(setNewInspectionDataSpy).not.toHaveBeenCalled();
  });

  // Reopens the previous inspection's workbench after a failed cache-hit switch rather than trusting stale loadedInspectionId.
  it('should reopen the previous inspection workbench after a failed cache-hit switch', async () => {
    await component.applyAndMeasure({ inspectionId: 'insp-1' });
    await component.applyAndMeasure({ inspectionId: 'insp-2' });
    mockWorkbenchClient.openWorkbench.and.resolveTo(undefined);
    await expectAsync(
      component.applyAndMeasure({ inspectionId: 'insp-1' }),
    ).toBeRejected();
    mockWorkbenchClient.openWorkbench.calls.reset();
    mockWorkbenchClient.openWorkbench.and.resolveTo('wb-2');

    await component.applyAndMeasure({ inspectionId: 'insp-2' });

    expect(mockWorkbenchClient.openWorkbench).toHaveBeenCalledOnceWith(
      '0',
      'insp-2',
    );
  });

  // Evicts the least recently used inspection beyond capacity 4 while keeping recently accessed entries cached.
  it('should evict the least recently used inspection when cache capacity is exceeded', async () => {
    await component.applyAndMeasure({ inspectionId: 'insp-1' });
    await component.applyAndMeasure({ inspectionId: 'insp-2' });
    await component.applyAndMeasure({ inspectionId: 'insp-3' });
    await component.applyAndMeasure({ inspectionId: 'insp-4' });
    // Promotes insp-1 to MRU so insp-2 becomes the LRU entry.
    await component.applyAndMeasure({ inspectionId: 'insp-1' });
    await component.applyAndMeasure({ inspectionId: 'insp-5' });

    await component.applyAndMeasure({ inspectionId: 'insp-2' });

    expect(mockLoader.loadInspectionDataFromBackend.calls.allArgs()).toEqual([
      ['insp-1'],
      ['insp-2'],
      ['insp-3'],
      ['insp-4'],
      ['insp-5'],
      ['insp-2'],
    ]);
  });

  it('should wait for document.fonts.ready in CDP bridge functions before completing', async () => {
    let resolveFontsReady!: (value: FontFaceSet) => void;
    const fontsReadyPromise = new Promise<FontFaceSet>((resolve) => {
      resolveFontsReady = resolve;
    });
    const fontsReadySpy = spyOnProperty(
      document.fonts,
      'ready',
      'get',
    ).and.returnValue(fontsReadyPromise);

    const bridge = window.__khiCDPBridge?.timelineRenderer;
    expect(bridge).toBeDefined();

    let applyCompleted = false;
    const bridgeApplyPromise = bridge!
      .applyAndMeasure({
        inspectionId: 'insp-1',
      })
      .then(() => {
        applyCompleted = true;
      });

    await Promise.resolve();
    expect(applyCompleted).toBeFalse();

    resolveFontsReady(document.fonts);
    await bridgeApplyPromise;
    expect(applyCompleted).toBeTrue();

    let resolveFrameFontsReady!: (value: FontFaceSet) => void;
    const frameFontsReadyPromise = new Promise<FontFaceSet>((resolve) => {
      resolveFrameFontsReady = resolve;
    });
    fontsReadySpy.and.returnValue(frameFontsReadyPromise);

    let frameCompleted = false;
    const bridgeFramePromise = bridge!.waitForStableFrame().then(() => {
      frameCompleted = true;
    });

    await Promise.resolve();
    expect(frameCompleted).toBeFalse();

    resolveFrameFontsReady(document.fonts);
    await bridgeFramePromise;
    expect(frameCompleted).toBeTrue();
  });

  it('should not wait for document.fonts.ready when applyAndMeasure is called directly', async () => {
    const neverResolvingFonts = new Promise<FontFaceSet>(() => undefined);
    spyOnProperty(document.fonts, 'ready', 'get').and.returnValue(
      neverResolvingFonts,
    );

    const result = await component.applyAndMeasure({
      inspectionId: 'insp-1',
    });

    expect(result.renderedCount).toBe(5);
  });

  // Allocates overlay role highlight labels to the left gutter while keeping indexPaneSize at 300px and expanding the chart viewport for wide deck cards.
  it('should expand left gutter and chart viewport width for overlay role highlights and evidence deck cards', async () => {
    const res = await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1_200_000,
      viewEndTimeMs: 1_400_000,
      overlay: {
        rowHighlights: [
          {
            id: 'rh-trigger',
            roleLabel: 'TRIGGER · Control Plane Policy Update',
            timelineIds: [3],
            paletteId: 'default',
          },
        ],
        excerpts: [
          {
            id: 'ex-1',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_250_000,
            timeLabel: '00:20:50',
            timelineId: 3,
            resourcePath: 'pod/default/test-pod-a',
            title: 'Patch',
            subtitle: '',
            lines: [
              { kind: TimelineExcerptLineKind.ADDED, text: 'a'.repeat(90) },
            ],
          },
          {
            id: 'ex-2',
            kind: TimelineExcerptKind.LOG,
            badge: 'E2',
            paletteId: 'default',
            timeMs: 1_260_000,
            timeLabel: '00:21:00',
            timelineId: 3,
            resourcePath: 'pod/default/test-pod-a',
            title: 'Log',
            subtitle: '',
            lines: [{ kind: TimelineExcerptLineKind.CONTEXT, text: 'ok' }],
          },
          {
            id: 'ex-3',
            kind: TimelineExcerptKind.LOG,
            badge: 'E3',
            paletteId: 'default',
            timeMs: 1_270_000,
            timeLabel: '00:21:10',
            timelineId: 3,
            resourcePath: 'pod/default/test-pod-a',
            title: 'Log',
            subtitle: '',
            lines: [{ kind: TimelineExcerptLineKind.CONTEXT, text: 'ok' }],
          },
        ],
      },
    });
    fixture.detectChanges();

    const indexPaneSize = stubFrame.indexPaneSize();
    const layoutComp = fixture.debugElement.query(
      By.directive(TimelineRenderLayoutComponent),
    ).componentInstance as TimelineRenderLayoutComponent;
    const leftGutterWidthPx = layoutComp.scene().leftGutterWidthPx;
    const chartViewportWidthPx =
      res.width - leftGutterWidthPx - indexPaneSize - 8;
    expect(indexPaneSize).toBe(300);
    expect(leftGutterWidthPx).toBe(164);
    expect(chartViewportWidthPx).toBeGreaterThan(1280);
    expect(stubFrame.pixelsPerNs()).toBeCloseTo(
      chartViewportWidthPx / 200_000_000_000,
      15,
    );
  });

  it('should preserve overlay autoIncludeTimelineIds and ancestors when maxNodes truncates matched timelines', async () => {
    const res = await component.applyAndMeasure({
      inspectionId: 'insp-1',
      maxNodes: 2,
      overlay: {
        autoIncludeTimelineIds: [4],
      },
    });
    fixture.detectChanges();

    expect(stubFrame.timelines().map((t) => t.id)).toEqual([1, 2, 3, 4]);
    expect(res.renderedCount).toBe(4);
    expect(res.hasMore).toBe(true);
  });

  it('should compute composite height including top marker band and bottom deck cards', async () => {
    const res = await component.applyAndMeasure({
      inspectionId: 'insp-1',
      overlay: {
        markers: [
          {
            id: 'm-1',
            badge: '1',
            label: 'Test Marker',
            style: TimelineMarkerStyle.PIN,
            paletteId: 'default',
            timeMs: 1_200_000,
            timeLabel: '00:20:00',
            timelineId: 3,
          },
        ],
        excerpts: [
          {
            id: 'ex-1',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_250_000,
            timeLabel: '00:20:50',
            timelineId: 3,
            resourcePath: 'pod/default/test-pod-a',
            title: 'Patch',
            subtitle: '',
            lines: [{ kind: TimelineExcerptLineKind.ADDED, text: 'diff' }],
          },
        ],
      },
    });
    fixture.detectChanges();

    expect(res.height).toBeGreaterThan(310);
  });

  // Loads the scene document from the backend and enables interactive session jump and full-session actions when sceneId is present in route queryParams.
  it('should load scene from backend and enable interactive mode when sceneId is in route queryParams', async () => {
    const queryParamsMap = new Map<string, string>([
      ['sceneId', 'scn_test123'],
    ]);
    TestBed.resetTestingModule();
    await TestBed.configureTestingModule({
      imports: [McpTimelineRenderSmartComponent],
      providers: [
        provideHttpClient(withXhr()),
        provideHttpClientTesting(),
        {
          provide: ActivatedRoute,
          useValue: {
            snapshot: {
              queryParamMap: {
                get: (key: string) => queryParamsMap.get(key) ?? null,
              },
            },
          },
        },
        {
          provide: InspectionDataStore,
          useValue: {
            inspectionData: inspectionDataSignal,
            timelineView: timelineViewSignal,
            setNewInspectionData: setNewInspectionDataSpy,
          },
        },
        { provide: WorkbenchClientService, useValue: mockWorkbenchClient },
        {
          provide: StyleOverrideService,
          useValue: {
            severities: [],
            timelineTypes: [mockTimelineType],
            getTimelineType: () => mockTimelineType,
          },
        },
        {
          provide: TIMELINE_TEXT_WIDTH_MEASURER,
          useValue: (text: string) => text.length * 7,
        },
        {
          provide: TIMELINE_SESSION_URL_OPENER,
          useValue: sessionUrlOpenerSpy,
        },
      ],
    })
      .overrideComponent(McpTimelineRenderSmartComponent, {
        set: {
          imports: [TimelineRenderLayoutComponent],
          providers: [
            { provide: InspectionDataLoaderService, useValue: mockLoader },
          ],
        },
      })
      .overrideComponent(TimelineRenderLayoutComponent, {
        set: {
          imports: [
            StubTimelineFrameComponent,
            TimelineSceneOverlayComponent,
            TimelineSceneLegendComponent,
            TimelineEvidenceDeckComponent,
          ],
        },
      })
      .compileComponents();

    const localFixture = TestBed.createComponent(
      McpTimelineRenderSmartComponent,
    );
    const localHttpMock = TestBed.inject(HttpTestingController);
    localFixture.detectChanges();

    const req = localHttpMock.expectOne('/api/v1/mcp-scenes/scn_test123');
    expect(req.request.method).toBe('GET');
    req.flush({
      sceneId: 'scn_test123',
      inspectionId: 'insp-1',
      timelineQuery: 'name == "node-3"',
    });

    await localFixture.whenStable();
    localFixture.detectChanges();

    expect(localFixture.componentInstance['interactiveMode']()).toBe(true);
    expect(localFixture.componentInstance['activeSceneId']()).toBe(
      'scn_test123',
    );
    expect(localFixture.componentInstance['errorMessage']()).toBe('');

    localFixture.componentInstance['onJumpToSession']({
      timelineId: 3,
      logId: 19,
    });
    expect(sessionUrlOpenerSpy).toHaveBeenCalledWith(
      '/session/0?inspectionId=insp-1&timelineId=3&logId=19',
    );

    localFixture.componentInstance['onOpenFullSession']();
    expect(sessionUrlOpenerSpy).toHaveBeenCalledWith(
      '/session/0?inspectionId=insp-1&timelineQuery=name+%3D%3D+%22node-3%22&excludeNoLogs=false',
    );
  });

  // Verifies interactive scene fetching and full-session jump URLs prepend the reverse-proxy base path from the server-base-path meta tag.
  it('should prepend server-base-path to scene API and session jump URLs when served under a reverse proxy', async () => {
    const queryParamsMap = new Map<string, string>([
      ['sceneId', 'scn_proxied'],
    ]);
    const originalMetaTag = document.getElementById('server-base-path');
    const originalContent = originalMetaTag?.getAttribute('content') ?? null;
    const metaTag = originalMetaTag ?? document.createElement('meta');
    if (!originalMetaTag) {
      metaTag.id = 'server-base-path';
      document.head.appendChild(metaTag);
    }
    metaTag.setAttribute('content', '/proxy/test123/');

    try {
      TestBed.resetTestingModule();
      await TestBed.configureTestingModule({
        imports: [McpTimelineRenderSmartComponent],
        providers: [
          provideHttpClient(withXhr()),
          provideHttpClientTesting(),
          {
            provide: ActivatedRoute,
            useValue: {
              snapshot: {
                queryParamMap: {
                  get: (key: string) => queryParamsMap.get(key) ?? null,
                },
              },
            },
          },
          {
            provide: InspectionDataStore,
            useValue: {
              inspectionData: inspectionDataSignal,
              timelineView: timelineViewSignal,
              setNewInspectionData: setNewInspectionDataSpy,
            },
          },
          { provide: WorkbenchClientService, useValue: mockWorkbenchClient },
          {
            provide: StyleOverrideService,
            useValue: {
              severities: [],
              timelineTypes: [mockTimelineType],
              getTimelineType: () => mockTimelineType,
            },
          },
          {
            provide: TIMELINE_TEXT_WIDTH_MEASURER,
            useValue: (text: string) => text.length * 7,
          },
          {
            provide: TIMELINE_SESSION_URL_OPENER,
            useValue: sessionUrlOpenerSpy,
          },
        ],
      })
        .overrideComponent(McpTimelineRenderSmartComponent, {
          set: {
            imports: [TimelineRenderLayoutComponent],
            providers: [
              { provide: InspectionDataLoaderService, useValue: mockLoader },
            ],
          },
        })
        .overrideComponent(TimelineRenderLayoutComponent, {
          set: {
            imports: [
              StubTimelineFrameComponent,
              TimelineSceneOverlayComponent,
              TimelineSceneLegendComponent,
              TimelineEvidenceDeckComponent,
            ],
          },
        })
        .compileComponents();

      const localFixture = TestBed.createComponent(
        McpTimelineRenderSmartComponent,
      );
      const localHttpMock = TestBed.inject(HttpTestingController);
      localFixture.detectChanges();

      const req = localHttpMock.expectOne(
        '/proxy/test123/api/v1/mcp-scenes/scn_proxied',
      );
      expect(req.request.method).toBe('GET');
      req.flush({
        sceneId: 'scn_proxied',
        inspectionId: 'insp-1',
        timelineQuery: 'name == "node-3"',
      });

      await localFixture.whenStable();
      localFixture.detectChanges();
      localHttpMock.verify();

      localFixture.componentInstance['onJumpToSession']({
        timelineId: 3,
        logId: 19,
      });
      expect(sessionUrlOpenerSpy).toHaveBeenCalledWith(
        '/proxy/test123/session/0?inspectionId=insp-1&timelineId=3&logId=19',
      );

      localFixture.componentInstance['onOpenFullSession']();
      expect(sessionUrlOpenerSpy).toHaveBeenCalledWith(
        '/proxy/test123/session/0?inspectionId=insp-1&timelineQuery=name+%3D%3D+%22node-3%22&excludeNoLogs=false',
      );
    } finally {
      if (originalMetaTag) {
        if (originalContent !== null) {
          originalMetaTag.setAttribute('content', originalContent);
        } else {
          originalMetaTag.removeAttribute('content');
        }
      } else {
        metaTag.remove();
      }
    }
  });

  it('should display expired scene message when loading scene returns HTTP 410', async () => {
    const queryParamsMap = new Map<string, string>([
      ['sceneId', 'scn_expired'],
    ]);
    TestBed.resetTestingModule();
    await TestBed.configureTestingModule({
      imports: [McpTimelineRenderSmartComponent],
      providers: [
        provideHttpClient(withXhr()),
        provideHttpClientTesting(),
        {
          provide: ActivatedRoute,
          useValue: {
            snapshot: {
              queryParamMap: {
                get: (key: string) => queryParamsMap.get(key) ?? null,
              },
            },
          },
        },
        {
          provide: InspectionDataStore,
          useValue: {
            inspectionData: inspectionDataSignal,
            timelineView: timelineViewSignal,
            setNewInspectionData: setNewInspectionDataSpy,
          },
        },
        { provide: WorkbenchClientService, useValue: mockWorkbenchClient },
        {
          provide: StyleOverrideService,
          useValue: {
            severities: [],
            timelineTypes: [mockTimelineType],
            getTimelineType: () => mockTimelineType,
          },
        },
        {
          provide: TIMELINE_TEXT_WIDTH_MEASURER,
          useValue: (text: string) => text.length * 7,
        },
        {
          provide: TIMELINE_SESSION_URL_OPENER,
          useValue: sessionUrlOpenerSpy,
        },
      ],
    })
      .overrideComponent(McpTimelineRenderSmartComponent, {
        set: {
          imports: [TimelineRenderLayoutComponent],
          providers: [
            { provide: InspectionDataLoaderService, useValue: mockLoader },
          ],
        },
      })
      .overrideComponent(TimelineRenderLayoutComponent, {
        set: {
          imports: [
            StubTimelineFrameComponent,
            TimelineSceneOverlayComponent,
            TimelineSceneLegendComponent,
            TimelineEvidenceDeckComponent,
          ],
        },
      })
      .compileComponents();

    const localFixture = TestBed.createComponent(
      McpTimelineRenderSmartComponent,
    );
    const localHttpMock = TestBed.inject(HttpTestingController);
    localFixture.detectChanges();

    const req = localHttpMock.expectOne('/api/v1/mcp-scenes/scn_expired');
    req.flush('Expired', { status: 410, statusText: 'Gone' });

    await localFixture.whenStable();
    localFixture.detectChanges();

    expect(localFixture.componentInstance['errorMessage']()).toContain(
      'Scene scn_expired has expired',
    );
  });

  it('should display not found scene message when loading scene returns HTTP 404', async () => {
    const queryParamsMap = new Map<string, string>([
      ['sceneId', 'scn_not_found'],
    ]);
    TestBed.resetTestingModule();
    await TestBed.configureTestingModule({
      imports: [McpTimelineRenderSmartComponent],
      providers: [
        provideHttpClient(withXhr()),
        provideHttpClientTesting(),
        {
          provide: ActivatedRoute,
          useValue: {
            snapshot: {
              queryParamMap: {
                get: (key: string) => queryParamsMap.get(key) ?? null,
              },
            },
          },
        },
        {
          provide: InspectionDataStore,
          useValue: {
            inspectionData: inspectionDataSignal,
            timelineView: timelineViewSignal,
            setNewInspectionData: setNewInspectionDataSpy,
          },
        },
        { provide: WorkbenchClientService, useValue: mockWorkbenchClient },
        {
          provide: StyleOverrideService,
          useValue: {
            severities: [],
            timelineTypes: [mockTimelineType],
            getTimelineType: () => mockTimelineType,
          },
        },
        {
          provide: TIMELINE_TEXT_WIDTH_MEASURER,
          useValue: (text: string) => text.length * 7,
        },
        {
          provide: TIMELINE_SESSION_URL_OPENER,
          useValue: sessionUrlOpenerSpy,
        },
      ],
    })
      .overrideComponent(McpTimelineRenderSmartComponent, {
        set: {
          imports: [TimelineRenderLayoutComponent],
          providers: [
            { provide: InspectionDataLoaderService, useValue: mockLoader },
          ],
        },
      })
      .overrideComponent(TimelineRenderLayoutComponent, {
        set: {
          imports: [
            StubTimelineFrameComponent,
            TimelineSceneOverlayComponent,
            TimelineSceneLegendComponent,
            TimelineEvidenceDeckComponent,
          ],
        },
      })
      .compileComponents();

    const localFixture = TestBed.createComponent(
      McpTimelineRenderSmartComponent,
    );
    const localHttpMock = TestBed.inject(HttpTestingController);
    localFixture.detectChanges();

    const req = localHttpMock.expectOne('/api/v1/mcp-scenes/scn_not_found');
    req.flush('Not Found', { status: 404, statusText: 'Not Found' });

    await localFixture.whenStable();
    localFixture.detectChanges();

    expect(localFixture.componentInstance['errorMessage']()).toContain(
      'Scene scn_not_found was not found',
    );
  });

  it('should automatically display single-column or two-column right-side legend and expand composite height on short 1-row timelines', async () => {
    const containerType: TimelineType = {
      ...mockTimelineType,
      id: 2,
      label: 'container',
    };
    const statusType: TimelineType = {
      ...mockTimelineType,
      id: 3,
      label: 'status',
    };
    const readyState: RevisionState = {
      id: 10,
      label: 'Resource may be ready',
      description: 'Ready',
      icon: 'check',
      style: RevisionStateStyle.NORMAL,
      backgroundColor: { r: 0.2, g: 0.7, b: 0.3, a: 1 },
    };
    const deletedState: RevisionState = {
      ...readyState,
      id: 11,
      label: 'Resource is deleted',
      style: RevisionStateStyle.DELETED,
    };
    const auditLogType: LogType = {
      id: 20,
      label: 'k8s_audit',
      description: 'Audit log',
      backgroundColor: { r: 0.1, g: 0.5, b: 0.85, a: 1 },
      foregroundColor: { r: 1, g: 1, b: 1, a: 1 },
    };
    const errorSeverity: Severity = {
      id: 30,
      label: 'ERROR',
      shortLabel: 'E',
      order: 30,
      backgroundColor: { r: 0.85, g: 0.15, b: 0.15, a: 1 },
      foregroundColor: { r: 1, g: 1, b: 1, a: 1 },
    };

    // Single short 1-row timeline with multiple revision states and events:
    // timelineFrameHeightPx is 60 + 50 = 110, while the rendered single-column legend is taller (> 110px).
    const singleRowTimeline = createFakeTimeline(
      101,
      [101],
      'api-pod-0',
      mockTimelineType,
      [
        {
          startTimeNs: 1_100_000_000_000n,
          endTimeNs: 1_500_000_000_000n,
          state: readyState,
        },
        {
          startTimeNs: 1_500_000_000_000n,
          endTimeNs: 1_900_000_000_000n,
          state: deletedState,
        },
      ],
      [
        {
          timestampNs: 1_300_000_000_000n,
          logType: auditLogType,
          severity: errorSeverity,
        },
      ],
    );
    filteredTimelinesSignal.set([singleRowTimeline]);

    const shortResult = await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1_200_000,
      viewEndTimeMs: 1_400_000,
    });
    fixture.detectChanges();

    expect(shortResult.width).toBe(1588 + LEGEND_SINGLE_COL_WIDTH_PX);
    expect(shortResult.height).toBeGreaterThan(110);
    // Chart viewport stays 1280px, so pixelsPerNs over 200s (2e11 ns) remains 6.4e-9.
    expect(stubFrame.pixelsPerNs()).toBe(6.4e-9);
    expect(fixture.debugElement.query(By.css('.legend-host'))).not.toBeNull();

    // Three active TimelineTypes -> switches to balanced TWO_COLUMN (464px).
    filteredTimelinesSignal.set([
      singleRowTimeline,
      createFakeTimeline(102, [102], 'app', containerType, [
        {
          startTimeNs: 1_100_000_000_000n,
          endTimeNs: 1_600_000_000_000n,
          state: readyState,
        },
      ]),
      createFakeTimeline(103, [103], 'Ready', statusType, [
        {
          startTimeNs: 1_100_000_000_000n,
          endTimeNs: 1_600_000_000_000n,
          state: readyState,
        },
      ]),
    ]);

    const twoColResult = await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1_200_000,
      viewEndTimeMs: 1_400_000,
    });
    fixture.detectChanges();

    expect(twoColResult.width).toBe(1588 + LEGEND_TWO_COL_WIDTH_PX);
    expect(
      fixture.debugElement.query(By.css('.legend-cards-body.cols-2')),
    ).not.toBeNull();
  });

  // Verifies measured DOM legend height expands stage height, resets on subsequent empty renders, and recalculates legend viewport when panned or zoomed interactively.
  it('should apply and clear measured DOM legend height and recompute observed legend range after interactive pan or zoom', async () => {
    const earlyState: RevisionState = {
      id: 10,
      label: 'Early phase',
      description: 'Early',
      icon: 'check',
      style: RevisionStateStyle.NORMAL,
      backgroundColor: { r: 0.2, g: 0.7, b: 0.3, a: 1 },
    };
    const lateState: RevisionState = {
      id: 11,
      label: 'Late phase',
      description: 'Late',
      icon: 'delete',
      style: RevisionStateStyle.DELETED,
      backgroundColor: { r: 0.8, g: 0.2, b: 0.2, a: 1 },
    };
    const wideTimeline = createFakeTimeline(
      201,
      [201],
      'api-pod-pan-zoom',
      mockTimelineType,
      [
        {
          startTimeNs: 1_050_000_000_000n,
          endTimeNs: 1_200_000_000_000n,
          state: earlyState,
        },
        {
          startTimeNs: 1_600_000_000_000n,
          endTimeNs: 1_800_000_000_000n,
          state: lateState,
        },
      ],
    );
    filteredTimelinesSignal.set([wideTimeline]);

    const layoutComp = fixture.debugElement.query(
      By.directive(TimelineRenderLayoutComponent),
    ).componentInstance as TimelineRenderLayoutComponent;
    const measureSpy = spyOn(
      layoutComp,
      'measureLegendHeightPx',
    ).and.returnValue(420);

    const measuredRes = await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1_000_000,
      viewEndTimeMs: 1_150_000,
      overlay: {
        excerpts: [
          {
            id: 'e1',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_050_000,
            timeLabel: '00:17:30',
            timelineId: 201,
            resourcePath: 'pod/api-pod-pan-zoom',
            title: 'Diff',
            subtitle: '1 line',
            lines: [
              { kind: TimelineExcerptLineKind.CONTEXT, text: 'x'.repeat(80) },
            ],
          },
          {
            id: 'e2',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E2',
            paletteId: 'default',
            timeMs: 1_060_000,
            timeLabel: '00:17:40',
            timelineId: 201,
            resourcePath: 'pod/api-pod-pan-zoom',
            title: 'Diff 2',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.CONTEXT, text: 'short' }],
          },
          {
            id: 'e3',
            kind: TimelineExcerptKind.LOG,
            badge: 'E3',
            paletteId: 'default',
            timeMs: 1_070_000,
            timeLabel: '00:17:50',
            timelineId: 201,
            resourcePath: 'pod/api-pod-pan-zoom',
            title: 'Log',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.CONTEXT, text: 'short' }],
          },
        ],
      },
    });
    fixture.detectChanges();

    // Measured DOM legend height (420px) overrides the shorter analytical estimate and expands stage height (excluding bottom deck height).
    expect(component['sceneViewModel']().stageHeightPx).toBe(420);
    expect(measuredRes.height).toBeGreaterThanOrEqual(420);
    expect(
      component['legendViewModel']().cards[0].revisions.map((r) => r.label),
    ).toEqual(['Early phase']);

    // Panning viewportLeftTimeNs into [1_550s, 1_700s] invalidates the snapshot: legend observes only Late phase and stageHeightPx drops the stale 420px DOM measurement.
    component['viewportLeftTimeNs'].set(1_550_000_000_000n);
    fixture.detectChanges();
    expect(
      component['legendViewModel']().cards[0].revisions.map((r) => r.label),
    ).toEqual(['Late phase']);
    expect(component['sceneViewModel']().stageHeightPx).toBeLessThan(420);

    // Zooming out via pixelsPerNs from viewportLeftTimeNs=1_000s uses snapshot.chartViewportWidthPx (1470px > 1280px): 1470px spans 620s reaching Late phase at 1600s, whereas 1280px would only reach 1540s.
    component['viewportLeftTimeNs'].set(1_000_000_000_000n);
    component['pixelsPerNs'].set(1470 / 620_000_000_000);
    fixture.detectChanges();
    expect(
      component['legendViewModel']().cards[0].revisions.map((r) => r.label),
    ).toEqual(['Early phase', 'Late phase']);
    expect(component['sceneViewModel']().stageHeightPx).toBeLessThan(420);

    // Non-positive pixelsPerNs falls back to 1e-8 scale (1470 / 1e-8 = 147s span from 1_000s) covering Early phase at 1_050s without NaN/Infinity.
    component['pixelsPerNs'].set(0);
    fixture.detectChanges();
    expect(
      component['legendViewModel']().cards[0].revisions.map((r) => r.label),
    ).toEqual(['Early phase']);

    // Subsequent applyAndMeasure with 0px DOM legend height clears the prior 420px measurement even when a visible legend remains.
    measureSpy.and.returnValue(0);
    const clearedRes = await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1_000_000,
      viewEndTimeMs: 1_150_000,
    });
    expect(clearedRes.height).toBe(146);
    expect(component['sceneViewModel']().stageHeightPx).toBe(146);
  });

  // Verifies visible timeline events are forwarded to sceneViewModel so offset excerpt flags dodge crowded neighboring-row log diamonds.
  it('should forward visible timeline event timestamps to sceneViewModel for log-aware excerpt flag placement', async () => {
    const compactType: TimelineType = {
      ...mockTimelineType,
      id: 301,
      height: 1,
    };
    const eventLogType: LogType = {
      id: 1,
      label: 'k8s_event',
      description: 'Kubernetes event',
      backgroundColor: { r: 0.2, g: 0.6, b: 0.3, a: 1 },
      foregroundColor: { r: 1, g: 1, b: 1, a: 1 },
    };
    const errorSeverity: Severity = {
      id: 2,
      label: 'ERROR',
      shortLabel: 'ERR',
      order: 2,
      backgroundColor: { r: 0.9, g: 0.2, b: 0.2, a: 1 },
      foregroundColor: { r: 1, g: 1, b: 1, a: 1 },
    };
    const upperRow = createFakeTimeline(
      301,
      [301],
      'row-upper',
      compactType,
      [],
      [
        {
          timestampNs: 1_050_000_000_000n,
          logType: eventLogType,
          severity: errorSeverity,
        },
        {
          timestampNs: 1_051_500_000_000n,
          logType: eventLogType,
          severity: errorSeverity,
        },
        {
          timestampNs: 1_052_500_000_000n,
          logType: eventLogType,
          severity: errorSeverity,
        },
        {
          timestampNs: 1_053_500_000_000n,
          logType: eventLogType,
          severity: errorSeverity,
        },
        {
          timestampNs: 1_054_500_000_000n,
          logType: eventLogType,
          severity: errorSeverity,
        },
      ],
    );
    const targetRow = createFakeTimeline(
      302,
      [301, 302],
      'row-target',
      compactType,
      [],
      [
        {
          timestampNs: 1_050_000_000_000n,
          logType: eventLogType,
          severity: errorSeverity,
        },
      ],
    );
    const lowerRow = createFakeTimeline(
      303,
      [301, 303],
      'row-lower',
      compactType,
    );
    filteredTimelinesSignal.set([upperRow, targetRow, lowerRow]);

    await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1_000_000,
      viewEndTimeMs: 1_128_000,
      overlay: {
        excerpts: [
          {
            id: 'ex-smart',
            kind: TimelineExcerptKind.LOG,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_050_000,
            timeLabel: '00:17:30',
            timelineId: 302,
            resourcePath: 'pod/row-target',
            title: 'Event',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'Err' }],
          },
        ],
      },
    });
    fixture.detectChanges();

    const scene = component['sceneViewModel']();
    const pin = scene.excerptPins[0];
    expect(pin.isDisplaced).toBeTrue();
    // Verifies pixelsPerMs (= pixelsPerNs * 1e6) projects the 50s offset into the chart interior rather than collapsing onto chartLeftPx.
    expect(pin.anchorX).toBeCloseTo(
      scene.chartLeftPx + (50_000 / 128_000) * scene.chartViewportWidthPx,
      0,
    );
    // Upper (N) and upper-right (NE) overlap the five upper-row diamonds; the flag must move out of those slots.
    const stayedInCrowdedUpperOrNE =
      pin.pinX >= pin.anchorX - 5 &&
      pin.pinX - pin.anchorX < 50 &&
      pin.pinY < pin.anchorY;
    expect(stayedInCrowdedUpperOrNE).toBeFalse();
  });

  // Forwards exclusion query, excludeNoLogs=false, filter time range, and explicit viewport bounds when opening the full KHI session.
  it('should forward all active filter and viewport parameters in onOpenFullSession', async () => {
    await component.applyAndMeasure({
      inspectionId: 'insp-full',
      timelineQuery: 'match("Pod")',
      timelineExclusionQuery: 'match("Node")',
      logQuery: 'severity >= ERROR',
      excludeNoLogs: false,
      filterStartTimeNs: '1700000100123456789',
      filterEndTimeNs: '1700000700000000000',
      viewStartTimeMs: 1_700_000_200_000,
      viewEndTimeMs: 1_700_000_500_000,
    });
    fixture.detectChanges();

    component['onOpenFullSession']();

    expect(sessionUrlOpenerSpy).toHaveBeenCalledTimes(1);
    const openedUrl = sessionUrlOpenerSpy.calls.mostRecent().args[0];
    const [path, query] = openedUrl.split('?');
    expect(path).toBe('/session/0');
    const params = new URLSearchParams(query);
    expect(params.get('inspectionId')).toBe('insp-full');
    expect(params.get('timelineQuery')).toBe('match("Pod")');
    expect(params.get('timelineExclusionQuery')).toBe('match("Node")');
    expect(params.get('logQuery')).toBe('severity >= ERROR');
    expect(params.get('excludeNoLogs')).toBe('false');
    expect(params.get('filterStartTime')).toBe(
      '2023-11-14T22:15:00.123456789Z',
    );
    expect(params.get('filterEndTime')).toBe('2023-11-14T22:25:00Z');
    expect(params.get('viewStartTime')).toBe('2023-11-14T22:16:40Z');
    expect(params.get('viewEndTime')).toBe('2023-11-14T22:21:40Z');
  });

  // Emits only inspectionId in onOpenFullSession when excludeNoLogs is true and the viewport spans the full archive.
  it('should omit optional query parameters in onOpenFullSession when excludeNoLogs is true and unzoomed', async () => {
    await component.applyAndMeasure({
      inspectionId: 'insp-minimal',
      excludeNoLogs: true,
    });
    fixture.detectChanges();

    component['onOpenFullSession']();

    expect(sessionUrlOpenerSpy).toHaveBeenCalledOnceWith(
      '/session/0?inspectionId=insp-minimal',
    );
  });

  // Forwards excludeNoLogs=false in onOpenFullSession when an MCP scene uses its default excludeNoLogs=false behavior.
  it('should forward excludeNoLogs=false in onOpenFullSession when omitted from scene params', async () => {
    await component.applyAndMeasure({
      inspectionId: 'insp-default-scene',
    });
    fixture.detectChanges();

    component['onOpenFullSession']();

    expect(sessionUrlOpenerSpy).toHaveBeenCalledOnceWith(
      '/session/0?inspectionId=insp-default-scene&excludeNoLogs=false',
    );
  });

  // Forwards the live viewport range in onOpenFullSession after interactive pan and zoom crops the start of the archive.
  it('should forward live interactive pan and zoom viewport changes in onOpenFullSession', async () => {
    await component.applyAndMeasure({
      inspectionId: 'insp-interactive-zoom',
      excludeNoLogs: true,
    });
    fixture.detectChanges();

    const chartWidthPx = component['appliedViewport']()!.chartViewportWidthPx;
    component['viewportLeftTimeNs'].set(1_200_000_000_000n);
    component['pixelsPerNs'].set(chartWidthPx / 800_000_000_000);
    fixture.detectChanges();

    component['onOpenFullSession']();

    expect(sessionUrlOpenerSpy).toHaveBeenCalledTimes(1);
    const openedUrl = sessionUrlOpenerSpy.calls.mostRecent().args[0];
    const [path, query] = openedUrl.split('?');
    expect(path).toBe('/session/0');
    const params = new URLSearchParams(query);
    expect(params.get('inspectionId')).toBe('insp-interactive-zoom');
    expect(params.get('viewStartTime')).toBe('1970-01-01T00:20:00Z');
    expect(params.get('viewEndTime')).toBe('1970-01-01T00:33:20Z');
  });

  // Forwards viewport query parameters in onOpenFullSession when only the end of the archive is cropped.
  it('should forward viewport query parameters in onOpenFullSession when only viewEndTime is narrower than archive', async () => {
    await component.applyAndMeasure({
      inspectionId: 'insp-end-cropped',
      excludeNoLogs: true,
      viewStartTimeMs: 1_000_000,
      viewEndTimeMs: 1_500_000,
    });
    fixture.detectChanges();

    component['onOpenFullSession']();

    expect(sessionUrlOpenerSpy).toHaveBeenCalledTimes(1);
    const openedUrl = sessionUrlOpenerSpy.calls.mostRecent().args[0];
    const [path, query] = openedUrl.split('?');
    expect(path).toBe('/session/0');
    const params = new URLSearchParams(query);
    expect(params.get('inspectionId')).toBe('insp-end-cropped');
    expect(params.get('viewStartTime')).toBe('1970-01-01T00:16:40Z');
    expect(params.get('viewEndTime')).toBe('1970-01-01T00:25:00Z');
  });

  // Omits viewStartTime and viewEndTime in onOpenFullSession when the viewport range is zero-width.
  it('should omit viewport query parameters in onOpenFullSession when viewport duration is zero', async () => {
    await component.applyAndMeasure({
      inspectionId: 'insp-zero-viewport',
      excludeNoLogs: true,
      viewStartTimeMs: 1_500_000,
      viewEndTimeMs: 1_500_000,
    });
    fixture.detectChanges();

    component['onOpenFullSession']();

    expect(sessionUrlOpenerSpy).toHaveBeenCalledOnceWith(
      '/session/0?inspectionId=insp-zero-viewport',
    );
  });

  // Omits viewStartTime and viewEndTime in onOpenFullSession when zoomed out to the full archive duration even if offset into overscroll.
  it('should omit viewport query parameters in onOpenFullSession when full archive span is offset into overscroll', async () => {
    await component.applyAndMeasure({
      inspectionId: 'insp-full-offset',
      excludeNoLogs: true,
    });
    fixture.detectChanges();

    const chartWidthPx = component['appliedViewport']()!.chartViewportWidthPx;
    component['viewportLeftTimeNs'].set(1_050_000_000_000n);
    component['pixelsPerNs'].set(chartWidthPx / 1_000_000_000_000);
    fixture.detectChanges();

    component['onOpenFullSession']();

    expect(sessionUrlOpenerSpy).toHaveBeenCalledOnceWith(
      '/session/0?inspectionId=insp-full-offset',
    );
  });

  // Displays the legend filter match key with the active query when applyAndMeasure receives a non-empty logQuery.
  it('should render legend filter match key when logQuery is set', async () => {
    const readyState: RevisionState = {
      id: 10,
      label: 'Resource may be ready',
      description: 'Ready',
      icon: 'check',
      style: RevisionStateStyle.NORMAL,
      backgroundColor: { r: 0.2, g: 0.7, b: 0.3, a: 1 },
    };
    const filteredRow = createFakeTimeline(
      401,
      [401],
      'checkout-api',
      mockTimelineType,
      [
        {
          startTimeNs: 1_100_000_000_000n,
          endTimeNs: 1_500_000_000_000n,
          state: readyState,
        },
      ],
    );
    filteredTimelinesSignal.set([filteredRow]);

    await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1_200_000,
      viewEndTimeMs: 1_400_000,
      logQuery: 'severity >= WARNING',
    });
    fixture.detectChanges();

    expect(
      fixture.debugElement.query(By.css('.filter-key-query')).nativeElement
        .textContent,
    ).toContain('severity >= WARNING');
  });

  // Removes the legend filter match key when a subsequent applyAndMeasure call omits logQuery.
  it('should clear legend filter match key when a subsequent render omits logQuery', async () => {
    const readyState: RevisionState = {
      id: 10,
      label: 'Resource may be ready',
      description: 'Ready',
      icon: 'check',
      style: RevisionStateStyle.NORMAL,
      backgroundColor: { r: 0.2, g: 0.7, b: 0.3, a: 1 },
    };
    const filteredRow = createFakeTimeline(
      401,
      [401],
      'checkout-api',
      mockTimelineType,
      [
        {
          startTimeNs: 1_100_000_000_000n,
          endTimeNs: 1_500_000_000_000n,
          state: readyState,
        },
      ],
    );
    filteredTimelinesSignal.set([filteredRow]);
    await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1_200_000,
      viewEndTimeMs: 1_400_000,
      logQuery: 'severity >= WARNING',
    });
    fixture.detectChanges();

    await component.applyAndMeasure({
      inspectionId: 'insp-1',
      viewStartTimeMs: 1_200_000,
      viewEndTimeMs: 1_400_000,
    });
    fixture.detectChanges();

    expect(fixture.debugElement.query(By.css('.filter-match-key'))).toBeNull();
  });
});
