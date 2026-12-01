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

package grouper

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestBasicGrouper verifies that Group partitions elements into slices keyed by GroupingFunc while preserving order.
func TestBasicGrouper(t *testing.T) {
	type inputStruct struct {
		Key   string
		Value int
	}
	testCases := []struct {
		name  string
		input []inputStruct
		want  map[string][]inputStruct
	}{
		// Empty slice input returns an initialized empty map.
		{
			name:  "empty input",
			input: []inputStruct{},
			want:  map[string][]inputStruct{},
		},
		// Nil slice input returns an initialized empty map rather than nil.
		{
			name:  "nil input",
			input: nil,
			want:  map[string][]inputStruct{},
		},
		// Multiple elements sharing one key are grouped together in input order.
		{
			name: "single group",
			input: []inputStruct{
				{
					Key:   "groupA",
					Value: 1,
				},
				{
					Key:   "groupA",
					Value: 2,
				},
			},
			want: map[string][]inputStruct{
				"groupA": {
					{
						Key:   "groupA",
						Value: 1,
					},
					{
						Key:   "groupA",
						Value: 2,
					},
				},
			},
		},
		// Interleaved elements with distinct keys are partitioned into separate ordered slices.
		{
			name: "multiple groups",
			input: []inputStruct{
				{
					Key:   "groupA",
					Value: 1,
				},
				{
					Key:   "groupB",
					Value: 2,
				},
				{
					Key:   "groupA",
					Value: 3,
				},
			},
			want: map[string][]inputStruct{
				"groupA": {
					{
						Key:   "groupA",
						Value: 1,
					},
					{
						Key:   "groupA",
						Value: 3,
					},
				},
				"groupB": {
					{
						Key:   "groupB",
						Value: 2,
					},
				},
			},
		},
		// Interleaved elements with a zero-value empty string key preserve insertion order alongside non-empty keys.
		{
			name: "empty string key",
			input: []inputStruct{
				{
					Key:   "",
					Value: 1,
				},
				{
					Key:   "groupA",
					Value: 2,
				},
				{
					Key:   "",
					Value: 3,
				},
			},
			want: map[string][]inputStruct{
				"": {
					{
						Key:   "",
						Value: 1,
					},
					{
						Key:   "",
						Value: 3,
					},
				},
				"groupA": {
					{
						Key:   "groupA",
						Value: 2,
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			basicGrouper := NewBasicGrouper(func(input inputStruct) string {
				return input.Key
			})

			got := basicGrouper.Group(tc.input)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Group() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
