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
  Component,
  ElementRef,
  computed,
  effect,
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
  buildExcerptTetherSvgPath,
  computeDeckGutterXs,
} from 'src/app/pages/timeline-render/timeline-render-scene-builder';
import {
  ExcerptCardAnchorPoint,
  ExcerptDeckViewModel,
  ExcerptTetherRoutingOptions,
  ExcerptTetherViewModel,
  TimelineSessionJumpTarget,
} from 'src/app/pages/timeline-render/types/timeline-render-scene.viewmodel';
import { DECK_GRID_ROW_GAP_PX } from 'src/app/pages/timeline-render/types/timeline-render-sizing';
import { PrincipalType } from 'src/app/utils/principal-util';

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

  private readonly deckRoot = viewChild<ElementRef<HTMLElement>>('deckRoot');
  private readonly cardsGrid = viewChild<ElementRef<HTMLElement>>('cardsGrid');
  private readonly cardElements =
    viewChildren<ElementRef<HTMLElement>>('cardElement');

  private readonly measuredLayout = signal<MeasuredDeckLayout | null>(null);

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
    if (
      measured &&
      measured.layoutKey === this.currentLayoutKey() &&
      measured.widthPx > 0
    ) {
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
    const effectiveWidth = measured.widthPx > 0 ? measured.widthPx : stageWidth;
    const widthScale =
      stageWidth > 0 && effectiveWidth > 0 ? effectiveWidth / stageWidth : 1;
    let wrappedRowLaneCounter = 0;
    return deckVm.tethers.map((tether) => {
      const anchor = measured.anchorsByCardId.get(tether.cardId);
      if (!anchor) {
        return tether;
      }
      const scaledPinX =
        widthScale === 1
          ? tether.pinX
          : Math.round(tether.pinX * widthScale * 10) / 10;
      const routing: ExcerptTetherRoutingOptions | undefined =
        tether.gridRowIndex > 0
          ? {
              gutterXs:
                measured.gutterXs.length > 0
                  ? measured.gutterXs
                  : computeDeckGutterXs(deckVm.columns, effectiveWidth),
              rowGapCorridorY:
                Math.round((anchor.anchorY - DECK_GRID_ROW_GAP_PX / 2) * 10) /
                10,
              laneIndex: wrappedRowLaneCounter++,
            }
          : undefined;
      if (
        tether.gridRowIndex === 0 &&
        scaledPinX === tether.pinX &&
        anchor.anchorX === tether.cardAnchorX &&
        anchor.anchorY === tether.cardAnchorY
      ) {
        return tether;
      }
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
      this.currentLayoutKey();
      const gridEl = this.cardsGrid()?.nativeElement;
      const cardRefs = this.cardElements();
      if (!gridEl || typeof ResizeObserver === 'undefined') {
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
        observer.disconnect();
      });
    });
  }

  /**
   * Reads rendered card offsets from the DOM so multi-row tethers terminate accurately at each card's top border.
   */
  public syncMeasuredAnchors(): void {
    const rootEl = this.deckRoot()?.nativeElement;
    const gridEl = this.cardsGrid()?.nativeElement;
    const cardRefs = this.cardElements();
    if (!rootEl || !gridEl || cardRefs.length === 0) {
      if (this.measuredLayout() !== null) {
        this.measuredLayout.set(null);
      }
      return;
    }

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
