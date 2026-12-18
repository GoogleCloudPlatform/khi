// Copyright 2025 Google LLC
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

package composerairflow_impl

import (
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/composerairflow"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// composerLogsTailTask waits for all Airflow log mappers so that selecting the Managed Airflow feature runs them.
var composerLogsTailTask = coretask.DefineTailTask(
	composerairflow.ComposerLogsTailTaskID,
	[]coretask.Dependency{
		composerairflow.AirflowWorkerLogToTimelineMapperTaskID.Ref(),
		composerairflow.AirflowSchedulerLogToTimelineMapperTaskID.Ref(),
		composerairflow.AirflowDagProcessorManagerLogToTimelineMapperTaskID.Ref(),
		composerairflow.AirflowOtherLogToTimelineMapperTaskID.Ref(),
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "Managed Airflow Logs",
		Description:    "Worker, scheduler, and DAG processor logs for Managed Airflow environments, DAGs, and components.",
		Order:          2500,
		DefaultEnabled: true,
		Labels: []inspectioncore.FeatureLabel{
			gcpcommon.DomainManagedAirflow,
			gcpcommon.SourceCloudLogging,
			inspectioncore.CostMedium.WithTooltip(`Volume grows with DAG count and active worker tasks. Filter by "Managed Airflow Components" in Step 3.`),
		},
	}),
)
