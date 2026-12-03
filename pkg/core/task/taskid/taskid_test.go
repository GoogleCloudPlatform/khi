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

package taskid

import (
	"reflect"
	"testing"
)

// TestNewTaskReference verifies task reference creation, string formatting, and panic on '#' in IDs.
func TestNewTaskReference(t *testing.T) {
	testCases := []struct {
		name            string
		id              string
		wantString      string
		wantReferenceID string
		expectPanic     bool
	}{
		// Creates a task reference when the ID has no '#' delimiter and exposes matching reference strings.
		{
			name:            "valid task reference ID",
			id:              "foo.bar",
			wantString:      "foo.bar",
			wantReferenceID: "foo.bar",
		},
		// Panics when the reference ID contains '#'.
		{
			name:        "invalid task reference ID containing hash",
			id:          "foo.bar#qux",
			expectPanic: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.expectPanic {
				defer func() {
					if r := recover(); r == nil {
						t.Errorf("expected panic for %s, but did not panic", tc.name)
					}
				}()
			}

			ref := NewTaskReference[any](tc.id)
			if tc.expectPanic {
				return
			}

			if got := ref.String(); got != tc.wantString {
				t.Errorf("ref.String() = %q, want %q", got, tc.wantString)
			}
			if got := ref.ReferenceIDString(); got != tc.wantReferenceID {
				t.Errorf("ref.ReferenceIDString() = %q, want %q", got, tc.wantReferenceID)
			}
			if !ref.isTaskReference() {
				t.Errorf("ref.isTaskReference() = false, want true")
			}
		})
	}
}

// TestTaskImplementationID verifies default and custom implementation ID creation, reference extraction, and '#' panic guards.
func TestTaskImplementationID(t *testing.T) {
	testCases := []struct {
		name                  string
		build                 func() UntypedTaskImplementationID
		wantString            string
		wantReferenceIDString string
		expectPanic           bool
	}{
		// Appends the default implementation hash when given a valid reference ID.
		{
			name: "NewDefaultImplementationID with valid ID",
			build: func() UntypedTaskImplementationID {
				return NewDefaultImplementationID[string]("task.alpha")
			},
			wantString:            "task.alpha#default",
			wantReferenceIDString: "task.alpha",
		},
		// Panics when NewDefaultImplementationID receives an ID containing '#'.
		{
			name: "NewDefaultImplementationID with hash in ID panics",
			build: func() UntypedTaskImplementationID {
				return NewDefaultImplementationID[string]("task.alpha#invalid")
			},
			expectPanic: true,
		},
		// Combines the base reference ID and custom hash into the full implementation ID.
		{
			name: "NewImplementationID with custom hash",
			build: func() UntypedTaskImplementationID {
				baseRef := NewTaskReference[string]("task.beta")
				return NewImplementationID[string](baseRef, "custom-impl")
			},
			wantString:            "task.beta#custom-impl",
			wantReferenceIDString: "task.beta",
		},
		// Panics when NewImplementationID receives a custom hash containing '#'.
		{
			name: "NewImplementationID with invalid hash containing hash symbol panics",
			build: func() UntypedTaskImplementationID {
				baseRef := NewTaskReference[string]("task.beta")
				return NewImplementationID[string](baseRef, "custom#impl")
			},
			expectPanic: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.expectPanic {
				defer func() {
					if r := recover(); r == nil {
						t.Errorf("expected panic for %s, but did not panic", tc.name)
					}
				}()
			}

			implID := tc.build()
			if tc.expectPanic {
				return
			}

			if got := implID.String(); got != tc.wantString {
				t.Errorf("implID.String() = %q, want %q", got, tc.wantString)
			}
			if got := implID.ReferenceIDString(); got != tc.wantReferenceIDString {
				t.Errorf("implID.ReferenceIDString() = %q, want %q", got, tc.wantReferenceIDString)
			}
			if got := implID.GetUntypedReference().ReferenceIDString(); got != tc.wantReferenceIDString {
				t.Errorf("implID.GetUntypedReference().ReferenceIDString() = %q, want %q", got, tc.wantReferenceIDString)
			}
		})
	}
}

