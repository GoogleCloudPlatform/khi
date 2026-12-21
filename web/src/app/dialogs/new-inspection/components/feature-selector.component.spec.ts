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
import { NoopAnimationsModule } from '@angular/platform-browser/animations';
import {
  FeatureAxis,
  InspectionFeature,
} from 'src/app/common/schema/api-types';
import { FeatureSelectorComponent } from 'src/app/dialogs/new-inspection/components/feature-selector.component';
import { FeatureSelectionMap } from 'src/app/dialogs/new-inspection/types/feature-selector.types';

const mockAxes: readonly FeatureAxis[] = [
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
        value: 'Cloud Audit Logs',
        description: 'Admin and Kubernetes API activity',
        color: '',
        icon: 'description',
      },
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
        value: 'Medium',
        description: 'Moderate volume',
        color: '#d97706',
        icon: 'signal_cellular_alt_2_bar',
      },
      {
        value: 'Heavy',
        description: 'Very large volume',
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

const mockSmallFeatures: readonly InspectionFeature[] = [
  {
    id: 'feature-audit',
    label: 'Kubernetes Audit Log',
    description: 'Ingest Kubernetes API audit logs.',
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
    ],
    notes: [],
  },
  {
    id: 'feature-event',
    label: 'Kubernetes Event Log',
    description: 'Ingest Kubernetes events.',
    enabled: false,
    defaultEnabled: false,
    labels: [
      {
        axisKey: 'product',
        value: 'Kubernetes',
        displayLabel: '',
        tooltip: '',
        defaulted: false,
      },
    ],
    notes: [],
  },
];

const mockLargeFeatures: readonly InspectionFeature[] = [
  {
    id: 'k8s-audit',
    label: 'Kubernetes Audit Logs',
    description: 'Audit trail for API calls.',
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
        value: 'Cloud Audit Logs',
        displayLabel: '',
        tooltip: '',
        defaulted: false,
      },
      {
        axisKey: 'cost',
        value: 'Medium',
        displayLabel: '',
        tooltip: 'Moderate volume.',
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
    id: 'k8s-events',
    label: 'Kubernetes Event Logs',
    description: 'Cluster events.',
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
    id: 'k8s-node',
    label: 'Kubernetes Node Logs',
    description: 'Kubelet and containerd logs.',
    enabled: false,
    defaultEnabled: false,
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
        value: 'Heavy',
        displayLabel: '',
        tooltip: 'Very large.',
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
    notes: [
      {
        icon: 'tune',
        label: 'Opt-in log',
        tooltip: 'Enable node logging.',
      },
    ],
  },
  {
    id: 'cai-snapshots',
    label: 'Cloud Asset Inventory Resource Snapshots',
    description: 'Initial manifests.',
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
        value: 'Medium',
        displayLabel: '',
        tooltip: 'Can be slow.',
        defaulted: false,
      },
      {
        axisKey: 'channel',
        value: 'Preview',
        displayLabel: '',
        tooltip: '',
        defaulted: false,
      },
    ],
    notes: [],
  },
];

