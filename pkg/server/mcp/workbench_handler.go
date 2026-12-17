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
	"errors"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/report"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const defaultWorkbenchWaitTimeout = 30 * time.Second

var _ DomainHandler = (*WorkbenchHandler)(nil)

// WorkbenchHandlerConfig configures dependencies for WorkbenchHandler.
type WorkbenchHandlerConfig struct {
	// Manager loads workbenches, executes queries, and validates reports across inspections.
	Manager *workbench.WorkbenchManager
	// Renderer renders timeline scenes as PNG images; leave nil to omit the render_timelines tool.
	// When Renderer is non-nil, AssetStore must also be non-nil.
	Renderer TimelineImageRenderer
	// AssetStore serves rendered PNG assets over HTTP.
	AssetStore *AssetStore
	// SceneStore stores timeline scene documents for interactive viewing; defaults to an in-memory store when nil.
	SceneStore *scene.Store
	// ReportUploadStore issues report upload URLs and serves uploaded Markdown reports; leave nil to omit the request_report_upload tool.
	ReportUploadStore *ReportUploadStore
	// ReportRegistry supplies report embedders and middleware for render_report, khi://report-embedders, and validate_report; defaults to report.NewDefaultRegistry when nil.
	ReportRegistry *report.Registry
	// BaseURL is the root HTTP URL of the KHI server used to construct interactive scene links.
	BaseURL string
}

// WorkbenchHandler exposes workbench operations and tools over MCP.
type WorkbenchHandler struct {
	manager           *workbench.WorkbenchManager
	templates         *mdtemplate.Set
	waitTimeout       time.Duration
	renderer          TimelineImageRenderer
	assetStore        *AssetStore
	sceneStore        *scene.Store
	reportUploadStore *ReportUploadStore
	reportRegistry    *report.Registry
	baseURL           string
}

type workbenchLoadingData struct {
	ID            string
	Stage         string
	ProgressRatio float64
}

// NewWorkbenchHandler creates a new WorkbenchHandler from cfg.
func NewWorkbenchHandler(cfg WorkbenchHandlerConfig) *WorkbenchHandler {
	sceneStore := cfg.SceneStore
	if sceneStore == nil {
		sceneStore = scene.NewStore(scene.DefaultTTL)
	}
	reportRegistry := cfg.ReportRegistry
	if reportRegistry == nil {
		reportRegistry = report.NewDefaultRegistry()
	}
	return &WorkbenchHandler{
		manager:           cfg.Manager,
		templates:         mdtemplate.MustParse(templateFS, "templates/*.md.tmpl"),
		waitTimeout:       defaultWorkbenchWaitTimeout,
		renderer:          cfg.Renderer,
		assetStore:        cfg.AssetStore,
		sceneStore:        sceneStore,
		reportUploadStore: cfg.ReportUploadStore,
		reportRegistry:    reportRegistry,
		baseURL:           strings.TrimSuffix(cfg.BaseURL, "/"),
	}
}

