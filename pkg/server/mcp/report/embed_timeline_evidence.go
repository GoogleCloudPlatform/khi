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

package report

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
)

const (
	embedTypeTimelineEvidence = "timeline_evidence"
	evidenceStyleTable        = "table"
	evidenceStyleDetails      = "details"
	defaultHeadingLevel       = 4
	minHeadingLevel           = 2
	maxHeadingLevel           = 6
)

type timelineEvidenceEmbedder struct{}

type timelineEvidenceArgs struct {
	SceneID         string   `yaml:"sceneId"`
	Style           *string  `yaml:"style"`
	Badges          []string `yaml:"badges"`
	IncludeExcerpts *bool    `yaml:"includeExcerpts"`
	IncludeQueries  *bool    `yaml:"includeQueries"`
	HeadingLevel    *int     `yaml:"headingLevel"`
}

func (e *timelineEvidenceEmbedder) Type() string {
	return embedTypeTimelineEvidence
}

func (e *timelineEvidenceEmbedder) Describe() EmbedderSpec {
	return EmbedderSpec{
		Type:    embedTypeTimelineEvidence,
		Summary: "Render resolved evidence rows from a timeline scene as a table or detail sections.",
		Params: []ParamSpec{
			{
				Name:        "sceneId",
				Type:        "string",
				Required:    true,
				Description: "Timeline scene ID returned by render_timelines.",
			},
			{
				Name:        "style",
				Type:        "string",
				Default:     `"table"`,
				Description: `Output layout: "table" or "details".`,
			},
			{
				Name:        "badges",
				Type:        "[]string",
				Description: "Optional list of badge labels to include (deduplicated, ordered chronologically).",
			},
			{
				Name:        "includeExcerpts",
				Type:        "bool",
				Default:     "true",
				Description: `Include sliced excerpt fences (valid only when style is "details").`,
			},
			{
				Name:        "includeQueries",
				Type:        "bool",
				Default:     "false",
				Description: `Include single-log query fences (valid only when style is "details").`,
			},
			{
				Name:        "headingLevel",
				Type:        "int",
				Default:     "4",
				Description: `Markdown heading level (2..6; valid only when style is "details").`,
			},
		},
		Example: `<!-- khi:embed
type: timeline_evidence
args:
  sceneId: "scn_3k9m2p7q4r8t1v5w"
-->`,
	}
}

func (e *timelineEvidenceEmbedder) CollectRefs(req EmbedRequest) ([]EmbedRef, error) {
	args, err := DecodeArgs[timelineEvidenceArgs](req.RawYAML)
	if err != nil || args.SceneID == "" {
		return nil, err
	}
	kind := RefScene
	if ptrOrDefault(args.IncludeQueries, false) {
		kind = RefSceneWithLogs
	}
	return []EmbedRef{
		{
			Kind:    kind,
			SceneID: args.SceneID,
		},
	}, nil
}

func (e *timelineEvidenceEmbedder) Validate(_ context.Context, ectx *EmbedContext, req EmbedRequest) []DirectiveDiagnostic {
	args, decodeDiag := decodeArgsWithLine[timelineEvidenceArgs](req)
	if decodeDiag != nil {
		return []DirectiveDiagnostic{*decodeDiag}
	}
	diags := validateTimelineEvidenceArgs(req.Line, args)
	if len(diags) > 0 {
		return diags
	}
	stored, err := ectx.Scene(args.SceneID)
	if err != nil {
		if errors.Is(err, scene.ErrExpiredScene) {
			return []DirectiveDiagnostic{
				*newDiag(req.Line, CodeSceneUnavailable, "args.sceneId", fmt.Sprintf("scene %q has expired", args.SceneID)),
			}
		}
		return []DirectiveDiagnostic{
			*newDiag(req.Line, CodeSceneUnavailable, "args.sceneId", fmt.Sprintf("scene %q not found", args.SceneID)),
		}
	}
	if !ectx.HasInspection(stored.Document.InspectionID) {
		return []DirectiveDiagnostic{
			*newDiag(req.Line, CodeInvalidArgument, "args.sceneId", fmt.Sprintf("scene %q belongs to inspection %q outside inspectionIds", args.SceneID, stored.Document.InspectionID)),
		}
	}
	rows := scene.BuildResolvedEvidenceRows(stored.Document.Overlay)
	return findMissingBadgeDiagnostics(req.Line, args.SceneID, args.Badges, rows)
}

