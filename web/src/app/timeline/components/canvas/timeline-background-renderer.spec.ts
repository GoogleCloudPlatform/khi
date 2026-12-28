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

import { SharedTmpBuffer } from './glutil';
import { BackgroundRect } from './timeline-background-layout';
import { TimelineBackgroundRenderer } from './timeline-background-renderer';
import { TimelineRendererSharedResource } from './timeline-shared-resource';

const CANVAS_WIDTH = 16;
const CANVAS_HEIGHT = 8;
// Allows small rounding differences between GPU and software rasterizers when converting to 8-bit.
const CHANNEL_TOLERANCE = 2;

describe('TimelineBackgroundRenderer', () => {
  let gl: WebGL2RenderingContext;
  let renderer: TimelineBackgroundRenderer;
  let tmpBuffer: SharedTmpBuffer;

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
    tmpBuffer = new SharedTmpBuffer();

    const sharedResource = new TimelineRendererSharedResource();
    const viewStateUBO = gl.createBuffer();
    if (!viewStateUBO) {
      throw new Error('Failed to create the ViewState UBO');
    }
    sharedResource.uboViewState = viewStateUBO;
    sharedResource.uboViewStateSource = new ArrayBuffer(48);
    sharedResource.beforeRender(gl, {
      width: CANVAS_WIDTH,
      height: CANVAS_HEIGHT,
      devicePixelRatio: 1,
      pixelsPerNs: 1,
      leftEdgeTime: 0n,
      selectedLogIndex: 0xffffffff,
      isLogFilterActive: false,
      visibleViewportLeftPx: 0,
      visibleViewportRightPx: CANVAS_WIDTH,
    });

    renderer = new TimelineBackgroundRenderer(sharedResource);
    await renderer.setup(gl);
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);
  });

  function render(rects: BackgroundRect[]) {
    renderer.render(gl, rects, tmpBuffer, {
      width: CANVAS_WIDTH,
      height: CANVAS_HEIGHT,
      dpr: 1,
    });
  }

  // Reads the premultiplied RGBA bytes of the pixel at (x, y) with a top-left origin.
  function readPixel(x: number, y: number): number[] {
    return Array.from(readRegion(x, y, 1, 1));
  }

  // Reads the premultiplied RGBA bytes of a rectangular region given with a top-left origin.
  function readRegion(
    x: number,
    y: number,
    width: number,
    height: number,
  ): Uint8Array {
    const pixels = new Uint8Array(width * height * 4);
    gl.readPixels(
      x,
      CANVAS_HEIGHT - y - height,
      width,
      height,
      gl.RGBA,
      gl.UNSIGNED_BYTE,
      pixels,
    );
    return pixels;
  }

  // Returns the largest per-channel distance between any pixel in the region and the expected RGBA bytes.
  function maxDeviation(pixels: Uint8Array, expected: number[]): number {
    return pixels.reduce(
      (max, value, i) => Math.max(max, Math.abs(value - expected[i % 4])),
      0,
    );
  }

  function expectPixelNear(actual: number[], expected: number[]) {
    actual.forEach((value, i) =>
      expect(Math.abs(value - expected[i]))
        .withContext(`channel ${i}: ${actual} vs ${expected}`)
        .toBeLessThanOrEqual(CHANNEL_TOLERANCE),
    );
  }

  // Fills every pixel inside an opaque pixel-aligned rectangle with its color.
  it('fills an opaque rectangle with its color', () => {
    render([
      {
        x: 0,
        y: 2,
        width: CANVAS_WIDTH,
        height: 3,
        topColor: [1, 0.5, 0, 1],
        bottomColor: [1, 0.5, 0, 1],
      },
    ]);

    const rowPixels = readRegion(0, 2, CANVAS_WIDTH, 3);
    expect(maxDeviation(rowPixels, [255, 128, 0, 255])).toBeLessThanOrEqual(
      CHANNEL_TOLERANCE,
    );
  });

  // Leaves pixels outside every rectangle fully transparent so the canvas stays transparent where no row exists.
  it('keeps pixels outside rectangles transparent', () => {
    render([
      {
        x: 0,
        y: 2,
        width: CANVAS_WIDTH,
        height: 3,
        topColor: [1, 0.5, 0, 1],
        bottomColor: [1, 0.5, 0, 1],
      },
    ]);

    expect(readPixel(4, 1)).toEqual([0, 0, 0, 0]);
    expect(readPixel(4, 5)).toEqual([0, 0, 0, 0]);
  });

  // Renders a 0.5 px wide line inside one device pixel at half coverage instead of dropping it.
  it('covers half of a pixel with a 0.5 px line', () => {
    render([
      {
        x: 5.25,
        y: 0,
        width: 0.5,
        height: CANVAS_HEIGHT,
        topColor: [0, 0, 1, 1],
        bottomColor: [0, 0, 1, 1],
      },
    ]);

    expectPixelNear(readPixel(5, 3), [0, 0, 128, 128]);
    expect(readPixel(4, 3)).toEqual([0, 0, 0, 0]);
    expect(readPixel(6, 3)).toEqual([0, 0, 0, 0]);
  });

  // Splits a 0.5 px line straddling a pixel boundary into a quarter coverage on each side.
  it('splits a line across a pixel boundary', () => {
    render([
      {
        x: 5.75,
        y: 0,
        width: 0.5,
        height: CANVAS_HEIGHT,
        topColor: [0, 0, 1, 1],
        bottomColor: [0, 0, 1, 1],
      },
    ]);

    expectPixelNear(readPixel(5, 3), [0, 0, 64, 64]);
    expectPixelNear(readPixel(6, 3), [0, 0, 64, 64]);
  });

  // Interpolates the color vertically in premultiplied space, sampled at pixel centers.
  it('draws a vertical gradient', () => {
    render([
      {
        x: 0,
        y: 0,
        width: CANVAS_WIDTH,
        height: CANVAS_HEIGHT,
        topColor: [0, 1, 0, 1],
        bottomColor: [0, 1, 0, 0],
      },
    ]);

    expectPixelNear(readPixel(3, 0), [0, 239, 0, 239]);
    expectPixelNear(readPixel(3, 4), [0, 112, 0, 112]);
    expectPixelNear(readPixel(3, 7), [0, 16, 0, 16]);
  });

  // Blends later rectangles over earlier ones with premultiplied source-over, preserving the paint order.
  it('blends rectangles in order', () => {
    render([
      {
        x: 0,
        y: 0,
        width: CANVAS_WIDTH,
        height: CANVAS_HEIGHT,
        topColor: [1, 0, 0, 1],
        bottomColor: [1, 0, 0, 1],
      },
      {
        x: 0,
        y: 0,
        width: CANVAS_WIDTH,
        height: CANVAS_HEIGHT,
        topColor: [0, 0, 1, 0.5],
        bottomColor: [0, 0, 1, 0.5],
      },
    ]);

    expectPixelNear(readPixel(8, 4), [128, 0, 128, 255]);
  });

  // Skips the draw call entirely when the frame has no background rectangles.
  it('issues no draw call for an empty rectangle list', () => {
    const drawSpy = spyOn(gl, 'drawArraysInstanced').and.callThrough();

    render([]);

    expect(drawSpy).not.toHaveBeenCalled();
  });

  // Unbinds its program and VAO and turns off a previously enabled depth test, so the row renderers start from a
  // known state.
  it('leaves no program or VAO bound and disables the depth test', () => {
    gl.enable(gl.DEPTH_TEST);

    render([
      {
        x: 0,
        y: 0,
        width: 1,
        height: 1,
        topColor: [1, 1, 1, 1],
        bottomColor: [1, 1, 1, 1],
      },
    ]);

    expect(gl.getParameter(gl.CURRENT_PROGRAM)).toBeNull();
    expect(gl.getParameter(gl.VERTEX_ARRAY_BINDING)).toBeNull();
    expect(gl.isEnabled(gl.DEPTH_TEST)).toBeFalse();
  });
});
