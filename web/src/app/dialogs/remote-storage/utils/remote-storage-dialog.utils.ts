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

import { RemoteStorageParameterFieldViewModel } from 'src/app/dialogs/remote-storage/types/remote-storage-dialog.types';
import { RemoteStorageParameterSpecViewModel } from 'src/app/services/api/remote-storage-client.service';
import { formatBytes } from 'src/app/utils/byte-format-util';

const KHI_FILE_EXTENSION = '.khi';
const FALLBACK_SAVE_FILE_NAME = 'inspection.khi';

/**
 * Formats a file size in bytes into a human-readable string, returning an empty string for non-positive values.
 */
export function formatRemoteFileSize(sizeBytes: number): string {
  if (!Number.isFinite(sizeBytes) || sizeBytes <= 0) {
    return '';
  }
  return formatBytes(sizeBytes);
}

/**
 * Formats an epoch millisecond timestamp into a localized date-time label, or returns an empty string when unavailable.
 */
export function formatRemoteModifiedTime(
  modifiedTimeMs: number | null,
): string {
  if (modifiedTimeMs === null || !Number.isFinite(modifiedTimeMs)) {
    return '';
  }
  return new Date(modifiedTimeMs).toLocaleString();
}

/**
 * Returns the trimmed URL when it uses an http or https scheme, or an empty string otherwise.
 */
export function sanitizeExternalHttpUrl(rawUrl: string): string {
  const trimmed = rawUrl.trim();
  if (!trimmed) {
    return '';
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
      return parsed.toString();
    }
    return '';
  } catch {
    return '';
  }
}

/**
 * Normalizes an optional default filename into a trimmed .khi filename for Save mode.
 */
export function normalizeDefaultKhiFileName(rawName?: string): string {
  const trimmed = (rawName ?? '').trim();
  if (!trimmed) {
    return FALLBACK_SAVE_FILE_NAME;
  }
  if (trimmed.toLowerCase().endsWith(KHI_FILE_EXTENSION)) {
    return trimmed;
  }
  return `${trimmed}${KHI_FILE_EXTENSION}`;
}

/**
 * Builds an initial parameter value map populated with each parameter specification's default value.
 */
export function buildInitialParameterValues(
  specs: readonly RemoteStorageParameterSpecViewModel[],
): Record<string, string> {
  const values: Record<string, string> = {};
  for (const spec of specs) {
    values[spec.key] = spec.defaultValue;
  }
  return values;
}

/**
 * Builds parameter field view models paired with current values and optional required-field validation errors.
 */
export function buildParameterFieldViewModels(
  specs: readonly RemoteStorageParameterSpecViewModel[],
  values: Readonly<Record<string, string>>,
  showValidationErrors: boolean,
): RemoteStorageParameterFieldViewModel[] {
  return specs.map((spec) => {
    const label = spec.label || spec.key;
    const value = values[spec.key] ?? '';
    const isMissing = spec.required && value.trim().length === 0;
    return {
      key: spec.key,
      label,
      description: spec.description,
      placeholder: spec.placeholder,
      required: spec.required,
      value,
      errorMessage:
        showValidationErrors && isMissing ? `${label} is required.` : null,
    };
  });
}

/**
 * Reports whether any required remote storage parameter currently has an empty or whitespace-only value.
 */
export function hasMissingRequiredParameters(
  specs: readonly RemoteStorageParameterSpecViewModel[],
  values: Readonly<Record<string, string>>,
): boolean {
  return specs.some(
    (spec) => spec.required && (values[spec.key] ?? '').trim().length === 0,
  );
}