func (e *timelineEvidenceEmbedder) Render(ctx context.Context, ectx *EmbedContext, req EmbedRequest) (string, error) {
	args, err := DecodeArgs[timelineEvidenceArgs](req.RawYAML)
	if err != nil {
		return "", err
	}
	stored, err := ectx.Scene(args.SceneID)
	if err != nil {
		if errors.Is(err, scene.ErrExpiredScene) {
			return "", newDiagError(req.Line, CodeSceneUnavailable, "args.sceneId", fmt.Sprintf("scene %q has expired", args.SceneID))
		}
		return "", newDiagError(req.Line, CodeSceneUnavailable, "args.sceneId", fmt.Sprintf("scene %q not found", args.SceneID))
	}
	rows := filterEvidenceRowsByBadges(scene.BuildResolvedEvidenceRows(stored.Document.Overlay), args.Badges)
	if len(rows) == 0 {
		return "_No resolved evidence._", nil
	}
	if ptrOrDefault(args.Style, evidenceStyleTable) == evidenceStyleTable {
		return renderEvidenceTable(rows), nil
	}
	return renderEvidenceDetails(ctx, ectx, stored.Document.InspectionID, rows, args)
}

func validateTimelineEvidenceArgs(line int, args timelineEvidenceArgs) []DirectiveDiagnostic {
	var diags []DirectiveDiagnostic
	if args.SceneID == "" {
		diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.sceneId", "missing required argument \"sceneId\""))
	}
	style := ptrOrDefault(args.Style, evidenceStyleTable)
	if style != evidenceStyleTable && style != evidenceStyleDetails {
		diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.style", fmt.Sprintf("style must be %q or %q", evidenceStyleTable, evidenceStyleDetails)))
	}
	if style == evidenceStyleTable {
		if args.IncludeExcerpts != nil {
			diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.includeExcerpts", `includeExcerpts is only valid when style is "details"`))
		}
		if args.IncludeQueries != nil {
			diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.includeQueries", `includeQueries is only valid when style is "details"`))
		}
		if args.HeadingLevel != nil {
			diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.headingLevel", `headingLevel is only valid when style is "details"`))
		}
	}
	if args.HeadingLevel != nil && (*args.HeadingLevel < minHeadingLevel || *args.HeadingLevel > maxHeadingLevel) {
		diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.headingLevel", fmt.Sprintf("headingLevel must be between %d and %d", minHeadingLevel, maxHeadingLevel)))
	}
	return diags
}

func findMissingBadgeDiagnostics(line int, sceneID string, badges []string, rows []scene.ResolvedEvidenceRow) []DirectiveDiagnostic {
	if len(badges) == 0 {
		return nil
	}
	present := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		present[row.Badge] = struct{}{}
	}
	seen := make(map[string]struct{}, len(badges))
	var diags []DirectiveDiagnostic
	for _, badge := range badges {
		if _, dup := seen[badge]; dup {
			continue
		}
		seen[badge] = struct{}{}
		if _, ok := present[badge]; !ok {
			diags = append(diags, *newDiag(line, CodeTargetNotFound, "args.badges", fmt.Sprintf("badge %q not found in scene %s", badge, sceneID)))
		}
	}
	return diags
}

