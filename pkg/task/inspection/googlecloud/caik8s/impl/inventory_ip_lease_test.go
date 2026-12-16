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

package caik8s_impl

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/caik8s"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

type caiLeaseFixture struct {
	assetName   string
	assetType   string
	kind        string
	namespace   string
	name        string
	windowStart time.Time
	windowEnd   time.Time
	deleted     bool
	status      map[string]any
}

func newCAILeaseSnapshotLog(t *testing.T, generator *id.Generator, fixture caiLeaseFixture) *log.Log {
	t.Helper()
	metadata := map[string]any{"name": fixture.name}
	if fixture.namespace != "" {
		metadata["namespace"] = fixture.namespace
	}
	window := map[string]any{}
	if !fixture.windowStart.IsZero() {
		window["startTime"] = fixture.windowStart.Format(time.RFC3339Nano)
	}
	if !fixture.windowEnd.IsZero() {
		window["endTime"] = fixture.windowEnd.Format(time.RFC3339Nano)
	}
	return newLogFromMap(t, generator, fixture.windowStart, map[string]any{
		"window":  window,
		"deleted": fixture.deleted,
		"asset": map[string]any{
			"name":      fixture.assetName,
			"assetType": fixture.assetType,
			"resource": map[string]any{
				"data": map[string]any{
					"apiVersion": "v1",
					"kind":       fixture.kind,
					"metadata":   metadata,
					"status":     fixture.status,
				},
			},
		},
	})
}

// TestIPLeaseHistoryDiscoveryTaskDryRun verifies that DryRun returns a nil IP lease history without processing snapshots.
func TestIPLeaseHistoryDiscoveryTaskDryRun(t *testing.T) {
	startTime := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	got, _, err := inspectiontest.Run(t, ctx, ipLeaseHistoryDiscoveryTask, inspectioncore.TaskModeDryRun, map[string]any{},
		tasktest.Given(caik8s.ClusterResourceTaskIDs.RawLog.Ref(), []*log.Log{}),
		tasktest.Given(gcpcommon.InputStartTimeTaskID.Ref(), startTime),
	)
	if err != nil {
		t.Fatalf("ipLeaseHistoryDiscoveryTask DryRun failed: %v", err)
	}
	if got != nil {
		t.Fatalf("DryRun returned %v, want nil", got)
	}
}

