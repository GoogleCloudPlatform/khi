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

package networkapiaudit_impl

import (
	"context"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/model/history/resourceinfo/resourcelease"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/networkapiaudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testchangeset"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

func testReaderFromYAML(t *testing.T, yaml string) *structured.NodeReader {
	t.Helper()
	node, err := structured.FromYAML(yaml)
	if err != nil {
		t.Fatalf("failed to parse yaml: %v", err)
	}
	return structured.NewNodeReader(node)
}

func TestNetworkAPILogIngester_ProcessLog(t *testing.T) {
	testTime := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	testCases := []struct {
		name   string
		input  *log.Log
		assert func(t *testing.T, cs *khifilev6.LogChangeSet)
	}{
		{
			name: "successful audit log ingestion starting",
			input: testlog.NewMockLog(
				testTime,
				inspectioncore.DefaultSeverityFieldSet{
					Severity: inspectioncore.SeverityInfo,
				},
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints",
					OperationID:    "op-1",
					OperationFirst: true,
					OperationLast:  false,
				},
			),
			assert: func(t *testing.T, cs *khifilev6.LogChangeSet) {
				testchangeset.AssertLog(t, cs).
					HasSummary("Start: v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints").
					HasTimestamp(testTime).
					HasLogType(networkapiaudit.LogTypeNetworkAPI)
			},
		},
		{
			name: "successful audit log ingestion ending",
			input: testlog.NewMockLog(
				testTime,
				inspectioncore.DefaultSeverityFieldSet{
					Severity: inspectioncore.SeverityInfo,
				},
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints",
					OperationID:    "op-1",
					OperationFirst: false,
					OperationLast:  true,
				},
			),
			assert: func(t *testing.T, cs *khifilev6.LogChangeSet) {
				testchangeset.AssertLog(t, cs).
					HasSummary("Succeeded: v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints").
					HasTimestamp(testTime).
					HasLogType(networkapiaudit.LogTypeNetworkAPI)
			},
		},
	}

	ingester := gcpcommon.NewGCPOperationLogIngester(networkapiaudit.LogTypeNetworkAPI)
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cs, err := ingester.ProcessLog(t.Context(), tc.input)
			if err != nil {
				t.Fatalf("ProcessLog() returned unexpected error: %v", err)
			}
			tc.assert(t, cs)
		})
	}
}

