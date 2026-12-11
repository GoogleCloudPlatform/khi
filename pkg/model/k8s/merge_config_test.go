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

package k8s

import (
	"bytes"
	"log/slog"
	"maps"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
)

// TestK8sManifestMergeConfigRegistry_Get verifies registered lookups, version isolation, and default fallback.
func TestK8sManifestMergeConfigRegistry_Get(t *testing.T) {
	defaultResolver := &structured.MergeConfigResolver{
		MergeStrategies: map[string]structured.MergeArrayStrategy{"metadata.finalizers": structured.MergeStrategyMerge},
		MergeKeys:       map[string]string{"metadata.finalizers": ""},
	}
	deploymentResolver := &structured.MergeConfigResolver{
		MergeStrategies: map[string]structured.MergeArrayStrategy{"spec.template.spec.containers": structured.MergeStrategyMerge},
		MergeKeys:       map[string]string{"spec.template.spec.containers": "name"},
	}
	hpaV1Resolver := &structured.MergeConfigResolver{
		MergeStrategies: map[string]structured.MergeArrayStrategy{"metadata.ownerReferences": structured.MergeStrategyMerge},
		MergeKeys:       map[string]string{"metadata.ownerReferences": "uid"},
	}
	hpaV2Resolver := &structured.MergeConfigResolver{
		MergeStrategies: map[string]structured.MergeArrayStrategy{"status.conditions": structured.MergeStrategyMerge},
		MergeKeys:       map[string]string{"status.conditions": "type"},
	}

	registry := &K8sManifestMergeConfigRegistry{
		defaultResolver: defaultResolver,
		mergeConfigResolvers: map[string]*structured.MergeConfigResolver{
			"apps/v1-deployment":                     deploymentResolver,
			"autoscaling/v1-horizontalpodautoscaler": hpaV1Resolver,
			"autoscaling/v2-horizontalpodautoscaler": hpaV2Resolver,
		},
	}

	testCases := []struct {
		name       string
		apiVersion string
		kind       string
		want       *structured.MergeConfigResolver
	}{
		// Returns the registered resolver when apiVersion and kind match an entry.
		{
			name:       "registered hit",
			apiVersion: "apps/v1",
			kind:       "deployment",
			want:       deploymentResolver,
		},
		// Falls back to the default resolver when apiVersion and kind are not registered.
		{
			name:       "unregistered fallback",
			apiVersion: "custom.example.com/v1",
			kind:       "widget",
			want:       defaultResolver,
		},
		// Keeps resolvers isolated by apiVersion when two entries share the same kind.
		{
			name:       "same kind distinct apiVersion",
			apiVersion: "autoscaling/v2",
			kind:       "horizontalpodautoscaler",
			want:       hpaV2Resolver,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := registry.Get(tc.apiVersion, tc.kind)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Get(%q, %q) mismatch (-want +got):\n%s", tc.apiVersion, tc.kind, diff)
			}
		})
	}
}

// TestK8sManifestMergeConfigRegistry_Register verifies initial registration, duplicate overwrite, and duplicate error logging.
func TestK8sManifestMergeConfigRegistry_Register(t *testing.T) {
	defaultResolver := &structured.MergeConfigResolver{
		MergeStrategies: map[string]structured.MergeArrayStrategy{"default": structured.MergeStrategyReplace},
		MergeKeys:       map[string]string{},
	}
	initialResolver := &structured.MergeConfigResolver{
		MergeStrategies: map[string]structured.MergeArrayStrategy{"spec.containers": structured.MergeStrategyMerge},
		MergeKeys:       map[string]string{"spec.containers": "name"},
	}
	overrideResolver := &structured.MergeConfigResolver{
		MergeStrategies: map[string]structured.MergeArrayStrategy{"spec.initContainers": structured.MergeStrategyMerge},
		MergeKeys:       map[string]string{"spec.initContainers": "name"},
	}

	testCases := []struct {
		name         string
		existing     map[string]*structured.MergeConfigResolver
		apiVersion   string
		kind         string
		resolver     *structured.MergeConfigResolver
		wantResolver *structured.MergeConfigResolver
		wantErrorLog bool
	}{
		// Registers a new apiVersion/kind pair without logging an error.
		{
			name:         "initial registration",
			existing:     map[string]*structured.MergeConfigResolver{},
			apiVersion:   "core/v1",
			kind:         "pod",
			resolver:     initialResolver,
			wantResolver: initialResolver,
			wantErrorLog: false,
		},
		// Overwrites an existing entry for the same apiVersion/kind and logs an error.
		{
			name: "duplicate registration overwrites",
			existing: map[string]*structured.MergeConfigResolver{
				"core/v1-pod": initialResolver,
			},
			apiVersion:   "core/v1",
			kind:         "pod",
			resolver:     overrideResolver,
			wantResolver: overrideResolver,
			wantErrorLog: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prevLogger := slog.Default()
			t.Cleanup(func() { slog.SetDefault(prevLogger) })

			var logBuf bytes.Buffer
			slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelError})))

			registry := &K8sManifestMergeConfigRegistry{
				defaultResolver:      defaultResolver,
				mergeConfigResolvers: maps.Clone(tc.existing),
			}

			registry.Register(tc.apiVersion, tc.kind, tc.resolver)

			got := registry.Get(tc.apiVersion, tc.kind)
			if diff := cmp.Diff(tc.wantResolver, got); diff != "" {
				t.Errorf("Get(%q, %q) after Register mismatch (-want +got):\n%s", tc.apiVersion, tc.kind, diff)
			}
			gotErrorLog := logBuf.Len() > 0
			if gotErrorLog != tc.wantErrorLog {
				t.Errorf("error log emitted = %v (log=%q), want %v", gotErrorLog, logBuf.String(), tc.wantErrorLog)
			}
		})
	}
}

// TestK8sManifestMergeConfigRegistry_ConcurrentGet verifies concurrent read-only Get calls remain race-free.
func TestK8sManifestMergeConfigRegistry_ConcurrentGet(t *testing.T) {
	workers, iterations := 16, 200
	if testing.Short() {
		workers, iterations = 4, 20
	}

	defaultResolver := &structured.MergeConfigResolver{
		MergeStrategies: map[string]structured.MergeArrayStrategy{"metadata.finalizers": structured.MergeStrategyMerge},
		MergeKeys:       map[string]string{},
	}
	podResolver := &structured.MergeConfigResolver{
		MergeStrategies: map[string]structured.MergeArrayStrategy{"spec.containers": structured.MergeStrategyMerge},
		MergeKeys:       map[string]string{"spec.containers": "name"},
	}
	registry := &K8sManifestMergeConfigRegistry{
		defaultResolver: defaultResolver,
		mergeConfigResolvers: map[string]*structured.MergeConfigResolver{
			"core/v1-pod": podResolver,
		},
	}

	var mismatchCount atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range iterations {
				if registry.Get("core/v1", "pod") != podResolver {
					mismatchCount.Add(1)
				}
				if registry.Get("custom/v1", "unknown") != defaultResolver {
					mismatchCount.Add(1)
				}
			}
		}()
	}
	wg.Wait()

	if got := mismatchCount.Load(); got != 0 {
		t.Errorf("concurrent Get() mismatch count = %d, want 0", got)
	}
}
