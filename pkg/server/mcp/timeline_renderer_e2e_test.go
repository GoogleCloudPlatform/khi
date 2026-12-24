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
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1/apiv1connect"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/server"
	serverapiv1 "github.com/GoogleCloudPlatform/khi/pkg/server/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/server/cdp"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/inspectionserver"
)

type timelineFixtureRecorder struct {
	baseTime time.Time
	idGen    *id.Generator
	builder  *khifilev6.Builder
	err      error
}

func (r *timelineFixtureRecorder) k8sPath(apiVersion, kind, namespace, name string) *khifilev6.TimelinePath {
	return r.builder.TimelineAccumulator.GetPath(nil,
		khifilev6.PathSegment{Name: apiVersion, Type: inspectioncore.TimelineTypeAPIVersion},
		khifilev6.PathSegment{Name: kind, Type: inspectioncore.TimelineTypeKind},
		khifilev6.PathSegment{Name: namespace, Type: inspectioncore.TimelineTypeNamespace},
		khifilev6.PathSegment{Name: name, Type: inspectioncore.TimelineTypeResource},
	)
}

func (r *timelineFixtureRecorder) childPath(parent *khifilev6.TimelinePath, name string, timelineType *pb.TimelineType) *khifilev6.TimelinePath {
	return r.builder.TimelineAccumulator.GetPath(parent, khifilev6.PathSegment{Name: name, Type: timelineType})
}

func (r *timelineFixtureRecorder) addRevision(offset time.Duration, path *khifilev6.TimelinePath, state *pb.RevisionState, verb *pb.Verb, principal, summary string, sev *pb.Severity) {
	if r.err != nil {
		return
	}
	ts := r.baseTime.Add(offset)
	manifestYAML := strings.Join([]string{
		"metadata:",
		"  managedFields:",
		"    - manager: kubelet",
		"      operation: Update",
		"spec:",
		"  principal: " + principal,
		"status:",
		"  summary: " + summary,
	}, "\n")
	node, err := structured.FromYAML(manifestYAML)
	if err != nil {
		r.err = err
		return
	}
	l := log.NewLogWithTimestamp(r.idGen, structured.NewNodeReader(node), ts)
	if err := r.flushLog(l, ts, sev, k8saudit.LogTypeAudit, summary); err != nil {
		r.err = err
		return
	}
	tlCS := khifilev6.NewTimelineChangeSet(l)
	defer tlCS.Release()
	tlCS.AddRevision(path, &khifilev6.StagingRevision{
		ChangedTime:  ts,
		ResourceBody: node,
		Principal:    principal,
		VerbType:     verb,
		StateType:    state,
	})
	r.err = tlCS.Flush(r.builder.TimelineAccumulator, r.builder.LogAccumulator)
}

func (r *timelineFixtureRecorder) addEvent(offset time.Duration, path *khifilev6.TimelinePath, sev *pb.Severity, summary string) {
	if r.err != nil {
		return
	}
	ts := r.baseTime.Add(offset)
	node, err := structured.FromYAML("message: ok")
	if err != nil {
		r.err = err
		return
	}
	l := log.NewLogWithTimestamp(r.idGen, structured.NewNodeReader(node), ts)
	if err := r.flushLog(l, ts, sev, k8saudit.LogTypeEvent, summary); err != nil {
		r.err = err
		return
	}
	tlCS := khifilev6.NewTimelineChangeSet(l)
	defer tlCS.Release()
	tlCS.AddEvent(path)
	r.err = tlCS.Flush(r.builder.TimelineAccumulator, r.builder.LogAccumulator)
}

func (r *timelineFixtureRecorder) flushLog(l *log.Log, ts time.Time, sev *pb.Severity, logType *pb.LogType, summary string) error {
	logCS, err := khifilev6.NewLogChangeSet(l)
	if err != nil {
		return err
	}
	logCS.SetTimestamp(ts)
	logCS.SetSeverity(sev)
	logCS.SetLogType(logType)
	logCS.SetSummary(summary)
	return logCS.Flush(r.builder.LogAccumulator)
}

