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

import { TestBed } from '@angular/core/testing';
import { Reporter, ConsoleReporter } from './reporter';

describe('Reporter', () => {
  describe('Reporter resolution', () => {
    beforeEach(() => {
      TestBed.configureTestingModule({
        providers: [{ provide: Reporter, useClass: ConsoleReporter }],
      });
    });

    // Resolves the configured ConsoleReporter implementation from the Reporter DI token.
    it('should resolve Reporter from DI context', () => {
      const reporter = TestBed.inject(Reporter);

      expect(reporter).toBeTruthy();
      expect(reporter instanceof ConsoleReporter).toBe(true);
    });
  });

  describe('ConsoleReporter', () => {
    // Merges labels accumulated via addLabels into subsequent reported event payloads.
    it('should accumulate labels via addLabels', () => {
      const logSpy = spyOn(console, 'log');
      const reporter = new ConsoleReporter();

      reporter.addLabels({ feature: 'A' });
      reporter.addLabels({ service: 'auth' });
      reporter.send({ event: 'test' });

      expect(logSpy).toHaveBeenCalledWith('Event Reported:', {
        feature: 'A',
        service: 'auth',
        event: 'test',
      });
    });
  });
});
