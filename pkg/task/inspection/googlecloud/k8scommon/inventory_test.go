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

package k8scommon

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestAddNEGToBackendService(t *testing.T) {
	// Adding BackendServices keeps each NEG sorted and deduplicated while ignoring empty names.
	got := make(NEGToBackendServiceMap)
	AddNEGToBackendService(got, "", "bs-ignored")
	AddNEGToBackendService(got, "neg-ignored", "")
	AddNEGToBackendService(got, "neg-1", "bs-c")
	AddNEGToBackendService(got, "neg-1", "bs-a")
	AddNEGToBackendService(got, "neg-1", "bs-b")
	AddNEGToBackendService(got, "neg-1", "bs-a")
	AddNEGToBackendService(got, "neg-2", "bs-only")

	want := NEGToBackendServiceMap{
		"neg-1": {"bs-a", "bs-b", "bs-c"},
		"neg-2": {"bs-only"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("AddNEGToBackendService() diff (-want +got):\n%s", diff)
	}
}

func TestMergeNEGToBackendServiceMaps(t *testing.T) {
	// Merging combines multiple maps (including nil) into a new deduplicated, sorted map without mutating inputs.
	first := NEGToBackendServiceMap{
		"neg-1": {"bs-b", "bs-a"},
		"neg-2": {"bs-only", ""},
	}
	second := NEGToBackendServiceMap{
		"neg-1": {"bs-c", "bs-a"},
		"neg-3": {"bs-z"},
		"":      {"bs-ignored"},
	}

	got := MergeNEGToBackendServiceMaps(nil, first, second)
	want := NEGToBackendServiceMap{
		"neg-1": {"bs-a", "bs-b", "bs-c"},
		"neg-2": {"bs-only"},
		"neg-3": {"bs-z"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("MergeNEGToBackendServiceMaps() diff (-want +got):\n%s", diff)
	}

	wantFirst := NEGToBackendServiceMap{
		"neg-1": {"bs-b", "bs-a"},
		"neg-2": {"bs-only", ""},
	}
	if diff := cmp.Diff(wantFirst, first); diff != "" {
		t.Errorf("MergeNEGToBackendServiceMaps() mutated first input (-want +got):\n%s", diff)
	}
}
