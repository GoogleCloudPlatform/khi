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

import { ConnectedPosition, OverlayModule } from '@angular/cdk/overlay';
import { NgTemplateOutlet } from '@angular/common';
import {
  Component,
  computed,
  effect,
  ElementRef,
  input,
  linkedSignal,
  output,
  viewChild,
} from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatIconModule } from '@angular/material/icon';
import { MatTooltipModule } from '@angular/material/tooltip';
import { BreaklinePipe } from 'src/app/common/breakline.pipe';
import {
  FeatureAxis,
  FeatureChipTone,
  InspectionFeature,
} from 'src/app/common/schema/api-types';
import {
  ActiveFeatureFilter,
  FeatureChipViewModel,
  FeatureFilterMap,
  FeatureGroupSection,
  FeatureRowViewModel,
  FeatureSelectionMap,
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
  resolveFeatureLabels,
} from 'src/app/dialogs/new-inspection/utils/feature-selector.utils';
import { KHIIconRegistrationModule } from 'src/app/shared/module/icon-registration.module';

const SMALL_TARGET_MAX_FEATURES = 3;

const SELECTED_POPOVER_POSITIONS: readonly ConnectedPosition[] = [
  {
    originX: 'start',
    originY: 'top',
    overlayX: 'start',
    overlayY: 'bottom',
    offsetY: -8,
  },
];

const IGNORED_SHORTCUT_TAGS = new Set(['INPUT', 'TEXTAREA', 'SELECT']);

/**
 * Dumb component for searching, grouping, filtering, and selecting features in Step 2 of the new inspection dialog.
 */
@Component({
  selector: 'khi-new-inspection-feature-selector',
  templateUrl: './feature-selector.component.html',
  styleUrl: './feature-selector.component.scss',
  imports: [
    NgTemplateOutlet,
    MatButtonModule,
    MatCheckboxModule,
    MatIconModule,
    MatTooltipModule,
    OverlayModule,
    KHIIconRegistrationModule,
    BreaklinePipe,
  ],
  host: {
    '(document:keydown)': 'onDocumentKeydown($event)',
  },
})
export class FeatureSelectorComponent {
  protected readonly FeatureChipTone = FeatureChipTone;
  protected readonly popoverPositions: ConnectedPosition[] = [
    ...SELECTED_POPOVER_POSITIONS,
  ];

  private readonly searchInput =
    viewChild<ElementRef<HTMLInputElement>>('searchInput');

  /**
   * Ordered list of inspection features to display.
   */
  readonly features = input.required<readonly InspectionFeature[]>();

  /**
   * Active classification axes for the current inspection features, sorted by order.
   */
  readonly axes = input.required<readonly FeatureAxis[]>();

  /**
   * Identifier of the active inspection type; changing it resets local search, filter, collapse, and grouping state.
   */
  readonly inspectionTypeId = input<string | null>(null);

  /**
   * Emits a partial or full map of feature IDs to their requested enabled states.
   */
  readonly updateFeatureStates = output<FeatureSelectionMap>();

  /**
   * Emits when the user clicks the Back button to return to Step 1.
   */
  readonly previousStep = output<void>();

  /**
   * Emits when the user clicks the Next button to proceed to Step 3.
   */
  readonly nextStep = output<void>();

  protected readonly search = linkedSignal<string | null, string>({
    source: () => this.inspectionTypeId(),
    computation: () => '',
  });

  protected readonly filters = linkedSignal<string | null, FeatureFilterMap>({
    source: () => this.inspectionTypeId(),
    computation: () => ({}),
  });

  protected readonly collapsedGroupKeys = linkedSignal<
    string | null,
    ReadonlySet<string>
  >({
    source: () => this.inspectionTypeId(),
    computation: () => new Set<string>(),
  });

  protected readonly selectedPopoverOpen = linkedSignal<string | null, boolean>(
    {
      source: () => this.inspectionTypeId(),
      computation: () => false,
    },
  );

  protected readonly selectedGroupByKey = linkedSignal<
    string | null,
    string | null
  >({
    source: () => this.inspectionTypeId(),
    computation: () => null,
  });

  /**
   * Whether the target has three or fewer features, hiding grouping and filter chrome automatically.
   */
  protected readonly isSmallTarget = computed(
    () => this.features().length <= SMALL_TARGET_MAX_FEATURES,
  );

