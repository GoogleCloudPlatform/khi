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

package cloudlb_impl

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/gcpqueryutil"
)

// TestParseL7StatusFilter verifies parsing, alias expansion, and validation of HTTP status filter tokens.
func TestParseL7StatusFilter(t *testing.T) {
	testCases := []struct {
		desc    string
		tokens  []string
		want    *gcpqueryutil.SetFilterParseResult
		wantErr bool
	}{
		// Default filter excludes 2xx responses while keeping all other statuses.
		{
			desc:   "default exclude 2xx",
			tokens: []string{"@any", "-2xx"},
			want:   &gcpqueryutil.SetFilterParseResult{Additives: []string{}, Subtractives: []string{"2xx"}, SubtractMode: true},
		},
		// Alias @error expands to 4xx and 5xx in additive mode.
		{
			desc:   "error alias expansion",
			tokens: []string{"@error"},
			want:   &gcpqueryutil.SetFilterParseResult{Additives: []string{"4xx", "5xx"}, Subtractives: []string{}},
		},
		// Exact numeric status codes (including 100 and 599 boundaries) and 1xx-5xx classes are normalized to lowercase.
		{
			desc:   "boundary codes and uppercase class",
			tokens: []string{"100", "599", "1xx", "4XX"},
			want:   &gcpqueryutil.SetFilterParseResult{Additives: []string{"100", "1xx", "4xx", "599"}, Subtractives: []string{}},
		},
		// Leading-zero four-digit numeric token produces a validation error even though it parses to 200.
		{
			desc:    "leading-zero four-digit status",
			tokens:  []string{"0200"},
			wantErr: true,
		},
		// Status code below 100 produces a validation error.
		{
			desc:    "status below minimum",
			tokens:  []string{"99"},
			wantErr: true,
		},
		// Out-of-range additive HTTP status above 599 produces a validation error.
		{
			desc:    "status above maximum",
			tokens:  []string{"600"},
			wantErr: true,
		},
		// Zero class prefix 0xx produces a validation error.
		{
			desc:    "invalid zero class",
			tokens:  []string{"0xx"},
			wantErr: true,
		},
		// Unknown class prefix in subtractive mode produces a validation error.
		{
			desc:    "invalid subtractive class",
			tokens:  []string{"@any", "-6xx"},
			wantErr: true,
		},
		// Malformed 3-character and non-numeric tokens produce validation errors.
		{
			desc:    "partial wildcard token",
			tokens:  []string{"12x"},
			wantErr: true,
		},
		// Overlong token ending in xx produces a validation error.
		{
			desc:    "overlong class token",
			tokens:  []string{"2xxx"},
			wantErr: true,
		},
		// Unknown alias produces a validation error from ParseSetFilter.
		{
			desc:    "unknown alias",
			tokens:  []string{"@unknown"},
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			got, err := parseL7StatusFilter(tc.tokens)
			if err != nil {
				t.Fatalf("parseL7StatusFilter() returned error: %v", err)
			}
			if tc.wantErr {
				if got.ValidationError == "" {
					t.Errorf("parseL7StatusFilter(%v) ValidationError is empty, want non-empty", tc.tokens)
				}
				return
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("parseL7StatusFilter(%v) diff (-want +got):\n%s", tc.tokens, diff)
			}
		})
	}
}
