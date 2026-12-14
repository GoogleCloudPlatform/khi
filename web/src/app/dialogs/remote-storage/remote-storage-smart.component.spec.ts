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

import { computed, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import {
  MAT_DIALOG_DATA,
  MatDialog,
  MatDialogRef,
} from '@angular/material/dialog';
import { MatIconTestingModule } from '@angular/material/icon/testing';
import { By } from '@angular/platform-browser';
import { RemoteStorageLayoutComponent } from 'src/app/dialogs/remote-storage/components/remote-storage-layout.component';
import {
  openRemoteStorageDialog,
  RemoteStorageSmartComponent,
} from 'src/app/dialogs/remote-storage/remote-storage-smart.component';
import {
  RemoteStorageDialogData,
  RemoteStorageDialogMode,
  RemoteStorageDialogResult,
  RemoteStorageTransferPhase,
} from 'src/app/dialogs/remote-storage/types/remote-storage-dialog.types';
import {
  RemoteSaveConflictPolicy,
  RemoteStorageEntryKind,
} from 'src/app/generated/api/v1/remote_storage_pb';
import {
  RemoteStorageClientError,
  RemoteStorageClientService,
  RemoteStorageEntryViewModel,
  RemoteStorageErrorKind,
  RemoteStorageInfoViewModel,
  RemoteStorageListResponse,
  RemoteTransferProgressViewModel,
} from 'src/app/services/api/remote-storage-client.service';

describe('RemoteStorageSmartComponent', () => {
  let mockInfoSignal: ReturnType<
    typeof signal<RemoteStorageInfoViewModel | null>
  >;
  let mockClient: {
    info: ReturnType<typeof signal<RemoteStorageInfoViewModel | null>>;
    enabled: ReturnType<typeof computed<boolean>>;
    displayName: ReturnType<typeof computed<string>>;
    icon: ReturnType<typeof computed<string>>;
    capabilities: ReturnType<
      typeof computed<RemoteStorageInfoViewModel['capabilities']>
    >;
    parameterSpecs: ReturnType<
      typeof computed<RemoteStorageInfoViewModel['parameterSpecs']>
    >;
    loadInfo: jasmine.Spy;
    listEntries: jasmine.Spy;
    importInspection: jasmine.Spy;
    saveInspection: jasmine.Spy;
  };
  let mockDialogRef: jasmine.SpyObj<
    MatDialogRef<RemoteStorageSmartComponent, RemoteStorageDialogResult | null>
  >;

  const defaultInfo: RemoteStorageInfoViewModel = {
    enabled: true,
    displayName: 'Shared Archive',
    description: 'Team inspection archives',
    icon: 'assets/icons/google_drive.svg',
    capabilities: {
      canList: true,
      canImport: true,
      canSave: true,
      supportsFolders: true,
      supportsOverwrite: true,
      supportsUriLookup: true,
    },
    parameterSpecs: [],
  };

  const folderEntry: RemoteStorageEntryViewModel = {
    id: 'folder-incidents',
    name: 'incidents',
    kind: RemoteStorageEntryKind.FOLDER,
    sizeBytes: 0,
    modifiedTimeMs: null,
    webUrl: '',
    parentFolderId: 'root',
  };

  const fileEntry: RemoteStorageEntryViewModel = {
    id: 'file-1',
    name: 'cluster-prod.khi',
    kind: RemoteStorageEntryKind.INSPECTION_FILE,
    sizeBytes: 4096,
    modifiedTimeMs: 1700000000000,
    webUrl: 'https://storage.example.com/files/file-1',
    parentFolderId: 'root',
  };

  const rootListResponse: RemoteStorageListResponse = {
    currentFolderId: 'root',
    currentFolderName: 'Root',
    rootFolderId: 'root',
    breadcrumbs: [{ folderId: 'root', name: 'Root' }],
    entries: [folderEntry, fileEntry],
    nextPageToken: 'page-2',
    currentFolderWebUrl: 'https://storage.example.com/folders/root',
  };

  async function flushMicrotasks(): Promise<void> {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  }

  async function setupComponent(
    data: RemoteStorageDialogData,
    info: RemoteStorageInfoViewModel = defaultInfo,
  ): Promise<{
    fixture: ComponentFixture<RemoteStorageSmartComponent>;
    layout: RemoteStorageLayoutComponent;
  }> {
    mockInfoSignal = signal<RemoteStorageInfoViewModel | null>(info);
    mockClient = {
      info: mockInfoSignal,
      enabled: computed(() => mockInfoSignal()?.enabled ?? false),
      displayName: computed(() => mockInfoSignal()?.displayName ?? ''),
      icon: computed(() => mockInfoSignal()?.icon ?? ''),
      capabilities: computed(
        () => mockInfoSignal()?.capabilities ?? defaultInfo.capabilities,
      ),
      parameterSpecs: computed(() => mockInfoSignal()?.parameterSpecs ?? []),
      loadInfo: jasmine.createSpy('loadInfo').and.callFake(async () => {
        mockInfoSignal.set(info);
        return info;
      }),
      listEntries: jasmine
        .createSpy('listEntries')
        .and.resolveTo(rootListResponse),
      importInspection: jasmine.createSpy('importInspection'),
      saveInspection: jasmine.createSpy('saveInspection'),
    };
    mockDialogRef = jasmine.createSpyObj<
      MatDialogRef<
        RemoteStorageSmartComponent,
        RemoteStorageDialogResult | null
      >
    >('MatDialogRef', ['close']);

    await TestBed.configureTestingModule({
      imports: [RemoteStorageSmartComponent, MatIconTestingModule],
      providers: [
        { provide: RemoteStorageClientService, useValue: mockClient },
        { provide: MatDialogRef, useValue: mockDialogRef },
        { provide: MAT_DIALOG_DATA, useValue: data },
      ],
    }).compileComponents();

    const fixture = TestBed.createComponent(RemoteStorageSmartComponent);
    fixture.detectChanges();
    await flushMicrotasks();
    fixture.detectChanges();

    const layout = fixture.debugElement.query(
      By.directive(RemoteStorageLayoutComponent),
    ).componentInstance as RemoteStorageLayoutComponent;
    return { fixture, layout };
  }

  // Verifies Open mode loads backend info and initial root listing into the layout component.
  it('loads info and root entries on init in Open mode', async () => {
    const { layout } = await setupComponent({
      mode: RemoteStorageDialogMode.Open,
    });

    expect(mockClient.loadInfo).toHaveBeenCalledTimes(1);
    expect(mockClient.listEntries).toHaveBeenCalledWith({
      folderId: '',
      query: '',
      pageToken: '',
      parameters: {},
    });
    expect(layout.displayName()).toBe('Shared Archive');
    expect(layout.entries()).toEqual([folderEntry, fileEntry]);
    expect(layout.hasMoreEntries()).toBeTrue();
    expect(layout.currentFolderWebUrl()).toBe(
      'https://storage.example.com/folders/root',
    );
  });

  // Verifies double-clicking a folder navigates into it and Load More appends paginated entries.
  it('navigates folders on double-click and appends entries on loadMore', async () => {
    const { fixture, layout } = await setupComponent({
      mode: RemoteStorageDialogMode.Open,
    });
    const secondPageFile: RemoteStorageEntryViewModel = {
      ...fileEntry,
      id: 'file-2',
      name: 'cluster-staging.khi',
    };
    mockClient.listEntries.and.returnValues(
      Promise.resolve({
        ...rootListResponse,
        entries: [secondPageFile],
        nextPageToken: '',
      }),
      Promise.resolve({
        currentFolderId: 'folder-incidents',
        currentFolderName: 'incidents',
        rootFolderId: 'root',
        breadcrumbs: [
          { folderId: 'root', name: 'Root' },
          { folderId: 'folder-incidents', name: 'incidents' },
        ],
        entries: [],
        nextPageToken: '',
        currentFolderWebUrl: '',
      }),
    );

    layout.loadMore.emit();
    await flushMicrotasks();
    fixture.detectChanges();
    const afterLoadMore = layout.entries().map((e) => e.id);

    layout.entryDoubleClick.emit(folderEntry);
    await flushMicrotasks();
    fixture.detectChanges();

    expect(afterLoadMore).toEqual(['folder-incidents', 'file-1', 'file-2']);
    expect(mockClient.listEntries).toHaveBeenCalledWith({
      folderId: 'root',
      query: '',
      pageToken: 'page-2',
      parameters: {},
    });
    expect(mockClient.listEntries).toHaveBeenCalledWith({
      folderId: 'folder-incidents',
      query: '',
      pageToken: '',
      parameters: {},
    });
    expect(layout.breadcrumbs().length).toBe(2);
  });

  // Verifies required parameters block initial listing until filled and submitted via Apply.
  it('validates required parameters before listing and reloads once supplied', async () => {
    const infoWithParams: RemoteStorageInfoViewModel = {
      ...defaultInfo,
      parameterSpecs: [
        {
          key: 'bucket',
          label: 'Bucket',
          description: 'Storage bucket name',
          placeholder: 'my-bucket',
          required: true,
          defaultValue: '',
        },
      ],
    };
    const { fixture, layout } = await setupComponent(
      { mode: RemoteStorageDialogMode.Open },
      infoWithParams,
    );
    const listCallsBeforeApply = mockClient.listEntries.calls.count();
    const initialError = layout.parameterFields()[0].errorMessage;

    layout.parameterChange.emit({ key: 'bucket', value: 'team-archives' });
    layout.applyParameters.emit();
    await flushMicrotasks();
    fixture.detectChanges();

    expect(listCallsBeforeApply).toBe(0);
    expect(initialError).toBe('Bucket is required.');
    expect(mockClient.listEntries).toHaveBeenCalledWith({
      folderId: '',
      query: '',
      pageToken: '',
      parameters: { bucket: 'team-archives' },
    });
  });

  // Verifies importing a selected file forwards progress and closes the dialog with the Open result.
  it('imports selected file, updates progress, and closes with imported metadata', async () => {
    const { fixture, layout } = await setupComponent({
      mode: RemoteStorageDialogMode.Open,
    });
    const capturedProgressPhases: RemoteStorageTransferPhase[] = [];
    mockClient.importInspection.and.callFake(
      async (
        _req: unknown,
        onProgress?: (p: RemoteTransferProgressViewModel) => void,
      ) => {
        onProgress?.({
          progressPercentage: 55,
          bytesTransferred: 2048,
          totalBytes: 4096,
          message: 'Downloading...',
        });
        fixture.detectChanges();
        capturedProgressPhases.push(layout.transferState().phase);
        return {
          inspectionId: 'insp-imported-1',
          inspectionName: 'Prod Cluster',
          fileSizeBytes: 4096,
          sourceEntry: fileEntry,
        };
      },
    );

    layout.selectEntry.emit(fileEntry);
    fixture.detectChanges();
    layout.confirmPrimaryAction.emit();
    await flushMicrotasks();

    expect(capturedProgressPhases).toEqual([
      RemoteStorageTransferPhase.Running,
    ]);
    expect(mockClient.importInspection).toHaveBeenCalledWith(
      { entryId: 'file-1', parameters: {} },
      jasmine.any(Function),
      jasmine.any(AbortSignal),
    );
    expect(mockDialogRef.close).toHaveBeenCalledWith({
      mode: RemoteStorageDialogMode.Open,
      inspectionId: 'insp-imported-1',
      inspectionName: 'Prod Cluster',
    });
  });

  // Verifies Save mode handles AlreadyExists conflicts and retries with OVERWRITE and RENAME policies.
  it('prompts on AlreadyExists conflict and retries Save with selected policy', async () => {
    const { fixture, layout } = await setupComponent({
      mode: RemoteStorageDialogMode.Save,
      inspectionId: 'insp-local-1',
      defaultFileName: 'my-cluster',
    });
    mockClient.saveInspection.and.returnValues(
      Promise.reject(
        new RemoteStorageClientError(
          RemoteStorageErrorKind.AlreadyExists,
          'file my-cluster.khi already exists',
        ),
      ),
      Promise.resolve({
        savedEntry: fileEntry,
        overwritten: true,
      }),
    );

    expect(layout.fileName()).toBe('my-cluster.khi');

    layout.confirmPrimaryAction.emit();
    await flushMicrotasks();
    fixture.detectChanges();
    const conflictState = layout.conflictPrompt();

    layout.resolveConflict.emit(RemoteSaveConflictPolicy.OVERWRITE);
    await flushMicrotasks();

    expect(conflictState).toEqual({
      fileName: 'my-cluster.khi',
      message: 'file my-cluster.khi already exists',
      supportsOverwrite: true,
    });
    expect(mockClient.saveInspection.calls.argsFor(0)[0]).toEqual({
      inspectionId: 'insp-local-1',
      folderId: 'root',
      fileName: 'my-cluster.khi',
      conflictPolicy: RemoteSaveConflictPolicy.FAIL,
      parameters: {},
    });
    expect(mockClient.saveInspection.calls.argsFor(1)[0]).toEqual({
      inspectionId: 'insp-local-1',
      folderId: 'root',
      fileName: 'my-cluster.khi',
      conflictPolicy: RemoteSaveConflictPolicy.OVERWRITE,
      parameters: {},
    });
    expect(mockDialogRef.close).toHaveBeenCalledWith({
      mode: RemoteStorageDialogMode.Save,
      savedEntry: fileEntry,
      overwritten: true,
    });
  });

  // Verifies out-of-scope errors show the recovery banner and Return to root reloads the root folder.
  it('recovers from out-of-scope error by navigating back to root folder', async () => {
    const { fixture, layout } = await setupComponent({
      mode: RemoteStorageDialogMode.Open,
    });
    mockClient.listEntries.and.returnValues(
      Promise.reject(
        new RemoteStorageClientError(
          RemoteStorageErrorKind.OutOfScope,
          'target folder is out of scope',
        ),
      ),
      Promise.resolve(rootListResponse),
    );

    layout.navigateToFolder.emit('external-folder');
    await flushMicrotasks();
    fixture.detectChanges();
    const scopeError = layout.outOfScopeMessage();

    layout.returnToRoot.emit();
    await flushMicrotasks();
    fixture.detectChanges();

    expect(scopeError).toBe('target folder is out of scope');
    expect(layout.outOfScopeMessage()).toBeNull();
    expect(mockClient.listEntries.calls.mostRecent().args[0]).toEqual({
      folderId: '',
      query: '',
      pageToken: '',
      parameters: {},
    });
  });

  // Verifies canceling an in-flight import aborts its AbortSignal and resets transfer state cleanly.
  it('aborts active transfer signal when cancelTransfer is triggered', async () => {
    const { fixture, layout } = await setupComponent({
      mode: RemoteStorageDialogMode.Open,
    });
    let observedSignal: AbortSignal | undefined;
    mockClient.importInspection.and.callFake(
      (_req: unknown, _onProgress?: unknown, signal?: AbortSignal) => {
        observedSignal = signal;
        return new Promise((_resolve, reject) => {
          signal?.addEventListener('abort', () => {
            reject(
              new RemoteStorageClientError(
                RemoteStorageErrorKind.Canceled,
                'canceled',
              ),
            );
          });
        });
      },
    );

    layout.selectEntry.emit(fileEntry);
    fixture.detectChanges();
    layout.confirmPrimaryAction.emit();
    fixture.detectChanges();
    layout.cancelTransfer.emit();
    await flushMicrotasks();
    fixture.detectChanges();

    expect(observedSignal?.aborted).toBeTrue();
    expect(layout.transferState().phase).toBe(RemoteStorageTransferPhase.Idle);
    expect(layout.errorMessage()).toBeNull();
    expect(mockDialogRef.close).not.toHaveBeenCalled();
  });

  // Verifies selecting a file in Save mode fills fileName and dismissing conflict clears conflictPrompt.
  it('populates fileName when selecting a file in Save mode and dismisses conflict prompt cleanly', async () => {
    const { fixture, layout } = await setupComponent({
      mode: RemoteStorageDialogMode.Save,
      inspectionId: 'insp-1',
    });
    mockClient.saveInspection.and.rejectWith(
      new RemoteStorageClientError(
        RemoteStorageErrorKind.AlreadyExists,
        'already exists',
      ),
    );

    layout.selectEntry.emit(fileEntry);
    fixture.detectChanges();
    layout.confirmPrimaryAction.emit();
    await flushMicrotasks();
    fixture.detectChanges();
    const hadConflict = layout.conflictPrompt() !== null;

    layout.dismissConflict.emit();
    fixture.detectChanges();

    expect(layout.fileName()).toBe('cluster-prod.khi');
    expect(hadConflict).toBeTrue();
    expect(layout.conflictPrompt()).toBeNull();
  });

  // Verifies openRemoteStorageDialog opens RemoteStorageSmartComponent with the provided dialog data.
  it('opens RemoteStorageSmartComponent via openRemoteStorageDialog helper', () => {
    const matDialogSpy = jasmine.createSpyObj<MatDialog>('MatDialog', ['open']);
    const data: RemoteStorageDialogData = {
      mode: RemoteStorageDialogMode.Save,
      inspectionId: 'insp-42',
      defaultFileName: 'demo.khi',
    };

    openRemoteStorageDialog(matDialogSpy, data);

    expect(matDialogSpy.open).toHaveBeenCalledWith(
      RemoteStorageSmartComponent,
      jasmine.objectContaining({
        width: '760px',
        data,
      }),
    );
  });

  // Verifies disabled backend and non-listable backend initialize with appropriate error or idle state without listing.
  it('handles disabled backend and non-listable backend cleanly on init', async () => {
    const disabledInfo: RemoteStorageInfoViewModel = {
      ...defaultInfo,
      enabled: false,
    };
    const disabledSetup = await setupComponent(
      { mode: RemoteStorageDialogMode.Open },
      disabledInfo,
    );
    const disabledError = disabledSetup.layout.errorMessage();
    const disabledPrimaryDisabled =
      disabledSetup.layout.isPrimaryActionDisabled();
    const disabledListCalls = mockClient.listEntries.calls.count();
    disabledSetup.fixture.destroy();
    TestBed.resetTestingModule();

    const nonListableInfo: RemoteStorageInfoViewModel = {
      ...defaultInfo,
      capabilities: {
        ...defaultInfo.capabilities,
        canList: false,
      },
      parameterSpecs: [
        {
          key: 'bucket',
          label: 'Bucket',
          description: '',
          placeholder: '',
          required: true,
          defaultValue: '',
        },
      ],
    };
    const nonListableSetup = await setupComponent(
      {
        mode: RemoteStorageDialogMode.Save,
        inspectionId: 'insp-1',
        defaultFileName: 'export.khi',
      },
      nonListableInfo,
    );
    const paramErrBeforeApply =
      nonListableSetup.layout.parameterFields()[0].errorMessage;
    nonListableSetup.layout.applyParameters.emit();
    nonListableSetup.fixture.detectChanges();
    const paramErrAfterApply =
      nonListableSetup.layout.parameterFields()[0].errorMessage;
    nonListableSetup.layout.parameterChange.emit({
      key: 'bucket',
      value: 'team-bucket',
    });
    nonListableSetup.fixture.detectChanges();
    nonListableSetup.layout.applyParameters.emit();
    await flushMicrotasks();

    expect(disabledError).toBe('Remote storage is not enabled on this server.');
    expect(disabledPrimaryDisabled).toBeTrue();
    expect(disabledListCalls).toBe(0);
    expect(paramErrBeforeApply).toBeNull();
    expect(paramErrAfterApply).toBe('Bucket is required.');
    expect(nonListableSetup.layout.errorMessage()).toBeNull();
    expect(nonListableSetup.layout.isPrimaryActionDisabled()).toBeFalse();
    expect(mockClient.listEntries).not.toHaveBeenCalled();
  });

  // Verifies primary action disabled logic across enabled/transferring/missing-param/selection/inspectionId/fileName combinations.
  it('computes isPrimaryActionDisabled across Open and Save mode constraints', async () => {
    const openSetup = await setupComponent({
      mode: RemoteStorageDialogMode.Open,
    });
    const disabledBeforeSelection = openSetup.layout.isPrimaryActionDisabled();

    openSetup.layout.selectEntry.emit(folderEntry);
    openSetup.fixture.detectChanges();
    const disabledWithFolderSelected =
      openSetup.layout.isPrimaryActionDisabled();

    openSetup.layout.selectEntry.emit(fileEntry);
    openSetup.fixture.detectChanges();
    const enabledWithFileSelected = openSetup.layout.isPrimaryActionDisabled();

    let resolveImport!: (val: unknown) => void;
    mockClient.importInspection.and.returnValue(
      new Promise((resolve) => {
        resolveImport = resolve;
      }),
    );
    openSetup.layout.confirmPrimaryAction.emit();
    openSetup.fixture.detectChanges();
    const disabledWhileTransferring =
      openSetup.layout.isPrimaryActionDisabled();
    openSetup.layout.entryDoubleClick.emit(folderEntry);
    const listCallsWhileTransferring = mockClient.listEntries.calls.count();
    resolveImport({
      inspectionId: 'insp-done',
      inspectionName: 'Done',
      fileSizeBytes: 100,
      sourceEntry: null,
    });
    await flushMicrotasks();
    openSetup.fixture.destroy();
    TestBed.resetTestingModule();

    const saveNoIdSetup = await setupComponent({
      mode: RemoteStorageDialogMode.Save,
      defaultFileName: 'demo.khi',
    });
    const disabledWithoutInspectionId =
      saveNoIdSetup.layout.isPrimaryActionDisabled();
    saveNoIdSetup.layout.confirmPrimaryAction.emit();
    await flushMicrotasks();
    const saveCallsWithoutId = mockClient.saveInspection.calls.count();
    saveNoIdSetup.fixture.destroy();
    TestBed.resetTestingModule();

    const saveSetup = await setupComponent({
      mode: RemoteStorageDialogMode.Save,
      inspectionId: 'insp-1',
      defaultFileName: 'demo.khi',
    });
    const enabledWithValidSave = saveSetup.layout.isPrimaryActionDisabled();
    saveSetup.layout.fileName.set('   ');
    saveSetup.fixture.detectChanges();
    const disabledWithBlankFileName =
      saveSetup.layout.isPrimaryActionDisabled();

    expect(disabledBeforeSelection).toBeTrue();
    expect(disabledWithFolderSelected).toBeTrue();
    expect(enabledWithFileSelected).toBeFalse();
    expect(disabledWhileTransferring).toBeTrue();
    expect(listCallsWhileTransferring).toBe(1);
    expect(disabledWithoutInspectionId).toBeTrue();
    expect(saveCallsWithoutId).toBe(0);
    expect(enabledWithValidSave).toBeFalse();
    expect(disabledWithBlankFileName).toBeTrue();
  });

  // Verifies search submit, folder navigation clearing search, double-clicking file in Open mode, and folder selection in Save mode.
  it('handles searchSubmit, folder navigation search reset, file double-click import, and folder selection in Save mode', async () => {
    const openSetup = await setupComponent({
      mode: RemoteStorageDialogMode.Open,
    });
    openSetup.layout.searchQuery.set('cluster');
    openSetup.fixture.detectChanges();
    openSetup.layout.searchSubmit.emit();
    await flushMicrotasks();
    const searchArgs = mockClient.listEntries.calls.mostRecent().args[0];

    openSetup.layout.navigateToFolder.emit('folder-incidents');
    await flushMicrotasks();
    openSetup.fixture.detectChanges();
    const searchAfterNav = openSetup.layout.searchQuery();

    mockClient.importInspection.and.resolveTo({
      inspectionId: 'insp-dbl',
      inspectionName: 'Double Clicked',
      fileSizeBytes: 100,
      sourceEntry: fileEntry,
    });
    openSetup.layout.entryDoubleClick.emit(fileEntry);
    await flushMicrotasks();
    const openCloseArg = mockDialogRef.close.calls.mostRecent().args[0];
    openSetup.fixture.destroy();
    TestBed.resetTestingModule();

    const saveSetup = await setupComponent({
      mode: RemoteStorageDialogMode.Save,
      inspectionId: 'insp-1',
      defaultFileName: 'keep-me.khi',
    });
    saveSetup.layout.selectEntry.emit(folderEntry);
    saveSetup.fixture.detectChanges();

    expect(searchArgs).toEqual({
      folderId: 'root',
      query: 'cluster',
      pageToken: '',
      parameters: {},
    });
    expect(searchAfterNav).toBe('');
    expect(openCloseArg).toEqual({
      mode: RemoteStorageDialogMode.Open,
      inspectionId: 'insp-dbl',
      inspectionName: 'Double Clicked',
    });
    expect(saveSetup.layout.fileName()).toBe('keep-me.khi');
  });

  // Verifies loadMore guards, append selection preservation, loading indicator, stale response/error ignoring, and closeDialog abort.
  it('guards loadMore, preserves selection on append, ignores stale list responses, and aborts on closeDialog', async () => {
    const { fixture, layout } = await setupComponent({
      mode: RemoteStorageDialogMode.Open,
    });
    let resolveFirst!: (val: RemoteStorageListResponse) => void;
    let rejectSecond!: (err: unknown) => void;
    let resolveThird!: (val: RemoteStorageListResponse) => void;
    mockClient.listEntries.and.returnValues(
      new Promise((resolve) => {
        resolveFirst = resolve;
      }),
      new Promise((_resolve, reject) => {
        rejectSecond = reject;
      }),
      new Promise((resolve) => {
        resolveThird = resolve;
      }),
    );

    layout.selectEntry.emit(fileEntry);
    fixture.detectChanges();
    layout.loadMore.emit();
    fixture.detectChanges();
    const loadingDuringLoadMore = layout.isLoadingList();
    layout.loadMore.emit();
    const callsWhileLoading = mockClient.listEntries.calls.count();

    layout.navigateToFolder.emit('folder-stale');
    layout.navigateToFolder.emit('folder-final');
    resolveFirst({
      ...rootListResponse,
      currentFolderId: 'stale-first',
      entries: [],
      nextPageToken: '',
    });
    rejectSecond(new Error('stale error'));
    await flushMicrotasks();
    resolveThird({
      ...rootListResponse,
      currentFolderId: 'folder-final',
      entries: [fileEntry],
      nextPageToken: '',
    });
    await flushMicrotasks();
    fixture.detectChanges();

    const hasMoreAfterEmptyToken = layout.hasMoreEntries();
    const callsBeforeNoTokenLoadMore = mockClient.listEntries.calls.count();
    layout.loadMore.emit();
    const callsAfterNoTokenLoadMore = mockClient.listEntries.calls.count();

    let observedSignal: AbortSignal | undefined;
    mockClient.importInspection.and.callFake(
      (_req: unknown, _onProgress?: unknown, signal?: AbortSignal) => {
        observedSignal = signal;
        return new Promise(() => undefined);
      },
    );
    layout.selectEntry.emit(fileEntry);
    fixture.detectChanges();
    layout.confirmPrimaryAction.emit();
    fixture.detectChanges();
    layout.closeDialog.emit();

    expect(loadingDuringLoadMore).toBeTrue();
    expect(callsWhileLoading).toBe(2);
    expect(layout.errorMessage()).toBeNull();
    expect(hasMoreAfterEmptyToken).toBeFalse();
    expect(callsAfterNoTokenLoadMore).toBe(callsBeforeNoTokenLoadMore);
    expect(observedSignal?.aborted).toBeTrue();
    expect(mockDialogRef.close).toHaveBeenCalledWith(null);
  });

  // Verifies folder navigation sets isLoadingList without isAppendingList, forwards providerIcon, and ignores double-click while loading.
  it('tracks folder refresh loading state separately from pagination append and guards double-click while loading', async () => {
    const { fixture, layout } = await setupComponent({
      mode: RemoteStorageDialogMode.Open,
    });
    expect(layout.providerIcon()).toBe('assets/icons/google_drive.svg');

    let resolveSubfolder!: (res: RemoteStorageListResponse) => void;
    mockClient.listEntries.and.returnValue(
      new Promise<RemoteStorageListResponse>((resolve) => {
        resolveSubfolder = resolve;
      }),
    );

    layout.entryDoubleClick.emit(folderEntry);
    fixture.detectChanges();

    const loadingDuringNav = layout.isLoadingList();
    const appendingDuringNav = layout.isAppendingList();
    const primaryDisabledDuringNav = layout.isPrimaryActionDisabled();
    const listCallsBeforeSecondDblClick = mockClient.listEntries.calls.count();
    layout.entryDoubleClick.emit(folderEntry);
    const listCallsAfterSecondDblClick = mockClient.listEntries.calls.count();

    resolveSubfolder({
      currentFolderId: 'folder-incidents',
      currentFolderName: 'incidents',
      rootFolderId: 'root',
      breadcrumbs: [
        { folderId: 'root', name: 'Root' },
        { folderId: 'folder-incidents', name: 'incidents' },
      ],
      entries: [fileEntry],
      nextPageToken: '',
      currentFolderWebUrl: 'https://storage.example.com/folders/incidents',
    });
    await flushMicrotasks();
    fixture.detectChanges();

    expect(loadingDuringNav).toBeTrue();
    expect(appendingDuringNav).toBeFalse();
    expect(primaryDisabledDuringNav).toBeTrue();
    expect(listCallsAfterSecondDblClick).toBe(listCallsBeforeSecondDblClick);
    expect(layout.isLoadingList()).toBeFalse();
    expect(layout.isAppendingList()).toBeFalse();
  });

  // Verifies Save progress callback, non-conflict save errors, blank filename resolveConflict guard, and required parameter apply/list guards.
  it('updates Save progress, displays non-conflict errors, guards invalid apply/save calls, and cleans up on destroy', async () => {
    const infoWithDefaultAndRequired: RemoteStorageInfoViewModel = {
      ...defaultInfo,
      parameterSpecs: [
        {
          key: 'bucket',
          label: 'Bucket',
          description: '',
          placeholder: '',
          required: true,
          defaultValue: 'preset-bucket',
        },
      ],
    };
    const { fixture, layout } = await setupComponent(
      {
        mode: RemoteStorageDialogMode.Save,
        inspectionId: 'insp-1',
        defaultFileName: 'report.khi',
      },
      infoWithDefaultAndRequired,
    );
    const initialListParams =
      mockClient.listEntries.calls.argsFor(0)[0].parameters;

    layout.parameterChange.emit({ key: 'bucket', value: '   ' });
    fixture.detectChanges();
    layout.confirmPrimaryAction.emit();
    fixture.detectChanges();
    const paramErrAfterConfirm = layout.parameterFields()[0].errorMessage;
    const saveCallsWithMissingParam = mockClient.saveInspection.calls.count();

    layout.applyParameters.emit();
    layout.searchSubmit.emit();
    fixture.detectChanges();
    const listCallsWhileBlank = mockClient.listEntries.calls.count();

    layout.parameterChange.emit({ key: 'bucket', value: 'valid-bucket' });
    fixture.detectChanges();

    const observedSaveProgress: number[] = [];
    mockClient.saveInspection.and.callFake(
      async (
        _req: unknown,
        onProgress?: (p: RemoteTransferProgressViewModel) => void,
      ) => {
        onProgress?.({
          progressPercentage: 80,
          bytesTransferred: 800,
          totalBytes: 1000,
          message: 'Uploading...',
        });
        fixture.detectChanges();
        observedSaveProgress.push(layout.transferState().progressPercentage);
        throw new Error('storage quota exceeded');
      },
    );
    layout.confirmPrimaryAction.emit();
    await flushMicrotasks();
    fixture.detectChanges();
    const saveErrorText = layout.errorMessage();

    mockClient.saveInspection.and.rejectWith('raw transport error');
    layout.confirmPrimaryAction.emit();
    await flushMicrotasks();
    fixture.detectChanges();
    const rawSaveErrorText = layout.errorMessage();

    layout.fileName.set('   ');
    fixture.detectChanges();
    layout.resolveConflict.emit(RemoteSaveConflictPolicy.OVERWRITE);
    await flushMicrotasks();
    const saveCallsAfterBlankResolve = mockClient.saveInspection.calls.count();

    layout.searchQuery.set('stale-query');
    fixture.detectChanges();
    mockClient.listEntries.and.resolveTo(rootListResponse);
    layout.returnToRoot.emit();
    await flushMicrotasks();
    fixture.detectChanges();
    const clearedSearch = layout.searchQuery();
    const clearedError = layout.errorMessage();

    let lateListResolve!: (val: RemoteStorageListResponse) => void;
    mockClient.listEntries.and.returnValue(
      new Promise((resolve) => {
        lateListResolve = resolve;
      }),
    );
    const abortSpy = spyOn(
      AbortController.prototype,
      'abort',
    ).and.callThrough();
    layout.fileName.set('valid.khi');
    fixture.detectChanges();
    mockClient.saveInspection.and.returnValue(new Promise(() => undefined));
    layout.confirmPrimaryAction.emit();
    layout.searchSubmit.emit();
    fixture.destroy();
    fixture.componentInstance.ngOnDestroy();
    lateListResolve({
      ...rootListResponse,
      currentFolderName: 'Stale After Destroy',
    });
    await flushMicrotasks();

    expect(initialListParams).toEqual({ bucket: 'preset-bucket' });
    expect(paramErrAfterConfirm).toBe('Bucket is required.');
    expect(saveCallsWithMissingParam).toBe(0);
    expect(listCallsWhileBlank).toBe(1);
    expect(observedSaveProgress).toEqual([80]);
    expect(saveErrorText).toBe('storage quota exceeded');
    expect(rawSaveErrorText).toBe('raw transport error');
    expect(saveCallsAfterBlankResolve).toBe(2);
    expect(clearedSearch).toBe('');
    expect(clearedError).toBeNull();
    expect(fixture.componentInstance['currentFolderName']()).toBe('Root');
    expect(abortSpy).toHaveBeenCalledTimes(1);
  });

  // Verifies selecting an entry clears active conflictPrompt and append mode preserves selectedEntryId.
  it('clears conflictPrompt on selectEntry and preserves selectedEntryId when appending pages', async () => {
    const { fixture, layout } = await setupComponent({
      mode: RemoteStorageDialogMode.Save,
      inspectionId: 'insp-1',
      defaultFileName: 'dup.khi',
    });
    mockClient.saveInspection.and.rejectWith(
      new RemoteStorageClientError(
        RemoteStorageErrorKind.AlreadyExists,
        'exists',
      ),
    );
    layout.confirmPrimaryAction.emit();
    await flushMicrotasks();
    fixture.detectChanges();
    const conflictBeforeSelect = layout.conflictPrompt();

    layout.selectEntry.emit(fileEntry);
    fixture.detectChanges();
    const conflictAfterSelect = layout.conflictPrompt();

    mockClient.listEntries.and.resolveTo({
      ...rootListResponse,
      entries: [{ ...fileEntry, id: 'file-2', name: 'extra.khi' }],
      nextPageToken: '',
    });
    layout.loadMore.emit();
    await flushMicrotasks();
    fixture.detectChanges();
    const selectedAfterAppend = layout.selectedEntryId();

    mockClient.listEntries.and.resolveTo(rootListResponse);
    layout.navigateToFolder.emit('folder-incidents');
    await flushMicrotasks();
    fixture.detectChanges();
    const selectedAfterReplace = layout.selectedEntryId();

    expect(conflictBeforeSelect).not.toBeNull();
    expect(conflictAfterSelect).toBeNull();
    expect(selectedAfterAppend).toBe('file-1');
    expect(selectedAfterReplace).toBeNull();
  });
});
