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

package id

import (
	"sync"
	"testing"
)

func TestGenerator(t *testing.T) {
	t.Run("sequential new", func(t *testing.T) {
		g := NewGenerator()

		steps := []struct {
			name string
			ns   Namespace
			want uint32
		}{
			{"first temporary log", TemporaryLog, 1},
			{"second temporary log", TemporaryLog, 2},
			{"first log", Log, 1},
			{"second log", Log, 2},
			{"first string", String, 1},
			{"second string", String, 2},
			{"first fieldset", FieldSet, 1},
			{"first server string", ServerString, ServerStringIDBase + 1},
			{"second server string", ServerString, ServerStringIDBase + 2},
		}

		for _, step := range steps {
			t.Run(step.name, func(t *testing.T) {
				got := g.New(step.ns)
				if got != step.want {
					t.Errorf("New(%v) = %d, want %d", step.ns, got, step.want)
				}
			})
		}
	})

	t.Run("set and new", func(t *testing.T) {
		g := NewGenerator()
		g.Set(String, 5)

		steps := []struct {
			name string
			ns   Namespace
			want uint32
		}{
			{"after set 5", String, 6},
			{"after set 6", String, 7},
		}

		for _, step := range steps {
			t.Run(step.name, func(t *testing.T) {
				got := g.New(step.ns)
				if got != step.want {
					t.Errorf("New(%v) = %d, want %d", step.ns, got, step.want)
				}
			})
		}
	})

	t.Run("concurrent new", func(t *testing.T) {
		g := NewGenerator()
		const (
			numGoroutines = 10
			numIncrements = 100
		)
		var wg sync.WaitGroup
		wg.Add(numGoroutines)

		ids := make(map[uint32]bool)
		var mu sync.Mutex

		for i := 0; i < numGoroutines; i++ {
			go func() {
				defer wg.Done()
				for j := 0; j < numIncrements; j++ {
					id := g.New(TemporaryLog)
					mu.Lock()
					if ids[id] {
						t.Errorf("duplicate ID generated: %d", id)
					}
					ids[id] = true
					mu.Unlock()
				}
			}()
		}
		wg.Wait()

		expectedTotal := numGoroutines * numIncrements
		if len(ids) != expectedTotal {
			t.Errorf("total unique IDs = %d, want %d", len(ids), expectedTotal)
		}
	})
}

// TestGeneratorInvalidNamespace verifies that New and Set panic when given an out-of-range namespace.
func TestGeneratorInvalidNamespace(t *testing.T) {
	testCases := []struct {
		name      string
		call      func(gen *Generator)
		wantPanic string
	}{
		// Panics with invalid namespace when New receives namespaceMax.
		{
			name: "New at namespaceMax",
			call: func(gen *Generator) {
				gen.New(namespaceMax)
			},
			wantPanic: "invalid namespace",
		},
		// Panics with invalid namespace when Set receives namespaceMax.
		{
			name: "Set at namespaceMax",
			call: func(gen *Generator) {
				gen.Set(namespaceMax, 1)
			},
			wantPanic: "invalid namespace",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gen := NewGenerator()

			var got any
			func() {
				defer func() {
					got = recover()
				}()
				tc.call(gen)
			}()

			if got != tc.wantPanic {
				t.Errorf("panic = %v, want %q", got, tc.wantPanic)
			}
		})
	}
}
