#version 300 es
precision highp float;
precision highp int;

#define MAX_REVISION_INDEX_DIGITS 5
#define MIN_LEFT_REVISION_LOCATION 300.0

#include "shared.glsl"
#include "revision.shared.glsl"

// Input attributes from the vertex buffer.
layout(location = 0) in uvec4 time; // x: start time(s), y: start time(ns), z: end time(s), w: end time(ns)
layout(location = 1) in uvec4 intStaticMeta; // x: revisionState, y: 0, z: logIndex, w: logId. Static metadata.

uniform highp usampler2D u_filterBitset;
uniform highp usampler2D u_highlightBitset;

// Outputs to the fragment shader.
out vec2 uv;                // UV coordinates for the quad (0.0 to 1.0).
out vec2 revisionScreenSize; // The dimensions of the revision box in pixels.
flat out RevisionModel revisionModel; // The revision data model passed to fragment shader.
flat out vec2 revisionClippedStripeOffsetsPx; // Clipped left-edge offsets modulo stripe pitches: x=border, y=body.
flat out vec2 revisionVisibleRangePx; // Visible horizontal span clamped to viewport logical pixels: x=left, y=right.

// Generates the position of the vertex based on gl_VertexID.
vec4 genQuadPosition(){
  float x = float(gl_VertexID & 1);
  float y = float((gl_VertexID >> 1) & 1);

  return vec4(x * 2.0 - 1.0, y * 2.0 - 1.0, 0.0, 1.0);
}

// Maps selection state (0=None, 1=Hover, 2=Selected) to depth priority.
// Keep hovered revisions above selected ones so a selected item does not block picking overlapping neighbors.
const uint SELECTION_STATE_TO_DEPTH_PRIORITY[3] = uint[](0u, 2u, 1u);

void main(){
  vec4 pos = genQuadPosition();
  
  // Compute dynamic selection and filter states
  uint logIndex = intStaticMeta.z;
  uint logId = intStaticMeta.w;

  bool isSelected = (vs.selectedLogIndex != NO_LOG_INDEX_SELECTED && logIndex == vs.selectedLogIndex);
  bool isHovered = (!isSelected && checkBitset(u_highlightBitset, logIndex));
  uint selectionStatus = isSelected ? 2u : (isHovered ? 1u : 0u);
  uint filterStatus = checkBitset(u_filterBitset, logId) ? 1u : 0u;

  // Populate the RevisionModel to pass data to the fragment shader.
  revisionModel.baseColor = rs.baseColors[intStaticMeta.x];
  revisionModel.iconUVSize = rs.iconUVSize[intStaticMeta.x];
  revisionModel.alphaTransparency = rs.revisionStyles[intStaticMeta.x].x;
  revisionModel.borderStripePatten = rs.revisionStyles[intStaticMeta.x].y;
  revisionModel.bodyStripePattern = rs.revisionStyles[intStaticMeta.x].z;
  revisionModel.revisionIndex = uint(gl_InstanceID);
  revisionModel.revisionState = intStaticMeta.x;
  revisionModel.logIndex = intStaticMeta.z;
  revisionModel.selectionStatus = selectionStatus;
  revisionModel.filterStatus = filterStatus;

  uv = pos.xy * 0.5 + 0.5;

  // Calculate the Y scale regarding the padding of the timeline.
  // Shrink height slightly if not selected/hovered to create visual separation.
  float targetHeight = rls.timelineHeight - 2.0 * rls.verticalPadding * mix(1.0,0.0, step(0.5, float(revisionModel.selectionStatus)));
  float scaleY = targetHeight / rls.timelineHeight;
  pos.y *= scaleY;

  // Calculate the X position and width regarding the left edge time and the duration.
  // 1. Calculate relative time difference from the viewport left edge.
  // Caps the time.xy with the time calculated from the screen space value not to subtract very small value and cause float precision issue on uv.
  // We can ignore the edge case that minTime could be negative because vs.leftEdgeTime should be enough larger than 0.(It's unix time)
  uvec2 minTime = uvec2(vs.leftEdgeTime.x -  uint(max(1.0,MIN_LEFT_REVISION_LOCATION / float(vs.pixelsPerMs) / 1000.0)), 0);
  uvec2 cappedTime = max(time.xy, minTime);
  ivec2 leftEdgeRelativeTime = ivec2(cappedTime.xy - vs.leftEdgeTime);
  ivec2 durationTime = ivec2(time.zw - cappedTime.xy);
  
  // 2. Convert time to screen coordinates (pixels).
  float leftEdgeXScreen = (float(leftEdgeRelativeTime.x)* 1e+3 + float(leftEdgeRelativeTime.y) * 1e-6) * vs.pixelsPerMs;
  float durationXScreen = (float(durationTime.x)* 1e+3 + float(durationTime.y) * 1e-6) * vs.pixelsPerMs;
  
  // 3. Convert screen coordinates to Normalized Device Coordinates (NDC).
  float leftEdgeClip = leftEdgeXScreen / vs.canvasResolution.x * 2.0 - 1.0;
  float durationClip = durationXScreen / vs.canvasResolution.x * 2.0;
  
  // 4. Transform the vertex position.
  pos.x = leftEdgeClip + durationClip * (pos.x * 0.5 + 0.5);
  
  // 5. Pass screen size and clipped pixel offset to fragment shader.
  revisionScreenSize = vec2(durationXScreen, targetHeight);
  ivec2 clippedDiffTime = ivec2(cappedTime.xy - time.xy);
  float rawOffset = (float(clippedDiffTime.x) * 1e+3 + float(clippedDiffTime.y) * 1e-6) * vs.pixelsPerMs;
  revisionClippedStripeOffsetsPx = vec2(mod(rawOffset, rls.borderStripePitch), mod(rawOffset, rls.bodyStripePitch));
  float visibleLeftPx = max(leftEdgeXScreen, vs.visibleViewportXRangePx.x);
  float visibleRightPx = min(leftEdgeXScreen + durationXScreen, vs.visibleViewportXRangePx.y);
  revisionVisibleRangePx = vec2(visibleLeftPx, max(visibleRightPx, visibleLeftPx));
  
  // Layer active, hovered, and selected revisions ahead of neighbors while staying behind events (Z <= -0.5).
  float filterPriority = -0.1 * float(revisionModel.filterStatus);
  float selectionPriority = -0.01 * float(SELECTION_STATE_TO_DEPTH_PRIORITY[revisionModel.selectionStatus]);
  pos.z = filterPriority + selectionPriority;
  gl_Position = pos;
}
