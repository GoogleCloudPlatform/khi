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

package filter

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
)

type labeledRecord struct {
	Name     string
	Priority int
}

type lookupCall struct {
	Found bool
	Value string
}

type spyStringFilter struct {
	key   typedmap.TypedKey[string]
	match string
	calls []lookupCall
}

type mapEntry[T any] struct {
	key   typedmap.TypedKey[T]
	value T
}

// TestNewEnabledFilter_KeyToFilter verifies that NewEnabledFilter retains a non-empty typed key and returns it unchanged from KeyToFilter.
func TestNewEnabledFilter_KeyToFilter(t *testing.T) {
	// Arrange.
	wantKey := typedmap.NewTypedKey[bool]("feature-enabled")
	enabledFilter := NewEnabledFilter(wantKey, false)

	// Act.
	got := enabledFilter.KeyToFilter()

	// Assert.
	if got.Key() != wantKey.Key() {
		t.Errorf("KeyToFilter().Key() = %q, want %q", got.Key(), wantKey.Key())
	}
}

// TestEnabledFilter_ShouldInclude verifies that EnabledFilter handles absent and present keys according to includeUndefined.
func TestEnabledFilter_ShouldInclude(t *testing.T) {
	key := typedmap.NewTypedKey[bool]("feature-enabled")
	type shouldIncludeInput struct {
		includeUndefined bool
		found            bool
		value            bool
	}
	testCases := []struct {
		name   string
		inputs []shouldIncludeInput
		want   []bool
	}{
		// Absent keys ignore the passed value and return includeUndefined across all four combinations.
		{
			name: "absent key uses includeUndefined fallback",
			inputs: []shouldIncludeInput{
				{includeUndefined: false, found: false, value: false},
				{includeUndefined: false, found: false, value: true},
				{includeUndefined: true, found: false, value: false},
				{includeUndefined: true, found: false, value: true},
			},
			want: []bool{false, false, true, true},
		},
		// Present keys ignore includeUndefined and return the stored value across all four combinations.
		{
			name: "present key uses stored value regardless of includeUndefined",
			inputs: []shouldIncludeInput{
				{includeUndefined: false, found: true, value: false},
				{includeUndefined: false, found: true, value: true},
				{includeUndefined: true, found: true, value: false},
				{includeUndefined: true, found: true, value: true},
			},
			want: []bool{false, true, false, true},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange.
			got := make([]bool, 0, len(tc.inputs))

			// Act.
			for _, input := range tc.inputs {
				enabledFilter := NewEnabledFilter(key, input.includeUndefined)
				got = append(got, enabledFilter.ShouldInclude(input.found, input.value))
			}

			// Assert.
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ShouldInclude() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestFilterTypedMapCollection verifies that FilterTypedMapCollection filters items using EnabledFilter, handles empty inputs, preserves order, and leaves inputs unmodified.
func TestFilterTypedMapCollection(t *testing.T) {
	targetKey := typedmap.NewTypedKey[bool]("enabled")
	unrelatedKey := typedmap.NewTypedKey[bool]("unrelated")

	testCases := []struct {
		name             string
		itemBatches      [][]string
		includeUndefined bool
		mapsByItem       map[string]*typedmap.ReadonlyTypedMap
		want             [][]string
		wantMappedItems  []string
	}{
		// Nil and empty item slices return nil without invoking getMap.
		{
			name:        "nil and empty inputs return nil without invoking getMap",
			itemBatches: [][]string{nil, {}},
			want:        [][]string{nil, nil},
		},
		// Items that are false, missing targetKey, or only have an unrelated true key return nil.
		{
			name:        "zero matching items returns nil",
			itemBatches: [][]string{{"disabled", "missing", "other-key-true"}},
			mapsByItem: map[string]*typedmap.ReadonlyTypedMap{
				"disabled":       newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: false}),
				"missing":        newReadonlyTypedMap[bool](),
				"other-key-true": newReadonlyTypedMap(mapEntry[bool]{key: unrelatedKey, value: true}),
			},
			want:            [][]string{nil},
			wantMappedItems: []string{"disabled", "missing", "other-key-true"},
		},
		// Matching and undefined items when includeUndefined is true are all returned in original non-sorted order.
		{
			name:             "all matching items preserved in input order",
			itemBatches:      [][]string{{"item-c", "item-a", "item-b"}},
			includeUndefined: true,
			mapsByItem: map[string]*typedmap.ReadonlyTypedMap{
				"item-c": newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: true}),
				"item-a": newReadonlyTypedMap[bool](),
				"item-b": newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: true}),
			},
			want:            [][]string{{"item-c", "item-a", "item-b"}},
			wantMappedItems: []string{"item-c", "item-a", "item-b"},
		},
		// Mixed true, false, and missing items return only true items in original order without mutating input.
		{
			name:        "mixed items include only matches in original order without mutating input",
			itemBatches: [][]string{{"item-z", "item-a", "item-m", "item-b"}},
			mapsByItem: map[string]*typedmap.ReadonlyTypedMap{
				"item-z": newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: true}),
				"item-a": newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: false}),
				"item-m": newReadonlyTypedMap[bool](),
				"item-b": newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: true}),
			},
			want:            [][]string{{"item-z", "item-b"}},
			wantMappedItems: []string{"item-z", "item-a", "item-m", "item-b"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange.
			enabledFilter := NewEnabledFilter(targetKey, tc.includeUndefined)
			originalBatches := make([][]string, len(tc.itemBatches))
			for idx, batch := range tc.itemBatches {
				originalBatches[idx] = slices.Clone(batch)
			}
			var gotMappedItems []string
			getMap := func(item string) *typedmap.ReadonlyTypedMap {
				gotMappedItems = append(gotMappedItems, item)
				return tc.mapsByItem[item]
			}

			// Act.
			got := make([][]string, 0, len(tc.itemBatches))
			for _, batch := range tc.itemBatches {
				got = append(got, FilterTypedMapCollection(batch, getMap, enabledFilter))
			}

			// Assert.
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("FilterTypedMapCollection() mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantMappedItems, gotMappedItems); diff != "" {
				t.Errorf("getMap call sequence mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(originalBatches, tc.itemBatches); diff != "" {
				t.Errorf("input slices mutated (-want +got):\n%s", diff)
			}
		})
	}
}

