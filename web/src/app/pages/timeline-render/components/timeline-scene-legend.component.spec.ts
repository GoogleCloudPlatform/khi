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
import { TimelineSceneLegendComponent } from 'src/app/pages/timeline-render/components/timeline-scene-legend.component';
import { RevisionStateStyle } from 'src/app/store/domain/style';
import {
  EMPTY_TIMELINE_SCENE_LEGEND,
  TimelineLegendColumnLayout,
  TimelineSceneLegendViewModel,
  TimelineTypeLegendCardViewModel,
} from 'src/app/pages/timeline-render/types/timeline-render-legend.viewmodel';
import {
  LEGEND_SINGLE_COL_WIDTH_PX,
  LEGEND_TWO_COL_WIDTH_PX,
} from 'src/app/pages/timeline-render/types/timeline-render-sizing';

const podCard: TimelineTypeLegendCardViewModel = {
  typeId: 1,
  typeLabel: 'Pod',
  icon: 'deployed_code',
  chipBackgroundColorCss: 'rgba(245, 245, 247, 1)',
  chipForegroundColorCss: 'rgba(25, 25, 25, 1)',
  hasLightChipBackground: true,
  rowCount: 1,
  rowCountLabel: '1 row',
  revisions: [
    {
      key: 'ready',
      label: 'Resource may be ready',
      icon: 'check',
      style: RevisionStateStyle.NORMAL,
      baseColorCss: 'rgba(46, 125, 50, 1)',
      fillColorCss: 'rgba(46, 125, 50, 0.4)',
      stripeAltFillColorCss: 'rgba(46, 125, 50, 0.2)',
      iconColorCss: 'rgba(28, 75, 30, 1)',
    },
    {
      key: 'deleted',
      label: 'Resource is deleted',
      icon: 'delete',
      style: RevisionStateStyle.DELETED,
      baseColorCss: 'rgba(198, 40, 40, 1)',
      fillColorCss: 'rgba(198, 40, 40, 0.4)',
      stripeAltFillColorCss: 'rgba(198, 40, 40, 0.2)',
      iconColorCss: 'rgba(119, 24, 24, 1)',
    },
    {
      key: 'inferred',
      label: 'Exist (inferred)',
      icon: '',
      style: RevisionStateStyle.PARTIAL_INFO,
      baseColorCss: 'rgba(249, 168, 37, 1)',
      fillColorCss: 'rgba(249, 168, 37, 0.4)',
      stripeAltFillColorCss: 'rgba(249, 168, 37, 0.2)',
      iconColorCss: 'rgba(149, 101, 22, 1)',
    },
  ],
  events: [
    {
      key: 'audit',
      label: 'k8s_audit',
      colorCss: 'rgba(25, 118, 210, 1)',
    },
  ],
};

const containerCard: TimelineTypeLegendCardViewModel = {
  typeId: 2,
  typeLabel: 'container',
  icon: 'view_in_ar',
  chipBackgroundColorCss: 'rgba(21, 101, 192, 1)',
  chipForegroundColorCss: 'rgba(255, 255, 255, 1)',
  hasLightChipBackground: false,
  rowCount: 3,
  rowCountLabel: '3 rows',
  revisions: [],
  events: [
    {
      key: 'container-log',
      label: 'k8s_container',
      colorCss: 'rgba(56, 142, 60, 1)',
    },
  ],
};

