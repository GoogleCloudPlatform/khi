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

package csm_impl

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestCSMClusterIdentifierTask(t *testing.T) {
	tests := []struct {
		name      string
		inventory k8scommon.NEGToBackendServiceMap
		want      []string
	}{
		{
			name: "single backend",
			inventory: k8scommon.NEGToBackendServiceMap{
				"neg1": {"gsmrsvd-cluster1-neg1"},
			},
			want: []string{"cluster1"},
		},
		{
			name: "multiple backends same cluster",
			inventory: k8scommon.NEGToBackendServiceMap{
				"neg1": {"gsmrsvd-cluster1-neg1"},
				"neg2": {"gsmrsvd-cluster1-neg2"},
			},
			want: []string{"cluster1"},
		},
		{
			name: "multiple clusters",
			inventory: k8scommon.NEGToBackendServiceMap{
				"neg1": {"gsmrsvd-cluster1-neg1", "gsmrsvd-cluster2-neg1"},
				"neg2": {"gsmrsvd-cluster2-neg2"},
			},
			want: []string{"cluster1", "cluster2"},
		},
		{
			name: "no gsmrsvd backends",
			inventory: k8scommon.NEGToBackendServiceMap{
				"neg1": {"other-backend"},
			},
			want: []string{},
		},
		{
			name: "malformed name",
			inventory: k8scommon.NEGToBackendServiceMap{
				"neg1": {"gsmrsvd-clusteronly"},
			},
			want: []string{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			result, _, err := inspectiontest.Run(t, ctx, csmClusterIdentifierTask, inspectioncore.TaskModeRun, map[string]any{},
				tasktest.Given(k8scommon.NEGToBackendServiceInventoryTaskID.Ref(), tc.inventory),
			)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, result, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
				t.Errorf("result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
