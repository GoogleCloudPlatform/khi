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

import { InjectionToken } from '@angular/core';
import {
  TimelineExcerptKind,
  TimelineResolvedExcerptCard,
  TimelineResolvedRowHighlight,
  TimelineSceneOverlay,
} from 'src/app/common/schema/timeline-render-types';
import { StyleStoreLike } from 'src/app/store/domain/style-store';
import { Timeline } from 'src/app/store/domain/timeline';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import { BASE_ROW_HEIGHT } from 'src/app/timeline/components/style-model';
import { clampNumber } from 'src/app/utils/math-util';
import { parsePrincipal } from 'src/app/utils/principal-util';

/**
 * Height of the sticky timestamp ruler header inside TimelineFrameComponent in CSS pixels.
 */
export const TIMELINE_HEADER_HEIGHT_PX = 60;

/**
 * Extra vertical clearance appended beneath the last timeline row in CSS pixels so bottom borders never clip.
 */
export const TIMELINE_FRAME_BOTTOM_CLEARANCE_PX = 12;

/**
 * Width of the resizer gutter between the left index pane and chart canvas in CSS pixels.
 */
export const TIMELINE_GUTTER_WIDTH_PX = 8;

/**
 * Minimum width of the left resource index pane in CSS pixels so the corner indicator never clips.
 */
export const MIN_INDEX_PANE_WIDTH_PX = 300;

/**
 * Maximum width of the left resource index pane in CSS pixels to prevent pathological labels from dominating the frame.
 */
export const MAX_INDEX_PANE_WIDTH_PX = 1200;

/**
 * Minimum width of the timeline chart viewport in CSS pixels so timestamp ticks remain well spaced.
 */
export const MIN_CHART_VIEWPORT_WIDTH_PX = 1280;

/**
 * Clamped minimum width of the timeline chart viewport in CSS pixels when stage + legend approaches MAX_STAGE_WIDTH_PX.
 */
export const MIN_CLAMPED_CHART_VIEWPORT_WIDTH_PX = 960;

/**
 * Width of the right-side timeline legend panel in single-column mode in CSS pixels.
 */
export const LEGEND_SINGLE_COL_WIDTH_PX = 280;

/**
 * Width of the right-side timeline legend panel in two-column compact masonry mode in CSS pixels.
 */
export const LEGEND_TWO_COL_WIDTH_PX = 464;

/**
 * Maximum total stage width in CSS pixels so Retina 2x rendering stays within the 8192px WebGL backing store limit.
 */
export const MAX_STAGE_WIDTH_PX = 4096;

/**
 * Horizontal overdraw margin per side in CSS pixels for static timeline renders so chart and ruler canvases stay under 8192px at 2x DPR.
 */
export const TIMELINE_RENDER_HORIZONTAL_OVERDRAW_PX = 120;

/**
 * Minimum width of a single evidence deck card in CSS pixels so badges, paths, and actions remain legible.
 */
const MIN_DECK_CARD_WIDTH_PX = 380;

/**
 * Maximum width allocated to a single evidence deck card in CSS pixels so pathological lines wrap instead of stretching the stage.
 */
export const MAX_DECK_CARD_WIDTH_PX = 1000;

/**
 * Maximum preferred width per card in CSS pixels for a 4-column single-row evidence deck so 4 cards stay on one unobstructed row within Retina 2x budgets.
 */
export const MAX_FOUR_COL_CARD_WIDTH_PX = 720;

/**
 * Horizontal and bottom padding around the evidence deck CSS grid in CSS pixels.
 */
export const DECK_GRID_PADDING_PX = 12;

/**
 * Horizontal gap between adjacent card columns in the evidence deck grid in CSS pixels.
 */
export const DECK_GRID_GAP_PX = 12;

/**
 * Vertical gap between wrapped card rows in the evidence deck grid in CSS pixels so routed tethers remain clearly visible.
 */
export const DECK_GRID_ROW_GAP_PX = 24;

/**
 * Layout preset identifier for the bottom evidence deck CSS grid.
 */
export enum ExcerptDeckGridPreset {
  /** Empty deck when no evidence cards are rendered. */
  EMPTY = 'empty',
  /** Single full-width column layout for 1 card. */
  COLS_1 = 'cols-1',
  /** Two-column side-by-side layout for 2 cards. */
  COLS_2 = 'cols-2',
  /** Three-column side-by-side layout for 3 cards. */
  COLS_3 = 'cols-3',
  /** Four-column single-row layout when 4 cards fit without wrapping inside the stage limit. */
  COLS_4 = 'cols-4',
  /** Three-column wrapped multi-row grid layout for 5 or more cards. */
  GRID_3_COLS = 'grid-3-cols',
}

/**
 * Minimal height metric for a single rendered timeline row.
 */
export interface TimelineRowMetric {
  /** Unique numeric timeline domain ID for the rendered row. */
  readonly id: number;
  /** Rendered vertical row height in CSS pixels. */
  readonly heightPx: number;
}

/**
 * Planned contiguous row-highlight run positioned inside the left-outside vertical bracket gutter.
 */
export interface LeftGutterHighlightRun {
  /** Unique scene identifier for this highlight run. */
  readonly id: string;
  /** Zero-based index of the source row highlight in the input array. */
  readonly highlightOrder: number;
  /** Zero-based contiguous run index within the source row highlight. */
  readonly runIndex: number;
  /** Palette identifier referenced by the source row highlight. */
  readonly paletteId: string;
  /** Inclusive zero-based index of the first matched rendered row. */
  readonly startIndex: number;
  /** Inclusive zero-based index of the last matched rendered row. */
  readonly endIndex: number;
  /** Number of contiguous rendered rows covered by this run. */
  readonly rowSpan: number;
  /** Trimmed role label rendered on this contiguous run, or empty string for unlabeled rail-only runs. */
  readonly roleLabel: string;
  /** Primary card title line, or empty string for rail-only runs. */
  readonly labelTitle: string;
  /** Secondary card subtitle line split after the last middle-dot separator on tall cards, or empty string. */
  readonly labelSubtitle: string;
  /** True when total run height is below the tall-card threshold and renders in compact single-line mode. */
  readonly isCompact: boolean;
  /** Zero-based nesting depth of the vertical bracket measured outward from the resource index pane. */
  readonly bracketDepth: number;
  /** Stage-relative left X coordinate of the left-spine vertical bracket in CSS pixels. */
  readonly bracketLeftPx: number;
  /** Horizontal span of the bracket arms reaching to the resource index pane border in CSS pixels. */
  readonly bracketWidthPx: number;
  /** Zero-based shared card column index measured outward from the bracket zone, or -1 for rail-only runs. */
  readonly cardColumnIndex: number;
  /** Stage-relative left X coordinate of the role card in CSS pixels, or 0 for rail-only runs. */
  readonly cardLeftPx: number;
  /** Horizontal width of the role card in CSS pixels, or 0 for rail-only runs. */
  readonly cardWidthPx: number;
  /** Top Y coordinate of the role card relative to row 0 in CSS pixels, or 0 for rail-only runs. */
  readonly cardRelTopPx: number;
  /** Estimated vertical height of the role card in CSS pixels, or 0 for rail-only runs. */
  readonly cardHeightPx: number;
  /** Stage-relative left X coordinate of the horizontal stem joining the card to its bracket spine, or 0 for rail-only runs. */
  readonly stemLeftPx: number;
  /** Horizontal width of the stem joining the card to its bracket spine in CSS pixels, or 0 for rail-only runs. */
  readonly stemWidthPx: number;
  /** Top Y coordinate of the horizontal stem relative to row 0 in CSS pixels, or 0 for rail-only runs. */
  readonly stemRelTopPx: number;
}

