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

package inspectiontaskbase

import (
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var (
	// TagMetricIngester is the tag provided by tasks that ingest metric time series into KHI v6 format.
	TagMetricIngester = coretask.NewTag[struct{}]("khi.google.com/task/inspection/metric-ingester")

	// TagMetricBinder is the tag provided by tasks that bind metric templates to timelines in KHI v6 format.
	TagMetricBinder = coretask.NewTag[struct{}]("khi.google.com/task/inspection/metric-binder")
)

// DefineMetricFeatureTask creates a selectable feature tail task that pulls metric binder and ingester tasks into the active graph.
func DefineMetricFeatureTask(
	id taskid.TaskImplementationID[struct{}],
	deps []coretask.Dependency,
	spec inspectioncore.FeatureTaskSpec,
	labelOpts ...coretask.LabelOpt,
) coretask.Task[struct{}] {
	allLabels := append([]coretask.LabelOpt{
		inspectioncore.FeatureTaskLabel(spec),
	}, labelOpts...)
	return coretask.DefineTailTask(id, deps, allLabels...)
}
