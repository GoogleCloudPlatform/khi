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

package decisioncheck

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

type commandClientConfigSnapshot struct {
	Command string
	Timeout time.Duration
}

type commandDecideCase struct {
	name        string
	command     string
	timeout     time.Duration
	respJSON    string
	req         DecisionRequest
	wantErrSub  string
	wantOutcome commandDecideOutcome
}

type commandDecideOutcome struct {
	CapturedReq DecisionRequest
	Response    DecisionResponse
}

// TestNewCommandClientRejectsBlankCommand verifies that constructing a CommandClient with a blank command fails.
func TestNewCommandClientRejectsBlankCommand(t *testing.T) {
	_, err := NewCommandClient(CommandConfig{Command: "   "})

	if err == nil {
		t.Errorf("NewCommandClient(blank) error = nil, want non-nil")
	}
}

// TestNewCommandClientConfig verifies that NewCommandClient trims the command and defaults a zero timeout to defaultCommandTimeout.
func TestNewCommandClientConfig(t *testing.T) {
	client, err := NewCommandClient(CommandConfig{Command: "  cat  "})

	if err != nil {
		t.Fatalf("NewCommandClient() unexpected error: %v", err)
	}
	got := commandClientConfigSnapshot{
		Command: client.command,
		Timeout: client.timeout,
	}
	want := commandClientConfigSnapshot{
		Command: "cat",
		Timeout: defaultCommandTimeout,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("CommandClient config mismatch (-want +got):\n%s", diff)
	}
}

func TestCommandClientDecide(t *testing.T) {
	pTrue := 0.89
	stubResp := DecisionResponse{
		Answers: map[string]WireAnswer{
			"q1": {Noul: &pTrue, Confidence: 0.91},
		},
	}
	stubRespBytes, err := json.Marshal(stubResp)
	if err != nil {
		t.Fatalf("json.Marshal(stubResp) error: %v", err)
	}

	testCases := []commandDecideCase{
		// Defaults an empty request model to DefaultDecisionsModel, pipes request JSON to stdin, and decodes stdout JSON.
		{
			name:     "default model injection and JSON roundtrip",
			command:  `cat > "$CAPTURE_PATH"; printf '%s' "$RESP_JSON"`,
			respJSON: string(stubRespBytes),
			req: DecisionRequest{
				Input:     "ctx",
				Questions: map[string]WireQuestion{"q1": {Type: QuestionTypeNoul, Instructions: "ok?"}},
			},
			wantOutcome: commandDecideOutcome{
				CapturedReq: DecisionRequest{
					Model:     DefaultDecisionsModel,
					Input:     "ctx",
					Questions: map[string]WireQuestion{"q1": {Type: QuestionTypeNoul, Instructions: "ok?"}},
				},
				Response: stubResp,
			},
		},
		// Includes trimmed stderr details when the command exits non-zero with diagnostic stderr output.
		{
			name:       "non-zero exit with stderr output",
			command:    `echo "  upstream failure  " >&2; exit 1`,
			req:        DecisionRequest{Input: "ctx"},
			wantErrSub: "): upstream failure",
		},
		// Formats the command error without a trailing stderr suffix when stderr contains only whitespace.
		{
			name:       "non-zero exit with blank stderr",
			command:    `printf '  \n' >&2; exit 1`,
			req:        DecisionRequest{Input: "ctx"},
			wantErrSub: "decision command failed: exit status 1",
		},
		// Cancels and fails a slow command with a timeout message when the configured deadline expires.
		{
			name:       "command timeout enforces deadline",
			command:    `exec sleep 2`,
			timeout:    30 * time.Millisecond,
			req:        DecisionRequest{Input: "ctx"},
			wantErrSub: "decision command timed out",
		},
		// Returns a decode error when the command emits malformed JSON on stdout.
		{
			name:       "invalid JSON stdout fails decoding",
			command:    `printf '%s' "{bad"`,
			req:        DecisionRequest{Input: "ctx"},
			wantErrSub: "failed decoding decision command response",
		},
		// Returns a descriptive error when the command returns prompt_feedback with a block_reason.
		{
			name:       "prompt_feedback block fails request",
			command:    `printf '%s' "$RESP_JSON"`,
			respJSON:   `{"answers":{},"prompt_feedback":{"block_reason":"safety","block_reason_message":"blocked"}}`,
			req:        DecisionRequest{Input: "ctx"},
			wantErrSub: "decisions API blocked request (reason=safety): blocked",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			capturePath := filepath.Join(t.TempDir(), "captured_req.json")
			t.Setenv("CAPTURE_PATH", capturePath)
			t.Setenv("RESP_JSON", tc.respJSON)
			client, clientErr := NewCommandClient(CommandConfig{
				Command: tc.command,
				Timeout: tc.timeout,
			})
			if clientErr != nil {
				t.Fatalf("NewCommandClient() unexpected error: %v", clientErr)
			}

			gotResp, callErr := client.Decide(context.Background(), tc.req)

			assertCommandDecideOutcome(t, tc, capturePath, gotResp, callErr)
		})
	}
}

func assertCommandDecideOutcome(
	t *testing.T,
	tc commandDecideCase,
	capturePath string,
	gotResp DecisionResponse,
	callErr error,
) {
	t.Helper()
	if tc.wantErrSub != "" {
		if callErr == nil || !strings.Contains(callErr.Error(), tc.wantErrSub) {
			t.Errorf("Decide() error = %v, want substring %q", callErr, tc.wantErrSub)
		}
		return
	}
	if callErr != nil {
		t.Fatalf("Decide() unexpected error: %v", callErr)
	}
	capturedBytes, readErr := os.ReadFile(capturePath)
	if readErr != nil {
		t.Fatalf("ReadFile(captured_req.json) error: %v", readErr)
	}
	var capturedReq DecisionRequest
	if unmarshalErr := json.Unmarshal(capturedBytes, &capturedReq); unmarshalErr != nil {
		t.Fatalf("json.Unmarshal(captured_req.json) error: %v", unmarshalErr)
	}
	gotOutcome := commandDecideOutcome{
		CapturedReq: capturedReq,
		Response:    gotResp,
	}
	if diff := cmp.Diff(tc.wantOutcome, gotOutcome); diff != "" {
		t.Errorf("Decide() outcome mismatch (-want +got):\n%s", diff)
	}
}
