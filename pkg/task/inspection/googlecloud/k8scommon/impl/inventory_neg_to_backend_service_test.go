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

func TestMergeNEGToBackendService(t *testing.T) {
	// Inventory merge task delegates to MergeNEGToBackendServiceMaps to union BackendServices per NEG.
	got, err := mergeNEGToBackendService([]k8scommon.NEGToBackendServiceMap{
		{"neg-1": {"bs-b"}},
		{"neg-1": {"bs-a", "bs-b"}},
	})
	if err != nil {
		t.Fatalf("mergeNEGToBackendService() unexpected error: %v", err)
	}
	want := k8scommon.NEGToBackendServiceMap{
		"neg-1": {"bs-a", "bs-b"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("mergeNEGToBackendService() diff (-want +got):\n%s", diff)
	}
}
