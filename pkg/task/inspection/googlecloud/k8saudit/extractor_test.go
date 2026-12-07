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

package k8saudit

import (
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	commonk8saudit "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
)

// gcpAuditLogFixture holds variable fields used to build a sanitized GKE audit log JSON payload.
type gcpAuditLogFixture struct {
	operationID   string
	first         bool
	last          bool
	methodName    string
	resourceName  string
	statusCode    int
	statusMessage string
}

func TestParseKubernetesOperation(t *testing.T) {
	testCases := []struct {
		desc                string
		resourceName        string
		methodName          string
		wantAPIVersion      string
		wantPluralKind      string
		wantNamespace       string
		wantName            string
		wantSubResourceName string
		wantVerb            *pb.Verb
	}{
		{
			desc:                "simple case",
			resourceName:        "core/v1/nodes/gke-p0-gke-basic-1-default-6400229f-n02c/status",
			methodName:          "io.k8s.core.v1.nodes.status.patch",
			wantAPIVersion:      "core/v1",
			wantPluralKind:      "nodes",
			wantNamespace:       "cluster-scope",
			wantName:            "gke-p0-gke-basic-1-default-6400229f-n02c",
			wantSubResourceName: "status",
			wantVerb:            commonk8saudit.VerbPatch,
		},
		{
			desc:                "namespaced resource",
			resourceName:        "core/v1/namespaces/default/pods/nginx",
			methodName:          "io.k8s.core.v1.pods.create",
			wantAPIVersion:      "core/v1",
			wantPluralKind:      "pods",
			wantNamespace:       "default",
			wantName:            "nginx",
			wantSubResourceName: "",
			wantVerb:            commonk8saudit.VerbCreate,
		},
		{
			desc:                "cluster scoped resource",
			resourceName:        "core/v1/namespaces/test-ns",
			methodName:          "io.k8s.core.v1.namespaces.delete",
			wantAPIVersion:      "core/v1",
			wantPluralKind:      "namespaces",
			wantNamespace:       "cluster-scope",
			wantName:            "test-ns",
			wantSubResourceName: "",
			wantVerb:            commonk8saudit.VerbDelete,
		},
		{
			desc:                "namespaced resource with subresource",
			resourceName:        "apps/v1/namespaces/kube-system/deployments/coredns/scale",
			methodName:          "io.k8s.apps.v1.deployments.scale.update",
			wantAPIVersion:      "apps/v1",
			wantPluralKind:      "deployments",
			wantNamespace:       "kube-system",
			wantName:            "coredns",
			wantSubResourceName: "scale",
			wantVerb:            commonk8saudit.VerbUpdate,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			apiVersion, pluralKind, namespace, name, subResourceName, verb := parseKubernetesOperation(tc.resourceName, tc.methodName)
			if apiVersion != tc.wantAPIVersion {
				t.Errorf("apiVersion mismatch: want %q, got %q", tc.wantAPIVersion, apiVersion)
			}
			if pluralKind != tc.wantPluralKind {
				t.Errorf("pluralKind mismatch: want %q, got %q", tc.wantPluralKind, pluralKind)
			}
			if namespace != tc.wantNamespace {
				t.Errorf("namespace mismatch: want %q, got %q", tc.wantNamespace, namespace)
			}
			if name != tc.wantName {
				t.Errorf("name mismatch: want %q, got %q", tc.wantName, name)
			}
			if subResourceName != tc.wantSubResourceName {
				t.Errorf("subResourceName mismatch: want %q, got %q", tc.wantSubResourceName, subResourceName)
			}
			if verb != tc.wantVerb {
				t.Errorf("verb mismatch: want %v, got %v", tc.wantVerb, verb)
			}
		})
	}
}

