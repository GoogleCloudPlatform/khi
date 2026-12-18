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

package k8scontainer_impl

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/csmcp"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scontainer"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var pathMetadataUID = structured.CompileFieldPath("metadata.uid")

// logIngesterTask is the task that ingests log metadata into KHI v6 builder.
var logIngesterTask = inspectiontaskbase.DefineLogIngesterTask(
	k8scontainer.LogIngesterTaskID,
	k8scontainer.ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogIngesterFunc {
		return processContainerLog
	},
)

// logGrouperTask groups logs by associated Pod path.
var logGrouperTask = inspectiontaskbase.DefineLogGrouperTask(
	k8scontainer.LogGrouperTaskID,
	k8scontainer.ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogGrouperFunc {
		return func(ctx context.Context, l *log.Log) string {
			containerFields, err := k8scontainer.ExtractK8sContainerLog(l.NodeReader, nil)
			if err != nil {
				return "unknown"
			}
			return containerFields.GroupKey()
		}
	},
)

// logToTimelineMapperTask creates a task that modifies the KHI v6 TimelineRegistry.
var logToTimelineMapperTask = inspectiontaskbase.DefineLogToTimelineMapperTask(
	k8scontainer.LogToTimelineMapperTaskID,
	inspectiontaskbase.TimelineMapperInputs{
		LogIngester: k8scontainer.LogIngesterTaskID.Ref(),
		GroupedLogs: k8scontainer.LogGrouperTaskID.Ref(),
	},
	func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[struct{}] {
		return &containerLogTimelineMapper{
			clusterIdentity: coretask.Use(b, k8scontainer.ClusterIdentityTaskID.Ref()),
		}
	},
)

// podPhaseTimelineMapperTask maps container logs to Pod phase timelines.
var podPhaseTimelineMapperTask = inspectiontaskbase.DefineLogToTimelineMapperTask(
	k8scontainer.PodPhaseTimelineMapperTaskID,
	inspectiontaskbase.TimelineMapperInputs{
		LogIngester: k8scontainer.LogIngesterTaskID.Ref(),
		GroupedLogs: k8scontainer.LogGrouperTaskID.Ref(),
	},
	func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[*containerLogPodPhaseMapperState] {
		return &containerLogPodPhaseTimelineMapper{
			clusterIdentity:       coretask.Use(b, k8scontainer.ClusterIdentityTaskID.Ref()),
			initialStateProvider:  coretask.Use(b, k8saudit.InitialResourceStateProviderRef),
			timelineCreationTimes: coretask.Use(b, k8saudit.TimelineCreationTimeInventoryTaskID.Ref()),
		}
	},
)

// tailTask is a nop task that depends on all container log mappers.
var tailTask = coretask.DefineTailTask(
	k8scontainer.TailTaskID,
	[]coretask.Dependency{
		k8scontainer.LogToTimelineMapperTaskID.Ref(),
		k8scontainer.PodPhaseTimelineMapperTaskID.Ref(),
		csmcp.LogToTimelineMapperTaskID.Ref(),
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "Kubernetes Container Logs",
		Description:    "Application stdout and stderr output from containers, shown per Pod.",
		Order:          4000,
		DefaultEnabled: false,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainCoreKubernetes,
			gcpcommon.SourceCloudLogging,
			inspectioncore.CostHeavy.WithTooltip(`Volume grows with Pod count and is often the largest source. Filter by "Namespaces(Container logs)" and "Pod names(Container logs)" in Step 3.`),
		},
	}),
)

var (
	_ inspectiontaskbase.TimelineMapper[struct{}]                         = (*containerLogTimelineMapper)(nil)
	_ inspectiontaskbase.TimelineMapper[*containerLogPodPhaseMapperState] = (*containerLogPodPhaseTimelineMapper)(nil)
)

// containerLogTimelineMapper maps container logs to resource timelines.
type containerLogTimelineMapper struct {
	inspectiontaskbase.StatelessMapperBase
	clusterIdentity coretask.Input[k8scommon.GoogleCloudClusterIdentity]
}

type containerLogPodPhaseMapperState struct {
	LastNodeName  string
	LastLabels    map[string]string
	AuditLogFound bool
}

