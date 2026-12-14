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
  Component,
  computed,
  inject,
  OnDestroy,
  OnInit,
  AfterViewInit,
  viewChild,
  ElementRef,
  ViewContainerRef,
  effect,
} from '@angular/core';
import { LayoutService } from 'src/app/services/layout/layout.service';
import { firstValueFrom, Subject } from 'rxjs';
import { MatDialog, MatDialogRef } from '@angular/material/dialog';
import {
  POPUP_MANAGER,
  PopupManager,
} from 'src/app/services/popup/popup-manager';
import { NotificationManager } from 'src/app/services/notification/notification';
import { DiffPageDataSourceServer } from 'src/app/services/frame-connection/frames/diff-page-datasource-server.service';
import { GraphPageDataSourceServer } from 'src/app/services/frame-connection/frames/graph-page-datasource-server.service';
import {
  EXTENSION_STORE,
  ExtensionStore,
} from 'src/app/extensions/extension-common/extension-store';
import { CommonModule } from '@angular/common';

import { HeaderSmartComponent } from 'src/app/header/header-smart.component';
import { TimelineToolbarSmartComponent } from 'src/app/timeline-toolbar/timeline-toolbar-smart.component';
import { IndexProgressSmartComponent } from 'src/app/index-progress/index-progress-smart.component';
import { openStartupDialog } from 'src/app/dialogs/startup/startup-smart.component';
import { openReleaseNotesDialog } from 'src/app/dialogs/release-notes/release-notes-smart.component';
import { openRemoteStorageDialog } from 'src/app/dialogs/remote-storage/remote-storage-smart.component';
import { RemoteStorageDialogMode } from 'src/app/dialogs/remote-storage/types/remote-storage-dialog.types';
import { InspectionDataLoaderService } from 'src/app/services/data-loader.service';
import { InspectionDataStore } from 'src/app/services/inspection-data-store.service';
import { RemoteStorageClientService } from 'src/app/services/api/remote-storage-client.service';
import {
  SETTINGS_STORAGE,
  SettingsStorage,
} from 'src/app/services/settings/settings-storage';
import { SessionTimeoutDialogService } from 'src/app/services/api/workbench/session-timeout-dialog.service';
import {
  RequestUserActionPopupComponent,
  RequestUserActionPopupRequest,
} from 'src/app/dialogs/request-user-action-popup/request-user-action-popup.component';

import {
  MenuManager,
  MenuItemType,
} from 'src/app/services/menu/menu-manager.service';
import { SessionUrlSyncService } from 'src/app/services/session-url-sync.service';

/**
 * AppComponent serves as the main container for the application layout.
 * It initializes GoldenLayout and manages top-level dialogs and notifications.
 */
@Component({
  templateUrl: './main.component.html',
  styleUrls: ['./main.component.scss'],
  imports: [
    CommonModule,
    HeaderSmartComponent,
    TimelineToolbarSmartComponent,
    IndexProgressSmartComponent,
  ],
  providers: [LayoutService, MenuManager, SessionUrlSyncService],
})
export class AppComponent implements OnInit, OnDestroy, AfterViewInit {
  /** Store for extension data. */
  private readonly extensionStore = inject<ExtensionStore>(EXTENSION_STORE);

  /** Synchronizes session selection and filters to and from URL query parameters. */
  private readonly sessionUrlSync = inject(SessionUrlSyncService);

  /** Settings storage. */
  private readonly settingsStorage = inject<SettingsStorage>(SETTINGS_STORAGE);

  /** Dialog service. */
  private readonly dialog = inject(MatDialog);

  /** ViewContainerRef for creating components dynamically. */
  private readonly viewContainerRef = inject(ViewContainerRef);

  /** Service for managing GoldenLayout. */
  private readonly layoutService = inject(LayoutService);

  /** Service for managing menu. */
  private readonly menuManager = inject(MenuManager);

  /** Container element for GoldenLayout. */
  readonly layoutContainer = viewChild<ElementRef>('layoutContainer');

  /** Subject for cleaning up subscriptions. */
  private readonly destroyed = new Subject<void>();

  /** Popup manager service. */
  private readonly popupManager: PopupManager = inject(POPUP_MANAGER);

  /** Data source server for diff page. */
  private readonly diffPageSourceSender: DiffPageDataSourceServer = inject(
    DiffPageDataSourceServer,
  );

  /** Data source server for graph page. */
  private readonly graphPageSourceSender: GraphPageDataSourceServer = inject(
    GraphPageDataSourceServer,
  );

  /** Notification manager service. */
  private readonly notificationManager: NotificationManager =
    inject(NotificationManager);

  /** Remote storage client service for querying capabilities and opening/saving remote archives. */
  private readonly remoteStorageClient = inject(RemoteStorageClientService);

  /** Service for loading imported inspection archives into the active workbench. */
  private readonly inspectionDataLoader = inject(InspectionDataLoaderService);

  /** Store holding the currently loaded inspection ID and metadata. */
  private readonly inspectionDataStore = inject(InspectionDataStore);

  /** Tracks component teardown to skip late async menu registration. */
  private isDestroyed = false;

