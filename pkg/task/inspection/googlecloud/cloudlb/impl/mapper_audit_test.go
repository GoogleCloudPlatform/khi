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
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testchangeset"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

func mustNodeReader(t *testing.T, data map[string]any) *structured.NodeReader {
	t.Helper()
	if data == nil {
		return nil
	}
	node, err := structured.FromGoValue(data, &structured.AlphabeticalGoMapKeyOrderProvider{})
	if err != nil {
		t.Fatalf("FromGoValue() failed: %v", err)
	}
	return structured.NewNodeReader(node)
}

func serializeYAML(t *testing.T, node structured.Node) string {
	t.Helper()
	if node == nil {
		return ""
	}
	raw, err := structured.NewNodeReader(node).Serialize(structured.EmptyFieldPath, &structured.YAMLNodeSerializer{})
	if err != nil {
		t.Fatalf("Serialize() failed: %v", err)
	}
	return string(raw)
}

func newAuditMapperTestTargets() *auditResourceTargetSet {
	svc := newServiceIdentity("default", "svc")
	return buildCoreAuditTargetSet(
		cloudlb.ResourceIdentityMap{"global/fr-a": svc},
		nil,
		nil,
		cloudlb.ResourceIdentityMap{"global/bs-a": svc},
		nil,
	)
}

