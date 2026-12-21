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
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testchangeset"
)

func buildTestCAISnapshotLog(t *testing.T, assetName string, fields map[string]any, updateTime time.Time, readTime time.Time) (*log.Log, *khifilev6.Builder) {
	t.Helper()
	data, err := structpb.NewStruct(fields)
	if err != nil {
		t.Fatalf("NewStruct() error = %v", err)
	}
	asset := &assetpb.Asset{
		Name:      assetName,
		AssetType: caiAssetTypeRegionBackendService,
		Resource:  &assetpb.Resource{Data: data},
	}
	if !updateTime.IsZero() {
		asset.UpdateTime = timestamppb.New(updateTime)
	}
	snap := gcpcommon.AssetToCAISnapshot(asset, readTime)
	idGen := id.NewGenerator()
	builder := khifilev6.NewTestBuilder(idGen)
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
	ctx = khictx.WithValue(ctx, inspectioncore.IDGenerator, idGen)

	rawLogs, err := snapshotsToRawLogs(ctx, map[string]*gcpcommon.CAIAssetSnapshot{
		"us-central1/backendServices/bs-a": snap,
		"":                                 snap,
		"ignored-nil":                      nil,
	})
	if err != nil || len(rawLogs) != 1 {
		t.Fatalf("snapshotsToRawLogs() = (%d, %v), want (1, nil)", len(rawLogs), err)
	}
	return rawLogs[0], builder
}

// TestIngestCAILBSnapshotLog verifies log type assignment and summary formatting for named assets, selfLink fallbacks, and unknown assets.
func TestIngestCAILBSnapshotLog(t *testing.T) {
	startTime := time.Date(2026, 12, 15, 2, 10, 0, 0, time.UTC)
	updatedAt := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)

	testCases := []struct {
		desc        string
		assetName   string
		fields      map[string]any
		wantSummary string
	}{
		// Standard CAI asset name produces a resourceType/scope/name summary.
		{
			desc:        "standard CAI asset name",
			assetName:   "//compute.googleapis.com/projects/my-project/regions/us-central1/backendServices/bs-a",
			fields:      map[string]any{"name": "bs-a"},
			wantSummary: "CAI resource snapshot: backendServices/us-central1/bs-a",
		},
		// Empty CAI asset name falls back to resource.data.selfLink.
		{
			desc:        "selfLink fallback",
			assetName:   "",
			fields:      map[string]any{"selfLink": "https://www.googleapis.com/compute/v1/projects/my-project/global/backendServices/bs-self"},
			wantSummary: "CAI resource snapshot: backendServices/global/bs-self",
		},
		// Missing both asset name and selfLink falls back to "unknown".
		{
			desc:        "unparseable asset falls back to unknown",
			assetName:   "invalid",
			fields:      map[string]any{"name": "bs-x"},
			wantSummary: "CAI resource snapshot: unknown",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			rawLog, builder := buildTestCAISnapshotLog(t, tc.assetName, tc.fields, updatedAt, startTime)
			ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

			logCS, err := ingestCAILBSnapshotLog(ctx, rawLog)
			if err != nil {
				t.Fatalf("ingestCAILBSnapshotLog() error = %v", err)
			}
			testchangeset.AssertLog(t, logCS).
				HasLogType(gcpcommon.LogTypeCAIResourceSnapshot).
				HasSummary(tc.wantSummary)
		})
	}
}

// TestMapCAILBSnapshotLog_StagesActiveSnapshot verifies that an active CAI snapshot stages both the synthetic creation revision and the CAI snapshot revision.
func TestMapCAILBSnapshotLog_StagesActiveSnapshot(t *testing.T) {
	createdAt := time.Date(2026, 12, 15, 1, 25, 0, 0, time.UTC)
	updatedAt := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	startTime := time.Date(2026, 12, 15, 2, 10, 0, 0, time.UTC)
	fields := map[string]any{
		"name":              "bs-a",
		"protocol":          "TCP",
		"creationTimestamp": createdAt.Format(time.RFC3339),
	}
	rawLog, builder := buildTestCAISnapshotLog(t, "//compute.googleapis.com/projects/my-project/regions/us-central1/backendServices/bs-a", fields, updatedAt, startTime)
	ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

	tlCS := mapCAILBSnapshotLog(ctx, rawLog, "my-project", startTime)

	wantPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "us-central1", "backendServices", "bs-a")
	wantBody := mustNodeReader(t, fields).Node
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
}

