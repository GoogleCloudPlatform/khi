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

package gcpcommon

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// MustManagedAirflowEnvironmentTimeline returns the timeline path for a Cloud Composer Environment under a GCP Project.
func MustManagedAirflowEnvironmentTimeline(ctx context.Context, projectPath *khifilev6.TimelinePath, environmentName string) *khifilev6.TimelinePath {
	if projectPath == nil || projectPath.Type.GetId() != TimelineTypeGCPProject.GetId() {
		panic("parent timeline path must be GCP Project type")
	}
	if environmentName == "" {
		environmentName = "unknown"
		slog.WarnContext(ctx, "environmentName is empty, using unknown instead")
	}

	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	return builder.TimelineAccumulator.GetPath(projectPath, khifilev6.PathSegment{
		Name: environmentName,
		Type: TimelineTypeManagedAirflowEnvironment,
	})
}

// MustGKEClusterTimeline returns the timeline path for a GKE Cluster under a GCP Project.
func MustGKEClusterTimeline(ctx context.Context, projectPath *khifilev6.TimelinePath, clusterName string) *khifilev6.TimelinePath {
	if projectPath == nil || projectPath.Type.GetId() != TimelineTypeGCPProject.GetId() {
		panic("parent timeline path must be GCP Project type")
	}
	if clusterName == "" {
		clusterName = "unknown"
		slog.WarnContext(ctx, "clusterName is empty, using unknown instead")
	}

	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	return builder.TimelineAccumulator.GetPath(projectPath, khifilev6.PathSegment{
		Name: clusterName,
		Type: TimelineTypeGKE,
	})
}

// MustGKENodePoolTimeline returns the timeline path for a GKE NodePool under a GKE Cluster.
func MustGKENodePoolTimeline(ctx context.Context, gkeClusterTimeline *khifilev6.TimelinePath, nodePoolName string) *khifilev6.TimelinePath {
	if gkeClusterTimeline == nil || gkeClusterTimeline.Type.GetId() != TimelineTypeGKE.GetId() {
		panic("parent timeline path must be GKE type")
	}
	if nodePoolName == "" {
		nodePoolName = "unknown"
		slog.WarnContext(ctx, "nodePoolName is empty, using unknown instead")
	}

	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	nodePoolsTimeline := builder.TimelineAccumulator.GetPath(gkeClusterTimeline, khifilev6.PathSegment{
		Name: "nodepools",
		Type: TimelineTypeGKENodePools,
	})
	return builder.TimelineAccumulator.GetPath(nodePoolsTimeline, khifilev6.PathSegment{
		Name: nodePoolName,
		Type: TimelineTypeGKENodePool,
	})
}

// MustGCPOperationTimeline returns the timeline path for a GCP long running operation.
// The operation timeline is nested under its associated GKE or GCP resource timeline path.
func MustGCPOperationTimeline(ctx context.Context, parentTimeline *khifilev6.TimelinePath, shortMethodName string, operationID string) *khifilev6.TimelinePath {
	if parentTimeline == nil {
		panic("parent timeline path must not be nil")
	}
	if shortMethodName == "" {
		shortMethodName = "unknown"
		slog.WarnContext(ctx, "shortMethodName is empty, using unknown instead")
	}
	if operationID == "" {
		operationID = "unknown"
		slog.WarnContext(ctx, "operationID is empty, using unknown instead")
	}

	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	return builder.TimelineAccumulator.GetPath(parentTimeline, khifilev6.PathSegment{
		Name: fmt.Sprintf("%s-%s", shortMethodName, operationID),
		Type: TimelineTypeOperation,
	})
}

// MustGCPProjectTimeline returns the timeline path for a Google Cloud Project root timeline.
func MustGCPProjectTimeline(ctx context.Context, projectID string) *khifilev6.TimelinePath {
	if projectID == "" {
		projectID = "unknown"
		slog.WarnContext(ctx, "projectID is empty, using unknown instead")
	}
	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	return builder.TimelineAccumulator.GetPath(nil, khifilev6.PathSegment{
		Name: projectID,
		Type: TimelineTypeGCPProject,
	})
}

// MustGCPLocationTimeline returns the timeline path for a Google Cloud location (global, region, or zone) under a GCP Project.
// Defaults an empty location to "unknown" and panics if projectPath is nil or not TimelineTypeGCPProject.
func MustGCPLocationTimeline(ctx context.Context, projectPath *khifilev6.TimelinePath, location string) *khifilev6.TimelinePath {
	if projectPath == nil || projectPath.Type.GetId() != TimelineTypeGCPProject.GetId() {
		panic("parent timeline path must be GCPProject type")
	}
	if location == "" {
		location = "unknown"
		slog.WarnContext(ctx, "location is empty, using unknown instead")
	}
	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	return builder.TimelineAccumulator.GetPath(projectPath, khifilev6.PathSegment{
		Name: location,
		Type: TimelineTypeGCPLocation,
	})
}

// MustGCPResourceTypeTimeline returns the timeline path for a GCP resource type layer under a GCP Project or Location.
// Defaults an empty resourceType to "unknown" and panics if parentPath is neither TimelineTypeGCPProject nor TimelineTypeGCPLocation.
func MustGCPResourceTypeTimeline(ctx context.Context, parentPath *khifilev6.TimelinePath, resourceType string) *khifilev6.TimelinePath {
	if parentPath == nil || (parentPath.Type.GetId() != TimelineTypeGCPProject.GetId() && parentPath.Type.GetId() != TimelineTypeGCPLocation.GetId()) {
		panic("parent timeline path must be GCPProject or GCPLocation type")
	}
	if resourceType == "" {
		resourceType = "unknown"
		slog.WarnContext(ctx, "resourceType is empty, using unknown instead")
	}
	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	return builder.TimelineAccumulator.GetPath(parentPath, khifilev6.PathSegment{
		Name: resourceType,
		Type: TimelineTypeGCPResourceType,
	})
}

// MustGCPResourceTimeline returns the timeline path for a GCP resource under a resource type.
// It selects a dedicated timeline type via GCPResourceTimelineType when the parent's collection name is registered,
// and falls back to TimelineTypeGCPResource otherwise.
func MustGCPResourceTimeline(ctx context.Context, resourceTypePath *khifilev6.TimelinePath, resourceName string) *khifilev6.TimelinePath {
	if resourceTypePath == nil || resourceTypePath.Type.GetId() != TimelineTypeGCPResourceType.GetId() {
		panic("parent timeline path must be GCPResourceType type")
	}
	if resourceName == "" {
		resourceName = "unknown"
		slog.WarnContext(ctx, "resourceName is empty, using unknown instead")
	}
	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	return builder.TimelineAccumulator.GetPath(resourceTypePath, khifilev6.PathSegment{
		Name: resourceName,
		Type: GCPResourceTimelineType(resourceTypePath.Name.Resolve()),
	})
}
