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
	"fmt"
	"strconv"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const embedTypeLog = "log"

type logEmbedder struct{}

type logArgs struct {
	InspectionID string `yaml:"inspectionId" json:"inspectionId" jsonschema:"Target inspection ID within the request inspectionIds."`
	LogID        string `yaml:"logId" json:"logId" jsonschema:"Positive uint32 log ID."`
}

func (e *logEmbedder) Type() string {
	return embedTypeLog
}

func (e *logEmbedder) Describe() EmbedderSpec {
	return EmbedderSpec{
		Type:       embedTypeLog,
		Summary:    "Render a log entry body verbatim as a YAML fenced code block.",
		ArgsSchema: MustArgsSchema[logArgs](),
		Example: `<!-- khi:embed
type: log
args:
  inspectionId: "inspection-1"
  logId: "1089"
-->`,
	}
}

func (e *logEmbedder) Validate(ctx context.Context, ectx *EmbedContext, req EmbedRequest) []DirectiveDiagnostic {
	args, decodeDiag := decodeArgsWithLine[logArgs](req)
	if decodeDiag != nil {
		return []DirectiveDiagnostic{*decodeDiag}
	}
	logID, diags := validateLogTargetArgs(req.Line, args.InspectionID, args.LogID, ectx)
	if len(diags) > 0 {
		return diags
	}
	if _, diag := lookupValidatedLogMeta(ctx, ectx, req.Line, args.InspectionID, logID); diag != nil {
		return []DirectiveDiagnostic{*diag}
	}
	return nil
}

func (e *logEmbedder) Render(ctx context.Context, ectx *EmbedContext, req EmbedRequest) (string, error) {
	args, err := DecodeArgs[logArgs](req.RawYAML)
	if err != nil {
		return "", err
	}
	logID, parseErr := parsePositiveUint32(args.LogID)
	if parseErr != nil {
		return "", newDiagError(req.Line, CodeInvalidArgument, "args.logId", parseErr.Error())
	}
	detail, found, err := ectx.Log(ctx, args.InspectionID, logID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", newDiagError(req.Line, CodeTargetNotFound, "args.logId", fmt.Sprintf("log %q not found in %s", args.LogID, args.InspectionID))
	}
	return md.Fence("yaml", detail.YAMLBody), nil
}

func lookupValidatedLogMeta(ctx context.Context, ectx *EmbedContext, line int, inspectionID string, logID uint32) (workbench.LogQueryMetadata, *DirectiveDiagnostic) {
	meta, found, err := ectx.LogQueryMetadata(ctx, inspectionID, logID)
	if err != nil {
		return workbench.LogQueryMetadata{}, newDiag(line, CodeInvalidArgument, "args.logId", err.Error())
	}
	if !found {
		return workbench.LogQueryMetadata{}, newDiag(line, CodeTargetNotFound, "args.logId", fmt.Sprintf("log \"%d\" not found in %s", logID, inspectionID))
	}
	return meta, nil
}

func validateLogTargetArgs(line int, inspectionID string, logIDStr string, ectx *EmbedContext) (uint32, []DirectiveDiagnostic) {
	var diags []DirectiveDiagnostic
	if inspectionID == "" {
		diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.inspectionId", "missing required argument \"inspectionId\""))
	} else if !ectx.HasInspection(inspectionID) {
		diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.inspectionId", fmt.Sprintf("inspection %q is not in inspectionIds", inspectionID)))
	}
	var logID uint32
	if logIDStr == "" {
		diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.logId", "missing required argument \"logId\""))
	} else {
		parsed, err := parsePositiveUint32(logIDStr)
		if err != nil {
			diags = append(diags, *newDiag(line, CodeInvalidArgument, "args.logId", err.Error()))
		} else {
			logID = parsed
		}
	}
	return logID, diags
}

func parsePositiveUint32(raw string) (uint32, error) {
	v, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || v == 0 {
		return 0, fmt.Errorf("logId %q must be a positive uint32 string", raw)
	}
	return uint32(v), nil
}
