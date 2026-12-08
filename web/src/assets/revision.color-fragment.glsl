#version 300 es
precision highp float;
precision highp int;

#define MAX_REVISION_INDEX_DIGITS 5
// Matches distanceField.distanceRange emitted by scripts/msdf-generator/index.js.
#define MSDF_PIXEL_RANGE 4.0

#include "shared.glsl"
#include "revision.shared.glsl"

flat in RevisionModel revisionModel;
in vec2 uv;
in vec2 revisionScreenSize;
flat in vec2 revisionClippedStripeOffsetsPx;

layout(location = 0) out vec4 fragColor;

// Computes the median of RGB values, used for MSDF (Multi-channel Signed Distance Field) text rendering.
float median(vec3 c){
   return max(min(c.r, c.g), min(max(c.r, c.g), c.b));
}

// Converts a median MSDF distance into physical-pixel-antialiased alpha using the atlas texel range.
// Clamps the smoothing half-width inside [0, 1] margins so low thresholds never tint empty glyph box pixels.
float msdfToAlpha(sampler2D atlas, vec2 texCoord, float sdf, float threshold){
  vec2 unitRange = vec2(MSDF_PIXEL_RANGE) / vec2(textureSize(atlas, 0));
  vec2 screenTexSize = vec2(1.0) / max(fwidth(texCoord), vec2(1e-6));
  float screenPxRange = max(0.5 * dot(unitRange, screenTexSize), 1.0);
  float maxSafeAntialias = max(min(threshold, 1.0 - threshold) * 0.98, 0.01);
  float antialias = min(0.5 / screenPxRange, maxSafeAntialias);
  return smoothstep(threshold - antialias, threshold + antialias, sdf);
}

// Samples the number MSDF texture and returns antialiased glyph coverage for a specific digit.
float numberGlyphAlpha(vec2 uv, int digit, float threshold){
  vec4 digitUV = numberMSDFAtlasParam.digitUVs[digit];
  vec4 digitOffsets = numberMSDFAtlasParam.digitOffsets[digit];
  uv.y = 1. - uv.y; // Flip Y coordinate for texture sampling.
  vec2 uvInDigit = digitOffsets.xy + digitUV.xy + uv * digitUV.zw;
  vec4 msdf = texture(numbersMSDFTexture, uvInDigit);
  return msdfToAlpha(numbersMSDFTexture, uvInDigit, median(msdf.rgb), threshold);
}

// Samples the icon MSDF texture and returns antialiased glyph coverage.
float iconGlyphAlpha(vec2 uv, vec4 offsetSizes, float threshold){
  uv.y = 1. - uv.y; // Flip Y coordinate.
  vec2 uvInIcon = offsetSizes.xy + uv * offsetSizes.zw;
  vec4 msdf = texture(iconsMSDFTexture, uvInIcon);
  return msdfToAlpha(iconsMSDFTexture, uvInIcon, median(msdf.rgb), threshold);
}

// Computes antialiased border coverage with 1-physical-pixel edge smoothing.
float isBorder(float borderThickness, float halfPx){
  vec2 distPx = max(min(uv, 1.0 - uv) * revisionScreenSize, vec2(0.0));
  vec2 borderThresholdPx = vec2(borderThickness / 2.0, borderThickness);
  vec2 isBorderByAxis = vec2(1.0) - smoothstep(borderThresholdPx - vec2(halfPx), borderThresholdPx + vec2(halfPx), distPx);
  return max(isBorderByAxis.x, isBorderByAxis.y);
}

// Computes antialiased coverage within thicknessPx of any box edge in logical pixels.
float isUniformEdgeBorder(float thicknessPx, float halfPx){
  vec2 distPx = max(min(uv, 1.0 - uv) * revisionScreenSize, vec2(0.0));
  float edge = min(distPx.x, distPx.y);
  return 1.0 - smoothstep(thicknessPx - halfPx, thicknessPx + halfPx, edge);
}

