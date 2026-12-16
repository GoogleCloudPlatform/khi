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

package mcp

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/inspectionserver"
)

type evidenceManifestFixture struct {
	handler      *WorkbenchHandler
	inspectionID string
	podID        string
	revLogID     string
	evtLogID     string
}

// TestWorkbenchHandler_HandleRenderTimelines_ResolvedEvidenceManifest verifies handleRenderTimelines resolves revision and log insertIds into the Markdown evidence manifest table and clamps expiry to scene TTL.
func TestWorkbenchHandler_HandleRenderTimelines_ResolvedEvidenceManifest(t *testing.T) {
	baseTime := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	fx := setupEvidenceManifestFixture(t, baseTime)
	beforeRender := time.Now().UTC().Truncate(time.Second)
	revZero := 0

	res, _, err := fx.handler.handleRenderTimelines(context.Background(), nil, RenderTimelinesInput{
		InspectionID: fx.inspectionID,
		TimelineIDs:  []string{fx.podID},
		Annotations: &scene.Annotations{
			Markers: []scene.MarkerAnnotation{
				{
					Anchor: scene.Anchor{TimelineID: fx.podID, RevisionIndex: &revZero},
					Label:  "Spec patched",
				},
			},
			DiffExcerpts: []scene.DiffExcerpt{
				{
					Revision: scene.RevisionRef{TimelineID: fx.podID, RevisionIndex: 0},
					Paths:    []string{"$.spec.image"},
					Note:     "Image bumped to v2",
				},
			},
			LogExcerpts: []scene.LogExcerpt{
				{
					LogID:      fx.evtLogID,
					TimelineID: fx.podID,
					Note:       "OOM termination",
				},
			},
		},
	})

	if err != nil || res.IsError {
		t.Fatalf("handleRenderTimelines() failed: err=%v res=%+v", err, res)
	}
	gotText := res.Content[1].(*mcpsdk.TextContent).Text
	_, afterHeading, ok := strings.Cut(gotText, "## Resolved evidence")
	if !ok {
		t.Fatalf("render_timelines output missing ## Resolved evidence section:\n%s", gotText)
	}
	tableBlock, _, _ := strings.Cut(afterHeading, "## Applied filter")
	gotTable := strings.TrimSpace(tableBlock)
	wantTable := strings.Join([]string{
		"| Badge | Kind | UTC Time | Resource | Principal | KHI Pointer (timelineId / logId / revisionIndex) | Cloud Logging insertId | Label |",
		"| --- | --- | --- | --- | --- | --- | --- | --- |",
		"| E1 | diff | 2026-10-01T09:10:00Z | pod · default/web-1 | ci-bot | timelineId=" + fx.podID + " / logId=" + fx.revLogID + " / revisionIndex=0 | `audit-rev-001` | Patch · Resource exists — Image bumped to v2 |",
		"| E2 | log | 2026-10-01T09:15:00Z | pod · default/web-1 | - | timelineId=" + fx.podID + " / logId=" + fx.evtLogID + " | `evt-crash-002` | k8s event · ERROR — OOM termination |",
	}, "\n")
	if diff := cmp.Diff(wantTable, gotTable); diff != "" {
		t.Errorf("resolved evidence table mismatch (-want +got):\n%s", diff)
	}
	_, _, _, expiresAtStr := extractRenderedSceneMetadata(t, gotText)
	expiresAt, parseErr := time.Parse(time.RFC3339, expiresAtStr)
	if parseErr != nil {
		t.Fatalf("Expires at %q failed RFC3339 parse: %v", expiresAtStr, parseErr)
	}
	if expiresAt.After(beforeRender.Add(10 * time.Minute)) {
		t.Errorf("Expires at = %v, want clamped to shorter 5m scene TTL (<= %v)", expiresAt, beforeRender.Add(10*time.Minute))
	}
}

func setupEvidenceManifestFixture(t *testing.T, baseTime time.Time) evidenceManifestFixture {
	t.Helper()
	srv, inspectionID := inspectionserver.NewServerWithInspection(t, newEvidenceManifestPopulateTask(baseTime))
	indexMgr := workbench.NewInspectionIndexManager(srv, t.TempDir())
	mgr := workbench.NewWorkbenchManager(srv, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)

	fakePNG := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	renderer := &fakeTimelineImageRenderer{
		result: &TimelineRenderResult{
			PNGBytes:        fakePNG,
			RenderedCount:   4,
			TotalMatched:    4,
			ViewStartTimeMs: baseTime.UnixMilli(),
			ViewEndTimeMs:   baseTime.Add(1 * time.Hour).UnixMilli(),
		},
	}
	handler := NewWorkbenchHandler(WorkbenchHandlerConfig{
		Manager:    mgr,
		Renderer:   renderer,
		AssetStore: NewAssetStore(testAssetBaseURL, DefaultAssetTTL),
		SceneStore: scene.NewStore(5 * time.Minute),
		BaseURL:    testServerBaseURL,
	})

	wb, toolRes, err := handler.acquireWorkbench(context.Background(), inspectionID)
	if err != nil || toolRes != nil {
		t.Fatalf("acquireWorkbench() failed: err=%v toolRes=%v", err, toolRes)
	}
	var podID uint32
	for tlID, tl := range wb.SearchIndex().TimelineMap {
		if tl != nil && tl.Name == "web-1" {
			podID = tlID
			break
		}
	}
	var evtLogID uint32
	for i := range wb.SearchIndex().Logs {
		if wb.SearchIndex().InternPool.ResolveStringFromID(wb.SearchIndex().Logs[i].SummaryStringID) == "Container OOMKilled" {
			evtLogID = wb.SearchIndex().Logs[i].ID
			break
		}
	}
	revBounds, err := wb.ResolveRevisionBounds(podID, 0)
	if err != nil {
		t.Fatalf("ResolveRevisionBounds() failed: %v", err)
	}
	return evidenceManifestFixture{
		handler:      handler,
		inspectionID: inspectionID,
		podID:        strconv.FormatUint(uint64(podID), 10),
		revLogID:     strconv.FormatUint(uint64(revBounds.Revision.LogID), 10),
		evtLogID:     strconv.FormatUint(uint64(evtLogID), 10),
	}
}