/**
 * Planned geometry and stacked highlight runs for the left-outside vertical bracket gutter.
 */
export interface LeftGutterLayoutPlan {
  /** Total width of the left-outside gutter in CSS pixels, or 0 when no highlights match rendered rows. */
  readonly leftGutterWidthPx: number;
  /** True when the gutter is wide enough to render the uppercase ROLE column header label. */
  readonly showLeftGutterHeaderLabel: boolean;
  /** Planned highlight runs ordered from widest/outer to narrowest/inner so inner bands render on top in the DOM. */
  readonly runs: readonly LeftGutterHighlightRun[];
  /** Zero-based indices of all rendered rows covered by at least one row highlight. */
  readonly highlightedRowIndices: ReadonlySet<number>;
}

interface LeftGutterLabelLines {
  readonly labelTitle: string;
  readonly labelSubtitle: string;
}

interface LeftGutterCardMetrics {
  readonly cardWidthPx: number;
  readonly cardHeightPx: number;
}

interface PendingLeftGutterRun {
  readonly id: string;
  readonly highlightOrder: number;
  readonly runIndex: number;
  readonly paletteId: string;
  readonly startIndex: number;
  readonly endIndex: number;
  readonly rowSpan: number;
  readonly relTopPx: number;
  readonly relBottomPx: number;
  readonly runHeightPx: number;
  readonly roleLabel: string;
  readonly labelTitle: string;
  readonly labelSubtitle: string;
  readonly isCompact: boolean;
  readonly cardWidthPx: number;
  readonly cardHeightPx: number;
}

interface RowIndexInterval {
  readonly startIndex: number;
  readonly endIndex: number;
}

interface VerticalSpanInterval {
  readonly topPx: number;
  readonly bottomPx: number;
}

interface LeftGutterCardColumnAllocation {
  readonly occupied: VerticalSpanInterval[];
  widthPx: number;
}

interface PlacedLeftGutterCard {
  readonly cardColumnIndex: number;
  readonly cardRelTopPx: number;
}

/**
 * Clamped horizontal left gutter, index pane, gutter boundary, chart viewport, and legend widths in CSS pixels.
 */
interface HorizontalStageGeometry {
  /** Width of the left-outside row-highlight bracket gutter in CSS pixels, or 0 when no highlights match. */
  readonly leftGutterWidthPx: number;
  /** Clamped width of the left resource index pane in CSS pixels. */
  readonly indexPaneWidthPx: number;
  /** Left X coordinate where the timeline chart viewport starts in CSS pixels. */
  readonly chartLeftPx: number;
  /** Width of the timeline chart viewport in CSS pixels. */
  readonly chartViewportWidthPx: number;
  /** Combined width of the left gutter, index pane, divider gutter, and chart viewport in CSS pixels. */
  readonly timelineStageWidthPx: number;
  /** Width of the right-side legend column in CSS pixels, or 0 when hidden. */
  readonly legendPaneWidthPx: number;
  /** Total horizontal stage width including the right-side legend in CSS pixels. */
  readonly stageWidthPx: number;
}

/**
 * Planned column geometry and minimum horizontal stage width for the bottom evidence deck.
 */
export interface ExcerptDeckLayoutPlan {
  /** Selected CSS grid preset for the visible evidence deck cards. */
  readonly preset: ExcerptDeckGridPreset;
  /** Number of horizontal columns in the evidence deck grid, or 0 when empty. */
  readonly columns: number;
  /** Minimum horizontal stage width in CSS pixels required to fit the deck columns cleanly. */
  readonly requiredDeckWidthPx: number;
}

const INDEX_ROW_LEFT_BORDER_PX = 5;
const INDEX_ROW_BASE_LEFT_PADDING_PX = 4;
const INDEX_ROW_INDENT_PER_LAYER_PX = 4;
const INDEX_ROW_RIGHT_PADDING_PX = 8;
const INDEX_ROW_GRID_GAP_PX = 4;
const INDEX_ROW_GRID_COLUMN_GAPS = 3;
const INDEX_ICON_MIN_PX = 12;
const INDEX_ICON_MAX_PX = 18;
const INDEX_ICON_HEIGHT_RATIO = 0.64;
const INDEX_NAME_FONT_MIN_PX = 10;
const INDEX_NAME_FONT_MAX_PX = 14;
const INDEX_NAME_FONT_HEIGHT_RATIO = 0.52;
const INDEX_NAME_FONT_WEIGHT = 400;
const INDEX_CHIP_FONT_MIN_PX = 8;
const INDEX_CHIP_FONT_MAX_PX = 10;
const INDEX_CHIP_FONT_HEIGHT_RATIO = 0.4;
const INDEX_CHIP_FONT_WEIGHT = 500;
const INDEX_CHIP_MIN_CONTENT_WIDTH_PX = 24;
const INDEX_CHIP_HORIZONTAL_CHROME_PX = 12;
const INDEX_CHIP_LETTER_SPACING_PX = 0.5;
const INDEX_NAME_TO_CHIP_GAP_PX = 8;
const INDEX_SUBPIXEL_SAFETY_PX = 4;
const LEFT_GUTTER_OUTER_PADDING_PX = 6;
const LEFT_GUTTER_INNER_GAP_PX = 2;
const LEFT_GUTTER_CARD_COLUMN_GAP_PX = 6;
const LEFT_GUTTER_CARD_TO_BRACKET_GAP_PX = 6;
const LEFT_GUTTER_HEADER_LABEL_MIN_WIDTH_PX = 56;
const LEFT_GUTTER_COMPACT_HEIGHT_THRESHOLD_PX = 38;
const LEFT_GUTTER_COMPACT_BRACKET_WIDTH_PX = 8;
const LEFT_GUTTER_TALL_BRACKET_WIDTH_PX = 10;
const LEFT_GUTTER_BRACKET_NEST_STEP_PX = 10;
const LEFT_GUTTER_COMPACT_MAX_CARD_WIDTH_PX = 156;
const LEFT_GUTTER_TALL_MAX_CARD_WIDTH_PX = 140;
const LEFT_GUTTER_COMPACT_CARD_HEIGHT_PX = 19;
const LEFT_GUTTER_TALL_SINGLE_LINE_CARD_HEIGHT_PX = 20;
const LEFT_GUTTER_TALL_MULTI_LINE_CARD_HEIGHT_PX = 32;
const LEFT_GUTTER_CARD_VERTICAL_GAP_PX = 3;
const LEFT_GUTTER_CARD_SPAN_OVERHANG_PX = 10;
const LEFT_GUTTER_BRACKET_STEM_INSET_PX = 4;
const LEFT_GUTTER_STEM_HALF_HEIGHT_PX = 1;
const LEFT_GUTTER_TITLE_FONT = '700 10px Roboto, sans-serif';
const LEFT_GUTTER_SUBTITLE_FONT = '600 9px Roboto, sans-serif';
const LEFT_GUTTER_TITLE_LETTER_SPACING_PX = 0.2;
const LEFT_GUTTER_SUBTITLE_LETTER_SPACING_PX = 0.1;
// Horizontal chrome matches CSS box-sizing: border-box (3.5px left accent + 1px right border + horizontal padding, rounded up).
const LEFT_GUTTER_COMPACT_CARD_CHROME_PX = 17;
const LEFT_GUTTER_TALL_CARD_CHROME_PX = 19;
const LEFT_GUTTER_TEXT_SUBPIXEL_SAFETY_PX = 4;
const LEFT_GUTTER_LABEL_SEPARATOR = ' · ';
const DECK_HEADER_BADGE_FONT = '500 10px Roboto, sans-serif';
const DECK_HEADER_KIND_FONT = '500 9px Roboto, sans-serif';
const DECK_HEADER_PATH_FONT = '400 11px "Google Sans Code", monospace';
const DECK_HEADER_TIME_FONT = '400 10px "Google Sans Code", monospace';
const DECK_HEADER_ACTION_FONT = '500 10px Roboto, sans-serif';
const DECK_TITLE_FONT = '500 11px Roboto, sans-serif';
const DECK_SUBTITLE_FONT = '400 11px Roboto, sans-serif';
const DECK_PRINCIPAL_BY_FONT = '400 10px Roboto, sans-serif';
const DECK_PRINCIPAL_TYPE_FONT = '700 9px Roboto, sans-serif';
const DECK_PRINCIPAL_NAME_FONT = '400 10px "Google Sans Code", monospace';
const DECK_PRINCIPAL_CHROME_PX = 18;
const DECK_META_FONT = '400 10px "Google Sans Code", monospace';
const DECK_CODE_FONT = '400 11px "Google Sans Code", monospace';
const DECK_NOTE_FONT = '400 11px Roboto, sans-serif';
const DECK_CARD_HORIZONTAL_CHROME_PX = 26;
const DECK_HEADER_GAPS_AND_PILLS_CHROME_PX = 64;
const DECK_DIFF_LINE_CHROME_PX = 106;
const DECK_LOG_LINE_CHROME_PX = 44;
const DECK_NOTE_TAG_AND_GAP_PX = 46;
const DECK_CALLOUT_LANE_HEIGHT_PX = 24;
const DECK_CALLOUT_BAND_PADDING_PX = 6;
const DECK_CARD_SUBPIXEL_SAFETY_PX = 4;
const FALLBACK_CHAR_WIDTH_RATIO = 0.6;

