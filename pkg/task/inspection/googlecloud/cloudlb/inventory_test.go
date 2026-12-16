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

package cloudlb

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
)

func TestMergeResourceIdentityMaps(t *testing.T) {
	gwA := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "gw-a"}
	gwB := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "gw-b"}
	svcA := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "svc-a"}

	first := ResourceIdentityMap{
		"fr-1":      gwA,
		"fr-shared": gwA,
		"":          gwA,
	}
	second := ResourceIdentityMap{
		"fr-shared": gwB,
		"fr-nil":    nil,
		"fr-1":      nil,
		"fr-2":      svcA,
	}

	testCases := []struct {
		desc   string
		inputs []ResourceIdentityMap
		want   ResourceIdentityMap
	}{
		// Merging no maps returns a non-nil empty ResourceIdentityMap.
		{
			desc:   "no inputs",
			inputs: nil,
			want:   ResourceIdentityMap{},
		},
		// Merging only nil maps returns a non-nil empty ResourceIdentityMap.
		{
			desc:   "nil inputs only",
			inputs: []ResourceIdentityMap{nil, nil},
			want:   ResourceIdentityMap{},
		},
		// Merging multiple maps skips nil maps, empty keys, and nil values while giving later non-nil entries precedence.
		{
			desc:   "merges maps with precedence and ignores invalid entries",
			inputs: []ResourceIdentityMap{nil, first, second, nil},
			want: ResourceIdentityMap{
				"fr-1":      gwA,
				"fr-shared": gwB,
				"fr-2":      svcA,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			got := MergeResourceIdentityMaps(tc.inputs...)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("MergeResourceIdentityMaps() diff (-want +got):\n%s", diff)
			}
		})
	}

	// Mutating the merged map must not mutate any input map.
	t.Run("does not mutate input maps", func(t *testing.T) {
		merged := MergeResourceIdentityMaps(first)
		merged["fr-new"] = gwB
		if _, exists := first["fr-new"]; exists {
			t.Errorf("mutating merged map unexpectedly modified input map")
		}
	})
}

func TestSortedResourceIdentityKeys(t *testing.T) {
	gw := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "my-gateway"}

	testCases := []struct {
		desc  string
		input ResourceIdentityMap
		want  []string
	}{
		// Nil map returns nil.
		{
			desc:  "nil map",
			input: nil,
			want:  nil,
		},
		// Empty non-nil map returns nil.
		{
			desc:  "empty map",
			input: ResourceIdentityMap{},
			want:  nil,
		},
		// Populated map returns keys in lexicographical order.
		{
			desc: "populated map returns sorted keys",
			input: ResourceIdentityMap{
				"fr-z": gw,
				"fr-a": gw,
				"fr-m": gw,
			},
			want: []string{"fr-a", "fr-m", "fr-z"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if diff := cmp.Diff(tc.want, SortedResourceIdentityKeys(tc.input)); diff != "" {
				t.Errorf("SortedResourceIdentityKeys() diff (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFormatScopedResourceKey(t *testing.T) {
	testCases := []struct {
		desc  string
		scope string
		name  string
		want  string
	}{
		// Global scope and name are joined with a slash after trimming whitespace.
		{desc: "global resource", scope: " global ", name: " my-fr ", want: "global/my-fr"},
		// Regional scope and name are joined with a slash.
		{desc: "regional resource", scope: "us-central1", name: "my-rbs", want: "us-central1/my-rbs"},
		// Blank scope returns an empty string instead of a leading slash.
		{desc: "blank scope", scope: "  ", name: "my-fr", want: ""},
		// Blank name returns an empty string instead of a trailing slash.
		{desc: "blank name", scope: "us-central1", name: " ", want: ""},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := FormatScopedResourceKey(tc.scope, tc.name); got != tc.want {
				t.Errorf("FormatScopedResourceKey(%q, %q) = %q, want %q", tc.scope, tc.name, got, tc.want)
			}
		})
	}
}
