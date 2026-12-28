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

import { Observable } from 'rxjs';
import {
  GetInspectionFeatureResponse,
  GetInspectionTypesResponse,
  InspectionDryRunRequest,
  InspectionDryRunResponse,
  InspectionMetadataOfRunResult,
  InspectionPatchRequest,
  InspectionRunRequest,
} from '../../common/schema/api-types';
import { InspectionClient } from './backend-api.service';
import { InjectionToken } from '@angular/core';

/**
 * Reports download progress in bytes.
 * @param allBytes Total bytes expected for the download.
 * @param doneBytes Downloaded bytes completed so far.
 */
export type DownloadProgressReporter = (
  allBytes: number,
  doneBytes: number,
) => void;

export const BACKEND_API = new InjectionToken<BackendAPI>('BACKEND_API');

export interface BackendAPI {
  /**
   * Lists supported inspection types via Connect-RPC `InspectionService.GetInspectionTypes`.
   */
  getInspectionTypes(): Observable<GetInspectionTypesResponse>;

  /**
   * Creates an inspection via Connect-RPC `InspectionService.CreateInspection` and returns an `InspectionClient` bound to its ID.
   *
   * @param inspectionTypeId The inspection type ID listed by `getInspectionTypes()`.
   */
  createInspection(inspectionTypeId: string): Observable<InspectionClient>;

  /**
   * Updates mutable inspection fields via Connect-RPC `InspectionService.UpdateInspection`.
   *
   * @param inspectionID Inspection ID to update.
   * @param request Updated inspection fields.
   */
  patchInspection(
    inspectionID: string,
    request: InspectionPatchRequest,
  ): Observable<void>;

  /**
   * Lists selectable features for an inspection via Connect-RPC `InspectionService.GetInspectionFeatures`.
   *
   * @param inspectionID Inspection ID whose feature catalog is requested.
   */
  getFeatureList(
    inspectionID: string,
  ): Observable<GetInspectionFeatureResponse>;

  /**
   * Updates enabled features for an inspection via Connect-RPC `InspectionService.UpdateInspectionFeatures`.
   *
   * @param inspectionID Inspection ID whose features are updated.
   * @param featureStatusMap Map of feature IDs to their enabled state.
   */
  setEnabledFeatures(
    inspectionID: string,
    featureStatusMap: { [key: string]: boolean },
  ): Observable<void>;

  /**
   * Retrieves inspection metadata via Connect-RPC `InspectionService.GetInspectionMetadata`.
   *
   * @param inspectionID Inspection ID whose metadata is requested.
   */
  getInspectionMetadata(
    inspectionID: string,
  ): Observable<InspectionMetadataOfRunResult>;

  /**
   * Starts running an inspection task via Connect-RPC `InspectionService.RunInspection`.
   *
   * @param inspectionID Inspection ID to run.
   * @param request Parameter values for the inspection run.
   */
  runInspection(
    inspectionID: string,
    request: InspectionRunRequest,
  ): Observable<void>;

  /**
   * Runs a dry-run validation of an inspection via Connect-RPC `InspectionService.DryRunInspection`.
   *
   * @param inspectionID Inspection ID to dry-run.
   * @param request Parameter values for the dry run.
   */
  dryRunInspection(
    inspectionID: string,
    request: InspectionDryRunRequest,
  ): Observable<InspectionDryRunResponse>;

  /**
   * Downloads inspection archive data in parallel chunks via Connect-RPC `InspectionService.GetInspectionMetadata` and `InspectionService.GetInspectionDataChunk`.
   *
   * @param inspectionID Inspection ID whose archive data is downloaded.
   * @param reporter Callback reporting download progress in bytes.
   */
  getInspectionData(
    inspectionID: string,
    reporter: DownloadProgressReporter,
  ): Observable<{ fileName: string; content: Blob }>;

  /**
   * Cancels a running inspection via Connect-RPC `InspectionService.CancelInspection`.
   *
   * @param inspectionID Inspection ID to cancel.
   */
  cancelInspection(inspectionID: string): Observable<void>;
}
