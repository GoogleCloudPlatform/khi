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

  float filterActive = float(eventModel.filterStatus);
  float logFilterActive = step(0.5, float(vs.logFilterActive));
  float isMatchedUnderFilter = filterActive * logFilterActive;
  float isHovered = step(0.5, float(eventModel.selectionStatus));
  float isSelected = step(1.5, float(eventModel.selectionStatus));

  // Unfiltered matched appearance uses the standard lighter bevel border.
  vec3 standardMatchedColor = mix(
    baseColor,
    mix(baseColor, vec3(1.0), 0.5),
    borderAlpha
  );

  // Under an active log filter, frame matched events with a dark outer ring and crisp white
  // inner hairline so hits pop cleanly out of dense clusters without colliding with state hues.
  const vec3 matchFocusOuterColor = vec3(0.08, 0.10, 0.14);
  const vec3 matchFocusInnerColor = vec3(1.0);
  float outerRingPx = FILTERED_MATCH_EVENT_OUTER_RING_PX;
  float innerRingPx =
    FILTERED_MATCH_EVENT_INNER_RING_PX * smoothstep(10.0, 16.0, eventScreenSize);
  float matchOuterRing = isBorder(outerRingPx * SQRT2, sdfPx, halfPx);
  float matchInnerRing = isBorder((outerRingPx + innerRingPx) * SQRT2, sdfPx, halfPx);
  vec3 emphasizedMatchedColor = mix(baseColor, matchFocusInnerColor, matchInnerRing);
  emphasizedMatchedColor = mix(emphasizedMatchedColor, matchFocusOuterColor, matchOuterRing);

  vec3 activeBaseWithBorder = mix(
    standardMatchedColor,
    emphasizedMatchedColor,
    isMatchedUnderFilter
  );

  // Filtered-out event appearance preserves full hue with a diamond-aligned white crosshatch
  // and a slim outer rim over an opaque white-mixed base so underlying revisions do not bleed through.
  float crosshatch = filteredOutCrosshatchCoverage(
    localPx,
    FILTERED_OUT_EVENT_CROSSHATCH_PITCH_PX,
    FILTERED_OUT_EVENT_CROSSHATCH_LINE_WIDTH_PX,
    halfPx,
    0.5
  );
  vec3 filteredBodyColor = mix(
    mix(baseColor, vec3(1.0), FILTERED_OUT_EVENT_BASE_WHITE_MIX),
    vec3(1.0),
    crosshatch * FILTERED_OUT_EVENT_LINE_WHITE_MIX
  );
  float filteredSlimBorder = isBorder(
    FILTERED_OUT_EVENT_BORDER_THICKNESS_PX * SQRT2,
    sdfPx,
    halfPx
  );
  vec3 filteredBaseWithBorder = mix(
    filteredBodyColor,
    baseColor,
    filteredSlimBorder * FILTERED_OUT_EVENT_BORDER_STRENGTH
  );

  vec3 baseWithStandardBorder = mix(
    filteredBaseWithBorder,
    activeBaseWithBorder,
    filterActive
  );

  // Apply hover and selection borders above both matched and filtered-out fills.
  vec3 colorWithBorder = mix(
    mix(
      baseWithStandardBorder,
      els.hoverBorderColor,
      hoverBorderAlpha * isHovered
    ),
    els.selectionBorderColor,
    selectionBorderAlpha * isSelected
  );

  float activeAlpha = mix(mix(0.9, 1.0, borderAlpha), 1.0, isMatchedUnderFilter);
  fragColor.rgb = colorWithBorder;
  fragColor.a = mix(1.0, activeAlpha, filterActive) * outerAlpha;
  fragColor.rgb *= fragColor.a; // Canvas expects premultiplied alpha.
}
