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
  EMPTY_TIMELINE_SCENE_LEGEND,
  TimelineLegendColumnLayout,
  TimelineLegendEventItemViewModel,
  TimelineLegendFilterMatchKeyViewModel,
  TimelineLegendRevisionItemViewModel,
  TimelineLegendSeverityItemViewModel,
  TimelineSceneLegendViewModel,
  TimelineTypeLegendCardViewModel,
} from 'src/app/pages/timeline-render/types/timeline-render-legend.viewmodel';
import {
  LEGEND_SINGLE_COL_WIDTH_PX,
  LEGEND_TWO_COL_WIDTH_PX,
  TIMELINE_HEADER_HEIGHT_PX,
  TextWidthMeasurer,
  createCanvasTextWidthMeasurer,
} from 'src/app/pages/timeline-render/types/timeline-render-sizing';
import {
  HDRColor4,
  LogType,
  RevisionState,
  Severity,
  TimelineType,
} from 'src/app/store/domain/style';
import { StyleStoreLike } from 'src/app/store/domain/style-store';
import { Timeline } from 'src/app/store/domain/timeline';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import { RendererConvertUtil } from 'src/app/timeline/components/canvas/convertutil';

const LEGEND_BODY_HORIZONTAL_PADDING_PX = 20;
const LEGEND_BODY_VERTICAL_PADDING_PX = 16;
const LEGEND_COLUMN_GAP_PX = 8;
const LEGEND_CARD_ROW_GAP_PX = 8;
const LEGEND_CARD_HEADER_HEIGHT_PX = 26;
const LEGEND_CARD_BODY_VERTICAL_PADDING_PX = 12;
const LEGEND_SECTION_GAP_PX = 6;
const LEGEND_SECTION_TITLE_HEIGHT_PX = 16;
const LEGEND_REVISION_LABEL_CHROME_PX = 44;
const LEGEND_REVISION_LINE_HEIGHT_PX = 14;
const LEGEND_REVISION_MIN_ROW_HEIGHT_PX = 16;
const LEGEND_REVISION_ITEM_GAP_PX = 3;
const LEGEND_EVENT_ITEM_CHROME_PX = 18;
const LEGEND_EVENT_COLUMN_GAP_PX = 10;
const LEGEND_EVENT_ROW_HEIGHT_PX = 16;
const LEGEND_ITEM_FONT = '400 11px Roboto, sans-serif';
const LEGEND_FILTER_KEY_QUERY_FONT = '400 10px "Google Sans Code", monospace';
const LEGEND_FILTER_KEY_BASE_HEIGHT_PX = 58;
const LEGEND_FILTER_KEY_QUERY_LINE_HEIGHT_PX = 14;
const LEGEND_FILTER_KEY_HORIZONTAL_CHROME_PX = 24;
const LIGHT_BACKGROUND_LUMINANCE_THRESHOLD = 0.72;
const REVISION_FILL_ALPHA = 0.4;
const REVISION_STRIPE_ALT_ALPHA = 0.2;
const REVISION_ICON_DARKEN_FACTOR = 0.6;

const defaultLegendTextMeasurer = createCanvasTextWidthMeasurer();

/**
 * Input parameters used to build the observed right-side timeline legend ViewModel.
 */
interface TimelineSceneLegendBuildInput {
  /** Ordered subset of timelines currently rendered in the frame. */
  readonly timelines: readonly ReadonlyDomainElement<Timeline>[];
  /** Style repository providing color and icon overrides. */
  readonly styleStore: StyleStoreLike;
  /** Inclusive visible viewport start timestamp in nanoseconds. */
  readonly viewStartTimeNs: bigint;
  /** Inclusive visible viewport end timestamp in nanoseconds. */
  readonly viewEndTimeNs: bigint;
  /** Rendered height of the timeline frame (header + rows) in CSS pixels. */
  readonly timelineFrameHeightPx: number;
  /** Optional active log filter query shown in the legend filter match key. */
  readonly logQuery?: string;
  /** Optional text width measurer for deterministic card height estimation. */
  readonly measureText?: TextWidthMeasurer;
}

interface TimelineTypeLegendGroupAccumulator {
  readonly timelineType: ReadonlyDomainElement<TimelineType>;
  rowCount: number;
  readonly revisionMap: Map<string, TimelineLegendRevisionItemViewModel>;
  readonly eventMap: Map<string, TimelineLegendEventItemViewModel>;
}

/**
 * Computes relative perceptual luminance in [0, 1] for an HDRColor4 color.
 */
export function computePerceptualLuminance(color: HDRColor4): number {
  return 0.2126 * color.r + 0.7152 * color.g + 0.0722 * color.b;
}

