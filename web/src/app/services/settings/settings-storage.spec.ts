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
import {
  SETTINGS_STORAGE,
  SettingsStorage,
} from 'src/app/services/settings/settings-storage';

describe('SETTINGS_STORAGE', () => {
  let storage: SettingsStorage;

  beforeEach(() => {
    TestBed.configureTestingModule({});
    storage = TestBed.inject(SETTINGS_STORAGE);
  });

  // Reads and writes key-value pairs via browser localStorage when storage access succeeds.
  it('reads and writes items through localStorage', () => {
    const getSpy = spyOn(Storage.prototype, 'getItem').and.returnValue(
      'v1.2.3',
    );
    const setSpy = spyOn(Storage.prototype, 'setItem');

    storage.setItem('khi_test_key', 'v1.2.3');
    const value = storage.getItem('khi_test_key');

    expect(setSpy).toHaveBeenCalledOnceWith('khi_test_key', 'v1.2.3');
    expect(getSpy).toHaveBeenCalledOnceWith('khi_test_key');
    expect(value).toBe('v1.2.3');
  });

  // Returns null and logs a warning when reading from localStorage throws an error.
  it('returns null and warns when localStorage.getItem throws', () => {
    const readError = new Error('Storage access denied');
    spyOn(Storage.prototype, 'getItem').and.throwError(readError);
    const warnSpy = spyOn(console, 'warn');

    const value = storage.getItem('restricted_key');

    expect(value).toBeNull();
    expect(warnSpy).toHaveBeenCalledWith(
      'Failed to read key "restricted_key" from localStorage:',
      readError,
    );
  });

  // Logs a warning without throwing when writing to localStorage throws an error.
  it('logs a warning without throwing when localStorage.setItem throws', () => {
    const writeError = new Error('Quota exceeded');
    spyOn(Storage.prototype, 'setItem').and.throwError(writeError);
    const warnSpy = spyOn(console, 'warn');

    expect(() => storage.setItem('quota_key', 'large-value')).not.toThrow();

    expect(warnSpy).toHaveBeenCalledWith(
      'Failed to write key "quota_key" to localStorage:',
      writeError,
    );
  });
});
