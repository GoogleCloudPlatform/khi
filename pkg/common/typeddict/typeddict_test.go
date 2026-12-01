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

// TestTypedDict_Concurrent verifies concurrent dictionary operations, shared-key contention, atomic GetOrSetFunc coalescing, and key-lock cleanup.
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
	if gotLocks := len(dict.keyLocks); gotLocks != 0 {
		t.Errorf("len(dict.keyLocks) = %d, want 0", gotLocks)
	}
}

// TestTypedDict_ZeroValue verifies that a zero-value TypedDict is ready for all operations without calling NewTypedDict.
func TestTypedDict_ZeroValue(t *testing.T) {
	t.Parallel()
	type result struct {
		value   string
		found   bool
		keys    []string
		genCall int
	}
	testCases := []struct {
		name string
		act  func(dict *TypedDict[string]) result
		want result
	}{
		// Calling Keys on a zero-value dictionary returns an empty non-nil slice.
		{
			name: "keys on zero value",
			act: func(dict *TypedDict[string]) result {
				return result{keys: dict.Keys()}
			},
			want: result{keys: []string{}},
		},
		// Calling Get on a zero-value dictionary returns the zero value and false.
		{
			name: "get on zero value",
			act: func(dict *TypedDict[string]) result {
				got, ok := Get(dict, "missing")
				return result{value: got, found: ok}
			},
			want: result{value: "", found: false},
		},
		// Calling GetOrDefault on a zero-value dictionary returns the provided default value.
		{
			name: "get or default on zero value",
			act: func(dict *TypedDict[string]) result {
				return result{value: GetOrDefault(dict, "missing", "fallback")}
			},
			want: result{value: "fallback"},
		},
		// Calling Set on a zero-value dictionary lazily initializes keyLocks and stores the entry.
		{
			name: "set on zero value",
			act: func(dict *TypedDict[string]) result {
				Set(dict, "k", "v")
				got, ok := Get(dict, "k")
				return result{value: got, found: ok, keys: dict.Keys()}
			},
			want: result{value: "v", found: true, keys: []string{"k"}},
		},
		// Calling GetOrSetFunc on a zero-value dictionary lazily initializes keyLocks and generates the entry.
		{
			name: "get or set func on zero value",
			act: func(dict *TypedDict[string]) result {
				var calls int
				got := GetOrSetFunc(dict, "k", func() string {
					calls++
					return "generated"
				})
				stored, ok := Get(dict, "k")
				return result{value: got + ":" + stored, found: ok, genCall: calls}
			},
			want: result{value: "generated:generated", found: true, genCall: 1},
		},
		// Calling Delete on a zero-value dictionary lazily initializes keyLocks and leaves the dictionary empty.
		{
			name: "delete on zero value",
			act: func(dict *TypedDict[string]) result {
				Delete(dict, "missing")
				return result{keys: dict.Keys()}
			},
			want: result{keys: []string{}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dict := &TypedDict[string]{}

			got := tc.act(dict)

			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(result{})); diff != "" {
				t.Errorf("zero-value operation mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestTypedDict_InterfaceNilValues verifies storing and retrieving untyped nil and typed-nil interface values without panicking.
func TestTypedDict_InterfaceNilValues(t *testing.T) {
	t.Parallel()
	defaultErr := errors.New("default error")
	errorCases := []struct {
		name            string
		setup           func(dict *TypedDict[error])
		act             func(dict *TypedDict[error]) (error, bool, int)
		wantErr         error
		wantFound       bool
		wantGenCalls    int
		wantTypedNilErr bool
	}{
		// Storing untyped nil via Set and reading via Get returns (nil, true) without panicking.
		{
			name: "error set nil then get",
			setup: func(dict *TypedDict[error]) {
				Set[error](dict, "nil_key", nil)
			},
			act: func(dict *TypedDict[error]) (error, bool, int) {
				got, ok := Get(dict, "nil_key")
				return got, ok, 0
			},
			wantErr:   nil,
			wantFound: true,
		},
		// Storing untyped nil via GetOrSetFunc returns nil and persists the key as present.
		{
			name:  "error get or set func nil",
			setup: func(_ *TypedDict[error]) {},
			act: func(dict *TypedDict[error]) (error, bool, int) {
				var calls int
				generated := GetOrSetFunc(dict, "nil_key", func() error {
					calls++
					return nil
				})
				got, ok := Get(dict, "nil_key")
				return errors.Join(generated, got), ok, calls
			},
			wantErr:      nil,
			wantFound:    true,
			wantGenCalls: 1,
		},
		// Calling GetOrDefault when untyped nil is stored returns nil instead of defaultValue.
		{
			name: "error get or default with stored nil",
			setup: func(dict *TypedDict[error]) {
				Set[error](dict, "nil_key", nil)
			},
			act: func(dict *TypedDict[error]) (error, bool, int) {
				return GetOrDefault(dict, "nil_key", defaultErr), true, 0
			},
			wantErr:   nil,
			wantFound: true,
		},
		// Calling GetOrSetFunc when untyped nil is already stored returns nil without re-invoking genFunc.
		{
			name: "error get or set func skips genFunc when nil is stored",
			setup: func(dict *TypedDict[error]) {
				Set[error](dict, "nil_key", nil)
			},
			act: func(dict *TypedDict[error]) (error, bool, int) {
				var calls int
				got := GetOrSetFunc(dict, "nil_key", func() error {
					calls++
					return defaultErr
				})
				return got, true, calls
			},
			wantErr:      nil,
			wantFound:    true,
			wantGenCalls: 0,
		},
		// Storing a typed-nil *strconv.NumError as error preserves its non-nil interface wrapper.
		{
			name: "error preserves typed nil",
			setup: func(dict *TypedDict[error]) {
				var typedNil *strconv.NumError
				Set[error](dict, "typed_nil", typedNil)
			},
			act: func(dict *TypedDict[error]) (error, bool, int) {
				got, ok := Get(dict, "typed_nil")
				return got, ok, 0
			},
			wantFound:       true,
			wantTypedNilErr: true,
		},
	}

	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dict := NewTypedDict[error]()
			tc.setup(dict)

			gotErr, gotFound, gotGenCalls := tc.act(dict)

			if gotFound != tc.wantFound {
				t.Errorf("found = %v, want %v", gotFound, tc.wantFound)
			}
			if gotGenCalls != tc.wantGenCalls {
				t.Errorf("genFunc calls = %d, want %d", gotGenCalls, tc.wantGenCalls)
			}
			if tc.wantTypedNilErr {
				var ptr *strconv.NumError
				if gotErr == nil || !errors.As(gotErr, &ptr) || ptr != nil {
					t.Errorf("got error %#v, want typed nil (*strconv.NumError)(nil)", gotErr)
				}
				return
			}
			if !errors.Is(gotErr, tc.wantErr) {
				t.Errorf("got error %v, want %v", gotErr, tc.wantErr)
			}
		})
	}

	anyCases := []struct {
		name      string
		setup     func(dict *TypedDict[any])
		act       func(dict *TypedDict[any]) (any, bool)
		wantValue any
		wantFound bool
	}{
		// Storing untyped nil in TypedDict[any] and reading via Get returns (nil, true) without panicking.
		{
			name: "any set nil then get",
			setup: func(dict *TypedDict[any]) {
				Set[any](dict, "nil_key", nil)
			},
			act: func(dict *TypedDict[any]) (any, bool) {
				return Get(dict, "nil_key")
			},
			wantValue: nil,
			wantFound: true,
		},
		// Calling GetOrDefault on TypedDict[any] with a stored untyped nil returns nil instead of defaultValue.
		{
			name: "any get or default with stored nil",
			setup: func(dict *TypedDict[any]) {
				Set[any](dict, "nil_key", nil)
			},
			act: func(dict *TypedDict[any]) (any, bool) {
				return GetOrDefault[any](dict, "nil_key", "default"), true
			},
			wantValue: nil,
			wantFound: true,
		},
	}

	for _, tc := range anyCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dict := NewTypedDict[any]()
			tc.setup(dict)

			gotVal, gotFound := tc.act(dict)

			if gotFound != tc.wantFound {
				t.Errorf("found = %v, want %v", gotFound, tc.wantFound)
			}
			if gotVal != tc.wantValue {
				t.Errorf("got value %#v, want %#v", gotVal, tc.wantValue)
			}
		})
	}
}

