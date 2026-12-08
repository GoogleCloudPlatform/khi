#version 300 es
precision highp float;
precision highp int;

#define MAX_REVISION_INDEX_DIGITS 5
// Matches distanceField.distanceRange emitted by scripts/msdf-generator/index.js.
#define MSDF_PIXEL_RANGE 4.0
// Minimum clearance in logical pixels kept beside sticky labels before hiding them.
#define LABEL_MIN_GAP_PX 4.0
// Width span in logical pixels over which sticky digits and icons smoothly fade out.
#define LABEL_FADE_RANGE_PX 8.0

#include "shared.glsl"
#include "revision.shared.glsl"

flat in RevisionModel revisionModel;
in vec2 uv;
in vec2 revisionScreenSize;
flat in vec2 revisionClippedStripeOffsetsPx;
flat in vec2 revisionVisibleRangePx;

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

// Renders the revision index text pinned to the visible right edge of the revision.
// Returns a vec2 where:
// x: Faded alpha coverage of the index digits.
// y: Remaining visible logical pixel width to the left of the rendered digits.
vec2 revisionIndexFontAlphaAndRemainingXPx(float viewportXPx, float localYPx, float visibleWidthPx){
  float alpha = 0.0;
  vec2 screenPositionFromRight = vec2(revisionVisibleRangePx.y - viewportXPx, localYPx);
  vec2 screenPositionFromFontRightBottom = screenPositionFromRight - rls.fontPaddingInPx;
  uint revisionIndex = revisionModel.revisionIndex;
  float textWidthPx = 0.0;

  // Iterate through digits of the revision index from right to left.
  for(int i = 0; i < MAX_REVISION_INDEX_DIGITS; i++){
    uint digit = revisionIndex % 10u;
    float fontAspectRatio = numberMSDFAtlasParam.digitUVs[digit].z / numberMSDFAtlasParam.digitUVs[digit].w;
    float glyphWidthPx = rls.fontSizeInPx * fontAspectRatio;
    vec2 localFontUV = screenPositionFromFontRightBottom / vec2(glyphWidthPx, rls.fontSizeInPx);
    localFontUV.x = 1.0 - localFontUV.x;

    // Accumulate alpha for the current digit.
    alpha += numberGlyphAlpha(localFontUV, int(digit), rls.fontThicknessBySelectionType[revisionModel.selectionStatus]) * maskUVIn01(localFontUV);
    textWidthPx = max(textWidthPx, float(i) * rls.fontStepInPx + glyphWidthPx);

    screenPositionFromFontRightBottom.x -= rls.fontStepInPx;
    revisionIndex /= 10u;
    if(revisionIndex == 0u){
      break;
    }
  }
  float minFontWidthPx = rls.fontPaddingInPx.x + textWidthPx + LABEL_MIN_GAP_PX;
  float fontVisibility = smoothstep(minFontWidthPx, minFontWidthPx + LABEL_FADE_RANGE_PX, visibleWidthPx);
  float remainingLeftPx = visibleWidthPx - rls.fontPaddingInPx.x - textWidthPx;
  return vec2(alpha * fontVisibility, remainingLeftPx);
}

// Renders the revision state icon pinned to the visible left edge when space remains beside the index.
float revisionIconAlpha(float viewportXPx, float localYPx, float remainingLeftPx){
  if(revisionModel.iconUVSize.z <= 0.0 || revisionModel.iconUVSize.w <= 0.0){
    return 0.0;
  }
  vec2 screenPositionFromIconLeft = vec2(viewportXPx - revisionVisibleRangePx.x, localYPx) - rls.iconPaddingInPx;
  float iconWidthPx = rls.iconSizeInPx * (revisionModel.iconUVSize.z / revisionModel.iconUVSize.w);
  float minIconSpacePx = rls.iconPaddingInPx.x + iconWidthPx + LABEL_MIN_GAP_PX;
  float iconVisibility = smoothstep(minIconSpacePx, minIconSpacePx + LABEL_FADE_RANGE_PX, remainingLeftPx);
  vec2 iconUV = screenPositionFromIconLeft / vec2(iconWidthPx, rls.iconSizeInPx);
  return iconGlyphAlpha(iconUV, revisionModel.iconUVSize, rls.iconThicknessBySelectionType[revisionModel.selectionStatus]) * maskUVIn01(iconUV) * iconVisibility;
}


void main(){
  // 1. Render sticky text and icon anchored to the visible horizontal span.
  float viewportXPx = gl_FragCoord.x / max(vs.devicePixelRatio, 1e-6);
  float localYPx = uv.y * revisionScreenSize.y;
  float visibleWidthPx = revisionVisibleRangePx.y - revisionVisibleRangePx.x;
  vec2 fontAlphaAndRemainingX = revisionIndexFontAlphaAndRemainingXPx(viewportXPx, localYPx, visibleWidthPx);
  float fontAlpha = fontAlphaAndRemainingX.x;
  float iconAlpha = revisionIconAlpha(viewportXPx, localYPx, fontAlphaAndRemainingX.y);
  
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
  float filterActive = float(revisionModel.filterStatus);
  vec3 finalRgb = mix(colorWithBorder, baseColor * (0.6 - isSelected * 0.15), glyphAlpha);
  fragColor.rgb = adjustSaturation(finalRgb, mix(FILTERED_OUT_SATURATION, 1.0, filterActive));
  fragColor.a = mix(baseAlpha, 1.0, darkAlpha) * mix(FILTERED_OUT_ALPHA, 1.0, filterActive);
  fragColor.rgb *= fragColor.a;
}
