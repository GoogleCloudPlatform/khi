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

import { Component, input, model, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { TimelineRenderLayoutComponent } from 'src/app/pages/timeline-render/components/timeline-render-layout.component';
import { buildTimelineSceneViewModel } from 'src/app/pages/timeline-render/timeline-render-scene-builder';
import {
  TimelineLegendColumnLayout,
  TimelineSceneLegendViewModel,
} from 'src/app/pages/timeline-render/types/timeline-render-legend.viewmodel';
import { IdBitset } from 'src/app/store/domain/filter/id-bitset';
import { StyleStoreLike } from 'src/app/store/domain/style-store';
import { Timeline } from 'src/app/store/domain/timeline';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import {
  generateDefaultChartStyle,
  generateDefaultRulerStyle,
} from 'src/app/timeline/components/style-model';
import { TimelineFrameComponent } from 'src/app/timeline/components/timeline-frame.component';

@Component({
  selector: 'khi-timeline-frame',
  standalone: true,
  template: '<div class="stub-frame"></div>',
  providers: [
    {
      provide: TimelineFrameComponent,
      useExisting: StubTimelineFrameComponent,
    },
  ],
})
class StubTimelineFrameComponent {
  readonly inspectionDataUniqueID = input<unknown>();
  readonly styleStore = input<unknown>();
  readonly chartStyle = input<unknown>();
  readonly rulerStyle = input<unknown>();
  readonly timelines = input<readonly ReadonlyDomainElement<Timeline>[]>([]);
  readonly collapsedTimelineIds = input<unknown>();
  readonly timezoneShiftHours = input<unknown>();
  readonly minQueryLogTimeNs = input<unknown>();
  readonly maxQueryLogTimeNs = input<unknown>();
  readonly initialScaleApplied = input<unknown>();
  readonly allLogs = input<unknown>();
  readonly filteredLogIds = input<unknown>();
  readonly indexPaneSize = input<number>(300);
  readonly horizontalOverdrawInPx = input<number>(300);
  readonly showLegend = input<unknown>();
  readonly showResizerHandle = input<unknown>();
  readonly staticExport = input<boolean>(false);
  readonly readyToRender = signal(true);
  readonly pixelsPerNs = model<number>(1e-8);
  readonly viewportLeftTimeNs = model<bigint>(0n);
  public readonly syncViewportAndInvalidate = jasmine.createSpy(
    'syncViewportAndInvalidate',
  );
}

describe('TimelineRenderLayoutComponent', () => {
  let fixture: ComponentFixture<TimelineRenderLayoutComponent>;
  let component: TimelineRenderLayoutComponent;

  const mockStyleStore: StyleStoreLike = {
    severities: [],
    timelineTypes: [],
    getTimelineType: () => {
      throw new Error('unused');
    },
  } as unknown as StyleStoreLike;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [TimelineRenderLayoutComponent],
    })
      .overrideComponent(TimelineRenderLayoutComponent, {
        remove: { imports: [TimelineFrameComponent] },
        add: { imports: [StubTimelineFrameComponent] },
      })
      .compileComponents();

    fixture = TestBed.createComponent(TimelineRenderLayoutComponent);
    component = fixture.componentInstance;

    const emptyScene = buildTimelineSceneViewModel({
      indexPaneWidthPx: 300,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 1, heightPx: 50 }],
      overlay: null,
    });

    fixture.componentRef.setInput('inspectionDataUniqueID', 'uid-1');
    fixture.componentRef.setInput('styleStore', mockStyleStore);
    fixture.componentRef.setInput('chartStyle', generateDefaultChartStyle());
    fixture.componentRef.setInput(
      'rulerStyle',
      generateDefaultRulerStyle(mockStyleStore),
    );
    fixture.componentRef.setInput('timelines', []);
    fixture.componentRef.setInput('collapsedTimelineIds', new Set<number>());
    fixture.componentRef.setInput('timezoneShiftHours', 0);
    fixture.componentRef.setInput('pixelsPerNs', 1e-8);
    fixture.componentRef.setInput('viewportLeftTimeNs', 1_000_000_000_000n);
    fixture.componentRef.setInput('minQueryLogTimeNs', 1_000_000_000_000n);
    fixture.componentRef.setInput('maxQueryLogTimeNs', 2_000_000_000_000n);
    fixture.componentRef.setInput('allLogs', []);
    fixture.componentRef.setInput('filteredLogIds', IdBitset.createEmpty());
    fixture.componentRef.setInput('scene', emptyScene);
  });

  it('hides interactive toolbar in headless mode and shows it in interactive mode', () => {
    fixture.detectChanges();
    expect(
      fixture.debugElement.query(By.css('.interactive-toolbar')),
    ).toBeNull();

    fixture.componentRef.setInput('interactiveMode', true);
    fixture.componentRef.setInput('sceneId', 'scn_abc123');
    fixture.componentRef.setInput('inspectionId', 'insp-1');
    fixture.detectChanges();

    expect(
      fixture.debugElement.query(By.css('.interactive-toolbar')),
    ).not.toBeNull();

    let opened = false;
    component.openFullSession.subscribe(() => {
      opened = true;
    });
    fixture.debugElement
      .query(By.css('button.open-khi-btn'))
      .triggerEventHandler('click');
    expect(opened).toBeTrue();
  });

  // Omits the left-gutter grid track and spacer element when the scene has zero leftGutterWidthPx.
  it('omits the left-gutter spacer when leftGutterWidthPx is 0', () => {
    fixture.detectChanges();

    const frameBox = fixture.debugElement.query(By.css('.timeline-frame-box'))
      .nativeElement as HTMLElement;
    expect(frameBox.classList.contains('with-left-gutter')).toBeFalse();
    expect(
      fixture.debugElement.query(By.css('.left-gutter-spacer')),
    ).toBeNull();
  });

  // Forwards staticExport and indexPaneSize to the timeline frame and binds the left-gutter grid track when row highlights are active.
  it('forwards staticExport and indexPaneSize and enables the left-gutter spacer when rowHighlights are present', () => {
    const annotatedScene = buildTimelineSceneViewModel({
      indexPaneWidthPx: 340,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 10, heightPx: 40 }],
      overlay: {
        rowHighlights: [
          {
            id: 'rh-1',
            roleLabel: 'TRIGGER · Deploy',
            timelineIds: [10],
            paletteId: 'default',
          },
        ],
      },
    });
    fixture.componentRef.setInput('scene', annotatedScene);

    fixture.detectChanges();

    const frameBox = fixture.debugElement.query(By.css('.timeline-frame-box'))
      .nativeElement as HTMLElement;
    const stubFrame = fixture.debugElement.query(
      By.directive(StubTimelineFrameComponent),
    ).componentInstance as StubTimelineFrameComponent;
    expect(stubFrame.staticExport()).toBeTrue();
    expect(stubFrame.indexPaneSize()).toBe(340);
    expect(frameBox.classList.contains('with-left-gutter')).toBeTrue();
    expect(frameBox.style.getPropertyValue('--left-gutter-width')).toBe(
      `${annotatedScene.leftGutterWidthPx}px`,
    );
    expect(
      fixture.debugElement.query(By.css('.left-gutter-spacer')),
    ).not.toBeNull();
  });

  // Disables staticExport on the timeline frame when interactiveMode is enabled.
  it('sets staticExport to false on the timeline frame when interactiveMode is true', () => {
    fixture.componentRef.setInput('interactiveMode', true);

    fixture.detectChanges();

    const stubFrame = fixture.debugElement.query(
      By.directive(StubTimelineFrameComponent),
    ).componentInstance as StubTimelineFrameComponent;
    expect(stubFrame.staticExport()).toBeFalse();
  });

  // Verifies legend-host is omitted when legendPaneWidthPx is 0 and mounts with non-zero height once an active legend scene is provided.
  it('omits legend-host when legendPaneWidthPx is 0 and renders right-side legend column when active', () => {
    const activeLegend: TimelineSceneLegendViewModel = {
      columnLayout: TimelineLegendColumnLayout.SINGLE_COLUMN,
      paneWidthPx: 280,
      estimatedHeightPx: 140,
      hasEvents: false,
      severities: [],
      filterMatchKey: null,
      cards: [
        {
          typeId: 1,
          typeLabel: 'Pod',
          icon: 'deployed_code',
          chipBackgroundColorCss: 'rgba(30, 30, 30, 1)',
          chipForegroundColorCss: 'rgba(255, 255, 255, 1)',
          hasLightChipBackground: false,
          rowCount: 1,
          rowCountLabel: '1 row',
          revisions: [],
          events: [
            {
              key: 'audit',
              label: 'k8s_audit',
              colorCss: 'rgba(25, 118, 210, 1)',
            },
          ],
        },
      ],
      leftColumnCards: [
        {
          typeId: 1,
          typeLabel: 'Pod',
          icon: 'deployed_code',
          chipBackgroundColorCss: 'rgba(30, 30, 30, 1)',
          chipForegroundColorCss: 'rgba(255, 255, 255, 1)',
          hasLightChipBackground: false,
          rowCount: 1,
          rowCountLabel: '1 row',
          revisions: [],
          events: [
            {
              key: 'audit',
              label: 'k8s_audit',
              colorCss: 'rgba(25, 118, 210, 1)',
            },
          ],
        },
      ],
      rightColumnCards: [],
    };
    const sceneWithLegend = buildTimelineSceneViewModel({
      indexPaneWidthPx: 300,
      viewportLeftTimeMs: 1_000_000,
      pixelsPerMs: 0.01,
      rows: [{ id: 1, heightPx: 50 }],
      overlay: null,
      legend: activeLegend,
    });

    fixture.detectChanges();
    const initialLegendHost = fixture.debugElement.query(
      By.css('.legend-host'),
    );
    const initialLegendHeightPx = component.measureLegendHeightPx();
    fixture.componentRef.setInput('scene', sceneWithLegend);
    fixture.detectChanges();

    expect(initialLegendHost).toBeNull();
    expect(initialLegendHeightPx).toBe(0);
    expect(
      fixture.debugElement.query(By.css('.composite-canvas.with-legend')),
    ).not.toBeNull();
    expect(fixture.debugElement.query(By.css('.legend-host'))).not.toBeNull();
    expect(component.measureLegendHeightPx()).toBeGreaterThan(0);
  });
});
