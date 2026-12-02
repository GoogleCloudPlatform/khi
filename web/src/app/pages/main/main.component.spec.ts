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

import { TestBed, fakeAsync, flush } from '@angular/core/testing';
import { MatDialog } from '@angular/material/dialog';
import { AppComponent } from 'src/app/pages/main/main.component';
import { signal, Injector } from '@angular/core';
import { create } from '@bufbuild/protobuf';
import { Client } from '@connectrpc/connect';
import {
  PopupFormSchema,
  PopupService,
} from 'src/app/generated/api/v1/popup_pb';
import { SUPPRESSED_RELEASE_NOTES_VERSION_KEY } from 'src/app/dialogs/release-notes/release-notes-smart.component';
import { InspectionDataLoaderService } from 'src/app/services/data-loader.service';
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
});
