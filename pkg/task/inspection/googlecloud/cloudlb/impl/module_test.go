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
	"context"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/model/history/resourceinfo/resourcelease"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

type moduleDAGSnapshot struct {
	forwardingRules         cloudlb.ResourceIdentityMap
	urlMaps                 cloudlb.ResourceIdentityMap
	targetProxies           cloudlb.ResourceIdentityMap
	negToService            cloudlb.ResourceIdentityMap
	negToBackendService     k8scommon.NEGToBackendServiceMap
	backendServiceToService cloudlb.ResourceIdentityMap
	vipLeases               k8saudit.IPLeaseHistory
}

func wantModuleTaskIDs() []string {
	return []string{
		cloudlb.ClusterIdentityTaskID.String(),
		cloudlb.K8sAuditForwardingRuleDiscoveryTaskID.String(),
		cloudlb.K8sAuditURLMapDiscoveryTaskID.String(),
		cloudlb.K8sAuditTargetProxyDiscoveryTaskID.String(),
		cloudlb.K8sAuditNEGToServiceDiscoveryTaskID.String(),
		cloudlb.K8sAuditNEGToBackendServiceDiscoveryTaskID.String(),
		caiLBGraphTaskID.String(),
		cloudlb.CAIForwardingRuleDiscoveryTaskID.String(),
		cloudlb.CAIURLMapDiscoveryTaskID.String(),
		cloudlb.CAITargetProxyDiscoveryTaskID.String(),
		cloudlb.CAINEGToServiceDiscoveryTaskID.String(),
		cloudlb.CAINEGToBackendServiceDiscoveryTaskID.String(),
		cloudlb.CAIBackendServiceToServiceDiscoveryTaskID.String(),
		cloudlb.CAILBVIPDiscoveryTaskID.String(),
		cloudlb.NEGJoinedBackendServiceToServiceDiscoveryTaskID.String(),
		cloudlb.ForwardingRuleToEntryInventoryTaskID.String(),
		cloudlb.URLMapToEntryInventoryTaskID.String(),
		cloudlb.TargetProxyToEntryInventoryTaskID.String(),
		cloudlb.NEGToServiceInventoryTaskID.String(),
		cloudlb.BackendServiceToServiceInventoryTaskID.String(),
	}
}

func newModuleConsumerTask(includeK8sAuditGate bool) coretask.Task[moduleDAGSnapshot] {
	return inspectiontaskbase.DefineInspectionTask(
		taskid.NewDefaultImplementationID[moduleDAGSnapshot](cloudlb.TaskIDPrefix+"test-module-consumer"),
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[moduleDAGSnapshot] {
			frInput := coretask.Use(b, cloudlb.ForwardingRuleToEntryInventoryTaskID.Ref())
			umInput := coretask.Use(b, cloudlb.URLMapToEntryInventoryTaskID.Ref())
			tpInput := coretask.Use(b, cloudlb.TargetProxyToEntryInventoryTaskID.Ref())
			negSvcInput := coretask.Use(b, cloudlb.NEGToServiceInventoryTaskID.Ref())
			negBSInput := coretask.Use(b, k8scommon.NEGToBackendServiceInventoryTaskID.Ref())
			bsSvcInput := coretask.Use(b, cloudlb.BackendServiceToServiceInventoryTaskID.Ref())
			ipLeaseInput := coretask.Use(b, k8saudit.IPLeaseHistoryInventoryTaskID.Ref())
			if includeK8sAuditGate {
				coretask.After(b, k8saudit.K8sAuditLogParserTailRef)
			}
			return func(ctx context.Context, _ inspectioncore.InspectionTaskModeType) (moduleDAGSnapshot, error) {
				return moduleDAGSnapshot{
					forwardingRules:         frInput.Get(ctx),
					urlMaps:                 umInput.Get(ctx),
					targetProxies:           tpInput.Get(ctx),
					negToService:            negSvcInput.Get(ctx),
					negToBackendService:     negBSInput.Get(ctx),
					backendServiceToService: bsSvcInput.Get(ctx),
					vipLeases:               ipLeaseInput.Get(ctx),
				}, nil
			}
		},
	)
}

func newTestSharedInventoryTasks() []coretask.UntypedTask {
	negToBSInventory := inspectiontaskbase.DefineInventoryTask(
		k8scommon.NEGToBackendServiceInventoryTaskID,
		k8scommon.TagNEGToBackendServiceDiscovery,
		func(maps []k8scommon.NEGToBackendServiceMap) (k8scommon.NEGToBackendServiceMap, error) {
			merged := make(k8scommon.NEGToBackendServiceMap)
			for _, m := range maps {
				for k, v := range m {
					merged[k] = v
				}
			}
			return merged, nil
		},
	)
	ipLeaseInventory := inspectiontaskbase.DefineInventoryTask(
		k8saudit.IPLeaseHistoryInventoryTaskID,
		k8saudit.TagIPLeaseHistoryDiscovery,
		func(histories []k8saudit.IPLeaseHistory) (k8saudit.IPLeaseHistory, error) {
			return resourcelease.MergeResourceLeaseHistories(histories...), nil
		},
	)
	return []coretask.UntypedTask{negToBSInventory, ipLeaseInventory}
}

