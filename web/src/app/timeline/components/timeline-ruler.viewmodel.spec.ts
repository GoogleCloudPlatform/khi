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

import { RulerViewModelBuilder } from './timeline-ruler.viewmodel';
import { DAY_NS } from './calculator/human-friendly-tick';
import { HistogramCache, HistogramInfo } from './misc/histogram-cache';
import { Severity as StyleSeverity } from 'src/app/store/domain/style';

enum Severity {
  SeverityUnknown = 0,
  SeverityInfo = 1,
  SeverityWarning = 2,
  SeverityError = 3,
  SeverityFatal = 4,
}

describe('RulerViewModelBuilder', () => {
  let builder: RulerViewModelBuilder;
  let mockAllLogsHistogramCache: jasmine.SpyObj<HistogramCache>;
  let mockFilteredLogsHistogramCache: jasmine.SpyObj<HistogramCache>;

  beforeEach(() => {
    builder = new RulerViewModelBuilder(300, 10);
    mockAllLogsHistogramCache = jasmine.createSpyObj('HistogramCache', [
      'getHistogramData',
    ]);
    mockFilteredLogsHistogramCache = jasmine.createSpyObj('HistogramCache', [
      'getHistogramData',
    ]);

    const severitiesList = Object.values(Severity).filter(
      (s) => !isNaN(Number(s)),
    ) as Severity[];

    const mockSeverities: readonly StyleSeverity[] = severitiesList.map(
      (s) => ({
        id: s,
        label: 'MockSeverity',
        shortLabel: 'S',
        backgroundColor: { r: 0, g: 0, b: 0, a: 1 },
        foregroundColor: { r: 1, g: 1, b: 1, a: 1 },
        order: s,
      }),
    );

    Object.defineProperty(mockAllLogsHistogramCache, 'severities', {
      value: mockSeverities,
    });
    Object.defineProperty(mockFilteredLogsHistogramCache, 'severities', {
      value: mockSeverities,
    });

    // Setup default mock returns
    const logRatios: { [key in Severity]: Float32Array } = {} as {
      [key in Severity]: Float32Array;
    };
    for (const s of severitiesList) {
      logRatios[s] = new Float32Array(10).fill(0);
    }

    const defaultHistogramData: HistogramInfo = {
      bucketCount: 10,
      bucketTimeNs: 100_000_000n,
      histogramBeginTimeNs: 0n,
      maxBucketSumRatio: 1,
      totalLogCount: 0,
      logRatios: logRatios,
    };

    mockAllLogsHistogramCache.getHistogramData.and.returnValue(
      defaultHistogramData,
    );
    mockFilteredLogsHistogramCache.getHistogramData.and.returnValue(
      defaultHistogramData,
    );
  });

  describe('generateRulerViewModel', () => {
    it('populates histogram buckets from cache', () => {
      const bucketCount = 5;
      const logRatios: { [key in Severity]: Float32Array } = {} as {
        [key in Severity]: Float32Array;
      };
      const severities = Object.values(Severity).filter(
        (s) => !isNaN(Number(s)),
      ) as Severity[];
      for (const s of severities) {
        logRatios[s] = new Float32Array(10).fill(0);
      }
      logRatios[Severity.SeverityInfo][0] = 10;
      logRatios[Severity.SeverityWarning][1] = 5;

      const mockData = {
        bucketCount: bucketCount,
        bucketTimeNs: 100_000_000n,
        histogramBeginTimeNs: 0n,
        maxBucketSumRatio: 10,
        totalLogCount: 15,
        logRatios: logRatios,
      };

      mockAllLogsHistogramCache.getHistogramData.and.returnValue(mockData);
      mockFilteredLogsHistogramCache.getHistogramData.and.returnValue(mockData);

      const viewModel = builder.generateRulerViewModel(
        0n,
        1e-6,
        100,
        0,
        mockAllLogsHistogramCache,
        mockFilteredLogsHistogramCache,
      );

      expect(viewModel.histogramBuckets.length).toBe(bucketCount);
      // Check maxBucketSumRatio handling (normalization)
      // all.Info[0] should be 10 / 10 = 1.
      expect(viewModel.histogramBuckets[0].all[Severity.SeverityInfo]).toBe(1);
      // all.Warning[1] should be 5 / 10 = 0.5.
      expect(viewModel.histogramBuckets[1].all[Severity.SeverityWarning]).toBe(
        0.5,
      );
    });

    // Omits sub-day HH:MM labels when zoomed out so labeled major ticks are at least one day apart.
    it('omits sub-day time labels on multi-week timelines', () => {
      const pixelsPerNs = 1248 / Number(DAY_NS * 30n);

      const viewModel = builder.generateRulerViewModel(
        0n,
        pixelsPerNs,
        1248,
        9,
        mockAllLogsHistogramCache,
        mockFilteredLogsHistogramCache,
      );

      expect(viewModel.timeLabels).toEqual([]);
    });

    // Keeps sub-day HH:MM labels when viewing a single day with multi-hour tick spacing.
    it('retains sub-day time labels on single-day timelines', () => {
      const pixelsPerNs = 1248 / Number(DAY_NS);

      const viewModel = builder.generateRulerViewModel(
        0n,
        pixelsPerNs,
        1248,
        0,
        mockAllLogsHistogramCache,
        mockFilteredLogsHistogramCache,
      );

      expect(viewModel.timeLabels.length).toBeGreaterThan(0);
    });

    // Falls back to highMultiplier when two or fewer major ticks fit and omits labels at the exact one-day interval.
    it('omits sub-day time labels at the exact one-day interval on a narrow viewport', () => {
      const narrowBuilder = new RulerViewModelBuilder(0, 10);
      const pixelsPerNs = 50 / Number(DAY_NS);

      const viewModel = narrowBuilder.generateRulerViewModel(
        0n,
        pixelsPerNs,
        50,
        0,
        mockAllLogsHistogramCache,
        mockFilteredLogsHistogramCache,
      );

      expect(viewModel.timeLabels).toEqual([]);
    });
  });
});