/**
 * Measures rendered single-line text width in CSS pixels for a CSS font shorthand specification.
 */
export type TextWidthMeasurer = (text: string, font: string) => number;

/**
 * Injection token supplying the TextWidthMeasurer used to fit timeline render stages to content.
 */
export const TIMELINE_TEXT_WIDTH_MEASURER =
  new InjectionToken<TextWidthMeasurer>('TIMELINE_TEXT_WIDTH_MEASURER', {
    providedIn: 'root',
    factory: createCanvasTextWidthMeasurer,
  });

/**
 * Fitted CSS pixel dimensions for the rendered timeline stage and its internal panes.
 */
export interface TimelineStageDimensions {
  /** Width of the left-outside row-highlight bracket gutter in CSS pixels, or 0 when no highlights match. */
  readonly leftGutterWidthPx: number;
  /** Fitted width of the left resource hierarchy index pane in CSS pixels. */
  readonly indexPaneWidthPx: number;
  /** Width of the timeline chart viewport in CSS pixels. */
  readonly chartViewportWidthPx: number;
  /** Combined width of the left gutter, index pane, divider gutter, and chart viewport in CSS pixels. */
  readonly timelineStageWidthPx: number;
  /** Width of the right-side legend column in CSS pixels, or 0 when hidden. */
  readonly legendPaneWidthPx: number;
  /** Total horizontal stage width in CSS pixels across left gutter, index pane, divider gutter, chart viewport, and legend. */
  readonly stageWidthPx: number;
  /** Total vertical height of the timeline frame including ruler header, rows, and bottom clearance in CSS pixels. */
  readonly timelineFrameHeightPx: number;
  /** Planned bottom evidence deck layout reused when building the scene ViewModel. */
  readonly deckPlan: ExcerptDeckLayoutPlan;
}

/**
 * Creates a TextWidthMeasurer backed by an offscreen HTMLCanvasElement 2D context.
 */
export function createCanvasTextWidthMeasurer(): TextWidthMeasurer {
  let ctx: CanvasRenderingContext2D | null | undefined;
  let currentFont = '';
  return (text: string, font: string): number => {
    if (text.length === 0) {
      return 0;
    }
    if (ctx === undefined) {
      ctx =
        typeof document !== 'undefined'
          ? document.createElement('canvas').getContext('2d')
          : null;
    }
    if (ctx) {
      if (currentFont !== font) {
        ctx.font = font;
        currentFont = font;
      }
      return ctx.measureText(text).width;
    }
    const fontSizeMatch = /(\d+(?:\.\d+)?)px/.exec(font);
    const fontSizePx = fontSizeMatch ? Number(fontSizeMatch[1]) : 12;
    return text.length * fontSizePx * FALLBACK_CHAR_WIDTH_RATIO;
  };
}

/**
 * Calculates the fitted left index pane width in CSS pixels to hold rendered timeline names and type chips without truncation.
 */
function calculateIndexPaneWidthPx(
  timelines: readonly ReadonlyDomainElement<Timeline>[],
  styleStore: StyleStoreLike,
  measureText: TextWidthMeasurer,
): number {
  let requiredWidthPx = MIN_INDEX_PANE_WIDTH_PX;

  for (const timeline of timelines) {
    const rowHeightPx = resolveTimelineRowHeightPx(timeline, styleStore);
    const leftPaddingPx = Math.max(
      0,
      INDEX_ROW_BASE_LEFT_PADDING_PX +
        (timeline.layer - 1) * INDEX_ROW_INDENT_PER_LAYER_PX,
    );
    const iconSizePx = clampNumber(
      rowHeightPx * INDEX_ICON_HEIGHT_RATIO,
      INDEX_ICON_MIN_PX,
      INDEX_ICON_MAX_PX,
    );
    const nameFontPx = clampNumber(
      rowHeightPx * INDEX_NAME_FONT_HEIGHT_RATIO,
      INDEX_NAME_FONT_MIN_PX,
      INDEX_NAME_FONT_MAX_PX,
    );
    const nameWidthPx = measureText(
      timeline.name,
      `${INDEX_NAME_FONT_WEIGHT} ${nameFontPx}px Roboto, sans-serif`,
    );

    let chipBlockWidthPx = 0;
    const chipLabel = timeline.type.label;
    if (chipLabel) {
      const chipFontPx = clampNumber(
        rowHeightPx * INDEX_CHIP_FONT_HEIGHT_RATIO,
        INDEX_CHIP_FONT_MIN_PX,
        INDEX_CHIP_FONT_MAX_PX,
      );
      const chipTextWidthPx =
        measureText(
          chipLabel,
          `${INDEX_CHIP_FONT_WEIGHT} ${chipFontPx}px Roboto, sans-serif`,
        ) +
        chipLabel.length * INDEX_CHIP_LETTER_SPACING_PX;
      chipBlockWidthPx =
        INDEX_NAME_TO_CHIP_GAP_PX +
        Math.max(INDEX_CHIP_MIN_CONTENT_WIDTH_PX, chipTextWidthPx) +
        INDEX_CHIP_HORIZONTAL_CHROME_PX;
    }

    const rowRequiredWidthPx = Math.ceil(
      INDEX_ROW_LEFT_BORDER_PX +
        leftPaddingPx +
        iconSizePx * 3 +
        INDEX_ROW_GRID_GAP_PX * INDEX_ROW_GRID_COLUMN_GAPS +
        nameWidthPx +
        chipBlockWidthPx +
        INDEX_ROW_RIGHT_PADDING_PX +
        INDEX_SUBPIXEL_SAFETY_PX,
    );
    requiredWidthPx = Math.max(requiredWidthPx, rowRequiredWidthPx);
  }

  return clampNumber(
    requiredWidthPx,
    MIN_INDEX_PANE_WIDTH_PX,
    MAX_INDEX_PANE_WIDTH_PX,
  );
}

