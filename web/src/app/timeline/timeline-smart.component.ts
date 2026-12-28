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

import { Component, computed, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import {
  TimelineFrameComponent,
  TimelineHoverOverlayRequest,
} from 'src/app/timeline/components/timeline-frame.component';
import {
  TimeRangeFilter,
  ViewStateService,
  ViewportTimeRange,
} from 'src/app/services/view-state.service';
import { InspectionDataStore } from 'src/app/services/inspection-data-store.service';
import { SelectionManager } from 'src/app/services/selection-manager.service';

import {
  TimelineChartItemHighlight,
  TimelineChartItemHighlightType,
  TimelineHighlight,
  TimelineHighlightType,
} from 'src/app/timeline/components/interaction-model';
import { Timeline, Event, Revision } from 'src/app/store/domain/timeline';
import { Log } from 'src/app/store/domain/log';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import { InspectionData } from 'src/app/store/domain/inspection-data';
import { StyleStoreLike } from 'src/app/store/domain/style-store';
import { StyleOverrideService } from 'src/app/services/style-override.service';
import {
  TimelineChartStyle,
  TimelineRulerStyle,
  generateDefaultChartStyle,
  generateDefaultRulerStyle,
} from 'src/app/timeline/components/style-model';
import { TimelineChartMouseEvent } from 'src/app/timeline/components/timeline-chart.component';
import { bisectLeft } from 'src/app/common/misc-util';
import { IdBitset } from 'src/app/store/domain/filter/id-bitset';
import { TimelineFilterConfig } from 'src/app/timeline-toolbar/types/filter-config';

/**
 * Smart component for the timeline view.
 *
 * It connects the presentational components (TimelineFrame, TimelineCornerIndicator, etc.)
 * with the application state (InspectionDataStore, SelectionManager, ViewStateService).
 *
 * It is responsible for:
 * - Providing data to the timeline frame (logs, timelines, highlights).
 * - Handling user interaction events raised from presentational components.
 */
@Component({
  selector: 'khi-timeline-smart',
  standalone: true,
  imports: [TimelineFrameComponent],
  templateUrl: './timeline-smart.component.html',
})
export class TimelineSmartComponent {
  private readonly HOVER_VIEW_SELECTABLE_RANGE_IN_PX = 300;
  private readonly MAX_HOVER_VIEW_LOG_COUNT = 20;

  private readonly viewStateService = inject(ViewStateService);

  private readonly inspectionDataStore = inject(InspectionDataStore);

  private readonly selectionManager = inject(SelectionManager);

  private readonly styleOverrideService = inject(StyleOverrideService);

  private readonly inspectionData = computed(() => {
    return this.inspectionDataStore.inspectionData();
  });

  /**
   * List of timelines to be displayed, filtered by the current filter settings.
   */
  protected readonly filteredTimelines = computed(() => {
    return this.inspectionDataStore.timelineView()?.filteredTimelines() ?? [];
  });

  private static readonly EMPTY_SET = new Set<number>();

  /**
   * Set of timeline IDs that are currently collapsed in the timeline view.
   */
  protected readonly collapsedTimelineIds = computed(() => {
    return (
      this.inspectionDataStore.timelineView()?.collapsedTimelineIds() ??
      TimelineSmartComponent.EMPTY_SET
    );
  });

  protected readonly pixelsPerNs = toSignal(
    this.viewStateService.pixelPerTime,
    { initialValue: 1e-8 },
  );

  private readonly inspectionDataUniqueIDs = new WeakMap<
    InspectionData,
    string
  >();

  /**
   * The unique ID of the inspection data.
   * This is used to detect when the inspection data has changed to refresh timeline renderer cache.
   */
  protected readonly inspectionDataUniqueID = computed(() => {
    const data = this.inspectionData();
    if (!data) {
      return '';
    }
    let id = this.inspectionDataUniqueIDs.get(data);
    if (!id) {
      id = Math.random().toString(36).substring(2, 15);
      this.inspectionDataUniqueIDs.set(data, id);
    }
    return id;
  });

  protected readonly initialScaleApplied = computed(() => {
    return this.viewStateService.isScaleInitializedForData(
      this.inspectionDataUniqueID(),
    );
  });

  /**
   * Handles initial scale application status change.
   * @param applied Whether initial scale is applied.
   */
  protected onInitialScaleAppliedChange(applied: boolean): void {
    this.viewStateService.setScaleInitializedForData(
      this.inspectionDataUniqueID(),
      applied,
    );
  }

  /**
   * The StyleStore containing all color and layout styling definitions.
   */
  protected readonly styleStore = computed<StyleStoreLike>(() => {
    return this.styleOverrideService;
  });

  /**
   * Style configuration for the timeline chart area.
   */
  protected readonly chartStyle = computed<TimelineChartStyle>(() => {
    return generateDefaultChartStyle();
  });

  /**
   * Style configuration for the timeline ruler.
   */
  protected readonly rulerStyle = computed<TimelineRulerStyle>(() => {
    return generateDefaultRulerStyle(this.styleStore());
  });

  /**
   * List of all logs in the inspection data.
   */
  protected readonly allLogs = computed(() => {
    const logStore = this.inspectionData()?.logStore;
    if (!logStore) {
      return [];
    }
    return Array.from(logStore.logs());
  });

  /**
   * Bitset of log IDs matching the current filter criteria.
   * Used for passing directly to timeline frame WebGL rendering.
   */
  protected readonly filteredLogIds = computed(() => {
    return (
      this.inspectionDataStore.timelineView()?.filteredLogIds() ??
      IdBitset.createEmpty()
    );
  });

  /**
   * The start time of the inspection data range in nanoseconds.
   * Used to determine the minimum scrollable/viewable time.
   */
  protected readonly minQueryLogTimeNs = computed<bigint>(() => {
    const header = this.inspectionData()?.metadata?.header;
    if (header) {
      return BigInt(header.startTimeUnixSeconds) * 1_000_000_000n;
    }
    const logs = this.allLogs();
    if (logs.length === 0) {
      return BigInt(Date.now() - 60 * 60 * 1000) * 1_000_000n;
    }
    return logs[0].timestamp;
  });

  /**
   * The end time of the inspection data range in nanoseconds.
   * Used to determine the maximum scrollable/viewable time.
   */
  protected readonly maxQueryLogTimeNs = computed<bigint>(() => {
    const header = this.inspectionData()?.metadata?.header;
    if (header) {
      return BigInt(header.endTimeUnixSeconds) * 1_000_000_000n;
    }
    const logs = this.allLogs();
    if (logs.length === 0) {
      return BigInt(Date.now()) * 1_000_000n;
    }
    return logs[logs.length - 1].timestamp;
  });

  protected readonly viewportLeftTimeNs = toSignal(
    this.viewStateService.timeOffset,
    { initialValue: 0n },
  );

  protected readonly timezoneShiftHours = toSignal(
    this.viewStateService.timezoneShift,
    { initialValue: 0 },
  );

  protected readonly timeRangeFilter = this.viewStateService.timeRangeFilter;

  protected readonly requestedViewportTimeRange =
    this.viewStateService.requestedViewportTimeRange;

  protected readonly suppressedCursorAutoPanTimeNs =
    this.viewStateService.suppressedCursorAutoPanTimeNs;

  private readonly highlightedTimeline = computed(() => {
    return this.selectionManager.highlightedTimeline();
  });

  private readonly selectedTimeline = computed(() => {
    return this.selectionManager.selectedTimeline();
  });

  private readonly highlightedRevisionsOnCurrentTimeline = computed(() => {
    return this.selectionManager.highlightedChildrenOfSelectedTimeline();
  });

  /**
   * Map of timeline IDs to their highlight state (Selected, Hovered, ChildrenOfSelected).
   * Used to visually emphasize timelines in the ruler and chart.
   */
  protected readonly timelineHighlights = computed(() => {
    const result: TimelineHighlight = {};
    const childrenOfSelected = this.highlightedRevisionsOnCurrentTimeline();
    if (childrenOfSelected) {
      childrenOfSelected.forEach(
        (timeline) =>
          (result[timeline.id] = TimelineHighlightType.ChildrenOfSelected),
      );
    }
    const highlighted = this.highlightedTimeline();
    if (highlighted) {
      result[highlighted.id] = TimelineHighlightType.Hovered;
    }
    const timeline = this.selectedTimeline();
    if (timeline) {
      result[timeline.id] = TimelineHighlightType.Selected;
    }
    return result;
  });

  private readonly selectedLogIndex = computed(() => {
    return this.selectionManager.selectedLogIndex();
  });

  protected readonly selectedLogIndexForRenderer = computed(() => {
    return this.selectionManager.selectedLogIndex() ?? 0xffffffff;
  });

  private readonly highlightedLogIndices = computed(() => {
    return this.selectionManager.highlightedLogIndices();
  });

  protected readonly highlightedLogIndexBitset = computed(() => {
    return IdBitset.fromSet(
      this.selectionManager.highlightedLogIndices() ?? new Set<number>(),
    );
  });

  /**
   * Map of log indices to their highlight state (Selected, Hovered) on the chart.
   */
  protected readonly timelineChartItemHighlights = computed(() => {
    const selectedLogIndex = this.selectedLogIndex();
    const highlightedLogIndices = this.highlightedLogIndices();

    const result: TimelineChartItemHighlight = {};
    if (highlightedLogIndices) {
      highlightedLogIndices.forEach(
        (logIndex) =>
          (result[logIndex] = TimelineChartItemHighlightType.Hovered),
      );
    }
    if (selectedLogIndex !== undefined) {
      result[selectedLogIndex] = TimelineChartItemHighlightType.Selected;
    }

    return result;
  });

  private readonly selectedLog = computed(() => {
    return this.selectionManager.selectedLog();
  });

  private readonly selectedRevision = computed(() => {
    return this.selectionManager.selectedRevision();
  });

  private readonly highlightedRevision = computed(() => {
    return this.selectionManager.highlightedRevision();
  });

  /**
   * The time of the currently selected revision or log in nanoseconds.
   * Used to display the primary vertical cursor line on the timeline.
   */
  protected readonly cursorTimeNs = computed<bigint>(() => {
    const revision = this.selectedRevision();
    if (revision) {
      return revision.changedTime > 0n
        ? revision.changedTime
        : this.minQueryLogTimeNs();
    }
    const log = this.selectedLog();
    if (!log) {
      return 0n;
    }
    return log.timestamp;
  });

  /**
   * The timestamp of the underlying log in nanoseconds when a selected revision's changedTime differs from its log timestamp.
   * Returns 0n when no revision is selected or when changedTime and log.timestamp are identical.
   */
  protected readonly secondaryCursorTimeNs = computed<bigint>(() => {
    const revision = this.selectedRevision();
    const log = this.selectedLog();
    if (!revision || !log) {
      return 0n;
    }
    const primaryTimeNs = this.cursorTimeNs();
    if (log.timestamp === primaryTimeNs) {
      return 0n;
    }
    return log.timestamp;
  });

  private readonly hoveredTime = signal(0n);

  private readonly isMouseOnTimeline = signal(false);

  private readonly hideEvents = signal(false);

  /**
   * Handles changes to the Alt key hold state from the timeline frame.
   *
   * @param isPressed Whether the Alt key is currently held.
   */
  protected onAltStatusChange(isPressed: boolean): void {
    this.hideEvents.set(isPressed);
  }

  /**
   * Handles the mouse entering the chart area.
   */
  protected onMouseEnterChart(): void {
    this.isMouseOnTimeline.set(true);
  }

  /**
   * Handles the mouse leaving the chart area.
   */
  protected onMouseLeaveChart(): void {
    this.isMouseOnTimeline.set(false);
  }

  private readonly isMouseOnStickyHeader = signal(false);

  /**
   * Handles the mouse entering the sticky header area.
   */
  protected onMouseEnterStickyHeader(): void {
    this.isMouseOnStickyHeader.set(true);
  }

  /**
   * Handles the mouse leaving the sticky header area.
   */
  protected onMouseLeaveStickyHeader(): void {
    this.isMouseOnStickyHeader.set(false);
  }

  /**
   * Resolves the target timeline and target timestamp for hover overlay rendering.
   * Prioritizes directly hovered timeline items over remote selection highlights.
   */
  private resolveTargetTimelineAndTime(): {
    timeline: ReadonlyDomainElement<Timeline>;
    targetTimeNs: bigint;
  } | null {
    if (this.isMouseOnTimeline()) {
      const timeline = this.highlightedTimeline();
      if (!timeline) {
        return null;
      }
      return { timeline, targetTimeNs: this.hoveredTime() };
    }

    const highlightedLogs = this.selectionManager.highlightedLogs();
    if (highlightedLogs.length === 0) {
      return null;
    }
    const targetLog = highlightedLogs[0];

    const currentSelected = this.selectedTimeline();
    if (currentSelected && currentSelected.hasLog(targetLog)) {
      return {
        timeline: currentSelected,
        targetTimeNs: this.resolveHighlightedLogTimeNs(
          currentSelected,
          targetLog,
        ),
      };
    }

    if (currentSelected) {
      for (const descendant of currentSelected.descendants()) {
        if (descendant.hasLog(targetLog)) {
          return {
            timeline: descendant,
            targetTimeNs: this.resolveHighlightedLogTimeNs(
              descendant,
              targetLog,
            ),
          };
        }
      }
    }

    const timelineStore =
      this.inspectionDataStore.inspectionData()?.timelineStore;
    if (timelineStore) {
      const filteredTimelineIds = this.inspectionDataStore
        .timelineView()
        ?.filteredTimelineIds();
      if (filteredTimelineIds) {
        for (const tId of filteredTimelineIds) {
          const t = timelineStore.getTimeline(tId);
          if (t.hasLog(targetLog)) {
            return {
              timeline: t,
              targetTimeNs: this.resolveHighlightedLogTimeNs(t, targetLog),
            };
          }
        }
      } else {
        for (const t of timelineStore.timelines) {
          if (t.hasLog(targetLog)) {
            return {
              timeline: t,
              targetTimeNs: this.resolveHighlightedLogTimeNs(t, targetLog),
            };
          }
        }
      }
    }
    return null;
  }

  /**
   * Resolves the timestamp in nanoseconds for a highlighted log on a specific timeline.
   * Uses the revision's changedTime when the log corresponds to a revision on the timeline.
   */
  private resolveHighlightedLogTimeNs(
    timeline: ReadonlyDomainElement<Timeline>,
    log: ReadonlyDomainElement<Log>,
  ): bigint {
    const minQueryTimeNs = this.minQueryLogTimeNs();
    const highlightedRevision = this.highlightedRevision();
    if (
      highlightedRevision &&
      highlightedRevision.timelineId === timeline.id &&
      highlightedRevision.logId === log.id
    ) {
      return highlightedRevision.changedTime >= minQueryTimeNs
        ? highlightedRevision.changedTime
        : minQueryTimeNs;
    }
    if (timeline.lookupEventFromLog(log) !== null) {
      return log.timestamp;
    }
    const revision = timeline.lookupRevisionFromLog(log);
    if (revision !== null) {
      return revision.changedTime >= minQueryTimeNs
        ? revision.changedTime
        : minQueryTimeNs;
    }
    return log.timestamp;
  }

  /**
   * Retrieves up to two log items (events or revisions) preceding the target time.
   * Uses binary search to quickly locate historical items on sorted timeline collections.
   */
  private lookupPrecedingLogs(
    timeline: ReadonlyDomainElement<Timeline>,
    targetTimeNs: bigint,
    hideEvents = false,
  ): (ReadonlyDomainElement<Event> | ReadonlyDomainElement<Revision>)[] {
    let prevEvents: readonly ReadonlyDomainElement<Event>[] = [];
    if (!hideEvents) {
      const events = timeline.events;
      const eEndIdx = bisectLeft(events, targetTimeNs, (item, target) =>
        item.timestamp < target ? -1 : 1,
      );
      const eStartIdx = Math.max(0, eEndIdx - 2);
      prevEvents = events.slice(eStartIdx, eEndIdx);
    }

    const revisions = timeline.revisions;
    const rEndIdx = bisectLeft(revisions, targetTimeNs, (item, target) =>
      item.changedTime < target ? -1 : 1,
    );
    const rStartIdx = Math.max(0, rEndIdx - 2);
    const prevRevisions = revisions.slice(rStartIdx, rEndIdx);

    const combinedPrev = [
      ...prevEvents.map((e) => ({ item: e, time: e.timestamp })),
      ...prevRevisions.map((r) => ({ item: r, time: r.changedTime })),
    ];
    combinedPrev.sort((a, b) =>
      a.time < b.time ? -1 : a.time > b.time ? 1 : 0,
    );
    return combinedPrev.slice(-2).map((x) => x.item);
  }

  /**
   * Retrieves succeeding log items within the selectable pixel range limit.
   * Truncates the result to fit within the remaining display budget.
   */
  private lookupSucceedingLogs(
    timeline: ReadonlyDomainElement<Timeline>,
    targetTimeNs: bigint,
    remainingCount: number,
    hideEvents = false,
  ): (ReadonlyDomainElement<Event> | ReadonlyDomainElement<Revision>)[] {
    if (remainingCount <= 0) {
      return [];
    }
    const rangeNs = BigInt(
      Math.round(this.HOVER_VIEW_SELECTABLE_RANGE_IN_PX / this.pixelsPerNs()),
    );
    const maxTimeNs = targetTimeNs + rangeNs;

    const nextEvents = hideEvents
      ? []
      : timeline.lookupEventsInRangeNs(targetTimeNs, maxTimeNs);
    const nextRevisionsRaw = timeline.lookupRevisionsInRangeNs(
      targetTimeNs,
      maxTimeNs,
    );
    const nextRevisions = nextRevisionsRaw.filter(
      (r) => r.changedTime >= targetTimeNs,
    );

    const combinedNext = [
      ...nextEvents.map((e) => ({ item: e, time: e.timestamp })),
      ...nextRevisions.map((r) => ({ item: r, time: r.changedTime })),
    ];
    combinedNext.sort((a, b) =>
      a.time < b.time ? -1 : a.time > b.time ? 1 : 0,
    );

    return combinedNext.slice(0, remainingCount).map((x) => x.item);
  }

  /**
   * Data required to render the hover overlay (tooltip) when hovering over the timeline.
   * Calculates specific events or revisions near the hovered time.
   */
  protected readonly timelineHoverOverlayRequest =
    computed<TimelineHoverOverlayRequest | null>(() => {
      const resolved = this.resolveTargetTimelineAndTime();
      if (!resolved) {
        return null;
      }
      const { timeline, targetTimeNs } = resolved;
      const hideEvents = this.hideEvents();

      const prevLogs = this.lookupPrecedingLogs(
        timeline,
        targetTimeNs,
        hideEvents,
      );
      const remainingCount = this.MAX_HOVER_VIEW_LOG_COUNT - prevLogs.length;
      const nextLogs = this.lookupSucceedingLogs(
        timeline,
        targetTimeNs,
        remainingCount,
        hideEvents,
      );

      const finalEvents: ReadonlyDomainElement<Event>[] = [];
      const finalRevisions: ReadonlyDomainElement<Revision>[] = [];

      for (const item of [...prevLogs, ...nextLogs]) {
        if ('changedTime' in item) {
          finalRevisions.push(item as ReadonlyDomainElement<Revision>);
        } else {
          finalEvents.push(item as ReadonlyDomainElement<Event>);
        }
      }

      let findRevisionStartTimeNs = targetTimeNs;
      if (prevLogs.length > 0) {
        const firstPrev = prevLogs[0];
        findRevisionStartTimeNs =
          'changedTime' in firstPrev
            ? (firstPrev as { changedTime: bigint }).changedTime
            : (firstPrev as { timestamp: bigint }).timestamp;
      }
      const initialRevision = timeline.lookupRevisionAtNs(
        findRevisionStartTimeNs,
        true,
      );

      const hasHighlightedLog =
        this.selectionManager.highlightedLogs().length > 0;
      return {
        timelineId: timeline.id,
        timeNs: targetTimeNs,
        isMouseOnTimeline: this.isMouseOnTimeline(),
        isStickyHeaderHover: this.isMouseOnStickyHeader(),
        overlay: {
          timeline: timeline,
          revisions: finalRevisions,
          events: finalEvents,
          initialRevision: initialRevision,
          cursorTime: hasHighlightedLog ? null : targetTimeNs,
          selectedRevisionId: this.selectedRevision()?.id ?? null,
          highlightedRevisionId: this.highlightedRevision()?.id ?? null,
        },
      } as TimelineHoverOverlayRequest;
    });

  /**
   * Handles changes to the zoom level (pixels per nanosecond).
   * Updates the global view state.
   */
  protected onPixelsPerNsChange(pixelsPerNs: number): void {
    this.viewStateService.setPixelPerTime(pixelsPerNs);
  }

  /**
   * Handles changes to the viewport's left time (scrolling).
   * Updates the global view state.
   */
  protected onViewportLeftTimeNsChange(viewportLeftTimeNs: bigint): void {
    this.viewStateService.setTimeOffset(viewportLeftTimeNs);
  }

  /**
   * Clears the pending requested horizontal viewport range after TimelineFrameComponent applies it.
   */
  protected onRequestedViewportTimeRangeConsumed(): void {
    this.viewStateService.requestedViewportTimeRange.set(null);
  }

  /**
   * Clears the one-shot cursor auto-pan suppression timestamp once consumed.
   */
  protected onSuppressedCursorAutoPanConsumed(): void {
    this.viewStateService.suppressedCursorAutoPanTimeNs.set(null);
  }

  /**
   * Updates the active horizontal viewport time range in ViewStateService for URL synchronization.
   */
  protected onViewportTimeRangeChange(range: ViewportTimeRange | null): void {
    this.viewStateService.activeViewportTimeRange.set(range);
  }

  /**
   * Updates the active time range filter in ViewStateService when selected on the timeline.
   */
  protected onTimeRangeSelected(range: TimeRangeFilter): void {
    this.viewStateService.timeRangeFilter.set(range);
  }

  /**
   * Clears the active time range filter.
   */
  protected onTimeRangeCleared(): void {
    this.viewStateService.timeRangeFilter.set(null);
  }

  /**
   * Handles hovering over a timeline ruler item.
   * Updates the selection manager to highlight the timeline.
   */
  protected hoverOnTimeline(
    event: ReadonlyDomainElement<Timeline> | null,
  ): void {
    this.selectionManager.onHighlightTimeline(event);
  }

  /**
   * Handles clicking on a timeline ruler item.
   * Updates the selection manager to select the timeline.
   */
  protected clickOnTimeline(event: ReadonlyDomainElement<Timeline>): void {
    this.selectionManager.onSelectTimeline(event);
  }

  /**
   * Handles toggling collapse state of a timeline.
   * @param timeline - The timeline to toggle.
   */
  protected onToggleCollapseTimeline(timeline: Timeline): void {
    this.inspectionDataStore
      .timelineView()
      ?.toggleTimelineCollapse(timeline.id);
  }

  /**
   * Handles expanding direct children timelines for a parent timeline.
   * @param timeline - The parent timeline whose direct children will be expanded.
   */
  protected onExpandChildren(timeline: Timeline): void {
    this.inspectionDataStore.timelineView()?.expandChildren(timeline);
  }

  /**
   * Handles collapsing direct children timelines for a parent timeline.
   * @param timeline - The parent timeline whose direct children will be collapsed.
   */
  protected onCollapseChildren(timeline: Timeline): void {
    this.inspectionDataStore.timelineView()?.collapseChildren(timeline);
  }

  /**
   * Handles excluding a single timeline by adding or updating an exclusion filter.
   * @param timeline - The timeline to exclude.
   */
  protected excludeTimeline(timeline: Timeline): void {
    if (this.viewStateService.isAdvancedMode()) {
      const currentExpr = this.viewStateService.advancedTimelineExcludeCel();
      const rawName = timeline.rawName || timeline.name;
      const escapedName = rawName
        .replace(/\\/g, '\\\\')
        .replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
        .replace(/"/g, '\\"');
      const predicate = `match("${timeline.type.label}", "^(?:${escapedName})$")`;
      const updatedExpr = currentExpr
        ? `${currentExpr} || ${predicate}`
        : predicate;
      this.viewStateService.advancedTimelineExcludeCel.set(updatedExpr);
      return;
    }

    const currentFilters = this.viewStateService.standardTimelineFilters();
    const typeLabel = timeline.type.label;
    const existingIndex = currentFilters.findIndex(
      (f) =>
        f.timelineType === typeLabel &&
        f.action === 'exclude' &&
        f.mode === 'selection',
    );

    if (existingIndex !== -1) {
      const existingFilter = currentFilters[existingIndex];
      const parts = existingFilter.value ? existingFilter.value.split('|') : [];
      if (!parts.includes(timeline.name)) {
        parts.push(timeline.name);
        const updatedFilters = [...currentFilters];
        updatedFilters[existingIndex] = {
          ...existingFilter,
          value: parts.join('|'),
        };
        this.viewStateService.standardTimelineFilters.set(updatedFilters);
      }
    } else {
      const newFilter: TimelineFilterConfig = {
        id: crypto.randomUUID(),
        timelineType: typeLabel,
        mode: 'selection',
        value: timeline.name,
        action: 'exclude',
      };
      this.viewStateService.standardTimelineFilters.set([
        ...currentFilters,
        newFilter,
      ]);
    }
  }

  /**
   * Handles excluding all timelines of a specific type.
   * @param typeLabel - The label of the timeline type to exclude.
   */
  protected excludeTimelineType(typeLabel: string): void {
    if (this.viewStateService.isAdvancedMode()) {
      const currentExpr = this.viewStateService.advancedTimelineExcludeCel();
      const predicate = `match("${typeLabel}", ".*")`;
      const updatedExpr = currentExpr
        ? `${currentExpr} || ${predicate}`
        : predicate;
      this.viewStateService.advancedTimelineExcludeCel.set(updatedExpr);
      return;
    }

    const currentFilters = this.viewStateService.standardTimelineFilters();
    const newFilter: TimelineFilterConfig = {
      id: crypto.randomUUID(),
      timelineType: typeLabel,
      mode: 'regex',
      value: '.*',
      action: 'exclude',
    };
    this.viewStateService.standardTimelineFilters.set([
      ...currentFilters,
      newFilter,
    ]);
  }

  /**
   * Handles hovering over an item (event or revision) on the timeline chart.
   * Updates highlights for the timeline and the specific log.
   */
  protected hoverOnTimelineItem(event: TimelineChartMouseEvent): void {
    this.selectionManager.onHighlightTimeline(event.timeline);
    if (event.timeline === null) {
      this.selectionManager.onHighlightLog();
    } else {
      if (event.revisionIndex !== undefined) {
        const revision = event.timeline.revisions[event.revisionIndex];
        this.selectionManager.onHighlightRevision(revision);
        const viewportLeftFromOffsetNs = this.viewportLeftTimeNs();
        const minQueryTimeNs = this.minQueryLogTimeNs();
        const viewportLeftNs =
          viewportLeftFromOffsetNs > minQueryTimeNs
            ? viewportLeftFromOffsetNs
            : minQueryTimeNs;
        if (revision.changedTime >= viewportLeftNs) {
          this.hoveredTime.set(revision.changedTime);
        } else {
          const hoverTimeNs = event.timeNs;
          const endNs = revision.getEndNs();
          const clampedHoverNs =
            hoverTimeNs < viewportLeftNs
              ? viewportLeftNs
              : endNs !== null && hoverTimeNs > endNs
                ? endNs
                : hoverTimeNs;
          this.hoveredTime.set(clampedHoverNs);
        }
      } else if (event.eventIndex !== undefined) {
        const log = event.timeline.events[event.eventIndex].log;
        this.selectionManager.onHighlightLog(log);
        this.hoveredTime.set(log.timestamp);
      } else {
        this.selectionManager.onHighlightLog();
        this.hoveredTime.set(event.timeNs);
      }
    }
  }

  /**
   * Handles clicking on an item (event or revision) on the timeline chart.
   * Updates selection for the timeline and the specific log/revision/event.
   */
  protected clickOnTimelineItem(event: TimelineChartMouseEvent): void {
    this.selectionManager.onSelectTimeline(event.timeline);
    if (event.timeline !== null) {
      if (event.revisionIndex !== undefined) {
        this.selectionManager.onSelectRevision(
          event.timeline.revisions[event.revisionIndex],
        );
      } else if (event.eventIndex !== undefined) {
        this.selectionManager.onSelectEvent(
          event.timeline.events[event.eventIndex],
        );
      }
    }
  }
}