  constructor() {
    // Eagerly instantiate dialog monitor to observe session expiration.
    inject(SessionTimeoutDialogService);

    let lastDialogRef: MatDialogRef<RequestUserActionPopupComponent> | null =
      null;
    let lastPopupId: string | null = null;

    effect(() => {
      const activePopup = this.popupManager.currentPopup();
      if (activePopup) {
        if (lastDialogRef && lastPopupId !== activePopup.form.id) {
          lastDialogRef.close();
          lastDialogRef = null;
        }
        if (!lastDialogRef) {
          lastPopupId = activePopup.form.id;
          lastDialogRef = this.dialog.open<
            RequestUserActionPopupComponent,
            RequestUserActionPopupRequest
          >(RequestUserActionPopupComponent, {
            data: {
              formRequest: activePopup,
            },
          });
          this.notificationManager.notify({
            title: 'KHI requests additional parameter',
            body: `Please supply ${activePopup.form.title} to proceed tasks`,
          });
        }
      } else {
        lastDialogRef?.close();
        lastDialogRef = null;
        lastPopupId = null;
      }
    });
  }

  /**
   * Initializes the component.
   * Checks for data in URL, opens startup dialog if needed, and starts monitoring popup requests.
   */
  ngOnInit() {
    this.setupMenu();
    if (
      !this.sessionUrlSync.openFromQueryParams() &&
      !this.extensionStore.tryOpenDataFromURL()
    ) {
      openStartupDialog(this.dialog);
    }
    openReleaseNotesDialog(this.dialog, this.settingsStorage);

    this.diffPageSourceSender.activate();
    this.graphPageSourceSender.activate();
  }

  /**
   * Initializes GoldenLayout after the view is initialized.
   */
  ngAfterViewInit() {
    const container = this.layoutContainer()?.nativeElement;
    if (container) {
      this.layoutService.init(container, this.viewContainerRef);
      this.layoutService.loadDefaultLayout();
    }
  }

  /**
   * Cleans up subscriptions when the component is destroyed.
   */
  ngOnDestroy(): void {
    this.isDestroyed = true;
    this.destroyed.next();
  }

  private setupMenu() {
    this.menuManager.addGroup('file', 'File', 1, 'browse');
    this.menuManager.addItem('file', {
      id: 'open-inspection',
      label: 'Open inspection dialog',
      type: MenuItemType.Button,
      icon: 'home',
      priority: 1,
      action: () => {
        openStartupDialog(this.dialog);
      },
    });
    this.menuManager.addItem('file', {
      id: 'mask-export-khi',
      label: 'Mask & Export .khi...',
      type: MenuItemType.Button,
      icon: 'visibility_off',
      priority: 2,
      action: () => {
        this.layoutService.openMaskPane();
      },
    });
    void this.registerRemoteStorageMenuItems();
    this.menuManager.addGroup('help', 'Help', 99, 'help');
    this.menuManager.addItem('help', {
      id: 'release-notes',
      label: 'Release Notes',
      type: MenuItemType.Button,
      icon: 'new_releases',
      priority: 1,
      action: () => {
        openReleaseNotesDialog(this.dialog, this.settingsStorage, true);
      },
    });
  }

  private async registerRemoteStorageMenuItems(): Promise<void> {
    const info = await this.remoteStorageClient.loadInfo();
    if (this.isDestroyed || !info.enabled) {
      return;
    }
    const labelName = info.displayName || 'Remote Storage';
    const providerIconUrl = info.icon || undefined;
    if (info.capabilities.canImport) {
      this.menuManager.addItem('file', {
        id: 'open-from-remote-storage',
        label: `Open from ${labelName}...`,
        type: MenuItemType.Button,
        icon: 'cloud_download',
        iconUrl: providerIconUrl,
        iconBadge: 'import',
        priority: 3,
        action: () => {
          void this.openFromRemoteStorage();
        },
      });
    }
    if (info.capabilities.canSave) {
      this.menuManager.addItem('file', {
        id: 'save-to-remote-storage',
        label: `Save to ${labelName}...`,
        type: MenuItemType.Button,
        icon: 'cloud_upload',
        iconUrl: providerIconUrl,
        iconBadge: 'save',
        priority: 4,
        disabled: computed(() => !this.inspectionDataStore.inspectionId()),
        action: () => {
          this.saveToRemoteStorage();
        },
      });
    }
  }

  private async openFromRemoteStorage(): Promise<void> {
    const dialogRef = openRemoteStorageDialog(this.dialog, {
      mode: RemoteStorageDialogMode.Open,
    });
    const result = await firstValueFrom(dialogRef.afterClosed());
    if (result?.mode === RemoteStorageDialogMode.Open) {
      await this.inspectionDataLoader.loadInspectionDataFromBackend(
        result.inspectionId,
      );
    }
  }

  private saveToRemoteStorage(): void {
    const inspectionId = this.inspectionDataStore.inspectionId();
    if (!inspectionId) {
      return;
    }
    const header = this.inspectionDataStore.inspectionData()?.metadata?.header;
    const defaultFileName =
      header?.suggestedFilename || header?.inspectionName || inspectionId;
    openRemoteStorageDialog(this.dialog, {
      mode: RemoteStorageDialogMode.Save,
      inspectionId,
      defaultFileName,
    });
  }
}
