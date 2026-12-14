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

import { computed, inject, Injectable, signal } from '@angular/core';
import { Timestamp } from '@bufbuild/protobuf/wkt';
import { Client, Code, ConnectError } from '@connectrpc/connect';
import {
  GetRemoteStorageInfoResponse,
  RemoteSaveConflictPolicy,
  RemoteStorageEntry,
  RemoteStorageEntryKind,
  RemoteStorageService,
  RemoteTransferProgress,
} from 'src/app/generated/api/v1/remote_storage_pb';
import { ConnectClientService } from 'src/app/services/api/connect-client.service';
import {
  REMOTE_STORAGE_ERROR_METADATA_HEADER,
  REMOTE_STORAGE_OUT_OF_SCOPE_METADATA_VALUE,
} from 'src/app/services/api/legacy-polling.interceptor';

/**
 * Feature capabilities supported by the configured remote storage backend.
 */
export interface RemoteStorageCapabilitiesViewModel {
  /** Whether the backend supports listing entries. */
  readonly canList: boolean;
  /** Whether the backend supports importing .khi files. */
  readonly canImport: boolean;
  /** Whether the backend supports saving .khi files. */
  readonly canSave: boolean;
  /** Whether the backend organizes entries into folders. */
  readonly supportsFolders: boolean;
  /** Whether the backend supports overwriting existing files on save. */
  readonly supportsOverwrite: boolean;
  /** Whether the backend supports importing entries directly from a URI. */
  readonly supportsUriLookup: boolean;
}

/**
 * Specification for a backend-specific request parameter surfaced to the UI.
 */
export interface RemoteStorageParameterSpecViewModel {
  /** Machine-readable parameter key sent in request parameter maps. */
  readonly key: string;
  /** Human-readable parameter label shown in forms. */
  readonly label: string;
  /** Guidance describing how the parameter affects remote storage requests. */
  readonly description: string;
  /** Example value rendered as input placeholder text. */
  readonly placeholder: string;
  /** Whether callers must provide a non-empty value. */
  readonly required: boolean;
  /** Default value pre-populated when no caller value is supplied. */
  readonly defaultValue: string;
}

/**
 * Active remote storage backend metadata and capabilities.
 */
export interface RemoteStorageInfoViewModel {
  /** Whether a remote storage backend is active on the server. */
  readonly enabled: boolean;
  /** Human-readable display name of the remote storage backend. */
  readonly displayName: string;
  /** Short description of the remote storage backend. */
  readonly description: string;
  /** Sanitized relative asset path or base64 image data URI for the backend icon, or empty string when unset. */
  readonly icon: string;
  /** Feature flags supported by the backend. */
  readonly capabilities: RemoteStorageCapabilitiesViewModel;
  /** Backend-specific request parameter specifications. */
  readonly parameterSpecs: readonly RemoteStorageParameterSpecViewModel[];
}

/**
 * Folder or .khi inspection file stored in remote storage.
 */
export interface RemoteStorageEntryViewModel {
  /** Backend-specific unique identifier for the entry. */
  readonly id: string;
  /** Display folder name or filename. */
  readonly name: string;
  /** Distinguishes folders from importable .khi inspection files. */
  readonly kind: RemoteStorageEntryKind;
  /** File size in bytes, or zero for folders and unknown sizes. */
  readonly sizeBytes: number;
  /** Last modified timestamp in epoch milliseconds, or null when unavailable. */
  readonly modifiedTimeMs: number | null;
  /** Optional browser-openable URL pointing to the entry in the remote storage UI. */
  readonly webUrl: string;
  /** Identifier of the immediate parent folder, if known. */
  readonly parentFolderId: string;
}

/**
 * Single folder segment in a navigation path from root to the current folder.
 */
export interface RemoteStorageBreadcrumbViewModel {
  /** Backend-specific folder identifier. */
  readonly folderId: string;
  /** Display name of the folder segment. */
  readonly name: string;
}

/**
 * Parameters for listing remote storage entries.
 */
export interface RemoteStorageListRequest {
  /** Target folder identifier to browse; omitted or empty lists the configured root folder. */
  readonly folderId?: string;
  /** Optional search query filtering listed entries. */
  readonly query?: string;
  /** Pagination cursor returned from a previous list call. */
  readonly pageToken?: string;
  /** Maximum number of entries to return in a single page. */
  readonly pageSize?: number;
  /** Backend-specific request parameters keyed by parameter spec key. */
  readonly parameters?: Readonly<Record<string, string>>;
}

/**
 * Page of remote storage entries and navigation metadata.
 */
