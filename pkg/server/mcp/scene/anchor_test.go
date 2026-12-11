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

package scene

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/logger"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/inspectionserver"
)

func TestMain(m *testing.M) {
	logger.InitGlobalKHILogger()
	os.Exit(m.Run())
}

func TestFormatShiftedClock(t *testing.T) {
	tm := time.Date(2026, 10, 1, 9, 30, 15, 0, time.UTC)
	testCases := []struct {
		name       string
		time       time.Time
		shiftHours float64
		want       string
	}{
		{
			name: "zero time returns empty",
			time: time.Time{},
			want: "",
		},
		{
			name:       "UTC offset 0",
			time:       tm,
			shiftHours: 0,
			want:       "09:30:15Z",
		},
		{
			name:       "positive whole-hour offset",
			time:       tm,
			shiftHours: 9,
			want:       "18:30:15 (UTC+9)",
		},
		{
			name:       "negative half-hour offset",
			time:       tm,
			shiftHours: -3.5,
			want:       "06:00:15 (UTC-3:30)",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatShiftedClock(tc.time, tc.shiftHours)
			if got != tc.want {
				t.Errorf("formatShiftedClock() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatElapsedDelta(t *testing.T) {
	testCases := []struct {
		name   string
		d      time.Duration
		signed bool
		want   string
	}{
		{
			name:   "zero unsigned",
			d:      0,
			signed: false,
			want:   "0s",
		},
		{
			name:   "zero signed",
			d:      0,
			signed: true,
			want:   "+0s",
		},
		{
			name:   "sub-second ms unsigned",
			d:      450 * time.Millisecond,
			signed: false,
			want:   "450ms",
		},
		{
			name:   "seconds signed positive",
			d:      42 * time.Second,
			signed: true,
			want:   "+42s",
		},
		{
			name:   "seconds signed negative",
			d:      -15 * time.Second,
			signed: true,
			want:   "-15s",
		},
		{
			name:   "minutes and seconds",
			d:      2*time.Minute + 30*time.Second,
			signed: false,
			want:   "2m 30s",
		},
		{
			name:   "exact minutes",
			d:      5 * time.Minute,
			signed: false,
			want:   "5m",
		},
		{
			name:   "hours and minutes",
			d:      1*time.Hour + 15*time.Minute,
			signed: true,
			want:   "+1h 15m",
		},
		{
			name:   "exact hours",
			d:      3 * time.Hour,
			signed: false,
			want:   "3h",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatElapsedDelta(tc.d, tc.signed)
			if got != tc.want {
				t.Errorf("formatElapsedDelta() = %q, want %q", got, tc.want)
			}
		})
	}
}

type anchorFixture struct {
	wb            *workbench.Workbench
	inspectionID  string
	baseTime      time.Time
	nodeTid       uint32
	podTid        uint32
	appTid        uint32
	oomLogID      uint32
	nodeRev0LogID uint32
}

func setupAnchorFixture(t *testing.T) anchorFixture {
	t.Helper()
	baseTime := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	populateTaskID := taskid.NewDefaultImplementationID[struct{}]("populate-anchor-test")
	populateTask := inspectiontaskbase.DefineInspectionTask(
		populateTaskID,
		func(_ *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[struct{}] {
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (struct{}, error) {
				if taskMode == inspectioncore.TaskModeDryRun {
					return struct{}{}, nil
				}
				metadataSet := khictx.MustGetValue(ctx, inspectionmetadata.MapContextKey)
				if header, found := typedmap.Get(metadataSet, inspectionmetadata.HeaderMetadataKey); found && header != nil {
					header.StartTimeUnixSeconds = baseTime.Unix()
					header.EndTimeUnixSeconds = baseTime.Add(1 * time.Hour).Unix()
				}

				idGen := khictx.MustGetValue(ctx, inspectioncore.IDGenerator)
				builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
				tlAcc := builder.TimelineAccumulator

				k8sPath := func(apiVersion, kind, namespace, name string) *khifilev6.TimelinePath {
					return tlAcc.GetPath(nil,
						khifilev6.PathSegment{Name: apiVersion, Type: inspectioncore.TimelineTypeAPIVersion},
						khifilev6.PathSegment{Name: kind, Type: inspectioncore.TimelineTypeKind},
						khifilev6.PathSegment{Name: namespace, Type: inspectioncore.TimelineTypeNamespace},
						khifilev6.PathSegment{Name: name, Type: inspectioncore.TimelineTypeResource},
					)
				}

				nodePath := k8sPath("core/v1", "node", "cluster-scope", "node-1")
				podPath := k8sPath("core/v1", "pod", "default", "pod-1")
				appPath := tlAcc.GetPath(podPath, khifilev6.PathSegment{Name: "app", Type: k8saudit.TimelineTypeContainer})

				recordRev := func(offset time.Duration, path *khifilev6.TimelinePath, logYAML, resourceYAML string, verb *pb.Verb, sev *pb.Severity) error {
					ts := baseTime.Add(offset)
					logBody, err := structured.FromYAML(logYAML)
					if err != nil {
						return err
					}
					resBody, err := structured.FromYAML(resourceYAML)
					if err != nil {
						return err
					}
					l := log.NewLogWithTimestamp(idGen, structured.NewNodeReader(logBody), ts)
					logCS, err := khifilev6.NewLogChangeSet(l)
					if err != nil {
						return err
					}
					logCS.SetTimestamp(ts)
					logCS.SetSeverity(sev)
					logCS.SetLogType(k8saudit.LogTypeAudit)
					if err := logCS.Flush(builder.LogAccumulator); err != nil {
						return err
					}
					tlCS := khifilev6.NewTimelineChangeSet(l)
					defer tlCS.Release()
					tlCS.AddRevision(path, &khifilev6.StagingRevision{
						ChangedTime:  ts,
						ResourceBody: resBody,
						VerbType:     verb,
						StateType:    k8saudit.RevisionStateK8sResourceExisting,
					})
					return tlCS.Flush(tlAcc, builder.LogAccumulator)
				}

				const nodeY = `apiVersion: v1
kind: Node
metadata:
  name: node-1
`
				const podY = `apiVersion: v1
kind: Pod
metadata:
  name: pod-1
`
				if err := recordRev(10*time.Minute, nodePath, nodeY, nodeY, k8saudit.VerbCreate, inspectioncore.SeverityInfo); err != nil {
					return struct{}{}, err
				}
				if err := recordRev(20*time.Minute, nodePath, nodeY, nodeY, k8saudit.VerbPatch, inspectioncore.SeverityWarning); err != nil {
					return struct{}{}, err
				}
				if err := recordRev(12*time.Minute, podPath, podY, podY, k8saudit.VerbCreate, inspectioncore.SeverityInfo); err != nil {
					return struct{}{}, err
				}

				oomTime := baseTime.Add(25 * time.Minute)
				logBody, err := structured.FromYAML("message: OOM\n")
				if err != nil {
					return struct{}{}, err
				}
				l := log.NewLogWithTimestamp(idGen, structured.NewNodeReader(logBody), oomTime)
				logCS, err := khifilev6.NewLogChangeSet(l)
				if err != nil {
					return struct{}{}, err
				}
				logCS.SetTimestamp(oomTime)
				logCS.SetSeverity(inspectioncore.SeverityError)
				logCS.SetLogType(k8saudit.LogTypeEvent)
				logCS.SetSummary("OOM")
				if err := logCS.Flush(builder.LogAccumulator); err != nil {
					return struct{}{}, err
				}
				tlCS := khifilev6.NewTimelineChangeSet(l)
				defer tlCS.Release()
				tlCS.AddEvent(podPath)
				tlCS.AddEvent(appPath)
				if err := tlCS.Flush(tlAcc, builder.LogAccumulator); err != nil {
					return struct{}{}, err
				}
				return struct{}{}, nil
			}
		},
		coretask.ProvidesTag(inspectiontaskbase.TagTimelineMapper),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, true),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionFeatureFlag, true),
	)

	srv, inspectionID := inspectionserver.NewServerWithInspection(t, populateTask)
	indexMgr := workbench.NewInspectionIndexManager(srv, t.TempDir())
	mgr := workbench.NewWorkbenchManager(srv, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)

	ctx := context.Background()
	wb, err := mgr.Open(ctx, inspectionID, workbench.AccessorMCP, func(apiv1.OpenWorkbenchResponse_Stage, float64, string) error { return nil })
	if err != nil {
		t.Fatalf("mgr.Open() error = %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if state, _, _, _ := wb.IndexStatus(); state == workbench.IndexStateBuilding {
			_ = wb.AwaitIndex(cleanupCtx)
		}
		wb.Close()
	})
	if err := wb.AwaitIndex(ctx); err != nil {
		t.Fatalf("wb.AwaitIndex() error = %v", err)
	}

	idx := wb.SearchIndex()
	var nodeTid, podTid, appTid, oomLogID uint32
	for _, tl := range idx.Timelines {
		switch tl.Name {
		case "node-1":
			nodeTid = tl.ID
		case "pod-1":
			podTid = tl.ID
		case "app":
			appTid = tl.ID
		}
	}
	for i := range idx.Logs {
		if idx.InternPool.ResolveStringFromID(idx.Logs[i].SummaryStringID) == "OOM" {
			oomLogID = idx.Logs[i].ID
			break
		}
	}
	nodeRev0Bounds, err := wb.ResolveRevisionBounds(nodeTid, 0)
	if err != nil {
		t.Fatalf("wb.ResolveRevisionBounds(nodeTid, 0) error = %v", err)
	}
	return anchorFixture{
		wb:            wb,
		inspectionID:  inspectionID,
		baseTime:      baseTime,
		nodeTid:       nodeTid,
		podTid:        podTid,
		appTid:        appTid,
		oomLogID:      oomLogID,
		nodeRev0LogID: nodeRev0Bounds.Revision.LogID,
	}
}

func TestResolveAnchor(t *testing.T) {
	fx := setupAnchorFixture(t)
	applied := fx.wb.ResolveFilter(workbench.Filter{})
	rawFilter := workbench.Filter{}

	revZero := 0
	revOne := 1
	nodeRev1Bounds, err := fx.wb.ResolveRevisionBounds(fx.nodeTid, 1)
	if err != nil {
		t.Fatalf("wb.ResolveRevisionBounds(nodeTid, 1) error = %v", err)
	}
	fallbackTime := fx.baseTime.Add(5 * time.Minute)
	oomTime := fx.baseTime.Add(25 * time.Minute)
	nodeRev0Time := fx.baseTime.Add(10 * time.Minute)
	nodeRev1Time := fx.baseTime.Add(20 * time.Minute)
	invalidAnchorErr := strings.Join([]string{
		"Error: INVALID_ANCHOR",
		"",
		"- Specify at least one of `logId`, `revisionIndex`, or `time` in `test`.",
	}, "\n")
	idx := fx.wb.SearchIndex()
	linkedHintOrder := []uint32{fx.podTid, fx.appTid}
	slices.Sort(linkedHintOrder)
	linkedHints := make([]string, len(linkedHintOrder))
	for i, tid := range linkedHintOrder {
		linkedHints[i] = formatTimelineHint(idx, tid)
	}
	unlinkedTimelineErr := strings.Join([]string{
		"Error: INVALID_ANCHOR",
		"",
		fmt.Sprintf("- Log %d is not linked to timeline %s in `test`.", fx.oomLogID, formatTimelineHint(idx, fx.nodeTid)),
		fmt.Sprintf("- Timelines linked to log %d: %s.", fx.oomLogID, strings.Join(linkedHints, ", ")),
		"- Use one of the linked timeline IDs above, omit `timelineId` to auto-select the most specific linked row, or pin the log on a linked row and use `connectors` to point to another row.",
	}, "\n")

	testCases := []struct {
		name    string
		anchor  Anchor
		want    resolvedAnchorPoint
		wantErr string
	}{
		{
			name:   "resolves log anchor with auto-selected leaf timeline",
			anchor: Anchor{LogID: idStr(fx.oomLogID)},
			want: resolvedAnchorPoint{
				time:       oomTime,
				timelineID: fx.appTid,
				logID:      fx.oomLogID,
			},
		},
		// Accepts an explicit linked timelineId when the log is linked to both parent pod and child container timelines.
		{
			name: "resolves log anchor with explicit linked pod timeline",
			anchor: Anchor{
				LogID:      idStr(fx.oomLogID),
				TimelineID: idStr(fx.podTid),
			},
			want: resolvedAnchorPoint{
				time:       oomTime,
				timelineID: fx.podTid,
				logID:      fx.oomLogID,
			},
		},
		// Resolves a time anchor with an explicit existing timelineId for steady-state pin support.
		{
			name: "resolves time anchor with explicit existing timelineId",
			anchor: Anchor{
				TimelineID: idStr(fx.nodeTid),
				Time:       &fallbackTime,
			},
			want: resolvedAnchorPoint{
				time:       fallbackTime,
				timelineID: fx.nodeTid,
			},
		},
		// Rejects a time anchor referencing an unknown timelineId with TIMELINE_NOT_FOUND.
		{
			name: "returns TIMELINE_NOT_FOUND when time anchor specifies unknown timelineId",
			anchor: Anchor{
				TimelineID: "999999",
				Time:       &fallbackTime,
			},
			wantErr: strings.Join([]string{
				"Error: TIMELINE_NOT_FOUND",
				"",
				"- No timeline with ID 999999 exists in inspection `" + fx.inspectionID + "`.",
				"- Use a timeline ID from `search_timelines` or `search_logs`.",
			}, "\n"),
		},
		// Rejects an existing timelineId not linked to the log and reports candidate linked timelines.
		{
			name: "returns INVALID_ANCHOR when explicit timelineId is not linked to logId",
			anchor: Anchor{
				LogID:      idStr(fx.oomLogID),
				TimelineID: idStr(fx.nodeTid),
			},
			wantErr: unlinkedTimelineErr,
		},
		{
			name: "resolves revision anchor start edge",
			anchor: Anchor{
				TimelineID:    idStr(fx.nodeTid),
				RevisionIndex: &revZero,
				RevisionEdge:  RevisionEdgeStart,
			},
			want: resolvedAnchorPoint{
				time:          nodeRev0Time,
				timelineID:    fx.nodeTid,
				logID:         fx.nodeRev0LogID,
				revisionIndex: &revZero,
			},
		},
		{
			name: "resolves revision anchor end edge",
			anchor: Anchor{
				TimelineID:    idStr(fx.nodeTid),
				RevisionIndex: &revZero,
				RevisionEdge:  RevisionEdgeEnd,
			},
			want: resolvedAnchorPoint{
				time:          nodeRev1Time,
				timelineID:    fx.nodeTid,
				logID:         fx.nodeRev0LogID,
				revisionIndex: &revZero,
			},
		},
		// Prefers logId over revisionIndex and time when all three are specified on a linked timeline.
		{
			name: "prefers logId over revisionIndex and time when multiple fields are set",
			anchor: Anchor{
				TimelineID:    idStr(fx.podTid),
				LogID:         idStr(fx.oomLogID),
				RevisionIndex: &revZero,
				Time:          &fallbackTime,
			},
			want: resolvedAnchorPoint{
				time:       oomTime,
				timelineID: fx.podTid,
				logID:      fx.oomLogID,
			},
		},
		{
			name: "prefers revisionIndex over time when both are set",
			anchor: Anchor{
				TimelineID:    idStr(fx.nodeTid),
				RevisionIndex: &revZero,
				Time:          &fallbackTime,
			},
			want: resolvedAnchorPoint{
				time:          nodeRev0Time,
				timelineID:    fx.nodeTid,
				logID:         fx.nodeRev0LogID,
				revisionIndex: &revZero,
			},
		},
		{
			name:    "returns INVALID_ANCHOR when no fields are set",
			anchor:  Anchor{},
			wantErr: invalidAnchorErr,
		},
		{
			name:    "returns INVALID_ANCHOR when only zero time is set",
			anchor:  Anchor{Time: &time.Time{}},
			wantErr: invalidAnchorErr,
		},
		// Rejects non-numeric logId string with INVALID_ARGUMENT.
		{
			name:   "returns INVALID_ARGUMENT when logId is non-numeric",
			anchor: Anchor{LogID: "not-a-number"},
			wantErr: strings.Join([]string{
				"Error: INVALID_ARGUMENT",
				"",
				"- `test.logId` must be a positive integer ID string, got `not-a-number`.",
			}, "\n"),
		},
		// Rejects zero timelineId string with INVALID_ARGUMENT.
		{
			name:   "returns INVALID_ARGUMENT when timelineId is zero",
			anchor: Anchor{TimelineID: "0", Time: &fallbackTime},
			wantErr: strings.Join([]string{
				"Error: INVALID_ARGUMENT",
				"",
				"- `test.timelineId` must be a positive integer ID string, got `0`.",
			}, "\n"),
		},
		// Rejects a time anchor whose explicit timelineId does not exist in the inspection.
		{
			name: "returns TIMELINE_NOT_FOUND when time anchor timelineId is unknown",
			anchor: Anchor{
				TimelineID: "999999",
				Time:       &fallbackTime,
			},
			wantErr: strings.Join([]string{
				"Error: TIMELINE_NOT_FOUND",
				"",
				"- No timeline with ID 999999 exists in inspection `" + fx.inspectionID + "`.",
				"- Use a timeline ID from `search_timelines` or `search_logs`.",
			}, "\n"),
		},
		// Rejects log anchor referencing an unknown timelineId with TIMELINE_NOT_FOUND.
		{
			name:   "returns TIMELINE_NOT_FOUND when log anchor specifies unknown timelineId",
			anchor: Anchor{LogID: idStr(fx.oomLogID), TimelineID: "999999"},
			wantErr: strings.Join([]string{
				"Error: TIMELINE_NOT_FOUND",
				"",
				"- No timeline with ID 999999 exists in inspection `" + fx.inspectionID + "`.",
				"- Use a timeline ID from `search_timelines` or `search_logs`.",
			}, "\n"),
		},
		// Rejects revisionIndex anchor without timelineId with INVALID_ANCHOR.
		{
			name:   "returns INVALID_ANCHOR when revisionIndex omits timelineId",
			anchor: Anchor{RevisionIndex: &revZero},
			wantErr: strings.Join([]string{
				"Error: INVALID_ANCHOR",
				"",
				"- `test.timelineId` is required when specifying `revisionIndex`.",
			}, "\n"),
		},
		// Rejects revision anchor specifying an unsupported revisionEdge with INVALID_ANCHOR.
		{
			name: "returns INVALID_ANCHOR when revisionEdge is unsupported",
			anchor: Anchor{
				TimelineID:    idStr(fx.nodeTid),
				RevisionIndex: &revZero,
				RevisionEdge:  "middle",
			},
			wantErr: strings.Join([]string{
				"Error: INVALID_ANCHOR",
				"",
				"- Unsupported `test.revisionEdge` `middle` (use `start` or `end`).",
			}, "\n"),
		},
		// Falls back to applied filter end time for end-edge anchors on the latest revision.
		{
			name: "resolves last revision end edge to applied end time",
			anchor: Anchor{
				TimelineID:    idStr(fx.nodeTid),
				RevisionIndex: &revOne,
				RevisionEdge:  RevisionEdgeEnd,
			},
			want: resolvedAnchorPoint{
				time:          applied.EndTime,
				timelineID:    fx.nodeTid,
				logID:         nodeRev1Bounds.Revision.LogID,
				revisionIndex: &revOne,
			},
		},
	}

	rc := &sceneContext{
		wb:           fx.wb,
		idx:          idx,
		inspectionID: fx.inspectionID,
		spec:         &Spec{Filter: rawFilter},
		applied:      applied,
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, errRes, err := rc.resolveAnchor(context.Background(), "test", tc.anchor)
			if err != nil {
				t.Fatalf("resolveAnchor() unexpected error = %v", err)
			}
			if tc.wantErr != "" {
				if errRes == nil || !errRes.IsError || len(errRes.Content) == 0 {
					t.Fatalf("resolveAnchor() errRes = %+v, want error result", errRes)
				}
				tcText, ok := errRes.Content[0].(*mcpsdk.TextContent)
				if !ok {
					t.Fatalf("errRes.Content[0] = %T, want *mcpsdk.TextContent", errRes.Content[0])
				}
				if diff := cmp.Diff(tc.wantErr, tcText.Text); diff != "" {
					t.Errorf("resolveAnchor() error mismatch (-want +got):\n%s", diff)
				}
				return
			}
			if errRes != nil {
				t.Fatalf("resolveAnchor() unexpected tool error = %+v", errRes)
			}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(resolvedAnchorPoint{})); diff != "" {
				t.Errorf("resolveAnchor() mismatch (-want +got):\n%s", diff)
			}
		})
	}

	// Keeps the latest revision timestamp when applied.EndTime is non-zero and not after bounds.Revision.Time.
	t.Run("keeps last revision time when applied end time is earlier", func(t *testing.T) {
		earlierApplied := applied
		earlierApplied.EndTime = fx.baseTime.Add(5 * time.Minute)
		got, errRes, err := resolveRevisionAnchor(context.Background(), fx.wb, revisionAnchorParams{
			inspectionID:     fx.inspectionID,
			applied:          earlierApplied,
			fieldPath:        "test",
			anchor:           Anchor{TimelineID: idStr(fx.nodeTid), RevisionIndex: &revOne, RevisionEdge: RevisionEdgeEnd},
			anchorTimelineID: fx.nodeTid,
		})
		if err != nil || errRes != nil {
			t.Fatalf("resolveRevisionAnchor() failed: err=%v errRes=%+v", err, errRes)
		}
		if !got.time.Equal(nodeRev1Time) {
			t.Errorf("resolveRevisionAnchor() time = %v, want %v", got.time, nodeRev1Time)
		}
	})
}

