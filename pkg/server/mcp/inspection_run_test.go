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

package mcp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
	"github.com/GoogleCloudPlatform/khi/pkg/server/upload"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// createInspection creates a gcp-gke inspection, optionally enables only the given features, and returns its ID.
func (e *toolsTestEnv) createInspection(t *testing.T, featureIDs ...string) string {
	t.Helper()
	text, isError := callTool(t, e.ctx, e.session, "create_inspection", map[string]any{
		"inspectionTypeId": "gcp-gke",
	})
	if isError {
		t.Fatalf("create_inspection returned error: %s", text)
	}
	id := extractInspectionID(t, text)
	if len(featureIDs) > 0 {
		text, isError := callTool(t, e.ctx, e.session, "update_inspection_features", map[string]any{
			"inspectionId":      id,
			"enabledFeatureIds": featureIDs,
		})
		if isError {
			t.Fatalf("update_inspection_features returned error: %s", text)
		}
	}
	return id
}

func TestInspectionRun_Golden(t *testing.T) {
	defaultedClusterField := formFieldData{
		ID:          "clusterName",
		Label:       "Cluster name",
		Type:        "text",
		Value:       "`prod-cluster-1`",
		IsDefaulted: true,
		Default:     "`prod-cluster-1`",
		Suggestions: "`prod-cluster-1`, `staging-cluster`",
	}
	defaultedCheckboxField := formFieldData{
		ID:          "includeEvents",
		Label:       "Include events",
		Type:        "checkbox",
		Value:       "`false`",
		IsDefaulted: true,
		Default:     "`false`",
	}
	passedEndTimeField := formFieldData{
		ID:      "endTime",
		Label:   "End time",
		Type:    "text",
		Value:   "`2026-09-24T02:00:00Z`",
		Default: "`2026-09-24T06:40:00Z`",
	}

	testCases := []struct {
		name       string
		template   string
		goldenFile string
		data       any
	}{
		{
			name:       "DryRunInspection",
			template:   "dry_run_inspection.md.tmpl",
			goldenFile: "testdata/dry_run_inspection.golden.md",
			data: dryRunData{
				ID:              "2026-09-24-0130-a1b2",
				ErrorCount:      1,
				WarningCount:    0,
				DefaultedFields: []formFieldData{defaultedClusterField},
				Groups: []formGroupData{
					{
						Title: "Target",
						Fields: []formFieldData{
							{
								ID:          "clusterName",
								Label:       "Cluster name",
								Description: "The name of the GKE cluster.",
								Type:        "text",
								Value:       "`prod-cluster-1`",
								Suggestions: "`prod-cluster-1`, `staging-cluster`",
							},
							{
								ID:          "location",
								Label:       "Location",
								Description: "The region or zone of the cluster.",
								Type:        "text",
								Suggestions: "`us-central1`",
								HintType:    "Error",
								Hint:        "Location is required.",
							},
							{
								ID:           "auditLogFile",
								Label:        "Audit log file",
								Type:         "file",
								UploadStatus: "COMPLETED, `audit.jsonl`, 20480311 bytes",
							},
						},
					},
					{
						Title: "Time range",
						Fields: []formFieldData{
							{
								ID:          "endTime",
								Label:       "End time",
								Description: "The end of the query range in RFC3339 format.",
								Type:        "text",
								Value:       "`2026-09-24T02:00:00Z`",
								Default:     "`2026-09-24T06:40:00Z`",
							},
						},
					},
				},
				Queries: []queryData{
					{
						ID:             "k8s-audit",
						Name:           "K8s audit logs",
						EstimatedCount: "152000",
						Query:          "resource.type=\"k8s_cluster\"\nresource.labels.cluster_name=\"prod-cluster-1\"",
					},
				},
			},
		},
		{
			name:       "DryRunInspectionWithDefaults",
			template:   "dry_run_inspection.md.tmpl",
			goldenFile: "testdata/dry_run_inspection_defaults.golden.md",
			data: dryRunData{
				ID:              "2026-09-24-0130-a1b2",
				DefaultedFields: []formFieldData{defaultedClusterField, defaultedCheckboxField},
				Groups: []formGroupData{
					{
						Title:  "General",
						Fields: []formFieldData{defaultedClusterField, defaultedCheckboxField},
					},
					{
						Title:  "Time range",
						Fields: []formFieldData{passedEndTimeField},
					},
				},
				Queries: []queryData{
					{
						ID:    "k8s-audit",
						Name:  "K8s audit logs",
						Query: "resource.type=\"k8s_cluster\"",
					},
				},
			},
		},
		{
			name:       "RunInspection",
			template:   "run_inspection.md.tmpl",
			goldenFile: "testdata/run_inspection.golden.md",
			data: runInspectionData{
				ID:         "2026-09-24-0130-a1b2",
				Parameters: []formFieldData{defaultedClusterField, defaultedCheckboxField, passedEndTimeField},
			},
		},
		// Renders the Approvals required section when pending confirmations are present.
		{
			name:       "DryRunInspectionWithApprovals",
			template:   "dry_run_inspection.md.tmpl",
			goldenFile: "testdata/dry_run_inspection_approvals.golden.md",
			data: dryRunData{
				ID:         "2026-09-24-0130-a1b2",
				ErrorCount: 1,
				PendingApprovals: []popup.ConfirmRequest{
					{
						Key:                    "step/fetch-extra",
						Title:                  "Fetch Extra Logs",
						Description:            "Queries additional log entries for the selected window.",
						NonInteractiveGuidance: "Confirm with the user before calling `approve_confirmation`.",
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			verifyTemplateGolden(t, tc.template, tc.data, tc.goldenFile)
		})
	}
}

func TestConvertMCPParameters(t *testing.T) {
	testCases := []struct {
		name  string
		input map[string]any
		want  map[string]any
		// wantErrKey is the key expected in the returned invalidParameterError. Empty means no error.
		wantErrKey string
	}{
		{
			name:  "nil value is skipped",
			input: map[string]any{"skipped": nil, "kept": "value"},
			want:  map[string]any{"kept": "value"},
		},
		{
			name:  "string and bool are kept as is",
			input: map[string]any{"str": "hello", "flag": true},
			want:  map[string]any{"str": "hello", "flag": true},
		},
		{
			name:  "array of strings becomes string slice",
			input: map[string]any{"list": []any{"a", "b"}},
			want:  map[string]any{"list": []string{"a", "b"}},
		},
		{
			name:       "number returns error",
			input:      map[string]any{"count": float64(42)},
			wantErrKey: "count",
		},
		{
			name:       "non-string array element returns error",
			input:      map[string]any{"list": []any{"a", float64(10)}},
			wantErrKey: "list",
		},
		{
			name: "first invalid key in sorted order is reported",
			input: map[string]any{
				"b": map[string]any{"key": "value"},
				"a": map[string]any{"key": "value"},
			},
			wantErrKey: "a",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := convertMCPParameters(tc.input)
			if tc.wantErrKey != "" {
				var invErr *invalidParameterError
				if !errors.As(err, &invErr) {
					t.Fatalf("convertMCPParameters() error = %v, want *invalidParameterError", err)
				}
				if invErr.Key != tc.wantErrKey {
					t.Errorf("invalidParameterError.Key = %q, want %q", invErr.Key, tc.wantErrKey)
				}
				return
			}
			if err != nil {
				t.Fatalf("convertMCPParameters() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("convertMCPParameters() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestGroupFormFields(t *testing.T) {
	type groupResult struct {
		Groups   []formGroupData
		Errors   int
		Warnings int
	}

	testCases := []struct {
		name          string
		fields        []inspectionmetadata.ParameterFormField
		params        map[string]any
		expandFieldID string
		want          groupResult
	}{
		{
			name: "text field with value, default, suggestions, and description",
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.TextParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:          "clusterName",
						Label:       "Cluster name",
						Description: "The name of the GKE cluster.",
						Type:        inspectionmetadata.Text,
					},
					Default:     "default-cluster",
					Suggestions: []string{"prod-cluster-1", "staging-cluster"},
				},
			},
			params: map[string]any{"clusterName": "prod-cluster-1"},
			want: groupResult{
				Groups: []formGroupData{
					{
						Title: "General",
						Fields: []formFieldData{
							{
								ID:          "clusterName",
								Label:       "Cluster name",
								Description: "The name of the GKE cluster.",
								Type:        "text",
								Value:       "`prod-cluster-1`",
								Default:     "`default-cluster`",
								Suggestions: "`prod-cluster-1`, `staging-cluster`",
							},
						},
					},
				},
			},
		},
		{
			name: "expandFieldID expands choices past the limit",
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.TextParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:          "clusterName",
						Label:       "Cluster name",
						Description: "The name of the GKE cluster.",
						Type:        inspectionmetadata.Text,
					},
					Suggestions: []string{
						"c01", "c02", "c03", "c04", "c05",
						"c06", "c07", "c08", "c09", "c10",
						"c11", "c12", "c13", "c14", "c15",
						"c16", "c17", "c18", "c19", "c20",
						"c21", "c22",
					},
				},
			},
			params:        map[string]any{},
			expandFieldID: "clusterName",
			want: groupResult{
				Groups: []formGroupData{
					{
						Title: "General",
						Fields: []formFieldData{
							{
								ID:          "clusterName",
								Label:       "Cluster name",
								Description: "The name of the GKE cluster.",
								Type:        "text",
								Suggestions: "`c01`, `c02`, `c03`, `c04`, `c05`, `c06`, `c07`, `c08`, `c09`, `c10`, `c11`, `c12`, `c13`, `c14`, `c15`, `c16`, `c17`, `c18`, `c19`, `c20`, `c21`, `c22`",
							},
						},
					},
				},
			},
		},
		{
			name: "suggestions and options exceeding 20 items are truncated when not expanded",
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.SetParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:    "nodeNames",
						Label: "Node names",
						Type:  inspectionmetadata.Set,
					},
					Options: []inspectionmetadata.SetParameterFormFieldOptionItem{
						{ID: "n01"}, {ID: "n02"}, {ID: "n03"}, {ID: "n04"}, {ID: "n05"},
						{ID: "n06"}, {ID: "n07"}, {ID: "n08"}, {ID: "n09"}, {ID: "n10"},
						{ID: "n11"}, {ID: "n12"}, {ID: "n13"}, {ID: "n14"}, {ID: "n15"},
						{ID: "n16"}, {ID: "n17"}, {ID: "n18"}, {ID: "n19"}, {ID: "n20"},
						{ID: "n21"}, {ID: "n22"},
					},
				},
			},
			params: map[string]any{},
			want: groupResult{
				Groups: []formGroupData{
					{
						Title: "General",
						Fields: []formFieldData{
							{
								ID:      "nodeNames",
								Label:   "Node names",
								Type:    "set",
								Options: "`n01`, `n02`, `n03`, `n04`, `n05`, `n06`, `n07`, `n08`, `n09`, `n10`, `n11`, `n12`, `n13`, `n14`, `n15`, `n16`, `n17`, `n18`, `n19`, `n20` ... and 2 more (call `dry_run_inspection` with `fieldId: \"nodeNames\"` to list all)",
							},
						},
					},
				},
			},
		},
		{
			name: "set field with options and default",
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.GroupParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:    "filters",
						Label: "Filters",
						Type:  inspectionmetadata.Group,
					},
					Children: []inspectionmetadata.ParameterFormField{
						inspectionmetadata.SetParameterFormField{
							ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
								ID:    "namespaces",
								Label: "Namespaces",
								Type:  inspectionmetadata.Set,
							},
							Options: []inspectionmetadata.SetParameterFormFieldOptionItem{
								{ID: "default"},
								{ID: "kube-system"},
							},
							Default: []string{"default"},
						},
					},
				},
			},
			params: map[string]any{"namespaces": []string{"default", "kube-system"}},
			want: groupResult{
				Groups: []formGroupData{
					{
						Title: "Filters",
						Fields: []formFieldData{
							{
								ID:      "namespaces",
								Label:   "Namespaces",
								Type:    "set",
								Value:   "`default`, `kube-system`",
								Default: "`default`",
								Options: "`default`, `kube-system`",
							},
						},
					},
				},
			},
		},
		{
			name: "checkbox field with default",
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.CheckboxParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:    "includeEvents",
						Label: "Include events",
						Type:  inspectionmetadata.Checkbox,
					},
					Default: true,
				},
			},
			params: map[string]any{"includeEvents": false},
			want: groupResult{
				Groups: []formGroupData{
					{
						Title: "General",
						Fields: []formFieldData{
							{
								ID:      "includeEvents",
								Label:   "Include events",
								Type:    "checkbox",
								Value:   "`false`",
								Default: "`true`",
							},
						},
					},
				},
			},
		},
		{
			name: "fields without parameters use their defaults as values",
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.TextParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{ID: "clusterName", Type: inspectionmetadata.Text},
					Default:                "default-cluster",
				},
				inspectionmetadata.TextParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{ID: "noDefault", Type: inspectionmetadata.Text},
				},
				inspectionmetadata.SetParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{ID: "namespaces", Type: inspectionmetadata.Set},
					Default:                []string{"default", "kube-system"},
				},
				inspectionmetadata.CheckboxParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{ID: "includeEvents", Type: inspectionmetadata.Checkbox},
				},
			},
			params: map[string]any{},
			want: groupResult{
				Groups: []formGroupData{
					{
						Title: "General",
						Fields: []formFieldData{
							{ID: "clusterName", Type: "text", Value: "`default-cluster`", IsDefaulted: true, Default: "`default-cluster`"},
							{ID: "noDefault", Type: "text"},
							{ID: "namespaces", Type: "set", Value: "`default`, `kube-system`", IsDefaulted: true, Default: "`default`, `kube-system`"},
							{ID: "includeEvents", Type: "checkbox", Value: "`false`", IsDefaulted: true, Default: "`false`"},
						},
					},
				},
			},
		},
		{
			name: "file fields carry the upload status",
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.FileParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:       "topFile",
						Type:     inspectionmetadata.File,
						HintType: inspectionmetadata.Error,
						Hint:     "Waiting a file to be uploaded.",
					},
					Token:  &upload.DirectUploadToken{ID: "inspection-1_task_topFile"},
					Status: upload.UploadStatusWaiting,
				},
				inspectionmetadata.GroupParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:    "upload",
						Label: "Upload",
						Type:  inspectionmetadata.Group,
					},
					Children: []inspectionmetadata.ParameterFormField{
						inspectionmetadata.FileParameterFormField{
							ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
								ID:   "childFile",
								Type: inspectionmetadata.File,
							},
							Token:     &upload.DirectUploadToken{ID: "inspection-1_task_childFile"},
							Status:    upload.UploadStatusCompleted,
							SizeBytes: 2048,
						},
					},
				},
			},
			params: map[string]any{},
			want: groupResult{
				Groups: []formGroupData{
					{
						Title: "General",
						Fields: []formFieldData{
							{ID: "topFile", Type: "file", UploadStatus: "WAITING", HintType: "Error", Hint: "Waiting a file to be uploaded."},
						},
					},
					{
						Title: "Upload",
						Fields: []formFieldData{
							{ID: "childFile", Type: "file", UploadStatus: "COMPLETED, 2048 bytes"},
						},
					},
				},
				Errors: 1,
			},
		},
		{
			name: "groups without children are dropped",
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.GroupParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:    "empty",
						Label: "Empty",
						Type:  inspectionmetadata.Group,
					},
				},
			},
			params: map[string]any{},
			want:   groupResult{},
		},
		{
			name: "hints are rendered and errors and warnings are counted",
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.GroupParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:    "target",
						Label: "Target",
						Type:  inspectionmetadata.Group,
					},
					Children: []inspectionmetadata.ParameterFormField{
						inspectionmetadata.TextParameterFormField{
							ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
								ID:       "info",
								Label:    "Info field",
								Type:     inspectionmetadata.Text,
								HintType: inspectionmetadata.Info,
								Hint:     "Info hint.",
							},
						},
						inspectionmetadata.TextParameterFormField{
							ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
								ID:       "warning",
								Label:    "Warning field",
								Type:     inspectionmetadata.Text,
								HintType: inspectionmetadata.Warning,
								Hint:     "Warning hint.",
							},
						},
						inspectionmetadata.TextParameterFormField{
							ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
								ID:       "error",
								Label:    "Error field",
								Type:     inspectionmetadata.Text,
								HintType: inspectionmetadata.Error,
								Hint:     "Error hint.",
							},
						},
						inspectionmetadata.TextParameterFormField{
							ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
								ID:       "none",
								Label:    "None field",
								Type:     inspectionmetadata.Text,
								HintType: inspectionmetadata.None,
								Hint:     "Suppressed hint.",
							},
						},
					},
				},
			},
			params: map[string]any{},
			want: groupResult{
				Groups: []formGroupData{
					{
						Title: "Target",
						Fields: []formFieldData{
							{ID: "info", Label: "Info field", Type: "text", HintType: "Info", Hint: "Info hint."},
							{ID: "warning", Label: "Warning field", Type: "text", HintType: "Warning", Hint: "Warning hint."},
							{ID: "error", Label: "Error field", Type: "text", HintType: "Error", Hint: "Error hint."},
							{ID: "none", Label: "None field", Type: "text"},
						},
					},
				},
				Errors:   1,
				Warnings: 1,
			},
		},
		{
			name: "ungrouped fields form the General group placed first",
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.GroupParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:    "target",
						Label: "Target",
						Type:  inspectionmetadata.Group,
					},
					Children: []inspectionmetadata.ParameterFormField{
						inspectionmetadata.TextParameterFormField{
							ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
								ID:       "location",
								Label:    "Location",
								Type:     inspectionmetadata.Text,
								HintType: inspectionmetadata.Error,
								Hint:     "Location is required.",
							},
						},
					},
				},
				inspectionmetadata.TextParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:       "name",
						Label:    "Name",
						Type:     inspectionmetadata.Text,
						HintType: inspectionmetadata.Warning,
						Hint:     "Name is long.",
					},
				},
			},
			params: map[string]any{"name": "my inspection"},
			want: groupResult{
				Groups: []formGroupData{
					{
						Title: "General",
						Fields: []formFieldData{
							{ID: "name", Label: "Name", Type: "text", Value: "`my inspection`", HintType: "Warning", Hint: "Name is long."},
						},
					},
					{
						Title: "Target",
						Fields: []formFieldData{
							{ID: "location", Label: "Location", Type: "text", HintType: "Error", Hint: "Location is required."},
						},
					},
				},
				Errors:   1,
				Warnings: 1,
			},
		},
		{
			name: "callout fields render info, warning, and error notices without accepting values",
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.CalloutParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:          "logVolumeAdvisory",
						Label:       "Log Volume Advisory",
						Description: "Applies to wide query windows.",
						Type:        inspectionmetadata.Callout,
						HintType:    inspectionmetadata.Info,
						Hint:        "Inspecting more than 6 hours of logs increases memory usage.",
					},
				},
				inspectionmetadata.CalloutParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:       "apiQuotaWarning",
						Label:    "API Quota Warning",
						Type:     inspectionmetadata.Callout,
						HintType: inspectionmetadata.Warning,
						Hint:     "Cloud Logging read quota is below recommended threshold.",
					},
				},
				inspectionmetadata.CalloutParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:       "defaultSeverityNotice",
						Label:    "Timezone Notice",
						Type:     inspectionmetadata.Callout,
						HintType: "",
						Hint:     "All timestamps are evaluated in UTC.",
					},
				},
				inspectionmetadata.GroupParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:    "prerequisites",
						Label: "Cluster Prerequisites",
						Type:  inspectionmetadata.Group,
					},
					Children: []inspectionmetadata.ParameterFormField{
						inspectionmetadata.CalloutParameterFormField{
							ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
								ID:       "missingLogBucket",
								Label:    "Missing Required Log Bucket",
								Type:     inspectionmetadata.Callout,
								HintType: inspectionmetadata.Error,
								Hint:     "Required log bucket was not found in the target project.",
							},
						},
					},
				},
			},
			params: map[string]any{"logVolumeAdvisory": "ignored-value"},
			want: groupResult{
				Groups: []formGroupData{
					{
						Title: "General",
						Fields: []formFieldData{
							{
								ID:          "logVolumeAdvisory",
								Label:       "Log Volume Advisory",
								Description: "Applies to wide query windows.",
								Type:        "callout",
								HintType:    "Info",
								Hint:        "Inspecting more than 6 hours of logs increases memory usage.",
							},
							{
								ID:       "apiQuotaWarning",
								Label:    "API Quota Warning",
								Type:     "callout",
								HintType: "Warning",
								Hint:     "Cloud Logging read quota is below recommended threshold.",
							},
							{
								ID:       "defaultSeverityNotice",
								Label:    "Timezone Notice",
								Type:     "callout",
								HintType: "Info",
								Hint:     "All timestamps are evaluated in UTC.",
							},
						},
					},
					{
						Title: "Cluster Prerequisites",
						Fields: []formFieldData{
							{
								ID:       "missingLogBucket",
								Label:    "Missing Required Log Bucket",
								Type:     "callout",
								HintType: "Error",
								Hint:     "Required log bucket was not found in the target project.",
							},
						},
					},
				},
				Errors:   1,
				Warnings: 1,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			groups, errs, warns := groupFormFields(tc.fields, tc.params, tc.expandFieldID)
			got := groupResult{Groups: groups, Errors: errs, Warnings: warns}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("groupFormFields() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestWithDefaults(t *testing.T) {
	clusterField := inspectionmetadata.TextParameterFormField{
		ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{ID: "clusterName", Type: inspectionmetadata.Text},
		Default:                "default-cluster",
	}
	testCases := []struct {
		name   string
		params map[string]any
		fields []inspectionmetadata.ParameterFormField
		want   map[string]any
	}{
		{
			name:   "text, set, and checkbox fields without parameters get their defaults",
			params: map[string]any{},
			fields: []inspectionmetadata.ParameterFormField{
				clusterField,
				inspectionmetadata.SetParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{ID: "namespaces", Type: inspectionmetadata.Set},
					Default:                []string{"default"},
				},
				inspectionmetadata.CheckboxParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{ID: "includeEvents", Type: inspectionmetadata.Checkbox},
				},
			},
			want: map[string]any{"clusterName": "default-cluster", "namespaces": []string{"default"}, "includeEvents": false},
		},
		{
			name:   "passed parameters are kept",
			params: map[string]any{"clusterName": "prod-cluster-1"},
			fields: []inspectionmetadata.ParameterFormField{clusterField},
			want:   map[string]any{"clusterName": "prod-cluster-1"},
		},
		{
			name:   "fields in groups get their defaults",
			params: map[string]any{},
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.GroupParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{ID: "target", Type: inspectionmetadata.Group},
					Children:               []inspectionmetadata.ParameterFormField{clusterField},
				},
			},
			want: map[string]any{"clusterName": "default-cluster"},
		},
		{
			name:   "file fields and empty defaults are skipped",
			params: map[string]any{},
			fields: []inspectionmetadata.ParameterFormField{
				inspectionmetadata.FileParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{ID: "logFile", Type: inspectionmetadata.File},
				},
				inspectionmetadata.TextParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{ID: "location", Type: inspectionmetadata.Text},
				},
				inspectionmetadata.SetParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{ID: "namespaces", Type: inspectionmetadata.Set},
				},
				inspectionmetadata.CalloutParameterFormField{
					ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{
						ID:       "logVolumeAdvisory",
						Type:     inspectionmetadata.Callout,
						HintType: inspectionmetadata.Info,
						Hint:     "Read-only notice.",
					},
				},
			},
			want: map[string]any{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			paramsBefore := maps.Clone(tc.params)
			got := withDefaults(tc.params, tc.fields)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("withDefaults() mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(paramsBefore, tc.params); diff != "" {
				t.Errorf("withDefaults() modified params (-before +after):\n%s", diff)
			}
		})
	}
}