export interface RemoteStorageListResponse {
  /** Identifier of the folder currently being listed. */
  readonly currentFolderId: string;
  /** Display name of the folder currently being listed. */
  readonly currentFolderName: string;
  /** Identifier of the configured root folder. */
  readonly rootFolderId: string;
  /** Ordered navigation breadcrumbs from the root folder to the current folder. */
  readonly breadcrumbs: readonly RemoteStorageBreadcrumbViewModel[];
  /** Folders and .khi files returned in this page. */
  readonly entries: readonly RemoteStorageEntryViewModel[];
  /** Pagination cursor for fetching the next page, or empty when no more entries remain. */
  readonly nextPageToken: string;
  /** Optional browser-openable URL for the current folder. */
  readonly currentFolderWebUrl: string;
}

/**
 * Progress snapshot reported during a remote import or save transfer.
 */
export interface RemoteTransferProgressViewModel {
  /** Completion percentage from 0 to 100. */
  readonly progressPercentage: number;
  /** Number of bytes transferred so far. */
  readonly bytesTransferred: number;
  /** Total expected transfer size in bytes, or zero when unknown. */
  readonly totalBytes: number;
  /** Human-readable status description of the current transfer stage. */
  readonly message: string;
}

/**
 * Parameters for importing a .khi inspection archive from remote storage.
 */
export interface RemoteStorageImportRequest {
  /** Backend-specific identifier of the remote file to import; mutually exclusive with uri. */
  readonly entryId?: string;
  /** Remote storage URI identifying the file to import; mutually exclusive with entryId. */
  readonly uri?: string;
  /** Backend-specific request parameters keyed by parameter spec key. */
  readonly parameters?: Readonly<Record<string, string>>;
}

/**
 * Metadata returned after importing and registering a remote .khi archive.
 */
export interface RemoteStorageImportResult {
  /** Local inspection identifier assigned after registration. */
  readonly inspectionId: string;
  /** Display name assigned to the imported inspection. */
  readonly inspectionName: string;
  /** Validated archive size in bytes. */
  readonly fileSizeBytes: number;
  /** Source entry metadata from remote storage, if provided. */
  readonly sourceEntry: RemoteStorageEntryViewModel | null;
}

/**
 * Parameters for saving a local .khi inspection archive to remote storage.
 */
export interface RemoteStorageSaveRequest {
  /** Local identifier of the completed inspection to upload. */
  readonly inspectionId: string;
  /** Destination folder identifier; empty saves into the backend root folder. */
  readonly folderId?: string;
  /** Target filename; empty derives a sanitized .khi filename on the server. */
  readonly fileName?: string;
  /** Strategy for handling existing files with the same name; defaults to FAIL. */
  readonly conflictPolicy?: RemoteSaveConflictPolicy;
  /** Backend-specific request parameters keyed by parameter spec key. */
  readonly parameters?: Readonly<Record<string, string>>;
}

/**
 * Metadata returned after saving a local .khi archive to remote storage.
 */
export interface RemoteStorageSaveResult {
  /** Saved remote storage entry metadata, if provided. */
  readonly savedEntry: RemoteStorageEntryViewModel | null;
  /** Whether the save replaced an existing remote file. */
  readonly overwritten: boolean;
}

/**
 * Structured error classifications surfaced by RemoteStorageClientService operations.
 */
export enum RemoteStorageErrorKind {
  AlreadyExists = 'already_exists',
  OutOfScope = 'out_of_scope',
  PermissionDenied = 'permission_denied',
  Unauthenticated = 'unauthenticated',
  NotFound = 'not_found',
  InvalidArgument = 'invalid_argument',
  FailedPrecondition = 'failed_precondition',
  Canceled = 'canceled',
  Unknown = 'unknown',
}

/**
 * Error thrown by RemoteStorageClientService with normalized remote storage error classification.
 */
export class RemoteStorageClientError extends Error {
  /** Normalized remote storage error classification. */
  public readonly kind: RemoteStorageErrorKind;

  /** Underlying error thrown by Connect-RPC or the browser runtime. */
  public readonly causeError: unknown;

  constructor(
    kind: RemoteStorageErrorKind,
    message: string,
    causeError?: unknown,
  ) {
    super(message);
    this.name = 'RemoteStorageClientError';
    this.kind = kind;
    this.causeError = causeError;
  }
}

const DISABLED_CAPABILITIES: RemoteStorageCapabilitiesViewModel = {
  canList: false,
  canImport: false,
  canSave: false,
  supportsFolders: false,
  supportsOverwrite: false,
  supportsUriLookup: false,
};

