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

package cloudlb_impl

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/progress"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var (
	pathComputeCreationTimestamp = structured.CompileFieldPath("asset.resource.data.creationTimestamp")
	pathComputeSelfLink          = structured.CompileFieldPath("asset.resource.data.selfLink")

	tagCAILBCoreGraph           = coretask.NewTag[*caiResolvedLBGraph]("googlecloud-cloudlb-cai-core-graph")
	caiLBCoreGraphProjectionID  = taskid.NewDefaultImplementationID[*caiResolvedLBGraph](cloudlb.TaskIDPrefix + "discovery/cai-core-graph-projection")
	caiLBCoreGraphInventoryID   = taskid.NewDefaultImplementationID[*caiResolvedLBGraph](cloudlb.TaskIDPrefix + "discovery/cai-core-graph-inventory")
	caiLBInitialManifestsTaskID = taskid.NewDefaultImplementationID[map[string]structured.Node](cloudlb.TaskIDPrefix + "audit/cai-initial-manifests")

	// caiLBCoreGraphProjectionTask exposes the shared resolved CAI LB graph through a tag so audit snapshot tasks do not claim exclusive ownership of caiLBGraphTask.
	caiLBCoreGraphProjectionTask = defineCAIProjectionTask(
		caiLBCoreGraphProjectionID,
		tagCAILBCoreGraph,
		func(g *caiResolvedLBGraph) *caiResolvedLBGraph { return g },
	)

	// caiLBCoreGraphInventoryTask aggregates the tagged CAI LB graph projection for audit-side consumers.
	caiLBCoreGraphInventoryTask = inspectiontaskbase.DefineInventoryTask(
		caiLBCoreGraphInventoryID,
		tagCAILBCoreGraph,
		func(graphs []*caiResolvedLBGraph) (*caiResolvedLBGraph, error) {
			for _, g := range graphs {
				if g != nil {
					return g, nil
				}
			}
			return newCAIResolvedLBGraph(), nil
		},
	)

	// caiLBSnapshotRawLogsTask converts resolved Cloud Load Balancing CAI snapshots into sorted raw log entries.
	caiLBSnapshotRawLogsTask = inspectiontaskbase.DefineInspectionTask(
		cloudlb.CAILBSnapshotRawLogsTaskID,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[[]*log.Log] {
			graphInput := coretask.Use(b, caiLBCoreGraphInventoryID.Ref())
			extendedInput := coretask.Use(b, caiExtendedLBGraphTaskID.Ref())
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) ([]*log.Log, error) {
				if taskMode != inspectioncore.TaskModeRun {
					return []*log.Log{}, nil
				}
				return snapshotsToRawLogs(ctx, graphInput.Get(ctx).snapshots, extendedInput.Get(ctx).snapshots)
			}
		},
	)

	// caiLBSnapshotIngesterTask populates metadata for Cloud Load Balancing CAI snapshot log entries.
	caiLBSnapshotIngesterTask = inspectiontaskbase.DefineLogIngesterTask(
		cloudlb.CAILBSnapshotIngesterTaskID,
		cloudlb.CAILBSnapshotRawLogsTaskID.Ref(),
		func(_ *coretask.Binder) inspectiontaskbase.LogIngesterFunc {
			return ingestCAILBSnapshotLog
		},
	)

	// caiLBSnapshotGrouperTask groups Cloud Load Balancing CAI snapshot logs by canonical scope/resourceType/name.
	caiLBSnapshotGrouperTask = inspectiontaskbase.DefineLogGrouperTask(
		cloudlb.CAILBSnapshotGrouperTaskID,
		cloudlb.CAILBSnapshotRawLogsTaskID.Ref(),
		func(_ *coretask.Binder) inspectiontaskbase.LogGrouperFunc {
			return func(_ context.Context, l *log.Log) string {
				if key := extractCAIComputeRef(l.NodeReader).canonicalKey(); key != "" {
					return key
				}
				return "unknown"
			}
		},
	)

	// caiLBSnapshotMapperTask stages initial CAI snapshot revisions onto Cloud Load Balancing GCP resource timelines.
	caiLBSnapshotMapperTask = inspectiontaskbase.DefineLogToTimelineMapperTask(
		cloudlb.CAILBSnapshotMapperTaskID,
		inspectiontaskbase.TimelineMapperInputs{
			LogIngester: cloudlb.CAILBSnapshotIngesterTaskID.Ref(),
			GroupedLogs: cloudlb.CAILBSnapshotGrouperTaskID.Ref(),
		},
		func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[struct{}] {
			return &caiLBSnapshotTimelineMapper{
				clusterIdentity: coretask.Use(b, cloudlb.ClusterIdentityTaskID.Ref()),
				startTime:       coretask.Use(b, gcpcommon.InputStartTimeTaskID.Ref()),
			}
		},
	)

	// caiLBInitialManifestsTask indexes active CAI snapshot bodies by canonical key so the audit mapper avoids duplicate LogNotFound revisions and keeps baseline manifests.
	caiLBInitialManifestsTask = inspectiontaskbase.DefineInspectionTask(
		caiLBInitialManifestsTaskID,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[map[string]structured.Node] {
			rawLogsInput := coretask.Use(b, cloudlb.CAILBSnapshotRawLogsTaskID.Ref())
			startTimeInput := coretask.Use(b, gcpcommon.InputStartTimeTaskID.Ref())
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (map[string]structured.Node, error) {
				if taskMode != inspectioncore.TaskModeRun {
					return map[string]structured.Node{}, nil
				}
				states := gcpcommon.ExtractCAIActiveAssetStates(
					ctx,
					rawLogsInput.Get(ctx),
					startTimeInput.Get(ctx),
					func(reader *structured.NodeReader) (string, bool) {
						key := extractCAIComputeRef(reader).canonicalKey()
						return key, key != ""
					},
					func(key string) string { return key },
					func(reader *structured.NodeReader) structured.Node {
						return gcpcommon.ExtractCAIResourceBody(reader)
					},
				)
				result := make(map[string]structured.Node, len(states))
				for _, st := range states {
					result[st.Identity] = st.ResourceBody
				}
				return result, nil
			}
		},
	)

	// auditTailTask is the feature entry point that pulls in both Cloud Load Balancing audit log mapping and initial CAI snapshot staging.
	auditTailTask = coretask.DefineTailTask(
		cloudlb.AuditTailTaskID,
		[]coretask.Dependency{
			cloudlb.AuditLogToTimelineMapperTaskID.Ref(),
			cloudlb.CAILBSnapshotMapperTaskID.Ref(),
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:          "Cloud LB Resource Audit Logs",
			Description:    "Compute Engine activity audit logs and initial Cloud Asset Inventory snapshots for Cloud Load Balancing resources.",
			Order:          3700,
			DefaultEnabled: false,
			Labels: []inspectioncore.FeatureLabel{
				inspectioncore.DomainNetworking,
				gcpcommon.SourceCloudLogging,
				inspectioncore.CostMedium.WithTooltip("Fetch time grows with the number of load balancer resources in the project. Cannot be filtered in Step 3. Use a short time range."),
			},
			Notes: []inspectioncore.FeatureNote{
				noteAlsoUsesCAI,
			},
		}),
	)
)