// TestGroupAuditLog verifies that project-number and project-ID resource names share one canonical group key while malformed names fall back to "unknown".
func TestGroupAuditLog(t *testing.T) {
	ctx := t.Context()
	testCases := []struct {
		desc         string
		resourceName string
		want         string
	}{
		// Numeric project ID resolves to canonical scope/type/name.
		{
			desc:         "numeric project ID",
			resourceName: "projects/123456/global/backendServices/bs-a",
			want:         "global/backendServices/bs-a",
		},
		// String project ID resolves to the same canonical group key.
		{
			desc:         "string project ID",
			resourceName: "projects/my-project/global/backendServices/bs-a",
			want:         "global/backendServices/bs-a",
		},
		// Unparseable resource name falls back to "unknown".
		{
			desc:         "malformed resource name",
			resourceName: "invalid-resource",
			want:         "unknown",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			l := testlog.NewMockLog(time.Now(), gcpcommon.GCPAuditLogFieldSet{ResourceName: tc.resourceName})
			if got := groupAuditLog(ctx, l); got != tc.want {
				t.Errorf("groupAuditLog() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestMapAuditLog_InsertLROPreservesRequestBody verifies that an insert LRO records Provisioning then Existing with @type stripped from the request payload while ignoring the operation wrapper in response.
func TestMapAuditLog_InsertLROPreservesRequestBody(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	targets := newAuditMapperTestTargets()
	resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "backendServices", "bs-a")
	opPath := gcpcommon.MustGCPOperationTimeline(ctx, resPath, "insert", "op-1")

	firstLog := testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
		ProjectID:      "my-project",
		MethodName:     "beta.compute.backendServices.insert",
		ResourceName:   "projects/12345/global/backendServices/bs-a",
		PrincipalEmail: "robot@example.com",
		OperationID:    "op-1",
		OperationFirst: true,
		Status:         -1,
		Request:        mustNodeReader(t, map[string]any{"@type": "type.googleapis.com/compute.backendServices.insert", "protocol": "HTTP", "timeoutSec": "30"}),
		Response:       mustNodeReader(t, map[string]any{"@type": "type.googleapis.com/operation", "status": "RUNNING"}),
	})
	lastLog := testlog.NewMockLog(t0.Add(time.Minute), gcpcommon.GCPAuditLogFieldSet{
		ProjectID:      "my-project",
		MethodName:     "beta.compute.backendServices.insert",
		ResourceName:   "projects/12345/global/backendServices/bs-a",
		PrincipalEmail: "robot@example.com",
		OperationID:    "op-1",
		OperationLast:  true,
		Status:         -1,
		Request:        mustNodeReader(t, map[string]any{"@type": "type.googleapis.com/compute.backendServices.insert"}),
	})

	cs1, state, err := mapAuditLog(ctx, firstLog, nil, targets, nil)
	if err != nil {
		t.Fatalf("first mapAuditLog() error = %v", err)
	}
	cs2, state, err := mapAuditLog(ctx, lastLog, state, targets, nil)
	if err != nil {
		t.Fatalf("last mapAuditLog() error = %v", err)
	}

	cmpBody := testutil.CompareStructuredNode()
	wantOpStartNode := mustNodeReader(t, map[string]any{"@type": "type.googleapis.com/compute.backendServices.insert", "protocol": "HTTP", "timeoutSec": "30"}).Node
	wantResNode := structured.NewFieldFilterNode(wantOpStartNode, []string{"@type"})
	wantOpEndNode := mustNodeReader(t, map[string]any{"@type": "type.googleapis.com/compute.backendServices.insert"}).Node
	wantBody := `protocol: HTTP
timeoutSec: "30"
`
	testchangeset.AssertTimeline(t, cs1).
		HasRevision(resPath, &khifilev6.StagingRevision{
			VerbType:     k8saudit.VerbCreate,
			StateType:    gcpcommon.RevisionStateGCPResourceProvisioning,
			Principal:    "robot@example.com",
			ChangedTime:  t0,
			ResourceBody: wantResNode,
		}, cmpBody).
		HasRevision(opPath, &khifilev6.StagingRevision{
			VerbType:     gcpcommon.VerbOperationStart,
			StateType:    gcpcommon.RevisionStateOperationStarted,
			Principal:    "robot@example.com",
			ChangedTime:  t0,
			ResourceBody: wantOpStartNode,
		}, cmpBody)
	testchangeset.AssertTimeline(t, cs2).
		HasRevision(resPath, &khifilev6.StagingRevision{
			VerbType:     k8saudit.VerbCreate,
			StateType:    gcpcommon.RevisionStateGCPResourceExisting,
			Principal:    "robot@example.com",
			ChangedTime:  t0.Add(time.Minute),
			ResourceBody: wantResNode,
		}, cmpBody).
		HasRevision(opPath, &khifilev6.StagingRevision{
			VerbType:     gcpcommon.VerbOperationFinish,
			StateType:    gcpcommon.RevisionStateOperationSucceed,
			Principal:    "robot@example.com",
			ChangedTime:  t0.Add(time.Minute),
			ResourceBody: wantOpEndNode,
		}, cmpBody)
	if !state.hasExisting {
		t.Errorf("state.hasExisting = false, want true")
	}
	if gotBody := serializeYAML(t, state.lastManifest); gotBody != wantBody {
		t.Errorf("lastManifest YAML =\n%q\nwant:\n%q", gotBody, wantBody)
	}
}

// TestMapAuditLog_SetLabelsRetainsExistingManifest verifies that non-spec sub-mutations keep the previous full manifest and do not emit a duplicate ExistingLogNotFound revision.
func TestMapAuditLog_SetLabelsRetainsExistingManifest(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	targets := newAuditMapperTestTargets()
	resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "backendServices", "bs-a")
	priorBody := mustNodeReader(t, map[string]any{"protocol": "HTTP"}).Node
	state := newAuditResourceState()
	state.lastManifest = priorBody
	state.hasExisting = true
	state.opTracker.MarkResourceRevision(resPath)

	setLabelsStart := testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
		ProjectID:      "my-project",
		MethodName:     "v1.compute.backendServices.setLabels",
		ResourceName:   "projects/my-project/global/backendServices/bs-a",
		PrincipalEmail: "robot@example.com",
		OperationID:    "op-2",
		OperationFirst: true,
		Status:         -1,
		Request:        mustNodeReader(t, map[string]any{"@type": "type.googleapis.com/compute.setLabels", "labels": map[string]any{"k": "v"}}),
	})
	setLabelsEnd := testlog.NewMockLog(t0.Add(time.Minute), gcpcommon.GCPAuditLogFieldSet{
		ProjectID:      "my-project",
		MethodName:     "v1.compute.backendServices.setLabels",
		ResourceName:   "projects/my-project/global/backendServices/bs-a",
		PrincipalEmail: "robot@example.com",
		OperationID:    "op-2",
		OperationLast:  true,
		Status:         -1,
	})

	csStart, state, err := mapAuditLog(ctx, setLabelsStart, state, targets, nil)
	if err != nil {
		t.Fatalf("setLabels start error = %v", err)
	}
	csEnd, state, err := mapAuditLog(ctx, setLabelsEnd, state, targets, nil)
	if err != nil {
		t.Fatalf("setLabels end error = %v", err)
	}

	cmpBody := testutil.CompareStructuredNode()
	testchangeset.AssertTimeline(t, csStart).
		HasEvent(resPath).
		HasNoRevision(resPath)
	testchangeset.AssertTimeline(t, csEnd).
		HasRevision(resPath, &khifilev6.StagingRevision{
			VerbType:     k8saudit.VerbUpdate,
			StateType:    gcpcommon.RevisionStateGCPResourceExisting,
			Principal:    "robot@example.com",
			ChangedTime:  t0.Add(time.Minute),
			ResourceBody: priorBody,
		}, cmpBody)
	if gotBody := serializeYAML(t, state.lastManifest); gotBody != "protocol: HTTP\n" {
		t.Errorf("lastManifest after setLabels = %q, want %q", gotBody, "protocol: HTTP\n")
	}
}

