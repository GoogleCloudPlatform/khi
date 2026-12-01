// Copyright 2024 Google LLC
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

package gcpqueryutil

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// TestTimeRangeQuerySection verifies Cloud Logging timestamp filter formatting for open and closed end bounds and non-UTC time zones.
func TestTimeRangeQuerySection(t *testing.T) {
	testCases := []struct {
		name       string
		startTime  time.Time
		endTime    time.Time
		includeEnd bool
		want       string
	}{
		// Formats a UTC time range with an exclusive upper bound when includeEnd is false.
		{
			name:       "utc exclusive end",
			startTime:  time.Date(2023, 3, 1, 12, 0, 0, 0, time.UTC),
			endTime:    time.Date(2023, 3, 1, 14, 0, 0, 0, time.UTC),
			includeEnd: false,
			want: `timestamp >= "2023-03-01T12:00:00+0000"
timestamp < "2023-03-01T14:00:00+0000"`,
		},
		// Formats a UTC time range with an inclusive upper bound when includeEnd is true.
		{
			name:       "utc inclusive end",
			startTime:  time.Date(2023, 3, 1, 12, 0, 0, 0, time.UTC),
			endTime:    time.Date(2023, 3, 1, 14, 0, 0, 0, time.UTC),
			includeEnd: true,
			want: `timestamp >= "2023-03-01T12:00:00+0000"
timestamp <= "2023-03-01T14:00:00+0000"`,
		},
		// Preserves a non-UTC fixed zone offset in both formatted timestamp lines.
		{
			name:       "fixed timezone offset",
			startTime:  time.Date(2023, 3, 1, 12, 0, 0, 0, time.FixedZone("Asia/Tokyo", 9*60*60)),
			endTime:    time.Date(2023, 3, 1, 14, 0, 0, 0, time.FixedZone("Asia/Tokyo", 9*60*60)),
			includeEnd: true,
			want: `timestamp >= "2023-03-01T12:00:00+0900"
timestamp <= "2023-03-01T14:00:00+0900"`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := TimeRangeQuerySection(tc.startTime, tc.endTime, tc.includeEnd)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("TimeRangeQuerySection() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestToLowerForStringArray verifies lowercase conversion across mixed-case, empty, and nil slices without mutating the input slice.
func TestToLowerForStringArray(t *testing.T) {
	testCases := []struct {
		name  string
		input []string
		want  []string
	}{
		// Converts mixed-case elements to lowercase while preserving order.
		{
			name:  "mixed case",
			input: []string{"Foo", "BAR", "baz"},
			want:  []string{"foo", "bar", "baz"},
		},
		// Returns a non-nil empty slice when given an empty slice.
		{
			name:  "empty slice",
			input: []string{},
			want:  []string{},
		},
		// Returns a non-nil empty slice when given a nil slice.
		{
			name:  "nil slice",
			input: nil,
			want:  []string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			inputCopy := slices.Clone(tc.input)

			got := ToLowerForStringArray(inputCopy)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ToLowerForStringArray() mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.input, inputCopy); diff != "" {
				t.Errorf("ToLowerForStringArray() mutated input (-want +got):\n%s", diff)
			}
		})
	}
}

// TestWrapDoubleQuoteForStringArray verifies double-quote wrapping for non-empty, empty, and nil string slices.
func TestWrapDoubleQuoteForStringArray(t *testing.T) {
	testCases := []struct {
		name  string
		input []string
		want  []string
	}{
		// Wraps each element of a non-empty slice in double quotes.
		{
			name:  "non-empty slice",
			input: []string{"foo", "bar"},
			want:  []string{`"foo"`, `"bar"`},
		},
		// Returns a non-nil empty slice when given an empty slice.
		{
			name:  "empty slice",
			input: []string{},
			want:  []string{},
		},
		// Returns a non-nil empty slice when given a nil slice.
		{
			name:  "nil slice",
			input: nil,
			want:  []string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := WrapDoubleQuoteForStringArray(tc.input)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("WrapDoubleQuoteForStringArray() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestSplitToChildGroups verifies slice chunking across empty, nil, single-group, multi-group, and boundary maxCount inputs.
func TestSplitToChildGroups(t *testing.T) {
	testCases := []struct {
		name     string
		input    []string
		maxCount int
		want     [][]string
	}{
		// Returns a non-nil empty slice when input is empty.
		{
			name:     "empty",
			input:    []string{},
			maxCount: 10,
			want:     [][]string{},
		},
		// Returns a non-nil empty slice when input is nil.
		{
			name:     "nil input",
			input:    nil,
			maxCount: 10,
			want:     [][]string{},
		},
		// Returns a single child group when input length is within maxCount.
		{
			name:     "a result",
			input:    []string{"foo", "bar", "qux"},
			maxCount: 10,
			want: [][]string{
				{"foo", "bar", "qux"},
			},
		},
		// Splits input into full chunks plus a trailing remainder group.
		{
			name:     "multi result",
			input:    []string{"foo", "bar", "qux"},
			maxCount: 2,
			want: [][]string{
				{"foo", "bar"},
				{"qux"},
			},
		},
		// Returns a non-nil empty slice without panicking when maxCount is zero.
		{
			name:     "zero maxCount",
			input:    []string{"foo", "bar"},
			maxCount: 0,
			want:     [][]string{},
		},
		// Returns a non-nil empty slice without panicking when maxCount is negative.
		{
			name:     "negative maxCount",
			input:    []string{"foo", "bar"},
			maxCount: -1,
			want:     [][]string{},
		},
		// Splits each element into its own single-element group when maxCount is one.
		{
			name:     "maxCount one",
			input:    []string{"foo", "bar", "qux"},
			maxCount: 1,
			want: [][]string{
				{"foo"},
				{"bar"},
				{"qux"},
			},
		},
		// Splits evenly without an empty trailing slice when length is an exact multiple of maxCount.
		{
			name:     "exact multiple",
			input:    []string{"a", "b", "c", "d"},
			maxCount: 2,
			want: [][]string{
				{"a", "b"},
				{"c", "d"},
			},
		},
		// Handles math.MaxInt maxCount without integer overflow or excessive allocation.
		{
			name:     "max int maxCount",
			input:    []string{"foo", "bar", "qux"},
			maxCount: math.MaxInt,
			want: [][]string{
				{"foo", "bar", "qux"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := SplitToChildGroups(tc.input, tc.maxCount)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("SplitToChildGroups() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestSplitToChildGroupsDoesNotAliasInput verifies that mutating a returned child slice does not modify the original input slice.
func TestSplitToChildGroupsDoesNotAliasInput(t *testing.T) {
	input := []string{"foo", "bar"}
	groups := SplitToChildGroups(input, 2)

	groups[0][0] = "mutated"

	if diff := cmp.Diff([]string{"foo", "bar"}, input); diff != "" {
		t.Errorf("SplitToChildGroups() child slice aliases input (-want +got):\n%s", diff)
	}
}
