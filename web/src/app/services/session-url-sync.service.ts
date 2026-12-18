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
  DestroyRef,
  Injectable,
  InjectionToken,
  Injector,
  effect,
  inject,
  signal,
} from '@angular/core';
import { MatSnackBar } from '@angular/material/snack-bar';
import {
  RemoteStorageClientService,
  RemoteStorageImportResult,
  RemoteTransferProgressViewModel,
} from 'src/app/services/api/remote-storage-client.service';
import { InspectionDataLoaderService } from 'src/app/services/data-loader.service';
import { InspectionDataStore } from 'src/app/services/inspection-data-store.service';
import {
  CurrentProgress,
  PROGRESS_DIALOG_STATUS_UPDATOR,
  ProgressDialogStatusUpdator,
} from 'src/app/services/progress/progress-interface';
import { SelectionManager } from 'src/app/services/selection-manager.service';
import { ViewStateService } from 'src/app/services/view-state.service';
import { Timeline } from 'src/app/store/domain/timeline';
import { TimelineView } from 'src/app/store/domain/timeline-view';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import { formatBytes } from 'src/app/utils/byte-format-util';

const REMOTE_ENTRY_ID_PARAM = 'remoteEntryId';
const REMOTE_URI_PARAM = 'remoteUri';
const REMOTE_PARAM_PREFIX = 'remoteParam.';
const ERROR_SNACKBAR_DURATION_MS = 8000;

/**
 * Adapter interface for reading and replacing the browser URL search query without triggering router navigation.
 */
export interface SessionLocationAdapter {
  /**
   * Returns the current URL search string, including the leading '?' when non-empty.
   */
  readonly getSearch: () => string;
  /**
   * Replaces the current URL search string in browser history.
   */
  readonly replaceSearch: (search: string) => void;
}

/**
 * Dependency injection token providing browser URL search access for {@link SessionUrlSyncService}.
 */
export const SESSION_LOCATION_ADAPTER =
  new InjectionToken<SessionLocationAdapter>('SESSION_LOCATION_ADAPTER', {
    providedIn: 'root',
    factory: () => ({
      getSearch: () => window.location.search,
      replaceSearch: defaultReplaceLocationSearch,
    }),
  });

/**
 * Opens an existing backend inspection or imports one from remote storage via /session/:id query parameters, and synchronizes active selection and filter state back to the URL.
 */
@Injectable()
export class SessionUrlSyncService {
  private readonly injector = inject(Injector);
  private readonly destroyRef = inject(DestroyRef);
  private readonly dataLoader = inject(InspectionDataLoaderService);
  private readonly dataStore = inject(InspectionDataStore);
  private readonly selectionManager = inject(SelectionManager);
  private readonly viewState = inject(ViewStateService);
  private readonly locationAdapter = inject(SESSION_LOCATION_ADAPTER);
  private readonly remoteStorageClient = inject(RemoteStorageClientService);
  private readonly progress = inject<ProgressDialogStatusUpdator>(
    PROGRESS_DIALOG_STATUS_UPDATOR,
  );
  private readonly snackBar = inject(MatSnackBar);
  private readonly isRestoringFromUrl = signal<boolean>(false);

  constructor() {
    effect(() => {
      this.syncUrlFromState();
    });
  }

  /**
   * Checks URL query parameters for an inspectionId or remote storage target and initiates loading and target selection when present.
   *
   * @returns True when a local inspection load or remote storage import was initiated from URL query parameters.
   */
  public openFromQueryParams(): boolean {
    const params = new URLSearchParams(this.locationAdapter.getSearch());
    const inspectionId = params.get('inspectionId')?.trim();
    if (inspectionId) {
      this.isRestoringFromUrl.set(true);
      void this.loadAndSelect(inspectionId, params);
      return true;
    }

    const remoteEntryId = params.get(REMOTE_ENTRY_ID_PARAM)?.trim() ?? '';
    const remoteUri = params.get(REMOTE_URI_PARAM)?.trim() ?? '';
    if (!remoteEntryId && !remoteUri) {
      return false;
    }

    const remoteParams = extractRemoteParams(params);
    this.isRestoringFromUrl.set(true);
    void this.loadFromRemoteAndSelect(
      remoteEntryId,
      remoteUri,
      remoteParams,
      params,
    );
    return true;
  }

  private syncUrlFromState(): void {
    const data = this.dataStore.inspectionData();
    const inspectionId = this.dataStore.inspectionId()?.trim() ?? '';
    const timelineView = this.dataStore.timelineView();
    const timelineQuery = timelineView?.timelineQuery() ?? '';
    const logQuery = timelineView?.logQuery() ?? '';
    const selectedRevision = this.selectionManager.selectedRevision();
    const selectedLog = this.selectionManager.selectedLog();
    const selectedTimeline = this.selectionManager.selectedTimeline();

    // Suppresses URL writes while initial query parameters are still being restored.
    if (this.isRestoringFromUrl() || !data || !inspectionId) {
      return;
    }

    const params = new URLSearchParams(this.locationAdapter.getSearch());
    params.set('inspectionId', inspectionId);
    setOrDeleteParam(params, 'timelineQuery', timelineQuery);
    setOrDeleteParam(params, 'logQuery', logQuery);

    const timelineId = selectedRevision?.timelineId ?? selectedTimeline?.id;
    const revisionIndex = selectedRevision?.index;
    const logId = selectedRevision === null ? selectedLog?.id : undefined;
    setOrDeleteParam(params, 'timelineId', String(timelineId ?? ''));
    setOrDeleteParam(params, 'revisionIndex', String(revisionIndex ?? ''));
    setOrDeleteParam(params, 'logId', String(logId ?? ''));

    const encoded = params.toString();
    this.locationAdapter.replaceSearch(encoded ? `?${encoded}` : '');
  }

