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

package k8scontrolplane_impl

import (
	"context"

	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scontrolplane"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// tailTask is the feature task of Kubernetes control plane component logs that completes after all control plane log mappers.
var tailTask = coretask.DefineTailTask(
	k8scontrolplane.TailTaskID,
	[]coretask.Dependency{
		k8scontrolplane.SchedulerLogToTimelineMapperTaskID.Ref(),
		k8scontrolplane.ControllerManagerLogToTimelineMapperTaskID.Ref(),
		k8scontrolplane.HpaControllerLogToTimelineMapperTaskID.Ref(),
		k8scontrolplane.OtherLogToTimelineMapperTaskID.Ref(),
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "Kubernetes Control Plane Logs",
		Description:    "Control plane logs from kube-apiserver, kube-scheduler, kube-controller-manager, and the HPA controller.",
		Order:          9000,
		DefaultEnabled: false,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainControlPlaneAndLifecycle,
			gcpcommon.SourceCloudLogging,
			inspectioncore.CostHeavy.WithTooltip(`Can be very large on active clusters, especially with apiserver included. Excludes apiserver by default. Filter by "Control plane component names" in Step 3.`),
		},
		Notes: []inspectioncore.FeatureNote{
			gcpcommon.NewOptInLogNote("Requires APISERVER, SCHEDULER, CONTROLLER_MANAGER, or HPA logging to be enabled on the GKE cluster."),
		},
	}),
)

// logIngesterTask serializes logs to history for timeline mappers to associate event or revisions in later tasks.
var logIngesterTask = inspectiontaskbase.DefineLogIngesterTask(
	k8scontrolplane.LogIngesterTaskID,
	k8scontrolplane.ListLogEntriesTaskID.Ref(),
	func(b *coretask.Binder) inspectiontaskbase.LogIngesterFunc {
		return processK8sControlPlaneLog
	},
)

// processK8sControlPlaneLog sets the log type, timestamp, severity and summary of a Kubernetes control plane component log.
func processK8sControlPlaneLog(ctx context.Context, l *log.Log) (*khifilev6.LogChangeSet, error) {
	cs, err := khifilev6.NewLogChangeSet(l)
	if err != nil {
		return nil, err
	}
	cs.SetLogType(k8scontrolplane.LogTypeControlPlaneComponent)
	cs.SetTimestamp(l.Timestamp)

	if severity, err := gcpcommon.ExtractGCPSeverity(l.NodeReader); err == nil && severity != nil {
		cs.SetSeverity(severity)
	}

	componentFieldSet, err := k8scontrolplane.ExtractK8sControlplaneComponent(l.NodeReader)
	if err == nil && componentFieldSet.ComponentParserType() == k8scontrolplane.ComponentParserTypeHPAController {
		if hpaFS, err := k8scontrolplane.ExtractK8sHPAControllerComponent(l.NodeReader); err == nil {
			if summary := hpaFS.Summary(); summary != "" {
				cs.SetSummary(summary)
			}
		}
	} else {
		if msg, err := k8scontrolplane.ExtractK8sControlplaneCommonMessage(l.NodeReader); err == nil && msg != "" {
			cs.SetSummary(msg)
		}
	}

	return cs, nil
}
