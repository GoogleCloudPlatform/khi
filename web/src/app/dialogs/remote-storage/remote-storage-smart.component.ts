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
  Component,
  computed,
  inject,
  OnDestroy,
  OnInit,
  signal,
} from '@angular/core';
import {
  MAT_DIALOG_DATA,
  MatDialog,
  MatDialogConfig,
  MatDialogRef,
} from '@angular/material/dialog';
import { RemoteStorageLayoutComponent } from 'src/app/dialogs/remote-storage/components/remote-storage-layout.component';
import {
  RemoteStorageConflictPromptViewModel,
  RemoteStorageDialogData,
  RemoteStorageDialogMode,
  RemoteStorageDialogResult,
  RemoteStorageParameterChangeEvent,
  RemoteStorageTransferPhase,
  RemoteStorageTransferStateViewModel,
} from 'src/app/dialogs/remote-storage/types/remote-storage-dialog.types';
import {
  buildInitialParameterValues,
  buildParameterFieldViewModels,
  hasMissingRequiredParameters,
  normalizeDefaultKhiFileName,
  sanitizeExternalHttpUrl,
} from 'src/app/dialogs/remote-storage/utils/remote-storage-dialog.utils';
import {
  RemoteSaveConflictPolicy,
  RemoteStorageEntryKind,
} from 'src/app/generated/api/v1/remote_storage_pb';
import {
  RemoteStorageBreadcrumbViewModel,
  RemoteStorageClientError,
  RemoteStorageClientService,
  RemoteStorageEntryViewModel,
  RemoteStorageErrorKind,
  RemoteTransferProgressViewModel,
} from 'src/app/services/api/remote-storage-client.service';

const IDLE_TRANSFER_STATE: RemoteStorageTransferStateViewModel = {
  phase: RemoteStorageTransferPhase.Idle,
  progressPercentage: 0,
  bytesTransferred: 0,
  totalBytes: 0,
  message: '',
};

/**
 * Smart container component managing state and RPC orchestration for the Remote Storage dialog.
 */
@Component({
  selector: 'khi-remote-storage-smart',
  imports: [RemoteStorageLayoutComponent],
  templateUrl: './remote-storage-smart.component.html',
  styleUrl: './remote-storage-smart.component.scss',
  host: { style: 'display: contents;' },
})
export class RemoteStorageSmartComponent implements OnInit, OnDestroy {
  private readonly remoteStorageClient = inject(RemoteStorageClientService);
  private readonly dialogRef =
    inject<
      MatDialogRef<
        RemoteStorageSmartComponent,
        RemoteStorageDialogResult | null
      >
    >(MatDialogRef);
  private readonly data = inject<RemoteStorageDialogData>(MAT_DIALOG_DATA);

  private activeAbortController: AbortController | null = null;
  private listRequestSeq = 0;

  protected readonly mode = this.data.mode;
  protected readonly displayName = computed(
    () => this.remoteStorageClient.displayName() || 'Remote Storage',
  );
  protected readonly providerIcon = computed(() =>
    this.remoteStorageClient.icon(),
  );
  protected readonly supportsFolders = computed(
    () => this.remoteStorageClient.capabilities().supportsFolders,
  );

  private readonly parameterValues = signal<Record<string, string>>({});
  private readonly showParameterValidation = signal<boolean>(false);

  protected readonly parameterFields = computed(() =>
    buildParameterFieldViewModels(
      this.remoteStorageClient.parameterSpecs(),
      this.parameterValues(),
      this.showParameterValidation(),
    ),
  );

  protected readonly currentFolderId = signal<string>('');
  protected readonly currentFolderName = signal<string>('');
  protected readonly currentFolderWebUrl = signal<string>('');
  protected readonly breadcrumbs = signal<
    readonly RemoteStorageBreadcrumbViewModel[]
  >([]);
  protected readonly entries = signal<readonly RemoteStorageEntryViewModel[]>(
    [],
  );
  protected readonly selectedEntryId = signal<string | null>(null);
  protected readonly nextPageToken = signal<string>('');
  protected readonly hasMoreEntries = computed(
    () => this.nextPageToken().length > 0,
  );
  protected readonly isLoadingList = signal<boolean>(false);
  protected readonly isAppendingList = signal<boolean>(false);
  protected readonly searchQuery = signal<string>('');
  protected readonly fileName = signal<string>('');
  protected readonly transferState =
    signal<RemoteStorageTransferStateViewModel>(IDLE_TRANSFER_STATE);
  protected readonly conflictPrompt =
    signal<RemoteStorageConflictPromptViewModel | null>(null);
  protected readonly outOfScopeMessage = signal<string | null>(null);
  protected readonly errorMessage = signal<string | null>(null);

