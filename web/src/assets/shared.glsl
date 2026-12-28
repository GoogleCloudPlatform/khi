// Mathematical constants.
#define PI 3.141592653589793
#define SQRT2 1.414213562373095

// Bitset texture constant
#define BITSET_TEXTURE_WIDTH 2048u

// Sentinel value indicating that no log is currently selected.
#define NO_LOG_INDEX_SELECTED 0xFFFFFFFFu

// Filtered-out +/-45-degree white diamond crosshatch geometry and blend constants.
// Revisions and events preserve full hue while receding behind matched items via a fine white weave.
#define FILTERED_OUT_REVISION_CROSSHATCH_PITCH_PX 3.5
#define FILTERED_OUT_REVISION_CROSSHATCH_LINE_WIDTH_PX 1.2
#define FILTERED_OUT_REVISION_WHITE_MIX 0.54
#define FILTERED_OUT_REVISION_BODY_ALPHA_SCALE 0.90
#define FILTERED_OUT_REVISION_BORDER_ALPHA 0.30
#define FILTERED_OUT_REVISION_GLYPH_ALPHA 0.40
#define FILTERED_OUT_EVENT_CROSSHATCH_PITCH_PX 3.4
#define FILTERED_OUT_EVENT_CROSSHATCH_LINE_WIDTH_PX 1.14
#define FILTERED_OUT_EVENT_BASE_WHITE_MIX 0.38
#define FILTERED_OUT_EVENT_LINE_WHITE_MIX 0.58
#define FILTERED_OUT_EVENT_BORDER_THICKNESS_PX 0.55
#define FILTERED_OUT_EVENT_BORDER_STRENGTH 0.30
#define FILTERED_MATCH_EVENT_OUTER_RING_PX 1.35
#define FILTERED_MATCH_EVENT_INNER_RING_PX 0.90

// ViewState containing the global viewport and time state.
// This uniform block is shared across all renderers.
layout(std140) uniform ViewState {
    vec2 canvasResolution; // The logical resolution of the canvas (width, height).
    float devicePixelRatio; // The ratio of physical pixels to logical pixels.
    float pixelsPerMs; // The current zoom level: pixels per millisecond.
    uvec2 leftEdgeTime; // The timestamp at the left edge of the viewport. x: seconds, y: nanoseconds.
    uint selectedLogIndex; // The index of the selected log, or NO_LOG_INDEX_SELECTED (0xFFFFFFFFu) if none.
    uint logFilterActive; // 1u when an active log filter excludes at least one log; 0u when unfiltered.
    vec2 visibleViewportXRangePx; // Visible horizontal viewport span in canvas logical pixels: x=left, y=right.
    vec2 _padding2;
} vs;

// Checks whether a given bit is set in an R32UI bitset texture.
// id >> 5u is equivalent to integer division by 32 to determine the uint32 word index.
// id & 31u is equivalent to modulo 32 to determine the bit offset within that word.
// Texture coordinate is computed via bitwise operations: wordIndex & 2047u for x (mod 2048), wordIndex >> 11u for y (div 2048).
bool checkBitset(highp usampler2D bitsetTexture, uint id) {
    uint wordIndex = id >> 5u;
    uint bitOffset = id & 31u;
    ivec2 coord = ivec2(int(wordIndex & 2047u), int(wordIndex >> 11u));
    uint word = texelFetch(bitsetTexture, coord, 0).r;
    return (word & (1u << bitOffset)) != 0u;
}

// Evaluates an antialiased +/-45-degree diamond crosshatch coverage mask in [0, 1].
// Both axes use perpendicular logical pixel distances and damp smoothly toward the analytic
// duty cycle near Nyquist to prevent moire aliasing at low DPI or downscaled renders.
float filteredOutCrosshatchCoverage(
    vec2 posPx,
    float pitchPx,
    float lineWidthPx,
    float halfPx,
    float phaseOffset
) {
    float safePitch = max(pitchPx, 1e-6);
    float aaHalfPx = max(halfPx, 1e-6);
    float halfLinePx = clamp(lineWidthPx * 0.5, 0.0, safePitch * 0.5);
    float u1 = (posPx.x - posPx.y) / SQRT2;
    float u2 = (posPx.x + posPx.y) / SQRT2;
    float d1 = abs(fract(u1 / safePitch - phaseOffset + 0.5) - 0.5) * safePitch;
    float d2 = abs(fract(u2 / safePitch - phaseOffset + 0.5) - 0.5) * safePitch;
    float cov1 = 1.0 - smoothstep(halfLinePx - aaHalfPx, halfLinePx + aaHalfPx, d1);
    float cov2 = 1.0 - smoothstep(halfLinePx - aaHalfPx, halfLinePx + aaHalfPx, d2);
    float crosshatch = max(cov1, cov2);
    float lineDuty = clamp(lineWidthPx / safePitch, 0.0, 1.0);
    float analyticCoverage = 2.0 * lineDuty - lineDuty * lineDuty;
    float nyquistBlend = smoothstep(0.25, 0.50, halfPx / safePitch);
    return mix(crosshatch, analyticCoverage, nyquistBlend);
}
