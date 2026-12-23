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

func startTimelineE2ERenderer(t *testing.T, inspectionServer *coreinspection.InspectionTaskServer) *ChromeTimelineImageRenderer {
	t.Helper()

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

	startCtx, startCancel := context.WithTimeout(context.Background(), cdp.DefaultStartTimeout)
	defer startCancel()

	browser, err := cdp.StartBrowser(startCtx, cdp.BrowserOptions{})
	if err != nil {
		httpServer.Close()
		t.Fatalf("cdp.StartBrowser() failed: %v", err)
	}
	renderer := NewChromeTimelineImageRenderer(browser, httpServer.URL)
	t.Cleanup(func() {
		if closeErr := renderer.Close(); closeErr != nil {
			t.Logf("renderer.Close() warning: %v", closeErr)
		}
		if closeErr := browser.Close(); closeErr != nil {
			t.Logf("browser.Close() warning: %v", closeErr)
		}
		httpServer.CloseClientConnections()
		httpServer.Close()
	})
	return renderer
}

func populateMultiWeekTimelineInspection(ctx context.Context, baseTime time.Time) error {
	metadataSet := khictx.MustGetValue(ctx, inspectionmetadata.MapContextKey)
	if header, found := typedmap.Get(metadataSet, inspectionmetadata.HeaderMetadataKey); found && header != nil {
		header.StartTimeUnixSeconds = baseTime.Unix()
		header.EndTimeUnixSeconds = baseTime.Add(30 * 24 * time.Hour).Unix()
	}

	rec := &timelineFixtureRecorder{
		baseTime: baseTime,
		idGen:    khictx.MustGetValue(ctx, inspectioncore.IDGenerator),
		builder:  khictx.MustGetValue(ctx, inspectioncore.Builder),
	}

	nodePath := rec.k8sPath("core/v1", "node", "cluster-scope", "test-node-1")
	podPath := rec.k8sPath("core/v1", "pod", "default", "sample-app-1")
	podPhase := rec.childPath(podPath, "phase", k8saudit.TimelineTypePodPhase)
	podContainer := rec.childPath(podPath, "app", k8saudit.TimelineTypeContainer)

	// Anchor archive start on Day 0.
	rec.addRevision(0, nodePath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "system:node:test-node-1", "Node registered", inspectioncore.SeverityInfo)
	rec.addRevision(0, podPath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "kube-scheduler", "Pod created", inspectioncore.SeverityInfo)
	rec.addRevision(0, podPhase, k8saudit.RevisionStatePodPhaseRunning, k8saudit.VerbReady, "kubelet", "Pod running", inspectioncore.SeverityInfo)
	rec.addRevision(0, podContainer, k8saudit.RevisionStateContainerRunningReady, k8saudit.VerbReady, "kubelet", "Container ready", inspectioncore.SeverityInfo)

	// Populate revisions and events inside the narrow Day 29 window.
	day29Offset := 29*24*time.Hour + 10*time.Minute
	rec.addEvent(day29Offset+5*time.Second, podContainer, inspectioncore.SeverityWarning, "Memory threshold exceeded")
	rec.addRevision(day29Offset+10*time.Second, podContainer, k8saudit.RevisionStateContainerTerminatedWithError, k8saudit.VerbDelete, "kubelet", "Container OOMKilled", inspectioncore.SeverityError)
	rec.addEvent(day29Offset+12*time.Second, podContainer, inspectioncore.SeverityError, "OOMKilled: container exited with code 137")
	rec.addRevision(day29Offset+18*time.Second, podPhase, k8saudit.RevisionStatePodPhaseFailed, k8saudit.VerbDelete, "kubelet", "Pod failed", inspectioncore.SeverityError)
	rec.addEvent(day29Offset+24*time.Second, nodePath, inspectioncore.SeverityWarning, "Node memory pressure event")

	// Anchor archive end on Day 30.
	rec.addRevision(30*24*time.Hour-time.Minute, nodePath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbUpdate, "system:node:test-node-1", "Node heartbeat", inspectioncore.SeverityInfo)

	return rec.err
}

func countNonWhitePixels(img image.Image, rect image.Rectangle) int {
	clamped := rect.Intersect(img.Bounds())
	count := 0
	for y := clamped.Min.Y; y < clamped.Max.Y; y++ {
		for x := clamped.Min.X; x < clamped.Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if r < 0xf000 || g < 0xf000 || b < 0xf000 {
				count++
			}
		}
	}
	return count
}