/**
 * Estimates the vertical height of a single TimelineType legend card in CSS pixels at a target column width.
 */
export function estimateLegendCardHeightPx(
  card: TimelineTypeLegendCardViewModel,
  cardWidthPx: number,
  measureText: TextWidthMeasurer = defaultLegendTextMeasurer,
): number {
  let bodyHeightPx = LEGEND_CARD_BODY_VERTICAL_PADDING_PX;

  if (card.revisions.length > 0) {
    const availableLabelWidthPx = Math.max(
      72,
      cardWidthPx - LEGEND_REVISION_LABEL_CHROME_PX,
    );
    bodyHeightPx += LEGEND_SECTION_TITLE_HEIGHT_PX;
    for (let i = 0; i < card.revisions.length; i++) {
      const rev = card.revisions[i];
      const textWidthPx = measureText(rev.label, LEGEND_ITEM_FONT);
      const lineCount = Math.max(
        1,
        Math.ceil(textWidthPx / availableLabelWidthPx),
      );
      bodyHeightPx += Math.max(
        LEGEND_REVISION_MIN_ROW_HEIGHT_PX,
        lineCount * LEGEND_REVISION_LINE_HEIGHT_PX,
      );
      if (i > 0) {
        bodyHeightPx += LEGEND_REVISION_ITEM_GAP_PX;
      }
    }
  }

  if (card.revisions.length > 0 && card.events.length > 0) {
    bodyHeightPx += LEGEND_SECTION_GAP_PX;
  }

  if (card.events.length > 0) {
    const availableEventsWidthPx = Math.max(72, cardWidthPx - 16);
    let eventRows = 1;
    let cursorX = 0;
    for (const ev of card.events) {
      const itemWidthPx = Math.ceil(
        LEGEND_EVENT_ITEM_CHROME_PX + measureText(ev.label, LEGEND_ITEM_FONT),
      );
      if (cursorX > 0 && cursorX + itemWidthPx > availableEventsWidthPx) {
        eventRows++;
        cursorX = itemWidthPx + LEGEND_EVENT_COLUMN_GAP_PX;
      } else {
        cursorX += itemWidthPx + LEGEND_EVENT_COLUMN_GAP_PX;
      }
    }
    bodyHeightPx +=
      LEGEND_SECTION_TITLE_HEIGHT_PX + eventRows * LEGEND_EVENT_ROW_HEIGHT_PX;
  }

  return LEGEND_CARD_HEADER_HEIGHT_PX + bodyHeightPx;
}

/**
 * Builds the observed right-side timeline legend ViewModel grouped by visible TimelineTypes.
 */
