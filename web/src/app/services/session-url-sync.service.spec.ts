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
  SESSION_VIEWPORT_SYNC_DEBOUNCE_MS,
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
import { ViewStateService } from 'src/app/services/view-state.service';
import { BackendFilterParams } from 'src/app/store/domain/filter/backend-filter';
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
    changedTime: 1700000100000000000n,
  } as unknown as ReadonlyDomainElement<Revision>;
  const fakeRevision1 = {
    id: 101,
    timelineId: 3,
    index: 1,
    changedTime: 1700000500000000000n,
  } as unknown as ReadonlyDomainElement<Revision>;
  const fakeTimeline = {
    id: 3,
    revisions: [fakeRevision0, fakeRevision1],
  } as unknown as ReadonlyDomainElement<Timeline>;
  const fakeLog = {
    id: 42,
    timestamp: 1700000600000000000n,
  } as unknown as ReadonlyDomainElement<Log>;

  let inspectionIdSignal: WritableSignal<string | null>;
  let inspectionDataSignal: WritableSignal<InspectionData | null>;
  let timelineViewSignal: WritableSignal<TimelineView | null>;
  let isFilteringSignal: WritableSignal<boolean>;
  let timelineQuerySignal: WritableSignal<string>;
  let timelineExclusionQuerySignal: WritableSignal<string>;
  let logQuerySignal: WritableSignal<string>;
  let excludeNoLogsSignal: WritableSignal<boolean>;
  let filterStartTimeSignal: WritableSignal<bigint | null>;
  let filterEndTimeSignal: WritableSignal<bigint | null>;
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
    timelineExclusionQuerySignal = signal<string>('');
    logQuerySignal = signal<string>('');
    excludeNoLogsSignal = signal<boolean>(false);
    filterStartTimeSignal = signal<bigint | null>(null);
    filterEndTimeSignal = signal<bigint | null>(null);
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
      metadata: {
        header: {
          startTimeUnixSeconds: 1700000000,
          endTimeUnixSeconds: 1700001000,
        },
      },
      timelineStore: {
        getTimeline: (id: number) => {
          if (id === 3) {
            return fakeTimeline;
          }
          throw new Error('not found');
        },
      },
      logStore: {
        count: 1,
        getLogIdByIndex: () => 42,
        getTimestamp: () => 1700000600000000000n,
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
      timelineExclusionQuery: timelineExclusionQuerySignal,
      logQuery: logQuerySignal,
      excludeNoLogs: excludeNoLogsSignal,
      filterStartTime: filterStartTimeSignal,
      filterEndTime: filterEndTimeSignal,
      backendFilter: {
        updateFilterParams: jasmine
          .createSpy('updateFilterParams')
          .and.callFake((params: BackendFilterParams) => {
            if (params.timelineQuery !== undefined) {
              timelineQuerySignal.set(params.timelineQuery);
            }
            if (params.timelineExclusionQuery !== undefined) {
              timelineExclusionQuerySignal.set(params.timelineExclusionQuery);
            }
            if (params.logQuery !== undefined) {
              logQuerySignal.set(params.logQuery);
            }
            if (params.excludeNoLogs !== undefined) {
              excludeNoLogsSignal.set(params.excludeNoLogs);
            }
            if (params.filterStartTime !== undefined) {
              filterStartTimeSignal.set(params.filterStartTime);
            }
            if (params.filterEndTime !== undefined) {
              filterEndTimeSignal.set(params.filterEndTime);
            }
          }),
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
      timelineExclusionQuery: '',
      logQuery: 'severity >= ERROR',
      excludeNoLogs: true,
      filterStartTime: null,
      filterEndTime: null,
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

  // Restores timelineExclusionQuery alone by enabling advanced mode, setting ViewStateService and BackendFilter, and preserving it in the URL.
  it('restores timelineExclusionQuery alone and enables advanced mode', async () => {
    currentSearch =
      '?inspectionId=insp-1&timelineExclusionQuery=match(%22Node%22)';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.isAdvancedMode()).toBeTrue();
    expect(viewState.advancedTimelineExcludeCel()).toBe('match("Node")');
    expect(
      fakeTimelineView.backendFilter.updateFilterParams,
    ).toHaveBeenCalledOnceWith({
      timelineQuery: '',
      timelineExclusionQuery: 'match("Node")',
      logQuery: '',
      excludeNoLogs: true,
      filterStartTime: null,
      filterEndTime: null,
    });
    expect(
      new URLSearchParams(currentSearch).get('timelineExclusionQuery'),
    ).toBe('match("Node")');
  });

  // Restores excludeNoLogs=false and filterStartTime/filterEndTime with nanosecond precision into ViewStateService, BackendFilter, and URL.
  it('restores excludeNoLogs and time range filter parameters from URL', async () => {
    currentSearch =
      '?inspectionId=insp-1&excludeNoLogs=false&filterStartTime=2023-11-14T22:15:00.123456789Z&filterEndTime=2023-11-14T22:25:00Z';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.isAdvancedMode()).toBeFalse();
    expect(viewState.hideTimelinesWithoutMatchingLogs.value).toBeFalse();
    expect(viewState.timeRangeFilter()).toEqual({
      startTime: 1700000100123456789n,
      endTime: 1700000700000000000n,
    });
    expect(
      fakeTimelineView.backendFilter.updateFilterParams,
    ).toHaveBeenCalledOnceWith({
      timelineQuery: '',
      timelineExclusionQuery: '',
      logQuery: '',
      excludeNoLogs: false,
      filterStartTime: 1700000100123456789n,
      filterEndTime: 1700000700000000000n,
    });
    const restoredParams = new URLSearchParams(currentSearch);
    expect(restoredParams.get('excludeNoLogs')).toBe('false');
    expect(restoredParams.get('filterStartTime')).toBe(
      '2023-11-14T22:15:00.123456789Z',
    );
    expect(restoredParams.get('filterEndTime')).toBe('2023-11-14T22:25:00Z');
  });

  // Synchronizes timelineExclusionQuery, default excludeNoLogs omission, and cleared time range filter back to URL.
  it('synchronizes exclusion query, default excludeNoLogs omission, and cleared time range to URL', () => {
    const viewState = TestBed.inject(ViewStateService);
    TestBed.inject(SessionUrlSyncService);
    viewState.setHideTimelinesWithoutMatchingLogs(false);
    filterStartTimeSignal.set(1700000100000000000n);
    filterEndTimeSignal.set(1700000700000000000n);
    inspectionIdSignal.set('insp-sync');
    inspectionDataSignal.set(fakeData);
    timelineViewSignal.set(fakeTimelineView);
    TestBed.flushEffects();

    viewState.setHideTimelinesWithoutMatchingLogs(true);
    filterStartTimeSignal.set(null);
    filterEndTimeSignal.set(null);
    timelineExclusionQuerySignal.set('match("Event")');
    TestBed.flushEffects();

    const updatedParams = new URLSearchParams(currentSearch);
    expect(updatedParams.get('excludeNoLogs')).toBeNull();
    expect(updatedParams.get('filterStartTime')).toBeNull();
    expect(updatedParams.get('filterEndTime')).toBeNull();
    expect(updatedParams.get('timelineExclusionQuery')).toBe('match("Event")');
  });

  // Fills a missing filterEndTime from archive header end time when only filterStartTime is specified.
  it('resolves half-open filterStartTime using archive header end bound', async () => {
    currentSearch = '?inspectionId=insp-1&filterStartTime=2023-11-14T22:20:00Z';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.timeRangeFilter()).toEqual({
      startTime: 1700000400000000000n,
      endTime: 1700001000000000000n,
    });
    expect(new URLSearchParams(currentSearch).get('filterEndTime')).toBe(
      '2023-11-14T22:30:00Z',
    );
  });

  // Fills a missing filterStartTime from archive header start time when only filterEndTime is specified.
  it('resolves half-open filterEndTime using archive header start bound', async () => {
    currentSearch = '?inspectionId=insp-1&filterEndTime=2023-11-14T22:20:00Z';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.timeRangeFilter()).toEqual({
      startTime: 1700000000000000000n,
      endTime: 1700000400000000000n,
    });
    expect(new URLSearchParams(currentSearch).get('filterStartTime')).toBe(
      '2023-11-14T22:13:20Z',
    );
  });

  // Accepts an equal filterStartTime and filterEndTime as a valid point-in-time filter range.
  it('accepts equal filterStartTime and filterEndTime for time range filtering', async () => {
    currentSearch =
      '?inspectionId=insp-1&filterStartTime=2023-11-14T22:20:00Z&filterEndTime=2023-11-14T22:20:00Z';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.timeRangeFilter()).toEqual({
      startTime: 1700000400000000000n,
      endTime: 1700000400000000000n,
    });
  });

  // Falls back to logStore first and last timestamps to resolve half-open filter bounds when archive header metadata is absent.
  it('resolves half-open filter bounds from logStore timestamps when metadata header is absent', async () => {
    const headerlessData = {
      timelineStore: fakeData.timelineStore,
      logStore: {
        count: 2,
        getLogIdByIndex: (idx: number) => [10, 20][idx],
        getTimestamp: (id: number) =>
          id === 10
            ? 1700000050000000000n
            : id === 20
              ? 1700000950000000000n
              : 0n,
        getLog: fakeData.logStore.getLog,
      },
    } as unknown as InspectionData;
    mockLoader.loadInspectionDataFromBackend.and.callFake(
      async (id: string) => {
        inspectionIdSignal.set(id);
        inspectionDataSignal.set(headerlessData);
        timelineViewSignal.set(fakeTimelineView);
      },
    );
    currentSearch = '?inspectionId=insp-1&filterEndTime=2023-11-14T22:20:00Z';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.timeRangeFilter()).toEqual({
      startTime: 1700000050000000000n,
      endTime: 1700000400000000000n,
    });
  });

  // Ignores half-open filter bounds when neither metadata header nor logs provide archive time bounds.
  it('ignores half-open filter bounds when archive metadata and logs are both absent', async () => {
    const emptyBoundsData = {
      timelineStore: fakeData.timelineStore,
      logStore: {
        count: 0,
        getLogIdByIndex: () => 0,
        getTimestamp: () => 0n,
        getLog: fakeData.logStore.getLog,
      },
    } as unknown as InspectionData;
    mockLoader.loadInspectionDataFromBackend.and.callFake(
      async (id: string) => {
        inspectionIdSignal.set(id);
        inspectionDataSignal.set(emptyBoundsData);
        timelineViewSignal.set(fakeTimelineView);
      },
    );
    currentSearch = '?inspectionId=insp-1&filterStartTime=2023-11-14T22:20:00Z';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.timeRangeFilter()).toBeNull();
  });

  // Rejects inverted filterStartTime > filterEndTime ranges and clears both parameters from the URL.
  it('rejects inverted time range filter parameters', async () => {
    currentSearch =
      '?inspectionId=insp-1&filterStartTime=2023-11-14T22:25:00Z&filterEndTime=2023-11-14T22:20:00Z';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.timeRangeFilter()).toBeNull();
    expect(
      new URLSearchParams(currentSearch).get('filterStartTime'),
    ).toBeNull();
    expect(new URLSearchParams(currentSearch).get('filterEndTime')).toBeNull();
  });

  // Rejects the entire time range filter when either bound is malformed instead of expanding the malformed side.
  it('rejects malformed filterStartTime even when filterEndTime is valid', async () => {
    currentSearch =
      '?inspectionId=insp-1&filterStartTime=not-a-date&filterEndTime=2023-11-14T22:20:00Z';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.timeRangeFilter()).toBeNull();
    expect(
      new URLSearchParams(currentSearch).get('filterStartTime'),
    ).toBeNull();
    expect(new URLSearchParams(currentSearch).get('filterEndTime')).toBeNull();
  });

  // Resets stale root ViewStateService standard and advanced filter state when opening a clean inspection URL.
  it('clears stale root ViewStateService filters when loading a clean inspection URL', async () => {
    const viewState = TestBed.inject(ViewStateService);
    viewState.isAdvancedMode.set(true);
    viewState.standardTimelineFilters.set([
      {
        id: 'stale-filter',
        timelineType: 'Pod',
        mode: 'selection',
        value: 'old-pod',
        action: 'exclude',
      },
    ]);
    viewState.advancedTimelineIncludeCel.set('match("Old")');
    viewState.advancedTimelineExcludeCel.set('match("OldEx")');
    viewState.advancedLogCel.set('severity >= WARN');
    viewState.standardSelectedSeverity.set('ERROR');
    viewState.standardLogSearchTerms.set(['oom']);
    viewState.setHideTimelinesWithoutMatchingLogs(false);
    viewState.timeRangeFilter.set({
      startTime: 1700000100000000000n,
      endTime: 1700000200000000000n,
    });
    viewState.activeViewportTimeRange.set({
      startTime: 1700000100000000000n,
      endTime: 1700000200000000000n,
    });
    currentSearch = '?inspectionId=insp-clean';
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.isAdvancedMode()).toBeFalse();
    expect(viewState.standardTimelineFilters()).toEqual([]);
    expect(viewState.advancedTimelineIncludeCel()).toBe('');
    expect(viewState.advancedTimelineExcludeCel()).toBe('');
    expect(viewState.advancedLogCel()).toBe('');
    expect(viewState.standardSelectedSeverity()).toBe('ANY');
    expect(viewState.standardLogSearchTerms()).toEqual([]);
    expect(viewState.hideTimelinesWithoutMatchingLogs.value).toBeTrue();
    expect(viewState.timeRangeFilter()).toBeNull();
    expect(viewState.activeViewportTimeRange()).toBeNull();
    expect(currentSearch).toBe('?inspectionId=insp-clean');
  });

  // Pre-stages explicit both-ended viewStartTime/viewEndTime before backend load and suppresses cursor auto-pan for restored revision selection.
  it('pre-stages explicit horizontal viewport range and suppresses cursor auto-pan for restored revision', async () => {
    const viewState = TestBed.inject(ViewStateService);
    let requestedBeforeLoad: unknown = null;
    mockLoader.loadInspectionDataFromBackend.and.callFake(
      async (id: string) => {
        requestedBeforeLoad = viewState.requestedViewportTimeRange();
        inspectionIdSignal.set(id);
        inspectionDataSignal.set(fakeData);
        timelineViewSignal.set(fakeTimelineView);
      },
    );
    currentSearch =
      '?inspectionId=insp-zoom&viewStartTime=2023-11-14T22:15:00Z&viewEndTime=2023-11-14T22:20:00Z&timelineId=3&revisionIndex=1';
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(requestedBeforeLoad).toEqual({
      startTime: 1700000100000000000n,
      endTime: 1700000400000000000n,
    });
    expect(viewState.suppressedCursorAutoPanTimeNs()).toBe(
      1700000500000000000n,
    );
    const restoredParams = new URLSearchParams(currentSearch);
    expect(restoredParams.get('viewStartTime')).toBe('2023-11-14T22:15:00Z');
    expect(restoredParams.get('viewEndTime')).toBe('2023-11-14T22:20:00Z');
  });

  // Falls back to archive start time for cursor auto-pan suppression when a restored revision has changedTime 0n.
  it('falls back to archive start for cursor auto-pan suppression when restored revision has zero changedTime', async () => {
    const zeroTimeRevision = {
      id: 102,
      timelineId: 3,
      index: 0,
      changedTime: 0n,
    } as unknown as ReadonlyDomainElement<Revision>;
    const timelineWithZeroRev = {
      id: 3,
      revisions: [zeroTimeRevision],
    } as unknown as ReadonlyDomainElement<Timeline>;
    fakeData = {
      ...fakeData,
      timelineStore: {
        getTimeline: () => timelineWithZeroRev,
      },
    } as unknown as InspectionData;
    currentSearch =
      '?inspectionId=insp-zero-rev&viewStartTime=2023-11-14T22:15:00Z&viewEndTime=2023-11-14T22:20:00Z&timelineId=3&revisionIndex=0';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.suppressedCursorAutoPanTimeNs()).toBe(
      1700000000000000000n,
    );
  });

  // Leaves cursor auto-pan suppression null when restoring a revision or log without viewport zoom parameters.
  it('does not suppress cursor auto-pan when restoring selection without viewport parameters', async () => {
    currentSearch = '?inspectionId=insp-1&timelineId=3&logId=42';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.suppressedCursorAutoPanTimeNs()).toBeNull();
  });

  // Resolves half-open viewStartTime from archive header end and suppresses cursor auto-pan at the restored log timestamp.
  it('resolves half-open viewStartTime and suppresses cursor auto-pan for restored log selection', async () => {
    currentSearch =
      '?inspectionId=insp-zoom-2&viewStartTime=2023-11-14T22:20:00Z&timelineId=3&logId=42';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.requestedViewportTimeRange()).toEqual({
      startTime: 1700000400000000000n,
      endTime: 1700001000000000000n,
    });
    expect(viewState.suppressedCursorAutoPanTimeNs()).toBe(
      1700000600000000000n,
    );
    expect(new URLSearchParams(currentSearch).get('viewEndTime')).toBe(
      '2023-11-14T22:30:00Z',
    );
  });

  // Rejects a zero-width viewport range where viewStartTime equals viewEndTime.
  it('rejects equal viewStartTime and viewEndTime viewport parameters', async () => {
    currentSearch =
      '?inspectionId=insp-1&viewStartTime=2023-11-14T22:20:00Z&viewEndTime=2023-11-14T22:20:00Z';
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.requestedViewportTimeRange()).toBeNull();
    expect(new URLSearchParams(currentSearch).get('viewStartTime')).toBeNull();
    expect(new URLSearchParams(currentSearch).get('viewEndTime')).toBeNull();
  });

  // Preserves active zoom when TimelineFrameComponent consumes requestedViewportTimeRange during a URL-driven inspection switch.
  it('preserves consumed zoom when switching inspections via URL restoration', async () => {
    const viewState = TestBed.inject(ViewStateService);
    const service = TestBed.inject(SessionUrlSyncService);
    inspectionIdSignal.set('insp-prev');
    inspectionDataSignal.set(fakeData);
    timelineViewSignal.set(fakeTimelineView);
    TestBed.flushEffects();
    mockLoader.loadInspectionDataFromBackend.and.callFake(
      async (id: string) => {
        const requested = viewState.requestedViewportTimeRange();
        viewState.activeViewportTimeRange.set(requested);
        viewState.requestedViewportTimeRange.set(null);
        inspectionIdSignal.set(id);
        inspectionDataSignal.set(fakeData);
        timelineViewSignal.set(fakeTimelineView);
      },
    );
    currentSearch =
      '?inspectionId=insp-next&viewStartTime=2023-11-14T22:15:00Z&viewEndTime=2023-11-14T22:20:00Z';

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.activeViewportTimeRange()).toEqual({
      startTime: 1700000100000000000n,
      endTime: 1700000400000000000n,
    });
    const params = new URLSearchParams(currentSearch);
    expect(params.get('viewStartTime')).toBe('2023-11-14T22:15:00Z');
    expect(params.get('viewEndTime')).toBe('2023-11-14T22:20:00Z');
  });

  // Preserves active viewport zoom parameters in the URL when a filter signal updates on the same inspection.
  it('preserves activeViewportTimeRange in URL during immediate filter updates', () => {
    const viewState = TestBed.inject(ViewStateService);
    TestBed.inject(SessionUrlSyncService);
    inspectionIdSignal.set('insp-1');
    inspectionDataSignal.set(fakeData);
    timelineViewSignal.set(fakeTimelineView);
    TestBed.flushEffects();
    viewState.activeViewportTimeRange.set({
      startTime: 1700000100000000000n,
      endTime: 1700000400000000000n,
    });

    timelineQuerySignal.set('match("Pod")');
    TestBed.flushEffects();

    const params = new URLSearchParams(currentSearch);
    expect(params.get('timelineQuery')).toBe('match("Pod")');
    expect(params.get('viewStartTime')).toBe('2023-11-14T22:15:00Z');
    expect(params.get('viewEndTime')).toBe('2023-11-14T22:20:00Z');
  });

  // Clears pre-staged requestedViewportTimeRange and cursor suppression if loading the inspection fails before data is populated.
  it('clears requestedViewportTimeRange when backend inspection load produces no data', async () => {
    mockLoader.loadInspectionDataFromBackend.and.resolveTo();
    const viewState = TestBed.inject(ViewStateService);
    viewState.suppressedCursorAutoPanTimeNs.set(1700000500000000000n);
    currentSearch =
      '?inspectionId=insp-missing&viewStartTime=2023-11-14T22:15:00Z&viewEndTime=2023-11-14T22:20:00Z';
    const service = TestBed.inject(SessionUrlSyncService);

    service.openFromQueryParams();
    await flushAsyncWork();

    expect(viewState.requestedViewportTimeRange()).toBeNull();
    expect(viewState.suppressedCursorAutoPanTimeNs()).toBeNull();
  });

  // Coalesces rapid activeViewportTimeRange updates within the debounce window into a single URL write with the latest bounds.
  it('debounces rapid activeViewportTimeRange updates into one URL rewrite', () => {
    jasmine.clock().install();
    try {
      const viewState = TestBed.inject(ViewStateService);
      const childInjector = createEnvironmentInjector(
        [
          SessionUrlSyncService,
          { provide: SESSION_VIEWPORT_SYNC_DEBOUNCE_MS, useValue: 300 },
        ],
        TestBed.inject(EnvironmentInjector),
      );
      childInjector.get(SessionUrlSyncService);
      inspectionIdSignal.set('insp-1');
      inspectionDataSignal.set(fakeData);
      timelineViewSignal.set(fakeTimelineView);
      TestBed.flushEffects();
      searchHistory.length = 0;

      viewState.activeViewportTimeRange.set({
        startTime: 1700000100000000000n,
        endTime: 1700000300000000000n,
      });
      TestBed.flushEffects();
      jasmine.clock().tick(150);
      viewState.activeViewportTimeRange.set({
        startTime: 1700000200000000000n,
        endTime: 1700000400000000000n,
      });
      TestBed.flushEffects();
      jasmine.clock().tick(300);

      expect(searchHistory).toEqual([
        '?inspectionId=insp-1&viewStartTime=2023-11-14T22%3A16%3A40Z&viewEndTime=2023-11-14T22%3A20%3A00Z',
      ]);
      childInjector.destroy();
    } finally {
      jasmine.clock().uninstall();
    }
  });

  // Removes viewStartTime and viewEndTime from the URL after the debounce window when zooming back out to full-archive view.
  it('removes viewport parameters via debounced sync when activeViewportTimeRange returns to null', () => {
    jasmine.clock().install();
    try {
      const viewState = TestBed.inject(ViewStateService);
      const childInjector = createEnvironmentInjector(
        [
          SessionUrlSyncService,
          { provide: SESSION_VIEWPORT_SYNC_DEBOUNCE_MS, useValue: 300 },
        ],
        TestBed.inject(EnvironmentInjector),
      );
      childInjector.get(SessionUrlSyncService);
      viewState.activeViewportTimeRange.set({
        startTime: 1700000100000000000n,
        endTime: 1700000300000000000n,
      });
      inspectionIdSignal.set('insp-1');
      inspectionDataSignal.set(fakeData);
      timelineViewSignal.set(fakeTimelineView);
      TestBed.flushEffects();
      searchHistory.length = 0;

      viewState.activeViewportTimeRange.set(null);
      TestBed.flushEffects();
      jasmine.clock().tick(300);

      expect(searchHistory).toEqual(['?inspectionId=insp-1']);
      childInjector.destroy();
    } finally {
      jasmine.clock().uninstall();
    }
  });

  // Clears stale zoom immediately from both URL and ViewStateService when switching inspections in the UI.
  it('clears stale zoom immediately when inspectionId changes without a requested viewport', () => {
    const viewState = TestBed.inject(ViewStateService);
    TestBed.inject(SessionUrlSyncService);
    viewState.activeViewportTimeRange.set({
      startTime: 1700000200000000000n,
      endTime: 1700000400000000000n,
    });
    inspectionIdSignal.set('insp-1');
    inspectionDataSignal.set(fakeData);
    timelineViewSignal.set(fakeTimelineView);
    TestBed.flushEffects();

    inspectionIdSignal.set('insp-2');
    TestBed.flushEffects();

    expect(currentSearch).toBe('?inspectionId=insp-2');
    expect(viewState.activeViewportTimeRange()).toBeNull();
  });

  // Cancels any queued debounced viewport URL write when the service injector is destroyed before the timer fires.
  it('cancels pending debounced viewport URL writes on destroy', () => {
    jasmine.clock().install();
    try {
      const viewState = TestBed.inject(ViewStateService);
      const childInjector = createEnvironmentInjector(
        [
          SessionUrlSyncService,
          { provide: SESSION_VIEWPORT_SYNC_DEBOUNCE_MS, useValue: 300 },
        ],
        TestBed.inject(EnvironmentInjector),
      );
      childInjector.get(SessionUrlSyncService);
      inspectionIdSignal.set('insp-1');
      inspectionDataSignal.set(fakeData);
      timelineViewSignal.set(fakeTimelineView);
      TestBed.flushEffects();
      searchHistory.length = 0;

      viewState.activeViewportTimeRange.set({
        startTime: 1700000300000000000n,
        endTime: 1700000500000000000n,
      });
      TestBed.flushEffects();
      childInjector.destroy();
      jasmine.clock().tick(500);

      expect(searchHistory).toEqual([]);
    } finally {
      jasmine.clock().uninstall();
    }
  });
});
