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

import { Component, computed, input, output, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { Client, Code, ConnectError } from '@connectrpc/connect';
import { PopupForm, PopupService } from 'src/app/generated/api/v1/popup_pb';

/**
 * Renders and submits a two-button confirmation popup form.
 */
@Component({
  selector: 'khi-confirm-popup-content',
  standalone: true,
  templateUrl: './confirm-popup-content.component.html',
  styleUrl: './confirm-popup-content.component.scss',
  imports: [MatButtonModule],
})
export class ConfirmPopupContentComponent {
  /** Active popup form configuration. */
  readonly form = input.required<PopupForm>();

  /** Connect-RPC client for submitting the popup decision. */
  readonly client = input.required<Client<typeof PopupService>>();

  /** Optional callback to notify the parent dialog when the interaction completes. */
  readonly onComplete = input<() => void>();

  /** Emits when the confirmation submission completes or the server popup is already gone. */
  readonly completed = output<void>();

  /** Tracks whether a confirmation response RPC is currently in flight. */
  readonly isSubmitting = signal<boolean>(false);

  /** Holds the inline error message displayed when a transient submission error occurs. */
  readonly submitError = signal<string>('');

  /** Resolves the confirm button label, falling back to "Confirm" when empty or blank. */
  readonly confirmLabel = computed(() => {
    const payload = this.form().payload;
    return payload.case === 'confirm' &&
      payload.value.confirmLabel.trim().length > 0
      ? payload.value.confirmLabel
      : 'Confirm';
  });

  /** Resolves the cancel button label, falling back to "Cancel" when empty or blank. */
  readonly cancelLabel = computed(() => {
    const payload = this.form().payload;
    return payload.case === 'confirm' &&
      payload.value.cancelLabel.trim().length > 0
      ? payload.value.cancelLabel
      : 'Cancel';
  });

  /**
   * Submits an affirmative confirmation decision to the backend.
   */
  async onConfirm(): Promise<void> {
    await this.submitDecision(true);
  }

  /**
   * Submits a negative confirmation decision to the backend.
   */
  async onCancel(): Promise<void> {
    await this.submitDecision(false);
  }

  private async submitDecision(confirmed: boolean): Promise<void> {
    if (this.isSubmitting()) {
      return;
    }
    this.isSubmitting.set(true);
    this.submitError.set('');
    try {
      await this.client().submitPopupAnswer({
        id: this.form().id,
        payload: {
          case: 'confirm',
          value: { confirmed },
        },
      });
      this.notifyCompleted();
    } catch (err: unknown) {
      if (
        err instanceof ConnectError &&
        (err.code === Code.NotFound || err.code === Code.InvalidArgument)
      ) {
        // Close stale dialogs when the popup was already dismissed or replaced on the server.
        this.notifyCompleted();
        return;
      }
      this.submitError.set(
        err instanceof Error ? err.message : 'Failed to submit response.',
      );
    } finally {
      this.isSubmitting.set(false);
    }
  }

  private notifyCompleted(): void {
    this.completed.emit();
    this.onComplete()?.();
  }
}
