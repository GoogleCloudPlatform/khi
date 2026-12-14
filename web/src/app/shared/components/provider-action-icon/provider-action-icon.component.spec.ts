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
import { ProviderActionIconComponent } from 'src/app/shared/components/provider-action-icon/provider-action-icon.component';

describe('ProviderActionIconComponent', () => {
  let fixture: ComponentFixture<ProviderActionIconComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [ProviderActionIconComponent, MatIconTestingModule],
    }).compileComponents();

    fixture = TestBed.createComponent(ProviderActionIconComponent);
  });

  // Verifies empty iconUrl renders action-appropriate Material fallback icons for import, save, and default actions.
  it('renders Material fallback icons when iconUrl is empty', () => {
    fixture.detectChanges();
    const defaultIcon = fixture.debugElement
      .query(By.css('.fallback-icon'))
      .nativeElement.textContent.trim();

    fixture.componentRef.setInput('action', 'import');
    fixture.detectChanges();
    const importIcon = fixture.debugElement
      .query(By.css('.fallback-icon'))
      .nativeElement.textContent.trim();

    fixture.componentRef.setInput('action', 'save');
    fixture.detectChanges();
    const saveIcon = fixture.debugElement
      .query(By.css('.fallback-icon'))
      .nativeElement.textContent.trim();

    expect(defaultIcon).toBe('cloud');
    expect(importIcon).toBe('cloud_download');
    expect(saveIcon).toBe('cloud_upload');
    expect(
      fixture.debugElement.query(By.css('.provider-base-icon')),
    ).toBeNull();
  });

  // Verifies provider image renders with import, save, or no directional arrow overlay badge.
  it('renders provider icon image with directional arrow badge for import and save actions', () => {
    fixture.componentRef.setInput('iconUrl', 'assets/icons/google_drive.svg');
    fixture.componentRef.setInput('action', 'none');
    fixture.componentRef.setInput('size', 18);
    fixture.detectChanges();

    const imgEl = fixture.debugElement.query(By.css('.provider-base-icon'));
    const wrapperEl = fixture.debugElement.query(
      By.css('.provider-icon-wrapper'),
    );
    const badgeWhenNone = fixture.debugElement.query(By.css('.action-badge'));

    fixture.componentRef.setInput('action', 'import');
    fixture.detectChanges();
    const importBadge = fixture.debugElement.query(
      By.css('.action-badge.action-import'),
    );

    fixture.componentRef.setInput('action', 'save');
    fixture.detectChanges();
    const saveBadge = fixture.debugElement.query(
      By.css('.action-badge.action-save'),
    );

    expect(imgEl.nativeElement.getAttribute('src')).toBe(
      'assets/icons/google_drive.svg',
    );
    expect(wrapperEl.nativeElement.style.width).toBe('18px');
    expect(wrapperEl.nativeElement.style.height).toBe('18px');
    expect(badgeWhenNone).toBeNull();
    expect(importBadge).toBeTruthy();
    expect(saveBadge).toBeTruthy();
    expect(fixture.debugElement.query(By.css('.fallback-icon'))).toBeNull();
  });
});
