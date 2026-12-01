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
	if got != wantKey {
		t.Errorf("KeyToFilter() = %v, want %v", got, wantKey)
	}
}

// TestEnabledFilter_ShouldInclude verifies that EnabledFilter handles absent and present keys according to includeUndefined.
func TestEnabledFilter_ShouldInclude(t *testing.T) {
	key := typedmap.NewTypedKey[bool]("feature-enabled")
	testCases := []struct {
		name             string
		includeUndefined bool
		found            bool
		value            bool
		want             bool
	}{
		// Absent key with includeUndefined false and value false returns false.
		{
			name:             "absent key with includeUndefined false and value false",
			includeUndefined: false,
			found:            false,
			value:            false,
			want:             false,
		},
		// Absent key with includeUndefined false ignores value true and returns false.
		{
			name:             "absent key with includeUndefined false ignores value true",
			includeUndefined: false,
			found:            false,
			value:            true,
			want:             false,
		},
		// Absent key with includeUndefined true ignores value false and returns true.
		{
			name:             "absent key with includeUndefined true ignores value false",
			includeUndefined: true,
			found:            false,
			value:            false,
			want:             true,
		},
		// Absent key with includeUndefined true and value true returns true.
		{
			name:             "absent key with includeUndefined true and value true",
			includeUndefined: true,
			found:            false,
			value:            true,
			want:             true,
		},
		// Present key with stored false and includeUndefined false returns false.
		{
			name:             "present key false with includeUndefined false",
			includeUndefined: false,
			found:            true,
			value:            false,
			want:             false,
		},
		// Present key with stored true and includeUndefined false returns true.
		{
			name:             "present key true with includeUndefined false",
			includeUndefined: false,
			found:            true,
			value:            true,
			want:             true,
		},
		// Present key with stored false ignores includeUndefined true and returns false.
		{
			name:             "present key false ignores includeUndefined true",
			includeUndefined: true,
			found:            true,
			value:            false,
			want:             false,
		},
		// Present key with stored true and includeUndefined true returns true.
		{
			name:             "present key true with includeUndefined true",
			includeUndefined: true,
			found:            true,
			value:            true,
			want:             true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange.
			enabledFilter := NewEnabledFilter(key, tc.includeUndefined)

			// Act.
			got := enabledFilter.ShouldInclude(tc.found, tc.value)

			// Assert.
			if got != tc.want {
				t.Errorf("ShouldInclude(%v, %v) = %v, want %v", tc.found, tc.value, got, tc.want)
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
		items            []string
		includeUndefined bool
		mapsByItem       map[string]*typedmap.ReadonlyTypedMap
		want             []string
		wantMappedItems  []string
	}{
		// Nil item slice returns nil without invoking getMap.
		{
			name:  "nil input returns nil without invoking getMap",
			items: nil,
			want:  nil,
		},
		// Empty non-nil item slice returns nil without invoking getMap.
		{
			name:  "empty input returns nil without invoking getMap",
			items: []string{},
			want:  nil,
		},
		// Items that are false, missing targetKey, or only have an unrelated true key return nil.
		{
			name:  "zero matching items returns nil",
			items: []string{"disabled", "missing", "other-key-true"},
			mapsByItem: map[string]*typedmap.ReadonlyTypedMap{
				"disabled":       newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: false}),
				"missing":        newReadonlyTypedMap[bool](),
				"other-key-true": newReadonlyTypedMap(mapEntry[bool]{key: unrelatedKey, value: true}),
			},
			want:            nil,
			wantMappedItems: []string{"disabled", "missing", "other-key-true"},
		},
		// Matching and undefined items when includeUndefined is true are all returned in original non-sorted order.
		{
			name:             "all matching items preserved in input order",
			items:            []string{"item-c", "item-a", "item-b"},
			includeUndefined: true,
			mapsByItem: map[string]*typedmap.ReadonlyTypedMap{
				"item-c": newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: true}),
				"item-a": newReadonlyTypedMap[bool](),
				"item-b": newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: true}),
			},
			want:            []string{"item-c", "item-a", "item-b"},
			wantMappedItems: []string{"item-c", "item-a", "item-b"},
		},
		// Mixed true, false, and missing items return only true items in original order without mutating input.
		{
			name:  "mixed items include only matches in original order without mutating input",
			items: []string{"item-z", "item-a", "item-m", "item-b"},
			mapsByItem: map[string]*typedmap.ReadonlyTypedMap{
				"item-z": newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: true}),
				"item-a": newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: false}),
				"item-m": newReadonlyTypedMap[bool](),
				"item-b": newReadonlyTypedMap(mapEntry[bool]{key: targetKey, value: true}),
			},
			want:            []string{"item-z", "item-b"},
			wantMappedItems: []string{"item-z", "item-a", "item-m", "item-b"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange.
			enabledFilter := NewEnabledFilter(targetKey, tc.includeUndefined)
			originalItems := slices.Clone(tc.items)
			var gotMappedItems []string
			getMap := func(item string) *typedmap.ReadonlyTypedMap {
				gotMappedItems = append(gotMappedItems, item)
				return tc.mapsByItem[item]
			}

			// Act.
			got := FilterTypedMapCollection(tc.items, getMap, enabledFilter)

			// Assert.
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("FilterTypedMapCollection() mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantMappedItems, gotMappedItems); diff != "" {
				t.Errorf("getMap call sequence mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(originalItems, tc.items); diff != "" {
				t.Errorf("input slice mutated (-want +got):\n%s", diff)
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
