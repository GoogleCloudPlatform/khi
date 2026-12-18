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

const (
	// FeatureAxisKeyDomain identifies the classification axis describing the investigation domain of a feature.
	FeatureAxisKeyDomain = "domain"

	// FeatureAxisKeySource identifies the classification axis describing the telemetry or data source of a feature.
	FeatureAxisKeySource = "source"

	// FeatureAxisKeyCost identifies the classification axis describing expected query volume or latency cost of a feature.
	FeatureAxisKeyCost = "cost"

	// FeatureChipToneNeutral renders a neutral filled chip for general classification values.
	FeatureChipToneNeutral FeatureChipTone = "neutral"

	// FeatureChipToneOutlined renders an outlined chip for secondary classification values.
	FeatureChipToneOutlined FeatureChipTone = "outlined"

	// FeatureChipTonePositive renders a positive tone for low-impact values.
	FeatureChipTonePositive FeatureChipTone = "positive"

	// FeatureChipToneCaution renders a caution tone for moderate-impact values.
	FeatureChipToneCaution FeatureChipTone = "caution"

	// FeatureChipToneDanger renders a danger tone for heavy-volume or high-impact values.
	FeatureChipToneDanger FeatureChipTone = "danger"

	// FeatureChipToneAccent renders an accent tone for specialized classification values.
	FeatureChipToneAccent FeatureChipTone = "accent"
)

var (
	// FeatureAxisDomain groups features by investigation domain.
	FeatureAxisDomain = FeatureAxis{
		Key:                FeatureAxisKeyDomain,
		Label:              "By domain",
		Order:              100,
		DefaultValue:       "",
		ShowChipForDefault: true,
		ShowHeaderIcon:     false,
		Values: []FeatureAxisValue{
			{
				Value:       "Core Kubernetes",
				Description: "Audit logs, events, container output, and initial resource snapshots",
				Tone:        FeatureChipToneNeutral,
				Icon:        "deployed_code",
				Order:       200,
			},
			{
				Value:       "Control Plane & Lifecycle",
				Description: "Control plane components, cluster lifecycle, and autoscaling",
				Tone:        FeatureChipToneNeutral,
				Icon:        "settings",
				Order:       300,
			},
			{
				Value:       "Nodes & Compute",
				Description: "Node daemons, VM lifecycle, disks, and serial console output",
				Tone:        FeatureChipToneNeutral,
				Icon:        "dns",
				Order:       400,
			},
			{
				Value:       "Networking",
				Description: "Load balancers, network policies, and Network Endpoint Groups",
				Tone:        FeatureChipToneNeutral,
				Icon:        "hub",
				Order:       500,
			},
			{
				Value:       "Service Mesh",
				Description: "Mesh request traffic, Traffic Director, and istiod control plane",
				Tone:        FeatureChipToneNeutral,
				Icon:        "language",
				Order:       600,
			},
		},
	}

	// FeatureAxisSource groups features by underlying data or log source.
	FeatureAxisSource = FeatureAxis{
		Key:                FeatureAxisKeySource,
		Label:              "By source",
		Order:              200,
		DefaultValue:       "",
		ShowChipForDefault: true,
		ShowHeaderIcon:     false,
	}

	// FeatureAxisCost groups features by relative query volume and API latency impact.
	FeatureAxisCost = FeatureAxis{
		Key:                FeatureAxisKeyCost,
		Label:              "By cost",
		Order:              300,
		DefaultValue:       "",
		ShowChipForDefault: true,
		ShowHeaderIcon:     true,
		Values: []FeatureAxisValue{
			{
				Value:       "Light",
				Description: "Low volume and fast (safe to leave on)",
				Tone:        FeatureChipTonePositive,
				Icon:        "signal_cellular_alt_1_bar",
				Order:       100,
				ShowDot:     true,
			},
			{
				Value:          "Medium",
				Description:    "Moderate volume or fetch time on large clusters",
				Tone:           FeatureChipToneCaution,
				Icon:           "signal_cellular_alt_2_bar",
				Order:          200,
				ShowDot:        true,
				RequireTooltip: true,
			},
			{
				Value:          "Heavy",
				Description:    "Can be very large (filter in Step 3)",
				Tone:           FeatureChipToneDanger,
				Icon:           "signal_cellular_alt",
				Order:          300,
				ShowDot:        true,
				RequireTooltip: true,
			},
		},
	}

	// DomainCoreKubernetes labels a feature belonging to core Kubernetes telemetry and initial resource snapshots.
	DomainCoreKubernetes = FeatureAxisDomain.NewLabel("Core Kubernetes")

	// DomainControlPlaneAndLifecycle labels a feature covering control plane components, cluster lifecycle, or autoscaling.
	DomainControlPlaneAndLifecycle = FeatureAxisDomain.NewLabel("Control Plane & Lifecycle")

	// DomainNodesAndCompute labels a feature covering node daemons, VM lifecycle, disks, or serial console logs.
	DomainNodesAndCompute = FeatureAxisDomain.NewLabel("Nodes & Compute")

	// DomainNetworking labels a feature covering load balancers, network policies, or Network Endpoint Groups.
	DomainNetworking = FeatureAxisDomain.NewLabel("Networking")

	// DomainServiceMesh labels a feature covering service mesh traffic, configuration, or control plane telemetry.
	DomainServiceMesh = FeatureAxisDomain.NewLabel("Service Mesh")

	// CostLight labels a feature with low expected volume and fast execution.
	CostLight = FeatureAxisCost.NewLabel("Light")

	// CostMedium labels a feature with moderate expected volume or latency.
	CostMedium = FeatureAxisCost.NewLabel("Medium")

	// CostHeavy labels a feature that can produce very large log volumes.
	CostHeavy = FeatureAxisCost.NewLabel("Heavy")
)