// Register registers workbench tools to the MCP server.
func (h *WorkbenchHandler) Register(srv *mcpsdk.Server) {
	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "search_timelines",
		Description: `Search the resource timeline tree with a filter and return matching nodes with event and revision counts, per-severity log counts including descendants, and compressed revision state transitions. Timeline CEL uses path["<key>"], name, timelineType, match(), revision_body(), minSeverity(WARNING), hasSeverity(ERROR). Log CEL uses severity >= WARNING, logType, body("field.path", "regex") (single dot-separated field path; combine multiple paths with ||), or 1-arg body("regex") (matches any field in the full log body including metadata like insertId). The Filter vocabulary section of khi://inspections/{id} and this response lists the path keys, timelineType values, and logType values of the inspection.`,
	}, h.handleSearchTimelines)

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "search_logs",
		Description: `Search logs across all timelines with a filter and return severity counts, top linked timelines, and evenly spaced sample logs. Timeline CEL uses path["<key>"], name, timelineType, match(), revision_body(), minSeverity(WARNING), hasSeverity(ERROR). Log CEL uses severity >= WARNING, logType, body("field.path", "regex") (single dot-separated field path; combine multiple paths with ||), or 1-arg body("regex") (matches any field in the full log body including metadata like insertId). The Filter vocabulary section of khi://inspections/{id} and this response lists the path keys, timelineType values, and logType values of the inspection.`,
	}, h.handleSearchLogs)

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "get_timeline_logs",
		Description: `List logs on one timeline, oldest first, with an optional log CEL and time range filter, and count the other timelines linked to the matching logs. Log CEL uses severity >= WARNING, logType, body("field.path", "regex") (single dot-separated field path; combine multiple paths with ||), or 1-arg body("regex") (matches any field in the full log body including metadata like insertId). The logType values are listed in the Filter vocabulary section of khi://inspections/{id}, search_timelines, and search_logs. Results are paginated; pass the pageToken from the last line to read the next page.`,
	}, h.handleGetTimelineLogs)

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "get_log",
		Description: `Get one log with its metadata, linked timelines, and full body in YAML. Long bodies are truncated; pass the byteOffset from the last line to read the rest.`,
	}, h.handleGetLog)

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "get_resource_revisions",
		Description: `List the revisions of a timeline, oldest first, with verb, state, principal, source log, and added/deleted line counts against the previous revision. Results are paginated; pass the pageToken from the last line to read the next page.`,
	}, h.handleGetResourceRevisions)

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "get_resource_manifest",
		Description: `Get the manifest of a resource at a revision index or at a point in time (metadata.managedFields is omitted by default; set includeManagedFields to true to include it). Long manifests are truncated; pass the byteOffset from the last line together with the revisionIndex shown in the response to read the rest.`,
	}, h.handleGetResourceManifest)

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "get_resource_diff",
		Description: `Get the unified diff between a resource revision and the revision right before it (metadata.managedFields is omitted by default; set includeManagedFields to true to include it). Long diffs are truncated; pass the byteOffset from the last line to read the rest.`,
	}, h.handleGetResourceDiff)

	if h.renderer != nil {
		mcpsdk.AddTool(srv, &mcpsdk.Tool{
			Name:        "render_timelines",
			Description: `Render resource timelines, visual annotations (shared palette, markers, spans, rowHighlights, connectors, callouts), and a synchronized bottom-docked evidence deck (diffExcerpts and manifestExcerpts sliced via explicit JSONPath paths with metadata.managedFields omitted, plus logExcerpts sliced via JSONPath path and/or substring query windows) as a PNG image. Declare reusable role colors in annotations.palette and reference them via paletteId (or omit paletteId on co-anchored items and highlighted rows to inherit colors automatically). Every call issues an immutable sceneId alongside a static PNG imageUrl and a clickable interactiveUrl that opens the same annotated scene in the KHI Web UI with jump links to full diffs, manifests, and logs. Specify inspectionId with filter/timelineIds to create a new scene, or specify parentSceneId to incrementally refine filters/annotations or branch into audience-specific variants (using clearLayers or removeIds). Timelines referenced by annotations are automatically included with their ancestors.`,
		}, h.handleRenderTimelines)
	}

	if h.reportUploadStore != nil {
		mcpsdk.AddTool(srv, &mcpsdk.Tool{
			Name:        "request_report_upload",
			Description: "Get a short-lived one-time HTTP PUT URL and reportUploadId to upload a Markdown report file for validate_report and render_report without inlining the full report text in JSON tool arguments. Upload the report file with curl, then reuse reportUploadId with validate_report and render_report. Each URL accepts only one upload; call this tool again to upload a revised report.",
		}, h.handleRequestReportUpload)
	}

	if h.assetStore != nil && h.reportRegistry != nil {
		mcpsdk.AddTool(srv, &mcpsdk.Tool{
			Name:        "render_report",
			Description: "Expand HTML-comment YAML embed directives (<!-- khi:embed ... -->) in a Markdown report deterministically using KHI inspection logs and timeline scenes, preserving khi:embed:begin and khi:embed:end markers so repeated runs are idempotent. Read khi://report-embedders for supported directive types and parameters. Pass all consulted inspectionIds and either reportUploadId (reusable from request_report_upload / validate_report) or short inline report. Returns a download URL for the rendered Markdown by default (outputMode=\"artifact\") or inline Markdown up to 64 KiB (outputMode=\"inline\"). Fails all directives and issues no artifact if any directive has an error.",
		}, h.handleRenderReport)

		AddResource(srv, &mcpsdk.Resource{
			URI:         reportEmbeddersResourceURI,
			Name:        "Report embedders",
			Description: "Catalog of registered khi:embed directive types, parameters, and examples supported by render_report.",
			MIMEType:    "text/markdown",
		}, h.handleReportEmbeddersResource)
	}

	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "validate_report",
		Description: "Validate a Markdown troubleshooting report or writeup against one or more inspections. Checks non-fenced inline code spans against inspection logs, validates khi:embed directives (see khi://report-embedders), and warns on raw log or LQL fenced blocks outside expanded embeds. Bodies inside paired khi:embed:begin/end markers are skipped by downstream log checks; re-run render_report to refresh them. Supply either reportUploadId or short inline report, not both.",
	}, h.handleValidateReport)
}

// acquireWorkbench loads or retrieves a workbench for the inspection, waiting up to waitTimeout.
// If the workbench or index is still loading when the timeout expires, it returns a WORKBENCH_LOADING tool result.
func (h *WorkbenchHandler) acquireWorkbench(ctx context.Context, inspectionID string) (*workbench.Workbench, *mcpsdk.CallToolResult, error) {
	waitCtx, cancel := context.WithTimeout(ctx, h.waitTimeout)
	defer cancel()

	handle := h.manager.Load(inspectionID, workbench.AccessorMCP)
	wb, err := handle.Wait(waitCtx, func(apiv1.OpenWorkbenchResponse_Stage, float64, string) error { return nil })
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			p := handle.Progress()
			return h.workbenchLoadingResult(ctx, inspectionID, loadStageName(p.Stage), p.Percentage/100.0)
		}
		if errors.Is(err, workbench.ErrInspectionNotFound) {
			res, _, err := inspectionNotFoundResult(ctx, inspectionID)
			return nil, res, err
		}
		return nil, nil, err
	}

	err = wb.AwaitIndex(waitCtx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			_, pct, _, _ := wb.IndexStatus()
			return h.workbenchLoadingResult(ctx, inspectionID, "BUILDING_INDEX", pct/100.0)
		}
		return nil, nil, err
	}

	return wb, nil, nil
}

func (h *WorkbenchHandler) workbenchLoadingResult(ctx context.Context, inspectionID, stage string, progressRatio float64) (*workbench.Workbench, *mcpsdk.CallToolResult, error) {
	res, _, err := h.templates.ErrorToolResult(ctx, "WORKBENCH_LOADING", "workbench_loading.md.tmpl", workbenchLoadingData{
		ID:            inspectionID,
		Stage:         stage,
		ProgressRatio: progressRatio,
	})
	return nil, res, err
}

func loadStageName(stage apiv1.OpenWorkbenchResponse_Stage) string {
	if stage == apiv1.OpenWorkbenchResponse_STAGE_UNSPECIFIED {
		return "INITIALIZING"
	}
	return strings.TrimPrefix(stage.String(), "STAGE_")
}