  protected readonly isTransferring = computed(
    () => this.transferState().phase === RemoteStorageTransferPhase.Running,
  );

  private readonly selectedImportFile =
    computed<RemoteStorageEntryViewModel | null>(() => {
      const selected = this.entries().find(
        (entry) => entry.id === this.selectedEntryId(),
      );
      if (
        !selected ||
        selected.kind !== RemoteStorageEntryKind.INSPECTION_FILE
      ) {
        return null;
      }
      return selected;
    });

  protected readonly isPrimaryActionDisabled = computed(() => {
    if (
      !this.remoteStorageClient.enabled() ||
      this.isTransferring() ||
      this.isLoadingList() ||
      hasMissingRequiredParameters(
        this.remoteStorageClient.parameterSpecs(),
        this.parameterValues(),
      )
    ) {
      return true;
    }
    if (this.mode === RemoteStorageDialogMode.Open) {
      return this.selectedImportFile() === null;
    }
    return (
      !(this.data.inspectionId ?? '').trim() ||
      this.fileName().trim().length === 0
    );
  });

  /**
   * Initializes default Save filename and fetches remote storage info and root entries.
   */
  public ngOnInit(): void {
    if (this.mode === RemoteStorageDialogMode.Save) {
      this.fileName.set(normalizeDefaultKhiFileName(this.data.defaultFileName));
    }
    void this.initialize();
  }

  /**
   * Cancels any active transfer and invalidates pending list responses on dialog destruction.
   */
  public ngOnDestroy(): void {
    this.listRequestSeq++;
    this.activeAbortController?.abort();
    this.activeAbortController = null;
  }

  /**
   * Updates a backend-specific parameter value in local component state.
   */
  protected onParameterChange(event: RemoteStorageParameterChangeEvent): void {
    this.parameterValues.update((prev) => ({
      ...prev,
      [event.key]: event.value,
    }));
  }

  /**
   * Validates required parameters and refreshes the listing from the root folder.
   */
  protected onApplyParameters(): void {
    this.showParameterValidation.set(true);
    if (this.remoteStorageClient.capabilities().canList) {
      void this.loadEntries('', false);
    }
  }

  /**
   * Navigates to a folder identified by a breadcrumb segment or folder entry.
   */
  protected onNavigateToFolder(folderId: string): void {
    this.searchQuery.set('');
    void this.loadEntries(folderId, false);
  }

  /**
   * Recovers from an out-of-scope error by resetting navigation to the configured root folder.
   */
  protected onReturnToRoot(): void {
    this.onNavigateToFolder('');
  }

  /**
   * Reloads the current folder filtered by the active search query.
   */
  protected onSearchSubmit(): void {
    void this.loadEntries(this.currentFolderId(), false);
  }

  /**
   * Records the selected entry and pre-fills the filename when selecting a file in Save mode.
   */
  protected onSelectEntry(entry: RemoteStorageEntryViewModel): void {
    this.selectedEntryId.set(entry.id);
    this.conflictPrompt.set(null);
    if (
      this.mode === RemoteStorageDialogMode.Save &&
      entry.kind === RemoteStorageEntryKind.INSPECTION_FILE
    ) {
      this.fileName.set(entry.name);
    }
  }

  /**
   * Opens folders on double-click or starts importing the selected file in Open mode.
   */
  protected onEntryDoubleClick(entry: RemoteStorageEntryViewModel): void {
    if (this.isTransferring() || this.isLoadingList()) {
      return;
    }
    if (entry.kind === RemoteStorageEntryKind.FOLDER) {
      this.onNavigateToFolder(entry.id);
      return;
    }
    if (this.mode === RemoteStorageDialogMode.Open) {
      this.selectedEntryId.set(entry.id);
      void this.onConfirmPrimaryAction();
    }
  }