// TestMapAuditLog_ImmediateOperations verifies that pre-LRO notices and synchronous errors emit events only while single-log successful operations commit a completed revision.
func TestMapAuditLog_ImmediateOperations(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	targets := newAuditMapperTestTargets()

	testCases := []struct {
		desc         string
		first        bool
		last         bool
		status       int
		wantRevision bool
	}{
		// Pre-LRO admission notice (neither first nor last) emits only an event.
		{desc: "pre-LRO notice", status: -1},
		// Synchronous error without first/last emits only an event.
		{desc: "sync error without first/last", status: 3},
		// Single-log failed immediate operation emits only an event.
		{desc: "single-log failed immediate operation", first: true, last: true, status: 3},
		// Single-log succeeded immediate operation commits an Existing revision.
		{desc: "single-log succeeded immediate operation", first: true, last: true, status: 0, wantRevision: true},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			builder := khifilev6.NewTestBuilder(id.NewGenerator())
			ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
			resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "forwardingRules", "fr-a")
			reqNode := mustNodeReader(t, map[string]any{"@type": "type.googleapis.com/compute.insert", "IPProtocol": "TCP"})

			l := testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
				ProjectID:      "my-project",
				MethodName:     "v1.compute.globalForwardingRules.insert",
				ResourceName:   "projects/my-project/global/forwardingRules/fr-a",
				OperationFirst: tc.first,
				OperationLast:  tc.last,
				Status:         tc.status,
				Request:        reqNode,
			})
			cs, _, err := mapAuditLog(ctx, l, nil, targets, nil)
			if err != nil {
				t.Fatalf("mapAuditLog() error = %v", err)
			}

			if tc.wantRevision {
				wantBody := structured.NewFieldFilterNode(reqNode.Node, []string{"@type"})
				testchangeset.AssertTimeline(t, cs).HasRevision(resPath, &khifilev6.StagingRevision{
					VerbType:     k8saudit.VerbCreate,
					StateType:    gcpcommon.RevisionStateGCPResourceExisting,
					ChangedTime:  t0,
					ResourceBody: wantBody,
				}, testutil.CompareStructuredNode())
			} else {
				testchangeset.AssertTimeline(t, cs).
					HasEvent(resPath).
					HasNoRevision(resPath)
			}
		})
	}
}

