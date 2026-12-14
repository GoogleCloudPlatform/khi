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

import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { TimestampSchema } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import {
  GetRemoteStorageInfoResponseSchema,
  ImportRemoteInspectionResponse,
  ImportRemoteInspectionResponseSchema,
  ImportRemoteInspectionResultSchema,
  ListRemoteEntriesResponseSchema,
  RemoteSaveConflictPolicy,
  RemoteStorageBreadcrumbSchema,
  RemoteStorageCapabilitiesSchema,
  RemoteStorageEntryKind,
  RemoteStorageEntrySchema,
  RemoteStorageParameterSpecSchema,
  RemoteTransferProgressSchema,
  SaveInspectionToRemoteResponse,
  SaveInspectionToRemoteResponseSchema,
  SaveInspectionToRemoteResultSchema,
} from 'src/app/generated/api/v1/remote_storage_pb';
import { ConnectClientService } from 'src/app/services/api/connect-client.service';
import {
  REMOTE_STORAGE_ERROR_METADATA_HEADER,
  REMOTE_STORAGE_OUT_OF_SCOPE_METADATA_VALUE,
} from 'src/app/services/api/legacy-polling.interceptor';
import {
  classifyRemoteStorageError,
  RemoteStorageCapabilitiesViewModel,
  RemoteStorageClientError,
  RemoteStorageClientService,
  RemoteStorageErrorKind,
  RemoteStorageImportRequest,
  RemoteStorageImportResult,
  RemoteStorageListRequest,
  RemoteStorageSaveRequest,
  RemoteStorageSaveResult,
  RemoteTransferProgressViewModel,
  sanitizeRemoteStorageIconUrl,
} from 'src/app/services/api/remote-storage-client.service';

async function* streamFromArray<T>(items: readonly T[]): AsyncIterable<T> {
  for (const item of items) {
    yield item;
  }
}

