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
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
)

type lookupCall struct {
	Found bool
	Value string
}

type spyStringFilter struct {
	key   typedmap.TypedKey[string]
	match string
	calls []lookupCall
}

// TestNewEnabledFilter_KeyToFilter verifies that KeyToFilter returns the configured typed key unchanged.
func TestNewEnabledFilter_KeyToFilter(t *testing.T) {
	wantKey := typedmap.NewTypedKey[bool]("feature-enabled")
	enabledFilter := NewEnabledFilter(wantKey, false)

	got := enabledFilter.KeyToFilter()

	if got != wantKey {
		t.Errorf("KeyToFilter() = %v, want %v", got, wantKey)
	}
}

// TestEnabledFilter_ShouldInclude verifies that EnabledFilter returns the stored value when present and falls back to includeUndefined when absent.
func TestEnabledFilter_ShouldInclude(t *testing.T) {
	key := typedmap.NewTypedKey[bool]("feature-enabled")
	testCases := []struct {
		name             string
		includeUndefined bool
		found            bool
		value            bool
		want             bool
	}{
		// Excludes an item when the key is absent and includeUndefined is false, ignoring the passed value.
		{name: "absent excludes", includeUndefined: false, found: false, value: true, want: false},
		// Includes an item when the key is absent and includeUndefined is true, ignoring the passed value.
		{name: "absent includes", includeUndefined: true, found: false, value: false, want: true},
		// Excludes an item when the key is present with false, even if includeUndefined is true.
		{name: "present false", includeUndefined: true, found: true, value: false, want: false},
		// Includes an item when the key is present with true, even if includeUndefined is false.
		{name: "present true", includeUndefined: false, found: true, value: true, want: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			enabledFilter := NewEnabledFilter(key, tc.includeUndefined)

			got := enabledFilter.ShouldInclude(tc.found, tc.value)

			if got != tc.want {
				t.Errorf("ShouldInclude(%v, %v) = %v, want %v", tc.found, tc.value, got, tc.want)
			}
		})
	}
}

// TestFilterTypedMapCollection verifies that FilterTypedMapCollection filters items with EnabledFilter and preserves input order.
func TestFilterTypedMapCollection(t *testing.T) {
	targetKey := typedmap.NewTypedKey[bool]("enabled")
	unrelatedKey := typedmap.NewTypedKey[bool]("unrelated")
	mapsByItem := map[string]*typedmap.ReadonlyTypedMap{
		"true-z":  newReadonlyMapWith(targetKey, true),
		"true-b":  newReadonlyMapWith(targetKey, true),
		"false":   newReadonlyMapWith(targetKey, false),
		"missing": typedmap.NewTypedMap().AsReadonly(),
		"other":   newReadonlyMapWith(unrelatedKey, true),
	}
	getMap := func(item string) *typedmap.ReadonlyTypedMap { return mapsByItem[item] }

	testCases := []struct {
		name             string
		items            []string
		includeUndefined bool
		want             []string
	}{
		// Returns nil when given an empty slice.
		{name: "empty input", items: []string{}, want: nil},
		// Returns nil when items are false, missing targetKey, or only set an unrelated key.
		{name: "zero matches", items: []string{"false", "missing", "other"}, want: nil},
		// Returns true and missing items in original non-sorted order when includeUndefined is true.
		{name: "include undefined", items: []string{"true-z", "missing", "true-b"}, includeUndefined: true, want: []string{"true-z", "missing", "true-b"}},
		// Returns only true items in original non-sorted order when true, false, and missing items are mixed.
		{name: "mixed matches", items: []string{"true-z", "false", "missing", "true-b"}, want: []string{"true-z", "true-b"}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			enabledFilter := NewEnabledFilter(targetKey, tc.includeUndefined)

			got := FilterTypedMapCollection(tc.items, getMap, enabledFilter)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("FilterTypedMapCollection() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestFilterTypedMapCollection_CustomFilter verifies that FilterTypedMapCollection filters by a custom string TypedMapFilter and passes exact key presence and values.
func TestFilterTypedMapCollection_CustomFilter(t *testing.T) {
	envKey := typedmap.NewTypedKey[string]("env")
	items := []string{"unset", "empty", "prod-primary", "dev-canary"}
	mapsByItem := map[string]*typedmap.ReadonlyTypedMap{
		"unset":        typedmap.NewTypedMap().AsReadonly(),
		"empty":        newReadonlyMapWith(envKey, ""),
		"prod-primary": newReadonlyMapWith(envKey, "prod"),
		"dev-canary":   newReadonlyMapWith(envKey, "dev"),
	}
	customFilter := &spyStringFilter{key: envKey, match: "prod"}
	getMap := func(item string) *typedmap.ReadonlyTypedMap { return mapsByItem[item] }

	got := FilterTypedMapCollection(items, getMap, customFilter)

	if diff := cmp.Diff([]string{"prod-primary"}, got); diff != "" {
		t.Errorf("FilterTypedMapCollection() mismatch (-want +got):\n%s", diff)
	}
	wantCalls := []lookupCall{
		{Found: false, Value: ""},
		{Found: true, Value: ""},
		{Found: true, Value: "prod"},
		{Found: true, Value: "dev"},
	}
	if diff := cmp.Diff(wantCalls, customFilter.calls); diff != "" {
		t.Errorf("ShouldInclude() calls mismatch (-want +got):\n%s", diff)
	}
}

func (s *spyStringFilter) KeyToFilter() typedmap.TypedKey[string] {
	return s.key
}

func (s *spyStringFilter) ShouldInclude(found bool, value string) bool {
	s.calls = append(s.calls, lookupCall{Found: found, Value: value})
	return found && value == s.match
}

func newReadonlyMapWith[T any](key typedmap.TypedKey[T], value T) *typedmap.ReadonlyTypedMap {
	backingMap := typedmap.NewTypedMap()
	typedmap.Set(backingMap, key, value)
	return backingMap.AsReadonly()
}
