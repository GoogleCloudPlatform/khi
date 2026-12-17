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
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/dpv2policy"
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
	targetPoolToService     cloudlb.ResourceIdentityMap
	vipLeases               k8saudit.IPLeaseHistory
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
			targetPoolInput := coretask.Use(b, cloudlb.TargetPoolToServiceInventoryTaskID.Ref())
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
					targetPoolToService:     targetPoolInput.Get(ctx),
					vipLeases:               ipLeaseInput.Get(ctx),
				}, nil
			}
		},
	)
}

func newSharedInventoryOnlyConsumerTask() coretask.Task[struct{}] {
	return inspectiontaskbase.DefineInspectionTask(
		taskid.NewDefaultImplementationID[struct{}](cloudlb.TaskIDPrefix+"test-shared-only-consumer"),
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[struct{}] {
			_ = coretask.Use(b, k8saudit.IPLeaseHistoryInventoryTaskID.Ref())
			_ = coretask.Use(b, k8scommon.NEGToBackendServiceInventoryTaskID.Ref())
			coretask.After(b, k8saudit.K8sAuditLogParserTailRef)
			return func(context.Context, inspectioncore.InspectionTaskModeType) (struct{}, error) {
				return struct{}{}, nil
			}
		},
	)
}

func newTestSharedInventoryTasks() []coretask.UntypedTask {
	negToBSInventory := inspectiontaskbase.DefineInventoryTask(
		k8scommon.NEGToBackendServiceInventoryTaskID,
		k8scommon.TagNEGToBackendServiceDiscovery,
		func(maps []k8scommon.NEGToBackendServiceMap) (k8scommon.NEGToBackendServiceMap, error) {
			return k8scommon.MergeNEGToBackendServiceMaps(maps...), nil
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

func newDPv2OptionalTestFixtures() (coretask.UntypedTask, coretask.Task[int], dpv2PodLookupQuery) {
	ts := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	dpv2Stub := coretask.DefineConstant(dpv2policy.ListLogEntriesTaskID, []*log.Log{
		mockDPv2IngressLog(ts, "ingress", "tcp", "198.51.100.1", 50000, "app", "web-0"),
	})
	dpv2Consumer := inspectiontaskbase.DefineInspectionTask(
		taskid.NewDefaultImplementationID[int](cloudlb.TaskIDPrefix+"test-dpv2-consumer"),
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[int] {
			dpv2Input := coretask.Use(b, dpv2policy.ListLogEntriesTaskID.Ref())
			return func(ctx context.Context, _ inspectioncore.InspectionTaskModeType) (int, error) {
				return len(dpv2Input.Get(ctx)), nil
			}
		},
	)
	query := dpv2PodLookupQuery{
		clientIP:    "198.51.100.1",
		clientPort:  50000,
		protocol:    "tcp",
		windowStart: ts,
		windowEnd:   ts,
	}
	return dpv2Stub, dpv2Consumer, query
}

// TestModuleRegistersIntoInspectionServer verifies that adding Module to a fresh InspectionTaskServer succeeds.
func TestModuleRegistersIntoInspectionServer(t *testing.T) {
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
}

func TestModuleDAGResolutionAndFeatureGates(t *testing.T) {
	startTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	stubDeps := append(
		newTestSharedInventoryTasks(),
		coretask.DefineConstant(k8scommon.ClusterIdentityTaskID, k8scommon.GoogleCloudClusterIdentity{}),
		coretask.DefineConstant(gcpcommon.APIClientFactoryTaskID, (*googlecloud.ClientFactory)(nil)),
		coretask.DefineConstant(gcpcommon.APIClientCallOptionsInjectorTaskID, (*googlecloud.CallOptionInjector)(nil)),
		coretask.DefineConstant(gcpcommon.InputStartTimeTaskID, startTime),
		coretask.DefineConstant(k8saudit.ManifestGeneratorTaskID, k8saudit.ResourceManifestLogGroupMap{}),
		coretask.DefineConstant(taskid.NewImplementationID(k8saudit.K8sAuditLogParserTailRef, "test"), struct{}{}),
	)

	testCases := []struct {
		desc                 string
		consumer             coretask.UntypedTask
		wantK8sAuditIncluded bool
		wantCAIGraphIncluded bool
		wantCAIVIPIncluded   bool
		wantCAINEGBSIncluded bool
	}{
		// With K8s audit gate and Cloud LB inventories active, all real Module tasks resolve acyclically without requiring InputEndTimeTaskID.
		{
			desc:                 "cloudlb consumer with k8s audit gate enabled",
			consumer:             newModuleConsumerTask(true),
			wantK8sAuditIncluded: true,
			wantCAIGraphIncluded: true,
			wantCAIVIPIncluded:   true,
			wantCAINEGBSIncluded: true,
		},
		// Without K8s audit gate active, Cloud LB resolves acyclically and skips K8s audit discovery while keeping CAI projections active.
		{
			desc:                 "cloudlb consumer without k8s audit gate",
			consumer:             newModuleConsumerTask(false),
			wantK8sAuditIncluded: false,
			wantCAIGraphIncluded: true,
			wantCAIVIPIncluded:   true,
			wantCAINEGBSIncluded: true,
		},
		// Non-LB consumer reading only shared IP lease and NEG-to-BackendService inventories never pulls in CAI tasks when ForwardingRuleToEntryInventoryTaskID is absent.
		{
			desc:                 "shared-inventory-only consumer skips CAI discovery",
			consumer:             newSharedInventoryOnlyConsumerTask(),
			wantK8sAuditIncluded: false,
			wantCAIGraphIncluded: false,
			wantCAIVIPIncluded:   false,
			wantCAINEGBSIncluded: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			available := make([]coretask.UntypedTask, 0, 1+len(Module.Tasks)+len(stubDeps))
			available = append(available, tc.consumer)
			available = append(available, Module.Tasks...)
			available = append(available, stubDeps...)

			resolved, err := coretask.ResolveGraph([]coretask.UntypedTask{tc.consumer}, available, nil)
			if err != nil {
				t.Fatalf("coretask.ResolveGraph() failed: %v", err)
			}

			resolvedIDs := make(map[string]bool)
			for _, task := range resolved.GetAll() {
				resolvedIDs[task.UntypedID().String()] = true
			}
			gotPresence := map[string]bool{
				"k8sAuditFR": resolvedIDs[cloudlb.K8sAuditForwardingRuleDiscoveryTaskID.String()],
				"caiGraph":   resolvedIDs[caiLBGraphTaskID.String()],
				"caiVIP":     resolvedIDs[cloudlb.CAILBVIPDiscoveryTaskID.String()],
				"caiNEGBS":   resolvedIDs[cloudlb.CAINEGToBackendServiceDiscoveryTaskID.String()],
			}
			wantPresence := map[string]bool{
				"k8sAuditFR": tc.wantK8sAuditIncluded,
				"caiGraph":   tc.wantCAIGraphIncluded,
				"caiVIP":     tc.wantCAIVIPIncluded,
				"caiNEGBS":   tc.wantCAINEGBSIncluded,
			}
			if diff := cmp.Diff(wantPresence, gotPresence); diff != "" {
				t.Errorf("resolved task presence diff (-want +got):\n%s", diff)
			}
		})
	}
}

// TestModuleDAGExecutionEndToEnd verifies end-to-end execution combining K8s audit discovery, CAI graph projections, cross-inventory NEG synthesis, and shared inventories.
func TestModuleDAGExecutionEndToEnd(t *testing.T) {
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
    service.kubernetes.io/backend-service: bs-k8s-l4
    networking.gke.io/target-pool: tp-pool-k8s
`),
	}

	caiGraph := newCAIResolvedLBGraph()
	caiGraph.forwardingRuleToEntry["global/fr-cai"] = gwID
	caiGraph.urlMapToEntry["global/um-cai"] = gwID
	caiGraph.targetProxyToEntry["global/tp-cai"] = gwID
	caiGraph.negToService["neg-cai"] = caiSvcID
	k8scommon.AddNEGToBackendService(caiGraph.negToBackendService, "neg-cai", "bs-cai-from-neg")
	caiGraph.backendServiceToService["us-central1/bs-cai-direct"] = caiSvcID
	caiGraph.targetPoolToService["us-central1/tp-pool-cai"] = caiSvcID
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
			Location:    "us-central1-a",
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

	wantMaps := map[string]cloudlb.ResourceIdentityMap{
		"forwardingRules": {"global/fr-k8s": ingID, "global/fr-cai": gwID},
		"urlMaps":         {"global/um-k8s": ingID, "global/um-cai": gwID},
		"targetProxies":   {"global/tp-k8s": ingID, "global/tp-cai": gwID},
		"negToService":    {"neg-k8s": k8sSvcID, "neg-cai": caiSvcID},
		"backendServiceToService": {
			"global/neg-k8s":            k8sSvcID,
			"neg-k8s":                   k8sSvcID,
			"us-central1/bs-k8s-l4":     k8sSvcID,
			"bs-cai-from-neg":           caiSvcID,
			"us-central1/bs-cai-direct": caiSvcID,
		},
		"targetPoolToService": {
			"us-central1/tp-pool-k8s": k8sSvcID,
			"us-central1/tp-pool-cai": caiSvcID,
		},
	}
	gotMaps := map[string]cloudlb.ResourceIdentityMap{
		"forwardingRules":         got.forwardingRules,
		"urlMaps":                 got.urlMaps,
		"targetProxies":           got.targetProxies,
		"negToService":            got.negToService,
		"backendServiceToService": got.backendServiceToService,
		"targetPoolToService":     got.targetPoolToService,
	}
	if diff := cmp.Diff(wantMaps, gotMaps); diff != "" {
		t.Errorf("module inventory maps diff (-want +got):\n%s", diff)
	}
	wantNEGBS := k8scommon.NEGToBackendServiceMap{"neg-k8s": {"neg-k8s"}, "neg-cai": {"bs-cai-from-neg"}}
	if diff := cmp.Diff(wantNEGBS, got.negToBackendService); diff != "" {
		t.Errorf("NEGToBackendServiceInventory diff (-want +got):\n%s", diff)
	}

	lease, err := got.vipLeases.GetResourceLeaseHolderAt("203.0.113.50", leaseTime)
	if err != nil {
		t.Fatalf("GetResourceLeaseHolderAt(203.0.113.50) failed: %v", err)
	}
	if diff := cmp.Diff(gwID, lease.Holder); diff != "" {
		t.Errorf("IPLeaseHistoryInventory VIP holder diff (-want +got):\n%s", diff)
	}
}

// TestL4DPv2OptionalDependency_GraphExcludesDPv2WhenDisabled verifies that resolving dpv2IngressPodIndexTask alone does not pull dpv2policy.ListLogEntriesTaskID into the DAG.
func TestL4DPv2OptionalDependency_GraphExcludesDPv2WhenDisabled(t *testing.T) {
	dpv2Stub, dpv2Consumer, _ := newDPv2OptionalTestFixtures()
	available := []coretask.UntypedTask{dpv2IngressPodIndexTask, dpv2Stub, dpv2Consumer}

	resolved, err := coretask.ResolveGraph([]coretask.UntypedTask{dpv2IngressPodIndexTask}, available, nil)
	if err != nil {
		t.Fatalf("ResolveGraph() failed: %v", err)
	}
	for _, task := range resolved.GetAll() {
		if task.UntypedID().String() == dpv2policy.ListLogEntriesTaskID.String() {
			t.Fatalf("dpv2policy.ListLogEntriesTaskID was pulled into the graph unexpectedly")
		}
	}
}

// TestL4DPv2OptionalDependency_ExecutionModes verifies dpv2IngressPodIndexTask output when DPv2 is absent, in dry run, and active in run mode.
func TestL4DPv2OptionalDependency_ExecutionModes(t *testing.T) {
	testCases := []struct {
		desc        string
		includeDPv2 bool
		mode        inspectioncore.InspectionTaskModeType
		wantPod     *k8saudit.ResourceIdentity
	}{
		// Without a DPv2 consumer in the active graph, the index remains empty in run mode.
		{desc: "run without active DPv2", includeDPv2: false, mode: inspectioncore.TaskModeRun, wantPod: nil},
		// Even with DPv2 active in the graph, dry run skips indexing and returns an empty index.
		{desc: "dry run with active DPv2", includeDPv2: true, mode: inspectioncore.TaskModeDryRun, wantPod: nil},
		// With DPv2 active in run mode, the index serves the matching Pod.
		{desc: "run with active DPv2", includeDPv2: true, mode: inspectioncore.TaskModeRun, wantPod: newPodIdentity("app", "web-0")},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			dpv2Stub, dpv2Consumer, query := newDPv2OptionalTestFixtures()
			root := dpv2IngressPodIndexTask
			deps := []coretask.UntypedTask{dpv2Stub, dpv2Consumer}
			if tc.includeDPv2 {
				root = inspectiontaskbase.DefineInspectionTask(
					taskid.NewDefaultImplementationID[*dpv2IngressPodIndex](cloudlb.TaskIDPrefix+"test-l4-and-dpv2-consumer"),
					func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[*dpv2IngressPodIndex] {
						idxInput := coretask.Use(b, dpv2IngressPodIndexTaskID.Ref())
						dpv2CountInput := coretask.Use(b, dpv2Consumer.ID().Ref())
						return func(ctx context.Context, _ inspectioncore.InspectionTaskModeType) (*dpv2IngressPodIndex, error) {
							if got := dpv2CountInput.Get(ctx); got != 1 {
								t.Errorf("dpv2Consumer count = %d, want 1", got)
							}
							return idxInput.Get(ctx), nil
						}
					},
				)
				deps = append(deps, dpv2IngressPodIndexTask)
			}

			gotIdx, _, err := inspectiontest.RunInspectionTaskWithDependency(inspectiontest.WithDefaultTestInspectionTaskContext(t.Context()), root, deps, tc.mode, map[string]any{})
			if err != nil {
				t.Fatalf("RunInspectionTaskWithDependency() failed: %v", err)
			}
			if diff := cmp.Diff(tc.wantPod, gotIdx.lookupPod(query)); diff != "" {
				t.Errorf("lookupPod() diff (-want +got):\n%s", diff)
			}
		})
	}
}