describe('RemoteStorageClientService', () => {
  let service: RemoteStorageClientService;
  let mockRemoteStorageClient: {
    getRemoteStorageInfo: jasmine.Spy;
    listRemoteEntries: jasmine.Spy;
    importRemoteInspection: jasmine.Spy;
    saveInspectionToRemote: jasmine.Spy;
  };

  beforeEach(() => {
    mockRemoteStorageClient = {
      getRemoteStorageInfo: jasmine.createSpy('getRemoteStorageInfo'),
      listRemoteEntries: jasmine.createSpy('listRemoteEntries'),
      importRemoteInspection: jasmine.createSpy('importRemoteInspection'),
      saveInspectionToRemote: jasmine.createSpy('saveInspectionToRemote'),
    };

    TestBed.configureTestingModule({
      providers: [
        RemoteStorageClientService,
        {
          provide: ConnectClientService,
          useValue: {
            remoteStorageClient: mockRemoteStorageClient,
          },
        },
      ],
    });
    service = TestBed.inject(RemoteStorageClientService);
  });

  // Verifies loadInfo populates reactive signals from an enabled backend response and caches it.
  it('loads and caches remote storage info into signals', async () => {
    mockRemoteStorageClient.getRemoteStorageInfo.and.resolveTo(
      create(GetRemoteStorageInfoResponseSchema, {
        enabled: true,
        displayName: 'Cloud Archive',
        description: 'Shared archive bucket',
        icon: 'assets/icons/google_drive.svg',
        capabilities: create(RemoteStorageCapabilitiesSchema, {
          canList: true,
          canImport: true,
          canSave: true,
          supportsFolders: true,
          supportsOverwrite: false,
          supportsUriLookup: true,
        }),
        parameterSpecs: [
          create(RemoteStorageParameterSpecSchema, {
            key: 'bucket',
            label: 'Bucket Name',
            description: 'Target storage bucket',
            placeholder: 'my-bucket',
            required: true,
            defaultValue: 'default-bucket',
          }),
        ],
      }),
    );

    const first = await service.loadInfo();
    const second = await service.loadInfo();

    expect(mockRemoteStorageClient.getRemoteStorageInfo).toHaveBeenCalledTimes(
      1,
    );
    expect(first).toEqual(second);
    expect(service.enabled()).toBeTrue();
    expect(service.displayName()).toBe('Cloud Archive');
    expect(service.icon()).toBe('assets/icons/google_drive.svg');
    const expectedCapabilities: RemoteStorageCapabilitiesViewModel = {
      canList: true,
      canImport: true,
      canSave: true,
      supportsFolders: true,
      supportsOverwrite: false,
      supportsUriLookup: true,
    };
    expect(service.capabilities()).toEqual(expectedCapabilities);
    expect(service.parameterSpecs()).toEqual([
      {
        key: 'bucket',
        label: 'Bucket Name',
        description: 'Target storage bucket',
        placeholder: 'my-bucket',
        required: true,
        defaultValue: 'default-bucket',
      },
    ]);
  });

  // Verifies sanitizeRemoteStorageIconUrl allows KHI icon assets and base64 image data URIs while rejecting unsafe values.
  it('sanitizes remote storage icon URLs with a strict allowlist', () => {
    const validSvgDataUri = 'data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=';
    const validPngDataUri = 'data:image/png;base64,iVBORw0KGgo=';

    expect(
      sanitizeRemoteStorageIconUrl('  assets/icons/google_drive.svg  '),
    ).toBe('assets/icons/google_drive.svg');
    expect(sanitizeRemoteStorageIconUrl('assets/icons/custom.webp')).toBe(
      'assets/icons/custom.webp',
    );
    expect(sanitizeRemoteStorageIconUrl(validSvgDataUri)).toBe(validSvgDataUri);
    expect(sanitizeRemoteStorageIconUrl(validPngDataUri)).toBe(validPngDataUri);
    expect(sanitizeRemoteStorageIconUrl('   ')).toBe('');
    expect(sanitizeRemoteStorageIconUrl('assets/icons/../secret.svg')).toBe('');
    expect(sanitizeRemoteStorageIconUrl('https://evil.example/icon.svg')).toBe(
      '',
    );
    expect(sanitizeRemoteStorageIconUrl('javascript:alert(1)')).toBe('');
    expect(
      sanitizeRemoteStorageIconUrl('data:text/html;base64,PHNjcmlwdD4='),
    ).toBe('');
  });

  // Verifies concurrent loadInfo calls share a single in-flight RPC request.
  it('deduplicates concurrent loadInfo calls', async () => {
    let resolveRpc!: (
      value: ReturnType<
        typeof create<typeof GetRemoteStorageInfoResponseSchema>
      >,
    ) => void;
    mockRemoteStorageClient.getRemoteStorageInfo.and.returnValue(
      new Promise((resolve) => {
        resolveRpc = resolve;
      }),
    );

    const promiseA = service.loadInfo();
    const promiseB = service.loadInfo();
    resolveRpc(
      create(GetRemoteStorageInfoResponseSchema, {
        enabled: true,
        displayName: 'Shared Drive',
      }),
    );
    const [resultA, resultB] = await Promise.all([promiseA, promiseB]);

    expect(mockRemoteStorageClient.getRemoteStorageInfo).toHaveBeenCalledTimes(
      1,
    );
    expect(resultA.displayName).toBe('Shared Drive');
    expect(resultB.displayName).toBe('Shared Drive');
  });

  // Verifies loadInfo(true) bypasses the cached info and fetches fresh metadata from the server.
  it('refreshes info when forceRefresh is true', async () => {
    mockRemoteStorageClient.getRemoteStorageInfo.and.returnValues(
      Promise.resolve(
        create(GetRemoteStorageInfoResponseSchema, {
          enabled: false,
        }),
      ),
      Promise.resolve(
        create(GetRemoteStorageInfoResponseSchema, {
          enabled: true,
          displayName: 'Updated Storage',
        }),
      ),
    );

    const initial = await service.loadInfo();
    const refreshed = await service.loadInfo(true);

    expect(mockRemoteStorageClient.getRemoteStorageInfo).toHaveBeenCalledTimes(
      2,
    );
    expect(initial.enabled).toBeFalse();
    expect(refreshed.enabled).toBeTrue();
    expect(service.displayName()).toBe('Updated Storage');
  });

  // Verifies loadInfo fails closed on transient RPC failure without poisoning the cache so subsequent calls can recover.
  it('fails closed to disabled info when getRemoteStorageInfo throws', async () => {
    mockRemoteStorageClient.getRemoteStorageInfo.and.returnValues(
      Promise.reject(new ConnectError('unavailable', Code.Unavailable)),
      Promise.resolve(
        create(GetRemoteStorageInfoResponseSchema, {
          enabled: true,
          displayName: 'Recovered Storage',
          capabilities: create(RemoteStorageCapabilitiesSchema, {
            canImport: true,
          }),
        }),
      ),
    );

    const failedInfo = await service.loadInfo();

    expect(failedInfo.enabled).toBeFalse();
    expect(failedInfo.displayName).toBe('');
    expect(service.info()).toBeNull();
    expect(service.enabled()).toBeFalse();
    expect(service.capabilities().canImport).toBeFalse();
    expect(service.capabilities().canSave).toBeFalse();

    const recoveredInfo = await service.loadInfo();

    expect(mockRemoteStorageClient.getRemoteStorageInfo).toHaveBeenCalledTimes(
      2,
    );
    expect(recoveredInfo.enabled).toBeTrue();
    expect(recoveredInfo.displayName).toBe('Recovered Storage');
    expect(service.enabled()).toBeTrue();
    expect(service.capabilities().canImport).toBeTrue();
  });

  // Verifies listEntries forwards request fields and converts timestamps, sizes, and breadcrumbs.
  it('lists remote entries and converts proto fields to view models', async () => {
    mockRemoteStorageClient.listRemoteEntries.and.resolveTo(
      create(ListRemoteEntriesResponseSchema, {
        currentFolderId: 'sub-1',
        currentFolderName: 'Incidents',
        rootFolderId: 'root',
        currentFolderWebUrl: 'https://storage.example.com/folders/sub-1',
        nextPageToken: 'page-2',
        breadcrumbs: [
          create(RemoteStorageBreadcrumbSchema, {
            folderId: 'root',
            name: 'Root',
          }),
          create(RemoteStorageBreadcrumbSchema, {
            folderId: 'sub-1',
            name: 'Incidents',
          }),
        ],
        entries: [
          create(RemoteStorageEntrySchema, {
            id: 'folder-2',
            name: '2026-12',
            kind: RemoteStorageEntryKind.FOLDER,
            sizeBytes: 0n,
            parentFolderId: 'sub-1',
          }),
          create(RemoteStorageEntrySchema, {
            id: 'file-1',
            name: 'cluster-a.khi',
            kind: RemoteStorageEntryKind.INSPECTION_FILE,
            sizeBytes: 2048n,
            modifiedTime: create(TimestampSchema, {
              seconds: 1700000000n,
              nanos: 500000000,
            }),
            webUrl: 'https://storage.example.com/files/file-1',
            parentFolderId: 'sub-1',
          }),
        ],
      }),
    );

    const listRequest: RemoteStorageListRequest = {
      folderId: 'sub-1',
      query: 'cluster',
      pageToken: 'page-1',
      pageSize: 25,
      parameters: { bucket: 'logs' },
    };
    const result = await service.listEntries(listRequest);

    expect(mockRemoteStorageClient.listRemoteEntries).toHaveBeenCalledWith({
      folderId: 'sub-1',
      query: 'cluster',
      pageToken: 'page-1',
      pageSize: 25,
      parameters: { bucket: 'logs' },
    });
    expect(result).toEqual({
      currentFolderId: 'sub-1',
      currentFolderName: 'Incidents',
      rootFolderId: 'root',
      currentFolderWebUrl: 'https://storage.example.com/folders/sub-1',
      nextPageToken: 'page-2',
      breadcrumbs: [
        { folderId: 'root', name: 'Root' },
        { folderId: 'sub-1', name: 'Incidents' },
      ],
      entries: [
        {
          id: 'folder-2',
          name: '2026-12',
          kind: RemoteStorageEntryKind.FOLDER,
          sizeBytes: 0,
          modifiedTimeMs: null,
          webUrl: '',
          parentFolderId: 'sub-1',
        },
        {
          id: 'file-1',
          name: 'cluster-a.khi',
          kind: RemoteStorageEntryKind.INSPECTION_FILE,
          sizeBytes: 2048,
          modifiedTimeMs: 1700000000500,
          webUrl: 'https://storage.example.com/files/file-1',
          parentFolderId: 'sub-1',
        },
      ],
    });
  });

  // Verifies listEntries classifies an out-of-scope PermissionDenied error into OutOfScope.
  it('classifies out-of-scope listEntries errors cleanly', async () => {
    mockRemoteStorageClient.listRemoteEntries.and.rejectWith(
      new ConnectError(
        'remote storage target is out of scope: folder outside root',
        Code.PermissionDenied,
      ),
    );

    let caught: unknown = null;
    try {
      await service.listEntries({ folderId: 'outside' });
    } catch (err) {
      caught = err;
    }

    expect(caught instanceof RemoteStorageClientError).toBeTrue();
    const clientErr = caught as RemoteStorageClientError;
    expect(clientErr.kind).toBe(RemoteStorageErrorKind.OutOfScope);
    expect(clientErr.message).toContain('out of scope');
  });

  // Verifies importInspection forwards progress events and returns final inspection metadata.
  it('streams importInspection progress and returns final metadata', async () => {
    const responses: ImportRemoteInspectionResponse[] = [
      create(ImportRemoteInspectionResponseSchema, {
        payload: {
          case: 'progress',
          value: create(RemoteTransferProgressSchema, {
            progressPercentage: 50,
            bytesTransferred: 512n,
            totalBytes: 1024n,
            message: 'Downloading...',
          }),
        },
      }),
      create(ImportRemoteInspectionResponseSchema, {
        payload: {
          case: 'result',
          value: create(ImportRemoteInspectionResultSchema, {
            inspectionId: 'insp-123',
            inspectionName: 'Production Cluster',
            fileSizeBytes: 1024n,
            sourceEntry: create(RemoteStorageEntrySchema, {
              id: 'entry-9',
              name: 'prod.khi',
              kind: RemoteStorageEntryKind.INSPECTION_FILE,
              sizeBytes: 1024n,
            }),
          }),
        },
      }),
    ];
    mockRemoteStorageClient.importRemoteInspection.and.returnValue(
      streamFromArray(responses),
    );
    const progressEvents: RemoteTransferProgressViewModel[] = [];
    const abortCtrl = new AbortController();

    const importRequest: RemoteStorageImportRequest = {
      uri: 'remote://bucket/prod.khi',
      parameters: { region: 'us' },
    };
    const result: RemoteStorageImportResult = await service.importInspection(
      importRequest,
      (p) => progressEvents.push(p),
      abortCtrl.signal,
    );

    expect(mockRemoteStorageClient.importRemoteInspection).toHaveBeenCalledWith(
      {
        entryId: '',
        uri: 'remote://bucket/prod.khi',
        parameters: { region: 'us' },
      },
      { signal: abortCtrl.signal },
    );
    expect(progressEvents).toEqual([
      {
        progressPercentage: 50,
        bytesTransferred: 512,
        totalBytes: 1024,
        message: 'Downloading...',
      },
    ]);
    expect(result).toEqual({
      inspectionId: 'insp-123',
      inspectionName: 'Production Cluster',
      fileSizeBytes: 1024,
      sourceEntry: {
        id: 'entry-9',
        name: 'prod.khi',
        kind: RemoteStorageEntryKind.INSPECTION_FILE,
        sizeBytes: 1024,
        modifiedTimeMs: null,
        webUrl: '',
        parentFolderId: '',
      },
    });
  });

  // Verifies importInspection reports Canceled when the abort signal fires before a result arrives.
  it('classifies aborted importInspection stream as Canceled', async () => {
    const abortCtrl = new AbortController();
    mockRemoteStorageClient.importRemoteInspection.and.returnValue(
      (async function* () {
        yield create(ImportRemoteInspectionResponseSchema, {
          payload: {
            case: 'progress',
            value: create(RemoteTransferProgressSchema, {
              progressPercentage: 10,
              message: 'Starting...',
            }),
          },
        });
        abortCtrl.abort();
      })(),
    );

    let caught: unknown = null;
    try {
      await service.importInspection(
        { entryId: 'entry-1' },
        undefined,
        abortCtrl.signal,
      );
    } catch (err) {
      caught = err;
    }

    expect(caught instanceof RemoteStorageClientError).toBeTrue();
    expect((caught as RemoteStorageClientError).kind).toBe(
      RemoteStorageErrorKind.Canceled,
    );
  });

  // Verifies importInspection throws Unknown error when stream ends without a final result.
  it('throws Unknown error when importInspection stream ends without a result', async () => {
    mockRemoteStorageClient.importRemoteInspection.and.returnValue(
      streamFromArray<ImportRemoteInspectionResponse>([]),
    );

    let caught: unknown = null;
    try {
      await service.importInspection({ entryId: 'entry-empty' });
    } catch (err) {
      caught = err;
    }

    expect(caught instanceof RemoteStorageClientError).toBeTrue();
    expect((caught as RemoteStorageClientError).kind).toBe(
      RemoteStorageErrorKind.Unknown,
    );
  });

  // Verifies saveInspection defaults conflict policy to FAIL, streams progress, and returns result metadata.
  it('streams saveInspection progress and returns saved entry metadata', async () => {
    const responses: SaveInspectionToRemoteResponse[] = [
      create(SaveInspectionToRemoteResponseSchema, {
        payload: {
          case: 'progress',
          value: create(RemoteTransferProgressSchema, {
            progressPercentage: 75,
            bytesTransferred: 750n,
            totalBytes: 1000n,
            message: 'Uploading...',
          }),
        },
      }),
      create(SaveInspectionToRemoteResponseSchema, {
        payload: {
          case: 'result',
          value: create(SaveInspectionToRemoteResultSchema, {
            savedEntry: create(RemoteStorageEntrySchema, {
              id: 'saved-1',
              name: 'export.khi',
              kind: RemoteStorageEntryKind.INSPECTION_FILE,
              sizeBytes: 1000n,
            }),
            overwritten: false,
          }),
        },
      }),
    ];
    mockRemoteStorageClient.saveInspectionToRemote.and.returnValue(
      streamFromArray(responses),
    );
    const progressEvents: RemoteTransferProgressViewModel[] = [];

    const saveRequest: RemoteStorageSaveRequest = {
      inspectionId: 'insp-1',
      folderId: 'folder-1',
      fileName: 'export.khi',
    };
    const result: RemoteStorageSaveResult = await service.saveInspection(
      saveRequest,
      (p) => progressEvents.push(p),
    );

    expect(mockRemoteStorageClient.saveInspectionToRemote).toHaveBeenCalledWith(
      {
        inspectionId: 'insp-1',
        folderId: 'folder-1',
        fileName: 'export.khi',
        conflictPolicy: RemoteSaveConflictPolicy.FAIL,
        parameters: {},
      },
      { signal: undefined },
    );
    expect(progressEvents.length).toBe(1);
    expect(result).toEqual({
      savedEntry: {
        id: 'saved-1',
        name: 'export.khi',
        kind: RemoteStorageEntryKind.INSPECTION_FILE,
        sizeBytes: 1000,
        modifiedTimeMs: null,
        webUrl: '',
        parentFolderId: '',
      },
      overwritten: false,
    });
  });

  // Verifies saveInspection classifies AlreadyExists conflicts into RemoteStorageErrorKind.AlreadyExists.
  it('classifies saveInspection AlreadyExists errors cleanly', async () => {
    mockRemoteStorageClient.saveInspectionToRemote.and.returnValue(
      (async function* (): AsyncIterable<SaveInspectionToRemoteResponse> {
        throw new ConnectError(
          'remote storage entry already exists',
          Code.AlreadyExists,
        );
      })(),
    );

    let caught: unknown = null;
    try {
      await service.saveInspection({
        inspectionId: 'insp-1',
        fileName: 'dup.khi',
      });
    } catch (err) {
      caught = err;
    }

    expect(caught instanceof RemoteStorageClientError).toBeTrue();
    const clientErr = caught as RemoteStorageClientError;
    expect(clientErr.kind).toBe(RemoteStorageErrorKind.AlreadyExists);
    expect(clientErr.message).toBe('remote storage entry already exists');
  });

  // Verifies saveInspection reports Canceled when aborted before emitting a result and Unknown when empty.
  it('handles canceled and empty saveInspection streams cleanly', async () => {
    const abortCtrl = new AbortController();
    abortCtrl.abort();
    mockRemoteStorageClient.saveInspectionToRemote.and.returnValue(
      streamFromArray<SaveInspectionToRemoteResponse>([]),
    );

    let canceledErr: unknown = null;
    try {
      await service.saveInspection(
        { inspectionId: 'insp-1' },
        undefined,
        abortCtrl.signal,
      );
    } catch (err) {
      canceledErr = err;
    }

    mockRemoteStorageClient.saveInspectionToRemote.and.returnValue(
      streamFromArray<SaveInspectionToRemoteResponse>([]),
    );
    let emptyErr: unknown = null;
    try {
      await service.saveInspection({ inspectionId: 'insp-1' });
    } catch (err) {
      emptyErr = err;
    }

    expect((canceledErr as RemoteStorageClientError).kind).toBe(
      RemoteStorageErrorKind.Canceled,
    );
    expect((emptyErr as RemoteStorageClientError).kind).toBe(
      RemoteStorageErrorKind.Unknown,
    );
  });

  // Verifies classifyRemoteStorageError maps every ConnectError code, metadata header, AbortError, and fallback value.
  it('classifies ConnectError codes, out-of-scope metadata, AbortError, and generic errors', () => {
    const existing = new RemoteStorageClientError(
      RemoteStorageErrorKind.NotFound,
      'already classified',
    );
    const outOfScopeByHeader = new ConnectError(
      'forbidden folder',
      Code.PermissionDenied,
      {
        [REMOTE_STORAGE_ERROR_METADATA_HEADER]:
          REMOTE_STORAGE_OUT_OF_SCOPE_METADATA_VALUE,
      },
    );

    expect(classifyRemoteStorageError(existing)).toBe(existing);
    expect(classifyRemoteStorageError(outOfScopeByHeader).kind).toBe(
      RemoteStorageErrorKind.OutOfScope,
    );
    expect(
      classifyRemoteStorageError(
        new ConnectError('denied', Code.PermissionDenied),
      ).kind,
    ).toBe(RemoteStorageErrorKind.PermissionDenied);
    expect(
      classifyRemoteStorageError(
        new ConnectError('auth needed', Code.Unauthenticated),
      ).kind,
    ).toBe(RemoteStorageErrorKind.Unauthenticated);
    expect(
      classifyRemoteStorageError(new ConnectError('missing', Code.NotFound))
        .kind,
    ).toBe(RemoteStorageErrorKind.NotFound);
    expect(
      classifyRemoteStorageError(
        new ConnectError('bad arg', Code.InvalidArgument),
      ).kind,
    ).toBe(RemoteStorageErrorKind.InvalidArgument);
    expect(
      classifyRemoteStorageError(
        new ConnectError('disabled', Code.FailedPrecondition),
      ).kind,
    ).toBe(RemoteStorageErrorKind.FailedPrecondition);
    expect(
      classifyRemoteStorageError(new ConnectError('canceled', Code.Canceled))
        .kind,
    ).toBe(RemoteStorageErrorKind.Canceled);
    expect(
      classifyRemoteStorageError(new ConnectError('boom', Code.Internal)).kind,
    ).toBe(RemoteStorageErrorKind.Unknown);
    expect(
      classifyRemoteStorageError(new DOMException('aborted', 'AbortError'))
        .kind,
    ).toBe(RemoteStorageErrorKind.Canceled);
    expect(classifyRemoteStorageError(new Error('plain failure')).kind).toBe(
      RemoteStorageErrorKind.Unknown,
    );
    expect(classifyRemoteStorageError('raw string error').message).toBe(
      'raw string error',
    );
  });

  // Verifies listEntries with omitted arguments uses default empty fields.
  it('applies default empty request fields when listEntries is called without arguments', async () => {
    mockRemoteStorageClient.listRemoteEntries.and.resolveTo(
      create(ListRemoteEntriesResponseSchema, {}),
    );

    const result = await service.listEntries();

    expect(mockRemoteStorageClient.listRemoteEntries).toHaveBeenCalledWith({
      folderId: '',
      query: '',
      pageToken: '',
      pageSize: 0,
      parameters: {},
    });
    expect(result.entries).toEqual([]);
  });

  // Verifies importInspection handles omitted sourceEntry and classifies stream exceptions.
  it('returns null sourceEntry when omitted and classifies importInspection stream errors', async () => {
    mockRemoteStorageClient.importRemoteInspection.and.returnValue(
      streamFromArray<ImportRemoteInspectionResponse>([
        create(ImportRemoteInspectionResponseSchema, {
          payload: {
            case: 'result',
            value: create(ImportRemoteInspectionResultSchema, {
              inspectionId: 'insp-no-source',
              inspectionName: 'No Source',
              fileSizeBytes: 512n,
            }),
          },
        }),
      ]),
    );

    const noSourceResult = await service.importInspection({
      entryId: 'entry-1',
    });

    mockRemoteStorageClient.importRemoteInspection.and.returnValue(
      (async function* (): AsyncIterable<ImportRemoteInspectionResponse> {
        throw new ConnectError('missing entry', Code.NotFound);
      })(),
    );
    let caught: unknown = null;
    try {
      await service.importInspection({ entryId: 'entry-missing' });
    } catch (err) {
      caught = err;
    }

    expect(noSourceResult.sourceEntry).toBeNull();
    expect((caught as RemoteStorageClientError).kind).toBe(
      RemoteStorageErrorKind.NotFound,
    );
  });

  // Verifies saveInspection handles omitted savedEntry and classifyRemoteStorageError supplies a default canceled message.
  it('returns null savedEntry when omitted and uses fallback message for blank aborted errors', async () => {
    mockRemoteStorageClient.saveInspectionToRemote.and.returnValue(
      streamFromArray<SaveInspectionToRemoteResponse>([
        create(SaveInspectionToRemoteResponseSchema, {
          payload: {
            case: 'result',
            value: create(SaveInspectionToRemoteResultSchema, {
              overwritten: false,
            }),
          },
        }),
      ]),
    );
    const abortCtrl = new AbortController();
    abortCtrl.abort();

    const saveResult = await service.saveInspection({
      inspectionId: 'insp-1',
    });
    const canceledErr = classifyRemoteStorageError(
      new Error(''),
      abortCtrl.signal,
    );

    expect(saveResult.savedEntry).toBeNull();
    expect(canceledErr.kind).toBe(RemoteStorageErrorKind.Canceled);
    expect(canceledErr.message).toBe('Remote storage operation was canceled.');
  });
});
