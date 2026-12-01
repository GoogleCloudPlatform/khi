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

// Package typeddict provides a generic, concurrent, type-safe dictionary.
// It acts as a wrapper around sync.Map to enforce that all values are of a specific type,
// preventing runtime type errors.
package typeddict

import (
	"fmt"
	"sync"
)

// TypedDict is a generic, concurrent, type-safe dictionary.
// It stores values in a sync.Map and serializes write operations per key with reference-counted mutexes.
// Its zero value is ready for use without calling NewTypedDict.
type TypedDict[T any] struct {
	container sync.Map
	lockMu    sync.Mutex
	keyLocks  map[string]*keyLock
}

type keyLock struct {
	mu   sync.Mutex
	refs int
}

// NewTypedDict creates and returns a new, empty TypedDict.
func NewTypedDict[T any]() *TypedDict[T] {
	return &TypedDict[T]{
		keyLocks: make(map[string]*keyLock),
	}
}

// Keys returns all keys in the dictionary as a slice of strings.
func (dict *TypedDict[T]) Keys() []string {
	keys := []string{}
	dict.container.Range(func(key, _ any) bool {
		keys = append(keys, key.(string))
		return true
	})
	return keys
}

func (dict *TypedDict[T]) lockKey(key string) func() {
	dict.lockMu.Lock()
	if dict.keyLocks == nil {
		dict.keyLocks = make(map[string]*keyLock)
	}
	lock, exists := dict.keyLocks[key]
	if !exists {
		lock = &keyLock{}
		dict.keyLocks[key] = lock
	}
	lock.refs++
	dict.lockMu.Unlock()

	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()

		dict.lockMu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(dict.keyLocks, key)
		}
		dict.lockMu.Unlock()
	}
}

// Get retrieves a value from the dictionary for the given key.
// It returns the value and true if the key is found, otherwise it returns the zero value of type T and false.
// It panics if the stored value is not of the expected type T, which indicates a bug or misuse.
func Get[T any](dict *TypedDict[T], key string) (T, bool) {
	var zero T
	value, ok := dict.container.Load(key)
	if !ok {
		return zero, false
	}
	if value == nil {
		return zero, true
	}
	typed, ok := value.(T)
	if !ok {
		panic(fmt.Sprintf("expected dict value at %s to be convertible to %T, but got %T.\nThis error indicates an internal type mismatch in KHI.\nPlease report a bug: https://github.com/GoogleCloudPlatform/khi/issues", key, zero, value))
	}
	return typed, true
}

// GetOrDefault retrieves a value for a key, or returns the provided default value if the key is not found.
func GetOrDefault[T any](dict *TypedDict[T], key string, defaultValue T) T {
	value, ok := Get(dict, key)
	if !ok {
		return defaultValue
	}
	return value
}

// GetOrSetFunc retrieves the value for a key or atomically generates and stores one if missing.
// It holds a per-key lock while checking, invoking genFunc, and storing the generated value.
func GetOrSetFunc[T any](dict *TypedDict[T], key string, genFunc func() T) T {
	defer dict.lockKey(key)()
	value, found := Get(dict, key)
	if !found {
		value = genFunc()
		dict.container.Store(key, value)
	}
	return value
}

// Set stores a key-value pair in the dictionary.
// If the key already exists, its value is overwritten.
func Set[T any](dict *TypedDict[T], key string, value T) {
	defer dict.lockKey(key)()
	dict.container.Store(key, value)
}

// Delete removes the key-value pair associated with the given key from the dictionary.
func Delete[T any](dict *TypedDict[T], key string) {
	defer dict.lockKey(key)()
	dict.container.Delete(key)
}