// TestFilterTypedMapCollection_CustomFilter verifies that FilterTypedMapCollection passes exact key presence and zero values to a custom non-boolean TypedMapFilter in input order.
func TestFilterTypedMapCollection_CustomFilter(t *testing.T) {
	// Arrange.
	envKey := typedmap.NewTypedKey[string]("env")
	items := []labeledRecord{
		{Name: "unset", Priority: 3},
		{Name: "empty", Priority: 1},
		{Name: "prod-primary", Priority: 4},
		{Name: "dev-canary", Priority: 2},
	}
	mapsByName := map[string]*typedmap.ReadonlyTypedMap{
		"unset":        newReadonlyTypedMap[string](),
		"empty":        newReadonlyTypedMap(mapEntry[string]{key: envKey, value: ""}),
		"prod-primary": newReadonlyTypedMap(mapEntry[string]{key: envKey, value: "prod"}),
		"dev-canary":   newReadonlyTypedMap(mapEntry[string]{key: envKey, value: "dev"}),
	}
	customFilter := &spyStringFilter{
		key:   envKey,
		match: "prod",
	}
	var gotMappedNames []string
	getMap := func(record labeledRecord) *typedmap.ReadonlyTypedMap {
		gotMappedNames = append(gotMappedNames, record.Name)
		return mapsByName[record.Name]
	}

	want := []labeledRecord{
		{Name: "prod-primary", Priority: 4},
	}
	wantCalls := []lookupCall{
		{Found: false, Value: ""},
		{Found: true, Value: ""},
		{Found: true, Value: "prod"},
		{Found: true, Value: "dev"},
	}
	wantMappedNames := []string{"unset", "empty", "prod-primary", "dev-canary"}

	// Act.
	got := FilterTypedMapCollection(items, getMap, customFilter)

	// Assert.
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("FilterTypedMapCollection() mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantCalls, customFilter.calls); diff != "" {
		t.Errorf("ShouldInclude() calls mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantMappedNames, gotMappedNames); diff != "" {
		t.Errorf("getMap call sequence mismatch (-want +got):\n%s", diff)
	}
}

func (s *spyStringFilter) KeyToFilter() typedmap.TypedKey[string] {
	return s.key
}

func (s *spyStringFilter) ShouldInclude(found bool, value string) bool {
	s.calls = append(s.calls, lookupCall{
		Found: found,
		Value: value,
	})
	return found && value == s.match
}

func newReadonlyTypedMap[T any](entries ...mapEntry[T]) *typedmap.ReadonlyTypedMap {
	backingMap := typedmap.NewTypedMap()
	for _, entry := range entries {
		typedmap.Set(backingMap, entry.key, entry.value)
	}
	return backingMap.AsReadonly()
}
