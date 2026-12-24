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
import { Client, Code, ConnectError } from '@connectrpc/connect';
import { ConfirmPopupContentComponent } from 'src/app/dialogs/request-user-action-popup/components/confirm-popup-content.component';
import {
  PopupForm,
  PopupFormSchema,
  PopupService,
  SubmitPopupAnswerResponse,
} from 'src/app/generated/api/v1/popup_pb';

describe('ConfirmPopupContentComponent', () => {
  let component: ConfirmPopupContentComponent;
  let fixture: ComponentFixture<ConfirmPopupContentComponent>;
  let mockClient: jasmine.SpyObj<Client<typeof PopupService>>;

  function createConfirmForm(confirmLabel = '', cancelLabel = ''): PopupForm {
    return create(PopupFormSchema, {
      id: 'confirm-id',
      title: 'Confirm Action',
      description: 'Do you want to continue?',
      payload: {
        case: 'confirm',
        value: {
          confirmLabel,
          cancelLabel,
        },
      },
    });
  }

  function getButton(selector: string): HTMLButtonElement {
    const button = fixture.nativeElement.querySelector(selector);
    if (!(button instanceof HTMLButtonElement)) {
      throw new Error(`Expected button element for selector ${selector}`);
    }
    return button;
  }

  beforeEach(async () => {
    mockClient = jasmine.createSpyObj('PopupService', [
      'validatePopupAnswer',
      'submitPopupAnswer',
    ]);
    mockClient.submitPopupAnswer.and.resolveTo({
      $typeName: 'api.v1.SubmitPopupAnswerResponse',
    });

    await TestBed.configureTestingModule({
      imports: [ConfirmPopupContentComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(ConfirmPopupContentComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('form', createConfirmForm());
    fixture.componentRef.setInput('client', mockClient);
    fixture.detectChanges();
  });

  // Renders the default button labels when payload labels are empty.
  it('renders default labels when payload labels are empty', () => {
    const cancelButton = getButton('.cancel-button');
    const confirmButton = getButton('.confirm-button');

    expect(cancelButton.textContent?.trim()).toBe('Cancel');
    expect(confirmButton.textContent?.trim()).toBe('Confirm');
    expect(cancelButton.type).toBe('button');
    expect(confirmButton.type).toBe('button');
  });

  // Falls back to the default button labels when payload labels contain only whitespace.
  it('renders default labels when payload labels are whitespace-only', () => {
    fixture.componentRef.setInput('form', createConfirmForm('   ', '\t\n'));

    fixture.detectChanges();

    expect(getButton('.cancel-button').textContent?.trim()).toBe('Cancel');
    expect(getButton('.confirm-button').textContent?.trim()).toBe('Confirm');
  });

  // Renders the custom button labels provided in the confirm payload.
  it('renders custom labels when payload labels are provided', () => {
    fixture.componentRef.setInput('form', createConfirmForm('Allow', 'Deny'));

    fixture.detectChanges();

    expect(getButton('.cancel-button').textContent?.trim()).toBe('Deny');
    expect(getButton('.confirm-button').textContent?.trim()).toBe('Allow');
  });

  // Submits confirmed=true and invokes both completion callbacks when Confirm is clicked.
  it('submits confirmed=true and invokes completion callbacks on confirm', async () => {
    let completedCount = 0;
    const onCompleteSpy = jasmine.createSpy('onComplete');
    component.completed.subscribe(() => {
      completedCount++;
    });
    fixture.componentRef.setInput('onComplete', onCompleteSpy);
    fixture.detectChanges();

    await component.onConfirm();

    expect(mockClient.submitPopupAnswer).toHaveBeenCalledOnceWith({
      id: 'confirm-id',
      payload: {
        case: 'confirm',
        value: { confirmed: true },
      },
    });
    expect(completedCount).toBe(1);
    expect(onCompleteSpy).toHaveBeenCalledTimes(1);
  });

  // Submits confirmed=false and invokes both completion callbacks when Cancel is clicked.
  it('submits confirmed=false and invokes completion callbacks on cancel', async () => {
    let completedCount = 0;
    const onCompleteSpy = jasmine.createSpy('onComplete');
    component.completed.subscribe(() => {
      completedCount++;
    });
    fixture.componentRef.setInput('onComplete', onCompleteSpy);
    fixture.detectChanges();

    await component.onCancel();

    expect(mockClient.submitPopupAnswer).toHaveBeenCalledOnceWith({
      id: 'confirm-id',
      payload: {
        case: 'confirm',
        value: { confirmed: false },
      },
    });
    expect(completedCount).toBe(1);
    expect(onCompleteSpy).toHaveBeenCalledTimes(1);
  });

  // Disables both buttons and ignores additional submissions while an RPC is in flight.
  it('prevents duplicate submissions and disables buttons while in flight', async () => {
    let resolveSubmit!: (value: SubmitPopupAnswerResponse) => void;
    const pendingSubmit = new Promise<SubmitPopupAnswerResponse>((resolve) => {
      resolveSubmit = resolve;
    });
    mockClient.submitPopupAnswer.and.returnValue(pendingSubmit);

    const firstAttempt = component.onConfirm();
    fixture.detectChanges();
    const confirmDisabledDuringFlight = getButton('.confirm-button').disabled;
    const cancelDisabledDuringFlight = getButton('.cancel-button').disabled;
    const secondAttempt = component.onConfirm();
    const cancelAttempt = component.onCancel();
    resolveSubmit({ $typeName: 'api.v1.SubmitPopupAnswerResponse' });
    await Promise.all([firstAttempt, secondAttempt, cancelAttempt]);
    fixture.detectChanges();

    expect(confirmDisabledDuringFlight).toBeTrue();
    expect(cancelDisabledDuringFlight).toBeTrue();
    expect(mockClient.submitPopupAnswer).toHaveBeenCalledTimes(1);
    expect(component.isSubmitting()).toBeFalse();
  });

  // Closes the popup without showing an error when the server reports NotFound for a dismissed popup.
  it('completes without error on ConnectError Code.NotFound', async () => {
    let completedCount = 0;
    const onCompleteSpy = jasmine.createSpy('onComplete');
    component.completed.subscribe(() => {
      completedCount++;
    });
    fixture.componentRef.setInput('onComplete', onCompleteSpy);
    mockClient.submitPopupAnswer.and.rejectWith(
      new ConnectError('no active popup', Code.NotFound),
    );

    await component.onConfirm();
    fixture.detectChanges();

    expect(completedCount).toBe(1);
    expect(onCompleteSpy).toHaveBeenCalledTimes(1);
    expect(component.submitError()).toBe('');
    expect(component.isSubmitting()).toBeFalse();
  });

  // Closes the popup without showing an error when the server reports InvalidArgument for a replaced popup.
  it('completes without error on ConnectError Code.InvalidArgument', async () => {
    let completedCount = 0;
    const onCompleteSpy = jasmine.createSpy('onComplete');
    component.completed.subscribe(() => {
      completedCount++;
    });
    fixture.componentRef.setInput('onComplete', onCompleteSpy);
    mockClient.submitPopupAnswer.and.rejectWith(
      new ConnectError('id mismatch', Code.InvalidArgument),
    );

    await component.onCancel();
    fixture.detectChanges();

    expect(completedCount).toBe(1);
    expect(onCompleteSpy).toHaveBeenCalledTimes(1);
    expect(component.submitError()).toBe('');
    expect(component.isSubmitting()).toBeFalse();
  });

  // Displays the error message and re-enables buttons without closing when a transient ConnectError occurs.
  it('displays inline error and stays open on transient ConnectError', async () => {
    let completedCount = 0;
    const onCompleteSpy = jasmine.createSpy('onComplete');
    component.completed.subscribe(() => {
      completedCount++;
    });
    fixture.componentRef.setInput('onComplete', onCompleteSpy);
    mockClient.submitPopupAnswer.and.rejectWith(
      new ConnectError('temporary network outage', Code.Internal),
    );

    await component.onConfirm();
    fixture.detectChanges();

    const errorEl = fixture.nativeElement.querySelector('.submit-error');
    expect(errorEl?.textContent?.trim()).toContain('temporary network outage');
    expect(completedCount).toBe(0);
    expect(onCompleteSpy).not.toHaveBeenCalled();
    expect(getButton('.confirm-button').disabled).toBeFalse();
    expect(getButton('.cancel-button').disabled).toBeFalse();
  });

  // Clears a prior inline error and completes when a subsequent retry succeeds.
  it('clears a prior inline error when a retry succeeds', async () => {
    let completedCount = 0;
    component.completed.subscribe(() => {
      completedCount++;
    });
    component.submitError.set('previous error');

    await component.onConfirm();
    fixture.detectChanges();

    expect(component.submitError()).toBe('');
    expect(completedCount).toBe(1);
    expect(component.isSubmitting()).toBeFalse();
  });

  // Displays the fallback error message when submitPopupAnswer rejects with a non-Error value.
  it('displays fallback error message for non-Error rejection', async () => {
    mockClient.submitPopupAnswer.and.rejectWith('unexpected');

    await component.onConfirm();
    fixture.detectChanges();

    expect(component.submitError()).toBe('Failed to submit response.');
    expect(component.isSubmitting()).toBeFalse();
  });
});