// TestMapAuditLog_DeleteClearsStateAndReinsertPreservesBody verifies that completing a delete clears hasExisting and lastManifest, while starting an insert without a request body retains prior lastManifest.
func TestMapAuditLog_DeleteClearsStateAndReinsertPreservesBody(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	targets := newAuditMapperTestTargets()
	resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "backendServices", "bs-a")
	priorBody := mustNodeReader(t, map[string]any{"protocol": "HTTP"}).Node
	state := newAuditResourceState()
	state.lastManifest = priorBody
	state.hasExisting = true
	state.opTracker.MarkResourceRevision(resPath)

	// Insert start without a request payload falls back to lastManifest.
	csInsStart, state, err := mapAuditLog(ctx, testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
		ProjectID: "my-project", MethodName: "v1.compute.backendServices.insert",
		ResourceName: "projects/my-project/global/backendServices/bs-a",
		OperationID:  "op-ins", OperationFirst: true, Status: -1,
	}), state, targets, nil)
	if err != nil {
		t.Fatalf("insert start error = %v", err)
	}
	testchangeset.AssertTimeline(t, csInsStart).HasRevision(resPath, &khifilev6.StagingRevision{
		VerbType:     k8saudit.VerbCreate,
		StateType:    gcpcommon.RevisionStateGCPResourceProvisioning,
		ChangedTime:  t0,
		ResourceBody: priorBody,
	}, testutil.CompareStructuredNode())

	// Delete completion clears both hasExisting and lastManifest.
	csDelEnd, state, err := mapAuditLog(ctx, testlog.NewMockLog(t0.Add(time.Second), gcpcommon.GCPAuditLogFieldSet{
		ProjectID: "my-project", MethodName: "v1.compute.backendServices.delete",
		ResourceName: "projects/my-project/global/backendServices/bs-a",
		OperationID:  "op-del", OperationLast: true, Status: 0,
	}), state, targets, nil)
	if err != nil {
		t.Fatalf("delete end error = %v", err)
	}
	testchangeset.AssertTimeline(t, csDelEnd).HasRevision(resPath, &khifilev6.StagingRevision{
		VerbType:    k8saudit.VerbDelete,
		StateType:   gcpcommon.RevisionStateGCPResourceDeleted,
		ChangedTime: t0.Add(time.Second),
	}, testutil.CompareStructuredNode())
	if state.hasExisting {
		t.Errorf("state.hasExisting = true after delete, want false")
	}
	if state.lastManifest != nil {
		t.Errorf("state.lastManifest = %v after delete, want nil", state.lastManifest)
	}
}

// TestMapAuditLog_FailedInsertRecoversDeleted verifies that a failed insert LRO closes the transient Provisioning state as Deleted.
func TestMapAuditLog_FailedInsertRecoversDeleted(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	targets := newAuditMapperTestTargets()
	resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "backendServices", "bs-a")
	opInsert := gcpcommon.MustGCPOperationTimeline(ctx, resPath, "insert", "op-fail")

	_, st, err := mapAuditLog(ctx, testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
		ProjectID: "my-project", MethodName: "v1.compute.backendServices.insert",
		ResourceName: "projects/my-project/global/backendServices/bs-a",
		OperationID:  "op-fail", OperationFirst: true, Status: -1,
	}), nil, targets, nil)
	if err != nil {
		t.Fatalf("insert start error = %v", err)
	}
	csFail, _, err := mapAuditLog(ctx, testlog.NewMockLog(t0.Add(time.Second), gcpcommon.GCPAuditLogFieldSet{
		ProjectID: "my-project", MethodName: "v1.compute.backendServices.insert",
		ResourceName: "projects/my-project/global/backendServices/bs-a",
		OperationID:  "op-fail", OperationLast: true, Status: 3, StatusMessage: "UNSUPPORTED_OPERATION",
	}), st, targets, nil)
	if err != nil {
		t.Fatalf("insert end error = %v", err)
	}

	cmpBody := testutil.CompareStructuredNode()
	testchangeset.AssertTimeline(t, csFail).
		HasRevision(resPath, &khifilev6.StagingRevision{
			VerbType:    k8saudit.VerbDelete,
			StateType:   gcpcommon.RevisionStateGCPResourceDeleted,
			ChangedTime: t0.Add(time.Second),
		}, cmpBody).
		HasRevision(opInsert, &khifilev6.StagingRevision{
			VerbType:    gcpcommon.VerbOperationFinish,
			StateType:   gcpcommon.RevisionStateOperationFailed,
			ChangedTime: t0.Add(time.Second),
		}, cmpBody)
}

