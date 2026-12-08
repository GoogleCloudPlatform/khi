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

import { Component, computed, input, output } from '@angular/core';
import { Timeline } from 'src/app/store/domain/timeline';
import { CommonModule } from '@angular/common';
import { MatTooltipModule } from '@angular/material/tooltip';
import { MatMenuModule } from '@angular/material/menu';
import { MatDividerModule } from '@angular/material/divider';
import { RendererConvertUtil } from 'src/app/timeline/components/canvas/convertutil';
import { MatIconModule } from '@angular/material/icon';
import { KHIIconRegistrationModule } from 'src/app/shared/module/icon-registration.module';
import { TimelineHighlight, TimelineHighlightType } from './interaction-model';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import { BASE_ROW_HEIGHT } from 'src/app/timeline/components/style-model';
import { StyleStoreLike } from 'src/app/store/domain/style-store';

interface TreeGuideViewModel {
  readonly level: number;
  readonly isParent: boolean;
  readonly isLastChild: boolean;
}

interface TimelineTreeMeta {
  readonly isNextChildren: boolean;
  readonly isLastChild: boolean;
  readonly futureSiblingMask: bigint;
}

interface TimelineIndexViewModel {
  /** The resource timeline data associated with this row. */
  timeline: Timeline;
  /** The display name of the resource. */
  name: string;
  /** Optional icon name to display in the legend for specific layers (e.g., 'workspaces', 'folder'). */
  legendIcon?: string;
  /** Whether the legend should be visible. */
  legendVisible: boolean;
  /** The full resource path. It's unique for each timeline and used as the identifier. */
  resourcePath: string;
  /** Secondary label text, currently only used for showing the resource group/version for Kind layer rows. */
  subLabel: string;
  /** The name of the layer this row belongs to (e.g., 'cluster', 'node', 'pod'). */
  layerName: string;
  /** Zero-based nesting depth of this timeline (0 for a root timeline with no parent). */
  layer: number;
  /** Sibling level guide configurations. */
  levels: TreeGuideViewModel[];
  /** Whether this row is the last child of its parent (nesting level decreases next). */
  isLastChild: boolean;
  /**
   * isNextChildren is true when the next element is a child of this resource.
   * This is used to render a drop shadow or visual grouping indicator.
   */
  isNextChildren: boolean;
  /** Whether this timeline has child timelines. */
  hasChildren: boolean;
  /** Whether this timeline is currently collapsed. */
  isCollapsed: boolean;
  /** CSS classes to apply to the row container. */
  containerClasses: string[];
  /** Custom style values mapped to CSS custom properties (variables) for inline styling. */
  style: Record<string, string>;
}

/**
 * Component that renders the index (left sidebar) of the timeline view.
 * Displays resource names, hierarchy indicators, and handles selection/hover interactions for given timelines.
 */
@Component({
  selector: 'khi-timeline-index',
  templateUrl: './timeline-index.component.html',
  styleUrl: './timeline-index.component.scss',
  imports: [
    CommonModule,
    MatTooltipModule,
    MatMenuModule,
    MatDividerModule,
    MatIconModule,
    KHIIconRegistrationModule,
  ],
})
export class TimelineIndexComponent {
  /** The list of resource timelines to display in the index. */
  timelines = input<readonly ReadonlyDomainElement<Timeline>[]>([]);

  /**
   * Full flattened list of visible timelines prior to virtual-scroll or sticky-header slicing.
   * When provided, tree continuation guides and boundary flags are derived against this list instead of the slice.
   */
  allTimelines = input<readonly ReadonlyDomainElement<Timeline>[] | null>(null);

  /** Current set of collapsed timeline IDs. */
  collapsedTimelineIds = input<ReadonlySet<number>>(new Set());

  /** Current highlight state for timelines, keyed by timeline ID. */
  highlights = input<TimelineHighlight>({});

  /** The StyleStore containing all color and layout styling definitions. */
  styleStore = input<StyleStoreLike>();

  /** Suppresses per-row interactive action menus during headless static PNG capture. */
  staticExport = input<boolean>(false);

  /** Extra right-side padding in CSS pixels per timeline ID reserved for overlaid role badges. */
  rowRightInsets = input<ReadonlyMap<number, number>>(new Map());

  private readonly treeMetaById = computed<
    ReadonlyMap<number, TimelineTreeMeta>
  >(() => {
    return this.buildTreeMetaById(this.allTimelines() ?? this.timelines());
  });

  /** Computed view models for rendering the timeline index rows. */
  timelineVMs = computed<TimelineIndexViewModel[]>(() => {
    this.styleStore()?.stylesUpdated?.();
    return this.toViewModelType(this.timelines(), this.treeMetaById());
  });

  /** Emits the timeline when the user hovers over a row. */
  hoverOnTimeline = output<Timeline>();

  /** Emits the timeline when the user clicks on a row. */
  clickOnTimeline = output<Timeline>();

  /** Emits the timeline when requesting to toggle its collapse state. */
  toggleCollapseTimeline = output<Timeline>();

  /** Emits the timeline when requesting to expand its direct children timelines. */
  expandChildren = output<Timeline>();

  /** Emits the timeline when requesting to collapse its direct children timelines. */
  collapseChildren = output<Timeline>();

  /** Emits the timeline when requesting to exclude it. */
  excludeTimeline = output<Timeline>();

  /** Emits the timeline type label when requesting to exclude all timelines of that type. */
  excludeTimelineType = output<string>();