func TestModuleDefinition(t *testing.T) {
	// Module registers under googlecloud/cloudlb with GKE scope and all twenty discovery, synthesis, and inventory tasks.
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
	if diff := cmp.Diff(wantModuleTaskIDs(), gotTaskIDs); diff != "" {
		t.Errorf("Module.Tasks IDs diff (-want +got):\n%s", diff)
	}
}

func TestModuleRegistersIntoInspectionServer(t *testing.T) {
	// Adding Module to a fresh InspectionTaskServer succeeds and exposes every task declared in Module.Tasks.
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

	for _, wantID := range wantModuleTaskIDs() {
		if !registered[wantID] {
			t.Errorf("expected task %q to be registered in server", wantID)
		}
	}
}

func TestModuleDAGResolutionAcyclicity(t *testing.T) {
	startTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	endTime := startTime.Add(time.Hour)

	stubDeps := append(
		newTestSharedInventoryTasks(),
		coretask.DefineConstant(k8scommon.ClusterIdentityTaskID, k8scommon.GoogleCloudClusterIdentity{}),
		coretask.DefineConstant(gcpcommon.APIClientFactoryTaskID, (*googlecloud.ClientFactory)(nil)),
		coretask.DefineConstant(gcpcommon.APIClientCallOptionsInjectorTaskID, (*googlecloud.CallOptionInjector)(nil)),
		coretask.DefineConstant(gcpcommon.InputStartTimeTaskID, startTime),
		coretask.DefineConstant(gcpcommon.InputEndTimeTaskID, endTime),
		coretask.DefineConstant(k8saudit.ManifestGeneratorTaskID, k8saudit.ResourceManifestLogGroupMap{}),
		coretask.DefineConstant(taskid.NewImplementationID(k8saudit.K8sAuditLogParserTailRef, "test"), struct{}{}),
	)

	testCases := []struct {
		desc                 string
		includeK8sAuditGate  bool
		wantK8sAuditIncluded bool
	}{
		// With K8s audit feature gate active, all real Module tasks resolve acyclically including K8s audit and CAI discovery tasks.
		{
			desc:                 "with k8s audit feature gate enabled",
			includeK8sAuditGate:  true,
			wantK8sAuditIncluded: true,
		},
		// Without K8s audit feature gate active, real Module tasks resolve acyclically and skip K8s audit manifest discovery tasks.
		{
			desc:                 "without k8s audit feature gate",
			includeK8sAuditGate:  false,
			wantK8sAuditIncluded: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			consumer := newModuleConsumerTask(tc.includeK8sAuditGate)
			available := make([]coretask.UntypedTask, 0, 1+len(Module.Tasks)+len(stubDeps))
			available = append(available, consumer)
			available = append(available, Module.Tasks...)
			available = append(available, stubDeps...)

			resolved, err := coretask.ResolveGraph([]coretask.UntypedTask{consumer}, available, nil)
			if err != nil {
				t.Fatalf("coretask.ResolveGraph() failed: %v", err)
			}

			resolvedIDs := make(map[string]bool)
			for _, task := range resolved.GetAll() {
				resolvedIDs[task.UntypedID().String()] = true
			}
			if got := resolvedIDs[cloudlb.K8sAuditForwardingRuleDiscoveryTaskID.String()]; got != tc.wantK8sAuditIncluded {
				t.Errorf("K8sAuditForwardingRuleDiscoveryTaskID included = %t, want %t", got, tc.wantK8sAuditIncluded)
			}
			if !resolvedIDs[caiLBGraphTaskID.String()] {
				t.Errorf("expected caiLBGraphTask to be included in resolved DAG")
			}
			if !resolvedIDs[cloudlb.NEGJoinedBackendServiceToServiceDiscoveryTaskID.String()] {
				t.Errorf("expected negJoinedBackendServiceToServiceDiscoveryTask to be included in resolved DAG")
			}
		})
	}
}