describe('TimelineSceneLegendComponent', () => {
  let fixture: ComponentFixture<TimelineSceneLegendComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [TimelineSceneLegendComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(TimelineSceneLegendComponent);
  });

  it('renders nothing when legend columnLayout is HIDDEN', () => {
    fixture.componentRef.setInput('legend', EMPTY_TIMELINE_SCENE_LEGEND);
    fixture.detectChanges();

    expect(fixture.debugElement.query(By.css('.scene-legend-root'))).toBeNull();
  });

  // Renders a single-column revision-only legend with normal, deleted, partial-info swatches, and a light type chip.
  it('renders single-column revision-only legend with normal, deleted, and partial-info swatches', () => {
    const singleColVm: TimelineSceneLegendViewModel = {
      columnLayout: TimelineLegendColumnLayout.SINGLE_COLUMN,
      paneWidthPx: LEGEND_SINGLE_COL_WIDTH_PX,
      estimatedHeightPx: 180,
      hasEvents: false,
      severities: [],
      filterMatchKey: null,
      cards: [{ ...podCard, events: [] }],
      leftColumnCards: [{ ...podCard, events: [] }],
      rightColumnCards: [],
    };

    fixture.componentRef.setInput('legend', singleColVm);
    fixture.detectChanges();

    expect(
      fixture.debugElement.query(By.css('.legend-cards-body.cols-1')),
    ).not.toBeNull();
    expect(
      fixture.debugElement.query(By.css('.header-subtitle')).nativeElement
        .textContent,
    ).toContain('Observed resource revision states');
    expect(
      fixture.debugElement.query(By.css('.revision-swatch.style-normal')),
    ).not.toBeNull();
    expect(
      fixture.debugElement.query(By.css('.revision-swatch.style-deleted')),
    ).not.toBeNull();
    expect(
      fixture.debugElement.query(By.css('.revision-swatch.style-partial-info')),
    ).not.toBeNull();
    expect(
      fixture.debugElement.query(By.css('.type-chip.light-chip')),
    ).not.toBeNull();
  });

  // Renders a two-column masonry legend with the severity header band and aligned lower-half diamond swatches.
  it('renders two-column masonry layout with severity header band and event lower-diamond swatches', () => {
    const twoColVm: TimelineSceneLegendViewModel = {
      columnLayout: TimelineLegendColumnLayout.TWO_COLUMN,
      paneWidthPx: LEGEND_TWO_COL_WIDTH_PX,
      estimatedHeightPx: 220,
      hasEvents: true,
      severities: [
        {
          id: 1,
          label: 'INFO',
          backgroundColorCss: 'rgba(240, 244, 248, 1)',
          foregroundColorCss: 'rgba(20, 30, 40, 1)',
          hasLightBackground: true,
          order: 10,
        },
        {
          id: 2,
          label: 'ERROR',
          backgroundColorCss: 'rgba(211, 47, 47, 1)',
          foregroundColorCss: 'rgba(255, 255, 255, 1)',
          hasLightBackground: false,
          order: 30,
        },
      ],
      filterMatchKey: null,
      cards: [podCard, containerCard],
      leftColumnCards: [podCard],
      rightColumnCards: [containerCard],
    };

    fixture.componentRef.setInput('legend', twoColVm);
    fixture.detectChanges();

    expect(
      fixture.debugElement.query(By.css('.legend-cards-body.cols-2')),
    ).not.toBeNull();
    expect(fixture.debugElement.queryAll(By.css('.legend-column')).length).toBe(
      2,
    );
    expect(
      fixture.debugElement
        .queryAll(By.css('.severity-pill'))
        .map((el) => (el.nativeElement as HTMLElement).textContent?.trim()),
    ).toEqual(['INFO', 'ERROR']);
    expect(fixture.debugElement.queryAll(By.css('.event-diamond')).length).toBe(
      2,
    );

    // Lower halves of anatomy, severity, and event diamonds include the top-right split vertex (12.4,6.4) so no triangular gap appears.
    const wantLowerPoints = '1.6,6.4 12.4,6.4 13,7 7,13 1,7';
    expect(
      fixture.debugElement
        .query(By.css('.anatomy-lower-half'))
        .nativeElement.getAttribute('points'),
    ).toBe(wantLowerPoints);
    expect(
      fixture.debugElement
        .query(By.css('.severity-diamond .diamond-neutral-half'))
        .nativeElement.getAttribute('points'),
    ).toBe(wantLowerPoints);
    expect(
      fixture.debugElement
        .query(By.css('.event-lower-half'))
        .nativeElement.getAttribute('points'),
    ).toBe(wantLowerPoints);
  });

  // Leaves the anatomy upper-half CSS variable empty when hasEvents is true without any observed severity entries.
  it('omits anatomy upper accent color when hasEvents is true and severities is empty', () => {
    const emptySeveritiesVm: TimelineSceneLegendViewModel = {
      columnLayout: TimelineLegendColumnLayout.SINGLE_COLUMN,
      paneWidthPx: LEGEND_SINGLE_COL_WIDTH_PX,
      estimatedHeightPx: 140,
      hasEvents: true,
      severities: [],
      filterMatchKey: null,
      cards: [podCard],
      leftColumnCards: [podCard],
      rightColumnCards: [],
    };

    fixture.componentRef.setInput('legend', emptySeveritiesVm);
    fixture.detectChanges();

    const flowEl = fixture.debugElement.query(By.css('.severity-flow'))
      .nativeElement as HTMLElement;
    expect(flowEl.style.getPropertyValue('--anatomy-upper')).toBe('');
    expect(fixture.debugElement.query(By.css('.filter-match-key'))).toBeNull();
  });

  // Renders the filter match key with both revision and event diamond crosshatch samples when a log filter is active.
  it('renders filter match key with matched and crosshatched filtered-out samples when filterMatchKey is set', () => {
    const filteredVm: TimelineSceneLegendViewModel = {
      columnLayout: TimelineLegendColumnLayout.TWO_COLUMN,
      paneWidthPx: LEGEND_TWO_COL_WIDTH_PX,
      estimatedHeightPx: 280,
      hasEvents: true,
      severities: [],
      filterMatchKey: {
        queryText: 'severity >= WARNING',
        hasEvents: true,
      },
      cards: [podCard, containerCard],
      leftColumnCards: [podCard],
      rightColumnCards: [containerCard],
    };

    fixture.componentRef.setInput('legend', filteredVm);
    fixture.detectChanges();

    expect(
      fixture.debugElement.query(By.css('.legend-cards-body.has-filter-key')),
    ).not.toBeNull();
    expect(
      fixture.debugElement.query(By.css('.filter-key-query')).nativeElement
        .textContent,
    ).toContain('severity >= WARNING');
    expect(
      fixture.debugElement.query(By.css('.filter-key-scope')).nativeElement
        .textContent,
    ).toContain('Rev + Events');
    expect(
      fixture.debugElement.queryAll(By.css('.filter-rev-swatch')).length,
    ).toBe(2);
    expect(
      fixture.debugElement.queryAll(By.css('.filter-event-diamond')).length,
    ).toBe(2);
  });

  // Omits event diamond samples inside the filter match key when only revisions are observed in the scene.
  it('shows revision-only scope inside filter match key when filterMatchKey.hasEvents is false', () => {
    const revOnlyFilteredVm: TimelineSceneLegendViewModel = {
      columnLayout: TimelineLegendColumnLayout.SINGLE_COLUMN,
      paneWidthPx: LEGEND_SINGLE_COL_WIDTH_PX,
      estimatedHeightPx: 220,
      hasEvents: false,
      severities: [],
      filterMatchKey: {
        queryText: 'body("OOMKilled")',
        hasEvents: false,
      },
      cards: [{ ...podCard, events: [] }],
      leftColumnCards: [{ ...podCard, events: [] }],
      rightColumnCards: [],
    };

    fixture.componentRef.setInput('legend', revOnlyFilteredVm);
    fixture.detectChanges();

    expect(
      fixture.debugElement.query(By.css('.filter-key-scope')).nativeElement
        .textContent,
    ).toContain('Revisions');
    expect(
      fixture.debugElement.queryAll(By.css('.filter-event-diamond')).length,
    ).toBe(0);
  });
});
