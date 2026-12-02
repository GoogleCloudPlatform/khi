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

package typedmap

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"
)

var (
	StringKey    = NewTypedKey[string]("string-key")
	StructKey    = NewTypedKey[Person]("struct-key")
	StructPtrKey = NewTypedKey[*Person]("struct-ptr-key")
)

type Person struct {
	Name string
	Age  int
}

type TestCase[T any] struct {
	name     string
	key      TypedKey[T]
	value    T
	wantOk   bool
	wantDiff string
}

func TestTypedMap(t *testing.T) {
	tm := NewTypedMap()

	stringValue := "Taro"
	person := Person{Name: "Hanako", Age: 25}

	Set(tm, StringKey, stringValue)
	Set(tm, StructKey, person)
	Set(tm, StructPtrKey, &person)

	t.Run("string values", func(t *testing.T) {
		cases := []TestCase[string]{
			{
				name:     "existing string key",
				key:      StringKey,
				value:    stringValue,
				wantOk:   true,
				wantDiff: "",
			},
			{
				name:     "non-existent string key",
				key:      NewTypedKey[string]("non-existent"),
				value:    "",
				wantOk:   false,
				wantDiff: "",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, ok := Get(tm, tc.key)
				if ok != tc.wantOk {
					t.Errorf("Get() ok = %v, wantOk %v", ok, tc.wantOk)
				}

				if ok {
					if diff := cmp.Diff(tc.value, got); diff != tc.wantDiff {
						t.Errorf("Get() mismatch (-want +got):\n%s", diff)
					}
				}
			})
		}
	})

	t.Run("struct values", func(t *testing.T) {
		cases := []TestCase[Person]{
			{
				name:     "existing struct key",
				key:      StructKey,
				value:    person,
				wantOk:   true,
				wantDiff: "",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, ok := Get(tm, tc.key)
				if ok != tc.wantOk {
					t.Errorf("Get() ok = %v, wantOk %v", ok, tc.wantOk)
				}

				if ok {
					if diff := cmp.Diff(tc.value, got); diff != tc.wantDiff {
						t.Errorf("Get() mismatch (-want +got):\n%s", diff)
					}
				}
			})
		}
	})

	t.Run("struct pointer values", func(t *testing.T) {
		cases := []TestCase[*Person]{
			{
				name:     "existing struct pointer key",
				key:      StructPtrKey,
				value:    &person,
				wantOk:   true,
				wantDiff: "",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, ok := Get(tm, tc.key)
				if ok != tc.wantOk {
					t.Errorf("Get() ok = %v, wantOk %v", ok, tc.wantOk)
				}

				if ok {
					if diff := cmp.Diff(*tc.value, *got); diff != tc.wantDiff {
						t.Errorf("Get() mismatch (-want +got):\n%s", diff)
					}
				}
			})
		}
	})
}

