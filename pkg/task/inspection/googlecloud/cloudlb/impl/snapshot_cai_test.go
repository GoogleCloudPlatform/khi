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

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testchangeset"
)

func TestCAILBSnapshot_IngestAndMap(t *testing.T) {
	createdAt := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	updatedAt := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	startTime := time.Date(2026, 12, 15, 2, 10, 0, 0, time.UTC)

	data, err := structpb.NewStruct(map[string]any{
		"name":              "bs-a",
		"protocol":          "TCP",
		"creationTimestamp": createdAt.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("NewStruct() error = %v", err)
	}
	asset := &assetpb.Asset{
		Name:       "//compute.googleapis.com/projects/my-project/regions/us-central1/backendServices/bs-a",
		AssetType:  caiAssetTypeRegionBackendService,
		UpdateTime: timestamppb.New(updatedAt),
		Resource:   &assetpb.Resource{Data: data},
	}
	snap := gcpcommon.AssetToCAISnapshot(asset, startTime)
	idGen := id.NewGenerator()
	builder := khifilev6.NewTestBuilder(idGen)
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	ctx = khictx.WithValue(ctx, inspectioncore.IDGenerator, idGen)

	rawLogs, err := snapshotsToRawLogs(ctx, map[string]*gcpcommon.CAIAssetSnapshot{"us-central1/backendServices/bs-a": snap})
	if err != nil || len(rawLogs) != 1 {
		t.Fatalf("snapshotsToRawLogs() = (%d, %v), want (1, nil)", len(rawLogs), err)
	}

	// Ingesting a CAI snapshot assigns LogTypeCAIResourceSnapshot and a readable summary with type/scope/name.
	logCS, err := ingestCAILBSnapshotLog(ctx, rawLogs[0])
	if err != nil {
		t.Fatalf("ingestCAILBSnapshotLog() error = %v", err)
	}
	testchangeset.AssertLog(t, logCS).
		HasLogType(gcpcommon.LogTypeCAIResourceSnapshot).
		HasSummary("CAI resource snapshot: backendServices/us-central1/bs-a")

	// Mapping an active snapshot stages both the synthetic creation revision and the CAI snapshot revision under project/location/resourceType/name.
	tlCS := mapCAILBSnapshotLog(ctx, rawLogs[0], "my-project", startTime)
	wantPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "us-central1", "backendServices", "bs-a")
	wantBody := mustNodeReader(t, map[string]any{
		"name":              "bs-a",
		"protocol":          "TCP",
		"creationTimestamp": createdAt.Format(time.RFC3339),
	}).Node
	testchangeset.AssertTimeline(t, tlCS).
		HasRevision(wantPath, &khifilev6.StagingRevision{
			ChangedTime: createdAt,
			Principal:   "N/A",
			VerbType:    k8saudit.VerbCreate,
			StateType:   gcpcommon.RevisionStateGCPResourceExistingLogNotFound,
		}, testutil.CompareStructuredNode()).
		HasRevision(wantPath, &khifilev6.StagingRevision{
			ChangedTime:  updatedAt,
			Principal:    "N/A",
			VerbType:     k8saudit.VerbUpdate,
			StateType:    gcpcommon.RevisionStateGCPResourceExistingFromCAI,
			ResourceBody: wantBody,
		}, testutil.CompareStructuredNode())

	// Snapshots observed after queryStartTime are skipped so they do not retroactively populate earlier time ranges.
	if skippedCS := mapCAILBSnapshotLog(ctx, rawLogs[0], "my-project", updatedAt.Add(-time.Minute)); skippedCS != nil {
		t.Fatalf("expected nil changeset for future snapshot, got %v", skippedCS)
	}
}
