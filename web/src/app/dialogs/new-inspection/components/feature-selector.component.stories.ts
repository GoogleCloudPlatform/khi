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
import {
  FeatureAxis,
  FeatureChipTone,
  InspectionFeature,
} from 'src/app/common/schema/api-types';
import { FeatureSelectorComponent } from 'src/app/dialogs/new-inspection/components/feature-selector.component';

const baseAxes: readonly FeatureAxis[] = [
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
        description: 'Audit trail, events, node daemons & containers',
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
        description: 'cloudaudit.googleapis.com activity',
        tone: FeatureChipTone.Outlined,
        icon: 'description',
        showDot: false,
      },
      {
        value: 'Cloud Logging',
        description: 'Runtime and node log streams',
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
        description: 'Low volume & fast',
        tone: FeatureChipTone.Positive,
        icon: 'signal_cellular_alt_1_bar',
        showDot: true,
      },
      {
        value: 'Medium',
        description: 'Moderate volume or API latency',
        tone: FeatureChipTone.Caution,
        icon: 'signal_cellular_alt_2_bar',
        showDot: true,
      },
      {
        value: 'Heavy',
        description: 'Can be very large',
        tone: FeatureChipTone.Danger,
        icon: 'signal_cellular_alt',
        showDot: true,
      },
    ],
  },
];

const accentAxis: FeatureAxis = {
  key: 'channel',
  label: 'By channel',
  order: 400,
  defaultValue: 'Standard',
  showChipForDefault: false,
  showHeaderIcon: false,
  values: [
    {
      value: 'Standard',
      description: 'Generally available features',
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
};

const mockFeatures: readonly InspectionFeature[] = [
  {
    id: 'k8s-audit',
    label: 'Kubernetes Audit Logs',
    description:
      'Gather Kubernetes audit logs to visualize resource modifications and API call histories on associated timelines.',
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
        tooltip: 'Moderate volume; essential for most investigations.',
        defaulted: false,
      },
    ],
    notes: [],
  },
  {
    id: 'k8s-events',
    label: 'Kubernetes Event Logs',
    description:
      'Gather Kubernetes event logs to visualize cluster events on associated resource timelines.',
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
    ],
    notes: [],
  },
  {
    id: 'k8s-node',
    label: 'Kubernetes Node Logs',
    description:
      'Gather logs from Kubernetes node components to troubleshoot node-level issues.',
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
        tooltip: 'Very large log volume on clusters with many nodes.',
        defaulted: false,
      },
    ],
    notes: [],
  },
  {
    id: 'cai-snapshots',
    label: 'Cloud Asset Inventory Resource Snapshots',
    description:
      'Query Cloud Asset Inventory for pre-existing resource snapshots before the inspection start time.',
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
        tooltip: 'Can be slow on very large clusters.',
        defaulted: false,
      },
    ],
    notes: [
      {
        icon: 'schedule',
        label: 'Slow on large clusters',
        tooltip: 'Asset history queries can take longer with many resources.',
      },
    ],
  },
];

const mockAccentFeatures: readonly InspectionFeature[] = mockFeatures.map(
  (feature) => ({
    ...feature,
    labels: [
      ...feature.labels,
      feature.id === 'k8s-node'
        ? {
            axisKey: 'channel',
            value: 'Preview',
            displayLabel: '',
            tooltip: 'Optional preview feature.',
            defaulted: false,
          }
        : {
            axisKey: 'channel',
            value: 'Standard',
            displayLabel: '',
            tooltip: '',
            defaulted: true,
          },
    ],
  }),
);

const meta: Meta<FeatureSelectorComponent> = {
  title: 'Dialogs/NewInspection/FeatureSelector',
  component: FeatureSelectorComponent,
  tags: ['autodocs'],
  render: (args) => ({
    props: args,
    template: `<div style="height: 540px;"><khi-new-inspection-feature-selector [features]="features" [axes]="axes" [inspectionTypeId]="inspectionTypeId" /></div>`,
  }),
};

export default meta;
type Story = StoryObj<FeatureSelectorComponent>;

export const Default: Story = {
  args: {
    features: mockFeatures,
    axes: baseAxes,
    inspectionTypeId: 'gcp-gke',
  },
};

export const WithAccentAxis: Story = {
  args: {
    features: mockAccentFeatures,
    axes: [...baseAxes, accentAxis],
    inspectionTypeId: 'gcp-gke',
  },
};

export const SmallTarget: Story = {
  args: {
    features: mockFeatures.slice(0, 2),
    axes: baseAxes,
    inspectionTypeId: 'oss-kubernetes-from-files',
  },
};

export const NoneSelected: Story = {
  args: {
    features: mockFeatures.map((feature) => ({ ...feature, enabled: false })),
    axes: baseAxes,
    inspectionTypeId: 'gcp-gke',
  },
};