  /**
   * Explanatory banner copy shown for small targets.
   */
  protected readonly smallTargetBannerText = computed(() => {
    const count = this.features().length;
    if (count === 1) {
      return 'Grouping and filters are hidden because this target has only 1 feature.';
    }
    return `Grouping and filters are hidden because this target has only ${count} features.`;
  });

  /**
   * Axes with at least two distinct values across the current features.
   */
  protected readonly groupableAxes = computed(() =>
    getGroupableAxes(this.axes(), this.features()),
  );

  /**
   * Active grouping axis, defaulting to the first groupable axis when unset or no longer available.
   */
  protected readonly activeAxis = computed<FeatureAxis | null>(() => {
    const available = this.groupableAxes();
    if (available.length === 0) {
      return null;
    }
    const chosen = this.selectedGroupByKey();
    return available.find((axis) => axis.key === chosen) ?? available[0];
  });

  /**
   * Axis keys whose row chips act as clickable filter toggles.
   */
  protected readonly interactiveAxisKeys = computed<ReadonlySet<string>>(() => {
    if (this.isSmallTarget()) {
      return new Set<string>();
    }
    return new Set(this.groupableAxes().map((axis) => axis.key));
  });

  /**
   * Whether the search, grouping switcher, and facet pill toolbar should be rendered.
   */
  protected readonly showToolbar = computed(
    () => !this.isSmallTarget() && this.groupableAxes().length > 0,
  );

  /**
   * All features paired with their resolved labels and deduplicated visible chips.
   */
  protected readonly allRows = computed<readonly FeatureRowViewModel[]>(() => {
    const axes = this.axes();
    const activeFilters = this.filters();
    const activeGroupByKey = this.activeAxis()?.key ?? null;
    const interactiveKeys = this.interactiveAxisKeys();
    return this.features().map((feature) => {
      const resolvedLabels = resolveFeatureLabels(feature, axes);
      return {
        feature,
        resolvedLabels,
        visibleChips: buildVisibleChipGroups(
          resolvedLabels,
          activeFilters,
          activeGroupByKey,
          interactiveKeys,
        ),
      };
    });
  });

  /**
   * Removable summary pills representing the current search query and active axis filters.
   */
  protected readonly activeFilterPills = computed<
    readonly ActiveFeatureFilter[]
  >(() => {
    const pills: ActiveFeatureFilter[] = [];
    const trimmedSearch = this.search().trim();
    if (trimmedSearch !== '') {
      pills.push({
        key: 'search',
        axisKey: null,
        label: `search: "${trimmedSearch}"`,
      });
    }
    const currentFilters = this.filters();
    for (const axis of this.axes()) {
      const value = currentFilters[axis.key];
      if (value) {
        pills.push({
          key: `axis:${axis.key}`,
          axisKey: axis.key,
          label: `${axis.key}: ${value}`,
        });
      }
    }
    return pills;
  });

  /**
   * Whether a search query or at least one axis filter is currently applied.
   */
  protected readonly hasActiveFilters = computed(
    () => this.activeFilterPills().length > 0,
  );

  /**
   * Feature rows matching all active axis filters and the search query.
   */
  protected readonly filteredRows = computed(() => {
    if (!this.showToolbar()) {
      return this.allRows();
    }
    return filterFeatureRows(this.allRows(), this.filters(), this.search());
  });

  /**
   * Facet filter pills for the active grouping axis with cross-filtered match counts.
   */
  protected readonly facetPills = computed(() => {
    const axis = this.activeAxis();
    if (!axis || !this.showToolbar()) {
      return [];
    }
    return buildFacetPills(this.allRows(), axis, this.filters(), this.search());
  });

  /**
   * Collapsible grouped feature sections for the active grouping axis.
   */
  protected readonly featureGroups = computed<readonly FeatureGroupSection[]>(
    () => {
      const axis = this.activeAxis();
      if (!axis || this.isSmallTarget()) {
        return [];
      }
      return buildFeatureGroups(
        this.filteredRows(),
        axis,
        this.collapsedGroupKeys(),
        this.hasActiveFilters(),
      );
    },
  );

  /**
   * Currently enabled features in catalog order.
   */
  protected readonly selectedFeatures = computed(() =>
    this.features().filter((feature) => feature.enabled),
  );

  /**
   * Number of currently enabled features.
   */
  protected readonly selectedCount = computed(
    () => this.selectedFeatures().length,
  );

  /**
   * Whether at least one feature is currently enabled.
   */
  protected readonly hasEnabledFeatures = computed(
    () => this.selectedCount() > 0,
  );

