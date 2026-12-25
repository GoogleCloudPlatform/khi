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
  SessionUrlState,
  applySessionUrlParams,
  applySessionViewportParams,
  buildSessionUrl,
  hasSessionViewportParams,
  parseSessionUrlParams,
  resolveSessionIdFromPathname,
} from './session-url-params';

describe('session-url-params', () => {
  describe('parseSessionUrlParams', () => {
    // Parses valid inspection, filter, time range, viewport, and integer selection parameters including nanosecond UTC timestamps.
    it('parses valid session query parameters with trimmed inspectionId and integer IDs', () => {
      const params = new URLSearchParams(
        '?inspectionId=%20insp-1%20&timelineQuery=match(%22Pod%22)&timelineExclusionQuery=match(%22Node%22)&logQuery=severity+%3E%3D+ERROR&excludeNoLogs=false&filterStartTime=2023-11-14T22:15:00.123456789Z&filterEndTime=2023-11-14T22:25:00Z&viewStartTime=2023-11-14T22:16:40Z&viewEndTime=2023-11-14T22:20:00Z&timelineId=%203%20&revisionIndex=0&logId=42',
      );

      const parsed = parseSessionUrlParams(params);

      expect(parsed).toEqual({
        inspectionId: 'insp-1',
        timelineQuery: 'match("Pod")',
        timelineExclusionQuery: 'match("Node")',
        logQuery: 'severity >= ERROR',
        excludeNoLogs: false,
        timeRangeFilter: {
          startTime: 1700000100123456789n,
          endTime: 1700000700000000000n,
        },
        viewportTimeRange: {
          startTime: 1700000200000000000n,
          endTime: 1700000400000000000n,
        },
        timelineId: 3,
        revisionIndex: 0,
        logId: 42,
      });
    });

    // Returns default empty values with excludeNoLogs=true when query parameters are absent.
    it('returns empty defaults when query parameters are absent', () => {
      const params = new URLSearchParams('');

      const parsed = parseSessionUrlParams(params);

      expect(parsed).toEqual({
        inspectionId: '',
        timelineQuery: '',
        timelineExclusionQuery: '',
        logQuery: '',
        excludeNoLogs: true,
        timeRangeFilter: null,
        viewportTimeRange: null,
        timelineId: null,
        revisionIndex: null,
        logId: null,
      });
    });

    // Resolves half-open filter and viewport bounds from archiveBounds while allowing equal filter bounds and rejecting equal viewport bounds.
    it('resolves half-open time ranges from archiveBounds and enforces strict ordering on viewport ranges', () => {
      const archiveBounds = {
        startTime: 1700000000000000000n,
        endTime: 1700001000000000000n,
      };
      const params = new URLSearchParams(
        '?filterStartTime=2023-11-14T22:20:00Z&viewEndTime=2023-11-14T22:20:00Z',
      );

      const parsed = parseSessionUrlParams(params, archiveBounds);

      expect(parsed.timeRangeFilter).toEqual({
        startTime: 1700000400000000000n,
        endTime: 1700001000000000000n,
      });
      expect(parsed.viewportTimeRange).toEqual({
        startTime: 1700000000000000000n,
        endTime: 1700000400000000000n,
      });
    });

    // Accepts equal filterStartTime and filterEndTime while rejecting equal viewStartTime and viewEndTime.
    it('accepts equal filter bounds and rejects equal viewport bounds', () => {
      const params = new URLSearchParams(
        '?filterStartTime=2023-11-14T22:20:00Z&filterEndTime=2023-11-14T22:20:00Z&viewStartTime=2023-11-14T22:20:00Z&viewEndTime=2023-11-14T22:20:00Z',
      );

      const parsed = parseSessionUrlParams(params);

      expect(parsed.timeRangeFilter).toEqual({
        startTime: 1700000400000000000n,
        endTime: 1700000400000000000n,
      });
      expect(parsed.viewportTimeRange).toBeNull();
    });

    // Rejects non-decimal, negative, or unsafe integer selection values while returning null.
    it('returns null for non-decimal, negative, or unsafe integer selection parameters', () => {
      const params = new URLSearchParams(
        '?timelineId=0x3&revisionIndex=-1&logId=99999999999999999999',
      );

      const parsed = parseSessionUrlParams(params);

      expect(parsed).toEqual({
        inspectionId: '',
        timelineQuery: '',
        timelineExclusionQuery: '',
        logQuery: '',
        excludeNoLogs: true,
        timeRangeFilter: null,
        viewportTimeRange: null,
        timelineId: null,
        revisionIndex: null,
        logId: null,
      });
    });

    // Rejects malformed timestamps and inverted time ranges by returning null.
    it('returns null for malformed or inverted time ranges', () => {
      const params = new URLSearchParams(
        '?filterStartTime=not-a-date&filterEndTime=2023-11-14T22:20:00Z&viewStartTime=2023-11-14T22:25:00Z&viewEndTime=2023-11-14T22:20:00Z',
      );

      const parsed = parseSessionUrlParams(params);

      expect(parsed.timeRangeFilter).toBeNull();
      expect(parsed.viewportTimeRange).toBeNull();
    });

    // Rejects half-open time ranges when archiveBounds is not provided.
    it('returns null for half-open time ranges when archiveBounds is null', () => {
      const params = new URLSearchParams(
        '?filterStartTime=2023-11-14T22:20:00Z&viewEndTime=2023-11-14T22:20:00Z',
      );

      const parsed = parseSessionUrlParams(params, null);

      expect(parsed.timeRangeFilter).toBeNull();
      expect(parsed.viewportTimeRange).toBeNull();
    });
  });

  describe('applySessionUrlParams', () => {
    // Writes all populated filter, viewport, and selection fields while preserving unrelated query parameters.
    it('writes populated session fields and preserves unrelated query parameters', () => {
      const params = new URLSearchParams('?custom=keep&inspectionId=old');
      const state: SessionUrlState = {
        inspectionId: 'insp-2',
        timelineQuery: 'match("Pod")',
        timelineExclusionQuery: 'match("Node")',
        logQuery: 'severity >= WARN',
        excludeNoLogs: false,
        filterStartTime: 1700000100123456789n,
        filterEndTime: 1700000700000000000n,
        viewportTimeRange: {
          startTime: 1700000200000000000n,
          endTime: 1700000400000000000n,
        },
        timelineId: 7,
        revisionIndex: 0,
        logId: 99,
      };

      applySessionUrlParams(params, state);

      expect(params.toString()).toBe(
        'custom=keep&inspectionId=insp-2&timelineQuery=match%28%22Pod%22%29&timelineExclusionQuery=match%28%22Node%22%29&logQuery=severity+%3E%3D+WARN&excludeNoLogs=false&filterStartTime=2023-11-14T22%3A15%3A00.123456789Z&filterEndTime=2023-11-14T22%3A25%3A00Z&viewStartTime=2023-11-14T22%3A16%3A40Z&viewEndTime=2023-11-14T22%3A20%3A00Z&timelineId=7&revisionIndex=0&logId=99',
      );
    });

    // Deletes session fields that are omitted, empty, null, or default excludeNoLogs=true while keeping unrelated parameters intact.
    it('deletes omitted or empty session fields while preserving unrelated query parameters', () => {
      const params = new URLSearchParams(
        '?custom=keep&inspectionId=insp-1&timelineQuery=match(%22Pod%22)&timelineExclusionQuery=match(%22Node%22)&logQuery=severity+%3E%3D+ERROR&excludeNoLogs=false&filterStartTime=2023-11-14T22:15:00Z&filterEndTime=2023-11-14T22:25:00Z&viewStartTime=2023-11-14T22:16:40Z&viewEndTime=2023-11-14T22:20:00Z&timelineId=3&revisionIndex=1&logId=42',
      );

      applySessionUrlParams(params, {
        inspectionId: 'insp-1',
        timelineQuery: '',
        timelineExclusionQuery: '',
        logQuery: '',
        excludeNoLogs: true,
        filterStartTime: null,
        filterEndTime: null,
        viewportTimeRange: null,
      });

      expect(params.toString()).toBe('custom=keep&inspectionId=insp-1');
    });
  });

  describe('applySessionViewportParams and hasSessionViewportParams', () => {
    // Writes viewStartTime and viewEndTime when a viewport range is present and reports viewport presence.
    it('writes viewport bounds and detects their presence', () => {
      const params = new URLSearchParams('?inspectionId=insp-1');

      applySessionViewportParams(params, {
        startTime: 1700000200000000000n,
        endTime: 1700000400000000000n,
      });

      expect(hasSessionViewportParams(params)).toBeTrue();
      expect(params.toString()).toBe(
        'inspectionId=insp-1&viewStartTime=2023-11-14T22%3A16%3A40Z&viewEndTime=2023-11-14T22%3A20%3A00Z',
      );
    });

    // Removes both viewport bounds when null is applied and reports absence of viewport parameters.
    it('removes viewport bounds when null and detects single-sided presence before removal', () => {
      const params = new URLSearchParams(
        '?inspectionId=insp-1&viewEndTime=2023-11-14T22:20:00Z',
      );

      const hadBefore = hasSessionViewportParams(params);
      applySessionViewportParams(params, null);

      expect(hadBefore).toBeTrue();
      expect(hasSessionViewportParams(params)).toBeFalse();
      expect(params.toString()).toBe('inspectionId=insp-1');
    });
  });

  describe('resolveSessionIdFromPathname', () => {
    // Extracts the session ID segment from direct and reverse-proxied `/session/:sessionId` paths.
    it('extracts session ID from /session/:sessionId pathnames', () => {
      expect(resolveSessionIdFromPathname('/session/42')).toBe('42');
      expect(resolveSessionIdFromPathname('/proxy/abc/session/s-7/diff')).toBe(
        's-7',
      );
    });

    // Falls back to session ID `'0'` when the pathname does not contain a `/session/:sessionId` segment.
    it('falls back to "0" when pathname has no session segment', () => {
      expect(resolveSessionIdFromPathname('/render/mcp-timeline')).toBe('0');
      expect(resolveSessionIdFromPathname('/')).toBe('0');
    });
  });

  describe('buildSessionUrl', () => {
    // Combines basePath, sessionId, and encoded query parameters into a full session URL.
    it('builds a session URL with base path, session ID, and populated query parameters', () => {
      const url = buildSessionUrl('/proxy/test', '3', {
        inspectionId: 'insp-1',
        timelineQuery: 'name == "node-3"',
        timelineExclusionQuery: 'name == "node-1"',
        logQuery: 'severity >= ERROR',
        excludeNoLogs: false,
        filterStartTime: 1700000100000000000n,
        filterEndTime: 1700000700000000000n,
        viewportTimeRange: {
          startTime: 1700000200000000000n,
          endTime: 1700000400000000000n,
        },
        timelineId: 5,
        revisionIndex: 2,
      });

      expect(url).toBe(
        '/proxy/test/session/3?inspectionId=insp-1&timelineQuery=name+%3D%3D+%22node-3%22&timelineExclusionQuery=name+%3D%3D+%22node-1%22&logQuery=severity+%3E%3D+ERROR&excludeNoLogs=false&filterStartTime=2023-11-14T22%3A15%3A00Z&filterEndTime=2023-11-14T22%3A25%3A00Z&viewStartTime=2023-11-14T22%3A16%3A40Z&viewEndTime=2023-11-14T22%3A20%3A00Z&timelineId=5&revisionIndex=2',
      );
    });

    // Omits empty or default optional fields when building a minimal session URL without a reverse-proxy base path.
    it('builds a minimal session URL when optional fields and base path are empty', () => {
      const url = buildSessionUrl('', '0', {
        inspectionId: 'insp-1',
      });

      expect(url).toBe('/session/0?inspectionId=insp-1');
    });
  });
});
