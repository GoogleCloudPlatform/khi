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

import {
  TestBed,
  fakeAsync,
  flush,
  flushMicrotasks,
} from '@angular/core/testing';
import { MatDialog, MatDialogRef } from '@angular/material/dialog';
import { AppComponent } from 'src/app/pages/main/main.component';
import { computed, signal, Injector } from '@angular/core';
import { of } from 'rxjs';
import { create } from '@bufbuild/protobuf';
import { Client } from '@connectrpc/connect';
import {
  PopupFormSchema,
  PopupService,
} from 'src/app/generated/api/v1/popup_pb';
import { SUPPRESSED_RELEASE_NOTES_VERSION_KEY } from 'src/app/dialogs/release-notes/release-notes-smart.component';
import { RemoteStorageSmartComponent } from 'src/app/dialogs/remote-storage/remote-storage-smart.component';
import {
  RemoteStorageDialogMode,
  RemoteStorageDialogResult,
} from 'src/app/dialogs/remote-storage/types/remote-storage-dialog.types';
import {
  RemoteStorageClientService,
  RemoteStorageInfoViewModel,
} from 'src/app/services/api/remote-storage-client.service';
import { InspectionDataLoaderService } from 'src/app/services/data-loader.service';
import { InspectionDataStore } from 'src/app/services/inspection-data-store.service';
import { InspectionData } from 'src/app/store/domain/inspection-data';
import {
  WINDOW_CONNECTION_PROVIDER,
  WindowConnectorService,
} from 'src/app/services/frame-connection/window-connector.service';
import { InMemoryWindowConnectionProvider } from 'src/app/services/frame-connection/window-connection-provider.service';
import { provideHttpClient, withXhr } from '@angular/common/http';
import { LayoutService } from 'src/app/services/layout/layout.service';
import { POPUP_MANAGER } from 'src/app/services/popup/popup-manager';
import { MockPopupManager } from 'src/app/services/popup/mock';
import { DiffPageDataSourceServer } from 'src/app/services/frame-connection/frames/diff-page-datasource-server.service';
import { GraphPageDataSourceServer } from 'src/app/services/frame-connection/frames/graph-page-datasource-server.service';
import {
  EXTENSION_STORE,
  ExtensionStore,
} from 'src/app/extensions/extension-common/extension-store';
import { BACKEND_API } from 'src/app/services/api/backend-api-interface';
import { BACKEND_SYNC } from 'src/app/services/api/backend-sync.service';
import { MenuManager } from 'src/app/services/menu/menu-manager.service';
import { NoopAnimationsModule } from '@angular/platform-browser/animations';
import { PROGRESS_DIALOG_STATUS_UPDATOR } from 'src/app/services/progress/progress-interface';
import { BackendConnectionStatus } from 'src/app/services/api/backend-sync-interface';
import { InspectionListItem } from 'src/app/generated/api/v1/inspection_pb';
import {
  SESSION_LOCATION_ADAPTER,
  SessionLocationAdapter,
} from 'src/app/services/session-url-sync.service';
import {
  SETTINGS_STORAGE,
  SettingsStorage,
} from 'src/app/services/settings/settings-storage';
import { VERSION } from 'src/environments/version';