// Evaluates a continuous 50% duty-cycle stripe antialiased across one physical pixel and damped near Nyquist.
float antialiasedStripe(float coord, float pitch, float gradientMag, float halfPx){
  float safePitch = max(pitch, 1e-6);
  float halfWidthPhase = (halfPx * gradientMag) / safePitch;
  float triangle = abs(fract(coord / safePitch - 0.25) - 0.5);
  float stripe = smoothstep(0.25 - halfWidthPhase, 0.25 + halfWidthPhase, triangle);
  return mix(stripe, 0.5, smoothstep(0.20, 0.50, halfWidthPhase));
}

// Generates an antialiased diagonal stripe pattern.
float stripePattern(float pitch, float halfPx){
  vec2 revisionRelativeUV = uv * revisionScreenSize;
  float diagonalVal = revisionClippedStripeOffsetsPx.y + revisionRelativeUV.x + revisionRelativeUV.y;
  return antialiasedStripe(diagonalVal, pitch, SQRT2, halfPx);
}

// Generates an antialiased dashed pattern along the border.
float borderStripePattern(float pitch, float halfPx){
  vec2 revisionRelativeUV = uv * revisionScreenSize;  
  vec2 distFromEdge = min(revisionRelativeUV, revisionScreenSize - revisionRelativeUV);

  float isVerticalEdge = step(distFromEdge.x, distFromEdge.y);

  float posAlongBorder = mix(revisionClippedStripeOffsetsPx.x + revisionRelativeUV.x, revisionRelativeUV.y, isVerticalEdge);

  return antialiasedStripe(posAlongBorder, pitch, 1.0, halfPx);
}

// maskUVIn01 returns 1.0 if uv is in [0,1]^2, 0.0 otherwise.
// Used to clip font/icon rendering to their specific bounding boxes.
float maskUVIn01(vec2 uv){
  vec2 minMask = step(vec2(0.0), uv);
  vec2 maxMask = step(uv, vec2(1.0));
  return minMask.x * minMask.y * maxMask.x * maxMask.y;
}

// Renders the revision index text.
// Returns a vec2 where:
// x: Accumulate alpha of the text.
// y: Remaining X space ratio (used to determine if there is enough space for the icon).
vec2 revisionIndexFontAlphaAndRemainingXRatio(){
  float alpha = .0;
  // Start rendering from the top-right corner.
  vec2 screenPosition = vec2(1. - uv.x,uv.y) * revisionScreenSize;
  vec2 screenPositionFromFontRightBottom = screenPosition - rls.fontPaddingInPx;
  uint revisionIndex = revisionModel.revisionIndex;
  float remainingX = revisionScreenSize.x - rls.fontPaddingInPx.x;
  
  // Iterate through digits of the revision index.
  for(int i = 0; i < MAX_REVISION_INDEX_DIGITS; i++){
    uint digit = revisionIndex % uint(10);
    float fontAspectRatio = numberMSDFAtlasParam.digitUVs[digit].z / numberMSDFAtlasParam.digitUVs[digit].w;
    vec2 fontOffset = vec2(rls.fontPaddingInPx.x, rls.fontPaddingInPx.y + rls.fontStepInPx * float(i));
    vec2 localFontUV = screenPositionFromFontRightBottom / (vec2(rls.fontSizeInPx * fontAspectRatio, rls.fontSizeInPx));
    localFontUV.x = 1. - localFontUV.x;
    
    // Accumulate alpha for the current digit.
    alpha += numberGlyphAlpha(localFontUV, int(digit), rls.fontThicknessBySelectionType[revisionModel.selectionStatus]) * maskUVIn01(localFontUV);
    
    screenPositionFromFontRightBottom.x -= rls.fontStepInPx;
    remainingX -= rls.fontStepInPx;
    revisionIndex /= uint(10);
    if(revisionIndex == uint(0)){
      break;
    }
  }
  return vec2(alpha, remainingX / revisionScreenSize.x);
}

