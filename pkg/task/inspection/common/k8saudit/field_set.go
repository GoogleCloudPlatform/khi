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

package k8saudit

import (
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
)

// GeneratedNameWildcardSuffix is appended to metadata.generateName when a resource's final name
// was not yet assigned by kube-apiserver (for example, when a create request fails).
const GeneratedNameWildcardSuffix = "?????"

const (
	// MutatingWebhookMutationPrefix is the prefix for mutating webhook mutation labels.
	MutatingWebhookMutationPrefix = "mutation.webhook.admission.k8s.io/"
	// MutatingWebhookPatchPrefix is the prefix for mutating webhook patch labels.
	MutatingWebhookPatchPrefix = "patch.webhook.admission.k8s.io/"
	// MutatingWebhookFailedOpenPrefix is the prefix for mutating webhook failed-open labels.
	MutatingWebhookFailedOpenPrefix = "failed-open.mutation.webhook.admission.k8s.io/"
)

var (
	pathKind                 = structured.CompileFieldPath("kind")
	pathMetadataName         = structured.CompileFieldPath("metadata.name")
	pathMetadataGenerateName = structured.CompileFieldPath("metadata.generateName")
)

var irregularPluralToSingularSuffixMap = map[string]string{
	"classes":      "class",
	"ingresses":    "ingress",
	"leases":       "lease",
	"dnses":        "dns",
	"identities":   "identity",
	"policies":     "policy",
	"topologies":   "topology",
	"statuses":     "status",
	"capabilities": "capability",
}

// MutatingWebhookPatch represents a single JSON patch operation from a webhook.
type MutatingWebhookPatch struct {
	// Op is the JSON Patch operation (e.g., "add", "replace", "remove").
	Op string `json:"op"`
	// Path is the JSON Pointer target path for the patch operation.
	Path string `json:"path"`
	// Value is the value applied by the JSON Patch operation.
	Value any `json:"value"`
}

// MutatingWebhookMutationInfo contains information about webhook mutation configuration.
type MutatingWebhookMutationInfo struct {
	// Configuration is the name of the MutatingWebhookConfiguration.
	Configuration string `json:"configuration"`
	// Webhook is the name of the webhook within the configuration.
	Webhook string `json:"webhook"`
	// Mutated reports whether the webhook mutated the object.
	Mutated bool `json:"mutated"`
}

// MutatingWebhookPatchInfo contains information about webhook mutation patch.
type MutatingWebhookPatchInfo struct {
	// Configuration is the name of the MutatingWebhookConfiguration.
	Configuration string `json:"configuration"`
	// Webhook is the name of the webhook within the configuration.
	Webhook string `json:"webhook"`
	// Patch is the list of JSON patch operations applied by the webhook.
	Patch []MutatingWebhookPatch `json:"patch"`
}

// MutatingWebhookResult holds the results of a mutating webhook invocation.
type MutatingWebhookResult struct {
	// Round is the admission invocation round index.
	Round int
	// Index is the webhook ordering index within the round.
	Index int
	// Configuration is the name of the MutatingWebhookConfiguration.
	Configuration string
	// Webhook is the name of the webhook within the configuration.
	Webhook string
	// Mutated reports whether the webhook mutated the object.
	Mutated bool
	// Patch is the list of JSON patch operations applied by the webhook.
	Patch []MutatingWebhookPatch
	// FailedOpen reports whether the webhook failed open during admission.
	FailedOpen bool
}

