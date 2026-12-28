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

import { RevisionStateStyle } from 'src/app/store/domain/style';

/**
 * Column layout mode selected for the right-side timeline legend panel.
 */
export enum TimelineLegendColumnLayout {
  /** Legend panel is omitted when no revisions or events exist in the visible range. */
  HIDDEN = 'hidden',
  /** Single-column right sidebar (~280px) when at most two cards fit within the frame height. */
  SINGLE_COLUMN = 'cols-1',
  /** Balanced two-column compact masonry (~464px) for three or more cards or short timelines. */
  TWO_COLUMN = 'cols-2',
}

/**
 * Observed global log severity entry displayed in the top legend header band.
 */
export interface TimelineLegendSeverityItemViewModel {
  /** Unique numeric severity identifier from StyleStore. */
  readonly id: number;
  /** Human-readable severity label such as INFO, WARNING, ERROR, or FATAL. */
  readonly label: string;
  /** CSS color string for the severity badge background and upper event diamond half. */
  readonly backgroundColorCss: string;
  /** CSS color string for the severity badge text. */
  readonly foregroundColorCss: string;
  /** True when the severity background is light enough to require a subtle border. */
  readonly hasLightBackground: boolean;
  /** Canonical severity display order where lower values appear first. */
  readonly order: number;
}

/**
 * Observed resource revision state entry within a TimelineType legend card.
 */
export interface TimelineLegendRevisionItemViewModel {
  /** Deduplication key combining label, CSS color, and RevisionStateStyle. */
  readonly key: string;
  /** Human-readable status phrase for this revision state. */
  readonly label: string;
  /** Material Symbols icon name rendered inside the revision swatch, or empty string. */
  readonly icon: string;
  /** Visual bar rendering style (NORMAL solid, DELETED dashed, PARTIAL_INFO striped). */
  readonly style: RevisionStateStyle;
  /** Full-opacity CSS color string used for the revision swatch border. */
  readonly baseColorCss: string;
  /** Translucent 40%-alpha CSS color string matching WebGL revision bar fills. */
  readonly fillColorCss: string;
  /** Translucent 20%-alpha CSS color string for alternating 45-degree PARTIAL_INFO stripes. */
  readonly stripeAltFillColorCss: string;
  /** Darkened 60%-intensity CSS color string matching WebGL MSDF revision icons. */
  readonly iconColorCss: string;
}

/**
 * Observed event log type entry within a TimelineType legend card.
 */
export interface TimelineLegendEventItemViewModel {
  /** Deduplication key combining log type label and CSS color. */
  readonly key: string;
  /** Human-readable log source label such as k8s audit, k8s event, or container. */
  readonly label: string;
  /** CSS color string used for the lower 55% of the event diamond. */
  readonly colorCss: string;
}

/**
 * Per-TimelineType card ViewModel grouping observed revision states and event log types.
 */
export interface TimelineTypeLegendCardViewModel {
  /** Unique numeric TimelineType identifier from StyleStore. */
  readonly typeId: number;
  /** Short TimelineType badge label displayed in the card header chip. */
  readonly typeLabel: string;
  /** Material Symbols icon name representing this TimelineType, or empty string. */
  readonly icon: string;
  /** CSS background color of the TimelineType header chip. */
  readonly chipBackgroundColorCss: string;
  /** CSS foreground text color of the TimelineType header chip. */
  readonly chipForegroundColorCss: string;
  /** True when the chip background has high luminance and needs a subtle outline border. */
  readonly hasLightChipBackground: boolean;
  /** Count of rendered timeline rows belonging to this TimelineType. */
  readonly rowCount: number;
  /** Formatted row count label ('1 row' or 'N rows') shown on the right of the card header. */
  readonly rowCountLabel: string;
  /** Deduplicated revision states observed on rows of this TimelineType within the viewport. */
  readonly revisions: readonly TimelineLegendRevisionItemViewModel[];
  /** Deduplicated event log types observed on rows of this TimelineType within the viewport. */
  readonly events: readonly TimelineLegendEventItemViewModel[];
}

/**
 * Filter match key metadata explaining matched vs. crosshatched filtered-out items when a log filter is active.
 */
export interface TimelineLegendFilterMatchKeyViewModel {
  /** Trimmed active log filter expression displayed above the matched and filtered-out samples. */
  readonly queryText: string;
  /** True when observed events exist so event diamond samples accompany revision bar samples. */
  readonly hasEvents: boolean;
}

/**
 * Complete ViewModel for the right-side timeline legend panel in MCP timeline renders.
 */
export interface TimelineSceneLegendViewModel {
  /** Active column layout mode (HIDDEN, SINGLE_COLUMN, or TWO_COLUMN). */
  readonly columnLayout: TimelineLegendColumnLayout;
  /** Reserved horizontal width of the right-side legend panel in CSS pixels, or 0 when hidden. */
  readonly paneWidthPx: number;
  /** Analytically estimated vertical height of the legend header plus card columns in CSS pixels. */
  readonly estimatedHeightPx: number;
  /** True when at least one event exists in the visible time range across rendered rows. */
  readonly hasEvents: boolean;
  /** Global observed event severities ordered by severity.order for the 60px header band. */
  readonly severities: readonly TimelineLegendSeverityItemViewModel[];
  /** Optional filter match key rendered when an active log query dims non-matching items. */
  readonly filterMatchKey: TimelineLegendFilterMatchKeyViewModel | null;
  /** Ordered active TimelineType legend cards in order of first appearance on screen. */
  readonly cards: readonly TimelineTypeLegendCardViewModel[];
  /** Cards placed in the primary (left or sole) masonry column. */
  readonly leftColumnCards: readonly TimelineTypeLegendCardViewModel[];
  /** Cards placed in the secondary (right) masonry column when columnLayout is TWO_COLUMN. */
  readonly rightColumnCards: readonly TimelineTypeLegendCardViewModel[];
}

/**
 * Empty hidden legend ViewModel used when no revisions or events exist in the rendered range.
 */
export const EMPTY_TIMELINE_SCENE_LEGEND: TimelineSceneLegendViewModel = {
  columnLayout: TimelineLegendColumnLayout.HIDDEN,
  paneWidthPx: 0,
  estimatedHeightPx: 0,
  hasEvents: false,
  severities: [],
  filterMatchKey: null,
  cards: [],
  leftColumnCards: [],
  rightColumnCards: [],
};
