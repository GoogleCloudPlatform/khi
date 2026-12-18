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

import { ComponentFixture, TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import {
  TimelineExcerptKind,
  TimelineExcerptLineKind,
} from 'src/app/common/schema/timeline-render-types';
import { TimelineEvidenceDeckComponent } from 'src/app/pages/timeline-render/components/timeline-evidence-deck.component';
import { buildTimelineSceneViewModel } from 'src/app/pages/timeline-render/timeline-render-scene-builder';
import { TimelineSessionJumpTarget } from 'src/app/pages/timeline-render/types/timeline-render-scene.viewmodel';

describe('TimelineEvidenceDeckComponent', () => {
  let fixture: ComponentFixture<TimelineEvidenceDeckComponent>;
  let component: TimelineEvidenceDeckComponent;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [TimelineEvidenceDeckComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(TimelineEvidenceDeckComponent);
    component = fixture.componentInstance;
  });

  it('renders diff/log cards with synchronized palette colors, Cloud Logging query metadata, query highlights, and jump buttons', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: 420,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 50 }],
      overlay: {
        palette: [
          {
            id: 'victim',
            main: '#d32f2f',
            onMain: '#fafafa',
            soft: 'rgba(211, 47, 47, 0.13)',
            surface: '#fbeaea',
          },
        ],
        excerpts: [
          {
            id: 'ex-diff',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'victim',
            timeMs: 1_010_000,
            timeLabel: '00:16:50',
            timelineId: 10,
            resourcePath: 'node · gke-node-1',
            title: 'Patch · Resource exists',
            subtitle: '+1 / -1 · 2 diff lines',
            logTimestamp: '2026-10-01T00:16:50.123456789Z',
            insertId: '1abc2def3ghi',
            revisionIndex: 2,
            callouts: [
              {
                id: 'c1',
                lineIndex: 1,
                label: 'Flipped to False',
                paletteId: 'victim',
              },
            ],
            lines: [
              {
                kind: TimelineExcerptLineKind.DELETED,
                oldLineNum: 14,
                text: 'status: True',
              },
              {
                kind: TimelineExcerptLineKind.ADDED,
                newLineNum: 14,
                text: 'status: False',
                parts: [
                  { text: 'status: ' },
                  { text: 'False', calloutId: 'c1' },
                ],
              },
              {
                kind: TimelineExcerptLineKind.OMITTED,
                text: '8 unchanged lines omitted',
                omitted: 8,
              },
            ],
            note: 'Kubelet stopped posting status',
          },
          {
            id: 'ex-manifest',
            kind: TimelineExcerptKind.MANIFEST,
            badge: 'E2',
            paletteId: 'victim',
            timeMs: 1_015_000,
            timeLabel: '00:16:55',
            timelineId: 10,
            resourcePath: 'horizontalpodautoscaler · default/frontend-hpa',
            title: 'Manifest · Resource exists',
            subtitle: '29 lines',
            revisionIndex: 0,
            logId: 12,
            callouts: [{ id: 'c1', lineIndex: 0, paletteId: 'victim' }],
            lines: [
              {
                kind: TimelineExcerptLineKind.CONTEXT,
                newLineNum: 13,
                text: '        averageUtilization: 40',
                parts: [
                  { text: '        ' },
                  { text: 'averageUtilization: 40', calloutId: 'c1' },
                ],
              },
            ],
            note: 'Static target utilization threshold',
          },
          {
            id: 'ex-log-no-meta',
            kind: TimelineExcerptKind.LOG,
            badge: 'E3',
            paletteId: 'victim',
            timeMs: 1_020_000,
            timeLabel: '00:17:00',
            timelineId: 10,
            resourcePath: 'node · gke-node-1',
            title: 'k8s-event · Warning',
            subtitle: '1 line',
            logId: 44,
            lines: [
              {
                kind: TimelineExcerptLineKind.SUMMARY,
                text: 'Node status unknown',
              },
            ],
          },
        ],
      },
    });

    fixture.componentRef.setInput('deck', vm.deck);
    fixture.componentRef.setInput('stageWidthPx', vm.stageWidthPx);
    fixture.componentRef.setInput('interactiveMode', true);
    fixture.detectChanges();

    const cards = fixture.debugElement.queryAll(By.css('.evidence-card'));
    expect(cards.length).toBe(3);

    const kindTags = cards.map((cardDe) =>
      (
        cardDe.query(By.css('.card-kind-tag')).nativeElement as HTMLElement
      ).textContent?.trim(),
    );
    expect(kindTags).toEqual(['DIFF', 'MANIFEST', 'LOG']);
    expect(
      cards[0]
        .query(By.css('.card-kind-tag'))
        .nativeElement.classList.contains('kind-manifest'),
    ).toBeFalse();
    expect(
      cards[1]
        .query(By.css('.card-kind-tag'))
        .nativeElement.classList.contains('kind-manifest'),
    ).toBeTrue();
    expect(
      cards[2]
        .query(By.css('.card-kind-tag'))
        .nativeElement.classList.contains('kind-manifest'),
    ).toBeFalse();
    expect(cards[1].query(By.css('.line-manifest'))).not.toBeNull();
    expect(
      (
        cards[1].query(By.css('.line-num.single-num'))
          .nativeElement as HTMLElement
      ).textContent?.trim(),
    ).toBe('13');
    expect(
      (cards[1].query(By.css('.callout-target')).nativeElement as HTMLElement)
        .textContent,
    ).toBe('averageUtilization: 40');
    expect(cards[1].query(By.css('.ann-band'))).toBeNull();
    expect(fixture.debugElement.query(By.css('mark.query-match'))).toBeNull();

    const cardEl = cards[0].nativeElement as HTMLElement;
    const tetherEl = fixture.debugElement.query(By.css('.tether-group'))
      .nativeElement as SVGGElement;

    expect(cardEl.style.getPropertyValue('--palette-main')).toBe('#d32f2f');
    expect(tetherEl.style.getPropertyValue('--palette-main')).toBe('#d32f2f');

    const queryRow = cards[0].query(By.css('.header-query-row'));
    expect(queryRow).not.toBeNull();
    const chipTexts = queryRow!
      .queryAll(By.css('.query-chip'))
      .map((el) => (el.nativeElement as HTMLElement).textContent?.trim());
    expect(chipTexts).toEqual([
      'timestamp="2026-10-01T00:16:50.123456789Z"',
      'insertId="1abc2def3ghi"',
    ]);
    expect(cardEl.textContent).not.toContain('rev#');
    expect(cardEl.textContent).not.toContain('logId');

    expect(cards[2].query(By.css('.header-query-row'))).toBeNull();

    expect(
      fixture.debugElement.query(By.css('.callout-target')).nativeElement
        .textContent,
    ).toBe('False');
    expect(
      fixture.debugElement.query(By.css('.omitted-label')).nativeElement
        .textContent,
    ).toContain('8 unchanged lines omitted');
    expect(
      fixture.debugElement.query(By.css('.note-text')).nativeElement
        .textContent,
    ).toBe('Kubelet stopped posting status');

    const jumped: TimelineSessionJumpTarget[] = [];
    component.jumpToSession.subscribe((t) => jumped.push(t));

    cards[0].query(By.css('button.jump-btn'))!.triggerEventHandler('click');
    cards[1].query(By.css('button.jump-btn'))!.triggerEventHandler('click');
    expect(
      (cards[1].query(By.css('button.jump-btn'))!.nativeElement as HTMLElement)
        .textContent,
    ).toContain('Open Manifest');
    expect(jumped).toEqual([
      { timelineId: 10, revisionIndex: 2, logId: undefined },
      { timelineId: 10, revisionIndex: 0, logId: 12 },
    ]);
  });

  it('routes second-row tethers behind first-row cards to the measured top border of wrapped cards', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: 300,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 50 }],
      overlay: {
        excerpts: [
          {
            id: 'ex-1',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_010_000,
            timeLabel: '00:16:50',
            timelineId: 10,
            resourcePath: 'node · gke-node-1',
            title: 'Patch · Resource exists',
            subtitle: '+3 / -3 · 8 diff lines',
            lines: [
              { kind: TimelineExcerptLineKind.DELETED, text: 'a: 1' },
              { kind: TimelineExcerptLineKind.ADDED, text: 'a: 2' },
              { kind: TimelineExcerptLineKind.CONTEXT, text: 'b: 3' },
              { kind: TimelineExcerptLineKind.CONTEXT, text: 'c: 4' },
              { kind: TimelineExcerptLineKind.CONTEXT, text: 'd: 5' },
            ],
            note: 'Taller first-row card',
          },
          {
            id: 'ex-2',
            kind: TimelineExcerptKind.LOG,
            badge: 'E2',
            paletteId: 'default',
            timeMs: 1_020_000,
            timeLabel: '00:17:00',
            timelineId: 10,
            resourcePath: 'pod · default/app-0',
            title: 'container · ERROR',
            subtitle: '1 line',
            lines: [
              {
                kind: TimelineExcerptLineKind.SUMMARY,
                text: 'w'.repeat(220),
              },
            ],
          },
          {
            id: 'ex-3',
            kind: TimelineExcerptKind.LOG,
            badge: 'E3',
            paletteId: 'default',
            timeMs: 1_030_000,
            timeLabel: '00:17:10',
            timelineId: 10,
            resourcePath: 'pod · default/app-0',
            title: 'k8s-audit · ERROR',
            subtitle: '2 lines',
            lines: [
              { kind: TimelineExcerptLineKind.SUMMARY, text: '409 Conflict' },
            ],
          },
          {
            id: 'ex-4',
            kind: TimelineExcerptKind.LOG,
            badge: 'E4',
            paletteId: 'default',
            timeMs: 1_040_000,
            timeLabel: '00:17:20',
            timelineId: 10,
            resourcePath: 'pod · default/exporter',
            title: 'container · ERROR',
            subtitle: '1 line',
            lines: [
              {
                kind: TimelineExcerptLineKind.SUMMARY,
                text: 'DeadlineExceeded',
              },
            ],
            note: 'Multi-line note explaining why the second row card wraps cleanly without ellipsis clipping',
          },
          {
            id: 'ex-5',
            kind: TimelineExcerptKind.LOG,
            badge: 'E5',
            paletteId: 'default',
            timeMs: 1_050_000,
            timeLabel: '00:17:30',
            timelineId: 10,
            resourcePath: 'pod · default/worker',
            title: 'container · ERROR',
            subtitle: '1 line',
            lines: [
              {
                kind: TimelineExcerptLineKind.SUMMARY,
                text: 'ConnectionResetByPeer',
              },
            ],
          },
        ],
      },
    });

    fixture.componentRef.setInput('deck', vm.deck);
    fixture.componentRef.setInput('stageWidthPx', vm.stageWidthPx);
    fixture.detectChanges();
    component.syncMeasuredAnchors();
    fixture.detectChanges();

    const tetherSvg = fixture.debugElement.query(By.css('svg.tether-strip'))
      .nativeElement as SVGSVGElement;
    const cardsGrid = fixture.debugElement.query(By.css('.cards-grid'))
      .nativeElement as HTMLElement;
    expect(Number(getComputedStyle(tetherSvg).zIndex)).toBeLessThan(
      Number(getComputedStyle(cardsGrid).zIndex),
    );

    const cardElements = fixture.debugElement
      .queryAll(By.css('.evidence-card'))
      .map((de) => de.nativeElement as HTMLElement);
    const joints = fixture.debugElement
      .queryAll(By.css('circle.tether-joint'))
      .map((de) => de.nativeElement as SVGCircleElement);
    const curves = fixture.debugElement
      .queryAll(By.css('path.tether-curve'))
      .map((de) => de.nativeElement as SVGPathElement);

    expect(cardElements.length).toBe(5);
    expect(joints.length).toBe(5);

    const row0TopY = cardsGrid.offsetTop + cardElements[0].offsetTop;
    const row1TopY = cardsGrid.offsetTop + cardElements[3].offsetTop;
    expect(row1TopY).toBeGreaterThan(
      row0TopY + cardElements[0].offsetHeight + 10,
    );

    expect(Number(joints[0].getAttribute('cy'))).toBeCloseTo(row0TopY - 2, 1);
    expect(Number(joints[3].getAttribute('cy'))).toBeCloseTo(row1TopY - 2, 1);
    expect(Number(joints[4].getAttribute('cy'))).toBeCloseTo(row1TopY - 2, 1);
    expect(curves[3].getAttribute('d') ?? '').toContain(` ${row1TopY}`);
    expect(curves[3].getAttribute('d') ?? '').toContain(' Q ');
    expect(curves[4].getAttribute('d') ?? '').toContain(` ${row1TopY}`);
    expect(curves[4].getAttribute('d') ?? '').toContain(' Q ');

    const noteEl = fixture.debugElement.query(By.css('.note-text'))
      .nativeElement as HTMLElement;
    expect(getComputedStyle(noteEl).whiteSpace).toBe('normal');
  });

  // Applies the is-ancestor modifier class only to ancestor scaffold lines across diff, manifest, and log cards.
  it('applies is-ancestor class exclusively to ancestor lines', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: 420,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 50 }],
      overlay: {
        excerpts: [
          {
            id: 'ex-diff-anc',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_010_000,
            timeLabel: '00:16:50',
            timelineId: 10,
            resourcePath: 'node · gke-node-1',
            title: 'Patch · Resource exists',
            subtitle: '+1 / -1 · 2 diff lines',
            lines: [
              {
                kind: TimelineExcerptLineKind.CONTEXT,
                oldLineNum: 9,
                newLineNum: 9,
                text: 'status:',
                ancestor: true,
              },
              {
                kind: TimelineExcerptLineKind.ADDED,
                newLineNum: 10,
                text: '  conditions:',
                ancestor: true,
              },
              {
                kind: TimelineExcerptLineKind.ADDED,
                newLineNum: 11,
                text: '  - status: "False"',
              },
            ],
          },
          {
            id: 'ex-log-anc',
            kind: TimelineExcerptKind.LOG,
            badge: 'E2',
            paletteId: 'default',
            timeMs: 1_020_000,
            timeLabel: '00:17:00',
            timelineId: 10,
            resourcePath: 'pod · default/app-0',
            title: 'container · ERROR',
            subtitle: '8 lines',
            lines: [
              {
                kind: TimelineExcerptLineKind.CONTEXT,
                newLineNum: 4,
                text: 'textPayload: |',
                ancestor: true,
              },
              {
                kind: TimelineExcerptLineKind.CONTEXT,
                newLineNum: 7,
                text: '  panic: out of memory',
              },
            ],
          },
        ],
      },
    });

    fixture.componentRef.setInput('deck', vm.deck);
    fixture.componentRef.setInput('stageWidthPx', vm.stageWidthPx);
    fixture.detectChanges();

    const cards = fixture.debugElement.queryAll(By.css('.evidence-card'));
    const diffLineFlags = cards[0]
      .queryAll(By.css('.excerpt-line'))
      .map((de) =>
        (de.nativeElement as HTMLElement).classList.contains('is-ancestor'),
      );
    const logLineFlags = cards[1]
      .queryAll(By.css('.excerpt-line'))
      .map((de) =>
        (de.nativeElement as HTMLElement).classList.contains('is-ancestor'),
      );

    expect(diffLineFlags).toEqual([true, true, false]);
    expect(logLineFlags).toEqual([true, false]);
  });

  // Renders shortened principal badges on diff and manifest cards with the User modifier class and omits the row on log cards.
  it('renders formatted principal rows on diff and manifest cards and omits them when absent', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: 420,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 50 }],
      overlay: {
        excerpts: [
          {
            id: 'ex-diff-node',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_010_000,
            timeLabel: '00:16:50',
            timelineId: 10,
            resourcePath: 'node · gke-node-1',
            principal: 'system:node:gke-node-1',
            title: 'Patch · Resource exists',
            subtitle: '+1 / -1 · 2 diff lines',
            lines: [
              { kind: TimelineExcerptLineKind.ADDED, text: 'ready: true' },
            ],
          },
          {
            id: 'ex-manifest-user',
            kind: TimelineExcerptKind.MANIFEST,
            badge: 'E2',
            paletteId: 'default',
            timeMs: 1_015_000,
            timeLabel: '00:16:55',
            timelineId: 10,
            resourcePath: 'deployment · prod/checkout',
            principal: 'alice@example.com',
            title: 'Manifest · Resource exists',
            subtitle: '12 lines',
            lines: [
              { kind: TimelineExcerptLineKind.CONTEXT, text: 'replicas: 3' },
            ],
          },
          {
            id: 'ex-log-none',
            kind: TimelineExcerptKind.LOG,
            badge: 'E3',
            paletteId: 'default',
            timeMs: 1_020_000,
            timeLabel: '00:17:00',
            timelineId: 10,
            resourcePath: 'pod · prod/checkout-0',
            title: 'k8s-event · Warning',
            subtitle: '1 line',
            lines: [{ kind: TimelineExcerptLineKind.SUMMARY, text: 'OOM' }],
          },
        ],
      },
    });

    fixture.componentRef.setInput('deck', vm.deck);
    fixture.componentRef.setInput('stageWidthPx', vm.stageWidthPx);
    fixture.detectChanges();

    const cards = fixture.debugElement.queryAll(By.css('.evidence-card'));
    const nodeRow = cards[0].query(By.css('.header-principal-row'));
    const userRow = cards[1].query(By.css('.header-principal-row'));
    const logRow = cards[2].query(By.css('.header-principal-row'));

    expect(nodeRow).not.toBeNull();
    expect((nodeRow!.nativeElement as HTMLElement).title).toBe(
      'system:node:gke-node-1',
    );
    expect(
      (
        nodeRow!.query(By.css('.principal-type')).nativeElement as HTMLElement
      ).textContent?.trim(),
    ).toBe('Node');
    expect(
      (
        nodeRow!.query(By.css('.principal-type')).nativeElement as HTMLElement
      ).classList.contains('is-user'),
    ).toBeFalse();
    expect(
      (
        nodeRow!.query(By.css('.principal-name')).nativeElement as HTMLElement
      ).textContent?.trim(),
    ).toBe('gke-node-1');

    expect(userRow).not.toBeNull();
    expect((userRow!.nativeElement as HTMLElement).title).toBe(
      'alice@example.com',
    );
    expect(
      (
        userRow!.query(By.css('.principal-type')).nativeElement as HTMLElement
      ).textContent?.trim(),
    ).toBe('User');
    expect(
      (
        userRow!.query(By.css('.principal-type')).nativeElement as HTMLElement
      ).classList.contains('is-user'),
    ).toBeTrue();
    expect(
      (
        userRow!.query(By.css('.principal-name')).nativeElement as HTMLElement
      ).textContent?.trim(),
    ).toBe('alice@example.com');

    expect(logRow).toBeNull();
  });

  // Lays out 7 cards across 3 rows under grid-3-cols and aligns measured tethers to row-1, row-2, and row-3 card tops.
  it('renders 7 cards across 3 rows under grid-3-cols with measured tether anchors on row 3', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: 300,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 50 }],
      overlay: {
        excerpts: Array.from({ length: 7 }, (_, i) => ({
          id: `ex-seven-${i + 1}`,
          kind: TimelineExcerptKind.LOG,
          badge: `E${i + 1}`,
          paletteId: 'default',
          timeMs: 1_010_000 + i * 5_000,
          timeLabel: `00:16:${String(10 + i * 5).padStart(2, '0')}`,
          timelineId: 10,
          resourcePath: `pod · default/worker-${i + 1}`,
          title: 'container · ERROR',
          subtitle: '1 line',
          lines: [
            {
              kind: TimelineExcerptLineKind.SUMMARY,
              text: `Event ${i + 1}`,
            },
          ],
        })),
      },
    });

    fixture.componentRef.setInput('deck', vm.deck);
    fixture.componentRef.setInput('stageWidthPx', vm.stageWidthPx);
    fixture.detectChanges();
    component.syncMeasuredAnchors();
    fixture.detectChanges();

    const deckRoot = fixture.debugElement.query(By.css('.evidence-deck-root'))
      .nativeElement as HTMLElement;
    const tetherSvg = fixture.debugElement.query(By.css('svg.tether-strip'))
      .nativeElement as SVGSVGElement;
    const cardsGrid = fixture.debugElement.query(By.css('.cards-grid'))
      .nativeElement as HTMLElement;
    const cardElements = fixture.debugElement
      .queryAll(By.css('.evidence-card'))
      .map((de) => de.nativeElement as HTMLElement);
    const joints = fixture.debugElement
      .queryAll(By.css('circle.tether-joint'))
      .map((de) => de.nativeElement as SVGCircleElement);
    const curves = fixture.debugElement
      .queryAll(By.css('path.tether-curve'))
      .map((de) => de.nativeElement as SVGPathElement);

    expect(cardsGrid.classList.contains('grid-3-cols')).toBeTrue();
    expect(Number(tetherSvg.getAttribute('width'))).toBe(deckRoot.clientWidth);
    expect(tetherSvg.getAttribute('viewBox')).toBe(
      `0 0 ${deckRoot.clientWidth} ${deckRoot.clientHeight}`,
    );
    expect(cardElements.length).toBe(7);
    expect(joints.length).toBe(7);

    const row0TopY = cardsGrid.offsetTop + cardElements[0].offsetTop;
    const row1TopY = cardsGrid.offsetTop + cardElements[3].offsetTop;
    const row2TopY = cardsGrid.offsetTop + cardElements[6].offsetTop;
    expect(row1TopY).toBeGreaterThan(row0TopY + cardElements[0].offsetHeight);
    expect(row2TopY).toBeGreaterThan(row1TopY + cardElements[3].offsetHeight);
    expect(Number(joints[6].getAttribute('cy'))).toBeCloseTo(row2TopY - 2, 1);
    expect(curves[6].getAttribute('d') ?? '').toContain(` ${row2TopY}`);
    expect(curves[6].getAttribute('d') ?? '').toContain(' Q ');
  });

  // Scales tether pinX proportionally to measured DOM width, skips zero-dimension measurements, and falls back to scale 1 when stageWidthPx is zero.
  it('scales tether pinX to measured container width and guards zero-sized measurements', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: 300,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 50 }],
      overlay: {
        excerpts: [
          {
            id: 'ex-scale-1',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'default',
            timeMs: 1_012_340,
            timeLabel: '00:16:52',
            timelineId: 10,
            resourcePath: 'node · gke-node-1',
            title: 'Patch · Resource exists',
            subtitle: '+1 / -1 · 2 diff lines',
            lines: [{ kind: TimelineExcerptLineKind.ADDED, text: 'a: 1' }],
          },
        ],
      },
    });

    const hostEl = fixture.nativeElement as HTMLElement;
    hostEl.style.width = '0px';
    hostEl.style.height = '120px';
    hostEl.style.overflow = 'hidden';

    fixture.componentRef.setInput('deck', vm.deck);
    fixture.componentRef.setInput('stageWidthPx', vm.stageWidthPx);
    fixture.detectChanges();

    // Zero width with positive height must skip DOM measurement and keep stageWidthPx fallback.
    component.syncMeasuredAnchors();
    fixture.detectChanges();
    const tetherSvg = fixture.debugElement.query(By.css('svg.tether-strip'))
      .nativeElement as SVGSVGElement;
    expect(Number(tetherSvg.getAttribute('width'))).toBe(vm.stageWidthPx);

    // Positive width with zero height must also skip DOM measurement.
    const deckRoot = fixture.debugElement.query(By.css('.evidence-deck-root'))
      .nativeElement as HTMLElement;
    hostEl.style.width = '500px';
    deckRoot.style.height = '0px';
    deckRoot.style.overflow = 'hidden';
    component.syncMeasuredAnchors();
    fixture.detectChanges();
    expect(Number(tetherSvg.getAttribute('width'))).toBe(vm.stageWidthPx);

    // Positive measured width and height scales pinX precisely to tenths of a pixel and ignores repeated identical syncs.
    deckRoot.style.height = '';
    deckRoot.style.overflow = '';
    component.syncMeasuredAnchors();
    fixture.detectChanges();
    const curveEl = fixture.debugElement.query(By.css('path.tether-curve'))
      .nativeElement as SVGPathElement;
    expect(Number(tetherSvg.getAttribute('width'))).toBe(500);
    expect(curveEl.getAttribute('d') ?? '').toMatch(/^M 135\.8 0 /);

    // Re-running syncMeasuredAnchors without geometry changes preserves the measured layout, then resizing updates widthPx.
    component.syncMeasuredAnchors();
    fixture.detectChanges();
    expect(Number(tetherSvg.getAttribute('width'))).toBe(500);

    hostEl.style.width = '640px';
    component.syncMeasuredAnchors();
    fixture.detectChanges();
    expect(Number(tetherSvg.getAttribute('width'))).toBe(640);

    // Zero stageWidthPx falls back to scale 1 so pinX remains finite and unmodified.
    fixture.componentRef.setInput('stageWidthPx', 0);
    fixture.detectChanges();
    component.syncMeasuredAnchors();
    fixture.detectChanges();
    expect(curveEl.getAttribute('d') ?? '').toMatch(/^M 431\.4 0 /);
  });

  // Synchronously flushes annotation band heights, SVG stems, neutral backgrounds, and overridden palette colors on syncMeasuredAnchors without an extra detectChanges tick.
  it('flushes inline callout bands synchronously with consistent override colors and neutral diff band background', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: 420,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 50 }],
      overlay: {
        palette: [
          {
            id: 'victim',
            main: '#d32f2f',
            onMain: '#fafafa',
            soft: 'rgba(211, 47, 47, 0.13)',
            surface: '#fbeaea',
          },
          {
            id: 'trigger',
            main: '#b45309',
            onMain: '#fafafa',
            soft: 'rgba(180, 83, 9, 0.13)',
            surface: '#f8eee6',
          },
        ],
        excerpts: [
          {
            id: 'ex-callout-diff',
            kind: TimelineExcerptKind.DIFF,
            badge: 'E1',
            paletteId: 'victim',
            timeMs: 1_010_000,
            timeLabel: '00:16:50',
            timelineId: 10,
            resourcePath: 'deployment · default/web',
            title: 'Patch · Resource exists',
            subtitle: '+1 / -1 · 2 diff lines',
            callouts: [
              {
                id: 'c1',
                lineIndex: 0,
                label: 'Image name',
                paletteId: 'victim',
              },
              {
                id: 'c2',
                lineIndex: 0,
                label: 'New tag',
                paletteId: 'trigger',
              },
              { id: 'c3', lineIndex: 1, paletteId: 'victim' },
            ],
            lines: [
              {
                kind: TimelineExcerptLineKind.ADDED,
                newLineNum: 12,
                text: '  image: app:v2',
                parts: [
                  { text: '  image: ' },
                  { text: 'app', calloutId: 'c1' },
                  { text: ':' },
                  { text: 'v2', calloutId: 'c2' },
                ],
              },
              {
                kind: TimelineExcerptLineKind.CONTEXT,
                oldLineNum: 13,
                newLineNum: 13,
                text: '  replicas: 3',
                parts: [
                  { text: '  ' },
                  { text: 'replicas: 3', calloutId: 'c3' },
                ],
              },
            ],
          },
          {
            id: 'ex-callout-log',
            kind: TimelineExcerptKind.LOG,
            badge: 'E2',
            paletteId: 'victim',
            timeMs: 1_020_000,
            timeLabel: '00:17:00',
            timelineId: 10,
            resourcePath: 'pod · default/web-0',
            title: 'k8s-event · Warning',
            subtitle: '1 line',
            callouts: [
              {
                id: 'c1',
                lineIndex: 0,
                label: 'Exit 137',
                paletteId: 'trigger',
              },
            ],
            lines: [
              {
                kind: TimelineExcerptLineKind.SUMMARY,
                text: 'Container OOMKilled',
                parts: [
                  { text: 'Container ' },
                  { text: 'OOMKilled', calloutId: 'c1' },
                ],
              },
            ],
          },
        ],
      },
    });

    const hostEl = fixture.nativeElement as HTMLElement;
    hostEl.style.width = '900px';
    fixture.componentRef.setInput('deck', vm.deck);
    fixture.componentRef.setInput('stageWidthPx', 900);
    fixture.detectChanges();

    const deckRoot = fixture.debugElement.query(By.css('.evidence-deck-root'))
      .nativeElement as HTMLElement;
    const heightBeforeSync = deckRoot.getBoundingClientRect().height;

    // Must flush band heights synchronously without calling fixture.detectChanges() again.
    component.syncMeasuredAnchors();
    const heightAfterSync = deckRoot.getBoundingClientRect().height;

    expect(heightAfterSync).toBeGreaterThan(heightBeforeSync);
    const cards = fixture.debugElement.queryAll(By.css('.evidence-card'));
    const diffBands = cards[0].queryAll(By.css('.ann-band'));
    // Line 1 is underline-only (c3) so only line 0 renders an annotation band.
    expect(diffBands.length).toBe(1);

    const addedLineEl = cards[0].query(By.css('.line-added'))
      .nativeElement as HTMLElement;
    const diffBandEl = diffBands[0].nativeElement as HTMLElement;
    expect(getComputedStyle(diffBandEl).backgroundColor).not.toBe(
      getComputedStyle(addedLineEl).backgroundColor,
    );

    const overrideTarget = cards[0].query(
      By.css('.callout-target[data-callout-id="c2"]'),
    ).nativeElement as HTMLElement;
    const overrideChip = cards[0].query(
      By.css('.ann-chip[data-callout-id="c2"]'),
    ).nativeElement as HTMLElement;
    const stems = cards[0]
      .queryAll(By.css('path.ann-stem'))
      .map((de) => (de.nativeElement as SVGPathElement).getAttribute('stroke'));
    expect(overrideTarget.style.getPropertyValue('--ann-main')).toBe('#b45309');
    expect(overrideChip.style.getPropertyValue('--ann-main')).toBe('#b45309');
    expect(overrideChip.classList.contains('is-measured')).toBeTrue();
    expect(stems).toContain('#b45309');
    expect(stems).toContain('#d32f2f');

    const chip1Top = Number.parseFloat(
      (
        cards[0].query(By.css('.ann-chip[data-callout-id="c1"]'))
          .nativeElement as HTMLElement
      ).style.top,
    );
    const chip2Top = Number.parseFloat(overrideChip.style.top);
    expect(chip1Top).not.toBe(chip2Top);

    const summaryBand = cards[1].query(By.css('.ann-band.ann-band-summary'));
    expect(summaryBand).not.toBeNull();
    expect(
      (
        summaryBand!.query(By.css('.ann-canvas')).nativeElement as HTMLElement
      ).getBoundingClientRect().height,
    ).toBeGreaterThan(0);
  });

  // Renders an inline base-26 fallback badge and matching fallback chip with no SVG stem when a callout lands on an upper wrapped visual line.
  it('renders inline fallback badge and matching chip for upper wrapped visual line callouts', () => {
    const vm = buildTimelineSceneViewModel({
      indexPaneWidthPx: 300,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 50 }],
      overlay: {
        palette: [
          {
            id: 'trigger',
            main: '#b45309',
            onMain: '#fafafa',
            soft: 'rgba(180, 83, 9, 0.13)',
            surface: '#f8eee6',
          },
        ],
        excerpts: [
          {
            id: 'ex-wrap',
            kind: TimelineExcerptKind.LOG,
            badge: 'E1',
            paletteId: 'trigger',
            timeMs: 1_010_000,
            timeLabel: '00:16:50',
            timelineId: 10,
            resourcePath: 'pod · default/web-0',
            title: 'container · ERROR',
            subtitle: '1 line',
            callouts: [
              {
                id: 'c1',
                lineIndex: 0,
                label: 'Start token',
                paletteId: 'trigger',
              },
            ],
            lines: [
              {
                kind: TimelineExcerptLineKind.CONTEXT,
                newLineNum: 1,
                text: `msg: START ${'longtoken_'.repeat(30)}`,
                parts: [
                  { text: 'msg: ' },
                  { text: 'START', calloutId: 'c1' },
                  { text: ` ${'longtoken_'.repeat(30)}` },
                ],
              },
            ],
          },
        ],
      },
    });

    const hostEl = fixture.nativeElement as HTMLElement;
    hostEl.style.width = '400px';
    fixture.componentRef.setInput('deck', vm.deck);
    fixture.componentRef.setInput('stageWidthPx', 400);
    fixture.detectChanges();
    component.syncMeasuredAnchors();

    const inlineBadge = fixture.debugElement.query(
      By.css('.callout-inline-badge'),
    )?.nativeElement as HTMLElement | undefined;
    const chip = fixture.debugElement.query(By.css('.ann-chip.is-fallback'))
      ?.nativeElement as HTMLElement | undefined;
    const chipBadge = fixture.debugElement.query(By.css('.ann-chip-badge'))
      ?.nativeElement as HTMLElement | undefined;

    expect(inlineBadge?.textContent?.trim()).toBe('a');
    expect(inlineBadge?.style.getPropertyValue('--ann-main')).toBe('#b45309');
    expect(chip).toBeDefined();
    expect(chip?.style.getPropertyValue('--ann-main')).toBe('#b45309');
    expect(chipBadge?.textContent?.trim()).toBe('a');
    expect(fixture.debugElement.query(By.css('path.ann-stem'))).toBeNull();
  });
});
