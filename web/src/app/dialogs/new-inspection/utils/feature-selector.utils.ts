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
  FeatureAxis,
  FeatureAxisValue,
  FeatureChipTone,
  InspectionFeature,
} from 'src/app/common/schema/api-types';
import {
  FeatureChipViewModel,
  FeatureFacetPill,
  FeatureFilterMap,
  FeatureGroupSection,
  FeatureRowViewModel,
  FeatureSelectionMap,
  ResolvedFeatureLabel,
} from 'src/app/dialogs/new-inspection/types/feature-selector.types';

const ALL_FACET_PILL_KEY = '__all__';

/**
 * Returns axes in input order that have at least two distinct resolved label values across features.
 */
export function getGroupableAxes(
  axes: readonly FeatureAxis[],
  features: readonly InspectionFeature[],
): FeatureAxis[] {
  const result: FeatureAxis[] = [];
  for (const axis of axes) {
    const distinctValues = new Set<string>();
    for (const feature of features) {
      const label = feature.labels.find((item) => item.axisKey === axis.key);
      if (label !== undefined) {
        distinctValues.add(label.value);
      }
    }
    if (distinctValues.size >= 2) {
      result.push(axis);
    }
  }
  return result;
}

/**
 * Resolves a feature's labels in axis order against registered axis metadata, falling back to neutral defaults for unlisted values.
 */
export function resolveFeatureLabels(
  feature: InspectionFeature,
  axes: readonly FeatureAxis[],
): ResolvedFeatureLabel[] {
  const sortedAxes = [...axes].sort((a, b) => a.order - b.order);
  const labelByAxisKey = new Map(
    feature.labels.map((label) => [label.axisKey, label]),
  );
  const resolved: ResolvedFeatureLabel[] = [];
  for (const axis of sortedAxes) {
    const label = labelByAxisKey.get(axis.key);
    if (!label) {
      continue;
    }
    const valueDef = axis.values.find((item) => item.value === label.value);
    resolved.push({
      axisKey: label.axisKey,
      value: label.value,
      displayLabel: label.displayLabel || label.value,
      tooltip: label.tooltip || valueDef?.description || '',
      tone: valueDef?.tone ?? FeatureChipTone.Neutral,
      icon: valueDef?.icon ?? '',
      showChip: label.defaulted ? axis.showChipForDefault : true,
      defaulted: label.defaulted,
    });
  }
  return resolved;
}

/**
 * Evaluates whether a feature matches all whitespace-separated lowercase tokens in rawQuery.
 * Tokens formatted as key:value match the resolved label (including hidden defaults) when key exists on the feature; otherwise tokens match visible text.
 */
export function matchesFeatureSearch(
  feature: InspectionFeature,
  resolvedLabels: readonly ResolvedFeatureLabel[],
  rawQuery: string,
): boolean {
  const trimmed = rawQuery.trim().toLowerCase();
  if (!trimmed) {
    return true;
  }
  const valueByAxisKey = new Map<string, string>();
  const visibleParts: string[] = [feature.label, feature.description];
  for (const label of resolvedLabels) {
    valueByAxisKey.set(label.axisKey.toLowerCase(), label.value.toLowerCase());
    if (label.showChip) {
      visibleParts.push(label.value, label.displayLabel);
    }
  }
  for (const note of feature.notes) {
    visibleParts.push(note.label);
  }
  const visibleText = visibleParts.join('\n').toLowerCase();
  const tokens = trimmed.split(/\s+/);
  for (const token of tokens) {
    const colonIndex = token.indexOf(':');
    if (colonIndex > 0) {
      const key = token.slice(0, colonIndex);
      const value = token.slice(colonIndex + 1);
      const resolvedValue = valueByAxisKey.get(key);
      if (resolvedValue !== undefined) {
        if (!resolvedValue.includes(value)) {
          return false;
        }
        continue;
      }
    }
    if (!visibleText.includes(token)) {
      return false;
    }
  }
  return true;
}

/**
 * Filters feature rows by active axis filters (optionally ignoring one axis for facet counts) and search text.
 */
export function filterFeatureRows(
  rows: readonly FeatureRowViewModel[],
  filters: FeatureFilterMap,
  search: string,
  ignoreAxisKey?: string,
): FeatureRowViewModel[] {
  const activeEntries = Object.entries(filters).filter(
    ([axisKey, value]) => axisKey !== ignoreAxisKey && value !== '',
  );
  return rows.filter((row) => {
    for (const [axisKey, expectedValue] of activeEntries) {
      const matched = row.resolvedLabels.some(
        (label) => label.axisKey === axisKey && label.value === expectedValue,
      );
      if (!matched) {
        return false;
      }
    }
    return matchesFeatureSearch(row.feature, row.resolvedLabels, search);
  });
}