func TestReadonlyTypedMap(t *testing.T) {
	tm := NewTypedMap()
	Set(tm, StringKey, "ReadOnly")

	ro := tm.AsReadonly()

	t.Run("read operations on readonly map", func(t *testing.T) {
		want := "ReadOnly"
		got, ok := Get(ro, StringKey)
		if !ok {
			t.Errorf("Get() from readonly: ok = false, want true")
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("Get() from readonly mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestGetOrDefault(t *testing.T) {
	tm := NewTypedMap()
	Set(tm, StringKey, "Value")

	cases := []struct {
		name         string
		key          TypedKey[string]
		defaultValue string
		want         string
	}{
		{
			name:         "existing key",
			key:          StringKey,
			defaultValue: "Default",
			want:         "Value",
		},
		{
			name:         "non-existent key",
			key:          NewTypedKey[string]("non-existent"),
			defaultValue: "Default",
			want:         "Default",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := GetOrDefault(tm, tc.key, tc.defaultValue)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("GetOrDefault() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestTypeAssertionFailure(t *testing.T) {
	defer func() {
		err := recover()
		if err == nil {
			t.Errorf("panic didn't happened on passing a different type")
		}
	}()
	tm := NewTypedMap()
	Set(tm, StringKey, "Taro")

	// Try to retrieve as different type with the same underlying key
	wrongKey := NewTypedKey[int]("string-key")
	Get(tm, wrongKey)
}

func TestConcurrentAccess(t *testing.T) {
	tm := NewTypedMap()
	done := make(chan bool)
	const goroutines = 10000

	for i := 0; i < goroutines; i++ {
		go func(id int) {
			keyName := string(rune('A' + id))
			countKey := NewTypedKey[string](keyName)
			value := string(rune('a' + id))
			Set(tm, countKey, value)

			got, ok := Get(tm, countKey)
			if !ok || got != value {
				t.Errorf("Concurrent access test failed: got %v, ok=%v, want %v", got, ok, value)
			}

			done <- true
		}(i)
	}

	for i := 0; i < goroutines; i++ {
		<-done
	}
}

func TestTypedMapClone(t *testing.T) {
	tm := NewTypedMap()
	Set(tm, StringKey, "Original")
	Set(tm, StructKey, Person{Name: "John", Age: 30})

	cloned := tm.Clone()

	t.Run("cloned map has original values", func(t *testing.T) {
		got, ok := Get(cloned, StringKey)
		if !ok {
			t.Errorf("Get() from cloned: ok = false, want true")
		}
		if diff := cmp.Diff("Original", got); diff != "" {
			t.Errorf("Get() from cloned mismatch (-want +got):\n%s", diff)
		}

		person, ok := Get(cloned, StructKey)
		if !ok {
			t.Errorf("Get() person from cloned: ok = false, want true")
		}
		want := Person{Name: "John", Age: 30}
		if diff := cmp.Diff(want, person); diff != "" {
			t.Errorf("Get() person from cloned mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("changes to original don't affect clone", func(t *testing.T) {
		Set(tm, StringKey, "Modified")

		origValue, _ := Get(tm, StringKey)
		if origValue != "Modified" {
			t.Errorf("original value is %v, want %v", origValue, "Modified")
		}

		clonedValue, _ := Get(cloned, StringKey)
		if clonedValue != "Original" {
			t.Errorf("cloned value is %v, want %v", clonedValue, "Original")
		}
	})
}

func TestReadonlyTypedMapClone(t *testing.T) {
	tm := NewTypedMap()
	Set(tm, StringKey, "ReadOnly")
	Set(tm, StructKey, Person{Name: "Bob", Age: 40})

	ro := tm.AsReadonly()
	roClone := ro.Clone()

	t.Run("cloned readonly map has original values", func(t *testing.T) {
		got, ok := Get(roClone, StringKey)
		if !ok {
			t.Errorf("Get() from cloned readonly: ok = false, want true")
		}
		if diff := cmp.Diff("ReadOnly", got); diff != "" {
			t.Errorf("Get() from cloned readonly mismatch (-want +got):\n%s", diff)
		}

		person, ok := Get(roClone, StructKey)
		if !ok {
			t.Errorf("Get() person from cloned readonly: ok = false, want true")
		}
		want := Person{Name: "Bob", Age: 40}
		if diff := cmp.Diff(want, person); diff != "" {
			t.Errorf("Get() person from cloned readonly mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("changes to source don't affect readonly clone", func(t *testing.T) {
		Set(tm, StringKey, "Modified")

		srcValue, _ := Get(tm, StringKey)
		if srcValue != "Modified" {
			t.Errorf("source value is %v, want %v", srcValue, "Modified")
		}

		clonedValue, _ := Get(roClone, StringKey)
		if clonedValue != "ReadOnly" {
			t.Errorf("cloned readonly value is %v, want %v", clonedValue, "ReadOnly")
		}
	})
}

func TestTypedMapKeys(t *testing.T) {
	t.Run("empty map", func(t *testing.T) {
		tm := NewTypedMap()
		keys := tm.Keys()
		if len(keys) != 0 {
			t.Errorf("Keys() on empty map = %v, want empty slice", keys)
		}
	})

	t.Run("map with multiple keys", func(t *testing.T) {
		tm := NewTypedMap()
		// Add several keys of different types
		Set(tm, StringKey, "string value")
		Set(tm, StructKey, Person{Name: "Alice", Age: 30})
		Set(tm, StructPtrKey, &Person{Name: "Bob", Age: 25})
		Set(tm, NewTypedKey[int]("int-key"), 42)

		// Get all keys
		keys := tm.Keys()

		// Check that we have the expected number of keys
		if len(keys) != 4 {
			t.Errorf("Keys() returned %d keys, want 4", len(keys))
		}

		// Check that all expected keys are present
		// Note: The order of keys is not guaranteed, so we need to check for presence
		expectedKeys := map[string]bool{
			"string-key":     false,
			"struct-key":     false,
			"struct-ptr-key": false,
			"int-key":        false,
		}

		for _, key := range keys {
			if _, exists := expectedKeys[key]; !exists {
				t.Errorf("Unexpected key found: %s", key)
			} else {
				expectedKeys[key] = true
			}
		}

		// Ensure all expected keys were found
		for key, found := range expectedKeys {
			if !found {
				t.Errorf("Expected key not found: %s", key)
			}
		}
	})
}

func TestReadonlyTypedMapKeys(t *testing.T) {
	tm := NewTypedMap()
	Set(tm, StringKey, "value1")
	Set(tm, NewTypedKey[int]("key2"), 42)

	ro := tm.AsReadonly()

	t.Run("readonly map has same keys as source", func(t *testing.T) {
		sourceKeys := tm.Keys()
		readonlyKeys := ro.Keys()

		// Check that both have the same number of keys
		if len(sourceKeys) != len(readonlyKeys) {
			t.Errorf("ReadonlyTypedMap.Keys() returned %d keys, want %d (same as source)",
				len(readonlyKeys), len(sourceKeys))
		}

		// Create maps for easy lookup
		sourceKeyMap := make(map[string]bool)
		for _, key := range sourceKeys {
			sourceKeyMap[key] = true
		}

		// Check that all readonly keys exist in source
		for _, key := range readonlyKeys {
			if !sourceKeyMap[key] {
				t.Errorf("Key %s found in readonly map but not in source map", key)
			}
		}
	})
}

func TestGetOrSetFuncIsThreadSafe(t *testing.T) {
	waitAttempts := sync.WaitGroup{}
	for i := 0; i < 100; i++ {
		waitAttempts.Add(1)
		go func() {
			callCount := atomic.Int32{}
			tm := NewTypedMap()
			key := NewTypedKey[string]("key")
			waitParallelAccess := sync.WaitGroup{}
			for c := 0; c < 100; c++ {
				waitParallelAccess.Add(1)
				go func() {
					result := GetOrSetFunc(tm, key, func() string {
						callCount.Add(1)
						return "foo"
					})
					if result != "foo" {
						t.Errorf("GetOrSetFunc returned %s, want foo", result)
					}
					waitParallelAccess.Done()
				}()
			}
			waitParallelAccess.Wait()
			if callCount.Load() != 1 {
				t.Errorf("GetOrSetFunc was called %d times, want 1", callCount.Load())
			}
			waitAttempts.Done()
		}()
	}
	waitAttempts.Wait()
}

// TestTypedMap_Merge verifies combining readable maps with overwrite, nil-skip, and input-immutability guarantees.
func TestTypedMap_Merge(t *testing.T) {
	key1 := NewTypedKey[string]("key1")
	key2 := NewTypedKey[string]("key2")
	key3 := NewTypedKey[string]("key3")
	key4 := NewTypedKey[string]("key4")

	testCases := []struct {
		name         string
		mapsSetup    func() (*TypedMap, []ReadableTypedMap)
		want         map[string]string
		wantFirstMap map[string]string
	}{
		// Combines multi-key TypedMap inputs without mutating the source maps.
		{
			name: "Merge TypedMap into TypedMap",
			mapsSetup: func() (*TypedMap, []ReadableTypedMap) {
				tm1 := NewTypedMap()
				Set(tm1, key1, "value1")
				Set(tm1, key3, "value3")
				tm2 := NewTypedMap()
				Set(tm2, key2, "value2")
				Set(tm2, key4, "value4")
				return tm1, []ReadableTypedMap{tm1, tm2}
			},
			want:         map[string]string{"key1": "value1", "key2": "value2", "key3": "value3", "key4": "value4"},
			wantFirstMap: map[string]string{"key1": "value1", "key3": "value3"},
		},
		// Combines a TypedMap and a ReadonlyTypedMap into a new ReadonlyTypedMap.
		{
			name: "Merge ReadonlyTypedMap into TypedMap",
			mapsSetup: func() (*TypedMap, []ReadableTypedMap) {
				tm1 := NewTypedMap()
				Set(tm1, key1, "value1")
				tm2 := NewTypedMap()
				Set(tm2, key2, "value2")
				return tm1, []ReadableTypedMap{tm1, tm2.AsReadonly()}
			},
			want:         map[string]string{"key1": "value1", "key2": "value2"},
			wantFirstMap: map[string]string{"key1": "value1"},
		},
		// Overwrites earlier entries with values from later maps while preserving original inputs.
		{
			name: "Merge overwrites existing keys",
			mapsSetup: func() (*TypedMap, []ReadableTypedMap) {
				tm1 := NewTypedMap()
				Set(tm1, key1, "value1")
				tm2 := NewTypedMap()
				Set(tm2, key1, "value2")
				return tm1, []ReadableTypedMap{tm1, tm2}
			},
			want:         map[string]string{"key1": "value2"},
			wantFirstMap: map[string]string{"key1": "value1"},
		},
		// Skips nil ReadableTypedMap entries without panicking or dropping surrounding maps.
		{
			name: "Merge skips nil maps",
			mapsSetup: func() (*TypedMap, []ReadableTypedMap) {
				tm1 := NewTypedMap()
				Set(tm1, key1, "value1")
				tm2 := NewTypedMap()
				Set(tm2, key2, "value2")
				return tm1, []ReadableTypedMap{tm1, nil, tm2}
			},
			want:         map[string]string{"key1": "value1", "key2": "value2"},
			wantFirstMap: map[string]string{"key1": "value1"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			firstMap, maps := tc.mapsSetup()

			merged := Merge(maps...)

			if diff := cmp.Diff(tc.want, ToStringMap(merged)); diff != "" {
				t.Errorf("Merge() mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantFirstMap, ToStringMap(firstMap)); diff != "" {
				t.Errorf("Merge() mutated first input map (-want +got):\n%s", diff)
			}
		})
	}
}

func TestToStringMap(t *testing.T) {
	testCases := []struct {
		name     string
		setupMap func() ReadableTypedMap
		want     map[string]string
	}{
		{
			name: "empty map",
			setupMap: func() ReadableTypedMap {
				return NewTypedMap()
			},
			want: map[string]string{},
		},
		{
			name: "mixed types in typed map",
			setupMap: func() ReadableTypedMap {
				m := NewTypedMap()
				Set(m, NewTypedKey[string]("str"), "hello")
				Set(m, NewTypedKey[int]("num"), 42)
				Set(m, NewTypedKey[bool]("flag"), true)
				return m
			},
			want: map[string]string{
				"str":  "hello",
				"num":  "42",
				"flag": "true",
			},
		},
		{
			name: "readonly typed map",
			setupMap: func() ReadableTypedMap {
				m := NewTypedMap()
				Set(m, NewTypedKey[string]("env"), "gke")
				return m.AsReadonly()
			},
			want: map[string]string{
				"env": "gke",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := ToStringMap(tc.setupMap())
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ToStringMap() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestTypedKey verifies Key returns the underlying string identifier including empty strings.
func TestTypedKey(t *testing.T) {
	testCases := []struct {
		name string
		key  TypedKey[string]
		want string
	}{
		// Returns the configured non-empty identifier.
		{name: "non-empty key", key: NewTypedKey[string]("example-key"), want: "example-key"},
		// Preserves an empty string identifier without modification.
		{name: "empty key", key: NewTypedKey[string](""), want: ""},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.key.Key()

			if got != tc.want {
				t.Errorf("TypedKey.Key() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestDelete verifies removing entries by key regardless of existence or key type parameter.
func TestDelete(t *testing.T) {
	testCases := []struct {
		name        string
		initialKeys []string
		delete      func(tm *TypedMap)
		want        map[string]string
	}{
		// Removes an existing entry while leaving sibling entries untouched.
		{name: "delete existing key", initialKeys: []string{"k1", "k2"}, delete: func(tm *TypedMap) { Delete(tm, NewTypedKey[string]("k1")) }, want: map[string]string{"k2": "k2"}},
		// Leaves existing entries intact when deleting a key that is not present.
		{name: "delete non-existent key", initialKeys: []string{"k1"}, delete: func(tm *TypedMap) { Delete(tm, NewTypedKey[string]("missing")) }, want: map[string]string{"k1": "k1"}},
		// Removes the entry even when Delete uses a different type parameter for the same key string.
		{name: "delete with differently typed key", initialKeys: []string{"shared"}, delete: func(tm *TypedMap) { Delete(tm, NewTypedKey[int]("shared")) }, want: map[string]string{}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tm := NewTypedMap()
			for _, k := range tc.initialKeys {
				Set(tm, NewTypedKey[string](k), k)
			}

			tc.delete(tm)

			if diff := cmp.Diff(tc.want, ToStringMap(tm)); diff != "" {
				t.Errorf("ToStringMap() after Delete mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestGetNilValues verifies Get handles untyped nil interface values, typed nil pointers, and non-nil interface values.
func TestGetNilValues(t *testing.T) {
	testCases := []struct {
		name    string
		setup   func(tm *TypedMap)
		read    func(tm *TypedMap) (any, bool)
		wantVal any
		wantOk  bool
	}{
		// Retrieves untyped nil stored under an any key without panicking.
		{name: "untyped nil via any key", setup: func(tm *TypedMap) { Set(tm, NewTypedKey[any]("any-nil"), nil) }, read: func(tm *TypedMap) (any, bool) { return Get(tm, NewTypedKey[any]("any-nil")) }, wantVal: nil, wantOk: true},
		// Retrieves untyped nil stored under an error interface key without panicking.
		{name: "untyped nil via error key", setup: func(tm *TypedMap) { Set(tm, NewTypedKey[error]("err-nil"), nil) }, read: func(tm *TypedMap) (any, bool) { return Get(tm, NewTypedKey[error]("err-nil")) }, wantVal: nil, wantOk: true},
		// Retrieves a typed nil pointer stored under a pointer key with its concrete pointer type preserved.
		{name: "typed nil pointer via pointer key", setup: func(tm *TypedMap) { Set(tm, StructPtrKey, nil) }, read: func(tm *TypedMap) (any, bool) { return Get(tm, StructPtrKey) }, wantVal: (*Person)(nil), wantOk: true},
		// Retrieves a non-nil concrete value stored under an any key.
		{name: "non-nil string via any key", setup: func(tm *TypedMap) { Set(tm, NewTypedKey[any]("any-str"), "hello") }, read: func(tm *TypedMap) (any, bool) { return Get(tm, NewTypedKey[any]("any-str")) }, wantVal: "hello", wantOk: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tm := NewTypedMap()
			tc.setup(tm)

			got, ok := tc.read(tm)

			if ok != tc.wantOk {
				t.Errorf("Get() ok = %v, want %v", ok, tc.wantOk)
			}
			if diff := cmp.Diff(tc.wantVal, got); diff != "" {
				t.Errorf("Get() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestGetTypeMismatchPanic verifies Get panics with the expected target and actual type names on incompatible stored values.
func TestGetTypeMismatchPanic(t *testing.T) {
	testCases := []struct {
		name            string
		setup           func(tm *TypedMap)
		read            func(tm *TypedMap)
		wantPanicSubstr string
	}{
		// Rejects reading an untyped nil entry as a concrete int.
		{name: "untyped nil read as int", setup: func(tm *TypedMap) { Set(tm, NewTypedKey[any]("k"), nil) }, read: func(tm *TypedMap) { Get(tm, NewTypedKey[int]("k")) }, wantPanicSubstr: "to be convertible to int, but got <nil>"},
		// Rejects reading an untyped nil entry as a pointer to Person.
		{name: "untyped nil read as struct pointer", setup: func(tm *TypedMap) { Set(tm, NewTypedKey[any]("k"), nil) }, read: func(tm *TypedMap) { Get(tm, NewTypedKey[*Person]("k")) }, wantPanicSubstr: "to be convertible to *typedmap.Person, but got <nil>"},
		// Rejects reading a stored string as an error interface.
		{name: "string read as error interface", setup: func(tm *TypedMap) { Set(tm, NewTypedKey[string]("k"), "not-an-error") }, read: func(tm *TypedMap) { Get(tm, NewTypedKey[error]("k")) }, wantPanicSubstr: "to be convertible to error, but got string"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tm := NewTypedMap()
			tc.setup(tm)

			var recovered any
			func() {
				defer func() { recovered = recover() }()
				tc.read(tm)
			}()

			if recovered == nil {
				t.Fatalf("Get() did not panic, want panic containing %q", tc.wantPanicSubstr)
			}
			msg, ok := recovered.(string)
			if !ok || !strings.Contains(msg, tc.wantPanicSubstr) {
				t.Errorf("Get() panic = %v, want string containing %q", recovered, tc.wantPanicSubstr)
			}
		})
	}
}

// TestGetOrSetFunc verifies generator invocation, caching, and nil interface value handling.
func TestGetOrSetFunc(t *testing.T) {
	testCases := []struct {
		name         string
		setup        func(tm *TypedMap)
		act          func(tm *TypedMap, genCalls *atomic.Int32) []any
		want         []any
		wantGenCalls int32
	}{
		// Invokes genFunc once and stores its result when the key is missing.
		{
			name:  "missing key calls generator",
			setup: func(tm *TypedMap) {},
			act: func(tm *TypedMap, genCalls *atomic.Int32) []any {
				got := GetOrSetFunc(tm, StringKey, func() string { genCalls.Add(1); return "generated" })
				stored, ok := Get(tm, StringKey)
				return []any{got, stored, ok}
			},
			want:         []any{"generated", "generated", true},
			wantGenCalls: 1,
		},
		// Returns the existing value without invoking genFunc when the key is present.
		{
			name:  "existing key skips generator",
			setup: func(tm *TypedMap) { Set(tm, StringKey, "existing") },
			act: func(tm *TypedMap, genCalls *atomic.Int32) []any {
				got := GetOrSetFunc(tm, StringKey, func() string { genCalls.Add(1); return "generated" })
				stored, ok := Get(tm, StringKey)
				return []any{got, stored, ok}
			},
			want:         []any{"existing", "existing", true},
			wantGenCalls: 0,
		},
		// Caches a nil error returned by genFunc so a subsequent call does not rerun genFunc.
		{
			name:  "nil error result is cached",
			setup: func(tm *TypedMap) {},
			act: func(tm *TypedMap, genCalls *atomic.Int32) []any {
				errKey := NewTypedKey[error]("err-key")
				first := GetOrSetFunc(tm, errKey, func() error { genCalls.Add(1); return nil })
				second := GetOrSetFunc(tm, errKey, func() error { genCalls.Add(1); return errors.New("unexpected") })
				stored, ok := Get(tm, errKey)
				return []any{first, second, stored, ok}
			},
			want:         []any{nil, nil, nil, true},
			wantGenCalls: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tm := NewTypedMap()
			tc.setup(tm)
			var genCalls atomic.Int32

			got := tc.act(tm, &genCalls)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("GetOrSetFunc() mismatch (-want +got):\n%s", diff)
			}
			if genCalls.Load() != tc.wantGenCalls {
				t.Errorf("genFunc call count = %d, want %d", genCalls.Load(), tc.wantGenCalls)
			}
		})
	}
}

// TestGetOrSetFuncReleasesLockOnPanic verifies a panicking generator leaves no entry and unlocks the key.
func TestGetOrSetFuncReleasesLockOnPanic(t *testing.T) {
	tm := NewTypedMap()
	key := NewTypedKey[string]("panic-key")

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		GetOrSetFunc(tm, key, func() string { panic("boom") })
	}()
	_, foundAfterPanic := Get(tm, key)
	gotAfterRecovery := GetOrSetFunc(tm, key, func() string { return "recovered-value" })
	gotStored, foundStored := Get(tm, key)

	if recovered != "boom" {
		t.Errorf("recovered panic = %v, want %q", recovered, "boom")
	}
	if foundAfterPanic {
		t.Errorf("Get() after panicking GetOrSetFunc found = true, want false")
	}
	if gotAfterRecovery != "recovered-value" {
		t.Errorf("GetOrSetFunc() after panic = %q, want %q", gotAfterRecovery, "recovered-value")
	}
	if !foundStored || gotStored != "recovered-value" {
		t.Errorf("Get() after recovery = (%q, %v), want (%q, true)", gotStored, foundStored, "recovered-value")
	}
}

// TestReadonlyTypedMapLiveView verifies ReadonlyTypedMap reflects subsequent source mutations.
func TestReadonlyTypedMapLiveView(t *testing.T) {
	testCases := []struct {
		name   string
		setup  func(tm *TypedMap)
		mutate func(tm *TypedMap)
		want   map[string]string
	}{
		// Shows newly added entries created in the source map after AsReadonly.
		{
			name:   "reflects subsequent set",
			setup:  func(tm *TypedMap) {},
			mutate: func(tm *TypedMap) { Set(tm, StringKey, "added") },
			want:   map[string]string{"string-key": "added"},
		},
		// Shows updated values overwritten in the source map after AsReadonly.
		{
			name:   "reflects subsequent overwrite",
			setup:  func(tm *TypedMap) { Set(tm, StringKey, "initial") },
			mutate: func(tm *TypedMap) { Set(tm, StringKey, "updated") },
			want:   map[string]string{"string-key": "updated"},
		},
		// Stops exposing entries deleted from the source map after AsReadonly.
		{
			name:   "reflects subsequent delete",
			setup:  func(tm *TypedMap) { Set(tm, StringKey, "initial"); Set(tm, NewTypedKey[string]("other"), "kept") },
			mutate: func(tm *TypedMap) { Delete(tm, StringKey) },
			want:   map[string]string{"other": "kept"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tm := NewTypedMap()
			tc.setup(tm)
			ro := tm.AsReadonly()

			tc.mutate(tm)

			if diff := cmp.Diff(tc.want, ToStringMap(ro)); diff != "" {
				t.Errorf("ToStringMap(ro) mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestPerKeyLockIndependence verifies holding one key's write lock does not block reads or writes on other keys.
func TestPerKeyLockIndependence(t *testing.T) {
	tm := NewTypedMap()
	key1, key2, key3 := NewTypedKey[string]("key1"), NewTypedKey[string]("key2"), NewTypedKey[string]("key3")
	entered, release, doneKey1 := make(chan struct{}), make(chan struct{}), make(chan string, 1)

	go func() {
		doneKey1 <- GetOrSetFunc(tm, key1, func() string {
			close(entered)
			<-release
			return "v1"
		})
	}()
	<-entered

	gotKey1BeforeRelease, foundKey1BeforeRelease := Get(tm, key1)
	Set(tm, key2, "v2")
	gotKey2, foundKey2 := Get(tm, key2)
	gotKey3 := GetOrSetFunc(tm, key3, func() string { return "v3" })
	Delete(tm, key2)
	_, foundKey2AfterDelete := Get(tm, key2)
	close(release)
	gotKey1 := <-doneKey1
	gotKey1AfterRelease, foundKey1AfterRelease := Get(tm, key1)

	if foundKey1BeforeRelease || gotKey1BeforeRelease != "" {
		t.Errorf("Get(key1) before release = (%q, %v), want (%q, false)", gotKey1BeforeRelease, foundKey1BeforeRelease, "")
	}
	if !foundKey2 || gotKey2 != "v2" {
		t.Errorf("Get(key2) = (%q, %v), want (%q, true)", gotKey2, foundKey2, "v2")
	}
	if gotKey3 != "v3" {
		t.Errorf("GetOrSetFunc(key3) = %q, want %q", gotKey3, "v3")
	}
	if foundKey2AfterDelete {
		t.Errorf("Get(key2) after Delete found = true, want false")
	}
	if gotKey1 != "v1" || !foundKey1AfterRelease || gotKey1AfterRelease != "v1" {
		t.Errorf("key1 after release = (%q, %q, %v), want (%q, %q, true)", gotKey1, gotKey1AfterRelease, foundKey1AfterRelease, "v1", "v1")
	}
}

// TestSameKeyConcurrentOperations verifies concurrent reads, writes, and deletes on one hot key remain race-free.
func TestSameKeyConcurrentOperations(t *testing.T) {
	workers, iterations := 32, 100
	if testing.Short() {
		workers, iterations = 8, 20
	}
	tm := NewTypedMap()
	sharedKey := NewTypedKey[string]("hot-key")
	errCh := make(chan string, workers*iterations*4)
	var wg sync.WaitGroup

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			exerciseConcurrentSharedKey(tm, sharedKey, iterations, errCh)
		}()
	}
	wg.Wait()

	if len(errCh) > 0 {
		t.Errorf("unexpected concurrent value: %s", <-errCh)
	}
}

func exerciseConcurrentSharedKey(tm *TypedMap, sharedKey TypedKey[string], iterations int, errCh chan<- string) {
	allowedValues := map[string]bool{"from-set": true, "from-gen": true}
	for range iterations {
		Set(tm, sharedKey, "from-set")
		if got, ok := Get(tm, sharedKey); ok && !allowedValues[got] {
			errCh <- fmt.Sprintf("Get() = %q", got)
		}
		if got := GetOrSetFunc(tm, sharedKey, func() string { return "from-gen" }); !allowedValues[got] {
			errCh <- fmt.Sprintf("GetOrSetFunc() = %q", got)
		}
		if keys := tm.Keys(); len(keys) > 1 {
			errCh <- fmt.Sprintf("Keys() = %v", keys)
		}
		if got, ok := Get(tm.Clone(), sharedKey); ok && !allowedValues[got] {
			errCh <- fmt.Sprintf("Clone Get() = %q", got)
		}
		Delete(tm, sharedKey)
	}
}
