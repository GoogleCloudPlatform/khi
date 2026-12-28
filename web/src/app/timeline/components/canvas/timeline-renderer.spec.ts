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

import { IdBitset } from 'src/app/store/domain/filter/id-bitset';
import {
  BMFontConfig,
  HDRColor4 as DomainHDRColor4,
  TimelineType,
} from 'src/app/store/domain/style';
import { StyleStoreLike } from 'src/app/store/domain/style-store';
import { Timeline } from 'src/app/store/domain/timeline';
import { ReadonlyDomainElement } from 'src/app/store/domain/types';
import {
  generateDefaultChartStyle,
  generateDefaultRulerStyle,
} from 'src/app/timeline/components/style-model';
import { TimelineChartViewModel } from '../timeline-chart.viewmodel';
import { TimelineRulerViewModel } from '../timeline-ruler.viewmodel';
import { WebGLUtil } from './glutil';
import {
  TimelineRenderer,
  TimelineRendererRenderArgs,
} from './timeline-renderer';
import { TimelineRendererSharedResource } from './timeline-shared-resource';

const CANVAS_WIDTH = 32;
const CANVAS_HEIGHT = 50;
const LOG_BEGIN_TIME = 1_700_000_000_000_000_000n;
const LOG_END_TIME = LOG_BEGIN_TIME + 10_000_000_000n;

const OPAQUE_BLACK: DomainHDRColor4 = { r: 0, g: 0, b: 0, a: 1 };

// A single-height (25 px) timeline type with an opaque background that maps to the bytes [51, 102, 153].
const ROW_TYPE: TimelineType = {
  id: 1,
  label: 'row',
  description: '',
  icon: '',
  backgroundColor: { r: 0.2, g: 0.4, b: 0.6, a: 1 },
  foregroundColor: OPAQUE_BLACK,
  typeChipBackgroundColor: OPAQUE_BLACK,
  typeChipForegroundColor: OPAQUE_BLACK,
  visible: true,
  sortPriority: 0,
  height: 1,
};

// Declares no revision states, log types, or severities so no icon atlas is needed.
const STYLE_STORE: StyleStoreLike = {
  severities: [],
  logTypes: [],
  verbs: [],
  revisionStates: [],
  timelineTypes: [ROW_TYPE],
  getSeverity: () => {
    throw new Error('getSeverity is not used by this spec');
  },
  getLogType: () => {
    throw new Error('getLogType is not used by this spec');
  },
  getVerb: () => {
    throw new Error('getVerb is not used by this spec');
  },
  getRevisionState: () => {
    throw new Error('getRevisionState is not used by this spec');
  },
  getTimelineType: () => ROW_TYPE,
  getIconAtlas: () => undefined,
};

// One timeline row without revisions or events, so only the background pass draws.
const CHART_VIEW_MODEL: TimelineChartViewModel = {
  inspectionDataUniqueID: 'timeline-renderer-spec',
  timelinesInDrawArea: [
    {
      id: 1,
      layer: 0,
      type: ROW_TYPE,
      revisions: [],
      events: [],
    } as unknown as ReadonlyDomainElement<Timeline>,
  ],
  logBeginTime: LOG_BEGIN_TIME,
  logEndTime: LOG_END_TIME,
  styleStore: STYLE_STORE,
};

// Has no ticks, so no grid lines cross the sampled pixels.
const RULER_VIEW_MODEL: TimelineRulerViewModel = {
  tickTimeNs: 1_000_000_000n,
  histogramBucketTimeNs: 1_000_000_000n,
  histogramBeginTimeNs: LOG_BEGIN_TIME,
  histogramBuckets: [],
  ticks: [],
  timeLabels: [],
};

// Shows the first second of the ten-second log across the canvas, so no outside-log dimming is visible.
const RENDER_ARGS: TimelineRendererRenderArgs = {
  leftEdgeTime: LOG_BEGIN_TIME,
  pixelsPerNs: CANVAS_WIDTH / 1_000_000_000,
  visibleViewportLeftPx: null,
  visibleViewportWidthPx: null,
};

const NUMBER_FONT_CONFIG: BMFontConfig = {
  pages: ['assets/zzz-roboto-number-msdf.png'],
  common: {
    lineHeight: 32,
    base: 26,
    scaleW: 256,
    scaleH: 256,
    pages: 1,
    packed: 0,
    alphaChnl: 0,
    redChnl: 0,
    greenChnl: 0,
    blueChnl: 0,
  },
  chars: Array.from({ length: 10 }, (_, digit) => ({
    id: 48 + digit,
    index: digit,
    char: String(digit),
    width: 15,
    height: 20,
    xoffset: 1,
    yoffset: 2,
    xadvance: 16,
    chnl: 15,
    x: digit * 20,
    y: 0,
    page: 0,
  })),
};