// TestTaskReferenceDescriptor verifies DependencyDescriptor metadata exposed by task references.
func TestTaskReferenceDescriptor(t *testing.T) {
	testCases := []struct {
		name            string
		ref             UntypedTaskReference
		wantCardinality EdgeCardinality
		wantScope       DependencyScope
		wantRefID       string
		wantResultType  reflect.Type
	}{
		// Reports point-to-point cardinality, default ScopeAll, and string result type from TaskImplementationID.Ref().
		{
			name:            "default TaskImplementationID.Ref()",
			ref:             NewDefaultImplementationID[string]("foo.bar").Ref(),
			wantCardinality: CardinalityPointToPoint,
			wantScope:       ScopeAll,
			wantRefID:       "foo.bar",
			wantResultType:  reflect.TypeFor[string](),
		},
		// Applies ScopeActiveGraph when passed to TaskImplementationID.Ref.
		{
			name:            "Ref() with ScopeActiveGraph",
			ref:             NewDefaultImplementationID[string]("foo.bar").Ref(ScopeActiveGraph),
			wantCardinality: CardinalityPointToPoint,
			wantScope:       ScopeActiveGraph,
			wantRefID:       "foo.bar",
			wantResultType:  reflect.TypeFor[string](),
		},
		// Applies ScopeActiveFeatures when passed to TaskImplementationID.Ref.
		{
			name:            "Ref() with ScopeActiveFeatures",
			ref:             NewDefaultImplementationID[string]("foo.bar").Ref(ScopeActiveFeatures),
			wantCardinality: CardinalityPointToPoint,
			wantScope:       ScopeActiveFeatures,
			wantRefID:       "foo.bar",
			wantResultType:  reflect.TypeFor[string](),
		},
		// Applies ScopeActiveGraph and int result type when passed to NewTaskReference.
		{
			name:            "NewTaskReference with ScopeActiveGraph",
			ref:             NewTaskReference[int]("baz.qux", ScopeActiveGraph),
			wantCardinality: CardinalityPointToPoint,
			wantScope:       ScopeActiveGraph,
			wantRefID:       "baz.qux",
			wantResultType:  reflect.TypeFor[int](),
		},
		// Returns a non-nil reflect.Type for interface type parameters such as any.
		{
			name:            "NewTaskReference with interface type any",
			ref:             NewTaskReference[any]("any.task"),
			wantCardinality: CardinalityPointToPoint,
			wantScope:       ScopeAll,
			wantRefID:       "any.task",
			wantResultType:  reflect.TypeFor[any](),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gotCardinality := tc.ref.DescriptorCardinality()
			gotScope := tc.ref.DescriptorScope()
			gotRefID := tc.ref.ReferenceID()
			gotResultType := tc.ref.ResultType()

			if gotCardinality != tc.wantCardinality {
				t.Errorf("DescriptorCardinality() = %v, want %v", gotCardinality, tc.wantCardinality)
			}
			if gotScope != tc.wantScope {
				t.Errorf("DescriptorScope() = %v, want %v", gotScope, tc.wantScope)
			}
			if gotRefID != tc.wantRefID {
				t.Errorf("ReferenceID() = %q, want %q", gotRefID, tc.wantRefID)
			}
			if gotResultType != tc.wantResultType {
				t.Errorf("ResultType() = %v, want %v", gotResultType, tc.wantResultType)
			}
		})
	}
}

// TestTaskReferenceRef verifies that TaskReference.Ref copies configuration, applies options in order, and does not mutate the receiver.
func TestTaskReferenceRef(t *testing.T) {
	testCases := []struct {
		name          string
		base          TaskReference[string]
		opts          []ReferenceOption
		wantScope     DependencyScope
		wantBaseScope DependencyScope
	}{
		// Preserves a non-default base scope when Ref is called with no options.
		{
			name:          "no options preserves existing ScopeActiveGraph",
			base:          NewTaskReference[string]("task.ref", ScopeActiveGraph),
			opts:          nil,
			wantScope:     ScopeActiveGraph,
			wantBaseScope: ScopeActiveGraph,
		},
		// Updates the returned copy's scope without mutating the original TaskReference.
		{
			name:          "option updates returned reference without mutating receiver",
			base:          NewTaskReference[string]("task.ref", ScopeActiveGraph),
			opts:          []ReferenceOption{ScopeActiveFeatures},
			wantScope:     ScopeActiveFeatures,
			wantBaseScope: ScopeActiveGraph,
		},
		// Preserves ScopeActiveGraph on both the returned copy and the receiver when ScopeUnspecified is passed.
		{
			name:          "ScopeUnspecified leaves existing ScopeActiveGraph unchanged",
			base:          NewTaskReference[string]("task.ref", ScopeActiveGraph),
			opts:          []ReferenceOption{ScopeUnspecified},
			wantScope:     ScopeActiveGraph,
			wantBaseScope: ScopeActiveGraph,
		},
		// Applies multiple ReferenceOption values in sequence while preserving the base reference.
		{
			name:          "multiple options are applied in order",
			base:          NewTaskReference[string]("task.ref"),
			opts:          []ReferenceOption{ScopeActiveGraph, ScopeActiveFeatures},
			wantScope:     ScopeActiveFeatures,
			wantBaseScope: ScopeAll,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.base.Ref(tc.opts...)

			if gotScope := got.DescriptorScope(); gotScope != tc.wantScope {
				t.Errorf("got.DescriptorScope() = %v, want %v", gotScope, tc.wantScope)
			}
			if gotBaseScope := tc.base.DescriptorScope(); gotBaseScope != tc.wantBaseScope {
				t.Errorf("base.DescriptorScope() = %v, want %v", gotBaseScope, tc.wantBaseScope)
			}
			if gotID, wantID := got.ReferenceID(), tc.base.ReferenceID(); gotID != wantID {
				t.Errorf("got.ReferenceID() = %q, want %q", gotID, wantID)
			}
		})
	}
}

// TestTaskReferenceGetZeroValue verifies that GetZeroValue returns the typed zero value for a TaskReference.
func TestTaskReferenceGetZeroValue(t *testing.T) {
	testCases := []struct {
		name    string
		getZero func() any
		want    any
	}{
		// Returns 0 for an int-typed TaskReference.
		{
			name: "int task reference",
			getZero: func() any {
				return NewTaskReference[int]("int.task").GetZeroValue()
			},
			want: 0,
		},
		// Returns empty string for a string-typed TaskReference.
		{
			name: "string task reference",
			getZero: func() any {
				return NewTaskReference[string]("str.task").GetZeroValue()
			},
			want: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.getZero()

			if got != tc.want {
				t.Errorf("GetZeroValue() = %#v, want %#v", got, tc.want)
			}
		})
	}
}