func TestExtractGCPK8sAuditLog(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  commonk8saudit.K8sAuditLogFieldSet
	}{
		{
			name: "basic fields",
			input: `{
				"operation": {
					"id": "test-op-1",
					"first": true,
					"last": false
				},
				"protoPayload": {
					"resourceName": "core/v1/namespaces/default/pods/nginx",
					"methodName": "io.k8s.core.v1.pods.create",
					"authenticationInfo": {
						"principalEmail": "admin@example.com"
					},
					"status": {
						"code": 0,
						"message": "OK"
					}
				},
				"resource": {
					"labels": {
						"cluster_name": "test-cluster"
					}
				}
			}`,
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID:     "test-op-1",
				IsFirst:         true,
				IsLast:          false,
				APIVersion:      "core/v1",
				PluralKind:      "pods",
				Namespace:       "default",
				ResourceName:    "nginx",
				SubresourceName: "",
				ClusterName:     "test-cluster",
				Verb:            commonk8saudit.VerbCreate,
				RequestURI:      "core/v1/namespaces/default/pods/nginx",
				Principal:       "admin@example.com",
				StatusCode:      0,
				StatusMessage:   "OK",
				IsError:         false,
			},
		},
		{
			name: "error status",
			input: `{
				"operation": {
					"id": "test-op-2",
					"first": false,
					"last": true
				},
				"protoPayload": {
					"resourceName": "core/v1/namespaces/default/pods/nginx",
					"methodName": "io.k8s.core.v1.pods.delete",
					"authenticationInfo": {
						"principalEmail": "admin@example.com"
					},
					"status": {
						"code": 7,
						"message": "Permission denied"
					}
				},
				"resource": {
					"labels": {
						"cluster_name": "test-cluster"
					}
				}
			}`,
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID:     "test-op-2",
				IsFirst:         false,
				IsLast:          true,
				APIVersion:      "core/v1",
				PluralKind:      "pods",
				Namespace:       "default",
				ResourceName:    "nginx",
				SubresourceName: "",
				ClusterName:     "test-cluster",
				Verb:            commonk8saudit.VerbDelete,
				RequestURI:      "core/v1/namespaces/default/pods/nginx",
				Principal:       "admin@example.com",
				StatusCode:      7,
				StatusMessage:   "Permission denied",
				IsError:         true,
			},
		},
		{
			name: "with mutating webhooks",
			input: `{
				"operation": {
					"id": "test-op-3"
				},
				"protoPayload": {
					"resourceName": "core/v1/namespaces/default/pods/nginx",
					"methodName": "io.k8s.core.v1.pods.create"
				},
				"labels": {
					"mutation.webhook.admission.k8s.io/round_1_index_0": "{\"configuration\":\"mutating-webhook-config\",\"webhook\":\"test-webhook\",\"mutated\":true}",
					"patch.webhook.admission.k8s.io/round_1_index_0": "{\"configuration\":\"mutating-webhook-config\",\"webhook\":\"test-webhook\",\"patch\":[{\"op\":\"add\",\"path\":\"/spec/containers/0/env\",\"value\":{\"name\":\"ENV_VAR\",\"value\":\"val\"}}]}",
					"failed-open.mutation.webhook.admission.k8s.io/round_2_index_1": "test-failed-webhook"
				}
			}`,
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID:     "test-op-3",
				APIVersion:      "core/v1",
				PluralKind:      "pods",
				Namespace:       "default",
				ResourceName:    "nginx",
				SubresourceName: "",
				ClusterName:     "unknown",
				Verb:            commonk8saudit.VerbCreate,
				RequestURI:      "core/v1/namespaces/default/pods/nginx",
				MutatingWebhookResults: []*commonk8saudit.MutatingWebhookResult{
					{
						Round:         1,
						Index:         0,
						Configuration: "mutating-webhook-config",
						Webhook:       "test-webhook",
						Mutated:       true,
						Patch: []commonk8saudit.MutatingWebhookPatch{
							{
								Op:   "add",
								Path: "/spec/containers/0/env",
								Value: map[string]any{
									"name":  "ENV_VAR",
									"value": "val",
								},
							},
						},
					},
					{
						Round:      2,
						Index:      1,
						Webhook:    "test-failed-webhook",
						FailedOpen: true,
					},
				},
			},
		},
		{
			name: "dry run",
			input: `{
				"operation": {
					"id": "test-op-4"
				},
				"protoPayload": {
					"resourceName": "core/v1/namespaces/default/pods/nginx",
					"methodName": "io.k8s.core.v1.pods.create"
				},
				"labels": {
					"command.gke.io/dryRun": "true"
				}
			}`,
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID:  "test-op-4",
				APIVersion:   "core/v1",
				PluralKind:   "pods",
				Namespace:    "default",
				ResourceName: "nginx",
				ClusterName:  "unknown",
				Verb:         commonk8saudit.VerbCreate,
				RequestURI:   "core/v1/namespaces/default/pods/nginx",
				IsDryRun:     true,
			},
		},
		{
			name: "truncated log",
			input: `{
				"operation": {
					"id": "test-op-5"
				},
				"protoPayload": {
					"resourceName": "core/v1/namespaces/default/pods/nginx",
					"methodName": "io.k8s.core.v1.pods.update"
				},
				"labels": {
					"audit.k8s.io/truncated": "true"
				}
			}`,
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID:  "test-op-5",
				APIVersion:   "core/v1",
				PluralKind:   "pods",
				Namespace:    "default",
				ResourceName: "nginx",
				ClusterName:  "unknown",
				Verb:         commonk8saudit.VerbUpdate,
				RequestURI:   "core/v1/namespaces/default/pods/nginx",
				IsTruncated:  true,
			},
		},
		{
			name: "error log with generateName in request",
			input: `{
				"operation": {
					"id": "test-op-6"
				},
				"protoPayload": {
					"resourceName": "core/v1/namespaces/default/pods",
					"methodName": "io.k8s.core.v1.pods.create",
					"status": {
						"code": 3,
						"message": "pods \"nginx-deployment-abcdef-12345\" is forbidden: exceeded quota"
					},
					"request": {
						"metadata": {
							"generateName": "nginx-deployment-abcdef-"
						}
					}
				}
			}`,
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID:   "test-op-6",
				APIVersion:    "core/v1",
				PluralKind:    "pods",
				Namespace:     "default",
				ResourceName:  "nginx-deployment-abcdef-?????",
				ClusterName:   "unknown",
				Verb:          commonk8saudit.VerbCreate,
				RequestURI:    "core/v1/namespaces/default/pods",
				StatusCode:    3,
				StatusMessage: "pods \"nginx-deployment-abcdef-12345\" is forbidden: exceeded quota",
				IsError:       true,
			},
		},
		{
			name: "error log with explicit metadata.name in request",
			input: `{
				"operation": {
					"id": "test-op-7"
				},
				"protoPayload": {
					"resourceName": "core/v1/namespaces/default/pods",
					"methodName": "io.k8s.core.v1.pods.create",
					"status": {
						"code": 3,
						"message": "Invalid value"
					},
					"request": {
						"metadata": {
							"name": "nginx-pod"
						}
					}
				}
			}`,
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID:   "test-op-7",
				APIVersion:    "core/v1",
				PluralKind:    "pods",
				Namespace:     "default",
				ResourceName:  "nginx-pod",
				ClusterName:   "unknown",
				Verb:          commonk8saudit.VerbCreate,
				RequestURI:    "core/v1/namespaces/default/pods",
				StatusCode:    3,
				StatusMessage: "Invalid value",
				IsError:       true,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			node, err := structured.FromYAML(tc.input)
			if err != nil {
				t.Fatalf("failed to parse test input: %v", err)
			}
			got, err := ExtractGCPK8sAuditLog(structured.NewNodeReader(node))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			// Clear uncomparable fields
			got.Request = nil
			got.Response = nil

			if diff := cmp.Diff(tc.want, *got, cmpopts.SortSlices(func(a, b *commonk8saudit.MutatingWebhookResult) bool {
				if a.Round != b.Round {
					return a.Round < b.Round
				}
				return a.Index < b.Index
			}), protocmp.Transform()); diff != "" {
				t.Errorf("ExtractGCPK8sAuditLog() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestExtractGCPK8sAuditLogError(t *testing.T) {
	testCases := []struct {
		desc      string
		input     string
		wantError bool
	}{
		{
			desc: "success log with status code 0",
			input: `protoPayload:
  status:
    code: 0`,
			wantError: false,
		},
		{
			desc: "error log with status code 7",
			input: `protoPayload:
  status:
    code: 7`,
			wantError: true,
		},
		{
			desc:      "empty log defaults to 0 (false)",
			input:     `{}`,
			wantError: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			node, err := structured.FromYAML(tc.input)
			if err != nil {
				t.Fatalf("failed to parse test input: %v", err)
			}
			reader := structured.NewNodeReader(node)

			got, err := ExtractGCPK8sAuditLogError(reader)
			if err != nil {
				t.Fatalf("ExtractGCPK8sAuditLogError() unexpected error: %v", err)
			}
			if got != tc.wantError {
				t.Errorf("ExtractGCPK8sAuditLogError() = %v, want %v", got, tc.wantError)
			}
		})
	}

	t.Run("from mock with isError true", func(t *testing.T) {
		reader := structured.NewNodeReader(structured.NewMockNode(commonk8saudit.K8sAuditLogFieldSet{
			IsError: true,
		}))
		got, err := ExtractGCPK8sAuditLogError(reader)
		if err != nil {
			t.Fatalf("ExtractGCPK8sAuditLogError() unexpected error: %v", err)
		}
		if !got {
			t.Errorf("ExtractGCPK8sAuditLogError() = false, want true")
		}
	})

	t.Run("from mock with isError false", func(t *testing.T) {
		reader := structured.NewNodeReader(structured.NewMockNode(commonk8saudit.K8sAuditLogFieldSet{
			IsError: false,
		}))
		got, err := ExtractGCPK8sAuditLogError(reader)
		if err != nil {
			t.Fatalf("ExtractGCPK8sAuditLogError() unexpected error: %v", err)
		}
		if got {
			t.Errorf("ExtractGCPK8sAuditLogError() = true, want false")
		}
	})
}

// TestExtractGCPK8sAuditLogInteractivePodSubresources verifies verb mapping, status preservation, and cold-cache error parity for interactive pod subresources.
func TestExtractGCPK8sAuditLogInteractivePodSubresources(t *testing.T) {
	testCases := []struct {
		name    string
		fixture gcpAuditLogFixture
		want    commonk8saudit.K8sAuditLogFieldSet
	}{
		// Maps opening WebSocket exec log with status code 0 to VerbGet and non-error.
		{
			name:    "pods.exec.get first",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000001", first: true, methodName: "io.k8s.core.v1.pods.exec.get", resourceName: "core/v1/namespaces/default/pods/nginx/exec", statusCode: 0},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000001", IsFirst: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "exec",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbGet,
				RequestURI: "core/v1/namespaces/default/pods/nginx/exec", Principal: "test-user@example.com",
				StatusCode: 0, IsError: false,
			},
		},
		// Maps closing WebSocket exec log with status code 0 to VerbGet and non-error.
		{
			name:    "pods.exec.get last",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000001", last: true, methodName: "io.k8s.core.v1.pods.exec.get", resourceName: "core/v1/namespaces/default/pods/nginx/exec", statusCode: 0},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000001", IsLast: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "exec",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbGet,
				RequestURI: "core/v1/namespaces/default/pods/nginx/exec", Principal: "test-user@example.com",
				StatusCode: 0, IsError: false,
			},
		},
		// Normalizes opening attach get log with empty-message status code 2 to non-error while keeping StatusCode 2.
		{
			name:    "pods.attach.get first with empty code 2",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000002", first: true, methodName: "io.k8s.core.v1.pods.attach.get", resourceName: "core/v1/namespaces/default/pods/nginx/attach", statusCode: 2},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000002", IsFirst: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "attach",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbGet,
				RequestURI: "core/v1/namespaces/default/pods/nginx/attach", Principal: "test-user@example.com",
				StatusCode: 2, IsError: false,
			},
		},
		// Normalizes closing attach get log with empty-message status code 2 to non-error while keeping StatusCode 2.
		{
			name:    "pods.attach.get last with empty code 2",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000002", last: true, methodName: "io.k8s.core.v1.pods.attach.get", resourceName: "core/v1/namespaces/default/pods/nginx/attach", statusCode: 2},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000002", IsLast: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "attach",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbGet,
				RequestURI: "core/v1/namespaces/default/pods/nginx/attach", Principal: "test-user@example.com",
				StatusCode: 2, IsError: false,
			},
		},
		// Normalizes opening WebSocket portforward log with empty-message status code 2 to non-error while keeping StatusCode 2.
		{
			name:    "pods.portforward.get first with empty code 2",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000003", first: true, methodName: "io.k8s.core.v1.pods.portforward.get", resourceName: "core/v1/namespaces/default/pods/nginx/portforward", statusCode: 2},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000003", IsFirst: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "portforward",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbGet,
				RequestURI: "core/v1/namespaces/default/pods/nginx/portforward", Principal: "test-user@example.com",
				StatusCode: 2, IsError: false,
			},
		},
		// Normalizes closing WebSocket portforward log with empty-message status code 2 to non-error while keeping StatusCode 2.
		{
			name:    "pods.portforward.get last with empty code 2",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000003", last: true, methodName: "io.k8s.core.v1.pods.portforward.get", resourceName: "core/v1/namespaces/default/pods/nginx/portforward", statusCode: 2},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000003", IsLast: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "portforward",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbGet,
				RequestURI: "core/v1/namespaces/default/pods/nginx/portforward", Principal: "test-user@example.com",
				StatusCode: 2, IsError: false,
			},
		},
		// Maps opening SPDY exec log with status code 0 to VerbCreate and non-error.
		{
			name:    "pods.exec.create first",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000004", first: true, methodName: "io.k8s.core.v1.pods.exec.create", resourceName: "core/v1/namespaces/default/pods/nginx/exec", statusCode: 0},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000004", IsFirst: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "exec",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbCreate,
				RequestURI: "core/v1/namespaces/default/pods/nginx/exec", Principal: "test-user@example.com",
				StatusCode: 0, IsError: false,
			},
		},
		// Maps closing SPDY exec log with status code 0 to VerbCreate and non-error.
		{
			name:    "pods.exec.create last",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000004", last: true, methodName: "io.k8s.core.v1.pods.exec.create", resourceName: "core/v1/namespaces/default/pods/nginx/exec", statusCode: 0},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000004", IsLast: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "exec",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbCreate,
				RequestURI: "core/v1/namespaces/default/pods/nginx/exec", Principal: "test-user@example.com",
				StatusCode: 0, IsError: false,
			},
		},
		// Normalizes opening SPDY portforward log with empty-message status code 2 to non-error while keeping StatusCode 2.
		{
			name:    "pods.portforward.create first with empty code 2",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000005", first: true, methodName: "io.k8s.core.v1.pods.portforward.create", resourceName: "core/v1/namespaces/default/pods/nginx/portforward", statusCode: 2},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000005", IsFirst: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "portforward",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbCreate,
				RequestURI: "core/v1/namespaces/default/pods/nginx/portforward", Principal: "test-user@example.com",
				StatusCode: 2, IsError: false,
			},
		},
		// Normalizes closing SPDY portforward log with empty-message status code 2 to non-error while keeping StatusCode 2.
		{
			name:    "pods.portforward.create last with empty code 2",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000005", last: true, methodName: "io.k8s.core.v1.pods.portforward.create", resourceName: "core/v1/namespaces/default/pods/nginx/portforward", statusCode: 2},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000005", IsLast: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "portforward",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbCreate,
				RequestURI: "core/v1/namespaces/default/pods/nginx/portforward", Principal: "test-user@example.com",
				StatusCode: 2, IsError: false,
			},
		},
		// Keeps status code 2 as an error when status message is non-empty.
		{
			name:    "code 2 with non-empty status message is error",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000006", first: true, methodName: "io.k8s.core.v1.pods.attach.get", resourceName: "core/v1/namespaces/default/pods/nginx/attach", statusCode: 2, statusMessage: "stream upgrade failed"},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000006", IsFirst: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "attach",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbGet,
				RequestURI: "core/v1/namespaces/default/pods/nginx/attach", Principal: "test-user@example.com",
				StatusCode: 2, StatusMessage: "stream upgrade failed", IsError: true,
			},
		},
		// Keeps status code 2 as an error for an immediate operation where both first and last are true.
		{
			name:    "code 2 immediate operation is error",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000007", first: true, last: true, methodName: "io.k8s.core.v1.pods.attach.get", resourceName: "core/v1/namespaces/default/pods/nginx/attach", statusCode: 2},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000007", IsFirst: true, IsLast: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "attach",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbGet,
				RequestURI: "core/v1/namespaces/default/pods/nginx/attach", Principal: "test-user@example.com",
				StatusCode: 2, IsError: true,
			},
		},
		// Keeps status code 2 as an error when neither first nor last is set.
		{
			name:    "code 2 without first or last is error",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000008", methodName: "io.k8s.core.v1.pods.portforward.get", resourceName: "core/v1/namespaces/default/pods/nginx/portforward", statusCode: 2},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000008",
				APIVersion:  "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "portforward",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbGet,
				RequestURI: "core/v1/namespaces/default/pods/nginx/portforward", Principal: "test-user@example.com",
				StatusCode: 2, IsError: true,
			},
		},
		// Keeps status code 2 with an empty message as an error on a non-interactive resource.
		{
			name:    "code 2 on non-interactive resource is error",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-000000000009", first: true, methodName: "io.k8s.core.v1.pods.status.patch", resourceName: "core/v1/namespaces/default/pods/nginx/status", statusCode: 2},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-000000000009", IsFirst: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "status",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbPatch,
				RequestURI: "core/v1/namespaces/default/pods/nginx/status", Principal: "test-user@example.com",
				StatusCode: 2, IsError: true,
			},
		},
		// Keeps non-UNKNOWN error status code 7 as an error on an interactive pod subresource.
		{
			name:    "code 7 on interactive pod subresource is error",
			fixture: gcpAuditLogFixture{operationID: "00000000-0000-0000-0000-00000000000a", first: true, methodName: "io.k8s.core.v1.pods.exec.get", resourceName: "core/v1/namespaces/default/pods/nginx/exec", statusCode: 7, statusMessage: "Permission denied"},
			want: commonk8saudit.K8sAuditLogFieldSet{
				OperationID: "00000000-0000-0000-0000-00000000000a", IsFirst: true,
				APIVersion: "core/v1", PluralKind: "pods", Namespace: "default", ResourceName: "nginx", SubresourceName: "exec",
				ClusterName: "test-cluster", Verb: commonk8saudit.VerbGet,
				RequestURI: "core/v1/namespaces/default/pods/nginx/exec", Principal: "test-user@example.com",
				StatusCode: 7, StatusMessage: "Permission denied", IsError: true,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			raw := marshalSanitizedGCPAuditLog(t, tc.fixture)
			coldNode, err := structured.FromYAML(raw)
			if err != nil {
				t.Fatalf("failed to parse cold-cache test input: %v", err)
			}
			fullNode, err := structured.FromYAML(raw)
			if err != nil {
				t.Fatalf("failed to parse full test input: %v", err)
			}

			gotError, err := ExtractGCPK8sAuditLogError(structured.NewNodeReader(coldNode))
			if err != nil {
				t.Fatalf("ExtractGCPK8sAuditLogError() unexpected error: %v", err)
			}
			got, err := ExtractGCPK8sAuditLog(structured.NewNodeReader(fullNode))
			if err != nil {
				t.Fatalf("ExtractGCPK8sAuditLog() unexpected error: %v", err)
			}

			if gotError != tc.want.IsError {
				t.Errorf("ExtractGCPK8sAuditLogError() = %v, want %v", gotError, tc.want.IsError)
			}
			if diff := cmp.Diff(tc.want, *got, protocmp.Transform()); diff != "" {
				t.Errorf("ExtractGCPK8sAuditLog() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// marshalSanitizedGCPAuditLog encodes a sanitized GKE audit log entry matching the Cloud Audit Logs payload shape.
func marshalSanitizedGCPAuditLog(t *testing.T, fixture gcpAuditLogFixture) string {
	t.Helper()
	operation := map[string]any{"id": fixture.operationID, "producer": "k8s.io"}
	if fixture.first {
		operation["first"] = true
	}
	if fixture.last {
		operation["last"] = true
	}
	status := map[string]any{"code": fixture.statusCode}
	if fixture.statusMessage != "" {
		status["message"] = fixture.statusMessage
	}
	payload := map[string]any{
		"insertId":  fixture.operationID,
		"logName":   "projects/test-project/logs/cloudaudit.googleapis.com%2Factivity",
		"operation": operation,
		"protoPayload": map[string]any{
			"@type":              "type.googleapis.com/google.cloud.audit.AuditLog",
			"authenticationInfo": map[string]any{"principalEmail": "test-user@example.com"},
			"authorizationInfo":  []map[string]any{{"granted": fixture.statusCode != 7, "permission": fixture.methodName, "resource": fixture.resourceName}},
			"methodName":         fixture.methodName,
			"requestMetadata":    map[string]any{"callerIp": "198.51.100.1", "callerSuppliedUserAgent": "kubectl/v1.32.0 (linux/amd64)"},
			"resourceName":       fixture.resourceName,
			"serviceName":        "k8s.io",
			"status":             status,
		},
		"resource": map[string]any{
			"labels": map[string]any{"cluster_name": "test-cluster", "location": "us-central1-a", "project_id": "test-project"},
			"type":   "k8s_cluster",
		},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("failed to marshal sanitized audit log fixture: %v", err)
	}
	return string(encoded)
}