func filterEvidenceRowsByBadges(rows []scene.ResolvedEvidenceRow, badges []string) []scene.ResolvedEvidenceRow {
	if len(badges) == 0 {
		return rows
	}
	wanted := make(map[string]struct{}, len(badges))
	for _, badge := range badges {
		wanted[badge] = struct{}{}
	}
	filtered := make([]scene.ResolvedEvidenceRow, 0, len(rows))
	for _, row := range rows {
		if _, ok := wanted[row.Badge]; ok {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

func renderEvidenceTable(rows []scene.ResolvedEvidenceRow) string {
	lines := make([]string, 0, len(rows)+2)
	lines = append(lines, "| Badge | Kind | UTC Time | Resource | Principal | KHI Pointer | External ID | Label |")
	lines = append(lines, "| --- | --- | --- | --- | --- | --- | --- | --- |")
	for _, row := range rows {
		lines = append(lines, fmt.Sprintf(
			"| %s | %s | %s | %s | %s | %s | %s | %s |",
			cleanCell(row.Badge),
			cleanCell(row.Kind),
			cleanCell(row.UTCTime),
			cleanCell(row.Resource),
			cleanCell(row.Principal),
			cleanCell(row.KHIPointer),
			formatExternalIDCell(row),
			cleanCell(row.Label),
		))
	}
	return strings.Join(lines, "\n")
}

func renderEvidenceDetails(ctx context.Context, ectx *EmbedContext, inspectionID string, rows []scene.ResolvedEvidenceRow, args timelineEvidenceArgs) (string, error) {
	headingPrefix := strings.Repeat("#", ptrOrDefault(args.HeadingLevel, defaultHeadingLevel))
	includeExcerpts := ptrOrDefault(args.IncludeExcerpts, true)
	includeQueries := ptrOrDefault(args.IncludeQueries, false)
	sections := make([]string, 0, len(rows))
	for _, row := range rows {
		queryFence := ""
		queryUnavailable := false
		if includeQueries {
			if row.LogID == 0 {
				queryUnavailable = true
			} else {
				meta, found, err := ectx.LogQueryMetadata(ctx, inspectionID, row.LogID)
				if err != nil {
					return "", err
				}
				if found {
					var supported bool
					queryFence, supported = renderLogQuery(meta, "", 0, false, false)
					queryUnavailable = !supported
				} else {
					queryUnavailable = true
				}
			}
		}
		sections = append(sections, formatEvidenceDetailSection(headingPrefix, row, includeExcerpts, queryFence, queryUnavailable))
	}
	return strings.Join(sections, doubleLF), nil
}

func formatEvidenceDetailSection(headingPrefix string, row scene.ResolvedEvidenceRow, includeExcerpts bool, queryFence string, queryUnavailable bool) string {
	title := row.Title
	if title == "" {
		title = row.Label
	}
	heading := headingPrefix + " " + cleanInline(title)
	if row.Badge != "" {
		heading = fmt.Sprintf("%s [%s] %s", headingPrefix, cleanInline(row.Badge), cleanInline(title))
	}
	bullets := []string{
		"- UTC Time: " + cleanInline(row.UTCTime),
		"- Kind: " + cleanInline(row.Kind),
		"- Resource: " + cleanInline(row.Resource),
		"- Principal: " + cleanInline(row.Principal),
		"- KHI Pointer: " + cleanInline(row.KHIPointer),
		"- External ID: " + formatExternalID(row),
	}
	if row.Note != "" && (row.Title != "" || row.Note != row.Label) {
		bullets = append(bullets, "- Note: "+cleanInline(row.Note))
	}
	if queryUnavailable {
		bullets = append(bullets, "- Query: unavailable")
	}
	blocks := []string{
		heading,
		strings.Join(bullets, "\n"),
	}
	if includeExcerpts && len(row.Lines) > 0 {
		blocks = append(blocks, md.Fence("yaml", formatExcerptLines(row.Kind, row.Lines)))
	}
	if queryFence != "" {
		blocks = append(blocks, queryFence)
	}
	return strings.Join(blocks, doubleLF)
}

func formatExcerptLines(kind string, lines []scene.ExcerptLine) string {
	isDiff := kind == string(scene.ExcerptKindDiff)
	out := make([]string, len(lines))
	for i, l := range lines {
		switch l.Kind {
		case scene.ExcerptLineKindAdded:
			out[i] = "+ " + l.Text
		case scene.ExcerptLineKindDeleted:
			out[i] = "- " + l.Text
		case scene.ExcerptLineKindOmitted:
			out[i] = fmt.Sprintf("# ... (%s)", l.Text)
		default:
			if isDiff {
				out[i] = "  " + l.Text
			} else {
				out[i] = l.Text
			}
		}
	}
	return strings.Join(out, "\n")
}

func formatExternalID(row scene.ResolvedEvidenceRow) string {
	if row.InsertID != "" {
		return md.Code(row.InsertID)
	}
	if row.AuditID != "" {
		return md.Code(row.AuditID)
	}
	return "-"
}

func formatExternalIDCell(row scene.ResolvedEvidenceRow) string {
	return strings.ReplaceAll(formatExternalID(row), "|", `\|`)
}

func cleanCell(s string) string {
	return md.EscapeHTMLCommentOpen(md.Cell(s))
}
