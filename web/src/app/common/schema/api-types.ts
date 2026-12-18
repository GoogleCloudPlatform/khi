/**
 * Copyright 2024 Google LLC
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

/**
 * api-types.ts
 * Defines the API schemas used between KHI backend and frontend
 */

import { ParameterFormField } from './form-types';
import {
  InspectionMetadataErrorSet,
  InspectionMetadataHeader,
  InspectionMetadataLog,
  InspectionMetadataProgress,
  InspectionMetadataQuery,
  InspectionMetadataJobModeCommand,
} from './metadata-types';

/**
 * Representing a type of inspection. This usually represents a cluster type(e.g GKE, Cloud Composer ...etc).
 */
export interface InspectionType {
  /**
   * Unique ID of this inspection type.
   */
  id: string;

  /**
   * Name of this inspection type. (e.g. Google Kubernetes Engine ...etc) .
   */
  name: string;

  /**
   * Description of this inspection type.
   */
  description: string;

  /**
   * Address pointing icon image.
   */
  icon: string;
}

/**
 * The response schema of GET /api/v3/inspection/types .
 */
export interface GetInspectionTypesResponse {
  /**
   * List of types supporting on this environment.
   */
  types: InspectionType[];
}

/**
 * Semantic visual tone for a feature label chip or group header accent.
 */
export enum FeatureChipTone {
  Neutral = 'neutral',
  Outlined = 'outlined',
  Positive = 'positive',
  Caution = 'caution',
  Danger = 'danger',
  Accent = 'accent',
}

/**
 * Describes a single registered value within a feature classification axis.
 */
export interface FeatureAxisValue {
  /**
   * Canonical label value identifier.
   */
  readonly value: string;

  /**
   * Short explanation shown in group headers and fallback chip tooltips.
   */
  readonly description: string;

  /**
   * Semantic visual tone used when rendering chips for this value.
   */
  readonly tone: FeatureChipTone;

  /**
   * Material Symbols Outlined icon name, or empty when no icon is rendered.
   */
  readonly icon: string;

  /**
   * Whether to render a leading tone dot inside facet pills for this value.
   */
  readonly showDot: boolean;
}

/**
 * Defines a classification dimension shared across inspection features.
 */
export interface FeatureAxis {
  /**
   * Unique machine-readable axis identifier.
   */
  readonly key: string;

  /**
   * Human-readable switcher label for the axis.
   */
  readonly label: string;

  /**
   * Ascending display order among axes.
   */
  readonly order: number;

  /**
   * Implicit value assigned when a feature omits an explicit label, or empty when required.
   */
  readonly defaultValue: string;

  /**
   * Whether chips are shown for labels synthesized from defaultValue.
   */
  readonly showChipForDefault: boolean;

  /**
   * Whether group headers display the value icon alongside the heading.
   */
  readonly showHeaderIcon: boolean;

  /**
   * Pre-sorted active axis values present among the returned features.
   */
  readonly values: readonly FeatureAxisValue[];
}

/**
 * Attaches a resolved axis value to an inspection feature.
 */
interface FeatureLabel {
  /**
   * Key of the FeatureAxis this label belongs to.
   */
  readonly axisKey: string;

  /**
   * Canonical value within the referenced axis.
   */
  readonly value: string;

  /**
   * Optional alternate text rendered inside the chip instead of value.
   */
  readonly displayLabel: string;

  /**
   * Optional feature-specific tooltip overriding the axis value description.
   */
  readonly tooltip: string;

  /**
   * Whether this label was synthesized from the axis defaultValue.
   */
  readonly defaulted: boolean;
}

/**
 * Attaches a supplementary advisory badge to an inspection feature.
 */
interface FeatureNote {
  /**
   * Material Symbols Outlined icon name displayed in the note chip.
   */
  readonly icon: string;

  /**
   * Short advisory text rendered inside the note chip.
   */
  readonly label: string;

  /**
   * Detailed tooltip text explaining the advisory note.
   */
  readonly tooltip: string;
}

