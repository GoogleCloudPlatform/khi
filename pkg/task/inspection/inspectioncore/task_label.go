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

package inspectioncore

import (
	"slices"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
)

const (
	// InspectionTypeLabelKeyLogSource is the label key for the log source of the inspection.
	// Expected values of this label key: "cloud_logging", "jsonl_upload", etc.
	InspectionTypeLabelKeyLogSource = "khi.google.com/log_source"

	// InspectionTypeLabelKeyEnvironment is the label key for the environment where the target product is running.
	// Expected values of this label key: "googlecloud", "onprem", "oss", etc.
	InspectionTypeLabelKeyEnvironment = "khi.google.com/environment"

	// InspectionTypeLabelKeyBasePlatform is the label key for the base platform of the cluster.
	// Expected values of this label key: "kubernetes", etc.
	InspectionTypeLabelKeyBasePlatform = "khi.google.com/base_platform"
)

var (
	// LabelKeyInspectionFeatureFlag marks whether a task is exposed as a selectable inspection feature.
	LabelKeyInspectionFeatureFlag = coretask.NewTaskLabelKey[bool](InspectionTaskPrefix + "feature")
	// LabelKeyInspectionDefaultFeatureFlag marks whether a feature task is enabled by default.
	LabelKeyInspectionDefaultFeatureFlag = coretask.NewTaskLabelKey[bool](InspectionTaskPrefix + "default-feature")
	// LabelKeyInspectionTypeLabelSelector is a task label key populated from Module.Scope to restrict a task to matching inspection types.
	LabelKeyInspectionTypeLabelSelector = coretask.NewTaskLabelKey[LabelSelector](InspectionTaskPrefix + "inspection-type-selector")
	// LabelKeyFeatureTaskTitle stores the display title of a feature task.
	LabelKeyFeatureTaskTitle = coretask.NewTaskLabelKey[string](InspectionTaskPrefix + "feature/title")
	// LabelKeyFeatureTaskDescription stores the description text of a feature task.
	LabelKeyFeatureTaskDescription = coretask.NewTaskLabelKey[string](InspectionTaskPrefix + "feature/description")
	// LabelKeyFeatureTaskOrder is a label key of an integer assigned for a feature task. Feature task with smaller order is placed at the top of the feature task list.
	LabelKeyFeatureTaskOrder = coretask.NewTaskLabelKey[int](InspectionTaskPrefix + "feature/order")
	// LabelKeyFeatureTaskLabels stores the explicit classification labels declared on a feature task.
	LabelKeyFeatureTaskLabels = coretask.NewTaskLabelKey[[]FeatureLabel](InspectionTaskPrefix + "feature/labels")
	// LabelKeyFeatureTaskNotes stores the supplementary advisory notes declared on a feature task.
	LabelKeyFeatureTaskNotes = coretask.NewTaskLabelKey[[]FeatureNote](InspectionTaskPrefix + "feature/notes")
)

var _ coretask.LabelOpt = (*FeatureTaskLabelImpl)(nil)

// LabelSelector represents a set of inspection type label conditions attached to a task via Module.Scope.
type LabelSelector map[string]string

// FeatureTaskSpec declares the metadata attached to a selectable inspection feature task.
type FeatureTaskSpec struct {
	// Title is the short display name shown for the feature.
	Title string
	// Description summarizes the data the feature provides and which resources it covers, leaving caveats to Labels and Notes.
	Description string
	// Order controls ascending sort placement in the feature list.
	Order int
	// DefaultEnabled reports whether the feature is enabled by default for matching inspection types.
	DefaultEnabled bool
	// Labels lists explicit classification labels for registered feature axes.
	Labels []FeatureLabel
	// Notes lists supplementary advisory badges rendered alongside the feature's chips.
	Notes []FeatureNote
}

// FeatureTaskLabelImpl is an implementation of task.LabelOpt.
// This annotates a task to be a feature in inspection for v6 format.
type FeatureTaskLabelImpl struct {
	spec FeatureTaskSpec
}

// FeatureTaskLabel returns a LabelOpt that marks the task as a selectable feature with the given metadata spec.
func FeatureTaskLabel(spec FeatureTaskSpec) *FeatureTaskLabelImpl {
	spec.Labels = slices.Clone(spec.Labels)
	spec.Notes = slices.Clone(spec.Notes)
	return &FeatureTaskLabelImpl{
		spec: spec,
	}
}

// Write implements task.LabelOpt.
func (ftl *FeatureTaskLabelImpl) Write(label *typedmap.TypedMap) {
	typedmap.Set(label, LabelKeyInspectionFeatureFlag, true)
	typedmap.Set(label, LabelKeyFeatureTaskTitle, ftl.spec.Title)
	typedmap.Set(label, LabelKeyFeatureTaskDescription, ftl.spec.Description)
	typedmap.Set(label, coretask.LabelKeyTaskTitle, ftl.spec.Title)
	typedmap.Set(label, coretask.LabelKeyTaskDescription, ftl.spec.Description)
	typedmap.Set(label, LabelKeyFeatureTaskOrder, ftl.spec.Order)
	typedmap.Set(label, LabelKeyInspectionDefaultFeatureFlag, ftl.spec.DefaultEnabled)
	if len(ftl.spec.Labels) > 0 {
		typedmap.Set(label, LabelKeyFeatureTaskLabels, slices.Clone(ftl.spec.Labels))
	}
	if len(ftl.spec.Notes) > 0 {
		typedmap.Set(label, LabelKeyFeatureTaskNotes, slices.Clone(ftl.spec.Notes))
	}
}