// Verifies scoped timeline resolution styles descendants when includeSubtree is true without adding unrequested or excluded descendants to autoInclude.
func TestResolveScopedTimelineIDs(t *testing.T) {
	fx := setupAnchorFixture(t)
	ctx := context.Background()

	type scopedOutcome struct {
		MatchedIDs  []uint32
		AutoInclude []uint32
	}

	testCases := []struct {
		name        string
		opts        scopedTimelineOptions
		want        scopedOutcome
		wantErrCode string
	}{
		// Styles only the directly matched pod-1 row when includeSubtree is false.
		{
			name: "timelineQuery without includeSubtree does not include descendants",
			opts: scopedTimelineOptions{
				inspectionID:   fx.inspectionID,
				fieldPath:      "annotations.rowHighlights[0]",
				query:          `name == "pod-1"`,
				includeSubtree: false,
			},
			want: scopedOutcome{
				MatchedIDs:  []uint32{fx.podTid},
				AutoInclude: []uint32{fx.podTid},
			},
		},
		// Styles pod-1 and descendant app via timelineQuery while auto-including only the matched root pod-1.
		{
			name: "timelineQuery with includeSubtree styles descendants without auto-including them",
			opts: scopedTimelineOptions{
				inspectionID:   fx.inspectionID,
				fieldPath:      "annotations.rowHighlights[0]",
				query:          `name == "pod-1"`,
				includeSubtree: true,
			},
			want: scopedOutcome{
				MatchedIDs:  []uint32{fx.podTid, fx.appTid},
				AutoInclude: []uint32{fx.podTid},
			},
		},
		// Auto-includes only the root pod-1 when timelineQuery matches both parent pod-1 and child app.
		{
			name: "timelineQuery matching both parent and child keeps only root in autoInclude",
			opts: scopedTimelineOptions{
				inspectionID:   fx.inspectionID,
				fieldPath:      "annotations.rowHighlights[0]",
				query:          `path["resource"] == "pod-1"`,
				includeSubtree: true,
			},
			want: scopedOutcome{
				MatchedIDs:  []uint32{fx.podTid, fx.appTid},
				AutoInclude: []uint32{fx.podTid},
			},
		},
		// Styles pod-1 and descendant app via path["resource"] query without auto-including descendant app even when excluded by timelineExclusionQuery.
		{
			name: "timelineQuery matching resource subtree respects timelineExclusionQuery and avoids resurrecting excluded child",
			opts: scopedTimelineOptions{
				inspectionID:           fx.inspectionID,
				fieldPath:              "annotations.rowHighlights[0]",
				query:                  `path["resource"] == "pod-1"`,
				timelineExclusionQuery: `name == "app"`,
				includeSubtree:         true,
			},
			want: scopedOutcome{
				MatchedIDs:  []uint32{fx.podTid, fx.appTid},
				AutoInclude: []uint32{fx.podTid},
			},
		},
		// Omits excluded root and descendants from autoInclude when timelineExclusionQuery excludes the matched root itself.
		{
			name: "timelineExclusionQuery matching root suppresses autoInclude entirely",
			opts: scopedTimelineOptions{
				inspectionID:           fx.inspectionID,
				fieldPath:              "annotations.rowHighlights[0]",
				query:                  `path["resource"] == "pod-1"`,
				timelineExclusionQuery: `name == "pod-1"`,
				includeSubtree:         true,
			},
			want: scopedOutcome{
				MatchedIDs:  []uint32{fx.podTid, fx.appTid},
				AutoInclude: []uint32{},
			},
		},
		// Styles pod-1 and descendant app via explicit timelineIds while auto-including only explicitly targeted pod-1.
		{
			name: "explicit timelineIds with includeSubtree does not auto-include unrequested descendants",
			opts: scopedTimelineOptions{
				inspectionID:   fx.inspectionID,
				fieldPath:      "annotations.rowHighlights[0]",
				timelineIDs:    []string{idStr(fx.podTid)},
				includeSubtree: true,
			},
			want: scopedOutcome{
				MatchedIDs:  []uint32{fx.podTid, fx.appTid},
				AutoInclude: []uint32{fx.podTid},
			},
		},
		// Rejects non-numeric string entries in scoped timelineIds with INVALID_ARGUMENT.
		{
			name: "invalid string ID in timelineIds returns INVALID_ARGUMENT",
			opts: scopedTimelineOptions{
				inspectionID: fx.inspectionID,
				fieldPath:    "annotations.rowHighlights[0]",
				timelineIDs:  []string{"bad-id"},
			},
			wantErrCode: "INVALID_ARGUMENT",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			autoInclude := roaring.NewBitmap()
			ids, errRes, err := resolveScopedTimelineIDs(ctx, fx.wb, tc.opts, autoInclude)
			if err != nil {
				t.Fatalf("resolveScopedTimelineIDs() unexpected error = %v", err)
			}
			if tc.wantErrCode != "" {
				assertToolErrorCode(t, errRes, tc.wantErrCode)
				return
			}
			if errRes != nil {
				t.Fatalf("resolveScopedTimelineIDs() unexpected tool error = %+v", errRes)
			}
			got := scopedOutcome{
				MatchedIDs:  ids,
				AutoInclude: autoInclude.ToArray(),
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("resolveScopedTimelineIDs() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func assertToolErrorCode(t *testing.T, errRes *mcpsdk.CallToolResult, wantCode string) {
	t.Helper()
	if errRes == nil || !errRes.IsError || len(errRes.Content) == 0 {
		t.Fatalf("errRes = %+v, want %s", errRes, wantCode)
	}
	txt := errRes.Content[0].(*mcpsdk.TextContent).Text
	if !strings.HasPrefix(txt, "Error: "+wantCode) {
		t.Errorf("error text = %q, want prefix Error: %s", txt, wantCode)
	}
}

// TestFormatLinkedTimelineHints verifies deterministic sorting, path formatting, missing-segment fallback, and truncation past maxLinkedTimelineHints.
func TestFormatLinkedTimelineHints(t *testing.T) {
	fx := setupAnchorFixture(t)
	idx := fx.wb.SearchIndex()

	testCases := []struct {
		name string
		ids  []uint32
		want string
	}{
		// Sorts timeline IDs ascending, keeps all 10 entries at the exact cap without truncating, and falls back to bare IDs when segments are missing.
		{
			name: "sorts IDs up to maxLinkedTimelineHints with missing-segment fallback",
			ids:  []uint32{100009, 100008, 100007, 100006, 100005, 100004, 100003, 100002, 100001, fx.nodeTid},
			want: strings.Join([]string{
				formatTimelineHint(idx, fx.nodeTid),
				"`100001`",
				"`100002`",
				"`100003`",
				"`100004`",
				"`100005`",
				"`100006`",
				"`100007`",
				"`100008`",
				"`100009`",
			}, ", "),
		},
		// Caps displayed hints at maxLinkedTimelineHints and appends the remaining count.
		{
			name: "caps output past maxLinkedTimelineHints",
			ids:  []uint32{100011, 100010, 100009, 100008, 100007, 100006, 100005, 100004, 100003, 100002, 100001, fx.nodeTid},
			want: strings.Join([]string{
				formatTimelineHint(idx, fx.nodeTid),
				"`100001`",
				"`100002`",
				"`100003`",
				"`100004`",
				"`100005`",
				"`100006`",
				"`100007`",
				"`100008`",
				"`100009`",
			}, ", ") + " (and 2 more)",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatLinkedTimelineHints(idx, tc.ids)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("formatLinkedTimelineHints() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
