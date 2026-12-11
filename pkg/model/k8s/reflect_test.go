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

package k8s

import (
	"reflect"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	corev1 "k8s.io/api/core/v1"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
)

// TestFromResourceTypeReflection verifies reflection of JSON and strategic merge tags on Kubernetes and custom structs.
func TestFromResourceTypeReflection(t *testing.T) {
	type TestCaseMapField struct {
		Name  string `json:"name"`
		Value int    `json:"value"`
	}
	type InlineFields struct {
		InlineField1       string             `json:"inlineField1"`
		InlineArrayMerge   []TestCaseMapField `json:"inlineArrayMerge" patchStrategy:"merge" patchMergeKey:"name"`
		InlineArrayReplace []TestCaseMapField `json:"inlineArrayReplace"`
	}
	type nestedWithInline struct {
		InlineFields `json:",inline"`
	}
	type testStructSecondLayer struct {
		Name   string             `json:"name"`
		Values []TestCaseMapField `json:"values" patchStrategy:"merge" patchMergeKey:"name"`
	}
	type testStructSecondLayerReplace struct {
		Name   string             `json:"name"`
		Values []TestCaseMapField `json:"values"`
	}
	type testStruct struct {
		Scalar          int               `json:"scalar"`
		MapType         map[string]string `json:"mapType"`
		Untagged        []string
		Ignored         []string                       `json:"-"`
		PrimitiveArray  []string                       `json:"primitive,omitempty" patchStrategy:"merge"`
		MergeWithName   []TestCaseMapField             `json:"mergename,omitempty" patchStrategy:"merge" patchMergeKey:"name"`
		Replace         []TestCaseMapField             `json:"replacearray,omitempty"`
		ExplicitReplace []TestCaseMapField             `json:"explicitReplace" patchStrategy:"replace"`
		MergeMerge      []testStructSecondLayer        `json:"mergemerge,omitempty" patchStrategy:"merge" patchMergeKey:"name"`
		ReplaceMerge    []testStructSecondLayer        `json:"replacemerge,omitempty"`
		MergeReplace    []testStructSecondLayerReplace `json:"mergereplace,omitempty" patchStrategy:"merge" patchMergeKey:"name"`
		ReplaceReplace  []testStructSecondLayerReplace `json:"replacereplace,omitempty"`
		Inline          InlineFields                   `json:",inline"`
		PointerType     *testStructSecondLayer         `json:"pointerType"`
		NestedStruct    testStructSecondLayer          `json:"nestedStruct"`
		NestedInline    nestedWithInline               `json:"nestedInline"`
		FixedArray      [2]TestCaseMapField            `json:"fixedArray"`
	}
	type recursiveStruct struct {
		Name      string            `json:"name"`
		Recursive []recursiveStruct `json:"recursive,omitempty" patchStrategy:"merge" patchMergeKey:"name"`
	}
	type fieldTestCase struct {
		path       string
		strategy   structured.MergeArrayStrategy
		mergeKey   string
		wantKeyErr bool
	}
	testCase := []struct {
		name                        string
		resourceType                interface{}
		wantResolver                *structured.MergeConfigResolver
		fieldTestCases              []fieldTestCase
		wantErrorOnGenerateResolver bool
	}{
		// Reflects corev1.Pod tags and preserves exact patchStrategy matching on representative paths.
		{
			name:         "core v1 Pod can be registered",
			resourceType: corev1.Pod{},
			fieldTestCases: []fieldTestCase{
				{
					path:     "spec.containers",
					strategy: structured.MergeStrategyMerge,
					mergeKey: "name",
				},
				{
					path:       "spec.volumes",
					strategy:   structured.MergeStrategyReplace,
					wantKeyErr: true,
				},
				{
					path:     "status.conditions",
					strategy: structured.MergeStrategyMerge,
					mergeKey: "type",
				},
				{
					path:       "spec.containers.[].args",
					strategy:   structured.MergeStrategyReplace,
					wantKeyErr: true,
				},
			},
		},
		// Resolves all slice, array, inline, nested struct, pointer, and ignored fields on a custom struct.
		{
			name:         "simple",
			resourceType: testStruct{},
			wantResolver: &structured.MergeConfigResolver{
				MergeStrategies: map[string]structured.MergeArrayStrategy{
					"primitive":                       structured.MergeStrategyMerge,
					"mergename":                       structured.MergeStrategyMerge,
					"replacearray":                    structured.MergeStrategyReplace,
					"explicitReplace":                 structured.MergeStrategyReplace,
					"mergemerge":                      structured.MergeStrategyMerge,
					"mergemerge.[].values":            structured.MergeStrategyMerge,
					"replacemerge":                    structured.MergeStrategyReplace,
					"replacemerge.[].values":          structured.MergeStrategyMerge,
					"mergereplace":                    structured.MergeStrategyMerge,
					"mergereplace.[].values":          structured.MergeStrategyReplace,
					"replacereplace":                  structured.MergeStrategyReplace,
					"replacereplace.[].values":        structured.MergeStrategyReplace,
					"inlineArrayMerge":                structured.MergeStrategyMerge,
					"inlineArrayReplace":              structured.MergeStrategyReplace,
					"pointerType.values":              structured.MergeStrategyMerge,
					"nestedStruct.values":             structured.MergeStrategyMerge,
					"nestedInline.inlineArrayMerge":   structured.MergeStrategyMerge,
					"nestedInline.inlineArrayReplace": structured.MergeStrategyReplace,
					"fixedArray":                      structured.MergeStrategyReplace,
				},
				MergeKeys: map[string]string{
					"primitive":                     "",
					"mergename":                     "name",
					"mergemerge":                    "name",
					"mergemerge.[].values":          "name",
					"replacemerge.[].values":        "name",
					"mergereplace":                  "name",
					"inlineArrayMerge":              "name",
					"pointerType.values":            "name",
					"nestedStruct.values":           "name",
					"nestedInline.inlineArrayMerge": "name",
				},
			},
		},
		// Returns a maximum structure depth error for recursive slice fields.
		{
			name:                        "recursive struct",
			resourceType:                recursiveStruct{},
			wantErrorOnGenerateResolver: true,
		},
	}

	for _, tc := range testCase {
		t.Run(tc.name, func(t *testing.T) {
			resolver, err := FromResourceTypeReflection(tc.resourceType)

			if tc.wantErrorOnGenerateResolver {
				if err == nil {
					t.Errorf("FromResourceTypeReflection() error = nil, want non-nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("FromResourceTypeReflection() unexpected error: %v", err)
			}
			if tc.wantResolver != nil {
				if diff := cmp.Diff(tc.wantResolver, resolver); diff != "" {
					t.Errorf("FromResourceTypeReflection() mismatch (-want +got):\n%s", diff)
				}
			}
			for _, field := range tc.fieldTestCases {
				t.Run(field.path, func(t *testing.T) {
					strategy := resolver.GetMergeArrayStrategy(field.path)
					mergeKey, keyErr := resolver.GetMergeKey(field.path)

					if strategy != field.strategy {
						t.Errorf("GetMergeArrayStrategy(%q) = %s, want %s", field.path, strategy, field.strategy)
					}
					if field.wantKeyErr {
						if keyErr == nil {
							t.Errorf("GetMergeKey(%q) error = nil, want non-nil", field.path)
						}
						return
					}
					if keyErr != nil {
						t.Fatalf("GetMergeKey(%q) unexpected error: %v", field.path, keyErr)
					}
					if mergeKey != field.mergeKey {
						t.Errorf("GetMergeKey(%q) = %s, want %s", field.path, mergeKey, field.mergeKey)
					}
				})
			}
		})
	}
}

// TestFromResourceTypeReflection_Errors verifies error reporting for unsupported kinds and nested error propagation.
func TestFromResourceTypeReflection_Errors(t *testing.T) {
	type leaf struct {
		Name string `json:"name"`
	}
	type ptrSliceHolder struct {
		Items []*leaf `json:"items"`
	}
	type inlineErrWrapper struct {
		ptrSliceHolder `json:",inline"`
	}
	type nestedStructErrWrapper struct {
		Nested ptrSliceHolder `json:"nested"`
	}
	type nestedPtrErrWrapper struct {
		Nested *ptrSliceHolder `json:"nested"`
	}

	testCases := []struct {
		name          string
		resourceType  any
		wantErrSubstr string
	}{
		// Rejects a top-level channel value as an unsupported kind.
		{
			name:          "top-level channel",
			resourceType:  make(chan int),
			wantErrSubstr: "unsupported kind chan",
		},
		// Rejects a top-level pointer value as an unsupported kind.
		{
			name:          "top-level pointer",
			resourceType:  &leaf{},
			wantErrSubstr: "unsupported kind ptr",
		},
		// Rejects a slice of pointers when reflecting element types.
		{
			name:          "slice of pointers",
			resourceType:  ptrSliceHolder{},
			wantErrSubstr: "unsupported kind ptr",
		},
		// Propagates errors returned from inline-embedded structs.
		{
			name:          "error via inline struct",
			resourceType:  inlineErrWrapper{},
			wantErrSubstr: "unsupported kind ptr",
		},
		// Propagates errors returned from nested value structs.
		{
			name:          "error via nested struct",
			resourceType:  nestedStructErrWrapper{},
			wantErrSubstr: "unsupported kind ptr",
		},
		// Propagates errors returned from nested pointer-to-struct fields.
		{
			name:          "error via nested pointer",
			resourceType:  nestedPtrErrWrapper{},
			wantErrSubstr: "unsupported kind ptr",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := FromResourceTypeReflection(tc.resourceType)

			if err == nil {
				t.Fatalf("FromResourceTypeReflection() error = nil, want substring %q", tc.wantErrSubstr)
			}
			if !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("FromResourceTypeReflection() error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
			}
		})
	}
}

// TestFromResourceTypeReflection_MaxDepth verifies the exact MAXIMUM_STRUCTURE_DEPTH nesting boundary.
func TestFromResourceTypeReflection_MaxDepth(t *testing.T) {
	buildNestedStructValue := func(levels int) any {
		currentType := reflect.StructOf(nil)
		for range levels {
			currentType = reflect.StructOf([]reflect.StructField{
				{
					Name: "Child",
					Type: currentType,
					Tag:  `json:"child"`,
				},
			})
		}
		return reflect.New(currentType).Elem().Interface()
	}

	testCases := []struct {
		name          string
		levels        int
		wantErrSubstr string
	}{
		// Allows nesting with exactly MAXIMUM_STRUCTURE_DEPTH dots in the resolved path.
		{
			name:   "at maximum depth",
			levels: MAXIMUM_STRUCTURE_DEPTH + 1,
		},
		// Rejects nesting when dots in the resolved path exceed MAXIMUM_STRUCTURE_DEPTH.
		{
			name:          "exceeds maximum depth",
			levels:        MAXIMUM_STRUCTURE_DEPTH + 2,
			wantErrSubstr: "maximum structure depth reached",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resourceType := buildNestedStructValue(tc.levels)

			_, err := FromResourceTypeReflection(resourceType)

			if tc.wantErrSubstr == "" {
				if err != nil {
					t.Errorf("FromResourceTypeReflection() unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("FromResourceTypeReflection() error = nil, want substring %q", tc.wantErrSubstr)
			}
			if !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("FromResourceTypeReflection() error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
			}
		})
	}
}
