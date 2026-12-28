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

/**
 * Query parameter keys shared across session URL synchronization and session jump links.
 */
export const SESSION_URL_PARAM_KEYS = {
  inspectionId: 'inspectionId',
  timelineQuery: 'timelineQuery',
  logQuery: 'logQuery',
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
  /** Optional CEL expression for filtering logs. */
  readonly logQuery?: string;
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
  readonly logQuery: string;
  readonly timelineId: number | null;
  readonly revisionIndex: number | null;
  readonly logId: number | null;
}

/**
 * Parses `/session/:sessionId` view query parameters into normalized values.
 */
export function parseSessionUrlParams(
  params: URLSearchParams,
): ParsedSessionUrlParams {
  return {
    inspectionId: params.get(SESSION_URL_PARAM_KEYS.inspectionId)?.trim() ?? '',
    timelineQuery: params.get(SESSION_URL_PARAM_KEYS.timelineQuery) ?? '',
    logQuery: params.get(SESSION_URL_PARAM_KEYS.logQuery) ?? '',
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
    SESSION_URL_PARAM_KEYS.logQuery,
    state.logQuery ?? '',
  );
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