describe('FeatureSelectorComponent', () => {
  let fixture: ComponentFixture<FeatureSelectorComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [NoopAnimationsModule, FeatureSelectorComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(FeatureSelectorComponent);
  });

  // Renders feature rows, applies selected class to enabled features, and shows Default marker only for defaultEnabled features.
  it('should render feature rows, apply selected class to enabled features, and show Default marker', () => {
    fixture.componentRef.setInput('features', mockSmallFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    const rows = fixture.debugElement.queryAll(By.css('.feature-row'));

    expect(rows.length).toBe(2);
    expect(rows[0].nativeElement.classList.contains('selected')).toBeTrue();
    expect(rows[0].query(By.css('.default-marker'))).toBeTruthy();
    expect(rows[1].nativeElement.classList.contains('selected')).toBeFalse();
    expect(rows[1].query(By.css('.default-marker'))).toBeNull();
  });

  // Emits updateFeatureStates with the toggled enabled flag when a feature row is clicked.
  it('should emit updateFeatureStates with toggled state when a row is clicked', () => {
    fixture.componentRef.setInput('features', mockSmallFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const emitted: FeatureSelectionMap[] = [];
    fixture.componentInstance.updateFeatureStates.subscribe((states) => {
      emitted.push(states);
    });

    const rows = fixture.debugElement.queryAll(By.css('.feature-row'));
    rows[1].nativeElement.click();

    expect(emitted).toEqual([{ 'feature-event': true }]);
  });

  // Shows the warning message, Reset to defaults button, and disabled Next button when no feature is enabled.
  it('should show error message and disable Next button when no feature is selected', () => {
    fixture.componentRef.setInput(
      'features',
      mockSmallFeatures.map((feature) => ({ ...feature, enabled: false })),
    );
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    const errorMsg = fixture.debugElement.query(
      By.css('.errmsg-no-selected-feature'),
    );
    const resetButton = fixture.debugElement.query(
      By.css('.reset-default-button'),
    );
    const nextButton = fixture.debugElement.query(By.css('.next-button'));

    expect(errorMsg).toBeTruthy();
    expect(errorMsg.nativeElement.textContent).toContain(
      'Select at least one feature',
    );
    expect(resetButton).toBeTruthy();
    expect(nextButton.nativeElement.disabled).toBeTrue();
  });

  // Enables Next button, hides the error message, and emits nextStep and previousStep when clicked.
  it('should enable Next button, emit nextStep, and emit previousStep on Back click', () => {
    fixture.componentRef.setInput('features', mockSmallFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    let nextStepEmitted = false;
    let previousStepEmitted = false;
    fixture.componentInstance.nextStep.subscribe(() => {
      nextStepEmitted = true;
    });
    fixture.componentInstance.previousStep.subscribe(() => {
      previousStepEmitted = true;
    });

    const errorMsg = fixture.debugElement.query(
      By.css('.errmsg-no-selected-feature'),
    );
    const nextButton = fixture.debugElement.query(By.css('.next-button'));
    const backButton = fixture.debugElement.query(By.css('.back-button'));
    nextButton.nativeElement.click();
    backButton.nativeElement.click();

    expect(errorMsg).toBeNull();
    expect(nextButton.nativeElement.disabled).toBeFalse();
    expect(nextStepEmitted).toBeTrue();
    expect(previousStepEmitted).toBeTrue();
  });

  // Hides the toolbar and shows the singular explanatory small-target banner when only one feature exists.
  it('should hide toolbar and show info banner for small targets with 3 or fewer features', () => {
    fixture.componentRef.setInput('features', [mockSmallFeatures[0]]);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    const banner = fixture.debugElement.query(By.css('.small-target-banner'));

    expect(fixture.debugElement.query(By.css('.features-toolbar'))).toBeNull();
    expect(banner.nativeElement.textContent).toContain(
      'Grouping and filters are hidden because this target has only 1 feature.',
    );
    expect(
      fixture.debugElement.queryAll(By.css('button.feature-chip')).length,
    ).toBe(0);
  });

  // Hides the toolbar and keeps chips non-interactive at the exact 3-feature boundary even when axes have multiple distinct values.
  it('should hide toolbar and render non-interactive chips for exactly 3 features with groupable axes', () => {
    const threeMixedFeatures = [
      mockLargeFeatures[0],
      mockLargeFeatures[1],
      mockLargeFeatures[3],
    ];
    fixture.componentRef.setInput('features', threeMixedFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    const banner = fixture.debugElement.query(By.css('.small-target-banner'));

    expect(fixture.debugElement.query(By.css('.features-toolbar'))).toBeNull();
    expect(banner.nativeElement.textContent).toContain(
      'Grouping and filters are hidden because this target has only 3 features.',
    );
    expect(
      fixture.debugElement.queryAll(By.css('button.feature-chip')).length,
    ).toBe(0);
    expect(
      fixture.debugElement.queryAll(By.css('span.feature-chip')).length,
    ).toBeGreaterThan(0);
  });

  // Hides the toolbar and renders a flat row list without the small-target banner when 4 features have no groupable axis.
  it('should hide toolbar and show a flat list when 4 features have no groupable axis', () => {
    const singleValueFeatures: readonly InspectionFeature[] = [
      'feat-1',
      'feat-2',
      'feat-3',
      'feat-4',
    ].map((id) => ({
      ...mockSmallFeatures[0],
      id,
      label: `Feature ${id}`,
    }));
    fixture.componentRef.setInput('features', singleValueFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    expect(fixture.debugElement.query(By.css('.features-toolbar'))).toBeNull();
    expect(
      fixture.debugElement.query(By.css('.small-target-banner')),
    ).toBeNull();
    expect(fixture.debugElement.queryAll(By.css('.feature-row')).length).toBe(
      4,
    );
  });

  // Groups rows by the first groupable axis in axis value order on initial render.
  it('should group rows by the first groupable axis by default', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.componentRef.setInput('inspectionTypeId', 'gcp-gke');
    fixture.detectChanges();

    const groupTitles = fixture.debugElement
      .queryAll(By.css('.group-title'))
      .map((el) => el.nativeElement.textContent.trim());

    expect(groupTitles).toEqual(['Kubernetes', 'Cloud Asset Inventory']);
  });

  // Filters visible rows and shows the active filter summary when a facet pill is clicked.
  it('should filter rows and show filter summary when a facet pill is clicked', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.componentRef.setInput('inspectionTypeId', 'gcp-gke');
    fixture.detectChanges();

    fixture.debugElement
      .queryAll(By.css('.facet-pill'))[1]
      .nativeElement.click();
    fixture.detectChanges();

    expect(fixture.debugElement.queryAll(By.css('.feature-row')).length).toBe(
      3,
    );
    expect(
      fixture.debugElement.query(By.css('.filter-summary')).nativeElement
        .textContent,
    ).toContain('Showing 3 of 4');
  });

  // Updates cross-axis facet counts to reflect an active filter on another axis when switching grouping.
  it('should reflect existing axis filters in facet counts after switching grouping axis', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.componentRef.setInput('inspectionTypeId', 'gcp-gke');
    fixture.detectChanges();
    fixture.debugElement
      .queryAll(By.css('.facet-pill'))[1]
      .nativeElement.click();
    fixture.detectChanges();

    fixture.debugElement
      .queryAll(By.css('.segment-button'))[2]
      .nativeElement.click();
    fixture.detectChanges();

    const costPills = fixture.debugElement
      .queryAll(By.css('.facet-pill'))
      .map((el) => ({
        label: el
          .query(By.css('.facet-pill-label'))
          .nativeElement.textContent.trim(),
        count: el
          .query(By.css('.facet-pill-count'))
          .nativeElement.textContent.trim(),
      }));
    expect(costPills).toEqual([
      { label: 'All', count: '3' },
      { label: 'Light', count: '1' },
      { label: 'Medium', count: '1' },
      { label: 'Heavy', count: '1' },
    ]);
  });

  // Combines multiple axis filters across grouping switches in the active filter strip and narrows visible rows.
  it('should combine active filter pills across axes when selecting a second facet', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.componentRef.setInput('inspectionTypeId', 'gcp-gke');
    fixture.detectChanges();
    fixture.debugElement
      .queryAll(By.css('.facet-pill'))[1]
      .nativeElement.click();
    fixture.detectChanges();
    fixture.debugElement
      .queryAll(By.css('.segment-button'))[2]
      .nativeElement.click();
    fixture.detectChanges();

    fixture.debugElement
      .queryAll(By.css('.facet-pill'))[3]
      .nativeElement.click();
    fixture.detectChanges();

    const activePills = fixture.debugElement
      .queryAll(By.css('.active-filter-pill'))
      .map((el) => el.nativeElement.children[0].textContent.trim());
    expect(activePills).toEqual(['product: Kubernetes', 'cost: Heavy']);
    expect(fixture.debugElement.queryAll(By.css('.feature-row')).length).toBe(
      1,
    );
  });

  // Filters rows with plain-text search and key:value tokens including hidden defaulted labels, and adds a search active-filter pill.
  it('should filter rows with search text and key:value tokens', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    const inputEl = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    inputEl.value = 'channel:standard kubelet';
    inputEl.dispatchEvent(new Event('input'));
    fixture.detectChanges();

    const rows = fixture.debugElement.queryAll(By.css('.feature-row'));
    const activePills = fixture.debugElement
      .queryAll(By.css('.active-filter-pill'))
      .map((el) => el.nativeElement.children[0].textContent.trim());
    expect(rows.length).toBe(1);
    expect(rows[0].nativeElement.textContent).toContain('Kubernetes Node Logs');
    expect(activePills).toEqual(['search: "channel:standard kubelet"']);
  });

  // Deduplicates matching display labels into one chip and targets the active groupBy axis on click without toggling the row.
  it('should deduplicate identical chips and click target the active groupBy axis without toggling row', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const emitted: FeatureSelectionMap[] = [];
    fixture.componentInstance.updateFeatureStates.subscribe((states) => {
      emitted.push(states);
    });
    fixture.debugElement
      .queryAll(By.css('.segment-button'))[1]
      .nativeElement.click();
    fixture.detectChanges();
    const caiRow = fixture.debugElement
      .queryAll(By.css('.feature-row'))
      .find((el) =>
        el.nativeElement.textContent.includes('Cloud Asset Inventory Resource'),
      )!;
    const caiChips = caiRow
      .queryAll(By.css('.feature-chip'))
      .filter((el) =>
        el.nativeElement.textContent.includes('Cloud Asset Inventory'),
      );

    caiChips[0].nativeElement.click();
    fixture.detectChanges();

    expect(caiChips.length).toBe(1);
    expect(emitted).toEqual([]);
    expect(
      fixture.debugElement.query(By.css('.active-filter-pill')).nativeElement
        .textContent,
    ).toContain('source: Cloud Asset Inventory');
  });

  // Clears the active filter on a merged chip before filtering the newly selected groupBy axis.
  it('should clear an active merged-chip filter even after switching groupBy', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    fixture.debugElement
      .queryAll(By.css('.segment-button'))[1]
      .nativeElement.click();
    fixture.detectChanges();
    fixture.debugElement
      .queryAll(By.css('.feature-chip'))
      .find((el) =>
        el.nativeElement.textContent.includes('Cloud Asset Inventory'),
      )!
      .nativeElement.click();
    fixture.detectChanges();
    fixture.debugElement
      .queryAll(By.css('.segment-button'))[0]
      .nativeElement.click();
    fixture.detectChanges();

    fixture.debugElement
      .queryAll(By.css('.feature-chip'))
      .find((el) =>
        el.nativeElement.textContent.includes('Cloud Asset Inventory'),
      )!
      .nativeElement.click();
    fixture.detectChanges();

    expect(fixture.debugElement.query(By.css('.active-filters'))).toBeNull();
  });

  // Emits bulk selection states when clicking Select group and Deselect group buttons.
  it('should emit bulk states for Select group and Deselect group', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const emitted: FeatureSelectionMap[] = [];
    fixture.componentInstance.updateFeatureStates.subscribe((states) => {
      emitted.push(states);
    });
    const actionButtons = fixture.debugElement.queryAll(
      By.css('.group-action-button'),
    );

    actionButtons[0].nativeElement.click();
    actionButtons[1].nativeElement.click();

    expect(actionButtons[0].nativeElement.textContent.trim()).toBe(
      'Select group',
    );
    expect(actionButtons[1].nativeElement.textContent.trim()).toBe(
      'Deselect group',
    );
    expect(emitted).toEqual([
      { 'k8s-audit': true, 'k8s-events': true, 'k8s-node': true },
      { 'cai-snapshots': false },
    ]);
  });

  // Opens the selected-features popover with the current count and disables Reset to defaults when selection matches defaults.
  it('should open selected popover with Reset to defaults disabled when selection is default', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    fixture.debugElement
      .query(By.css('.selected-summary-button'))
      .nativeElement.click();
    fixture.detectChanges();

    const popover = document.querySelector('.selected-popover') as HTMLElement;
    const resetButton = popover.querySelector(
      '.popover-reset-button',
    ) as HTMLButtonElement;
    expect(popover).toBeTruthy();
    expect(popover.textContent).toContain('Selected (3)');
    expect(resetButton.disabled).toBeTrue();
  });

  // Emits a single-feature disable update when clicking a remove button inside the selected popover.
  it('should emit disable state when clicking remove inside the selected popover', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const emitted: FeatureSelectionMap[] = [];
    fixture.componentInstance.updateFeatureStates.subscribe((states) => {
      emitted.push(states);
    });
    fixture.debugElement
      .query(By.css('.selected-summary-button'))
      .nativeElement.click();
    fixture.detectChanges();

    const removeButton = document.querySelector(
      '.popover-remove-button',
    ) as HTMLButtonElement;
    removeButton.click();

    expect(emitted).toEqual([{ 'k8s-audit': false }]);
  });

  // Enables Reset to defaults when selection diverges from defaults and emits the default state map on click.
  it('should emit default selection states when clicking Reset to defaults in the popover', () => {
    const customFeatures = mockLargeFeatures.map((feature) =>
      feature.id === 'k8s-node' ? { ...feature, enabled: true } : feature,
    );
    fixture.componentRef.setInput('features', customFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const emitted: FeatureSelectionMap[] = [];
    fixture.componentInstance.updateFeatureStates.subscribe((states) => {
      emitted.push(states);
    });
    fixture.debugElement
      .query(By.css('.selected-summary-button'))
      .nativeElement.click();
    fixture.detectChanges();
    const resetButton = document.querySelector(
      '.popover-reset-button',
    ) as HTMLButtonElement;

    resetButton.click();

    expect(resetButton.disabled).toBeFalse();
    expect(emitted).toEqual([
      {
        'k8s-audit': true,
        'k8s-events': true,
        'k8s-node': false,
        'cai-snapshots': true,
      },
    ]);
  });

  // Emits all-false states and closes the popover when clicking Clear all.
  it('should emit all-false states and close the popover on Clear all', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const emitted: FeatureSelectionMap[] = [];
    fixture.componentInstance.updateFeatureStates.subscribe((states) => {
      emitted.push(states);
    });
    fixture.debugElement
      .query(By.css('.selected-summary-button'))
      .nativeElement.click();
    fixture.detectChanges();

    (
      document.querySelector('.popover-clear-button') as HTMLButtonElement
    ).click();
    fixture.detectChanges();

    expect(document.querySelector('.selected-popover')).toBeNull();
    expect(emitted).toEqual([
      {
        'k8s-audit': false,
        'k8s-events': false,
        'k8s-node': false,
        'cai-snapshots': false,
      },
    ]);
  });

  // Closes the selected-features popover when clicking its Close button.
  it('should close the selected popover when clicking Close', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    fixture.debugElement
      .query(By.css('.selected-summary-button'))
      .nativeElement.click();
    fixture.detectChanges();

    (
      document.querySelector('.popover-close-button') as HTMLButtonElement
    ).click();
    fixture.detectChanges();

    expect(document.querySelector('.selected-popover')).toBeNull();
  });

  // Keeps the selected popover open when selectedCount decreases while remaining above zero for the same inspection type.
  it('should keep the selected popover open when selectedCount stays above zero', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.componentRef.setInput('inspectionTypeId', 'gcp-gke');
    fixture.detectChanges();
    fixture.debugElement
      .query(By.css('.selected-summary-button'))
      .nativeElement.click();
    fixture.detectChanges();

    const fewerSelected = mockLargeFeatures.map((feature) =>
      feature.id === 'k8s-audit' ? { ...feature, enabled: false } : feature,
    );
    fixture.componentRef.setInput('features', fewerSelected);
    fixture.detectChanges();

    const popover = document.querySelector('.selected-popover') as HTMLElement;
    expect(popover).toBeTruthy();
    expect(popover.textContent).toContain('Selected (2)');
  });

  // Closes the selected popover when selectedCount drops to zero and keeps it closed if a feature is later re-enabled.
  it('should close the popover when selectedCount drops to zero and stay closed on re-selection', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.componentRef.setInput('inspectionTypeId', 'gcp-gke');
    fixture.detectChanges();
    fixture.debugElement
      .query(By.css('.selected-summary-button'))
      .nativeElement.click();
    fixture.detectChanges();

    fixture.componentRef.setInput(
      'features',
      mockLargeFeatures.map((feature) => ({ ...feature, enabled: false })),
    );
    fixture.detectChanges();
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.detectChanges();

    expect(document.querySelector('.selected-popover')).toBeNull();
  });

  // Resets search, axis filters, grouping selection, collapsed groups, and popover state when inspectionTypeId changes.
  it('should reset local state when inspectionTypeId changes', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.componentRef.setInput('inspectionTypeId', 'gcp-gke');
    fixture.detectChanges();
    fixture.debugElement
      .queryAll(By.css('.group-toggle'))[0]
      .nativeElement.click();
    fixture.debugElement
      .queryAll(By.css('.facet-pill'))[1]
      .nativeElement.click();
    const inputEl = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    inputEl.value = 'audit';
    inputEl.dispatchEvent(new Event('input'));
    fixture.debugElement
      .queryAll(By.css('.segment-button'))[2]
      .nativeElement.click();
    fixture.debugElement
      .query(By.css('.selected-summary-button'))
      .nativeElement.click();
    fixture.detectChanges();

    fixture.componentRef.setInput('inspectionTypeId', 'gcp-composer');
    fixture.detectChanges();

    const refreshedInput = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    expect(refreshedInput.value).toBe('');
    expect(fixture.debugElement.query(By.css('.active-filters'))).toBeNull();
    expect(
      fixture.debugElement
        .query(By.css('.segment-button.active'))
        .nativeElement.textContent.trim(),
    ).toBe('By product');
    expect(
      fixture.debugElement.queryAll(By.css('.group-chevron.collapsed')).length,
    ).toBe(0);
    expect(fixture.debugElement.queryAll(By.css('.feature-row')).length).toBe(
      4,
    );
    expect(document.querySelector('.selected-popover')).toBeNull();
  });

  // Clears the search query and returns focus to the search input when clicking the inline clear button.
  it('should clear search text and focus the input when clicking search-clear', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const inputEl = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    inputEl.value = 'audit';
    inputEl.dispatchEvent(new Event('input'));
    fixture.detectChanges();

    fixture.debugElement.query(By.css('.search-clear')).nativeElement.click();
    fixture.detectChanges();

    expect(inputEl.value).toBe('');
    expect(document.activeElement).toBe(inputEl);
  });

  // Removes only the search filter when clicking its active filter pill while preserving axis filters.
  it('should remove only the search filter when clicking the search active-filter pill', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    fixture.debugElement
      .queryAll(By.css('.facet-pill'))[1]
      .nativeElement.click();
    const inputEl = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    inputEl.value = 'audit';
    inputEl.dispatchEvent(new Event('input'));
    fixture.detectChanges();

    fixture.debugElement
      .queryAll(By.css('.active-filter-pill'))[0]
      .nativeElement.click();
    fixture.detectChanges();

    const remainingPills = fixture.debugElement
      .queryAll(By.css('.active-filter-pill'))
      .map((el) => el.nativeElement.children[0].textContent.trim());
    expect(inputEl.value).toBe('');
    expect(remainingPills).toEqual(['product: Kubernetes']);
  });

  // Removes only the clicked axis filter pill while preserving the active search query.
  it('should remove only the axis filter when clicking its active-filter pill', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    fixture.debugElement
      .queryAll(By.css('.facet-pill'))[1]
      .nativeElement.click();
    const inputEl = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    inputEl.value = 'audit';
    inputEl.dispatchEvent(new Event('input'));
    fixture.detectChanges();

    fixture.debugElement
      .queryAll(By.css('.active-filter-pill'))[1]
      .nativeElement.click();
    fixture.detectChanges();

    const remainingPills = fixture.debugElement
      .queryAll(By.css('.active-filter-pill'))
      .map((el) => el.nativeElement.children[0].textContent.trim());
    expect(remainingPills).toEqual(['search: "audit"']);
  });

  // Clears both search text and axis filters when clicking Clear all filters from the empty state.
  it('should clear search and axis filters when clicking Clear all filters', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    fixture.debugElement
      .queryAll(By.css('.facet-pill'))[1]
      .nativeElement.click();
    const inputEl = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    inputEl.value = 'no-matching-feature';
    inputEl.dispatchEvent(new Event('input'));
    fixture.detectChanges();

    fixture.debugElement
      .query(By.css('.empty-clear-button'))
      .nativeElement.click();
    fixture.detectChanges();

    expect(inputEl.value).toBe('');
    expect(fixture.debugElement.query(By.css('.active-filters'))).toBeNull();
    expect(fixture.debugElement.queryAll(By.css('.feature-row')).length).toBe(
      4,
    );
  });

  // Collapses a group and hides its rows when clicking the group header toggle button.
  it('should collapse a group when clicking its toggle button', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    fixture.debugElement
      .queryAll(By.css('.group-toggle'))[0]
      .nativeElement.click();
    fixture.detectChanges();

    expect(fixture.debugElement.queryAll(By.css('.feature-row')).length).toBe(
      1,
    );
    expect(
      fixture.debugElement.queryAll(By.css('.group-chevron.collapsed')).length,
    ).toBe(1);
  });

  // Re-expands a collapsed group when clicking its header toggle button a second time.
  it('should expand a collapsed group when clicking its toggle button again', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const toggleButton = fixture.debugElement.queryAll(
      By.css('.group-toggle'),
    )[0].nativeElement as HTMLButtonElement;
    toggleButton.click();
    fixture.detectChanges();

    toggleButton.click();
    fixture.detectChanges();

    expect(fixture.debugElement.queryAll(By.css('.feature-row')).length).toBe(
      4,
    );
    expect(
      fixture.debugElement.queryAll(By.css('.group-chevron.collapsed')).length,
    ).toBe(0);
  });

  // Removes the nested mat-checkbox input from the tab order because the focusable row handles keyboard toggling.
  it('should set tabIndex to -1 on the internal mat-checkbox input', () => {
    fixture.componentRef.setInput('features', mockSmallFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    const checkboxInput = fixture.debugElement.query(
      By.css('mat-checkbox input[type="checkbox"]'),
    ).nativeElement as HTMLInputElement;

    expect(checkboxInput.tabIndex).toBe(-1);
  });

  // Emits toggled state and prevents default scrolling when pressing Space directly on a feature row.
  it('should toggle the feature and prevent default on row Space keydown', () => {
    fixture.componentRef.setInput('features', mockSmallFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const emitted: FeatureSelectionMap[] = [];
    fixture.componentInstance.updateFeatureStates.subscribe((states) => {
      emitted.push(states);
    });
    const rowEl = fixture.debugElement.queryAll(By.css('.feature-row'))[1]
      .nativeElement as HTMLElement;
    const keyEvent = new KeyboardEvent('keydown', {
      key: ' ',
      bubbles: true,
      cancelable: true,
    });

    rowEl.dispatchEvent(keyEvent);

    expect(keyEvent.defaultPrevented).toBeTrue();
    expect(emitted).toEqual([{ 'feature-event': true }]);
  });

  // Ignores row Enter keydown when the event originates from a nested span inside an interactive chip button.
  it('should ignore row keydown originating inside a nested chip button element', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const emitted: FeatureSelectionMap[] = [];
    fixture.componentInstance.updateFeatureStates.subscribe((states) => {
      emitted.push(states);
    });
    const chipTextEl = fixture.debugElement.query(
      By.css('button.feature-chip .chip-text'),
    ).nativeElement as HTMLElement;
    const keyEvent = new KeyboardEvent('keydown', {
      key: 'Enter',
      bubbles: true,
      cancelable: true,
    });

    chipTextEl.dispatchEvent(keyEvent);

    expect(keyEvent.defaultPrevented).toBeFalse();
    expect(emitted).toEqual([]);
  });

  // Ignores row Space keydown when the event originates from a mat-checkbox host element.
  it('should ignore row keydown originating from mat-checkbox', () => {
    fixture.componentRef.setInput('features', mockSmallFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const emitted: FeatureSelectionMap[] = [];
    fixture.componentInstance.updateFeatureStates.subscribe((states) => {
      emitted.push(states);
    });
    const checkboxEl = fixture.debugElement.query(By.css('mat-checkbox'))
      .nativeElement as HTMLElement;
    const keyEvent = new KeyboardEvent('keydown', {
      key: ' ',
      bubbles: true,
      cancelable: true,
    });

    checkboxEl.dispatchEvent(keyEvent);

    expect(keyEvent.defaultPrevented).toBeFalse();
    expect(emitted).toEqual([]);
  });

  // Focuses the search input and prevents default when pressing slash outside editable elements.
  it('should focus the search input on document slash shortcut', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const inputEl = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    const keyEvent = new KeyboardEvent('keydown', {
      key: '/',
      bubbles: true,
      cancelable: true,
    });

    document.body.dispatchEvent(keyEvent);

    expect(keyEvent.defaultPrevented).toBeTrue();
    expect(document.activeElement).toBe(inputEl);
  });

  // Does not intercept the slash shortcut when the event target is inside an input element.
  it('should ignore the slash shortcut inside an input element', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const inputEl = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    const keyEvent = new KeyboardEvent('keydown', {
      key: '/',
      bubbles: true,
      cancelable: true,
    });

    inputEl.dispatchEvent(keyEvent);

    expect(keyEvent.defaultPrevented).toBeFalse();
  });

  // Does not intercept the slash shortcut when the event target is contentEditable.
  it('should ignore the slash shortcut inside a contentEditable element', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const editableEl = document.createElement('div');
    editableEl.contentEditable = 'true';
    document.body.appendChild(editableEl);
    const keyEvent = new KeyboardEvent('keydown', {
      key: '/',
      bubbles: true,
      cancelable: true,
    });

    editableEl.dispatchEvent(keyEvent);
    editableEl.remove();

    expect(keyEvent.defaultPrevented).toBeFalse();
  });

  // Does not prevent default on the slash shortcut when the toolbar is hidden for a small target.
  it('should ignore the slash shortcut when the toolbar is hidden', () => {
    fixture.componentRef.setInput('features', mockSmallFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const keyEvent = new KeyboardEvent('keydown', {
      key: '/',
      bubbles: true,
      cancelable: true,
    });

    document.body.dispatchEvent(keyEvent);

    expect(keyEvent.defaultPrevented).toBeFalse();
  });

  // Does not prevent default on the slash shortcut when 4 features have no groupable axis and the toolbar is hidden.
  it('should ignore the slash shortcut when 4 features have no groupable axis', () => {
    const singleValueFeatures: readonly InspectionFeature[] = [
      'feat-1',
      'feat-2',
      'feat-3',
      'feat-4',
    ].map((id) => ({
      ...mockSmallFeatures[0],
      id,
      label: `Feature ${id}`,
    }));
    fixture.componentRef.setInput('features', singleValueFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const keyEvent = new KeyboardEvent('keydown', {
      key: '/',
      bubbles: true,
      cancelable: true,
    });

    document.body.dispatchEvent(keyEvent);

    expect(keyEvent.defaultPrevented).toBeFalse();
  });

  // Closes the selected popover and prevents default when pressing Escape while the popover is open.
  it('should close the selected popover on Escape keydown', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    fixture.debugElement
      .query(By.css('.selected-summary-button'))
      .nativeElement.click();
    fixture.detectChanges();
    const keyEvent = new KeyboardEvent('keydown', {
      key: 'Escape',
      bubbles: true,
      cancelable: true,
    });

    document.dispatchEvent(keyEvent);
    fixture.detectChanges();

    expect(keyEvent.defaultPrevented).toBeTrue();
    expect(document.querySelector('.selected-popover')).toBeNull();
  });

  // Clears the search query when pressing Escape while the focused search input is non-empty.
  it('should clear the focused non-empty search input on Escape keydown', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const inputEl = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    inputEl.value = 'audit';
    inputEl.dispatchEvent(new Event('input'));
    inputEl.focus();
    fixture.detectChanges();
    const keyEvent = new KeyboardEvent('keydown', {
      key: 'Escape',
      bubbles: true,
      cancelable: true,
    });

    document.dispatchEvent(keyEvent);
    fixture.detectChanges();

    expect(keyEvent.defaultPrevented).toBeTrue();
    expect(inputEl.value).toBe('');
  });

  // Preserves the non-empty search query and does not prevent default on Escape when the search input is not focused.
  it('should keep the search query on Escape when the search input is not focused', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const inputEl = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    inputEl.value = 'audit';
    inputEl.dispatchEvent(new Event('input'));
    inputEl.blur();
    fixture.detectChanges();
    const keyEvent = new KeyboardEvent('keydown', {
      key: 'Escape',
      bubbles: true,
      cancelable: true,
    });

    document.dispatchEvent(keyEvent);
    fixture.detectChanges();

    expect(keyEvent.defaultPrevented).toBeFalse();
    expect(inputEl.value).toBe('audit');
  });

  // Applies hex color styling to colored chips, facet dots, and group header icons while leaving neutral values unstyled.
  it('should apply hex color styles to chips, facet dots, and group header icons only when color is set', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    // Default active axis is "product" (neutral values with icons and no color).
    expect(fixture.debugElement.queryAll(By.css('.facet-dot')).length).toBe(0);
    const neutralHeaderIcons = fixture.debugElement.queryAll(
      By.css('.group-header-icon'),
    );
    expect(neutralHeaderIcons.length).toBe(2);
    expect(neutralHeaderIcons[0].nativeElement.style.color).toBe('');

    // Switch to "cost" axis (colored values with icons).
    const segmentButtons = fixture.debugElement.queryAll(
      By.css('.segment-button'),
    );
    const costButton = segmentButtons.find((btn) =>
      btn.nativeElement.textContent.includes('By cost'),
    );
    expect(costButton).toBeTruthy();
    costButton!.nativeElement.click();
    fixture.detectChanges();

    const dots = fixture.debugElement.queryAll(By.css('.facet-dot'));
    expect(dots.length).toBe(3);
    expect(dots[0].nativeElement.style.backgroundColor).toBe(
      'rgb(67, 160, 71)',
    );
    const coloredHeaderIcons = fixture.debugElement.queryAll(
      By.css('.group-header-icon'),
    );
    expect(coloredHeaderIcons.length).toBe(3);
    expect(coloredHeaderIcons[0].nativeElement.style.color).toBe(
      'rgb(67, 160, 71)',
    );

    const coloredChips = fixture.debugElement.queryAll(
      By.css('.feature-chip.chip-colored'),
    );
    expect(coloredChips.length).toBeGreaterThan(0);
    expect(
      coloredChips[0].nativeElement.style.getPropertyValue('--chip-color'),
    ).toBe('#43a047');
  });
});
