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
	"fmt"
	"strconv"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const (
	// defaultDetailPageSize is the page size of get_timeline_logs and get_resource_revisions when pageSize is omitted.
	defaultDetailPageSize = 50
	// maxDetailPageSize caps pageSize so that a single response stays readable.
	maxDetailPageSize = 500
)

// GetTimelineLogsInput defines the input parameters for the get_timeline_logs MCP tool.
type GetTimelineLogsInput struct {
	// InspectionID is the unique identifier of the target inspection.
	InspectionID string `json:"inspectionId" jsonschema:"The target inspection ID."`
	// TimelineID is the timeline ID returned by search_timelines or search_logs.
	TimelineID string `json:"timelineId" jsonschema:"The timeline ID from search_timelines or search_logs."`
	// Filter narrows the timeline's logs by CEL expression and time range.
	Filter workbench.TimelineLogFilter `json:"filter,omitempty" jsonschema:"Log CEL and time range filter parameters."`
	// PageSize limits the number of logs returned per page.
	PageSize int `json:"pageSize,omitempty" jsonschema:"Maximum number of logs per page (default 50, max 500)."`
	// PageToken is the pagination cursor from the previous response.
	PageToken string `json:"pageToken,omitempty" jsonschema:"The pageToken value from the last line of the previous response."`
}

// GetLogInput defines the input parameters for the get_log MCP tool.
type GetLogInput struct {
	// InspectionID is the unique identifier of the target inspection.
	InspectionID string `json:"inspectionId" jsonschema:"The target inspection ID."`
	// LogID is the log ID returned by search_logs or get_timeline_logs.
	LogID string `json:"logId" jsonschema:"The log ID from search_logs or get_timeline_logs."`
	// ByteOffset specifies the starting byte offset when continuing a truncated log body.
	ByteOffset int `json:"byteOffset,omitempty" jsonschema:"The byteOffset value from the last line of the previous response to read the rest of a truncated body."`
}

// GetResourceRevisionsInput defines the input parameters for the get_resource_revisions MCP tool.
type GetResourceRevisionsInput struct {
	// InspectionID is the unique identifier of the target inspection.
	InspectionID string `json:"inspectionId" jsonschema:"The target inspection ID."`
	// TimelineID is the timeline ID returned by search_timelines or search_logs.
	TimelineID string `json:"timelineId" jsonschema:"The timeline ID from search_timelines or search_logs."`
	// StartTime sets the inclusive start of the revision time range filter.
	StartTime *time.Time `json:"startTime,omitempty" jsonschema:"Inclusive start of the revision time range in RFC3339 format."`
	// EndTime sets the inclusive end of the revision time range filter.
	EndTime *time.Time `json:"endTime,omitempty" jsonschema:"Inclusive end of the revision time range in RFC3339 format."`
	// PageSize limits the number of revisions returned per page.
	PageSize int `json:"pageSize,omitempty" jsonschema:"Maximum number of revisions per page (default 50, max 500)."`
	// PageToken is the pagination cursor from the previous response.
	PageToken string `json:"pageToken,omitempty" jsonschema:"The pageToken value from the last line of the previous response."`
}

// GetResourceManifestInput defines the input parameters for the get_resource_manifest MCP tool.
type GetResourceManifestInput struct {
	// InspectionID is the unique identifier of the target inspection.
	InspectionID string `json:"inspectionId" jsonschema:"The target inspection ID."`
	// TimelineID is the timeline ID returned by search_timelines or search_logs.
	TimelineID string `json:"timelineId" jsonschema:"The timeline ID from search_timelines or search_logs."`
	// RevisionIndex selects the target revision by its 0-based index.
	RevisionIndex *int `json:"revisionIndex,omitempty" jsonschema:"The revision index from get_resource_revisions. Specify either revisionIndex or time."`
	// Time selects the revision effective at the specified timestamp.
	Time *time.Time `json:"time,omitempty" jsonschema:"Selects the revision effective at this time in RFC3339 format. Specify either revisionIndex or time."`
	// ByteOffset specifies the starting byte offset when continuing a truncated manifest body.
	ByteOffset int `json:"byteOffset,omitempty" jsonschema:"The byteOffset value from the last line of the previous response to read the rest of a truncated body. Pass it with the revisionIndex of that response."`
	// IncludeManagedFields controls whether metadata.managedFields is retained in the returned manifest.
	IncludeManagedFields bool `json:"includeManagedFields,omitempty" jsonschema:"Include metadata.managedFields in the returned manifest. Defaults to false because managedFields is large and rarely needed."`
}

