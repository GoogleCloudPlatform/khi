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

package index

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"
)

type tagGeneratorFunc func() []string

// TestGenerateTags verifies that GenerateTags returns non-nil slices and preserves registration order across registered generators.
func TestGenerateTags(t *testing.T) {
	testCases := []struct {
		name       string
		generators []IndexTagGenerator
		want       []string
	}{
		// Returns a non-nil empty slice when no generators are registered.
		{
			name:       "empty registry",
			generators: nil,
			want:       []string{},
		},
		// Returns the tag produced by a single registered generator.
		{
			name: "single generator",
			generators: []IndexTagGenerator{
				tagGeneratorFunc(func() []string { return []string{`<meta name="one">`} }),
			},
			want: []string{`<meta name="one">`},
		},
		// Concatenates tags from multiple generators in registration order, handling nil and multi-tag outputs.
		{
			name: "multiple generators preserve order",
			generators: []IndexTagGenerator{
				tagGeneratorFunc(func() []string { return []string{`<meta name="first-a">`, `<meta name="first-b">`} }),
				tagGeneratorFunc(func() []string { return nil }),
				tagGeneratorFunc(func() []string { return []string{`<meta name="last">`} }),
			},
			want: []string{`<meta name="first-a">`, `<meta name="first-b">`, `<meta name="last">`},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			isolateTagGenerators(t)
			for _, generator := range tc.generators {
				AddTagGenerator(generator)
			}

			got := GenerateTags()

			if got == nil {
				t.Errorf("GenerateTags() = nil, want non-nil slice")
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("GenerateTags() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAddTagGenerator_NilPanics verifies that AddTagGenerator panics on nil without modifying existing registrations.
func TestAddTagGenerator_NilPanics(t *testing.T) {
	isolateTagGenerators(t)
	AddTagGenerator(tagGeneratorFunc(func() []string { return []string{`<meta name="existing">`} }))
	var recovered any

	func() {
		defer func() {
			recovered = recover()
		}()
		AddTagGenerator(nil)
	}()

	if recovered == nil {
		t.Fatal("AddTagGenerator(nil) did not panic, want panic")
	}
	got := GenerateTags()
	want := []string{`<meta name="existing">`}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("GenerateTags() after failed AddTagGenerator(nil) mismatch (-want +got):\n%s", diff)
	}
}

// TestGenerateTags_SnapshotIsolationAndReentrancy verifies that GenerateTags releases its read lock before invoking generators and isolates its snapshot from concurrent registrations.
func TestGenerateTags_SnapshotIsolationAndReentrancy(t *testing.T) {
	isolateTagGenerators(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan struct{})
	var enteredOnce sync.Once
	var firstResult []string

	AddTagGenerator(tagGeneratorFunc(func() []string {
		enteredOnce.Do(func() {
			close(entered)
		})
		<-release
		return []string{`<meta name="first">`}
	}))
	go func() {
		defer close(firstDone)
		firstResult = GenerateTags()
	}()
	<-entered

	AddTagGenerator(tagGeneratorFunc(func() []string {
		return []string{`<meta name="second">`}
	}))
	close(release)
	<-firstDone
	secondResult := GenerateTags()

	wantFirst := []string{`<meta name="first">`}
	if diff := cmp.Diff(wantFirst, firstResult); diff != "" {
		t.Errorf("in-flight GenerateTags() mismatch (-want +got):\n%s", diff)
	}
	wantSecond := []string{`<meta name="first">`, `<meta name="second">`}
	if diff := cmp.Diff(wantSecond, secondResult); diff != "" {
		t.Errorf("subsequent GenerateTags() mismatch (-want +got):\n%s", diff)
	}
}

// TestGenerateTags_PanicDoesNotHoldLock verifies that a panicking generator does not leave indexTagGeneratorsMu locked.
func TestGenerateTags_PanicDoesNotHoldLock(t *testing.T) {
	isolateTagGenerators(t)
	AddTagGenerator(tagGeneratorFunc(func() []string {
		panic("generator failure")
	}))
	var recovered any

	func() {
		defer func() {
			recovered = recover()
		}()
		GenerateTags()
	}()
	AddTagGenerator(tagGeneratorFunc(func() []string {
		return []string{`<meta name="after-panic">`}
	}))

	if recovered == nil {
		t.Fatal("GenerateTags() did not panic, want panic")
	}
	indexTagGeneratorsMu.RLock()
	registeredCount := len(indexTagGenerators)
	indexTagGeneratorsMu.RUnlock()
	if registeredCount != 2 {
		t.Errorf("len(indexTagGenerators) = %d, want 2", registeredCount)
	}
}

// TestGenerateTags_Concurrent verifies that concurrent AddTagGenerator and GenerateTags calls remain race-free and monotonic.
func TestGenerateTags_Concurrent(t *testing.T) {
	isolateTagGenerators(t)
	const (
		workersPerRole = 8
		iterations     = 50
	)
	var (
		ready      sync.WaitGroup
		done       sync.WaitGroup
		invalid    atomic.Bool
		registered atomic.Int64
		start      = make(chan struct{})
	)
	ready.Add(2 * workersPerRole)
	done.Add(2 * workersPerRole)
	for range workersPerRole {
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			for range iterations {
				AddTagGenerator(tagGeneratorFunc(func() []string { return []string{"tag"} }))
				registered.Add(1)
			}
		}()
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			prevCount := 0
			for range iterations {
				tags := GenerateTags()
				if tags == nil || len(tags) < prevCount {
					invalid.Store(true)
				}
				prevCount = len(tags)
			}
		}()
	}
	ready.Wait()

	close(start)
	done.Wait()
	got := GenerateTags()

	if invalid.Load() {
		t.Error("GenerateTags() returned nil or decreased in length during concurrent execution")
	}
	wantTotal := workersPerRole * iterations
	if int(registered.Load()) != wantTotal {
		t.Errorf("registered count = %d, want %d", registered.Load(), wantTotal)
	}
	if len(got) != wantTotal {
		t.Errorf("len(GenerateTags()) = %d, want %d", len(got), wantTotal)
	}
}

func (fn tagGeneratorFunc) GenerateTags() []string {
	return fn()
}

func isolateTagGenerators(t *testing.T) {
	t.Helper()

	indexTagGeneratorsMu.Lock()
	saved := slices.Clone(indexTagGenerators)
	indexTagGenerators = nil
	indexTagGeneratorsMu.Unlock()

	t.Cleanup(func() {
		indexTagGeneratorsMu.Lock()
		indexTagGenerators = saved
		indexTagGeneratorsMu.Unlock()
	})
}
