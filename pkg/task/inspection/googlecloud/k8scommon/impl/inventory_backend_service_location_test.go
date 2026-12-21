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

package k8scommon_impl

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
)

// TestMergeBackendServiceLocations verifies that merging backend service location maps deduplicates, sorts, and drops empty entries.
func TestMergeBackendServiceLocations(t *testing.T) {
	// Merging multiple location maps deduplicates and sorts locations per BackendService while ignoring empty entries.
	got, err := mergeBackendServiceLocations([]k8scommon.BackendServiceLocationMap{
		{"bs-a": {"us-central1", "global", ""}, "": {"global"}},
		{"bs-a": {"global", "asia-northeast1"}, "bs-b": {"us-central1"}},
	})
	if err != nil {
		t.Fatalf("mergeBackendServiceLocations() error = %v", err)
	}
	want := k8scommon.BackendServiceLocationMap{
		"bs-a": {"asia-northeast1", "global", "us-central1"},
		"bs-b": {"us-central1"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("mergeBackendServiceLocations() diff (-want +got):\n%s", diff)
	}
}
