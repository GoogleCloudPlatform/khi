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

package inspectiontaskbase

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	// CacheScopeInspection keeps the cached value in InspectionSharedMap, so it is reused across dry runs and the run of the same inspection.
	// This is the zero value and the default.
	// To release resources when the inspection finishes, register a cleanup callback on khictx.MustGetValue(ctx, inspectioncore.InspectionContext) using context.AfterFunc inside Compute.
	CacheScopeInspection CacheScope = iota
	// CacheScopeGlobal keeps the cached value in GlobalSharedMap, so it is reused across inspections.
	CacheScopeGlobal
)

// CacheScope is the lifetime of the value cached by a task defined with DefineCachedTask.
type CacheScope int

// CachedTaskSpec holds the cache scope and the functions of a task defined with DefineCachedTask.
type CachedTaskSpec[T any] struct {
	// Scope is the lifetime of the cached value. The zero value caches the value per inspection.
	Scope CacheScope
	// InputDigest returns a string that identifies the inputs. Compute runs only when the effective digest (combining this value with any registered CacheVersionProviders) differs from the cached value.
	InputDigest func(ctx context.Context) string
	// Compute computes the value from the inputs. An error is returned from the task and is not cached.
	Compute func(ctx context.Context) (T, error)
}

// cachedEntry is the value cached by a task defined with DefineCachedTask together with the digest of its inputs.
type cachedEntry[T any] struct {
	inputDigest      string
	value            T
	pendingApprovals []popup.ConfirmRequest
}

// DefineCachedTask defines a task with a Binder that reuses the previously computed value while the effective digest of its inputs and registered CacheVersionProviders is unchanged.
// bind declares the inputs on the Binder and returns the spec whose functions read them. Only the latest value is kept.
func DefineCachedTask[T any](taskID taskid.TaskImplementationID[T], bind func(b *coretask.Binder) CachedTaskSpec[T], labelOpts ...coretask.LabelOpt) coretask.Task[T] {
	return coretask.Define(taskID, func(b *coretask.Binder) func(ctx context.Context) (T, error) {
		spec := bind(b)
		sharedMapKey := spec.Scope.sharedMapKey()
		cacheKey := typedmap.NewTypedKey[cachedEntry[T]](fmt.Sprintf("cached-entry-%s", taskID.String()))
		return func(ctx context.Context) (T, error) {
			sharedMap := khictx.MustGetValue(ctx, sharedMapKey)
			inputDigest := effectiveInputDigest(ctx, spec.InputDigest(ctx))
			if cached, found := typedmap.Get(sharedMap, cacheKey); found && cached.inputDigest == inputDigest {
				recordPendingApprovals(ctx, cached.pendingApprovals)
				return cached.value, nil
			}
			value, pendingApprovals, err := computeWithPendingCapture(ctx, spec.Compute)
			if err != nil {
				return *new(T), err
			}
			typedmap.Set(sharedMap, cacheKey, cachedEntry[T]{
				inputDigest:      inputDigest,
				value:            value,
				pendingApprovals: pendingApprovals,
			})
			return value, nil
		}
	}, labelOpts...)
}

// sharedMapKey returns the context key of the shared map that stores values cached with the scope.
// It panics for values other than the declared CacheScope constants because they indicate a programming error.
func (s CacheScope) sharedMapKey() typedmap.TypedKey[*typedmap.TypedMap] {
	switch s {
	case CacheScopeInspection:
		return inspectioncore.InspectionSharedMap
	case CacheScopeGlobal:
		return inspectioncore.GlobalSharedMap
	default:
		panic(fmt.Sprintf("unknown CacheScope %d", int(s)))
	}
}

// effectiveInputDigest combines baseDigest with all non-nil CacheVersionProviders registered on ctx using length-prefixed framing to prevent boundary collisions.
func effectiveInputDigest(ctx context.Context, baseDigest string) string {
	providersPtr, err := khictx.GetValue(ctx, inspectioncore.CacheVersionProvidersContextKey)
	if err != nil || providersPtr == nil {
		return baseDigest
	}
	var sb strings.Builder
	for _, provider := range *providersPtr {
		if provider == nil {
			continue
		}
		if sb.Len() == 0 {
			writeLengthPrefixed(&sb, baseDigest)
		}
		writeLengthPrefixed(&sb, provider())
	}
	if sb.Len() == 0 {
		return baseDigest
	}
	return sb.String()
}

func writeLengthPrefixed(sb *strings.Builder, value string) {
	sb.WriteString(strconv.Itoa(len(value)))
	sb.WriteByte(':')
	sb.WriteString(value)
}

func recordPendingApprovals(ctx context.Context, approvals []popup.ConfirmRequest) {
	if len(approvals) == 0 {
		return
	}
	collector, ok := popup.PendingCollectorFromContext(ctx)
	if !ok {
		return
	}
	for _, req := range approvals {
		collector.Record(req)
	}
}

func computeWithPendingCapture[T any](ctx context.Context, compute func(context.Context) (T, error)) (T, []popup.ConfirmRequest, error) {
	parentCollector, hasCollector := popup.PendingCollectorFromContext(ctx)
	if !hasCollector {
		val, err := compute(ctx)
		return val, nil, err
	}
	computeCtx, childCollector := popup.WithPendingCollector(ctx)
	val, err := compute(computeCtx)
	pending := childCollector.List()
	for _, req := range pending {
		parentCollector.Record(req)
	}
	return val, pending, err
}