const EXCERPT_KIND_LABELS: Readonly<Record<TimelineExcerptKind, string>> = {
  [TimelineExcerptKind.DIFF]: 'DIFF',
  [TimelineExcerptKind.MANIFEST]: 'MANIFEST',
  [TimelineExcerptKind.LOG]: 'LOG',
};

const EXCERPT_ACTION_LABELS: Readonly<Record<TimelineExcerptKind, string>> = {
  [TimelineExcerptKind.DIFF]: 'Open Diff',
  [TimelineExcerptKind.MANIFEST]: 'Open Manifest',
  [TimelineExcerptKind.LOG]: 'Open Log',
};

/**
 * Returns the uppercase kind pill text for an evidence deck card.
 */
export function getExcerptKindLabel(kind: TimelineExcerptKind): string {
  return EXCERPT_KIND_LABELS[kind];
}

/**
 * Returns the interactive jump button label for a diff, manifest, or log evidence deck card.
 */
export function getExcerptActionLabel(kind: TimelineExcerptKind): string {
  return EXCERPT_ACTION_LABELS[kind];
}

/**
 * Measures the unclamped single-line horizontal width of an evidence excerpt card in CSS pixels.
 */
function measureExcerptCardUnclampedWidthPx(
  card: TimelineResolvedExcerptCard,
  measureText: TextWidthMeasurer,
): number {
  const isDiff = card.kind === TimelineExcerptKind.DIFF;
  const kindTag = getExcerptKindLabel(card.kind);
  const actionLabel = getExcerptActionLabel(card.kind);

  const headerTopRowWidthPx =
    measureText(card.badge, DECK_HEADER_BADGE_FONT) +
    measureText(kindTag, DECK_HEADER_KIND_FONT) +
    measureText(card.resourcePath, DECK_HEADER_PATH_FONT) +
    measureText(card.timeLabel, DECK_HEADER_TIME_FONT) +
    measureText(actionLabel, DECK_HEADER_ACTION_FONT) +
    DECK_HEADER_GAPS_AND_PILLS_CHROME_PX +
    DECK_CARD_HORIZONTAL_CHROME_PX;

  const subtitleExtraPx = card.subtitle
    ? 8 + measureText(card.subtitle, DECK_SUBTITLE_FONT)
    : 0;
  const titleRowWidthPx =
    measureText(card.title, DECK_TITLE_FONT) +
    subtitleExtraPx +
    DECK_CARD_HORIZONTAL_CHROME_PX;

  let maxRowWidthPx = Math.max(headerTopRowWidthPx, titleRowWidthPx);

  const trimmedPrincipal = card.principal?.trim() ?? '';
  if (trimmedPrincipal !== '') {
    const parsedPrincipal = parsePrincipal(trimmedPrincipal);
    const principalRowWidthPx =
      measureText('by', DECK_PRINCIPAL_BY_FONT) +
      measureText(parsedPrincipal.type, DECK_PRINCIPAL_TYPE_FONT) +
      measureText(parsedPrincipal.short, DECK_PRINCIPAL_NAME_FONT) +
      DECK_PRINCIPAL_CHROME_PX +
      DECK_CARD_HORIZONTAL_CHROME_PX;
    maxRowWidthPx = Math.max(maxRowWidthPx, principalRowWidthPx);
  }

  const metaSegments: string[] = [];
  if (card.logTimestamp) {
    metaSegments.push(`timestamp=${card.logTimestamp}`);
  }
  if (card.insertId) {
    metaSegments.push(`insertId=${card.insertId}`);
  }
  if (metaSegments.length > 0) {
    const metaRowWidthPx =
      measureText(metaSegments.join('  '), DECK_META_FONT) +
      DECK_CARD_HORIZONTAL_CHROME_PX;
    maxRowWidthPx = Math.max(maxRowWidthPx, metaRowWidthPx);
  }

  const lineChromePx = isDiff
    ? DECK_DIFF_LINE_CHROME_PX
    : DECK_LOG_LINE_CHROME_PX;
  for (const line of card.lines) {
    const lineRowWidthPx =
      measureText(line.text, DECK_CODE_FONT) + lineChromePx;
    maxRowWidthPx = Math.max(maxRowWidthPx, lineRowWidthPx);
  }

  if (card.note) {
    const noteRowWidthPx =
      DECK_NOTE_TAG_AND_GAP_PX +
      measureText(card.note, DECK_NOTE_FONT) +
      DECK_CARD_HORIZONTAL_CHROME_PX;
    maxRowWidthPx = Math.max(maxRowWidthPx, noteRowWidthPx);
  }

  return Math.max(
    MIN_DECK_CARD_WIDTH_PX,
    Math.ceil(maxRowWidthPx + DECK_CARD_SUBPIXEL_SAFETY_PX),
  );
}

/**
 * Plans the bottom evidence deck grid preset, column count, and required horizontal stage width in CSS pixels.
 */
export function planExcerptDeckLayout(
  excerpts: readonly TimelineResolvedExcerptCard[],
  measureText: TextWidthMeasurer,
): ExcerptDeckLayoutPlan {
  if (excerpts.length === 0) {
    return {
      preset: ExcerptDeckGridPreset.EMPTY,
      columns: 0,
      requiredDeckWidthPx: 0,
    };
  }

  let rawMaxCardWidthPx = MIN_DECK_CARD_WIDTH_PX;
  for (const card of excerpts) {
    rawMaxCardWidthPx = Math.max(
      rawMaxCardWidthPx,
      measureExcerptCardUnclampedWidthPx(card, measureText),
    );
  }
  const clampedMaxCardWidthPx = Math.min(
    rawMaxCardWidthPx,
    MAX_DECK_CARD_WIDTH_PX,
  );

  let preset: ExcerptDeckGridPreset;
  let columns: number;
  let effectiveCardWidthPx = clampedMaxCardWidthPx;
  switch (excerpts.length) {
    case 1:
      preset = ExcerptDeckGridPreset.COLS_1;
      columns = 1;
      break;
    case 2:
      preset = ExcerptDeckGridPreset.COLS_2;
      columns = 2;
      break;
    case 3:
      preset = ExcerptDeckGridPreset.COLS_3;
      columns = 3;
      break;
    case 4: {
      // Keeps <= 4 cards in a single unobstructed horizontal row so no row-2 leader lines cross row-1 cards; long code/note lines wrap inside each card.
      preset = ExcerptDeckGridPreset.COLS_4;
      columns = 4;
      effectiveCardWidthPx = Math.min(
        clampedMaxCardWidthPx,
        MAX_FOUR_COL_CARD_WIDTH_PX,
      );
      break;
    }
    default:
      preset = ExcerptDeckGridPreset.GRID_3_COLS;
      columns = 3;
      break;
  }

  const requiredDeckWidthPx = Math.ceil(
    DECK_GRID_PADDING_PX * 2 +
      columns * effectiveCardWidthPx +
      (columns - 1) * DECK_GRID_GAP_PX,
  );

  return {
    preset,
    columns,
    requiredDeckWidthPx,
  };
}

/**
 * Estimates the vertical height of an evidence excerpt card in CSS pixels, accounting for line wrapping at clamped column widths.
 */
