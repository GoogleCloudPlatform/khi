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

package filter

import (
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
)

// TypedMapFilter defines a predicate for filtering items by a typed map entry.
// Type parameter T specifies the value type retrieved for KeyToFilter.
type TypedMapFilter[T any] interface {
	// KeyToFilter returns the key to evaluate.
	KeyToFilter() typedmap.TypedKey[T]

	// ShouldInclude reports whether an item passes the filter for a key lookup result.
	// Parameter found indicates whether the key exists, and value holds the entry value (or the zero value of T when found is false).
	ShouldInclude(found bool, value T) bool
}

// EnabledFilter filters items by a boolean typed map key, using a configured fallback when the key is absent.
type EnabledFilter struct {
	key              typedmap.TypedKey[bool]
	includeUndefined bool
}

// FilterTypedMapCollection returns items matching the given typed map filter while preserving input order.
// Type parameter TItem is the element type of items, and TValue is the value type evaluated by filter.
func FilterTypedMapCollection[TItem any, TValue any](
	items []TItem,
	getMap func(TItem) *typedmap.ReadonlyTypedMap,
	filter TypedMapFilter[TValue],
) []TItem {
	var result []TItem

	for _, item := range items {
		typedMap := getMap(item)
		key := filter.KeyToFilter()
		value, exist := typedmap.Get(typedMap, key)

		if filter.ShouldInclude(exist, value) {
			result = append(result, item)
		}
	}

	return result
}

// NewEnabledFilter creates a boolean filter for key that includes items with a missing key when includeUndefined is true.
func NewEnabledFilter(key typedmap.TypedKey[bool], includeUndefined bool) TypedMapFilter[bool] {
	return &EnabledFilter{
		key:              key,
		includeUndefined: includeUndefined,
	}
}

// KeyToFilter returns the boolean key evaluated by this filter.
func (f *EnabledFilter) KeyToFilter() typedmap.TypedKey[bool] {
	return f.key
}

// ShouldInclude returns value when found is true, or the configured fallback for missing keys when found is false.
func (f *EnabledFilter) ShouldInclude(found bool, value bool) bool {
	if !found {
		return f.includeUndefined
	}
	return value
}
