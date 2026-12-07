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

package ossk8s

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

func TestExtractOSSK8sAuditLog(t *testing.T) {
	testCases := []struct {
		desc  string
		input string
		want  k8saudit.K8sAuditLogFieldSet
	}{
		{
			desc: "standard operation",
			input: `
auditID: "test-audit-id"
verb: "create"
user:
  username: "test-user"
responseStatus:
  code: 200
  message: "OK"
objectRef:
  apiGroup: "core"
  apiVersion: "v1"
  resource: "pods"
  namespace: "default"
  name: "test-pod"
requestURI: "/api/v1/namespaces/default/pods/test-pod"
`,
			want: k8saudit.K8sAuditLogFieldSet{
				OperationID:     "test-audit-id",
				IsFirst:         true,
				IsLast:          true,
				Principal:       "test-user",
				StatusCode:      200,
				StatusMessage:   "OK",
				IsError:         false,
				RequestURI:      "/api/v1/namespaces/default/pods/test-pod",
				APIVersion:      "core/v1",
				PluralKind:      "pods",
				Namespace:       "default",
				ResourceName:    "test-pod",
				SubresourceName: "",
				ClusterName:     "cluster",
				Verb:            k8saudit.VerbCreate,
			},
		},
		{
			desc: "server generated name",
			input: `
auditID: "test-audit-id-2"
verb: "create"
objectRef:
  apiGroup: "apps"
  apiVersion: "v1"
  resource: "deployments"
  namespace: "default"
responseObject:
  metadata:
    name: "generated-deployment-name"
responseStatus:
  code: 201
`,
			want: k8saudit.K8sAuditLogFieldSet{
				OperationID:     "test-audit-id-2",
				IsFirst:         true,
				IsLast:          true,
				Principal:       "unknown",
				StatusCode:      201,
				StatusMessage:   "",
				IsError:         false,
				RequestURI:      "",
				APIVersion:      "apps/v1",
				PluralKind:      "deployments",
				Namespace:       "default",
				ResourceName:    "generated-deployment-name",
				SubresourceName: "",
				ClusterName:     "cluster",
				Verb:            k8saudit.VerbCreate,
			},
		},
		{
			desc: "error status with generateName in requestObject",
			input: `
auditID: "test-audit-id-gen"
verb: "create"
objectRef:
  apiGroup: "core"
  apiVersion: "v1"
  resource: "pods"
  namespace: "default"
requestObject:
  metadata:
    generateName: "nginx-deployment-abcdef-"
responseObject:
  apiVersion: "v1"
  kind: "Status"
  status: "Failure"
responseStatus:
  code: 403
  message: "Forbidden"
`,
			want: k8saudit.K8sAuditLogFieldSet{
				OperationID:     "test-audit-id-gen",
				IsFirst:         true,
				IsLast:          true,
				Principal:       "unknown",
				StatusCode:      403,
				StatusMessage:   "Forbidden",
				IsError:         true,
				RequestURI:      "",
				APIVersion:      "core/v1",
				PluralKind:      "pods",
				Namespace:       "default",
				ResourceName:    "nginx-deployment-abcdef-?????",
				SubresourceName: "",
				ClusterName:     "cluster",
				Verb:            k8saudit.VerbCreate,
			},
		},
		{
			desc: "error status",
			input: `
auditID: "error-audit-id"
verb: "update"
responseStatus:
  code: 404
  message: "Not Found"
objectRef:
  resource: "pods"
  name: "missing-pod"
`,
			want: k8saudit.K8sAuditLogFieldSet{
				OperationID:     "error-audit-id",
				IsFirst:         true,
				IsLast:          true,
				Principal:       "unknown",
				StatusCode:      404,
				StatusMessage:   "Not Found",
				IsError:         true,
				RequestURI:      "",
				APIVersion:      "core/unknown",
				PluralKind:      "pods",
				Namespace:       "cluster-scope",
				ResourceName:    "missing-pod",
				SubresourceName: "",
				ClusterName:     "cluster",
				Verb:            k8saudit.VerbUpdate,
			},
		},
		{
			desc: "truncated log",
			input: `
auditID: "truncated-audit-id"
verb: "update"
annotations:
  audit.k8s.io/truncated: "true"
responseStatus:
  code: 200
  message: "OK"
objectRef:
  apiGroup: "core"
  apiVersion: "v1"
  resource: "pods"
  namespace: "default"
  name: "truncated-pod"
`,
			want: k8saudit.K8sAuditLogFieldSet{
				OperationID:     "truncated-audit-id",
				IsFirst:         true,
				IsLast:          true,
				IsTruncated:     true,
				Principal:       "unknown",
				StatusCode:      200,
				StatusMessage:   "OK",
				IsError:         false,
				RequestURI:      "",
				APIVersion:      "core/v1",
				PluralKind:      "pods",
				Namespace:       "default",
				ResourceName:    "truncated-pod",
				SubresourceName: "",
				ClusterName:     "cluster",
				Verb:            k8saudit.VerbUpdate,
			},
		},
		{
			desc:  "empty log without auditID or objectRef returns VerbUnknown",
			input: `{}`,
			want: k8saudit.K8sAuditLogFieldSet{
				Verb: k8saudit.VerbUnknown,
			},
		},
		// Extracts pod exec get with omitted apiGroup and HTTP 101 status as non-error VerbGet.
		{
			desc: "pod exec get with omitted apiGroup and status 101",
			input: `
auditID: "test-exec-audit-id"
verb: "get"
user:
  username: "test-user"
responseStatus:
  code: 101
  message: "Switching Protocols"
objectRef:
  apiVersion: "v1"
  resource: "pods"
  namespace: "default"
  name: "test-pod"
  subresource: "exec"
`,
			want: k8saudit.K8sAuditLogFieldSet{
				OperationID:     "test-exec-audit-id",
				IsFirst:         true,
				IsLast:          true,
				Principal:       "test-user",
				StatusCode:      101,
				StatusMessage:   "Switching Protocols",
				IsError:         false,
				APIVersion:      "core/v1",
				PluralKind:      "pods",
				Namespace:       "default",
				ResourceName:    "test-pod",
				SubresourceName: "exec",
				ClusterName:     "cluster",
				Verb:            k8saudit.VerbGet,
			},
		},
		// Extracts pod attach get with explicit empty apiGroup as core/v1 and HTTP 101 status as non-error.
		{
			desc: "pod attach get with empty apiGroup and status 101",
			input: `
auditID: "test-attach-audit-id"
verb: "get"
responseStatus:
  code: 101
objectRef:
  apiGroup: ""
  apiVersion: "v1"
  resource: "pods"
  namespace: "default"
  name: "test-pod"
  subresource: "attach"
`,
			want: k8saudit.K8sAuditLogFieldSet{
				OperationID:     "test-attach-audit-id",
				IsFirst:         true,
				IsLast:          true,
				Principal:       "unknown",
				StatusCode:      101,
				IsError:         false,
				APIVersion:      "core/v1",
				PluralKind:      "pods",
				Namespace:       "default",
				ResourceName:    "test-pod",
				SubresourceName: "attach",
				ClusterName:     "cluster",
				Verb:            k8saudit.VerbGet,
			},
		},
		// Extracts pod portforward get with omitted apiGroup as core/v1 and HTTP 101 status as non-error.
		{
			desc: "pod portforward get with omitted apiGroup and status 101",
			input: `
auditID: "test-portforward-audit-id"
verb: "get"
responseStatus:
  code: 101
objectRef:
  apiVersion: "v1"
  resource: "pods"
  namespace: "default"
  name: "test-pod"
  subresource: "portforward"
`,
			want: k8saudit.K8sAuditLogFieldSet{
				OperationID:     "test-portforward-audit-id",
				IsFirst:         true,
				IsLast:          true,
				Principal:       "unknown",
				StatusCode:      101,
				IsError:         false,
				APIVersion:      "core/v1",
				PluralKind:      "pods",
				Namespace:       "default",
				ResourceName:    "test-pod",
				SubresourceName: "portforward",
				ClusterName:     "cluster",
				Verb:            k8saudit.VerbGet,
			},
		},
		// Marks pod exec get with HTTP 500 status as an error while preserving VerbGet.
		{
			desc: "pod exec get with error status 500",
			input: `
auditID: "test-exec-error-audit-id"
verb: "get"
responseStatus:
  code: 500
  message: "Internal Server Error"
objectRef:
  apiGroup: ""
  apiVersion: "v1"
  resource: "pods"
  namespace: "default"
  name: "test-pod"
  subresource: "exec"
`,
			want: k8saudit.K8sAuditLogFieldSet{
				OperationID:     "test-exec-error-audit-id",
				IsFirst:         true,
				IsLast:          true,
				Principal:       "unknown",
				StatusCode:      500,
				StatusMessage:   "Internal Server Error",
				IsError:         true,
				APIVersion:      "core/v1",
				PluralKind:      "pods",
				Namespace:       "default",
				ResourceName:    "test-pod",
				SubresourceName: "exec",
				ClusterName:     "cluster",
				Verb:            k8saudit.VerbGet,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			l := testlog.MustLogFromYAML(tc.input)
			got, err := ExtractOSSK8sAuditLog(l.NodeReader)
			if err != nil {
				t.Fatalf("ExtractOSSK8sAuditLog() returned unexpected error: %v", err)
			}

			// Ignore Request and Response fields for now as they are NodeReaders and hard to compare directly with cmp.Diff without custom options
			opts := []cmp.Option{
				cmpopts.IgnoreFields(k8saudit.K8sAuditLogFieldSet{}, "Request", "Response"),
				protocmp.Transform(),
			}

			if diff := cmp.Diff(tc.want, *got, opts...); diff != "" {
				t.Errorf("ExtractOSSK8sAuditLog() mismatch (-want +got):\n%s", diff)
			}
		})
	}

	t.Run("MockNode returns mock data directly", func(t *testing.T) {
		want := k8saudit.K8sAuditLogFieldSet{
			ResourceName: "mock-pod",
			Namespace:    "mock-ns",
			PluralKind:   "pods",
			APIVersion:   "core/v1",
		}
		reader := structured.NewNodeReader(structured.NewMockNode(want))
		got, err := ExtractOSSK8sAuditLog(reader)
		if err != nil {
			t.Fatalf("ExtractOSSK8sAuditLog() returned error: %v", err)
		}
		opts := []cmp.Option{
			cmpopts.IgnoreFields(k8saudit.K8sAuditLogFieldSet{}, "Request", "Response"),
			protocmp.Transform(),
		}
		if diff := cmp.Diff(want, *got, opts...); diff != "" {
			t.Errorf("ExtractOSSK8sAuditLog() mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestExtractOSSK8sAuditLogError(t *testing.T) {
	testCases := []struct {
		desc      string
		input     string
		wantError bool
	}{
		{
			desc: "success status 200",
			input: `auditID: "id-1"
responseStatus:
  code: 200`,
			wantError: false,
		},
		{
			desc: "success status 201",
			input: `auditID: "id-2"
responseStatus:
  code: 201`,
			wantError: false,
		},
		{
			desc: "error status 404",
			input: `auditID: "id-3"
responseStatus:
  code: 404`,
			wantError: true,
		},
		{
			desc: "error status 500",
			input: `auditID: "id-4"
responseStatus:
  code: 500`,
			wantError: true,
		},
		{
			desc:      "empty log",
			input:     `{}`,
			wantError: false,
		},
		// Treats HTTP 101 Switching Protocols as non-error on an uncached reader.
		{
			desc: "switching protocols status 101",
			input: `auditID: "id-101"
responseStatus:
  code: 101`,
			wantError: false,
		},
		// Treats HTTP 403 Forbidden as an error on an uncached reader.
		{
			desc: "error status 403",
			input: `auditID: "id-403"
responseStatus:
  code: 403`,
			wantError: true,
		},
		// Treats HTTP 300 as an error at the upper boundary of the 2xx success range.
		{
			desc: "error status 300 boundary",
			input: `auditID: "id-300"
responseStatus:
  code: 300`,
			wantError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			l := testlog.MustLogFromYAML(tc.input)
			got, err := ExtractOSSK8sAuditLogError(l.NodeReader)
			if err != nil {
				t.Fatalf("ExtractOSSK8sAuditLogError() unexpected error: %v", err)
			}
			if got != tc.wantError {
				t.Errorf("ExtractOSSK8sAuditLogError() = %v, want %v", got, tc.wantError)
			}
		})
	}

	t.Run("from mock with isError true", func(t *testing.T) {
		reader := structured.NewNodeReader(structured.NewMockNode(k8saudit.K8sAuditLogFieldSet{
			IsError: true,
		}))
		got, err := ExtractOSSK8sAuditLogError(reader)
		if err != nil {
			t.Fatalf("ExtractOSSK8sAuditLogError() unexpected error: %v", err)
		}
		if !got {
			t.Errorf("ExtractOSSK8sAuditLogError() = false, want true")
		}
	})

	t.Run("from mock with isError false", func(t *testing.T) {
		reader := structured.NewNodeReader(structured.NewMockNode(k8saudit.K8sAuditLogFieldSet{
			IsError: false,
		}))
		got, err := ExtractOSSK8sAuditLogError(reader)
		if err != nil {
			t.Fatalf("ExtractOSSK8sAuditLogError() unexpected error: %v", err)
		}
		if got {
			t.Errorf("ExtractOSSK8sAuditLogError() = true, want false")
		}
	})
}

func TestExtractOSSK8sEvent(t *testing.T) {
	testCases := []struct {
		desc  string
		input string
		want  OSSK8sEventFieldSet
	}{
		{
			desc: "standard event log",
			input: `
responseObject:
  involvedObject:
    apiVersion: "apps/v1"
    kind: "Deployment"
    namespace: "default"
    name: "test-deployment"
    subresource: "status"
  reason: "ScalingReplicaSet"
  message: "Scaled up replica set test-deployment-123 to 3"
`,
			want: OSSK8sEventFieldSet{
				APIVersion:   "apps/v1",
				ResourceKind: "deployment",
				Namespace:    "default",
				Resource:     "test-deployment",
				Subresource:  "status",
				Reason:       "ScalingReplicaSet",
				Message:      "Scaled up replica set test-deployment-123 to 3",
			},
		},
		{
			desc: "default core apiVersion",
			input: `
responseObject:
  involvedObject:
    apiVersion: "v1"
    kind: "Pod"
    namespace: "default"
    name: "test-pod"
  reason: "Scheduled"
  message: "Successfully assigned default/test-pod to node-1"
`,
			want: OSSK8sEventFieldSet{
				APIVersion:   "core/v1",
				ResourceKind: "pod",
				Namespace:    "default",
				Resource:     "test-pod",
				Subresource:  "",
				Reason:       "Scheduled",
				Message:      "Successfully assigned default/test-pod to node-1",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			l := testlog.MustLogFromYAML(tc.input)
			got, err := ExtractOSSK8sEvent(l.NodeReader)
			if err != nil {
				t.Fatalf("ExtractOSSK8sEvent() returned error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ExtractOSSK8sEvent() mismatch (-want +got):\n%s", diff)
			}
		})
	}

	t.Run("MockNode returns mock data directly", func(t *testing.T) {
		want := OSSK8sEventFieldSet{
			APIVersion:   "core/v1",
			ResourceKind: "pod",
			Namespace:    "default",
			Resource:     "test-pod",
			Reason:       "Scheduled",
		}
		reader := structured.NewNodeReader(structured.NewMockNode(want))
		got, err := ExtractOSSK8sEvent(reader)
		if err != nil {
			t.Fatalf("ExtractOSSK8sEvent() returned error: %v", err)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("ExtractOSSK8sEvent() mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestExtractOSSK8sIsEventAuditLog(t *testing.T) {
	testCases := []struct {
		desc      string
		input     string
		wantEvent bool
	}{
		{
			desc: "valid event log",
			input: `kind: Event
responseObject:
  kind: Event`,
			wantEvent: true,
		},
		{
			desc: "pod audit log",
			input: `kind: Event
responseObject:
  kind: Pod`,
			wantEvent: false,
		},
		{
			desc:      "empty log",
			input:     `{}`,
			wantEvent: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			l := testlog.MustLogFromYAML(tc.input)
			got, err := ExtractOSSK8sIsEventAuditLog(l.NodeReader)
			if err != nil {
				t.Fatalf("ExtractOSSK8sIsEventAuditLog() unexpected error: %v", err)
			}
			if got != tc.wantEvent {
				t.Errorf("ExtractOSSK8sIsEventAuditLog() = %v, want %v", got, tc.wantEvent)
			}
		})
	}

	t.Run("from mock", func(t *testing.T) {
		reader := structured.NewNodeReader(structured.NewMockNode(OSSK8sEventFieldSet{}))
		got, err := ExtractOSSK8sIsEventAuditLog(reader)
		if err != nil {
			t.Fatalf("ExtractOSSK8sIsEventAuditLog() unexpected error: %v", err)
		}
		if !got {
			t.Errorf("ExtractOSSK8sIsEventAuditLog() = false, want true")
		}
	})
}

func TestExtractOSSK8sIsNonEventAuditLog(t *testing.T) {
	testCases := []struct {
		desc         string
		input        string
		wantNonEvent bool
	}{
		{
			desc: "valid non-event resource log",
			input: `kind: Event
verb: create
objectRef:
  resource: pods
responseObject:
  kind: Pod`,
			wantNonEvent: true,
		},
		{
			desc: "read verb get is filtered out",
			input: `kind: Event
verb: get
objectRef:
  resource: pods
responseObject:
  kind: Pod`,
			wantNonEvent: false,
		},
		// Rejects list verb audit logs because non-interactive reads are filtered out.
		{
			desc: "read verb list is filtered out",
			input: `kind: Event
verb: list
objectRef:
  resource: pods`,
			wantNonEvent: false,
		},
		{
			desc: "event object is filtered out",
			input: `kind: Event
verb: create
objectRef:
  resource: events
responseObject:
  kind: Event`,
			wantNonEvent: false,
		},
		{
			desc: "missing objectRef",
			input: `kind: Event
verb: create
responseObject:
  kind: Pod`,
			wantNonEvent: false,
		},
		{
			desc:         "empty log",
			input:        `{}`,
			wantNonEvent: false,
		},
		// Admits core/v1 pod exec get when apiGroup is omitted.
		{
			desc: "pod exec get with omitted apiGroup is admitted",
			input: `kind: Event
verb: get
objectRef:
  apiVersion: v1
  resource: pods
  subresource: exec`,
			wantNonEvent: true,
		},
		// Admits core/v1 pod exec get when apiGroup is explicitly empty.
		{
			desc: "pod exec get with empty apiGroup is admitted",
			input: `kind: Event
verb: get
objectRef:
  apiGroup: ""
  apiVersion: v1
  resource: pods
  subresource: exec`,
			wantNonEvent: true,
		},
		// Admits core/v1 pod attach get when apiGroup is omitted.
		{
			desc: "pod attach get with omitted apiGroup is admitted",
			input: `kind: Event
verb: get
objectRef:
  apiVersion: v1
  resource: pods
  subresource: attach`,
			wantNonEvent: true,
		},
		// Admits core/v1 pod attach get when apiGroup is explicitly empty.
		{
			desc: "pod attach get with empty apiGroup is admitted",
			input: `kind: Event
verb: get
objectRef:
  apiGroup: ""
  apiVersion: v1
  resource: pods
  subresource: attach`,
			wantNonEvent: true,
		},
		// Admits core/v1 pod portforward get when apiGroup is omitted.
		{
			desc: "pod portforward get with omitted apiGroup is admitted",
			input: `kind: Event
verb: get
objectRef:
  apiVersion: v1
  resource: pods
  subresource: portforward`,
			wantNonEvent: true,
		},
		// Admits core/v1 pod portforward get when apiGroup is explicitly empty.
		{
			desc: "pod portforward get with empty apiGroup is admitted",
			input: `kind: Event
verb: get
objectRef:
  apiGroup: ""
  apiVersion: v1
  resource: pods
  subresource: portforward`,
			wantNonEvent: true,
		},
		// Rejects core/v1 pod get without a subresource.
		{
			desc: "core v1 pod get is filtered out",
			input: `kind: Event
verb: get
objectRef:
  apiGroup: ""
  apiVersion: v1
  resource: pods`,
			wantNonEvent: false,
		},
		// Rejects core/v1 pod log get because log is not an interactive streaming subresource.
		{
			desc: "pod log get is filtered out",
			input: `kind: Event
verb: get
objectRef:
  apiVersion: v1
  resource: pods
  subresource: log`,
			wantNonEvent: false,
		},
		// Rejects core/v1 pod proxy get because proxy is excluded from interactive subresources.
		{
			desc: "pod proxy get is filtered out",
			input: `kind: Event
verb: get
objectRef:
  apiVersion: v1
  resource: pods
  subresource: proxy`,
			wantNonEvent: false,
		},
		// Rejects apps/v1 deployment exec get because only core/v1 pods are admitted.
		{
			desc: "deployment exec get is filtered out",
			input: `kind: Event
verb: get
objectRef:
  apiGroup: apps
  apiVersion: v1
  resource: deployments
  subresource: exec`,
			wantNonEvent: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			l := testlog.MustLogFromYAML(tc.input)
			got, err := ExtractOSSK8sIsNonEventAuditLog(l.NodeReader)
			if err != nil {
				t.Fatalf("ExtractOSSK8sIsNonEventAuditLog() unexpected error: %v", err)
			}
			if got != tc.wantNonEvent {
				t.Errorf("ExtractOSSK8sIsNonEventAuditLog() = %v, want %v", got, tc.wantNonEvent)
			}
		})
	}

	t.Run("from mock", func(t *testing.T) {
		reader := structured.NewNodeReader(structured.NewMockNode(&k8saudit.K8sAuditLogFieldSet{}))
		got, err := ExtractOSSK8sIsNonEventAuditLog(reader)
		if err != nil {
			t.Fatalf("ExtractOSSK8sIsNonEventAuditLog() unexpected error: %v", err)
		}
		if !got {
			t.Errorf("ExtractOSSK8sIsNonEventAuditLog() = false, want true")
		}
	})
}
