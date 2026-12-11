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

import {
  buildInitialParameterValues,
  buildParameterFieldViewModels,
  formatRemoteFileSize,
  formatRemoteModifiedTime,
  hasMissingRequiredParameters,
  normalizeDefaultKhiFileName,
  sanitizeExternalHttpUrl,
} from 'src/app/dialogs/remote-storage/utils/remote-storage-dialog.utils';
import { RemoteStorageParameterSpecViewModel } from 'src/app/services/api/remote-storage-client.service';

describe('remote-storage-dialog.utils', () => {
  // Verifies formatRemoteFileSize scales bytes across units and returns empty string for non-positive sizes.
  it('formats byte sizes across units and omits non-positive values', () => {
    expect(formatRemoteFileSize(0)).toBe('');
    expect(formatRemoteFileSize(-10)).toBe('');
    expect(formatRemoteFileSize(Number.NaN)).toBe('');
    expect(formatRemoteFileSize(512)).toBe('512 B');
    expect(formatRemoteFileSize(1536)).toBe('1.5 KB');
    expect(formatRemoteFileSize(2 * 1024 * 1024)).toBe('2.0 MB');
    expect(formatRemoteFileSize(3 * 1024 * 1024 * 1024)).toBe('3.0 GB');
  });

  // Verifies formatRemoteModifiedTime formats valid epoch milliseconds and returns empty string for null or NaN.
  it('formats modified timestamps and returns empty string for unset values', () => {
    const timestampMs = 1700000000000;

    expect(formatRemoteModifiedTime(null)).toBe('');
    expect(formatRemoteModifiedTime(Number.NaN)).toBe('');
    expect(formatRemoteModifiedTime(timestampMs)).toBe(
      new Date(timestampMs).toLocaleString(),
    );
  });

  // Verifies sanitizeExternalHttpUrl allows http and https URLs while rejecting non-HTTP schemes and invalid strings.
  it('allows only http and https external URLs', () => {
    expect(sanitizeExternalHttpUrl('https://storage.example.com/folder')).toBe(
      'https://storage.example.com/folder',
    );
    expect(sanitizeExternalHttpUrl('http://localhost:8080/files')).toBe(
      'http://localhost:8080/files',
    );
    expect(sanitizeExternalHttpUrl('javascript:alert(1)')).toBe('');
    expect(sanitizeExternalHttpUrl('file:///etc/passwd')).toBe('');
    expect(sanitizeExternalHttpUrl('not a url')).toBe('');
    expect(sanitizeExternalHttpUrl('   ')).toBe('');
  });

  // Verifies normalizeDefaultKhiFileName appends .khi when absent and falls back to inspection.khi when blank.
  it('normalizes default .khi filenames cleanly', () => {
    expect(normalizeDefaultKhiFileName(undefined)).toBe('inspection.khi');
    expect(normalizeDefaultKhiFileName('   ')).toBe('inspection.khi');
    expect(normalizeDefaultKhiFileName('cluster-a')).toBe('cluster-a.khi');
    expect(normalizeDefaultKhiFileName('cluster-a.khi')).toBe('cluster-a.khi');
    expect(normalizeDefaultKhiFileName('  cluster-a.KHI  ')).toBe(
      'cluster-a.KHI',
    );
  });

  // Verifies parameter helper functions initialize defaults, detect missing required fields, and attach validation errors.
  it('builds initial values, validates required parameters, and produces field view models', () => {
    const specs: readonly RemoteStorageParameterSpecViewModel[] = [
      {
        key: 'bucket',
        label: 'Bucket',
        description: 'Target bucket',
        placeholder: 'my-bucket',
        required: true,
        defaultValue: '',
      },
      {
        key: 'prefix',
        label: '',
        description: 'Optional prefix',
        placeholder: 'logs/',
        required: false,
        defaultValue: 'prod/',
      },
    ];

    const initialValues = buildInitialParameterValues(specs);
    const missingInitially = hasMissingRequiredParameters(specs, initialValues);
    const fieldsWithoutErrors = buildParameterFieldViewModels(
      specs,
      initialValues,
      false,
    );
    const fieldsWithErrors = buildParameterFieldViewModels(
      specs,
      initialValues,
      true,
    );
    const missingAfterFill = hasMissingRequiredParameters(specs, {
      bucket: 'archive-bucket',
      prefix: '',
    });

    expect(initialValues).toEqual({ bucket: '', prefix: 'prod/' });
    expect(missingInitially).toBeTrue();
    expect(missingAfterFill).toBeFalse();
    expect(fieldsWithoutErrors[0].errorMessage).toBeNull();
    expect(fieldsWithErrors[0].errorMessage).toBe('Bucket is required.');
    expect(fieldsWithErrors[1].label).toBe('prefix');
    expect(fieldsWithErrors[1].errorMessage).toBeNull();
  });

  // Verifies buildParameterFieldViewModels falls back to parameter key in required error messages when label is blank.
  it('uses parameter key as fallback label in required validation error message', () => {
    const specs: readonly RemoteStorageParameterSpecViewModel[] = [
      {
        key: 'project_id',
        label: '',
        description: '',
        placeholder: '',
        required: true,
        defaultValue: '',
      },
    ];

    const fields = buildParameterFieldViewModels(specs, {}, true);

    expect(fields[0].label).toBe('project_id');
    expect(fields[0].errorMessage).toBe('project_id is required.');
  });
});