func populateRealisticTimelineInspection(ctx context.Context, baseTime time.Time) error {
	metadataSet := khictx.MustGetValue(ctx, inspectionmetadata.MapContextKey)
	if header, found := typedmap.Get(metadataSet, inspectionmetadata.HeaderMetadataKey); found && header != nil {
		header.StartTimeUnixSeconds = baseTime.Unix()
		header.EndTimeUnixSeconds = baseTime.Add(1 * time.Hour).Unix()
	}

	rec := &timelineFixtureRecorder{
		baseTime: baseTime,
		idGen:    khictx.MustGetValue(ctx, inspectioncore.IDGenerator),
		builder:  khictx.MustGetValue(ctx, inspectioncore.Builder),
	}

	nodePath := rec.k8sPath("core/v1", "node", "cluster-scope", "gke-prod-default-pool-a1b2c3")
	nodeReadyCond := rec.childPath(nodePath, "Ready", k8saudit.TimelineTypeResourceCondition)
	deployPath := rec.k8sPath("apps/v1", "deployment", "default", "frontend-web")

	pod1Path := rec.k8sPath("core/v1", "pod", "default", "frontend-web-6d8f9b-x7k2p")
	pod1Phase := rec.childPath(pod1Path, "phase", k8saudit.TimelineTypePodPhase)
	pod1Container := rec.childPath(pod1Path, "app", k8saudit.TimelineTypeContainer)
	pod1Endpoint := rec.childPath(pod1Path, "default/frontend-web", k8saudit.TimelineTypeEndpointSlice)

	pod2Path := rec.k8sPath("core/v1", "pod", "default", "frontend-web-7c9a4d-m9q4w")
	pod2Phase := rec.childPath(pod2Path, "phase", k8saudit.TimelineTypePodPhase)
	pod2Container := rec.childPath(pod2Path, "app", k8saudit.TimelineTypeContainer)
	pod2Endpoint := rec.childPath(pod2Path, "default/frontend-web", k8saudit.TimelineTypeEndpointSlice)

	dnsPodPath := rec.k8sPath("core/v1", "pod", "kube-system", "kube-dns-5b7c8d-z2v8n")
	dnsContainer := rec.childPath(dnsPodPath, "kubedns", k8saudit.TimelineTypeContainer)

	// Node lifecycle & temporary pressure.
	rec.addRevision(0*time.Minute, nodePath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "system:node:gke-prod", "Node registered", inspectioncore.SeverityInfo)
	rec.addRevision(0*time.Minute, nodeReadyCond, k8saudit.RevisionStateConditionTrue, k8saudit.VerbStatusTrue, "kubelet", "Node Ready=True", inspectioncore.SeverityInfo)
	rec.addRevision(24*time.Minute, nodeReadyCond, k8saudit.RevisionStateConditionFalse, k8saudit.VerbStatusFalse, "kubelet", "MemoryPressure detected", inspectioncore.SeverityWarning)
	rec.addEvent(24*time.Minute+30*time.Second, nodePath, inspectioncore.SeverityWarning, "SystemOOM: host memory pressure high")
	rec.addRevision(34*time.Minute, nodeReadyCond, k8saudit.RevisionStateConditionTrue, k8saudit.VerbStatusTrue, "kubelet", "Node Ready=True recovered", inspectioncore.SeverityInfo)

	// Deployment rollout.
	rec.addRevision(2*time.Minute, deployPath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "ci-deployer@example.com", "Create deployment frontend-web", inspectioncore.SeverityInfo)
	rec.addRevision(15*time.Minute, deployPath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbUpdate, "ci-deployer@example.com", "Scale deployment replicas", inspectioncore.SeverityInfo)
	rec.addEvent(26*time.Minute, deployPath, inspectioncore.SeverityWarning, "ReplicaSet updated after pod OOM termination")
	rec.addRevision(30*time.Minute, deployPath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbPatch, "deployment-controller", "Deployment status available", inspectioncore.SeverityInfo)

	// Pod 1: Created -> Running -> OOMKilled -> Deleted.
	rec.addRevision(2*time.Minute+15*time.Second, pod1Path, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "replicaset-controller", "Pod created", inspectioncore.SeverityInfo)
	rec.addRevision(2*time.Minute+15*time.Second, pod1Phase, k8saudit.RevisionStatePodPhasePending, k8saudit.VerbCreate, "kube-scheduler", "Pod pending", inspectioncore.SeverityInfo)
	rec.addRevision(2*time.Minute+40*time.Second, pod1Phase, k8saudit.RevisionStatePodPhaseScheduled, k8saudit.VerbUpdate, "kube-scheduler", "Successfully assigned pod to node", inspectioncore.SeverityInfo)
	rec.addRevision(2*time.Minute+45*time.Second, pod1Container, k8saudit.RevisionStateContainerWaiting, k8saudit.VerbCreate, "kubelet", "Pulling container image", inspectioncore.SeverityInfo)
	rec.addRevision(3*time.Minute+30*time.Second, pod1Phase, k8saudit.RevisionStatePodPhaseRunning, k8saudit.VerbReady, "kubelet", "Pod running", inspectioncore.SeverityInfo)
	rec.addRevision(3*time.Minute+30*time.Second, pod1Container, k8saudit.RevisionStateContainerRunningNonReady, k8saudit.VerbNonReady, "kubelet", "Container started", inspectioncore.SeverityInfo)
	rec.addRevision(4*time.Minute+30*time.Second, pod1Container, k8saudit.RevisionStateContainerRunningReady, k8saudit.VerbReady, "kubelet", "Readiness probe succeeded", inspectioncore.SeverityInfo)
	rec.addRevision(4*time.Minute+30*time.Second, pod1Endpoint, k8saudit.RevisionStateEndpointReady, k8saudit.VerbReady, "endpointslice-controller", "Endpoint ready", inspectioncore.SeverityInfo)
	rec.addEvent(12*time.Minute, pod1Container, inspectioncore.SeverityInfo, "GET /api/v1/checkout 200 OK")
	rec.addEvent(20*time.Minute, pod1Container, inspectioncore.SeverityWarning, "High heap allocation rate detected")
	rec.addEvent(25*time.Minute, pod1Container, inspectioncore.SeverityError, "OOMKilled: container app exceeded memory limit 512Mi")
	rec.addRevision(25*time.Minute+10*time.Second, pod1Container, k8saudit.RevisionStateContainerTerminatedWithError, k8saudit.VerbDelete, "kubelet", "Container exited with code 137", inspectioncore.SeverityError)
	rec.addRevision(25*time.Minute+15*time.Second, pod1Endpoint, k8saudit.RevisionStateEndpointUnready, k8saudit.VerbNonReady, "endpointslice-controller", "Endpoint unready", inspectioncore.SeverityWarning)
	rec.addRevision(25*time.Minute+30*time.Second, pod1Phase, k8saudit.RevisionStatePodPhaseFailed, k8saudit.VerbDelete, "kubelet", "Pod failed", inspectioncore.SeverityError)
	rec.addRevision(26*time.Minute, pod1Path, k8saudit.RevisionStateK8sResourceDeleting, k8saudit.VerbDelete, "replicaset-controller", "Pod terminating", inspectioncore.SeverityWarning)
	rec.addRevision(26*time.Minute, pod1Endpoint, k8saudit.RevisionStateEndpointTerminating, k8saudit.VerbTerminating, "endpointslice-controller", "Endpoint terminating", inspectioncore.SeverityWarning)
	rec.addRevision(28*time.Minute, pod1Path, k8saudit.RevisionStateK8sResourceDeleted, k8saudit.VerbDelete, "kubelet", "Pod deleted", inspectioncore.SeverityInfo)

	// Pod 2: Replacement pod Created -> Scheduled -> Running -> Ready.
	rec.addRevision(26*time.Minute+15*time.Second, pod2Path, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "replicaset-controller", "Replacement pod created", inspectioncore.SeverityInfo)
	rec.addRevision(26*time.Minute+15*time.Second, pod2Phase, k8saudit.RevisionStatePodPhasePending, k8saudit.VerbCreate, "kube-scheduler", "Pod pending", inspectioncore.SeverityInfo)
	rec.addRevision(26*time.Minute+45*time.Second, pod2Phase, k8saudit.RevisionStatePodPhaseScheduled, k8saudit.VerbUpdate, "kube-scheduler", "Scheduled replacement pod", inspectioncore.SeverityInfo)
	rec.addRevision(27*time.Minute, pod2Container, k8saudit.RevisionStateContainerWaiting, k8saudit.VerbCreate, "kubelet", "Container waiting", inspectioncore.SeverityInfo)
	rec.addRevision(28*time.Minute, pod2Phase, k8saudit.RevisionStatePodPhaseRunning, k8saudit.VerbReady, "kubelet", "Pod running", inspectioncore.SeverityInfo)
	rec.addRevision(28*time.Minute, pod2Container, k8saudit.RevisionStateContainerRunningNonReady, k8saudit.VerbNonReady, "kubelet", "Container starting", inspectioncore.SeverityInfo)
	rec.addRevision(29*time.Minute+30*time.Second, pod2Container, k8saudit.RevisionStateContainerRunningReady, k8saudit.VerbReady, "kubelet", "Readiness probe succeeded", inspectioncore.SeverityInfo)
	rec.addRevision(29*time.Minute+30*time.Second, pod2Endpoint, k8saudit.RevisionStateEndpointReady, k8saudit.VerbReady, "endpointslice-controller", "Endpoint ready", inspectioncore.SeverityInfo)
	rec.addEvent(36*time.Minute, pod2Container, inspectioncore.SeverityInfo, "GET /api/v1/checkout 200 OK")
	rec.addEvent(48*time.Minute, pod2Container, inspectioncore.SeverityInfo, "GET /healthz 200 OK")

	// kube-system DNS pod.
	rec.addRevision(0*time.Minute, dnsPodPath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "kubelet", "kube-dns pod active", inspectioncore.SeverityInfo)
	rec.addRevision(0*time.Minute, dnsContainer, k8saudit.RevisionStateContainerRunningReady, k8saudit.VerbReady, "kubelet", "kubedns container ready", inspectioncore.SeverityInfo)
	rec.addEvent(25*time.Minute+20*time.Second, dnsContainer, inspectioncore.SeverityWarning, "Transient DNS lookup retry during node memory pressure")
	rec.addEvent(40*time.Minute, dnsContainer, inspectioncore.SeverityInfo, "DNS cache stats healthy")

	return rec.err
}

