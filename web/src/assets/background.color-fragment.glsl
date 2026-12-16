#version 300 es
precision highp float;
precision highp int;

#include "shared.glsl"

layout(location = 0) out vec4 fragColor;

in vec2 devicePx;
flat in vec4 deviceRect;
flat in vec4 topColorPremultiplied;
flat in vec4 bottomColorPremultiplied;

void main(){
  // Box-filter coverage: the area of this device pixel that overlaps the rectangle, computed per axis.
  // A linear overlap approximates Canvas2D area coverage better than smoothstep for sub-pixel lines.
  vec2 overlapMin = max(devicePx - 0.5, deviceRect.xy);
  vec2 overlapMax = min(devicePx + 0.5, deviceRect.zw);
  vec2 axisCoverage = clamp(overlapMax - overlapMin, 0.0, 1.0);
  float coverage = axisCoverage.x * axisCoverage.y;

  float rectHeight = deviceRect.w - deviceRect.y;
  float t = rectHeight > 0.0 ? clamp((devicePx.y - deviceRect.y) / rectHeight, 0.0, 1.0) : 0.0;
  // Output stays premultiplied because the canvas expects premultiplied alpha.
  fragColor = mix(topColorPremultiplied, bottomColorPremultiplied, t) * coverage;
}