func newEvidenceManifestPopulateTask(baseTime time.Time) coretask.UntypedTask {
	populateTaskID := taskid.NewDefaultImplementationID[struct{}]("populate-render-evidence-manifest")
	return inspectiontaskbase.DefineInspectionTask(
		populateTaskID,
		func(_ *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[struct{}] {
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (struct{}, error) {
				if taskMode == inspectioncore.TaskModeDryRun {
					return struct{}{}, nil
				}
				return struct{}{}, populateEvidenceManifestInspection(ctx, baseTime)
			}
		},
		coretask.ProvidesTag(inspectiontaskbase.TagTimelineMapper),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, true),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionFeatureFlag, true),
	)
}

func populateEvidenceManifestInspection(ctx context.Context, baseTime time.Time) error {
	metadataSet := khictx.MustGetValue(ctx, inspectionmetadata.MapContextKey)
	if header, found := typedmap.Get(metadataSet, inspectionmetadata.HeaderMetadataKey); found && header != nil {
		header.StartTimeUnixSeconds = baseTime.Unix()
		header.EndTimeUnixSeconds = baseTime.Add(1 * time.Hour).Unix()
	}
	idGen := khictx.MustGetValue(ctx, inspectioncore.IDGenerator)
	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
	tlAcc := builder.TimelineAccumulator
	podPath := tlAcc.GetPath(nil,
		khifilev6.PathSegment{Name: "core/v1", Type: inspectioncore.TimelineTypeAPIVersion},
		khifilev6.PathSegment{Name: "pod", Type: inspectioncore.TimelineTypeKind},
		khifilev6.PathSegment{Name: "default", Type: inspectioncore.TimelineTypeNamespace},
		khifilev6.PathSegment{Name: "web-1", Type: inspectioncore.TimelineTypeResource},
	)

	revTS := baseTime.Add(10 * time.Minute)
	revLog, auditBody, err := flushEvidenceFixtureLog(builder, idGen, revTS, `insertId: audit-rev-001
spec:
  image: v2
`, inspectioncore.SeverityInfo, k8saudit.LogTypeAudit, "Pod spec updated")
	if err != nil {
		return err
	}
	revTLCS := khifilev6.NewTimelineChangeSet(revLog)
	defer revTLCS.Release()
	revTLCS.AddRevision(podPath, &khifilev6.StagingRevision{
		ChangedTime:  revTS,
		ResourceBody: auditBody,
		Principal:    "ci-bot",
		VerbType:     k8saudit.VerbPatch,
		StateType:    k8saudit.RevisionStateK8sResourceExisting,
	})
	if err := revTLCS.Flush(tlAcc, builder.LogAccumulator); err != nil {
		return err
	}

	evtTS := baseTime.Add(15 * time.Minute)
	evtLog, _, err := flushEvidenceFixtureLog(builder, idGen, evtTS, `insertId: evt-crash-002
message: OOMKilled
`, inspectioncore.SeverityError, k8saudit.LogTypeEvent, "Container OOMKilled")
	if err != nil {
		return err
	}
	evtTLCS := khifilev6.NewTimelineChangeSet(evtLog)
	defer evtTLCS.Release()
	evtTLCS.AddEvent(podPath)
	return evtTLCS.Flush(tlAcc, builder.LogAccumulator)
}

func flushEvidenceFixtureLog(
	builder *khifilev6.Builder,
	idGen *id.Generator,
	ts time.Time,
	yamlBody string,
	severity *pb.Severity,
	logType *pb.LogType,
	summary string,
) (*log.Log, structured.Node, error) {
	body, err := structured.FromYAML(yamlBody)
	if err != nil {
		return nil, nil, err
	}
	entry := log.NewLogWithTimestamp(idGen, structured.NewNodeReader(body), ts)
	logCS, err := khifilev6.NewLogChangeSet(entry)
	if err != nil {
		return nil, nil, err
	}
	logCS.SetTimestamp(ts)
	logCS.SetSeverity(severity)
	logCS.SetLogType(logType)
	logCS.SetSummary(summary)
	if err := logCS.Flush(builder.LogAccumulator); err != nil {
		return nil, nil, err
	}
	return entry, body, nil
}