func TestNetworkAuditTimelineMapper_ProcessLogByGroup(t *testing.T) {
	testTime := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	builder := khifilev6.NewTestBuilder(id.NewGenerator())

	// Define expected timeline paths.
	wantNEGPath := networkapiaudit.MustNEGTimeline(khictx.WithValue(context.Background(), inspectioncore.Builder, builder), "cluster", "test-ns", "test-neg")

	testCases := []struct {
		name          string
		inputLog      *log.Log
		prevGroupData *perNEGHistoryModificationStatus
		wantGroupData *perNEGHistoryModificationStatus
		setupInputs   func(inputs *networkAuditInputs)
		assert        func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet)
	}{
		{
			name: "attachNetworkEndpoints for Pod endpoint (GCE_VM_IP_PORT) start log",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-1",
					OperationFirst: true,
					OperationLast:  false,
					PrincipalEmail: "test-user@google.com",
					Request:        testReaderFromYAML(t, "networkEndpoints:\n- instance: test-node\n  ipAddress: 10.0.0.1\n  port: \"80\""),
				},
			),
			prevGroupData: nil,
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{
					"op-1": {
						Method: "attachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "test-node",
									IpAddress: "10.0.0.1",
									Port:      "80",
								},
							},
						},
					},
				},
				KnownEndpoints: map[string]bool{
					"pod:10.0.0.1:80": true,
				},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				ipLeases := resourcelease.NewResourceLeaseHistory[*k8saudit.ResourceIdentity]()
				ipLeases.TouchResourceLease("10.0.0.1", testTime, &k8saudit.ResourceIdentity{
					Kind:      "pod",
					Namespace: "test-ns",
					Name:      "test-pod",
				})
				negToBS := k8scommon.NEGToBackendServiceMap{
					"test-neg": {"test-bs", "test-bs-2"},
				}
				inputs.negs = negs
				inputs.ipLeases = ipLeases
				inputs.negToBackendService = negToBS
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				wantOpPath := networkapiaudit.MustNEGOperationTimeline(ctx, wantNEGPath, "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints", "op-1")
				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantOpPath, &khifilev6.StagingRevision{
						ChangedTime:  testTime,
						Principal:    "test-user@google.com",
						VerbType:     gcpcommon.VerbOperationStart,
						StateType:    gcpcommon.RevisionStateOperationStarted,
						ResourceBody: testReaderFromYAML(t, "networkEndpoints:\n- instance: test-node\n  ipAddress: 10.0.0.1\n  port: \"80\"").Node,
					}, testutil.CompareStructuredNode())

				clusterPath := k8saudit.MustK8sClusterTimeline(ctx, "cluster")
				apiPath := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterPath, "core/v1")
				kindPath := k8saudit.MustK8sKindTimeline(ctx, apiPath, "pod")
				nsPath := k8saudit.MustK8sNamespaceTimeline(ctx, kindPath, "test-ns")
				podPath := k8saudit.MustK8sNamespacedResourceTimeline(ctx, nsPath, "test-pod")
				wantPodNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, podPath, "test-neg")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantPodNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbCreate,
						StateType:   networkapiaudit.RevisionStateNEGEndpointAttaching,
					}, testutil.CompareStructuredNode())

				for _, bsName := range []string{"test-bs", "test-bs-2"} {
					bsPath := networkapiaudit.MustGCPResourceTimeline(ctx, "test-project", "global", "backendServices", bsName)
					wantBSNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, bsPath, "test-pod")

					testchangeset.AssertTimeline(t, cs).
						HasRevision(wantBSNEGPath, &khifilev6.StagingRevision{
							ChangedTime: testTime,
							Principal:   "test-user@google.com",
							VerbType:    k8saudit.VerbCreate,
							StateType:   networkapiaudit.RevisionStateNEGEndpointAttaching,
						}, testutil.CompareStructuredNode())
				}
			},
		},
		{
			name: "attachNetworkEndpoints for Pod endpoint (GCE_VM_IP_PORT) finish log",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-1",
					OperationFirst: false,
					OperationLast:  true,
					PrincipalEmail: "test-user@google.com",
				},
			),
			prevGroupData: &perNEGHistoryModificationStatus{
				OperationTracker: gcpcommon.NewGCPOperationTracker(),
				PendingOperations: map[string]*pendingNEGOperation{
					"op-1": {
						Method: "attachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "test-node",
									IpAddress: "10.0.0.1",
									Port:      "80",
								},
							},
						},
					},
				},
				KnownEndpoints: make(map[string]bool),
			},
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				ipLeases := resourcelease.NewResourceLeaseHistory[*k8saudit.ResourceIdentity]()
				ipLeases.TouchResourceLease("10.0.0.1", testTime, &k8saudit.ResourceIdentity{
					Kind:      "pod",
					Namespace: "test-ns",
					Name:      "test-pod",
				})
				negToBS := k8scommon.NEGToBackendServiceMap{
					"test-neg": {"test-bs"},
				}
				inputs.negs = negs
				inputs.ipLeases = ipLeases
				inputs.negToBackendService = negToBS
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				wantOpPath := networkapiaudit.MustNEGOperationTimeline(ctx, wantNEGPath, "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints", "op-1")
				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantOpPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    gcpcommon.VerbOperationFinish,
						StateType:   gcpcommon.RevisionStateOperationSucceed,
					}, testutil.CompareStructuredNode())

				clusterPath := k8saudit.MustK8sClusterTimeline(ctx, "cluster")
				apiPath := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterPath, "core/v1")
				kindPath := k8saudit.MustK8sKindTimeline(ctx, apiPath, "pod")
				nsPath := k8saudit.MustK8sNamespaceTimeline(ctx, kindPath, "test-ns")
				podPath := k8saudit.MustK8sNamespacedResourceTimeline(ctx, nsPath, "test-pod")
				wantPodNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, podPath, "test-neg")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantPodNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbReady,
						StateType:   networkapiaudit.RevisionStateNEGEndpointAttached,
					}, testutil.CompareStructuredNode())

				bsPath := networkapiaudit.MustGCPResourceTimeline(ctx, "test-project", "global", "backendServices", "test-bs")
				wantBSNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, bsPath, "test-pod")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantBSNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbReady,
						StateType:   networkapiaudit.RevisionStateNEGEndpointAttached,
					}, testutil.CompareStructuredNode())
			},
		},
		{
			name: "attachNetworkEndpoints for Node endpoint (GCE_VM_IP) start log",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-2",
					OperationFirst: true,
					OperationLast:  false,
					PrincipalEmail: "test-user@google.com",
					Request:        testReaderFromYAML(t, "networkEndpoints:\n- instance: zones/us-central1-a/instances/test-node\n  ipAddress: 10.0.0.13"),
				},
			),
			prevGroupData: nil,
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{
					"op-2": {
						Method: "attachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "zones/us-central1-a/instances/test-node",
									IpAddress: "10.0.0.13",
								},
							},
						},
					},
				},
				KnownEndpoints: map[string]bool{
					"node:test-node": true,
				},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				negToBS := k8scommon.NEGToBackendServiceMap{
					"test-neg": {"test-bs"},
				}
				inputs.negs = negs
				inputs.negToBackendService = negToBS
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				wantOpPath := networkapiaudit.MustNEGOperationTimeline(ctx, wantNEGPath, "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints", "op-2")
				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantOpPath, &khifilev6.StagingRevision{
						ChangedTime:  testTime,
						Principal:    "test-user@google.com",
						VerbType:     gcpcommon.VerbOperationStart,
						StateType:    gcpcommon.RevisionStateOperationStarted,
						ResourceBody: testReaderFromYAML(t, "networkEndpoints:\n- instance: zones/us-central1-a/instances/test-node\n  ipAddress: 10.0.0.13").Node,
					}, testutil.CompareStructuredNode())

				clusterPath := k8saudit.MustK8sClusterTimeline(ctx, "cluster")
				apiPath := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterPath, "core/v1")
				kindPath := k8saudit.MustK8sKindTimeline(ctx, apiPath, "node")
				nodePath := k8saudit.MustK8sClusterScopeResourceTimeline(ctx, kindPath, "test-node")
				wantNodeNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, nodePath, "test-neg")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantNodeNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbCreate,
						StateType:   networkapiaudit.RevisionStateNEGEndpointAttaching,
					}, testutil.CompareStructuredNode())

				bsPath := networkapiaudit.MustGCPResourceTimeline(ctx, "test-project", "global", "backendServices", "test-bs")
				wantBSNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, bsPath, "test-node")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantBSNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbCreate,
						StateType:   networkapiaudit.RevisionStateNEGEndpointAttaching,
					}, testutil.CompareStructuredNode())
			},
		},
		{
			name: "attachNetworkEndpoints for Node endpoint (GCE_VM_IP) finish log",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-2",
					OperationFirst: false,
					OperationLast:  true,
					PrincipalEmail: "test-user@google.com",
				},
			),
			prevGroupData: &perNEGHistoryModificationStatus{
				OperationTracker: gcpcommon.NewGCPOperationTracker(),
				PendingOperations: map[string]*pendingNEGOperation{
					"op-2": {
						Method: "attachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "zones/us-central1-a/instances/test-node",
									IpAddress: "10.0.0.13",
								},
							},
						},
					},
				},
				KnownEndpoints: make(map[string]bool),
			},
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				negToBS := k8scommon.NEGToBackendServiceMap{
					"test-neg": {"test-bs"},
				}
				inputs.negs = negs
				inputs.negToBackendService = negToBS
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				wantOpPath := networkapiaudit.MustNEGOperationTimeline(ctx, wantNEGPath, "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints", "op-2")
				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantOpPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    gcpcommon.VerbOperationFinish,
						StateType:   gcpcommon.RevisionStateOperationSucceed,
					}, testutil.CompareStructuredNode())

				clusterPath := k8saudit.MustK8sClusterTimeline(ctx, "cluster")
				apiPath := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterPath, "core/v1")
				kindPath := k8saudit.MustK8sKindTimeline(ctx, apiPath, "node")
				nodePath := k8saudit.MustK8sClusterScopeResourceTimeline(ctx, kindPath, "test-node")
				wantNodeNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, nodePath, "test-neg")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantNodeNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbReady,
						StateType:   networkapiaudit.RevisionStateNEGEndpointAttached,
					}, testutil.CompareStructuredNode())

				bsPath := networkapiaudit.MustGCPResourceTimeline(ctx, "test-project", "global", "backendServices", "test-bs")
				wantBSNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, bsPath, "test-node")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantBSNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbReady,
						StateType:   networkapiaudit.RevisionStateNEGEndpointAttached,
					}, testutil.CompareStructuredNode())
			},
		},
		{
			name: "detachNetworkEndpoints for Node endpoint (GCE_VM_IP) start log",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-3",
					OperationFirst: true,
					OperationLast:  false,
					PrincipalEmail: "test-user@google.com",
					Request:        testReaderFromYAML(t, "networkEndpoints:\n- instance: zones/us-central1-a/instances/test-node\n  ipAddress: 10.0.0.13"),
				},
			),
			prevGroupData: nil,
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{
					"op-3": {
						Method: "detachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "zones/us-central1-a/instances/test-node",
									IpAddress: "10.0.0.13",
								},
							},
						},
					},
				},
				KnownEndpoints: map[string]bool{
					"node:test-node": true,
				},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				negToBS := k8scommon.NEGToBackendServiceMap{
					"test-neg": {"test-bs"},
				}
				inputs.negs = negs
				inputs.negToBackendService = negToBS
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				wantOpPath := networkapiaudit.MustNEGOperationTimeline(ctx, wantNEGPath, "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints", "op-3")
				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantOpPath, &khifilev6.StagingRevision{
						ChangedTime:  testTime,
						Principal:    "test-user@google.com",
						VerbType:     gcpcommon.VerbOperationStart,
						StateType:    gcpcommon.RevisionStateOperationStarted,
						ResourceBody: testReaderFromYAML(t, "networkEndpoints:\n- instance: zones/us-central1-a/instances/test-node\n  ipAddress: 10.0.0.13").Node,
					}, testutil.CompareStructuredNode())

				clusterPath := k8saudit.MustK8sClusterTimeline(ctx, "cluster")
				apiPath := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterPath, "core/v1")
				kindPath := k8saudit.MustK8sKindTimeline(ctx, apiPath, "node")
				nodePath := k8saudit.MustK8sClusterScopeResourceTimeline(ctx, kindPath, "test-node")
				wantNodeNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, nodePath, "test-neg")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantNodeNEGPath, &khifilev6.StagingRevision{
						ChangedTime: time.Unix(0, 0),
						Principal:   "N/A",
						VerbType:    k8saudit.VerbUnknown,
						StateType:   networkapiaudit.RevisionStateNEGEndpointExistingLogNotFound,
					}).
					HasRevision(wantNodeNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbNonReady,
						StateType:   networkapiaudit.RevisionStateNEGEndpointDetaching,
					}, testutil.CompareStructuredNode())

				bsPath := networkapiaudit.MustGCPResourceTimeline(ctx, "test-project", "global", "backendServices", "test-bs")
				wantBSNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, bsPath, "test-node")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantBSNEGPath, &khifilev6.StagingRevision{
						ChangedTime: time.Unix(0, 0),
						Principal:   "N/A",
						VerbType:    k8saudit.VerbUnknown,
						StateType:   networkapiaudit.RevisionStateNEGEndpointExistingLogNotFound,
					}).
					HasRevision(wantBSNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbNonReady,
						StateType:   networkapiaudit.RevisionStateNEGEndpointDetaching,
					}, testutil.CompareStructuredNode())
			},
		},
		{
			name: "detachNetworkEndpoints for Node endpoint (GCE_VM_IP) finish log",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-3",
					OperationFirst: false,
					OperationLast:  true,
					PrincipalEmail: "test-user@google.com",
				},
			),
			prevGroupData: &perNEGHistoryModificationStatus{
				OperationTracker: gcpcommon.NewGCPOperationTracker(),
				PendingOperations: map[string]*pendingNEGOperation{
					"op-3": {
						Method: "detachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "zones/us-central1-a/instances/test-node",
									IpAddress: "10.0.0.13",
								},
							},
						},
					},
				},
				KnownEndpoints: make(map[string]bool),
			},
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				negToBS := k8scommon.NEGToBackendServiceMap{
					"test-neg": {"test-bs"},
				}
				inputs.negs = negs
				inputs.negToBackendService = negToBS
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				wantOpPath := networkapiaudit.MustNEGOperationTimeline(ctx, wantNEGPath, "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints", "op-3")
				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantOpPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    gcpcommon.VerbOperationFinish,
						StateType:   gcpcommon.RevisionStateOperationSucceed,
					}, testutil.CompareStructuredNode())

				clusterPath := k8saudit.MustK8sClusterTimeline(ctx, "cluster")
				apiPath := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterPath, "core/v1")
				kindPath := k8saudit.MustK8sKindTimeline(ctx, apiPath, "node")
				nodePath := k8saudit.MustK8sClusterScopeResourceTimeline(ctx, kindPath, "test-node")
				wantNodeNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, nodePath, "test-neg")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantNodeNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbDelete,
						StateType:   networkapiaudit.RevisionStateNEGEndpointDetached,
					}, testutil.CompareStructuredNode())

				bsPath := networkapiaudit.MustGCPResourceTimeline(ctx, "test-project", "global", "backendServices", "test-bs")
				wantBSNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, bsPath, "test-node")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantBSNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbDelete,
						StateType:   networkapiaudit.RevisionStateNEGEndpointDetached,
					}, testutil.CompareStructuredNode())
			},
		},
		{
			name: "detachNetworkEndpoints for Pod endpoint (GCE_VM_IP_PORT) start log",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-4",
					OperationFirst: true,
					OperationLast:  false,
					PrincipalEmail: "test-user@google.com",
					Request:        testReaderFromYAML(t, "networkEndpoints:\n- instance: test-node\n  ipAddress: 10.0.0.1\n  port: \"80\""),
				},
			),
			prevGroupData: nil,
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{
					"op-4": {
						Method: "detachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "test-node",
									IpAddress: "10.0.0.1",
									Port:      "80",
								},
							},
						},
					},
				},
				KnownEndpoints: map[string]bool{
					"pod:10.0.0.1:80": true,
				},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				ipLeases := resourcelease.NewResourceLeaseHistory[*k8saudit.ResourceIdentity]()
				ipLeases.TouchResourceLease("10.0.0.1", testTime, &k8saudit.ResourceIdentity{
					Kind:      "pod",
					Namespace: "test-ns",
					Name:      "test-pod",
				})
				negToBS := k8scommon.NEGToBackendServiceMap{
					"test-neg": {"test-bs"},
				}
				inputs.negs = negs
				inputs.ipLeases = ipLeases
				inputs.negToBackendService = negToBS
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				wantOpPath := networkapiaudit.MustNEGOperationTimeline(ctx, wantNEGPath, "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints", "op-4")
				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantOpPath, &khifilev6.StagingRevision{
						ChangedTime:  testTime,
						Principal:    "test-user@google.com",
						VerbType:     gcpcommon.VerbOperationStart,
						StateType:    gcpcommon.RevisionStateOperationStarted,
						ResourceBody: testReaderFromYAML(t, "networkEndpoints:\n- instance: test-node\n  ipAddress: 10.0.0.1\n  port: \"80\"").Node,
					}, testutil.CompareStructuredNode())

				clusterPath := k8saudit.MustK8sClusterTimeline(ctx, "cluster")
				apiPath := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterPath, "core/v1")
				kindPath := k8saudit.MustK8sKindTimeline(ctx, apiPath, "pod")
				nsPath := k8saudit.MustK8sNamespaceTimeline(ctx, kindPath, "test-ns")
				podPath := k8saudit.MustK8sNamespacedResourceTimeline(ctx, nsPath, "test-pod")
				wantPodNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, podPath, "test-neg")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantPodNEGPath, &khifilev6.StagingRevision{
						ChangedTime: time.Unix(0, 0),
						Principal:   "N/A",
						VerbType:    k8saudit.VerbUnknown,
						StateType:   networkapiaudit.RevisionStateNEGEndpointExistingLogNotFound,
					}).
					HasRevision(wantPodNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbNonReady,
						StateType:   networkapiaudit.RevisionStateNEGEndpointDetaching,
					}, testutil.CompareStructuredNode())

				bsPath := networkapiaudit.MustGCPResourceTimeline(ctx, "test-project", "global", "backendServices", "test-bs")
				wantBSNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, bsPath, "test-pod")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantBSNEGPath, &khifilev6.StagingRevision{
						ChangedTime: time.Unix(0, 0),
						Principal:   "N/A",
						VerbType:    k8saudit.VerbUnknown,
						StateType:   networkapiaudit.RevisionStateNEGEndpointExistingLogNotFound,
					}).
					HasRevision(wantBSNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbNonReady,
						StateType:   networkapiaudit.RevisionStateNEGEndpointDetaching,
					}, testutil.CompareStructuredNode())
			},
		},
		{
			name: "detachNetworkEndpoints for Pod endpoint (GCE_VM_IP_PORT) finish log",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-4",
					OperationFirst: false,
					OperationLast:  true,
					PrincipalEmail: "test-user@google.com",
				},
			),
			prevGroupData: &perNEGHistoryModificationStatus{
				OperationTracker: gcpcommon.NewGCPOperationTracker(),
				KnownEndpoints:   make(map[string]bool),
				PendingOperations: map[string]*pendingNEGOperation{
					"op-4": {
						Method: "detachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "test-node",
									IpAddress: "10.0.0.1",
									Port:      "80",
								},
							},
						},
					},
				},
			},
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				ipLeases := resourcelease.NewResourceLeaseHistory[*k8saudit.ResourceIdentity]()
				ipLeases.TouchResourceLease("10.0.0.1", testTime, &k8saudit.ResourceIdentity{
					Kind:      "pod",
					Namespace: "test-ns",
					Name:      "test-pod",
				})
				negToBS := k8scommon.NEGToBackendServiceMap{
					"test-neg": {"test-bs"},
				}
				inputs.negs = negs
				inputs.ipLeases = ipLeases
				inputs.negToBackendService = negToBS
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				wantOpPath := networkapiaudit.MustNEGOperationTimeline(ctx, wantNEGPath, "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints", "op-4")
				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantOpPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    gcpcommon.VerbOperationFinish,
						StateType:   gcpcommon.RevisionStateOperationSucceed,
					}, testutil.CompareStructuredNode())

				clusterPath := k8saudit.MustK8sClusterTimeline(ctx, "cluster")
				apiPath := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterPath, "core/v1")
				kindPath := k8saudit.MustK8sKindTimeline(ctx, apiPath, "pod")
				nsPath := k8saudit.MustK8sNamespaceTimeline(ctx, kindPath, "test-ns")
				podPath := k8saudit.MustK8sNamespacedResourceTimeline(ctx, nsPath, "test-pod")
				wantPodNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, podPath, "test-neg")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantPodNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbDelete,
						StateType:   networkapiaudit.RevisionStateNEGEndpointDetached,
					}, testutil.CompareStructuredNode())

				bsPath := networkapiaudit.MustGCPResourceTimeline(ctx, "test-project", "global", "backendServices", "test-bs")
				wantBSNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, bsPath, "test-pod")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantBSNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbDelete,
						StateType:   networkapiaudit.RevisionStateNEGEndpointDetached,
					}, testutil.CompareStructuredNode())
			},
		},
		{
			name: "concurrent operations on same NEG are tracked independently",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-detach",
					OperationFirst: false,
					OperationLast:  true,
					PrincipalEmail: "test-user@google.com",
				},
			),
			prevGroupData: &perNEGHistoryModificationStatus{
				OperationTracker: gcpcommon.NewGCPOperationTracker(),
				KnownEndpoints:   make(map[string]bool),
				PendingOperations: map[string]*pendingNEGOperation{
					"op-attach": {
						Method: "attachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "zones/us-central1-a/instances/test-node-1",
									IpAddress: "10.0.0.1",
								},
							},
						},
					},
					"op-detach": {
						Method: "detachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "zones/us-central1-a/instances/test-node-2",
									IpAddress: "10.0.0.2",
								},
							},
						},
					},
				},
			},
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{
					"op-attach": {
						Method: "attachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "zones/us-central1-a/instances/test-node-1",
									IpAddress: "10.0.0.1",
								},
							},
						},
					},
				},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				negToBS := k8scommon.NEGToBackendServiceMap{
					"test-neg": {"test-bs"},
				}
				inputs.negs = negs
				inputs.negToBackendService = negToBS
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				clusterPath := k8saudit.MustK8sClusterTimeline(ctx, "cluster")
				apiPath := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterPath, "core/v1")
				kindPath := k8saudit.MustK8sKindTimeline(ctx, apiPath, "node")
				nodePath := k8saudit.MustK8sClusterScopeResourceTimeline(ctx, kindPath, "test-node-2")
				wantNodeNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, nodePath, "test-neg")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantNodeNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbDelete,
						StateType:   networkapiaudit.RevisionStateNEGEndpointDetached,
					}, testutil.CompareStructuredNode())
			},
		},
		{
			name: "missing start log for detach only creates operation log not found and succeed revisions",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-missing",
					OperationFirst: false,
					OperationLast:  true,
					PrincipalEmail: "test-user@google.com",
				},
			),
			prevGroupData: nil,
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				inputs.negs = negs
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				wantOpPath := networkapiaudit.MustNEGOperationTimeline(ctx, wantNEGPath, "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints", "op-missing")
				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantOpPath, &khifilev6.StagingRevision{
						ChangedTime: time.Unix(0, 0),
						Principal:   "test-user@google.com",
						VerbType:    gcpcommon.VerbOperationStart,
						StateType:   gcpcommon.RevisionStateOperationStartedLogNotFound,
					}, testutil.CompareStructuredNode()).
					HasRevision(wantOpPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    gcpcommon.VerbOperationFinish,
						StateType:   gcpcommon.RevisionStateOperationSucceed,
					}, testutil.CompareStructuredNode())
			},
		},
		{
			name: "operation failure does not emit success revision on endpoint",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-fail",
					OperationFirst: false,
					OperationLast:  true,
					PrincipalEmail: "test-user@google.com",
					Status:         1,
				},
			),
			prevGroupData: &perNEGHistoryModificationStatus{
				OperationTracker: gcpcommon.NewGCPOperationTracker(),
				KnownEndpoints:   make(map[string]bool),
				PendingOperations: map[string]*pendingNEGOperation{
					"op-fail": {
						Method: "attachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "zones/us-central1-a/instances/test-node",
									IpAddress: "10.0.0.13",
								},
							},
						},
					},
				},
			},
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				negToBS := k8scommon.NEGToBackendServiceMap{
					"test-neg": {"test-bs"},
				}
				inputs.negs = negs
				inputs.negToBackendService = negToBS
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				wantOpPath := networkapiaudit.MustNEGOperationTimeline(ctx, wantNEGPath, "v1.Compute.NetworkEndpointGroups.attachNetworkEndpoints", "op-fail")
				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantOpPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    gcpcommon.VerbOperationFinish,
						StateType:   gcpcommon.RevisionStateOperationFailed,
					}, testutil.CompareStructuredNode())

				clusterPath := k8saudit.MustK8sClusterTimeline(ctx, "cluster")
				apiPath := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterPath, "core/v1")
				kindPath := k8saudit.MustK8sKindTimeline(ctx, apiPath, "node")
				nodePath := k8saudit.MustK8sClusterScopeResourceTimeline(ctx, kindPath, "test-node")
				wantNodeNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, nodePath, "test-neg")

				// Node NEG subresource should NOT have any revision added
				testchangeset.AssertTimeline(t, cs).
					HasNoRevision(wantNodeNEGPath)
			},
		},
		{
			name: "detachNetworkEndpoints when endpoint was already known does not emit ExistingLogNotFound",
			inputLog: testlog.NewMockLog(
				testTime,
				gcpcommon.GCPAuditLogFieldSet{
					MethodName:     "v1.Compute.NetworkEndpointGroups.detachNetworkEndpoints",
					ResourceName:   "projects/test-project/zones/us-central1-a/networkEndpointGroups/test-neg",
					OperationID:    "op-detach-known",
					OperationFirst: true,
					OperationLast:  false,
					PrincipalEmail: "test-user@google.com",
					Request:        testReaderFromYAML(t, "networkEndpoints:\n- instance: zones/us-central1-a/instances/test-node\n  ipAddress: 10.0.0.13"),
				},
			),
			prevGroupData: &perNEGHistoryModificationStatus{
				OperationTracker:  gcpcommon.NewGCPOperationTracker(),
				PendingOperations: map[string]*pendingNEGOperation{},
				KnownEndpoints: map[string]bool{
					"node:test-node": true,
				},
			},
			wantGroupData: &perNEGHistoryModificationStatus{
				PendingOperations: map[string]*pendingNEGOperation{
					"op-detach-known": {
						Method: "detachNetworkEndpoints",
						Request: &negAttachOrDetachRequest{
							NetworkEndpoints: []*negAttachOrDetachRequestEndpoint{
								{
									Instance:  "zones/us-central1-a/instances/test-node",
									IpAddress: "10.0.0.13",
								},
							},
						},
					},
				},
				KnownEndpoints: map[string]bool{
					"node:test-node": true,
				},
			},
			setupInputs: func(inputs *networkAuditInputs) {
				negs := k8scommon.NEGNameToResourceIdentityMap{
					"test-neg": {
						Namespace: "test-ns",
						Name:      "test-neg",
					},
				}
				negToBS := k8scommon.NEGToBackendServiceMap{
					"test-neg": {"test-bs"},
				}
				inputs.negs = negs
				inputs.negToBackendService = negToBS
			},
			assert: func(t *testing.T, ctx context.Context, cs *khifilev6.TimelineChangeSet) {
				clusterPath := k8saudit.MustK8sClusterTimeline(ctx, "cluster")
				apiPath := k8saudit.MustK8sAPIVersionTimeline(ctx, clusterPath, "core/v1")
				kindPath := k8saudit.MustK8sKindTimeline(ctx, apiPath, "node")
				nodePath := k8saudit.MustK8sClusterScopeResourceTimeline(ctx, kindPath, "test-node")
				wantNodeNEGPath := networkapiaudit.MustNEGUnderResourceTimeline(ctx, nodePath, "test-neg")

				testchangeset.AssertTimeline(t, cs).
					HasRevision(wantNodeNEGPath, &khifilev6.StagingRevision{
						ChangedTime: testTime,
						Principal:   "test-user@google.com",
						VerbType:    k8saudit.VerbNonReady,
						StateType:   networkapiaudit.RevisionStateNEGEndpointDetaching,
					}, testutil.CompareStructuredNode())

				if revisions := cs.Revisions[wantNodeNEGPath]; len(revisions) != 1 {
					t.Errorf("expected exactly 1 revision on %v, got %d", wantNodeNEGPath, len(revisions))
				}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

			// Provide default empty inventories.
			inputs := networkAuditInputs{
				clusterIdentity: k8scommon.GoogleCloudClusterIdentity{
					ClusterName: "cluster",
					ProjectID:   "test-project",
				},
				negs:                k8scommon.NEGNameToResourceIdentityMap{},
				ipLeases:            resourcelease.NewResourceLeaseHistory[*k8saudit.ResourceIdentity](),
				negToBackendService: k8scommon.NEGToBackendServiceMap{},
			}
			if tc.setupInputs != nil {
				tc.setupInputs(&inputs)
			}

			cs, gotGroupData, err := mapNetworkAuditLog(ctx, tc.inputLog, tc.prevGroupData, inputs)
			if err != nil {
				t.Fatalf("mapNetworkAuditLog() returned unexpected error: %v", err)
			}

			if tc.assert != nil {
				tc.assert(t, ctx, cs)
			}

			if tc.wantGroupData != nil {
				if diff := cmp.Diff(tc.wantGroupData.PendingOperations, gotGroupData.PendingOperations); diff != "" {
					t.Errorf("PendingOperations mismatch (-want +got):\n%s", diff)
				}
				if tc.wantGroupData.KnownEndpoints != nil {
					if diff := cmp.Diff(tc.wantGroupData.KnownEndpoints, gotGroupData.KnownEndpoints); diff != "" {
						t.Errorf("KnownEndpoints mismatch (-want +got):\n%s", diff)
					}
				}
			}
		})
	}
}