func TestFieldsWhere(t *testing.T) {
	groups := []formGroupData{
		{Title: "General", Fields: []formFieldData{{ID: "a", IsDefaulted: true}, {ID: "b"}}},
		{Title: "Target", Fields: []formFieldData{{ID: "c", IsDefaulted: true}}},
	}
	testCases := []struct {
		name string
		keep func(field formFieldData) bool
		want []formFieldData
	}{
		{
			name: "matching fields of every group in display order",
			keep: func(field formFieldData) bool { return field.IsDefaulted },
			want: []formFieldData{{ID: "a", IsDefaulted: true}, {ID: "c", IsDefaulted: true}},
		},
		{
			name: "no matching fields",
			keep: func(field formFieldData) bool { return false },
			want: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := fieldsWhere(groups, tc.keep)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("fieldsWhere() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFileUploadStatus(t *testing.T) {
	testCases := []struct {
		name  string
		field inspectionmetadata.FileParameterFormField
		want  string
	}{
		{
			name:  "waiting for an upload",
			field: inspectionmetadata.FileParameterFormField{Status: upload.UploadStatusWaiting},
			want:  "WAITING",
		},
		{
			name:  "in-progress upload reports PROCESSING",
			field: inspectionmetadata.FileParameterFormField{Status: upload.UploadStatusUploading},
			want:  "PROCESSING",
		},
		{
			name: "verification failed",
			field: inspectionmetadata.FileParameterFormField{
				ParameterFormFieldBase: inspectionmetadata.ParameterFormFieldBase{HintType: inspectionmetadata.Error, Hint: "invalid JSONL"},
				Status:                 upload.UploadStatusCompleted,
				SizeBytes:              2048,
			},
			want: "ERROR",
		},
		{
			name:  "completed without a file name",
			field: inspectionmetadata.FileParameterFormField{Status: upload.UploadStatusCompleted, SizeBytes: 2048},
			want:  "COMPLETED, 2048 bytes",
		},
		{
			name:  "completed with a file name",
			field: inspectionmetadata.FileParameterFormField{Status: upload.UploadStatusCompleted, FileName: "audit.jsonl", SizeBytes: 20480311},
			want:  "COMPLETED, `audit.jsonl`, 20480311 bytes",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := fileUploadStatus(tc.field)
			if got != tc.want {
				t.Errorf("fileUploadStatus() = %q, want %q", got, tc.want)
			}
		})
	}
}

// runInspection starts the inspection and fails the test if run_inspection does not report RUNNING.
// It checks only the header because the parameters list depends on the enabled features.
// TestInspectionTools_RunInspection checks the full response.
func (e *toolsTestEnv) runInspection(t *testing.T, id string, params map[string]any) {
	t.Helper()
	text, isError := callTool(t, e.ctx, e.session, "run_inspection", map[string]any{
		"inspectionId": id,
		"parameters":   params,
	})
	header := fmt.Sprintf("# Started `%s`\n\nStatus: RUNNING. Call `wait_inspection` to wait for the result.", id)
	if isError || !strings.HasPrefix(text, header) {
		t.Fatalf("run_inspection = %q (isError %v), want a result starting with %q", text, isError, header)
	}
}

func TestInspectionTools_RunInspection(t *testing.T) {
	env := newToolsTestEnv(t)
	id := env.createInspection(t)

	text, isError := callTool(t, env.ctx, env.session, "run_inspection", map[string]any{
		"inspectionId": id,
		"parameters":   map[string]any{"cluster-name": "prod-cluster-1"},
	})
	want := fmt.Sprintf("# Started `%s`\n\n"+
		"Status: RUNNING. Call `wait_inspection` to wait for the result.\n\n"+
		"## Parameters\n\n"+
		"- `khi.google.com/inspection/input/inspection-name`: `Google Kubernetes Engine`\n"+
		"- `cluster-name`: `prod-cluster-1`", id)
	checkToolResult(t, "run_inspection", text, isError, want, false)
}

func TestInspectionTools_InvalidParameters(t *testing.T) {
	env := newToolsTestEnv(t)

	testCases := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{
			name:   "required field is empty",
			params: map[string]any{},
			want:   "Error: INVALID_PARAMETERS\n\n- The inspection has parameter errors. Fix them and call `dry_run_inspection` again.\n- `cluster-name`: cluster name is required",
		},
		{
			name:   "unsupported parameter type",
			params: map[string]any{"cluster-name": map[string]any{"nested": "value"}},
			want:   "Error: INVALID_PARAMETERS\n\n- Parameter `cluster-name` must be a string, boolean, or an array of strings.",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			id := env.createInspection(t)
			text, isError := callTool(t, env.ctx, env.session, "run_inspection", map[string]any{
				"inspectionId": id,
				"parameters":   tc.params,
			})
			checkToolResult(t, "run_inspection", text, isError, tc.want, true)
		})
	}
}