// TestTypedDict_KeyLockLifecycle verifies per-key lock acquisition, reclamation, and panic cleanup.
func TestTypedDict_KeyLockLifecycle(t *testing.T) {
	t.Parallel()

	// Acquiring locks via Set, GetOrSetFunc, and Delete (including missing keys) reclaims all keyLocks entries once idle.
	t.Run("acquires and reclaims keyLocks across mutations and missing-key deletes", func(t *testing.T) {
		t.Parallel()
		dict := NewTypedDict[int]()
		var activeLocksDuringGen int

		Set(dict, "a", 1)
		GetOrSetFunc(dict, "b", func() int {
			activeLocksDuringGen = len(dict.keyLocks)
			return 2
		})
		Delete(dict, "a")
		Delete(dict, "missing")

		if activeLocksDuringGen != 1 {
			t.Errorf("len(dict.keyLocks) during GetOrSetFunc = %d, want 1", activeLocksDuringGen)
		}
		if gotLocks := len(dict.keyLocks); gotLocks != 0 {
			t.Errorf("len(dict.keyLocks) = %d, want 0", gotLocks)
		}
		if got, ok := Get(dict, "b"); !ok || got != 2 {
			t.Errorf("Get(%q) = (%d, %v), want (2, true)", "b", got, ok)
		}
	})

	// Panicking inside genFunc releases the per-key lock and reclaims its keyLocks entry so subsequent calls succeed.
	t.Run("releases lock and cleans up keyLocks when genFunc panics", func(t *testing.T) {
		t.Parallel()
		dict := NewTypedDict[int]()
		var recovered any
		var retryCalls int

		func() {
			defer func() {
				recovered = recover()
			}()
			GetOrSetFunc(dict, "panic_key", func() int {
				panic("boom")
			})
		}()
		got := GetOrSetFunc(dict, "panic_key", func() int {
			retryCalls++
			return 7
		})

		if recovered != "boom" {
			t.Errorf("recovered panic = %v, want %q", recovered, "boom")
		}
		if retryCalls != 1 {
			t.Errorf("retry genFunc calls = %d, want 1", retryCalls)
		}
		if got != 7 {
			t.Errorf("GetOrSetFunc() after panic = %d, want 7", got)
		}
		if gotLocks := len(dict.keyLocks); gotLocks != 0 {
			t.Errorf("len(dict.keyLocks) = %d, want 0", gotLocks)
		}
	})
}