// TestResolveBackendServiceLocations verifies global fallback, regional routing, NEG-zone region filtering, and edge-case zone paths.
func TestResolveBackendServiceLocations(t *testing.T) {
	testCases := []struct {
		desc        string
		locations   k8scommon.BackendServiceLocationMap
		bsName      string
		negResource string
		want        []string
	}{
		// Missing location entries default to global to match Traffic Director backends reported by name only.
		{
			desc:        "unknown backend service defaults to global",
			locations:   k8scommon.BackendServiceLocationMap{},
			bsName:      "gsmrsvd-bs",
			negResource: "projects/p/zones/us-central1-a/networkEndpointGroups/neg",
			want:        []string{"global"},
		},
		// Regional backend service routes to its exact region.
		{
			desc:        "regional backend service resolves to region",
			locations:   k8scommon.BackendServiceLocationMap{"bs-reg": {"us-central1"}},
			bsName:      "bs-reg",
			negResource: "projects/p/zones/us-central1-b/networkEndpointGroups/neg",
			want:        []string{"us-central1"},
		},
		// Dual-scope backend service filters out unrelated regions based on the NEG zone.
		{
			desc:        "dual-scope filters by NEG zone region",
			locations:   k8scommon.BackendServiceLocationMap{"bs-shared": {"europe-west1", "global", "us-central1"}},
			bsName:      "bs-shared",
			negResource: "projects/p/zones/us-central1-c/networkEndpointGroups/neg",
			want:        []string{"global", "us-central1"},
		},
		// NEG resource without a zones segment cannot narrow dual-scope candidates and returns all candidates.
		{
			desc:        "missing NEG zone returns all candidates",
			locations:   k8scommon.BackendServiceLocationMap{"bs-shared": {"europe-west1", "us-central1"}},
			bsName:      "bs-shared",
			negResource: "projects/p/global/networkEndpointGroups/neg",
			want:        []string{"europe-west1", "us-central1"},
		},
		// Trailing zones segment with no zone name returns empty region and keeps all candidates.
		{
			desc:        "trailing zones segment returns all candidates",
			locations:   k8scommon.BackendServiceLocationMap{"bs-shared": {"europe-west1", "us-central1"}},
			bsName:      "bs-shared",
			negResource: "projects/p/zones",
			want:        []string{"europe-west1", "us-central1"},
		},
		// NEG zone in a region not present in candidates falls back to all candidates instead of dropping the link.
		{
			desc:        "unmatched NEG region falls back to all candidates",
			locations:   k8scommon.BackendServiceLocationMap{"bs-shared": {"europe-west1", "us-west1"}},
			bsName:      "bs-shared",
			negResource: "projects/p/zones/asia-northeast1-a/networkEndpointGroups/neg",
			want:        []string{"europe-west1", "us-west1"},
		},
		// Dashless zone token is treated as its own region string.
		{
			desc:        "dashless zone token matches candidate directly",
			locations:   k8scommon.BackendServiceLocationMap{"bs-shared": {"localzone", "us-west1"}},
			bsName:      "bs-shared",
			negResource: "projects/p/zones/localzone/networkEndpointGroups/neg",
			want:        []string{"localzone"},
		},
		// Leading-dash zone token does not slice to empty string and falls back to all candidates.
		{
			desc:        "leading-dash zone token keeps intact zone name",
			locations:   k8scommon.BackendServiceLocationMap{"bs-shared": {"-a", "us-west1"}},
			bsName:      "bs-shared",
			negResource: "projects/p/zones/-a/networkEndpointGroups/neg",
			want:        []string{"-a"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			got := resolveBackendServiceLocations(tc.locations, tc.bsName, tc.negResource)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("resolveBackendServiceLocations() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