/**
 * Representing  a feature of inspection. This usually represents a log type(e.g. Kubernetes Audit Log, Kubernetes Event log ...etc).
 */
export interface InspectionFeature {
  /**
   * Unique ID of this inspection feature.
   */
  id: string;

  /**
   * Label of this inspection feature. Label must be a short descriptive name for the feature.
   */
  label: string;

  /**
   * Description of this inspection feature.
   */
  description: string;

  /**
   * Whether if this feature is turned on or not.
   */
  enabled: boolean;

  /**
   * Whether this feature is enabled by default for the inspection type.
   */
  readonly defaultEnabled: boolean;

  /**
   * Resolved classification labels ordered by axis order.
   */
  readonly labels: readonly FeatureLabel[];

  /**
   * Supplementary non-filterable advisory notes attached to the feature.
   */
  readonly notes: readonly FeatureNote[];
}

/**
 * Request schema of PATCH /api/v3/inspection/<inspection-id> .
 */
export interface InspectionPatchRequest {
  name: string;
}

/**
 * Response schema of GET /api/v3/inspection/<inspection-id>/features .
 */
export interface GetInspectionFeatureResponse {
  /**
   * List of features for the inspection.
   */
  features: InspectionFeature[];

  /**
   * Active classification axes populated for the returned features, sorted by order.
   */
  readonly axes: readonly FeatureAxis[];
}

/**
 * Response schema of POST /api/v3/inspection/<inspection-id>/dryrun .
 */
export type InspectionDryRunResponse = {
  /**
   * Metadata of the dryrun result.
   * Metadata in KHI inspection context is that the data generated along with executing the inspection task graph.
   * It usually contains the validation error or the other field but not containing the main inspection main data.
   */
  metadata: InspectionMetadataInDryrun;
};

/**
 * Representing a set of parameters given to the inspection task graph.
 */
type InspectionArgument = { [key: string]: unknown };

/**
 * Request schema of POST /api/v3/inspection/<inspection-id>/dryrun .
 */
export type InspectionDryRunRequest = InspectionArgument;

/**
 * Request schema of POST /api/v3/inspection/<inspection-id>/run .
 */
export type InspectionRunRequest = InspectionArgument;

/**
 * Set of metadata generated for a inspection.
 */
export type InspectionMetadataInDryrun = {
  /**
   * List of form fields to be filled to run this inspection.
   */
  form: ParameterFormField[];

  /**
   * List of queries to be run with this inspection.
   */
  query: InspectionMetadataQuery[];

  /**
   * The copy-pasteable CLI command to run this inspection in job mode.
   */
  jobCommand?: InspectionMetadataJobModeCommand;
};

/**
 * Set of metadata generated for tasks in the inspection.
 */
export type InspectionMetadataInInspectionList = {
  /**
   * Current progress of this inspection.
   */
  progress: InspectionMetadataProgress;
  /**
   * Summary of this inspection like name, data size ...etc.
   */
  header: InspectionMetadataHeader;
  /**
   * Set of error logs for this inspection.
   */
  error: InspectionMetadataErrorSet;
};

/**
 * Set of metadata generated for tasks completed.
 */
export type InspectionMetadataOfRunResult = {
  /**
   * Summary of this inspection task like name, data size ...etc.
   */
  header: InspectionMetadataHeader;
  /**
   * List of queries having run with this inspection.
   */
  query: InspectionMetadataQuery[];
  /**
   * The logs generated from the inspection itself.
   */
  log: InspectionMetadataLog[];

  /**
   * Set of error logs for this inspection.
   */
  error: InspectionMetadataErrorSet;

  /**
   * CLI command representation for headless job execution.
   */
  readonly jobCommand?: InspectionMetadataJobModeCommand;
};

/**
 * Response schema of /api/v3/inspection .
 */
export type GetInspectionResponse = {
  /**
   * Map of inspections keyed by inspection ID.
   */
  inspections: {
    [inspectionId: string]: InspectionMetadataInInspectionList;
  };
  /**
   * Statistics about the server resource usage.
   */
  serverStat: {
    currentMemoryUsage: number;
    totalMemory: number;
  };
};
