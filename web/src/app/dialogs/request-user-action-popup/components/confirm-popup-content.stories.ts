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

import { create } from '@bufbuild/protobuf';
import { Client } from '@connectrpc/connect';
import { Meta, StoryObj } from '@storybook/angular';
import { ConfirmPopupContentComponent } from 'src/app/dialogs/request-user-action-popup/components/confirm-popup-content.component';
import {
  PopupFormSchema,
  PopupService,
} from 'src/app/generated/api/v1/popup_pb';

const mockClient: Client<typeof PopupService> = {
  validatePopupAnswer: async () => ({
    id: 'test-confirm',
    validationError: '',
    $typeName: 'api.v1.ValidatePopupAnswerResponse',
  }),
  submitPopupAnswer: async () => ({
    $typeName: 'api.v1.SubmitPopupAnswerResponse',
  }),
  pullPopup: async () => ({
    popup: undefined,
    $typeName: 'api.v1.PullPopupResponse',
  }),
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  watchPopup: (() => {}) as any,
};

const meta: Meta<ConfirmPopupContentComponent> = {
  title: 'Dialogs/RequestUserActionPopup/ConfirmPopupContent',
  component: ConfirmPopupContentComponent,
  tags: ['autodocs'],
  args: {
    form: create(PopupFormSchema, {
      id: 'test-confirm',
      title: 'Confirm Action',
      description: 'Do you want to continue with this operation?',
      payload: {
        case: 'confirm',
        value: {},
      },
    }),
    client: mockClient,
  },
};

export default meta;
type Story = StoryObj<ConfirmPopupContentComponent>;

export const Default: Story = {};

export const CustomLabels: Story = {
  args: {
    form: create(PopupFormSchema, {
      id: 'test-confirm-custom',
      title: 'Continue Operation',
      description: 'Choose whether to proceed or stop now.',
      payload: {
        case: 'confirm',
        value: {
          confirmLabel: 'Proceed',
          cancelLabel: 'Dismiss',
        },
      },
    }),
  },
};
