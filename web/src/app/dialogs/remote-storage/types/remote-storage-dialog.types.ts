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

import { RemoteStorageEntryViewModel } from 'src/app/services/api/remote-storage-client.service';

/**
 * Distinguishes opening an archive from remote storage from saving a local archive to remote storage.
 */
export enum RemoteStorageDialogMode {
  Open = 'open',
  Save = 'save',
}

/**
 * Input configuration passed when opening RemoteStorageSmartComponent via MatDialog.
 */
export interface RemoteStorageDialogData {
  /** Dialog interaction mode (Open or Save). */
  readonly mode: RemoteStorageDialogMode;
  /** Local inspection identifier to upload when mode is Save. */
  readonly inspectionId?: string;
  /** Default filename pre-populated in the filename input when mode is Save. */
  readonly defaultFileName?: string;
}

/**
 * Result emitted when the dialog completes an import operation in Open mode.
 */
interface RemoteStorageOpenDialogResult {
  /** Discriminant identifying an Open-mode dialog result. */
  readonly mode: RemoteStorageDialogMode.Open;
  /** Local inspection identifier registered after importing the archive. */
  readonly inspectionId: string;
  /** Display name assigned to the imported inspection. */
  readonly inspectionName: string;
}

/**
 * Result emitted when the dialog completes an upload operation in Save mode.
 */
interface RemoteStorageSaveDialogResult {
  /** Discriminant identifying a Save-mode dialog result. */
  readonly mode: RemoteStorageDialogMode.Save;
  /** Metadata of the saved remote entry, or null when omitted by the backend. */
  readonly savedEntry: RemoteStorageEntryViewModel | null;
  /** Whether the save replaced an existing remote file. */
  readonly overwritten: boolean;
}

/**
 * Outcome returned when RemoteStorageSmartComponent closes after a successful transfer.
 */
export type RemoteStorageDialogResult =
  RemoteStorageOpenDialogResult | RemoteStorageSaveDialogResult;

/**
 * View model for a single backend-specific request parameter input field.
 */
export interface RemoteStorageParameterFieldViewModel {
  /** Machine-readable parameter key. */
  readonly key: string;
  /** Human-readable field label. */
  readonly label: string;
  /** Helper text describing how this parameter affects remote storage calls. */
  readonly description: string;
  /** Input placeholder text. */
  readonly placeholder: string;
  /** Whether a non-empty value is required before querying or transferring. */
  readonly required: boolean;
  /** Current text value entered for this parameter. */
  readonly value: string;
  /** Inline validation error message, or null when valid. */
  readonly errorMessage: string | null;
}

/**
 * Payload emitted when the user edits a backend-specific parameter input field.
 */
export interface RemoteStorageParameterChangeEvent {
  /** Parameter key being updated. */
  readonly key: string;
  /** Updated parameter text value. */
  readonly value: string;
}

/**
 * Lifecycle phase of an active remote import or save transfer inside the dialog.
 */
export enum RemoteStorageTransferPhase {
  Idle = 'idle',
  Running = 'running',
}

/**
 * View model describing inline transfer progress displayed inside the dialog.
 */
export interface RemoteStorageTransferStateViewModel {
  /** Whether a transfer is currently running. */
  readonly phase: RemoteStorageTransferPhase;
  /** Completion percentage from 0 to 100. */
  readonly progressPercentage: number;
  /** Number of bytes transferred so far. */
  readonly bytesTransferred: number;
  /** Total transfer size in bytes, or zero when unknown. */
  readonly totalBytes: number;
  /** Human-readable stage description. */
  readonly message: string;
}

/**
 * View model describing an inline filename conflict resolution prompt during Save mode.
 */
export interface RemoteStorageConflictPromptViewModel {
  /** Conflicting target filename. */
  readonly fileName: string;
  /** Server-provided explanation of the conflict. */
  readonly message: string;
  /** Whether the backend supports overwriting the conflicting file. */
  readonly supportsOverwrite: boolean;
}
