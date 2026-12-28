#version 300 es
precision highp float;
precision highp int;

#include "shared.glsl"
#include "event.shared.glsl"

// Input attributes from the vertex buffer.
// instanced rendering is used, so these attributes are per-instance (per-event).
layout(location = 0) in uvec2 time; // x: start time(s), y: start time(ns). High precision timestamp.
layout(location = 1) in uvec4 intStaticMeta; // x: logType, y: logSeverity, z: logIndex, w: logId. Static metadata.

uniform highp usampler2D u_filterBitset;
uniform highp usampler2D u_highlightBitset;

// Outputs to the fragment shader.
out vec2 localPx;           // Offset from the diamond center in logical pixels.
out vec2 uvAfterRotation;   // Normalized coordinates aligned with the unrotated screen axes (0.0 to 1.0 across eventScreenSize).
out float eventScreenSize;  // The size of the event in screen pixels.
flat out EventModel eventModel; // The event data model passed to fragment shader.

// Generates the position of the vertex based on gl_VertexID.
// This creates a standard quad (-1 to 1) without requiring a vertex buffer for position.
vec4 genQuadPosition(){
  float x = float(gl_VertexID & 1);
  float y = float((gl_VertexID >> 1) & 1);

  return vec4(x * 2.0 - 1.0, y * 2.0 - 1.0, 0.0, 1.0);
}

// Generates a 2D affine transformation matrix for translation and scaling.
mat3 genTranslationScaleMatrixAffineSpace2D(vec2 translation,vec2 scale){
  return mat3(
    scale.x, 0.0, 0.0,
    0.0, scale.y, 0.0,
    translation.x, translation.y, 1.0
  );
}

// Maps selection state (0=None, 1=Hover, 2=Selected) to depth priority.
// Keep hovered items above selected ones so a selected event does not occlude picking crowded neighbors behind it.
const uint SELECTION_STATE_TO_DEPTH_PRIORITY[3] = uint[](0u, 2u, 1u);

void main(){
  // 1. Generate an unrotated local quad; fragment shaders evaluate the exact diamond SDF.
  vec4 pos = genQuadPosition();

  // 2. Compute dynamic selection and filter states.
  uint logIndex = intStaticMeta.z;
  uint logId = intStaticMeta.w;

  bool isSelected = (vs.selectedLogIndex != NO_LOG_INDEX_SELECTED && logIndex == vs.selectedLogIndex);
  bool isHovered = (!isSelected && checkBitset(u_highlightBitset, logIndex));
  uint selectionStatus = isSelected ? 2u : (isHovered ? 1u : 0u);
  uint filterStatus = checkBitset(u_filterBitset, logId) ? 1u : 0u;

  // 4. Populate the EventModel to pass data to the fragment shader
  eventModel.eventIndex = uint(gl_InstanceID);
  eventModel.logTypeColor = es.logTypeColors[intStaticMeta.x];
  eventModel.logSeverityColor = es.logSeverityColors[intStaticMeta.y];
  eventModel.selectionStatus = selectionStatus;
  eventModel.filterStatus = filterStatus;

  // 4. Calculate the screen size and pad the quad so outer SDF antialiasing does not clip at polygon edges.
  float logFilterActive = step(0.5, float(vs.logFilterActive));
  float filterActive = float(eventModel.filterStatus);
  float isHighlighted = step(0.5, float(eventModel.selectionStatus));
  float aaPadPx = 1.5 / max(vs.devicePixelRatio, 1.0);
  float maxSafeSize = max(els.timelineHeight - 2.0 * aaPadPx, 4.0);

  // Preserve historical sizing when unfiltered; under an active log filter, promote matched events
  // near the full safe row height and gently step back filtered-out events for figure-ground clarity.
  float unfilteredSize =
    els.timelineHeight - 2.0 * els.verticalPadding * mix(1.0, 0.7, isHighlighted);
  float matchedFilteredSize =
    els.timelineHeight - 2.0 * els.verticalPadding * mix(0.38, 0.22, isHighlighted);
  float excludedFilteredSize = max(
    8.0,
    els.timelineHeight - 2.0 * els.verticalPadding * 1.25
  );
  float filteredSize = mix(excludedFilteredSize, matchedFilteredSize, filterActive);
  eventScreenSize = min(maxSafeSize, mix(unfilteredSize, filteredSize, logFilterActive));
  float paddedSize = eventScreenSize + 2.0 * aaPadPx;
  localPx = pos.xy * (paddedSize * 0.5);
  uvAfterRotation = localPx / max(eventScreenSize, 1e-6) + 0.5;
  vec2 scale = vec2(paddedSize) / vec2(vs.canvasResolution.x, els.timelineHeight);

  // 6. Calculate the position of the event on the timeline
  ivec2 leftEdgeRelativeTime = ivec2(time.xy - vs.leftEdgeTime);
  // Convert time difference to screen pixels.
  float leftEdgeXScreen = (float(leftEdgeRelativeTime.x) * 1e+3 + float(leftEdgeRelativeTime.y) * 1e-6) * vs.pixelsPerMs;
  // Convert screen pixels to Normalized Device Coordinates (NDC).
  vec2 translation = vec2(leftEdgeXScreen / vs.canvasResolution.x * 2.0 - 1.0,0.0);

  // 7. Apply translation and scaling to the rotated quad
  vec3 moved = genTranslationScaleMatrixAffineSpace2D(translation,scale) * vec3(pos.xy,1.0);

  // 8. Calculate final Depth (Z-coordinate) for correct layering
  // Importance criteria 1: active > filtered out
  // Importance criteria 2: Hover > Selected > None (prevents a selected event from blocking neighbors behind it).
  // Importance criteria 3: severity (higher severity -> closer to camera)
  // baseOffset ensures these events are rendered in front of revisions (Z in [-0.12, 0.0]).
  float baseOffset = -0.5;
  float filterPriority = - 0.1 * float(eventModel.filterStatus);
  float selectionPriority = - 0.01 * float(SELECTION_STATE_TO_DEPTH_PRIORITY[eventModel.selectionStatus]);
  float importancePriority = - 0.001 / float(MAX_LOG_SEVERITY_COUNT) * float(intStaticMeta.y);
  pos.z = filterPriority + selectionPriority + importancePriority + baseOffset;

  gl_Position = vec4(moved.xy,pos.z,1.0);
}