// TestTypedDict_DistinctKeysConcurrent verifies operations on distinct keys proceed concurrently without blocking on another key's GetOrSetFunc.
func TestTypedDict_DistinctKeysConcurrent(t *testing.T) {
	t.Parallel()
	dict := NewTypedDict[int]()
	enteredGenCh := make(chan struct{})
	releaseGenCh := make(chan struct{})
	keyADoneCh := make(chan int, 1)
	type distinctKeyOutcome struct {
		gotB               int
		okB                bool
		gotOrSetC          int
		activeLocksDuringC int
		okBAfter           bool
		gotC               int
		okCAfter           bool
	}
	outcomeCh := make(chan distinctKeyOutcome, 1)

	go func() {
		keyADoneCh <- GetOrSetFunc(dict, "keyA", func() int {
			close(enteredGenCh)
			<-releaseGenCh
			return 100
		})
	}()
	<-enteredGenCh
	go func() {
		Set(dict, "keyB", 200)
		gotB, okB := Get(dict, "keyB")
		var activeLocksDuringC int
		gotOrSetC := GetOrSetFunc(dict, "keyC", func() int {
			dict.lockMu.Lock()
			activeLocksDuringC = len(dict.keyLocks)
			dict.lockMu.Unlock()
			return 300
		})
		Delete(dict, "keyB")
		_, okBAfter := Get(dict, "keyB")
		gotC, okCAfter := Get(dict, "keyC")
		outcomeCh <- distinctKeyOutcome{
			gotB:               gotB,
			okB:                okB,
			gotOrSetC:          gotOrSetC,
			activeLocksDuringC: activeLocksDuringC,
			okBAfter:           okBAfter,
			gotC:               gotC,
			okCAfter:           okCAfter,
		}
	}()
	gotOutcome := <-outcomeCh
	close(releaseGenCh)
	gotA := <-keyADoneCh

	wantOutcome := distinctKeyOutcome{
		gotB:               200,
		okB:                true,
		gotOrSetC:          300,
		activeLocksDuringC: 2,
		okBAfter:           false,
		gotC:               300,
		okCAfter:           true,
	}
	if gotA != 100 {
		t.Errorf("GetOrSetFunc(keyA) = %d, want 100", gotA)
	}
	if diff := cmp.Diff(wantOutcome, gotOutcome, cmp.AllowUnexported(distinctKeyOutcome{})); diff != "" {
		t.Errorf("distinct-key concurrent outcome mismatch (-want +got):\n%s", diff)
	}
	if gotLocks := len(dict.keyLocks); gotLocks != 0 {
		t.Errorf("len(dict.keyLocks) = %d, want 0", gotLocks)
	}
}

