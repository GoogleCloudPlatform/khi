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

package resourcelease

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

var (
	_ LeaseHolder = (*testLeaseHolder)(nil)
	_ LeaseHolder = (*panickingLeaseHolder)(nil)
)

type testLeaseHolder struct {
	id string
}

// Equals implements LeaseHolder.
func (t *testLeaseHolder) Equals(holder LeaseHolder) bool {
	other, ok := holder.(*testLeaseHolder)
	return ok && other.id == t.id
}

type panickingLeaseHolder struct {
	id            string
	panicOnEquals bool
}

// Equals implements LeaseHolder.
func (p *panickingLeaseHolder) Equals(holder LeaseHolder) bool {
	if p.panicOnEquals {
		panic("injected Equals panic")
	}
	other, ok := holder.(*panickingLeaseHolder)
	return ok && other.id == p.id
}

// TestTouchResourceLease verifies lease insertion, coalescing, and timestamp lookup behavior.
func TestTouchResourceLease(t *testing.T) {
	testCases := []struct {
		name               string
		touches            []testLeaseTouch
		resourceIdentifier string
		queryTime          time.Time
		want               *lease[*testLeaseHolder]
		wantErr            error
	}{
		// Queries after the final touch return the latest lease holder and its start time.
		{
			name: "after last lease in existing resource",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-bar3"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 4, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar3"},
			},
		},
		// Queries before the earliest lease return NoResourceLeaseHolderFoundAtTheTime.
		{
			name: "before the first lease in existing resource",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-bar3"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(1999, time.April, 4, 0, 0, 0, 0, time.UTC),
			wantErr:            NoResourceLeaseHolderFoundAtTheTime,
		},
		// Queries between recorded leases return the active lease whose StartAt precedes queryTime.
		{
			name: "middle leases in existing resource",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 5, 0, 0, 0, 0, time.UTC), "holder-bar3"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar2"},
			},
		},
		// Queries for an unknown resource return NoResourceFound.
		{
			name: "non existing resource",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 5, 0, 0, 0, 0, time.UTC), "holder-bar3"},
			},
			resourceIdentifier: "resource-qux",
			queryTime:          time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC),
			wantErr:            NoResourceFound,
		},
		// Out-of-order touches maintain chronological order when querying intermediate timestamps.
		{
			name: "random order update",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar3"},
				{"resource-foo", time.Date(2000, time.April, 6, 0, 0, 0, 0, time.UTC), "holder-bar4"},
				{"resource-foo", time.Date(2000, time.April, 5, 0, 0, 0, 0, time.UTC), "holder-bar5"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 4, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar2"},
			},
		},
		// Consecutive chronological touches with the same holder keep the earliest StartAt.
		{
			name: "including same lease holder",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 4, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 6, 0, 0, 0, 0, time.UTC), "holder-bar1"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 5, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar2"},
			},
		},
		// Prepending a different holder before the first lease returns the prepended holder before the original start time.
		{
			name: "prepend before first lease with different holder",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 1, 12, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar1"},
			},
		},
		// Prepending a different holder before the first lease preserves the existing following lease.
		{
			name: "prepend before first lease preserves following holder",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar2"},
			},
		},
		// Prepending the same holder before the first lease coalesces by replacing the later StartAt with the earlier one.
		{
			name: "prepend before first lease coalesces same holder",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar1"},
			},
		},
		// Inserting a distinct holder between two leases returns the newly inserted middle entry.
		{
			name: "middle insert returns inserted distinct holder",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 5, 0, 0, 0, 0, time.UTC), "holder-bar3"},
				{"resource-foo", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-bar2"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 4, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar2"},
			},
		},
		// Inserting a distinct holder between two leases preserves the trailing entry.
		{
			name: "middle insert preserves trailing holder",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 5, 0, 0, 0, 0, time.UTC), "holder-bar3"},
				{"resource-foo", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-bar2"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 6, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 5, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar3"},
			},
		},
		// Inserting a holder matching the immediately following lease coalesces them to the earlier StartAt.
		{
			name: "middle insert coalesces matching next holder",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 5, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-bar2"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 6, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar2"},
			},
		},
		// Querying exactly at the first lease StartAt returns the first lease instead of an error.
		{
			name: "exact timestamp match on first lease",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-bar3"},
				{"resource-foo", time.Date(2000, time.April, 4, 0, 0, 0, 0, time.UTC), "holder-bar4"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar1"},
			},
		},
		// Querying exactly at a middle lease StartAt returns that middle lease.
		{
			name: "exact timestamp match on middle lease",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-bar3"},
				{"resource-foo", time.Date(2000, time.April, 4, 0, 0, 0, 0, time.UTC), "holder-bar4"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar2"},
			},
		},
		// Querying exactly at the last lease StartAt returns the last lease.
		{
			name: "exact timestamp match on last lease",
			touches: []testLeaseTouch{
				{"resource-foo", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-bar1"},
				{"resource-foo", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-bar2"},
				{"resource-foo", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-bar3"},
				{"resource-foo", time.Date(2000, time.April, 4, 0, 0, 0, 0, time.UTC), "holder-bar4"},
			},
			resourceIdentifier: "resource-foo",
			queryTime:          time.Date(2000, time.April, 4, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 4, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-bar4"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			history := newTestHistory(tc.touches)

			got, err := history.GetResourceLeaseHolderAt(tc.resourceIdentifier, tc.queryTime)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("GetResourceLeaseHolderAt() error = %v, want %v", err, tc.wantErr)
			}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(testLeaseHolder{})); diff != "" {
				t.Errorf("GetResourceLeaseHolderAt() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestGetAllIdentifiers verifies identifier enumeration across empty and populated histories.
func TestGetAllIdentifiers(t *testing.T) {
	testCases := []struct {
		name    string
		touches []testLeaseTouch
		want    []string
	}{
		// Empty history returns nil identifiers.
		{
			name: "empty history",
			want: nil,
		},
		// Repeated touches on the same identifier produce a single entry per resource.
		{
			name: "multiple resources with repeated touches",
			touches: []testLeaseTouch{
				{"resource-b", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-1"},
				{"resource-a", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-2"},
				{"resource-b", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-3"},
			},
			want: []string{"resource-a", "resource-b"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			history := newTestHistory(tc.touches)

			got := history.GetAllIdentifiers()
			slices.Sort(got)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("GetAllIdentifiers() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestMergeResourceLeaseHistories verifies merging empty, nil, disjoint, and overlapping histories.
func TestMergeResourceLeaseHistories(t *testing.T) {
	testCases := []struct {
		name            string
		sources         []*ResourceLeaseHistory[*testLeaseHolder]
		wantIdentifiers []string
		queryIdentifier string
		queryTime       time.Time
		want            *lease[*testLeaseHolder]
		wantErr         error
	}{
		// Merging zero histories yields an empty history.
		{
			name:            "empty input",
			queryIdentifier: "resource-a",
			queryTime:       time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC),
			wantErr:         NoResourceFound,
		},
		// Nil histories are ignored without panicking while retaining non-nil history entries.
		{
			name: "nil histories mixed with non-nil history",
			sources: []*ResourceLeaseHistory[*testLeaseHolder]{
				nil,
				newTestHistory([]testLeaseTouch{
					{"resource-a", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-1"},
				}),
				nil,
			},
			wantIdentifiers: []string{"resource-a"},
			queryIdentifier: "resource-a",
			queryTime:       time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-1"},
			},
		},
		// Disjoint resources from multiple histories are all present in the merged result.
		{
			name: "disjoint resources",
			sources: []*ResourceLeaseHistory[*testLeaseHolder]{
				newTestHistory([]testLeaseTouch{
					{"resource-a", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-1"},
				}),
				newTestHistory([]testLeaseTouch{
					{"resource-b", time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC), "holder-2"},
				}),
			},
			wantIdentifiers: []string{"resource-a", "resource-b"},
			queryIdentifier: "resource-b",
			queryTime:       time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-2"},
			},
		},
		// Overlapping histories merged in (h1, h2) order coalesce adjacent identical holders to the earliest StartAt.
		{
			name: "overlapping histories forward order",
			sources: []*ResourceLeaseHistory[*testLeaseHolder]{
				newTestHistory([]testLeaseTouch{
					{"resource-a", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-1"},
					{"resource-a", time.Date(2000, time.April, 5, 0, 0, 0, 0, time.UTC), "holder-2"},
				}),
				newTestHistory([]testLeaseTouch{
					{"resource-a", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-2"},
				}),
			},
			wantIdentifiers: []string{"resource-a"},
			queryIdentifier: "resource-a",
			queryTime:       time.Date(2000, time.April, 6, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-2"},
			},
		},
		// Overlapping histories merged in reverse (h2, h1) order produce the exact same coalesced StartAt and Holder.
		{
			name: "overlapping histories reverse order",
			sources: []*ResourceLeaseHistory[*testLeaseHolder]{
				newTestHistory([]testLeaseTouch{
					{"resource-a", time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC), "holder-2"},
				}),
				newTestHistory([]testLeaseTouch{
					{"resource-a", time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC), "holder-1"},
					{"resource-a", time.Date(2000, time.April, 5, 0, 0, 0, 0, time.UTC), "holder-2"},
				}),
			},
			wantIdentifiers: []string{"resource-a"},
			queryIdentifier: "resource-a",
			queryTime:       time.Date(2000, time.April, 6, 0, 0, 0, 0, time.UTC),
			want: &lease[*testLeaseHolder]{
				StartAt: time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC),
				Holder:  &testLeaseHolder{id: "holder-2"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			merged := MergeResourceLeaseHistories(tc.sources...)

			gotIDs := merged.GetAllIdentifiers()
			slices.Sort(gotIDs)
			if diff := cmp.Diff(tc.wantIdentifiers, gotIDs); diff != "" {
				t.Errorf("GetAllIdentifiers() mismatch (-want +got):\n%s", diff)
			}
			got, err := merged.GetResourceLeaseHolderAt(tc.queryIdentifier, tc.queryTime)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("GetResourceLeaseHolderAt() error = %v, want %v", err, tc.wantErr)
			}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(testLeaseHolder{})); diff != "" {
				t.Errorf("GetResourceLeaseHolderAt() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestMergeResourceLeaseHistoriesInterleaved verifies interleaved histories merge commutatively without losing later leases.
func TestMergeResourceLeaseHistoriesInterleaved(t *testing.T) {
	t1 := time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC)
	t1Mid := time.Date(2000, time.April, 1, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC)
	t2Mid := time.Date(2000, time.April, 2, 12, 0, 0, 0, time.UTC)
	t3 := time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC)
	t3Mid := time.Date(2000, time.April, 3, 12, 0, 0, 0, time.UTC)
	t4 := time.Date(2000, time.April, 4, 0, 0, 0, 0, time.UTC)
	t4After := time.Date(2000, time.April, 5, 0, 0, 0, 0, time.UTC)

	type leaseCheck struct {
		queryTime time.Time
		want      *lease[*testLeaseHolder]
	}

	fourEventH1 := []testLeaseTouch{
		{"resource-a", t1, "A"},
		{"resource-a", t4, "B"},
	}
	fourEventH2 := []testLeaseTouch{
		{"resource-a", t2, "B"},
		{"resource-a", t3, "A"},
	}
	fourEventChecks := []leaseCheck{
		{t1, &lease[*testLeaseHolder]{StartAt: t1, Holder: &testLeaseHolder{id: "A"}}},
		{t1Mid, &lease[*testLeaseHolder]{StartAt: t1, Holder: &testLeaseHolder{id: "A"}}},
		{t2, &lease[*testLeaseHolder]{StartAt: t2, Holder: &testLeaseHolder{id: "B"}}},
		{t2Mid, &lease[*testLeaseHolder]{StartAt: t2, Holder: &testLeaseHolder{id: "B"}}},
		{t3, &lease[*testLeaseHolder]{StartAt: t3, Holder: &testLeaseHolder{id: "A"}}},
		{t3Mid, &lease[*testLeaseHolder]{StartAt: t3, Holder: &testLeaseHolder{id: "A"}}},
		{t4, &lease[*testLeaseHolder]{StartAt: t4, Holder: &testLeaseHolder{id: "B"}}},
		{t4After, &lease[*testLeaseHolder]{StartAt: t4, Holder: &testLeaseHolder{id: "B"}}},
	}

	threeEventA1 := []testLeaseTouch{
		{"resource-a", t4, "B"},
	}
	threeEventA2 := []testLeaseTouch{
		{"resource-a", t2, "B"},
		{"resource-a", t3, "A"},
	}
	threeEventChecks := []leaseCheck{
		{t2, &lease[*testLeaseHolder]{StartAt: t2, Holder: &testLeaseHolder{id: "B"}}},
		{t2Mid, &lease[*testLeaseHolder]{StartAt: t2, Holder: &testLeaseHolder{id: "B"}}},
		{t3, &lease[*testLeaseHolder]{StartAt: t3, Holder: &testLeaseHolder{id: "A"}}},
		{t3Mid, &lease[*testLeaseHolder]{StartAt: t3, Holder: &testLeaseHolder{id: "A"}}},
		{t4, &lease[*testLeaseHolder]{StartAt: t4, Holder: &testLeaseHolder{id: "B"}}},
		{t4After, &lease[*testLeaseHolder]{StartAt: t4, Holder: &testLeaseHolder{id: "B"}}},
	}

	testCases := []struct {
		name    string
		sources []*ResourceLeaseHistory[*testLeaseHolder]
		checks  []leaseCheck
	}{
		// Merging 4 interleaved events in (h1, h2) order preserves all alternating holders through t4.
		{
			name:    "4-event interleaved (h1, h2)",
			sources: []*ResourceLeaseHistory[*testLeaseHolder]{newTestHistory(fourEventH1), newTestHistory(fourEventH2)},
			checks:  fourEventChecks,
		},
		// Merging 4 interleaved events in (h2, h1) order matches (h1, h2) at every timestamp.
		{
			name:    "4-event interleaved (h2, h1)",
			sources: []*ResourceLeaseHistory[*testLeaseHolder]{newTestHistory(fourEventH2), newTestHistory(fourEventH1)},
			checks:  fourEventChecks,
		},
		// Merging 3 interleaved events in (a1, a2) order avoids premature prepend-coalescing and retains (t4, B).
		{
			name:    "3-event prepend-coalesce interleaved (a1, a2)",
			sources: []*ResourceLeaseHistory[*testLeaseHolder]{newTestHistory(threeEventA1), newTestHistory(threeEventA2)},
			checks:  threeEventChecks,
		},
		// Merging 3 interleaved events in (a2, a1) order matches (a1, a2) at every timestamp.
		{
			name:    "3-event prepend-coalesce interleaved (a2, a1)",
			sources: []*ResourceLeaseHistory[*testLeaseHolder]{newTestHistory(threeEventA2), newTestHistory(threeEventA1)},
			checks:  threeEventChecks,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			merged := MergeResourceLeaseHistories(tc.sources...)

			for _, check := range tc.checks {
				got, err := merged.GetResourceLeaseHolderAt("resource-a", check.queryTime)
				if err != nil {
					t.Fatalf("GetResourceLeaseHolderAt(%v) unexpected error: %v", check.queryTime, err)
				}
				if diff := cmp.Diff(check.want, got, cmp.AllowUnexported(testLeaseHolder{})); diff != "" {
					t.Errorf("GetResourceLeaseHolderAt(%v) mismatch (-want +got):\n%s", check.queryTime, diff)
				}
			}
		})
	}
}

// TestMergeResourceLeaseHistoriesSourceIsolation verifies mutating a merged history does not affect source histories.
func TestMergeResourceLeaseHistoriesSourceIsolation(t *testing.T) {
	t1 := time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC)
	src := newTestHistory([]testLeaseTouch{
		{"resource-a", t2, "holder-2"},
	})
	merged := MergeResourceLeaseHistories(src)

	merged.TouchResourceLease("resource-a", t1, &testLeaseHolder{id: "holder-1"})
	merged.TouchResourceLease("resource-b", t2, &testLeaseHolder{id: "holder-3"})

	gotSrc, err := src.GetResourceLeaseHolderAt("resource-a", t2)
	if err != nil {
		t.Fatalf("src.GetResourceLeaseHolderAt() unexpected error: %v", err)
	}
	wantSrc := &lease[*testLeaseHolder]{
		StartAt: t2,
		Holder:  &testLeaseHolder{id: "holder-2"},
	}
	if diff := cmp.Diff(wantSrc, gotSrc, cmp.AllowUnexported(testLeaseHolder{})); diff != "" {
		t.Errorf("src.GetResourceLeaseHolderAt() mismatch (-want +got):\n%s", diff)
	}
	if _, err := src.GetResourceLeaseHolderAt("resource-b", t2); !errors.Is(err, NoResourceFound) {
		t.Errorf("src.GetResourceLeaseHolderAt(resource-b) error = %v, want %v", err, NoResourceFound)
	}
}

// TestMergeResourceLeaseHistoriesPanicReleasesLock verifies source histories remain unlocked when replay panics during merge.
func TestMergeResourceLeaseHistoriesPanicReleasesLock(t *testing.T) {
	t1 := time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC)

	src1 := NewResourceLeaseHistory[*panickingLeaseHolder]()
	src1.TouchResourceLease("resource-a", t1, &panickingLeaseHolder{id: "holder-1"})
	src2 := NewResourceLeaseHistory[*panickingLeaseHolder]()
	src2.TouchResourceLease("resource-a", t2, &panickingLeaseHolder{id: "holder-2", panicOnEquals: true})

	var recovered any
	func() {
		defer func() {
			recovered = recover()
		}()
		MergeResourceLeaseHistories(src1, src2)
	}()

	if recovered != "injected Equals panic" {
		t.Fatalf("MergeResourceLeaseHistories() panic = %v, want %q", recovered, "injected Equals panic")
	}

	// Acquire the shard write lock via TouchResourceLease to prove src2 remains unlocked after the replay panic.
	src2.TouchResourceLease("resource-a", t3, &panickingLeaseHolder{id: "holder-3"})
	got, err := src2.GetResourceLeaseHolderAt("resource-a", t3)
	if err != nil {
		t.Fatalf("src2.GetResourceLeaseHolderAt() unexpected error: %v", err)
	}
	want := &lease[*panickingLeaseHolder]{
		StartAt: t3,
		Holder:  &panickingLeaseHolder{id: "holder-3"},
	}
	if diff := cmp.Diff(want, got, cmp.AllowUnexported(panickingLeaseHolder{})); diff != "" {
		t.Errorf("src2.GetResourceLeaseHolderAt() mismatch (-want +got):\n%s", diff)
	}
}

// TestTouchResourceLeasePanicReleasesLock verifies TouchResourceLease releases its shard write lock when Equals panics.
func TestTouchResourceLeasePanicReleasesLock(t *testing.T) {
	t1 := time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2000, time.April, 2, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2000, time.April, 3, 0, 0, 0, 0, time.UTC)

	history := NewResourceLeaseHistory[*panickingLeaseHolder]()
	history.TouchResourceLease("resource-a", t1, &panickingLeaseHolder{id: "holder-1"})

	var recovered any
	func() {
		defer func() {
			recovered = recover()
		}()
		history.TouchResourceLease("resource-a", t2, &panickingLeaseHolder{id: "holder-2", panicOnEquals: true})
	}()

	if recovered != "injected Equals panic" {
		t.Fatalf("TouchResourceLease() panic = %v, want %q", recovered, "injected Equals panic")
	}

	// Acquire the shard write lock and read lock after the panic to confirm defer released the write lock.
	history.TouchResourceLease("resource-a", t3, &panickingLeaseHolder{id: "holder-3"})
	got, err := history.GetResourceLeaseHolderAt("resource-a", t3)
	if err != nil {
		t.Fatalf("GetResourceLeaseHolderAt() unexpected error: %v", err)
	}
	want := &lease[*panickingLeaseHolder]{
		StartAt: t3,
		Holder:  &panickingLeaseHolder{id: "holder-3"},
	}
	if diff := cmp.Diff(want, got, cmp.AllowUnexported(panickingLeaseHolder{})); diff != "" {
		t.Errorf("GetResourceLeaseHolderAt() mismatch (-want +got):\n%s", diff)
	}
}

// TestResourceLeaseHistoryConcurrentReadWrite verifies race-free concurrent writes, reads, and key enumeration.
func TestResourceLeaseHistoryConcurrentReadWrite(t *testing.T) {
	concurrency, iterations := 6, 200
	if testing.Short() {
		concurrency, iterations = 4, 20
	}

	history := NewResourceLeaseHistory[*testLeaseHolder]()
	baseTime := time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC)
	history.TouchResourceLease("shared-resource", baseTime, &testLeaseHolder{id: "initial"})

	var invalidCount atomic.Int64
	writer := func(workerID, step int) {
		at := baseTime.Add(time.Duration((step+workerID)%17) * time.Hour)
		history.TouchResourceLease("shared-resource", at, &testLeaseHolder{id: fmt.Sprintf("holder-%d-%d", workerID, step%3)})
	}
	reader := func(workerID, step int) {
		at := baseTime.Add(time.Duration((step+workerID)%17) * time.Hour)
		entry, err := history.GetResourceLeaseHolderAt("shared-resource", at)
		// Dereference entry fields after GetResourceLeaseHolderAt releases the read lock to exercise immutability under -race.
		if err != nil || entry.StartAt.Before(baseTime) || entry.Holder.id == "" {
			invalidCount.Add(1)
		}
		if ids := history.GetAllIdentifiers(); len(ids) != 1 {
			invalidCount.Add(1)
		}
	}

	runConcurrentRoles(concurrency, iterations, writer, reader)

	if invalidCount.Load() != 0 {
		t.Errorf("observed %d invalid concurrent lease reads", invalidCount.Load())
	}
	gotIDs := history.GetAllIdentifiers()
	if diff := cmp.Diff([]string{"shared-resource"}, gotIDs); diff != "" {
		t.Errorf("GetAllIdentifiers() mismatch (-want +got):\n%s", diff)
	}
}

// TestMergeResourceLeaseHistoriesConcurrentAccess verifies race-free merges while source histories receive concurrent writes.
func TestMergeResourceLeaseHistoriesConcurrentAccess(t *testing.T) {
	concurrency, iterations := 6, 200
	if testing.Short() {
		concurrency, iterations = 4, 20
	}

	history := NewResourceLeaseHistory[*testLeaseHolder]()
	baseTime := time.Date(2000, time.April, 1, 0, 0, 0, 0, time.UTC)
	history.TouchResourceLease("shared-resource", baseTime, &testLeaseHolder{id: "initial"})

	var invalidCount atomic.Int64
	writer := func(workerID, step int) {
		at := baseTime.Add(time.Duration((step+workerID)%17) * time.Hour)
		history.TouchResourceLease("shared-resource", at, &testLeaseHolder{id: fmt.Sprintf("holder-%d-%d", workerID, step%3)})
	}
	merger := func(workerID, step int) {
		at := baseTime.Add(time.Duration((step+workerID)%17) * time.Hour)
		mergedEntry, mergeErr := MergeResourceLeaseHistories(history).GetResourceLeaseHolderAt("shared-resource", at)
		if mergeErr != nil || mergedEntry.StartAt.Before(baseTime) || mergedEntry.Holder.id == "" {
			invalidCount.Add(1)
		}
	}

	runConcurrentRoles(concurrency, iterations, writer, merger)

	if invalidCount.Load() != 0 {
		t.Errorf("observed %d invalid concurrent merged reads", invalidCount.Load())
	}
	gotIDs := history.GetAllIdentifiers()
	if diff := cmp.Diff([]string{"shared-resource"}, gotIDs); diff != "" {
		t.Errorf("GetAllIdentifiers() mismatch (-want +got):\n%s", diff)
	}
}

type testLeaseTouch struct {
	identifier string
	at         time.Time
	holderID   string
}

func newTestHistory(touches []testLeaseTouch) *ResourceLeaseHistory[*testLeaseHolder] {
	history := NewResourceLeaseHistory[*testLeaseHolder]()
	for _, touch := range touches {
		history.TouchResourceLease(touch.identifier, touch.at, &testLeaseHolder{id: touch.holderID})
	}
	return history
}

// runConcurrentRoles coordinates concurrency workers across a ready/start barrier for iterations steps each.
func runConcurrentRoles(concurrency, iterations int, roles ...func(workerID, step int)) {
	ready := make(chan struct{}, concurrency)
	start := make(chan struct{})
	var wg sync.WaitGroup

	for id := range concurrency {
		role := roles[id%len(roles)]
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			ready <- struct{}{}
			<-start
			for step := range iterations {
				role(workerID, step)
			}
		}(id)
	}

	for range concurrency {
		<-ready
	}
	close(start)
	wg.Wait()
}
