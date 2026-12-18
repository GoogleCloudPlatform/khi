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
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
)

// MAXIMUM_STRUCTURE_DEPTH is the maximum nesting depth allowed when reflecting Kubernetes resource types.
const MAXIMUM_STRUCTURE_DEPTH = 100

// FromResourceTypeReflection constructs a MergeConfigResolver by inspecting JSON and strategic merge patch tags on resourceType.
func FromResourceTypeReflection(resourceType interface{}) (*structured.MergeConfigResolver, error) {
	result := &structured.MergeConfigResolver{
		MergeStrategies: make(map[string]structured.MergeArrayStrategy),
		MergeKeys:       map[string]string{},
	}
	refType := reflect.TypeOf(resourceType)
	err := resolveTypeRecursive("", refType, result)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func resolveTypeRecursive(path string, current reflect.Type, resolver *structured.MergeConfigResolver) error {
	if strings.Count(path, ".") > MAXIMUM_STRUCTURE_DEPTH {
		return fmt.Errorf("maximum structure depth reached. is this a recursive structure?")
	}
	switch current.Kind() {
	case reflect.Struct:
		return resolveStructFields(path, current, resolver)
	case reflect.Chan, reflect.Ptr:
		return fmt.Errorf("unsupported kind %s", current.Kind())
	default:
		return nil
	}
}

func resolveStructFields(path string, structType reflect.Type, resolver *structured.MergeConfigResolver) error {
	fieldCount := structType.NumField()
	for i := 0; i < fieldCount; i++ {
		if err := resolveStructField(path, structType.Field(i), resolver); err != nil {
			return err
		}
	}
	return nil
}

func resolveStructField(path string, field reflect.StructField, resolver *structured.MergeConfigResolver) error {
	jsonTag, ok := field.Tag.Lookup("json")
	if !ok {
		return nil
	}
	jsonSegments := strings.Split(jsonTag, ",")
	if slices.Contains(jsonSegments, "inline") {
		return resolveTypeRecursive(path, field.Type, resolver)
	}
	jsonName := jsonSegments[0]
	if jsonName == "-" {
		return nil
	}
	jsonFieldPath := jsonName
	if path != "" {
		jsonFieldPath = fmt.Sprintf("%s.%s", path, jsonName)
	}
	switch field.Type.Kind() {
	case reflect.Slice, reflect.Array:
		return resolveSliceOrArrayField(jsonFieldPath, field, resolver)
	case reflect.Struct:
		return resolveTypeRecursive(jsonFieldPath, field.Type, resolver)
	case reflect.Ptr:
		return resolveTypeRecursive(jsonFieldPath, field.Type.Elem(), resolver)
	default:
		return nil
	}
}

func resolveSliceOrArrayField(jsonFieldPath string, field reflect.StructField, resolver *structured.MergeConfigResolver) error {
	if field.Tag.Get("patchStrategy") == "merge" {
		resolver.MergeStrategies[jsonFieldPath] = structured.MergeStrategyMerge
		resolver.MergeKeys[jsonFieldPath] = field.Tag.Get("patchMergeKey")
	} else {
		resolver.MergeStrategies[jsonFieldPath] = structured.MergeStrategyReplace
	}
	return resolveTypeRecursive(jsonFieldPath+".[]", field.Type.Elem(), resolver)
}
