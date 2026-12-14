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
import { HeaderComponent } from './header.component';
import {
  MenuItemType,
  MenuGroupViewModel,
  MenuItemViewModel,
} from '../../services/menu/menu-manager.service';
import { MatIconTestingModule } from '@angular/material/icon/testing';
import { signal } from '@angular/core';
import { By } from '@angular/platform-browser';
import { TestbedHarnessEnvironment } from '@angular/cdk/testing/testbed';
import { MatMenuHarness } from '@angular/material/menu/testing';

describe('HeaderComponent', () => {
  let component: HeaderComponent;
  let fixture: ComponentFixture<HeaderComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [HeaderComponent, MatIconTestingModule],
    }).compileComponents();

    fixture = TestBed.createComponent(HeaderComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('should render version badge', () => {
    fixture.componentRef.setInput('version', 'v1.2.3');
    fixture.detectChanges();

    const badgeEl = fixture.debugElement.query(By.css('.version-badge'));
    expect(badgeEl).toBeTruthy();
    expect(badgeEl.nativeElement.textContent).toContain('v1.2.3');
  });

  it('should emit menuItemClick when a menu item is clicked', async () => {
    const mockItem: MenuItemViewModel = {
      id: 'test-item',
      label: 'Test Item',
      type: MenuItemType.Button,
      icon: '',
      iconUrl: '',
      tooltip: '',
      shortcut: '',
      action: () => {},
      checked: signal(false),
      disabled: signal(false),
      priority: 1,
    };

    const mockGroups: MenuGroupViewModel[] = [
      {
        id: 'test',
        label: 'Test Group',
        priority: 1,
        icon: '',
        items: [mockItem],
      },
    ];

    fixture.componentRef.setInput('menuGroups', mockGroups);
    fixture.detectChanges();

    let emittedItem: MenuItemViewModel | null = null;
    component.menuItemClick.subscribe((item) => (emittedItem = item));

    const loader = TestbedHarnessEnvironment.loader(fixture);
    const menu = await loader.getHarness(MatMenuHarness);
    await menu.open();

    const items = await menu.getItems();
    expect(items.length).toBe(1);

    await items[0].click();

    expect(emittedItem as MenuItemViewModel | null).toBe(mockItem);
  });

  // Verifies menu items with iconUrl render a badged provider icon projected into the matMenuItemIcon slot.
  it('renders img icon when menu item specifies iconUrl', async () => {
    const customIconItem: MenuItemViewModel = {
      id: 'open-remote',
      label: 'Open from Google Drive...',
      type: MenuItemType.Button,
      icon: 'cloud_download',
      iconUrl: 'assets/icons/google_drive.svg',
      iconBadge: 'import',
      tooltip: '',
      shortcut: '',
      action: () => {},
      checked: signal(false),
      disabled: signal(false),
      priority: 1,
    };
    fixture.componentRef.setInput('menuGroups', [
      {
        id: 'file',
        label: 'File',
        priority: 1,
        icon: '',
        items: [customIconItem],
      },
    ]);
    fixture.detectChanges();

    const loader = TestbedHarnessEnvironment.loader(fixture);
    const menu = await loader.getHarness(MatMenuHarness);
    await menu.open();

    const iconHost = document.querySelector(
      '.menu-item-icon',
    ) as HTMLElement | null;
    const imgEl = iconHost?.querySelector(
      '.provider-base-icon',
    ) as HTMLImageElement | null;
    const badgeEl = iconHost?.querySelector('.action-badge.action-import');
    expect(iconHost).toBeTruthy();
    expect(imgEl?.getAttribute('src')).toBe('assets/icons/google_drive.svg');
    expect(badgeEl).toBeTruthy();
  });

  it('should render server memory when provided', () => {
    fixture.componentRef.setInput('serverMemory', '1.50');
    fixture.componentRef.setInput('serverMaxMemory', '16.00');
    fixture.detectChanges();

    const memoryEl = fixture.debugElement.query(By.css('.memory-usage'));
    expect(memoryEl).toBeTruthy();
    expect(memoryEl.nativeElement.textContent).toContain('1.50 GB');
    expect(memoryEl.nativeElement.textContent).toContain('/ 16.00 GB');
  });

  it('should render server CPU usage when provided', () => {
    fixture.componentRef.setInput('serverCpu', '23.4%');
    fixture.detectChanges();

    const cpuEl = fixture.debugElement.query(By.css('.cpu-usage'));
    expect(cpuEl).toBeTruthy();
    expect(cpuEl.nativeElement.textContent).toContain('23.4%');
  });
});