// GetResourceDiffInput defines the input parameters for the get_resource_diff MCP tool.
type GetResourceDiffInput struct {
	// InspectionID is the unique identifier of the target inspection.
	InspectionID string `json:"inspectionId" jsonschema:"The target inspection ID."`
	// TimelineID is the timeline ID returned by search_timelines or search_logs.
	TimelineID string `json:"timelineId" jsonschema:"The timeline ID from search_timelines or search_logs."`
	// RevisionIndex identifies the target revision to diff against the preceding revision.
	RevisionIndex int `json:"revisionIndex" jsonschema:"The revision index from get_resource_revisions. The diff is taken against the revision right before it."`
	// ByteOffset specifies the starting byte offset when continuing a truncated diff.
	ByteOffset int `json:"byteOffset,omitempty" jsonschema:"The byteOffset value from the last line of the previous response to read the rest of a truncated diff."`
	// IncludeManagedFields controls whether metadata.managedFields is included in the diff calculation.
	IncludeManagedFields bool `json:"includeManagedFields,omitempty" jsonschema:"Include metadata.managedFields in the computed diff. Defaults to false because managedFields is large and rarely needed."`
}

func (h *WorkbenchHandler) handleGetTimelineLogs(ctx context.Context, _ *mcpsdk.CallToolRequest, input GetTimelineLogsInput) (*mcpsdk.CallToolResult, any, error) {
	if input.InspectionID == "" {
		return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "inspectionId is required.")
	}
	timelineID, ok := parseIDArgument(input.TimelineID)
	if !ok {
		return invalidIDResult(ctx, "timelineId", input.TimelineID)
	}
	if field, err := workbench.ValidateFilter(workbench.Filter{LogQuery: input.Filter.LogQuery}); err != nil {
		return mdtemplate.CELErrorResult(ctx, field, input.Filter.LogQuery, err)
	}

	wb, errRes, err := h.acquireWorkbench(ctx, input.InspectionID)
	if err != nil || errRes != nil {
		return errRes, nil, err
	}

	// Retrieve all matching logs to aggregate linked-timeline information across the
	// full result set, then paginate the log entries here for the response.
	res, err := wb.GetTimelineLogs(ctx, timelineID, input.Filter)
	if errors.Is(err, workbench.ErrTimelineNotFound) {
		return timelineNotFoundResult(ctx, input.InspectionID, input.TimelineID)
	}
	if err != nil {
		return nil, nil, err
	}
	page, err := mdtemplate.Paginate(res.Logs, input.PageSize, defaultDetailPageSize, maxDetailPageSize, input.PageToken)
	if err != nil {
		return invalidPageTokenResult(ctx, err)
	}
	metadata.SetHasMore(ctx, page.NextPageToken != "")

	return h.templates.ToolResult("get_timeline_logs.md.tmpl", buildTimelineLogsTemplateData(res, page))
}

func (h *WorkbenchHandler) handleGetLog(ctx context.Context, _ *mcpsdk.CallToolRequest, input GetLogInput) (*mcpsdk.CallToolResult, any, error) {
	if input.InspectionID == "" {
		return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "inspectionId is required.")
	}
	logID, ok := parseIDArgument(input.LogID)
	if !ok {
		return invalidIDResult(ctx, "logId", input.LogID)
	}
	if input.ByteOffset < 0 {
		return negativeByteOffsetResult(ctx, input.ByteOffset)
	}

	wb, errRes, err := h.acquireWorkbench(ctx, input.InspectionID)
	if err != nil || errRes != nil {
		return errRes, nil, err
	}

	detail, err := wb.GetLogDetail(logID, input.ByteOffset)
	if errors.Is(err, workbench.ErrLogNotFound) {
		return mdtemplate.ErrorResult(ctx, "LOG_NOT_FOUND",
			fmt.Sprintf("No log with ID %s exists in inspection %s.", md.Code(input.LogID), md.Code(input.InspectionID)),
			"Use a log ID from `search_logs` or `get_timeline_logs`.",
		)
	}
	if err != nil {
		return nil, nil, err
	}
	if errRes, ok := byteOffsetBeyondBodyResult(ctx, input.ByteOffset, detail.Body.TotalBytes); ok {
		return errRes, nil, nil
	}

	return h.templates.ToolResult("get_log.md.tmpl", buildLogTemplateData(ctx, detail))
}

