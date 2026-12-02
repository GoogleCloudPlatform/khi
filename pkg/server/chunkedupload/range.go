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
	"cmp"
	"fmt"
	"slices"
)

// ByteRange represents an uploaded byte interval [Start, End).
type ByteRange struct {
	// Start is the inclusive starting byte offset of the range.
	Start int64
	// End is the exclusive ending byte offset of the range.
	End int64
}

// ValidateReceivedRanges validates that the given byte ranges completely cover [0, expectedTotalSize)
// without gaps, overlaps, or non-positive range sizes. It requires expectedTotalSize > 0 and does not
// mutate the caller's slice.
func ValidateReceivedRanges(ranges []ByteRange, expectedTotalSize int64) error {
	if expectedTotalSize <= 0 {
		return fmt.Errorf("invalid expected total size %d: must be positive", expectedTotalSize)
	}
	if len(ranges) == 0 {
		return fmt.Errorf("incomplete upload: no data received")
	}

	sorted := slices.Clone(ranges)
	slices.SortFunc(sorted, func(a, b ByteRange) int {
		return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(a.End, b.End))
	})

	for i, r := range sorted {
		if r.End <= r.Start {
			return fmt.Errorf("invalid byte range at index %d: [%d, %d)", i, r.Start, r.End)
		}
	}

	if sorted[0].Start != 0 {
		return fmt.Errorf("incomplete upload: first chunk starts at offset %d, expected 0", sorted[0].Start)
	}

	for i := 0; i < len(sorted)-1; i++ {
		if sorted[i].End != sorted[i+1].Start {
			return fmt.Errorf("incomplete or overlapping upload: chunk %d ends at %d but next chunk starts at %d",
				i, sorted[i].End, sorted[i+1].Start)
		}
	}

	lastEnd := sorted[len(sorted)-1].End
	if lastEnd != expectedTotalSize {
		return fmt.Errorf("incomplete upload: received up to byte %d, expected %d", lastEnd, expectedTotalSize)
	}

	return nil
}
