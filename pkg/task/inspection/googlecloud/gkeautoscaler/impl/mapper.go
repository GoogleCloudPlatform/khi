// Copyright 2024 Google LLC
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

package gkeautoscaler_impl

import (
	"context"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/GoogleCloudPlatform/khi/pkg/common"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gkeautoscaler"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// logIngesterTask serializes the ingested log metadata into the builder.
var logIngesterTask = inspectiontaskbase.DefineLogIngesterTask(
	gkeautoscaler.LogIngesterTaskID,
	gkeautoscaler.ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogIngesterFunc {
		return processAutoscalerLog
	},
)

// logGrouperTask groups logs (no grouping needed for autoscaler logs).
var logGrouperTask = inspectiontaskbase.DefineLogGrouperTask(
	gkeautoscaler.LogGrouperTaskID,
	gkeautoscaler.ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogGrouperFunc {
		return func(ctx context.Context, l *log.Log) string {
			return "" // No grouping
		}
	},
)

// logToTimelineMapperTask maps the autoscaler logs to respective resource timelines.
var logToTimelineMapperTask = inspectiontaskbase.DefineLogToTimelineMapperTask(
	gkeautoscaler.LogToTimelineMapperTaskID,
	inspectiontaskbase.TimelineMapperInputs{
		LogIngester: gkeautoscaler.LogIngesterTaskID.Ref(),
		GroupedLogs: gkeautoscaler.LogGrouperTaskID.Ref(),
	},
	func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[struct{}] {
		return &autoscalerTimelineMapper{}
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "GKE Autoscaler Logs",
		Description:    "Cluster Autoscaler scale-up and scale-down decisions for clusters, node pools, and MIGs.",
		Order:          8000,
		DefaultEnabled: true,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainControlPlaneAndLifecycle,
			gcpcommon.SourceCloudLogging,
			inspectioncore.CostMedium.WithTooltip("Volume grows with scaling and unschedulable Pod activity. Cannot be filtered in Step 3. Use a short time range."),
		},
	}),
)

var _ inspectiontaskbase.TimelineMapper[struct{}] = (*autoscalerTimelineMapper)(nil)

// autoscalerTimelineMapper maps cluster autoscaler logs to the timelines of the affected node pools, MIGs, nodes and pods.
type autoscalerTimelineMapper struct {
	inspectiontaskbase.StatelessMapperBase
}

// ProcessLogByGroup processes a single log and registers its timeline event/revision mutations.
func (m *autoscalerTimelineMapper) ProcessLogByGroup(ctx context.Context, l *log.Log, _ struct{}) (*khifilev6.TimelineChangeSet, struct{}, error) {
	autoscalerFieldSet, err := gkeautoscaler.ExtractAutoscalerLog(l.NodeReader)
	if err != nil {
		return nil, struct{}{}, err
	}
	clusterName := autoscalerFieldSet.ClusterName

	cs := khifilev6.NewTimelineChangeSet(l)

	projectTimeline := gcpcommon.MustGCPProjectTimeline(ctx, autoscalerFieldSet.ProjectID)
	clusterTimeline := gcpcommon.MustGKEClusterTimeline(ctx, projectTimeline, clusterName)

	if autoscalerFieldSet.DecisionLog != nil {
		mapDecision(ctx, clusterName, clusterTimeline, autoscalerFieldSet.DecisionLog, cs)
	}
	if autoscalerFieldSet.NoDecisionLog != nil {
		mapNoDecision(ctx, clusterName, clusterTimeline, autoscalerFieldSet.NoDecisionLog, cs)
	}
	if autoscalerFieldSet.ResultInfoLog != nil {
		err := mapResultInfo(ctx, clusterTimeline, autoscalerFieldSet.ResultInfoLog, cs)
		if err != nil {
			return nil, struct{}{}, err
		}
	}
	return cs, struct{}{}, nil
}