describe('TimelineRenderer', () => {
  let gl: WebGL2RenderingContext;
  let renderer: TimelineRenderer;

  beforeEach(async () => {
    const canvas = document.createElement('canvas');
    canvas.width = CANVAS_WIDTH;
    canvas.height = CANVAS_HEIGHT;
    const context = canvas.getContext('webgl2', {
      antialias: false,
      preserveDrawingBuffer: true,
    });
    if (!context) {
      throw new Error('WebGL2 context is not supported in this environment');
    }
    gl = context;

    // Stub the number font atlas so setup does not depend on generated font assets.
    spyOn(WebGLUtil, 'loadTexture').and.callFake(async () => {
      const texture = gl.createTexture();
      if (!texture) {
        throw new Error('Failed to create a placeholder texture');
      }
      return texture;
    });
    spyOn(WebGLUtil, 'loadBMFontConfig').and.resolveTo(NUMBER_FONT_CONFIG);

    renderer = new TimelineRenderer();
    await renderer.setup(gl);
    renderer.resize(CANVAS_WIDTH, CANVAS_HEIGHT, 1);
  });

  // Reads the premultiplied RGBA bytes of the pixel at (x, y) with a top-left origin.
  function readPixel(x: number, y: number): number[] {
    const pixel = new Uint8Array(4);
    gl.readPixels(
      x,
      CANVAS_HEIGHT - 1 - y,
      1,
      1,
      gl.RGBA,
      gl.UNSIGNED_BYTE,
      pixel,
    );
    return Array.from(pixel);
  }

  // Paints a row with its timeline type color through the background pass and leaves the area below the rows transparent.
  it('draws row backgrounds as part of a frame', () => {
    renderer.update(
      CHART_VIEW_MODEL,
      generateDefaultChartStyle(),
      RULER_VIEW_MODEL,
      generateDefaultRulerStyle(STYLE_STORE),
      {},
      0xffffffff,
      IdBitset.createEmpty(),
      IdBitset.createEmpty(),
    );

    renderer.render(gl, RENDER_ARGS);

    expect(readPixel(16, 12)).toEqual([51, 102, 153, 255]);
    expect(readPixel(16, 40)).toEqual([0, 0, 0, 0]);
  });

  // Returns without drawing or throwing while no view models have been provided.
  it('draws nothing before the first update', () => {
    renderer.render(gl, RENDER_ARGS);

    expect(readPixel(16, 12)).toEqual([0, 0, 0, 0]);
  });

  // Propagates isLogFilterActive true from update into TimelineRendererSharedResource.beforeRender during render.
  it('forwards isLogFilterActive true to shared resources during render', () => {
    const beforeRenderSpy = spyOn(
      TimelineRendererSharedResource.prototype,
      'beforeRender',
    ).and.callThrough();
    renderer.update(
      CHART_VIEW_MODEL,
      generateDefaultChartStyle(),
      RULER_VIEW_MODEL,
      generateDefaultRulerStyle(STYLE_STORE),
      {},
      0xffffffff,
      IdBitset.createEmpty(),
      IdBitset.createEmpty(),
      false,
      true,
    );

    renderer.render(gl, RENDER_ARGS);

    expect(beforeRenderSpy).toHaveBeenCalledWith(
      gl,
      jasmine.objectContaining({ isLogFilterActive: true }),
    );
  });

  // Defaults isLogFilterActive to false in TimelineRendererSharedResource.beforeRender when omitted from update.
  it('defaults isLogFilterActive to false when omitted in update', () => {
    const beforeRenderSpy = spyOn(
      TimelineRendererSharedResource.prototype,
      'beforeRender',
    ).and.callThrough();
    renderer.update(
      CHART_VIEW_MODEL,
      generateDefaultChartStyle(),
      RULER_VIEW_MODEL,
      generateDefaultRulerStyle(STYLE_STORE),
      {},
      0xffffffff,
      IdBitset.createEmpty(),
      IdBitset.createEmpty(),
    );

    renderer.render(gl, RENDER_ARGS);

    expect(beforeRenderSpy).toHaveBeenCalledWith(
      gl,
      jasmine.objectContaining({ isLogFilterActive: false }),
    );
  });
});