// Verifies headless Chrome renders realistic timeline hierarchies, width expansion, and annotation overlays end-to-end.
func TestChromeTimelineImageRenderer_EndToEndWithLocalServer(t *testing.T) {
	if _, err := cdp.FindChromeBinary(); err != nil {
		t.Skipf("skipping browser integration test: %v", err)
	}
	gin.SetMode(gin.TestMode)

	inspectionServer, inspectionID := setupRealisticTimelineTestServer(t)
	renderer := startTimelineE2ERenderer(t, inspectionServer)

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

// Verifies rendering a 30-second window on Day 29 of a 30-day archive produces non-white ruler and WebGL chart content rather than a blank canvas caused by DOM scrollLeft clamping.
func TestChromeTimelineImageRenderer_HighZoomMultiWeekArchive(t *testing.T) {
	if _, err := cdp.FindChromeBinary(); err != nil {
		t.Skipf("skipping browser integration test: %v", err)
	}
	gin.SetMode(gin.TestMode)

	baseTime := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	populateTaskID := taskid.NewDefaultImplementationID[struct{}]("populate-multiweek-render-timelines")
	populateTask := inspectiontaskbase.DefineInspectionTask(
		populateTaskID,
		func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[struct{}] {
			return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (struct{}, error) {
				if taskMode == inspectioncore.TaskModeDryRun {
					return struct{}{}, nil
				}
				return struct{}{}, populateMultiWeekTimelineInspection(ctx, baseTime)
			}
		},
		coretask.ProvidesTag(inspectiontaskbase.TagTimelineMapper),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, true),
		coretask.WithLabelValue(inspectioncore.LabelKeyInspectionFeatureFlag, true),
	)
	inspectionServer, inspectionID := inspectionserver.NewServerWithInspection(t, populateTask)
	renderer := startTimelineE2ERenderer(t, inspectionServer)

	day29Start := baseTime.Add(29*24*time.Hour + 10*time.Minute)
	viewStartMs := day29Start.UnixMilli()
	viewEndMs := day29Start.Add(30 * time.Second).UnixMilli()
	renderCtx, renderCancel := context.WithTimeout(t.Context(), defaultTimelineRenderTimeout)
	defer renderCancel()

	res, err := renderer.RenderTimeline(renderCtx, TimelineRenderRequest{
		InspectionID:    inspectionID,
		ViewStartTimeMs: &viewStartMs,
		ViewEndTimeMs:   &viewEndMs,
		MaxNodes:        50,
	})
	if err != nil {
		t.Fatalf("RenderTimeline() unexpected error = %v", err)
	}

	wantMeta := &TimelineRenderResult{
		RenderedCount:   9,
		TotalMatched:    9,
		HasMore:         false,
		ViewStartTimeMs: viewStartMs,
		ViewEndTimeMs:   viewEndMs,
	}
	if diff := cmp.Diff(wantMeta, res, cmpopts.IgnoreFields(TimelineRenderResult{}, "PNGBytes")); diff != "" {
		t.Errorf("RenderTimeline() metadata mismatch (-want +got):\n%s", diff)
	}

	img, err := png.Decode(bytes.NewReader(res.PNGBytes))
	if err != nil {
		t.Fatalf("png.Decode() failed: %v", err)
	}
	bounds := img.Bounds()
	// Sample strictly inside the ruler header and chart body columns, clear of the left index pane, gutter, and right legend.
	chartMinX := 340 * defaultTimelineDeviceScaleFactor
	chartMaxX := min(bounds.Max.X, 1540*defaultTimelineDeviceScaleFactor)
	rulerRect := image.Rect(
		chartMinX,
		10*defaultTimelineDeviceScaleFactor,
		chartMaxX,
		52*defaultTimelineDeviceScaleFactor,
	)
	chartRect := image.Rect(
		chartMinX,
		72*defaultTimelineDeviceScaleFactor,
		chartMaxX,
		max(72*defaultTimelineDeviceScaleFactor, bounds.Max.Y-24),
	)

	rulerNonWhite := countNonWhitePixels(img, rulerRect)
	chartNonWhite := countNonWhitePixels(img, chartRect)

	if rulerNonWhite < 100 {
		t.Errorf("ruler header area %v has only %d non-white pixels, want >= 100", rulerRect, rulerNonWhite)
	}
	if chartNonWhite < 500 {
		t.Errorf("timeline chart area %v has only %d non-white pixels, want >= 500", chartRect, chartNonWhite)
	}
}
