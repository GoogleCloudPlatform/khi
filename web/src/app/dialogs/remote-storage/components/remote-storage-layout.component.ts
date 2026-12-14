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

import { Component, computed, input, model, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatDialogModule } from '@angular/material/dialog';
import { MatIconModule } from '@angular/material/icon';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { MatProgressSpinnerModule } from '@angular/material/progress-spinner';
import { MatTooltipModule } from '@angular/material/tooltip';
import {
  RemoteStorageConflictPromptViewModel,
  RemoteStorageDialogMode,
  RemoteStorageParameterChangeEvent,
  RemoteStorageParameterFieldViewModel,
  RemoteStorageTransferPhase,
  RemoteStorageTransferStateViewModel,
} from 'src/app/dialogs/remote-storage/types/remote-storage-dialog.types';
import {
  formatRemoteFileSize,
  formatRemoteModifiedTime,
} from 'src/app/dialogs/remote-storage/utils/remote-storage-dialog.utils';
import {
  RemoteSaveConflictPolicy,
  RemoteStorageEntryKind,
} from 'src/app/generated/api/v1/remote_storage_pb';
import {
  RemoteStorageBreadcrumbViewModel,
  RemoteStorageEntryViewModel,
} from 'src/app/services/api/remote-storage-client.service';
import { KHIIconRegistrationModule } from 'src/app/shared/module/icon-registration.module';
import { ProviderActionIconComponent } from 'src/app/shared/components/provider-action-icon/provider-action-icon.component';

const IDLE_TRANSFER_STATE: RemoteStorageTransferStateViewModel = {
  phase: RemoteStorageTransferPhase.Idle,
  progressPercentage: 0,
  bytesTransferred: 0,
  totalBytes: 0,
  message: '',
};

/**
 * Presentation layout component for browsing, importing, and saving .khi archives in remote storage.
 */
@Component({
  selector: 'khi-remote-storage-layout',
  templateUrl: './remote-storage-layout.component.html',
  styleUrl: './remote-storage-layout.component.scss',
  imports: [
    FormsModule,
    MatButtonModule,
    MatDialogModule,
    MatIconModule,
    MatProgressBarModule,
    MatProgressSpinnerModule,
    MatTooltipModule,
    KHIIconRegistrationModule,
    ProviderActionIconComponent,
  ],
})
export class RemoteStorageLayoutComponent {
  protected readonly RemoteStorageDialogMode = RemoteStorageDialogMode;
  protected readonly RemoteStorageEntryKind = RemoteStorageEntryKind;
  protected readonly RemoteSaveConflictPolicy = RemoteSaveConflictPolicy;
  protected readonly RemoteStorageTransferPhase = RemoteStorageTransferPhase;

  /** Whether the dialog opens an existing archive or saves a local archive. */
  public readonly mode = input.required<RemoteStorageDialogMode>();

  /** Human-readable display name of the active remote storage backend. */
  public readonly displayName = input.required<string>();

  /** Optional sanitized icon URL representing the active remote storage backend. */
  public readonly providerIcon = input<string>('');

  /** Whether the backend organizes entries into hierarchical folders. */
  public readonly supportsFolders = input<boolean>(true);

  /** Dynamic backend-specific parameter input fields; hidden when empty. */
  public readonly parameterFields = input<
    readonly RemoteStorageParameterFieldViewModel[]
  >([]);

  /** Ordered breadcrumbs bounded at the configured root folder. */
  public readonly breadcrumbs = input<
    readonly RemoteStorageBreadcrumbViewModel[]
  >([]);

  /** Display name of the currently listed folder. */
  public readonly currentFolderName = input<string>('');

  /** Sanitized external HTTP/HTTPS link to the current folder, or empty string when unavailable. */
  public readonly currentFolderWebUrl = input<string>('');

  /** Folders and .khi inspection files visible in the current listing. */
  public readonly entries = input<readonly RemoteStorageEntryViewModel[]>([]);

  /** Identifier of the currently selected entry, or null when nothing is selected. */
  public readonly selectedEntryId = input<string | null>(null);

  /** Whether the folder listing is currently being fetched. */
  public readonly isLoadingList = input<boolean>(false);

  /** Whether the in-flight list request is appending another page rather than replacing the current folder view. */
  public readonly isAppendingList = input<boolean>(false);

  /** Whether additional paginated entries can be fetched for the current folder. */
  public readonly hasMoreEntries = input<boolean>(false);

  /** Inline transfer progress state for active import or save operations. */
  public readonly transferState =
    input<RemoteStorageTransferStateViewModel>(IDLE_TRANSFER_STATE);

  /** Inline conflict resolution state when saving collides with an existing file. */
  public readonly conflictPrompt =
    input<RemoteStorageConflictPromptViewModel | null>(null);

  /** Out-of-scope recovery message prompting the user to return to root. */
  public readonly outOfScopeMessage = input<string | null>(null);

  /** General error message displayed in the dialog error banner. */
  public readonly errorMessage = input<string | null>(null);