// containerLogPodPhaseTimelineMapper infers Pod phase, Pod and binding revisions from the node names and labels in container logs when no audit log recorded them.
type containerLogPodPhaseTimelineMapper struct {
	inspectiontaskbase.SinglePassMapperBase[*containerLogPodPhaseMapperState]
	clusterIdentity       coretask.Input[k8scommon.GoogleCloudClusterIdentity]
	initialStateProvider  coretask.Input[k8saudit.InitialResourceStateProvider]
	timelineCreationTimes coretask.Input[k8saudit.TimelineCreationTimes]
}

// ProcessLogByGroup is called for each log entry to stage mutations via TimelineChangeSet.
func (m *containerLogTimelineMapper) ProcessLogByGroup(ctx context.Context, l *log.Log, prevGroupData struct{}) (*khifilev6.TimelineChangeSet, struct{}, error) {
	return mapContainerLog(ctx, l, m.clusterIdentity.Get(ctx).ClusterName), struct{}{}, nil
}

// ProcessLogByGroup implements inspectiontaskbase.TimelineMapper.
func (m *containerLogPodPhaseTimelineMapper) ProcessLogByGroup(ctx context.Context, l *log.Log, state *containerLogPodPhaseMapperState) (*khifilev6.TimelineChangeSet, *containerLogPodPhaseMapperState, error) {
	return mapContainerLogPodPhase(ctx, l, state, m.clusterIdentity.Get(ctx).ClusterName, m.initialStateProvider.Get(ctx), m.timelineCreationTimes.Get(ctx))
}

// processContainerLog sets the log type, timestamp, severity and summary of a Kubernetes container log.
func processContainerLog(ctx context.Context, l *log.Log) (*khifilev6.LogChangeSet, error) {
	cs, err := khifilev6.NewLogChangeSet(l)
	if err != nil {
		return nil, err
	}

	cs.SetLogType(k8scontainer.LogTypeContainer)
	cs.SetTimestamp(l.Timestamp)

	if severity, err := gcpcommon.ExtractGCPSeverity(l.NodeReader); err == nil {
		cs.SetSeverity(severity)
	}

	if containerFields, err := k8scontainer.ExtractK8sContainerLog(l.NodeReader, nil); err == nil {
		summary := containerFields.Message
		if containerFields.ParsedMessage != nil {
			if sev, err := containerFields.ParsedMessage.Severity(); err == nil {
				cs.SetSeverity(sev)
			}
			if msg, err := containerFields.ParsedMessage.MainMessage(); err == nil && msg != "" {
				summary = msg
			}
		}
		if containerFields.ContainerName == k8scontainer.CiliumAgentContainerName {
			summary = enrichCiliumAgentLog(cs, l, containerFields, summary)
		}
		cs.SetSummary(summary)
	}

	return cs, nil
}

// mapContainerLog adds an event for a Kubernetes container log to the timeline of its container.
// It also adds the event to the timeline of the Pod that a cilium-agent log refers to.
// It uses fallbackClusterName when the cluster name in the log is empty or "unknown".
func mapContainerLog(ctx context.Context, l *log.Log, fallbackClusterName string) *khifilev6.TimelineChangeSet {
	containerFields, err := k8scontainer.ExtractK8sContainerLog(l.NodeReader, nil)
	if err != nil {
		return nil
	}

	clusterName := containerFields.ClusterName
	if clusterName == "" || clusterName == "unknown" {
		clusterName = fallbackClusterName
	}

	podPath := mustPodTimelinePath(ctx, clusterName, containerFields.Namespace, containerFields.PodName)
	containerPath := k8saudit.MustK8sContainerTimeline(
		ctx,
		podPath,
		containerFields.ContainerName,
	)

	cs := khifilev6.NewTimelineChangeSet(l)
	cs.AddEvent(containerPath)

	// cilium-agent logs the lifecycle of the endpoint of each Pod, so its log also appears on the timeline of the Pod it refers to.
	if containerFields.ContainerName == k8scontainer.CiliumAgentContainerName {
		ciliumFields := k8scontainer.ExtractCiliumAgentLog(l.NodeReader, containerFields.ParsedMessage)
		if ciliumFields.HasPodReference() {
			cs.AddEvent(mustPodTimelinePath(ctx, clusterName, ciliumFields.PodNamespace, ciliumFields.PodName))
		}
	}

	return cs
}

