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
  InspectionFeature,
} from 'src/app/common/schema/api-types';
import {
  FeatureRowViewModel,
  ResolvedFeatureLabel,
} from 'src/app/dialogs/new-inspection/types/feature-selector.types';
import {
  areDefaultFeaturesSelected,
  buildClearAllStates,
  buildFacetPills,
  buildFeatureGroups,
  buildResetDefaultStates,
  buildToggleGroupStates,
  buildVisibleChipGroups,
  filterFeatureRows,
  getGroupableAxes,
  matchesFeatureSearch,
  resolveFeatureLabels,
} from 'src/app/dialogs/new-inspection/utils/feature-selector.utils';

const sampleAxes: readonly FeatureAxis[] = [
  {
    key: 'product',
    label: 'By product',
    order: 100,
    defaultValue: '',
    showChipForDefault: true,
    values: [
      {
        value: 'Kubernetes',
        description: 'Core Kubernetes telemetry',
        color: '',
        icon: 'deployed_code',
      },
      {
        value: 'Cloud Asset Inventory',
        description: 'Initial resource snapshot history',
        color: '',
        icon: 'layers',
      },
    ],
  },
  {
    key: 'source',
    label: 'By source',
    order: 200,
    defaultValue: '',
    showChipForDefault: true,
    values: [
      {
        value: 'Cloud Logging',
        description: 'Runtime log streams',
        color: '',
        icon: 'terminal',
      },
      {
        value: 'Cloud Asset Inventory',
        description: 'Resource snapshot history API',
        color: '',
        icon: 'layers',
      },
    ],
  },
  {
    key: 'cost',
    label: 'By cost',
    order: 300,
    defaultValue: '',
    showChipForDefault: true,
    values: [
      {
        value: 'Light',
        description: 'Low volume',
        color: '#43a047',
        icon: 'signal_cellular_alt_1_bar',
      },
      {
        value: 'Heavy',
        description: 'Can be very large',
        color: '#e53935',
        icon: 'signal_cellular_alt',
      },
    ],
  },
  {
    key: 'channel',
    label: 'By channel',
    order: 400,
    defaultValue: 'Standard',
    showChipForDefault: false,
    values: [
      {
        value: 'Standard',
        description: 'Default release channel',
        color: '',
        icon: '',
      },
      {
        value: 'Preview',
        description: 'Optional preview features',
        color: '#00796b',
        icon: 'science',
      },
    ],
  },
];

const sampleFeatures: readonly InspectionFeature[] = [
  {
    id: 'k8s-events',
    label: 'Kubernetes Event Logs',
    description: 'Gather Kubernetes events.',
    enabled: true,
    defaultEnabled: true,
    labels: [
      {
        axisKey: 'product',
        value: 'Kubernetes',
        displayLabel: '',
        tooltip: '',
        defaulted: false,
      },
      {
        axisKey: 'source',
        value: 'Cloud Logging',
        displayLabel: '',
        tooltip: '',
        defaulted: false,
      },
      {
        axisKey: 'cost',
        value: 'Light',
        displayLabel: '',
        tooltip: '',
        defaulted: false,
      },
      {
        axisKey: 'channel',
        value: 'Standard',
        displayLabel: '',
        tooltip: '',
        defaulted: true,
      },
    ],
    notes: [],
  },
  {
    id: 'cai-snapshots',
    label: 'CAI Snapshots',
    description: 'Query initial resource snapshots.',
    enabled: true,
    defaultEnabled: true,
    labels: [
      {
        axisKey: 'product',
        value: 'Cloud Asset Inventory',
        displayLabel: '',
        tooltip: '',
        defaulted: false,
      },
      {
        axisKey: 'source',
        value: 'Cloud Asset Inventory',
        displayLabel: '',
        tooltip: '',
        defaulted: false,
      },
      {
        axisKey: 'cost',
        value: 'Heavy',
        displayLabel: '',
        tooltip: 'Slow on very large clusters.',
        defaulted: false,
      },
      {
        axisKey: 'channel',
        value: 'Preview',
        displayLabel: 'Preview beta',
        tooltip: '',
        defaulted: false,
      },
    ],
    notes: [
      {
        icon: 'schedule',
        label: 'Slow on large clusters',
        tooltip: 'Takes longer with many resources.',
      },
    ],
  },
];

function buildRows(
  features: readonly InspectionFeature[],
  axes: readonly FeatureAxis[],
): FeatureRowViewModel[] {
  return features.map((feature) => ({
    feature,
    resolvedLabels: resolveFeatureLabels(feature, axes),
    visibleChips: [],
  }));
}