const DISABLED_REMOTE_STORAGE_INFO: RemoteStorageInfoViewModel = {
  enabled: false,
  displayName: '',
  description: '',
  icon: '',
  capabilities: DISABLED_CAPABILITIES,
  parameterSpecs: [],
};

const OUT_OF_SCOPE_MESSAGE_PATTERN = /out of scope/i;
const SAFE_RELATIVE_ICON_ASSET_PATTERN =
  /^assets\/icons\/[a-zA-Z0-9._/-]+\.(?:svg|png|webp)$/i;
const SAFE_DATA_IMAGE_ICON_PATTERN =
  /^data:image\/(?:svg\+xml|png|webp);base64,[A-Za-z0-9+/]+=*$/i;

/**
 * Validates and normalizes a backend-supplied icon path or base64 image data URI.
 * Accepts relative KHI icon assets under assets/icons/ (without parent-directory traversal)
 * and base64-encoded SVG, PNG, or WebP data URIs rendered exclusively inside img elements.
 */
export function sanitizeRemoteStorageIconUrl(rawIcon: string): string {
  const trimmed = rawIcon.trim();
  if (!trimmed) {
    return '';
  }
  if (
    SAFE_RELATIVE_ICON_ASSET_PATTERN.test(trimmed) &&
    !trimmed.includes('..')
  ) {
    return trimmed;
  }
  if (SAFE_DATA_IMAGE_ICON_PATTERN.test(trimmed)) {
    return trimmed;
  }
  return '';
}

/**
 * Converts a protobuf Timestamp into epoch milliseconds, or null when unset.
 */
function timestampToEpochMs(timestamp: Timestamp | undefined): number | null {
  if (!timestamp) {
    return null;
  }
  return Number(timestamp.seconds) * 1000 + Math.floor(timestamp.nanos / 1e6);
}

/**
 * Converts a proto RemoteStorageEntry message into an immutable view model.
 */
function toEntryViewModel(
  entry: RemoteStorageEntry,
): RemoteStorageEntryViewModel {
  return {
    id: entry.id,
    name: entry.name,
    kind: entry.kind,
    sizeBytes: Number(entry.sizeBytes),
    modifiedTimeMs: timestampToEpochMs(entry.modifiedTime),
    webUrl: entry.webUrl,
    parentFolderId: entry.parentFolderId,
  };
}

/**
 * Converts a proto RemoteTransferProgress message into an immutable view model.
 */
function toTransferProgressViewModel(
  progress: RemoteTransferProgress,
): RemoteTransferProgressViewModel {
  return {
    progressPercentage: progress.progressPercentage,
    bytesTransferred: Number(progress.bytesTransferred),
    totalBytes: Number(progress.totalBytes),
    message: progress.message,
  };
}

/**
 * Converts a GetRemoteStorageInfoResponse proto message into a normalized view model.
 */
function toInfoViewModel(
  res: GetRemoteStorageInfoResponse,
): RemoteStorageInfoViewModel {
  if (!res.enabled) {
    return DISABLED_REMOTE_STORAGE_INFO;
  }
  return {
    enabled: true,
    displayName: res.displayName,
    description: res.description,
    icon: sanitizeRemoteStorageIconUrl(res.icon),
    capabilities: {
      canList: res.capabilities?.canList ?? false,
      canImport: res.capabilities?.canImport ?? false,
      canSave: res.capabilities?.canSave ?? false,
      supportsFolders: res.capabilities?.supportsFolders ?? false,
      supportsOverwrite: res.capabilities?.supportsOverwrite ?? false,
      supportsUriLookup: res.capabilities?.supportsUriLookup ?? false,
    },
    parameterSpecs: res.parameterSpecs.map((spec) => ({
      key: spec.key,
      label: spec.label,
      description: spec.description,
      placeholder: spec.placeholder,
      required: spec.required,
      defaultValue: spec.defaultValue,
    })),
  };
}

/**
 * Normalizes a parameter map into a plain mutable record accepted by Connect-RPC request initializers.
 */
function toRequestParameters(
  parameters?: Readonly<Record<string, string>>,
): Record<string, string> {
  if (!parameters) {
    return {};
  }
  return { ...parameters };
}

/**
 * Classifies an error raised during a remote storage RPC into a RemoteStorageClientError.
 */