  /** Whether the primary Open/Save action button should be disabled. */
  public readonly isPrimaryActionDisabled = input<boolean>(false);

  /** Search query text bound to the search input box. */
  public readonly searchQuery = model<string>('');

  /** Target filename bound to the Save mode filename input box. */
  public readonly fileName = model<string>('');

  /** Emitted when the user updates any dynamic backend parameter field. */
  public readonly parameterChange = output<RemoteStorageParameterChangeEvent>();

  /** Emitted when the user applies updated parameter values or refreshes the listing. */
  public readonly applyParameters = output<void>();

  /** Emitted when the user clicks a breadcrumb segment to navigate to a folder. */
  public readonly navigateToFolder = output<string>();

  /** Emitted when the user requests returning to the configured root folder after an out-of-scope error. */
  public readonly returnToRoot = output<void>();

  /** Emitted when the user submits or clears the search query. */
  public readonly searchSubmit = output<void>();

  /** Emitted when the user selects an entry row. */
  public readonly selectEntry = output<RemoteStorageEntryViewModel>();

  /** Emitted when the user double-clicks or presses Enter on an entry row. */
  public readonly entryDoubleClick = output<RemoteStorageEntryViewModel>();

  /** Emitted when the user requests loading the next page of entries. */
  public readonly loadMore = output<void>();

  /** Emitted when the user chooses Overwrite or Save with new name on a conflict prompt. */
  public readonly resolveConflict = output<RemoteSaveConflictPolicy>();

  /** Emitted when the user dismisses an inline conflict prompt. */
  public readonly dismissConflict = output<void>();

  /** Emitted when the user cancels an active import or save transfer. */
  public readonly cancelTransfer = output<void>();

  /** Emitted when the user clicks the primary Open or Save button. */
  public readonly confirmPrimaryAction = output<void>();

  /** Emitted when the user clicks Close. */
  public readonly closeDialog = output<void>();

  /** Dynamic dialog title incorporating the configured backend display name. */
  protected readonly dialogTitle = computed(() => {
    const labelName = this.displayName() || 'Remote Storage';
    return this.mode() === RemoteStorageDialogMode.Open
      ? `Open from ${labelName}`
      : `Save to ${labelName}`;
  });

  /** Label for the primary confirmation button. */
  protected readonly primaryActionLabel = computed(() =>
    this.mode() === RemoteStorageDialogMode.Open ? 'Open' : 'Save',
  );

  /** Whether a transfer is currently running. */
  protected readonly isTransferring = computed(
    () => this.transferState().phase === RemoteStorageTransferPhase.Running,
  );

  /** Whether navigation and search controls should be disabled while loading or transferring. */
  protected readonly isNavigationDisabled = computed(
    () => this.isTransferring() || this.isLoadingList(),
  );

  /** Whether a dimmed loading overlay should cover existing rows during folder or search refresh. */
  protected readonly showRefreshingOverlay = computed(
    () =>
      this.isLoadingList() &&
      !this.isAppendingList() &&
      this.entries().length > 0,
  );

  /** Progress bar mode switching to determinate once percentage or byte totals are reported. */
  protected readonly transferProgressMode = computed<
    'determinate' | 'indeterminate'
  >(() => {
    const state = this.transferState();
    return state.progressPercentage > 0 || state.totalBytes > 0
      ? 'determinate'
      : 'indeterminate';
  });

  /** Formatted byte transfer summary displayed alongside the progress bar. */
  protected readonly transferByteSummary = computed(() => {
    const state = this.transferState();
    if (state.totalBytes <= 0) {
      return '';
    }
    const transferred = formatRemoteFileSize(state.bytesTransferred) || '0 B';
    const total = formatRemoteFileSize(state.totalBytes);
    return `${transferred} / ${total}`;
  });

  /** Formats a remote entry byte count for table display. */
  protected formatSize(sizeBytes: number): string {
    return formatRemoteFileSize(sizeBytes);
  }

  /** Formats a remote entry modified timestamp for table display. */
  protected formatModifiedTime(modifiedTimeMs: number | null): string {
    return formatRemoteModifiedTime(modifiedTimeMs);
  }

  /** Propagates a dynamic parameter input change event. */
  protected onParameterInput(key: string, event: Event): void {
    const target = event.target as HTMLInputElement;
    this.parameterChange.emit({ key, value: target.value });
  }

  /** Clears the search query and triggers a fresh search listing. */
  protected onClearSearch(): void {
    this.searchQuery.set('');
    this.searchSubmit.emit();
  }

  /** Selects an entry row when Space is pressed while preventing page scrolling. */
  protected onEntrySpaceKey(
    entry: RemoteStorageEntryViewModel,
    event: Event,
  ): void {
    event.preventDefault();
    this.selectEntry.emit(entry);
  }

  /** Opens a folder directly from its trailing open button without triggering row selection twice. */
  protected onFolderOpenClick(
    entry: RemoteStorageEntryViewModel,
    event: Event,
  ): void {
    event.stopPropagation();
    this.entryDoubleClick.emit(entry);
  }
}