func (h *WorkbenchHandler) handleGetResourceRevisions(ctx context.Context, _ *mcpsdk.CallToolRequest, input GetResourceRevisionsInput) (*mcpsdk.CallToolResult, any, error) {
	if input.InspectionID == "" {
		return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "inspectionId is required.")
	}
	timelineID, ok := parseIDArgument(input.TimelineID)
	if !ok {
		return invalidIDResult(ctx, "timelineId", input.TimelineID)
	}
	offset, err := mdtemplate.DecodePageToken(input.PageToken)
	if err != nil {
		return invalidPageTokenResult(ctx, err)
	}

	pageSize := mdtemplate.NormalizePageSize(input.PageSize, defaultDetailPageSize, maxDetailPageSize)
	wb, errRes, err := h.acquireWorkbench(ctx, input.InspectionID)
	if err != nil || errRes != nil {
		return errRes, nil, err
	}

	// Paginate in the workbench so manifest reads and change calculations are limited
	// to this page, plus the preceding revision needed for the first comparison.
	res, err := wb.GetResourceRevisions(timelineID, workbench.ResourceRevisionsQuery{
		StartTime: input.StartTime,
		EndTime:   input.EndTime,
		Offset:    offset,
		Limit:     pageSize,
	})
	if errors.Is(err, workbench.ErrTimelineNotFound) {
		return timelineNotFoundResult(ctx, input.InspectionID, input.TimelineID)
	}
	if err != nil {
		return nil, nil, err
	}

	data := buildResourceRevisionsTemplateData(res, offset)
	metadata.SetHasMore(ctx, data.NextPageToken != "")
	return h.templates.ToolResult("get_resource_revisions.md.tmpl", data)
}

func (h *WorkbenchHandler) handleGetResourceManifest(ctx context.Context, _ *mcpsdk.CallToolRequest, input GetResourceManifestInput) (*mcpsdk.CallToolResult, any, error) {
	if input.InspectionID == "" {
		return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "inspectionId is required.")
	}
	timelineID, ok := parseIDArgument(input.TimelineID)
	if !ok {
		return invalidIDResult(ctx, "timelineId", input.TimelineID)
	}
	if (input.RevisionIndex == nil) == (input.Time == nil) {
		return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "Specify exactly one of revisionIndex or time.")
	}
	if input.ByteOffset < 0 {
		return negativeByteOffsetResult(ctx, input.ByteOffset)
	}

	wb, errRes, err := h.acquireWorkbench(ctx, input.InspectionID)
	if err != nil || errRes != nil {
		return errRes, nil, err
	}

	var selector workbench.RevisionSelector
	if input.RevisionIndex != nil {
		selector = workbench.RevisionAtIndex(*input.RevisionIndex)
	} else {
		selector = workbench.RevisionAtTime(*input.Time)
	}
	manifest, err := wb.GetResourceManifest(timelineID, selector, input.ByteOffset, input.IncludeManagedFields)
	if errRes, ok := revisionLookupErrorResult(ctx, err, input.InspectionID, input.TimelineID); ok {
		return errRes, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if errRes, ok := byteOffsetBeyondBodyResult(ctx, input.ByteOffset, manifest.Body.TotalBytes); ok {
		return errRes, nil, nil
	}

	return h.templates.ToolResult("get_resource_manifest.md.tmpl", buildResourceManifestTemplateData(ctx, manifest))
}

