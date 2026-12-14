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

package k8saudit_impl

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testchangeset"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

// TestResourceOwnerReferenceTimelineMapperTask_ProcessLog verifies that owner references in the resource body are mapped correctly to timeline aliases.
func TestResourceOwnerReferenceTimelineMapperTask_ProcessLog(t *testing.T) {
	task := &resourceOwnerReferenceTimelineMapperTaskSetting{
		nonNamespacedOwnerTypes: map[string]struct{}{
			"core/v1#node": {},
		},
	}

	parseYAML := func(yamlStr string) *structured.NodeReader {
		if yamlStr == "" {
			return nil
		}
		node, err := structured.FromYAML(yamlStr)
		if err != nil {
			t.Fatalf("failed to parse YAML: %v", err)
		}
		return structured.NewNodeReader(node)
	}

	tests := []struct {
		name     string
		yaml     string
		isDryRun bool
		assert   func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context)
	}{
		{
			name: "No Owner References",
			yaml: `
metadata:
  name: nginx
  namespace: default
`,
			assert: func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context) {
				ownerPath := MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
					APIVersion: "apps/v1",
					Kind:       "replicaset",
					Namespace:  "default",
					Name:       "nginx-replicaset",
				})
				expectedTargetPath := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath, "nginx[kind:pod]")

				testchangeset.AssertTimeline(t, cs).
					HasNoAlias(expectedTargetPath)
			},
		},
		{
			name: "Single Owner (Namespaced)",
			yaml: `
metadata:
  name: nginx
  namespace: default
  ownerReferences:
  - apiVersion: apps/v1
    kind: ReplicaSet
    name: nginx-replicaset
    uid: 12345
`,
			assert: func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context) {
				aliasPath := MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
					APIVersion: "core/v1",
					Kind:       "pod",
					Namespace:  "default",
					Name:       "nginx",
				})
				ownerPath := MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
					APIVersion: "apps/v1",
					Kind:       "replicaset",
					Namespace:  "default",
					Name:       "nginx-replicaset",
				})
				expectedTargetPath := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath, "nginx[kind:pod]")

				testchangeset.AssertTimeline(t, cs).
					HasAlias(expectedTargetPath, aliasPath)
			},
		},
		{
			name: "Single Owner (Cluster Scoped)",
			yaml: `
metadata:
  name: nginx
  namespace: default
  ownerReferences:
  - apiVersion: v1
    kind: Node
    name: node-1
    uid: 67890
`,
			assert: func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context) {
				aliasPath := MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
					APIVersion: "core/v1",
					Kind:       "pod",
					Namespace:  "default",
					Name:       "nginx",
				})
				ownerPath := MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
					APIVersion: "core/v1",
					Kind:       "node",
					Namespace:  "cluster-scope",
					Name:       "node-1",
				})
				expectedTargetPath := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath, "nginx[kind:pod]")

				testchangeset.AssertTimeline(t, cs).
					HasAlias(expectedTargetPath, aliasPath)
			},
		},
		{
			name: "Multiple Owners",
			yaml: `
metadata:
  name: nginx
  namespace: default
  ownerReferences:
  - apiVersion: apps/v1
    kind: ReplicaSet
    name: nginx-replicaset
  - apiVersion: v1
    kind: Node
    name: node-1
`,
			assert: func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context) {
				aliasPath := MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
					APIVersion: "core/v1",
					Kind:       "pod",
					Namespace:  "default",
					Name:       "nginx",
				})
				ownerPath1 := MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
					APIVersion: "apps/v1",
					Kind:       "replicaset",
					Namespace:  "default",
					Name:       "nginx-replicaset",
				})
				expectedTargetPath1 := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath1, "nginx[kind:pod]")

				ownerPath2 := MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
					APIVersion: "core/v1",
					Kind:       "node",
					Namespace:  "cluster-scope",
					Name:       "node-1",
				})
				expectedTargetPath2 := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath2, "nginx[kind:pod]")

				testchangeset.AssertTimeline(t, cs).
					HasAlias(expectedTargetPath1, aliasPath).
					HasAlias(expectedTargetPath2, aliasPath)
			},
		},
		{
			name: "Missing Fields",
			yaml: `
metadata:
  name: nginx
  namespace: default
  ownerReferences:
  - apiVersion: apps/v1
    # Missing kind
    name: nginx-replicaset
  - kind: ReplicaSet
    # Missing apiVersion
    name: nginx-replicaset
  - apiVersion: apps/v1
    kind: ReplicaSet
    # Missing name
`,
			assert: func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context) {
				ownerPath := MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
					APIVersion: "apps/v1",
					Kind:       "replicaset",
					Namespace:  "default",
					Name:       "nginx-replicaset",
				})
				expectedTargetPath := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath, "nginx[kind:pod]")

				testchangeset.AssertTimeline(t, cs).
					HasNoAlias(expectedTargetPath)
			},
		},
		{
			name: "Nil Body",
			yaml: "",
			assert: func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context) {
				ownerPath := MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
					APIVersion: "apps/v1",
					Kind:       "replicaset",
					Namespace:  "default",
					Name:       "nginx-replicaset",
				})
				expectedTargetPath := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath, "nginx[kind:pod]")

				testchangeset.AssertTimeline(t, cs).
					HasNoAlias(expectedTargetPath)
			},
		},
		{
			name:     "DryRun log should be ignored",
			isDryRun: true,
			yaml: `
metadata:
  name: nginx
  namespace: default
  ownerReferences:
  - apiVersion: apps/v1
    kind: ReplicaSet
    name: nginx-replicaset
    uid: uid-1
`,
			assert: func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context) {
				ownerPath := MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
					APIVersion: "apps/v1",
					Kind:       "replicaset",
					Namespace:  "default",
					Name:       "nginx-replicaset",
				})
				expectedTargetPath := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath, "nginx[kind:pod]")

				testchangeset.AssertTimeline(t, cs).
					HasNoAlias(expectedTargetPath)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			builder := khifilev6.NewTestBuilder(id.NewGenerator())
			ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
			nodeReader := parseYAML(tc.yaml)

			logObj := testlog.NewMockLog(
				time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
				k8saudit.K8sAuditLogFieldSet{
					Principal:    "user-1",
					APIVersion:   "core/v1",
					PluralKind:   "pods",
					ResourceName: "nginx",
					Namespace:    "default",
					ClusterName:  "k8s",
					Verb:         k8saudit.VerbUpdate,
					IsDryRun:     tc.isDryRun,
				},
			)

			targetResource := &k8saudit.ResourceIdentity{
				APIVersion: "core/v1",
				Kind:       "pod",
				Namespace:  "default",
				Name:       "nginx",
			}

			groupSet := k8saudit.RelatedGroupSet{
				Roles: map[string]*k8saudit.ResourceManifestLogGroup{
					"target": {
						Resource: targetResource,
						Logs: []*k8saudit.ResourceManifestLog{
							{Log: logObj, ResourceBodyReader: nodeReader},
						},
					},
				},
			}

			event := k8saudit.MultiGroupLogEvent{
				Log:              logObj,
				GroupRole:        "target",
				ResourceIdentity: targetResource,
				EventType:        k8saudit.ChangeEventTypeModification,
				GroupSet:         groupSet,
			}

			cs, _, err := task.ProcessLog(ctx, event, struct{}{})
			if err != nil {
				t.Fatalf("ProcessLog() failed: %v", err)
			}

			tc.assert(t, cs, ctx)
		})
	}
}

