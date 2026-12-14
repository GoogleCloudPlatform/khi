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
	"fmt"
	"log/slog"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var (
	pathOwnerReferences = structured.CompileFieldPath("metadata.ownerReferences")
	pathOwnerKind       = structured.CompileFieldPath("kind")
	pathOwnerAPIVersion = structured.CompileFieldPath("apiVersion")
	pathOwnerName       = structured.CompileFieldPath("name")
)

// Explicit interface compliance assertion.
var _ k8saudit.ManifestLogToTimelineMapper[struct{}] = (*resourceOwnerReferenceTimelineMapperTaskSetting)(nil)

// resourceOwnerReferenceTimelineMapperTask is the task to map logs into resource owner reference aliases.
var resourceOwnerReferenceTimelineMapperTask = inspectiontaskbase.DefineInspectionTask(
	k8saudit.ResourceOwnerReferenceTimelineMapperTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[struct{}] {
		// Ensure the audit log ingester has populated log metadata before mapping to timelines.
		coretask.After(b, k8saudit.K8sAuditLogIngesterTaskID.Ref())
		groupedLogsInput := coretask.Use(b, k8saudit.ResourceLifetimeTrackerTaskID.Ref())
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (struct{}, error) {
			if taskMode == inspectioncore.TaskModeDryRun {
				slog.DebugContext(ctx, "Skipping task because this is dry run mode")
				return struct{}{}, nil
			}
			groupedLogs := groupedLogsInput.Get(ctx)
			setting := newResourceOwnerReferenceTimelineMapperTaskSetting(groupedLogs)
			return struct{}{}, k8saudit.RunManifestLogToTimelineMapper(ctx, groupedLogs, setting)
		}
	},
	coretask.ProvidesTag(inspectiontaskbase.TagTimelineMapper),
)

type resourceNamespaceKindNameKey struct {
	namespace string
	kind      string
	name      string
}

type resourceKindNameKey struct {
	kind string
	name string
}

// ownerReferenceAliasDisambiguator tracks resource identities that require apiVersion or namespace qualifiers
// in owner-reference alias names to prevent collisions across distinct canonical resource timelines.
type ownerReferenceAliasDisambiguator struct {
	collidingAPIVersion map[resourceNamespaceKindNameKey]struct{}
	collidingNamespace  map[resourceKindNameKey]struct{}
}

// resourceOwnerReferenceTimelineMapperTaskSetting maps resource owner references to timeline aliases under the model.
type resourceOwnerReferenceTimelineMapperTaskSetting struct {
	k8saudit.ManifestStatelessMapperBase

	// nonNamespacedOwnerTypes is the set of owner types that are not namespaced.
	nonNamespacedOwnerTypes map[string]struct{}
	// podOwnedTypesByName is the set of resource types ("<API group>#<kind>") whose resources are owned by the Pod with the same namespace and name.
	// It links these resources to their Pods even when audit logs do not record their manifests, which is common for custom resources.
	podOwnedTypesByName map[string]struct{}
	// disambiguator adds qualifiers to alias names only when multiple distinct resources would otherwise share the same owner-reference alias path.
	disambiguator ownerReferenceAliasDisambiguator
}

// ResolveRelatedGroupSets implements k8saudit.ManifestLogToTimelineMapper.
func (r *resourceOwnerReferenceTimelineMapperTaskSetting) ResolveRelatedGroupSets(ctx context.Context, groupedLogs k8saudit.ResourceManifestLogGroupMap) ([]k8saudit.RelatedGroupSet, error) {
	result := []k8saudit.RelatedGroupSet{}
	for _, group := range groupedLogs {
		// Subresources such as /scale copy parent metadata.ownerReferences and must not alias under the owner timeline.
		if group.Resource.Type() != k8saudit.Resource {
			continue
		}
		result = append(result, k8saudit.RelatedGroupSet{
			Roles: map[string]*k8saudit.ResourceManifestLogGroup{
				"target": group,
			},
		})
	}
	return result, nil
}

