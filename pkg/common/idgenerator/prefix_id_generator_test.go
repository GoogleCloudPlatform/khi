// Copyright 2025 Google LLC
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

package idgenerator

import (
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestPrefixIDGenerator_Generate verifies that sequential IDs are generated with and without a prefix.
func TestPrefixIDGenerator_Generate(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name   string
		prefix string
		want   []string
	}{
		// Appends 1-based sequential numbers to the configured prefix.
		{
			name:   "with prefix",
			prefix: "test-",
			want:   []string{"test-1", "test-2", "test-3"},
		},
		// Produces plain 1-based sequential numbers when the prefix is empty.
		{
			name:   "empty prefix",
			prefix: "",
			want:   []string{"1", "2", "3"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			generator := NewPrefixIDGenerator(tc.prefix)
			got := make([]string, len(tc.want))

			for i := range got {
				got[i] = generator.Generate()
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Generate() sequence mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestPrefixIDGenerator_Generate_Concurrent verifies concurrent ID generation produces a contiguous sequence of unique prefixed IDs.
func TestPrefixIDGenerator_Generate_Concurrent(t *testing.T) {
	t.Parallel()
	generator := NewPrefixIDGenerator("concurrent-")
	numGoroutines := 100
	idsPerGoroutine := 100
	if testing.Short() {
		numGoroutines, idsPerGoroutine = 10, 20
	}
	expectedNumIDs := numGoroutines * idsPerGoroutine

	generatedIDs, duplicates := collectConcurrentIDs(generator, numGoroutines, idsPerGoroutine)

	if len(duplicates) > 0 {
		t.Errorf("unexpected duplicate IDs generated: %v", duplicates)
	}
	if len(generatedIDs) != expectedNumIDs {
		t.Errorf("expected %d unique IDs, got %d", expectedNumIDs, len(generatedIDs))
	}
	// Verify every sequential ID from 1 to expectedNumIDs is present.
	for i := 1; i <= expectedNumIDs; i++ {
		expectedID := fmt.Sprintf("concurrent-%d", i)
		if _, exists := generatedIDs[expectedID]; !exists {
			t.Errorf("expected ID %s was not generated", expectedID)
		}
	}
}
