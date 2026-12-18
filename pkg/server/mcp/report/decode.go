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
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

type directiveEnvelope[T any] struct {
	Type string `yaml:"type"`
	Args T      `yaml:"args"`
}

// DecodeArgs decodes a directive YAML body into T under the "args" key, rejecting unknown fields and duplicate keys.
// Decode failures are returned as *DiagnosticError carrying CodeInvalidArgument.
func DecodeArgs[T any](rawYAML string) (T, error) {
	args, diag := decodeArgsWithLine[T](EmbedRequest{
		RawYAML: rawYAML,
	})
	if diag != nil {
		return args, &DiagnosticError{
			Diagnostic: *diag,
		}
	}
	return args, nil
}

func newDiag(line int, code string, target string, message string) *DirectiveDiagnostic {
	return &DirectiveDiagnostic{
		Line:     line,
		Code:     code,
		Target:   target,
		Message:  message,
		Severity: SeverityError,
	}
}

func newDiagError(line int, code string, target string, message string) *DiagnosticError {
	return &DiagnosticError{
		Diagnostic: *newDiag(line, code, target, message),
	}
}

func parseDirectiveType(rawYAML string, line int) (string, *DirectiveDiagnostic) {
	var env directiveEnvelope[yaml.Node]
	dec := yaml.NewDecoder(strings.NewReader(rawYAML))
	dec.KnownFields(true)
	if err := dec.Decode(&env); err != nil {
		return "", newDiag(line, CodeInvalidArgument, "", fmt.Sprintf("invalid YAML directive: %v", err))
	}
	if env.Type == "" {
		return "", newDiag(line, CodeInvalidArgument, "type", `missing required field "type"`)
	}
	return env.Type, nil
}

func decodeArgsWithLine[T any](req EmbedRequest) (T, *DirectiveDiagnostic) {
	var env directiveEnvelope[T]
	dec := yaml.NewDecoder(strings.NewReader(req.RawYAML))
	dec.KnownFields(true)
	if err := dec.Decode(&env); err != nil {
		return env.Args, newDiag(req.Line, CodeInvalidArgument, "args", err.Error())
	}
	return env.Args, nil
}
