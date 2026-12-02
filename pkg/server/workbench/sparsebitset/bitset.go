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
	"slices"

	"github.com/RoaringBitmap/roaring/v2"

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
)

const (
	bitsPerBlock = 32
	// maxBlockIndex is the largest block index whose base ID fits in uint32 without overflow.
	maxBlockIndex = math.MaxUint32 / bitsPerBlock
)

// Encode encodes a slice of uint32 IDs into a SparseBitset with sorted block indices and non-zero masks.
func Encode(ids []uint32) *apiv1.SparseBitset {
	blockMap := make(map[uint32]uint32)
	for _, id := range ids {
		blockIdx := id / bitsPerBlock
		bitOffset := id % bitsPerBlock
		blockMap[blockIdx] |= (1 << bitOffset)
	}

	indices := make([]uint32, 0, len(blockMap))
	for idx := range blockMap {
		indices = append(indices, idx)
	}
	slices.Sort(indices)

	masks := make([]uint32, 0, len(indices))
	for _, idx := range indices {
		masks = append(masks, blockMap[idx])
	}

	return &apiv1.SparseBitset{
		Indices: indices,
		Masks:   masks,
	}
}

// EncodeFilterResult encodes matched IDs in the 1-indexed [1, totalCount] domain into a FilterResultMode and SparseBitset.
// It selects INCLUDE or EXCLUDE mode to minimize encoded ID count, ignores out-of-range IDs, treats totalCount <= 0 or nil matchedIDs as INCLUDE empty, and caps totalCount at math.MaxUint32.
func EncodeFilterResult(totalCount int, matchedIDs *roaring.Bitmap) (apiv1.FilterResultMode, *apiv1.SparseBitset) {
	if totalCount <= 0 || matchedIDs == nil {
		return apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE, Encode(nil)
	}
	effectiveTotal := min(uint64(totalCount), math.MaxUint32)
	inRangeCount := matchedIDs.CardinalityInRange(1, effectiveTotal+1)

	if inRangeCount <= effectiveTotal/2 {
		includedIDs := make([]uint32, 0, inRangeCount)
		iter := matchedIDs.Iterator()
		iter.AdvanceIfNeeded(1)
		for iter.HasNext() {
			id := iter.Next()
			if uint64(id) > effectiveTotal {
				break
			}
			includedIDs = append(includedIDs, id)
		}
		return apiv1.FilterResultMode_FILTER_RESULT_MODE_INCLUDE, Encode(includedIDs)
	}

	excludedIDs := make([]uint32, 0, effectiveTotal-inRangeCount)
	for id := uint64(1); id <= effectiveTotal; id++ {
		if !matchedIDs.Contains(uint32(id)) {
			excludedIDs = append(excludedIDs, uint32(id))
		}
	}
	return apiv1.FilterResultMode_FILTER_RESULT_MODE_EXCLUDE, Encode(excludedIDs)
}

// Decode decodes a SparseBitset into a roaring.Bitmap of IDs.
// It returns an empty bitmap for nil input, stops at the shorter of Indices and Masks, and skips blocks whose base ID overflows uint32.
func Decode(bitset *apiv1.SparseBitset) *roaring.Bitmap {
	bitmap := roaring.NewBitmap()
	if bitset == nil {
		return bitmap
	}
	for i, blockIdx := range bitset.Indices {
		if i >= len(bitset.Masks) {
			break
		}
		if blockIdx > maxBlockIndex {
			continue
		}
		mask := bitset.Masks[i]
		base := blockIdx * bitsPerBlock
		for bit := uint32(0); bit < bitsPerBlock; bit++ {
			if (mask & (1 << bit)) != 0 {
				bitmap.Add(base + bit)
			}
		}
	}
	return bitmap
}