func TestInspectionTools_DryRunInspection(t *testing.T) {
	env := newToolsTestEnv(t)
	id := env.createInspection(t)

	text, isError := callTool(t, env.ctx, env.session, "dry_run_inspection", map[string]any{
		"inspectionId": id,
		"parameters": map[string]any{
			"cluster-name": "prod-cluster-1",
		},
	})
	want := fmt.Sprintf("# Dry run of `%s`\n\n"+
		"Errors: 0, warnings: 0. Ready to run with the values below. Call `run_inspection` with the parameters to start the inspection.\n\n"+
		"## Fields\n\n"+
		"Pass text fields as strings, set fields as arrays of strings, and checkbox fields as booleans. Upload files for file fields with `request_file_upload`. Callout fields are read-only notices and accept no parameter value.\n\n"+
		"### General\n\n"+
		"#### `khi.google.com/inspection/input/inspection-name`\n- Label: Inspection name\n- Description: The display name of this inspection.\n- Type: text\n"+
		"- Value: `Google Kubernetes Engine`\n- Default: `Google Kubernetes Engine`\n\n"+
		"#### `cluster-name`\n- Label: Cluster Name\n- Type: text\n- Value: `prod-cluster-1`", id)
	checkToolResult(t, "dry_run_inspection", text, isError, want, false)
}