  private async loadFromRemoteAndSelect(
    remoteEntryId: string,
    remoteUri: string,
    remoteParams: Readonly<Record<string, string>>,
    params: URLSearchParams,
  ): Promise<void> {
    try {
      const info = await this.remoteStorageClient.loadInfo();
      if (this.destroyRef.destroyed) {
        return;
      }
      if (!info.enabled) {
        this.showErrorNotification(
          'Remote storage is not enabled on this server.',
        );
        return;
      }
      const storageLabel = info.displayName.trim() || 'Remote Storage';
      if (!info.capabilities.canImport) {
        this.showErrorNotification(
          `${storageLabel} does not support importing inspections.`,
        );
        return;
      }
      if (remoteUri && !info.capabilities.supportsUriLookup) {
        this.showErrorNotification(
          `${storageLabel} does not support importing inspections by URI.`,
        );
        return;
      }

      const importResult = await this.importFromRemoteWithProgress(
        remoteEntryId,
        remoteUri,
        remoteParams,
        storageLabel,
      );
      if (!importResult || this.destroyRef.destroyed) {
        return;
      }

      const importedInspectionId = importResult.inspectionId.trim();
      if (!importedInspectionId) {
        this.showErrorNotification(
          'Remote storage import did not return an inspection ID.',
        );
        return;
      }

      const updatedParams = buildPostImportParams(params, importedInspectionId);
      this.locationAdapter.replaceSearch(`?${updatedParams.toString()}`);
      await this.loadAndSelect(importedInspectionId, updatedParams);
    } finally {
      this.isRestoringFromUrl.set(false);
    }
  }

  private async importFromRemoteWithProgress(
    remoteEntryId: string,
    remoteUri: string,
    remoteParams: Readonly<Record<string, string>>,
    storageLabel: string,
  ): Promise<RemoteStorageImportResult | null> {
    const abortController = new AbortController();
    let progressShown = false;
    const dismissProgress = () => {
      if (progressShown) {
        progressShown = false;
        this.progress.dismiss();
      }
    };
    const unregisterDestroy = this.destroyRef.onDestroy(() => {
      abortController.abort();
      dismissProgress();
    });

    this.progress.show();
    progressShown = true;
    this.progress.updateProgress({
      message: `Importing inspection from ${storageLabel}...`,
      percent: 0,
      mode: 'indeterminate',
    });

    try {
      return await this.remoteStorageClient.importInspection(
        {
          entryId: remoteEntryId || undefined,
          uri: remoteUri || undefined,
          parameters: remoteParams,
        },
        (progressUpdate) => {
          if (abortController.signal.aborted) {
            return;
          }
          this.progress.updateProgress(
            toImportProgress(progressUpdate, storageLabel),
          );
        },
        abortController.signal,
      );
    } catch (err) {
      if (!abortController.signal.aborted) {
        this.showErrorNotification(formatRemoteImportError(err));
      }
      return null;
    } finally {
      unregisterDestroy();
      dismissProgress();
    }
  }

  private showErrorNotification(message: string): void {
    this.snackBar.open(message, 'Dismiss', {
      duration: ERROR_SNACKBAR_DURATION_MS,
    });
  }