export function classifyRemoteStorageError(
  err: unknown,
  signal?: AbortSignal,
): RemoteStorageClientError {
  if (err instanceof RemoteStorageClientError) {
    return err;
  }
  if (
    signal?.aborted ||
    (err instanceof DOMException && err.name === 'AbortError')
  ) {
    const message =
      err instanceof Error && err.message
        ? err.message
        : 'Remote storage operation was canceled.';
    return new RemoteStorageClientError(
      RemoteStorageErrorKind.Canceled,
      message,
      err,
    );
  }
  if (err instanceof ConnectError) {
    const message = err.rawMessage || err.message;
    switch (err.code) {
      case Code.AlreadyExists:
        return new RemoteStorageClientError(
          RemoteStorageErrorKind.AlreadyExists,
          message,
          err,
        );
      case Code.PermissionDenied: {
        const isOutOfScope =
          err.metadata.get(REMOTE_STORAGE_ERROR_METADATA_HEADER) ===
            REMOTE_STORAGE_OUT_OF_SCOPE_METADATA_VALUE ||
          OUT_OF_SCOPE_MESSAGE_PATTERN.test(message);
        return new RemoteStorageClientError(
          isOutOfScope
            ? RemoteStorageErrorKind.OutOfScope
            : RemoteStorageErrorKind.PermissionDenied,
          message,
          err,
        );
      }
      case Code.Unauthenticated:
        return new RemoteStorageClientError(
          RemoteStorageErrorKind.Unauthenticated,
          message,
          err,
        );
      case Code.NotFound:
        return new RemoteStorageClientError(
          RemoteStorageErrorKind.NotFound,
          message,
          err,
        );
      case Code.InvalidArgument:
        return new RemoteStorageClientError(
          RemoteStorageErrorKind.InvalidArgument,
          message,
          err,
        );
      case Code.FailedPrecondition:
        return new RemoteStorageClientError(
          RemoteStorageErrorKind.FailedPrecondition,
          message,
          err,
        );
      case Code.Canceled:
        return new RemoteStorageClientError(
          RemoteStorageErrorKind.Canceled,
          message,
          err,
        );
      default:
        return new RemoteStorageClientError(
          RemoteStorageErrorKind.Unknown,
          message,
          err,
        );
    }
  }
  if (err instanceof Error) {
    return new RemoteStorageClientError(
      RemoteStorageErrorKind.Unknown,
      err.message,
      err,
    );
  }
  return new RemoteStorageClientError(
    RemoteStorageErrorKind.Unknown,
    String(err),
    err,
  );
}

/**
 * Manages remote inspection storage configuration state and RPC operations using Angular signals.
 */
@Injectable({
  providedIn: 'root',
})
export class RemoteStorageClientService {
  private readonly connectClient = inject(ConnectClientService);
  private readonly client: Client<typeof RemoteStorageService> =
    this.connectClient.remoteStorageClient;

  private inFlightInfoRequest: Promise<RemoteStorageInfoViewModel> | null =
    null;

  /** Cached remote storage backend info, or null before loadInfo completes. */
  public readonly info = signal<RemoteStorageInfoViewModel | null>(null);

  /** Whether remote inspection storage is enabled on the backend. */
  public readonly enabled = computed(() => this.info()?.enabled ?? false);

  /** Human-readable display name of the configured remote storage backend. */
  public readonly displayName = computed(() => this.info()?.displayName ?? '');

  /** Sanitized icon URL of the configured remote storage backend, or empty string when unset. */
  public readonly icon = computed(() => this.info()?.icon ?? '');

  /** Capability flags supported by the configured remote storage backend. */
  public readonly capabilities = computed<RemoteStorageCapabilitiesViewModel>(
    () => this.info()?.capabilities ?? DISABLED_CAPABILITIES,
  );

  /** Backend-specific request parameter specifications required or accepted by the backend. */
  public readonly parameterSpecs = computed<
    readonly RemoteStorageParameterSpecViewModel[]
  >(() => this.info()?.parameterSpecs ?? []);

  /**
   * Loads remote storage metadata and capabilities from the backend, caching the result unless forceRefresh is true.
   * Fails closed to a disabled state if the RPC fails or is unavailable.
   */
  public async loadInfo(
    forceRefresh = false,
  ): Promise<RemoteStorageInfoViewModel> {
    if (!forceRefresh) {
      const cached = this.info();
      if (cached !== null) {
        return cached;
      }
      if (this.inFlightInfoRequest !== null) {
        return this.inFlightInfoRequest;
      }
    }

    const requestPromise = (async (): Promise<RemoteStorageInfoViewModel> => {
      try {
        const res = await this.client.getRemoteStorageInfo({});
        const parsed = toInfoViewModel(res);
        this.info.set(parsed);
        return parsed;
      } catch {
        // Leave info uncached on transient RPC failure so subsequent loadInfo() calls can retry while callers fail closed.
        return DISABLED_REMOTE_STORAGE_INFO;
      }
    })();

    this.inFlightInfoRequest = requestPromise;
    try {
      return await requestPromise;
    } finally {
      if (this.inFlightInfoRequest === requestPromise) {
        this.inFlightInfoRequest = null;
      }
    }
  }

