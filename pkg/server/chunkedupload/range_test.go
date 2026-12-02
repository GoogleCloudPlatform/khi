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

package chunkedupload

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestValidateReceivedRanges verifies range completeness validation, non-mutation of inputs, and invalid size or range rejection.
func TestValidateReceivedRanges(t *testing.T) {
	testCases := []struct {
		name              string
		ranges            []ByteRange
		expectedTotalSize int64
		wantErr           bool
		wantErrSubstr     string
	}{
		// Accepts sequential ranges covering [0, expectedTotalSize).
		{
			name: "valid sequential chunks",
			ranges: []ByteRange{
				{Start: 0, End: 5},
				{Start: 5, End: 10},
			},
			expectedTotalSize: 10,
			wantErr:           false,
		},
		// Accepts out-of-order ranges covering [0, expectedTotalSize) without mutating input.
		{
			name: "valid out-of-order chunks",
			ranges: []ByteRange{
				{Start: 5, End: 10},
				{Start: 0, End: 5},
			},
			expectedTotalSize: 10,
			wantErr:           false,
		},
		// Rejects an empty range slice with an incomplete upload error.
		{
			name:              "empty ranges",
			ranges:            []ByteRange{},
			expectedTotalSize: 10,
			wantErr:           true,
			wantErrSubstr:     "no data received",
		},
		// Rejects ranges when the first chunk starts after byte 0.
		{
			name: "first chunk not starting at 0",
			ranges: []ByteRange{
				{Start: 2, End: 10},
			},
			expectedTotalSize: 10,
			wantErr:           true,
			wantErrSubstr:     "starts at offset 2, expected 0",
		},
		// Rejects ranges containing a missing byte gap between chunks.
		{
			name: "gap between chunks",
			ranges: []ByteRange{
				{Start: 0, End: 4},
				{Start: 6, End: 10},
			},
			expectedTotalSize: 10,
			wantErr:           true,
			wantErrSubstr:     "ends at 4 but next chunk starts at 6",
		},
		// Rejects overlapping byte ranges.
		{
			name: "overlapping chunks",
			ranges: []ByteRange{
				{Start: 0, End: 6},
				{Start: 5, End: 10},
			},
			expectedTotalSize: 10,
			wantErr:           true,
			wantErrSubstr:     "ends at 6 but next chunk starts at 5",
		},
		// Rejects ranges whose final end offset falls short of expectedTotalSize.
		{
			name: "last chunk does not reach total size",
			ranges: []ByteRange{
				{Start: 0, End: 5},
				{Start: 5, End: 8},
			},
			expectedTotalSize: 10,
			wantErr:           true,
			wantErrSubstr:     "received up to byte 8, expected 10",
		},
		// Rejects a zero expectedTotalSize.
		{
			name: "zero expected total size",
			ranges: []ByteRange{
				{Start: 0, End: 5},
			},
			expectedTotalSize: 0,
			wantErr:           true,
			wantErrSubstr:     "must be positive",
		},
		// Rejects a negative expectedTotalSize.
		{
			name: "negative expected total size",
			ranges: []ByteRange{
				{Start: 0, End: 5},
			},
			expectedTotalSize: -5,
			wantErr:           true,
			wantErrSubstr:     "must be positive",
		},
		// Rejects a zero-length range at the start even when a later range covers the full size.
		{
			name: "zero-length range at start",
			ranges: []ByteRange{
				{Start: 0, End: 0},
				{Start: 0, End: 10},
			},
			expectedTotalSize: 10,
			wantErr:           true,
			wantErrSubstr:     "invalid byte range",
		},
		// Rejects a trailing zero-length range at expectedTotalSize.
		{
			name: "zero-length range at end",
			ranges: []ByteRange{
				{Start: 0, End: 10},
				{Start: 10, End: 10},
			},
			expectedTotalSize: 10,
			wantErr:           true,
			wantErrSubstr:     "invalid byte range",
		},
		// Rejects an inverted byte range where End is less than Start.
		{
			name: "inverted range",
			ranges: []ByteRange{
				{Start: 0, End: 5},
				{Start: 5, End: 3},
			},
			expectedTotalSize: 10,
			wantErr:           true,
			wantErrSubstr:     "invalid byte range",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			orig := slices.Clone(tc.ranges)

			err := ValidateReceivedRanges(tc.ranges, tc.expectedTotalSize)

			if (err != nil) != tc.wantErr {
				t.Errorf("ValidateReceivedRanges() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantErr && err != nil && !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("ValidateReceivedRanges() error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
			}
			if diff := cmp.Diff(orig, tc.ranges); diff != "" {
				t.Errorf("ValidateReceivedRanges() mutated input ranges (-want +got):\n%s", diff)
			}
		})
	}
}