// ProcessLog implements k8saudit.ManifestLogToTimelineMapper.
func (r *resourceOwnerReferenceTimelineMapperTaskSetting) ProcessLog(ctx context.Context, event k8saudit.MultiGroupLogEvent, state struct{}) (*khifilev6.TimelineChangeSet, struct{}, error) {
	cs := khifilev6.NewTimelineChangeSet(event.Log)

	if event.ResourceIdentity.Type() != k8saudit.Resource {
		return cs, struct{}{}, nil
	}

	k8sFieldSet, err := k8saudit.ExtractK8sAuditLog(event.Log.NodeReader, nil)
	if err != nil {
		return cs, struct{}{}, err
	}
	if k8sFieldSet.IsDryRun {
		return cs, struct{}{}, nil
	}

	resourcePath := MustResolveTimelinePath(ctx, k8sFieldSet.ClusterName, event.ResourceIdentity)

	if r.isOwnedByPodWithSameName(event.ResourceIdentity) {
		podIdentity := &k8saudit.ResourceIdentity{
			APIVersion: "core/v1",
			Kind:       "pod",
			Namespace:  event.ResourceIdentity.Namespace,
			Name:       event.ResourceIdentity.Name,
		}
		podPath := MustResolveTimelinePath(ctx, k8sFieldSet.ClusterName, podIdentity)
		// This path equals the path derived from the Pod in the ownerReferences of the manifest, so both aliases point to the same timeline.
		cs.AddAlias(k8saudit.MustOwnedResourceTimeline(ctx, podPath, r.disambiguator.ownedResourceTimelineName(event.ResourceIdentity, podIdentity)), resourcePath)
	}

	bodyReader, ok := event.GetLastBodyReader("target")
	if !ok {
		return cs, struct{}{}, nil
	}
	ownerReferencesReaders, err := bodyReader.GetReader(pathOwnerReferences)
	if err != nil {
		return cs, struct{}{}, nil
	}

	for _, ownerReferenceReader := range ownerReferencesReaders.Children() {
		ownerIdentity, ok := r.parseOwnerIdentity(ownerReferenceReader, k8sFieldSet.Namespace)
		if !ok {
			continue
		}
		ownerPath := MustResolveTimelinePath(ctx, k8sFieldSet.ClusterName, ownerIdentity)
		ownedPath := k8saudit.MustOwnedResourceTimeline(ctx, ownerPath, r.disambiguator.ownedResourceTimelineName(event.ResourceIdentity, ownerIdentity))
		cs.AddAlias(ownedPath, resourcePath)
	}
	return cs, struct{}{}, nil
}

// parseOwnerIdentity extracts the owner resource identity from an ownerReferences entry.
func (r *resourceOwnerReferenceTimelineMapperTaskSetting) parseOwnerIdentity(ownerReferenceReader structured.NodeReader, defaultNamespace string) (*k8saudit.ResourceIdentity, bool) {
	kind, err := ownerReferenceReader.ReadString(pathOwnerKind)
	if err != nil {
		return nil, false
	}
	kind = strings.ToLower(kind)
	apiVersion, err := ownerReferenceReader.ReadString(pathOwnerAPIVersion)
	if err != nil {
		return nil, false
	}
	name, err := ownerReferenceReader.ReadString(pathOwnerName)
	if err != nil {
		return nil, false
	}
	if !strings.Contains(apiVersion, "/") {
		apiVersion = "core/" + apiVersion
	}
	namespace := defaultNamespace
	if _, ok := r.nonNamespacedOwnerTypes[fmt.Sprintf("%s#%s", apiVersion, kind)]; ok {
		namespace = k8saudit.ClusterScopeNamespace
	}
	return &k8saudit.ResourceIdentity{
		APIVersion: apiVersion,
		Kind:       kind,
		Namespace:  namespace,
		Name:       name,
	}, true
}

// isOwnedByPodWithSameName reports whether the resource is of a type owned by the Pod with the same namespace and name.
func (r *resourceOwnerReferenceTimelineMapperTaskSetting) isOwnedByPodWithSameName(identity *k8saudit.ResourceIdentity) bool {
	if identity.Type() != k8saudit.Resource || identity.Namespace == "" || identity.Namespace == k8saudit.ClusterScopeNamespace {
		return false
	}
	group, _, _ := strings.Cut(identity.APIVersion, "/")
	_, found := r.podOwnedTypesByName[fmt.Sprintf("%s#%s", group, identity.Kind)]
	return found
}

