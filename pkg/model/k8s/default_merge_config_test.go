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
	"testing"

	appsv1 "k8s.io/api/apps/v1"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
)

// TestGenerateDefaultMergeConfig verifies default Kubernetes merge config generation and GVK lookups.
func TestGenerateDefaultMergeConfig(t *testing.T) {
	registry, err := GenerateDefaultMergeConfig()
	if err != nil {
		t.Fatalf("GenerateDefaultMergeConfig() unexpected error: %v", err)
	}

	testCases := []struct {
		name            string
		apiVersion      string
		kind            string
		fieldPath       string
		wantStrategy    structured.MergeArrayStrategy
		wantMergeKey    string
		wantMergeKeyErr bool
	}{
		// Resolves core/v1 pod container merge strategy and key via v1 -> core/v1 normalization.
		{
			name:         "core/v1 pod",
			apiVersion:   "core/v1",
			kind:         "pod",
			fieldPath:    "spec.containers",
			wantStrategy: structured.MergeStrategyMerge,
			wantMergeKey: "name",
		},
		// Falls back to the default resolver when looking up unnormalized v1 instead of core/v1.
		{
			name:            "unnormalized v1 pod falls back to default",
			apiVersion:      "v1",
			kind:            "pod",
			fieldPath:       "spec.containers",
			wantStrategy:    structured.MergeStrategyReplace,
			wantMergeKeyErr: true,
		},
		// Resolves named-group apps/v1 deployment container merge strategy and key.
		{
			name:         "apps/v1 deployment",
			apiVersion:   "apps/v1",
			kind:         "deployment",
			fieldPath:    "spec.template.spec.containers",
			wantStrategy: structured.MergeStrategyMerge,
			wantMergeKey: "name",
		},
		// Resolves autoscaling/v1 horizontalpodautoscaler without v2 status conditions rules.
		{
			name:            "autoscaling/v1 horizontalpodautoscaler",
			apiVersion:      "autoscaling/v1",
			kind:            "horizontalpodautoscaler",
			fieldPath:       "status.conditions",
			wantStrategy:    structured.MergeStrategyReplace,
			wantMergeKeyErr: true,
		},
		// Resolves autoscaling/v2 horizontalpodautoscaler status conditions merge strategy and key.
		{
			name:         "autoscaling/v2 horizontalpodautoscaler",
			apiVersion:   "autoscaling/v2",
			kind:         "horizontalpodautoscaler",
			fieldPath:    "status.conditions",
			wantStrategy: structured.MergeStrategyMerge,
			wantMergeKey: "type",
		},
		// Falls back to default ObjectMeta merge rules for unregistered resources.
		{
			name:         "unknown GVK uses default ObjectMeta resolver",
			apiVersion:   "custom.example.com/v1",
			kind:         "widget",
			fieldPath:    "metadata.ownerReferences",
			wantStrategy: structured.MergeStrategyMerge,
			wantMergeKey: "uid",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resolver := registry.Get(tc.apiVersion, tc.kind)
			gotStrategy := resolver.GetMergeArrayStrategy(tc.fieldPath)
			gotKey, keyErr := resolver.GetMergeKey(tc.fieldPath)

			if gotStrategy != tc.wantStrategy {
				t.Errorf("GetMergeArrayStrategy(%q) = %s, want %s", tc.fieldPath, gotStrategy, tc.wantStrategy)
			}
			if tc.wantMergeKeyErr {
				if keyErr == nil {
					t.Errorf("GetMergeKey(%q) error = nil, want non-nil", tc.fieldPath)
				}
				return
			}
			if keyErr != nil {
				t.Fatalf("GetMergeKey(%q) unexpected error: %v", tc.fieldPath, keyErr)
			}
			if gotKey != tc.wantMergeKey {
				t.Errorf("GetMergeKey(%q) = %s, want %s", tc.fieldPath, gotKey, tc.wantMergeKey)
			}
		})
	}
}

func TestBuilder(t *testing.T) {
	builder := appsv1.SchemeBuilder
	fmt.Println(builder)
}
