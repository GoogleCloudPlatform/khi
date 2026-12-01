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

package typeddict

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestTypedDict_Keys(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		desc     string
		setup    func() *TypedDict[string]
		wantKeys []string
	}{
		{
			desc: "empty dict",
			setup: func() *TypedDict[string] {
				return NewTypedDict[string]()
			},
			wantKeys: []string{},
		},
		{
			desc: "dict with multiple keys",
			setup: func() *TypedDict[string] {
				d := NewTypedDict[string]()
				Set(d, "key1", "value1")
				Set(d, "key2", "value2")
				Set(d, "key3", "value3")
				return d
			},
			wantKeys: []string{"key1", "key2", "key3"},
		},
		{
			desc: "dict after deletion",
			setup: func() *TypedDict[string] {
				d := NewTypedDict[string]()
				Set(d, "keyA", "valueA")
				Set(d, "keyB", "valueB")
				Delete(d, "keyA")
				return d
			},
			wantKeys: []string{"keyB"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			t.Parallel()
			d := tc.setup()
			gotKeys := d.Keys()

			if diff := cmp.Diff(tc.wantKeys, gotKeys, cmpopts.SortSlices(strings.Compare)); diff != "" {
				t.Errorf("Keys() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestTypedDict_Set_Get_Delete(t *testing.T) {
	t.Parallel()
	d := NewTypedDict[int]()
	key := "test_key"
	value := 123

	// Test Set and Get
	Set(d, key, value)
	got, ok := Get(d, key)
	if !ok {
		t.Fatalf("expected to find key %q, but it was not found", key)
	}
	if got != value {
		t.Errorf("expected value %d, but got %d", value, got)
	}

	// Test Delete
	Delete(d, key)
	_, ok = Get(d, key)
	if ok {
		t.Errorf("expected key %q to be deleted, but it was found", key)
	}
}

func TestTypedDict_GetOrDefault(t *testing.T) {
	t.Parallel()
	d := NewTypedDict[string]()
	key := "existing_key"
	value := "hello"
	defaultValue := "default"

	// Test with existing key
	Set(d, key, value)
	got := GetOrDefault(d, key, defaultValue)
	if got != value {
		t.Errorf("expected value %q for existing key, but got %q", value, got)
	}

	// Test with non-existing key
	got = GetOrDefault(d, "non_existing_key", defaultValue)
	if got != defaultValue {
		t.Errorf("expected default value %q for non-existing key, but got %q", defaultValue, got)
	}
}

func TestTypedDict_GetOrSetFunc(t *testing.T) {
	t.Parallel()
	d := NewTypedDict[int]()
	key := "get_or_set_key"
	initialValue := 42
	newValue := 99

	// Test the "set" path
	var setFuncCalled bool
	got := GetOrSetFunc(d, key, func() int {
		setFuncCalled = true
		return initialValue
	})

	if !setFuncCalled {
		t.Error("expected set function to be called, but it was not")
	}
	if got != initialValue {
		t.Errorf("expected value %d from set function, but got %d", initialValue, got)
	}

	// Verify it was stored
	stored, _ := Get(d, key)
	if stored != initialValue {
		t.Errorf("expected value %d to be stored, but got %d", initialValue, stored)
	}

	// Test the "get" path
	setFuncCalled = false // reset flag
	got = GetOrSetFunc(d, key, func() int {
		setFuncCalled = true
		return newValue // This should not be called or set
	})

	if setFuncCalled {
		t.Error("expected set function not to be called for existing key, but it was")
	}
	if got != initialValue {
		t.Errorf("expected to get existing value %d, but got %d", initialValue, got)
	}
}

// TestTypedDict_Concurrent verifies concurrent dictionary operations, shared-key contention, and atomic GetOrSetFunc coalescing.
func TestTypedDict_Concurrent(t *testing.T) {
	t.Parallel()
	dict := NewTypedDict[int]()
	numGoroutines := 100
	numOperations := 1000
	if testing.Short() {
		numGoroutines = 16
		numOperations = 100
	}
	const onceKey = "once_key"
	const wantOnceValue = 42
	var genCallCount atomic.Int32
	var lastKeysLen atomic.Int64
	onceResults := make([]int, numGoroutines)
	startCh := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(numGoroutines)

	for goroutineID := range numGoroutines {
		go func(id int) {
			defer wg.Done()
			<-startCh
			onceResults[id] = GetOrSetFunc(dict, onceKey, func() int {
				genCallCount.Add(1)
				return wantOnceValue
			})
			for opIdx := range numOperations {
				key := "shared_key_" + strconv.Itoa(opIdx%4)
				value := id*numOperations + opIdx
				switch opIdx % 5 {
				case 0:
					Set(dict, key, value)
				case 1:
					Get(dict, key)
				case 2:
					GetOrSetFunc(dict, key, func() int { return value })
				case 3:
					Delete(dict, key)
				case 4:
					lastKeysLen.Store(int64(len(dict.Keys())))
				}
			}
		}(goroutineID)
	}
	close(startCh)
	wg.Wait()

	if gotCalls := genCallCount.Load(); gotCalls != 1 {
		t.Errorf("GetOrSetFunc() genFunc calls = %d, want 1", gotCalls)
	}
	wantOnceResults := slices.Repeat([]int{wantOnceValue}, numGoroutines)
	if diff := cmp.Diff(wantOnceResults, onceResults); diff != "" {
		t.Errorf("GetOrSetFunc(%q) results mismatch (-want +got):\n%s", onceKey, diff)
	}
	if got, ok := Get(dict, onceKey); !ok || got != wantOnceValue {
		t.Errorf("Get(%q) = (%d, %v), want (%d, true)", onceKey, got, ok, wantOnceValue)
	}
	if gotKeys := lastKeysLen.Load(); gotKeys > 5 {
		t.Errorf("concurrent Keys() len = %d, want <= 5", gotKeys)
	}
}

// TestTypedDict_InterfaceNilValues verifies untyped nil and typed-nil interface values round-trip without panicking.
func TestTypedDict_InterfaceNilValues(t *testing.T) {
	t.Parallel()

	// Storing untyped nil in TypedDict[error] marks the key present across Get, GetOrDefault, and GetOrSetFunc.
	t.Run("error untyped nil", func(t *testing.T) {
		t.Parallel()
		dict := NewTypedDict[error]()
		defaultErr := errors.New("default error")
		var existingGenCalls, missingGenCalls int

		Set[error](dict, "set_nil", nil)
		gotSet, okSet := Get(dict, "set_nil")
		gotDefault := GetOrDefault(dict, "set_nil", defaultErr)
		gotExisting := GetOrSetFunc(dict, "set_nil", func() error {
			existingGenCalls++
			return defaultErr
		})
		gotGenerated := GetOrSetFunc(dict, "gen_nil", func() error {
			missingGenCalls++
			return nil
		})
		gotGenStored, okGenStored := Get(dict, "gen_nil")

		if !okSet || gotSet != nil {
			t.Errorf("Get(set_nil) = (%v, %v), want (<nil>, true)", gotSet, okSet)
		}
		if gotDefault != nil {
			t.Errorf("GetOrDefault(set_nil) = %v, want <nil>", gotDefault)
		}
		if gotExisting != nil || existingGenCalls != 0 {
			t.Errorf("GetOrSetFunc(set_nil) = (%v, calls=%d), want (<nil>, calls=0)", gotExisting, existingGenCalls)
		}
		if gotGenerated != nil || !okGenStored || gotGenStored != nil || missingGenCalls != 1 {
			t.Errorf("GetOrSetFunc(gen_nil) = (%v, calls=%d), Get = (%v, %v), want (<nil>, calls=1, <nil>, true)", gotGenerated, missingGenCalls, gotGenStored, okGenStored)
		}
	})

	// Storing a typed-nil *strconv.NumError preserves its non-nil error interface wrapper.
	t.Run("error typed nil preserved", func(t *testing.T) {
		t.Parallel()
		dict := NewTypedDict[error]()
		var typedNil *strconv.NumError

		Set[error](dict, "typed_nil", typedNil)
		got, ok := Get(dict, "typed_nil")

		var numErr *strconv.NumError
		if !ok || got == nil || !errors.As(got, &numErr) || numErr != nil {
			t.Errorf("Get(typed_nil) = (%#v, %v), want ((*strconv.NumError)(nil), true)", got, ok)
		}
	})

	// Storing untyped nil in TypedDict[any] marks the key present across Get, GetOrDefault, and GetOrSetFunc.
	t.Run("any untyped nil", func(t *testing.T) {
		t.Parallel()
		dict := NewTypedDict[any]()
		var genCalls int

		Set[any](dict, "nil_key", nil)
		got, ok := Get(dict, "nil_key")
		gotDefault := GetOrDefault[any](dict, "nil_key", "default")
		gotOrSet := GetOrSetFunc[any](dict, "nil_key", func() any {
			genCalls++
			return "generated"
		})

		if !ok || got != nil {
			t.Errorf("Get(nil_key) = (%#v, %v), want (<nil>, true)", got, ok)
		}
		if gotDefault != nil {
			t.Errorf("GetOrDefault(nil_key) = %#v, want <nil>", gotDefault)
		}
		if gotOrSet != nil || genCalls != 0 {
			t.Errorf("GetOrSetFunc(nil_key) = (%#v, calls=%d), want (<nil>, calls=0)", gotOrSet, genCalls)
		}
	})
}

// --- Benchmarks ---

func BenchmarkTypedDict_Get(b *testing.B) {
	d := NewTypedDict[int]()
	key := "bench_key"
	Set(d, key, 1)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Get(d, key)
	}
}

func BenchmarkTypedDict_Set(b *testing.B) {
	d := NewTypedDict[int]()
	key := "bench_key"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Set(d, key, i)
	}
}

func BenchmarkTypedDict_GetOrSetFunc_GetPath(b *testing.B) {
	d := NewTypedDict[int]()
	key := "bench_key"
	Set(d, key, 1)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		GetOrSetFunc(d, key, func() int { return 2 })
	}
}

func BenchmarkTypedDict_GetOrSetFunc_SetPath(b *testing.B) {
	d := NewTypedDict[int]()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := "bench_key_" + strconv.Itoa(i)
		GetOrSetFunc(d, key, func() int { return 1 })
	}
}

func BenchmarkTypedDict_ConcurrentReadWrite(b *testing.B) {
	d := NewTypedDict[int]()
	numKeys := 1000
	for i := 0; i < numKeys; i++ {
		Set(d, "key_"+strconv.Itoa(i), i)
	}

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			key := "key_" + strconv.Itoa(i%numKeys)
			if i%10 == 0 {
				Set(d, key, i)
			} else {
				Get(d, key)
			}
			i++
		}
	})
}
