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
	"strings"
	"testing"
)

// TestFixedLengthIDGenerator_Generate verifies that generated IDs match the expected length and consist solely of characters from the default charset.
func TestFixedLengthIDGenerator_Generate(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name    string
		length  int
		wantLen int
	}{
		// Generates an empty ID when length is zero.
		{
			name:    "zero length",
			length:  0,
			wantLen: 0,
		},
		// Generates a 10-character alphanumeric ID.
		{
			name:    "length 10",
			length:  10,
			wantLen: 10,
		},
		// Generates a 32-character alphanumeric ID.
		{
			name:    "length 32",
			length:  32,
			wantLen: 32,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			generator := NewFixedLengthIDGenerator(tc.length)

			got := generator.Generate()

			if len(got) != tc.wantLen {
				t.Errorf("Generate() length = %d, want %d", len(got), tc.wantLen)
			}
			for i := range len(got) {
				if strings.IndexByte(defaultCharset, got[i]) < 0 {
					t.Errorf("Generate() returned unexpected byte %q at index %d in %q", got[i], i, got)
				}
			}
		})
	}
}

// TestFixedLengthIDGenerator_Generate_Concurrent verifies concurrent ID generation produces the expected count of unique IDs without data races.
func TestFixedLengthIDGenerator_Generate_Concurrent(t *testing.T) {
	t.Parallel()
	generator := NewFixedLengthIDGenerator(16)
	numGoroutines := 100
	idsPerGoroutine := 100
	if testing.Short() {
		numGoroutines, idsPerGoroutine = 10, 20
	}
	expectedNumIDs := numGoroutines * idsPerGoroutine

	// Collision probability for 10,000 random 16-character alphanumeric IDs (62^16 space) is ~1.05e-19% by the birthday bound, so duplicates indicate a generation flaw.
	generatedIDs, duplicates := collectConcurrentIDs(generator, numGoroutines, idsPerGoroutine)

	if len(duplicates) > 0 {
		t.Errorf("unexpected duplicate IDs generated: %v", duplicates)
	}
	if len(generatedIDs) != expectedNumIDs {
		t.Errorf("expected %d unique IDs, got %d", expectedNumIDs, len(generatedIDs))
	}
}
