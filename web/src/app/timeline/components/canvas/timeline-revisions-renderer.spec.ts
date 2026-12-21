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

import { HDRColor4, TimelineType } from 'src/app/store/domain/style';
import { StyleStore } from 'src/app/store/domain/style-store';
import { SharedTmpBuffer } from 'src/app/timeline/components/canvas/glutil';
import { TimelineRevisionsSharedResources } from 'src/app/timeline/components/canvas/timeline-revisions-renderer';
import { TimelineRendererSharedResource } from 'src/app/timeline/components/canvas/timeline-shared-resource';
import {
  TimelineChartStyle,
  generateDefaultChartStyle,
} from 'src/app/timeline/components/style-model';

const OPAQUE_BLACK: HDRColor4 = { r: 0, g: 0, b: 0, a: 1 };

const ROW_TYPE: TimelineType = {
  id: 1,
  label: 'test-row',
  description: '',
  icon: '',
  backgroundColor: OPAQUE_BLACK,
  foregroundColor: OPAQUE_BLACK,
  typeChipBackgroundColor: OPAQUE_BLACK,
  typeChipForegroundColor: OPAQUE_BLACK,
  visible: true,
  sortPriority: 0,
  height: 1,
};

// Creates an offscreen WebGL2 context for exercising UBO uploads against real GL state.
function createWebGL2Context(): WebGL2RenderingContext {
  const canvas = document.createElement('canvas');
  canvas.width = 16;
  canvas.height = 16;
  const context = canvas.getContext('webgl2');
  if (!context) {
    throw new Error('WebGL2 context is not supported in this environment');
  }
  return context;
}

// Extracts a Float32 slice from the recorded bufferData call at callIndex.
function readUploadedFloat32Slice(
  bufferDataSpy: jasmine.Spy,
  callIndex: number,
  start: number,
  end: number,
): number[] {
  const payload: unknown = bufferDataSpy.calls.argsFor(callIndex)[1];
  if (!(payload instanceof Float32Array)) {
    throw new Error(`Expected Float32Array payload at call ${callIndex}`);
  }
  return Array.from(payload.slice(start, end));
}

describe('TimelineRevisionsSharedResources', () => {
  let gl: WebGL2RenderingContext;
  let tmpBuffer: SharedTmpBuffer;
  let styleStore: StyleStore;
  let resources: TimelineRevisionsSharedResources;

  beforeEach(async () => {
    gl = createWebGL2Context();
    tmpBuffer = new SharedTmpBuffer();
    styleStore = new StyleStore();
    styleStore.addTimelineTypes([ROW_TYPE]);
    resources = new TimelineRevisionsSharedResources(
      new TimelineRendererSharedResource(),
    );
    await resources.setup(gl);
  });

  // Skips uploading style UBOs right after initial setup when no chart style has been assigned yet.
  it('skips UBO upload after initial setup before a chart style is set', () => {
    const bufferDataSpy = spyOn(gl, 'bufferData').and.callThrough();

    resources.beforeRender(gl, tmpBuffer, styleStore);

    expect(bufferDataSpy).not.toHaveBeenCalled();
  });

  // Uploads both the revision styles UBO and the single layer style UBO on the first chart style assignment.
  it('uploads style UBOs after the initial chart style update', () => {
    const initialStyle = generateDefaultChartStyle();
    const bufferDataSpy = spyOn(gl, 'bufferData').and.callThrough();

    resources.updateChartStyle(initialStyle);
    resources.beforeRender(gl, tmpBuffer, styleStore);

    expect(bufferDataSpy).toHaveBeenCalledTimes(2);
    expect(bufferDataSpy.calls.argsFor(0)[0]).toBe(gl.UNIFORM_BUFFER);
    expect(bufferDataSpy.calls.argsFor(1)[0]).toBe(gl.UNIFORM_BUFFER);
  });

  // Avoids re-uploading style UBOs when updateChartStyle receives the same object reference again.
  it('skips UBO upload when given the same chart style reference', () => {
    const initialStyle = generateDefaultChartStyle();
    resources.updateChartStyle(initialStyle);
    resources.beforeRender(gl, tmpBuffer, styleStore);
    const bufferDataSpy = spyOn(gl, 'bufferData').and.callThrough();

    resources.updateChartStyle(initialStyle);
    resources.beforeRender(gl, tmpBuffer, styleStore);

    expect(bufferDataSpy).not.toHaveBeenCalled();
  });

  // Re-uploads style UBOs with the updated selection border color when updateChartStyle receives a new reference.
  it('uploads style UBOs when given a new chart style reference', () => {
    const initialStyle = generateDefaultChartStyle();
    const replacementStyle: TimelineChartStyle = {
      ...generateDefaultChartStyle(),
      selectionBorderColor: [0.25, 0.5, 0.75, 1],
    };
    resources.updateChartStyle(initialStyle);
    resources.beforeRender(gl, tmpBuffer, styleStore);
    const bufferDataSpy = spyOn(gl, 'bufferData').and.callThrough();

    resources.updateChartStyle(replacementStyle);
    resources.beforeRender(gl, tmpBuffer, styleStore);

    expect(bufferDataSpy).toHaveBeenCalledTimes(2);
    expect(readUploadedFloat32Slice(bufferDataSpy, 1, 24, 27)).toEqual([
      0.25, 0.5, 0.75,
    ]);
  });

  // Re-uploads style UBOs after invalidateStyles even when the same chart style reference is passed again.
  it('uploads style UBOs after invalidateStyles with the same reference', () => {
    const initialStyle = generateDefaultChartStyle();
    resources.updateChartStyle(initialStyle);
    resources.beforeRender(gl, tmpBuffer, styleStore);
    const bufferDataSpy = spyOn(gl, 'bufferData').and.callThrough();

    resources.invalidateStyles();
    resources.updateChartStyle(initialStyle);
    resources.beforeRender(gl, tmpBuffer, styleStore);

    expect(bufferDataSpy).toHaveBeenCalledTimes(2);
  });

  // Re-uploads style UBOs onto the new context when setup runs again after a chart style was already assigned.
  it('uploads style UBOs on a restored context when setup runs again', async () => {
    const initialStyle = generateDefaultChartStyle();
    resources.updateChartStyle(initialStyle);
    resources.beforeRender(gl, tmpBuffer, styleStore);
    const restoredGl = createWebGL2Context();
    const restoredBufferDataSpy = spyOn(
      restoredGl,
      'bufferData',
    ).and.callThrough();

    await resources.setup(restoredGl);
    resources.beforeRender(restoredGl, tmpBuffer, styleStore);

    expect(restoredBufferDataSpy).toHaveBeenCalledTimes(2);
    expect(resources.layerStyleUBOs.has(ROW_TYPE.id)).toBeTrue();
  });
});
