/**
 * Copyright 2024 Google LLC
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

import { Injectable, signal } from '@angular/core';
import { BehaviorSubject, Observable } from 'rxjs';
import { TimelineFilterConfig } from 'src/app/timeline-toolbar/types/filter-config';

/**
 * Represents the current active search scope for keyboard shortcut navigation.
 */
export enum SearchScope {
  Global = 'GLOBAL',
  Log = 'LOG',
  Diff = 'DIFF',
}

/**
 * Represents a time range filter for narrowing timeline resources and logs.
 */
export interface TimeRangeFilter {
  /** Start timestamp of the time range filter in nanoseconds. */
  readonly startTime: bigint;
  /** End timestamp of the time range filter in nanoseconds. */
  readonly endTime: bigint;
}

/**
 * Represents the visible horizontal time span of the timeline viewport.
 */
export interface ViewportTimeRange {
  /** Start timestamp at the left edge of the visible viewport in nanoseconds. */
  readonly startTime: bigint;
  /** End timestamp at the right edge of the visible viewport in nanoseconds. */
  readonly endTime: bigint;
}

function isSameViewportTimeRange(
  left: ViewportTimeRange | null,
  right: ViewportTimeRange | null,
): boolean {
  if (left === right) {
    return true;
  }
  if (left === null || right === null) {
    return false;
  }
  return left.startTime === right.startTime && left.endTime === right.endTime;
}

/**
 * A service to manage statuses used for view in application wide.
 */
@Injectable({ providedIn: 'root' })
export class ViewStateService {
  /**
   * The currently active search scope for handling search keyboard shortcuts.
   */
  public readonly activeSearchScope = signal<SearchScope>(SearchScope.Global);

  /**
   * Whether the timeline toolbar is in advanced (CEL) mode.
   */
  public readonly isAdvancedMode = signal<boolean>(false);

  /**
   * The persistent standard mode timeline filters.
   */
  public readonly standardTimelineFilters = signal<TimelineFilterConfig[]>([]);

  /**
   * The persistent standard mode selected severity.
   */
  public readonly standardSelectedSeverity = signal<string>('ANY');

  /**
   * The persistent standard mode log search terms.
   */
  public readonly standardLogSearchTerms = signal<string[]>([]);

  /**
   * The persistent advanced mode timeline include CEL query.
   */
  public readonly advancedTimelineIncludeCel = signal<string>('');

  /**
   * The persistent advanced mode timeline exclude CEL query.
   */
  public readonly advancedTimelineExcludeCel = signal<string>('');

  /**
   * The persistent advanced mode log CEL query.
   */
  public readonly advancedLogCel = signal<string>('');

  /**
   * The active time range filter applied across both standard and advanced modes.
   */
  public readonly timeRangeFilter = signal<TimeRangeFilter | null>(null);

  /**
   * Requested horizontal viewport time range to apply once the timeline layout is ready.
   */
  public readonly requestedViewportTimeRange = signal<ViewportTimeRange | null>(
    null,
  );

  /**
   * Current user-adjusted horizontal viewport time range, or null when showing the default full-archive view.
   */
  public readonly activeViewportTimeRange = signal<ViewportTimeRange | null>(
    null,
    { equal: isSameViewportTimeRange },
  );

  /**
   * One-shot cursor timestamp for which automatic horizontal viewport panning is suppressed during URL restoration.
   */
  public readonly suppressedCursorAutoPanTimeNs = signal<bigint | null>(null);

  private timezoneShiftSubject: BehaviorSubject<number> = new BehaviorSubject(
    -new Date().getTimezoneOffset() / 60,
  );

  /**
   * Number of the hours differences from UTC
   */
  public timezoneShift: Observable<number> = this.timezoneShiftSubject;

  private timeOffsetSubject = new BehaviorSubject<bigint>(0n);

  public timeOffset: Observable<bigint> = this.timeOffsetSubject;

  private pixelPerTimeSubject = new BehaviorSubject<number>(1e-8);

  public pixelPerTime: Observable<number> = this.pixelPerTimeSubject;

  /**
   * Whether KHI hides a resource layer timeline without any matching with the log filter.
   */
  public hideTimelinesWithoutMatchingLogs = new BehaviorSubject(true);

  public setTimezoneShift(timezoneShift: number): void {
    this.timezoneShiftSubject.next(timezoneShift);
  }

  /**
   * Set the offset of timeline view
   * @param offset offset time of left most edge of the timeline view in nanoseconds
   */
  public setTimeOffset(offset: bigint): void {
    this.timeOffsetSubject.next(offset);
  }

  public setPixelPerTime(pixelPerTime: number): void {
    return this.pixelPerTimeSubject.next(pixelPerTime);
  }

  public setHideTimelinesWithoutMatchingLogs(
    hideTimelinesWithoutMatchingLogs: boolean,
  ): void {
    this.hideTimelinesWithoutMatchingLogs.next(
      hideTimelinesWithoutMatchingLogs,
    );
  }

  private lastDataID = '';
  private isScaleInitialized = false;

  /**
   * Checks whether initial scale calculation has already been applied for the given data ID.
   * @param dataID The inspection data ID.
   * @returns True if already initialized.
   */
  public isScaleInitializedForData(dataID: string): boolean {
    if (!dataID || this.lastDataID !== dataID) {
      this.lastDataID = dataID;
      this.isScaleInitialized = false;
      return false;
    }
    return this.isScaleInitialized;
  }

  /**
   * Sets whether the initial scale calculation has been applied for the given data ID.
   * @param dataID The inspection data ID.
   * @param initialized The initialization state.
   */
  public setScaleInitializedForData(
    dataID: string,
    initialized: boolean,
  ): void {
    if (this.lastDataID === dataID) {
      this.isScaleInitialized = initialized;
    }
  }
}
