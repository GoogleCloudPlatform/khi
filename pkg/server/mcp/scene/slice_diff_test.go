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

	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

// TestSliceUnifiedDiff verifies JSONPath diff slicing includes ancestor headers, filter context lines, and replacement pairing without truncation.
func TestSliceUnifiedDiff(t *testing.T) {
	oldNodeManifest := `apiVersion: v1
kind: Node
metadata:
  name: gke-node-1
spec:
  podCIDR: 10.0.0.0/24
  providerID: gce://proj/zone/node-1
  unschedulable: false
status:
  conditions:
  - reason: NoDiskPressure
    status: "False"
    type: DiskPressure
  - lastTransitionTime: "09:00:00Z"
    message: sufficient memory
    reason: KubeletHasSufficientMem
    status: "False"
    type: MemoryPressure
  - sep01: v
  - sep02: v
  - sep03: v
  - sep04: v
  - sep05: v
  - sep06: v
  - sep07: v
  - sep08: v
  - readyHeader: node-ready
    reason: KubeletReady
    status: "True"
    type: Ready
  tail01: a
  tail02: a
  tail03: a
  tail04: a
  tail05: a
  tail06: a
  tail07: a
  allocatable:
    memory: 8Gi
`

	newNodeManifest := `apiVersion: v1
kind: Node
metadata:
  name: gke-node-1
spec:
  podCIDR: 10.0.0.0/24
  providerID: gce://proj/zone/node-1
  unschedulable: false
status:
  conditions:
  - reason: NoDiskPressure
    status: "False"
    type: DiskPressure
  - lastTransitionTime: "09:00:00Z"
    message: sufficient memory
    reason: KubeletHasSufficientMem
    status: "True"
    type: MemoryPressure
  - sep01: v
  - sep02: v
  - sep03: v
  - sep04: v
  - sep05: v
  - sep06: v
  - sep07: v
  - sep08: v
  - readyHeader: node-ready
    reason: KubeletNotReady
    status: "False"
    type: Ready
  tail01: a
  tail02: a
  tail03: a
  tail04: a
  tail05: a
  tail06: a
  tail07: a
  allocatable:
    memory: 4Gi
`

	initialManifest := `apiVersion: v1
kind: Endpoints
metadata:
  name: frontend-svc
subsets:
- addresses:
  - ip: 10.0.1.5
    nodeName: gke-node-1
    ready: true
  - ip: 10.0.1.6
  targetRef:
    kind: Pod
    name: frontend-pod-2
  ports:
  - port: 80
`

	testCases := []struct {
		name              string
		oldText           string
		newText           string
		isInitialRevision bool
		opts              DiffSliceOptions
		want              *DiffSliceResult
	}{
		// Retains shared status and conditions ancestors once across two disjoint condition subtrees while preserving omitted gap labels.
		{
			name:    "slices two disjoint condition subtrees via JSONPath filter preserving paired deletions and unchanged vs diff gaps",
			oldText: oldNodeManifest,
			newText: newNodeManifest,
			opts: DiffSliceOptions{
				Paths: []string{
					"$.status.conditions[?(@.type=='MemoryPressure')]",
					"$.status.conditions[?(@.type=='Ready')]",
				},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Added: 4, Deleted: 4},
				TotalDiffLines: 23,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindContext, OldLineNum: 9, NewLineNum: 9, Text: "status:", Ancestor: true},
					{Kind: ExcerptLineKindContext, OldLineNum: 10, NewLineNum: 10, Text: "  conditions:", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 3, Text: "3 unchanged lines omitted"},
					{Kind: ExcerptLineKindContext, OldLineNum: 14, NewLineNum: 14, Text: `  - lastTransitionTime: "09:00:00Z"`},
					{Kind: ExcerptLineKindContext, OldLineNum: 15, NewLineNum: 15, Text: "    message: sufficient memory"},
					{Kind: ExcerptLineKindContext, OldLineNum: 16, NewLineNum: 16, Text: "    reason: KubeletHasSufficientMem"},
					{Kind: ExcerptLineKindDeleted, OldLineNum: 17, Text: `    status: "False"`},
					{Kind: ExcerptLineKindAdded, NewLineNum: 17, Text: `    status: "True"`},
					{
						Kind:       ExcerptLineKindContext,
						OldLineNum: 18,
						NewLineNum: 18,
						Text:       "    type: MemoryPressure",
						Parts: []LinePart{
							{Text: "    "},
							{Text: "type: MemoryPressure", Matched: true},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 8, Text: "8 unchanged lines omitted"},
					{Kind: ExcerptLineKindContext, OldLineNum: 27, NewLineNum: 27, Text: "  - readyHeader: node-ready"},
					{Kind: ExcerptLineKindDeleted, OldLineNum: 28, Text: "    reason: KubeletReady"},
					{Kind: ExcerptLineKindDeleted, OldLineNum: 29, Text: `    status: "True"`},
					{Kind: ExcerptLineKindAdded, NewLineNum: 28, Text: "    reason: KubeletNotReady"},
					{Kind: ExcerptLineKindAdded, NewLineNum: 29, Text: `    status: "False"`},
					{
						Kind:       ExcerptLineKindContext,
						OldLineNum: 30,
						NewLineNum: 30,
						Text:       "    type: Ready",
						Parts: []LinePart{
							{Text: "    "},
							{Text: "type: Ready", Matched: true},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 5, Text: "5 diff lines omitted"},
				},
			},
		},
		// Includes spec, status, conditions, sequence item start, and trailing type filter context while suppressing omitted bands between leading ancestors.
		{
			name:    "combines unchanged spec field and changed status field in a single diff card",
			oldText: oldNodeManifest,
			newText: newNodeManifest,
			opts: DiffSliceOptions{
				Paths: []string{
					"$.spec.podCIDR",
					"$.status.conditions[?(@.type=='Ready')].reason",
				},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Added: 4, Deleted: 4},
				TotalDiffLines: 23,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindContext, OldLineNum: 5, NewLineNum: 5, Text: "spec:", Ancestor: true},
					{
						Kind:       ExcerptLineKindContext,
						OldLineNum: 6,
						NewLineNum: 6,
						Text:       "  podCIDR: 10.0.0.0/24",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "podCIDR: 10.0.0.0/24", Matched: true},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 unchanged lines omitted"},
					{Kind: ExcerptLineKindContext, OldLineNum: 9, NewLineNum: 9, Text: "status:", Ancestor: true},
					{Kind: ExcerptLineKindContext, OldLineNum: 10, NewLineNum: 10, Text: "  conditions:", Ancestor: true},
					{Kind: ExcerptLineKindContext, OldLineNum: 27, NewLineNum: 27, Text: "  - readyHeader: node-ready", Ancestor: true},
					{
						Kind:       ExcerptLineKindDeleted,
						OldLineNum: 28,
						Text:       "    reason: KubeletReady",
						Parts: []LinePart{
							{Text: "    "},
							{Text: "reason: KubeletReady", Matched: true},
						},
					},
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 28,
						Text:       "    reason: KubeletNotReady",
						Parts: []LinePart{
							{Text: "    "},
							{Text: "reason: KubeletNotReady", Matched: true},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
					{Kind: ExcerptLineKindContext, OldLineNum: 30, NewLineNum: 30, Text: "    type: Ready", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 5, Text: "5 diff lines omitted"},
				},
			},
		},
		// Retains spec ancestor above paired deletion and addition while folding unselected sibling changes inside the replacement block.
		{
			name: "keeps paired deletion and addition adjacent inside a multi-line replacement block",
			oldText: `spec:
  minReplicas: 1
  replicas: 2
  maxReplicas: 5
`,
			newText: `spec:
  minReplicas: 2
  replicas: 4
  maxReplicas: 10
`,
			opts: DiffSliceOptions{
				Paths: []string{"$.spec.replicas"},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Added: 3, Deleted: 3},
				TotalDiffLines: 7,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindContext, OldLineNum: 1, NewLineNum: 1, Text: "spec:", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
					{
						Kind:       ExcerptLineKindDeleted,
						OldLineNum: 3,
						Text:       "  replicas: 2",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "replicas: 2", Matched: true},
						},
					},
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 3,
						Text:       "  replicas: 4",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "replicas: 4", Matched: true},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
				},
			},
		},
		// Includes added ancestor headers for nested sequence and mapping paths on an initial revision.
		{
			name:              "initial revision slices multiple JSONPath subtrees across full added manifest",
			oldText:           "ignored",
			newText:           initialManifest,
			isInitialRevision: true,
			opts: DiffSliceOptions{
				Paths: []string{
					"$.subsets[0].addresses[0].ready",
					"$.subsets[0].targetRef",
				},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Added: 15},
				TotalDiffLines: 15,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindOmitted, Omitted: 4, Text: "4 diff lines omitted"},
					{Kind: ExcerptLineKindAdded, NewLineNum: 5, Text: "subsets:", Ancestor: true},
					{Kind: ExcerptLineKindAdded, NewLineNum: 6, Text: "- addresses:", Ancestor: true},
					{Kind: ExcerptLineKindAdded, NewLineNum: 7, Text: "  - ip: 10.0.1.5", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 1, Text: "1 diff line omitted"},
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 9,
						Text:       "    ready: true",
						Parts: []LinePart{
							{Text: "    "},
							{Text: "ready: true", Matched: true},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 1, Text: "1 diff line omitted"},
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 11,
						Text:       "  targetRef:",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "targetRef:", Matched: true},
						},
					},
					{Kind: ExcerptLineKindAdded, NewLineNum: 12, Text: "    kind: Pod"},
					{Kind: ExcerptLineKindAdded, NewLineNum: 13, Text: "    name: frontend-pod-2"},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
				},
			},
		},
		// Retains spec ancestor above multiple grouped replacement pairs while folding unselected changes between pairs.
		{
			name: "groups multiple selected replacement pairs while folding interior unselected changes",
			oldText: `spec:
  a: 1
  b: 2
  c: 3
  d: 4
  e: 5
`,
			newText: `spec:
  a: 10
  b: 20
  c: 30
  d: 40
  e: 50
`,
			opts: DiffSliceOptions{
				Paths: []string{"$.spec.b", "$.spec.d"},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Added: 5, Deleted: 5},
				TotalDiffLines: 11,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindContext, OldLineNum: 1, NewLineNum: 1, Text: "spec:", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
					{
						Kind:       ExcerptLineKindDeleted,
						OldLineNum: 3,
						Text:       "  b: 2",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "b: 2", Matched: true},
						},
					},
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 3,
						Text:       "  b: 20",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "b: 20", Matched: true},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
					{
						Kind:       ExcerptLineKindDeleted,
						OldLineNum: 5,
						Text:       "  d: 4",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "d: 4", Matched: true},
						},
					},
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 5,
						Text:       "  d: 40",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "d: 40", Matched: true},
						},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SliceUnifiedDiff(tc.oldText, tc.newText, tc.isInitialRevision, tc.opts)
			if err != nil {
				t.Fatalf("SliceUnifiedDiff() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("SliceUnifiedDiff() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestSliceUnifiedDiff_GapAndBoundarySlices verifies ancestor retention and gap omission behavior across one-sided matches, swapped lists, middle hunks, and pure deletions.
func TestSliceUnifiedDiff_GapAndBoundarySlices(t *testing.T) {
	testCases := []struct {
		name    string
		oldText string
		newText string
		opts    DiffSliceOptions
		want    *DiffSliceResult
	}{
		// Retains the deleted oldOnly ancestor above the matched equal child when the path only exists in the old document.
		{
			name: "selects equal context line when path matches only old document and uses old highlight",
			oldText: `oldOnly:
  shared: same
`,
			newText: `newOnly:
  shared: same
`,
			opts: DiffSliceOptions{
				Paths: []string{"$.oldOnly.shared"},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Added: 1, Deleted: 1},
				TotalDiffLines: 3,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindDeleted, OldLineNum: 1, Text: "oldOnly:", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 1, Text: "1 diff line omitted"},
					{
						Kind:       ExcerptLineKindContext,
						OldLineNum: 2,
						NewLineNum: 2,
						Text:       "  shared: same",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "shared: same", Matched: true},
						},
					},
				},
			},
		},
		// Retains the added newOnly ancestor above the matched equal child when the path only exists in the new document.
		{
			name: "selects equal context line when path matches only new document",
			oldText: `oldOnly:
  shared: same
`,
			newText: `newOnly:
  shared: same
`,
			opts: DiffSliceOptions{
				Paths: []string{"$.newOnly.shared"},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Added: 1, Deleted: 1},
				TotalDiffLines: 3,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindOmitted, Omitted: 1, Text: "1 diff line omitted"},
					{Kind: ExcerptLineKindAdded, NewLineNum: 1, Text: "newOnly:", Ancestor: true},
					{
						Kind:       ExcerptLineKindContext,
						OldLineNum: 2,
						NewLineNum: 2,
						Text:       "  shared: same",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "shared: same", Matched: true},
						},
					},
				},
			},
		},
		// Retains the items ancestor above the deleted item while excluding equal lines misaligned across swapped indices.
		{
			name: "excludes equal line aligned across swapped list indices unless selected in both",
			oldText: `items:
- k: first
- k: second
`,
			newText: `items:
- k: second
- k: first
`,
			opts: DiffSliceOptions{
				Paths: []string{"$.items[0]"},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Added: 1, Deleted: 1},
				TotalDiffLines: 4,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindContext, OldLineNum: 1, NewLineNum: 1, Text: "items:", Ancestor: true},
					{Kind: ExcerptLineKindDeleted, OldLineNum: 2, Text: "- k: first"},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
				},
			},
		},
		{
			name: "renders both unchanged and diff omitted placeholders when gap skips an entire middle hunk",
			oldText: `b: 2
c: 3
d: 4
e: 5
f: 6
g: 7
h: 8
i: 9
j: 10
k: 11
l: 12
m: 13
n: 14
o: 15
p: 16
q: 17
r: 18
`,
			newText: `a: 1
b: 2
c: 3
d: 4
e: 5
f: 6
g: 7
h: 8
i: 9
j: 10_mod
k: 11
l: 12
m: 13
n: 14
o: 15
p: 16
q: 17
r: 18
s: 19
`,
			opts: DiffSliceOptions{
				Paths: []string{"$.a", "$.s"},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Added: 3, Deleted: 1},
				TotalDiffLines: 16,
				Lines: []ExcerptLine{
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 1,
						Text:       "a: 1",
						Parts:      []LinePart{{Text: "a: 1", Matched: true}},
					},
					{Kind: ExcerptLineKindOmitted, Omitted: 5, Text: "5 unchanged lines omitted"},
					{Kind: ExcerptLineKindOmitted, Omitted: 8, Text: "8 diff lines omitted"},
					{Kind: ExcerptLineKindOmitted, Omitted: 5, Text: "5 unchanged lines omitted"},
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 19,
						Text:       "s: 19",
						Parts:      []LinePart{{Text: "s: 19", Matched: true}},
					},
				},
			},
		},
		// Retains the spec ancestor with an unchanged gap above a pure deletion at the end of the diff.
		{
			name: "slices pure deletion block at end of diff",
			oldText: `metadata:
  name: web-1
spec:
  replicas: 2
  deprecated: true
`,
			newText: `metadata:
  name: web-1
spec:
  replicas: 2
`,
			opts: DiffSliceOptions{
				Paths: []string{"$.spec.deprecated"},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Deleted: 1},
				TotalDiffLines: 4,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindContext, OldLineNum: 3, NewLineNum: 3, Text: "spec:", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 1, Text: "1 unchanged line omitted"},
					{
						Kind:       ExcerptLineKindDeleted,
						OldLineNum: 5,
						Text:       "  deprecated: true",
						Parts: []LinePart{
							{Text: "  "},
							{Text: "deprecated: true", Matched: true},
						},
					},
				},
			},
		},
		{
			name: "slices full diff starting at index 0 through end of ops",
			oldText: `a: 1
b: 2
`,
			newText: `a: 10
b: 20
`,
			opts: DiffSliceOptions{
				Paths: []string{"$.*"},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Added: 2, Deleted: 2},
				TotalDiffLines: 4,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindDeleted, OldLineNum: 1, Text: "a: 1", Parts: []LinePart{{Text: "a: 1", Matched: true}}},
					{Kind: ExcerptLineKindDeleted, OldLineNum: 2, Text: "b: 2", Parts: []LinePart{{Text: "b: 2", Matched: true}}},
					{Kind: ExcerptLineKindAdded, NewLineNum: 1, Text: "a: 10", Parts: []LinePart{{Text: "a: 10", Matched: true}}},
					{Kind: ExcerptLineKindAdded, NewLineNum: 2, Text: "b: 20", Parts: []LinePart{{Text: "b: 20", Matched: true}}},
				},
			},
		},
		// Pairs both a changed sequence-item header ancestor and a changed selected field while folding an unselected sibling change in between.
		{
			name: "pairs changed sequence-item ancestor and selected field across an unselected sibling diff",
			oldText: `conditions:
- message: old-msg
  other: old-other
  status: "False"
  type: Ready
`,
			newText: `conditions:
- message: new-msg
  other: new-other
  status: "True"
  type: Ready
`,
			opts: DiffSliceOptions{
				Paths: []string{"$.conditions[?(@.type=='Ready')].status"},
			},
			want: &DiffSliceResult{
				Changes:        workbench.LineChangeCount{Added: 3, Deleted: 3},
				TotalDiffLines: 8,
				Lines: []ExcerptLine{
					{Kind: ExcerptLineKindContext, OldLineNum: 1, NewLineNum: 1, Text: "conditions:", Ancestor: true},
					{Kind: ExcerptLineKindDeleted, OldLineNum: 2, Text: "- message: old-msg", Ancestor: true},
					{Kind: ExcerptLineKindAdded, NewLineNum: 2, Text: "- message: new-msg", Ancestor: true},
					{Kind: ExcerptLineKindOmitted, Omitted: 2, Text: "2 diff lines omitted"},
					{
						Kind:       ExcerptLineKindDeleted,
						OldLineNum: 4,
						Text:       `  status: "False"`,
						Parts: []LinePart{
							{Text: "  "},
							{Text: `status: "False"`, Matched: true},
						},
					},
					{
						Kind:       ExcerptLineKindAdded,
						NewLineNum: 4,
						Text:       `  status: "True"`,
						Parts: []LinePart{
							{Text: "  "},
							{Text: `status: "True"`, Matched: true},
						},
					},
					{Kind: ExcerptLineKindContext, OldLineNum: 5, NewLineNum: 5, Text: "  type: Ready", Ancestor: true},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SliceUnifiedDiff(tc.oldText, tc.newText, false, tc.opts)
			if err != nil {
				t.Fatalf("SliceUnifiedDiff() unexpected error = %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("SliceUnifiedDiff() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSliceUnifiedDiff_Errors(t *testing.T) {
	oldYAML := `apiVersion: v1
kind: Pod
metadata:
  name: untouched-pod
status:
  phase: Pending
`
	newYAML := `apiVersion: v1
kind: Pod
metadata:
  name: untouched-pod
status:
  phase: Running
`

	t.Run("rejects omitted paths instead of falling back to implicit leading lines", func(t *testing.T) {
		_, err := SliceUnifiedDiff(oldYAML, newYAML, false, DiffSliceOptions{})
		var gotErr *InvalidJSONPathError
		if !errors.As(err, &gotErr) {
			t.Fatalf("SliceUnifiedDiff() err = %T (%v), want *InvalidJSONPathError", err, err)
		}
		want := &InvalidJSONPathError{
			PathIndex: -1,
			Reason:    "paths must contain at least one JSONPath selector",
		}
		if diff := cmp.Diff(want, gotErr); diff != "" {
			t.Errorf("InvalidJSONPathError mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("rejects invalid JSONPath syntax", func(t *testing.T) {
		_, err := SliceUnifiedDiff(oldYAML, newYAML, false, DiffSliceOptions{
			Paths: []string{"$.status["},
		})
		var gotErr *InvalidJSONPathError
		if !errors.As(err, &gotErr) {
			t.Fatalf("SliceUnifiedDiff() err = %T (%v), want *InvalidJSONPathError", err, err)
		}
		if gotErr.PathIndex != 0 {
			t.Errorf("PathIndex = %d, want 0", gotErr.PathIndex)
		}
	})

	t.Run("returns SliceQueryNotFoundError with deepest matched prefix keys and diff preview", func(t *testing.T) {
		_, err := SliceUnifiedDiff(oldYAML, newYAML, false, DiffSliceOptions{
			Paths: []string{"$.status.podIP"},
		})
		var gotErr *SliceQueryNotFoundError
		if !errors.As(err, &gotErr) {
			t.Fatalf("SliceUnifiedDiff() err = %T (%v), want *SliceQueryNotFoundError", err, err)
		}
		want := &SliceQueryNotFoundError{
			WindowIndex:   0,
			Path:          "$.status.podIP",
			MatchedPrefix: "$.status",
			AvailableKeys: []string{"phase"},
			TopLevelKeys:  []string{"status"},
			Preview: `-  phase: Pending
+  phase: Running`,
		}
		if diff := cmp.Diff(want, gotErr); diff != "" {
			t.Errorf("SliceQueryNotFoundError mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("returns empty resource diff preview when both old and new texts are empty", func(t *testing.T) {
		_, err := SliceUnifiedDiff("", "", false, DiffSliceOptions{
			Paths: []string{"$.status"},
		})
		var gotErr *SliceQueryNotFoundError
		if !errors.As(err, &gotErr) {
			t.Fatalf("SliceUnifiedDiff() err = %T (%v), want *SliceQueryNotFoundError", err, err)
		}
		want := &SliceQueryNotFoundError{
			WindowIndex: 0,
			Path:        "$.status",
			Preview:     "(empty resource diff)",
		}
		if diff := cmp.Diff(want, gotErr); diff != "" {
			t.Errorf("SliceQueryNotFoundError mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("returns no manifest changes preview when old and new texts are identical", func(t *testing.T) {
		_, err := SliceUnifiedDiff(oldYAML, oldYAML, false, DiffSliceOptions{
			Paths: []string{"$.status.missing"},
		})
		var gotErr *SliceQueryNotFoundError
		if !errors.As(err, &gotErr) {
			t.Fatalf("SliceUnifiedDiff() err = %T (%v), want *SliceQueryNotFoundError", err, err)
		}
		want := &SliceQueryNotFoundError{
			WindowIndex:   0,
			Path:          "$.status.missing",
			MatchedPrefix: "$.status",
			AvailableKeys: []string{"phase"},
			TopLevelKeys:  []string{"apiVersion", "kind", "metadata", "status"},
			Preview:       "(no manifest changes outside metadata.managedFields)",
		}
		if diff := cmp.Diff(want, gotErr); diff != "" {
			t.Errorf("SliceQueryNotFoundError mismatch (-want +got):\n%s", diff)
		}
	})
}