func (h *WorkbenchHandler) handleGetResourceDiff(ctx context.Context, _ *mcpsdk.CallToolRequest, input GetResourceDiffInput) (*mcpsdk.CallToolResult, any, error) {
	if input.InspectionID == "" {
		return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", "inspectionId is required.")
	}
	timelineID, ok := parseIDArgument(input.TimelineID)
	if !ok {
		return invalidIDResult(ctx, "timelineId", input.TimelineID)
	}
	if input.ByteOffset < 0 {
		return negativeByteOffsetResult(ctx, input.ByteOffset)
	}

	wb, errRes, err := h.acquireWorkbench(ctx, input.InspectionID)
	if err != nil || errRes != nil {
		return errRes, nil, err
	}

	diff, err := wb.GetResourceDiff(timelineID, input.RevisionIndex, input.ByteOffset, input.IncludeManagedFields)
	if errRes, ok := revisionLookupErrorResult(ctx, err, input.InspectionID, input.TimelineID); ok {
		return errRes, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if errRes, ok := byteOffsetBeyondBodyResult(ctx, input.ByteOffset, diff.Diff.TotalBytes); ok {
		return errRes, nil, nil
	}

	return h.templates.ToolResult("get_resource_diff.md.tmpl", buildResourceDiffTemplateData(ctx, diff))
}

// revisionLookupErrorResult converts a timeline or revision lookup error into an MCP error result.
// It returns false when err is not a lookup error.
func revisionLookupErrorResult(ctx context.Context, err error, inspectionID, timelineID string) (*mcpsdk.CallToolResult, bool) {
	switch {
	case errors.Is(err, workbench.ErrTimelineNotFound):
		res, _, _ := timelineNotFoundResult(ctx, inspectionID, timelineID)
		return res, true
	case errors.Is(err, workbench.ErrRevisionNotFound):
		res, _, _ := mdtemplate.ErrorResult(ctx, "REVISION_NOT_FOUND",
			fmt.Sprintf("Timeline %s has no matching revision: %s.", md.Code(timelineID), err.Error()),
			"Use a revision index from `get_resource_revisions`.",
		)
		return res, true
	default:
		return nil, false
	}
}

func timelineNotFoundResult(ctx context.Context, inspectionID, timelineID string) (*mcpsdk.CallToolResult, any, error) {
	return mdtemplate.ErrorResult(ctx, "TIMELINE_NOT_FOUND",
		fmt.Sprintf("No timeline with ID %s exists in inspection %s.", md.Code(timelineID), md.Code(inspectionID)),
		"Use a timeline ID from `search_timelines` or `search_logs`.",
	)
}

func invalidIDResult(ctx context.Context, field, value string) (*mcpsdk.CallToolResult, any, error) {
	return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("%s must be a positive integer ID, got %s.", field, md.Code(value)))
}

func invalidPageTokenResult(ctx context.Context, err error) (*mcpsdk.CallToolResult, any, error) {
	return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("pageToken is invalid: %s.", err.Error()), "Pass the pageToken value from the previous response as is.")
}

func negativeByteOffsetResult(ctx context.Context, byteOffset int) (*mcpsdk.CallToolResult, any, error) {
	return mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT", fmt.Sprintf("byteOffset must not be negative, got %s.", md.Code(strconv.Itoa(byteOffset))), "Pass the byteOffset value from the last line of the previous response as is.")
}

// byteOffsetBeyondBodyResult returns an INVALID_ARGUMENT result when byteOffset points past the end of content of totalBytes bytes,
// such as a log body, a manifest, or a diff.
// A byteOffset equal to totalBytes is accepted because it reads the empty remainder of the content.
// It returns false when byteOffset is within the content.
func byteOffsetBeyondBodyResult(ctx context.Context, byteOffset, totalBytes int) (*mcpsdk.CallToolResult, bool) {
	if byteOffset <= totalBytes {
		return nil, false
	}
	res, _, _ := mdtemplate.ErrorResult(ctx, "INVALID_ARGUMENT",
		fmt.Sprintf("byteOffset %s exceeds the content size of %d bytes.", md.Code(strconv.Itoa(byteOffset)), totalBytes),
		"Pass the byteOffset value from the last line of the previous response as is.",
	)
	return res, true
}

// parseIDArgument parses a timeline or log ID passed as a decimal string. IDs start from 1.
func parseIDArgument(value string) (uint32, bool) {
	id, err := strconv.ParseUint(value, 10, 32)
	if err != nil || id == 0 {
		return 0, false
	}
	return uint32(id), true
}
