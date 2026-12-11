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

import { Meta, moduleMetadata, StoryObj } from '@storybook/angular';
import { RemoteStorageLayoutComponent } from 'src/app/dialogs/remote-storage/components/remote-storage-layout.component';
import {
  RemoteStorageDialogMode,
  RemoteStorageTransferPhase,
} from 'src/app/dialogs/remote-storage/types/remote-storage-dialog.types';
import { RemoteStorageEntryKind } from 'src/app/generated/api/v1/remote_storage_pb';
import {
  RemoteStorageBreadcrumbViewModel,
  RemoteStorageEntryViewModel,
} from 'src/app/services/api/remote-storage-client.service';

const SAMPLE_BREADCRUMBS: readonly RemoteStorageBreadcrumbViewModel[] = [
  { folderId: 'root', name: 'Inspections' },
  { folderId: 'folder-2026', name: '2026-12' },
];

const SAMPLE_ENTRIES: readonly RemoteStorageEntryViewModel[] = [
  {
    id: 'folder-prod',
    name: 'production-clusters',
    kind: RemoteStorageEntryKind.FOLDER,
    sizeBytes: 0,
    modifiedTimeMs: null,
    webUrl: '',
    parentFolderId: 'folder-2026',
  },
  {
    id: 'file-1',
    name: 'cluster-outage-2026-12-10.khi',
    kind: RemoteStorageEntryKind.INSPECTION_FILE,
    sizeBytes: 14_500_000,
    modifiedTimeMs: 1765350000000,
    webUrl: 'https://storage.example.com/files/file-1',
    parentFolderId: 'folder-2026',
  },
  {
    id: 'file-2',
    name: 'node-upgrade-check.khi',
    kind: RemoteStorageEntryKind.INSPECTION_FILE,
    sizeBytes: 2_340_000,
    modifiedTimeMs: 1765260000000,
    webUrl: 'https://storage.example.com/files/file-2',
    parentFolderId: 'folder-2026',
  },
];

const meta: Meta<RemoteStorageLayoutComponent> = {
  title: 'Dialogs/RemoteStorage/RemoteStorageLayout',
  component: RemoteStorageLayoutComponent,
  tags: ['autodocs'],
  decorators: [
    moduleMetadata({
      imports: [RemoteStorageLayoutComponent],
    }),
  ],
  argTypes: {
    parameterChange: { action: 'parameterChange' },
    applyParameters: { action: 'applyParameters' },
    navigateToFolder: { action: 'navigateToFolder' },
    returnToRoot: { action: 'returnToRoot' },
    searchSubmit: { action: 'searchSubmit' },
    selectEntry: { action: 'selectEntry' },
    entryDoubleClick: { action: 'entryDoubleClick' },
    loadMore: { action: 'loadMore' },
    resolveConflict: { action: 'resolveConflict' },
    dismissConflict: { action: 'dismissConflict' },
    cancelTransfer: { action: 'cancelTransfer' },
    confirmPrimaryAction: { action: 'confirmPrimaryAction' },
    closeDialog: { action: 'closeDialog' },
  },
};

export default meta;
type Story = StoryObj<RemoteStorageLayoutComponent>;

export const OpenMode: Story = {
  args: {
    mode: RemoteStorageDialogMode.Open,
    displayName: 'Remote Archive',
    description: 'Browse shared .khi inspection archives.',
    supportsFolders: true,
    breadcrumbs: SAMPLE_BREADCRUMBS,
    currentFolderName: '2026-12',
    currentFolderWebUrl: 'https://storage.example.com/folders/2026-12',
    entries: SAMPLE_ENTRIES,
    selectedEntryId: 'file-1',
    hasMoreEntries: true,
  },
};

export const SaveWithConflictAndParameters: Story = {
  args: {
    mode: RemoteStorageDialogMode.Save,
    displayName: 'Object Storage',
    description: 'Save inspection archives to a configured remote bucket.',
    supportsFolders: true,
    parameterFields: [
      {
        key: 'bucket',
        label: 'Bucket',
        description: 'Target storage bucket name',
        placeholder: 'khi-archives',
        required: true,
        value: 'team-khi-archives',
        errorMessage: null,
      },
    ],
    breadcrumbs: SAMPLE_BREADCRUMBS,
    currentFolderName: '2026-12',
    entries: SAMPLE_ENTRIES,
    fileName: 'cluster-outage-2026-12-10.khi',
    conflictPrompt: {
      fileName: 'cluster-outage-2026-12-10.khi',
      message: 'A file with this name already exists in the selected folder.',
      supportsOverwrite: true,
    },
  },
};

export const TransferringWithOutOfScopeRecovery: Story = {
  args: {
    mode: RemoteStorageDialogMode.Open,
    displayName: 'Remote Archive',
    supportsFolders: true,
    breadcrumbs: SAMPLE_BREADCRUMBS,
    entries: SAMPLE_ENTRIES,
    selectedEntryId: 'file-1',
    outOfScopeMessage: 'The requested folder is outside the configured root.',
    transferState: {
      phase: RemoteStorageTransferPhase.Running,
      progressPercentage: 64,
      bytesTransferred: 9_280_000,
      totalBytes: 14_500_000,
      message: 'Downloading cluster-outage-2026-12-10.khi...',
    },
    isPrimaryActionDisabled: true,
  },
};
