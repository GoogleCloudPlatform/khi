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

import { Injector, effect } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import {
  ViewStateService,
  ViewportTimeRange,
} from 'src/app/services/view-state.service';

describe('ViewStateService', () => {
  let service: ViewStateService;

  beforeEach(() => {
    TestBed.configureTestingModule({});
    service = TestBed.inject(ViewStateService);
  });

  // Suppresses duplicate effect notifications when activeViewportTimeRange receives equal null or identical start and end bounds.
  it('deduplicates identical activeViewportTimeRange values', () => {
    const observed: (ViewportTimeRange | null)[] = [];
    const injector = TestBed.inject(Injector);
    const ref = effect(
      () => {
        observed.push(service.activeViewportTimeRange());
      },
      { injector },
    );
    TestBed.flushEffects();

    service.activeViewportTimeRange.set(null);
    TestBed.flushEffects();
    service.activeViewportTimeRange.set({
      startTime: 1700000100000000000n,
      endTime: 1700000200000000000n,
    });
    TestBed.flushEffects();
    service.activeViewportTimeRange.set({
      startTime: 1700000100000000000n,
      endTime: 1700000200000000000n,
    });
    TestBed.flushEffects();
    ref.destroy();

    expect(observed).toEqual([
      null,
      {
        startTime: 1700000100000000000n,
        endTime: 1700000200000000000n,
      },
    ]);
  });

  // Emits an activeViewportTimeRange update when only startTime or only endTime changes.
  it('notifies effects when either startTime or endTime changes in activeViewportTimeRange', () => {
    const observed: (ViewportTimeRange | null)[] = [];
    const injector = TestBed.inject(Injector);
    service.activeViewportTimeRange.set({
      startTime: 1700000100000000000n,
      endTime: 1700000200000000000n,
    });
    const ref = effect(
      () => {
        observed.push(service.activeViewportTimeRange());
      },
      { injector },
    );
    TestBed.flushEffects();

    service.activeViewportTimeRange.set({
      startTime: 1700000150000000000n,
      endTime: 1700000200000000000n,
    });
    TestBed.flushEffects();
    service.activeViewportTimeRange.set({
      startTime: 1700000150000000000n,
      endTime: 1700000250000000000n,
    });
    TestBed.flushEffects();
    ref.destroy();

    expect(observed).toEqual([
      {
        startTime: 1700000100000000000n,
        endTime: 1700000200000000000n,
      },
      {
        startTime: 1700000150000000000n,
        endTime: 1700000200000000000n,
      },
      {
        startTime: 1700000150000000000n,
        endTime: 1700000250000000000n,
      },
    ]);
  });

  // Clears scale initialization and all viewport synchronization signals when resetTimelineStatus is called.
  it('clears viewport range and cursor suppression signals in resetTimelineStatus', () => {
    service.isScaleInitializedForData('data-1');
    service.setScaleInitializedForData('data-1', true);
    service.requestedViewportTimeRange.set({
      startTime: 1700000100000000000n,
      endTime: 1700000200000000000n,
    });
    service.activeViewportTimeRange.set({
      startTime: 1700000100000000000n,
      endTime: 1700000200000000000n,
    });
    service.suppressedCursorAutoPanTimeNs.set(1700000500000000000n);

    service.resetTimelineStatus();

    expect(service.isScaleInitializedForData('data-1')).toBeFalse();
    expect(service.requestedViewportTimeRange()).toBeNull();
    expect(service.activeViewportTimeRange()).toBeNull();
    expect(service.suppressedCursorAutoPanTimeNs()).toBeNull();
  });
});
