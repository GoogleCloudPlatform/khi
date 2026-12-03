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

package model

import (
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
)

// TestToSingularKindName verifies singularization of Kubernetes resource plural kind names.
func TestToSingularKindName(t *testing.T) {
	testCases := []struct {
		plural   string
		singular string
	}{
		{
			plural:   "pods",
			singular: "pod",
		},
		{
			plural:   "services",
			singular: "service",
		},
		{
			plural:   "ingresses",
			singular: "ingress",
		},
		{
			plural:   "clusterdnses",
			singular: "clusterdns",
		},
		{
			plural:   "csinodetopologies",
			singular: "csinodetopology",
		},
		{
			plural:   "entitlementidentities",
			singular: "entitlementidentity",
		},
		// Unknown -ses plural falls back to returning PluralKind unchanged.
		{
			plural:   "customses",
			singular: "customses",
		},
		// Unknown -ies plural falls back to returning PluralKind unchanged.
		{
			plural:   "customies",
			singular: "customies",
		},
		// Non-plural kind without a trailing s returns PluralKind unchanged.
		{
			plural:   "pod",
			singular: "pod",
		},
		// Empty PluralKind returns an empty string unchanged.
		{
			plural:   "",
			singular: "",
		},
	}
	for _, tc := range testCases {
		t.Run(fmt.Sprintf("plural:%s", tc.plural), func(t *testing.T) {
			o := KubernetesObjectOperation{PluralKind: tc.plural}

			got := o.GetSingularKindName()

			if got != tc.singular {
				t.Errorf("GetSingularKindName() = %q, want %q", got, tc.singular)
			}
		})
	}
}

// TestKubernetesObjectOperation_ResourcePath verifies lowercase resource path assembly across resource scopes and subresources.
func TestKubernetesObjectOperation_ResourcePath(t *testing.T) {
	testCases := []struct {
		name      string
		operation KubernetesObjectOperation
		want      string
	}{
		// Named namespaced resource formats a 4-part key ending in the resource name.
		{
			name: "named resource",
			operation: KubernetesObjectOperation{
				APIVersion: "v1",
				PluralKind: "pods",
				Namespace:  "default",
				Name:       "pod-1",
			},
			want: "v1#pod#default#pod-1",
		},
		// Collection operation with empty Name formats a 4-part key ending in @namespace.
		{
			name: "namespace-level operation without name",
			operation: KubernetesObjectOperation{
				APIVersion: "v1",
				PluralKind: "pods",
				Namespace:  "default",
			},
			want: "v1#pod#default#@namespace",
		},
		// Subresource with a resource name formats a 5-part key including the subresource.
		{
			name: "subresource with name",
			operation: KubernetesObjectOperation{
				APIVersion:      "v1",
				PluralKind:      "pods",
				Namespace:       "default",
				Name:            "pod-1",
				SubResourceName: "status",
			},
			want: "v1#pod#default#pod-1#status",
		},
		// Subresource takes priority over empty Name and preserves the empty name segment.
		{
			name: "subresource with empty name",
			operation: KubernetesObjectOperation{
				APIVersion:      "v1",
				PluralKind:      "pods",
				Namespace:       "default",
				SubResourceName: "binding",
			},
			want: "v1#pod#default##binding",
		},
		// Mixed-case APIVersion, kind, namespace, name, and subresource are lowercased.
		{
			name: "mixed-case fields lowercased",
			operation: KubernetesObjectOperation{
				APIVersion:      "Apps/V1",
				PluralKind:      "Deployments",
				Namespace:       "Kube-System",
				Name:            "My-App",
				SubResourceName: "Scale",
			},
			want: "apps/v1#deployment#kube-system#my-app#scale",
		},
		// Cluster-scoped resource with empty Namespace preserves the empty namespace segment.
		{
			name: "cluster-scoped empty namespace",
			operation: KubernetesObjectOperation{
				APIVersion: "v1",
				PluralKind: "nodes",
				Name:       "node-1",
			},
			want: "v1#node##node-1",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.operation.ResourcePath()

			if got != tc.want {
				t.Errorf("ResourcePath() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestKubernetesObjectOperation_Clone verifies shallow copying of operation fields and isolation of scalar mutations.
func TestKubernetesObjectOperation_Clone(t *testing.T) {
	// Clone returns a distinct struct pointer with equal fields and the same shared Verb pointer.
	t.Run("copies fields and shares Verb pointer", func(t *testing.T) {
		verb := &pb.Verb{Label: proto.String("Create")}
		orig := &KubernetesObjectOperation{
			APIVersion:      "v1",
			PluralKind:      "pods",
			Namespace:       "default",
			Name:            "nginx",
			SubResourceName: "status",
			Verb:            verb,
		}

		got := orig.Clone()

		if got == orig {
			t.Fatalf("Clone() returned the same pointer as original")
		}
		if got.Verb != orig.Verb {
			t.Errorf("Clone().Verb pointer = %p, want %p", got.Verb, orig.Verb)
		}
		if diff := cmp.Diff(orig, got, protocmp.Transform()); diff != "" {
			t.Errorf("Clone() mismatch (-want +got):\n%s", diff)
		}
	})

	// Mutating scalar string fields on the cloned struct leaves the original unchanged.
	t.Run("mutating cloned scalar fields leaves original unchanged", func(t *testing.T) {
		verb := &pb.Verb{Label: proto.String("Update")}
		orig := &KubernetesObjectOperation{
			APIVersion:      "v1",
			PluralKind:      "pods",
			Namespace:       "default",
			Name:            "nginx",
			SubResourceName: "status",
			Verb:            verb,
		}
		wantOrig := &KubernetesObjectOperation{
			APIVersion:      "v1",
			PluralKind:      "pods",
			Namespace:       "default",
			Name:            "nginx",
			SubResourceName: "status",
			Verb:            verb,
		}

		cloned := orig.Clone()
		cloned.APIVersion = "apps/v1"
		cloned.PluralKind = "deployments"
		cloned.Namespace = "kube-system"
		cloned.Name = "coredns"
		cloned.SubResourceName = "scale"

		if diff := cmp.Diff(wantOrig, orig, protocmp.Transform()); diff != "" {
			t.Errorf("original modified after mutating clone (-want +got):\n%s", diff)
		}
	})
}
