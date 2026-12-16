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
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

var _ Decider = (*CommandClient)(nil)

// CommandConfig configures CommandClient subprocess execution for the Gemini Decisions protocol.
type CommandConfig struct {
	// Command is the shell command executed via sh -c for each Decisions batch request.
	Command string
	// Timeout bounds a single command invocation (defaults to 5m when zero).
	Timeout time.Duration
}

// CommandClient implements Decider by piping DecisionRequest JSON to a shell command's stdin and decoding DecisionResponse JSON from stdout.
type CommandClient struct {
	command string
	timeout time.Duration
}

// NewCommandClient validates cfg and constructs a CommandClient for local Decisions evaluation.
func NewCommandClient(cfg CommandConfig) (*CommandClient, error) {
	command := strings.TrimSpace(cfg.Command)
	if command == "" {
		return nil, fmt.Errorf("decision command is required")
	}
	return &CommandClient{
		command: command,
		timeout: cmp.Or(cfg.Timeout, defaultCommandTimeout),
	}, nil
}

// Decide sends req as JSON to the configured command's stdin and decodes DecisionResponse from stdout.
func (c *CommandClient) Decide(ctx context.Context, req DecisionRequest) (DecisionResponse, error) {
	req.Model = cmp.Or(req.Model, DefaultDecisionsModel)
	payload, err := json.Marshal(req)
	if err != nil {
		return DecisionResponse{}, fmt.Errorf("failed marshaling decision request: %w", err)
	}
	cmdCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	rawStdout, err := runShellCommand(cmdCtx, c.command, payload)
	if err != nil {
		return DecisionResponse{}, err
	}
	return decodeDecisionResponse(rawStdout, "decision command")
}

func runShellCommand(ctx context.Context, command string, stdinPayload []byte) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Stdin = bytes.NewReader(stdinPayload)
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	if err := cmd.Run(); err != nil {
		return nil, formatCommandError(ctx.Err(), err, stderrBuf.String())
	}
	return stdoutBuf.Bytes(), nil
}

func formatCommandError(ctxErr error, runErr error, stderr string) error {
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return fmt.Errorf("decision command timed out: %w", ctxErr)
	}
	if errMsg := strings.TrimSpace(stderr); errMsg != "" {
		return fmt.Errorf("decision command failed (%w): %s", runErr, errMsg)
	}
	return fmt.Errorf("decision command failed: %w", runErr)
}