  /**
   * Handles mouse over events on a timeline row.
   * @param timeline - The timeline that is being hovered.
   */
  mouseOverTimeline(timeline: Timeline) {
    this.hoverOnTimeline.emit(timeline);
  }

  /**
   * Handles click events on a timeline row.
   * @param timeline - The timeline that was clicked.
   */
  clickTimeline(timeline: Timeline) {
    this.clickOnTimeline.emit(timeline);
  }

  /**
   * Converts raw Timeline objects into ViewModel objects for rendering.
   * Calculates styles, classes, and display properties based on the current state.
   *
   * @param timelines - The list of Timeline objects to convert.
   * @returns An array of TimelineIndexViewModel objects.
   */
  toViewModelType(
    timelines: readonly ReadonlyDomainElement<Timeline>[],
    treeMetaById: ReadonlyMap<
      number,
      TimelineTreeMeta
    > = this.buildTreeMetaById(timelines),
  ): TimelineIndexViewModel[] {
    const highlights = this.highlights();
    const styleStore = this.styleStore();
    const collapsedSet = this.collapsedTimelineIds();
    const rightInsets = this.rowRightInsets();
    return timelines.map((timeline) => {
      const timelineType =
        styleStore?.getTimelineType(timeline.type.id) ?? timeline.type;
      const treeMeta = treeMetaById.get(timeline.id);
      const isNextChildren = treeMeta?.isNextChildren ?? false;
      const containerClasses = [timelineType.label];
      if (isNextChildren) {
        containerClasses.push('is-next-children');
      }
      const highlight = highlights[timeline.id];
      switch (highlight) {
        case TimelineHighlightType.Selected:
          containerClasses.push('selected');
          break;
        case TimelineHighlightType.Hovered:
          containerClasses.push('hovered');
          break;
        case TimelineHighlightType.ChildrenOfSelected:
          containerClasses.push('children-of-selected');
          break;
      }
      const bg = timelineType.backgroundColor;
      const fg = timelineType.foregroundColor;
      const chipBg = timelineType.typeChipBackgroundColor;
      const height = timelineType.height * BASE_ROW_HEIGHT;
      const style: Record<string, string> = {
        '--timeline-bg-color': RendererConvertUtil.hdrColorToCSSColor([
          bg.r,
          bg.g,
          bg.b,
          bg.a,
        ]),
        '--timeline-fg-color': RendererConvertUtil.hdrColorToCSSColor([
          fg.r,
          fg.g,
          fg.b,
          fg.a,
        ]),
        '--timeline-chip-bg-color': RendererConvertUtil.hdrColorToCSSColor([
          chipBg.r,
          chipBg.g,
          chipBg.b,
          chipBg.a,
        ]),
        '--timeline-chip-fg-color': RendererConvertUtil.hdrColorToCSSColor([
          timelineType.typeChipForegroundColor.r,
          timelineType.typeChipForegroundColor.g,
          timelineType.typeChipForegroundColor.b,
          timelineType.typeChipForegroundColor.a,
        ]),
        '--timeline-height': `${height}px`,
        '--timeline-layer': `${timeline.layer}`,
      };
      const reservedRightPx = rightInsets.get(timeline.id) ?? 0;
      if (reservedRightPx > 0) {
        style['--timeline-right-padding'] = `${reservedRightPx}px`;
      }
      const isLastChild = treeMeta?.isLastChild ?? true;
      const futureSiblingMask = treeMeta?.futureSiblingMask ?? 0n;

      const levels: TreeGuideViewModel[] = [];
      for (let d = 0; d < timeline.layer; d++) {
        const isParent = d === timeline.layer - 1;
        const hasFutureSibling =
          (futureSiblingMask & (1n << BigInt(d + 1))) !== 0n;
        if (isParent || hasFutureSibling) {
          levels.push({
            level: d,
            isParent: isParent,
            isLastChild: isParent ? !hasFutureSibling : false,
          });
        }
      }
      return {
        timeline: timeline,
        resourcePath: timeline.id.toString(),
        name: timeline.name,
        legendIcon: timeline.type.icon || undefined,
        legendVisible: !!timeline.type.icon,
        subLabel: '',
        layerName: timeline.type.label,
        layer: timeline.layer,
        levels: levels,
        isLastChild: isLastChild,
        isNextChildren: isNextChildren,
        hasChildren: timeline.childrenCount > 0,
        isCollapsed: collapsedSet.has(timeline.id),
        containerClasses: containerClasses,
        style: style,
      } as TimelineIndexViewModel;
    });
  }

  private buildTreeMetaById(
    timelines: readonly ReadonlyDomainElement<Timeline>[],
  ): Map<number, TimelineTreeMeta> {
    const result = new Map<number, TimelineTreeMeta>();
    // Bit k is set while a following timeline exists at layer k before any timeline returns above layer k.
    let activeSiblingMask = 0n;
    let nextLayer = -1;
    for (let i = timelines.length - 1; i >= 0; i--) {
      const timeline = timelines[i];
      const layer = timeline.layer;
      result.set(timeline.id, {
        isNextChildren: nextLayer > layer,
        isLastChild: nextLayer < layer,
        futureSiblingMask: activeSiblingMask,
      });
      if (layer >= 0) {
        const keepMask = (1n << BigInt(layer + 1)) - 1n;
        activeSiblingMask =
          (activeSiblingMask & keepMask) | (1n << BigInt(layer));
      }
      nextLayer = layer;
    }
    return result;
  }
}
