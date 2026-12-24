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
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/md"
	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
)

var _ DomainHandler = (*ConfirmationHandler)(nil)

// ConfirmationHandler exposes MCP tools for approving pending non-interactive confirmation requests.
type ConfirmationHandler struct {
	approvalStore *popup.ApprovalStore
	templates     *mdtemplate.Set
}

// ApproveConfirmationInput defines the input parameters for the approve_confirmation tool.
type ApproveConfirmationInput struct {
	// Key identifies the pending confirmation request to approve.
	Key string `json:"key" jsonschema:"The confirmation key returned by dry_run_inspection or an APPROVAL_REQUIRED error."`
}

type approveConfirmationData struct {
	Key             string
	Title           string
	AlreadyApproved bool
}

// NewConfirmationHandler creates a ConfirmationHandler backed by approvalStore.
func NewConfirmationHandler(approvalStore *popup.ApprovalStore) *ConfirmationHandler {
	return &ConfirmationHandler{
		approvalStore: approvalStore,
		templates:     mdtemplate.MustParse(templateFS, "templates/*.md.tmpl"),
	}
}

// Register registers the approve_confirmation tool on srv.
func (h *ConfirmationHandler) Register(srv *mcpsdk.Server) {
	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "approve_confirmation",
		Description: "Approve a pending confirmation request reported by dry_run_inspection or an APPROVAL_REQUIRED error. Only call this after confirming the user wants to proceed, then re-run dry_run_inspection.",
	}, h.handleApproveConfirmation)
}

func (h *ConfirmationHandler) handleApproveConfirmation(ctx context.Context, _ *mcpsdk.CallToolRequest, in ApproveConfirmationInput) (*mcpsdk.CallToolResult, any, error) {
	key := strings.TrimSpace(in.Key)
	if key == "" {
		return mdtemplate.ErrorResult(
			ctx,
			"INVALID_PARAMETERS",
			"Parameter `key` must not be empty.",
			"Call `dry_run_inspection` to inspect pending confirmation keys.",
		)
	}

	if h.approvalStore.IsApproved(key) {
		return h.templates.ToolResult("approve_confirmation.md.tmpl", approveConfirmationData{
			Key:             key,
			AlreadyApproved: true,
		})
	}

	if req, ok := h.approvalStore.Pending(key); ok {
		h.approvalStore.Approve(key)
		return h.templates.ToolResult("approve_confirmation.md.tmpl", approveConfirmationData{
			Key:   key,
			Title: req.Title,
		})
	}

	bullets := []string{
		fmt.Sprintf("No pending confirmation matches key %s.", md.Code(key)),
	}
	if pending := h.approvalStore.ListPending(); len(pending) > 0 {
		keys := make([]string, len(pending))
		for i, req := range pending {
			keys[i] = md.Code(req.Key)
		}
		bullets = append(bullets, fmt.Sprintf("Currently pending keys: %s.", strings.Join(keys, ", ")))
	}
	bullets = append(bullets, "Call `dry_run_inspection` to discover pending confirmations.")
	return mdtemplate.ErrorResult(ctx, "CONFIRMATION_NOT_FOUND", bullets...)
}
