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
  ChangeDetectionStrategy,
  ChangeDetectorRef,
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  viewChild,
  viewChildren,
} from '@angular/core';
import {
  TimelineExcerptKind,
  TimelineExcerptLineKind,
} from 'src/app/common/schema/timeline-render-types';
import {
  CalloutBandLayout,
  CalloutLayoutInputItem,
  PlacedCalloutChip,
  computeCalloutBandLayout,
  isUpperWrappedLine,
} from 'src/app/pages/timeline-render/timeline-excerpt-callout-layout';
import {
  buildExcerptTetherSvgPath,
  computeDeckGutterXs,
} from 'src/app/pages/timeline-render/timeline-render-scene-builder';
import {
  ExcerptCardAnchorPoint,
  ExcerptDeckViewModel,
  ExcerptLineViewModel,
  ExcerptTetherRoutingOptions,
  ExcerptTetherViewModel,
  TimelineSessionJumpTarget,
} from 'src/app/pages/timeline-render/types/timeline-render-scene.viewmodel';
import { DECK_GRID_ROW_GAP_PX } from 'src/app/pages/timeline-render/types/timeline-render-sizing';
import { PrincipalType } from 'src/app/utils/principal-util';

const FALLBACK_BADGE_EXTRA_WIDTH_PX = 10;

interface CalloutSyncResult {
  readonly changed: boolean;
  readonly fallbackChanged: boolean;
}

interface MeasuredDeckLayout {
  readonly layoutKey: string;
  readonly widthPx: number;
  readonly heightPx: number;
  readonly anchorsByCardId: ReadonlyMap<string, ExcerptCardAnchorPoint>;
  readonly gutterXs: readonly number[];
}

/**
 * Dumb component rendering the background S-curve SVG tether layer and bottom evidence deck of diff, manifest, and log cards.
 */
