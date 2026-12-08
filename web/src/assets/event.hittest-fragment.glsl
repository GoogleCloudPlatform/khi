#version 300 es
precision highp float;
precision highp int;

#include "shared.glsl"
#include "event.shared.glsl"

// Helper output for hit testing (picking).
// Stores internal IDs to identify which object is under the mouse cursor.
layout(location = 0) out uvec2 hittestID; // x: event index, y: object type (event = 2)

in vec2 localPx;
in vec2 uvAfterRotation;
in float eventScreenSize;

flat in EventModel eventModel;

void main(){
  // Discard filtered-out events and padded quad apron pixels outside the diamond boundary.
  if(eventModel.filterStatus == 0u || diamondSignedDistancePx(localPx, eventScreenSize) > 0.0){
    discard;
  }
  hittestID = uvec2(eventModel.eventIndex, 2);
}
