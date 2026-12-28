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
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
} from '@angular/core';
import { MatIconModule } from '@angular/material/icon';
import {
  TimelineLegendColumnLayout,
  TimelineSceneLegendViewModel,
  TimelineTypeLegendCardViewModel,
} from 'src/app/pages/timeline-render/types/timeline-render-legend.viewmodel';
import { KHIIconRegistrationModule } from 'src/app/shared/module/icon-registration.module';
import { RevisionStateStyle } from 'src/app/store/domain/style';

let nextLegendPatternInstanceId = 0;

/**
 * Positioned column descriptor used by the legend template to render 1-column or 2-column masonry tracks.
 */
interface LegendColumnTrack {
  /** CSS grid area name ('col-left' or 'col-right'). */
  readonly area: string;
  /** Ordered TimelineType legend cards assigned to this column. */
  readonly cards: readonly TimelineTypeLegendCardViewModel[];
}

/**
 * Dumb component rendering the right-side timeline legend header and compact TimelineType masonry cards.
 */
@Component({
  selector: 'khi-timeline-scene-legend',
  templateUrl: './timeline-scene-legend.component.html',
  styleUrls: ['./timeline-scene-legend.component.scss'],
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatIconModule, KHIIconRegistrationModule],
})
export class TimelineSceneLegendComponent {
  /**
   * Unique SVG pattern identifier scoped to this component instance to prevent defs collisions across multiple legends.
   */
  protected readonly crosshatchPatternId = `khi-legend-filter-crosshatch-${++nextLegendPatternInstanceId}`;

  /**
   * SVG url() fill reference pointing to this component instance's crosshatch pattern.
   */
  protected readonly crosshatchPatternUrl = `url(#${this.crosshatchPatternId})`;

  /**
   * Exports RevisionStateStyle enum to the template.
   */
  protected readonly RevisionStateStyle = RevisionStateStyle;

  /**
   * Exports TimelineLegendColumnLayout enum to the template.
   */
  protected readonly TimelineLegendColumnLayout = TimelineLegendColumnLayout;

  /**
   * Precomputed right-side legend ViewModel containing observed severities and TimelineType cards.
   */
  readonly legend = input.required<TimelineSceneLegendViewModel>();

  /**
   * Primary accent color used for the upper half of the header anatomy sample diamond.
   */
  protected readonly anatomyUpperColorCss = computed<string>(() => {
    return this.legend().severities[0]?.backgroundColorCss ?? '';
  });

  /**
   * Ordered masonry column tracks rendered inside the legend body grid.
   */
  protected readonly columns = computed<readonly LegendColumnTrack[]>(() => {
    const vm = this.legend();
    if (vm.columnLayout === TimelineLegendColumnLayout.SINGLE_COLUMN) {
      return [{ area: 'col-left', cards: vm.leftColumnCards }];
    }
    return [
      { area: 'col-left', cards: vm.leftColumnCards },
      { area: 'col-right', cards: vm.rightColumnCards },
    ];
  });
}
