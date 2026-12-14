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

import { Component, computed, input } from '@angular/core';
import { MatIconModule } from '@angular/material/icon';
import { KHIIconRegistrationModule } from 'src/app/shared/module/icon-registration.module';

/**
 * Directional action badge overlaid on a remote storage provider icon.
 */
export type ProviderIconAction = 'import' | 'save' | 'none';

/**
 * Renders a remote storage provider icon image with an optional directional arrow badge
 * indicating download (import) or upload (save), falling back to a Material icon when unset.
 */
@Component({
  selector: 'khi-provider-action-icon',
  imports: [MatIconModule, KHIIconRegistrationModule],
  templateUrl: './provider-action-icon.component.html',
  styleUrl: './provider-action-icon.component.scss',
})
export class ProviderActionIconComponent {
  /** Sanitized provider icon asset path or data URI; falls back to a Material icon when empty. */
  public readonly iconUrl = input<string>('');

  /** Directional action badge overlaid on the provider icon corner. */
  public readonly action = input<ProviderIconAction>('none');

  /** Visual width and height of the icon glyph in pixels. */
  public readonly size = input<number>(20);

  /** Fallback Material icon name rendered when iconUrl is empty. */
  protected readonly fallbackMaterialIcon = computed(() => {
    switch (this.action()) {
      case 'import':
        return 'cloud_download';
      case 'save':
        return 'cloud_upload';
      default:
        return 'cloud';
    }
  });
}