  private async loadAndSelect(
    inspectionId: string,
    params: URLSearchParams,
  ): Promise<void> {
    try {
      await this.dataLoader.loadInspectionDataFromBackend(inspectionId);
      if (this.destroyRef.destroyed) {
        return;
      }
      const data = this.dataStore.inspectionData();
      if (!data) {
        return;
      }

      const timelineView = this.dataStore.timelineView();
      if (timelineView) {
        timelineView.resetCollapseToDefaults();
        const timelineQuery = params.get('timelineQuery') ?? '';
        const logQuery = params.get('logQuery') ?? '';
        if (timelineQuery || logQuery) {
          this.viewState.isAdvancedMode.set(true);
          this.viewState.advancedTimelineIncludeCel.set(timelineQuery);
          this.viewState.advancedLogCel.set(logQuery);
          timelineView.backendFilter.updateFilterParams({
            timelineQuery,
            logQuery,
          });
        }
        await this.waitForFilteringComplete(timelineView);
        if (this.destroyRef.destroyed) {
          return;
        }
      }

      const timelineId = parseNonNegativeInt(params.get('timelineId'));
      const revisionIndex = parseNonNegativeInt(params.get('revisionIndex'));
      const logId = parseNonNegativeInt(params.get('logId'));

      let targetTimeline: ReadonlyDomainElement<Timeline> | null = null;
      if (timelineId !== null && timelineId > 0) {
        try {
          targetTimeline = data.timelineStore.getTimeline(timelineId);
        } catch {
          targetTimeline = null;
        }
      }

      if (targetTimeline && timelineView) {
        timelineView.expandAncestors(targetTimeline);
        await this.waitForFilteringComplete(timelineView);
        if (this.destroyRef.destroyed) {
          return;
        }
      }

      if (
        targetTimeline &&
        revisionIndex !== null &&
        revisionIndex < targetTimeline.revisions.length
      ) {
        this.selectionManager.onSelectRevision(
          targetTimeline.revisions[revisionIndex],
        );
        return;
      }

      if (logId !== null) {
        if (targetTimeline) {
          this.selectionManager.onSelectTimeline(targetTimeline);
        }
        try {
          const log = data.logStore.getLog(logId);
          await this.selectionManager.onSelectLog(log);
          return;
        } catch {
          // Falls through to timeline selection when logId is out of range.
        }
      }

      if (targetTimeline) {
        this.selectionManager.onSelectTimeline(targetTimeline);
      }
    } finally {
      this.isRestoringFromUrl.set(false);
    }
  }

  private async waitForFilteringComplete(
    timelineView: TimelineView,
  ): Promise<void> {
    await Promise.resolve();
    if (this.destroyRef.destroyed || !timelineView.isFiltering()) {
      return;
    }
    return new Promise<void>((resolve) => {
      const cleanup = () => {
        ref.destroy();
        unregisterDestroy();
        resolve();
      };
      const ref = effect(
        () => {
          if (!timelineView.isFiltering()) {
            cleanup();
          }
        },
        { injector: this.injector },
      );
      const unregisterDestroy = this.destroyRef.onDestroy(cleanup);
    });
  }
}

function setOrDeleteParam(
  params: URLSearchParams,
  key: string,
  value: string,
): void {
  if (value !== '') {
    params.set(key, value);
  } else {
    params.delete(key);
  }
}

function defaultReplaceLocationSearch(search: string): void {
  const pathname = window.location.pathname;
  const hash = window.location.hash;
  const normalizedSearch = search
    ? search.startsWith('?')
      ? search
      : `?${search}`
    : '';
  const nextUrl = `${pathname}${normalizedSearch}${hash}`;
  const currentUrl = `${pathname}${window.location.search}${hash}`;
  if (nextUrl !== currentUrl) {
    window.history.replaceState(window.history.state, '', nextUrl);
  }
}

function parseNonNegativeInt(raw: string | null): number | null {
  if (raw === null) {
    return null;
  }
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) {
    return null;
  }
  const parsed = Number.parseInt(trimmed, 10);
  return Number.isSafeInteger(parsed) ? parsed : null;
}

function extractRemoteParams(params: URLSearchParams): Record<string, string> {
  const remoteParams: Record<string, string> = {};
  for (const [key, value] of params.entries()) {
    if (!key.startsWith(REMOTE_PARAM_PREFIX)) {
      continue;
    }
    const paramKey = key.slice(REMOTE_PARAM_PREFIX.length).trim();
    if (paramKey.length > 0) {
      remoteParams[paramKey] = value;
    }
  }
  return remoteParams;
}

function buildPostImportParams(
  sourceParams: URLSearchParams,
  inspectionId: string,
): URLSearchParams {
  const updated = new URLSearchParams();
  updated.set('inspectionId', inspectionId);
  for (const [key, value] of sourceParams.entries()) {
    if (
      key === 'inspectionId' ||
      key === REMOTE_ENTRY_ID_PARAM ||
      key === REMOTE_URI_PARAM ||
      key.startsWith(REMOTE_PARAM_PREFIX)
    ) {
      continue;
    }
    updated.append(key, value);
  }
  return updated;
}

function toImportProgress(
  progress: RemoteTransferProgressViewModel,
  storageLabel: string,
): CurrentProgress {
  const hasPercent =
    Number.isFinite(progress.progressPercentage) &&
    progress.progressPercentage > 0;
  const hasBytes = progress.totalBytes > 0;
  const rawPercent = hasPercent
    ? progress.progressPercentage
    : hasBytes
      ? (progress.bytesTransferred / progress.totalBytes) * 100
      : 0;
  const percent = Math.min(100, Math.max(0, Math.round(rawPercent)));
  const baseMessage =
    progress.message.trim() || `Importing inspection from ${storageLabel}...`;
  const message = hasBytes
    ? `${baseMessage} (${formatBytes(progress.bytesTransferred)} / ${formatBytes(progress.totalBytes)})`
    : baseMessage;
  return {
    message,
    percent,
    mode: hasPercent || hasBytes ? 'determinate' : 'indeterminate',
  };
}

function formatRemoteImportError(err: unknown): string {
  const rawDetail =
    err instanceof Error ? err.message.trim() : String(err).trim();
  if (rawDetail) {
    return `Failed to import remote inspection: ${rawDetail}`;
  }
  return 'Failed to import remote inspection.';
}