var _ inspectiontaskbase.TimelineMapper[struct{}] = (*caiLBSnapshotTimelineMapper)(nil)

type caiLBSnapshotTimelineMapper struct {
	inspectiontaskbase.StatelessMapperBase
	clusterIdentity coretask.Input[k8scommon.GoogleCloudClusterIdentity]
	startTime       coretask.Input[time.Time]
}

// ProcessLogByGroup implements inspectiontaskbase.TimelineMapper.
func (m *caiLBSnapshotTimelineMapper) ProcessLogByGroup(ctx context.Context, l *log.Log, _ struct{}) (*khifilev6.TimelineChangeSet, struct{}, error) {
	return mapCAILBSnapshotLog(ctx, l, m.clusterIdentity.Get(ctx).ProjectID, m.startTime.Get(ctx)), struct{}{}, nil
}

func snapshotsToRawLogs(ctx context.Context, snapshotMaps ...map[string]*gcpcommon.CAIAssetSnapshot) ([]*log.Log, error) {
	merged := make(map[string]*gcpcommon.CAIAssetSnapshot)
	for _, sm := range snapshotMaps {
		for k, snap := range sm {
			if k != "" && snap != nil {
				merged[k] = snap
			}
		}
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	idGen := khictx.MustGetValue(ctx, inspectioncore.IDGenerator)
	logs := make([]*log.Log, len(keys))
	err := progress.ForEach(ctx, keys, func(i int, key string) error {
		l, err := gcpcommon.SnapshotToCAIRawLog(idGen, merged[key], nil)
		if err != nil {
			return err
		}
		logs[i] = l
		return nil
	}, progress.WithUnit("snapshots"))
	if err != nil {
		return nil, err
	}
	return logs, nil
}

func extractCAIComputeRef(reader *structured.NodeReader) computeResourceRef {
	ref := parseComputeResourceRef(gcpcommon.ExtractCAIAssetName(reader))
	if ref.canonicalKey() != "" {
		return ref
	}
	return parseComputeResourceRef(reader.ReadStringOrDefault(pathComputeSelfLink, ""))
}

func ingestCAILBSnapshotLog(_ context.Context, l *log.Log) (*khifilev6.LogChangeSet, error) {
	cs, err := khifilev6.NewLogChangeSet(l)
	if err != nil {
		return nil, err
	}
	cs.SetTimestamp(l.Timestamp)
	cs.SetLogType(gcpcommon.LogTypeCAIResourceSnapshot)
	cs.SetSeverity(inspectioncore.SeverityInfo)
	ref := extractCAIComputeRef(l.NodeReader)
	if ref.canonicalKey() != "" {
		cs.SetSummary(fmt.Sprintf("CAI resource snapshot: %s/%s/%s", ref.resourceType, ref.scope, ref.name))
	} else {
		cs.SetSummary("CAI resource snapshot: unknown")
	}
	return cs, nil
}

func mapCAILBSnapshotLog(ctx context.Context, l *log.Log, projectID string, queryStartTime time.Time) *khifilev6.TimelineChangeSet {
	windowStart, windowEnd, isDeleted := gcpcommon.ExtractCAITimeWindow(l.NodeReader)
	if isDeleted || !gcpcommon.IsCAIAssetActiveAt(windowStart, windowEnd, queryStartTime) {
		return nil
	}
	ref := extractCAIComputeRef(l.NodeReader)
	if ref.canonicalKey() == "" {
		return nil
	}
	observedTime := windowStart
	if observedTime.IsZero() {
		observedTime = queryStartTime
	}
	cs := khifilev6.NewTimelineChangeSet(l)
	gcpcommon.StageCAIInitialSnapshotRevisions(cs, gcpcommon.CAIInitialSnapshotRevisionSpec{
		TargetTimeline:    cloudlb.MustGCPResourceTimeline(ctx, projectID, ref.scope, ref.resourceType, ref.name),
		CreationTime:      l.NodeReader.ReadTimestampOrDefault(pathComputeCreationTimestamp, time.Time{}),
		ObservedTime:      observedTime,
		ResourceBody:      gcpcommon.ExtractCAIResourceBody(l.NodeReader),
		CreationStateType: gcpcommon.RevisionStateGCPResourceExistingLogNotFound,
		SnapshotStateType: gcpcommon.RevisionStateGCPResourceExistingFromCAI,
	})
	return cs
}