// TestIPLeaseHistoryDiscoveryTaskRun verifies that active Pod, Node, and Service snapshots populate initial IP leases while inactive, deleted, and non-Running snapshots are ignored.
func TestIPLeaseHistoryDiscoveryTaskRun(t *testing.T) {
	startTime := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	beforeStart := startTime.Add(-15 * time.Minute)
	afterStart := startTime.Add(5 * time.Minute)
	generator := id.NewGenerator()

	rawLogs := []*log.Log{
		newCAILeaseSnapshotLog(t, generator, caiLeaseFixture{
			assetName:   "//container.googleapis.com/projects/test-project/locations/us-central1/clusters/test-cluster/k8s/namespaces/app/pods/web-0",
			assetType:   "k8s.io/Pod",
			kind:        "Pod",
			namespace:   "app",
			name:        "web-0",
			windowStart: beforeStart,
			status: map[string]any{
				"phase":  "Running",
				"podIP":  "10.0.1.10",
				"podIPs": []any{map[string]any{"ip": "10.0.1.10"}, map[string]any{"ip": "fd00::10"}},
			},
		}),
		newCAILeaseSnapshotLog(t, generator, caiLeaseFixture{
			assetName:   "//container.googleapis.com/projects/test-project/locations/us-central1/clusters/test-cluster/k8s/namespaces/app/pods/pending-0",
			assetType:   "k8s.io/Pod",
			kind:        "Pod",
			namespace:   "app",
			name:        "pending-0",
			windowStart: beforeStart,
			status:      map[string]any{"phase": "Pending", "podIP": "10.0.1.11"},
		}),
		newCAILeaseSnapshotLog(t, generator, caiLeaseFixture{
			assetName:   "//container.googleapis.com/projects/test-project/locations/us-central1/clusters/test-cluster/k8s/namespaces/app/pods/deleted-0",
			assetType:   "k8s.io/Pod",
			kind:        "Pod",
			namespace:   "app",
			name:        "deleted-0",
			windowStart: beforeStart,
			deleted:     true,
			status:      map[string]any{"phase": "Running", "podIP": "10.0.1.12"},
		}),
		newCAILeaseSnapshotLog(t, generator, caiLeaseFixture{
			assetName:   "//container.googleapis.com/projects/test-project/locations/us-central1/clusters/test-cluster/k8s/namespaces/app/pods/expired-0",
			assetType:   "k8s.io/Pod",
			kind:        "Pod",
			namespace:   "app",
			name:        "expired-0",
			windowStart: beforeStart,
			windowEnd:   startTime.Add(-1 * time.Minute),
			status:      map[string]any{"phase": "Running", "podIP": "10.0.1.13"},
		}),
		newCAILeaseSnapshotLog(t, generator, caiLeaseFixture{
			assetName:   "//container.googleapis.com/projects/test-project/locations/us-central1/clusters/test-cluster/k8s/nodes/node-a",
			assetType:   "k8s.io/Node",
			kind:        "Node",
			name:        "node-a",
			windowStart: beforeStart,
			status: map[string]any{
				"addresses": []any{
					map[string]any{"type": "InternalIP", "address": "10.0.0.4"},
					map[string]any{"type": "ExternalIP", "address": "203.0.113.4"},
				},
			},
		}),
		newCAILeaseSnapshotLog(t, generator, caiLeaseFixture{
			assetName:   "//container.googleapis.com/projects/test-project/locations/us-central1/clusters/test-cluster/k8s/namespaces/app/services/web-lb",
			assetType:   "k8s.io/Service",
			kind:        "Service",
			namespace:   "app",
			name:        "web-lb",
			windowStart: beforeStart,
			status: map[string]any{
				"loadBalancer": map[string]any{
					"ingress": []any{map[string]any{"ip": "198.51.100.20"}},
				},
			},
		}),
	}

	ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	got, _, err := inspectiontest.Run(t, ctx, ipLeaseHistoryDiscoveryTask, inspectioncore.TaskModeRun, map[string]any{},
		tasktest.Given(caik8s.ClusterResourceTaskIDs.RawLog.Ref(), rawLogs),
		tasktest.Given(gcpcommon.InputStartTimeTaskID.Ref(), startTime),
	)
	if err != nil {
		t.Fatalf("ipLeaseHistoryDiscoveryTask Run failed: %v", err)
	}

	wantPod := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "pod", Namespace: "app", Name: "web-0"}
	wantNode := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "node", Namespace: k8saudit.ClusterScopeNamespace, Name: "node-a"}
	wantSvc := &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "service", Namespace: "app", Name: "web-lb"}

	testCases := []struct {
		desc       string
		ip         string
		wantHolder *k8saudit.ResourceIdentity
	}{
		// Active Running Pod primary IPv4 resolves after inspection start time.
		{desc: "running pod ipv4", ip: "10.0.1.10", wantHolder: wantPod},
		// Active Running Pod secondary dual-stack IPv6 resolves after inspection start time.
		{desc: "running pod ipv6", ip: "fd00::10", wantHolder: wantPod},
		// Active Node InternalIP normalizes empty namespace to cluster-scope to match audit log leases.
		{desc: "node internal ip", ip: "10.0.0.4", wantHolder: wantNode},
		// Active Node ExternalIP is ignored to match k8saudit lease discovery.
		{desc: "node external ip ignored", ip: "203.0.113.4"},
		// Active Service LoadBalancer ingress IP resolves to the Service identity.
		{desc: "service load balancer ip", ip: "198.51.100.20", wantHolder: wantSvc},
		// Pending Pod IP is skipped until the Pod is Running.
		{desc: "pending pod ignored", ip: "10.0.1.11"},
		// Deleted Pod snapshot is skipped.
		{desc: "deleted pod ignored", ip: "10.0.1.12"},
		// Snapshot whose window ended before queryStartTime is skipped.
		{desc: "expired pod ignored", ip: "10.0.1.13"},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			lease, lookupErr := got.GetResourceLeaseHolderAt(tc.ip, afterStart)
			if tc.wantHolder == nil {
				if lookupErr == nil {
					t.Errorf("GetResourceLeaseHolderAt(%q) = %+v, want not found", tc.ip, lease.Holder)
				}
				return
			}
			if lookupErr != nil {
				t.Fatalf("GetResourceLeaseHolderAt(%q) failed: %v", tc.ip, lookupErr)
			}
			if diff := cmp.Diff(tc.wantHolder, lease.Holder); diff != "" {
				t.Errorf("GetResourceLeaseHolderAt(%q) holder diff (-want +got):\n%s", tc.ip, diff)
			}
		})
	}
}
