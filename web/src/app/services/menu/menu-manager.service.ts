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

import { signal, computed, Signal, Injectable } from '@angular/core';
import { ProviderIconAction } from 'src/app/shared/components/provider-action-icon/provider-action-icon.component';

// Interfaces for users.
/**
 * Defines the type of a menu item.
 */
export enum MenuItemType {
  Button = 'button',
  Checkbox = 'checkbox',
  Separator = 'separator',
}

/**
 * Represents a menu item configuration provided by users.
 */
export interface MenuItem {
  /** Identifier for the menu item. */
  id: string;
  /** Label for the menu item. Not required if type is 'separator'. */
  label?: string;
  /** Type of the menu item. Default is MenuItemType.Button. */
  type?: MenuItemType;
  /** Material icon name for the menu item. */
  icon?: string;
  /** Optional sanitized image URL or asset path rendered instead of the Material icon. */
  iconUrl?: string;
  /** Optional directional arrow badge overlaid on iconUrl. */
  iconBadge?: ProviderIconAction;
  /** Tooltip text. */
  tooltip?: string;
  /** Shortcut string. */
  shortcut?: string;
  /** Action to perform on click or change. */
  action?: (state?: boolean) => void;
  /** Signal for the checked state (only for Checkbox). */
  checked?: Signal<boolean>;
  /** Signal for the disabled state. */
  disabled?: Signal<boolean>;
  /** Priority for display order. */
  priority: number;
}

// ViewModel for components like HeaderV2.

/**
 * Represents a normalized menu item for display in components.
 */
export interface MenuItemViewModel {
  id: string;
  label: string;
  type: MenuItemType;
  icon: string;
  iconUrl: string;
  iconBadge?: ProviderIconAction;
  tooltip: string;
  shortcut: string;
  action: (state?: boolean) => void;
  checked: Signal<boolean>;
  disabled: Signal<boolean>;
  priority: number;
}

/**
 * Represents a view model for a menu group, containing normalized items.
 */
export interface MenuGroupViewModel {
  id: string;
  label: string;
  icon: string;
  priority: number;
  items: MenuItemViewModel[];
}

/**
 * Creates a MenuItemViewModel from a MenuItem, filling in default values.
 * @param item The source menu item.
 * @returns The constructed view model.
 */
function createMenuItemViewModel(item: MenuItem): MenuItemViewModel {
  return {
    id: item.id,
    label: item.label || '',
    type: item.type || MenuItemType.Button,
    icon: item.icon || '',
    iconUrl: item.iconUrl || '',
    iconBadge: item.iconBadge || 'none',
    tooltip: item.tooltip || '',
    shortcut: item.shortcut || '',
    action: item.action || (() => {}),
    checked: item.checked || signal(false),
    disabled: item.disabled || signal(false),
    priority: item.priority,
  };
}

/**
 * Manages the application menu state.
 * Centralizes the registration and retrieval of menu groups and items.
 */
@Injectable({ providedIn: 'root' })
export class MenuManager {
  private readonly groupsSignal = signal<Map<string, MenuGroupViewModel>>(
    new Map(),
  );

  /**
   * Provides the list of groups sorted by priority.
   */
  readonly groups = computed<MenuGroupViewModel[]>(() => {
    return Array.from(this.groupsSignal().values()).sort(
      (a, b) => a.priority - b.priority,
    );
  });

  /**
   * Adds a root menu (group).
   * @param id Identifier for the group.
   * @param label Display label for the group.
   * @param priority Priority for display order.
   * @param icon Optional icon for the group.
   */
  addGroup(id: string, label: string, priority: number, icon?: string): void {
    const current = this.groupsSignal();
    if (!current.has(id)) {
      current.set(id, { id, label, priority, icon: icon || '', items: [] });
      this.groupsSignal.set(new Map(current));
    }
  }

  /**
   * Adds a menu item to the specified group.
   * After adding, items are sorted by priority.
   * @param groupId The ID of the group to add the item to.
   * @param item The menu item to add.
   */
  addItem(groupId: string, item: MenuItem): void {
    const current = this.groupsSignal();
    const group = current.get(groupId);
    if (!group) {
      console.warn(`[MenuManager] MenuGroup "${groupId}" not found.`);
      return;
    }
    group.items.push(createMenuItemViewModel(item));
    group.items.sort((a, b) => a.priority - b.priority);
    this.groupsSignal.set(new Map(current));
  }
}
