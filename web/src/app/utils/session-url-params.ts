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

import { ViewportTimeRange } from 'src/app/services/view-state.service';
import { parseBooleanQueryParam } from 'src/app/utils/config-resolver';
import {
  formatUtcIsoTimestampNs,
  parseUtcIsoTimestampNs,
} from 'src/app/utils/time-format-util';

/**
 * Query parameter keys shared across session URL synchronization and session jump links.
 */
export const SESSION_URL_PARAM_KEYS = {
  inspectionId: 'inspectionId',
  timelineQuery: 'timelineQuery',
  timelineExclusionQuery: 'timelineExclusionQuery',
  logQuery: 'logQuery',
  excludeNoLogs: 'excludeNoLogs',
  filterStartTime: 'filterStartTime',
  filterEndTime: 'filterEndTime',
  viewStartTime: 'viewStartTime',
  viewEndTime: 'viewEndTime',
  timelineId: 'timelineId',
  revisionIndex: 'revisionIndex',
  logId: 'logId',
} as const;

/**
 * Serializable session view state represented in `/session/:sessionId` query parameters.
 */
export interface SessionUrlState {
  /** Backend inspection identifier to open. */
  readonly inspectionId: string;
  /** Optional CEL expression for including timelines. */
  readonly timelineQuery?: string;
  /** Optional CEL expression for excluding timelines. */
  readonly timelineExclusionQuery?: string;
  /** Optional CEL expression for filtering logs. */
  readonly logQuery?: string;
  /** Whether timelines without matching logs are hidden; defaults to true (omitted from URL). */
  readonly excludeNoLogs?: boolean;
  /** Optional inclusive start timestamp of the time range filter in nanoseconds. */
  readonly filterStartTime?: bigint | null;
  /** Optional inclusive end timestamp of the time range filter in nanoseconds. */
  readonly filterEndTime?: bigint | null;
  /** Optional custom horizontal viewport time range; null or undefined represents the default full-archive view. */
  readonly viewportTimeRange?: ViewportTimeRange | null;
  /** Optional target timeline ID to select. */
  readonly timelineId?: number;
  /** Optional target revision index on the selected timeline. */
  readonly revisionIndex?: number;
  /** Optional target log ID to select. */
  readonly logId?: number;
}

interface ParsedSessionUrlParams {
  readonly inspectionId: string;
  readonly timelineQuery: string;
  readonly timelineExclusionQuery: string;
  readonly logQuery: string;
  readonly excludeNoLogs: boolean;
  readonly timeRangeFilter: ViewportTimeRange | null;
  readonly viewportTimeRange: ViewportTimeRange | null;
  readonly timelineId: number | null;
  readonly revisionIndex: number | null;
  readonly logId: number | null;
}

/**
 * Parses `/session/:sessionId` view query parameters into normalized values, resolving half-open time ranges with archiveBounds when provided.
 */
export function parseSessionUrlParams(
  params: URLSearchParams,
  archiveBounds: ViewportTimeRange | null = null,
): ParsedSessionUrlParams {
  return {
    inspectionId: params.get(SESSION_URL_PARAM_KEYS.inspectionId)?.trim() ?? '',
    timelineQuery: params.get(SESSION_URL_PARAM_KEYS.timelineQuery) ?? '',
    timelineExclusionQuery:
      params.get(SESSION_URL_PARAM_KEYS.timelineExclusionQuery) ?? '',
    logQuery: params.get(SESSION_URL_PARAM_KEYS.logQuery) ?? '',
    excludeNoLogs:
      parseBooleanQueryParam(
        params.get(SESSION_URL_PARAM_KEYS.excludeNoLogs),
      ) ?? true,
    timeRangeFilter: parseTimeRangeParams(
      params.get(SESSION_URL_PARAM_KEYS.filterStartTime),
      params.get(SESSION_URL_PARAM_KEYS.filterEndTime),
      archiveBounds,
      false,
    ),
    viewportTimeRange: parseTimeRangeParams(
      params.get(SESSION_URL_PARAM_KEYS.viewStartTime),
      params.get(SESSION_URL_PARAM_KEYS.viewEndTime),
      archiveBounds,
      true,
    ),
    timelineId: parseNonNegativeInt(
      params.get(SESSION_URL_PARAM_KEYS.timelineId),
    ),
    revisionIndex: parseNonNegativeInt(
      params.get(SESSION_URL_PARAM_KEYS.revisionIndex),
    ),
    logId: parseNonNegativeInt(params.get(SESSION_URL_PARAM_KEYS.logId)),
  };
}

/**
 * Writes session view state into the provided URLSearchParams, deleting absent or empty fields while preserving unrelated parameters.
 */
