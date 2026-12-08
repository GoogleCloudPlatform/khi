#version 300 es
precision highp float;
precision highp int;

#include "shared.glsl"
#include "event.shared.glsl"

layout(location = 0) out vec4 fragColor;

in vec2 localPx;
in vec2 uvAfterRotation;
in float eventScreenSize;

flat in EventModel eventModel;

// Computes antialiased border coverage in logical pixels scaled by 1/SQRT2 to match the prior rotated-UV width.
float isBorder(float borderThickness, float sdfPx, float halfPx){
  float borderPx = borderThickness / SQRT2;
  return 1.0 - smoothstep(borderPx - halfPx, borderPx + halfPx, -sdfPx);
}

void main(){
  float halfPx = 0.5 / max(vs.devicePixelRatio, 1.0);
  float sdfPx = diamondSignedDistancePx(localPx, eventScreenSize);
  float outerAlpha = 1.0 - smoothstep(-halfPx, halfPx, sdfPx);
  // Discard transparent quad apron pixels so they do not write to the depth buffer.
  if(outerAlpha <= 0.0){
    discard;
  }

  // Calculate border factors for different states using physical-pixel smoothing.
  float hoverBorderAlpha = isBorder(els.hoverBorderThickness, sdfPx, halfPx);
  float selectionBorderAlpha = isBorder(els.selectionBorderThickness, sdfPx, halfPx);
  float borderAlpha = isBorder(els.borderThickness, sdfPx, halfPx);

  // Split colors between logType (bottom) and logSeverity (top) with physical-pixel antialiasing.
  float splitOffsetPx = (uvAfterRotation.y - els.severityColorRatio) * eventScreenSize;
  vec3 baseColor = mix(
    eventModel.logTypeColor.rgb,
    eventModel.logSeverityColor.rgb,
    smoothstep(-halfPx, halfPx, splitOffsetPx)
  );

  // Apply borders based on selection status (Hover, Selected, or None).
  vec3 colorWithBorder = mix(
    mix(
      mix(
        baseColor,
        mix(baseColor, vec3(1.0), 0.5), // Standard border is a lighter version of the base color.
        borderAlpha
      ),
      els.hoverBorderColor,
      hoverBorderAlpha * step(0.5, float(eventModel.selectionStatus)) // Apply hover border if Hover or Selected.
    ),
    els.selectionBorderColor,
    selectionBorderAlpha * step(1.5, float(eventModel.selectionStatus)) // Apply selection border if Selected.
  );

  float filterActive = float(eventModel.filterStatus);
  fragColor.rgb = adjustSaturation(colorWithBorder, mix(FILTERED_OUT_SATURATION, 1.0, filterActive));
  fragColor.a = mix(0.9, 1.0, borderAlpha) * mix(FILTERED_OUT_ALPHA, 1.0, filterActive) * outerAlpha;
  fragColor.rgb *= fragColor.a; // Canvas expects premultiplied alpha.
}
