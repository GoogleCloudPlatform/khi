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

package kwaymerge

import (
	"container/heap"
)

var _ heap.Interface = (*mergeHeap[int])(nil)

// mergeCursor tracks the current position of an element in a specific slice.
type mergeCursor[T any] struct {
	sliceIndex int
	slice      []T
	elemIndex  int
}

// mergeHeap implements heap.Interface to maintain the minimum element across active cursors.
type mergeHeap[T any] struct {
	cursors []*mergeCursor[T]
	cmp     func(a, b T) int
}

// Merge merges multiple pre-sorted slices into a single sorted slice based on cmp.
// Each input slice must already be sorted in ascending order according to cmp.
// The comparison function cmp should return a negative integer if a < b, zero if a == b, and a positive integer if a > b.
// When elements have equal keys (cmp returns 0), ties are broken by input slice order in slices while preserving element order within each slice.
// It always returns a newly allocated non-nil slice without modifying the input slices.
func Merge[T any](slices [][]T, cmp func(a, b T) int) []T {
	totalCount := 0
	nonEmptyCount := 0
	var singleNonEmptySlice []T
	for _, inputSlice := range slices {
		sliceLen := len(inputSlice)
		if sliceLen > 0 {
			totalCount += sliceLen
			nonEmptyCount++
			singleNonEmptySlice = inputSlice
		}
	}
	if nonEmptyCount == 0 {
		return []T{}
	}
	if nonEmptyCount == 1 {
		result := make([]T, len(singleNonEmptySlice))
		copy(result, singleNonEmptySlice)
		return result
	}

	result := make([]T, 0, totalCount)
	cursorHeap := &mergeHeap[T]{
		cursors: make([]*mergeCursor[T], 0, nonEmptyCount),
		cmp:     cmp,
	}

	for i, inputSlice := range slices {
		if len(inputSlice) > 0 {
			cursorHeap.cursors = append(cursorHeap.cursors, &mergeCursor[T]{
				sliceIndex: i,
				slice:      inputSlice,
				elemIndex:  0,
			})
		}
	}
	heap.Init(cursorHeap)

	for len(cursorHeap.cursors) > 0 {
		top := cursorHeap.cursors[0]
		result = append(result, top.slice[top.elemIndex])
		top.elemIndex++
		if top.elemIndex < len(top.slice) {
			heap.Fix(cursorHeap, 0)
		} else {
			heap.Pop(cursorHeap)
		}
	}

	return result
}

// Len returns the number of active cursors in the heap.
func (h *mergeHeap[T]) Len() int {
	return len(h.cursors)
}

// Less reports whether the element at cursor i should sort before the element at cursor j.
// It breaks ties deterministically using sliceIndex to preserve stable ordering.
func (h *mergeHeap[T]) Less(i, j int) bool {
	c := h.cmp(h.cursors[i].slice[h.cursors[i].elemIndex], h.cursors[j].slice[h.cursors[j].elemIndex])
	if c != 0 {
		return c < 0
	}
	return h.cursors[i].sliceIndex < h.cursors[j].sliceIndex
}

// Swap swaps the cursors at indexes i and j.
func (h *mergeHeap[T]) Swap(i, j int) {
	h.cursors[i], h.cursors[j] = h.cursors[j], h.cursors[i]
}

// Push adds a cursor to the heap.
func (h *mergeHeap[T]) Push(x any) {
	h.cursors = append(h.cursors, x.(*mergeCursor[T]))
}

// Pop removes and returns the last cursor from the heap slice as required by heap.Interface.
func (h *mergeHeap[T]) Pop() any {
	cursors := h.cursors
	lastIndex := len(cursors) - 1
	lastCursor := cursors[lastIndex]
	cursors[lastIndex] = nil
	h.cursors = cursors[:lastIndex]
	return lastCursor
}
