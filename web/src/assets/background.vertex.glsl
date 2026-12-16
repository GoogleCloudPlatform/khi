#version 300 es
precision highp float;
precision highp int;

#include "shared.glsl"

// Per-instance attributes describing one background rectangle.
layout(location = 0) in vec4 rect; // x, y, width, height in logical pixels with a top-left origin.
layout(location = 1) in vec4 topColor; // Straight-alpha Display-P3 color at the top edge.
layout(location = 2) in vec4 bottomColor; // Straight-alpha Display-P3 color at the bottom edge.

out vec2 devicePx; // Fragment position in device pixels with a top-left origin.
flat out vec4 deviceRect; // Rectangle bounds in device pixels: xy = min corner, zw = max corner.
flat out vec4 topColorPremultiplied;
flat out vec4 bottomColorPremultiplied;

void main(){
  vec2 corner = vec2(float(gl_VertexID & 1), float((gl_VertexID >> 1) & 1));
  // Expand the quad by one device pixel on every side so thin or fractional rectangles still rasterize the pixels
  // they partially cover; the fragment shader turns the overlap into coverage.
  float padPx = 1.0 / max(vs.devicePixelRatio, 1e-6);
  vec2 logicalPos = rect.xy - padPx + corner * (rect.zw + 2.0 * padPx);

  devicePx = logicalPos * vs.devicePixelRatio;
  deviceRect = vec4(rect.xy, rect.xy + rect.zw) * vs.devicePixelRatio;
  // Interpolate gradients in premultiplied space. The background only uses gradients whose two ends share the same RGB,
  // for which this gives the same result as the non-premultiplied interpolation Canvas2D performs.
  topColorPremultiplied = vec4(topColor.rgb * topColor.a, topColor.a);
  bottomColorPremultiplied = vec4(bottomColor.rgb * bottomColor.a, bottomColor.a);

  vec2 ndc = logicalPos / vs.canvasResolution * 2.0 - 1.0;
  gl_Position = vec4(ndc.x, -ndc.y, 0.0, 1.0);
}
