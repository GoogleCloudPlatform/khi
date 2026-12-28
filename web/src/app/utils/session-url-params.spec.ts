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
  buildSessionUrl,
  parseSessionUrlParams,
  resolveSessionIdFromPathname,
} from './session-url-params';

describe('session-url-params', () => {
  describe('parseSessionUrlParams', () => {
    // Parses valid inspection, query, and non-negative integer selection parameters including zero values and surrounding whitespace.
    it('parses valid session query parameters with trimmed inspectionId and integer IDs', () => {
      const params = new URLSearchParams(
        '?inspectionId=%20insp-1%20&timelineQuery=match(%22Pod%22)&logQuery=severity+%3E%3D+ERROR&timelineId=%203%20&revisionIndex=0&logId=42',
      );

      const parsed = parseSessionUrlParams(params);

      expect(parsed).toEqual({
        inspectionId: 'insp-1',
        timelineQuery: 'match("Pod")',
        logQuery: 'severity >= ERROR',
        timelineId: 3,
        revisionIndex: 0,
        logId: 42,
      });
    });

    // Returns empty strings and null numeric fields when query parameters are absent.
    it('returns empty defaults when query parameters are absent', () => {
      const params = new URLSearchParams('');

      const parsed = parseSessionUrlParams(params);

      expect(parsed).toEqual({
        inspectionId: '',
        timelineQuery: '',
        logQuery: '',
        timelineId: null,
        revisionIndex: null,
        logId: null,
      });
    });

    // Rejects non-decimal, negative, and unsafe integer values for numeric selection parameters.
    it('returns null for non-decimal, negative, or unsafe integer selection parameters', () => {
      const params = new URLSearchParams(
        '?timelineId=0x3&revisionIndex=-1&logId=99999999999999999999',
      );

      const parsed = parseSessionUrlParams(params);

      expect(parsed).toEqual({
        inspectionId: '',
        timelineQuery: '',
        logQuery: '',
        timelineId: null,
        revisionIndex: null,
        logId: null,
      });
    });
  });

  describe('applySessionUrlParams', () => {
    // Writes populated state fields while preserving unrelated query parameters already present in URLSearchParams.
    it('writes populated session fields and preserves unrelated query parameters', () => {
      const params = new URLSearchParams('?custom=keep&inspectionId=old');
      const state: SessionUrlState = {
        inspectionId: 'insp-2',
        timelineQuery: 'match("Pod")',
        logQuery: 'severity >= WARN',
        timelineId: 7,
        revisionIndex: 0,
        logId: 99,
      };

      applySessionUrlParams(params, state);

      expect(params.toString()).toBe(
        'custom=keep&inspectionId=insp-2&timelineQuery=match%28%22Pod%22%29&logQuery=severity+%3E%3D+WARN&timelineId=7&revisionIndex=0&logId=99',
      );
    });

    // Deletes session fields that are omitted or empty while keeping inspectionId and unrelated parameters intact.
    it('deletes omitted or empty session fields while preserving unrelated query parameters', () => {
      const params = new URLSearchParams(
        '?custom=keep&inspectionId=insp-1&timelineQuery=match(%22Pod%22)&logQuery=severity+%3E%3D+ERROR&timelineId=3&revisionIndex=1&logId=42',
      );

      applySessionUrlParams(params, {
        inspectionId: 'insp-1',
        timelineQuery: '',
        logQuery: '',
      });

      expect(params.toString()).toBe('custom=keep&inspectionId=insp-1');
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
        logQuery: 'severity >= ERROR',
        timelineId: 5,
        revisionIndex: 2,
      });

      expect(url).toBe(
        '/proxy/test/session/3?inspectionId=insp-1&timelineQuery=name+%3D%3D+%22node-3%22&logQuery=severity+%3E%3D+ERROR&timelineId=5&revisionIndex=2',
      );
    });

    // Omits empty optional fields when building a minimal session URL without a reverse-proxy base path.
    it('builds a minimal session URL when optional fields and base path are empty', () => {
      const url = buildSessionUrl('', '0', {
        inspectionId: 'insp-1',
      });

      expect(url).toBe('/session/0?inspectionId=insp-1');
    });
  });
});
