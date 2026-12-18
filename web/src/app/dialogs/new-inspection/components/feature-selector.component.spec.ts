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
  FeatureChipTone,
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
    showHeaderIcon: false,
    values: [
      {
        value: 'Kubernetes',
        description: 'Core Kubernetes telemetry',
        tone: FeatureChipTone.Neutral,
        icon: 'deployed_code',
        showDot: false,
      },
      {
        value: 'Cloud Asset Inventory',
        description: 'Initial resource snapshot history',
        tone: FeatureChipTone.Neutral,
        icon: 'layers',
        showDot: false,
      },
    ],
  },
  {
    key: 'source',
    label: 'By source',
    order: 200,
    defaultValue: '',
    showChipForDefault: true,
    showHeaderIcon: false,
    values: [
      {
        value: 'Cloud Audit Logs',
        description: 'Admin and Kubernetes API activity',
        tone: FeatureChipTone.Outlined,
        icon: 'description',
        showDot: false,
      },
      {
        value: 'Cloud Logging',
        description: 'Runtime log streams',
        tone: FeatureChipTone.Outlined,
        icon: 'terminal',
        showDot: false,
      },
      {
        value: 'Cloud Asset Inventory',
        description: 'Resource snapshot history API',
        tone: FeatureChipTone.Outlined,
        icon: 'layers',
        showDot: false,
      },
    ],
  },
  {
    key: 'cost',
    label: 'By cost',
    order: 300,
    defaultValue: '',
    showChipForDefault: true,
    showHeaderIcon: true,
    values: [
      {
        value: 'Light',
        description: 'Low volume',
        tone: FeatureChipTone.Positive,
        icon: 'signal_cellular_alt_1_bar',
        showDot: true,
      },
      {
        value: 'Medium',
        description: 'Moderate volume',
        tone: FeatureChipTone.Caution,
        icon: 'signal_cellular_alt_2_bar',
        showDot: true,
      },
      {
        value: 'Heavy',
        description: 'Very large volume',
        tone: FeatureChipTone.Danger,
        icon: 'signal_cellular_alt',
        showDot: true,
      },
    ],
  },
  {
    key: 'channel',
    label: 'By channel',
    order: 400,
    defaultValue: 'Standard',
    showChipForDefault: false,
    showHeaderIcon: false,
    values: [
      {
        value: 'Standard',
        description: 'Default release channel',
        tone: FeatureChipTone.Neutral,
        icon: '',
        showDot: false,
      },
      {
        value: 'Preview',
        description: 'Optional preview features',
        tone: FeatureChipTone.Accent,
        icon: 'science',
        showDot: true,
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
      mockSmallFeatures.map((f) => ({ ...f, enabled: false })),
    );
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    const errorMsg = fixture.debugElement.query(
      By.css('.errmsg-no-selected-feature'),
    );
    const nextButton = fixture.debugElement.query(By.css('.next-button'));

    expect(errorMsg).toBeTruthy();
    expect(errorMsg.nativeElement.textContent).toContain(
      'Select at least one feature',
    );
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

  // Hides the toolbar and shows the explanatory small-target banner when three or fewer features exist.
  it('should hide toolbar and show info banner for small targets with 3 or fewer features', () => {
    fixture.componentRef.setInput('features', [mockSmallFeatures[0]]);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();

    expect(fixture.debugElement.query(By.css('.features-toolbar'))).toBeNull();
    const banner = fixture.debugElement.query(By.css('.small-target-banner'));
    expect(banner.nativeElement.textContent).toContain(
      'Grouping and filters are hidden because this target has only 1 feature.',
    );
    expect(
      fixture.debugElement.queryAll(By.css('button.feature-chip')).length,
    ).toBe(0);
  });

  // Groups rows by the active axis, switches grouping axis, updates cross-axis facet counts, and renders the active filter strip.
  it('should group rows, switch grouping axis, and apply cross-axis facet filters', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.componentRef.setInput('inspectionTypeId', 'gcp-gke');
    fixture.detectChanges();

    const groupTitles = () =>
      fixture.debugElement
        .queryAll(By.css('.group-title'))
        .map((el) => el.nativeElement.textContent.trim());
    expect(groupTitles()).toEqual(['Kubernetes', 'Cloud Asset Inventory']);

    // Filter by product = Kubernetes using the facet pill.
    const productPills = fixture.debugElement.queryAll(By.css('.facet-pill'));
    productPills[1].nativeElement.click();
    fixture.detectChanges();

    expect(fixture.debugElement.queryAll(By.css('.feature-row')).length).toBe(
      3,
    );
    expect(
      fixture.debugElement.query(By.css('.filter-summary')).nativeElement
        .textContent,
    ).toContain('Showing 3 of 4');

    // Switch grouping to By cost and verify facet counts reflect the product filter.
    const segments = fixture.debugElement.queryAll(By.css('.segment-button'));
    segments[2].nativeElement.click();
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

    // Filter by cost = Heavy to verify both filters appear in the active filter strip.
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

  // Filters rows with plain-text search and key:value tokens including hidden defaulted labels.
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
    expect(rows.length).toBe(1);
    expect(rows[0].nativeElement.textContent).toContain('Kubernetes Node Logs');
  });

  // Deduplicates matching display labels into one chip and filters the active groupBy axis (then clears on second click) without toggling the row.
  it('should deduplicate identical chips and click target the active groupBy axis without toggling row', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.detectChanges();
    const emitted: FeatureSelectionMap[] = [];
    fixture.componentInstance.updateFeatureStates.subscribe((states) => {
      emitted.push(states);
    });

    // Switch groupBy to By source so the merged Cloud Asset Inventory chip targets source.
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
    expect(caiChips.length).toBe(1);

    caiChips[0].nativeElement.click();
    fixture.detectChanges();

    expect(emitted).toEqual([]);
    expect(
      fixture.debugElement.query(By.css('.active-filter-pill')).nativeElement
        .textContent,
    ).toContain('source: Cloud Asset Inventory');

    // Switch back to By product; clicking the same merged chip clears the active source filter first.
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
    expect(actionButtons[0].nativeElement.textContent.trim()).toBe(
      'Select group',
    );
    expect(actionButtons[1].nativeElement.textContent.trim()).toBe(
      'Deselect group',
    );

    actionButtons[0].nativeElement.click();
    actionButtons[1].nativeElement.click();

    expect(emitted).toEqual([
      { 'k8s-audit': true, 'k8s-events': true, 'k8s-node': true },
      { 'cai-snapshots': false },
    ]);
  });

  // Opens the selected-features popover and handles Reset to defaults disabled state, remove button, and Clear all.
  it('should open selected popover and support remove, Reset to defaults, and Clear all', () => {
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

    const popover = document.querySelector('.selected-popover') as HTMLElement;
    expect(popover).toBeTruthy();
    expect(popover.textContent).toContain('Selected (4)');

    const removeButtons = popover.querySelectorAll('.popover-remove-button');
    (removeButtons[0] as HTMLButtonElement).click();
    const resetButton = popover.querySelector(
      '.popover-reset-button',
    ) as HTMLButtonElement;
    expect(resetButton.disabled).toBeFalse();
    resetButton.click();
    const clearButton = popover.querySelector(
      '.popover-clear-button',
    ) as HTMLButtonElement;
    clearButton.click();
    fixture.detectChanges();

    expect(emitted).toEqual([
      { 'k8s-audit': false },
      {
        'k8s-audit': true,
        'k8s-events': true,
        'k8s-node': false,
        'cai-snapshots': true,
      },
      {
        'k8s-audit': false,
        'k8s-events': false,
        'k8s-node': false,
        'cai-snapshots': false,
      },
    ]);
  });

  // Resets search, axis filters, grouping selection, and collapsed groups when inspectionTypeId changes.
  it('should reset local state when inspectionTypeId changes', () => {
    fixture.componentRef.setInput('features', mockLargeFeatures);
    fixture.componentRef.setInput('axes', mockAxes);
    fixture.componentRef.setInput('inspectionTypeId', 'gcp-gke');
    fixture.detectChanges();

    const inputEl = fixture.debugElement.query(By.css('.search-input'))
      .nativeElement as HTMLInputElement;
    inputEl.value = 'audit';
    inputEl.dispatchEvent(new Event('input'));
    fixture.debugElement
      .queryAll(By.css('.segment-button'))[2]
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
  });
});
