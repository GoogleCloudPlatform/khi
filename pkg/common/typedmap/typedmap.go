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
	"fmt"
	"reflect"
	"sync"
)

var (
	_ ReadableTypedMap = (*TypedMap)(nil)
	_ ReadableTypedMap = (*ReadonlyTypedMap)(nil)
)

// TypedKey represents a key with associated type information.
// The type parameter T indicates what type this key will retrieve.
type TypedKey[T any] struct {
	key string
}

// ReadableTypedMap is an interface for read operations on typed maps.
// Both TypedMap and ReadonlyTypedMap implement this interface.
type ReadableTypedMap interface {
	// load retrieves a value by its string key.
	load(key string) (any, bool)
	// rangeAll iterates over all key-value pairs in the map.
	// This unexported method supports package-level operations such as Merge and ToStringMap without exposing raw untyped iteration to external packages.
	rangeAll(f func(key, value any) bool)
}

// TypedMap is a thread-safe map with type-safe operations.
type TypedMap struct {
	container sync.Map
	lockers   sync.Map
}

// ReadonlyTypedMap provides a live read-only view of a TypedMap.
// Subsequent mutations to the source TypedMap are visible through this view.
type ReadonlyTypedMap struct {
	source *TypedMap
}

// NewTypedKey creates a new typed key with the given string identifier.
func NewTypedKey[T any](key string) TypedKey[T] {
	return TypedKey[T]{key: key}
}

// Key returns the string identifier of this key.
func (k TypedKey[T]) Key() string {
	return k.key
}

// NewTypedMap creates a new empty TypedMap.
func NewTypedMap() *TypedMap {
	return &TypedMap{}
}

// AsReadonly returns a live read-only view of this map that reflects subsequent mutations.
func (m *TypedMap) AsReadonly() *ReadonlyTypedMap {
	return &ReadonlyTypedMap{
		source: m,
	}
}

// Clone creates a new TypedMap containing a shallow copy of all entries.
func (m *TypedMap) Clone() *TypedMap {
	cloned := NewTypedMap()

	m.container.Range(func(key, value any) bool {
		cloned.container.Store(key, value)
		return true
	})

	return cloned
}

// Keys returns all keys in the map as a slice of strings.
func (m *TypedMap) Keys() []string {
	var keys []string
	m.container.Range(func(key, value any) bool {
		if strKey, ok := key.(string); ok {
			keys = append(keys, strKey)
		}
		return true
	})
	return keys
}

// load implements ReadableTypedMap.
func (m *TypedMap) load(key string) (any, bool) {
	return m.container.Load(key)
}

func (m *TypedMap) rangeAll(f func(key, value any) bool) {
	m.container.Range(f)
}

// lockKey acquires the lock for key and returns a release function.
// Per-key locking serializes mutating operations on the same key while allowing reads and writes to distinct keys to proceed concurrently.
func (m *TypedMap) lockKey(key string) func() {
	mutexAny, _ := m.lockers.LoadOrStore(key, &sync.Mutex{})
	mutex := mutexAny.(*sync.Mutex)
	mutex.Lock()
	return func() {
		mutex.Unlock()
	}
}

// Clone creates a new ReadonlyTypedMap backed by a shallow copy of the source map's entries.
func (m *ReadonlyTypedMap) Clone() *ReadonlyTypedMap {
	cloned := m.source.Clone()
	return cloned.AsReadonly()
}

// Keys returns all keys in the map as a slice of strings.
func (m *ReadonlyTypedMap) Keys() []string {
	return m.source.Keys()
}

func (m *ReadonlyTypedMap) load(key string) (any, bool) {
	return m.source.load(key)
}

func (m *ReadonlyTypedMap) rangeAll(f func(key, value any) bool) {
	m.source.rangeAll(f)
}

// Merge combines all key-value pairs from maps into a new ReadonlyTypedMap.
// Later maps overwrite earlier entries with the same key, nil maps are skipped, and input maps are not modified.
func Merge(maps ...ReadableTypedMap) *ReadonlyTypedMap {
	merged := NewTypedMap()
	for _, m := range maps {
		if m == nil {
			continue
		}
		m.rangeAll(func(key, value any) bool {
			merged.container.Store(key, value)
			return true
		})
	}
	return merged.AsReadonly()
}

// Get retrieves a value in a type-safe way from a TypedMap or ReadonlyTypedMap.
// It panics if a stored value for key cannot be asserted to type T.
func Get[T any](m ReadableTypedMap, key TypedKey[T]) (T, bool) {
	var zero T
	rawValue, found := m.load(key.key)
	if !found {
		return zero, false
	}

	if rawValue == nil && any(zero) == nil {
		// An untyped nil stored via an interface TypedKey fails rawValue.(T) even when T is an interface.
		// Only interface types have a nil zero value when boxed into any.
		return zero, true
	}

	typedValue, ok := rawValue.(T)
	if !ok {
		panic(fmt.Sprintf(`expected map value at %s to be convertible to %s, but got %T.
This error rarely happens unless key types are forcibly cast or there is a bug in KHI.
Please report a bug: https://github.com/GoogleCloudPlatform/khi/issues`, key.key, reflect.TypeFor[T](), rawValue))
	}

	return typedValue, true
}

// GetOrDefault retrieves a value or returns defaultValue if not found.
// It works with both TypedMap and ReadonlyTypedMap.
func GetOrDefault[T any](m ReadableTypedMap, key TypedKey[T], defaultValue T) T {
	value, ok := Get(m, key)
	if !ok {
		return defaultValue
	}
	return value
}

// GetOrSetFunc retrieves a value or sets it with the result of genFunc if not found.
// Because genFunc executes while holding the per-key lock, it must not call mutating operations on the same key in m.
func GetOrSetFunc[T any](m *TypedMap, key TypedKey[T], genFunc func() T) T {
	defer m.lockKey(key.key)()
	value, found := Get(m, key)
	if !found {
		value = genFunc()
		m.container.Store(key.key, value)
	}
	return value
}

// Set stores value under key, overwriting any existing value for the same key.
func Set[T any](m *TypedMap, key TypedKey[T], value T) {
	defer m.lockKey(key.key)()
	m.container.Store(key.key, value)
}

// Delete removes the entry associated with key regardless of its stored value type.
func Delete[T any](m *TypedMap, key TypedKey[T]) {
	defer m.lockKey(key.key)()
	m.container.Delete(key.key)
}

// ToStringMap converts all key-value pairs in the map to a string map using fmt.Sprint.
func ToStringMap(m ReadableTypedMap) map[string]string {
	result := make(map[string]string)
	m.rangeAll(func(key, value any) bool {
		if strKey, ok := key.(string); ok {
			result[strKey] = fmt.Sprint(value)
		}
		return true
	})
	return result
}
