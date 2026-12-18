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

package inspectioncore

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
)

// TestFeatureTaskLabels verifies that FeatureTaskLabel writes all metadata, label, and note fields onto the task label set.
func TestFeatureTaskLabels(t *testing.T) {
	type expectations struct {
		FeatureFlag        bool
		Title              string
		Description        string
		TaskTitle          string
		TaskDescription    string
		Order              int
		DefaultFeatureFlag bool
		HasLabels          bool
		Labels             []FeatureLabel
		HasNotes           bool
		Notes              []FeatureNote
	}

	testCases := []struct {
		name string
		spec FeatureTaskSpec
		want expectations
	}{
		// Writes all core metadata keys and leaves optional label and note slices unset when omitted.
		{
			name: "FeatureTaskLabel sets all labels",
			spec: FeatureTaskSpec{
				Title:          "title",
				Description:    "description",
				Order:          100,
				DefaultEnabled: true,
			},
			want: expectations{
				FeatureFlag:        true,
				Title:              "title",
				Description:        "description",
				TaskTitle:          "title",
				TaskDescription:    "description",
				Order:              100,
				DefaultFeatureFlag: true,
			},
		},
		// Preserves DefaultEnabled=false for a non-default feature.
		{
			name: "FeatureTaskLabel with non-default feature",
			spec: FeatureTaskSpec{
				Title:          "non-default title",
				Description:    "non-default description",
				Order:          50,
				DefaultEnabled: false,
			},
			want: expectations{
				FeatureFlag:        true,
				Title:              "non-default title",
				Description:        "non-default description",
				TaskTitle:          "non-default title",
				TaskDescription:    "non-default description",
				Order:              50,
				DefaultFeatureFlag: false,
			},
		},
		// Writes explicit Labels and Notes when populated in FeatureTaskSpec.
		{
			name: "FeatureTaskLabel writes labels and notes",
			spec: FeatureTaskSpec{
				Title:          "annotated title",
				Description:    "annotated description",
				Order:          200,
				DefaultEnabled: false,
				Labels: []FeatureLabel{
					{
						AxisKey:      "cost",
						Value:        "Medium",
						DisplayLabel: "Med",
						Tooltip:      "Moderate volume.",
					},
				},
				Notes: []FeatureNote{
					{
						Icon:    "tune",
						Label:   "Opt-in log",
						Tooltip: "Must be enabled on the cluster.",
					},
				},
			},
			want: expectations{
				FeatureFlag:        true,
				Title:              "annotated title",
				Description:        "annotated description",
				TaskTitle:          "annotated title",
				TaskDescription:    "annotated description",
				Order:              200,
				DefaultFeatureFlag: false,
				HasLabels:          true,
				Labels: []FeatureLabel{
					{
						AxisKey:      "cost",
						Value:        "Medium",
						DisplayLabel: "Med",
						Tooltip:      "Moderate volume.",
					},
				},
				HasNotes: true,
				Notes: []FeatureNote{
					{
						Icon:    "tune",
						Label:   "Opt-in log",
						Tooltip: "Must be enabled on the cluster.",
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			labelOpt := FeatureTaskLabel(tc.spec)
			label := coretask.NewLabelSet(labelOpt)

			gotLabels, hasLabels := typedmap.Get(label, LabelKeyFeatureTaskLabels)
			gotNotes, hasNotes := typedmap.Get(label, LabelKeyFeatureTaskNotes)
			got := expectations{
				FeatureFlag:        typedmap.GetOrDefault(label, LabelKeyInspectionFeatureFlag, false),
				Title:              typedmap.GetOrDefault(label, LabelKeyFeatureTaskTitle, ""),
				Description:        typedmap.GetOrDefault(label, LabelKeyFeatureTaskDescription, ""),
				TaskTitle:          typedmap.GetOrDefault(label, coretask.LabelKeyTaskTitle, ""),
				TaskDescription:    typedmap.GetOrDefault(label, coretask.LabelKeyTaskDescription, ""),
				Order:              typedmap.GetOrDefault(label, LabelKeyFeatureTaskOrder, 0),
				DefaultFeatureFlag: typedmap.GetOrDefault(label, LabelKeyInspectionDefaultFeatureFlag, false),
				HasLabels:          hasLabels,
				Labels:             gotLabels,
				HasNotes:           hasNotes,
				Notes:              gotNotes,
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("FeatureTaskLabel label mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestFeatureTaskLabel_ClonesSlices verifies that mutating caller-owned or written slices does not alias stored label metadata.
func TestFeatureTaskLabel_ClonesSlices(t *testing.T) {
	labels := []FeatureLabel{{AxisKey: "product", Value: "Kubernetes"}}
	notes := []FeatureNote{{Icon: "tune", Label: "Opt-in", Tooltip: "Initial."}}
	opt := FeatureTaskLabel(FeatureTaskSpec{
		Title:  "feature",
		Labels: labels,
		Notes:  notes,
	})
	labels[0].Value = "MutatedInput"
	notes[0].Label = "MutatedInput"

	first := coretask.NewLabelSet(opt)
	firstLabels, _ := typedmap.Get(first, LabelKeyFeatureTaskLabels)
	firstNotes, _ := typedmap.Get(first, LabelKeyFeatureTaskNotes)
	firstLabels[0].Value = "MutatedFirst"
	firstNotes[0].Label = "MutatedFirst"
	second := coretask.NewLabelSet(opt)

	gotLabels, _ := typedmap.Get(second, LabelKeyFeatureTaskLabels)
	gotNotes, _ := typedmap.Get(second, LabelKeyFeatureTaskNotes)
	wantLabels := []FeatureLabel{{AxisKey: "product", Value: "Kubernetes"}}
	wantNotes := []FeatureNote{{Icon: "tune", Label: "Opt-in", Tooltip: "Initial."}}
	if diff := cmp.Diff(wantLabels, gotLabels); diff != "" {
		t.Errorf("stored Labels mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantNotes, gotNotes); diff != "" {
		t.Errorf("stored Notes mismatch (-want +got):\n%s", diff)
	}
}

// TestFeatureLabelBuilders verifies that FeatureAxis.NewLabel, WithDisplay, and WithTooltip return independent copies with expected fields.
func TestFeatureLabelBuilders(t *testing.T) {
	axis := FeatureAxis{Key: "channel"}
	base := axis.NewLabel("Preview")

	withDisplay := base.WithDisplay("Preview (opt-in)")
	withBoth := withDisplay.WithTooltip("Optional preview feature.")

	wantBase := FeatureLabel{
		AxisKey: "channel",
		Value:   "Preview",
	}
	wantDisplay := FeatureLabel{
		AxisKey:      "channel",
		Value:        "Preview",
		DisplayLabel: "Preview (opt-in)",
	}
	wantBoth := FeatureLabel{
		AxisKey:      "channel",
		Value:        "Preview",
		DisplayLabel: "Preview (opt-in)",
		Tooltip:      "Optional preview feature.",
	}
	if diff := cmp.Diff(wantBase, base); diff != "" {
		t.Errorf("base label mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantDisplay, withDisplay); diff != "" {
		t.Errorf("WithDisplay() mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantBoth, withBoth); diff != "" {
		t.Errorf("WithTooltip() mismatch (-want +got):\n%s", diff)
	}
}
