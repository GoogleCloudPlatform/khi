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

import { TestBed } from '@angular/core/testing';
import { of } from 'rxjs';
import {
  TimestampFormatPipe,
  toLongDisplayTimestamp,
} from './timestamp-format.pipe';
import { ViewStateService } from '../services/view-state.service';

function generateViewStateServiceWithTimeShift(
  timeshift: number,
): ViewStateService {
  return {
    timezoneShift: of(timeshift),
  } as unknown as ViewStateService;
}

describe('TimestampFormatPipe', () => {
  it('create an instance', () => {
    TestBed.configureTestingModule({
      providers: [
        TimestampFormatPipe,
        {
          provide: ViewStateService,
          useValue: generateViewStateServiceWithTimeShift(0),
        },
      ],
    });
    const pipe = TestBed.inject(TimestampFormatPipe);
    expect(pipe).toBeTruthy();
  });
  it('should timestamp transform works valid', () => {
    TestBed.configureTestingModule({
      providers: [
        TimestampFormatPipe,
        {
          provide: ViewStateService,
          useValue: generateViewStateServiceWithTimeShift(0),
        },
      ],
    });
    const pipe = TestBed.inject(TimestampFormatPipe);
    const time = new Date('2022-03-04T17:06:07.000+00:00');
    const timeNs = BigInt(time.getTime()) * 1000000n;
    const date = pipe.transform(timeNs);
    date.subscribe((d) => expect(d).toBe('17:06:07'));
  });
  it('should timestamp transform works valid with positive time offset', () => {
    TestBed.configureTestingModule({
      providers: [
        TimestampFormatPipe,
        {
          provide: ViewStateService,
          useValue: generateViewStateServiceWithTimeShift(3),
        },
      ],
    });
    const pipe = TestBed.inject(TimestampFormatPipe);
    const time = new Date('2022-03-04T17:06:07.000+00:00');
    const timeNs = BigInt(time.getTime()) * 1000000n;
    const date = pipe.transform(timeNs);
    date.subscribe((d) => expect(d).toBe('20:06:07'));
  });

  it('should timestamp transform works valid with negative time offset', () => {
    TestBed.configureTestingModule({
      providers: [
        TimestampFormatPipe,
        {
          provide: ViewStateService,
          useValue: generateViewStateServiceWithTimeShift(-5),
        },
      ],
    });
    const pipe = TestBed.inject(TimestampFormatPipe);
    const time = new Date('2022-03-04T17:06:07.000+00:00');
    const timeNs = BigInt(time.getTime()) * 1000000n;
    let date = pipe.transform(timeNs);
    date = pipe.transform(timeNs);
    date.subscribe((d) => expect(d).toBe('12:06:07'));
  });
  it('should timestamp transform works valid with float point offset', () => {
    TestBed.configureTestingModule({
      providers: [
        TimestampFormatPipe,
        {
          provide: ViewStateService,
          useValue: generateViewStateServiceWithTimeShift(1.5),
        },
      ],
    });
    const pipe = TestBed.inject(TimestampFormatPipe);
    const time = new Date('2022-03-04T17:06:07.000+00:00');
    const timeNs = BigInt(time.getTime()) * 1000000n;
    let date = pipe.transform(timeNs);
    date = pipe.transform(timeNs);
    date.subscribe((d) => expect(d).toBe('18:36:07'));
  });
});

describe('toLongDisplayTimestamp', () => {
  // Formats a UTC timestamp with a zero hour offset.
  it('formats a UTC timestamp with zero timezone offset', () => {
    const time = new Date('2022-03-04T17:06:07.800+00:00');
    const timeNs = BigInt(time.getTime()) * 1000000n;

    expect(toLongDisplayTimestamp(timeNs, 0)).toBe(
      '2022-03-04T17:06:07.800+00:00',
    );
  });

  // Shifts and labels a timestamp using a positive whole-hour timezone offset.
  it('formats a timestamp with positive time offset', () => {
    const time = new Date('2022-03-04T17:06:07.800+00:00');
    const timeNs = BigInt(time.getTime()) * 1000000n;

    expect(toLongDisplayTimestamp(timeNs, 3)).toBe(
      '2022-03-04T20:06:07.800+03:00',
    );
  });

  // Shifts and labels a timestamp using a negative whole-hour timezone offset.
  it('formats a timestamp with negative time offset', () => {
    const time = new Date('2022-03-04T17:06:07.800+00:00');
    const timeNs = BigInt(time.getTime()) * 1000000n;

    expect(toLongDisplayTimestamp(timeNs, -5)).toBe(
      '2022-03-04T12:06:07.800-05:00',
    );
  });

  // Shifts and labels a timestamp using a fractional hour timezone offset.
  it('formats a timestamp with floating point offset', () => {
    const time = new Date('2022-03-04T17:06:07.800+00:00');
    const timeNs = BigInt(time.getTime()) * 1000000n;

    expect(toLongDisplayTimestamp(timeNs, 1.5)).toBe(
      '2022-03-04T18:36:07.800+01:30',
    );
  });
});