export function estimateExcerptCardHeightPx(
  card: TimelineResolvedExcerptCard,
  colWidthPx: number,
  hasQueryMetadata: boolean,
  measureText: TextWidthMeasurer,
): number {
  const isDiff = card.kind === TimelineExcerptKind.DIFF;
  const lineChromePx = isDiff
    ? DECK_DIFF_LINE_CHROME_PX
    : DECK_LOG_LINE_CHROME_PX;
  const availableLineTextWidthPx = Math.max(80, colWidthPx - lineChromePx);

  let visualLineCount = 0;
  for (const line of card.lines) {
    const lineTextWidthPx = measureText(line.text, DECK_CODE_FONT);
    visualLineCount += Math.max(
      1,
      Math.ceil(lineTextWidthPx / availableLineTextWidthPx),
    );
  }
  visualLineCount = Math.max(1, visualLineCount);

  let principalHeightPx = 0;
  const trimmedPrincipal = card.principal?.trim() ?? '';
  if (trimmedPrincipal !== '') {
    const parsedPrincipal = parsePrincipal(trimmedPrincipal);
    const principalPrefixWidthPx =
      measureText('by', DECK_PRINCIPAL_BY_FONT) +
      measureText(parsedPrincipal.type, DECK_PRINCIPAL_TYPE_FONT) +
      DECK_PRINCIPAL_CHROME_PX +
      DECK_CARD_HORIZONTAL_CHROME_PX;
    const availablePrincipalNameWidthPx = Math.max(
      80,
      colWidthPx - principalPrefixWidthPx,
    );
    const principalRows = Math.max(
      1,
      Math.ceil(
        measureText(parsedPrincipal.short, DECK_PRINCIPAL_NAME_FONT) /
          availablePrincipalNameWidthPx,
      ),
    );
    principalHeightPx = 4 + principalRows * 16;
  }

  let noteHeightPx = 0;
  if (card.note) {
    const availableNoteTextWidthPx = Math.max(
      80,
      colWidthPx - DECK_NOTE_TAG_AND_GAP_PX - DECK_CARD_HORIZONTAL_CHROME_PX,
    );
    const noteRows = Math.max(
      1,
      Math.ceil(
        measureText(card.note, DECK_NOTE_FONT) / availableNoteTextWidthPx,
      ),
    );
    noteHeightPx = 12 + noteRows * 18;
  }

  let calloutsHeightPx = 0;
  if (card.callouts && card.callouts.length > 0) {
    const annotatedLines = new Set<number>();
    let labeledCount = 0;
    for (const callout of card.callouts) {
      if (callout.label !== undefined && callout.label !== '') {
        labeledCount++;
        annotatedLines.add(callout.lineIndex);
      }
    }
    calloutsHeightPx =
      labeledCount * DECK_CALLOUT_LANE_HEIGHT_PX +
      annotatedLines.size * DECK_CALLOUT_BAND_PADDING_PX;
  }

  return (
    52 +
    principalHeightPx +
    (hasQueryMetadata ? 20 : 0) +
    visualLineCount * 20 +
    calloutsHeightPx +
    noteHeightPx +
    16
  );
}

/**
 * Resolves clamped horizontal left gutter, index pane, divider gutter, chart viewport, and legend widths in CSS pixels.
 */
export function resolveHorizontalStageGeometry(
  rawIndexPaneWidthPx: number,
  requiredDeckWidthPx: number,
  rawLegendPaneWidthPx = 0,
  rawLeftGutterWidthPx = 0,
): HorizontalStageGeometry {
  const leftGutterWidthPx = Number.isFinite(rawLeftGutterWidthPx)
    ? Math.max(0, Math.ceil(rawLeftGutterWidthPx))
    : 0;
  const indexPaneWidthPx = clampNumber(
    Number.isFinite(rawIndexPaneWidthPx)
      ? Math.ceil(rawIndexPaneWidthPx)
      : MIN_INDEX_PANE_WIDTH_PX,
    MIN_INDEX_PANE_WIDTH_PX,
    MAX_INDEX_PANE_WIDTH_PX,
  );
  const requestedLegendWidthPx = Number.isFinite(rawLegendPaneWidthPx)
    ? Math.max(0, Math.ceil(rawLegendPaneWidthPx))
    : 0;
  const chartLeftPx =
    leftGutterWidthPx + indexPaneWidthPx + TIMELINE_GUTTER_WIDTH_PX;
  const unclampedBaselineWidthPx =
    chartLeftPx + MIN_CHART_VIEWPORT_WIDTH_PX + requestedLegendWidthPx;

  if (unclampedBaselineWidthPx > MAX_STAGE_WIDTH_PX) {
    const chartViewportWidthPx = Math.max(
      MIN_CLAMPED_CHART_VIEWPORT_WIDTH_PX,
      MAX_STAGE_WIDTH_PX - requestedLegendWidthPx - chartLeftPx,
    );
    const timelineStageWidthPx = chartLeftPx + chartViewportWidthPx;
    const legendPaneWidthPx = Math.max(
      0,
      Math.min(
        requestedLegendWidthPx,
        MAX_STAGE_WIDTH_PX - timelineStageWidthPx,
      ),
    );
    const stageWidthPx = timelineStageWidthPx + legendPaneWidthPx;
    return {
      leftGutterWidthPx,
      indexPaneWidthPx,
      chartLeftPx,
      chartViewportWidthPx,
      timelineStageWidthPx,
      legendPaneWidthPx,
      stageWidthPx,
    };
  }

  const stageWidthPx = Math.min(
    Math.max(unclampedBaselineWidthPx, requiredDeckWidthPx),
    MAX_STAGE_WIDTH_PX,
  );
  const legendPaneWidthPx = requestedLegendWidthPx;
  const chartViewportWidthPx = Math.max(
    MIN_CHART_VIEWPORT_WIDTH_PX,
    stageWidthPx - legendPaneWidthPx - chartLeftPx,
  );
  const timelineStageWidthPx = chartLeftPx + chartViewportWidthPx;

  return {
    leftGutterWidthPx,
    indexPaneWidthPx,
    chartLeftPx,
    chartViewportWidthPx,
    timelineStageWidthPx,
    legendPaneWidthPx,
    stageWidthPx,
  };
}

/**
 * Clamps total timeline frame height in CSS pixels so at least one row and bottom clearance remain visible beneath the ruler header.
 */
export function clampTimelineFrameHeightPx(rowsTotalHeightPx: number): number {
  return Math.max(
    TIMELINE_HEADER_HEIGHT_PX +
      BASE_ROW_HEIGHT +
      TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
    Math.ceil(
      TIMELINE_HEADER_HEIGHT_PX +
        rowsTotalHeightPx +
        TIMELINE_FRAME_BOTTOM_CLEARANCE_PX,
    ),
  );
}

/**
 * Calculates the total timeline frame height in CSS pixels from the ruler header and rendered rows.
 */
export function calculateTimelineFrameHeightPx(
  timelines: readonly ReadonlyDomainElement<Timeline>[],
  styleStore: StyleStoreLike,
): number {
  let rowsHeightPx = 0;
  for (const timeline of timelines) {
    rowsHeightPx += resolveTimelineRowHeightPx(timeline, styleStore);
  }
  return clampTimelineFrameHeightPx(rowsHeightPx);
}

/**
 * Calculates fitted CSS pixel dimensions for the timeline stage so the left gutter, index labels, legend columns, and deck cards expand stage width horizontally.
 */
