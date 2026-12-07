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
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
)

func TestResolveResourceName(t *testing.T) {
	testCases := []struct {
		desc              string
		nameFromLogFields string
		requestYAML       string
		responseYAML      string
		want              string
	}{
		{
			desc:              "nameFromLogFields is already present",
			nameFromLogFields: "explicit-pod",
			requestYAML: `metadata:
  name: request-pod
  generateName: gen-pod-`,
			responseYAML: `metadata:
  name: response-pod`,
			want: "explicit-pod",
		},
		{
			desc:              "falls back to response metadata.name when nameFromLogFields is empty",
			nameFromLogFields: "",
			requestYAML: `metadata:
  generateName: nginx-deployment-abcdef-`,
			responseYAML: `apiVersion: v1
kind: Pod
metadata:
  name: nginx-deployment-abcdef-12345`,
			want: "nginx-deployment-abcdef-12345",
		},
		{
			desc:              "ignores Status response and falls back to request metadata.name",
			nameFromLogFields: "",
			requestYAML: `metadata:
  name: nginx-pod`,
			responseYAML: `apiVersion: v1
kind: Status
metadata:
  name: ignored-status-name`,
			want: "nginx-pod",
		},
		{
			desc:              "falls back to request metadata.generateName with wildcard suffix when nameFromLogFields and request name are empty",
			nameFromLogFields: "",
			requestYAML: `metadata:
  generateName: nginx-deployment-abcdef-`,
			responseYAML: `apiVersion: v1
kind: Status
status: Failure`,
			want: "nginx-deployment-abcdef-?????",
		},
		{
			desc:              "returns empty string when no name or generateName is available",
			nameFromLogFields: "",
			requestYAML:       `{}`,
			responseYAML:      `{}`,
			want:              "",
		},
		{
			desc:              "returns empty string when request and response readers are nil",
			nameFromLogFields: "",
			requestYAML:       "",
			responseYAML:      "",
			want:              "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			var reqReader, respReader *structured.NodeReader
			if tc.requestYAML != "" {
				node, err := structured.FromYAML(tc.requestYAML)
				if err != nil {
					t.Fatalf("failed to parse requestYAML: %v", err)
				}
				reqReader = structured.NewNodeReader(node)
			}
			if tc.responseYAML != "" {
				node, err := structured.FromYAML(tc.responseYAML)
				if err != nil {
					t.Fatalf("failed to parse responseYAML: %v", err)
				}
				respReader = structured.NewNodeReader(node)
			}

			got := ResolveResourceName(tc.nameFromLogFields, reqReader, respReader)
			if got != tc.want {
				t.Errorf("ResolveResourceName() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestIsInteractivePodSubresource verifies matching across API version, singular/plural kind, and subresource name.
func TestIsInteractivePodSubresource(t *testing.T) {
	testCases := []struct {
		name        string
		apiVersion  string
		kind        string
		subresource string
		want        bool
	}{
		// Matches plural pods exec subresource under core/v1.
		{
			name:        "core/v1 pods exec",
			apiVersion:  "core/v1",
			kind:        "pods",
			subresource: "exec",
			want:        true,
		},
		// Matches singular pod exec subresource under core/v1.
		{
			name:        "core/v1 pod exec",
			apiVersion:  "core/v1",
			kind:        "pod",
			subresource: "exec",
			want:        true,
		},
		// Matches plural pods attach subresource under core/v1.
		{
			name:        "core/v1 pods attach",
			apiVersion:  "core/v1",
			kind:        "pods",
			subresource: "attach",
			want:        true,
		},
		// Matches singular pod attach subresource under core/v1.
		{
			name:        "core/v1 pod attach",
			apiVersion:  "core/v1",
			kind:        "pod",
			subresource: "attach",
			want:        true,
		},
		// Matches plural pods portforward subresource under core/v1.
		{
			name:        "core/v1 pods portforward",
			apiVersion:  "core/v1",
			kind:        "pods",
			subresource: "portforward",
			want:        true,
		},
		// Matches singular pod portforward subresource under core/v1.
		{
			name:        "core/v1 pod portforward",
			apiVersion:  "core/v1",
			kind:        "pod",
			subresource: "portforward",
			want:        true,
		},
		// Rejects non-core API groups even when kind and subresource match.
		{
			name:        "non-core apiVersion",
			apiVersion:  "apps/v1",
			kind:        "pods",
			subresource: "exec",
			want:        false,
		},
		// Rejects unprefixed v1 without the normalized core/ prefix.
		{
			name:        "unprefixed v1 apiVersion",
			apiVersion:  "v1",
			kind:        "pods",
			subresource: "exec",
			want:        false,
		},
		// Rejects non-pod resource kinds.
		{
			name:        "non-pod kind",
			apiVersion:  "core/v1",
			kind:        "deployments",
			subresource: "exec",
			want:        false,
		},
		// Rejects the status subresource on pods.
		{
			name:        "pods status",
			apiVersion:  "core/v1",
			kind:        "pods",
			subresource: "status",
			want:        false,
		},
		// Rejects the binding subresource on pods.
		{
			name:        "pods binding",
			apiVersion:  "core/v1",
			kind:        "pods",
			subresource: "binding",
			want:        false,
		},
		// Rejects the proxy subresource on pods.
		{
			name:        "pods proxy",
			apiVersion:  "core/v1",
			kind:        "pods",
			subresource: "proxy",
			want:        false,
		},
		// Rejects the log subresource on pods.
		{
			name:        "pods log",
			apiVersion:  "core/v1",
			kind:        "pods",
			subresource: "log",
			want:        false,
		},
		// Rejects pod requests without a subresource.
		{
			name:        "empty subresource",
			apiVersion:  "core/v1",
			kind:        "pods",
			subresource: "",
			want:        false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := IsInteractivePodSubresource(tc.apiVersion, tc.kind, tc.subresource)

			if got != tc.want {
				t.Errorf("IsInteractivePodSubresource(%q, %q, %q) = %t, want %t", tc.apiVersion, tc.kind, tc.subresource, got, tc.want)
			}
		})
	}
}

// TestK8sAuditLogFieldSetStartingEnding verifies the full IsFirst/IsLast truth table for IsStarting and IsEnding.
func TestK8sAuditLogFieldSetStartingEnding(t *testing.T) {
	type lifecyclePhase struct {
		Starting bool
		Ending   bool
	}
	testCases := []struct {
		name     string
		fieldSet K8sAuditLogFieldSet
		want     lifecyclePhase
	}{
		// Reports starting only when IsFirst is true and IsLast is false.
		{
			name:     "first only",
			fieldSet: K8sAuditLogFieldSet{IsFirst: true, IsLast: false},
			want:     lifecyclePhase{Starting: true, Ending: false},
		},
		// Reports ending only when IsFirst is false and IsLast is true.
		{
			name:     "last only",
			fieldSet: K8sAuditLogFieldSet{IsFirst: false, IsLast: true},
			want:     lifecyclePhase{Starting: false, Ending: true},
		},
		// Reports neither starting nor ending for single-entry operations with both flags set.
		{
			name:     "both first and last",
			fieldSet: K8sAuditLogFieldSet{IsFirst: true, IsLast: true},
			want:     lifecyclePhase{Starting: false, Ending: false},
		},
		// Reports neither starting nor ending when neither flag is set.
		{
			name:     "neither first nor last",
			fieldSet: K8sAuditLogFieldSet{IsFirst: false, IsLast: false},
			want:     lifecyclePhase{Starting: false, Ending: false},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := lifecyclePhase{
				Starting: tc.fieldSet.IsStarting(),
				Ending:   tc.fieldSet.IsEnding(),
			}

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("lifecycle phase mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
