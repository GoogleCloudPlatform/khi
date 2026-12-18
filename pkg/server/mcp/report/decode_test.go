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
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
)

type sampleDecodeArgs struct {
	LogID string   `yaml:"logId"`
	Count *int     `yaml:"count"`
	Flag  bool     `yaml:"flag"`
	Tags  []string `yaml:"tags"`
}

// TestParseDirectiveType verifies envelope type extraction and rejection of missing types, unknown top-level keys, and invalid YAML.
func TestParseDirectiveType(t *testing.T) {
	testCases := []struct {
		name     string
		rawYAML  string
		wantType string
		wantErr  bool
	}{
		// Extracts type when both type and args are present.
		{
			name: "valid envelope with args",
			rawYAML: `type: log
args:
  logId: "1"
`,
			wantType: "log",
		},
		// Extracts type when args is omitted.
		{
			name:     "valid envelope without args",
			rawYAML:  "type: log\n",
			wantType: "log",
		},
		// Rejects an envelope missing the required type field.
		{
			name:    "missing type",
			rawYAML: "args: {}\n",
			wantErr: true,
		},
		// Rejects an unknown top-level envelope key via KnownFields.
		{
			name: "unknown top-level key",
			rawYAML: `type: log
extra: true
`,
			wantErr: true,
		},
		// Rejects malformed YAML input.
		{
			name:    "non-mapping root",
			rawYAML: "- log\n",
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, diag := parseDirectiveType(tc.rawYAML, 12)

			if tc.wantErr {
				if diag == nil || diag.Code != CodeInvalidArgument || diag.Line != 12 {
					t.Fatalf("parseDirectiveType() diag = %+v, want %s at line 12", diag, CodeInvalidArgument)
				}
				return
			}
			if diag != nil {
				t.Fatalf("parseDirectiveType() unexpected diag: %+v", *diag)
			}
			if got != tc.wantType {
				t.Errorf("parseDirectiveType() = %q, want %q", got, tc.wantType)
			}
		})
	}
}

// TestDecodeArgs verifies standard yaml.v3 decoding with KnownFields and duplicate-key rejection.
func TestDecodeArgs(t *testing.T) {
	countSeven := 7
	testCases := []struct {
		name    string
		rawYAML string
		want    sampleDecodeArgs
		wantErr bool
	}{
		// Decodes matching scalar, pointer, and slice fields including unquoted numeric logId coerced to string by yaml.v3.
		{
			name: "valid args with unquoted logId",
			rawYAML: `type: log
args:
  logId: 1089
  count: 7
  flag: true
  tags:
    - a
    - b
`,
			want: sampleDecodeArgs{
				LogID: "1089",
				Count: &countSeven,
				Flag:  true,
				Tags: []string{
					"a",
					"b",
				},
			},
		},
		// Returns a zero struct when args is omitted.
		{
			name:    "omitted args",
			rawYAML: "type: log\n",
			want:    sampleDecodeArgs{},
		},
		// Rejects an unknown field inside args.
		{
			name: "unknown arg field",
			rawYAML: `type: log
args:
  extra: true
`,
			wantErr: true,
		},
		// Rejects duplicate keys inside args.
		{
			name: "duplicate arg key",
			rawYAML: `type: log
args:
  logId: "1"
  logId: "2"
`,
			wantErr: true,
		},
		// Rejects incompatible YAML types such as a string for an int field or scalar for a slice.
		{
			name: "incompatible int type",
			rawYAML: `type: log
args:
  count: "five"
`,
			wantErr: true,
		},
		// Rejects a scalar assigned to a slice field.
		{
			name: "scalar for slice",
			rawYAML: `type: log
args:
  tags: a
`,
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeArgs[sampleDecodeArgs](tc.rawYAML)

			if tc.wantErr {
				var diagErr *DiagnosticError
				if !errors.As(err, &diagErr) || diagErr.Diagnostic.Code != CodeInvalidArgument {
					t.Fatalf("DecodeArgs() err = %v, want *DiagnosticError(%s)", err, CodeInvalidArgument)
				}
				return
			}
			if err != nil {
				t.Fatalf("DecodeArgs() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("DecodeArgs() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