  /**
   * Appends the next page of remote storage entries when a pagination token is available.
   */
  protected onLoadMore(): void {
    if (!this.nextPageToken() || this.isLoadingList()) {
      return;
    }
    void this.loadEntries(this.currentFolderId(), true);
  }

  /**
   * Executes the primary Open or Save transfer action.
   */
  protected async onConfirmPrimaryAction(): Promise<void> {
    this.showParameterValidation.set(true);
    if (this.isPrimaryActionDisabled()) {
      return;
    }
    if (this.mode === RemoteStorageDialogMode.Open) {
      await this.executeImport(this.selectedImportFile()!);
    } else {
      await this.executeSave(RemoteSaveConflictPolicy.FAIL);
    }
  }

  /**
   * Retries a conflicted Save transfer using the user-selected overwrite or rename policy.
   */
  protected onResolveConflict(policy: RemoteSaveConflictPolicy): void {
    void this.executeSave(policy);
  }

  /**
   * Dismisses the inline conflict prompt without retrying the Save transfer.
   */
  protected onDismissConflict(): void {
    this.conflictPrompt.set(null);
  }

  /**
   * Aborts the currently running import or save transfer.
   */
  protected onCancelTransfer(): void {
    this.activeAbortController?.abort();
  }

  /**
   * Aborts any running transfer and closes the dialog without a result.
   */
  protected onCloseDialog(): void {
    this.activeAbortController?.abort();
    this.dialogRef.close(null);
  }

  private async initialize(): Promise<void> {
    const info = await this.remoteStorageClient.loadInfo();
    const initialValues = buildInitialParameterValues(info.parameterSpecs);
    this.parameterValues.set(initialValues);

    if (!info.enabled) {
      this.errorMessage.set('Remote storage is not enabled on this server.');
      return;
    }
    if (!info.capabilities.canList) {
      return;
    }
    await this.loadEntries('', false);
  }

  private async loadEntries(folderId: string, append: boolean): Promise<void> {
    if (
      hasMissingRequiredParameters(
        this.remoteStorageClient.parameterSpecs(),
        this.parameterValues(),
      )
    ) {
      this.showParameterValidation.set(true);
      return;
    }

    const requestSeq = ++this.listRequestSeq;
    this.isLoadingList.set(true);
    this.isAppendingList.set(append);
    this.errorMessage.set(null);
    this.outOfScopeMessage.set(null);
    if (!append) {
      this.selectedEntryId.set(null);
      this.conflictPrompt.set(null);
    }

    try {
      const response = await this.remoteStorageClient.listEntries({
        folderId,
        query: this.searchQuery().trim(),
        pageToken: append ? this.nextPageToken() : '',
        parameters: this.getTrimmedParameters(),
      });
      if (requestSeq !== this.listRequestSeq) {
        return;
      }
      this.currentFolderId.set(response.currentFolderId);
      this.currentFolderName.set(response.currentFolderName);
      this.currentFolderWebUrl.set(
        sanitizeExternalHttpUrl(response.currentFolderWebUrl),
      );
      this.breadcrumbs.set(response.breadcrumbs);
      this.nextPageToken.set(response.nextPageToken);
      this.entries.set(
        append ? [...this.entries(), ...response.entries] : response.entries,
      );
    } catch (err) {
      if (requestSeq !== this.listRequestSeq) {
        return;
      }
      this.applyTransferOrListError(err);
    } finally {
      if (requestSeq === this.listRequestSeq) {
        this.isLoadingList.set(false);
        this.isAppendingList.set(false);
      }
    }
  }

  private async executeImport(
    selected: RemoteStorageEntryViewModel,
  ): Promise<void> {
    const abortController = new AbortController();
    this.activeAbortController = abortController;
    this.errorMessage.set(null);
    this.outOfScopeMessage.set(null);
    this.transferState.set({
      phase: RemoteStorageTransferPhase.Running,
      progressPercentage: 0,
      bytesTransferred: 0,
      totalBytes: selected.sizeBytes,
      message: `Importing ${selected.name}...`,
    });

    try {
      const result = await this.remoteStorageClient.importInspection(
        {
          entryId: selected.id,
          parameters: this.getTrimmedParameters(),
        },
        (progress) => this.updateTransferProgress(progress),
        abortController.signal,
      );
      this.dialogRef.close({
        mode: RemoteStorageDialogMode.Open,
        inspectionId: result.inspectionId,
        inspectionName: result.inspectionName,
      });
    } catch (err) {
      this.applyTransferOrListError(err);
    } finally {
      if (this.activeAbortController === abortController) {
        this.activeAbortController = null;
      }
      this.transferState.set(IDLE_TRANSFER_STATE);
    }
  }

