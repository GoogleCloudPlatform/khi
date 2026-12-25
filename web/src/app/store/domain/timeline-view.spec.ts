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

import { TimelineView } from 'src/app/store/domain/timeline-view';
import { TimelineStore } from 'src/app/store/domain/timeline-store';
import { Timeline } from 'src/app/store/domain/timeline';
import { LogStore } from 'src/app/store/domain/log-store';
import { InternPoolStore } from 'src/app/store/domain/intern-pool-store';
import { StyleStore } from 'src/app/store/domain/style-store';
import {
  LogTimelineFilter,
  LogTimelineFilterContext,
} from 'src/app/store/domain/filter/types';
import { IdBitset } from 'src/app/store/domain/filter/id-bitset';
import { FilterResultMode } from 'src/app/generated/api/v1/workbench_pb';
import { SparseBitsetSchema } from 'src/app/generated/api/v1/sparse_bitset_pb';
import { create } from '@bufbuild/protobuf';
import {
  WorkbenchClientService,
  FilterTimelineParams,
  FilterProgressCallback,
} from 'src/app/services/api/workbench/workbench-client.service';

describe('TimelineView', () => {
  async function waitForFiltering(view: TimelineView): Promise<void> {
    // Allow the async pipeline microtask to schedule and run
    await new Promise((resolve) => setTimeout(resolve, 0));
    while (view.isFiltering()) {
      await new Promise((resolve) => setTimeout(resolve, 5));
    }
  }

  it('should process registered filters in order of their priority', async () => {
    const logStoreSpy = jasmine.createSpyObj<LogStore>('LogStore', [
      'getLog',
      'logs',
    ]);
    logStoreSpy.logs.and.returnValue([][Symbol.iterator]());
    const timelineStoreSpy = jasmine.createSpyObj<TimelineStore>(
      'TimelineStore',
      ['getTimeline'],
    );
    Object.defineProperty(timelineStoreSpy, 'logStore', {
      get: () => logStoreSpy,
    });
    Object.defineProperty(timelineStoreSpy, 'timelines', {
      get: () => [],
    });
    Object.defineProperty(timelineStoreSpy, 'maxTimelineId', {
      get: () => 0,
    });

    const filter1 = jasmine.createSpyObj<LogTimelineFilter>('Filter1', [
      'priority',
      'process',
    ]);
    Object.defineProperty(filter1, 'priority', { get: () => 20 });
    filter1.process.and.callFake((ctx) => Promise.resolve(ctx));

    const filter2 = jasmine.createSpyObj<LogTimelineFilter>('Filter2', [
      'priority',
      'process',
    ]);
    Object.defineProperty(filter2, 'priority', { get: () => 10 });
    filter2.process.and.callFake((ctx) => Promise.resolve(ctx));

    const view = new TimelineView(timelineStoreSpy);

    view.addFilter(filter1);
    view.addFilter(filter2);

    await waitForFiltering(view);

    expect(filter2.process).toHaveBeenCalledBefore(filter1.process);
  });

  it('should allow removing and clearing filters', async () => {
    const logStoreSpy = jasmine.createSpyObj<LogStore>('LogStore', [
      'getLog',
      'logs',
    ]);
    logStoreSpy.logs.and.returnValue([][Symbol.iterator]());
    const timelineStoreSpy = jasmine.createSpyObj<TimelineStore>(
      'TimelineStore',
      ['getTimeline'],
    );
    Object.defineProperty(timelineStoreSpy, 'logStore', {
      get: () => logStoreSpy,
    });
    Object.defineProperty(timelineStoreSpy, 'timelines', {
      get: () => [],
    });
    Object.defineProperty(timelineStoreSpy, 'maxTimelineId', {
      get: () => 0,
    });

    const filter = jasmine.createSpyObj<LogTimelineFilter>('Filter', [
      'priority',
      'process',
    ]);
    Object.defineProperty(filter, 'priority', { get: () => 10 });
    filter.process.and.callFake((ctx) => Promise.resolve(ctx));

    const view = new TimelineView(timelineStoreSpy);

    view.addFilter(filter);
    await waitForFiltering(view);
    expect(filter.process).toHaveBeenCalledTimes(1);

    filter.process.calls.reset();
    view.removeFilter(filter);
    await waitForFiltering(view);
    expect(filter.process).not.toHaveBeenCalled();

    filter.process.calls.reset();
    view.addFilter(filter);
    await waitForFiltering(view);
    expect(filter.process).toHaveBeenCalledTimes(1);

    filter.process.calls.reset();
    view.clearFilters();
    await waitForFiltering(view);
    expect(filter.process).not.toHaveBeenCalled();
  });

  it('should expose filtered results as signals', async () => {
    const logStoreSpy = jasmine.createSpyObj<LogStore>('LogStore', [
      'getLog',
      'logs',
    ]);
    logStoreSpy.logs.and.returnValue([][Symbol.iterator]());
    const timelineStoreSpy = jasmine.createSpyObj<TimelineStore>(
      'TimelineStore',
      ['getTimeline'],
    );
    Object.defineProperty(timelineStoreSpy, 'logStore', {
      get: () => logStoreSpy,
    });
    Object.defineProperty(timelineStoreSpy, 'timelines', {
      get: () => [],
    });
    Object.defineProperty(timelineStoreSpy, 'maxTimelineId', {
      get: () => 0,
    });

    const view = new TimelineView(timelineStoreSpy);

    await waitForFiltering(view);

    const timelinesSignal = view.filteredTimelines;
    const logIdsSignal = view.filteredLogIds;

    expect(typeof timelinesSignal).toBe('function');
    expect(typeof logIdsSignal).toBe('function');

    expect(timelinesSignal()).toEqual([]);
    expect(logIdsSignal().size).toBe(0);
  });

  it('should cancel previous execution if filters change mid-run', async () => {
    const logStoreSpy = jasmine.createSpyObj<LogStore>('LogStore', [
      'getLog',
      'logs',
    ]);
    logStoreSpy.logs.and.returnValue([][Symbol.iterator]());
    const timelineStoreSpy = jasmine.createSpyObj<TimelineStore>(
      'TimelineStore',
      ['getTimeline'],
    );
    Object.defineProperty(timelineStoreSpy, 'logStore', {
      get: () => logStoreSpy,
    });
    Object.defineProperty(timelineStoreSpy, 'timelines', {
      get: () => [],
    });
    Object.defineProperty(timelineStoreSpy, 'maxTimelineId', {
      get: () => 0,
    });

    const processSignals: AbortSignal[] = [];

    const filter = jasmine.createSpyObj<LogTimelineFilter>('Filter', [
      'priority',
      'process',
    ]);
    filter.process.and.callFake((ctx, _store, signal) => {
      if (signal) {
        processSignals.push(signal);
      }
      // Simulate slow process
      return new Promise((resolve) => setTimeout(() => resolve(ctx), 50));
    });

    const view = new TimelineView(timelineStoreSpy);

    view.addFilter(filter);

    // Change filters mid-run by clear and re-add
    await new Promise((resolve) => setTimeout(resolve, 10));
    view.clearFilters();
    view.addFilter(filter);

    await waitForFiltering(view);

    expect(processSignals.length).toBe(2);
    expect(processSignals[0].aborted).toBe(true);
    expect(processSignals[1].aborted).toBe(false);
  });

  it('should report filtering progress via progress signal and clear it when finished', async () => {
    const logStoreSpy = jasmine.createSpyObj<LogStore>('LogStore', [
      'getLog',
      'logs',
    ]);
    logStoreSpy.logs.and.returnValue([][Symbol.iterator]());
    const timelineStoreSpy = jasmine.createSpyObj<TimelineStore>(
      'TimelineStore',
      ['getTimeline'],
    );
    Object.defineProperty(timelineStoreSpy, 'logStore', {
      get: () => logStoreSpy,
    });
    Object.defineProperty(timelineStoreSpy, 'timelines', {
      get: () => [],
    });
    Object.defineProperty(timelineStoreSpy, 'maxTimelineId', {
      get: () => 0,
    });

    let resolveProcess: (ctx: LogTimelineFilterContext) => void = () => {};
    const processPromise = new Promise<LogTimelineFilterContext>((resolve) => {
      resolveProcess = resolve;
    });

    const filter = jasmine.createSpyObj<LogTimelineFilter>('ProgressFilter', [
      'priority',
      'process',
    ]);
    Object.defineProperty(filter, 'priority', { get: () => 10 });
    Object.defineProperty(filter, 'displayName', {
      get: () => 'ProgressFilter',
    });
    filter.process.and.callFake((_ctx, _store, _signal, onProgress) => {
      onProgress?.(5, 10);
      return processPromise;
    });

    const view = new TimelineView(timelineStoreSpy);
    expect(view.progress()).toBeNull();

    view.addFilter(filter);

    // Wait for microtask queue to start runPipeline
    await new Promise((resolve) => setTimeout(resolve, 0));

    // The filter.process should be running now, and onProgress has been called
    expect(view.progress()).toEqual({
      filterName: 'ProgressFilter',
      current: 5,
      total: 10,
    });

    // Resolve the filter process
    resolveProcess({
      timelineIds: IdBitset.createEmpty(),
      logIds: IdBitset.createEmpty(),
    });

    // Wait for complete pipeline termination
    await waitForFiltering(view);

    // It should be cleared now
    expect(view.progress()).toBeNull();
  });

  it('should delegate filtering to WorkbenchClientService when active', async () => {
    const logStoreSpy = jasmine.createSpyObj<LogStore>('LogStore', [
      'getLog',
      'logs',
    ]);
    logStoreSpy.logs.and.returnValue([][Symbol.iterator]());
    const timelineStoreSpy = jasmine.createSpyObj<TimelineStore>(
      'TimelineStore',
      ['getTimeline'],
    );
    Object.defineProperty(timelineStoreSpy, 'logStore', {
      get: () => logStoreSpy,
    });
    Object.defineProperty(timelineStoreSpy, 'timelines', {
      get: () => [],
    });
    Object.defineProperty(timelineStoreSpy, 'maxTimelineId', {
      get: () => 0,
    });

    const mockWorkbenchClient = jasmine.createSpyObj<WorkbenchClientService>(
      'WorkbenchClientService',
      ['isWorkbenchActive', 'filterTimeline'],
    );
    mockWorkbenchClient.isWorkbenchActive.and.returnValue(true);
    mockWorkbenchClient.filterTimeline.and.callFake(
      (_params: FilterTimelineParams, onProgress?: FilterProgressCallback) => {
        onProgress?.('Timeline CEL filter', 5, 10);
        return Promise.resolve({
          timelineMode: FilterResultMode.INCLUDE,
          timelineBitset: create(SparseBitsetSchema, {
            indices: [3],
            masks: [1 << 4],
          }),
          logMode: FilterResultMode.INCLUDE,
          logBitset: create(SparseBitsetSchema, {
            indices: [6],
            masks: [1 << 8],
          }),
        });
      },
    );

    const view = new TimelineView(timelineStoreSpy, mockWorkbenchClient);

    await waitForFiltering(view);

    expect(mockWorkbenchClient.filterTimeline).toHaveBeenCalled();
    expect(Array.from(view.filteredLogIds().values())).toEqual([200]);
  });

  it('should cleanly suppress cancellation errors without logging to console.error', async () => {
    const logStoreSpy = jasmine.createSpyObj<LogStore>('LogStore', [
      'getLog',
      'logs',
    ]);
    logStoreSpy.logs.and.returnValue([][Symbol.iterator]());
    const timelineStoreSpy = jasmine.createSpyObj<TimelineStore>(
      'TimelineStore',
      ['getTimeline'],
    );
    Object.defineProperty(timelineStoreSpy, 'logStore', {
      get: () => logStoreSpy,
    });
    Object.defineProperty(timelineStoreSpy, 'timelines', {
      get: () => [],
    });
    Object.defineProperty(timelineStoreSpy, 'maxTimelineId', {
      get: () => 0,
    });

    const consoleSpy = spyOn(console, 'error');
    const mockWorkbenchClient = jasmine.createSpyObj<WorkbenchClientService>(
      'WorkbenchClientService',
      ['isWorkbenchActive', 'filterTimeline'],
    );
    mockWorkbenchClient.isWorkbenchActive.and.returnValue(true);
    mockWorkbenchClient.filterTimeline.and.rejectWith(
      new Error('signal is aborted without reason'),
    );

    const view = new TimelineView(timelineStoreSpy, mockWorkbenchClient);

    await waitForFiltering(view);

    expect(consoleSpy).not.toHaveBeenCalled();
  });

  it('should return filteredLogIds from filter evaluation', async () => {
    const mockLogs = [
      { id: 10, logIndex: 0, timestamp: 100n },
      { id: 2, logIndex: 1, timestamp: 200n },
      { id: 5, logIndex: 2, timestamp: 300n },
    ];
    const logStoreSpy = jasmine.createSpyObj<LogStore>('LogStore', [
      'getLog',
      'getLogIdByIndex',
    ]);
    Object.defineProperty(logStoreSpy, 'count', { get: () => 3 });
    logStoreSpy.getLogIdByIndex.and.callFake((index) => mockLogs[index].id);

    const timelineStoreSpy = jasmine.createSpyObj<TimelineStore>(
      'TimelineStore',
      ['getTimeline'],
    );
    Object.defineProperty(timelineStoreSpy, 'logStore', {
      get: () => logStoreSpy,
    });
    Object.defineProperty(timelineStoreSpy, 'timelines', {
      get: () => [],
    });
    Object.defineProperty(timelineStoreSpy, 'maxTimelineId', {
      get: () => 0,
    });

    const view = new TimelineView(timelineStoreSpy);
    const filter = jasmine.createSpyObj<LogTimelineFilter>('Filter', [
      'priority',
      'process',
    ]);
    Object.defineProperty(filter, 'priority', { get: () => 10 });
    filter.process.and.callFake((ctx) =>
      Promise.resolve({
        ...ctx,
        logIds: IdBitset.fromAll([5, 10]),
      }),
    );

    view.addFilter(filter);
    await waitForFiltering(view);

    const filteredIds = view.filteredLogIds();
    expect(filteredIds.size).toBe(2);
    expect(filteredIds.has(10)).toBeTrue();
    expect(filteredIds.has(5)).toBeTrue();
    expect(filteredIds.has(2)).toBeFalse();
  });

  it('should retain timelines and logs whose IDs exceed counts when initialized with maxTimelineId and maxLogId', async () => {
    const logStoreSpy = jasmine.createSpyObj<LogStore>('LogStore', [
      'getLog',
      'logs',
    ]);
    logStoreSpy.logs.and.returnValue([][Symbol.iterator]());
    Object.defineProperty(logStoreSpy, 'count', {
      get: () => 2,
    });
    Object.defineProperty(logStoreSpy, 'maxLogId', {
      get: () => 4,
    });

    const mockTimelines = [
      { id: 1, parentId: 0 } as unknown as Timeline,
      { id: 2, parentId: 1 } as unknown as Timeline,
      { id: 5, parentId: 1 } as unknown as Timeline,
    ];
    const timelineStoreSpy = jasmine.createSpyObj<TimelineStore>(
      'TimelineStore',
      ['getTimeline'],
    );
    Object.defineProperty(timelineStoreSpy, 'logStore', {
      get: () => logStoreSpy,
    });
    Object.defineProperty(timelineStoreSpy, 'timelines', {
      get: () => mockTimelines,
    });
    Object.defineProperty(timelineStoreSpy, 'maxTimelineId', {
      get: () => 5,
    });

    const view = new TimelineView(timelineStoreSpy);
    await waitForFiltering(view);

    expect(view.filteredTimelines().map((t) => t.id)).toEqual([1, 2, 5]);
    expect(view.filteredLogIds().has(4)).toBeTrue();
  });

  function createHierarchicalTimelineStore(): TimelineStore {
    const internPool = InternPoolStore.create();
    const styleStore = new StyleStore();
    const logStore = LogStore.create(internPool, styleStore, 0);
    const store = TimelineStore.create(internPool, styleStore, logStore);
    const color = { r: 0, g: 0, b: 0, a: 1 };

    styleStore.addTimelineTypes([
      {
        id: 1,
        label: 'pod',
        description: 'Pod',
        icon: '',
        backgroundColor: color,
        foregroundColor: color,
        typeChipBackgroundColor: color,
        typeChipForegroundColor: color,
        visible: true,
        sortPriority: 0,
        height: 1,
      },
      {
        id: 2,
        label: 'container',
        description: 'Container',
        icon: '',
        backgroundColor: color,
        foregroundColor: color,
        typeChipBackgroundColor: color,
        typeChipForegroundColor: color,
        visible: true,
        sortPriority: 1,
        height: 1,
        defaultCollapsed: true,
      },
    ]);
    internPool.addStrings([{ id: 1, value: 'node' }]);

    // Tree layout: 1 -> 2 (defaultCollapsed) -> 3 (defaultCollapsed) -> 4;
    // 1 -> 5 (defaultCollapsed leaf); 1 -> 6 (defaultCollapsed) -> 7.
    const nodes = [
      { id: 1, timelineTypeId: 1, parentTimelineId: 0 },
      { id: 2, timelineTypeId: 2, parentTimelineId: 1 },
      { id: 3, timelineTypeId: 2, parentTimelineId: 2 },
      { id: 4, timelineTypeId: 1, parentTimelineId: 3 },
      { id: 5, timelineTypeId: 2, parentTimelineId: 1 },
      { id: 6, timelineTypeId: 2, parentTimelineId: 1 },
      { id: 7, timelineTypeId: 1, parentTimelineId: 6 },
    ];
    for (const node of nodes) {
      store.addTimeline({
        ...node,
        nameStringId: 1,
        revisionIds: [],
        eventIds: [],
      });
    }
    return store;
  }

  // Excludes descendants of defaultCollapsed parents synchronously on construction while ignoring leaf defaultCollapsed timelines.
  it('collapses defaultCollapsed parent timelines on frame 0 and skips leaves', async () => {
    const store = createHierarchicalTimelineStore();

    const view = new TimelineView(store);
    const frame0Collapsed = Array.from(view.collapsedTimelineIds()).sort(
      (a, b) => a - b,
    );
    const frame0Visible = view.filteredTimelines().map((t) => t.id);
    await waitForFiltering(view);

    expect(frame0Collapsed).toEqual([2, 3, 6]);
    expect(frame0Visible).toEqual([1, 2, 5, 6]);
    expect(
      Array.from(view.collapsedTimelineIds()).sort((a, b) => a - b),
    ).toEqual([2, 3, 6]);
    expect(view.filteredTimelines().map((t) => t.id)).toEqual([1, 2, 5, 6]);
  });

  // Restores default collapsed timelines after expanding all timelines.
  it('restores default collapse state via resetCollapseToDefaults after expandAllTimelines', async () => {
    const store = createHierarchicalTimelineStore();
    const view = new TimelineView(store);
    view.expandAllTimelines();
    await waitForFiltering(view);

    view.resetCollapseToDefaults();
    await waitForFiltering(view);

    expect(
      Array.from(view.collapsedTimelineIds()).sort((a, b) => a - b),
    ).toEqual([2, 3, 6]);
    expect(view.filteredTimelines().map((t) => t.id)).toEqual([1, 2, 5, 6]);
  });

  // Restores default collapsed timelines when the active set matches the default size but holds different IDs.
  it('restores default collapse state when same-sized collapsed set differs', async () => {
    const store = createHierarchicalTimelineStore();
    const view = new TimelineView(store);
    view.toggleTimelineCollapse(2);
    view.collapseTimeline(1);
    await waitForFiltering(view);

    view.resetCollapseToDefaults();
    await waitForFiltering(view);

    expect(
      Array.from(view.collapsedTimelineIds()).sort((a, b) => a - b),
    ).toEqual([2, 3, 6]);
    expect(view.filteredTimelines().map((t) => t.id)).toEqual([1, 2, 5, 6]);
  });

  // Skips re-running the filter pipeline when resetCollapseToDefaults is called while already at defaults.
  it('does not rerun filtering when resetCollapseToDefaults sees no change', async () => {
    const store = createHierarchicalTimelineStore();
    const view = new TimelineView(store);
    const probeFilter: LogTimelineFilter = {
      displayName: 'Probe',
      priority: 10,
      process: jasmine
        .createSpy('process')
        .and.callFake((ctx: LogTimelineFilterContext) => Promise.resolve(ctx)),
    };
    view.addFilter(probeFilter);
    await waitForFiltering(view);
    (probeFilter.process as jasmine.Spy).calls.reset();

    view.resetCollapseToDefaults();
    await waitForFiltering(view);

    expect(probeFilter.process).not.toHaveBeenCalled();
  });

  // Expands every collapsed ancestor of a nested target without expanding unrelated collapsed siblings.
  it('expands collapsed ancestors to reveal a nested descendant', async () => {
    const store = createHierarchicalTimelineStore();
    const view = new TimelineView(store);
    await waitForFiltering(view);

    view.expandAncestors(store.getTimeline(4));
    await waitForFiltering(view);

    expect(Array.from(view.collapsedTimelineIds())).toEqual([6]);
    expect(view.filteredTimelines().map((t) => t.id)).toEqual([
      1, 2, 3, 4, 5, 6,
    ]);
  });

  // Leaves a collapsed timeline itself collapsed and avoids re-running filtering when it has no collapsed ancestors.
  it('does not rerun filtering when expandAncestors finds no collapsed ancestors', async () => {
    const store = createHierarchicalTimelineStore();
    const view = new TimelineView(store);
    const probeFilter: LogTimelineFilter = {
      displayName: 'Probe',
      priority: 10,
      process: jasmine
        .createSpy('process')
        .and.callFake((ctx: LogTimelineFilterContext) => Promise.resolve(ctx)),
    };
    view.addFilter(probeFilter);
    await waitForFiltering(view);
    (probeFilter.process as jasmine.Spy).calls.reset();

    view.expandAncestors(store.getTimeline(2));
    await waitForFiltering(view);

    expect(probeFilter.process).not.toHaveBeenCalled();
    expect(
      Array.from(view.collapsedTimelineIds()).sort((a, b) => a - b),
    ).toEqual([2, 3, 6]);
  });

  // Exposes backendFilter filterStartTime and filterEndTime signals directly on TimelineView.
  it('exposes filterStartTime and filterEndTime signals from backendFilter', () => {
    const store = createHierarchicalTimelineStore();
    const view = new TimelineView(store);

    view.backendFilter.updateFilterParams({
      filterStartTime: 1700000100000000000n,
      filterEndTime: 1700000500000000000n,
    });

    expect(view.filterStartTime()).toBe(1700000100000000000n);
    expect(view.filterEndTime()).toBe(1700000500000000000n);
  });
});