// TestMapAuditLog_FailedDeleteRecoversExisting verifies that a failed delete LRO on a pre-existing resource prepends ExistingLogNotFound on start and restores Existing on failure.
func TestMapAuditLog_FailedDeleteRecoversExisting(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	targets := newAuditMapperTestTargets()
	resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "backendServices", "bs-a")

	csDelStart, stDel, err := mapAuditLog(ctx, testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
		ProjectID: "my-project", MethodName: "v1.compute.backendServices.delete",
		ResourceName: "projects/my-project/global/backendServices/bs-a",
		OperationID:  "op-del", OperationFirst: true, Status: -1,
	}), nil, targets, nil)
	if err != nil {
		t.Fatalf("delete start error = %v", err)
	}
	csDelFail, _, err := mapAuditLog(ctx, testlog.NewMockLog(t0.Add(time.Second), gcpcommon.GCPAuditLogFieldSet{
		ProjectID: "my-project", MethodName: "v1.compute.backendServices.delete",
		ResourceName: "projects/my-project/global/backendServices/bs-a",
		OperationID:  "op-del", OperationLast: true, Status: 9,
	}), stDel, targets, nil)
	if err != nil {
		t.Fatalf("delete end error = %v", err)
	}

	cmpBody := testutil.CompareStructuredNode()
	testchangeset.AssertTimeline(t, csDelStart).
		HasRevision(resPath, &khifilev6.StagingRevision{
			VerbType:    k8saudit.VerbCreate,
			StateType:   gcpcommon.RevisionStateGCPResourceExistingLogNotFound,
			ChangedTime: time.Unix(0, 0),
		}, cmpBody).
		HasRevision(resPath, &khifilev6.StagingRevision{
			VerbType:    k8saudit.VerbDelete,
			StateType:   gcpcommon.RevisionStateGCPResourceDeleting,
			ChangedTime: t0,
		}, cmpBody)
	testchangeset.AssertTimeline(t, csDelFail).
		HasRevision(resPath, &khifilev6.StagingRevision{
			VerbType:    k8saudit.VerbUpdate,
			StateType:   gcpcommon.RevisionStateGCPResourceExisting,
			ChangedTime: t0.Add(time.Second),
		}, cmpBody)
}

// TestMapAuditLog_FailedPatchEmitsEventOnly verifies that a failed patch LRO records an event on the resource timeline without emitting a new revision.
func TestMapAuditLog_FailedPatchEmitsEventOnly(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	targets := newAuditMapperTestTargets()
	resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "backendServices", "bs-a")

	_, st, err := mapAuditLog(ctx, testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
		ProjectID: "my-project", MethodName: "v1.compute.backendServices.patch",
		ResourceName: "projects/my-project/global/backendServices/bs-a",
		OperationID:  "op-patch", OperationFirst: true, Status: -1,
	}), nil, targets, nil)
	if err != nil {
		t.Fatalf("patch start error = %v", err)
	}
	csFail, _, err := mapAuditLog(ctx, testlog.NewMockLog(t0.Add(time.Second), gcpcommon.GCPAuditLogFieldSet{
		ProjectID: "my-project", MethodName: "v1.compute.backendServices.patch",
		ResourceName: "projects/my-project/global/backendServices/bs-a",
		OperationID:  "op-patch", OperationLast: true, Status: 3,
	}), st, targets, nil)
	if err != nil {
		t.Fatalf("patch end error = %v", err)
	}

	testchangeset.AssertTimeline(t, csFail).
		HasEvent(resPath).
		HasNoRevision(resPath)
}