export function applySessionUrlParams(
  params: URLSearchParams,
  state: SessionUrlState,
): void {
  params.set(SESSION_URL_PARAM_KEYS.inspectionId, state.inspectionId);
  setOrDeleteParam(
    params,
    SESSION_URL_PARAM_KEYS.timelineQuery,
    state.timelineQuery ?? '',
  );
  setOrDeleteParam(
    params,
    SESSION_URL_PARAM_KEYS.timelineExclusionQuery,
    state.timelineExclusionQuery ?? '',
  );
  setOrDeleteParam(
    params,
    SESSION_URL_PARAM_KEYS.logQuery,
    state.logQuery ?? '',
  );
  setOrDeleteParam(
    params,
    SESSION_URL_PARAM_KEYS.excludeNoLogs,
    state.excludeNoLogs === false ? 'false' : '',
  );
  setOrDeleteParam(
    params,
    SESSION_URL_PARAM_KEYS.filterStartTime,
    state.filterStartTime != null
      ? formatUtcIsoTimestampNs(state.filterStartTime)
      : '',
  );
  setOrDeleteParam(
    params,
    SESSION_URL_PARAM_KEYS.filterEndTime,
    state.filterEndTime != null
      ? formatUtcIsoTimestampNs(state.filterEndTime)
      : '',
  );
  applySessionViewportParams(params, state.viewportTimeRange ?? null);
  setOrDeleteParam(
    params,
    SESSION_URL_PARAM_KEYS.timelineId,
    state.timelineId !== undefined ? String(state.timelineId) : '',
  );
  setOrDeleteParam(
    params,
    SESSION_URL_PARAM_KEYS.revisionIndex,
    state.revisionIndex !== undefined ? String(state.revisionIndex) : '',
  );
  setOrDeleteParam(
    params,
    SESSION_URL_PARAM_KEYS.logId,
    state.logId !== undefined ? String(state.logId) : '',
  );
}

/**
 * Writes or deletes `viewStartTime` and `viewEndTime` query parameters for the given viewport time range.
 */
export function applySessionViewportParams(
  params: URLSearchParams,
  viewport: ViewportTimeRange | null,
): void {
  setOrDeleteParam(
    params,
    SESSION_URL_PARAM_KEYS.viewStartTime,
    viewport !== null ? formatUtcIsoTimestampNs(viewport.startTime) : '',
  );
  setOrDeleteParam(
    params,
    SESSION_URL_PARAM_KEYS.viewEndTime,
    viewport !== null ? formatUtcIsoTimestampNs(viewport.endTime) : '',
  );
}

/**
 * Reports whether either horizontal viewport query parameter is currently present in URLSearchParams.
 */
export function hasSessionViewportParams(params: URLSearchParams): boolean {
  return (
    params.has(SESSION_URL_PARAM_KEYS.viewStartTime) ||
    params.has(SESSION_URL_PARAM_KEYS.viewEndTime)
  );
}

/**
 * Extracts the active session ID from a `/session/:sessionId` pathname, falling back to `'0'`.
 */
export function resolveSessionIdFromPathname(pathname: string): string {
  const sessionMatch = pathname.match(/\/session\/([^/]+)/);
  return sessionMatch ? sessionMatch[1] : '0';
}

/**
 * Builds a `/session/:sessionId?...` URL with the given server base path, session ID, and session view state.
 */
export function buildSessionUrl(
  basePath: string,
  sessionId: string,
  state: SessionUrlState,
): string {
  const search = new URLSearchParams();
  applySessionUrlParams(search, state);
  return `${basePath}/session/${sessionId}?${search.toString()}`;
}

function setOrDeleteParam(
  params: URLSearchParams,
  key: string,
  value: string,
): void {
  if (value !== '') {
    params.set(key, value);
  } else {
    params.delete(key);
  }
}

function parseNonNegativeInt(raw: string | null): number | null {
  if (raw === null) {
    return null;
  }
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) {
    return null;
  }
  const parsed = Number.parseInt(trimmed, 10);
  return Number.isSafeInteger(parsed) ? parsed : null;
}

function parseTimeRangeParams(
  rawStart: string | null,
  rawEnd: string | null,
  archiveBounds: ViewportTimeRange | null,
  requireStrictOrder: boolean,
): ViewportTimeRange | null {
  const hasStartParam = rawStart !== null && rawStart.trim() !== '';
  const hasEndParam = rawEnd !== null && rawEnd.trim() !== '';
  if (!hasStartParam && !hasEndParam) {
    return null;
  }

  const parsedStart = hasStartParam ? parseUtcIsoTimestampNs(rawStart) : null;
  const parsedEnd = hasEndParam ? parseUtcIsoTimestampNs(rawEnd) : null;
  if (
    (hasStartParam && parsedStart === null) ||
    (hasEndParam && parsedEnd === null)
  ) {
    return null;
  }

  const startTime = parsedStart ?? archiveBounds?.startTime ?? null;
  const endTime = parsedEnd ?? archiveBounds?.endTime ?? null;
  if (startTime === null || endTime === null) {
    return null;
  }
  if (requireStrictOrder ? endTime <= startTime : endTime < startTime) {
    return null;
  }
  return { startTime, endTime };
}