// TestTypedDict_OperationBoundaries verifies edge cases and zero-value semantics across dictionary operations.
func TestTypedDict_OperationBoundaries(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name         string
		act          func() (int, string, bool, int, []string)
		wantInt      int
		wantStr      string
		wantFound    bool
		wantGenCalls int
		wantKeys     []string
	}{
		// Reading a missing key via Get returns the zero value and false.
		{
			name: "get missing key returns zero and false",
			act: func() (int, string, bool, int, []string) {
				dict := NewTypedDict[int]()

				got, ok := Get(dict, "missing")
				return got, "", ok, 0, dict.Keys()
			},
			wantInt:      0,
			wantFound:    false,
			wantGenCalls: 0,
			wantKeys:     []string{},
		},
		// Calling Set on an existing key overwrites its previously stored value.
		{
			name: "set overwrites existing key",
			act: func() (int, string, bool, int, []string) {
				dict := NewTypedDict[int]()
				Set(dict, "k", 1)

				Set(dict, "k", 2)
				got, ok := Get(dict, "k")
				return got, "", ok, 0, dict.Keys()
			},
			wantInt:      2,
			wantFound:    true,
			wantGenCalls: 0,
			wantKeys:     []string{"k"},
		},
		// Deleting a missing key leaves existing keys intact.
		{
			name: "delete missing key leaves existing keys intact",
			act: func() (int, string, bool, int, []string) {
				dict := NewTypedDict[int]()
				Set(dict, "keep", 10)

				Delete(dict, "missing")
				got, ok := Get(dict, "keep")
				return got, "", ok, 0, dict.Keys()
			},
			wantInt:      10,
			wantFound:    true,
			wantGenCalls: 0,
			wantKeys:     []string{"keep"},
		},
		// Calling GetOrDefault when an empty string is stored returns "" instead of defaultValue.
		{
			name: "get or default returns stored empty string",
			act: func() (int, string, bool, int, []string) {
				dict := NewTypedDict[string]()
				Set(dict, "empty", "")

				got := GetOrDefault(dict, "empty", "default")
				return 0, got, true, 0, dict.Keys()
			},
			wantStr:      "",
			wantFound:    true,
			wantGenCalls: 0,
			wantKeys:     []string{"empty"},
		},
		// Calling GetOrSetFunc when zero integer is stored returns 0 without invoking genFunc.
		{
			name: "get or set func skips genFunc for stored zero value",
			act: func() (int, string, bool, int, []string) {
				dict := NewTypedDict[int]()
				Set(dict, "zero", 0)
				var calls int

				got := GetOrSetFunc(dict, "zero", func() int {
					calls++
					return 99
				})
				return got, "", true, calls, dict.Keys()
			},
			wantInt:      0,
			wantFound:    true,
			wantGenCalls: 0,
			wantKeys:     []string{"zero"},
		},
		// Calling GetOrSetFunc after Delete re-invokes genFunc and stores the newly generated value.
		{
			name: "get or set func re-invokes genFunc after delete",
			act: func() (int, string, bool, int, []string) {
				dict := NewTypedDict[int]()
				Set(dict, "k", 1)
				Delete(dict, "k")
				var calls int

				got := GetOrSetFunc(dict, "k", func() int {
					calls++
					return 55
				})
				return got, "", true, calls, dict.Keys()
			},
			wantInt:      55,
			wantFound:    true,
			wantGenCalls: 1,
			wantKeys:     []string{"k"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			gotInt, gotStr, gotFound, gotGenCalls, gotKeys := tc.act()

			if gotInt != tc.wantInt {
				t.Errorf("int value = %d, want %d", gotInt, tc.wantInt)
			}
			if gotStr != tc.wantStr {
				t.Errorf("string value = %q, want %q", gotStr, tc.wantStr)
			}
			if gotFound != tc.wantFound {
				t.Errorf("found = %v, want %v", gotFound, tc.wantFound)
			}
			if gotGenCalls != tc.wantGenCalls {
				t.Errorf("genFunc calls = %d, want %d", gotGenCalls, tc.wantGenCalls)
			}
			if diff := cmp.Diff(tc.wantKeys, gotKeys, cmpopts.SortSlices(strings.Compare)); diff != "" {
				t.Errorf("Keys() mismatch (-want +got):\n%s", diff)
			}
		})
	}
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
