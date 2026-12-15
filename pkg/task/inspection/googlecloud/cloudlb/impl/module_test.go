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

package cloudlb_impl

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

func TestModuleDefinition(t *testing.T) {
	// Module registers under googlecloud/cloudlb with GKE scope and all four topology discovery and inventory tasks.
	if Module.Name != "googlecloud/cloudlb" {
		t.Errorf("Module.Name = %q, want %q", Module.Name, "googlecloud/cloudlb")
	}

	wantScope := coreinspection.Scope{
		inspectioncore.InspectionTypeLabelKeyEnvironment:  "googlecloud",
		inspectioncore.InspectionTypeLabelKeyBasePlatform: "kubernetes",
		gcpcommon.InspectionTypeLabelKeyClusterType:       "gke",
	}
	if diff := cmp.Diff(wantScope, Module.Scope); diff != "" {
		t.Errorf("Module.Scope diff (-want +got):\n%s", diff)
	}

	gotTaskIDs := make([]string, 0, len(Module.Tasks))
	for _, task := range Module.Tasks {
		gotTaskIDs = append(gotTaskIDs, task.UntypedID().String())
	}
	wantTaskIDs := []string{
		cloudlb.ClusterIdentityTaskID.String(),
		cloudlb.K8sAuditLBTopologyDiscoveryTaskID.String(),
		cloudlb.CAILBTopologyDiscoveryTaskID.String(),
		cloudlb.LBTopologyInventoryTaskID.String(),
	}
	if diff := cmp.Diff(wantTaskIDs, gotTaskIDs); diff != "" {
		t.Errorf("Module.Tasks IDs diff (-want +got):\n%s", diff)
	}
}

func TestModuleRegistersIntoInspectionServer(t *testing.T) {
	// Adding Module to a fresh InspectionTaskServer succeeds and exposes all four tasks.
	ioConfig, err := inspectioncore.NewIOConfigForTest()
	if err != nil {
		t.Fatalf("NewIOConfigForTest() failed: %v", err)
	}
	server, err := coreinspection.NewServer(ioConfig)
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	if err := server.AddModules(Module); err != nil {
		t.Fatalf("server.AddModules(Module) failed: %v", err)
	}

	registered := make(map[string]bool)
	for _, task := range server.GetAllRegisteredTasks() {
		registered[task.UntypedID().String()] = true
	}

	for _, wantID := range []string{
		cloudlb.ClusterIdentityTaskID.String(),
		cloudlb.K8sAuditLBTopologyDiscoveryTaskID.String(),
		cloudlb.CAILBTopologyDiscoveryTaskID.String(),
		cloudlb.LBTopologyInventoryTaskID.String(),
	} {
		if !registered[wantID] {
			t.Errorf("expected task %q to be registered in server", wantID)
		}
	}
}