func setupRealisticTimelineTestServer(t *testing.T) (*coreinspection.InspectionTaskServer, string) {
	t.Helper()

	baseTime := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	populateTaskID := taskid.NewDefaultImplementationID[struct{}]("populate-render-timelines")
	populateTask := inspectiontaskbase.DefineInspectionTask(
		populateTaskID,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[struct{}] {
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (struct{}, error) {
				if taskMode == inspectioncore.TaskModeDryRun {
					return struct{}{}, nil
				}
				return struct{}{}, populateRealisticTimelineInspection(ctx, baseTime)
			}
		},
		coretask.ProvidesTag(inspectiontaskbase.TagTimelineMapper),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, true),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionFeatureFlag, true),
	)
	return inspectionserver.NewServerWithInspection(t, populateTask)
}

// Verifies headless Chrome renders realistic timeline hierarchies, width expansion, and annotation overlays end-to-end.
func TestChromeTimelineImageRenderer_EndToEndWithLocalServer(t *testing.T) {
	if _, err := cdp.FindChromeBinary(); err != nil {
		t.Skipf("skipping browser integration test: %v", err)
	}
	gin.SetMode(gin.TestMode)

	inspectionServer, inspectionID := setupRealisticTimelineTestServer(t)
	indexMgr := workbench.NewInspectionIndexManager(inspectionServer, t.TempDir())
	workbenchMgr := workbench.NewWorkbenchManager(inspectionServer, indexMgr, 64*1024*1024)
	t.Cleanup(indexMgr.Wait)

	ginEngine := gin.New()
	server.SetupFrontendMiddleware(ginEngine, "", "")
	server.SetupFrontendRoutes(ginEngine, "")

	inspPath, inspHandler := apiv1connect.NewInspectionServiceHandler(
		serverapiv1.NewInspectionServiceServerWithIntervals(inspectionServer, 100*time.Millisecond, 50*time.Millisecond),
	)
	ginEngine.Any(inspPath+"*action", gin.WrapH(inspHandler))

	wbPath, wbHandler := apiv1connect.NewWorkbenchServiceHandler(
		serverapiv1.NewWorkbenchServiceServer(workbenchMgr),
	)
	ginEngine.Any(wbPath+"*action", gin.WrapH(wbHandler))

	httpServer := httptest.NewServer(ginEngine)
	defer httpServer.Close()

	startCtx, startCancel := context.WithTimeout(context.Background(), cdp.DefaultStartTimeout)
	defer startCancel()

	browser, err := cdp.StartBrowser(startCtx, cdp.BrowserOptions{})
	if err != nil {
		t.Fatalf("cdp.StartBrowser() failed: %v", err)
	}
	renderer := NewChromeTimelineImageRenderer(browser, httpServer.URL)
	defer func() {
		_ = renderer.Close()
		_ = browser.Close()
		httpServer.CloseClientConnections()
	}()

	baseTime := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	const minStagePNGWidth = 1588 * defaultTimelineDeviceScaleFactor
	const minHeaderPNGHeight = 60 * defaultTimelineDeviceScaleFactor
	revIdx := 1

	testCases := []struct {
		name            string
		req             TimelineRenderRequest
		wantPNGWidth    int
		wantMinPNGWidth int
		want            *TimelineRenderResult
	}{
		// Keeps the minimum stage width when rendered hierarchy labels fit within the default index pane.
		{
			name: "short hierarchy labels keep minimum stage width",
			req: TimelineRenderRequest{
				InspectionID: inspectionID,
				MaxDepth:     1,
				MaxNodes:     50,
			},
			wantPNGWidth: minStagePNGWidth,
			want: &TimelineRenderResult{
				RenderedCount:   5,
				TotalMatched:    5,
				HasMore:         false,
				ViewStartTimeMs: baseTime.UnixMilli(),
				ViewEndTimeMs:   baseTime.Add(1 * time.Hour).UnixMilli(),
			},
		},
		// Expands the stage width horizontally when longer resource names and the multi-type right-side legend widen the stage.
		{
			name: "long resource names and multi-type right-side legend expand stage width horizontally",
			req: TimelineRenderRequest{
				InspectionID: inspectionID,
				MaxNodes:     50,
			},
			wantMinPNGWidth: minStagePNGWidth + 464*defaultTimelineDeviceScaleFactor,
			want: &TimelineRenderResult{
				RenderedCount:   22,
				TotalMatched:    22,
				HasMore:         false,
				ViewStartTimeMs: baseTime.UnixMilli(),
				ViewEndTimeMs:   baseTime.Add(1 * time.Hour).UnixMilli(),
			},
		},
		// Renders an annotated overlay containing markers and diff excerpt cards into a valid PNG image.
		{
			name: "annotated overlay with markers and diff excerpt cards",
			req: TimelineRenderRequest{
				InspectionID: inspectionID,
				MaxNodes:     50,
				Overlay: &scene.Overlay{
					Palette: []scene.ResolvedPaletteColors{
						{
							ID:      "trigger",
							Main:    "#b45309",
							OnMain:  "#fafafa",
							Soft:    "rgba(180, 83, 9, 0.13)",
							Surface: "#f8eee6",
						},
					},
					Markers: []scene.ResolvedMarker{
						{
							ID:        "marker-1",
							Badge:     "1",
							Label:     "MemoryPressure detected",
							Style:     scene.MarkerStylePin,
							PaletteID: "trigger",
							TimeMs:    baseTime.Add(24 * time.Minute).UnixMilli(),
							TimeLabel: "09:24:00",
						},
					},
					Excerpts: []scene.ResolvedExcerptCard{
						{
							ID:            "excerpt-1",
							Kind:          scene.ExcerptKindDiff,
							Badge:         "E1",
							PaletteID:     "trigger",
							TimeMs:        baseTime.Add(24 * time.Minute).UnixMilli(),
							TimeLabel:     "09:24:00",
							TimelineID:    1,
							ResourcePath:  "node/gke-prod-default-pool-a1b2c3",
							Principal:     "system:node:gke-prod-default-pool-a1b2c3",
							Title:         "Patch · Condition False",
							Subtitle:      "+1 / -1 · 2 diff lines",
							LogTimestamp:  "2026-10-01T09:24:00Z",
							InsertID:      "audit-node-mempressure-1",
							RevisionIndex: &revIdx,
							Lines: []scene.ExcerptLine{
								{Kind: scene.ExcerptLineKindDeleted, OldLineNum: 4, Text: "  summary: Node Ready=True"},
								{Kind: scene.ExcerptLineKindAdded, NewLineNum: 4, Text: "  summary: MemoryPressure detected"},
							},
							Note: "Node Ready condition flipped to False",
						},
					},
				},
			},
			want: &TimelineRenderResult{
				RenderedCount:   22,
				TotalMatched:    22,
				HasMore:         false,
				ViewStartTimeMs: baseTime.UnixMilli(),
				ViewEndTimeMs:   baseTime.Add(1 * time.Hour).UnixMilli(),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			renderCtx, renderCancel := context.WithTimeout(t.Context(), defaultTimelineRenderTimeout)
			defer renderCancel()

			res, err := renderer.RenderTimeline(renderCtx, tc.req)
			if err != nil {
				t.Fatalf("RenderTimeline() unexpected error = %v", err)
			}
			pngCfg, err := png.DecodeConfig(bytes.NewReader(res.PNGBytes))
			if err != nil {
				t.Fatalf("png.DecodeConfig() failed: %v", err)
			}
			if pngCfg.Height <= minHeaderPNGHeight {
				t.Errorf("captured PNG height = %d, want > %d", pngCfg.Height, minHeaderPNGHeight)
			}
			if tc.wantPNGWidth > 0 && pngCfg.Width != tc.wantPNGWidth {
				t.Errorf("captured PNG width = %d, want %d", pngCfg.Width, tc.wantPNGWidth)
			}
			if tc.wantMinPNGWidth > 0 && pngCfg.Width < tc.wantMinPNGWidth {
				t.Errorf("captured PNG width = %d, want >= %d", pngCfg.Width, tc.wantMinPNGWidth)
			}
			if diff := cmp.Diff(tc.want, res, cmpopts.IgnoreFields(TimelineRenderResult{}, "PNGBytes")); diff != "" {
				t.Errorf("RenderTimeline() result mismatch (-want +got):\n%s", diff)
			}
		})
	}

	// Expands width for the left-outside highlight gutter, preserves highlighted chart colors, and desaturates unlisted colored rows.
	t.Run("renders left-outside row highlight gutter and desaturates unlisted rows", func(t *testing.T) {
		renderCtx, renderCancel := context.WithTimeout(t.Context(), defaultTimelineRenderTimeout)
		defer renderCancel()

		wb, err := workbenchMgr.Open(renderCtx, inspectionID, workbench.AccessorMCP, func(apiv1.OpenWorkbenchResponse_Stage, float64, string) error {
			return nil
		})
		if err != nil {
			t.Fatalf("workbenchMgr.Open() failed: %v", err)
		}
		highlightFilter, err := wb.ExecuteFilter(renderCtx, workbench.Filter{
			TimelineQuery: `name == "Ready"`,
		})
		if err != nil {
			t.Fatalf("wb.ExecuteFilter() failed: %v", err)
		}
		var highlightIDs []uint32
		for _, tid := range highlightFilter.TimelineIDs.ToArray() {
			segments, segErr := wb.TimelineSegments(tid)
			if segErr != nil {
				t.Fatalf("wb.TimelineSegments(%d) failed: %v", tid, segErr)
			}
			leaf := segments[len(segments)-1].Name
			if leaf == "gke-prod-default-pool-a1b2c3" || leaf == "Ready" {
				highlightIDs = append(highlightIDs, tid)
			}
		}
		if len(highlightIDs) != 2 {
			t.Fatalf("matched highlight timeline IDs = %v, want 2 IDs (node and Ready)", highlightIDs)
		}

		const scopedQuery = `name == "Ready" || name == "kubedns"`
		baseRes, err := renderer.RenderTimeline(renderCtx, TimelineRenderRequest{
			InspectionID:  inspectionID,
			TimelineQuery: scopedQuery,
			MaxNodes:      50,
		})
		if err != nil {
			t.Fatalf("baseline RenderTimeline() failed: %v", err)
		}
		highlightedRes, err := renderer.RenderTimeline(renderCtx, TimelineRenderRequest{
			InspectionID:  inspectionID,
			TimelineQuery: scopedQuery,
			MaxNodes:      50,
			Overlay: &scene.Overlay{
				Palette: []scene.ResolvedPaletteColors{
					{
						ID:      "trigger",
						Main:    "#b45309",
						OnMain:  "#fafafa",
						Soft:    "rgba(180, 83, 9, 0.13)",
						Surface: "#f8eee6",
					},
				},
				RowHighlights: []scene.ResolvedRowHighlight{
					{
						ID:          "rh-node-trigger",
						RoleLabel:   "TRIGGER · Node",
						TimelineIDs: highlightIDs,
						PaletteID:   "trigger",
					},
				},
				DimUnlistedRows: true,
			},
		})
		if err != nil {
			t.Fatalf("highlighted RenderTimeline() failed: %v", err)
		}

		baseImg, err := png.Decode(bytes.NewReader(baseRes.PNGBytes))
		if err != nil {
			t.Fatalf("png.Decode(base) failed: %v", err)
		}
		highlightedImg, err := png.Decode(bytes.NewReader(highlightedRes.PNGBytes))
		if err != nil {
			t.Fatalf("png.Decode(highlighted) failed: %v", err)
		}

		gutterDeltaX := highlightedImg.Bounds().Dx() - baseImg.Bounds().Dx()
		if gutterDeltaX <= 0 {
			t.Fatalf("highlighted PNG width = %d, want > baseline width %d for left gutter",
				highlightedImg.Bounds().Dx(), baseImg.Bounds().Dx())
		}
		if highlightedImg.Bounds().Dy() != baseImg.Bounds().Dy() {
			t.Errorf("highlighted PNG height = %d, want equal to baseline height %d",
				highlightedImg.Bounds().Dy(), baseImg.Bounds().Dy())
		}

		// Row Y bands under 60px header (2x DPR): core/v1(15)+node(15)+cluster-scope(15)+node-res(25)=70 -> Ready is 130..145;
		// pod(15)+kube-system(15)+dns-pod(25)=55 -> kubedns is 200..215.
		const scale = defaultTimelineDeviceScaleFactor
		readyMidY := 137 * scale
		kubednsMidY := 207 * scale
		// Sample strictly inside the right WebGL chart track (well right of index pane, well left of the 280px/464px legend).
		chartSampleStartX := baseImg.Bounds().Dx() / 2
		chartSampleEndX := chartSampleStartX + 400*scale

		readyStats := compareChartScanlineChroma(baseImg, highlightedImg, readyMidY, chartSampleStartX, chartSampleEndX, gutterDeltaX)
		if readyStats.chromaticSamples == 0 {
			t.Fatalf("found 0 chromatic baseline pixels on highlighted Ready chart scanline y=%d", readyMidY)
		}
		if readyStats.maxChannelDelta > 4 {
			t.Errorf("highlighted Ready chart pixels max channel delta = %d, want <= 4 (no horizontal tint on right WebGL track)",
				readyStats.maxChannelDelta)
		}

		kubednsStats := compareChartScanlineChroma(baseImg, highlightedImg, kubednsMidY, chartSampleStartX, chartSampleEndX, gutterDeltaX)
		if kubednsStats.chromaticSamples == 0 {
			t.Fatalf("found 0 chromatic baseline pixels on unlisted kubedns chart scanline y=%d", kubednsMidY)
		}
		// Split dimming uses a lighter 34% #fafafa veil + saturate(0.95) over the right WebGL chart (~63% chroma) so background bars stay pastel yet matchable against the legend.
		if kubednsStats.highlightedChromaSum*100 < kubednsStats.baseChromaSum*45 {
			t.Errorf("unlisted kubedns chart chroma sum = %d (base=%d), want >= 45%% of baseline to confirm legend-preserving pastel hue",
				kubednsStats.highlightedChromaSum, kubednsStats.baseChromaSum)
		}
		if kubednsStats.highlightedChromaSum*100 >= kubednsStats.baseChromaSum*80 {
			t.Errorf("unlisted kubedns chart chroma sum = %d (base=%d), want < 80%% of baseline to confirm right-chart dimming",
				kubednsStats.highlightedChromaSum, kubednsStats.baseChromaSum)
		}
		if kubednsStats.highlightedLumaSum <= kubednsStats.baseLumaSum {
			t.Errorf("unlisted kubedns luma sum = %d, want > baseline luma sum %d",
				kubednsStats.highlightedLumaSum, kubednsStats.baseLumaSum)
		}

		// Confirm the left RESOURCES index pane dims unlisted chips more aggressively (58% veil + saturate 0.45 -> ~19% chroma) than the right WebGL chart.
		indexChipStats := compareChartScanlineChroma(baseImg, highlightedImg, kubednsMidY, 0, 300*scale, gutterDeltaX)
		if indexChipStats.chromaticSamples == 0 {
			t.Fatalf("found 0 chromatic baseline pixels on unlisted kubedns index chip scanline y=%d", kubednsMidY)
		}
		if indexChipStats.highlightedChromaSum*100 >= indexChipStats.baseChromaSum*35 {
			t.Errorf("unlisted kubedns index chip chroma sum = %d (base=%d), want < 35%% of baseline to confirm stronger left-index dimming",
				indexChipStats.highlightedChromaSum, indexChipStats.baseChromaSum)
		}

		// Confirm the amber G3 bracket/card paints inside the left gutter without being dimmed away.
		amberGutterPixels := 0
		for y := 105 * scale; y < 145*scale; y++ {
			for x := 0; x < gutterDeltaX; x++ {
				r, g, b := rgb8At(highlightedImg, x, y)
				if r > 120 && r > g+40 && g > b+20 {
					amberGutterPixels++
				}
			}
		}
		if amberGutterPixels == 0 {
			t.Errorf("found 0 vivid amber bracket/card pixels inside left gutter x=[0,%d) y=[%d,%d)",
				gutterDeltaX, 105*scale, 145*scale)
		}
	})

	// Renders a short single-type deployment timeline with a 280px single-column right-side legend.
	t.Run("renders short deployment timeline with single-column right-side legend", func(t *testing.T) {
		renderCtx, renderCancel := context.WithTimeout(t.Context(), defaultTimelineRenderTimeout)
		defer renderCancel()
		shortRes, err := renderer.RenderTimeline(renderCtx, TimelineRenderRequest{
			InspectionID:  inspectionID,
			TimelineQuery: `name == "frontend-web"`,
			ExcludeNoLogs: true,
			MaxDepth:      4,
			MaxNodes:      4,
		})
		if err != nil {
			t.Fatalf("short RenderTimeline() unexpected error = %v", err)
		}
		pngCfg, err := png.DecodeConfig(bytes.NewReader(shortRes.PNGBytes))
		if err != nil {
			t.Fatalf("png.DecodeConfig() failed: %v", err)
		}
		wantMinSingleColWidth := minStagePNGWidth + 280*defaultTimelineDeviceScaleFactor
		if pngCfg.Width < wantMinSingleColWidth {
			t.Errorf("short timeline PNG width = %d, want >= %d (including 280px single-column legend)", pngCfg.Width, wantMinSingleColWidth)
		}
		if pngCfg.Height <= minHeaderPNGHeight {
			t.Errorf("short timeline PNG height = %d, want > %d", pngCfg.Height, minHeaderPNGHeight)
		}
	})

	// Returns zero rendered count without capturing a PNG when no timelines match the filter.
	t.Run("empty query returns zero matched without PNG", func(t *testing.T) {
		renderCtx, renderCancel := context.WithTimeout(t.Context(), defaultTimelineRenderTimeout)
		defer renderCancel()

		emptyRes, err := renderer.RenderTimeline(renderCtx, TimelineRenderRequest{
			InspectionID:  inspectionID,
			TimelineQuery: `name == "nonexistent-e2e-resource"`,
			MaxNodes:      50,
		})
		if err != nil {
			t.Fatalf("empty RenderTimeline() unexpected error = %v", err)
		}
		if emptyRes.RenderedCount != 0 || emptyRes.TotalMatched != 0 || len(emptyRes.PNGBytes) != 0 {
			t.Errorf("empty RenderTimeline() = (rendered=%d, matched=%d, pngLen=%d), want (0, 0, 0)",
				emptyRes.RenderedCount, emptyRes.TotalMatched, len(emptyRes.PNGBytes))
		}
	})
}

