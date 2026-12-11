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

package scene

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestSliceManifestBody verifies JSONPath manifest slicing includes ancestor headers, filter context lines, and full selected subtrees without line-count truncation.
func TestSliceManifestBody(t *testing.T) {
	const hpaManifestYAML = `apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: frontend-hpa
  namespace: default
spec:
  maxReplicas: 10
  minReplicas: 2
  metrics:
  - resource:
      name: cpu
      target:
        averageUtilization: 40
        type: Utilization
    type: Resource
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: frontend-web
status:
  currentMetrics:
  - resource:
      current:
        averageUtilization: 85
        averageValue: 850m
      name: cpu
    type: Resource
  currentReplicas: 4
  desiredReplicas: 9
`

	testCases := []struct {
		name string
		yaml string
		opts ManifestSliceOptions
		want *ManifestSliceResult
	}{
		// Retains structural ancestor headers and filter-predicate lines around disjoint spec and status subtrees while suppressing omitted bands between consecutive leading ancestors.
		{
			name: "slices disjoint spec and status subtrees with ancestor headers and filter context",
			yaml: hpaManifestYAML,
			opts: ManifestSliceOptions{
				Paths: []string{
					"$.spec.metrics[?(@.resource.name=='cpu')].resource.target",
					"$.status.currentMetrics[?(@.resource.name=='cpu')].resource.current",
				},
			},
			want: &ManifestSliceResult{
				TotalLines: 29,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindOmitted, Omitted: 5, Text: "5 lines omitted"},
					{Kind: ExcerptLineKindContext, NewLineNum: 6, Text: "spec:", Ancestor: true},
					{Kind: ExcerptLineKindContext, NewLineNum: 9, Text: "  metrics:", Ancestor: true},
					{Kind: ExcerptLineKindContext, NewLineNum: 10, Text: "  - resource:", Ancestor: true},
					{Kind: ExcerptLineKindContext, NewLineNum: 11, Text: "      name: cpu", Ancestor: true},
					{
						Kind:       ExcerptLineKindContext,
						NewLineNum: 12,
						Text:       "      target:",
						Parts: []LinePart{
							{Text: "      "},
							{Text: "target:", Matched: true},
						},
					},
					{Kind: ExcerptLineKindContext, NewLineNum: 13, Text: "        averageUtilization: 40"},
					{Kind: ExcerptLineKindContext, NewLineNum: 14, Text: "        type: Utilization"},
					{Kind: ExcerptLineKindOmitted, Omitted: 5, Text: "5 lines omitted"},
					{Kind: ExcerptLineKindContext, NewLineNum: 20, Text: "status:", Ancestor: true},
					{Kind: ExcerptLineKindContext, NewLineNum: 21, Text: "  currentMetrics:", Ancestor: true},
					{Kind: ExcerptLineKindContext, NewLineNum: 22, Text: "  - resource:", Ancestor: true},
					{
						Kind:       ExcerptLineKindContext,
						NewLineNum: 23,
						Text:       "      current:",
						Parts: []LinePart{
							{Text: "      "},
							{Text: "current:", Matched: true},
						},
					},
					{Kind: ExcerptLineKindContext, NewLineNum: 24, Text: "        averageUtilization: 85"},
					{Kind: ExcerptLineKindContext, NewLineNum: 25, Text: "        averageValue: 850m"},
					{Kind: ExcerptLineKindContext, NewLineNum: 26, Text: "      name: cpu", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 3, Text: "3 lines omitted"},
				},
			},
		},
		// Shares a single ancestor header when adjacent sibling fields under spec are selected.
		{
			name: "merges adjacent JSONPath fields cleanly under shared ancestor without duplicate lines",
			yaml: hpaManifestYAML,
			opts: ManifestSliceOptions{
				Paths: []string{
					"$.spec.maxReplicas",
					"$.spec.minReplicas",
				},
			},
			want: &ManifestSliceResult{
				TotalLines: 29,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindOmitted, Omitted: 5, Text: "5 lines omitted"},
					{Kind: ExcerptLineKindContext, NewLineNum: 6, Text: "spec:", Ancestor: true},
					{
						Kind:       ExcerptLineKindContext,
						NewLineNum: 7,
						Text:       "  maxReplicas: 10",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "maxReplicas: 10", Matched: true},
						},
					},
					{
						Kind:       ExcerptLineKindContext,
						NewLineNum: 8,
						Text:       "  minReplicas: 2",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "minReplicas: 2", Matched: true},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 21, Text: "21 lines omitted"},
				},
			},
		},
		// Retains the entire selected subtree without truncating lines.
		{
			name: "retains full selected subtree without line truncation",
			yaml: hpaManifestYAML,
			opts: ManifestSliceOptions{
				Paths: []string{"$.spec"},
			},
			want: &ManifestSliceResult{
				TotalLines: 29,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindOmitted, Omitted: 5, Text: "5 lines omitted"},
					{
						Kind:       ExcerptLineKindContext,
						NewLineNum: 6,
						Text:       "spec:",
						Parts:      []LinePart{{Text: "spec:", Matched: true}},
					},
					{Kind: ExcerptLineKindContext, NewLineNum: 7, Text: "  maxReplicas: 10"},
					{Kind: ExcerptLineKindContext, NewLineNum: 8, Text: "  minReplicas: 2"},
					{Kind: ExcerptLineKindContext, NewLineNum: 9, Text: "  metrics:"},
					{Kind: ExcerptLineKindContext, NewLineNum: 10, Text: "  - resource:"},
					{Kind: ExcerptLineKindContext, NewLineNum: 11, Text: "      name: cpu"},
					{Kind: ExcerptLineKindContext, NewLineNum: 12, Text: "      target:"},
					{Kind: ExcerptLineKindContext, NewLineNum: 13, Text: "        averageUtilization: 40"},
					{Kind: ExcerptLineKindContext, NewLineNum: 14, Text: "        type: Utilization"},
					{Kind: ExcerptLineKindContext, NewLineNum: 15, Text: "    type: Resource"},
					{Kind: ExcerptLineKindContext, NewLineNum: 16, Text: "  scaleTargetRef:"},
					{Kind: ExcerptLineKindContext, NewLineNum: 17, Text: "    apiVersion: apps/v1"},
					{Kind: ExcerptLineKindContext, NewLineNum: 18, Text: "    kind: Deployment"},
					{Kind: ExcerptLineKindContext, NewLineNum: 19, Text: "    name: frontend-web"},
					{Kind: ExcerptLineKindOmitted, Omitted: 10, Text: "10 lines omitted"},
				},
			},
		},
		// Promotes a parent line from ancestor to selected when both child and parent paths are requested.
		{
			name: "highlights exact parent line even when child path two lines below was already registered",
			yaml: hpaManifestYAML,
			opts: ManifestSliceOptions{
				Paths: []string{"$.spec.minReplicas", "$.spec"},
			},
			want: &ManifestSliceResult{
				TotalLines: 29,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindOmitted, Omitted: 5, Text: "5 lines omitted"},
					{
						Kind:       ExcerptLineKindContext,
						NewLineNum: 6,
						Text:       "spec:",
						Parts:      []LinePart{{Text: "spec:", Matched: true}},
					},
					{Kind: ExcerptLineKindContext, NewLineNum: 7, Text: "  maxReplicas: 10"},
					{
						Kind:       ExcerptLineKindContext,
						NewLineNum: 8,
						Text:       "  minReplicas: 2",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "minReplicas: 2", Matched: true},
						},
					},
					{Kind: ExcerptLineKindContext, NewLineNum: 9, Text: "  metrics:"},
					{Kind: ExcerptLineKindContext, NewLineNum: 10, Text: "  - resource:"},
					{Kind: ExcerptLineKindContext, NewLineNum: 11, Text: "      name: cpu"},
					{Kind: ExcerptLineKindContext, NewLineNum: 12, Text: "      target:"},
					{Kind: ExcerptLineKindContext, NewLineNum: 13, Text: "        averageUtilization: 40"},
					{Kind: ExcerptLineKindContext, NewLineNum: 14, Text: "        type: Utilization"},
					{Kind: ExcerptLineKindContext, NewLineNum: 15, Text: "    type: Resource"},
					{Kind: ExcerptLineKindContext, NewLineNum: 16, Text: "  scaleTargetRef:"},
					{Kind: ExcerptLineKindContext, NewLineNum: 17, Text: "    apiVersion: apps/v1"},
					{Kind: ExcerptLineKindContext, NewLineNum: 18, Text: "    kind: Deployment"},
					{Kind: ExcerptLineKindContext, NewLineNum: 19, Text: "    name: frontend-web"},
					{Kind: ExcerptLineKindOmitted, Omitted: 10, Text: "10 lines omitted"},
				},
			},
		},
		// Includes ancestor keys above a sequence mapping item without highlighting the keyless item line.
		{
			name: "renders sequence mapping item with ancestor headers and without line highlight when keyNode is absent",
			yaml: hpaManifestYAML,
			opts: ManifestSliceOptions{
				Paths: []string{"$.spec.metrics[0]"},
			},
			want: &ManifestSliceResult{
				TotalLines: 29,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindOmitted, Omitted: 5, Text: "5 lines omitted"},
					{Kind: ExcerptLineKindContext, NewLineNum: 6, Text: "spec:", Ancestor: true},
					{Kind: ExcerptLineKindContext, NewLineNum: 9, Text: "  metrics:", Ancestor: true},
					{Kind: ExcerptLineKindContext, NewLineNum: 10, Text: "  - resource:"},
					{Kind: ExcerptLineKindContext, NewLineNum: 11, Text: "      name: cpu"},
					{Kind: ExcerptLineKindContext, NewLineNum: 12, Text: "      target:"},
					{Kind: ExcerptLineKindContext, NewLineNum: 13, Text: "        averageUtilization: 40"},
					{Kind: ExcerptLineKindContext, NewLineNum: 14, Text: "        type: Utilization"},
					{Kind: ExcerptLineKindContext, NewLineNum: 15, Text: "    type: Resource"},
					{Kind: ExcerptLineKindOmitted, Omitted: 14, Text: "14 lines omitted"},
				},
			},
		},
		// Emits an omitted band when a trailing filter discriminator is followed by a separate later subtree.
		{
			name: "separates trailing filter discriminator from subsequent subtree with omitted band",
			yaml: hpaManifestYAML,
			opts: ManifestSliceOptions{
				Paths: []string{
					"$.status.currentMetrics[?(@.resource.name=='cpu')].resource.current.averageUtilization",
					"$.status.desiredReplicas",
				},
			},
			want: &ManifestSliceResult{
				TotalLines: 29,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindOmitted, Omitted: 19, Text: "19 lines omitted"},
					{Kind: ExcerptLineKindContext, NewLineNum: 20, Text: "status:", Ancestor: true},
					{Kind: ExcerptLineKindContext, NewLineNum: 21, Text: "  currentMetrics:", Ancestor: true},
					{Kind: ExcerptLineKindContext, NewLineNum: 22, Text: "  - resource:", Ancestor: true},
					{Kind: ExcerptLineKindContext, NewLineNum: 23, Text: "      current:", Ancestor: true},
					{
						Kind:       ExcerptLineKindContext,
						NewLineNum: 24,
						Text:       "        averageUtilization: 85",
						Parts: []LinePart{
							{Text: "        "},
							{Text: "averageUtilization: 85", Matched: true},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 1, Text: "1 line omitted"},
					{Kind: ExcerptLineKindContext, NewLineNum: 26, Text: "      name: cpu", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 lines omitted"},
					{
						Kind:       ExcerptLineKindContext,
						NewLineNum: 29,
						Text:       "  desiredReplicas: 9",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "desiredReplicas: 9", Matched: true},
						},
					},
				},
			},
		},
		// Emits an omitted band after a selected first line (index 0) before a later subtree.
		{
			name: "emits omitted band between line 1 selection and later nested field",
			yaml: hpaManifestYAML,
			opts: ManifestSliceOptions{
				Paths: []string{
					"$.apiVersion",
					"$.spec.maxReplicas",
				},
			},
			want: &ManifestSliceResult{
				TotalLines: 29,
				Lines: []ExcerptLine{
					{
						Kind:       ExcerptLineKindContext,
						NewLineNum: 1,
						Text:       "apiVersion: autoscaling/v2",
						Parts:      []LinePart{{Text: "apiVersion: autoscaling/v2", Matched: true}},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 4, Text: "4 lines omitted"},
					{Kind: ExcerptLineKindContext, NewLineNum: 6, Text: "spec:", Ancestor: true},
					{
						Kind:       ExcerptLineKindContext,
						NewLineNum: 7,
						Text:       "  maxReplicas: 10",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "maxReplicas: 10", Matched: true},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 22, Text: "22 lines omitted"},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SliceManifestBody(tc.yaml, tc.opts)
			if err != nil {
				t.Fatalf("SliceManifestBody() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("SliceManifestBody() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSliceManifestBody_Errors(t *testing.T) {
	const podYAML = `apiVersion: v1
kind: Pod
metadata:
  name: web-1
  namespace: default
spec:
  nodeName: gke-node-1
status:
  phase: Running
`

	t.Run("rejects omitted paths instead of returning implicit leading lines", func(t *testing.T) {
		_, err := SliceManifestBody(podYAML, ManifestSliceOptions{})
		var gotErr *InvalidJSONPathError
		if !errors.As(err, &gotErr) {
			t.Fatalf("SliceManifestBody() err = %T (%v), want *InvalidJSONPathError", err, err)
		}
		want := &InvalidJSONPathError{
			PathIndex: -1,
			Reason:    "paths must contain at least one JSONPath selector",
		}
		if diff := cmp.Diff(want, gotErr); diff != "" {
			t.Errorf("InvalidJSONPathError mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("rejects empty manifest when path cannot match", func(t *testing.T) {
		_, err := SliceManifestBody("", ManifestSliceOptions{
			Paths: []string{"$.metadata.name"},
		})
		var gotErr *SliceQueryNotFoundError
		if !errors.As(err, &gotErr) {
			t.Fatalf("SliceManifestBody() err = %T (%v), want *SliceQueryNotFoundError", err, err)
		}
		if gotErr.Path != "$.metadata.name" {
			t.Errorf("gotErr.Path = %q, want \"$.metadata.name\"", gotErr.Path)
		}
	})

	t.Run("returns SliceQueryNotFoundError with deepest matched prefix keys and YAML preview", func(t *testing.T) {
		_, err := SliceManifestBody(podYAML, ManifestSliceOptions{
			Paths: []string{"$.status.nonExistentField"},
		})
		var gotErr *SliceQueryNotFoundError
		if !errors.As(err, &gotErr) {
			t.Fatalf("SliceManifestBody() err = %T (%v), want *SliceQueryNotFoundError", err, err)
		}
		want := &SliceQueryNotFoundError{
			WindowIndex:   0,
			Path:          "$.status.nonExistentField",
			MatchedPrefix: "$.status",
			AvailableKeys: []string{"phase"},
			TopLevelKeys:  []string{"apiVersion", "kind", "metadata", "spec", "status"},
			Preview: `apiVersion: v1
kind: Pod
metadata:
  name: web-1
  namespace: default
spec:`,
		}
		if diff := cmp.Diff(want, gotErr); diff != "" {
			t.Errorf("SliceQueryNotFoundError mismatch (-want +got):\n%s", diff)
		}
	})
}