export function buildTimelineSceneLegendViewModel(
  input: TimelineSceneLegendBuildInput,
): TimelineSceneLegendViewModel {
  if (input.timelines.length === 0) {
    return EMPTY_TIMELINE_SCENE_LEGEND;
  }

  const queryStartNs = input.viewStartTimeNs;
  const queryEndExclusiveNs =
    input.viewEndTimeNs >= input.viewStartTimeNs
      ? input.viewEndTimeNs + 1n
      : input.viewStartTimeNs + 1n;

  const groupByTypeId = new Map<number, TimelineTypeLegendGroupAccumulator>();
  const orderedGroups: TimelineTypeLegendGroupAccumulator[] = [];
  const severityMap = new Map<number, TimelineLegendSeverityItemViewModel>();

  for (const timeline of input.timelines) {
    const resolvedType = resolveTimelineType(timeline.type, input.styleStore);
    let group = groupByTypeId.get(resolvedType.id);
    if (!group) {
      group = {
        timelineType: resolvedType,
        rowCount: 0,
        revisionMap: new Map<string, TimelineLegendRevisionItemViewModel>(),
        eventMap: new Map<string, TimelineLegendEventItemViewModel>(),
      };
      groupByTypeId.set(resolvedType.id, group);
      orderedGroups.push(group);
    }
    group.rowCount++;

    const visibleRevisions = timeline.lookupRevisionsInRangeNs(
      queryStartNs,
      queryEndExclusiveNs,
    );
    for (const revision of visibleRevisions) {
      const state = resolveRevisionState(revision.state, input.styleStore);
      const bg = state.backgroundColor;
      const baseColorCss = toCssColor(bg);
      const dedupKey = `${state.label}|${baseColorCss}|${state.style}`;
      if (!group.revisionMap.has(dedupKey)) {
        group.revisionMap.set(dedupKey, {
          key: dedupKey,
          label: state.label,
          icon: state.icon,
          style: state.style,
          baseColorCss,
          fillColorCss: RendererConvertUtil.hdrColorToCSSColorWithAlpha(
            [bg.r, bg.g, bg.b],
            REVISION_FILL_ALPHA,
          ),
          stripeAltFillColorCss:
            RendererConvertUtil.hdrColorToCSSColorWithAlpha(
              [bg.r, bg.g, bg.b],
              REVISION_STRIPE_ALT_ALPHA,
            ),
          iconColorCss: RendererConvertUtil.hdrColorToCSSColor([
            bg.r * REVISION_ICON_DARKEN_FACTOR,
            bg.g * REVISION_ICON_DARKEN_FACTOR,
            bg.b * REVISION_ICON_DARKEN_FACTOR,
            1,
          ]),
        });
      }
    }

    const visibleEvents = timeline.lookupEventsInRangeNs(
      queryStartNs,
      queryEndExclusiveNs,
    );
    for (const event of visibleEvents) {
      const logType = resolveLogType(event.log.logType, input.styleStore);
      const logTypeColorCss = toCssColor(logType.backgroundColor);
      const eventKey = `${logType.label}|${logTypeColorCss}`;
      if (!group.eventMap.has(eventKey)) {
        group.eventMap.set(eventKey, {
          key: eventKey,
          label: logType.label,
          colorCss: logTypeColorCss,
        });
      }

      const severity = resolveSeverity(event.log.severity, input.styleStore);
      if (!severityMap.has(severity.id)) {
        severityMap.set(severity.id, {
          id: severity.id,
          label: severity.label,
          backgroundColorCss: toCssColor(severity.backgroundColor),
          foregroundColorCss: toCssColor(severity.foregroundColor),
          hasLightBackground: isLightColor(severity.backgroundColor),
          order: severity.order,
        });
      }
    }
  }

  const cards: TimelineTypeLegendCardViewModel[] = [];
  for (const group of orderedGroups) {
    if (group.revisionMap.size === 0 && group.eventMap.size === 0) {
      continue;
    }
    const tType = group.timelineType;
    cards.push({
      typeId: tType.id,
      typeLabel: tType.label,
      icon: tType.icon,
      chipBackgroundColorCss: toCssColor(tType.typeChipBackgroundColor),
      chipForegroundColorCss: toCssColor(tType.typeChipForegroundColor),
      hasLightChipBackground: isLightColor(tType.typeChipBackgroundColor),
      rowCount: group.rowCount,
      rowCountLabel: group.rowCount === 1 ? '1 row' : `${group.rowCount} rows`,
      revisions: Array.from(group.revisionMap.values()),
      events: Array.from(group.eventMap.values()),
    });
  }

  if (cards.length === 0) {
    return EMPTY_TIMELINE_SCENE_LEGEND;
  }

  const severities = Array.from(severityMap.values()).sort(
    (a, b) => a.order - b.order || a.id - b.id,
  );
  const trimmedLogQuery = input.logQuery?.trim() ?? '';
  const filterMatchKey: TimelineLegendFilterMatchKeyViewModel | null =
    trimmedLogQuery !== ''
      ? {
          queryText: trimmedLogQuery,
          hasEvents: severities.length > 0,
        }
      : null;

  const singleColCardWidthPx =
    LEGEND_SINGLE_COL_WIDTH_PX - LEGEND_BODY_HORIZONTAL_PADDING_PX;
  const singleColFilterKeyHeightPx =
    filterMatchKey !== null
      ? estimateFilterMatchKeyHeightPx(
          filterMatchKey.queryText,
          singleColCardWidthPx,
          input.measureText,
        ) + LEGEND_CARD_ROW_GAP_PX
      : 0;
  let singleColCardsHeightPx = 0;
  for (let i = 0; i < cards.length; i++) {
    singleColCardsHeightPx += estimateLegendCardHeightPx(
      cards[i],
      singleColCardWidthPx,
      input.measureText,
    );
    if (i > 0) {
      singleColCardsHeightPx += LEGEND_CARD_ROW_GAP_PX;
    }
  }
  const singleColTotalHeightPx =
    TIMELINE_HEADER_HEIGHT_PX +
    LEGEND_BODY_VERTICAL_PADDING_PX +
    singleColFilterKeyHeightPx +
    singleColCardsHeightPx;

  const useSingleColumn =
    cards.length === 1 ||
    (cards.length === 2 &&
      singleColTotalHeightPx <= input.timelineFrameHeightPx);

  if (useSingleColumn) {
    return {
      columnLayout: TimelineLegendColumnLayout.SINGLE_COLUMN,
      paneWidthPx: LEGEND_SINGLE_COL_WIDTH_PX,
      estimatedHeightPx: singleColTotalHeightPx,
      hasEvents: severities.length > 0,
      severities,
      filterMatchKey,
      cards,
      leftColumnCards: cards,
      rightColumnCards: [],
    };
  }

  const twoColBodyWidthPx =
    LEGEND_TWO_COL_WIDTH_PX - LEGEND_BODY_HORIZONTAL_PADDING_PX;
  const twoColFilterKeyHeightPx =
    filterMatchKey !== null
      ? estimateFilterMatchKeyHeightPx(
          filterMatchKey.queryText,
          twoColBodyWidthPx,
          input.measureText,
        ) + LEGEND_CARD_ROW_GAP_PX
      : 0;
  const twoColCardWidthPx = Math.floor(
    (twoColBodyWidthPx - LEGEND_COLUMN_GAP_PX) / 2,
  );
  const leftColumnCards: TimelineTypeLegendCardViewModel[] = [];
  const rightColumnCards: TimelineTypeLegendCardViewModel[] = [];
  let leftColHeightPx = 0;
  let rightColHeightPx = 0;

  for (const card of cards) {
    const cardHeightPx = estimateLegendCardHeightPx(
      card,
      twoColCardWidthPx,
      input.measureText,
    );
    if (leftColHeightPx <= rightColHeightPx) {
      if (leftColumnCards.length > 0) {
        leftColHeightPx += LEGEND_CARD_ROW_GAP_PX;
      }
      leftColumnCards.push(card);
      leftColHeightPx += cardHeightPx;
    } else {
      if (rightColumnCards.length > 0) {
        rightColHeightPx += LEGEND_CARD_ROW_GAP_PX;
      }
      rightColumnCards.push(card);
      rightColHeightPx += cardHeightPx;
    }
  }

  const twoColTotalHeightPx =
    TIMELINE_HEADER_HEIGHT_PX +
    LEGEND_BODY_VERTICAL_PADDING_PX +
    twoColFilterKeyHeightPx +
    Math.max(leftColHeightPx, rightColHeightPx);

  return {
    columnLayout: TimelineLegendColumnLayout.TWO_COLUMN,
    paneWidthPx: LEGEND_TWO_COL_WIDTH_PX,
    estimatedHeightPx: twoColTotalHeightPx,
    hasEvents: severities.length > 0,
    severities,
    filterMatchKey,
    cards,
    leftColumnCards,
    rightColumnCards,
  };
}