describe('feature-selector.utils', () => {
  // Returns only axes that have at least two distinct values across features in input order.
  it('filters groupable axes to those with two or more distinct values', () => {
    const singleValueAxis: FeatureAxis = {
      key: 'single',
      label: 'By single',
      order: 50,
      defaultValue: 'Only',
      showChipForDefault: true,
      values: [],
    };
    const features = sampleFeatures.map((feature) => ({
      ...feature,
      labels: [
        ...feature.labels,
        {
          axisKey: 'single',
          value: 'Only',
          displayLabel: '',
          tooltip: '',
          defaulted: false,
        },
      ],
    }));

    const result = getGroupableAxes([singleValueAxis, ...sampleAxes], features);

    expect(result.map((axis) => axis.key)).toEqual([
      'product',
      'source',
      'cost',
      'channel',
    ]);
  });

  // Resolves label metadata in axis order, hides defaulted chips when showChipForDefault is false, and applies neutral defaults for unlisted values.
  it('resolves feature labels with overrides, default visibility, and unlisted value fallbacks', () => {
    const feature: InspectionFeature = {
      ...sampleFeatures[0],
      labels: [
        {
          axisKey: 'channel',
          value: 'Standard',
          displayLabel: '',
          tooltip: '',
          defaulted: true,
        },
        {
          axisKey: 'product',
          value: 'UnlistedProduct',
          displayLabel: 'Custom Display',
          tooltip: '',
          defaulted: false,
        },
        {
          axisKey: 'cost',
          value: 'Heavy',
          displayLabel: '',
          tooltip: 'Feature override.',
          defaulted: false,
        },
      ],
    };

    const resolved = resolveFeatureLabels(feature, [...sampleAxes].reverse());

    expect(resolved).toEqual([
      {
        axisKey: 'product',
        value: 'UnlistedProduct',
        displayLabel: 'Custom Display',
        tooltip: '',
        color: '',
        icon: '',
        showChip: true,
        defaulted: false,
      },
      {
        axisKey: 'cost',
        value: 'Heavy',
        displayLabel: 'Heavy',
        tooltip: 'Feature override.',
        color: '#e53935',
        icon: 'signal_cellular_alt',
        showChip: true,
        defaulted: false,
      },
      {
        axisKey: 'channel',
        value: 'Standard',
        displayLabel: 'Standard',
        tooltip: 'Default release channel',
        color: '',
        icon: '',
        showChip: false,
        defaulted: true,
      },
    ]);
  });

  // Matches AND-ed visible text tokens, notes, and key:value tokens including hidden defaulted labels while hiding defaulted values from plain-text search.
  it('matches search queries across visible text, notes, and key:value tokens', () => {
    const eventLabels = resolveFeatureLabels(sampleFeatures[0], sampleAxes);
    const caiLabels = resolveFeatureLabels(sampleFeatures[1], sampleAxes);

    expect(matchesFeatureSearch(sampleFeatures[0], eventLabels, '  ')).toBe(
      true,
    );
    expect(
      matchesFeatureSearch(
        sampleFeatures[0],
        eventLabels,
        'kubernetes channel:stand',
      ),
    ).toBe(true);
    expect(
      matchesFeatureSearch(sampleFeatures[0], eventLabels, 'standard'),
    ).toBe(false);
    expect(
      matchesFeatureSearch(sampleFeatures[1], caiLabels, 'slow preview'),
    ).toBe(true);
    expect(
      matchesFeatureSearch(sampleFeatures[1], caiLabels, 'beta cost:hea'),
    ).toBe(true);
    expect(
      matchesFeatureSearch(sampleFeatures[1], caiLabels, 'unknown:token'),
    ).toBe(false);
  });

  // Merges visible chips sharing a normalized displayLabel, deduplicates tooltip bodies, and chooses click target by active filter, then groupBy, then first axis.
  it('deduplicates matching display labels and resolves merged chip click targets', () => {
    const caiLabels = resolveFeatureLabels(sampleFeatures[1], sampleAxes);
    const interactive = new Set(['product', 'source', 'cost', 'channel']);

    const defaultTarget = buildVisibleChipGroups(
      caiLabels,
      {},
      'cost',
      interactive,
    );
    const groupByTarget = buildVisibleChipGroups(
      caiLabels,
      {},
      'source',
      interactive,
    );
    const activeTarget = buildVisibleChipGroups(
      caiLabels,
      { source: 'Cloud Asset Inventory' },
      'product',
      interactive,
    );

    expect(defaultTarget[0]).toEqual({
      key: 'product|source:Cloud Asset Inventory',
      displayLabel: 'Cloud Asset Inventory',
      color: '',
      icon: 'layers',
      tooltip:
        'product / source: Cloud Asset Inventory\nInitial resource snapshot history\nResource snapshot history API\n(Click to filter)',
      targetAxisKey: 'product',
      targetValue: 'Cloud Asset Inventory',
      filtered: false,
      interactive: true,
    });
    expect(groupByTarget[0].targetAxisKey).toBe('source');
    expect(activeTarget[0].targetAxisKey).toBe('source');
    expect(activeTarget[0].filtered).toBe(true);
    expect(activeTarget[0].tooltip).toContain('(Click to clear filter)');
  });

  // Computes facet pill counts ignoring the active axis filter, marks zero-count inactive pills as dimmed, and orders unlisted values alphabetically after registered values.
  it('builds cross-filtered facet pills ordered by axis definition then localeCompare', () => {
    const unlistedFeature: InspectionFeature = {
      ...sampleFeatures[0],
      id: 'zeta-feat',
      labels: [
        {
          axisKey: 'product',
          value: 'Zeta',
          displayLabel: '',
          tooltip: '',
          defaulted: false,
        },
        {
          axisKey: 'cost',
          value: 'Light',
          displayLabel: '',
          tooltip: '',
          defaulted: false,
        },
      ],
    };
    const alphaFeature: InspectionFeature = {
      ...sampleFeatures[0],
      id: 'alpha-feat',
      labels: [
        {
          axisKey: 'product',
          value: 'Alpha',
          displayLabel: '',
          tooltip: '',
          defaulted: false,
        },
        {
          axisKey: 'cost',
          value: 'Heavy',
          displayLabel: '',
          tooltip: '',
          defaulted: false,
        },
      ],
    };
    const rows = buildRows(
      [...sampleFeatures, unlistedFeature, alphaFeature],
      sampleAxes,
    );

    const pills = buildFacetPills(
      rows,
      sampleAxes[0],
      { product: 'Kubernetes', cost: 'Light' },
      '',
    );

    expect(
      pills.map((pill) => ({
        label: pill.label,
        count: pill.count,
        active: pill.active,
        dimmed: pill.dimmed,
      })),
    ).toEqual([
      { label: 'All', count: 2, active: false, dimmed: false },
      { label: 'Kubernetes', count: 1, active: true, dimmed: false },
      { label: 'Cloud Asset Inventory', count: 0, active: false, dimmed: true },
      { label: 'Alpha', count: 0, active: false, dimmed: true },
      { label: 'Zeta', count: 1, active: false, dimmed: false },
    ]);
  });

  // Filters rows with all active axis constraints unless ignoreAxisKey is supplied.
  it('filters rows across multiple axes and honors ignoreAxisKey', () => {
    const rows = buildRows(sampleFeatures, sampleAxes);

    const strict = filterFeatureRows(
      rows,
      { product: 'Kubernetes', cost: 'Heavy' },
      '',
    );
    const ignored = filterFeatureRows(
      rows,
      { product: 'Kubernetes', cost: 'Heavy' },
      '',
      'cost',
    );

    expect(strict.map((row) => row.feature.id)).toEqual([]);
    expect(ignored.map((row) => row.feature.id)).toEqual(['k8s-events']);
  });

  // Groups rows with axis value header icons and colors, and auto-expands collapsed groups while filters are active.
  it('builds feature groups with header icon metadata and auto-expansion on active filters', () => {
    const rows = buildRows(sampleFeatures, sampleAxes);
    const collapsed = new Set(['cost:Light']);

    const withoutFilters = buildFeatureGroups(
      rows,
      sampleAxes[2],
      collapsed,
      false,
    );
    const withFilters = buildFeatureGroups(
      rows,
      sampleAxes[2],
      collapsed,
      true,
    );

    expect(withoutFilters[0].collapsed).toBe(true);
    expect(withoutFilters[0].headerIcon).toBe('signal_cellular_alt_1_bar');
    expect(withoutFilters[0].headerColor).toBe('#43a047');
    expect(withoutFilters[0].allSelected).toBe(true);
    expect(withFilters[0].collapsed).toBe(false);
  });

  // Builds toggle-group, reset-default, clear-all, and default-comparison helpers accurately.
  it('builds bulk selection state maps and detects default selection equality', () => {
    const modified: readonly InspectionFeature[] = [
      { ...sampleFeatures[0], enabled: true, defaultEnabled: true },
      { ...sampleFeatures[1], enabled: false, defaultEnabled: true },
    ];

    expect(areDefaultFeaturesSelected(sampleFeatures)).toBe(true);
    expect(areDefaultFeaturesSelected(modified)).toBe(false);
    expect(buildToggleGroupStates(modified)).toEqual({
      'k8s-events': true,
      'cai-snapshots': true,
    });
    expect(buildToggleGroupStates(sampleFeatures)).toEqual({
      'k8s-events': false,
      'cai-snapshots': false,
    });
    expect(buildResetDefaultStates(modified)).toEqual({
      'k8s-events': true,
      'cai-snapshots': true,
    });
    expect(buildClearAllStates(sampleFeatures)).toEqual({
      'k8s-events': false,
      'cai-snapshots': false,
    });
  });

  // Returns false when a key:value search token matches an existing axis key whose resolved value does not contain the queried text.
  it('rejects a feature when a key:value token does not match the resolved label value', () => {
    const eventLabels = resolveFeatureLabels(sampleFeatures[0], sampleAxes);

    const matched = matchesFeatureSearch(
      sampleFeatures[0],
      eventLabels,
      'cost:heavy',
    );

    expect(matched).toBe(false);
  });

  // Skips labels with showChip=false and omits an extra tooltip line when a single-member chip has an empty tooltip.
  it('omits hidden defaulted chips and formats single-member tooltips with and without tooltip text', () => {
    const feature: InspectionFeature = {
      ...sampleFeatures[0],
      labels: [
        {
          axisKey: 'product',
          value: 'Kubernetes',
          displayLabel: '',
          tooltip: '',
          defaulted: false,
        },
        {
          axisKey: 'source',
          value: 'CustomSource',
          displayLabel: '',
          tooltip: '',
          defaulted: false,
        },
        {
          axisKey: 'channel',
          value: 'Standard',
          displayLabel: '',
          tooltip: '',
          defaulted: true,
        },
      ],
    };
    const resolvedLabels = resolveFeatureLabels(feature, sampleAxes);

    const chips = buildVisibleChipGroups(
      resolvedLabels,
      {},
      'product',
      new Set(['product', 'source']),
    );

    expect(chips).toEqual([
      {
        key: 'product:Kubernetes',
        displayLabel: 'Kubernetes',
        color: '',
        icon: 'deployed_code',
        tooltip:
          'product: Kubernetes\nCore Kubernetes telemetry\n(Click to filter)',
        targetAxisKey: 'product',
        targetValue: 'Kubernetes',
        filtered: false,
        interactive: true,
      },
      {
        key: 'source:CustomSource',
        displayLabel: 'CustomSource',
        color: '',
        icon: '',
        tooltip: 'source: CustomSource\n(Click to filter)',
        targetAxisKey: 'source',
        targetValue: 'CustomSource',
        filtered: false,
        interactive: true,
      },
    ]);
  });

  // Selects the first interactive merged member when no filter is active and activeGroupByKey is null.
  it('targets the first interactive member when activeGroupByKey is null', () => {
    const caiLabels = resolveFeatureLabels(sampleFeatures[1], sampleAxes);

    const chips = buildVisibleChipGroups(
      caiLabels,
      {},
      null,
      new Set(['source']),
    );

    expect(chips[0].targetAxisKey).toBe('source');
    expect(chips[0].targetValue).toBe('Cloud Asset Inventory');
    expect(chips[0].interactive).toBe(true);
  });

  // Falls back to the first merged member and omits the click hint when no member axis is interactive.
  it('falls back to the first member without a click hint when non-interactive', () => {
    const caiLabels = resolveFeatureLabels(sampleFeatures[1], sampleAxes);

    const chips = buildVisibleChipGroups(caiLabels, {}, null, new Set());

    expect(chips[0]).toEqual({
      key: 'product|source:Cloud Asset Inventory',
      displayLabel: 'Cloud Asset Inventory',
      color: '',
      icon: 'layers',
      tooltip:
        'product / source: Cloud Asset Inventory\nInitial resource snapshot history\nResource snapshot history API',
      targetAxisKey: 'product',
      targetValue: 'Cloud Asset Inventory',
      filtered: false,
      interactive: false,
    });
  });

  // Deduplicates identical non-empty tooltip bodies and skips empty tooltips when merging chips.
  it('deduplicates repeated tooltips and skips empty tooltips on merged chips', () => {
    const mergedLabels: readonly ResolvedFeatureLabel[] = [
      {
        axisKey: 'first',
        value: 'Shared',
        displayLabel: 'Shared',
        tooltip: 'Shared detail.',
        color: '',
        icon: '',
        showChip: true,
        defaulted: false,
      },
      {
        axisKey: 'second',
        value: 'Shared',
        displayLabel: 'Shared',
        tooltip: '',
        color: '',
        icon: '',
        showChip: true,
        defaulted: false,
      },
      {
        axisKey: 'third',
        value: 'Shared',
        displayLabel: 'Shared',
        tooltip: 'Shared detail.',
        color: '',
        icon: '',
        showChip: true,
        defaulted: false,
      },
    ];

    const chips = buildVisibleChipGroups(mergedLabels, {}, null, new Set());

    expect(chips[0].tooltip).toBe(
      'first / second / third: Shared\nShared detail.',
    );
  });

  // Preserves registered facet pill colors, falls back to empty for neutral or unlisted values, and sorts registered values ahead of unlisted values in definition order.
  it('assigns facet pill colors and sorts three registered values before unlisted values', () => {
    const tierAxis: FeatureAxis = {
      key: 'tier',
      label: 'By tier',
      order: 100,
      defaultValue: '',
      showChipForDefault: true,
      values: [
        {
          value: 'Gold',
          description: 'Top tier',
          color: '#43a047',
          icon: '',
        },
        {
          value: 'Silver',
          description: 'Middle tier',
          color: '#d97706',
          icon: '',
        },
        {
          value: 'Bronze',
          description: 'Base tier',
          color: '',
          icon: '',
        },
      ],
    };
    const tierFeatures: readonly InspectionFeature[] = [
      'Zeta',
      'Bronze',
      'Alpha',
      'Silver',
      'Gold',
    ].map((tierValue) => ({
      ...sampleFeatures[0],
      id: `feat-${tierValue.toLowerCase()}`,
      labels: [
        {
          axisKey: 'tier',
          value: tierValue,
          displayLabel: '',
          tooltip: '',
          defaulted: false,
        },
      ],
    }));
    const rows = buildRows(tierFeatures, [tierAxis]);

    const pills = buildFacetPills(rows, tierAxis, {}, '');

    expect(
      pills.map((pill) => ({
        label: pill.label,
        color: pill.color,
        count: pill.count,
      })),
    ).toEqual([
      { label: 'All', color: '', count: 5 },
      { label: 'Gold', color: '#43a047', count: 1 },
      { label: 'Silver', color: '#d97706', count: 1 },
      { label: 'Bronze', color: '', count: 1 },
      { label: 'Alpha', color: '', count: 1 },
      { label: 'Zeta', color: '', count: 1 },
    ]);
  });

  // Combines multiple rows sharing an axis value into one group and places unlabeled rows into an Other group with empty metadata and neutral color.
  it('groups multiple matching rows together and falls back to Other for unlabeled rows', () => {
    const secondLight: InspectionFeature = {
      ...sampleFeatures[0],
      id: 'k8s-events-2',
    };
    const unlabeled: InspectionFeature = {
      ...sampleFeatures[0],
      id: 'no-cost',
      labels: [],
    };
    const rows = buildRows(
      [unlabeled, sampleFeatures[0], secondLight],
      sampleAxes,
    );

    const groups = buildFeatureGroups(rows, sampleAxes[2], new Set(), false);

    expect(
      groups.map((group) => ({
        title: group.title,
        description: group.description,
        headerIcon: group.headerIcon,
        headerColor: group.headerColor,
        rowIds: group.rows.map((row) => row.feature.id),
      })),
    ).toEqual([
      {
        title: 'Light',
        description: 'Low volume',
        headerIcon: 'signal_cellular_alt_1_bar',
        headerColor: '#43a047',
        rowIds: ['k8s-events', 'k8s-events-2'],
      },
      {
        title: 'Other',
        description: '',
        headerIcon: '',
        headerColor: '',
        rowIds: ['no-cost'],
      },
    ]);
  });

  // Displays group header icons whenever the axis value defines an icon and leaves headerIcon empty when omitted.
  it('derives group header icons directly from axis value icons', () => {
    const rows = buildRows([sampleFeatures[0]], sampleAxes);

    const withIcon = buildFeatureGroups(rows, sampleAxes[0], new Set(), false);
    const withoutIcon = buildFeatureGroups(
      rows,
      sampleAxes[3],
      new Set(),
      false,
    );

    expect(withIcon[0].headerIcon).toBe('deployed_code');
    expect(withIcon[0].headerColor).toBe('');
    expect(withIcon[0].description).toBe('Core Kubernetes telemetry');
    expect(withoutIcon[0].headerIcon).toBe('');
    expect(withoutIcon[0].headerColor).toBe('');
  });
});