describe('AppComponent', () => {
  let extensionStore: ExtensionStore;
  let currentSearch: string;
  let mockLocationAdapter: SessionLocationAdapter;
  let mockLayoutService: jasmine.SpyObj<LayoutService>;
  let mockSettingsStorage: SettingsStorage;
  let remoteStorageInfoSignal: ReturnType<
    typeof signal<RemoteStorageInfoViewModel | null>
  >;
  let remoteStorageClientMock: {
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
  };
  let inspectionIdSignal: ReturnType<typeof signal<string | null>>;
  let inspectionDataSignal: ReturnType<
    typeof signal<Pick<InspectionData, 'metadata'> | null>
  >;

  beforeEach(async () => {
    extensionStore = new ExtensionStore();
    currentSearch = '';
    mockLocationAdapter = {
      getSearch: () => currentSearch,
      replaceSearch: (search: string) => {
        currentSearch = search;
      },
    };
    mockLayoutService = jasmine.createSpyObj<LayoutService>('LayoutService', [
      'init',
      'loadDefaultLayout',
      'openMaskPane',
    ]);
    mockSettingsStorage = {
      getItem: (key: string) =>
        key === SUPPRESSED_RELEASE_NOTES_VERSION_KEY ? VERSION : null,
      setItem: () => {},
    };
    const disabledRemoteInfo: RemoteStorageInfoViewModel = {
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
    };
    remoteStorageInfoSignal = signal<RemoteStorageInfoViewModel | null>(
      disabledRemoteInfo,
    );
    remoteStorageClientMock = {
      info: remoteStorageInfoSignal,
      enabled: computed(() => remoteStorageInfoSignal()?.enabled ?? false),
      displayName: computed(() => remoteStorageInfoSignal()?.displayName ?? ''),
      icon: computed(() => remoteStorageInfoSignal()?.icon ?? ''),
      capabilities: computed(
        () =>
          remoteStorageInfoSignal()?.capabilities ??
          disabledRemoteInfo.capabilities,
      ),
      parameterSpecs: computed(
        () => remoteStorageInfoSignal()?.parameterSpecs ?? [],
      ),
      loadInfo: jasmine
        .createSpy('loadInfo')
        .and.callFake(
          async () => remoteStorageInfoSignal() ?? disabledRemoteInfo,
        ),
    };
    inspectionIdSignal = signal<string | null>(null);
    inspectionDataSignal = signal<Pick<InspectionData, 'metadata'> | null>(
      null,
    );

    await TestBed.configureTestingModule({
      imports: [NoopAnimationsModule],
      providers: [
        {
          provide: EXTENSION_STORE,
          useValue: extensionStore,
        },
        {
          provide: PROGRESS_DIALOG_STATUS_UPDATOR,
          useValue: {
            show: () => {},
            dismiss: () => {},
            updateProgress: () => {},
          },
        },
        InspectionDataLoaderService,
        WindowConnectorService,
        {
          provide: WINDOW_CONNECTION_PROVIDER,
          useValue: new InMemoryWindowConnectionProvider(),
        },
        {
          provide: POPUP_MANAGER,
          useValue: new MockPopupManager(),
        },
        {
          provide: BACKEND_API,
          useValue: {},
        },
        {
          provide: BACKEND_SYNC,
          useValue: {
            connectionStatus: signal(BackendConnectionStatus.Connected),
            inspections: signal<readonly InspectionListItem[]>([]),
          },
        },
        provideHttpClient(withXhr()),
        DiffPageDataSourceServer,
        GraphPageDataSourceServer,
        MenuManager,
        {
          provide: SESSION_LOCATION_ADAPTER,
          useValue: mockLocationAdapter,
        },
        {
          provide: SETTINGS_STORAGE,
          useValue: mockSettingsStorage,
        },
        {
          provide: RemoteStorageClientService,
          useValue: remoteStorageClientMock,
        },
        {
          provide: InspectionDataStore,
          useValue: {
            inspectionId: inspectionIdSignal.asReadonly(),
            inspectionData: inspectionDataSignal.asReadonly(),
            timelineView: signal(null).asReadonly(),
            setNewInspectionData: () => {},
          },
        },
      ],
    })
      .overrideComponent(AppComponent, {
        remove: { providers: [LayoutService] },
        add: {
          providers: [{ provide: LayoutService, useValue: mockLayoutService }],
        },
      })
      .compileComponents();
    extensionStore.injector = TestBed.inject(Injector);
  });

  afterEach(() => {
    TestBed.inject(MatDialog).closeAll();
  });

  it('should create the app', fakeAsync(() => {
    const fixture = TestBed.createComponent(AppComponent);
    const app = fixture.componentInstance;
    expect(app).toBeTruthy();
    fixture.destroy();
    flush();
  }));

  it('should reopen dialog when popup changes to a different id directly', fakeAsync(() => {
    const popupManager = TestBed.inject(POPUP_MANAGER) as MockPopupManager;
    const fixture = TestBed.createComponent(AppComponent);
    fixture.detectChanges();

    const dummyClient = {
      validatePopupAnswer: () =>
        Promise.resolve({
          id: 'test',
          validationError: '',
          $typeName: 'api.v1.ValidatePopupAnswerResponse',
        }),
      submitPopupAnswer: () =>
        Promise.resolve({
          $typeName: 'api.v1.SubmitPopupAnswerResponse',
        }),
    } as unknown as Client<typeof PopupService>;

    // Show popup 1
    popupManager.setCurrentPopup({
      form: create(PopupFormSchema, {
        id: 'popup-1',
        title: 'Title 1',
        description: 'Desc 1',
        payload: { case: 'text', value: { placeholder: '' } },
      }),
      client: dummyClient,
    });
    TestBed.flushEffects();

    // Directly transition to popup 2 with different ID
    popupManager.setCurrentPopup({
      form: create(PopupFormSchema, {
        id: 'popup-2',
        title: 'Title 2',
        description: 'Desc 2',
        payload: { case: 'text', value: { placeholder: '' } },
      }),
      client: dummyClient,
    });
    TestBed.flushEffects();

    // Dismiss popups
    popupManager.setCurrentPopup(null);
    TestBed.flushEffects();

    fixture.destroy();
    flush();
  }));

  it('should load inspection from query params on init when inspectionId is present', fakeAsync(() => {
    currentSearch = '?inspectionId=insp-1';
    const dataLoader = TestBed.inject(InspectionDataLoaderService);
    spyOn(dataLoader, 'loadInspectionDataFromBackend').and.returnValue(
      Promise.resolve(),
    );

    const fixture = TestBed.createComponent(AppComponent);
    fixture.detectChanges();

    expect(dataLoader.loadInspectionDataFromBackend).toHaveBeenCalledWith(
      'insp-1',
    );
    fixture.destroy();
    flush();
  }));

  // Verifies File menu omits remote storage actions when remote storage is disabled.
  it('omits remote storage File menu items when remote storage is disabled', fakeAsync(() => {
    const fixture = TestBed.createComponent(AppComponent);
    fixture.detectChanges();
    flushMicrotasks();

    const menuManager = fixture.debugElement.injector.get(MenuManager);
    const fileItems =
      menuManager.groups().find((group) => group.id === 'file')?.items ?? [];
    const itemIds = fileItems.map((item) => item.id);

    expect(itemIds).not.toContain('open-from-remote-storage');
    expect(itemIds).not.toContain('save-to-remote-storage');
    fixture.destroy();
    flush();
  }));

  // Verifies enabled remote storage registers Open and Save File menu items, reflects active inspection disabled state, and opens dialogs.
  it('registers remote storage File menu items when enabled and triggers Open and Save dialogs', fakeAsync(() => {
    remoteStorageInfoSignal.set({
      enabled: true,
      displayName: 'Cloud Archive',
      description: 'Shared archives',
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
    });
    const dataLoader = TestBed.inject(InspectionDataLoaderService);
    const loadSpy = spyOn(
      dataLoader,
      'loadInspectionDataFromBackend',
    ).and.resolveTo();
    const dialog = TestBed.inject(MatDialog);
    const remoteDialogRef = jasmine.createSpyObj<
      MatDialogRef<
        RemoteStorageSmartComponent,
        RemoteStorageDialogResult | null
      >
    >('MatDialogRef', ['afterClosed']);
    remoteDialogRef.afterClosed.and.returnValue(
      of({
        mode: RemoteStorageDialogMode.Open,
        inspectionId: 'insp-remote-7',
        inspectionName: 'Remote Cluster',
      }),
    );
    const openSpy = spyOn(dialog, 'open').and.returnValue(remoteDialogRef);

    const fixture = TestBed.createComponent(AppComponent);
    fixture.detectChanges();
    flushMicrotasks();

    const menuManager = fixture.debugElement.injector.get(MenuManager);
    const fileItems =
      menuManager.groups().find((group) => group.id === 'file')?.items ?? [];
    const openItem = fileItems.find(
      (item) => item.id === 'open-from-remote-storage',
    );
    const saveItem = fileItems.find(
      (item) => item.id === 'save-to-remote-storage',
    );

    expect(openItem?.label).toBe('Open from Cloud Archive...');
    expect(openItem?.iconUrl).toBe('assets/icons/google_drive.svg');
    expect(openItem?.iconBadge).toBe('import');
    expect(saveItem?.label).toBe('Save to Cloud Archive...');
    expect(saveItem?.iconUrl).toBe('assets/icons/google_drive.svg');
    expect(saveItem?.iconBadge).toBe('save');
    expect(saveItem?.disabled()).toBeTrue();

    const dialogCallsBeforeSave = openSpy.calls.count();
    saveItem?.action();
    expect(openSpy.calls.count()).toBe(dialogCallsBeforeSave);

    openItem?.action();
    flushMicrotasks();
    expect(openSpy).toHaveBeenCalledWith(
      RemoteStorageSmartComponent,
      jasmine.objectContaining({
        data: { mode: RemoteStorageDialogMode.Open },
      }),
    );
    expect(loadSpy).toHaveBeenCalledOnceWith('insp-remote-7');

    inspectionIdSignal.set('insp-active-2');
    inspectionDataSignal.set({
      metadata: {
        header: {
          inspectionType: 'gke',
          inspectionName: 'Active Cluster',
          inspectTimeUnixSeconds: 0,
          startTimeUnixSeconds: 0,
          endTimeUnixSeconds: 0,
          suggestedFilename: 'active-cluster.khi',
          fileSize: 0,
        },
        queries: [],
      },
    });

    expect(saveItem?.disabled()).toBeFalse();

    saveItem?.action();
    expect(openSpy).toHaveBeenCalledWith(
      RemoteStorageSmartComponent,
      jasmine.objectContaining({
        data: {
          mode: RemoteStorageDialogMode.Save,
          inspectionId: 'insp-active-2',
          defaultFileName: 'active-cluster.khi',
        },
      }),
    );
    fixture.destroy();
    flush();
  }));
});