type chartScanlineChromaStats struct {
	chromaticSamples     int
	maxChannelDelta      int
	baseChromaSum        int64
	highlightedChromaSum int64
	baseLumaSum          int64
	highlightedLumaSum   int64
}

func rgb8At(img image.Image, x, y int) (int, int, int) {
	r, g, b, _ := img.At(x, y).RGBA()
	return int(r >> 8), int(g >> 8), int(b >> 8)
}

func absIntDiff(a, b int) int {
	if a >= b {
		return a - b
	}
	return b - a
}

func compareChartScanlineChroma(baseImg, highlightedImg image.Image, y, startX, endX, shiftX int) chartScanlineChromaStats {
	var stats chartScanlineChromaStats
	for x := startX; x < endX; x++ {
		br, bg, bb := rgb8At(baseImg, x, y)
		baseChroma := max(br, bg, bb) - min(br, bg, bb)
		if baseChroma < 40 {
			continue
		}
		hr, hg, hb := rgb8At(highlightedImg, x+shiftX, y)
		highlightedChroma := max(hr, hg, hb) - min(hr, hg, hb)
		delta := max(absIntDiff(br, hr), absIntDiff(bg, hg), absIntDiff(bb, hb))
		stats.chromaticSamples++
		stats.maxChannelDelta = max(stats.maxChannelDelta, delta)
		stats.baseChromaSum += int64(baseChroma)
		stats.highlightedChromaSum += int64(highlightedChroma)
		stats.baseLumaSum += int64(br + bg + bb)
		stats.highlightedLumaSum += int64(hr + hg + hb)
	}
	return stats
}