export function calculateTimelineStageDimensions(
  timelines: readonly ReadonlyDomainElement<Timeline>[],
  styleStore: StyleStoreLike,
  measureText: TextWidthMeasurer,
  overlay?: TimelineSceneOverlay | null,
  legendPaneWidthPx = 0,
): TimelineStageDimensions {
  const rowMetrics: TimelineRowMetric[] = timelines.map((timeline) => ({
    id: timeline.id,
    heightPx: resolveTimelineRowHeightPx(timeline, styleStore),
  }));
  const leftGutterPlan = planLeftGutterLayout(
    rowMetrics,
    overlay?.rowHighlights ?? [],
    measureText,
  );
  const rawIndexPaneWidthPx = calculateIndexPaneWidthPx(
    timelines,
    styleStore,
    measureText,
  );
  const deckPlan = planExcerptDeckLayout(overlay?.excerpts ?? [], measureText);
  const horizontal = resolveHorizontalStageGeometry(
    rawIndexPaneWidthPx,
    deckPlan.requiredDeckWidthPx,
    legendPaneWidthPx,
    leftGutterPlan.leftGutterWidthPx,
  );
  const timelineFrameHeightPx = calculateTimelineFrameHeightPx(
    timelines,
    styleStore,
  );

  return {
    leftGutterWidthPx: horizontal.leftGutterWidthPx,
    indexPaneWidthPx: horizontal.indexPaneWidthPx,
    chartViewportWidthPx: horizontal.chartViewportWidthPx,
    timelineStageWidthPx: horizontal.timelineStageWidthPx,
    legendPaneWidthPx: horizontal.legendPaneWidthPx,
    stageWidthPx: horizontal.stageWidthPx,
    timelineFrameHeightPx,
    deckPlan,
  };
}

function splitLeftGutterLabelLines(
  roleLabel: string,
  isCompact: boolean,
): LeftGutterLabelLines {
  if (!roleLabel) {
    return { labelTitle: '', labelSubtitle: '' };
  }
  if (isCompact) {
    return { labelTitle: roleLabel, labelSubtitle: '' };
  }
  const separatorIndex = roleLabel.lastIndexOf(LEFT_GUTTER_LABEL_SEPARATOR);
  if (separatorIndex !== -1) {
    // Callers pass a pre-trimmed label, so both sides of a matched ' · ' separator always contain non-whitespace text.
    return {
      labelTitle: roleLabel.slice(0, separatorIndex).trim(),
      labelSubtitle: roleLabel
        .slice(separatorIndex + LEFT_GUTTER_LABEL_SEPARATOR.length)
        .trim(),
    };
  }
  return { labelTitle: roleLabel, labelSubtitle: '' };
}

function measureLeftGutterCardMetrics(
  lines: LeftGutterLabelLines,
  isCompact: boolean,
  measureText: TextWidthMeasurer,
): LeftGutterCardMetrics {
  if (!lines.labelTitle) {
    return { cardWidthPx: 0, cardHeightPx: 0 };
  }
  const titleWidthPx =
    measureText(lines.labelTitle, LEFT_GUTTER_TITLE_FONT) +
    lines.labelTitle.length * LEFT_GUTTER_TITLE_LETTER_SPACING_PX;
  if (isCompact) {
    const cardWidthPx = Math.min(
      LEFT_GUTTER_COMPACT_MAX_CARD_WIDTH_PX,
      Math.ceil(
        titleWidthPx +
          LEFT_GUTTER_COMPACT_CARD_CHROME_PX +
          LEFT_GUTTER_TEXT_SUBPIXEL_SAFETY_PX,
      ),
    );
    return {
      cardWidthPx,
      cardHeightPx: LEFT_GUTTER_COMPACT_CARD_HEIGHT_PX,
    };
  }
  const subtitleWidthPx = lines.labelSubtitle
    ? measureText(lines.labelSubtitle, LEFT_GUTTER_SUBTITLE_FONT) +
      lines.labelSubtitle.length * LEFT_GUTTER_SUBTITLE_LETTER_SPACING_PX
    : 0;
  const rawTallWidthPx = Math.ceil(
    Math.max(titleWidthPx, subtitleWidthPx) +
      LEFT_GUTTER_TALL_CARD_CHROME_PX +
      LEFT_GUTTER_TEXT_SUBPIXEL_SAFETY_PX,
  );
  const cardWidthPx = Math.min(
    LEFT_GUTTER_TALL_MAX_CARD_WIDTH_PX,
    rawTallWidthPx,
  );
  const wrapsPlainTitle =
    !lines.labelSubtitle && rawTallWidthPx > LEFT_GUTTER_TALL_MAX_CARD_WIDTH_PX;
  const cardHeightPx =
    lines.labelSubtitle || wrapsPlainTitle
      ? LEFT_GUTTER_TALL_MULTI_LINE_CARD_HEIGHT_PX
      : LEFT_GUTTER_TALL_SINGLE_LINE_CARD_HEIGHT_PX;
  return { cardWidthPx, cardHeightPx };
}

function intervalsOverlap(
  interval: RowIndexInterval,
  startIndex: number,
  endIndex: number,
): boolean {
  return interval.startIndex <= endIndex && startIndex <= interval.endIndex;
}

function subtractForbiddenIntervals(
  rangeStart: number,
  rangeEnd: number,
  cardHeightPx: number,
  occupied: readonly VerticalSpanInterval[],
): { start: number; end: number }[] {
  if (rangeEnd < rangeStart) {
    return [];
  }
  const gap = LEFT_GUTTER_CARD_VERTICAL_GAP_PX;
  let freeIntervals: { start: number; end: number }[] = [
    { start: rangeStart, end: rangeEnd },
  ];
  for (const occ of occupied) {
    const blockStart = occ.topPx - gap - cardHeightPx;
    const blockEnd = occ.bottomPx + gap;
    const nextIntervals: { start: number; end: number }[] = [];
    for (const seg of freeIntervals) {
      if (blockEnd <= seg.start || blockStart >= seg.end) {
        nextIntervals.push(seg);
        continue;
      }
      if (blockStart > seg.start) {
        nextIntervals.push({ start: seg.start, end: blockStart });
      }
      if (blockEnd < seg.end) {
        nextIntervals.push({ start: blockEnd, end: seg.end });
      }
    }
    freeIntervals = nextIntervals;
    if (freeIntervals.length === 0) {
      return [];
    }
  }
  return freeIntervals;
}

