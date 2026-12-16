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
	"fmt"
	"io"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	khiArchiveContentType = "application/octet-stream"
	khiArchiveExtension   = ".khi"
	fallbackExportStem    = "inspection"
)

var _ StreamableAsset = inspectionStoreAsset{}

// ExportInspectionInput defines the input parameters for the export_inspection tool.
type ExportInspectionInput struct {
	// InspectionID is the unique identifier of the target inspection.
	InspectionID string `json:"inspectionId" jsonschema:"The unique identifier of the completed inspection to export."`
}

type exportInspectionData struct {
	ID            string
	URL           string
	FileName      string
	ShellFileName string
	SizeBytes     int64
	ExpiresAt     time.Time
}

type inspectionStoreAsset struct {
	store inspectioncore.Store
}

func (h *InspectionHandler) handleExportInspection(ctx context.Context, req *mcpsdk.CallToolRequest, in ExportInspectionInput) (*mcpsdk.CallToolResult, any, error) {
	runner := h.server.GetInspection(in.InspectionID)
	if runner == nil {
		return inspectionNotFoundResult(ctx, in.InspectionID)
	}

	if !runner.Started() {
		return inspectionNotStartedResult(ctx)
	}

	metadata, err := runner.GetCurrentMetadata()
	if err != nil {
		return nil, nil, err
	}

	// Imported inspections may omit progress metadata and are always complete,
	// matching the DONE fallback of handleListInspections and buildWaitInspectionData.
	phase := inspectionmetadata.TaskProgressPhase(inspectionmetadata.TaskPhaseDone)
	if progress, found := typedmap.Get(metadata, inspectionmetadata.ProgressMetadataKey); found && progress != nil {
		phase = progress.Snapshot().Phase
	}
	if phase != inspectionmetadata.TaskPhaseDone {
		return inspectionExportNotReadyResult(ctx, in.InspectionID, phase)
	}

	result, err := runner.Result()
	if err != nil {
		return inspectionDataUnavailableResult(ctx, in.InspectionID, err)
	}
	if result == nil || result.ResultStore == nil {
		return mdtemplate.ErrorResult(ctx, "INSPECTION_DATA_UNAVAILABLE",
			fmt.Sprintf("Inspection %s has no stored `.khi` archive.", md.Code(in.InspectionID)))
	}

	sizeBytes, err := result.ResultStore.GetInspectionResultSizeInBytes()
	if err != nil {
		return inspectionDataUnavailableResult(ctx, in.InspectionID, err)
	}

	var suggestedName string
	if header, found := typedmap.Get(metadata, inspectionmetadata.HeaderMetadataKey); found && header != nil {
		suggestedName = header.SuggestedFileName
		if strings.TrimSpace(suggestedName) == "" {
			suggestedName = header.InspectionName
		}
	}
	fileName := sanitizeExportFileName(suggestedName, in.InspectionID)

	grant := h.assetStore.IssueStream(
		inspectionStoreAsset{store: result.ResultStore},
		khiArchiveContentType,
		khiArchiveExtension,
		fileName,
	)

	return h.templates.ToolResult("export_inspection.md.tmpl", exportInspectionData{
		ID:            in.InspectionID,
		URL:           grant.URL,
		FileName:      fileName,
		ShellFileName: shellSingleQuote(fileName),
		SizeBytes:     int64(sizeBytes),
		ExpiresAt:     grant.ExpiresAt,
	})
}

func (a inspectionStoreAsset) Size() (int64, error) {
	size, err := a.store.GetInspectionResultSizeInBytes()
	if err != nil {
		return 0, err
	}
	return int64(size), nil
}

func (a inspectionStoreAsset) OpenRange(offset, length int64) (io.ReadCloser, error) {
	return a.store.GetRangeReader(offset, length)
}

func inspectionExportNotReadyResult(ctx context.Context, id string, phase inspectionmetadata.TaskProgressPhase) (*mcpsdk.CallToolResult, any, error) {
	switch phase {
	case inspectionmetadata.TaskPhaseRunning:
		return mdtemplate.ErrorResult(ctx, "INSPECTION_NOT_READY",
			fmt.Sprintf("Inspection %s is still running (status: RUNNING).", md.Code(id)),
			"Call `wait_inspection` until it reaches DONE, then call `export_inspection`.")
	case inspectionmetadata.TaskPhaseError:
		return mdtemplate.ErrorResult(ctx, "INSPECTION_NOT_READY",
			fmt.Sprintf("Inspection %s finished with status ERROR and produced no `.khi` archive.", md.Code(id)),
			"Call `wait_inspection` to see which task failed.")
	case inspectionmetadata.TaskPhaseCancelled:
		return mdtemplate.ErrorResult(ctx, "INSPECTION_NOT_READY",
			fmt.Sprintf("Inspection %s was cancelled and produced no `.khi` archive.", md.Code(id)))
	default:
		return mdtemplate.ErrorResult(ctx, "INSPECTION_NOT_READY",
			fmt.Sprintf("Inspection %s is in status %s and cannot be exported.", md.Code(id), phase))
	}
}

func inspectionDataUnavailableResult(ctx context.Context, id string, cause error) (*mcpsdk.CallToolResult, any, error) {
	return mdtemplate.ErrorResult(ctx, "INSPECTION_DATA_UNAVAILABLE",
		fmt.Sprintf("Failed to access `.khi` archive for inspection %s: %s.", md.Code(id), cause.Error()))
}

// sanitizeExportFileName produces a safe single-segment .khi filename from suggestedFileName,
// falling back to inspectionID or a default stem when no safe characters remain.
func sanitizeExportFileName(suggestedFileName string, inspectionID string) string {
	return sanitizeFileName(suggestedFileName, inspectionID, fallbackExportStem, khiArchiveExtension)
}

// sanitizeFileName produces a safe single-segment filename ending with the lowercase extension ext
// from suggestedFileName, falling back to fallbackID or fallbackStem when no safe characters remain.
func sanitizeFileName(suggestedFileName string, fallbackID string, fallbackStem string, ext string) string {
	stem := sanitizeFileNameStem(suggestedFileName, ext)
	if stem == "" {
		stem = sanitizeFileNameStem(fallbackID, ext)
	}
	if stem == "" {
		stem = fallbackStem
	}
	return stem + ext
}

func sanitizeFileNameStem(raw string, ext string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(trimmed), ext) {
		trimmed = trimmed[:len(trimmed)-len(ext)]
	}
	sanitized := strings.Map(func(r rune) rune {
		if isUnsafeFileNameRune(r) {
			return '_'
		}
		return r
	}, trimmed)
	sanitized = strings.TrimLeft(sanitized, ". \t")
	return strings.TrimSpace(sanitized)
}

func isUnsafeFileNameRune(r rune) bool {
	if r < 0x20 || r == 0x7f {
		return true
	}
	switch r {
	case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
		return true
	default:
		return false
	}
}

// shellSingleQuote wraps value in POSIX single quotes, escaping embedded single quotes.
func shellSingleQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
