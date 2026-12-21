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
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	// DefaultLBAccessTimelineName is the fallback name of a Cloud Load Balancing sub-timeline when no source name is provided.
	DefaultLBAccessTimelineName = "unknown"
)

// MustLBTimeline returns the timeline path for Cloud Load Balancing logs nested under a Kubernetes resource timeline using timelineType.
// Defaults an empty timelineName to DefaultLBAccessTimelineName, and panics if resourceTimeline is nil or not TimelineTypeResource.
func MustLBTimeline(ctx context.Context, resourceTimeline *khifilev6.TimelinePath, timelineType *pb.TimelineType, timelineName string) *khifilev6.TimelinePath {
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

// MustGCPResourceTimeline returns the timeline path for a Cloud Load Balancing GCP resource under project, location, resource type, and resource name.
func MustGCPResourceTimeline(ctx context.Context, projectID, location, resourceType, resourceName string) *khifilev6.TimelinePath {
	projectPath := gcpcommon.MustGCPProjectTimeline(ctx, projectID)
	locationPath := gcpcommon.MustGCPLocationTimeline(ctx, projectPath, location)
	typePath := gcpcommon.MustGCPResourceTypeTimeline(ctx, locationPath, resourceType)
	return gcpcommon.MustGCPResourceTimeline(ctx, typePath, resourceName)
}
