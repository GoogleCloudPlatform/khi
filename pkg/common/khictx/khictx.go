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

package khictx

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khierrors"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
)

// GetValue retrieves a typed value from the context.
// Returns an error wrapping khierrors.ErrNotFound when no value (or a nil interface value) is stored for key, or wrapping khierrors.ErrTypeConversionFailed when the stored value cannot be converted to type T.
func GetValue[T any](ctx context.Context, key typedmap.TypedKey[T]) (T, error) {
	var zero T
	valueAny := ctx.Value(key)
	if valueAny == nil {
		return zero, fmt.Errorf("value not found for key: %s: %w", key.Key(), khierrors.ErrNotFound)
	}

	value, convertible := valueAny.(T)
	if !convertible {
		return zero, fmt.Errorf("value of type %T cannot be converted to type %s: %w", valueAny, reflect.TypeFor[T]().String(), khierrors.ErrTypeConversionFailed)
	}
	return value, nil
}

// WithValue returns a new context with the provided value stored under the given key.
// Logs an error when a nil interface or nil pointer value is stored, though the value is still stored in the context (a nil interface causes GetValue to return khierrors.ErrNotFound).
func WithValue[T any](ctx context.Context, key typedmap.TypedKey[T], value T) context.Context {
	reflectedValue := reflect.ValueOf(value)
	if !reflectedValue.IsValid() || (reflectedValue.Kind() == reflect.Pointer && reflectedValue.IsNil()) {
		slog.ErrorContext(ctx, fmt.Sprintf("WithValue got a nil value for key %s of type %s. Assigning a nil value on context is discouraged.", key.Key(), reflect.TypeFor[T]().String()))
	}
	return context.WithValue(ctx, key, value)
}

// MustGetValue retrieves a typed value from the context.
// Panics if the value doesn't exist or can't be converted to type T.
func MustGetValue[T any](ctx context.Context, key typedmap.TypedKey[T]) T {
	value, err := GetValue(ctx, key)
	if err != nil {
		panic(fmt.Sprintf("MustGetValue failed: %v", err))
	}
	return value
}
