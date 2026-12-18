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

import { InspectionFeature } from 'src/app/common/schema/api-types';

/**
 * Maps an axis key to its currently active canonical filter value.
 */
export type FeatureFilterMap = Readonly<Record<string, string>>;

/**
 * Maps a feature ID to the requested enabled state.
 */
export type FeatureSelectionMap = Readonly<Record<string, boolean>>;

/**
 * Represents a feature label enriched with its axis value metadata and chip visibility.
 */
export interface ResolvedFeatureLabel {
  /**
   * Key of the axis this label belongs to.
   */
  readonly axisKey: string;

  /**
   * Canonical label value within the axis.
   */
  readonly value: string;

  /**
   * Rendered label text, falling back to value when displayLabel is empty.
   */
  readonly displayLabel: string;

  /**
   * Tooltip body resolved from the label override or axis value description.
   */
  readonly tooltip: string;

  /**
   * Optional "#RRGGBB" hex accent color resolved from the axis value, or empty for the default neutral style.
   */
  readonly color: string;

  /**
   * Material Symbols Outlined icon name, or empty when omitted.
   */
  readonly icon: string;

  /**
   * Whether this label should be rendered as a visible chip on the row.
   */
  readonly showChip: boolean;

  /**
   * Whether this label was synthesized from the axis default value.
   */
  readonly defaulted: boolean;
}

/**
 * View model for a visible, optionally deduplicated label chip on a feature row.
 */
export interface FeatureChipViewModel {
  /**
   * Stable tracking key unique within a row.
   */
  readonly key: string;

  /**
   * Visible text rendered inside the chip.
   */
  readonly displayLabel: string;

  /**
   * Optional "#RRGGBB" hex accent color applied to the chip, or empty for the default neutral style.
   */
  readonly color: string;

  /**
   * Material Symbols Outlined icon name, or empty when omitted.
   */
  readonly icon: string;

  /**
   * Formatted multiline tooltip text describing the chip and click action.
   */
  readonly tooltip: string;

  /**
   * Axis key toggled when the user clicks this chip.
   */
  readonly targetAxisKey: string;

  /**
   * Canonical value toggled on targetAxisKey when the user clicks this chip.
   */
  readonly targetValue: string;

  /**
   * Whether any axis merged into this chip matches an active filter.
   */
  readonly filtered: boolean;

  /**
   * Whether clicking this chip toggles a filter on an interactive axis.
   */
  readonly interactive: boolean;
}

/**
 * View model for a single selectable feature row.
 */
export interface FeatureRowViewModel {
  /**
   * Underlying feature item from the API catalog.
   */
  readonly feature: InspectionFeature;

  /**
   * All resolved labels for this feature ordered by axis order, including hidden defaults.
   */
  readonly resolvedLabels: readonly ResolvedFeatureLabel[];

  /**
   * Visible label chips after deduplicating matching display labels across axes.
   */
  readonly visibleChips: readonly FeatureChipViewModel[];
}

/**
 * View model for a single facet filter pill under the active grouping axis.
 */
export interface FeatureFacetPill {
  /**
   * Stable tracking key for the pill.
   */
  readonly key: string;

  /**
   * Visible label rendered inside the pill.
   */
  readonly label: string;

  /**
   * Canonical value selected by this pill, or null for the All pill.
   */
  readonly value: string | null;

  /**
   * Number of matching features when ignoring the active axis filter.
   */
  readonly count: number;

  /**
   * Whether this pill reflects the active filter on the axis.
   */
  readonly active: boolean;

  /**
   * Whether this pill is dimmed because count is zero and it is not active.
   */
  readonly dimmed: boolean;

  /**
   * Optional "#RRGGBB" hex accent color rendered as a leading dot inside the pill, or empty for no dot.
   */
  readonly color: string;
}

/**
 * View model for a collapsible group of feature rows under the active grouping axis.
 */
export interface FeatureGroupSection {
  /**
   * Stable tracking key scoped by axis key and group value.
   */
  readonly key: string;

  /**
   * Axis key defining this group section.
   */
  readonly axisKey: string;

  /**
   * Human-readable heading text for the group.
   */
  readonly title: string;

  /**
   * Optional axis value description shown beside the heading.
   */
  readonly description: string;

  /**
   * Filtered feature rows belonging to this group.
   */
  readonly rows: readonly FeatureRowViewModel[];

  /**
   * Count of enabled features within rows.
   */
  readonly selectedCount: number;

  /**
   * Total number of features within rows.
   */
  readonly totalCount: number;

  /**
   * Whether every feature in rows is currently enabled.
   */
  readonly allSelected: boolean;

  /**
   * Whether this group body is currently collapsed.
   */
  readonly collapsed: boolean;

  /**
   * Optional Material Symbols Outlined icon resolved from the axis value, or empty when omitted.
   */
  readonly headerIcon: string;

  /**
   * Optional "#RRGGBB" hex accent color applied to the header icon, or empty for the default muted style.
   */
  readonly headerColor: string;
}

/**
 * View model for a removable chip in the active filter strip.
 */
export interface ActiveFeatureFilter {
  /**
   * Stable tracking key for the filter pill.
   */
  readonly key: string;

  /**
   * Axis key to clear when removed, or null when removing the search query.
   */
  readonly axisKey: string | null;

  /**
   * Formatted summary text shown inside the removable filter pill.
   */
  readonly label: string;
}
