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

func TestGroupAuditLog(t *testing.T) {
	ctx := t.Context()
	// Logs for the same resource using project number and project ID produce identical canonical group keys.
	lNum := testlog.NewMockLog(time.Now(), gcpcommon.GCPAuditLogFieldSet{
		ResourceName: "projects/123456/global/backendServices/bs-a",
	})
	lID := testlog.NewMockLog(time.Now(), gcpcommon.GCPAuditLogFieldSet{
		ResourceName: "projects/my-project/global/backendServices/bs-a",
	})
	g1 := groupAuditLog(ctx, lNum)
	g2 := groupAuditLog(ctx, lID)
	if g1 != "global/backendServices/bs-a" || g1 != g2 {
		t.Errorf("group keys = (%q, %q), want both %q", g1, g2, "global/backendServices/bs-a")
	}
}

func TestMapAuditLog_LifecycleAndEdgeCases(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	svc := newServiceIdentity("default", "svc")
	targets := buildCoreAuditTargetSet(
		cloudlb.ResourceIdentityMap{"global/fr-a": svc},
		nil,
		nil,
		cloudlb.ResourceIdentityMap{"global/bs-a": svc},
		nil,
	)

	// Full insert LRO preserves request body without @type, ignores response operation wrapper, and finishes on last=true.
	t.Run("insert LRO preserves request body and strips @type", func(t *testing.T) {
		builder := khifilev6.NewTestBuilder(id.NewGenerator())
		ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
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

		cs1, state, err := mapAuditLog(ctx, firstLog, nil, targets)
		if err != nil {
			t.Fatalf("first mapAuditLog() error = %v", err)
		}
		cs2, state, err := mapAuditLog(ctx, lastLog, state, targets)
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
		if gotBody := serializeYAML(t, state.lastManifest); gotBody != wantBody {
			t.Errorf("lastManifest YAML =\n%q\nwant:\n%q", gotBody, wantBody)
		}

		// Subsequent setLabels LRO retains the full BackendService manifest instead of replacing it with labels only.
		setLabelsStart := testlog.NewMockLog(t0.Add(2*time.Minute), gcpcommon.GCPAuditLogFieldSet{
			ProjectID:      "my-project",
			MethodName:     "v1.compute.backendServices.setLabels",
			ResourceName:   "projects/my-project/global/backendServices/bs-a",
			PrincipalEmail: "robot@example.com",
			OperationID:    "op-2",
			OperationFirst: true,
			Status:         -1,
			Request:        mustNodeReader(t, map[string]any{"@type": "type.googleapis.com/compute.setLabels", "labels": map[string]any{"k": "v"}}),
		})
		setLabelsEnd := testlog.NewMockLog(t0.Add(3*time.Minute), gcpcommon.GCPAuditLogFieldSet{
			ProjectID:      "my-project",
			MethodName:     "v1.compute.backendServices.setLabels",
			ResourceName:   "projects/my-project/global/backendServices/bs-a",
			PrincipalEmail: "robot@example.com",
			OperationID:    "op-2",
			OperationLast:  true,
			Status:         -1,
		})
		_, state, err = mapAuditLog(ctx, setLabelsStart, state, targets)
		if err != nil {
			t.Fatalf("setLabels start error = %v", err)
		}
		_, state, err = mapAuditLog(ctx, setLabelsEnd, state, targets)
		if err != nil {
			t.Fatalf("setLabels end error = %v", err)
		}
		if gotBody := serializeYAML(t, state.lastManifest); gotBody != wantBody {
			t.Errorf("lastManifest after setLabels =\n%q\nwant:\n%q", gotBody, wantBody)
		}
	})

	// Synchronous ERROR and pre-LRO operation-less NOTICE emit events only without creating or mutating revisions.
	t.Run("immediate error and pre-LRO notice do not mutate revisions", func(t *testing.T) {
		builder := khifilev6.NewTestBuilder(id.NewGenerator())
		ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
		resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "forwardingRules", "fr-a")

		for _, tc := range []struct {
			name   string
			status int
		}{
			// Pre-LRO admission notice emitted right before first=true.
			{name: "pre-LRO notice", status: -1},
			// Synchronous rejection such as INVALID_ARGUMENT or NOT_FOUND.
			{name: "sync error", status: 3},
		} {
			l := testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
				ProjectID:    "my-project",
				MethodName:   "v1.compute.globalForwardingRules.insert",
				ResourceName: "projects/my-project/global/forwardingRules/fr-a",
				Status:       tc.status,
			})
			cs, _, err := mapAuditLog(ctx, l, nil, targets)
			if err != nil {
				t.Fatalf("%s: mapAuditLog() error = %v", tc.name, err)
			}
			testchangeset.AssertTimeline(t, cs).
				HasEvent(resPath).
				HasNoRevision(resPath)
		}
	})

	// Failed insert LRO closes the transient Provisioning state as Deleted, and failed delete of a pre-existing resource restores Existing.
	t.Run("failed insert and failed delete LROs recover state", func(t *testing.T) {
		builder := khifilev6.NewTestBuilder(id.NewGenerator())
		ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
		resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "backendServices", "bs-a")
		opInsert := gcpcommon.MustGCPOperationTimeline(ctx, resPath, "insert", "op-fail")

		_, st, _ := mapAuditLog(ctx, testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
			ProjectID: "my-project", MethodName: "v1.compute.backendServices.insert",
			ResourceName: "projects/my-project/global/backendServices/bs-a",
			OperationID:  "op-fail", OperationFirst: true, Status: -1,
		}), nil, targets)
		csFail, _, _ := mapAuditLog(ctx, testlog.NewMockLog(t0.Add(time.Second), gcpcommon.GCPAuditLogFieldSet{
			ProjectID: "my-project", MethodName: "v1.compute.backendServices.insert",
			ResourceName: "projects/my-project/global/backendServices/bs-a",
			OperationID:  "op-fail", OperationLast: true, Status: 3, StatusMessage: "UNSUPPORTED_OPERATION",
		}), st, targets)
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

		// Pre-existing resource (no prior insert) failing delete starts with ExistingLogNotFound -> Deleting -> Existing.
		csDelStart, stDel, _ := mapAuditLog(ctx, testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
			ProjectID: "my-project", MethodName: "v1.compute.backendServices.delete",
			ResourceName: "projects/my-project/global/backendServices/bs-a",
			OperationID:  "op-del", OperationFirst: true, Status: -1,
		}), nil, targets)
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

		csDelFail, _, _ := mapAuditLog(ctx, testlog.NewMockLog(t0.Add(time.Second), gcpcommon.GCPAuditLogFieldSet{
			ProjectID: "my-project", MethodName: "v1.compute.backendServices.delete",
			ResourceName: "projects/my-project/global/backendServices/bs-a",
			OperationID:  "op-del", OperationLast: true, Status: 9,
		}), stDel, targets)
		testchangeset.AssertTimeline(t, csDelFail).
			HasRevision(resPath, &khifilev6.StagingRevision{
				VerbType:    k8saudit.VerbUpdate,
				StateType:   gcpcommon.RevisionStateGCPResourceExisting,
				ChangedTime: t0.Add(time.Second),
			}, cmpBody)
	})

	// Ending logs whose starting logs preceded the query window prepend the matching LogNotFound revision.
	t.Run("ending logs without start prepend LogNotFound", func(t *testing.T) {
		cmpBody := testutil.CompareStructuredNode()
		builder := khifilev6.NewTestBuilder(id.NewGenerator())
		ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
		resPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "backendServices", "bs-a")

		csIns, _, _ := mapAuditLog(ctx, testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
			ProjectID: "my-project", MethodName: "v1.compute.backendServices.insert",
			ResourceName: "projects/my-project/global/backendServices/bs-a",
			OperationID:  "op-ins", OperationLast: true, Status: -1,
		}), nil, targets)
		testchangeset.AssertTimeline(t, csIns).
			HasRevision(resPath, &khifilev6.StagingRevision{
				VerbType: k8saudit.VerbCreate, StateType: gcpcommon.RevisionStateGCPResourceProvisioningLogNotFound, ChangedTime: time.Unix(0, 0),
			}, cmpBody).
			HasRevision(resPath, &khifilev6.StagingRevision{
				VerbType: k8saudit.VerbCreate, StateType: gcpcommon.RevisionStateGCPResourceExisting, ChangedTime: t0,
			}, cmpBody)

		csDel, _, _ := mapAuditLog(ctx, testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
			ProjectID: "my-project", MethodName: "v1.compute.backendServices.delete",
			ResourceName: "projects/my-project/global/backendServices/bs-a",
			OperationID:  "op-del", OperationLast: true, Status: -1,
		}), nil, targets)
		testchangeset.AssertTimeline(t, csDel).
			HasRevision(resPath, &khifilev6.StagingRevision{
				VerbType: k8saudit.VerbDelete, StateType: gcpcommon.RevisionStateGCPResourceDeletingLogNotFound, ChangedTime: time.Unix(0, 0),
			}, cmpBody).
			HasRevision(resPath, &khifilev6.StagingRevision{
				VerbType: k8saudit.VerbDelete, StateType: gcpcommon.RevisionStateGCPResourceDeleted, ChangedTime: t0,
			}, cmpBody)
	})

	// Unmatched substring log returns nil changeset.
	t.Run("unmatched resource is skipped", func(t *testing.T) {
		builder := khifilev6.NewTestBuilder(id.NewGenerator())
		ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
		var l *log.Log = testlog.NewMockLog(t0, gcpcommon.GCPAuditLogFieldSet{
			ProjectID:    "my-project",
			MethodName:   "v1.compute.backendServices.insert",
			ResourceName: "projects/my-project/global/backendServices/bs-a-other",
		})
		cs, _, err := mapAuditLog(ctx, l, nil, targets)
		if err != nil {
			t.Fatalf("mapAuditLog() error = %v", err)
		}
		if cs != nil {
			t.Errorf("expected nil changeset for unmatched resource, got %v", cs)
		}
	})
}