// TestResourceOwnerReferenceTimelineMapperTask_ProcessLog_PodOwnedByName verifies that resources owned by the Pod with the same name are linked to the Pod without their manifests.
func TestResourceOwnerReferenceTimelineMapperTask_ProcessLog_PodOwnedByName(t *testing.T) {
	task := &resourceOwnerReferenceTimelineMapperTaskSetting{
		nonNamespacedOwnerTypes: map[string]struct{}{
			"core/v1#node": {},
		},
		podOwnedTypesByName: map[string]struct{}{
			"cilium.io#ciliumendpoint": {},
		},
	}

	ciliumEndpoint := &k8saudit.ResourceIdentity{
		APIVersion: "cilium.io/v2",
		Kind:       "ciliumendpoint",
		Namespace:  "default",
		Name:       "nginx",
	}
	configMap := &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "configmap",
		Namespace:  "default",
		Name:       "nginx",
	}
	podPath := func(ctx context.Context) *khifilev6.TimelinePath {
		return MustResolveTimelinePath(ctx, "k8s", &k8saudit.ResourceIdentity{
			APIVersion: "core/v1",
			Kind:       "pod",
			Namespace:  "default",
			Name:       "nginx",
		})
	}

	parseYAML := func(yamlStr string) *structured.NodeReader {
		if yamlStr == "" {
			return nil
		}
		node, err := structured.FromYAML(yamlStr)
		if err != nil {
			t.Fatalf("failed to parse YAML: %v", err)
		}
		return structured.NewNodeReader(node)
	}

	tests := []struct {
		name     string
		target   *k8saudit.ResourceIdentity
		yaml     string
		isDryRun bool
		assert   func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context)
	}{
		{
			name:   "CiliumEndpoint without manifest is linked to the Pod with the same name",
			target: ciliumEndpoint,
			assert: func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context) {
				ownedPath := k8saudit.MustOwnedResourceTimeline(ctx, podPath(ctx), "nginx[kind:ciliumendpoint]")
				targetPath := MustResolveTimelinePath(ctx, "k8s", ciliumEndpoint)

				testchangeset.AssertTimeline(t, cs).
					HasAlias(ownedPath, targetPath)
			},
		},
		{
			name:   "CiliumEndpoint owned by the Pod in its manifest is linked to the same alias",
			target: ciliumEndpoint,
			yaml: `
metadata:
  name: nginx
  namespace: default
  ownerReferences:
  - apiVersion: v1
    kind: Pod
    name: nginx
    uid: uid-1
`,
			assert: func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context) {
				ownedPath := k8saudit.MustOwnedResourceTimeline(ctx, podPath(ctx), "nginx[kind:ciliumendpoint]")
				targetPath := MustResolveTimelinePath(ctx, "k8s", ciliumEndpoint)

				testchangeset.AssertTimeline(t, cs).
					HasAlias(ownedPath, targetPath)
				if got := len(cs.Aliases); got != 1 {
					t.Errorf("len(cs.Aliases) = %d, want 1", got)
				}
			},
		},
		{
			name:   "resource of another type without manifest is not linked to the Pod",
			target: configMap,
			assert: func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context) {
				ownedPath := k8saudit.MustOwnedResourceTimeline(ctx, podPath(ctx), "nginx[kind:configmap]")

				testchangeset.AssertTimeline(t, cs).
					HasNoAlias(ownedPath)
			},
		},
		{
			name:     "dry run request for CiliumEndpoint is not linked",
			target:   ciliumEndpoint,
			isDryRun: true,
			assert: func(t *testing.T, cs *khifilev6.TimelineChangeSet, ctx context.Context) {
				ownedPath := k8saudit.MustOwnedResourceTimeline(ctx, podPath(ctx), "nginx[kind:ciliumendpoint]")

				testchangeset.AssertTimeline(t, cs).
					HasNoAlias(ownedPath)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			builder := khifilev6.NewTestBuilder(id.NewGenerator())
			ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)

			logObj := testlog.NewMockLog(
				time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
				k8saudit.K8sAuditLogFieldSet{
					Principal:    "system:node:test-node",
					APIVersion:   tc.target.APIVersion,
					ResourceName: tc.target.Name,
					Namespace:    tc.target.Namespace,
					ClusterName:  "k8s",
					Verb:         k8saudit.VerbCreate,
					IsDryRun:     tc.isDryRun,
				},
			)

			groupSet := k8saudit.RelatedGroupSet{
				Roles: map[string]*k8saudit.ResourceManifestLogGroup{
					"target": {
						Resource: tc.target,
						Logs: []*k8saudit.ResourceManifestLog{
							{Log: logObj, ResourceBodyReader: parseYAML(tc.yaml)},
						},
					},
				},
			}

			event := k8saudit.MultiGroupLogEvent{
				Log:              logObj,
				GroupRole:        "target",
				ResourceIdentity: tc.target,
				EventType:        k8saudit.ChangeEventTypeCreation,
				GroupSet:         groupSet,
			}

			cs, _, err := task.ProcessLog(ctx, event, struct{}{})
			if err != nil {
				t.Fatalf("ProcessLog() failed: %v", err)
			}

			tc.assert(t, cs, ctx)
		})
	}
}