// Renders the revision state icon on the left side.
float revisionIconAlpha(){
  vec2 screenPositionRelativeToLeftRevision = uv * revisionScreenSize;
  vec2 screenPositionRelativeToIconLeft = screenPositionRelativeToLeftRevision - rls.iconPaddingInPx;
  float iconAspectRatio = revisionModel.iconUVSize.z / revisionModel.iconUVSize.w;
  vec2 iconUV = screenPositionRelativeToIconLeft / vec2(rls.iconSizeInPx * iconAspectRatio, rls.iconSizeInPx);
  return iconGlyphAlpha(iconUV, revisionModel.iconUVSize, rls.iconThicknessBySelectionType[revisionModel.selectionStatus]) * maskUVIn01(iconUV);
}


void main(){
  // 1. Render Text and Icon
  vec2 fontAlphaAndRemainingX = revisionIndexFontAlphaAndRemainingXRatio();
  float fontAlpha = fontAlphaAndRemainingX.x;
  // Only render icon if there is enough space (based on remaining X from text).
  float iconAlpha = revisionIconAlpha() * step(0.5,fontAlphaAndRemainingX.y);
  
  // 2. Compute stripe patterns and state borders.
  // Use a neutral focus ring with an inner hairline for selection so state hues remain legible without loud accent colors.
  const vec3 selectionFocusColor = vec3(0.14, 0.16, 0.19);
  const vec3 selectionInnerLineColor = vec3(0.98);
  float halfPx = 0.5 / max(vs.devicePixelRatio, 1.0);
  float borderStripeAlpha = mix(1.0, borderStripePattern(rls.borderStripePitch, halfPx), float(revisionModel.borderStripePatten));
  float bodyStripeAlpha = mix(1.0, stripePattern(rls.bodyStripePitch, halfPx), float(revisionModel.bodyStripePattern));
  float isSelected = step(1.5, float(revisionModel.selectionStatus));
  float isHovered = step(0.5, float(revisionModel.selectionStatus)) * (1.0 - isSelected);
  float isUnselected = 1.0 - max(isSelected, isHovered);
  float hasRoomForInnerLine = step(8.0, min(revisionScreenSize.x, revisionScreenSize.y));
  float normalBorderAlpha = isBorder(rls.borderThickness, halfPx) * borderStripeAlpha * isUnselected;
  float hoverBorderAlpha = isBorder(rls.borderThickness * 1.05, halfPx) * borderStripeAlpha * isHovered;
  // Layer the 2.5px inner hairline region beneath the 1.5px outer ring so antialiased edges meet without baseColor bleed.
  float selectionOuterAlpha = isUniformEdgeBorder(1.5, halfPx) * isSelected;
  float selectionInnerAlpha = isUniformEdgeBorder(2.5, halfPx) * isSelected * hasRoomForInnerLine;
  float alphaScale = 1.0 + isSelected * 0.40 + isHovered * 0.25;
  float baseAlpha = min(0.85, revisionModel.alphaTransparency * alphaScale) * mix(0.5, 1.0, bodyStripeAlpha);

  // 3. Combine opaque element coverage (text, icon, and borders).
  float glyphAlpha = clamp(max(fontAlpha, iconAlpha), 0.0, 1.0);
  float darkAlpha = max(
    glyphAlpha,
    max(normalBorderAlpha, max(hoverBorderAlpha, max(selectionOuterAlpha, selectionInnerAlpha * 0.95)))
  );

  // 4. Compose final premultiplied color.
  vec3 baseColor = revisionModel.baseColor.rgb;
  vec3 colorWithBorder = mix(baseColor, baseColor * 0.76, hoverBorderAlpha);
  colorWithBorder = mix(colorWithBorder, selectionInnerLineColor, selectionInnerAlpha);
  colorWithBorder = mix(colorWithBorder, selectionFocusColor, selectionOuterAlpha);
  fragColor.rgb = mix(colorWithBorder, baseColor * (0.6 - isSelected * 0.15), glyphAlpha);
  fragColor.a = mix(baseAlpha, 1.0, darkAlpha) * mix(0.2, 1.0, float(revisionModel.filterStatus));
  fragColor.rgb *= fragColor.a;
}
