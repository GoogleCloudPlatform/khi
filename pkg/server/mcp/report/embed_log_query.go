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
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const (
	embedTypeLogQuery = "log_query"
	maxPaddingSeconds = 3600
)

var lqlStringReplacer = strings.NewReplacer(
	`\`, `\\`,
	`"`, `\"`,
	"\n", `\n`,
	"\r", `\r`,
	"\t", `\t`,
)

type logQueryEmbedder struct{}

type logQueryArgs struct {
	InspectionID   string `yaml:"inspectionId"`
	LogID          string `yaml:"logId"`
	PaddingSeconds *int   `yaml:"paddingSeconds"`
	IncludeLogName *bool  `yaml:"includeLogName"`
	IncludeComment *bool  `yaml:"includeComment"`
}

func (e *logQueryEmbedder) Type() string {
	return embedTypeLogQuery
}

func (e *logQueryEmbedder) Describe() EmbedderSpec {
	return EmbedderSpec{
		Type:    embedTypeLogQuery,
		Summary: "Render a query to retrieve a specific log entry.",
		Params: []ParamSpec{
			{
				Name:        "inspectionId",
				Type:        "string",
				Required:    true,
				Description: "Target inspection ID within the request inspectionIds.",
			},
			{
				Name:        "logId",
				Type:        "string",
				Required:    true,
				Description: "Positive uint32 log ID.",
			},
			{
				Name:        "paddingSeconds",
				Type:        "int",
				Default:     "0",
				Description: "Timestamp padding in seconds (0..3600, GCP logs only; keeps insertId).",
			},
			{
				Name:        "includeLogName",
				Type:        "bool",
				Default:     "false",
				Description: "Include the logName filter when present (GCP logs only).",
			},
			{
				Name:        "includeComment",
				Type:        "bool",
				Default:     "false",
				Description: "Prepend a comment carrying the log summary when non-empty.",
			},
		},
		Example: `<!-- khi:embed
type: log_query
args:
  inspectionId: "inspection-1"
  logId: "1089"
-->`,
	}
}

func (e *logQueryEmbedder) CollectRefs(req EmbedRequest) ([]EmbedRef, error) {
	args, err := DecodeArgs[logQueryArgs](req.RawYAML)
	if err != nil {
		return nil, err
	}
	return collectSingleLogRef(RefLogMeta, args.InspectionID, args.LogID), nil
}

func (e *logQueryEmbedder) Validate(ctx context.Context, ectx *EmbedContext, req EmbedRequest) []DirectiveDiagnostic {
	args, decodeDiag := decodeArgsWithLine[logQueryArgs](req)
	if decodeDiag != nil {
		return []DirectiveDiagnostic{*decodeDiag}
	}
	logID, diags := validateLogTargetArgs(req.Line, args.InspectionID, args.LogID, ectx)
	padding := ptrOrDefault(args.PaddingSeconds, 0)
	if padding < 0 || padding > maxPaddingSeconds {
		diags = append(diags, *newDiag(req.Line, CodeInvalidArgument, "args.paddingSeconds", fmt.Sprintf("paddingSeconds must be between 0 and %d", maxPaddingSeconds)))
	}
	if len(diags) > 0 {
		return diags
	}

	meta, diag := lookupValidatedLogMeta(ctx, ectx, req.Line, args.InspectionID, logID)
	if diag != nil {
		return []DirectiveDiagnostic{*diag}
	}
	if meta.InsertID == "" && meta.AuditID == "" {
		return []DirectiveDiagnostic{
			*newDiag(req.Line, CodeInvalidArgument, "args.logId", fmt.Sprintf("log %q has neither insertId nor auditID", args.LogID)),
		}
	}
	if meta.InsertID == "" {
		if padding > 0 {
			diags = append(diags, *newDiag(req.Line, CodeInvalidArgument, "args.paddingSeconds", "paddingSeconds is only supported for logs with insertId"))
		}
		if ptrOrDefault(args.IncludeLogName, false) {
			diags = append(diags, *newDiag(req.Line, CodeInvalidArgument, "args.includeLogName", "includeLogName is only supported for logs with insertId"))
		}
	}
	return diags
}