// processAutoscalerLog sets the log type, timestamp, severity and summary of a cluster autoscaler log.
func processAutoscalerLog(ctx context.Context, l *log.Log) (*khifilev6.LogChangeSet, error) {
	cs, err := khifilev6.NewLogChangeSet(l)
	if err != nil {
		return nil, err
	}

	cs.SetLogType(gkeautoscaler.LogTypeAutoscaler)
	cs.SetTimestamp(l.Timestamp)

	autoscalerFieldSet, err := gkeautoscaler.ExtractAutoscalerLog(l.NodeReader)
	if err != nil {
		return nil, err
	}

	switch {
	case autoscalerFieldSet.DecisionLog != nil:
		cs.SetSeverity(inspectioncore.SeverityWarning)
		cs.SetSummary(getDecisionSummary(autoscalerFieldSet.DecisionLog))
	case autoscalerFieldSet.NoDecisionLog != nil:
		cs.SetSeverity(inspectioncore.SeverityInfo)
		cs.SetSummary(getNoDecisionSummary(autoscalerFieldSet.NoDecisionLog))
	case autoscalerFieldSet.ResultInfoLog != nil:
		cs.SetSeverity(inspectioncore.SeverityInfo)
		cs.SetSummary(getResultInfoSummary(autoscalerFieldSet.ResultInfoLog))
	}

	return cs, nil
}

func getDecisionSummary(decision *gkeautoscaler.DecisionLog) string {
	if decision.ScaleUp != nil {
		scaleUp := decision.ScaleUp
		nodepoolNames := []string{}
		requestedSum := 0
		for _, mig := range scaleUp.IncreasedMigs {
			nodepoolNames = append(nodepoolNames, mig.Mig.Nodepool)
			requestedSum += mig.RequestedNodes
		}
		return fmt.Sprintf("Scaling up nodepools by autoscaler: %s (requested: %d in total)", strings.Join(common.DedupStringArray(nodepoolNames), ","), requestedSum)
	}
	if decision.ScaleDown != nil {
		scaleDown := decision.ScaleDown
		nodepoolNames := []string{}
		for _, nodeToBeRemoved := range scaleDown.NodesToBeRemoved {
			nodepoolNames = append(nodepoolNames, nodeToBeRemoved.Node.Mig.Nodepool)
		}
		return fmt.Sprintf("Scaling down nodepools by autoscaler: %s (Removing %d nodes in total)", strings.Join(common.DedupStringArray(nodepoolNames), ","), len(scaleDown.NodesToBeRemoved))
	}
	if decision.NodePoolCreated != nil {
		nodePoolCreated := decision.NodePoolCreated
		nodepools := []string{}
		for _, nodepool := range nodePoolCreated.NodePools {
			nodepools = append(nodepools, nodepool.Name)
		}
		return fmt.Sprintf("Nodepool created by node auto provisioner: %s", strings.Join(nodepools, ","))
	}
	if decision.NodePoolDeleted != nil {
		nodepoolDeleted := decision.NodePoolDeleted
		return fmt.Sprintf("Nodepool deleted by node auto provisioner: %s", strings.Join(nodepoolDeleted.NodePoolNames, ","))
	}
	return ""
}

func getNoDecisionSummary(noDecision *gkeautoscaler.NoDecisionStatusLog) string {
	if noDecision.NoScaleUp != nil {
		return "autoscaler decided not to scale up"
	}
	if noDecision.NoScaleDown != nil {
		parameterStr := strings.Join(noDecision.NoScaleDown.Reason.Parameters, ",")
		if parameterStr != "" {
			parameterStr = fmt.Sprintf("(%s)", parameterStr)
		}
		return fmt.Sprintf("autoscaler decided not to scale down: %s%s", noDecision.NoScaleDown.Reason.MessageId, parameterStr)
	}
	return ""
}