// TestMapAuditLog_EndingWithoutStartPrependsLogNotFound verifies that ending logs without a matching start prepend the corresponding LogNotFound state and fall back to the ending request body when present.
func TestMapAuditLog_EndingWithoutStartPrependsLogNotFound(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	targets := newAuditMapperTestTargets()
	cmpBody := testutil.CompareStructuredNode()

	testCases := []struct {
		desc      string
		method    string
		opID      string
		req       map[string]any
		wantPrior *khifilev6.StagingRevision
		wantFinal *khifilev6.StagingRevision
	}{
		// Missing insert start prepends ProvisioningLogNotFound before Existing.
		{
			desc:   "insert ending without start",
			method: "v1.compute.backendServices.insert",
			opID:   "op-ins",
			wantPrior: &khifilev6.StagingRevision{
				VerbType: k8saudit.VerbCreate, StateType: gcpcommon.RevisionStateGCPResourceProvisioningLogNotFound, ChangedTime: time.Unix(0, 0),
			},
			wantFinal: &khifilev6.StagingRevision{
				VerbType: k8saudit.VerbCreate, StateType: gcpcommon.RevisionStateGCPResourceExisting, ChangedTime: t0,
			},
		},
		// Missing delete start prepends DeletingLogNotFound before Deleted.
		{
			desc:   "delete ending without start",
			method: "v1.compute.backendServices.delete",
			opID:   "op-del",
			wantPrior: &khifilev6.StagingRevision{
				VerbType: k8saudit.VerbDelete, StateType: gcpcommon.RevisionStateGCPResourceDeletingLogNotFound, ChangedTime: time.Unix(0, 0),
			},
			wantFinal: &khifilev6.StagingRevision{
				VerbType: k8saudit.VerbDelete, StateType: gcpcommon.RevisionStateGCPResourceDeleted, ChangedTime: t0,
			},
		},
		// Missing patch start prepends ExistingLogNotFound and uses the ending request body when no pending manifest was cached.
		{
			desc:   "patch ending without start uses ending request body",
			method: "v1.compute.backendServices.patch",
			opID:   "op-patch",
			req:    map[string]any{"@type": "type.googleapis.com/compute.patch", "timeoutSec": "60"},
			wantPrior: &khifilev6.StagingRevision{
				VerbType: k8saudit.VerbCreate, StateType: gcpcommon.RevisionStateGCPResourceExistingLogNotFound, ChangedTime: time.Unix(0, 0),
			},
			wantFinal: &khifilev6.StagingRevision{
				VerbType: k8saudit.VerbUpdate, StateType: gcpcommon.RevisionStateGCPResourceExisting, ChangedTime: t0,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			builder := khifilev6.NewTestBuilder(id.NewGenerator())
			ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
			resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "backendServices", "bs-a")
			reqReader := mustNodeReader(t, tc.req)
			wantFinal := *tc.wantFinal
			if reqReader != nil {
				wantFinal.ResourceBody = structured.NewFieldFilterNode(reqReader.Node, []string{"@type"})
			}

			cs, _, err := mapAuditLog(ctx, testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
				ProjectID: "my-project", MethodName: tc.method,
				ResourceName: "projects/my-project/global/backendServices/bs-a",
				OperationID:  tc.opID, OperationLast: true, Status: 0, Request: reqReader,
			}), nil, targets, nil)
			if err != nil {
				t.Fatalf("mapAuditLog() error = %v", err)
			}

			testchangeset.AssertTimeline(t, cs).
				HasRevision(resPath, tc.wantPrior, cmpBody).
				HasRevision(resPath, &wantFinal, cmpBody)
		})
	}
}

// TestMapAuditLog_CAIInitialSnapshotSkipsLogNotFound verifies that a pre-seeded CAI snapshot suppresses duplicate ExistingLogNotFound revisions and restores the baseline manifest when a delete fails.
func TestMapAuditLog_CAIInitialSnapshotSkipsLogNotFound(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	targets := newAuditMapperTestTargets()
	resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "backendServices", "bs-a")
	caiBody := mustNodeReader(t, map[string]any{"protocol": "TCP"}).Node
	initial := map[string]structured.Node{"global/backendServices/bs-a": caiBody}

	csStart, st, err := mapAuditLog(ctx, testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
		ProjectID: "my-project", MethodName: "v1.compute.backendServices.delete",
		ResourceName: "projects/my-project/global/backendServices/bs-a",
		OperationID:  "op-del-cai", OperationFirst: true, Status: -1,
	}), nil, targets, initial)
	if err != nil {
		t.Fatalf("delete start error = %v", err)
	}
	csFail, _, err := mapAuditLog(ctx, testlog.NewMockLog(t0.Add(time.Second), gcpcommon.GCPAuditLogFieldSet{
		ProjectID: "my-project", MethodName: "v1.compute.backendServices.delete",
		ResourceName: "projects/my-project/global/backendServices/bs-a",
		OperationID:  "op-del-cai", OperationLast: true, Status: 9,
	}), st, targets, initial)
	if err != nil {
		t.Fatalf("delete fail error = %v", err)
	}

	if got := len(csStart.GetRevisions(resPath)); got != 1 {
		t.Fatalf("delete start staged %d revisions, want 1 (no duplicate ExistingLogNotFound)", got)
	}
	testchangeset.AssertTimeline(t, csStart).
		HasRevision(resPath, &khifilev6.StagingRevision{
			VerbType: k8saudit.VerbDelete, StateType: gcpcommon.RevisionStateGCPResourceDeleting, ChangedTime: t0, ResourceBody: caiBody,
		}, testutil.CompareStructuredNode())
	testchangeset.AssertTimeline(t, csFail).
		HasRevision(resPath, &khifilev6.StagingRevision{
			VerbType: k8saudit.VerbUpdate, StateType: gcpcommon.RevisionStateGCPResourceExisting, ChangedTime: t0.Add(time.Second), ResourceBody: caiBody,
		}, testutil.CompareStructuredNode())
}