function estimateFilterMatchKeyHeightPx(
  queryText: string,
  containerWidthPx: number,
  measureText: TextWidthMeasurer = defaultLegendTextMeasurer,
): number {
  const availableQueryWidthPx = Math.max(
    72,
    containerWidthPx - LEGEND_FILTER_KEY_HORIZONTAL_CHROME_PX,
  );
  const queryLines = Math.max(
    1,
    Math.ceil(
      measureText(queryText, LEGEND_FILTER_KEY_QUERY_FONT) /
        availableQueryWidthPx,
    ),
  );
  return (
    LEGEND_FILTER_KEY_BASE_HEIGHT_PX +
    queryLines * LEGEND_FILTER_KEY_QUERY_LINE_HEIGHT_PX
  );
}

function toCssColor(color: HDRColor4): string {
  return RendererConvertUtil.hdrColorToCSSColor([
    color.r,
    color.g,
    color.b,
    color.a,
  ]);
}

function isLightColor(color: HDRColor4): boolean {
  return (
    color.a < 0.5 ||
    computePerceptualLuminance(color) >= LIGHT_BACKGROUND_LUMINANCE_THRESHOLD
  );
}

function resolveTimelineType(
  fallback: ReadonlyDomainElement<TimelineType>,
  styleStore: StyleStoreLike,
): ReadonlyDomainElement<TimelineType> {
  try {
    return styleStore.getTimelineType(fallback.id) ?? fallback;
  } catch {
    return fallback;
  }
}

function resolveRevisionState(
  fallback: ReadonlyDomainElement<RevisionState>,
  styleStore: StyleStoreLike,
): ReadonlyDomainElement<RevisionState> {
  try {
    return styleStore.getRevisionState(fallback.id) ?? fallback;
  } catch {
    return fallback;
  }
}

function resolveLogType(
  fallback: ReadonlyDomainElement<LogType>,
  styleStore: StyleStoreLike,
): ReadonlyDomainElement<LogType> {
  try {
    return styleStore.getLogType(fallback.id) ?? fallback;
  } catch {
    return fallback;
  }
}

function resolveSeverity(
  fallback: ReadonlyDomainElement<Severity>,
  styleStore: StyleStoreLike,
): ReadonlyDomainElement<Severity> {
  try {
    return styleStore.getSeverity(fallback.id) ?? fallback;
  } catch {
    return fallback;
  }
}
