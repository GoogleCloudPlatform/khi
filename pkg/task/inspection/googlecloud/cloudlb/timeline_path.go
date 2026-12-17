// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package cloudlb

import (
	"context"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	// DefaultLBAccessTimelineName is the fallback name of a Cloud Load Balancing access log sub-timeline when no source name is provided.
	DefaultLBAccessTimelineName = "unknown"
)

// MustLBAccessTimeline returns the timeline path for Cloud Load Balancing access logs nested under a Kubernetes resource timeline.
// Defaults an empty timelineName to DefaultLBAccessTimelineName, and panics if resourceTimeline is nil or not TimelineTypeResource.
func MustLBAccessTimeline(ctx context.Context, resourceTimeline *khifilev6.TimelinePath, timelineName string) *khifilev6.TimelinePath {
	return mustLBSubTimeline(ctx, resourceTimeline, timelineName, TimelineTypeLBAccess)
}

// MustLBFlowTimeline returns the timeline path for Cloud Load Balancing L4 flow logs nested under a Kubernetes resource timeline.
// Defaults an empty timelineName to DefaultLBAccessTimelineName, and panics if resourceTimeline is nil or not TimelineTypeResource.
func MustLBFlowTimeline(ctx context.Context, resourceTimeline *khifilev6.TimelinePath, timelineName string) *khifilev6.TimelinePath {
	return mustLBSubTimeline(ctx, resourceTimeline, timelineName, TimelineTypeLBFlow)
}

// MustLBAccessZoneTimeline returns the zone-scoped Cloud Load Balancing access log timeline path nested under a Service resource timeline.
// Uses "lb-access:<zone>" when zone is non-empty, or DefaultLBAccessTimelineName when zone is empty.
func MustLBAccessZoneTimeline(ctx context.Context, serviceTimeline *khifilev6.TimelinePath, zone string) *khifilev6.TimelinePath {
	timelineName := DefaultLBAccessTimelineName
	if zone != "" {
		timelineName = "lb-access:" + zone
	}
	return MustLBAccessTimeline(ctx, serviceTimeline, timelineName)
}

func mustLBSubTimeline(ctx context.Context, resourceTimeline *khifilev6.TimelinePath, timelineName string, timelineType *pb.TimelineType) *khifilev6.TimelinePath {
	if resourceTimeline == nil || resourceTimeline.Type.GetId() != inspectioncore.TimelineTypeResource.GetId() {
		panic("parent timeline path must be Resource type")
	}
	if timelineName == "" {
		timelineName = DefaultLBAccessTimelineName
	}

	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	return builder.TimelineAccumulator.GetPath(resourceTimeline, khifilev6.PathSegment{
		Name: timelineName,
		Type: timelineType,
	})
}