function findCollisionFreeCardTopPx(
  spanTopPx: number,
  spanBottomPx: number,
  cardHeightPx: number,
  occupied: readonly VerticalSpanInterval[],
): number | null {
  const idealTopPx = spanTopPx + (spanBottomPx - spanTopPx - cardHeightPx) / 2;
  const allowedMinTopPx = Math.min(spanTopPx, idealTopPx);
  const allowedMaxTopPx = Math.max(spanBottomPx - cardHeightPx, idealTopPx);
  const gap = LEFT_GUTTER_CARD_VERTICAL_GAP_PX;

  const collidesAt = (candidateTopPx: number): boolean =>
    occupied.some(
      (occ) =>
        candidateTopPx < occ.bottomPx + gap &&
        candidateTopPx + cardHeightPx > occ.topPx - gap,
    );

  if (!collidesAt(idealTopPx)) {
    return Math.round(idealTopPx * 10) / 10;
  }

  // Pass 1: stay strictly inside the bracket's vertical bounds and center in the widest free sub-interval.
  const strictFree = subtractForbiddenIntervals(
    allowedMinTopPx,
    allowedMaxTopPx,
    cardHeightPx,
    occupied,
  );
  if (strictFree.length > 0) {
    let bestSeg = strictFree[0];
    let bestLen = bestSeg.end - bestSeg.start;
    let bestDist = Math.abs((bestSeg.start + bestSeg.end) / 2 - idealTopPx);
    for (let i = 1; i < strictFree.length; i++) {
      const seg = strictFree[i];
      const len = seg.end - seg.start;
      const dist = Math.abs((seg.start + seg.end) / 2 - idealTopPx);
      if (len > bestLen || (len === bestLen && dist < bestDist)) {
        bestSeg = seg;
        bestLen = len;
        bestDist = dist;
      }
    }
    return Math.round(((bestSeg.start + bestSeg.end) / 2) * 10) / 10;
  }

  // Pass 2: allow small vertical overhang while keeping the card stem strictly inside the bracket spine so real 25+15px nested subtrees stay in column 0.
  const minStemBoundTopPx =
    spanTopPx + LEFT_GUTTER_BRACKET_STEM_INSET_PX - cardHeightPx / 2;
  const maxStemBoundTopPx =
    spanBottomPx - LEFT_GUTTER_BRACKET_STEM_INSET_PX - cardHeightPx / 2;
  const relaxedMinTopPx = Math.max(
    minStemBoundTopPx,
    allowedMinTopPx - LEFT_GUTTER_CARD_SPAN_OVERHANG_PX,
  );
  const relaxedMaxTopPx = Math.min(
    maxStemBoundTopPx,
    allowedMaxTopPx + LEFT_GUTTER_CARD_SPAN_OVERHANG_PX,
  );
  const relaxedFree = subtractForbiddenIntervals(
    relaxedMinTopPx,
    relaxedMaxTopPx,
    cardHeightPx,
    occupied,
  );
  if (relaxedFree.length === 0) {
    return null;
  }

  // Pick the nearest collision-free coordinate to idealTopPx to minimize overhang outside the bracket span.
  let bestTopPx = clampNumber(
    idealTopPx,
    relaxedFree[0].start,
    relaxedFree[0].end,
  );
  let bestDist = Math.abs(bestTopPx - idealTopPx);
  for (let i = 1; i < relaxedFree.length; i++) {
    const candidate = clampNumber(
      idealTopPx,
      relaxedFree[i].start,
      relaxedFree[i].end,
    );
    const dist = Math.abs(candidate - idealTopPx);
    if (dist < bestDist) {
      bestTopPx = candidate;
      bestDist = dist;
    }
  }
  return Math.round(bestTopPx * 10) / 10;
}

/**
 * Plans left-outside bracket gutter geometry with tight nested bracket rails, shared vertical-sliding card columns, and repeated labels on disjoint runs.
 */
