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
  EnvironmentInjector,
  WritableSignal,
  createEnvironmentInjector,
  signal,
} from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { MatSnackBar } from '@angular/material/snack-bar';
import {
  RemoteStorageClientError,
  RemoteStorageClientService,
  RemoteStorageErrorKind,
  RemoteStorageImportRequest,
  RemoteStorageImportResult,
  RemoteStorageInfoViewModel,
  RemoteTransferProgressViewModel,
} from 'src/app/services/api/remote-storage-client.service';
import {
  SESSION_LOCATION_ADAPTER,
  SessionLocationAdapter,
  SessionUrlSyncService,
} from 'src/app/services/session-url-sync.service';
import { InspectionDataLoaderService } from 'src/app/services/data-loader.service';
import { InspectionDataStore } from 'src/app/services/inspection-data-store.service';
import {
  PROGRESS_DIALOG_STATUS_UPDATOR,
  ProgressDialogStatusUpdator,
} from 'src/app/services/progress/progress-interface';
import { SelectionManager } from 'src/app/services/selection-manager.service';
import { InspectionData } from 'src/app/store/domain/inspection-data';
import { Log } from 'src/app/store/domain/log';
import { Revision, Timeline } from 'src/app/store/domain/timeline';
import { TimelineView } from 'src/app/store/domain/timeline-view';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';

