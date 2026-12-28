/**
 * Copyright 2024 Google LLC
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

import { Routes } from '@angular/router';
import { AppComponent } from './pages/main/main.component';
import {
  PageOpenLifecycleGuard,
  SessionDeactivateGuard,
  SessionHostGuard,
} from './app.route.guard';
import { TaskGraphDebugSmartComponent } from 'src/app/pages/task-graph-debug/task-graph-debug-smart.component';
import { McpTimelineRenderSmartComponent } from 'src/app/pages/timeline-render/mcp-timeline-render-smart.component';
import { TimelineRenderSmartComponent } from 'src/app/pages/timeline-render/timeline-render-smart.component';
import { PageType } from './extensions/extension-common/extension-types/lifecycle-hook';

export const KHIRoutes: Routes = [
  { path: '', redirectTo: 'session/0', pathMatch: 'full' },
  {
    path: 'debug/task-graph',
    component: TaskGraphDebugSmartComponent,
    title: 'KHI - Task Graph Diagnostics',
  },
  {
    path: 'render/timeline',
    component: TimelineRenderSmartComponent,
    title: 'KHI - Timeline Render',
  },
  {
    path: 'render/mcp-timeline',
    component: McpTimelineRenderSmartComponent,
    title: 'KHI - MCP Timeline Render',
  },
  {
    path: 'session/:sessionId',
    component: AppComponent,
    title: 'KHI - Main view',
    canActivate: [SessionHostGuard, PageOpenLifecycleGuard(PageType.Main)],
    canDeactivate: [SessionDeactivateGuard],
  },
  { path: '**', redirectTo: '/' },
];
