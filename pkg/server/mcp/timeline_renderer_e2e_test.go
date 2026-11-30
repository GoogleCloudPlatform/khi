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

				nodePath := k8sPath("core/v1", "node", "cluster-scope", "gke-prod-default-pool-a1b2c3")
				nodeReadyCond := tlAcc.GetPath(nodePath, khifilev6.PathSegment{Name: "Ready", Type: k8saudit.TimelineTypeResourceCondition})

				deployPath := k8sPath("apps/v1", "deployment", "default", "frontend-web")

				pod1Path := k8sPath("core/v1", "pod", "default", "frontend-web-6d8f9b-x7k2p")
				pod1Phase := tlAcc.GetPath(pod1Path, khifilev6.PathSegment{Name: "phase", Type: k8saudit.TimelineTypePodPhase})
				pod1Container := tlAcc.GetPath(pod1Path, khifilev6.PathSegment{Name: "app", Type: k8saudit.TimelineTypeContainer})
				pod1Endpoint := tlAcc.GetPath(pod1Path, khifilev6.PathSegment{Name: "default/frontend-web", Type: k8saudit.TimelineTypeEndpointSlice})

				pod2Path := k8sPath("core/v1", "pod", "default", "frontend-web-7c9a4d-m9q4w")
				pod2Phase := tlAcc.GetPath(pod2Path, khifilev6.PathSegment{Name: "phase", Type: k8saudit.TimelineTypePodPhase})
				pod2Container := tlAcc.GetPath(pod2Path, khifilev6.PathSegment{Name: "app", Type: k8saudit.TimelineTypeContainer})
				pod2Endpoint := tlAcc.GetPath(pod2Path, khifilev6.PathSegment{Name: "default/frontend-web", Type: k8saudit.TimelineTypeEndpointSlice})

				dnsPodPath := k8sPath("core/v1", "pod", "kube-system", "kube-dns-5b7c8d-z2v8n")
				dnsContainer := tlAcc.GetPath(dnsPodPath, khifilev6.PathSegment{Name: "kubedns", Type: k8saudit.TimelineTypeContainer})

				recordRevision := func(offset time.Duration, path *khifilev6.TimelinePath, state *pb.RevisionState, verb *pb.Verb, principal, summary string, sev *pb.Severity) error {
					ts := baseTime.Add(offset)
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
						return err
					}
					l := log.NewLogWithTimestamp(idGen, structured.NewNodeReader(node), ts)
					logCS, err := khifilev6.NewLogChangeSet(l)
					if err != nil {
						return err
					}
					logCS.SetTimestamp(ts)
					logCS.SetSeverity(sev)
					logCS.SetLogType(k8saudit.LogTypeAudit)
					logCS.SetSummary(summary)
					if err := logCS.Flush(builder.LogAccumulator); err != nil {
						return err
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
					return tlCS.Flush(tlAcc, builder.LogAccumulator)
				}

				recordEvent := func(offset time.Duration, path *khifilev6.TimelinePath, sev *pb.Severity, summary string) error {
					ts := baseTime.Add(offset)
					node, err := structured.FromYAML("message: ok")
					if err != nil {
						return err
					}
					l := log.NewLogWithTimestamp(idGen, structured.NewNodeReader(node), ts)
					logCS, err := khifilev6.NewLogChangeSet(l)
					if err != nil {
						return err
					}
					logCS.SetTimestamp(ts)
					logCS.SetSeverity(sev)
					logCS.SetLogType(k8saudit.LogTypeEvent)
					logCS.SetSummary(summary)
					if err := logCS.Flush(builder.LogAccumulator); err != nil {
						return err
					}

					tlCS := khifilev6.NewTimelineChangeSet(l)
					defer tlCS.Release()
					tlCS.AddEvent(path)
					return tlCS.Flush(tlAcc, builder.LogAccumulator)
				}

				steps := []func() error{
					// Node lifecycle & temporary pressure.
					func() error {
						return recordRevision(0*time.Minute, nodePath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "system:node:gke-prod", "Node registered", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(0*time.Minute, nodeReadyCond, k8saudit.RevisionStateConditionTrue, k8saudit.VerbStatusTrue, "kubelet", "Node Ready=True", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(24*time.Minute, nodeReadyCond, k8saudit.RevisionStateConditionFalse, k8saudit.VerbStatusFalse, "kubelet", "MemoryPressure detected", inspectioncore.SeverityWarning)
					},
					func() error {
						return recordEvent(24*time.Minute+30*time.Second, nodePath, inspectioncore.SeverityWarning, "SystemOOM: host memory pressure high")
					},
					func() error {
						return recordRevision(34*time.Minute, nodeReadyCond, k8saudit.RevisionStateConditionTrue, k8saudit.VerbStatusTrue, "kubelet", "Node Ready=True recovered", inspectioncore.SeverityInfo)
					},

					// Deployment rollout.
					func() error {
						return recordRevision(2*time.Minute, deployPath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "ci-deployer@example.com", "Create deployment frontend-web", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(15*time.Minute, deployPath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbUpdate, "ci-deployer@example.com", "Scale deployment replicas", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordEvent(26*time.Minute, deployPath, inspectioncore.SeverityWarning, "ReplicaSet updated after pod OOM termination")
					},
					func() error {
						return recordRevision(30*time.Minute, deployPath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbPatch, "deployment-controller", "Deployment status available", inspectioncore.SeverityInfo)
					},

					// Pod 1: Created -> Running -> OOMKilled -> Deleted.
					func() error {
						return recordRevision(2*time.Minute+15*time.Second, pod1Path, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "replicaset-controller", "Pod created", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(2*time.Minute+15*time.Second, pod1Phase, k8saudit.RevisionStatePodPhasePending, k8saudit.VerbCreate, "kube-scheduler", "Pod pending", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(2*time.Minute+40*time.Second, pod1Phase, k8saudit.RevisionStatePodPhaseScheduled, k8saudit.VerbUpdate, "kube-scheduler", "Successfully assigned pod to node", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(2*time.Minute+45*time.Second, pod1Container, k8saudit.RevisionStateContainerWaiting, k8saudit.VerbCreate, "kubelet", "Pulling container image", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(3*time.Minute+30*time.Second, pod1Phase, k8saudit.RevisionStatePodPhaseRunning, k8saudit.VerbReady, "kubelet", "Pod running", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(3*time.Minute+30*time.Second, pod1Container, k8saudit.RevisionStateContainerRunningNonReady, k8saudit.VerbNonReady, "kubelet", "Container started", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(4*time.Minute+30*time.Second, pod1Container, k8saudit.RevisionStateContainerRunningReady, k8saudit.VerbReady, "kubelet", "Readiness probe succeeded", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(4*time.Minute+30*time.Second, pod1Endpoint, k8saudit.RevisionStateEndpointReady, k8saudit.VerbReady, "endpointslice-controller", "Endpoint ready", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordEvent(12*time.Minute, pod1Container, inspectioncore.SeverityInfo, "GET /api/v1/checkout 200 OK")
					},
					func() error {
						return recordEvent(20*time.Minute, pod1Container, inspectioncore.SeverityWarning, "High heap allocation rate detected")
					},
					func() error {
						return recordEvent(25*time.Minute, pod1Container, inspectioncore.SeverityError, "OOMKilled: container app exceeded memory limit 512Mi")
					},
					func() error {
						return recordRevision(25*time.Minute+10*time.Second, pod1Container, k8saudit.RevisionStateContainerTerminatedWithError, k8saudit.VerbDelete, "kubelet", "Container exited with code 137", inspectioncore.SeverityError)
					},
					func() error {
						return recordRevision(25*time.Minute+15*time.Second, pod1Endpoint, k8saudit.RevisionStateEndpointUnready, k8saudit.VerbNonReady, "endpointslice-controller", "Endpoint unready", inspectioncore.SeverityWarning)
					},
					func() error {
						return recordRevision(25*time.Minute+30*time.Second, pod1Phase, k8saudit.RevisionStatePodPhaseFailed, k8saudit.VerbDelete, "kubelet", "Pod failed", inspectioncore.SeverityError)
					},
					func() error {
						return recordRevision(26*time.Minute, pod1Path, k8saudit.RevisionStateK8sResourceDeleting, k8saudit.VerbDelete, "replicaset-controller", "Pod terminating", inspectioncore.SeverityWarning)
					},
					func() error {
						return recordRevision(26*time.Minute, pod1Endpoint, k8saudit.RevisionStateEndpointTerminating, k8saudit.VerbTerminating, "endpointslice-controller", "Endpoint terminating", inspectioncore.SeverityWarning)
					},
					func() error {
						return recordRevision(28*time.Minute, pod1Path, k8saudit.RevisionStateK8sResourceDeleted, k8saudit.VerbDelete, "kubelet", "Pod deleted", inspectioncore.SeverityInfo)
					},

					// Pod 2: Replacement pod Created -> Scheduled -> Running -> Ready.
					func() error {
						return recordRevision(26*time.Minute+15*time.Second, pod2Path, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "replicaset-controller", "Replacement pod created", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(26*time.Minute+15*time.Second, pod2Phase, k8saudit.RevisionStatePodPhasePending, k8saudit.VerbCreate, "kube-scheduler", "Pod pending", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(26*time.Minute+45*time.Second, pod2Phase, k8saudit.RevisionStatePodPhaseScheduled, k8saudit.VerbUpdate, "kube-scheduler", "Scheduled replacement pod", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(27*time.Minute, pod2Container, k8saudit.RevisionStateContainerWaiting, k8saudit.VerbCreate, "kubelet", "Container waiting", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(28*time.Minute, pod2Phase, k8saudit.RevisionStatePodPhaseRunning, k8saudit.VerbReady, "kubelet", "Pod running", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(28*time.Minute, pod2Container, k8saudit.RevisionStateContainerRunningNonReady, k8saudit.VerbNonReady, "kubelet", "Container starting", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(29*time.Minute+30*time.Second, pod2Container, k8saudit.RevisionStateContainerRunningReady, k8saudit.VerbReady, "kubelet", "Readiness probe succeeded", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(29*time.Minute+30*time.Second, pod2Endpoint, k8saudit.RevisionStateEndpointReady, k8saudit.VerbReady, "endpointslice-controller", "Endpoint ready", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordEvent(36*time.Minute, pod2Container, inspectioncore.SeverityInfo, "GET /api/v1/checkout 200 OK")
					},
					func() error {
						return recordEvent(48*time.Minute, pod2Container, inspectioncore.SeverityInfo, "GET /healthz 200 OK")
					},

					// kube-system DNS pod.
					func() error {
						return recordRevision(0*time.Minute, dnsPodPath, k8saudit.RevisionStateK8sResourceExisting, k8saudit.VerbCreate, "kubelet", "kube-dns pod active", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordRevision(0*time.Minute, dnsContainer, k8saudit.RevisionStateContainerRunningReady, k8saudit.VerbReady, "kubelet", "kubedns container ready", inspectioncore.SeverityInfo)
					},
					func() error {
						return recordEvent(25*time.Minute+20*time.Second, dnsContainer, inspectioncore.SeverityWarning, "Transient DNS lookup retry during node memory pressure")
					},
					func() error {
						return recordEvent(40*time.Minute, dnsContainer, inspectioncore.SeverityInfo, "DNS cache stats healthy")
					},
				}

				for _, step := range steps {
					if err := step(); err != nil {
						return struct{}{}, err
					}
				}
				return struct{}{}, nil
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
	workbenchMgr := workbench.NewWorkbenchManager(inspectionServer, indexMgr, 5)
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
		// Expands the stage width horizontally when longer resource names widen the index pane.
		{
			name: "long resource names expand stage width horizontally",
			req: TimelineRenderRequest{
				InspectionID: inspectionID,
				MaxNodes:     50,
			},
			wantMinPNGWidth: minStagePNGWidth + 1,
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
		renderCtx, renderCancel := context.WithTimeout(t.Context(), defaultTimelineRenderTimeout)
		res, err := renderer.RenderTimeline(renderCtx, tc.req)
		renderCancel()
		if err != nil {
			t.Fatalf("%s: RenderTimeline() unexpected error = %v", tc.name, err)
		}
		pngCfg, err := png.DecodeConfig(bytes.NewReader(res.PNGBytes))
		if err != nil {
			t.Fatalf("%s: png.DecodeConfig() failed: %v", tc.name, err)
		}
		if pngCfg.Height <= minHeaderPNGHeight {
			t.Errorf("%s: captured PNG height = %d, want > %d", tc.name, pngCfg.Height, minHeaderPNGHeight)
		}
		if tc.wantPNGWidth > 0 && pngCfg.Width != tc.wantPNGWidth {
			t.Errorf("%s: captured PNG width = %d, want %d", tc.name, pngCfg.Width, tc.wantPNGWidth)
		}
		if tc.wantMinPNGWidth > 0 && pngCfg.Width < tc.wantMinPNGWidth {
			t.Errorf("%s: captured PNG width = %d, want >= %d", tc.name, pngCfg.Width, tc.wantMinPNGWidth)
		}
		if diff := cmp.Diff(tc.want, res, cmpopts.IgnoreFields(TimelineRenderResult{}, "PNGBytes")); diff != "" {
			t.Errorf("%s: RenderTimeline() result mismatch (-want +got):\n%s", tc.name, diff)
		}
	}

	// Renders an annotated overlay containing markers and diff excerpt cards into a valid PNG image.
	renderCtx, renderCancel := context.WithTimeout(t.Context(), defaultTimelineRenderTimeout)
	defer renderCancel()
	revIdx := 1
	annotatedRes, err := renderer.RenderTimeline(renderCtx, TimelineRenderRequest{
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
	})
	if err != nil {
		t.Fatalf("annotated RenderTimeline() unexpected error = %v", err)
	}
	if len(annotatedRes.PNGBytes) < 8 || string(annotatedRes.PNGBytes[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Fatalf("annotated RenderTimeline() did not return valid PNG header, len=%d", len(annotatedRes.PNGBytes))
	}
	pngCfg, err := png.DecodeConfig(bytes.NewReader(annotatedRes.PNGBytes))
	if err != nil {
		t.Fatalf("png.DecodeConfig() failed: %v", err)
	}
	if pngCfg.Height <= minHeaderPNGHeight {
		t.Errorf("captured PNG height = %d, want > %d", pngCfg.Height, minHeaderPNGHeight)
	}

	// Returns zero rendered count without capturing a PNG when no timelines match the filter.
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
}