// mapContainerLogPodPhase supplements the Pod phase, Pod and binding revisions of the Pod that a container log belongs to from the node name and labels in the log.
// It skips Pods whose revisions audit logs already recorded, adds Pod and binding revisions only when initialStateProvider does not know the Pod,
// and uses fallbackClusterName when the cluster name in the log is empty or "unknown".
func mapContainerLogPodPhase(ctx context.Context, l *log.Log, state *containerLogPodPhaseMapperState, fallbackClusterName string, initialStateProvider k8saudit.InitialResourceStateProvider, timelineCreationTimes k8saudit.TimelineCreationTimes) (*khifilev6.TimelineChangeSet, *containerLogPodPhaseMapperState, error) {
	if state != nil && state.AuditLogFound {
		return nil, state, nil
	}

	nodeFields, err := k8scontainer.ExtractGCPContainerLogNodeNameLabel(l.NodeReader)
	if err != nil || nodeFields.NodeName == "" {
		return nil, state, nil
	}

	containerFields, err := k8scontainer.ExtractK8sContainerLog(l.NodeReader, nil)
	if err != nil {
		return nil, state, nil
	}

	clusterName := containerFields.ClusterName
	if clusterName == "" || clusterName == "unknown" {
		clusterName = fallbackClusterName
	}

	podPath, bindingPath := mustPodAndBindingTimelinePaths(ctx, clusterName, containerFields.Namespace, containerFields.PodName)

	nodeNameChanged := state == nil || state.LastNodeName != nodeFields.NodeName
	labelsChanged := state == nil || !maps.Equal(state.LastLabels, nodeFields.PodLabels)
	if !nodeNameChanged && !labelsChanged {
		return nil, state, nil
	}

	// Check if CAI knows about this Pod.
	initialBody, hasInitialState := initialStateProvider.InitialResourceState(&k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "pod",
		Namespace:  containerFields.Namespace,
		Name:       containerFields.PodName,
	})

	nextState := &containerLogPodPhaseMapperState{
		LastNodeName: nodeFields.NodeName,
		LastLabels:   nodeFields.PodLabels,
	}
	if !nodeNameChanged && hasInitialState {
		return nil, nextState, nil
	}

	var podPhasePath *khifilev6.TimelinePath
	if nodeNameChanged {
		uid := "unknown"
		if hasInitialState {
			if initialUID, err := initialBody.ReadString(pathMetadataUID); err == nil && initialUID != "" {
				uid = initialUID
			}
		}
		podPhasePath = mustPodPhaseTimelinePath(ctx, clusterName, nodeFields.NodeName, containerFields.Namespace, containerFields.PodName, uid)
	}

	// Check if audit log has already recorded creation times for the Pod, its binding, or its phase timeline.
	if state == nil {
		hasPodCreationTime := len(timelineCreationTimes[podPath]) > 0
		hasBindingCreationTime := len(timelineCreationTimes[bindingPath]) > 0
		hasPodPhaseCreationTime := len(timelineCreationTimes[podPhasePath]) > 0

		if hasPodCreationTime || hasBindingCreationTime || hasPodPhaseCreationTime {
			return nil, &containerLogPodPhaseMapperState{AuditLogFound: true}, nil
		}
	}

	podNode, err := makePodManifestNode(containerFields.Namespace, containerFields.PodName, nodeFields.NodeName, nodeFields.PodLabels)
	if err != nil {
		return nil, state, fmt.Errorf("failed to generate pod manifest: %w", err)
	}

	changedTime := time.Unix(0, 0)
	if state != nil {
		changedTime = l.Timestamp
	}

	cs := khifilev6.NewTimelineChangeSet(l)

	if nodeNameChanged {
		cs.AddRevision(podPhasePath, &khifilev6.StagingRevision{
			ChangedTime:  changedTime,
			ResourceBody: podNode,
			Principal:    "N/A",
			VerbType:     k8saudit.VerbUnknown,
			StateType:    k8saudit.RevisionStatePodPhaseUnknown,
		})
	}

	// Only supplement Pod and Binding revisions if CAI does not know about this Pod.
	if !hasInitialState {
		cs.AddRevision(podPath, &khifilev6.StagingRevision{
			ChangedTime:  changedTime,
			ResourceBody: podNode,
			Principal:    "N/A",
			VerbType:     k8saudit.VerbUnknown,
			StateType:    k8saudit.RevisionStateK8sResourceExistingLogNotFound,
		})

		if nodeNameChanged {
			bindingNode, err := makeBindingManifestNode(containerFields.Namespace, containerFields.PodName, nodeFields.NodeName)
			if err != nil {
				return nil, state, fmt.Errorf("failed to generate binding manifest: %w", err)
			}
			cs.AddRevision(bindingPath, &khifilev6.StagingRevision{
				ChangedTime:  changedTime,
				ResourceBody: bindingNode,
				Principal:    "N/A",
				VerbType:     k8saudit.VerbUnknown,
				StateType:    k8saudit.RevisionStateK8sResourceExistingLogNotFound,
			})
		}
	}

	return cs, nextState, nil
}