// TestIsOwnedByPodWithSameName verifies that only namespaced resources of the declared types are treated as owned by the Pod with the same name.
func TestIsOwnedByPodWithSameName(t *testing.T) {
	task := &resourceOwnerReferenceTimelineMapperTaskSetting{
		podOwnedTypesByName: map[string]struct{}{
			"cilium.io#ciliumendpoint": {},
		},
	}

	testCases := []struct {
		desc     string
		identity *k8saudit.ResourceIdentity
		want     bool
	}{
		{
			desc:     "namespaced CiliumEndpoint",
			identity: &k8saudit.ResourceIdentity{APIVersion: "cilium.io/v2", Kind: "ciliumendpoint", Namespace: "default", Name: "nginx"},
			want:     true,
		},
		{
			desc:     "resource of a type not declared",
			identity: &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "configmap", Namespace: "default", Name: "nginx"},
			want:     false,
		},
		{
			desc:     "CiliumEndpoint in the cluster scope",
			identity: &k8saudit.ResourceIdentity{APIVersion: "cilium.io/v2", Kind: "ciliumendpoint", Namespace: k8saudit.ClusterScopeNamespace, Name: "nginx"},
			want:     false,
		},
		{
			desc:     "CiliumEndpoint without a namespace",
			identity: &k8saudit.ResourceIdentity{APIVersion: "cilium.io/v2", Kind: "ciliumendpoint", Name: "nginx"},
			want:     false,
		},
		{
			desc:     "subresource of a CiliumEndpoint",
			identity: &k8saudit.ResourceIdentity{APIVersion: "cilium.io/v2", Kind: "ciliumendpoint", Namespace: "default", Name: "nginx", SubresourceName: "status"},
			want:     false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if got := task.isOwnedByPodWithSameName(tc.identity); got != tc.want {
				t.Errorf("isOwnedByPodWithSameName() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestResourceOwnerReferenceTimelineMapperTask_ResolveRelatedGroupSets verifies that only Resource groups are included while Namespace and Subresource groups are skipped.
func TestResourceOwnerReferenceTimelineMapperTask_ResolveRelatedGroupSets(t *testing.T) {
	task := &resourceOwnerReferenceTimelineMapperTaskSetting{}

	testCases := []struct {
		name       string
		identities []*k8saudit.ResourceIdentity
		wantKeys   []string
	}{
		// Excludes namespace-wide and subresource groups such as /scale and /status while retaining standard resources.
		{
			name: "filters out namespace and subresource groups",
			identities: []*k8saudit.ResourceIdentity{
				{
					APIVersion: "apps/v1",
					Kind:       "replicaset",
					Namespace:  "default",
					Name:       "my-rs",
				},
				{
					APIVersion:      "apps/v1",
					Kind:            "replicaset",
					Namespace:       "default",
					Name:            "my-rs",
					SubresourceName: "scale",
				},
				{
					APIVersion:      "core/v1",
					Kind:            "pod",
					Namespace:       "default",
					Name:            "my-pod",
					SubresourceName: "status",
				},
				{
					APIVersion: "core/v1",
					Kind:       "pod",
					Namespace:  "default",
				},
			},
			wantKeys: []string{
				"apiVersion=apps/v1,kind=replicaset,ns=default,name=my-rs",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			groupedLogs := k8saudit.ResourceManifestLogGroupMap{}
			for _, res := range tc.identities {
				groupedLogs[res.String()] = &k8saudit.ResourceManifestLogGroup{
					Resource: res,
				}
			}

			gotSets, err := task.ResolveRelatedGroupSets(t.Context(), groupedLogs)
			if err != nil {
				t.Fatalf("ResolveRelatedGroupSets() returned unexpected error: %v", err)
			}

			gotKeys := make([]string, 0, len(gotSets))
			for _, gs := range gotSets {
				gotKeys = append(gotKeys, gs.Roles["target"].Resource.String())
			}
			slices.Sort(gotKeys)

			if diff := cmp.Diff(tc.wantKeys, gotKeys); diff != "" {
				t.Errorf("ResolveRelatedGroupSets() keys mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestResourceOwnerReferenceTimelineMapperTask_ProcessLog_SkipsNonResource verifies that ProcessLog emits no aliases for subresource or namespace-level identities even when ownerReferences are present.
func TestResourceOwnerReferenceTimelineMapperTask_ProcessLog_SkipsNonResource(t *testing.T) {
	task := &resourceOwnerReferenceTimelineMapperTaskSetting{
		nonNamespacedOwnerTypes: map[string]struct{}{
			"core/v1#node": {},
		},
	}

	scaleManifestYAML := `
metadata:
  name: my-rs
  namespace: default
  ownerReferences:
  - apiVersion: apps/v1
    kind: Deployment
    name: my-deploy
`
	bodyNode, err := structured.FromYAML(scaleManifestYAML)
	if err != nil {
		t.Fatalf("failed to parse YAML: %v", err)
	}
	bodyReader := structured.NewNodeReader(bodyNode)

	testCases := []struct {
		name     string
		identity *k8saudit.ResourceIdentity
	}{
		// Emits no alias for a /scale subresource whose response copies the parent ownerReferences.
		{
			name: "scale subresource with ownerReferences",
			identity: &k8saudit.ResourceIdentity{
				APIVersion:      "apps/v1",
				Kind:            "replicaset",
				Namespace:       "default",
				Name:            "my-rs",
				SubresourceName: "scale",
			},
		},
		// Emits no alias for a namespace-wide identity with empty resource name.
		{
			name: "namespace-wide identity",
			identity: &k8saudit.ResourceIdentity{
				APIVersion: "apps/v1",
				Kind:       "replicaset",
				Namespace:  "default",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			builder := khifilev6.NewTestBuilder(id.NewGenerator())
			ctx := khictx.WithValue(t.Context(), inspectioncore.Builder, builder)
			logObj := testlog.NewMockLog(
				time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
				k8saudit.K8sAuditLogFieldSet{
					Principal:       "user-1",
					APIVersion:      tc.identity.APIVersion,
					PluralKind:      "replicasets",
					ResourceName:    tc.identity.Name,
					Namespace:       tc.identity.Namespace,
					SubresourceName: tc.identity.SubresourceName,
					ClusterName:     "k8s",
					Verb:            k8saudit.VerbUpdate,
				},
			)
			groupSet := k8saudit.RelatedGroupSet{
				Roles: map[string]*k8saudit.ResourceManifestLogGroup{
					"target": {
						Resource: tc.identity,
						Logs:     []*k8saudit.ResourceManifestLog{{Log: logObj, ResourceBodyReader: bodyReader}},
					},
				},
			}
			event := k8saudit.MultiGroupLogEvent{
				Log:              logObj,
				GroupRole:        "target",
				ResourceIdentity: tc.identity,
				EventType:        k8saudit.ChangeEventTypeModification,
				GroupSet:         groupSet,
			}

			cs, _, err := task.ProcessLog(ctx, event, struct{}{})
			if err != nil {
				t.Fatalf("ProcessLog() returned unexpected error: %v", err)
			}

			if got := len(cs.Aliases); got != 0 {
				t.Errorf("len(cs.Aliases) = %d, want 0", got)
			}
		})
	}
}

// TestOwnerReferenceAliasDisambiguator_OwnedResourceTimelineName verifies minimal default naming and deterministic apiVersion/namespace disambiguation when collisions exist.
func TestOwnerReferenceAliasDisambiguator_OwnedResourceTimelineName(t *testing.T) {
	testCases := []struct {
		name       string
		identities []*k8saudit.ResourceIdentity
		target     *k8saudit.ResourceIdentity
		owner      *k8saudit.ResourceIdentity
		want       string
	}{
		// Preserves the concise "<name>[kind:<kind>]" format when no colliding resource exists, even with a subresource group present.
		{
			name: "no collision with parent and subresource group",
			identities: []*k8saudit.ResourceIdentity{
				{APIVersion: "apps/v1", Kind: "replicaset", Namespace: "default", Name: "my-rs"},
				{APIVersion: "apps/v1", Kind: "replicaset", Namespace: "default", Name: "my-rs", SubresourceName: "scale"},
			},
			target: &k8saudit.ResourceIdentity{APIVersion: "apps/v1", Kind: "replicaset", Namespace: "default", Name: "my-rs"},
			owner:  &k8saudit.ResourceIdentity{APIVersion: "apps/v1", Kind: "deployment", Namespace: "default", Name: "my-deploy"},
			want:   "my-rs[kind:replicaset]",
		},
		// Preserves the concise "<name>[kind:<kind>]" format under a cluster-scoped owner when the resource exists in only one namespace.
		{
			name: "single namespace resource under cluster-scoped owner stays unqualified",
			identities: []*k8saudit.ResourceIdentity{
				{APIVersion: "core/v1", Kind: "pod", Namespace: "default", Name: "nginx"},
			},
			target: &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "pod", Namespace: "default", Name: "nginx"},
			owner:  &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "node", Namespace: k8saudit.ClusterScopeNamespace, Name: "node-1"},
			want:   "nginx[kind:pod]",
		},
		// Appends apiVersion when multiple distinct APIVersions share the same namespace, kind, and name.
		{
			name: "multi-apiVersion collision appends apiVersion",
			identities: []*k8saudit.ResourceIdentity{
				{APIVersion: "example.com/v1alpha1", Kind: "widget", Namespace: "default", Name: "my-widget"},
				{APIVersion: "example.com/v1", Kind: "widget", Namespace: "default", Name: "my-widget"},
			},
			target: &k8saudit.ResourceIdentity{APIVersion: "example.com/v1alpha1", Kind: "widget", Namespace: "default", Name: "my-widget"},
			owner:  &k8saudit.ResourceIdentity{APIVersion: "apps/v1", Kind: "deployment", Namespace: "default", Name: "ctrl"},
			want:   "my-widget[kind:widget,apiVersion:example.com/v1alpha1]",
		},
		// Appends namespace when identically named resources exist across namespaces and the owner is in a different scope such as cluster-scope.
		{
			name: "cross-namespace collision under cluster-scoped owner appends namespace",
			identities: []*k8saudit.ResourceIdentity{
				{APIVersion: "core/v1", Kind: "pod", Namespace: "ns-a", Name: "nginx"},
				{APIVersion: "core/v1", Kind: "pod", Namespace: "ns-b", Name: "nginx"},
			},
			target: &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "pod", Namespace: "ns-a", Name: "nginx"},
			owner:  &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "node", Namespace: k8saudit.ClusterScopeNamespace, Name: "node-1"},
			want:   "nginx[kind:pod,namespace:ns-a]",
		},
		// Omits namespace qualifier under a same-namespace owner because owner paths already separate namespaces.
		{
			name: "cross-namespace resources under same-namespace owner stay unqualified",
			identities: []*k8saudit.ResourceIdentity{
				{APIVersion: "core/v1", Kind: "pod", Namespace: "ns-a", Name: "web-0"},
				{APIVersion: "core/v1", Kind: "pod", Namespace: "ns-b", Name: "web-0"},
			},
			target: &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "pod", Namespace: "ns-a", Name: "web-0"},
			owner:  &k8saudit.ResourceIdentity{APIVersion: "apps/v1", Kind: "statefulset", Namespace: "ns-a", Name: "web"},
			want:   "web-0[kind:pod]",
		},
		// Normalizes empty cluster-scoped namespace to cluster-scope so a cluster-scoped resource matches a cluster-scoped owner without redundant suffix while a namespaced peer gets disambiguated.
		{
			name: "empty cluster-scoped resource alongside namespaced peer under cluster-scoped owner",
			identities: []*k8saudit.ResourceIdentity{
				{APIVersion: "example.com/v1", Kind: "item", Namespace: "", Name: "shared"},
				{APIVersion: "example.com/v1", Kind: "item", Namespace: "ns-a", Name: "shared"},
			},
			target: &k8saudit.ResourceIdentity{APIVersion: "example.com/v1", Kind: "item", Namespace: "", Name: "shared"},
			owner:  &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "node", Namespace: k8saudit.ClusterScopeNamespace, Name: "node-1"},
			want:   "shared[kind:item]",
		},
		// Appends both apiVersion and namespace qualifiers when both collision dimensions occur simultaneously under a cluster-scoped owner.
		{
			name: "combined apiVersion and cross-namespace collision appends both qualifiers",
			identities: []*k8saudit.ResourceIdentity{
				{APIVersion: "example.com/v1alpha1", Kind: "widget", Namespace: "ns-a", Name: "my-widget"},
				{APIVersion: "example.com/v1", Kind: "widget", Namespace: "ns-a", Name: "my-widget"},
				{APIVersion: "example.com/v1", Kind: "widget", Namespace: "ns-b", Name: "my-widget"},
			},
			target: &k8saudit.ResourceIdentity{APIVersion: "example.com/v1alpha1", Kind: "widget", Namespace: "ns-a", Name: "my-widget"},
			owner:  &k8saudit.ResourceIdentity{APIVersion: "core/v1", Kind: "node", Namespace: k8saudit.ClusterScopeNamespace, Name: "node-1"},
			want:   "my-widget[kind:widget,apiVersion:example.com/v1alpha1,namespace:ns-a]",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			groupedLogs := k8saudit.ResourceManifestLogGroupMap{}
			for _, res := range tc.identities {
				groupedLogs[res.String()] = &k8saudit.ResourceManifestLogGroup{
					Resource: res,
				}
			}

			disambiguator := newOwnerReferenceAliasDisambiguator(groupedLogs)
			got := disambiguator.ownedResourceTimelineName(tc.target, tc.owner)

			if got != tc.want {
				t.Errorf("ownedResourceTimelineName() = %q, want %q", got, tc.want)
			}
		})
	}
}

type ownerRefTaskFixture struct {
	identity   *k8saudit.ResourceIdentity
	pluralKind string
	manifest   string
}

func buildOwnerRefGroupedLogs(t *testing.T, builder *khifilev6.Builder, fixtures []ownerRefTaskFixture) k8saudit.ResourceManifestLogGroupMap {
	t.Helper()
	groupedLogs := k8saudit.ResourceManifestLogGroupMap{}
	baseTime := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	severityID := uint32(1)
	logTypeID := uint32(2)

	for i, f := range fixtures {
		ts := baseTime.Add(time.Duration(i) * time.Second)
		logObj := testlog.NewMockLog(
			ts,
			k8saudit.K8sAuditLogFieldSet{
				Principal:       "system:controller",
				APIVersion:      f.identity.APIVersion,
				PluralKind:      f.pluralKind,
				ResourceName:    f.identity.Name,
				Namespace:       f.identity.Namespace,
				SubresourceName: f.identity.SubresourceName,
				ClusterName:     "k8s",
				Verb:            k8saudit.VerbUpdate,
			},
		)
		err := builder.LogAccumulator.AddLog(&khifilev6.StagingLog{
			Log:       logObj,
			Summary:   f.identity.String(),
			Timestamp: ts,
			Severity:  &pb.Severity{Id: &severityID},
			LogType:   &pb.LogType{Id: &logTypeID},
		})
		if err != nil {
			t.Fatalf("AddLog() failed: %v", err)
		}

		bodyNode, err := structured.FromYAML(f.manifest)
		if err != nil {
			t.Fatalf("FromYAML() failed for %s: %v", f.identity.String(), err)
		}
		groupedLogs[f.identity.String()] = &k8saudit.ResourceManifestLogGroup{
			Resource: f.identity,
			Logs: []*k8saudit.ResourceManifestLog{
				{
					Log:                logObj,
					ResourceBodyReader: structured.NewNodeReader(bodyNode),
				},
			},
		}
	}
	return groupedLogs
}

type expectedOwnerAlias struct {
	owner     *k8saudit.ResourceIdentity
	ownedName string
	target    *k8saudit.ResourceIdentity
}

// TestResourceOwnerReferenceTimelineMapperTask verifies end-to-end task execution across subresource exclusion, multi-apiVersion disambiguation, cross-namespace cluster-scoped owners, dry-run mode, and unexpected alias conflicts.
func TestResourceOwnerReferenceTimelineMapperTask(t *testing.T) {
	deploymentOwner := &k8saudit.ResourceIdentity{
		APIVersion: "apps/v1",
		Kind:       "deployment",
		Namespace:  "default",
		Name:       "my-deploy",
	}
	nodeOwner := &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "node",
		Namespace:  k8saudit.ClusterScopeNamespace,
		Name:       "node-1",
	}

	parentRS := &k8saudit.ResourceIdentity{
		APIVersion: "apps/v1",
		Kind:       "replicaset",
		Namespace:  "default",
		Name:       "my-rs",
	}
	scaleSubresourceRS := &k8saudit.ResourceIdentity{
		APIVersion:      "apps/v1",
		Kind:            "replicaset",
		Namespace:       "default",
		Name:            "my-rs",
		SubresourceName: "scale",
	}

	widgetV1Alpha1 := &k8saudit.ResourceIdentity{
		APIVersion: "example.com/v1alpha1",
		Kind:       "widget",
		Namespace:  "default",
		Name:       "my-widget",
	}
	widgetV1 := &k8saudit.ResourceIdentity{
		APIVersion: "example.com/v1",
		Kind:       "widget",
		Namespace:  "default",
		Name:       "my-widget",
	}

	podNsA := &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "pod",
		Namespace:  "ns-a",
		Name:       "nginx",
	}
	podNsB := &k8saudit.ResourceIdentity{
		APIVersion: "core/v1",
		Kind:       "pod",
		Namespace:  "ns-b",
		Name:       "nginx",
	}

	conflictRS := &k8saudit.ResourceIdentity{
		APIVersion: "apps/v1",
		Kind:       "replicaset",
		Namespace:  "default",
		Name:       "conflict-rs",
	}
	healthyRS := &k8saudit.ResourceIdentity{
		APIVersion: "apps/v1",
		Kind:       "replicaset",
		Namespace:  "default",
		Name:       "healthy-rs",
	}

	rsOwnerManifest := `
metadata:
  ownerReferences:
  - apiVersion: apps/v1
    kind: Deployment
    name: my-deploy
`
	nodeOwnerManifest := `
metadata:
  ownerReferences:
  - apiVersion: v1
    kind: Node
    name: node-1
`

	testCases := []struct {
		name        string
		taskMode    inspectioncore.InspectionTaskModeType
		fixtures    []ownerRefTaskFixture
		preSetup    func(ctx context.Context, builder *khifilev6.Builder)
		wantAliases []expectedOwnerAlias
		wantNoAlias []expectedOwnerAlias
	}{
		// Skips mapping completely in dry-run mode without creating aliases.
		{
			name:     "dry run skips alias creation",
			taskMode: inspectioncore.TaskModeDryRun,
			fixtures: []ownerRefTaskFixture{
				{identity: parentRS, pluralKind: "replicasets", manifest: rsOwnerManifest},
			},
			wantNoAlias: []expectedOwnerAlias{
				{owner: deploymentOwner, ownedName: "my-rs[kind:replicaset]", target: parentRS},
			},
		},
		// Excludes the /scale subresource group carrying parent ownerReferences so only the parent ReplicaSet is aliased under its Deployment.
		{
			name:     "subresource scale alongside parent ReplicaSet does not collide",
			taskMode: inspectioncore.TaskModeRun,
			fixtures: []ownerRefTaskFixture{
				{identity: parentRS, pluralKind: "replicasets", manifest: rsOwnerManifest},
				{identity: scaleSubresourceRS, pluralKind: "replicasets", manifest: rsOwnerManifest},
			},
			wantAliases: []expectedOwnerAlias{
				{owner: deploymentOwner, ownedName: "my-rs[kind:replicaset]", target: parentRS},
			},
		},
		// Disambiguates resources sharing kind, namespace, and name across multiple APIVersions under the same owner.
		{
			name:     "multi-apiVersion resources owned by same parent resolve to distinct builders",
			taskMode: inspectioncore.TaskModeRun,
			fixtures: []ownerRefTaskFixture{
				{identity: widgetV1Alpha1, pluralKind: "widgets", manifest: rsOwnerManifest},
				{identity: widgetV1, pluralKind: "widgets", manifest: rsOwnerManifest},
			},
			wantAliases: []expectedOwnerAlias{
				{owner: deploymentOwner, ownedName: "my-widget[kind:widget,apiVersion:example.com/v1alpha1]", target: widgetV1Alpha1},
				{owner: deploymentOwner, ownedName: "my-widget[kind:widget,apiVersion:example.com/v1]", target: widgetV1},
			},
		},
		// Disambiguates identically named resources across namespaces under a cluster-scoped Node owner.
		{
			name:     "cluster-scoped Node owning identically named Pods across namespaces",
			taskMode: inspectioncore.TaskModeRun,
			fixtures: []ownerRefTaskFixture{
				{identity: podNsA, pluralKind: "pods", manifest: nodeOwnerManifest},
				{identity: podNsB, pluralKind: "pods", manifest: nodeOwnerManifest},
			},
			wantAliases: []expectedOwnerAlias{
				{owner: nodeOwner, ownedName: "nginx[kind:pod,namespace:ns-a]", target: podNsA},
				{owner: nodeOwner, ownedName: "nginx[kind:pod,namespace:ns-b]", target: podNsB},
			},
		},
		// Skips a pre-existing unexpected alias conflict with a warning while completing the task and linking remaining resources.
		{
			name:     "pre-existing unexpected alias conflict is skipped without failing task",
			taskMode: inspectioncore.TaskModeRun,
			fixtures: []ownerRefTaskFixture{
				{identity: conflictRS, pluralKind: "replicasets", manifest: rsOwnerManifest},
				{identity: healthyRS, pluralKind: "replicasets", manifest: rsOwnerManifest},
			},
			preSetup: func(ctx context.Context, builder *khifilev6.Builder) {
				ownerPath := MustResolveTimelinePath(ctx, "k8s", deploymentOwner)
				preExistingAlias := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath, "conflict-rs[kind:replicaset]")
				if got := builder.TimelineAccumulator.GetBuilder(preExistingAlias); got.Path != preExistingAlias {
					t.Fatalf("setup GetBuilder().Path = %q, want %q", got.Path, preExistingAlias)
				}
			},
			wantAliases: []expectedOwnerAlias{
				{owner: deploymentOwner, ownedName: "healthy-rs[kind:replicaset]", target: healthyRS},
			},
			wantNoAlias: []expectedOwnerAlias{
				{owner: deploymentOwner, ownedName: "conflict-rs[kind:replicaset]", target: conflictRS},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			builder := khictx.MustGetValue(ctx, inspectioncore.Builder)
			groupedLogs := buildOwnerRefGroupedLogs(t, builder, tc.fixtures)
			if tc.preSetup != nil {
				tc.preSetup(ctx, builder)
			}

			_, _, err := inspectiontest.Run(
				t,
				ctx,
				resourceOwnerReferenceTimelineMapperTask,
				tc.taskMode,
				map[string]any{},
				tasktest.Given(k8saudit.ResourceLifetimeTrackerTaskID.Ref(), groupedLogs),
			)
			if err != nil {
				t.Fatalf("inspectiontest.Run() returned unexpected error: %v", err)
			}

			for _, want := range tc.wantAliases {
				ownerPath := MustResolveTimelinePath(ctx, "k8s", want.owner)
				aliasPath := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath, want.ownedName)
				targetPath := MustResolveTimelinePath(ctx, "k8s", want.target)
				gotBuilder := builder.TimelineAccumulator.GetBuilder(aliasPath)
				if gotBuilder.Path != targetPath {
					t.Errorf("alias %q resolved to %q, want %q", aliasPath, gotBuilder.Path, targetPath)
				}
			}
			for _, absent := range tc.wantNoAlias {
				ownerPath := MustResolveTimelinePath(ctx, "k8s", absent.owner)
				aliasPath := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath, absent.ownedName)
				targetPath := MustResolveTimelinePath(ctx, "k8s", absent.target)
				if builder.TimelineAccumulator.GetBuilder(aliasPath).Path == targetPath {
					t.Errorf("alias %q unexpectedly resolved to %q", aliasPath, targetPath)
				}
			}
		})
	}
}
