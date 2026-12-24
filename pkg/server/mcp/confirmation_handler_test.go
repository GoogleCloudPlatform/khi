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
	"testing"

	"github.com/google/go-cmp/cmp"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
)

// TestConfirmationHandler_Golden verifies confirmation tool and error Markdown templates against golden files.
func TestConfirmationHandler_Golden(t *testing.T) {
	testCases := []struct {
		name       string
		template   string
		goldenFile string
		data       any
	}{
		// Renders newly approved confirmation output with the request title.
		{
			name:       "ApproveConfirmation",
			template:   "approve_confirmation.md.tmpl",
			goldenFile: "testdata/approve_confirmation.golden.md",
			data: approveConfirmationData{
				Key:   "step/fetch-logs",
				Title: "Fetch Logs",
			},
		},
		// Renders idempotent already-approved confirmation output.
		{
			name:       "ApproveConfirmationAlreadyApproved",
			template:   "approve_confirmation.md.tmpl",
			goldenFile: "testdata/approve_confirmation_already.golden.md",
			data: approveConfirmationData{
				Key:             "step/fetch-logs",
				AlreadyApproved: true,
			},
		},
		// Renders APPROVAL_REQUIRED error output with sorted pending confirmations.
		{
			name:       "ApprovalRequiredError",
			template:   "approval_required_error.md.tmpl",
			goldenFile: "testdata/approval_required_error.golden.md",
			data: approvalRequiredErrorData{
				Approvals: []popup.ConfirmRequest{
					{
						Key:                    "step/a",
						Title:                  "Confirm Step A",
						Description:            "First step requiring confirmation.",
						NonInteractiveGuidance: "Call approve_confirmation with step/a after user approval.",
					},
					{
						Key:   "step/b",
						Title: "Confirm Step B",
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			verifyTemplateGolden(t, tc.template, tc.data, tc.goldenFile)
		})
	}
}

// TestConfirmationHandler_ApproveConfirmation verifies parameter validation, approval transition, idempotency, and unknown-key hints.
func TestConfirmationHandler_ApproveConfirmation(t *testing.T) {
	testCases := []struct {
		name          string
		seedPending   []popup.ConfirmRequest
		seedApproved  []string
		key           string
		wantText      string
		wantIsError   bool
		wantErrorCode string
		wantVersion   uint64
		wantApproved  bool
		checkKey      string
	}{
		// Rejects an empty or whitespace-only key with INVALID_PARAMETERS.
		{
			name:          "whitespace key returns INVALID_PARAMETERS",
			key:           "   ",
			wantText:      "Error: INVALID_PARAMETERS\n\n- Parameter `key` must not be empty.\n- Call `dry_run_inspection` to inspect pending confirmation keys.",
			wantIsError:   true,
			wantErrorCode: "INVALID_PARAMETERS",
			wantVersion:   0,
		},
		// Approves a pending key (trimming surrounding whitespace) and increments the store version.
		{
			name:         "pending key gets approved",
			seedPending:  []popup.ConfirmRequest{{Key: "step/fetch-logs", Title: "Fetch Logs"}},
			key:          " step/fetch-logs ",
			wantText:     readGolden(t, "testdata/approve_confirmation.golden.md"),
			wantVersion:  1,
			wantApproved: true,
			checkKey:     "step/fetch-logs",
		},
		// Succeeds idempotently without bumping store version when the key is already approved.
		{
			name:         "already approved key stays idempotent",
			seedApproved: []string{"step/fetch-logs"},
			key:          "step/fetch-logs",
			wantText:     readGolden(t, "testdata/approve_confirmation_already.golden.md"),
			wantVersion:  1,
			wantApproved: true,
			checkKey:     "step/fetch-logs",
		},
		// Returns CONFIRMATION_NOT_FOUND listing currently pending keys when an unknown key is requested.
		{
			name: "unknown key lists currently pending keys",
			seedPending: []popup.ConfirmRequest{
				{Key: "step/b", Title: "B"},
				{Key: "step/a", Title: "A"},
			},
			key:           "step/missing",
			wantText:      "Error: CONFIRMATION_NOT_FOUND\n\n- No pending confirmation matches key `step/missing`.\n- Currently pending keys: `step/a`, `step/b`.\n- Call `dry_run_inspection` to discover pending confirmations.",
			wantIsError:   true,
			wantErrorCode: "CONFIRMATION_NOT_FOUND",
			wantVersion:   0,
		},
		// Returns CONFIRMATION_NOT_FOUND without pending list when no confirmations are pending.
		{
			name:          "unknown key with empty pending list",
			key:           "step/missing",
			wantText:      "Error: CONFIRMATION_NOT_FOUND\n\n- No pending confirmation matches key `step/missing`.\n- Call `dry_run_inspection` to discover pending confirmations.",
			wantIsError:   true,
			wantErrorCode: "CONFIRMATION_NOT_FOUND",
			wantVersion:   0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := popup.NewApprovalStore()
			for _, req := range tc.seedPending {
				store.RecordPending(req)
			}
			for _, approvedKey := range tc.seedApproved {
				store.Approve(approvedKey)
			}
			obs := &metadataObserver{}
			session := newObservedInMemorySession(t, []mcpsdk.Middleware{obs.middleware()}, NewConfirmationHandler(store))

			gotText, gotIsError := callTool(t, t.Context(), session, "approve_confirmation", map[string]any{
				"key": tc.key,
			})

			checkToolResult(t, "approve_confirmation", gotText, gotIsError, tc.wantText, tc.wantIsError)
			if diff := cmp.Diff(metadata.Snapshot{ErrorCode: tc.wantErrorCode}, obs.single(t)); diff != "" {
				t.Errorf("metadata mismatch (-want +got):\n%s", diff)
			}
			if gotVer := store.Version(); gotVer != tc.wantVersion {
				t.Errorf("store.Version() = %d, want %d", gotVer, tc.wantVersion)
			}
			if tc.checkKey != "" && store.IsApproved(tc.checkKey) != tc.wantApproved {
				t.Errorf("store.IsApproved(%q) = %v, want %v", tc.checkKey, store.IsApproved(tc.checkKey), tc.wantApproved)
			}
		})
	}
}