@Component({
  selector: 'khi-timeline-evidence-deck',
  templateUrl: './timeline-evidence-deck.component.html',
  styleUrls: ['./timeline-evidence-deck.component.scss'],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TimelineEvidenceDeckComponent {
  /**
   * Exports TimelineExcerptKind enum to the template.
   */
  protected readonly TimelineExcerptKind = TimelineExcerptKind;

  /**
   * Exports TimelineExcerptLineKind enum to the template.
   */
  protected readonly TimelineExcerptLineKind = TimelineExcerptLineKind;

  /**
   * Exports PrincipalType enum to the template.
   */
  protected readonly PrincipalType = PrincipalType;

  private readonly cdr = inject(ChangeDetectorRef);
  private readonly deckRoot = viewChild<ElementRef<HTMLElement>>('deckRoot');
  private readonly cardsGrid = viewChild<ElementRef<HTMLElement>>('cardsGrid');
  private readonly cardElements =
    viewChildren<ElementRef<HTMLElement>>('cardElement');
  private readonly annBands = viewChildren<ElementRef<HTMLElement>>('annBand');

  private readonly measuredLayout = signal<MeasuredDeckLayout | null>(null);
  private readonly calloutLayoutsByKey = signal<
    ReadonlyMap<string, CalloutBandLayout>
  >(new Map());
  private isSyncing = false;

  /**
   * Precomputed evidence deck cards and S-curve tether geometry.
   */
  readonly deck = input.required<ExcerptDeckViewModel>();

  /**
   * Total horizontal stage width in pixels matching the timeline canvas above.
   */
  readonly stageWidthPx = input.required<number>();

  /**
   * Shows interactive Open Diff, Open Manifest, and Open Log jump buttons when true.
   */
  readonly interactiveMode = input<boolean>(false);

  /**
   * Currently hovered badge identifier synchronized with timeline pins.
   */
  readonly hoveredBadge = input<string | null>(null);

  /**
   * Emits the hovered badge identifier or null when pointer leaves a card.
   */
  readonly badgeHover = output<string | null>();

  /**
   * Emits a target resource revision or log entry when an interactive jump button is clicked.
   */
  readonly jumpToSession = output<TimelineSessionJumpTarget>();

  private readonly currentLayoutKey = computed<string>(() => {
    const deckVm = this.deck();
    const cardIds = deckVm.cards.map((c) => c.id).join(',');
    return `${this.stageWidthPx()}:${deckVm.gridPreset}:${cardIds}`;
  });

  /**
   * Computes total SVG width in pixels using DOM measurement when available or the stage width fallback so viewBox coordinates match measured card offsets.
   */
  protected readonly resolvedSvgWidthPx = computed<number>(() => {
    const measured = this.measuredLayout();
    if (measured && measured.layoutKey === this.currentLayoutKey()) {
      return measured.widthPx;
    }
    return this.stageWidthPx();
  });

  /**
   * Computes total SVG height in pixels using DOM measurement when available or the estimated height fallback.
   */
  protected readonly resolvedSvgHeightPx = computed<number>(() => {
    const deckVm = this.deck();
    const measured = this.measuredLayout();
    if (measured && measured.layoutKey === this.currentLayoutKey()) {
      return measured.heightPx;
    }
    return deckVm.estimatedHeightPx;
  });

  /**
   * Resolves tether paths and joint positions aligned to actual rendered card top borders when measured in the DOM.
   */
  protected readonly resolvedTethers = computed<
    readonly ExcerptTetherViewModel[]
  >(() => {
    const deckVm = this.deck();
    const measured = this.measuredLayout();
    if (!measured || measured.layoutKey !== this.currentLayoutKey()) {
      return deckVm.tethers;
    }
    const stageWidth = this.stageWidthPx();
    const widthScale = stageWidth > 0 ? measured.widthPx / stageWidth : 1;
    let wrappedRowLaneCounter = 0;
    return deckVm.tethers.map((tether) => {
      const anchor = measured.anchorsByCardId.get(tether.cardId);
      if (!anchor) {
        return tether;
      }
      const scaledPinX = Math.round(tether.pinX * widthScale * 10) / 10;
      const routing: ExcerptTetherRoutingOptions | undefined =
        tether.gridRowIndex > 0
          ? {
              gutterXs:
                measured.gutterXs.length > 0
                  ? measured.gutterXs
                  : computeDeckGutterXs(deckVm.columns, this.stageWidthPx()),
              rowGapCorridorY:
                Math.round((anchor.anchorY - DECK_GRID_ROW_GAP_PX / 2) * 10) /
                10,
              laneIndex: wrappedRowLaneCounter++,
            }
          : undefined;
      return {
        ...tether,
        pinX: scaledPinX,
        cardAnchorX: anchor.anchorX,
        cardAnchorY: anchor.anchorY,
        jointCenterY: Math.round((anchor.anchorY - 2) * 10) / 10,
        svgPath: buildExcerptTetherSvgPath(
          scaledPinX,
          anchor.anchorX,
          anchor.anchorY,
          routing,
        ),
      };
    });
  });

  constructor() {
    effect((onCleanup) => {
      this.deck();
      this.currentLayoutKey();
      const gridEl = this.cardsGrid()?.nativeElement;
      const cardRefs = this.cardElements();
      const bandRefs = this.annBands();
      let disposed = false;

      if (bandRefs.length > 0 || this.calloutLayoutsByKey().size > 0) {
        queueMicrotask(() => {
          if (!disposed) {
            this.syncMeasuredAnchors();
          }
        });
      }

      if (!gridEl || typeof ResizeObserver === 'undefined') {
        onCleanup(() => {
          disposed = true;
        });
        return;
      }
      const observer = new ResizeObserver(() => {
        this.syncMeasuredAnchors();
      });
      observer.observe(gridEl);
      for (const ref of cardRefs) {
        observer.observe(ref.nativeElement);
      }
      onCleanup(() => {
        disposed = true;
        observer.disconnect();
      });
    });
  }

  /**
   * Returns the measured annotation band layout for the given card line, or null before measurement.
   */
  protected calloutBandLayout(
    cardId: string,
    lineIndex: number,
  ): CalloutBandLayout | null {
    return this.calloutLayoutsByKey().get(`${cardId}:${lineIndex}`) ?? null;
  }

  /**
   * Returns the assigned inline fallback badge for an upper-wrapped callout span, or empty string for direct-stem spans.
   */
  protected calloutFallbackBadge(
    cardId: string,
    lineIndex: number,
    calloutId: string,
  ): string {
    return (
      this.calloutLayoutsByKey()
        .get(`${cardId}:${lineIndex}`)
        ?.fallbackBadgesById.get(calloutId) ?? ''
    );
  }

  /**
   * Returns the positioned chip layout for calloutId within bandLayout, or null before measurement.
   */
  protected placedCalloutChip(
    bandLayout: CalloutBandLayout | null,
    calloutId: string,
  ): PlacedCalloutChip | null {
    return bandLayout?.chipsById.get(calloutId) ?? null;
  }

  /**
   * Computes inline callout band layouts synchronously, then reads rendered card offsets so multi-row tethers and deck height measurements see exact post-callout heights.
   */
  public syncMeasuredAnchors(): void {
    if (this.isSyncing) {
      return;
    }
    this.isSyncing = true;
    try {
      const rootEl = this.deckRoot()?.nativeElement;
      const gridEl = this.cardsGrid()?.nativeElement;
      const cardRefs = this.cardElements();
      if (!rootEl || !gridEl || cardRefs.length === 0) {
        if (this.calloutLayoutsByKey().size > 0) {
          this.calloutLayoutsByKey.set(new Map());
          this.cdr.detectChanges();
        }
        if (this.measuredLayout() !== null) {
          this.measuredLayout.set(null);
        }
        return;
      }

      if (rootEl.clientWidth <= 0 || rootEl.clientHeight <= 0) {
        return;
      }

      this.flushCalloutBandLayouts();

      const rootWidthPx = rootEl.clientWidth;
      const rootHeightPx = rootEl.clientHeight;
      if (rootWidthPx <= 0 || rootHeightPx <= 0) {
        return;
      }

      const gridLeftPx = gridEl.offsetLeft;
      const gridTopPx = gridEl.offsetTop;
      const nextAnchors = new Map<string, ExcerptCardAnchorPoint>();
      const row1CardBoxes: { left: number; right: number; top: number }[] = [];
      for (const ref of cardRefs) {
        const el = ref.nativeElement;
        const cardId = el.dataset['cardId'];
        if (!cardId || el.offsetWidth <= 0) {
          continue;
        }
        const left = gridLeftPx + el.offsetLeft;
        const right = left + el.offsetWidth;
        const top = gridTopPx + el.offsetTop;
        const anchorX = Math.round(((left + right) / 2) * 10) / 10;
        const anchorY = Math.round(top * 10) / 10;
        nextAnchors.set(cardId, { anchorX, anchorY });
        row1CardBoxes.push({ left, right, top });
      }
      if (nextAnchors.size === 0) {
        return;
      }
      const gutterXs = computeMeasuredDeckGutterXs(
        row1CardBoxes,
        rootEl.clientWidth,
      );

      const layoutKey = this.currentLayoutKey();
      const prev = this.measuredLayout();
      if (
        prev &&
        prev.layoutKey === layoutKey &&
        prev.widthPx === rootWidthPx &&
        prev.heightPx === rootHeightPx &&
        areCardAnchorMapsEqual(prev.anchorsByCardId, nextAnchors) &&
        areNumberArraysEqual(prev.gutterXs, gutterXs)
      ) {
        return;
      }

      this.measuredLayout.set({
        layoutKey,
        widthPx: rootWidthPx,
        heightPx: rootHeightPx,
        anchorsByCardId: nextAnchors,
        gutterXs,
      });
    } finally {
      this.isSyncing = false;
    }
  }

  private flushCalloutBandLayouts(): void {
    const firstPass = this.syncCalloutBands();
    if (!firstPass.changed) {
      return;
    }
    this.cdr.detectChanges();
    if (firstPass.fallbackChanged) {
      const secondPass = this.syncCalloutBands();
      if (secondPass.changed) {
        this.cdr.detectChanges();
      }
    }
  }

  private syncCalloutBands(): CalloutSyncResult {
    const bandRefs = this.annBands();
    const prevMap = this.calloutLayoutsByKey();
    if (bandRefs.length === 0) {
      if (prevMap.size === 0) {
        return { changed: false, fallbackChanged: false };
      }
      this.calloutLayoutsByKey.set(new Map());
      return {
        changed: true,
        fallbackChanged: hasAnyFallbackBadge(prevMap),
      };
    }

    const linesByKey = new Map<string, ExcerptLineViewModel>();
    for (const card of this.deck().cards) {
      for (const line of card.lines) {
        if (line.labeledCallouts.length > 0) {
          linesByKey.set(`${card.id}:${line.index}`, line);
        }
      }
    }

    const nextMap = new Map<string, CalloutBandLayout>();
    for (const ref of bandRefs) {
      const bandEl = ref.nativeElement;
      const cardId = bandEl.dataset['cardId'];
      const lineIndexStr = bandEl.dataset['lineIndex'];
      if (!cardId || lineIndexStr === undefined) {
        continue;
      }
      const key = `${cardId}:${lineIndexStr}`;
      const lineVm = linesByKey.get(key);
      if (!lineVm) {
        continue;
      }
      const layout = measureCalloutBand(bandEl, lineVm);
      if (layout) {
        nextMap.set(key, layout);
      }
    }

    if (areCalloutLayoutMapsEqual(prevMap, nextMap)) {
      return { changed: false, fallbackChanged: false };
    }
    const fallbackChanged = !areFallbackBadgeMapsEqual(prevMap, nextMap);
    this.calloutLayoutsByKey.set(nextMap);
    return { changed: true, fallbackChanged };
  }

  /**
   * Highlights the matching timeline pin and tether when hovering over a card.
   */
  onCardMouseEnter(badge: string): void {
    if (!this.interactiveMode()) {
      return;
    }
    this.badgeHover.emit(badge);
  }

  /**
   * Clears badge highlight when pointer leaves a card.
   */
  onCardMouseLeave(): void {
    if (!this.interactiveMode()) {
      return;
    }
    this.badgeHover.emit(null);
  }

  /**
   * Emits jump navigation into a full KHI session for the selected card.
   */
  onOpenClick(target: TimelineSessionJumpTarget): void {
    if (!this.interactiveMode()) {
      return;
    }
    this.jumpToSession.emit(target);
  }
}

function measureCalloutBand(
  bandEl: HTMLElement,
  lineVm: ExcerptLineViewModel,
): CalloutBandLayout | null {
  const canvasEl = bandEl.querySelector<HTMLElement>('.ann-canvas');
  const lineEl = bandEl.previousElementSibling;
  const codeEl = lineEl
    ? lineEl.querySelector<HTMLElement>('.line-code')
    : null;
  if (!canvasEl || !codeEl || canvasEl.clientWidth <= 0) {
    return null;
  }

  const canvasRect = canvasEl.getBoundingClientRect();
  const codeRect = codeEl.getBoundingClientRect();
  const haloColor = getComputedStyle(bandEl).backgroundColor || '#fafafa';
  const calloutById = new Map(lineVm.labeledCallouts.map((c) => [c.id, c]));
  const chipById = new Map<string, HTMLElement>();
  for (const chipEl of canvasEl.querySelectorAll<HTMLElement>('.ann-chip')) {
    const id = chipEl.dataset['calloutId'];
    if (id) {
      chipById.set(id, chipEl);
    }
  }

  const items: CalloutLayoutInputItem[] = [];
  for (const targetEl of codeEl.querySelectorAll<HTMLElement>(
    '.callout-target',
  )) {
    const calloutId = targetEl.dataset['calloutId'];
    const calloutVm = calloutId ? calloutById.get(calloutId) : undefined;
    if (!calloutVm) {
      continue;
    }
    const chipEl = chipById.get(calloutVm.id);
    if (!chipEl) {
      continue;
    }
    const rects = targetEl.getClientRects();
    if (rects.length === 0) {
      continue;
    }
    const lastRect = rects[rects.length - 1];
    const isUpperWrapped = isUpperWrappedLine(lastRect.bottom, codeRect.bottom);
    const prevMaxW = chipEl.style.maxWidth;
    const prevW = chipEl.style.width;
    chipEl.style.maxWidth = 'none';
    chipEl.style.width = 'max-content';
    const natRect = chipEl.getBoundingClientRect();
    chipEl.style.maxWidth = prevMaxW;
    chipEl.style.width = prevW;

    const badgeExtraPx =
      isUpperWrapped && !chipEl.classList.contains('is-fallback')
        ? FALLBACK_BADGE_EXTRA_WIDTH_PX
        : 0;

    items.push({
      id: calloutVm.id,
      anchorXPx: (lastRect.left + lastRect.right) / 2 - canvasRect.left,
      stemTopYPx: lastRect.bottom - canvasRect.top,
      isUpperWrapped,
      naturalWidthPx: natRect.width + badgeExtraPx,
      constrainedHeightPx: natRect.height,
      colorMain: calloutVm.colors.main,
      measureHeightAtWidth: (maxWidthPx: number) => {
        const savedMaxW = chipEl.style.maxWidth;
        const savedW = chipEl.style.width;
        chipEl.style.maxWidth = `${maxWidthPx}px`;
        chipEl.style.width = '';
        const height = chipEl.getBoundingClientRect().height;
        chipEl.style.maxWidth = savedMaxW;
        chipEl.style.width = savedW;
        return height;
      },
    });
  }

  return computeCalloutBandLayout({
    items,
    canvasWidthPx: canvasEl.clientWidth,
    haloColor,
  });
}

function hasAnyFallbackBadge(
  map: ReadonlyMap<string, CalloutBandLayout>,
): boolean {
  for (const layout of map.values()) {
    if (layout.fallbackBadgesById.size > 0) {
      return true;
    }
  }
  return false;
}

function areFallbackBadgeMapsEqual(
  a: ReadonlyMap<string, CalloutBandLayout>,
  b: ReadonlyMap<string, CalloutBandLayout>,
): boolean {
  const keys = new Set([...a.keys(), ...b.keys()]);
  for (const key of keys) {
    const badgesA = a.get(key)?.fallbackBadgesById;
    const badgesB = b.get(key)?.fallbackBadgesById;
    const sizeA = badgesA?.size ?? 0;
    const sizeB = badgesB?.size ?? 0;
    if (sizeA !== sizeB) {
      return false;
    }
    if (badgesA && badgesB) {
      for (const [id, badge] of badgesA) {
        if (badgesB.get(id) !== badge) {
          return false;
        }
      }
    }
  }
  return true;
}

function areCalloutLayoutMapsEqual(
  a: ReadonlyMap<string, CalloutBandLayout>,
  b: ReadonlyMap<string, CalloutBandLayout>,
): boolean {
  if (a.size !== b.size) {
    return false;
  }
  for (const [key, layoutA] of a) {
    const layoutB = b.get(key);
    if (!layoutB || !areCalloutBandLayoutsEqual(layoutA, layoutB)) {
      return false;
    }
  }
  return true;
}

function areCalloutBandLayoutsEqual(
  a: CalloutBandLayout,
  b: CalloutBandLayout,
): boolean {
  if (
    a.heightPx !== b.heightPx ||
    a.chips.length !== b.chips.length ||
    a.connectors.length !== b.connectors.length
  ) {
    return false;
  }
  for (let i = 0; i < a.chips.length; i++) {
    const ca = a.chips[i];
    const cb = b.chips[i];
    if (
      ca.id !== cb.id ||
      ca.leftPx !== cb.leftPx ||
      ca.topPx !== cb.topPx ||
      ca.maxWidthPx !== cb.maxWidthPx ||
      ca.heightPx !== cb.heightPx ||
      ca.isFallback !== cb.isFallback ||
      ca.fallbackBadge !== cb.fallbackBadge
    ) {
      return false;
    }
  }
  for (let i = 0; i < a.connectors.length; i++) {
    const ea = a.connectors[i];
    const eb = b.connectors[i];
    if (
      ea.id !== eb.id ||
      ea.colorMain !== eb.colorMain ||
      ea.haloColor !== eb.haloColor ||
      ea.stemPath !== eb.stemPath ||
      ea.haloPath !== eb.haloPath ||
      ea.anchorDotXPx !== eb.anchorDotXPx ||
      ea.anchorDotYPx !== eb.anchorDotYPx
    ) {
      return false;
    }
  }
  return true;
}

function computeMeasuredDeckGutterXs(
  cardBoxes: readonly { left: number; right: number; top: number }[],
  rootWidthPx: number,
): number[] {
  if (cardBoxes.length === 0) {
    return [];
  }
  const minTop = Math.min(...cardBoxes.map((b) => b.top));
  const row1 = cardBoxes
    .filter((b) => Math.abs(b.top - minTop) <= 4)
    .sort((a, b) => a.left - b.left);
  if (row1.length === 0) {
    return [];
  }
  const gutters: number[] = [Math.round((row1[0].left / 2) * 10) / 10];
  for (let i = 0; i < row1.length - 1; i++) {
    gutters.push(
      Math.round(((row1[i].right + row1[i + 1].left) / 2) * 10) / 10,
    );
  }
  const lastRight = row1[row1.length - 1].right;
  if (rootWidthPx > lastRight) {
    gutters.push(Math.round(((lastRight + rootWidthPx) / 2) * 10) / 10);
  }
  return gutters;
}

function areNumberArraysEqual(
  a: readonly number[],
  b: readonly number[],
): boolean {
  if (a.length !== b.length) {
    return false;
  }
  for (let i = 0; i < a.length; i++) {
    if (a[i] !== b[i]) {
      return false;
    }
  }
  return true;
}

function areCardAnchorMapsEqual(
  a: ReadonlyMap<string, ExcerptCardAnchorPoint>,
  b: ReadonlyMap<string, ExcerptCardAnchorPoint>,
): boolean {
  if (a.size !== b.size) {
    return false;
  }
  for (const [key, valA] of a) {
    const valB = b.get(key);
    if (
      !valB ||
      valA.anchorX !== valB.anchorX ||
      valA.anchorY !== valB.anchorY
    ) {
      return false;
    }
  }
  return true;
}