// FeatureChipTone specifies the semantic visual tone of a feature label chip or group header accent.
type FeatureChipTone string

// FeatureAxisValue defines a registered value within a FeatureAxis.
type FeatureAxisValue struct {
	// Value is the canonical identifier for this axis entry.
	Value string
	// Description explains the value in group headers and fallback chip tooltips.
	Description string
	// Tone selects the semantic chip tone rendered for this value.
	Tone FeatureChipTone
	// Icon names the Material Symbols Outlined glyph to render, or stays empty for no icon.
	Icon string
	// Order sets the ascending display order within the axis.
	Order int
	// ShowDot reports whether facet pills show a leading tone indicator dot.
	ShowDot bool
	// RequireTooltip instructs conformance validation to reject features using this value without a custom tooltip.
	RequireTooltip bool
}

// FeatureAxis defines a provider-agnostic classification dimension shared across inspection features.
type FeatureAxis struct {
	// Key uniquely identifies the axis across registered modules.
	Key string
	// Label is the human-readable switcher text shown for the axis.
	Label string
	// Order sets the ascending display order among axes.
	Order int
	// DefaultValue supplies the value assigned when a feature omits this axis, or stays empty when required.
	DefaultValue string
	// ShowChipForDefault reports whether labels synthesized from DefaultValue render as visible chips.
	ShowChipForDefault bool
	// ShowHeaderIcon reports whether group headers show the axis value icon.
	ShowHeaderIcon bool
	// Values lists the initial values registered alongside the axis definition.
	Values []FeatureAxisValue
}

// FeatureAxisValueGroup contributes additional FeatureAxisValue entries to an existing axis from another module.
type FeatureAxisValueGroup struct {
	// AxisKey identifies the target FeatureAxis to extend.
	AxisKey string
	// Values holds the values appended to the target axis regardless of module registration order.
	Values []FeatureAxisValue
}

// FeatureLabel attaches a classification value for a single axis to a feature task.
type FeatureLabel struct {
	// AxisKey identifies the axis this label belongs to.
	AxisKey string `json:"axisKey"`
	// Value holds the canonical value registered under AxisKey.
	Value string `json:"value"`
	// DisplayLabel overrides the rendered chip text when non-empty.
	DisplayLabel string `json:"displayLabel,omitempty"`
	// Tooltip overrides the axis value description in the chip tooltip when non-empty.
	Tooltip string `json:"tooltip,omitempty"`
	// Defaulted reports whether the runner synthesized this label from the axis DefaultValue.
	Defaulted bool `json:"defaulted,omitempty"`
}

// FeatureNote attaches a supplementary advisory badge to a feature task.
type FeatureNote struct {
	// Icon names the Material Symbols Outlined glyph rendered inside the note chip.
	Icon string `json:"icon"`
	// Label is the concise advisory text rendered inside the note chip.
	Label string `json:"label"`
	// Tooltip explains the advisory caveat in detail when hovering the note chip.
	Tooltip string `json:"tooltip"`
}

// NewLabel creates a FeatureLabel bound to this axis with the given canonical value.
func (a FeatureAxis) NewLabel(value string) FeatureLabel {
	return FeatureLabel{
		AxisKey: a.Key,
		Value:   value,
	}
}

// WithDisplay returns a copy of the label with DisplayLabel set to displayLabel.
func (l FeatureLabel) WithDisplay(displayLabel string) FeatureLabel {
	l.DisplayLabel = displayLabel
	return l
}

// WithTooltip returns a copy of the label with Tooltip set to tooltip.
func (l FeatureLabel) WithTooltip(tooltip string) FeatureLabel {
	l.Tooltip = tooltip
	return l
}