describe('SessionUrlSyncService', () => {
  const fakeRevision0 = {
    id: 100,
    timelineId: 3,
    index: 0,
  } as unknown as ReadonlyDomainElement<Revision>;
  const fakeRevision1 = {
    id: 101,
    timelineId: 3,
    index: 1,
  } as unknown as ReadonlyDomainElement<Revision>;
  const fakeTimeline = {
    id: 3,
    revisions: [fakeRevision0, fakeRevision1],
  } as unknown as ReadonlyDomainElement<Timeline>;
  const fakeLog = { id: 42 } as unknown as ReadonlyDomainElement<Log>;

  let inspectionIdSignal: WritableSignal<string | null>;
  let inspectionDataSignal: WritableSignal<InspectionData | null>;
  let timelineViewSignal: WritableSignal<TimelineView | null>;
  let isFilteringSignal: WritableSignal<boolean>;
  let timelineQuerySignal: WritableSignal<string>;
  let logQuerySignal: WritableSignal<string>;
  let selectedTimelineSignal: WritableSignal<ReadonlyDomainElement<Timeline> | null>;
  let selectedRevisionSignal: WritableSignal<ReadonlyDomainElement<Revision> | null>;
  let selectedLogSignal: WritableSignal<ReadonlyDomainElement<Log> | null>;
  let fakeData: InspectionData;
  let fakeTimelineView: TimelineView;
  let expandAllTimelinesSpy: jasmine.Spy;
  let resetCollapseToDefaultsSpy: jasmine.Spy;
  let expandAncestorsSpy: jasmine.Spy;

  let mockLoader: jasmine.SpyObj<InspectionDataLoaderService>;
  let mockSelectionManager: jasmine.SpyObj<SelectionManager>;
  let mockRemoteStorageClient: jasmine.SpyObj<
    Pick<RemoteStorageClientService, 'loadInfo' | 'importInspection'>
  >;
  let mockProgress: jasmine.SpyObj<ProgressDialogStatusUpdator>;
  let mockSnackBar: jasmine.SpyObj<MatSnackBar>;
  let enabledRemoteStorageInfo: RemoteStorageInfoViewModel;
  let currentSearch: string;
  let searchHistory: string[];
  let locationAdapter: SessionLocationAdapter;

  async function flushAsyncWork(): Promise<void> {
    await new Promise((resolve) => setTimeout(resolve, 0));
    TestBed.flushEffects();
  }

  beforeEach(() => {
    inspectionIdSignal = signal<string | null>(null);
    inspectionDataSignal = signal<InspectionData | null>(null);
    timelineViewSignal = signal<TimelineView | null>(null);
    isFilteringSignal = signal<boolean>(false);
    timelineQuerySignal = signal<string>('');
    logQuerySignal = signal<string>('');
    selectedTimelineSignal = signal<ReadonlyDomainElement<Timeline> | null>(
      null,
    );
    selectedRevisionSignal = signal<ReadonlyDomainElement<Revision> | null>(
      null,
    );
    selectedLogSignal = signal<ReadonlyDomainElement<Log> | null>(null);
    currentSearch = '';
    searchHistory = [];

    locationAdapter = {
      getSearch: () => currentSearch,
      replaceSearch: (search: string) => {
        currentSearch = search;
        searchHistory.push(search);
      },
    };

    enabledRemoteStorageInfo = {
      enabled: true,
      displayName: 'Cloud Archive',
      description: 'Shared remote archives',
      icon: '',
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

    mockRemoteStorageClient = jasmine.createSpyObj<
      Pick<RemoteStorageClientService, 'loadInfo' | 'importInspection'>
    >('RemoteStorageClientService', ['loadInfo', 'importInspection']);
    mockRemoteStorageClient.loadInfo.and.resolveTo(enabledRemoteStorageInfo);

    mockProgress = jasmine.createSpyObj<ProgressDialogStatusUpdator>(
      'ProgressDialogStatusUpdator',
      ['show', 'dismiss', 'updateProgress'],
    );
    mockSnackBar = jasmine.createSpyObj<MatSnackBar>('MatSnackBar', ['open']);

    fakeData = {
      timelineStore: {
        getTimeline: (id: number) => {
          if (id === 3) {
            return fakeTimeline;
          }
          throw new Error('not found');
        },
      },
      logStore: {
        getLog: (id: number) => {
          if (id === 42) {
            return fakeLog;
          }
          throw new Error('not found');
        },
      },
    } as unknown as InspectionData;

    expandAllTimelinesSpy = jasmine.createSpy('expandAllTimelines');
    resetCollapseToDefaultsSpy = jasmine.createSpy('resetCollapseToDefaults');
    expandAncestorsSpy = jasmine.createSpy('expandAncestors');
    fakeTimelineView = {
      expandAllTimelines: expandAllTimelinesSpy,
      resetCollapseToDefaults: resetCollapseToDefaultsSpy,
      expandAncestors: expandAncestorsSpy,
      isFiltering: isFilteringSignal,
      timelineQuery: timelineQuerySignal,
      logQuery: logQuerySignal,
      backendFilter: {
        updateFilterParams: jasmine
          .createSpy('updateFilterParams')
          .and.callFake(
            (params: { timelineQuery?: string; logQuery?: string }) => {
              if (params.timelineQuery !== undefined) {
                timelineQuerySignal.set(params.timelineQuery);
              }
              if (params.logQuery !== undefined) {
                logQuerySignal.set(params.logQuery);
              }
            },
          ),
      },
    } as unknown as TimelineView;

    mockLoader = jasmine.createSpyObj('InspectionDataLoaderService', [
      'loadInspectionDataFromBackend',
    ]);
    mockLoader.loadInspectionDataFromBackend.and.callFake(
      async (id: string) => {
        inspectionIdSignal.set(id);
        inspectionDataSignal.set(fakeData);
        timelineViewSignal.set(fakeTimelineView);
      },
    );

    mockSelectionManager = jasmine.createSpyObj(
      'SelectionManager',
      ['onSelectRevision', 'onSelectTimeline', 'onSelectLog'],
      {
        selectedTimeline: selectedTimelineSignal,
        selectedRevision: selectedRevisionSignal,
        selectedLog: selectedLogSignal,
      },
    );
    mockSelectionManager.onSelectRevision.and.callFake(
      (rev: ReadonlyDomainElement<Revision> | null) => {
        selectedRevisionSignal.set(rev);
        if (rev) {
          selectedTimelineSignal.set(fakeTimeline);
        }
      },
    );
    mockSelectionManager.onSelectTimeline.and.callFake(
      (timeline?: ReadonlyDomainElement<Timeline> | null) => {
        selectedTimelineSignal.set(timeline ?? null);
        if (!timeline) {
          selectedRevisionSignal.set(null);
          selectedLogSignal.set(null);
        }
      },
    );
    mockSelectionManager.onSelectLog.and.callFake(
      async (log: ReadonlyDomainElement<Log> | null) => {
        selectedLogSignal.set(log);
      },
    );

    TestBed.configureTestingModule({
      providers: [
        SessionUrlSyncService,
        { provide: SESSION_LOCATION_ADAPTER, useValue: locationAdapter },
        { provide: InspectionDataLoaderService, useValue: mockLoader },
        {
          provide: InspectionDataStore,
          useValue: {
            inspectionId: inspectionIdSignal,
            inspectionData: inspectionDataSignal,
            timelineView: timelineViewSignal,
          },
        },
        { provide: SelectionManager, useValue: mockSelectionManager },
        {
          provide: RemoteStorageClientService,
          useValue: mockRemoteStorageClient,
        },
        { provide: PROGRESS_DIALOG_STATUS_UPDATOR, useValue: mockProgress },
        { provide: MatSnackBar, useValue: mockSnackBar },
      ],
    });
  });

  it('returns false when inspectionId query parameter is absent', () => {
    currentSearch = '?foo=bar';
    const service = TestBed.inject(SessionUrlSyncService);
    const opened = service.openFromQueryParams();
    expect(opened).toBeFalse();
    expect(mockLoader.loadInspectionDataFromBackend).not.toHaveBeenCalled();
  });

  it('loads inspection and selects target revision when timelineId and revisionIndex are provided', async () => {
    currentSearch = '?inspectionId=insp-1&timelineId=3&revisionIndex=1';
    const service = TestBed.inject(SessionUrlSyncService);
    const opened = service.openFromQueryParams();
    expect(opened).toBeTrue();

    await new Promise((resolve) => setTimeout(resolve, 0));
    TestBed.flushEffects();

    expect(mockLoader.loadInspectionDataFromBackend).toHaveBeenCalledWith(
      'insp-1',
    );
    expect(mockSelectionManager.onSelectRevision).toHaveBeenCalledWith(
      fakeRevision1,
    );
    expect(currentSearch).toBe(
      '?inspectionId=insp-1&timelineId=3&revisionIndex=1',
    );
  });

  it('loads inspection and selects target log when logId is provided', async () => {
    currentSearch = '?inspectionId=insp-1&timelineId=3&logId=42';
    const service = TestBed.inject(SessionUrlSyncService);
    const opened = service.openFromQueryParams();
    expect(opened).toBeTrue();

    await new Promise((resolve) => setTimeout(resolve, 0));
    TestBed.flushEffects();

    expect(mockSelectionManager.onSelectTimeline).toHaveBeenCalledWith(
      fakeTimeline,
    );
    expect(mockSelectionManager.onSelectLog).toHaveBeenCalledWith(fakeLog);
    expect(currentSearch).toBe('?inspectionId=insp-1&timelineId=3&logId=42');
  });

  it('waits for timelineView filtering to complete before applying URL selection', async () => {
    isFilteringSignal.set(true);
    currentSearch =
      '?inspectionId=insp-1&timelineQuery=match(%22Pod%22)&timelineId=3&logId=42';
    const service = TestBed.inject(SessionUrlSyncService);

    expect(service.openFromQueryParams()).toBeTrue();
    await new Promise((resolve) => setTimeout(resolve, 0));
    TestBed.flushEffects();

    expect(mockSelectionManager.onSelectTimeline).not.toHaveBeenCalled();
    expect(mockSelectionManager.onSelectLog).not.toHaveBeenCalled();

    isFilteringSignal.set(false);
    TestBed.flushEffects();
    await new Promise((resolve) => setTimeout(resolve, 0));
    TestBed.flushEffects();

    expect(mockSelectionManager.onSelectTimeline).toHaveBeenCalledWith(
      fakeTimeline,
    );
    expect(mockSelectionManager.onSelectLog).toHaveBeenCalledWith(fakeLog);
  });

  it('ignores non-decimal numeric strings in timelineId and logId query parameters', async () => {
    currentSearch = '?inspectionId=insp-1&timelineId=0x3&logId=1e1';
    const service = TestBed.inject(SessionUrlSyncService);
    const opened = service.openFromQueryParams();
    expect(opened).toBeTrue();

    await new Promise((resolve) => setTimeout(resolve, 0));
    TestBed.flushEffects();

    expect(mockSelectionManager.onSelectTimeline).not.toHaveBeenCalled();
    expect(mockSelectionManager.onSelectLog).not.toHaveBeenCalled();
    expect(currentSearch).toBe('?inspectionId=insp-1');
  });

  it('synchronizes inspection, selection, and filter changes back to URL query parameters', () => {
    const service = TestBed.inject(SessionUrlSyncService);
    expect(service.openFromQueryParams()).toBeFalse();

    inspectionIdSignal.set('insp-sync');
    inspectionDataSignal.set(fakeData);
    timelineViewSignal.set(fakeTimelineView);
    TestBed.flushEffects();
    expect(currentSearch).toBe('?inspectionId=insp-sync');

    selectedTimelineSignal.set(fakeTimeline);
    TestBed.flushEffects();
    expect(currentSearch).toBe('?inspectionId=insp-sync&timelineId=3');

    selectedRevisionSignal.set(fakeRevision1);
    TestBed.flushEffects();
    expect(currentSearch).toBe(
      '?inspectionId=insp-sync&timelineId=3&revisionIndex=1',
    );

    selectedRevisionSignal.set(null);
    selectedLogSignal.set(fakeLog);
    TestBed.flushEffects();
    expect(currentSearch).toBe('?inspectionId=insp-sync&timelineId=3&logId=42');

    timelineQuerySignal.set('match("Pod")');
    logQuerySignal.set('severity >= ERROR');
    TestBed.flushEffects();
    const params = new URLSearchParams(currentSearch);
    expect(params.get('inspectionId')).toBe('insp-sync');
    expect(params.get('timelineQuery')).toBe('match("Pod")');
    expect(params.get('logQuery')).toBe('severity >= ERROR');
    expect(params.get('timelineId')).toBe('3');
    expect(params.get('logId')).toBe('42');
    expect(params.get('revisionIndex')).toBeNull();

    selectedLogSignal.set(null);
    selectedTimelineSignal.set(null);
    timelineQuerySignal.set('');
    logQuerySignal.set('');
    TestBed.flushEffects();
    expect(currentSearch).toBe('?inspectionId=insp-sync');
  });

  // Suppresses URL writes while inspectionId restoration is still waiting for timeline filtering to finish.
  it('preserves pending URL selection parameters while inspectionId restoration is in progress', async () => {
    isFilteringSignal.set(true);
    currentSearch =
      '?inspectionId=insp-1&timelineQuery=match(%22Pod%22)&timelineId=3&revisionIndex=1';
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(currentSearch).toBe(
      '?inspectionId=insp-1&timelineQuery=match(%22Pod%22)&timelineId=3&revisionIndex=1',
    );
    expect(searchHistory).toEqual([]);
  });

  // Allows importing by remoteEntryId even when the backend does not support URI lookup.
  it('imports remoteEntryId when supportsUriLookup capability is false', async () => {
    currentSearch = '?remoteEntryId=entry-no-uri';
    mockRemoteStorageClient.loadInfo.and.resolveTo({
      ...enabledRemoteStorageInfo,
      capabilities: {
        ...enabledRemoteStorageInfo.capabilities,
        supportsUriLookup: false,
      },
    });
    mockRemoteStorageClient.importInspection.and.resolveTo({
      inspectionId: 'insp-no-uri-1',
      inspectionName: 'Entry Cluster',
      fileSizeBytes: 512,
      sourceEntry: null,
    });
    const service = TestBed.inject(SessionUrlSyncService);

    const opened = service.openFromQueryParams();
    await flushAsyncWork();

    expect(opened).toBeTrue();
    expect(mockRemoteStorageClient.importInspection).toHaveBeenCalledOnceWith(
      {
        entryId: 'entry-no-uri',
        uri: undefined,
        parameters: {},
      },
      jasmine.any(Function),
      jasmine.any(AbortSignal),
    );
    expect(mockLoader.loadInspectionDataFromBackend).toHaveBeenCalledOnceWith(
      'insp-no-uri-1',
    );
    expect(mockSnackBar.open).not.toHaveBeenCalled();
  });

  // Gives inspectionId precedence over remoteEntryId without querying remote storage.
  it('prefers inspectionId over remoteEntryId when both are present in the URL', async () => {
    currentSearch =
      '?inspectionId=insp-1&remoteEntryId=entry-9&remoteParam.scope=prod&timelineId=3&revisionIndex=1';
    const service = TestBed.inject(SessionUrlSyncService);

    const opened = service.openFromQueryParams();
    await flushAsyncWork();

    expect(opened).toBeTrue();
    expect(mockLoader.loadInspectionDataFromBackend).toHaveBeenCalledOnceWith(
      'insp-1',
    );
    expect(mockSelectionManager.onSelectRevision).toHaveBeenCalledOnceWith(
      fakeRevision1,
    );
    expect(mockRemoteStorageClient.loadInfo).not.toHaveBeenCalled();
    expect(mockRemoteStorageClient.importInspection).not.toHaveBeenCalled();
    expect(mockProgress.show).not.toHaveBeenCalled();
  });

  // Returns false without calling remote storage when remote deep-link parameters contain only whitespace.
  it('returns false when remoteEntryId and remoteUri are blank', () => {
    currentSearch = '?remoteEntryId=%20%20&remoteUri=%20';
    const service = TestBed.inject(SessionUrlSyncService);

    const opened = service.openFromQueryParams();

    expect(opened).toBeFalse();
    expect(mockRemoteStorageClient.loadInfo).not.toHaveBeenCalled();
    expect(mockLoader.loadInspectionDataFromBackend).not.toHaveBeenCalled();
  });

  // Imports by remoteEntryId with remoteParam.* options, streams progress, rewrites URL preserving view parameters, and restores selection.
  it('imports remoteEntryId with remoteParam values, rewrites URL, and restores view state', async () => {
    currentSearch =
      '?inspectionId=%20&remoteEntryId=%20entry-42%20&remoteParam.scope=team-a&remoteParam.env=prod&remoteParam.=ignored&remoteParam.%20=ignored&timelineQuery=match(%22Pod%22)&logQuery=severity+%3E%3D+ERROR&timelineId=3&revisionIndex=1&logId=42';
    const callOrder: string[] = [];
    mockProgress.dismiss.and.callFake(() => {
      callOrder.push('progress.dismiss');
    });
    mockLoader.loadInspectionDataFromBackend.and.callFake(
      async (id: string) => {
        callOrder.push('loader.load');
        inspectionIdSignal.set(id);
        inspectionDataSignal.set(fakeData);
        timelineViewSignal.set(fakeTimelineView);
      },
    );
    mockRemoteStorageClient.importInspection.and.callFake(
      async (
        _request: RemoteStorageImportRequest,
        onProgress?: (progress: RemoteTransferProgressViewModel) => void,
      ): Promise<RemoteStorageImportResult> => {
        onProgress?.({
          progressPercentage: 0,
          bytesTransferred: 0,
          totalBytes: 0,
          message: 'Connecting...',
        });
        onProgress?.({
          progressPercentage: 0,
          bytesTransferred: 512,
          totalBytes: 1024,
          message: '',
        });
        onProgress?.({
          progressPercentage: 75.4,
          bytesTransferred: 768,
          totalBytes: 1024,
          message: 'Downloading archive...',
        });
        onProgress?.({
          progressPercentage: 120,
          bytesTransferred: 0,
          totalBytes: 0,
          message: 'Registering inspection...',
        });
        return {
          inspectionId: 'insp-remote-1',
          inspectionName: 'Imported Cluster',
          fileSizeBytes: 1024,
          sourceEntry: null,
        };
      },
    );
    const service = TestBed.inject(SessionUrlSyncService);

    const opened = service.openFromQueryParams();
    await flushAsyncWork();

    expect(opened).toBeTrue();
    expect(mockRemoteStorageClient.importInspection).toHaveBeenCalledOnceWith(
      {
        entryId: 'entry-42',
        uri: undefined,
        parameters: { scope: 'team-a', env: 'prod' },
      },
      jasmine.any(Function),
      jasmine.any(AbortSignal),
    );
    expect(mockProgress.show).toHaveBeenCalledTimes(1);
    expect(mockProgress.updateProgress.calls.allArgs()).toEqual([
      [
        {
          message: 'Importing inspection from Cloud Archive...',
          percent: 0,
          mode: 'indeterminate',
        },
      ],
      [
        {
          message: 'Connecting...',
          percent: 0,
          mode: 'indeterminate',
        },
      ],
      [
        {
          message:
            'Importing inspection from Cloud Archive... (512 B / 1.0 KB)',
          percent: 50,
          mode: 'determinate',
        },
      ],
      [
        {
          message: 'Downloading archive... (768 B / 1.0 KB)',
          percent: 75,
          mode: 'determinate',
        },
      ],
      [
        {
          message: 'Registering inspection...',
          percent: 100,
          mode: 'determinate',
        },
      ],
    ]);
    expect(callOrder).toEqual(['progress.dismiss', 'loader.load']);
    const rewrittenParams = new URLSearchParams(searchHistory[0]);
    expect(rewrittenParams.getAll('inspectionId')).toEqual(['insp-remote-1']);
    expect(rewrittenParams.get('remoteEntryId')).toBeNull();
    expect(rewrittenParams.get('remoteUri')).toBeNull();
    expect(rewrittenParams.get('remoteParam.scope')).toBeNull();
    expect(rewrittenParams.get('remoteParam.env')).toBeNull();
    expect(rewrittenParams.get('remoteParam.')).toBeNull();
    expect(rewrittenParams.get('timelineQuery')).toBe('match("Pod")');
    expect(rewrittenParams.get('logQuery')).toBe('severity >= ERROR');
    expect(rewrittenParams.get('timelineId')).toBe('3');
    expect(rewrittenParams.get('revisionIndex')).toBe('1');
    expect(rewrittenParams.get('logId')).toBe('42');
    expect(mockLoader.loadInspectionDataFromBackend).toHaveBeenCalledOnceWith(
      'insp-remote-1',
    );
    expect(
      fakeTimelineView.backendFilter.updateFilterParams,
    ).toHaveBeenCalledOnceWith({
      timelineQuery: 'match("Pod")',
      logQuery: 'severity >= ERROR',
    });
    expect(mockSelectionManager.onSelectRevision).toHaveBeenCalledOnceWith(
      fakeRevision1,
    );
    expect(mockSnackBar.open).not.toHaveBeenCalled();
  });

  // Imports by remoteUri deep link, rewrites URL to inspectionId, and restores preserved timeline and log selection.
  it('imports inspection via remoteUri deep link and restores log selection', async () => {
    currentSearch =
      '?remoteUri=%20storage%3A%2F%2Fbucket%2Fcluster.khi%20&timelineId=3&logId=42';
    mockRemoteStorageClient.importInspection.and.resolveTo({
      inspectionId: 'insp-uri-1',
      inspectionName: 'URI Cluster',
      fileSizeBytes: 2048,
      sourceEntry: null,
    });
    const service = TestBed.inject(SessionUrlSyncService);

    const opened = service.openFromQueryParams();
    await flushAsyncWork();

    expect(opened).toBeTrue();
    expect(mockRemoteStorageClient.importInspection).toHaveBeenCalledOnceWith(
      {
        entryId: undefined,
        uri: 'storage://bucket/cluster.khi',
        parameters: {},
      },
      jasmine.any(Function),
      jasmine.any(AbortSignal),
    );
    expect(currentSearch).toBe(
      '?inspectionId=insp-uri-1&timelineId=3&logId=42',
    );
    expect(mockLoader.loadInspectionDataFromBackend).toHaveBeenCalledOnceWith(
      'insp-uri-1',
    );
    expect(mockSelectionManager.onSelectTimeline).toHaveBeenCalledOnceWith(
      fakeTimeline,
    );
    expect(mockSelectionManager.onSelectLog).toHaveBeenCalledOnceWith(fakeLog);
    expect(mockSnackBar.open).not.toHaveBeenCalled();
  });

  // Reports an error notification and re-enables URL syncing when remote storage is disabled.
  it('shows an error notification and resets restoration state when remote storage is disabled', async () => {
    currentSearch = '?remoteEntryId=entry-1';
    mockRemoteStorageClient.loadInfo.and.resolveTo({
      enabled: false,
      displayName: '',
      description: '',
      icon: '',
      capabilities: {
        canList: false,
        canImport: false,
        canSave: false,
        supportsFolders: false,
        supportsOverwrite: false,
        supportsUriLookup: false,
      },
      parameterSpecs: [],
    });
    const service = TestBed.inject(SessionUrlSyncService);

    const opened = service.openFromQueryParams();
    await flushAsyncWork();
    inspectionIdSignal.set('insp-after-disabled');
    inspectionDataSignal.set(fakeData);
    timelineViewSignal.set(fakeTimelineView);
    TestBed.flushEffects();

    expect(opened).toBeTrue();
    expect(mockRemoteStorageClient.importInspection).not.toHaveBeenCalled();
    expect(mockProgress.show).not.toHaveBeenCalled();
    expect(mockSnackBar.open).toHaveBeenCalledOnceWith(
      'Remote storage is not enabled on this server.',
      'Dismiss',
      { duration: 8000 },
    );
    expect(new URLSearchParams(currentSearch).get('inspectionId')).toBe(
      'insp-after-disabled',
    );
  });

  // Reports an error notification with fallback storage label when remote storage disables importing.
  it('shows an error notification when remote storage does not support importing', async () => {
    currentSearch = '?remoteEntryId=entry-1';
    mockRemoteStorageClient.loadInfo.and.resolveTo({
      ...enabledRemoteStorageInfo,
      displayName: '',
      capabilities: {
        ...enabledRemoteStorageInfo.capabilities,
        canImport: false,
      },
    });
    const service = TestBed.inject(SessionUrlSyncService);

    const opened = service.openFromQueryParams();
    await flushAsyncWork();
    inspectionIdSignal.set('insp-after-no-import');
    inspectionDataSignal.set(fakeData);
    timelineViewSignal.set(fakeTimelineView);
    TestBed.flushEffects();

    expect(opened).toBeTrue();
    expect(mockRemoteStorageClient.importInspection).not.toHaveBeenCalled();
    expect(mockProgress.show).not.toHaveBeenCalled();
    expect(mockSnackBar.open).toHaveBeenCalledOnceWith(
      'Remote Storage does not support importing inspections.',
      'Dismiss',
      { duration: 8000 },
    );
    expect(new URLSearchParams(currentSearch).get('inspectionId')).toBe(
      'insp-after-no-import',
    );
  });

  // Reports an error notification when remoteUri is requested against a backend without URI lookup support.
  it('shows an error notification when remoteUri is used without URI lookup capability', async () => {
    currentSearch = '?remoteUri=storage://bucket/cluster.khi';
    mockRemoteStorageClient.loadInfo.and.resolveTo({
      ...enabledRemoteStorageInfo,
      capabilities: {
        ...enabledRemoteStorageInfo.capabilities,
        supportsUriLookup: false,
      },
    });
    const service = TestBed.inject(SessionUrlSyncService);

    const opened = service.openFromQueryParams();
    await flushAsyncWork();

    expect(opened).toBeTrue();
    expect(mockRemoteStorageClient.importInspection).not.toHaveBeenCalled();
    expect(mockProgress.show).not.toHaveBeenCalled();
    expect(mockSnackBar.open).toHaveBeenCalledOnceWith(
      'Cloud Archive does not support importing inspections by URI.',
      'Dismiss',
      { duration: 8000 },
    );
  });

  // Dismisses progress, notifies the user, and resets restoration state when importInspection fails.
  it('recovers cleanly and shows a notification when remote import RPC fails', async () => {
    currentSearch = '?remoteEntryId=entry-forbidden';
    mockRemoteStorageClient.importInspection.and.rejectWith(
      new RemoteStorageClientError(
        RemoteStorageErrorKind.OutOfScope,
        'entry is outside configured scope',
      ),
    );
    const service = TestBed.inject(SessionUrlSyncService);

    const opened = service.openFromQueryParams();
    await flushAsyncWork();
    inspectionIdSignal.set('insp-recovered');
    inspectionDataSignal.set(fakeData);
    timelineViewSignal.set(fakeTimelineView);
    TestBed.flushEffects();

    expect(opened).toBeTrue();
    expect(mockProgress.show).toHaveBeenCalledTimes(1);
    expect(mockProgress.dismiss).toHaveBeenCalledTimes(1);
    expect(mockLoader.loadInspectionDataFromBackend).not.toHaveBeenCalled();
    expect(mockSnackBar.open).toHaveBeenCalledOnceWith(
      'Failed to import remote inspection: entry is outside configured scope',
      'Dismiss',
      { duration: 8000 },
    );
    expect(new URLSearchParams(currentSearch).get('inspectionId')).toBe(
      'insp-recovered',
    );
  });

  // Shows a generic fallback notification when importInspection rejects with an empty error message.
  it('shows a fallback error message when remote import fails without details', async () => {
    currentSearch = '?remoteEntryId=entry-empty-err';
    mockRemoteStorageClient.importInspection.and.rejectWith(new Error('   '));
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(mockProgress.dismiss).toHaveBeenCalledTimes(1);
    expect(mockSnackBar.open).toHaveBeenCalledOnceWith(
      'Failed to import remote inspection.',
      'Dismiss',
      { duration: 8000 },
    );
  });

  // Formats non-Error rejection values into a user-facing notification message.
  it('formats non-Error rejections from remote import into an error notification', async () => {
    currentSearch = '?remoteEntryId=entry-string-err';
    mockRemoteStorageClient.importInspection.and.rejectWith('network offline');
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(mockProgress.dismiss).toHaveBeenCalledTimes(1);
    expect(mockSnackBar.open).toHaveBeenCalledOnceWith(
      'Failed to import remote inspection: network offline',
      'Dismiss',
      { duration: 8000 },
    );
  });

  // Notifies the user and skips loading when remote import returns a blank inspectionId.
  it('shows an error notification when remote import returns an empty inspectionId', async () => {
    currentSearch = '?remoteEntryId=entry-blank-id';
    mockRemoteStorageClient.importInspection.and.resolveTo({
      inspectionId: '   ',
      inspectionName: 'Empty ID',
      fileSizeBytes: 0,
      sourceEntry: null,
    });
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(mockProgress.dismiss).toHaveBeenCalledTimes(1);
    expect(mockLoader.loadInspectionDataFromBackend).not.toHaveBeenCalled();
    expect(mockSnackBar.open).toHaveBeenCalledOnceWith(
      'Remote storage import did not return an inspection ID.',
      'Dismiss',
      { duration: 8000 },
    );
  });

  // Aborts the active remote import, dismisses progress once, and skips URL rewrite and loading when destroyed mid-import.
  it('aborts import and ignores late results when destroyed mid-import', async () => {
    currentSearch = '?remoteEntryId=entry-1&timelineId=3&revisionIndex=1';
    let resolveImport!: (result: RemoteStorageImportResult) => void;
    let capturedOnProgress:
      ((progress: RemoteTransferProgressViewModel) => void) | undefined;
    let capturedSignal: AbortSignal | undefined;
    mockRemoteStorageClient.importInspection.and.callFake(
      (
        _request: RemoteStorageImportRequest,
        onProgress?: (progress: RemoteTransferProgressViewModel) => void,
        abortSignal?: AbortSignal,
      ) => {
        capturedOnProgress = onProgress;
        capturedSignal = abortSignal;
        return new Promise<RemoteStorageImportResult>((resolve) => {
          resolveImport = resolve;
        });
      },
    );
    const childInjector = createEnvironmentInjector(
      [SessionUrlSyncService],
      TestBed.inject(EnvironmentInjector),
    );
    const service = childInjector.get(SessionUrlSyncService);

    const opened = service.openFromQueryParams();
    await flushAsyncWork();
    const progressUpdatesBeforeDestroy =
      mockProgress.updateProgress.calls.count();
    childInjector.destroy();
    capturedOnProgress?.({
      progressPercentage: 50,
      bytesTransferred: 512,
      totalBytes: 1024,
      message: 'Late progress',
    });
    resolveImport({
      inspectionId: 'insp-late',
      inspectionName: 'Late Cluster',
      fileSizeBytes: 1024,
      sourceEntry: null,
    });
    await flushAsyncWork();

    expect(opened).toBeTrue();
    expect(capturedSignal?.aborted).toBeTrue();
    expect(mockProgress.show).toHaveBeenCalledTimes(1);
    expect(mockProgress.dismiss).toHaveBeenCalledTimes(1);
    expect(mockProgress.updateProgress.calls.count()).toBe(
      progressUpdatesBeforeDestroy,
    );
    expect(currentSearch).toBe(
      '?remoteEntryId=entry-1&timelineId=3&revisionIndex=1',
    );
    expect(mockLoader.loadInspectionDataFromBackend).not.toHaveBeenCalled();
    expect(mockSnackBar.open).not.toHaveBeenCalled();
  });

  // Suppresses error notifications when an aborted import rejects after component destruction.
  it('does not show an error notification when destroyed mid-import and the RPC rejects', async () => {
    currentSearch = '?remoteEntryId=entry-1';
    let rejectImport!: (err: unknown) => void;
    mockRemoteStorageClient.importInspection.and.callFake(
      () =>
        new Promise<RemoteStorageImportResult>((_resolve, reject) => {
          rejectImport = reject;
        }),
    );
    const childInjector = createEnvironmentInjector(
      [SessionUrlSyncService],
      TestBed.inject(EnvironmentInjector),
    );
    const service = childInjector.get(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();
    childInjector.destroy();
    rejectImport(
      new RemoteStorageClientError(
        RemoteStorageErrorKind.Canceled,
        'Remote storage operation was canceled.',
      ),
    );
    await flushAsyncWork();

    expect(mockProgress.dismiss).toHaveBeenCalledTimes(1);
    expect(mockSnackBar.open).not.toHaveBeenCalled();
  });

  // Skips starting an import when the service is destroyed before loadInfo resolves.
  it('skips import when destroyed while loadInfo is still pending', async () => {
    currentSearch = '?remoteEntryId=entry-1';
    let resolveInfo!: (info: RemoteStorageInfoViewModel) => void;
    mockRemoteStorageClient.loadInfo.and.callFake(
      () =>
        new Promise<RemoteStorageInfoViewModel>((resolve) => {
          resolveInfo = resolve;
        }),
    );
    const childInjector = createEnvironmentInjector(
      [SessionUrlSyncService],
      TestBed.inject(EnvironmentInjector),
    );
    const service = childInjector.get(SessionUrlSyncService);

    service.openFromQueryParams();
    childInjector.destroy();
    resolveInfo(enabledRemoteStorageInfo);
    await flushAsyncWork();

    expect(mockRemoteStorageClient.importInspection).not.toHaveBeenCalled();
    expect(mockProgress.show).not.toHaveBeenCalled();
    expect(mockSnackBar.open).not.toHaveBeenCalled();
  });

  // Resets collapse state to defaults on initial load without expanding all timelines or ancestors when timelineId is absent.
  it('resets collapse state to defaults on load when no timelineId is present', async () => {
    currentSearch = '?inspectionId=insp-1';
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(resetCollapseToDefaultsSpy).toHaveBeenCalledTimes(1);
    expect(expandAllTimelinesSpy).not.toHaveBeenCalled();
    expect(expandAncestorsSpy).not.toHaveBeenCalled();
  });

  // Expands ancestors of the target timeline and waits for filtering to settle before selecting it.
  it('expands target timeline ancestors and waits for filtering before selecting', async () => {
    currentSearch = '?inspectionId=insp-1&timelineId=3';
    expandAncestorsSpy.and.callFake(() => {
      isFilteringSignal.set(true);
    });
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();
    const selectionCallsWhileFiltering =
      mockSelectionManager.onSelectTimeline.calls.count();
    isFilteringSignal.set(false);
    TestBed.flushEffects();
    await flushAsyncWork();

    expect(resetCollapseToDefaultsSpy).toHaveBeenCalledTimes(1);
    expect(expandAncestorsSpy).toHaveBeenCalledOnceWith(fakeTimeline);
    expect(selectionCallsWhileFiltering).toBe(0);
    expect(mockSelectionManager.onSelectTimeline).toHaveBeenCalledOnceWith(
      fakeTimeline,
    );
  });

  // Skips selecting the target timeline when destroyed while waiting for filtering after expanding ancestors.
  it('skips selection when destroyed while waiting for filtering after expandAncestors', async () => {
    currentSearch = '?inspectionId=insp-1&timelineId=3';
    expandAncestorsSpy.and.callFake(() => {
      isFilteringSignal.set(true);
    });
    const childInjector = createEnvironmentInjector(
      [SessionUrlSyncService],
      TestBed.inject(EnvironmentInjector),
    );
    const service = childInjector.get(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();
    childInjector.destroy();
    isFilteringSignal.set(false);
    TestBed.flushEffects();
    await flushAsyncWork();

    expect(expandAncestorsSpy).toHaveBeenCalledOnceWith(fakeTimeline);
    expect(mockSelectionManager.onSelectTimeline).not.toHaveBeenCalled();
  });
});