func TestInspectionTools_GoogleCloudAuthError(t *testing.T) {
	env := newToolsTestEnv(t)

	testCases := []struct {
		tool string
		want string
	}{
		{
			tool: "dry_run_inspection",
			want: readGolden(t, "testdata/google_cloud_auth_error.golden.md"),
		},
		{
			tool: "run_inspection",
			want: "Error: GOOGLE_CLOUD_AUTH\n\n" +
				"- Google Cloud authentication failed or credentials have expired.\n" +
				"- If KHI is running locally, refresh Application Default Credentials in your local terminal:\n\n" +
				"  ```sh\n  gcloud auth application-default login\n  ```\n\n" +
				"- If KHI is running remotely or in a headless environment, submit a fresh OAuth2 access token to `/api.v1.AccessTokenService/UpdateAccessToken` without printing or logging the token:\n\n" +
				"  ```sh\n  gcloud auth print-access-token | jq -Rs '{accessToken: sub(\"\\n$\"; \"\")}' | curl --fail-with-body -sS -X POST -H 'Content-Type: application/json' --data-binary @- '<KHI_BASE_URL>/api.v1.AccessTokenService/UpdateAccessToken'\n  ```\n\n" +
				"- Never paste or print raw access tokens in chat or logs.\n" +
				"- Then call `run_inspection` again.",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.tool, func(t *testing.T) {
			id := env.createInspection(t, authFailFeatureID)
			text, isError := callTool(t, env.ctx, env.session, tc.tool, map[string]any{
				"inspectionId": id,
			})
			checkToolResult(t, tc.tool, text, isError, tc.want, true)
		})
	}
}