  /**
   * Lists folders and .khi inspection files within a remote storage folder.
   */
  public async listEntries(
    request: RemoteStorageListRequest = {},
  ): Promise<RemoteStorageListResponse> {
    try {
      const res = await this.client.listRemoteEntries({
        folderId: request.folderId ?? '',
        query: request.query ?? '',
        pageToken: request.pageToken ?? '',
        pageSize: request.pageSize ?? 0,
        parameters: toRequestParameters(request.parameters),
      });
      return {
        currentFolderId: res.currentFolderId,
        currentFolderName: res.currentFolderName,
        rootFolderId: res.rootFolderId,
        breadcrumbs: res.breadcrumbs.map((crumb) => ({
          folderId: crumb.folderId,
          name: crumb.name,
        })),
        entries: res.entries.map(toEntryViewModel),
        nextPageToken: res.nextPageToken,
        currentFolderWebUrl: res.currentFolderWebUrl,
      };
    } catch (err) {
      throw classifyRemoteStorageError(err);
    }
  }

  /**
   * Imports a .khi inspection archive from remote storage, forwarding streamed progress updates and returning the registered metadata.
   */
  public async importInspection(
    request: RemoteStorageImportRequest,
    onProgress?: (progress: RemoteTransferProgressViewModel) => void,
    signal?: AbortSignal,
  ): Promise<RemoteStorageImportResult> {
    let finalResult: RemoteStorageImportResult | null = null;
    try {
      const stream = this.client.importRemoteInspection(
        {
          entryId: request.entryId ?? '',
          uri: request.uri ?? '',
          parameters: toRequestParameters(request.parameters),
        },
        { signal },
      );
      for await (const res of stream) {
        if (res.payload.case === 'progress') {
          onProgress?.(toTransferProgressViewModel(res.payload.value));
        } else if (res.payload.case === 'result') {
          const val = res.payload.value;
          finalResult = {
            inspectionId: val.inspectionId,
            inspectionName: val.inspectionName,
            fileSizeBytes: Number(val.fileSizeBytes),
            sourceEntry: val.sourceEntry
              ? toEntryViewModel(val.sourceEntry)
              : null,
          };
        }
      }
    } catch (err) {
      throw classifyRemoteStorageError(err, signal);
    }

    if (signal?.aborted) {
      throw new RemoteStorageClientError(
        RemoteStorageErrorKind.Canceled,
        'Remote storage import was canceled.',
      );
    }
    if (!finalResult) {
      throw new RemoteStorageClientError(
        RemoteStorageErrorKind.Unknown,
        'Remote storage import stream ended without a final result.',
      );
    }
    return finalResult;
  }

  /**
   * Saves a completed local .khi inspection archive to remote storage, forwarding progress updates and classifying conflict and scope errors.
   */
  public async saveInspection(
    request: RemoteStorageSaveRequest,
    onProgress?: (progress: RemoteTransferProgressViewModel) => void,
    signal?: AbortSignal,
  ): Promise<RemoteStorageSaveResult> {
    let finalResult: RemoteStorageSaveResult | null = null;
    try {
      const stream = this.client.saveInspectionToRemote(
        {
          inspectionId: request.inspectionId,
          folderId: request.folderId ?? '',
          fileName: request.fileName ?? '',
          conflictPolicy:
            request.conflictPolicy ?? RemoteSaveConflictPolicy.FAIL,
          parameters: toRequestParameters(request.parameters),
        },
        { signal },
      );
      for await (const res of stream) {
        if (res.payload.case === 'progress') {
          onProgress?.(toTransferProgressViewModel(res.payload.value));
        } else if (res.payload.case === 'result') {
          const val = res.payload.value;
          finalResult = {
            savedEntry: val.savedEntry
              ? toEntryViewModel(val.savedEntry)
              : null,
            overwritten: val.overwritten,
          };
        }
      }
    } catch (err) {
      throw classifyRemoteStorageError(err, signal);
    }

    if (signal?.aborted) {
      throw new RemoteStorageClientError(
        RemoteStorageErrorKind.Canceled,
        'Remote storage save was canceled.',
      );
    }
    if (!finalResult) {
      throw new RemoteStorageClientError(
        RemoteStorageErrorKind.Unknown,
        'Remote storage save stream ended without a final result.',
      );
    }
    return finalResult;
  }
}