// TestMapCAILBSnapshotLog_EdgeCases verifies zero-timestamp fallback to queryStartTime, future-snapshot filtering, and unparseable-asset skipping.
func TestMapCAILBSnapshotLog_EdgeCases(t *testing.T) {
	updatedAt := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	startTime := time.Date(2026, 12, 15, 2, 10, 0, 0, time.UTC)

	// Missing window startTime and creationTimestamp fall back to queryStartTime instead of staging a zero timestamp.
	t.Run("zero observed time falls back to queryStartTime", func(t *testing.T) {
		data, err := structpb.NewStruct(map[string]any{"name": "bs-a"})
		if err != nil {
			t.Fatalf("NewStruct() error = %v", err)
		}
		snap := &gcpcommon.CAIAssetSnapshot{
			TemporalAsset: &assetpb.TemporalAsset{
				Asset: &assetpb.Asset{
					Name:      "//compute.googleapis.com/projects/my-project/global/backendServices/bs-a",
					AssetType: caiAssetTypeBackendService,
					Resource:  &assetpb.Resource{Data: data},
				},
			},
		}
		idGen := id.NewGenerator()
		builder := khifilev6.NewTestBuilder(idGen)
		ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
		ctx = khictx.WithValue(ctx, inspectioncore.IDGenerator, idGen)
		rawLogs, err := snapshotsToRawLogs(ctx, map[string]*gcpcommon.CAIAssetSnapshot{"global/backendServices/bs-a": snap})
		if err != nil || len(rawLogs) != 1 {
			t.Fatalf("snapshotsToRawLogs() = (%d, %v), want (1, nil)", len(rawLogs), err)
		}

		tlCS := mapCAILBSnapshotLog(ctx, rawLogs[0], "my-project", startTime)

		wantPath := cloudlb.MustGCPResourceTimeline(ctx, "my-project", "global", "backendServices", "bs-a")
		testchangeset.AssertTimeline(t, tlCS).
			HasRevision(wantPath, &khifilev6.StagingRevision{
				ChangedTime:  startTime,
				Principal:    "N/A",
				VerbType:     k8saudit.VerbCreate,
				StateType:    gcpcommon.RevisionStateGCPResourceExistingFromCAI,
				ResourceBody: mustNodeReader(t, map[string]any{"name": "bs-a"}).Node,
			}, testutil.CompareStructuredNode())
	})

	// Snapshots observed after queryStartTime are skipped so they do not retroactively populate earlier time ranges.
	t.Run("future snapshot is skipped", func(t *testing.T) {
		rawLog, builder := buildTestCAISnapshotLog(t, "//compute.googleapis.com/projects/my-project/regions/us-central1/backendServices/bs-a", map[string]any{"name": "bs-a"}, updatedAt, startTime)
		ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

		if got := mapCAILBSnapshotLog(ctx, rawLog, "my-project", updatedAt.Add(-time.Minute)); got != nil {
			t.Errorf("mapCAILBSnapshotLog() = %v, want nil", got)
		}
	})

	// Unparseable CAI asset references return nil.
	t.Run("unparseable resource returns nil", func(t *testing.T) {
		rawLog, builder := buildTestCAISnapshotLog(t, "invalid", map[string]any{"name": "bs-a"}, updatedAt, startTime)
		ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

		if got := mapCAILBSnapshotLog(ctx, rawLog, "my-project", startTime); got != nil {
			t.Errorf("mapCAILBSnapshotLog() = %v, want nil", got)
		}
	})
}