// TestMapAuditLog_UnmatchedResourceSkipped verifies that a substring-matched audit log outside the target set returns a nil changeset.
func TestMapAuditLog_UnmatchedResourceSkipped(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	builder := khifilev6.NewTestBuilder(id.NewGenerator())
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	var l *log.Log = testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
		ProjectID:    "my-project",
		MethodName:   "v1.compute.backendServices.insert",
		ResourceName: "projects/my-project/global/backendServices/bs-a-other",
	})

	cs, _, err := mapAuditLog(ctx, l, nil, newAuditMapperTestTargets(), nil)
	if err != nil {
		t.Fatalf("mapAuditLog() error = %v", err)
	}
	if cs != nil {
		t.Errorf("expected nil changeset for unmatched resource, got %v", cs)
	}
}

// TestShortAuditMethodName verifies dot-delimited method name extraction and boundary fallback behavior.
func TestShortAuditMethodName(t *testing.T) {
	testCases := []struct {
		desc   string
		method string
		want   string
	}{
		// Standard dotted Compute Engine method returns the trailing verb.
		{desc: "standard dotted method", method: "v1.compute.backendServices.patch", want: "patch"},
		// Leading dot extracts the suffix right after index 0.
		{desc: "leading dot", method: ".insert", want: "insert"},
		// Trailing dot falls back to "unknown".
		{desc: "trailing dot", method: "v1.compute.", want: "unknown"},
		// Dotless string falls back to "unknown".
		{desc: "no dot", method: "insert", want: "unknown"},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := shortAuditMethodName(tc.method); got != tc.want {
				t.Errorf("shortAuditMethodName(%q) = %q, want %q", tc.method, got, tc.want)
			}
		})
	}
}

// TestExtractComputeRequestBody verifies nil/non-map guards, method allowlisting, and @type stripping.
func TestExtractComputeRequestBody(t *testing.T) {
	listNode, err := structured.FromGoValue([]any{"a"}, &structured.AlphabeticalGoMapKeyOrderProvider{})
	if err != nil {
		t.Fatalf("FromGoValue() error = %v", err)
	}

	testCases := []struct {
		desc   string
		reader *structured.NodeReader
		method string
		want   string
	}{
		// Nil underlying node returns nil.
		{desc: "nil node", reader: &structured.NodeReader{}, method: "insert", want: ""},
		// Non-map node returns nil.
		{desc: "list node", reader: structured.NewNodeReader(listNode), method: "insert", want: ""},
		// Non-spec method returns nil even for a map payload.
		{desc: "non-spec method", reader: mustNodeReader(t, map[string]any{"labels": "a"}), method: "setLabels", want: ""},
		// @type-only map returns nil after stripping.
		{desc: "type-only map", reader: mustNodeReader(t, map[string]any{"@type": "type.googleapis.com/x"}), method: "patch", want: ""},
		// Spec method strips @type and keeps remaining fields.
		{desc: "patch strips @type", reader: mustNodeReader(t, map[string]any{"@type": "type.googleapis.com/x", "port": "80"}), method: "patch", want: "port: \"80\"\n"},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := serializeYAML(t, extractComputeRequestBody(tc.reader, tc.method)); got != tc.want {
				t.Errorf("extractComputeRequestBody() YAML = %q, want %q", got, tc.want)
			}
		})
	}
}