export function planLeftGutterLayout(
  rows: readonly TimelineRowMetric[],
  rowHighlights: readonly TimelineResolvedRowHighlight[],
  measureText: TextWidthMeasurer,
): LeftGutterLayoutPlan {
  const highlightedRowIndices = new Set<number>();
  if (rows.length === 0 || rowHighlights.length === 0) {
    return {
      leftGutterWidthPx: 0,
      showLeftGutterHeaderLabel: false,
      runs: [],
      highlightedRowIndices,
    };
  }

  const rowIndexById = new Map<number, number>();
  const rowTopPxByIndex: number[] = [];
  const rowBottomPxByIndex: number[] = [];
  let cursorRelY = 0;
  for (let i = 0; i < rows.length; i++) {
    rowIndexById.set(rows[i].id, i);
    rowTopPxByIndex.push(cursorRelY);
    cursorRelY += rows[i].heightPx;
    rowBottomPxByIndex.push(cursorRelY);
  }

  const pendingRuns: PendingLeftGutterRun[] = [];
  for (
    let highlightOrder = 0;
    highlightOrder < rowHighlights.length;
    highlightOrder++
  ) {
    const rh = rowHighlights[highlightOrder];
    const matchedIndices: number[] = [];
    const seenIndices = new Set<number>();
    for (const timelineId of rh.timelineIds) {
      const rowIndex = rowIndexById.get(timelineId);
      if (rowIndex !== undefined && !seenIndices.has(rowIndex)) {
        seenIndices.add(rowIndex);
        matchedIndices.push(rowIndex);
        highlightedRowIndices.add(rowIndex);
      }
    }
    if (matchedIndices.length === 0) {
      continue;
    }
    matchedIndices.sort((a, b) => a - b);

    const trimmedLabel = rh.roleLabel?.trim() ?? '';
    let runStart = matchedIndices[0];
    let runEnd = matchedIndices[0];
    let runIndex = 0;

    const flushRun = (): void => {
      const relTopPx = rowTopPxByIndex[runStart];
      const relBottomPx = rowBottomPxByIndex[runEnd];
      const runHeightPx = relBottomPx - relTopPx;
      const isCompact = runHeightPx < LEFT_GUTTER_COMPACT_HEIGHT_THRESHOLD_PX;
      const lines = splitLeftGutterLabelLines(trimmedLabel, isCompact);
      const cardMetrics = measureLeftGutterCardMetrics(
        lines,
        isCompact,
        measureText,
      );
      pendingRuns.push({
        id: `${rh.id}-run-${runIndex}`,
        highlightOrder,
        runIndex,
        paletteId: rh.paletteId,
        startIndex: runStart,
        endIndex: runEnd,
        rowSpan: runEnd - runStart + 1,
        relTopPx,
        relBottomPx,
        runHeightPx,
        roleLabel: trimmedLabel,
        labelTitle: lines.labelTitle,
        labelSubtitle: lines.labelSubtitle,
        isCompact,
        cardWidthPx: cardMetrics.cardWidthPx,
        cardHeightPx: cardMetrics.cardHeightPx,
      });
      runIndex++;
    };

    for (let i = 1; i < matchedIndices.length; i++) {
      const currentIndex = matchedIndices[i];
      if (currentIndex === runEnd + 1) {
        runEnd = currentIndex;
      } else {
        flushRun();
        runStart = currentIndex;
        runEnd = currentIndex;
      }
    }
    flushRun();
  }

  if (pendingRuns.length === 0) {
    return {
      leftGutterWidthPx: 0,
      showLeftGutterHeaderLabel: false,
      runs: [],
      highlightedRowIndices,
    };
  }

  // Assign narrower/inner runs to innermost bracket depths first so enclosing brackets embrace outward cleanly.
  const bracketOrderedRuns = [...pendingRuns].sort(
    (a, b) =>
      a.rowSpan - b.rowSpan ||
      a.startIndex - b.startIndex ||
      a.highlightOrder - b.highlightOrder,
  );
  const bracketDepthIntervals: RowIndexInterval[][] = [];
  const bracketDepthById = new Map<string, number>();
  const bracketWidthById = new Map<string, number>();
  let bracketZoneWidthPx = 0;

  for (const pending of bracketOrderedRuns) {
    let depth = -1;
    for (let d = 0; d < bracketDepthIntervals.length; d++) {
      const hasOverlap = bracketDepthIntervals[d].some((interval) =>
        intervalsOverlap(interval, pending.startIndex, pending.endIndex),
      );
      if (!hasOverlap) {
        depth = d;
        break;
      }
    }
    if (depth < 0) {
      depth = bracketDepthIntervals.length;
      bracketDepthIntervals.push([]);
    }
    bracketDepthIntervals[depth].push({
      startIndex: pending.startIndex,
      endIndex: pending.endIndex,
    });
    const baseBracketW =
      depth === 0 && pending.isCompact
        ? LEFT_GUTTER_COMPACT_BRACKET_WIDTH_PX
        : LEFT_GUTTER_TALL_BRACKET_WIDTH_PX;
    const bracketWidthPx =
      baseBracketW + depth * LEFT_GUTTER_BRACKET_NEST_STEP_PX;
    bracketDepthById.set(pending.id, depth);
    bracketWidthById.set(pending.id, bracketWidthPx);
    bracketZoneWidthPx = Math.max(bracketZoneWidthPx, bracketWidthPx);
  }

  // Place cards with least vertical slack first so tight single-row cards anchor in column 0 while enclosing cards slide into open height.
  const cardOrderedRuns = pendingRuns
    .filter((run) => Boolean(run.labelTitle))
    .sort(
      (a, b) =>
        a.runHeightPx - a.cardHeightPx - (b.runHeightPx - b.cardHeightPx) ||
        a.rowSpan - b.rowSpan ||
        a.startIndex - b.startIndex ||
        a.highlightOrder - b.highlightOrder,
    );
  const cardColumns: LeftGutterCardColumnAllocation[] = [];
  const placedCardById = new Map<string, PlacedLeftGutterCard>();

  for (const pending of cardOrderedRuns) {
    let placedColumnIndex = -1;
    let placedTopPx = 0;
    for (let colIdx = 0; colIdx < cardColumns.length; colIdx++) {
      const candidateTop = findCollisionFreeCardTopPx(
        pending.relTopPx,
        pending.relBottomPx,
        pending.cardHeightPx,
        cardColumns[colIdx].occupied,
      );
      if (candidateTop !== null) {
        placedColumnIndex = colIdx;
        placedTopPx = candidateTop;
        break;
      }
    }
    if (placedColumnIndex < 0) {
      placedColumnIndex = cardColumns.length;
      const idealTopPx =
        pending.relTopPx + (pending.runHeightPx - pending.cardHeightPx) / 2;
      placedTopPx = Math.round(idealTopPx * 10) / 10;
      cardColumns.push({ occupied: [], widthPx: 0 });
    }
    const targetCol = cardColumns[placedColumnIndex];
    targetCol.occupied.push({
      topPx: placedTopPx,
      bottomPx: placedTopPx + pending.cardHeightPx,
    });
    targetCol.widthPx = Math.max(targetCol.widthPx, pending.cardWidthPx);
    placedCardById.set(pending.id, {
      cardColumnIndex: placedColumnIndex,
      cardRelTopPx: placedTopPx,
    });
  }

  let totalCardColumnsWidthPx = 0;
  for (const col of cardColumns) {
    totalCardColumnsWidthPx += col.widthPx;
  }
  const hasCards = cardColumns.length > 0;
  const leftGutterWidthPx = hasCards
    ? LEFT_GUTTER_OUTER_PADDING_PX +
      totalCardColumnsWidthPx +
      (cardColumns.length - 1) * LEFT_GUTTER_CARD_COLUMN_GAP_PX +
      LEFT_GUTTER_CARD_TO_BRACKET_GAP_PX +
      bracketZoneWidthPx +
      LEFT_GUTTER_INNER_GAP_PX
    : LEFT_GUTTER_OUTER_PADDING_PX +
      bracketZoneWidthPx +
      LEFT_GUTTER_INNER_GAP_PX;

  const bracketRightEdgePx = leftGutterWidthPx - LEFT_GUTTER_INNER_GAP_PX;
  const cardColRightByIndex: number[] = [];
  let cursorCardRightPx =
    bracketRightEdgePx -
    bracketZoneWidthPx -
    LEFT_GUTTER_CARD_TO_BRACKET_GAP_PX;
  for (const col of cardColumns) {
    cardColRightByIndex.push(cursorCardRightPx);
    cursorCardRightPx -= col.widthPx + LEFT_GUTTER_CARD_COLUMN_GAP_PX;
  }

  const runs: LeftGutterHighlightRun[] = pendingRuns.map(
    (pending): LeftGutterHighlightRun => {
      const bracketDepth = bracketDepthById.get(pending.id) ?? 0;
      const bracketWidthPx =
        bracketWidthById.get(pending.id) ?? LEFT_GUTTER_TALL_BRACKET_WIDTH_PX;
      const bracketLeftPx = bracketRightEdgePx - bracketWidthPx;
      const placedCard = placedCardById.get(pending.id);
      if (!placedCard) {
        return {
          id: pending.id,
          highlightOrder: pending.highlightOrder,
          runIndex: pending.runIndex,
          paletteId: pending.paletteId,
          startIndex: pending.startIndex,
          endIndex: pending.endIndex,
          rowSpan: pending.rowSpan,
          roleLabel: pending.roleLabel,
          labelTitle: pending.labelTitle,
          labelSubtitle: pending.labelSubtitle,
          isCompact: pending.isCompact,
          bracketDepth,
          bracketLeftPx,
          bracketWidthPx,
          cardColumnIndex: -1,
          cardLeftPx: 0,
          cardWidthPx: 0,
          cardRelTopPx: 0,
          cardHeightPx: 0,
          stemLeftPx: 0,
          stemWidthPx: 0,
          stemRelTopPx: 0,
        };
      }
      const cardRightPx = cardColRightByIndex[placedCard.cardColumnIndex];
      const cardLeftPx = cardRightPx - pending.cardWidthPx;
      const stemLeftPx = cardRightPx;
      const stemWidthPx = Math.max(0, bracketLeftPx - cardRightPx);
      const stemRelTopPx =
        Math.round((placedCard.cardRelTopPx + pending.cardHeightPx / 2) * 10) /
          10 -
        LEFT_GUTTER_STEM_HALF_HEIGHT_PX;
      return {
        id: pending.id,
        highlightOrder: pending.highlightOrder,
        runIndex: pending.runIndex,
        paletteId: pending.paletteId,
        startIndex: pending.startIndex,
        endIndex: pending.endIndex,
        rowSpan: pending.rowSpan,
        roleLabel: pending.roleLabel,
        labelTitle: pending.labelTitle,
        labelSubtitle: pending.labelSubtitle,
        isCompact: pending.isCompact,
        bracketDepth,
        bracketLeftPx,
        bracketWidthPx,
        cardColumnIndex: placedCard.cardColumnIndex,
        cardLeftPx,
        cardWidthPx: pending.cardWidthPx,
        cardRelTopPx: placedCard.cardRelTopPx,
        cardHeightPx: pending.cardHeightPx,
        stemLeftPx,
        stemWidthPx,
        stemRelTopPx,
      };
    },
  );

  // Order wider/outer highlights first so narrower/inner index-pane washes, brackets, and stems paint cleanly on top.
  runs.sort(
    (a, b) =>
      b.rowSpan - a.rowSpan ||
      a.startIndex - b.startIndex ||
      a.highlightOrder - b.highlightOrder,
  );

  return {
    leftGutterWidthPx,
    showLeftGutterHeaderLabel:
      leftGutterWidthPx >= LEFT_GUTTER_HEADER_LABEL_MIN_WIDTH_PX,
    runs,
    highlightedRowIndices,
  };
}

/**
 * Resolves the rendered height of a single timeline row in CSS pixels, falling back to timeline.type on missing overrides.
 */
export function resolveTimelineRowHeightPx(
  timeline: ReadonlyDomainElement<Timeline>,
  styleStore: StyleStoreLike,
): number {
  let timelineType = timeline.type;
  try {
    timelineType =
      styleStore.getTimelineType(timeline.type.id) ?? timeline.type;
  } catch {
    timelineType = timeline.type;
  }
  return timelineType.height * BASE_ROW_HEIGHT;
}
