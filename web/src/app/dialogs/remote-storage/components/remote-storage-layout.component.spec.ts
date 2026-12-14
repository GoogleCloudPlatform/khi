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
import { MatIconTestingModule } from '@angular/material/icon/testing';
import { By } from '@angular/platform-browser';
import { RemoteStorageLayoutComponent } from 'src/app/dialogs/remote-storage/components/remote-storage-layout.component';
import {
  RemoteStorageDialogMode,
  RemoteStorageParameterChangeEvent,
  RemoteStorageTransferPhase,
} from 'src/app/dialogs/remote-storage/types/remote-storage-dialog.types';
import {
  RemoteSaveConflictPolicy,
  RemoteStorageEntryKind,
} from 'src/app/generated/api/v1/remote_storage_pb';
import { RemoteStorageEntryViewModel } from 'src/app/services/api/remote-storage-client.service';

describe('RemoteStorageLayoutComponent', () => {
  let fixture: ComponentFixture<RemoteStorageLayoutComponent>;
  let component: RemoteStorageLayoutComponent;

  const sampleFolder: RemoteStorageEntryViewModel = {
    id: 'folder-1',
    name: 'Incidents',
    kind: RemoteStorageEntryKind.FOLDER,
    sizeBytes: 0,
    modifiedTimeMs: null,
    webUrl: '',
    parentFolderId: 'root',
  };

  const sampleFile: RemoteStorageEntryViewModel = {
    id: 'file-1',
    name: 'cluster-prod.khi',
    kind: RemoteStorageEntryKind.INSPECTION_FILE,
    sizeBytes: 2048,
    modifiedTimeMs: 1700000000000,
    webUrl: 'https://storage.example.com/files/file-1',
    parentFolderId: 'root',
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [RemoteStorageLayoutComponent, MatIconTestingModule],
    }).compileComponents();

    fixture = TestBed.createComponent(RemoteStorageLayoutComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('mode', RemoteStorageDialogMode.Open);
    fixture.componentRef.setInput('displayName', 'Cloud Archive');
    fixture.detectChanges();
  });

  // Verifies the header and primary action button render dynamic Open and Save labels using displayName.
  it('renders dynamic titles and primary action labels for Open and Save modes', () => {
    const openTitle = fixture.debugElement
      .query(By.css('.dialog-title'))
      .nativeElement.textContent.trim();
    const openActionLabel = fixture.debugElement
      .query(By.css('.primary-action-button'))
      .nativeElement.textContent.trim();

    fixture.componentRef.setInput('mode', RemoteStorageDialogMode.Save);
    fixture.componentRef.setInput('displayName', 'Team Storage');
    fixture.detectChanges();
    const saveTitle = fixture.debugElement
      .query(By.css('.dialog-title'))
      .nativeElement.textContent.trim();
    const saveActionLabel = fixture.debugElement
      .query(By.css('.primary-action-button'))
      .nativeElement.textContent.trim();

    expect(openTitle).toBe('Open from Cloud Archive');
    expect(openActionLabel).toBe('Open');
    expect(saveTitle).toBe('Save to Team Storage');
    expect(saveActionLabel).toBe('Save');
    expect(fixture.debugElement.query(By.css('.dialog-subtitle'))).toBeNull();
    expect(fixture.debugElement.query(By.css('.dialog-title-icon'))).toBeNull();

    fixture.componentRef.setInput(
      'providerIcon',
      'assets/icons/google_drive.svg',
    );
    fixture.detectChanges();
    const titleIcon = fixture.debugElement.query(By.css('.dialog-title-icon'));
    const baseImg = titleIcon.query(By.css('.provider-base-icon'));
    const saveBadge = titleIcon.query(By.css('.action-badge.action-save'));
    expect(titleIcon).toBeTruthy();
    expect(baseImg.nativeElement.getAttribute('src')).toBe(
      'assets/icons/google_drive.svg',
    );
    expect(saveBadge).toBeTruthy();
  });

  // Verifies the dynamic parameter bar is hidden when no parameter fields are provided and emits updates when present.
  it('hides parameter bar when empty and emits parameterChange and applyParameters when populated', () => {
    const initialBar = fixture.debugElement.query(By.css('.parameter-bar'));
    const changes: RemoteStorageParameterChangeEvent[] = [];
    let applyCount = 0;
    component.parameterChange.subscribe((ev) => changes.push(ev));
    component.applyParameters.subscribe(() => applyCount++);

    fixture.componentRef.setInput('parameterFields', [
      {
        key: 'bucket',
        label: 'Bucket',
        description: 'Storage bucket name',
        placeholder: 'my-bucket',
        required: true,
        value: '',
        errorMessage: 'Bucket is required.',
      },
    ]);
    fixture.detectChanges();

    const inputEl = fixture.debugElement.query(By.css('#remote-param-bucket'))
      .nativeElement as HTMLInputElement;
    inputEl.value = 'prod-bucket';
    inputEl.dispatchEvent(new Event('input'));
    fixture.debugElement
      .query(By.css('.apply-parameters-button'))
      .nativeElement.click();

    expect(initialBar).toBeNull();
    expect(
      fixture.debugElement
        .query(By.css('.field-error'))
        .nativeElement.textContent.trim(),
    ).toBe('Bucket is required.');
    expect(changes).toEqual([{ key: 'bucket', value: 'prod-bucket' }]);
    expect(applyCount).toBe(1);
  });

  // Verifies breadcrumb clicks navigate to ancestor folders and external folder link renders when URL is provided.
  it('renders breadcrumbs, external folder link, and emits navigateToFolder on click', () => {
    const navigatedFolderIds: string[] = [];
    component.navigateToFolder.subscribe((id) => navigatedFolderIds.push(id));
    fixture.componentRef.setInput('breadcrumbs', [
      { folderId: 'root', name: 'Root' },
      { folderId: 'child', name: 'Child' },
    ]);
    fixture.componentRef.setInput(
      'currentFolderWebUrl',
      'https://storage.example.com/folders/child',
    );
    fixture.detectChanges();

    const rootButton = fixture.debugElement.query(By.css('.breadcrumb-link'));
    rootButton.nativeElement.click();
    const externalLink = fixture.debugElement.query(
      By.css('.external-folder-link'),
    );

    expect(navigatedFolderIds).toEqual(['root']);
    expect(externalLink.nativeElement.getAttribute('href')).toBe(
      'https://storage.example.com/folders/child',
    );
    expect(externalLink.nativeElement.getAttribute('target')).toBe('_blank');
    expect(externalLink.nativeElement.textContent).toContain(
      'Open in Cloud Archive',
    );
    expect(
      fixture.debugElement
        .query(By.css('.breadcrumb-current'))
        .nativeElement.textContent.trim(),
    ).toBe('Child');
  });

  // Verifies entry selection, double-click navigation, trailing folder open button, and Load More pagination.
  it('emits selection, double-click, folder-open, and loadMore events for entries', () => {
    const selected: RemoteStorageEntryViewModel[] = [];
    const doubleClicked: RemoteStorageEntryViewModel[] = [];
    let loadMoreCount = 0;
    component.selectEntry.subscribe((entry) => selected.push(entry));
    component.entryDoubleClick.subscribe((entry) => doubleClicked.push(entry));
    component.loadMore.subscribe(() => loadMoreCount++);
    fixture.componentRef.setInput('entries', [sampleFolder, sampleFile]);
    fixture.componentRef.setInput('hasMoreEntries', true);
    fixture.detectChanges();

    const rows = fixture.debugElement.queryAll(By.css('.entry-row'));
    rows[1].nativeElement.click();
    rows[0].triggerEventHandler('dblclick', {});
    fixture.debugElement
      .query(By.css('.folder-open-button'))
      .nativeElement.click();
    fixture.debugElement
      .query(By.css('.load-more-button'))
      .nativeElement.click();

    expect(selected).toEqual([sampleFile]);
    expect(doubleClicked).toEqual([sampleFolder, sampleFolder]);
    expect(loadMoreCount).toBe(1);
  });

  // Verifies out-of-scope banner emits returnToRoot when clicked.
  it('displays out-of-scope recovery banner and emits returnToRoot', () => {
    let returnCount = 0;
    component.returnToRoot.subscribe(() => returnCount++);
    fixture.componentRef.setInput(
      'outOfScopeMessage',
      'Folder is outside the configured scope.',
    );
    fixture.detectChanges();

    fixture.debugElement
      .query(By.css('.return-root-button'))
      .nativeElement.click();

    expect(
      fixture.debugElement.query(By.css('.out-of-scope-banner')).nativeElement
        .textContent,
    ).toContain('Folder is outside the configured scope.');
    expect(returnCount).toBe(1);
  });

  // Verifies inline conflict resolution hides Overwrite when unsupported and emits policy choices when supported.
  it('renders conflict prompt respecting supportsOverwrite and emits resolution actions', () => {
    const resolvedPolicies: RemoteSaveConflictPolicy[] = [];
    let dismissCount = 0;
    component.resolveConflict.subscribe((policy) =>
      resolvedPolicies.push(policy),
    );
    component.dismissConflict.subscribe(() => dismissCount++);
    fixture.componentRef.setInput('conflictPrompt', {
      fileName: 'cluster-prod.khi',
      message: 'File already exists.',
      supportsOverwrite: false,
    });
    fixture.detectChanges();

    const overwriteWhenDisabled = fixture.debugElement.query(
      By.css('.conflict-overwrite-button'),
    );
    fixture.debugElement
      .query(By.css('.conflict-rename-button'))
      .nativeElement.click();
    fixture.debugElement
      .query(By.css('.conflict-cancel-button'))
      .nativeElement.click();

    fixture.componentRef.setInput('conflictPrompt', {
      fileName: 'cluster-prod.khi',
      message: 'File already exists.',
      supportsOverwrite: true,
    });
    fixture.detectChanges();
    fixture.debugElement
      .query(By.css('.conflict-overwrite-button'))
      .nativeElement.click();

    expect(overwriteWhenDisabled).toBeNull();
    expect(resolvedPolicies).toEqual([
      RemoteSaveConflictPolicy.RENAME,
      RemoteSaveConflictPolicy.OVERWRITE,
    ]);
    expect(dismissCount).toBe(1);
  });

  // Verifies transfer progress bar displays progress stats and emits cancelTransfer on Cancel click.
  it('renders inline transfer progress and emits cancelTransfer', () => {
    let cancelCount = 0;
    component.cancelTransfer.subscribe(() => cancelCount++);
    fixture.componentRef.setInput('transferState', {
      phase: RemoteStorageTransferPhase.Running,
      progressPercentage: 42,
      bytesTransferred: 1024,
      totalBytes: 2048,
      message: 'Uploading archive...',
    });
    fixture.detectChanges();

    fixture.debugElement
      .query(By.css('.cancel-transfer-button'))
      .nativeElement.click();

    const progressBarText = fixture.debugElement.query(
      By.css('.transfer-progress-bar'),
    ).nativeElement.textContent;
    expect(progressBarText).toContain('Uploading archive...');
    expect(progressBarText).toContain('1.0 KB / 2.0 KB');
    expect(progressBarText).toContain('42%');
    expect(cancelCount).toBe(1);
  });

  // Verifies search clear resets searchQuery and triggers searchSubmit.
  it('clears search query and emits searchSubmit when clear button is clicked', () => {
    let submitCount = 0;
    component.searchSubmit.subscribe(() => submitCount++);
    component.searchQuery.set('prod');
    fixture.detectChanges();

    fixture.debugElement
      .query(By.css('.clear-search-button'))
      .nativeElement.click();

    expect(component.searchQuery()).toBe('');
    expect(submitCount).toBe(1);
  });

  // Verifies indeterminate vs determinate progress modes and empty vs populated byte summaries across boundary values.
  it('switches transfer progress bar mode and byte summary cleanly at zero boundaries', () => {
    fixture.componentRef.setInput('transferState', {
      phase: RemoteStorageTransferPhase.Running,
      progressPercentage: 0,
      bytesTransferred: 0,
      totalBytes: 0,
      message: 'Preparing...',
    });
    fixture.detectChanges();
    const indeterminateBar = fixture.debugElement.query(
      By.css('mat-progress-bar'),
    );
    const indeterminateMode = indeterminateBar.componentInstance.mode;
    const indeterminateStats = fixture.debugElement
      .query(By.css('.transfer-stats'))
      .nativeElement.textContent.trim();

    fixture.componentRef.setInput('transferState', {
      phase: RemoteStorageTransferPhase.Running,
      progressPercentage: 0,
      bytesTransferred: 0,
      totalBytes: 1024,
      message: 'Starting...',
    });
    fixture.detectChanges();
    const bytesOnlyMode = fixture.debugElement.query(By.css('mat-progress-bar'))
      .componentInstance.mode;
    const bytesOnlyStats = fixture.debugElement
      .query(By.css('.transfer-stats'))
      .nativeElement.textContent.trim();

    fixture.componentRef.setInput('transferState', {
      phase: RemoteStorageTransferPhase.Running,
      progressPercentage: 30,
      bytesTransferred: 0,
      totalBytes: 0,
      message: 'Processing...',
    });
    fixture.detectChanges();
    const percentOnlyMode = fixture.debugElement.query(
      By.css('mat-progress-bar'),
    ).componentInstance.mode;
    const percentOnlyStats = fixture.debugElement
      .query(By.css('.transfer-stats'))
      .nativeElement.textContent.trim();

    expect(indeterminateMode).toBe('indeterminate');
    expect(indeterminateStats).toBe('');
    expect(bytesOnlyMode).toBe('determinate');
    expect(bytesOnlyStats).toContain('0 B / 1.0 KB');
    expect(bytesOnlyStats).toContain('0%');
    expect(percentOnlyMode).toBe('determinate');
    expect(percentOnlyStats).toBe('30%');
  });

  // Verifies Space key on an entry row prevents default scrolling and emits selectEntry.
  it('selects an entry row on Space key and prevents default scroll', () => {
    const selected: RemoteStorageEntryViewModel[] = [];
    component.selectEntry.subscribe((entry) => selected.push(entry));
    fixture.componentRef.setInput('entries', [sampleFile]);
    fixture.detectChanges();
    const row = fixture.debugElement.query(By.css('.entry-row'));
    const spaceEvent = new KeyboardEvent('keydown', { key: ' ' });
    const preventDefaultSpy = spyOn(spaceEvent, 'preventDefault');

    row.triggerEventHandler('keydown.space', spaceEvent);

    expect(preventDefaultSpy).toHaveBeenCalledTimes(1);
    expect(selected).toEqual([sampleFile]);
  });

  // Verifies folder navigation loading shows the top progress bar, dimmed overlay, and disables navigation controls, while Load More hides the full overlay.
  it('displays loading progress bar and refreshing overlay during folder navigation and hides overlay during pagination append', () => {
    fixture.componentRef.setInput('breadcrumbs', [
      { folderId: 'root', name: 'Root' },
      { folderId: 'child', name: 'Child' },
    ]);
    fixture.componentRef.setInput('entries', [sampleFolder, sampleFile]);
    fixture.componentRef.setInput('isLoadingList', true);
    fixture.componentRef.setInput('isAppendingList', false);
    fixture.detectChanges();

    const loadingBar = fixture.debugElement.query(By.css('.list-loading-bar'));
    const overlayDuringNavigate = fixture.debugElement.query(
      By.css('.list-loading-overlay'),
    );
    const breadcrumbBtn = fixture.debugElement.query(By.css('.breadcrumb-link'))
      .nativeElement as HTMLButtonElement;
    const searchSubmitBtn = fixture.debugElement.query(
      By.css('.search-submit-button'),
    ).nativeElement as HTMLButtonElement;
    const folderOpenBtn = fixture.debugElement.query(
      By.css('.folder-open-button'),
    ).nativeElement as HTMLButtonElement;

    fixture.componentRef.setInput('isAppendingList', true);
    fixture.detectChanges();
    const loadingBarDuringAppend = fixture.debugElement.query(
      By.css('.list-loading-bar'),
    );
    const overlayDuringAppend = fixture.debugElement.query(
      By.css('.list-loading-overlay'),
    );

    expect(loadingBar).toBeTruthy();
    expect(overlayDuringNavigate).toBeTruthy();
    expect(breadcrumbBtn.disabled).toBeTrue();
    expect(searchSubmitBtn.disabled).toBeTrue();
    expect(folderOpenBtn.disabled).toBeTrue();
    expect(loadingBarDuringAppend).toBeTruthy();
    expect(overlayDuringAppend).toBeNull();
  });
});