// K8sAuditLogFieldSet is the field set for k8s audit log.
type K8sAuditLogFieldSet struct {
	// OperationID is the ID of the operation.
	OperationID string
	// IsFirst is true if the log is the first log of the operation.
	IsFirst bool
	// IsLast is true if the log is the last log of the operation.
	IsLast bool
	// IsDryRun is true if the request was a dry run.
	IsDryRun bool
	// IsTruncated is true if the audit log entry was truncated by kube-apiserver (audit.k8s.io/truncated: "true").
	IsTruncated bool

	// APIVersion is the API version of the resource (e.g., "apps/v1").
	APIVersion string
	// PluralKind is the plural resource kind name (e.g., "pods", "services").
	PluralKind string
	// Namespace is the namespace of the resource.
	Namespace string
	// ResourceName is the name of the resource.
	ResourceName string
	// SubresourceName is the subresource name if applicable (e.g., "status", "binding").
	SubresourceName string
	// ClusterName is the name of the Kubernetes cluster.
	ClusterName string
	// Verb is the styled operation revision verb.
	Verb *pb.Verb

	// RequestURI is the request URI.
	RequestURI string
	// Principal is the principal who issued the request.
	Principal string
	// StatusCode is the status code of the response.
	StatusCode int
	// StatusMessage is the status message of the response.
	StatusMessage string
	// IsError is true if the response is an error.
	IsError bool
	// Request is the request body.
	Request *structured.NodeReader
	// Response is the response body.
	Response *structured.NodeReader
	// MutatingWebhookResults are the assembled webhook results from audit annotations.
	MutatingWebhookResults []*MutatingWebhookResult
}

// ResolveResourceName determines the resource name by falling back to the response or request metadata
// when the resource name from log fields is empty.
func ResolveResourceName(nameFromLogFields string, request, response *structured.NodeReader) string {
	if nameFromLogFields != "" {
		return nameFromLogFields
	}
	if response != nil {
		kind := response.ReadStringOrDefault(pathKind, "")
		if !strings.EqualFold(kind, "Status") {
			if name := response.ReadStringOrDefault(pathMetadataName, ""); name != "" {
				return name
			}
		}
	}
	if request != nil {
		if name := request.ReadStringOrDefault(pathMetadataName, ""); name != "" {
			return name
		}
		if generateName := request.ReadStringOrDefault(pathMetadataGenerateName, ""); generateName != "" {
			return generateName + GeneratedNameWildcardSuffix
		}
	}
	return ""
}

// GetSingularKindName converts a plural Kubernetes resource kind to its singular form.
func GetSingularKindName(pluralKind string) string {
	if strings.HasSuffix(pluralKind, "ses") || strings.HasSuffix(pluralKind, "ies") {
		for pluralSuffix, singularSuffix := range irregularPluralToSingularSuffixMap {
			if strings.HasSuffix(pluralKind, pluralSuffix) {
				return strings.TrimSuffix(pluralKind, pluralSuffix) + singularSuffix
			}
		}
		return pluralKind
	}
	if strings.HasSuffix(pluralKind, "s") {
		return strings.TrimSuffix(pluralKind, "s")
	}
	return pluralKind
}

// IsInteractivePodSubresource reports whether the target refers to an interactive streaming subresource on a core/v1 Pod.
func IsInteractivePodSubresource(apiVersion, kind, subresource string) bool {
	if apiVersion != "core/v1" || GetSingularKindName(kind) != "pod" {
		return false
	}
	switch subresource {
	case "exec", "attach", "portforward":
		return true
	default:
		return false
	}
}

// LongRunning returns true if the log is a long-running operation.
func (k *K8sAuditLogFieldSet) LongRunning() bool {
	return (k.IsFirst && !k.IsLast) || (!k.IsFirst && k.IsLast)
}

// IsStarting reports whether the log is the opening entry of a multi-log operation.
func (k *K8sAuditLogFieldSet) IsStarting() bool {
	return k.IsFirst && !k.IsLast
}

// IsEnding reports whether the log is the closing entry of a multi-log operation.
func (k *K8sAuditLogFieldSet) IsEnding() bool {
	return k.IsLast && !k.IsFirst
}

// VerbString returns the string representation of the verb.
func (k *K8sAuditLogFieldSet) VerbString() string {
	if k.Verb == nil {
		return ""
	}
	return k.Verb.GetLabel()
}
