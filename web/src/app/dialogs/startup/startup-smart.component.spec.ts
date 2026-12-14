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

import { ComponentFixture, TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import {
  StartupDialogSmartComponent,
  STARTUP_TIME_REFRESH_OBSERVABLE,
  openStartupDialog,
} from './startup-smart.component';
import { StartupDialogLayoutComponent } from 'src/app/dialogs/startup/components/startup-dialog-layout.component';
import { computed, signal } from '@angular/core';
import { MatDialog, MatDialogRef } from '@angular/material/dialog';
import {
  BACKEND_API,
  BackendAPI,
} from 'src/app/services/api/backend-api-interface';
import { InspectionClient } from 'src/app/services/api/backend-api.service';
import { InspectionDataLoaderService } from 'src/app/services/data-loader.service';
import { ProgressDialogService } from 'src/app/services/progress/progress-dialog.service';
import { BACKEND_SYNC } from 'src/app/services/api/backend-sync.service';
import { BackendConnectionStatus } from 'src/app/services/api/backend-sync-interface';
import {
  InspectionHeaderSchema,
  InspectionListItem,
  InspectionListItemSchema,
} from 'src/app/generated/api/v1/inspection_pb';
import { RemoteStorageSmartComponent } from 'src/app/dialogs/remote-storage/remote-storage-smart.component';
import {
  RemoteStorageDialogMode,
  RemoteStorageDialogResult,
} from 'src/app/dialogs/remote-storage/types/remote-storage-dialog.types';
import {
  RemoteStorageClientService,
  RemoteStorageInfoViewModel,
} from 'src/app/services/api/remote-storage-client.service';
import {
  ParameterFormValidationTiming,
  ParameterHintType,
  ParameterInputType,
} from 'src/app/common/schema/form-types';

import { of, throwError } from 'rxjs';
import {
  EXTENSION_STORE,
  ExtensionStore,
} from 'src/app/extensions/extension-common/extension-store';
import { By } from '@angular/platform-browser';
import { NewInspectionDialogComponent } from 'src/app/dialogs/new-inspection/new-inspection-smart.component';
import { JobCommandInputSmartComponent } from 'src/app/dialogs/job-command-input/job-command-input-smart.component';

describe('StartupDialogComponent', () => {
  let component: ComponentFixture<StartupDialogSmartComponent>;

  let backendAPISpy: jasmine.SpyObj<BackendAPI>;
  let dialogSpy: jasmine.SpyObj<MatDialog>;
  let dialogRefSpy: jasmine.SpyObj<MatDialogRef<void>>;
  let inspectionsSignal: ReturnType<
    typeof signal<readonly InspectionListItem[]>
  >;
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
  let mockInspectionClient: {
    inspectionID: string;
    dryrunDirect: jasmine.Spy;
    run: jasmine.Spy;
  };

  beforeEach(async () => {
    backendAPISpy = jasmine.createSpyObj<BackendAPI>('BackendAPIService', [
      'patchInspection',
      'createInspection',
      'setEnabledFeatures',
    ]);
    backendAPISpy.patchInspection.and.returnValue(of());
    mockInspectionClient = {
      inspectionID: 'test-inspection-id',
      dryrunDirect: jasmine.createSpy('dryrunDirect').and.returnValue(
        of({
          metadata: {
            form: [],
            query: [],
            plan: { tasks: [] },
          },
        }),
      ),
      run: jasmine.createSpy('run').and.returnValue(of(undefined)),
    };
    backendAPISpy.createInspection.and.returnValue(
      of(mockInspectionClient as unknown as InspectionClient),
    );
    backendAPISpy.setEnabledFeatures.and.returnValue(of(undefined));

    dialogSpy = jasmine.createSpyObj<MatDialog>('MatDialog', ['open']);
    dialogRefSpy = jasmine.createSpyObj<MatDialogRef<void>>('MatDialogRef', [
      'close',
    ]);
    inspectionsSignal = signal<readonly InspectionListItem[]>([]);
    const disabledInfo: RemoteStorageInfoViewModel = {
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
      disabledInfo,
    );
    remoteStorageClientMock = {
      info: remoteStorageInfoSignal,
      enabled: computed(() => remoteStorageInfoSignal()?.enabled ?? false),
      displayName: computed(() => remoteStorageInfoSignal()?.displayName ?? ''),
      icon: computed(() => remoteStorageInfoSignal()?.icon ?? ''),
      capabilities: computed(
        () =>
          remoteStorageInfoSignal()?.capabilities ?? disabledInfo.capabilities,
      ),
      parameterSpecs: computed(
        () => remoteStorageInfoSignal()?.parameterSpecs ?? [],
      ),
      loadInfo: jasmine
        .createSpy('loadInfo')
        .and.callFake(async () => remoteStorageInfoSignal() ?? disabledInfo),
    };

    TestBed.configureTestingModule({
      providers: [
        ...ProgressDialogService.providers(),
        {
          provide: MatDialogRef,
          useValue: dialogRefSpy,
        },
        {
          provide: MatDialog,
          useValue: dialogSpy,
        },
        {
          provide: BACKEND_API,
          useValue: backendAPISpy,
        },
        {
          provide: BACKEND_SYNC,
          useValue: {
            inspections: inspectionsSignal,
            connectionStatus: signal(BackendConnectionStatus.Connected),
          },
        },
        {
          provide: EXTENSION_STORE,
          useValue: new ExtensionStore(),
        },
        {
          provide: InspectionDataLoaderService,
          useClass: InspectionDataLoaderService,
        },
        {
          provide: STARTUP_TIME_REFRESH_OBSERVABLE,
          useValue: of(0),
        },
        {
          provide: RemoteStorageClientService,
          useValue: remoteStorageClientMock,
        },
      ],
    });
    component = TestBed.createComponent(StartupDialogSmartComponent);
    component.detectChanges();
  });

  afterEach(() => {
    component?.destroy();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('should save title to backend', () => {
    const layoutEl = component.debugElement.query(
      By.directive(StartupDialogLayoutComponent),
    );
    layoutEl.triggerEventHandler('changeInspectionTitle', {
      id: 'test-task',
      changeTo: 'New Title',
    });
    expect(backendAPISpy.patchInspection).toHaveBeenCalledOnceWith(
      'test-task',
      {
        name: 'New Title',
      },
    );
  });

  function createJobCommandDialogRefSpy(result: unknown) {
    return {
      close: jasmine.createSpy('close'),
      afterClosed: jasmine.createSpy('afterClosed').and.returnValue(of(result)),
    };
  }

  function setupJobCommandDialogOpenSpy(parsedCommand: unknown) {
    dialogSpy.open.and.callFake((componentClass: unknown) => {
      if (componentClass === JobCommandInputSmartComponent) {
        return createJobCommandDialogRefSpy(
          parsedCommand,
        ) as unknown as MatDialogRef<unknown>;
      }
      return {
        close: jasmine.createSpy('close'),
        afterClosed: jasmine
          .createSpy('afterClosed')
          .and.returnValue(of(undefined)),
      } as unknown as MatDialogRef<unknown>;
    });
  }

  function triggerStartFromJobCommand(
    fixture: ComponentFixture<StartupDialogSmartComponent>,
  ): Promise<void> {
    return (
      fixture.componentInstance as unknown as {
        startFromJobCommand: () => Promise<void>;
      }
    ).startFromJobCommand();
  }

  it('should call startFromJobCommand when layout emits startFromJobCommand', () => {
    spyOn(
      component.componentInstance as unknown as {
        startFromJobCommand: () => Promise<void>;
      },
      'startFromJobCommand',
    );
    const layoutEl = component.debugElement.query(
      By.directive(StartupDialogLayoutComponent),
    );
    layoutEl.triggerEventHandler('startFromJobCommand', null);

    expect(
      (
        component.componentInstance as unknown as {
          startFromJobCommand: () => Promise<void>;
        }
      ).startFromJobCommand,
    ).toHaveBeenCalled();
  });

  it('should do nothing when Job Command dialog is dismissed without input', async () => {
    const dialogRefSpy = createJobCommandDialogRefSpy(undefined);
    dialogSpy.open.and.returnValue(
      dialogRefSpy as unknown as MatDialogRef<unknown>,
    );

    await triggerStartFromJobCommand(component);

    expect(dialogSpy.open).toHaveBeenCalled();
    expect(backendAPISpy.createInspection).not.toHaveBeenCalled();
  });

  it('should create, configure features, dryrun, and run inspection when dryrun has no errors', async () => {
    const parsedCommand = {
      inspectionType: 'gke',
      features: ['feature-a'],
      parameters: { cluster: 'my-cluster' },
    };
    setupJobCommandDialogOpenSpy(parsedCommand);

    await triggerStartFromJobCommand(component);

    expect(backendAPISpy.createInspection).toHaveBeenCalledWith('gke');
    expect(backendAPISpy.setEnabledFeatures).toHaveBeenCalledWith(
      'test-inspection-id',
      { 'feature-a': true },
    );
    expect(mockInspectionClient.dryrunDirect).toHaveBeenCalledWith({
      cluster: 'my-cluster',
    });
    expect(mockInspectionClient.run).toHaveBeenCalledWith({
      cluster: 'my-cluster',
    });
  });

  it('should fall back to opening NewInspectionDialogComponent when dryrun has errors', async () => {
    const parsedCommand = {
      inspectionType: 'gke',
      features: ['feature-a'],
      parameters: { cluster: 'my-cluster' },
    };
    setupJobCommandDialogOpenSpy(parsedCommand);

    mockInspectionClient.dryrunDirect.and.returnValue(
      of({
        metadata: {
          form: [
            {
              id: 'cluster',
              type: ParameterInputType.Text,
              label: 'Cluster',
              description: '',
              hint: 'Required',
              hintType: ParameterHintType.Error,
              default: '',
              readonly: false,
              suggestions: [],
              validationTiming: ParameterFormValidationTiming.Blur,
            },
          ],
          query: [],
          plan: { tasks: [] },
        },
      }),
    );

    await triggerStartFromJobCommand(component);

    expect(backendAPISpy.createInspection).toHaveBeenCalledWith('gke');
    expect(mockInspectionClient.run).not.toHaveBeenCalled();
    expect(dialogSpy.open).toHaveBeenCalledTimes(3);
    expect(dialogSpy.open).toHaveBeenCalledWith(
      NewInspectionDialogComponent,
      jasmine.objectContaining({
        data: {
          initialInspectionTypeId: 'gke',
          initialFeatureIds: ['feature-a'],
          initialParameters: { cluster: 'my-cluster' },
        },
      }),
    );
  });

  it('should fall back to opening NewInspectionDialogComponent when API call fails', async () => {
    const parsedCommand = {
      inspectionType: 'gke',
      features: ['feature-a'],
      parameters: { cluster: 'my-cluster' },
    };
    setupJobCommandDialogOpenSpy(parsedCommand);

    backendAPISpy.createInspection.and.returnValue(
      throwError(() => new Error('API error')),
    );

    await triggerStartFromJobCommand(component);

    expect(backendAPISpy.createInspection).toHaveBeenCalledWith('gke');
    expect(dialogSpy.open).toHaveBeenCalledTimes(3);
    expect(dialogSpy.open).toHaveBeenCalledWith(
      NewInspectionDialogComponent,
      jasmine.objectContaining({
        data: {
          initialInspectionTypeId: 'gke',
          initialFeatureIds: ['feature-a'],
          initialParameters: { cluster: 'my-cluster' },
        },
      }),
    );
    expect(mockInspectionClient.run).not.toHaveBeenCalled();
  });

  it('should skip setEnabledFeatures when parsed command has no features', async () => {
    const parsedCommand = {
      inspectionType: 'gke',
      features: [],
      parameters: { cluster: 'my-cluster' },
    };
    setupJobCommandDialogOpenSpy(parsedCommand);

    await triggerStartFromJobCommand(component);

    expect(backendAPISpy.createInspection).toHaveBeenCalledWith('gke');
    expect(backendAPISpy.setEnabledFeatures).not.toHaveBeenCalled();
    expect(mockInspectionClient.dryrunDirect).toHaveBeenCalledWith({
      cluster: 'my-cluster',
    });
    expect(mockInspectionClient.run).toHaveBeenCalledWith({
      cluster: 'my-cluster',
    });
  });

  // Verifies remote storage info loads on init and surfaces display names to the startup layout when enabled.
  it('loads remote storage info on init and exposes import and save display names when enabled', () => {
    remoteStorageInfoSignal.set({
      enabled: true,
      displayName: 'Shared Archive',
      description: 'Remote storage',
      icon: 'assets/icons/google_drive.svg',
      capabilities: {
        canList: true,
        canImport: true,
        canSave: true,
        supportsFolders: true,
        supportsOverwrite: true,
        supportsUriLookup: false,
      },
      parameterSpecs: [],
    });
    component.detectChanges();

    const layout = component.debugElement.query(
      By.directive(StartupDialogLayoutComponent),
    ).componentInstance as StartupDialogLayoutComponent;

    expect(remoteStorageClientMock.loadInfo).toHaveBeenCalledTimes(1);
    expect(layout.remoteStorageImportDisplayName()).toBe('Shared Archive');
    expect(layout.remoteStorageSaveDisplayName()).toBe('Shared Archive');
    expect(layout.remoteStorageIcon()).toBe('assets/icons/google_drive.svg');
  });

  // Verifies startup dialog falls back to Remote Storage label when backend displayName is empty.
  it('falls back to Remote Storage display name when enabled backend omits displayName', () => {
    remoteStorageInfoSignal.set({
      enabled: true,
      displayName: '',
      description: '',
      icon: '',
      capabilities: {
        canList: true,
        canImport: true,
        canSave: true,
        supportsFolders: false,
        supportsOverwrite: false,
        supportsUriLookup: false,
      },
      parameterSpecs: [],
    });
    component.detectChanges();

    const layout = component.debugElement.query(
      By.directive(StartupDialogLayoutComponent),
    ).componentInstance as StartupDialogLayoutComponent;

    expect(layout.remoteStorageImportDisplayName()).toBe('Remote Storage');
    expect(layout.remoteStorageSaveDisplayName()).toBe('Remote Storage');
  });

  // Verifies opening from remote storage loads the imported inspection and closes the startup dialog.
  it('opens RemoteStorageDialog in Open mode, loads imported inspection, and closes startup dialog', async () => {
    const loader = TestBed.inject(InspectionDataLoaderService);
    const loadSpy = spyOn(
      loader,
      'loadInspectionDataFromBackend',
    ).and.resolveTo();
    const remoteDialogRef = jasmine.createSpyObj<
      MatDialogRef<
        RemoteStorageSmartComponent,
        RemoteStorageDialogResult | null
      >
    >('MatDialogRef', ['afterClosed']);
    remoteDialogRef.afterClosed.and.returnValue(
      of({
        mode: RemoteStorageDialogMode.Open,
        inspectionId: 'insp-imported-99',
        inspectionName: 'Imported Cluster',
      }),
    );
    dialogSpy.open.and.returnValue(remoteDialogRef);
    const layoutEl = component.debugElement.query(
      By.directive(StartupDialogLayoutComponent),
    );

    layoutEl.triggerEventHandler('openFromRemoteStorage', null);
    await Promise.resolve();
    await Promise.resolve();

    expect(dialogSpy.open).toHaveBeenCalledWith(
      RemoteStorageSmartComponent,
      jasmine.objectContaining({
        data: { mode: RemoteStorageDialogMode.Open },
      }),
    );
    expect(loadSpy).toHaveBeenCalledOnceWith('insp-imported-99');
    expect(dialogRefSpy.close).toHaveBeenCalledTimes(1);
  });

  // Verifies saving a completed inspection opens RemoteStorageDialog in Save mode with inspectionId and defaultFileName.
  it('opens RemoteStorageDialog in Save mode with defaultFileName for completed inspection', () => {
    inspectionsSignal.set([
      create(InspectionListItemSchema, {
        id: 'insp-done-1',
        header: create(InspectionHeaderSchema, {
          inspectionName: 'Prod Outage',
          suggestedFilename: 'prod-outage.khi',
        }),
      }),
    ]);
    component.detectChanges();
    const layoutEl = component.debugElement.query(
      By.directive(StartupDialogLayoutComponent),
    );

    layoutEl.triggerEventHandler(
      'saveInspectionToRemoteStorage',
      'insp-done-1',
    );

    expect(dialogSpy.open).toHaveBeenCalledWith(
      RemoteStorageSmartComponent,
      jasmine.objectContaining({
        data: {
          mode: RemoteStorageDialogMode.Save,
          inspectionId: 'insp-done-1',
          defaultFileName: 'prod-outage.khi',
        },
      }),
    );
  });

  // Verifies openStartupDialog configures default sizing wide enough for sidebar and inspection cards.
  it('opens StartupDialogSmartComponent with 960px minimum width and forwards config overrides', () => {
    openStartupDialog(dialogSpy, { disableClose: true });

    expect(dialogSpy.open).toHaveBeenCalledWith(StartupDialogSmartComponent, {
      maxWidth: '100vw',
      minWidth: '960px',
      maxHeight: '600px',
      panelClass: 'startup-modalbox',
      disableClose: true,
    });
  });
});