func getResultInfoSummary(resultInfo *gkeautoscaler.ResultInfoLog) string {
	statuses := []string{}
	for _, r := range resultInfo.Results {
		status := r.EventID
		if r.ErrorMsg != nil {
			parameersStr := ""
			if len(r.ErrorMsg.Parameters) > 0 {
				parameersStr = fmt.Sprintf("(%s)", strings.Join(r.ErrorMsg.Parameters, ","))
			}
			status += fmt.Sprintf("(Error:%s%s)", r.ErrorMsg.MessageId, parameersStr)
		} else {
			status += "(Success)"
		}
		statuses = append(statuses, status)
	}
	return fmt.Sprintf("autoscaler finished events: %s", strings.Join(statuses, ","))
}

func getPodTimeline(ctx context.Context, clusterName string, namespace string, podName string) *khifilev6.TimelinePath {
	clusterTimeline := k8saudit.MustK8sClusterTimeline(ctx, clusterName)
	apiVersionTimeline := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterTimeline, "core/v1")
	kindTimeline := k8saudit.MustK8sKindTimeline(ctx, apiVersionTimeline, "pod")
	namespaceTimeline := k8saudit.MustK8sNamespaceTimeline(ctx, kindTimeline, namespace)
	return k8saudit.MustK8sNamespacedResourceTimeline(ctx, namespaceTimeline, podName)
}

func getNodeTimeline(ctx context.Context, clusterName string, nodeName string) *khifilev6.TimelinePath {
	clusterTimeline := k8saudit.MustK8sClusterTimeline(ctx, clusterName)
	apiVersionTimeline := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterTimeline, "core/v1")
	kindTimeline := k8saudit.MustK8sKindTimeline(ctx, apiVersionTimeline, "node")
	return k8saudit.MustK8sClusterScopeResourceTimeline(ctx, kindTimeline, nodeName)
}

func mapDecision(ctx context.Context, clusterName string, clusterTimeline *khifilev6.TimelinePath, decision *gkeautoscaler.DecisionLog, cs *khifilev6.TimelineChangeSet) {
	if decision.ScaleUp != nil {
		scaleUp := decision.ScaleUp
		for _, mig := range scaleUp.IncreasedMigs {
			nodepoolPath := gcpcommon.MustGKENodePoolTimeline(ctx, clusterTimeline, mig.Mig.Nodepool)
			migPath := gkeautoscaler.MustMigTimeline(ctx, nodepoolPath, mig.Mig.Name)
			cs.AddEvent(migPath)
		}
		for _, pod := range scaleUp.TriggeringPods {
			podPath := getPodTimeline(ctx, clusterName, pod.Namespace, pod.Name)
			cs.AddEvent(podPath)
		}
	}
	if decision.ScaleDown != nil {
		scaleDown := decision.ScaleDown
		for _, nodeToBeRemoved := range scaleDown.NodesToBeRemoved {
			nodePath := getNodeTimeline(ctx, clusterName, nodeToBeRemoved.Node.Name)
			cs.AddEvent(nodePath)
			nodepoolPath := gcpcommon.MustGKENodePoolTimeline(ctx, clusterTimeline, nodeToBeRemoved.Node.Mig.Nodepool)
			migPath := gkeautoscaler.MustMigTimeline(ctx, nodepoolPath, nodeToBeRemoved.Node.Mig.Name)
			cs.AddEvent(migPath)
			for _, pod := range nodeToBeRemoved.EvictedPods {
				podPath := getPodTimeline(ctx, clusterName, pod.Namespace, pod.Name)
				cs.AddEvent(podPath)
			}
		}
	}
	if decision.NodePoolCreated != nil {
		nodePoolCreated := decision.NodePoolCreated
		for _, nodepool := range nodePoolCreated.NodePools {
			nodepoolPath := gcpcommon.MustGKENodePoolTimeline(ctx, clusterTimeline, nodepool.Name)
			cs.AddEvent(nodepoolPath)
			for _, mig := range nodepool.Migs {
				migPath := gkeautoscaler.MustMigTimeline(ctx, nodepoolPath, mig.Name)
				cs.AddEvent(migPath)
			}
		}
	}
	if decision.NodePoolDeleted != nil {
		nodepoolDeleted := decision.NodePoolDeleted
		for _, nodepool := range nodepoolDeleted.NodePoolNames {
			nodepoolPath := gcpcommon.MustGKENodePoolTimeline(ctx, clusterTimeline, nodepool)
			cs.AddEvent(nodepoolPath)
		}
	}
	autoscalerPath := gkeautoscaler.MustAutoscalerTimeline(ctx, clusterTimeline)
	cs.AddEvent(autoscalerPath)
}