func (e *logQueryEmbedder) Render(ctx context.Context, ectx *EmbedContext, req EmbedRequest) (string, error) {
	args, err := DecodeArgs[logQueryArgs](req.RawYAML)
	if err != nil {
		return "", err
	}
	logID, parseErr := parsePositiveUint32(args.LogID)
	if parseErr != nil {
		return "", newDiagError(req.Line, CodeInvalidArgument, "args.logId", parseErr.Error())
	}
	meta, found, err := ectx.LogQueryMetadata(ctx, args.InspectionID, logID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", newDiagError(req.Line, CodeTargetNotFound, "args.logId", fmt.Sprintf("log %q not found in %s", args.LogID, args.InspectionID))
	}
	includeComment := ptrOrDefault(args.IncludeComment, false)
	summary := ""
	if includeComment {
		summary, err = ectx.logSummary(ctx, args.InspectionID, logID)
		if err != nil {
			return "", err
		}
	}
	rendered, supported := renderLogQuery(meta, summary, ptrOrDefault(args.PaddingSeconds, 0), ptrOrDefault(args.IncludeLogName, false), includeComment)
	if !supported {
		return "", newDiagError(req.Line, CodeInvalidArgument, "args.logId", fmt.Sprintf("log %q has neither insertId nor auditID", args.LogID))
	}
	return rendered, nil
}

func renderLogQuery(meta workbench.LogQueryMetadata, summary string, paddingSeconds int, includeLogName bool, includeComment bool) (string, bool) {
	if meta.InsertID != "" {
		return renderGCPLogQuery(meta, summary, paddingSeconds, includeLogName, includeComment), true
	}
	if meta.AuditID != "" {
		return renderAuditJQQuery(meta, summary, includeComment), true
	}
	return "", false
}

func renderGCPLogQuery(meta workbench.LogQueryMetadata, summary string, paddingSeconds int, includeLogName bool, includeComment bool) string {
	var lines []string
	if includeComment && summary != "" {
		lines = append(lines, fmt.Sprintf(`-- Log query for "%s"`, escapeLQLString(md.InlineText(summary))))
	}
	lines = append(lines, fmt.Sprintf(`insertId="%s"`, escapeLQLString(meta.InsertID)))
	if includeLogName && meta.LogName != "" {
		lines = append(lines, fmt.Sprintf(`logName="%s"`, escapeLQLString(meta.LogName)))
	}
	if paddingSeconds == 0 {
		ts := meta.RawTimestamp
		if ts == "" {
			ts = meta.Time.UTC().Format(time.RFC3339Nano)
		}
		lines = append(lines, fmt.Sprintf(`timestamp="%s"`, escapeLQLString(ts)))
	} else {
		base := meta.Time.UTC()
		if meta.RawTimestamp != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, meta.RawTimestamp); err == nil {
				base = parsed.UTC()
			}
		}
		pad := time.Duration(paddingSeconds) * time.Second
		lines = append(lines, fmt.Sprintf(`timestamp >= "%s"`, base.Add(-pad).Format(time.RFC3339Nano)))
		lines = append(lines, fmt.Sprintf(`timestamp <= "%s"`, base.Add(pad).Format(time.RFC3339Nano)))
	}
	return md.Fence("log", strings.Join(lines, "\n"))
}

func renderAuditJQQuery(meta workbench.LogQueryMetadata, summary string, includeComment bool) string {
	var lines []string
	if includeComment && summary != "" {
		lines = append(lines, fmt.Sprintf("# Log query for %s", quoteJSONString(md.InlineText(summary))))
	}
	if meta.StageTimestamp != "" {
		lines = append(lines, fmt.Sprintf("select(.auditID == %s and .stageTimestamp == %s)", quoteJSONString(meta.AuditID), quoteJSONString(meta.StageTimestamp)))
	} else {
		lines = append(lines, fmt.Sprintf("select(.auditID == %s)", quoteJSONString(meta.AuditID)))
	}
	return md.Fence("jq", strings.Join(lines, "\n"))
}

func escapeLQLString(s string) string {
	return lqlStringReplacer.Replace(s)
}

func quoteJSONString(s string) string {
	encoded, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(encoded)
}