func TestModuleDAGExecutionEndToEnd(t *testing.T) {
	// End-to-end execution of Module tasks combines K8s audit discovery, CAI graph projections, cross-inventory NEG synthesis, and shared k8scommon/k8saudit inventories.
	leaseTime := time.Date(2026, 1, 1, 0, 10, 0, 0, time.UTC)
	ingID := &k8saudit.ResourceIdentity{APIVersion: "networking.k8s.io/v1", Kind: "ingress", Namespace: "default", Name: "my-ingress"}
	gwID := &k8saudit.ResourceIdentity{APIVersion: "gateway.networking.k8s.io/v1", Kind: "gateway", Namespace: "default", Name: "my-gateway"}
	k8sSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "k8s-svc"}
	caiSvcID := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "default", Name: "cai-svc"}

	manifests := k8saudit.ResourceManifestLogGroupMap{
		"ingress": buildManifestLogGroup(t, ingID, `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: my-ingress
  namespace: default
  annotations:
    ingress.kubernetes.io/forwarding-rule: fr-k8s
    ingress.kubernetes.io/url-map: um-k8s
    ingress.kubernetes.io/target-proxy: tp-k8s
    ingress.kubernetes.io/backends: '{"neg-k8s":"HEALTHY"}'
`),
		"service": buildManifestLogGroup(t, k8sSvcID, `apiVersion: v1
kind: Service
metadata:
  name: k8s-svc
  namespace: default
  annotations:
    cloud.google.com/neg-status: '{"network_endpoint_groups":{"80":"neg-k8s"}}'
`),
	}

	caiGraph := newCAIResolvedLBGraph()
	caiGraph.forwardingRuleToEntry["fr-cai"] = gwID
	caiGraph.urlMapToEntry["um-cai"] = gwID
	caiGraph.targetProxyToEntry["tp-cai"] = gwID
	caiGraph.negToService["neg-cai"] = caiSvcID
	caiGraph.negToBackendService["neg-cai"] = "bs-cai-from-neg"
	caiGraph.backendServiceToService["bs-cai-direct"] = caiSvcID
	caiGraph.vipLeases.TouchResourceLease("203.0.113.50", leaseTime, gwID)

	deps := make([]coretask.UntypedTask, 0, len(Module.Tasks)+6)
	for _, task := range Module.Tasks {
		if task.UntypedID().String() == caiLBGraphTaskID.String() {
			deps = append(deps, coretask.DefineConstant(caiLBGraphTaskID, caiGraph))
			continue
		}
		deps = append(deps, task)
	}
	deps = append(deps, newTestSharedInventoryTasks()...)
	deps = append(deps,
		coretask.DefineConstant(k8scommon.ClusterIdentityTaskID, k8scommon.GoogleCloudClusterIdentity{
			ProjectID:   "test-project",
			ClusterName: "test-cluster",
			Location:    "us-central1",
		}),
		coretask.DefineConstant(k8saudit.ManifestGeneratorTaskID, manifests),
		coretask.DefineConstant(taskid.NewImplementationID(k8saudit.K8sAuditLogParserTailRef, "test"), struct{}{}),
	)

	consumer := newModuleConsumerTask(true)
	ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	got, _, err := inspectiontest.RunInspectionTaskWithDependency(ctx, consumer, deps, inspectioncore.TaskModeRun, map[string]any{})
	if err != nil {
		t.Fatalf("RunInspectionTaskWithDependency() failed: %v", err)
	}

	wantFR := cloudlb.ResourceIdentityMap{"fr-k8s": ingID, "fr-cai": gwID}
	if diff := cmp.Diff(wantFR, got.forwardingRules); diff != "" {
		t.Errorf("ForwardingRuleToEntryInventory diff (-want +got):\n%s", diff)
	}
	wantUM := cloudlb.ResourceIdentityMap{"um-k8s": ingID, "um-cai": gwID}
	if diff := cmp.Diff(wantUM, got.urlMaps); diff != "" {
		t.Errorf("URLMapToEntryInventory diff (-want +got):\n%s", diff)
	}
	wantTP := cloudlb.ResourceIdentityMap{"tp-k8s": ingID, "tp-cai": gwID}
	if diff := cmp.Diff(wantTP, got.targetProxies); diff != "" {
		t.Errorf("TargetProxyToEntryInventory diff (-want +got):\n%s", diff)
	}
	wantNEGSvc := cloudlb.ResourceIdentityMap{"neg-k8s": k8sSvcID, "neg-cai": caiSvcID}
	if diff := cmp.Diff(wantNEGSvc, got.negToService); diff != "" {
		t.Errorf("NEGToServiceInventory diff (-want +got):\n%s", diff)
	}
	wantNEGBS := k8scommon.NEGToBackendServiceMap{"neg-k8s": "neg-k8s", "neg-cai": "bs-cai-from-neg"}
	if diff := cmp.Diff(wantNEGBS, got.negToBackendService); diff != "" {
		t.Errorf("NEGToBackendServiceInventory diff (-want +got):\n%s", diff)
	}
	wantBSSvc := cloudlb.ResourceIdentityMap{
		"neg-k8s":         k8sSvcID,
		"bs-cai-from-neg": caiSvcID,
		"bs-cai-direct":   caiSvcID,
	}
	if diff := cmp.Diff(wantBSSvc, got.backendServiceToService); diff != "" {
		t.Errorf("BackendServiceToServiceInventory diff (-want +got):\n%s", diff)
	}

	lease, err := got.vipLeases.GetResourceLeaseHolderAt("203.0.113.50", leaseTime)
	if err != nil {
		t.Fatalf("GetResourceLeaseHolderAt(203.0.113.50) failed: %v", err)
	}
	if diff := cmp.Diff(gwID, lease.Holder); diff != "" {
		t.Errorf("IPLeaseHistoryInventory VIP holder diff (-want +got):\n%s", diff)
	}
}