func mapNoDecision(ctx context.Context, clusterName string, clusterTimeline *khifilev6.TimelinePath, noDecision *gkeautoscaler.NoDecisionStatusLog, cs *khifilev6.TimelineChangeSet) {
	if noDecision.NoScaleUp != nil {
		noScaleUp := noDecision.NoScaleUp
		for _, mig := range noScaleUp.SkippedMigs {
			nodepoolPath := gcpcommon.MustGKENodePoolTimeline(ctx, clusterTimeline, mig.Mig.Nodepool)
			migPath := gkeautoscaler.MustMigTimeline(ctx, nodepoolPath, mig.Mig.Name)
			cs.AddEvent(migPath)
		}
		for _, groupItem := range noScaleUp.UnhandledPodGroups {
			podPath := getPodTimeline(ctx, clusterName, groupItem.PodGroup.SamplePod.Namespace, groupItem.PodGroup.SamplePod.Name)
			cs.AddEvent(podPath)
			for _, rejectedMig := range groupItem.RejectedMigs {
				nodepoolPath := gcpcommon.MustGKENodePoolTimeline(ctx, clusterTimeline, rejectedMig.Mig.Nodepool)
				migPath := gkeautoscaler.MustMigTimeline(ctx, nodepoolPath, rejectedMig.Mig.Name)
				cs.AddEvent(migPath)
			}
		}
	}

	if noDecision.NoScaleDown != nil {
		noScaleDown := noDecision.NoScaleDown
		migs := map[string]gkeautoscaler.MIGItem{}
		for _, node := range noScaleDown.Nodes {
			nodePath := getNodeTimeline(ctx, clusterName, node.Node.Name)
			cs.AddEvent(nodePath)
			migs[node.Node.Mig.Id()] = node.Node.Mig
		}
		for _, mig := range migs {
			nodepoolPath := gcpcommon.MustGKENodePoolTimeline(ctx, clusterTimeline, mig.Nodepool)
			migPath := gkeautoscaler.MustMigTimeline(ctx, nodepoolPath, mig.Name)
			cs.AddEvent(migPath)
		}
	}
	autoscalerPath := gkeautoscaler.MustAutoscalerTimeline(ctx, clusterTimeline)
	cs.AddEvent(autoscalerPath)
}

func mapResultInfo(ctx context.Context, clusterTimeline *khifilev6.TimelinePath, resultInfo *gkeautoscaler.ResultInfoLog, cs *khifilev6.TimelineChangeSet) error {
	revisionState := gkeautoscaler.RevisionAutoscalerNoError
	if resultInfoHasErrors(resultInfo) {
		revisionState = gkeautoscaler.RevisionAutoscalerHasErrors
	}

	serializedResultsRaw, err := yaml.Marshal(resultInfo)
	if err != nil {
		return err
	}

	bodyNode, err := structured.FromYAML(string(serializedResultsRaw))
	if err != nil {
		return err
	}

	autoscalerPath := gkeautoscaler.MustAutoscalerTimeline(ctx, clusterTimeline)
	cs.AddRevision(autoscalerPath, &khifilev6.StagingRevision{
		ChangedTime:  cs.Log.Timestamp,
		StateType:    revisionState,
		Principal:    "cluster-autoscaler",
		ResourceBody: bodyNode,
		VerbType:     inspectioncore.VerbUnknown,
	})
	return nil
}

func resultInfoHasErrors(resultInfo *gkeautoscaler.ResultInfoLog) bool {
	if resultInfo == nil {
		return false
	}
	for _, r := range resultInfo.Results {
		if r.ErrorMsg != nil {
			return true
		}
	}
	return false
}