// ownedResourceTimelineName returns the name of the timeline showing an owned resource under its owner's timeline.
// Qualifiers for apiVersion and namespace are appended only when multiple distinct resources in the inspection would otherwise collide.
func (d ownerReferenceAliasDisambiguator) ownedResourceTimelineName(identity, ownerIdentity *k8saudit.ResourceIdentity) string {
	kind := strings.ToLower(identity.Kind)
	ns := normalizeNamespace(identity.Namespace)

	var qualifiers strings.Builder
	qualifiers.WriteString("kind:")
	qualifiers.WriteString(kind)

	if _, collide := d.collidingAPIVersion[resourceNamespaceKindNameKey{
		namespace: ns,
		kind:      kind,
		name:      identity.Name,
	}]; collide {
		qualifiers.WriteString(",apiVersion:")
		qualifiers.WriteString(identity.APIVersion)
	}

	if ns != normalizeNamespace(ownerIdentity.Namespace) {
		if _, collide := d.collidingNamespace[resourceKindNameKey{
			kind: kind,
			name: identity.Name,
		}]; collide {
			qualifiers.WriteString(",namespace:")
			qualifiers.WriteString(ns)
		}
	}

	return fmt.Sprintf("%s[%s]", identity.Name, qualifiers.String())
}

func newResourceOwnerReferenceTimelineMapperTaskSetting(groupedLogs k8saudit.ResourceManifestLogGroupMap) *resourceOwnerReferenceTimelineMapperTaskSetting {
	return &resourceOwnerReferenceTimelineMapperTaskSetting{
		nonNamespacedOwnerTypes: map[string]struct{}{
			"core/v1#node": {},
		},
		podOwnedTypesByName: map[string]struct{}{
			// The Cilium agent creates a CiliumEndpoint with the same namespace and name as its Pod and sets the Pod as the owner.
			"cilium.io#ciliumendpoint": {},
		},
		disambiguator: newOwnerReferenceAliasDisambiguator(groupedLogs),
	}
}

func newOwnerReferenceAliasDisambiguator(groupedLogs k8saudit.ResourceManifestLogGroupMap) ownerReferenceAliasDisambiguator {
	seenAPIVersion := make(map[resourceNamespaceKindNameKey]string)
	collidingAPIVersion := make(map[resourceNamespaceKindNameKey]struct{})

	seenNamespace := make(map[resourceKindNameKey]string)
	collidingNamespace := make(map[resourceKindNameKey]struct{})

	for _, group := range groupedLogs {
		if group.Resource.Type() != k8saudit.Resource {
			continue
		}
		kind := strings.ToLower(group.Resource.Kind)
		ns := normalizeNamespace(group.Resource.Namespace)

		apiKey := resourceNamespaceKindNameKey{
			namespace: ns,
			kind:      kind,
			name:      group.Resource.Name,
		}
		if prevAPIVersion, seen := seenAPIVersion[apiKey]; !seen {
			seenAPIVersion[apiKey] = group.Resource.APIVersion
		} else if prevAPIVersion != group.Resource.APIVersion {
			collidingAPIVersion[apiKey] = struct{}{}
		}

		nsKey := resourceKindNameKey{
			kind: kind,
			name: group.Resource.Name,
		}
		if prevNS, seen := seenNamespace[nsKey]; !seen {
			seenNamespace[nsKey] = ns
		} else if prevNS != ns {
			collidingNamespace[nsKey] = struct{}{}
		}
	}

	return ownerReferenceAliasDisambiguator{
		collidingAPIVersion: collidingAPIVersion,
		collidingNamespace:  collidingNamespace,
	}
}

func normalizeNamespace(namespace string) string {
	if namespace == "" {
		return k8saudit.ClusterScopeNamespace
	}
	return namespace
}
