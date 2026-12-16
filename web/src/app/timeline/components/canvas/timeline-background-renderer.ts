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

import { WebGLContextLostException } from './glcontextmanager';
import { SharedTmpBuffer, WebGLUtil } from './glutil';
import { BackgroundRect } from './timeline-background-layout';
import { TimelineRendererSharedResource } from './timeline-shared-resource';

/**
 * Logical canvas size and device pixel ratio used to set the full-canvas viewport of the background pass.
 */
interface BackgroundViewport {
  /** Logical canvas width in pixels. */
  readonly width: number;
  /** Logical canvas height in pixels. */
  readonly height: number;
  /** The device pixel ratio. */
  readonly dpr: number;
}

/**
 * Renders the timeline background (row colors, depth cues, dimming, grid lines, separators, and highlight frames)
 * with WebGL as one instanced draw of anti-aliased axis-aligned rectangles.
 *
 * Unlike the per-timeline static VBOs used by revisions and events, the instance buffer is refilled every frame
 * because the background depends on highlights, scroll, and zoom.
 */
export class TimelineBackgroundRenderer {
  public static readonly UBO_BINDING_VIEW_STATE = 0;

  public static readonly VBO_LAYOUT_LOCATION_RECT = 0;
  public static readonly VBO_LAYOUT_LOCATION_TOP_COLOR = 1;
  public static readonly VBO_LAYOUT_LOCATION_BOTTOM_COLOR = 2;

  /** Number of float32 values per instance: rect (4), top color (4), bottom color (4). */
  private static readonly FLOATS_PER_INSTANCE = 12;

  private program!: WebGLProgram;
  private vao!: WebGLVertexArrayObject;
  private instanceVBO!: WebGLBuffer;

  constructor(
    private readonly timelineSharedResource: TimelineRendererSharedResource,
  ) {}

  /**
   * Compiles the shaders and creates the VAO and instance buffer.
   * Runs again after a context restore, so it recreates every GL object.
   *
   * @param gl The WebGL2 rendering context.
   * @throws WebGLContextLostException if a GL object cannot be created.
   */
  async setup(gl: WebGL2RenderingContext): Promise<void> {
    this.program = await WebGLUtil.compileAndLinkShaders(
      gl,
      'assets/background.vertex.glsl',
      'assets/background.color-fragment.glsl',
      {
        '#include "shared.glsl"': 'assets/shared.glsl',
      },
    );
    WebGLUtil.setProgramUniformBlockBinding(
      gl,
      this.program,
      'ViewState',
      TimelineBackgroundRenderer.UBO_BINDING_VIEW_STATE,
    );

    const instanceVBO = gl.createBuffer();
    if (instanceVBO === null) {
      throw new WebGLContextLostException('Failed to create buffer');
    }
    this.instanceVBO = instanceVBO;
    const vao = gl.createVertexArray();
    if (vao === null) {
      throw new WebGLContextLostException('Failed to create vertex array');
    }
    this.vao = vao;

    const stride =
      TimelineBackgroundRenderer.FLOATS_PER_INSTANCE *
      Float32Array.BYTES_PER_ELEMENT;
    gl.bindVertexArray(this.vao);
    gl.bindBuffer(gl.ARRAY_BUFFER, this.instanceVBO);
    const locations = [
      TimelineBackgroundRenderer.VBO_LAYOUT_LOCATION_RECT,
      TimelineBackgroundRenderer.VBO_LAYOUT_LOCATION_TOP_COLOR,
      TimelineBackgroundRenderer.VBO_LAYOUT_LOCATION_BOTTOM_COLOR,
    ];
    locations.forEach((location, i) => {
      gl.vertexAttribPointer(
        location,
        4,
        gl.FLOAT,
        false,
        stride,
        i * 4 * Float32Array.BYTES_PER_ELEMENT,
      );
      gl.vertexAttribDivisor(location, 1);
      gl.enableVertexAttribArray(location);
    });
    gl.bindVertexArray(null);
    gl.bindBuffer(gl.ARRAY_BUFFER, null);
  }

  /**
   * Draws the rectangles in order over the whole canvas with depth test disabled and premultiplied blending.
   * Leaves no VAO or program bound because the row renderers set their own state afterwards.
   * Expects the shared ViewState UBO to be updated for the current frame.
   *
   * @param gl The WebGL2 rendering context.
   * @param rects The rectangles to draw, from bottom-most to top-most.
   * @param tmpBuffer Shared temporary buffer used to stage instance data.
   * @param viewport The logical canvas size and device pixel ratio.
   */
  render(
    gl: WebGL2RenderingContext,
    rects: readonly BackgroundRect[],
    tmpBuffer: SharedTmpBuffer,
    viewport: BackgroundViewport,
  ): void {
    if (rects.length === 0) {
      return;
    }
    const stride = TimelineBackgroundRenderer.FLOATS_PER_INSTANCE;
    const instanceData = tmpBuffer.float32Array(rects.length * stride);
    rects.forEach((rect, i) => {
      const offset = i * stride;
      instanceData[offset] = rect.x;
      instanceData[offset + 1] = rect.y;
      instanceData[offset + 2] = rect.width;
      instanceData[offset + 3] = rect.height;
      instanceData.set(rect.topColor, offset + 4);
      instanceData.set(rect.bottomColor, offset + 8);
    });
    gl.bindBuffer(gl.ARRAY_BUFFER, this.instanceVBO);
    gl.bufferData(gl.ARRAY_BUFFER, instanceData, gl.DYNAMIC_DRAW);
    gl.bindBuffer(gl.ARRAY_BUFFER, null);

    gl.viewport(
      0,
      0,
      viewport.width * viewport.dpr,
      viewport.height * viewport.dpr,
    );
    gl.disable(gl.DEPTH_TEST);
    gl.enable(gl.BLEND);
    gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
    gl.useProgram(this.program);
    gl.bindVertexArray(this.vao);
    gl.bindBufferBase(
      gl.UNIFORM_BUFFER,
      TimelineBackgroundRenderer.UBO_BINDING_VIEW_STATE,
      this.timelineSharedResource.uboViewState,
    );

    gl.drawArraysInstanced(gl.TRIANGLE_STRIP, 0, 4, rects.length);

    gl.bindVertexArray(null);
    gl.useProgram(null);
  }
}