// mustPodTimelinePath resolves the timeline path for a Pod.
func mustPodTimelinePath(ctx context.Context, clusterName, namespace, podName string) *khifilev6.TimelinePath {
	return k8saudit.MustResourceTimeline(ctx, clusterName, &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "pod",
		Namespace:  namespace,
		Name:       podName,
	})
}

// mustPodAndBindingTimelinePaths resolves the timeline paths for a Pod and its binding subresource.
func mustPodAndBindingTimelinePaths(ctx context.Context, clusterName, namespace, podName string) (*khifilev6.TimelinePath, *khifilev6.TimelinePath) {
	podPath := mustPodTimelinePath(ctx, clusterName, namespace, podName)
	bindingPath := k8saudit.MustK8sSubresourceTimeline(ctx, podPath, "binding")
	return podPath, bindingPath
}

// makePodManifestNode constructs a structured YAML node for a synthesized Pod manifest.
func makePodManifestNode(namespace, podName, nodeName string, podLabels map[string]string) (structured.Node, error) {
	labels := map[string]any{}
	for k, v := range podLabels {
		labels[k] = v
	}

	podManifest := map[string]any{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata": map[string]any{
			"name":      podName,
			"namespace": namespace,
			"labels":    labels,
		},
		"spec": map[string]any{
			"nodeName": nodeName,
		},
	}
	return structured.FromGoValue(podManifest, &structured.AlphabeticalGoMapKeyOrderProvider{})
}

// makeBindingManifestNode constructs a structured YAML node for a synthesized Binding manifest.
func makeBindingManifestNode(namespace, podName, nodeName string) (structured.Node, error) {
	bindingManifest := map[string]any{
		"apiVersion": "v1",
		"kind":       "Binding",
		"metadata": map[string]any{
			"name":      podName,
			"namespace": namespace,
		},
		"target": map[string]any{
			"kind": "Node",
			"name": nodeName,
		},
	}
	return structured.FromGoValue(bindingManifest, &structured.AlphabeticalGoMapKeyOrderProvider{})
}

func mustPodPhaseTimelinePath(ctx context.Context, clusterName, nodeName, namespace, podName, uid string) *khifilev6.TimelinePath {
	cluster := k8saudit.MustK8sClusterTimeline(ctx, clusterName)
	api := k8saudit.MustK8sAPIVersionTimeline(ctx, cluster, "core/v1")
	kind := k8saudit.MustK8sKindTimeline(ctx, api, "node")
	nodePath := k8saudit.MustK8sClusterScopeResourceTimeline(ctx, kind, nodeName)

	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	return builder.TimelineAccumulator.GetPath(nodePath, khifilev6.PathSegment{
		Name: fmt.Sprintf("%s/%s[%s]", namespace, podName, uid),
		Type: k8saudit.TimelineTypePodPhase,
	})
}
