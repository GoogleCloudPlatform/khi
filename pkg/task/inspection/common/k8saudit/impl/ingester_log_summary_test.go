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
	"testing"
	"time"

	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testchangeset"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil/testlog"
)

func TestProcessK8sAuditLog(t *testing.T) {
	testTime := time.Date(2023, 10, 26, 10, 0, 0, 0, time.UTC)

	testCases := []struct {
		name   string
		input  *log.Log
		assert func(t *testing.T, cs *khifilev6.LogChangeSet)
	}{
		{
			name: "successful info log ingestion",
			input: testlog.NewMockLog(
				testTime,
				k8saudit.K8sAuditLogFieldSet{
					APIVersion:   "core/v1",
					PluralKind:   "pods",
					Namespace:    "default",
					ResourceName: "test-pod",
					RequestURI:   "/api/v1/namespaces/default/pods/test-pod",
					Verb:         k8saudit.VerbCreate,
					IsError:      false,
				},
			),
			assert: func(t *testing.T, cs *khifilev6.LogChangeSet) {
				testchangeset.AssertLog(t, cs).
					HasTimestamp(testTime).
					HasSeverity(inspectioncore.SeverityInfo).
					HasLogType(k8saudit.LogTypeAudit).
					HasSummary("Create /api/v1/namespaces/default/pods/test-pod")
			},
		},
		{
			name: "error log ingestion",
			input: testlog.NewMockLog(
				testTime,
				k8saudit.K8sAuditLogFieldSet{
					APIVersion:    "core/v1",
					PluralKind:    "pods",
					Namespace:     "default",
					ResourceName:  "test-pod",
					RequestURI:    "/api/v1/namespaces/default/pods/test-pod",
					Verb:          k8saudit.VerbCreate,
					IsError:       true,
					StatusCode:    409,
					StatusMessage: "Conflict",
				},
			),
			assert: func(t *testing.T, cs *khifilev6.LogChangeSet) {
				testchangeset.AssertLog(t, cs).
					HasTimestamp(testTime).
					HasSeverity(inspectioncore.SeverityError).
					HasLogType(k8saudit.LogTypeAudit).
					HasSummary("【Conflict(409)】Create /api/v1/namespaces/default/pods/test-pod")
			},
		},
		{
			name: "dry run info log ingestion",
			input: testlog.NewMockLog(
				testTime,
				k8saudit.K8sAuditLogFieldSet{
					APIVersion:   "core/v1",
					PluralKind:   "pods",
					Namespace:    "default",
					ResourceName: "test-pod",
					RequestURI:   "/api/v1/namespaces/default/pods/test-pod",
					Verb:         k8saudit.VerbCreate,
					IsError:      false,
					IsDryRun:     true,
				},
			),
			assert: func(t *testing.T, cs *khifilev6.LogChangeSet) {
				testchangeset.AssertLog(t, cs).
					HasTimestamp(testTime).
					HasSeverity(inspectioncore.SeverityInfo).
					HasLogType(k8saudit.LogTypeAudit).
					HasSummary("【DryRun】Create /api/v1/namespaces/default/pods/test-pod")
			},
		},
		{
			name: "dry run error log ingestion",
			input: testlog.NewMockLog(
				testTime,
				k8saudit.K8sAuditLogFieldSet{
					APIVersion:    "core/v1",
					PluralKind:    "pods",
					Namespace:     "default",
					ResourceName:  "test-pod",
					RequestURI:    "/api/v1/namespaces/default/pods/test-pod",
					Verb:          k8saudit.VerbCreate,
					IsError:       true,
					StatusCode:    409,
					StatusMessage: "Conflict",
					IsDryRun:      true,
				},
			),
			assert: func(t *testing.T, cs *khifilev6.LogChangeSet) {
				testchangeset.AssertLog(t, cs).
					HasTimestamp(testTime).
					HasSeverity(inspectioncore.SeverityError).
					HasLogType(k8saudit.LogTypeAudit).
					HasSummary("【DryRun】【Conflict(409)】Create /api/v1/namespaces/default/pods/test-pod")
			},
		},
		// Formats a VerbGet entry with the Get label and no lifecycle prefix when neither boundary flag is set.
		{
			name: "get log ingestion",
			input: testlog.NewMockLog(
				testTime,
				k8saudit.K8sAuditLogFieldSet{
					APIVersion:      "core/v1",
					PluralKind:      "pods",
					Namespace:       "default",
					ResourceName:    "test-pod",
					SubresourceName: "exec",
					RequestURI:      "/api/v1/namespaces/default/pods/test-pod/exec",
					Verb:            k8saudit.VerbGet,
				},
			),
			assert: func(t *testing.T, cs *khifilev6.LogChangeSet) {
				testchangeset.AssertLog(t, cs).
					HasTimestamp(testTime).
					HasSeverity(inspectioncore.SeverityInfo).
					HasLogType(k8saudit.LogTypeAudit).
					HasSummary("Get /api/v1/namespaces/default/pods/test-pod/exec")
			},
		},
		// Prepends the Start marker to the opening entry of a long-running operation.
		{
			name: "starting long-running log ingestion",
			input: testlog.NewMockLog(
				testTime,
				k8saudit.K8sAuditLogFieldSet{
					APIVersion:      "core/v1",
					PluralKind:      "pods",
					Namespace:       "default",
					ResourceName:    "test-pod",
					SubresourceName: "exec",
					RequestURI:      "/api/v1/namespaces/default/pods/test-pod/exec",
					Verb:            k8saudit.VerbGet,
					IsFirst:         true,
				},
			),
			assert: func(t *testing.T, cs *khifilev6.LogChangeSet) {
				testchangeset.AssertLog(t, cs).
					HasTimestamp(testTime).
					HasSeverity(inspectioncore.SeverityInfo).
					HasLogType(k8saudit.LogTypeAudit).
					HasSummary("【Start】Get /api/v1/namespaces/default/pods/test-pod/exec")
			},
		},
		// Prepends the End marker to the closing entry of a long-running operation.
		{
			name: "ending long-running log ingestion",
			input: testlog.NewMockLog(
				testTime,
				k8saudit.K8sAuditLogFieldSet{
					APIVersion:      "core/v1",
					PluralKind:      "pods",
					Namespace:       "default",
					ResourceName:    "test-pod",
					SubresourceName: "exec",
					RequestURI:      "/api/v1/namespaces/default/pods/test-pod/exec",
					Verb:            k8saudit.VerbGet,
					IsLast:          true,
				},
			),
			assert: func(t *testing.T, cs *khifilev6.LogChangeSet) {
				testchangeset.AssertLog(t, cs).
					HasTimestamp(testTime).
					HasSeverity(inspectioncore.SeverityInfo).
					HasLogType(k8saudit.LogTypeAudit).
					HasSummary("【End】Get /api/v1/namespaces/default/pods/test-pod/exec")
			},
		},
		// Omits lifecycle markers for immediate operations where both IsFirst and IsLast are true.
		{
			name: "immediate first-and-last log ingestion",
			input: testlog.NewMockLog(
				testTime,
				k8saudit.K8sAuditLogFieldSet{
					APIVersion:      "core/v1",
					PluralKind:      "pods",
					Namespace:       "default",
					ResourceName:    "test-pod",
					SubresourceName: "exec",
					RequestURI:      "/api/v1/namespaces/default/pods/test-pod/exec",
					Verb:            k8saudit.VerbCreate,
					IsFirst:         true,
					IsLast:          true,
				},
			),
			assert: func(t *testing.T, cs *khifilev6.LogChangeSet) {
				testchangeset.AssertLog(t, cs).
					HasTimestamp(testTime).
					HasSeverity(inspectioncore.SeverityInfo).
					HasLogType(k8saudit.LogTypeAudit).
					HasSummary("Create /api/v1/namespaces/default/pods/test-pod/exec")
			},
		},
		// Prepends the DryRun marker outside the Start marker when both flags apply.
		{
			name: "dry run starting log ingestion",
			input: testlog.NewMockLog(
				testTime,
				k8saudit.K8sAuditLogFieldSet{
					APIVersion:      "core/v1",
					PluralKind:      "pods",
					Namespace:       "default",
					ResourceName:    "test-pod",
					SubresourceName: "exec",
					RequestURI:      "/api/v1/namespaces/default/pods/test-pod/exec",
					Verb:            k8saudit.VerbGet,
					IsFirst:         true,
					IsDryRun:        true,
				},
			),
			assert: func(t *testing.T, cs *khifilev6.LogChangeSet) {
				testchangeset.AssertLog(t, cs).
					HasTimestamp(testTime).
					HasSeverity(inspectioncore.SeverityInfo).
					HasLogType(k8saudit.LogTypeAudit).
					HasSummary("【DryRun】【Start】Get /api/v1/namespaces/default/pods/test-pod/exec")
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cs, err := processK8sAuditLog(tc.input, nil)
			if err != nil {
				t.Fatalf("processK8sAuditLog() returned unexpected error: %v", err)
			}
			tc.assert(t, cs)
		})
	}
}