/**
 * Builds deduplicated visible label chips for a feature row, merging chips whose trimmed lowercase displayLabel matches.
 */
export function buildVisibleChipGroups(
  resolvedLabels: readonly ResolvedFeatureLabel[],
  activeFilters: FeatureFilterMap,
  activeGroupByKey: string | null,
  interactiveAxisKeys: ReadonlySet<string>,
): FeatureChipViewModel[] {
  const grouped = new Map<string, ResolvedFeatureLabel[]>();
  for (const label of resolvedLabels) {
    if (!label.showChip) {
      continue;
    }
    const normalized = label.displayLabel.trim().toLowerCase();
    const bucket = grouped.get(normalized);
    if (bucket) {
      bucket.push(label);
    } else {
      grouped.set(normalized, [label]);
    }
  }
  const chips: FeatureChipViewModel[] = [];
  for (const members of grouped.values()) {
    chips.push(
      buildChipViewModel(
        members,
        activeFilters,
        activeGroupByKey,
        interactiveAxisKeys,
      ),
    );
  }
  return chips;
}

/**
 * Builds the All pill followed by ordered facet pills and cross-filtered counts for activeAxis.
 */
export function buildFacetPills(
  allRows: readonly FeatureRowViewModel[],
  activeAxis: FeatureAxis,
  filters: FeatureFilterMap,
  search: string,
): FeatureFacetPill[] {
  const presentValues = new Set<string>();
  for (const row of allRows) {
    const label = row.resolvedLabels.find(
      (item) => item.axisKey === activeAxis.key,
    );
    if (label !== undefined) {
      presentValues.add(label.value);
    }
  }
  const sortedValues = sortAxisValues(presentValues, activeAxis.values);
  const valueDefByName = new Map(
    activeAxis.values.map((item) => [item.value, item]),
  );
  const candidateRows = filterFeatureRows(
    allRows,
    filters,
    search,
    activeAxis.key,
  );
  const countByValue = new Map<string, number>();
  for (const row of candidateRows) {
    const label = row.resolvedLabels.find(
      (item) => item.axisKey === activeAxis.key,
    );
    if (label !== undefined) {
      countByValue.set(label.value, (countByValue.get(label.value) ?? 0) + 1);
    }
  }
  const activeFilterValue = filters[activeAxis.key] ?? '';
  const pills: FeatureFacetPill[] = [
    {
      key: ALL_FACET_PILL_KEY,
      label: 'All',
      value: null,
      count: candidateRows.length,
      active: activeFilterValue === '',
      dimmed: false,
      showDot: false,
      tone: FeatureChipTone.Neutral,
    },
  ];
  for (const value of sortedValues) {
    const valueDef = valueDefByName.get(value);
    const count = countByValue.get(value) ?? 0;
    const active = activeFilterValue === value;
    pills.push({
      key: `${activeAxis.key}:${value}`,
      label: value,
      value,
      count,
      active,
      dimmed: count === 0 && !active,
      showDot: valueDef?.showDot ?? false,
      tone: valueDef?.tone ?? FeatureChipTone.Neutral,
    });
  }
  return pills;
}

/**
 * Groups filtered feature rows by activeAxis in axis value order, auto-expanding all groups while filters are active.
 */
export function buildFeatureGroups(
  filteredRows: readonly FeatureRowViewModel[],
  activeAxis: FeatureAxis,
  collapsedGroupKeys: ReadonlySet<string>,
  hasActiveFilters: boolean,
): FeatureGroupSection[] {
  const rowsByValue = new Map<string, FeatureRowViewModel[]>();
  for (const row of filteredRows) {
    const label = row.resolvedLabels.find(
      (item) => item.axisKey === activeAxis.key,
    );
    const value = label?.value ?? '';
    const bucket = rowsByValue.get(value);
    if (bucket) {
      bucket.push(row);
    } else {
      rowsByValue.set(value, [row]);
    }
  }
  const sortedValues = sortAxisValues(rowsByValue.keys(), activeAxis.values);
  const valueDefByName = new Map(
    activeAxis.values.map((item) => [item.value, item]),
  );
  const groups: FeatureGroupSection[] = [];
  for (const value of sortedValues) {
    // sortedValues comes directly from rowsByValue.keys(), so every key maps to a non-empty bucket.
    const rows = rowsByValue.get(value)!;
    const valueDef = valueDefByName.get(value);
    const key = `${activeAxis.key}:${value}`;
    const selectedCount = rows.filter((row) => row.feature.enabled).length;
    groups.push({
      key,
      axisKey: activeAxis.key,
      title: value || 'Other',
      description: valueDef?.description ?? '',
      rows,
      selectedCount,
      totalCount: rows.length,
      allSelected: selectedCount === rows.length,
      collapsed: !hasActiveFilters && collapsedGroupKeys.has(key),
      headerIcon: activeAxis.showHeaderIcon ? (valueDef?.icon ?? '') : '',
      headerTone: valueDef?.tone ?? FeatureChipTone.Neutral,
    });
  }
  return groups;
}