// TestInspectionTools_ApprovalWorkflowE2E verifies soft-failing approval discovery, run blocking, cache-invalidating approve_confirmation, and subsequent execution.
func TestInspectionTools_ApprovalWorkflowE2E(t *testing.T) {
	pm := popup.NewPopupManager()
	store := popup.NewApprovalStore()
	gate := popup.NewConfirmationGate(pm, store)
	inspServer, err := coreinspection.NewServer(&inspectioncore.IOConfig{
		TemporaryFolder: t.TempDir(),
		DataDestination: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	inspServer.AddRunContextOption(coreinspection.RunContextOptionArrayElementFromValue(
		inspectioncore.CacheVersionProvidersContextKey,
		inspectioncore.CacheVersionProvider(func() string {
			return strconv.FormatUint(store.Version(), 10)
		}),
	))
	if err := inspServer.AddInspectionType(coreinspection.InspectionType{Id: "test-type", Name: "Test Type"}); err != nil {
		t.Fatalf("AddInspectionType() failed: %v", err)
	}
	var computeCalls atomic.Int32
	req := popup.ConfirmRequest{
		Key:                    "step/fetch-extra",
		Title:                  "Fetch Extra Logs",
		Description:            "Queries additional logs.",
		NonInteractiveGuidance: "Approve via approve_confirmation.",
	}
	cachedTask := inspectiontaskbase.DefineCachedTask(
		taskid.NewDefaultImplementationID[bool]("soft-approval-feature"),
		func(_ *coretask.Binder) inspectiontaskbase.CachedTaskSpec[bool] {
			return inspectiontaskbase.CachedTaskSpec[bool]{
				Scope:       inspectiontaskbase.CacheScopeGlobal,
				InputDigest: func(_ context.Context) string { return "static" },
				Compute: func(ctx context.Context) (bool, error) {
					computeCalls.Add(1)
					approved, confirmErr := gate.Confirm(ctx, req)
					var approvalErr *popup.ErrApprovalRequired
					if errors.As(confirmErr, &approvalErr) {
						return false, nil
					}
					return approved, confirmErr
				},
			}
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:          "Soft Approval Feature",
			Description:    "Soft-fails when approval is pending",
			DefaultEnabled: true,
		}),
	)
	if err := inspServer.AddTask(cachedTask); err != nil {
		t.Fatalf("AddTask() failed: %v", err)
	}
	id, err := inspServer.CreateInspection("test-type")
	if err != nil {
		t.Fatalf("CreateInspection() failed: %v", err)
	}
	session := newObservedInMemorySession(
		t,
		[]mcpsdk.Middleware{nonInteractiveMiddleware()},
		NewInspectionHandler(inspServer, nil, nil, ""),
		NewConfirmationHandler(store),
	)

	dryBefore, dryBeforeErr := callTool(t, t.Context(), session, "dry_run_inspection", map[string]any{"inspectionId": id})
	runBefore, runBeforeErr := callTool(t, t.Context(), session, "run_inspection", map[string]any{"inspectionId": id})
	callsBeforeApprove := computeCalls.Load()
	_, approveErr := callTool(t, t.Context(), session, "approve_confirmation", map[string]any{"key": "step/fetch-extra"})
	dryAfter, dryAfterErr := callTool(t, t.Context(), session, "dry_run_inspection", map[string]any{"inspectionId": id})
	runAfter, runAfterErr := callTool(t, t.Context(), session, "run_inspection", map[string]any{"inspectionId": id})
	callsAfterRun := computeCalls.Load()
	_, waitErr := callTool(t, t.Context(), session, "wait_inspection", map[string]any{"inspectionId": id, "timeoutSeconds": 10})

	if dryBeforeErr || !strings.Contains(dryBefore, "Errors: 1, warnings: 0.") || !strings.Contains(dryBefore, "## Approvals required") {
		t.Errorf("dry_run before approval = (%v, %q), want non-error containing Errors: 1 and Approvals required", dryBeforeErr, dryBefore)
	}
	if !runBeforeErr || !strings.HasPrefix(runBefore, "Error: APPROVAL_REQUIRED") {
		t.Errorf("run_inspection before approval = (%v, %q), want APPROVAL_REQUIRED error", runBeforeErr, runBefore)
	}
	if callsBeforeApprove != 1 {
		t.Errorf("computeCalls before approval = %d, want 1 (cached soft-fail replayed pending approvals)", callsBeforeApprove)
	}
	if approveErr {
		t.Fatal("approve_confirmation returned tool error")
	}
	if dryAfterErr || !strings.Contains(dryAfter, "Errors: 0, warnings: 0.") {
		t.Errorf("dry_run after approval = (%v, %q), want non-error containing Errors: 0", dryAfterErr, dryAfter)
	}
	if runAfterErr || !strings.Contains(runAfter, "Status: RUNNING.") {
		t.Errorf("run_inspection after approval = (%v, %q), want RUNNING status", runAfterErr, runAfter)
	}
	if waitErr {
		t.Error("wait_inspection returned tool error after run started")
	}
	if callsAfterRun != 2 {
		t.Errorf("computeCalls after approval and run = %d, want 2 (recomputed once after cache invalidation)", callsAfterRun)
	}
}

// TestInspectionTools_HardApprovalError verifies hard-failing tasks returning wrapped ErrApprovalRequired produce APPROVAL_REQUIRED across dry_run_inspection, run_inspection, and request_file_upload with deduplicated sorted requests.
func TestInspectionTools_HardApprovalError(t *testing.T) {
	pm := popup.NewPopupManager()
	store := popup.NewApprovalStore()
	gate := popup.NewConfirmationGate(pm, store)
	inspServer, err := coreinspection.NewServer(&inspectioncore.IOConfig{
		TemporaryFolder: t.TempDir(),
		DataDestination: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	if err := inspServer.AddInspectionType(coreinspection.InspectionType{Id: "test-type", Name: "Test Type"}); err != nil {
		t.Fatalf("AddInspectionType() failed: %v", err)
	}
	hardFailTask := coretask.Define(
		taskid.NewDefaultImplementationID[any]("hard-approval-feature"),
		func(_ *coretask.Binder) func(ctx context.Context) (any, error) {
			return func(ctx context.Context) (any, error) {
				_, _ = gate.Confirm(ctx, popup.ConfirmRequest{Key: "step/b", Title: "Confirm Step B"})
				_, errA := gate.Confirm(ctx, popup.ConfirmRequest{
					Key:                    "step/a",
					Title:                  "Confirm Step A",
					Description:            "First step requiring confirmation.",
					NonInteractiveGuidance: "Call approve_confirmation with step/a after user approval.",
				})
				return nil, fmt.Errorf("blocked on approval: %w", errA)
			}
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:          "Hard Approval Feature",
			Description:    "Returns wrapped ErrApprovalRequired",
			DefaultEnabled: true,
		}),
	)
	if err := inspServer.AddTask(hardFailTask); err != nil {
		t.Fatalf("AddTask() failed: %v", err)
	}
	id, err := inspServer.CreateInspection("test-type")
	if err != nil {
		t.Fatalf("CreateInspection() failed: %v", err)
	}
	session := newObservedInMemorySession(
		t,
		[]mcpsdk.Middleware{nonInteractiveMiddleware()},
		NewInspectionHandler(inspServer, nil, nil, ""),
	)
	want := readGolden(t, "testdata/approval_required_error.golden.md")

	testCases := []struct {
		name string
		tool string
		args map[string]any
	}{
		// Returns merged deduplicated APPROVAL_REQUIRED error from dry_run_inspection.
		{
			name: "dry_run_inspection",
			tool: "dry_run_inspection",
			args: map[string]any{"inspectionId": id},
		},
		// Returns merged deduplicated APPROVAL_REQUIRED error from run_inspection.
		{
			name: "run_inspection",
			tool: "run_inspection",
			args: map[string]any{"inspectionId": id},
		},
		// Returns merged deduplicated APPROVAL_REQUIRED error from request_file_upload.
		{
			name: "request_file_upload",
			tool: "request_file_upload",
			args: map[string]any{"inspectionId": id, "fieldId": "log-file"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gotText, gotIsError := callTool(t, t.Context(), session, tc.tool, tc.args)

			checkToolResult(t, tc.tool, gotText, gotIsError, want, true)
		})
	}
}