  private async executeSave(
    conflictPolicy: RemoteSaveConflictPolicy,
  ): Promise<void> {
    const inspectionId = (this.data.inspectionId ?? '').trim();
    const targetFileName = this.fileName().trim();
    if (!inspectionId || !targetFileName) {
      return;
    }

    const abortController = new AbortController();
    this.activeAbortController = abortController;
    this.errorMessage.set(null);
    this.outOfScopeMessage.set(null);
    this.conflictPrompt.set(null);
    this.transferState.set({
      phase: RemoteStorageTransferPhase.Running,
      progressPercentage: 0,
      bytesTransferred: 0,
      totalBytes: 0,
      message: `Saving ${targetFileName}...`,
    });

    try {
      const result = await this.remoteStorageClient.saveInspection(
        {
          inspectionId,
          folderId: this.currentFolderId(),
          fileName: targetFileName,
          conflictPolicy,
          parameters: this.getTrimmedParameters(),
        },
        (progress) => this.updateTransferProgress(progress),
        abortController.signal,
      );
      this.dialogRef.close({
        mode: RemoteStorageDialogMode.Save,
        savedEntry: result.savedEntry,
        overwritten: result.overwritten,
      });
    } catch (err) {
      if (
        err instanceof RemoteStorageClientError &&
        err.kind === RemoteStorageErrorKind.AlreadyExists
      ) {
        this.conflictPrompt.set({
          fileName: targetFileName,
          message: err.message,
          supportsOverwrite:
            this.remoteStorageClient.capabilities().supportsOverwrite,
        });
        return;
      }
      this.applyTransferOrListError(err);
    } finally {
      if (this.activeAbortController === abortController) {
        this.activeAbortController = null;
      }
      this.transferState.set(IDLE_TRANSFER_STATE);
    }
  }

  private updateTransferProgress(
    progress: RemoteTransferProgressViewModel,
  ): void {
    this.transferState.set({
      phase: RemoteStorageTransferPhase.Running,
      progressPercentage: progress.progressPercentage,
      bytesTransferred: progress.bytesTransferred,
      totalBytes: progress.totalBytes,
      message: progress.message,
    });
  }

  private applyTransferOrListError(err: unknown): void {
    if (err instanceof RemoteStorageClientError) {
      if (err.kind === RemoteStorageErrorKind.Canceled) {
        return;
      }
      if (err.kind === RemoteStorageErrorKind.OutOfScope) {
        this.outOfScopeMessage.set(err.message);
        return;
      }
    }
    this.errorMessage.set(err instanceof Error ? err.message : String(err));
  }

  private getTrimmedParameters(): Record<string, string> {
    const raw = this.parameterValues();
    const result: Record<string, string> = {};
    for (const [key, value] of Object.entries(raw)) {
      const trimmed = value.trim();
      if (trimmed.length > 0) {
        result[key] = trimmed;
      }
    }
    return result;
  }
}

/**
 * Opens the Remote Storage dialog in Open or Save mode.
 *
 * @param dialog Angular Material MatDialog service instance.
 * @param data Dialog mode and optional Save target metadata.
 * @param config Optional MatDialog configuration overrides.
 * @returns MatDialogRef resolving to the transfer result or null when dismissed.
 */
export function openRemoteStorageDialog(
  dialog: MatDialog,
  data: RemoteStorageDialogData,
  config: Partial<MatDialogConfig<RemoteStorageDialogData>> = {},
): MatDialogRef<RemoteStorageSmartComponent, RemoteStorageDialogResult | null> {
  return dialog.open<
    RemoteStorageSmartComponent,
    RemoteStorageDialogData,
    RemoteStorageDialogResult | null
  >(RemoteStorageSmartComponent, {
    width: '760px',
    maxWidth: '95vw',
    data,
    ...config,
  });
}
