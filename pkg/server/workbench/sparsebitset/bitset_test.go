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

package sparsebitset

import (
	"math"
	"testing"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/testing/protocmp"

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
)

// TestEncode verifies SparseBitset block indexing, mask bit placement, and sorting.
func TestEncode(t *testing.T) {
	testCases := []struct {
		name       string
		ids        []uint32
		wantBitset *apiv1.SparseBitset
	}{
		{
			name: "empty slice",
			ids:  []uint32{},
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{},
				Masks:   []uint32{},
			},
		},
		{
			name: "single block boundary IDs",
			ids:  []uint32{0, 1, 31},
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{0},
				Masks:   []uint32{(1 << 0) | (1 << 1) | (1 << 31)},
			},
		},
		{
			name: "multiple blocks with sparse gaps",
			ids:  []uint32{1, 32, 64},
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{0, 1, 2},
				Masks:   []uint32{1 << 1, 1 << 0, 1 << 0},
			},
		},
		// Encodes a nil slice as an empty SparseBitset.
		{
			name: "nil slice",
			ids:  nil,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{},
				Masks:   []uint32{},
			},
		},
		// Deduplicates IDs and sorts block indices including the maximum uint32 value.
		{
			name: "unsorted and duplicate IDs with max uint32",
			ids:  []uint32{math.MaxUint32, 32, 5, 32},
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{0, 1, math.MaxUint32 / 32},
				Masks:   []uint32{1 << 5, 1 << 0, 1 << 31},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Encode(tc.ids)

			if diff := cmp.Diff(tc.wantBitset, got, protocmp.Transform()); diff != "" {
				t.Errorf("Encode() bitset mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestEncodeFilterResult verifies mode selection, range clamping, and bitset encoding for filter results.
func TestEncodeFilterResult(t *testing.T) {
	testCases := []struct {
		name       string
		totalCount int
		matchedIDs *roaring.Bitmap
		wantMode   apiv1.FilterResultMode
		wantBitset *apiv1.SparseBitset
	}{
		{
			name:       "empty dataset and empty matched",
			totalCount: 0,
			matchedIDs: roaring.NewBitmap(),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{},
				Masks:   []uint32{},
			},
		},
		{
			name:       "0% matched selects INCLUDE mode with empty bitset",
			totalCount: 5,
			matchedIDs: roaring.NewBitmap(),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{},
				Masks:   []uint32{},
			},
		},
		{
			name:       "100% matched selects EXCLUDE mode with empty bitset",
			totalCount: 4,
			matchedIDs: roaring.BitmapOf(1, 2, 3, 4),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_EXCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{},
				Masks:   []uint32{},
			},
		},
		// Selects INCLUDE mode with matched IDs when fewer than half of IDs match.
		{
			name:       "below 50% matched selects INCLUDE mode with matched IDs",
			totalCount: 10,
			matchedIDs: roaring.BitmapOf(2, 4),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{0},
				Masks:   []uint32{(1 << 2) | (1 << 4)},
			},
		},
		// Selects EXCLUDE mode with unmatched IDs when more than half of IDs match.
		{
			name:       "above 50% matched selects EXCLUDE mode with inverted IDs",
			totalCount: 10,
			matchedIDs: roaring.BitmapOf(1, 2, 3, 4, 5, 6),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_EXCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{0},
				Masks:   []uint32{(1 << 7) | (1 << 8) | (1 << 9) | (1 << 10)},
			},
		},
		// Selects INCLUDE mode when matched count equals half of totalCount.
		{
			name:       "exactly 50% matched selects INCLUDE mode",
			totalCount: 4,
			matchedIDs: roaring.BitmapOf(1, 3),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{0},
				Masks:   []uint32{(1 << 1) | (1 << 3)},
			},
		},
		// Treats nil matchedIDs as empty and returns INCLUDE mode with an empty bitset.
		{
			name:       "nil matchedIDs returns INCLUDE mode with empty bitset",
			totalCount: 5,
			matchedIDs: nil,
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{},
				Masks:   []uint32{},
			},
		},
		// Ignores matched IDs and returns INCLUDE empty when totalCount is negative.
		{
			name:       "negative totalCount returns INCLUDE mode with empty bitset",
			totalCount: -2,
			matchedIDs: roaring.BitmapOf(1),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{},
				Masks:   []uint32{},
			},
		},
		// Ignores matched IDs and returns INCLUDE empty when totalCount is zero.
		{
			name:       "zero totalCount with non-empty matchedIDs returns INCLUDE mode with empty bitset",
			totalCount: 0,
			matchedIDs: roaring.BitmapOf(1),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{},
				Masks:   []uint32{},
			},
		},
		// Selects INCLUDE mode for an odd totalCount when matched count is at floor(totalCount/2), including the upper boundary ID.
		{
			name:       "odd totalCount below half selects INCLUDE mode",
			totalCount: 5,
			matchedIDs: roaring.BitmapOf(1, 5),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{0},
				Masks:   []uint32{(1 << 1) | (1 << 5)},
			},
		},
		// Selects EXCLUDE mode for an odd totalCount when matched count exceeds floor(totalCount/2).
		{
			name:       "odd totalCount above half selects EXCLUDE mode",
			totalCount: 5,
			matchedIDs: roaring.BitmapOf(1, 2, 5),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_EXCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{0},
				Masks:   []uint32{(1 << 3) | (1 << 4)},
			},
		},
		// Drops out-of-range IDs below 1 or above totalCount when encoding in INCLUDE mode.
		{
			name:       "out-of-range IDs ignored in INCLUDE mode",
			totalCount: 4,
			matchedIDs: roaring.BitmapOf(0, 2, 5, 6),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{0},
				Masks:   []uint32{1 << 2},
			},
		},
		// Drops out-of-range IDs when computing in-range cardinality and excluded IDs in EXCLUDE mode.
		{
			name:       "out-of-range IDs ignored in EXCLUDE mode",
			totalCount: 4,
			matchedIDs: roaring.BitmapOf(0, 1, 2, 3, 5),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_EXCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{0},
				Masks:   []uint32{1 << 4},
			},
		},
		// Caps totalCount at math.MaxUint32 without overflowing range cardinality or upper-bound checks.
		{
			name:       "totalCount above max uint32 clamps to uint32 domain",
			totalCount: math.MaxInt,
			matchedIDs: roaring.BitmapOf(1, math.MaxUint32),
			wantMode:   apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE,
			wantBitset: &apiv1.SparseBitset{
				Indices: []uint32{0, math.MaxUint32 / 32},
				Masks:   []uint32{1 << 1, 1 << 31},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gotMode, gotBitset := EncodeFilterResult(tc.totalCount, tc.matchedIDs)

			if gotMode != tc.wantMode {
				t.Errorf("EncodeFilterResult() mode mismatch: got %v, want %v", gotMode, tc.wantMode)
			}
			if diff := cmp.Diff(tc.wantBitset, gotBitset, protocmp.Transform()); diff != "" {
				t.Errorf("EncodeFilterResult() bitset mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestDecode verifies SparseBitset decoding, bounds handling, and overflow protection.
func TestDecode(t *testing.T) {
	testCases := []struct {
		name     string
		input    *apiv1.SparseBitset
		wantBits []uint32
	}{
		{
			name:     "nil bitset returns empty bitmap",
			input:    nil,
			wantBits: []uint32{},
		},
		{
			name: "empty bitset returns empty bitmap",
			input: &apiv1.SparseBitset{
				Indices: []uint32{},
				Masks:   []uint32{},
			},
			wantBits: []uint32{},
		},
		{
			name: "single block decoded correctly",
			input: &apiv1.SparseBitset{
				Indices: []uint32{0},
				Masks:   []uint32{(1 << 0) | (1 << 5)},
			},
			wantBits: []uint32{0, 5},
		},
		{
			name: "multiple sparse blocks decoded correctly",
			input: &apiv1.SparseBitset{
				Indices: []uint32{1, 3},
				Masks:   []uint32{1 << 0, 1 << 31},
			},
			wantBits: []uint32{32, 3*32 + 31},
		},
		// Stops decoding when Indices is longer than Masks.
		{
			name: "more indices than masks stops at shorter length",
			input: &apiv1.SparseBitset{
				Indices: []uint32{0, 1},
				Masks:   []uint32{1 << 2},
			},
			wantBits: []uint32{2},
		},
		// Ignores extra Masks entries beyond the length of Indices.
		{
			name: "more masks than indices ignores trailing masks",
			input: &apiv1.SparseBitset{
				Indices: []uint32{0},
				Masks:   []uint32{1 << 2, 1 << 3},
			},
			wantBits: []uint32{2},
		},
		// Decodes the maximum valid block index without overflowing uint32.
		{
			name: "max valid block index decodes max uint32",
			input: &apiv1.SparseBitset{
				Indices: []uint32{math.MaxUint32 / 32},
				Masks:   []uint32{1 << 31},
			},
			wantBits: []uint32{math.MaxUint32},
		},
		// Skips overflowing block indices while continuing to decode subsequent valid blocks.
		{
			name: "overflowing block indices skipped without dropping later valid blocks",
			input: &apiv1.SparseBitset{
				Indices: []uint32{math.MaxUint32/32 + 1, math.MaxUint32, 0},
				Masks:   []uint32{1 << 0, 1 << 31, 1 << 4},
			},
			wantBits: []uint32{4},
		},
		// Combines bits across duplicate and unsorted block indices while ignoring zero masks.
		{
			name: "duplicate and unsorted indices with zero mask",
			input: &apiv1.SparseBitset{
				Indices: []uint32{1, 0, 1},
				Masks:   []uint32{1 << 0, 0, 1 << 2},
			},
			wantBits: []uint32{32, 34},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			want := roaring.NewBitmap()
			want.AddMany(tc.wantBits)

			got := Decode(tc.input)

			if !got.Equals(want) {
				diff := cmp.Diff(want.ToArray(), got.ToArray())
				t.Errorf("Decode() bitmap mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
