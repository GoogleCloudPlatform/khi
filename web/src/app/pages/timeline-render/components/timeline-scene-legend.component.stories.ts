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

import { Meta, StoryObj } from '@storybook/angular';
import { TimelineSceneLegendComponent } from 'src/app/pages/timeline-render/components/timeline-scene-legend.component';
import {
  TimelineLegendColumnLayout,
  TimelineSceneLegendViewModel,
  TimelineTypeLegendCardViewModel,
} from 'src/app/pages/timeline-render/types/timeline-render-legend.viewmodel';
import { RevisionStateStyle } from 'src/app/store/domain/style';

const meta: Meta<TimelineSceneLegendComponent> = {
  title: 'TimelineRender/TimelineSceneLegend',
  component: TimelineSceneLegendComponent,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<TimelineSceneLegendComponent>;

const resourceCard: TimelineTypeLegendCardViewModel = {
  typeId: 1,
  typeLabel: 'resource',
  icon: 'description',
  chipBackgroundColorCss: 'color(display-p3 0.8 0.8 0.8 / 1)',
  chipForegroundColorCss: 'color(display-p3 0 0 0 / 1)',
  hasLightChipBackground: true,
  rowCount: 4,
  rowCountLabel: '4 rows',
  revisions: [
    {
      key: 'Resource exists|blue|0',
      label: 'Resource exists',
      icon: 'deployed_code',
      style: RevisionStateStyle.NORMAL,
      baseColorCss: 'color(display-p3 0 0 1 / 1)',
      fillColorCss: 'color(display-p3 0 0 1 / 0.4)',
      stripeAltFillColorCss: 'color(display-p3 0 0 1 / 0.2)',
      iconColorCss: 'color(display-p3 0 0 0.6 / 1)',
    },
    {
      key: 'Resource exists, but creation log not found|blue|2',
      label: 'Resource exists, but creation log not found',
      icon: 'deployed_code',
      style: RevisionStateStyle.PARTIAL_INFO,
      baseColorCss: 'color(display-p3 0 0 1 / 1)',
      fillColorCss: 'color(display-p3 0 0 1 / 0.4)',
      stripeAltFillColorCss: 'color(display-p3 0 0 1 / 0.2)',
      iconColorCss: 'color(display-p3 0 0 0.6 / 1)',
    },
    {
      key: 'Resource is deleted|red|1',
      label: 'Resource is deleted',
      icon: 'delete_forever',
      style: RevisionStateStyle.DELETED,
      baseColorCss: 'color(display-p3 0.8 0 0 / 1)',
      fillColorCss: 'color(display-p3 0.8 0 0 / 0.4)',
      stripeAltFillColorCss: 'color(display-p3 0.8 0 0 / 0.2)',
      iconColorCss: 'color(display-p3 0.48 0 0 / 1)',
    },
  ],
  events: [
    {
      key: 'k8s audit',
      label: 'k8s audit',
      colorCss: 'color(display-p3 0 0 0 / 1)',
    },
    {
      key: 'k8s event',
      label: 'k8s event',
      colorCss: 'color(display-p3 0 0.6 0.2 / 1)',
    },
  ],
};

const containerCard: TimelineTypeLegendCardViewModel = {
  typeId: 2,
  typeLabel: 'container',
  icon: 'activity_zone',
  chipBackgroundColorCss: 'color(display-p3 0.996 0.608 0.671 / 1)',
  chipForegroundColorCss: 'color(display-p3 0 0 0 / 1)',
  hasLightChipBackground: false,
  rowCount: 3,
  rowCountLabel: '3 rows',
  revisions: [
    {
      key: 'Container is waiting|blue|1',
      label: 'Container is waiting',
      icon: 'deployed_code_history',
      style: RevisionStateStyle.DELETED,
      baseColorCss: 'color(display-p3 0.267 0.267 1 / 1)',
      fillColorCss: 'color(display-p3 0.267 0.267 1 / 0.4)',
      stripeAltFillColorCss: 'color(display-p3 0.267 0.267 1 / 0.2)',
      iconColorCss: 'color(display-p3 0.16 0.16 0.6 / 1)',
    },
    {
      key: 'Container is ready|green|0',
      label: 'Container is ready',
      icon: 'heart_check',
      style: RevisionStateStyle.NORMAL,
      baseColorCss: 'color(display-p3 0 0.467 0 / 1)',
      fillColorCss: 'color(display-p3 0 0.467 0 / 0.4)',
      stripeAltFillColorCss: 'color(display-p3 0 0.467 0 / 0.2)',
      iconColorCss: 'color(display-p3 0 0.28 0 / 1)',
    },
  ],
  events: [
    {
      key: 'container',
      label: 'container',
      colorCss: 'color(display-p3 0.996 0.608 0.671 / 1)',
    },
  ],
};

const conditionCard: TimelineTypeLegendCardViewModel = {
  typeId: 3,
  typeLabel: 'condition',
  icon: 'conditions',
  chipBackgroundColorCss: 'color(display-p3 0.298 0.161 0.91 / 1)',
  chipForegroundColorCss: 'color(display-p3 1 1 1 / 1)',
  hasLightChipBackground: false,
  rowCount: 2,
  rowCountLabel: '2 rows',
  revisions: [
    {
      key: 'Condition is True|green|0',
      label: 'Condition is True',
      icon: 'lightbulb',
      style: RevisionStateStyle.NORMAL,
      baseColorCss: 'color(display-p3 0 0.267 0 / 1)',
      fillColorCss: 'color(display-p3 0 0.267 0 / 0.4)',
      stripeAltFillColorCss: 'color(display-p3 0 0.267 0 / 0.2)',
      iconColorCss: 'color(display-p3 0 0.16 0 / 1)',
    },
    {
      key: 'Condition is False|orange|0',
      label: 'Condition is False',
      icon: 'light_off',
      style: RevisionStateStyle.NORMAL,
      baseColorCss: 'color(display-p3 0.933 0.267 0 / 1)',
      fillColorCss: 'color(display-p3 0.933 0.267 0 / 0.4)',
      stripeAltFillColorCss: 'color(display-p3 0.933 0.267 0 / 0.2)',
      iconColorCss: 'color(display-p3 0.56 0.16 0 / 1)',
    },
  ],
  events: [],
};

const twoColumnLegend: TimelineSceneLegendViewModel = {
  columnLayout: TimelineLegendColumnLayout.TWO_COLUMN,
  paneWidthPx: 464,
  estimatedHeightPx: 280,
  hasEvents: true,
  severities: [
    {
      id: 2,
      label: 'INFO',
      backgroundColorCss: 'color(display-p3 0 0 1 / 1)',
      foregroundColorCss: 'color(display-p3 1 1 1 / 1)',
      hasLightBackground: false,
      order: 1,
    },
    {
      id: 3,
      label: 'WARNING',
      backgroundColorCss: 'color(display-p3 1 0.667 0.267 / 1)',
      foregroundColorCss: 'color(display-p3 1 1 1 / 1)',
      hasLightBackground: false,
      order: 2,
    },
    {
      id: 4,
      label: 'ERROR',
      backgroundColorCss: 'color(display-p3 1 0.224 0.208 / 1)',
      foregroundColorCss: 'color(display-p3 1 1 1 / 1)',
      hasLightBackground: false,
      order: 3,
    },
  ],
  filterMatchKey: null,
  cards: [resourceCard, containerCard, conditionCard],
  leftColumnCards: [resourceCard],
  rightColumnCards: [containerCard, conditionCard],
};

export const TwoColumnMasonry: Story = {
  args: {
    legend: twoColumnLegend,
  },
};

export const WithActiveLogFilter: Story = {
  args: {
    legend: {
      ...twoColumnLegend,
      estimatedHeightPx: 360,
      filterMatchKey: {
        queryText: 'severity >= WARNING',
        hasEvents: true,
      },
    },
  },
};

export const SingleColumnCompact: Story = {
  args: {
    legend: {
      columnLayout: TimelineLegendColumnLayout.SINGLE_COLUMN,
      paneWidthPx: 280,
      estimatedHeightPx: 210,
      hasEvents: false,
      severities: [],
      filterMatchKey: null,
      cards: [conditionCard],
      leftColumnCards: [conditionCard],
      rightColumnCards: [],
    },
  },
};