  /**
   * Whether the current selection matches every feature's defaultEnabled flag.
   */
  protected readonly isDefaultSelection = computed(() =>
    areDefaultFeaturesSelected(this.features()),
  );

  /**
   * Whether the selected-features overlay popover is open.
   */
  protected readonly isSelectedPopoverOpen = computed(
    () => this.selectedPopoverOpen() && this.selectedCount() > 0,
  );

  constructor() {
    effect(() => {
      if (this.selectedCount() === 0 && this.selectedPopoverOpen()) {
        this.selectedPopoverOpen.set(false);
      }
    });
  }

  protected onSearchInput(event: Event): void {
    const target = event.target as HTMLInputElement;
    this.search.set(target.value);
  }

  protected clearSearch(): void {
    this.search.set('');
    this.searchInput()?.nativeElement.focus();
  }

  protected selectGroupByAxis(axisKey: string): void {
    this.selectedGroupByKey.set(axisKey);
  }

  protected selectFacetValue(axisKey: string, value: string | null): void {
    const next: Record<string, string> = { ...this.filters() };
    if (value === null || next[axisKey] === value) {
      delete next[axisKey];
    } else {
      next[axisKey] = value;
    }
    this.filters.set(next);
  }

  protected removeActiveFilter(filter: ActiveFeatureFilter): void {
    if (filter.axisKey === null) {
      this.search.set('');
      return;
    }
    const next: Record<string, string> = { ...this.filters() };
    delete next[filter.axisKey];
    this.filters.set(next);
  }

  protected clearAllFilters(): void {
    this.search.set('');
    this.filters.set({});
  }

  protected toggleGroupCollapsed(groupKey: string): void {
    const next = new Set(this.collapsedGroupKeys());
    if (next.has(groupKey)) {
      next.delete(groupKey);
    } else {
      next.add(groupKey);
    }
    this.collapsedGroupKeys.set(next);
  }

  protected toggleGroupSelection(
    event: Event,
    group: FeatureGroupSection,
  ): void {
    event.stopPropagation();
    const states = buildToggleGroupStates(group.rows.map((row) => row.feature));
    this.updateFeatureStates.emit(states);
  }

  protected toggleFeature(feature: InspectionFeature): void {
    this.updateFeatureStates.emit({ [feature.id]: !feature.enabled });
  }

  protected onRowKeydown(event: Event, feature: InspectionFeature): void {
    const target = event.target as HTMLElement | null;
    if (target && (target.tagName === 'BUTTON' || target.tagName === 'INPUT')) {
      return;
    }
    event.preventDefault();
    this.toggleFeature(feature);
  }

  protected onChipClick(event: Event, chip: FeatureChipViewModel): void {
    event.stopPropagation();
    if (!chip.interactive) {
      return;
    }
    this.selectFacetValue(chip.targetAxisKey, chip.targetValue);
  }

  protected toggleSelectedPopover(): void {
    if (this.selectedCount() === 0) {
      return;
    }
    this.selectedPopoverOpen.update((open) => !open);
  }

  protected closeSelectedPopover(): void {
    this.selectedPopoverOpen.set(false);
  }

  protected removeSelectedFeature(featureId: string): void {
    this.updateFeatureStates.emit({ [featureId]: false });
  }

  protected resetDefaultSelection(): void {
    this.updateFeatureStates.emit(buildResetDefaultStates(this.features()));
  }

  protected clearAllSelection(): void {
    this.selectedPopoverOpen.set(false);
    this.updateFeatureStates.emit(buildClearAllStates(this.features()));
  }

  protected onDocumentKeydown(event: KeyboardEvent): void {
    if (
      event.key === '/' &&
      !event.ctrlKey &&
      !event.metaKey &&
      !event.altKey
    ) {
      const target = event.target as HTMLElement | null;
      if (target && IGNORED_SHORTCUT_TAGS.has(target.tagName)) {
        return;
      }
      if (!this.showToolbar()) {
        return;
      }
      event.preventDefault();
      this.searchInput()?.nativeElement.focus();
      return;
    }
    if (event.key === 'Escape') {
      if (this.isSelectedPopoverOpen()) {
        event.preventDefault();
        this.selectedPopoverOpen.set(false);
        return;
      }
      const inputEl = this.searchInput()?.nativeElement;
      if (
        inputEl &&
        document.activeElement === inputEl &&
        this.search() !== ''
      ) {
        event.preventDefault();
        this.search.set('');
      }
    }
  }
}