/**
 * Builds a state map disabling all features in groupFeatures when all are enabled, or enabling all otherwise.
 */
export function buildToggleGroupStates(
  groupFeatures: readonly InspectionFeature[],
): FeatureSelectionMap {
  const nextEnabled = !groupFeatures.every((feature) => feature.enabled);
  return Object.fromEntries(
    groupFeatures.map((feature) => [feature.id, nextEnabled]),
  );
}

/**
 * Builds a state map restoring every feature to its defaultEnabled value.
 */
export function buildResetDefaultStates(
  allFeatures: readonly InspectionFeature[],
): FeatureSelectionMap {
  return Object.fromEntries(
    allFeatures.map((feature) => [feature.id, feature.defaultEnabled]),
  );
}

/**
 * Builds a state map disabling every feature in allFeatures.
 */
export function buildClearAllStates(
  allFeatures: readonly InspectionFeature[],
): FeatureSelectionMap {
  return Object.fromEntries(allFeatures.map((feature) => [feature.id, false]));
}

/**
 * Reports whether every feature's current enabled state matches its defaultEnabled value.
 */
export function areDefaultFeaturesSelected(
  allFeatures: readonly InspectionFeature[],
): boolean {
  return allFeatures.every(
    (feature) => feature.enabled === feature.defaultEnabled,
  );
}

function buildChipViewModel(
  members: readonly ResolvedFeatureLabel[],
  activeFilters: FeatureFilterMap,
  activeGroupByKey: string | null,
  interactiveAxisKeys: ReadonlySet<string>,
): FeatureChipViewModel {
  const first = members[0];
  const activeMember = members.find(
    (member) => activeFilters[member.axisKey] === member.value,
  );
  const groupByMember =
    activeGroupByKey !== null
      ? members.find((member) => member.axisKey === activeGroupByKey)
      : undefined;
  const firstInteractive = members.find((member) =>
    interactiveAxisKeys.has(member.axisKey),
  );
  const target = activeMember ?? groupByMember ?? firstInteractive ?? first;
  const filtered = activeMember !== undefined;
  const interactive = firstInteractive !== undefined;
  const tooltipLines: string[] = [];
  if (members.length === 1) {
    tooltipLines.push(`${first.axisKey}: ${first.value}`);
    if (first.tooltip) {
      tooltipLines.push(first.tooltip);
    }
  } else {
    const axisKeys = members.map((member) => member.axisKey).join(' / ');
    tooltipLines.push(`${axisKeys}: ${first.displayLabel}`);
    const seenBodies = new Set<string>();
    for (const member of members) {
      if (member.tooltip && !seenBodies.has(member.tooltip)) {
        seenBodies.add(member.tooltip);
        tooltipLines.push(member.tooltip);
      }
    }
  }
  if (interactive) {
    tooltipLines.push(
      filtered ? '(Click to clear filter)' : '(Click to filter)',
    );
  }
  return {
    key: `${members.map((member) => member.axisKey).join('|')}:${first.displayLabel}`,
    displayLabel: first.displayLabel,
    tone: first.tone,
    icon: first.icon,
    tooltip: tooltipLines.join('\n'),
    targetAxisKey: target.axisKey,
    targetValue: target.value,
    filtered,
    interactive,
  };
}

function sortAxisValues(
  values: Iterable<string>,
  registeredValues: readonly FeatureAxisValue[],
): string[] {
  const indexByValue = new Map<string, number>();
  registeredValues.forEach((item, index) => {
    indexByValue.set(item.value, index);
  });
  return [...values].sort((a, b) => {
    const indexA = indexByValue.get(a);
    const indexB = indexByValue.get(b);
    if (indexA !== undefined && indexB !== undefined) {
      return indexA - indexB;
    }
    if (indexA !== undefined) {
      return -1;
    }
    if (indexB !== undefined) {
      return 1;
    }
    return a.localeCompare(b);
  });
}
